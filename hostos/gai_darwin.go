package hostos

// macOS's EAI_* codes, AI_* and NI_* flags, and gai_strerror's texts.
const (
	eaiAddrfamily = 1
	eaiAgain      = 2
	eaiBadflags   = 3
	eaiFail       = 4
	eaiFamily     = 5
	eaiNoname     = 8
	eaiService    = 9
	eaiSocktype   = 10

	aiAll         = 0x100
	aiV4mapped    = 0x800
	aiAddrconfig  = 0x400
	aiNumericserv = 0x1000

	niNofqdn      = 0x1
	niNumerichost = 0x2
	niNamereqd    = 0x4
	niNumericserv = 0x8
)

var gaiStrerror = map[int]string{
	1: "Address family for nodename not supported", 2: "Temporary failure in name resolution", 3: "Invalid value for ai_flags",
	4: "Non-recoverable failure in name resolution", 5: "ai_family not supported", 6: "Memory allocation failure",
	7: "No address associated with nodename", 8: "nodename nor servname provided, or not known",
	9: "servname not supported for ai_socktype", 10: "ai_socktype not supported", 11: "System error",
	12: "Invalid value for hints", 13: "Resolved protocol is unknown", 14: "Argument buffer overflow",
}

// The getaddrinfo flags a caller passes in AddrInfo.Flags, as the host numbers them.
const (
	AIAddrconfig  = aiAddrconfig
	AIAll         = aiAll
	AIV4mapped    = aiV4mapped
	NINamereqd    = niNamereqd // getnameinfo's flag that wants a name, not a number
	NINumericserv = niNumericserv
)

// GaiName is the name of a GaiError's Code ("EAI_NONAME"), or "" for one the host does not define.
func GaiName(code int) string { return gaiNames[code] }

var gaiNames = map[int]string{1: "EAI_ADDRFAMILY", 2: "EAI_AGAIN", 3: "EAI_BADFLAGS", 4: "EAI_FAIL", 5: "EAI_FAMILY", 6: "EAI_MEMORY", 7: "EAI_NODATA", 8: "EAI_NONAME", 9: "EAI_SERVICE", 10: "EAI_SOCKTYPE", 11: "EAI_SYSTEM", 12: "EAI_BADHINTS", 13: "EAI_PROTOCOL", 14: "EAI_OVERFLOW"}
