package hostos

// Windows's getaddrinfo flags (ws2def.h), as node's dns module exports them. Its GetAddrInfo is not
// implemented here.
const (
	AIAddrconfig  = 0x400
	AIAll         = 0x100
	AIV4mapped    = 0x800
	NINamereqd    = 0x4
	NINumericserv = 0x8
)

// GaiName is "": no host here reports a GaiError.
func GaiName(int) string { return "" }
