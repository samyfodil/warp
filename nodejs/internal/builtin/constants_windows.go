package builtin

import "syscall"

// winUVCodes is libuv's translation of the Win32 errors a process, pipe or system query returns
// (uv_translate_sys_error, src/win/error.c).
var winUVCodes = map[syscall.Errno]string{
	2: "ENOENT", 3: "ENOENT", 5: "EPERM", 6: "EBADF", 8: "ENOMEM", 14: "ENOMEM", 15: "ENOENT",
	87: "EINVAL", 109: "EOF", 111: "ENAMETOOLONG", 112: "ENOSPC", 123: "ENOENT", 126: "ENOENT",
	193: "ENOEXEC", 206: "ENAMETOOLONG", 232: "EPIPE", 233: "EPIPE", 995: "ECANCELED",
	1392: "EIO", 10013: "EACCES", 10054: "ECONNRESET",
}

func errnoUVCode(e syscall.Errno) (string, bool) {
	c, ok := winUVCodes[e]
	return c, ok
}

// On Windows libuv has its own error numbers (uv/errno.h's fallbacks), unrelated to the CRT's.
const uvUsesErrno = false

var dlopenConstants []namedInt

// crtErrnos are the MSVC CRT's errno.h numbers, which node reports as os.constants.errno.
var crtErrnos = map[string]int{
	"EPERM": 1, "ENOENT": 2, "ESRCH": 3, "EINTR": 4, "EIO": 5, "ENXIO": 6, "E2BIG": 7, "ENOEXEC": 8,
	"EBADF": 9, "ECHILD": 10, "EAGAIN": 11, "ENOMEM": 12, "EACCES": 13, "EFAULT": 14, "EBUSY": 16,
	"EEXIST": 17, "EXDEV": 18, "ENODEV": 19, "ENOTDIR": 20, "EISDIR": 21, "EINVAL": 22, "ENFILE": 23,
	"EMFILE": 24, "ENOTTY": 25, "EFBIG": 27, "ENOSPC": 28, "ESPIPE": 29, "EROFS": 30, "EMLINK": 31,
	"EPIPE": 32, "EDOM": 33, "ERANGE": 34, "EDEADLK": 36, "ENAMETOOLONG": 38, "ENOLCK": 39, "ENOSYS": 40,
	"ENOTEMPTY": 41, "EILSEQ": 42, "EADDRINUSE": 100, "EADDRNOTAVAIL": 101, "EAFNOSUPPORT": 102,
	"EALREADY": 103, "EBADMSG": 104, "ECANCELED": 105, "ECONNABORTED": 106, "ECONNREFUSED": 107,
	"ECONNRESET": 108, "EDESTADDRREQ": 109, "EHOSTUNREACH": 110, "EIDRM": 111, "EINPROGRESS": 112,
	"EISCONN": 113, "ELOOP": 114, "EMSGSIZE": 115, "ENETDOWN": 116, "ENETRESET": 117, "ENETUNREACH": 118,
	"ENOBUFS": 119, "ENODATA": 120, "ENOLINK": 121, "ENOMSG": 122, "ENOPROTOOPT": 123, "ENOSR": 124,
	"ENOSTR": 125, "ENOTCONN": 126, "ENOTSOCK": 128, "ENOTSUP": 129, "EOPNOTSUPP": 130,
	"EOVERFLOW": 132, "EPROTO": 134, "EPROTONOSUPPORT": 135, "EPROTOTYPE": 136, "ETIME": 137,
	"ETIMEDOUT": 138, "ETXTBSY": 139, "EWOULDBLOCK": 140,
}

func errnoValue(name string) (int, bool) {
	v, ok := crtErrnos[name]
	return v, ok
}

// extraErrnos are node's Windows-only errno constants, the WinSock errors, in its order.
var extraErrnos = []namedInt{
	{"WSAEINTR", 10004}, {"WSAEBADF", 10009}, {"WSAEACCES", 10013}, {"WSAEFAULT", 10014},
	{"WSAEINVAL", 10022}, {"WSAEMFILE", 10024}, {"WSAEWOULDBLOCK", 10035}, {"WSAEINPROGRESS", 10036},
	{"WSAEALREADY", 10037}, {"WSAENOTSOCK", 10038}, {"WSAEDESTADDRREQ", 10039}, {"WSAEMSGSIZE", 10040},
	{"WSAEPROTOTYPE", 10041}, {"WSAENOPROTOOPT", 10042}, {"WSAEPROTONOSUPPORT", 10043},
	{"WSAESOCKTNOSUPPORT", 10044}, {"WSAEOPNOTSUPP", 10045}, {"WSAEPFNOSUPPORT", 10046},
	{"WSAEAFNOSUPPORT", 10047}, {"WSAEADDRINUSE", 10048}, {"WSAEADDRNOTAVAIL", 10049},
	{"WSAENETDOWN", 10050}, {"WSAENETUNREACH", 10051}, {"WSAENETRESET", 10052},
	{"WSAECONNABORTED", 10053}, {"WSAECONNRESET", 10054}, {"WSAENOBUFS", 10055}, {"WSAEISCONN", 10056},
	{"WSAENOTCONN", 10057}, {"WSAESHUTDOWN", 10058}, {"WSAETOOMANYREFS", 10059}, {"WSAETIMEDOUT", 10060},
	{"WSAECONNREFUSED", 10061}, {"WSAELOOP", 10062}, {"WSAENAMETOOLONG", 10063}, {"WSAEHOSTDOWN", 10064},
	{"WSAEHOSTUNREACH", 10065}, {"WSAENOTEMPTY", 10066}, {"WSAEPROCLIM", 10067}, {"WSAEUSERS", 10068},
	{"WSAEDQUOT", 10069}, {"WSAESTALE", 10070}, {"WSAEREMOTE", 10071}, {"WSASYSNOTREADY", 10091},
	{"WSAVERNOTSUPPORTED", 10092}, {"WSANOTINITIALISED", 10093}, {"WSAEDISCON", 10101},
	{"WSAENOMORE", 10102}, {"WSAECANCELLED", 10103}, {"WSAEINVALIDPROCTABLE", 10104},
	{"WSAEINVALIDPROVIDER", 10105}, {"WSAEPROVIDERFAILEDINIT", 10106}, {"WSASYSCALLFAILURE", 10107},
	{"WSASERVICE_NOT_FOUND", 10108}, {"WSATYPE_NOT_FOUND", 10109}, {"WSA_E_NO_MORE", 10110},
	{"WSA_E_CANCELLED", 10111}, {"WSAEREFUSED", 10112},
}

// windowsSignals are the signals node defines on Windows: the CRT's, and libuv's SIGHUP, SIGKILL
// and SIGWINCH.
var windowsSignals = map[string]int{
	"SIGHUP": 1, "SIGINT": 2, "SIGILL": 4, "SIGABRT": 22, "SIGFPE": 8, "SIGKILL": 9, "SIGSEGV": 11,
	"SIGTERM": 15, "SIGBREAK": 21, "SIGWINCH": 28,
}

func signalValue(name string) (int, bool) {
	v, ok := windowsSignals[name]
	return v, ok
}
