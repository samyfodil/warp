package ossl

import (
	"fmt"
	"slices"
)

// Lib is an OpenSSL library, as ERR_GET_LIB has it.
type Lib int

const (
	LibBN      Lib = 3
	LibRSA     Lib = 4
	LibDH      Lib = 5
	LibEVP     Lib = 6
	LibOBJ     Lib = 8
	LibDSA     Lib = 10
	LibPEM     Lib = 9
	LibX509    Lib = 11
	LibASN1    Lib = 13
	LibCrypto  Lib = 15
	LibEC      Lib = 16
	LibSSL     Lib = 20
	LibPKCS12  Lib = 35
	LibRAND    Lib = 36
	LibSM2     Lib = 53
	LibProv    Lib = 57
	LibDecoder Lib = 60
)

var libNames = map[Lib]string{
	LibBN: "bignum routines", LibRSA: "rsa routines", LibDH: "Diffie-Hellman routines",
	LibEVP: "digital envelope routines", LibOBJ: "object identifier routines", LibDSA: "dsa routines", LibPEM: "PEM routines",
	LibX509: "x509 certificate routines", LibASN1: "asn1 encoding routines",
	LibCrypto: "common libcrypto routines", LibEC: "elliptic curve routines", LibSSL: "SSL routines",
	LibPKCS12: "PKCS12 routines", LibRAND: "random number generator", LibSM2: "SM2 routines", LibProv: "Provider routines",
	LibDecoder: "DECODER routines",
}

// Name is the library's name as ERR_lib_error_string has it.
func (l Lib) Name() string { return libNames[l] }

// LibNamed is the library of name, as Name has it.
func LibNamed(name string) (Lib, bool) {
	for l, n := range libNames {
		if n == name {
			return l, true
		}
	}
	return 0, false
}

// Error is a failure: the first error OpenSSL raises for it, which node reports, and those raised
// after it, which node lists newest first in opensslErrorStack. A zero Reason is a failure OpenSSL
// raises no error for.
type Error struct {
	Lib    Lib
	Reason string
	Then   []Raised
}

// Raised is one error on OpenSSL's queue.
type Raised struct {
	Lib    Lib
	Reason string
}

func (e *Error) Error() string { return e.Reason }

// Errors are the errors raised, first to last.
func (e *Error) Errors() []Raised {
	if e.Reason == "" {
		return e.Then
	}
	return append([]Raised{{e.Lib, e.Reason}}, e.Then...)
}

// raise is err with another error raised after it.
func raise(err error, lib Lib, reason string) error {
	e, ok := err.(*Error)
	if !ok {
		return err
	}
	n := *e
	if n.Reason == "" {
		n.Lib, n.Reason = lib, reason
		return &n
	}
	n.Then = append(slices.Clip(e.Then), Raised{lib, reason})
	return &n
}

// appendErrors is err with the errors of more raised after it.
func appendErrors(err, more error) error {
	if err == nil {
		err = &Error{}
	}
	if m, ok := more.(*Error); ok {
		for _, r := range m.Errors() {
			err = raise(err, r.Lib, r.Reason)
		}
	}
	return err
}

func fail(reason string) error { return &Error{Reason: reason} }

func libError(lib Lib, reason string) error { return &Error{Lib: lib, Reason: reason} }

// errUnsupported is ERR_R_UNSUPPORTED: fetching an algorithm OpenSSL 3.0 has only in its legacy
// provider, which is not loaded.
var errUnsupported = &Error{Lib: LibEVP, Reason: "unsupported"}

// commonReasons are the reasons every library shares (ERR_R_*, ERR_RFLAG_COMMON set).
var commonReasons = map[string]uint32{
	"RSA lib": 0x80004, "DSA lib": 0x8000A, "EC lib": 0x80010, "ASN1 lib": 0x8000D, "nested asn1 error": 0x8010A,
	"interrupted or cancelled": 0x80109, "unsupported": 0x8010C, "passed invalid argument": 0x80106,
	"EVP lib": 0x80006, "malloc failure": 0xC0100, "BN lib": 0x80003, "called a function you should not call": 0xC0101,
	"internal error": 0xC0103, "ECDSA lib": 0x8002A,
}

var reasons = map[Lib]map[string]uint32{
	LibASN1: {
		"aux error": 100, "bad object header": 102, "bmpstring is wrong length": 214,
		"boolean is wrong length": 106, "data is wrong": 109, "decode error": 110,
		"explicit length mismatch": 119, "explicit tag not constructed": 120, "field missing": 121,
		"header too long": 123, "illegal negative value": 226, "illegal optional any": 126,
		"illegal padding": 221, "illegal tagged any": 127, "illegal zero content": 222,
		"invalid bit string bits left": 220, "invalid object encoding": 216, "missing eoc": 137,
		"nested asn1 string": 197, "nested too deep": 201, "no matching choice type": 143,
		"not enough data": 142, "null is wrong length": 144, "sequence length mismatch": 148,
		"sequence not constructed": 149, "string too short": 152, "too long": 155, "too large": 223,
		"too small": 224, "type not constructed": 156, "type not primitive": 195,
		"unexpected eoc": 159, "universalstring is wrong length": 215, "wrong tag": 168,
		"cipher has no object identifier": 108, "unknown digest": 229,
		"unknown message digest algorithm": 161, "unknown signature algorithm": 199, "wrong public key type": 200,
	},
	LibPEM: {
		"bad base64 decode": 100, "bad decrypt": 101, "bad end line": 102, "bad iv chars": 103,
		"bad password read": 104, "not dek info": 105, "not encrypted": 106, "not proc type": 107,
		"no start line": 108, "problems getting password": 109, "short header": 112,
		"unsupported encryption": 114, "header too long": 128, "missing dek iv": 129,
		"unexpected dek iv": 130, "unsupported cipher": 113,
	},
	LibBN: {
		"bits too small": 118, "called with even modulus": 102, "div by zero": 103, "no inverse": 108,
		"no prime candidate": 121, "not a square": 111, "p is not prime": 112, "too many iterations": 113,
		"no solution": 116,
	},
	LibDH: {
		"no private value": 100, "bad generator": 101, "modulus too large": 103, "decode error": 104,
		"parameter encoding error": 105, "bn error": 106, "bn decode error": 109, "invalid parameter nid": 114,
		"check pubkey invalid": 122, "check pubkey too large": 123, "check pubkey too small": 124,
		"modulus too small": 126, "invalid secret": 128, "q too large": 130,
	},
	LibDSA: {
		"decode error": 104, "parameter encoding error": 105, "bn decode error": 108, "bn error": 109, "invalid parameters": 112,
		"bad ffc parameters": 114,
	},
	LibEVP: {
		"not XOF or invalid length": 178,
		"unsupported cipher":        107, "decode error": 114, "unsupported private key algorithm": 118,
		"unknown pbe algorithm": 121, "cipher parameter error": 122, "unsupported keylength": 123,
		"unsupported key derivation function": 124, "unsupported prf": 125,
		"unsupported salt type": 126, "invalid key length": 130, "private key decode error": 145,
		"unsupported algorithm": 156, "unknown cipher": 160, "unknown digest": 161,
		"illegal scrypt parameters": 171, "memory limit exceeded": 172, "parameter too large": 187,
		"no cipher set": 131, "ctrl operation not implemented": 133, "initialization error": 134,
		"invalid operation": 148, "update error": 189, "expecting an rsa key": 127, "no default digest": 158,
		"operation not supported for this keytype": 150, "keymgmt export failure": 205,
	},
	LibRAND: {"unable to fetch drbg": 144},
	LibOBJ:  {"unknown nid": 101},
	LibEC: {
		"asn1 error": 115, "bad signature": 156, "bignum out of range": 144, "buffer too small": 100,
		"cannot invert": 165, "coordinates out of range": 146, "curve does not support ecdh": 160,
		"curve does not support ecdsa": 170, "curve does not support signing": 159, "decode error": 142,
		"discriminant is zero": 118, "ec group new by name failure": 119, "explicit params not supported": 127,
		"failed making public key": 166, "field too large": 143, "gf2m not supported": 147,
		"group2pkparameters failure": 120, "i2d ecpkparameters failure": 121, "incompatible objects": 101,
		"invalid a": 168, "invalid argument": 112, "invalid b": 169, "invalid cofactor": 171,
		"invalid compressed point": 110, "invalid compression bit": 109, "invalid curve": 141,
		"invalid digest": 151, "invalid digest type": 138, "invalid encoding": 102, "invalid field": 103,
		"invalid form": 104, "invalid generator": 173, "invalid group order": 122, "invalid key": 116,
		"invalid length": 117, "invalid named group conversion": 174, "invalid output length": 161,
		"invalid p": 172, "invalid peer key": 133, "invalid pentanomial basis": 132, "invalid private key": 123,
		"invalid seed": 175, "invalid trinomial basis": 137, "kdf parameter error": 148, "keys not set": 140,
		"ladder post failure": 136, "ladder pre failure": 153, "ladder step failure": 162, "missing OID": 167,
		"missing parameters": 124, "missing private key": 125, "need new setup values": 157,
		"not a NIST prime": 135, "not implemented": 126, "not initialized": 111, "no parameters set": 139,
		"no private value": 154, "operation not supported": 152, "passed null parameter": 134,
		"peer key error": 149, "point arithmetic failure": 155, "point at infinity": 106,
		"point coordinates blind failure": 163, "point is not on curve": 107,
		"random number generation failed": 158, "shared info error": 150, "slot full": 108,
		"too many retries": 176, "undefined generator": 113, "undefined order": 128, "unknown cofactor": 164,
		"unknown group": 129, "unknown order": 114, "unsupported field": 131, "wrong curve parameters": 145,
		"wrong order": 130,
	},
	LibPKCS12: {
		"decode error": 101, "key gen error": 107, "parse error": 114, "pkcs12 cipherfinal error": 116,
	},
	LibProv: {
		"bad decrypt": 100, "cipher operation failed": 102, "failed to get parameter": 103,
		"invalid key length": 105, "output buffer too small": 106, "wrong final block length": 107,
		"invalid iv length": 109, "invalid tag": 110, "no key set": 114, "invalid tag length": 118,
		"invalid iteration count": 123,
		"tag not set":             119, "tag not needed": 120, "xts data unit is too large": 148,
		"xts duplicated keys": 149, "unable to get passphrase": 159, "failed during derivation": 164,
		"mismatching domain parameters": 203, "invalid input length": 230, "failed to set parameter": 104,
		"unsupported key size": 153, "key size too small": 171, "invalid digest": 122, "digest not allowed": 174,
		"pss saltlen too small": 172, "invalid salt length": 112, "missing OID": 209,
	},
	LibX509: {"key values mismatch": 116, "base64 decode error": 118},
	LibSSL: {"library has no ciphers": 161, "no cipher match": 185, "unknown certificate type": 247, "wrong ssl version": 266,
		"no renegotiation": 339},
	LibRSA: {
		"invalid trailer": 139, "invalid pss parameters": 149, "invalid salt length": 150, "pub exponent out of range": 178,
		"bad e value": 101, "bad fixed header decrypt": 102, "bad pad byte count": 103, "bad signature": 104,
		"block type is not 01": 106, "data greater than mod len": 108, "data too large": 109,
		"modulus too large": 105, "null before block missing": 113, "padding check failed": 114,
		"wrong signature length": 119, "invalid message length": 131, "data too large for modulus": 132,
		"first octet invalid": 133, "last octet invalid": 134, "salt length recovery failed": 135,
		"salt length check failed": 136, "invalid padding": 138,
	},
	LibCrypto: {},
}

// Code is the error's number as ERR_get_error has it.
func (r Raised) Code() uint32 {
	n, ok := commonReasons[r.Reason]
	if !ok {
		n = reasons[r.Lib][r.Reason]
	}
	return uint32(r.Lib)<<23 | n
}

// String is the error as ERR_error_string_n has it.
func (r Raised) String() string {
	return fmt.Sprintf("error:%08X:%s::%s", r.Code(), r.Lib.Name(), r.Reason)
}
