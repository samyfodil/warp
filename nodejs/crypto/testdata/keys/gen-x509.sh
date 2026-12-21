#!/bin/sh
# gen-x509.sh: x509-*.pem, certificates over each key type and signature algorithm, for x509keys.js.
# Run with the openssl CLI (3.x) in this directory; each file holds the certificate, then the key
# that signed it, then the certificate's own private key when that is another.
set -eu
t=$(mktemp -d)
trap 'rm -rf "$t"' EXIT
subj() { echo "/CN=$1/O=warp x509 keys"; }
self() { # name key [sign options]
	n=$1 k=$2
	shift 2
	openssl req -new -x509 -key "$k" -subj "$(subj "$n")" -days 36500 -set_serial 1 "$@" -out "$t/$n.crt"
	cat "$t/$n.crt" "$k" > "x509-$n.pem"
}
issued() { # name pubkey-private ca-key [sign options]
	n=$1 k=$2 ca=$3
	shift 3
	openssl pkey -in "$k" -pubout -out "$t/$n.pub"
	openssl req -new -x509 -key "$ca" -subj "$(subj ca)" -days 36500 -set_serial 7 -out "$t/ca.crt"
	openssl x509 -new -force_pubkey "$t/$n.pub" -subj "$(subj "$n")" -CA "$t/ca.crt" -CAkey "$ca" -days 36500 \
		-set_serial 2 "$@" -out "$t/$n.crt"
	cat "$t/$n.crt" "$ca" "$k" > "x509-$n.pem"
}

openssl genpkey -algorithm RSA -pkeyopt rsa_keygen_bits:1024 -out "$t/rsa.key"
openssl genpkey -algorithm RSA -pkeyopt rsa_keygen_bits:1024 -pkeyopt rsa_keygen_pubexp:3 -out "$t/rsa3.key"
openssl genpkey -algorithm RSA -pkeyopt rsa_keygen_bits:1024 -pkeyopt rsa_keygen_pubexp:4294967295 -out "$t/rsabig.key"
openssl genpkey -algorithm RSA-PSS -pkeyopt rsa_keygen_bits:1024 -out "$t/pss.key"
openssl genpkey -algorithm RSA-PSS -pkeyopt rsa_keygen_bits:1024 -pkeyopt rsa_pss_keygen_md:sha256 \
	-pkeyopt rsa_pss_keygen_saltlen:20 -out "$t/pss256.key"
openssl genpkey -genparam -algorithm DSA -pkeyopt dsa_paramgen_bits:1024 -pkeyopt dsa_paramgen_q_bits:160 -out "$t/dsa.par"
openssl genpkey -paramfile "$t/dsa.par" -out "$t/dsa.key"
openssl genpkey -algorithm DH -pkeyopt group:ffdhe2048 -out "$t/dh.key"
openssl genpkey -algorithm DHX -pkeyopt dh_rfc5114:2 -out "$t/dhx.key"
openssl genpkey -algorithm EC -pkeyopt ec_paramgen_curve:P-256 -out "$t/p256.key"
openssl genpkey -algorithm EC -pkeyopt ec_paramgen_curve:brainpoolP256r1 -out "$t/bp256.key"
openssl genpkey -algorithm EC -pkeyopt ec_paramgen_curve:secp256k1 -out "$t/k256.key"
openssl genpkey -algorithm EC -pkeyopt ec_paramgen_curve:sect163k1 -out "$t/k163.key"
openssl genpkey -algorithm SM2 -out "$t/sm2.key"
openssl genpkey -algorithm ED25519 -out "$t/ed25519.key"
openssl genpkey -algorithm ED448 -out "$t/ed448.key"
openssl genpkey -algorithm X25519 -out "$t/x25519.key"
openssl genpkey -algorithm X448 -out "$t/x448.key"

self rsa-sha256 "$t/rsa.key" -sha256
self rsa-sha1 "$t/rsa.key" -sha1
self rsa-md5 "$t/rsa.key" -md5
self rsa-pss-sig "$t/rsa.key" -sha256 -sigopt rsa_padding_mode:pss -sigopt rsa_pss_saltlen:32
self rsa3 "$t/rsa3.key" -sha256
self rsa-bige "$t/rsabig.key" -sha256
self pss "$t/pss.key" -sha256
self pss256 "$t/pss256.key" -sha256
self dsa-sha256 "$t/dsa.key" -sha256
self dsa-sha1 "$t/dsa.key" -sha1
self p256 "$t/p256.key" -sha256
self p256-sha1 "$t/p256.key" -sha1
self brainpool "$t/bp256.key" -sha256
self secp256k1 "$t/k256.key" -sha256
self sect163k1 "$t/k163.key" -sha256
self sm2 "$t/sm2.key" -sm3
self ed25519 "$t/ed25519.key"
self ed448 "$t/ed448.key"
issued dh "$t/dh.key" "$t/rsa.key" -sha256
issued dhx "$t/dhx.key" "$t/rsa.key" -sha256
issued x25519 "$t/x25519.key" "$t/p256.key" -sha256
issued x448 "$t/x448.key" "$t/ed448.key"
issued dsa-by-pss "$t/dsa.key" "$t/pss256.key" -sha256
