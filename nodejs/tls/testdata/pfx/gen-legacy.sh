#!/bin/sh
# Writes the PKCS#12 files of ../pfx.js whose bags or MAC take OpenSSL's legacy provider, from
# ../server.pem and ../server.key under the password "sesame" (openssl 3.x).
set -e
cd "$(dirname "$0")"
p12() {
	out=$1
	shift
	openssl pkcs12 -export -in ../server.pem -inkey ../server.key -passout pass:sesame \
		-provider legacy -provider default -out "$out" "$@"
}
p12 rc4.pfx -keypbe PBE-SHA1-RC4-128 -certpbe PBE-SHA1-RC4-40
p12 pbes1.pfx -keypbe PBE-MD5-DES -certpbe PBE-SHA1-RC2-64
p12 md4mac.pfx -macalg md4
p12 whirlpoolmac.pfx -macalg whirlpool
