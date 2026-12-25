module github.com/samyfodil/warp/nodejs

go 1.27.0

// OpenSSL takes RSA keys down to 512 bits.
godebug rsa1024min=0

require (
	filippo.io/bigmod v0.1.0
	github.com/cloudflare/circl v1.6.5
	github.com/go-sourcemap/sourcemap v2.1.4+incompatible
	github.com/samyfodil/warp v0.0.0
	github.com/samyfodil/wazy v0.10.0
	go.uber.org/goleak v1.3.0
	golang.org/x/crypto v0.54.0
	golang.org/x/net v0.56.0
	golang.org/x/sys v0.47.0
	golang.org/x/text v0.40.0
)

replace github.com/samyfodil/warp => ../
