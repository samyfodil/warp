//go:build !linux && !windows

package hostos

// setProcessTitle leaves the system's name for the process. On macOS libuv's title reaches only
// LaunchServices, the name Activity Monitor shows for an application it registered, and the calling
// thread's name, node's main thread's, which a Go program's JS runs on no particular one of.
func setProcessTitle(string) {}
