package ossl

import "crypto/x509"

// ReadX509 is ReadCertificate, the certificate parsed. One whose parts Go's parser rejects fails
// with "nested asn1 error", where OpenSSL, which decodes inside them too, names the reason of the
// field it rejects.
func (r *PEMReader) ReadX509(aux bool) (*x509.Certificate, error) {
	der, err := r.ReadCertificate(aux)
	if err != nil {
		return nil, err
	}
	c, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, ASN1Lib(asn1Fail("nested asn1 error"))
	}
	return c, nil
}

// ParseX509 is ncrypto's X509Pointer::Parse: the certificate data holds as PEM
// (PEM_read_bio_X509_AUX), or else as DER (d2i_X509_bio). It fails with the errors of the PEM pass,
// the first of which node reports.
func ParseX509(data []byte) (*x509.Certificate, error) {
	c, err := NewPEMReader(data).ReadX509(true)
	if err == nil {
		return c, nil
	}
	obj, derr := readBIO(data, -1)
	if derr != nil {
		return nil, err
	}
	der, derr := Certificate(obj, false)
	if derr != nil {
		return nil, err
	}
	if c, derr := x509.ParseCertificate(der); derr == nil {
		return c, nil
	}
	return nil, err
}
