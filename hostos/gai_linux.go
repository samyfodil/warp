package hostos

// glibc's EAI_* codes, AI_* and NI_* flags, and gai_strerror's texts.
const (
	eaiBadflags   = -1
	eaiNoname     = -2
	eaiAgain      = -3
	eaiFail       = -4
	eaiFamily     = -6
	eaiSocktype   = -7
	eaiService    = -8
	eaiAddrfamily = -9

	aiV4mapped    = 0x8
	aiAll         = 0x10
	aiAddrconfig  = 0x20
	aiNumericserv = 0x400

	niNumerichost = 0x1
	niNumericserv = 0x2
	niNofqdn      = 0x4
	niNamereqd    = 0x8
)

var gaiStrerror = map[int]string{
	-1: "Bad value for ai_flags", -2: "Name or service not known", -3: "Temporary failure in name resolution",
	-4: "Non-recoverable failure in name resolution", -5: "No address associated with hostname", -6: "ai_family not supported",
	-7: "ai_socktype not supported", -8: "Servname not supported for ai_socktype", -9: "Address family for hostname not supported",
	-10: "Memory allocation failure", -11: "System error", -12: "Argument buffer overflow",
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

var gaiNames = map[int]string{-1: "EAI_BADFLAGS", -2: "EAI_NONAME", -3: "EAI_AGAIN", -4: "EAI_FAIL", -5: "EAI_NODATA", -6: "EAI_FAMILY", -7: "EAI_SOCKTYPE", -8: "EAI_SERVICE", -9: "EAI_ADDRFAMILY", -10: "EAI_MEMORY", -11: "EAI_SYSTEM", -12: "EAI_OVERFLOW"}
