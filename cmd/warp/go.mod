module github.com/samyfodil/warp/cmd/warp

go 1.27.0

require (
	github.com/samyfodil/warp v0.0.0
	github.com/samyfodil/warp/nodejs v0.0.0
	golang.org/x/sys v0.47.0
)

require (
	github.com/andybalholm/brotli v1.2.7 // indirect
	github.com/cloudflare/circl v1.6.5 // indirect
	github.com/go-sourcemap/sourcemap v2.1.4+incompatible // indirect
	github.com/samyfodil/wazy v0.9.1 // indirect
	golang.org/x/crypto v0.54.0 // indirect
	golang.org/x/net v0.56.0 // indirect
	golang.org/x/text v0.40.0 // indirect
)

replace (
	github.com/samyfodil/warp => ../..
	github.com/samyfodil/warp/nodejs => ../../nodejs
)
