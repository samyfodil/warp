//go:build !linux && !darwin && !windows

package hostos

// The getaddrinfo flags, on a host whose GetAddrInfo is not implemented.
const (
	AIAddrconfig  = 0
	AIAll         = 0
	AIV4mapped    = 0
	NINamereqd    = 0
	NINumericserv = 0
)

// GaiName is "": no host here reports a GaiError.
func GaiName(int) string { return "" }
