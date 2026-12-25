package tls

import (
	"bytes"
	"crypto/x509"
	"errors"
	"time"
)

// verifyResult is OpenSSL's verification result for a peer's chain, as node's verifyError reports
// it: its code ("" for X509_V_OK) and reason.
type verifyResult struct{ code, reason string }

var (
	verifyOK              = verifyResult{}
	errNoPeerCert         = verifyResult{"UNABLE_TO_GET_ISSUER_CERT", "unable to get issuer certificate"}
	errDepthZeroSelf      = verifyResult{"DEPTH_ZERO_SELF_SIGNED_CERT", "self-signed certificate"}
	errSelfSignedInChain  = verifyResult{"SELF_SIGNED_CERT_IN_CHAIN", "self-signed certificate in certificate chain"}
	errLeafSignature      = verifyResult{"UNABLE_TO_VERIFY_LEAF_SIGNATURE", "unable to verify the first certificate"}
	errIssuerLocally      = verifyResult{"UNABLE_TO_GET_ISSUER_CERT_LOCALLY", "unable to get local issuer certificate"}
	errExpired            = verifyResult{"CERT_HAS_EXPIRED", "certificate has expired"}
	errNotYetValid        = verifyResult{"CERT_NOT_YET_VALID", "certificate is not yet valid"}
	errInvalidCA          = verifyResult{"INVALID_CA", "invalid CA certificate"}
	errRevoked            = verifyResult{"CERT_REVOKED", "certificate revoked"}
	errChainTooLong       = verifyResult{"CERT_CHAIN_TOO_LONG", "certificate chain too long"}
	errSignatureFailure   = verifyResult{"CERT_SIGNATURE_FAILURE", "certificate signature failure"}
	errUnhandledCritical  = verifyResult{"UNHANDLED_CRITICAL_EXTENSION", "unhandled critical extension"}
	errUnspecifiedFailure = verifyResult{"UNSPECIFIED", "unspecified certificate verification error"}
)

// message is GetValidationErrorReason's: the reason, with node's hint where a local root may be
// what is missing.
func (v verifyResult) message() string {
	switch v {
	case errLeafSignature, errDepthZeroSelf, errNoPeerCert:
		return v.reason + "; if the root CA is installed locally, try running Node.js with --use-system-ca"
	}
	return v.reason
}

func selfSigned(c *x509.Certificate) bool {
	return bytes.Equal(c.RawSubject, c.RawIssuer) && c.CheckSignatureFrom(c) == nil
}

// verifyChain is X509_verify_cert of the peer's chain against the context's CA store, as node
// sets it up: no purpose and no host name (node checks the name in JS), CRLs checked when the
// context has any.
func verifyChain(sc *secureContext, chain []*x509.Certificate, now time.Time) verifyResult {
	if len(chain) == 0 {
		return errNoPeerCert
	}
	leaf := chain[0]
	inter := x509.NewCertPool()
	for _, c := range chain[1:] {
		inter.AddCert(c)
	}
	roots := x509.NewCertPool()
	for _, c := range sc.store.certs {
		roots.AddCert(c)
	}
	if sc.partial {
		// A CA certificate of the store anchors a chain even when it is not self-signed.
		for _, c := range chain {
			for _, ca := range sc.store.certs {
				if bytes.Equal(c.Raw, ca.Raw) && !selfSigned(c) {
					roots.AddCert(c)
				}
			}
		}
	}
	verified, err := leaf.Verify(x509.VerifyOptions{
		Roots: roots, Intermediates: inter, CurrentTime: now,
		KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageAny},
	})
	if err != nil {
		var ua x509.UnknownAuthorityError
		var ci x509.CertificateInvalidError
		var uc x509.UnhandledCriticalExtension
		switch {
		case errors.As(err, &ua):
			if len(chain) == 1 && selfSigned(leaf) {
				return errDepthZeroSelf
			}
			if top := chain[len(chain)-1]; len(chain) > 1 && selfSigned(top) {
				return errSelfSignedInChain
			}
			if len(chain) == 1 {
				return errLeafSignature
			}
			return errIssuerLocally
		case errors.As(err, &ci):
			switch ci.Reason {
			case x509.Expired:
				if now.Before(ci.Cert.NotBefore) {
					return errNotYetValid
				}
				return errExpired
			case x509.NotAuthorizedToSign, x509.CANotAuthorizedForThisName, x509.CANotAuthorizedForExtKeyUsage:
				return errInvalidCA
			case x509.TooManyIntermediates:
				return errChainTooLong
			}
			return errUnspecifiedFailure
		case errors.As(err, &uc):
			return errUnhandledCritical
		}
		var ce x509.ConstraintViolationError
		var ia x509.InsecureAlgorithmError
		if errors.As(err, &ce) || errors.As(err, &ia) {
			return errSignatureFailure
		}
		return errUnspecifiedFailure
	}
	if len(sc.store.crls) > 0 && len(verified) > 0 {
		path := verified[0]
		for i, c := range path {
			if i+1 >= len(path) {
				break
			}
			issuer := path[i+1]
			for _, crl := range sc.store.crls {
				if !bytes.Equal(crl.RawIssuer, issuer.RawSubject) || crl.CheckSignatureFrom(issuer) != nil {
					continue
				}
				for _, rc := range crl.RevokedCertificateEntries {
					if rc.SerialNumber.Cmp(c.SerialNumber) == 0 {
						return errRevoked
					}
				}
			}
		}
	}
	return verifyOK
}
