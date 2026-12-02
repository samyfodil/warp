package runtime

// winerrorToErrno is PC/errmap.h's winerror_to_errno: the errno (a Windows platform's number) a
// Windows system error code stands for, as the C runtime's _dosmaperr maps it.
func winerrorToErrno(code int64) int64 {
	if code&0xFFFF0000 == 0x80070000 {
		code &= 0xFFFF
	}
	if code >= 10000 && code < 12000 {
		switch code {
		case 10004, 10009, 10013, 10014, 10022, 10024: // WSAEINTR WSAEBADF WSAEACCES WSAEFAULT WSAEINVAL WSAEMFILE
			return code - 10000
		}
		return code
	}
	switch code {
	case 2, 3, 15, 18, 53, 67, 161, 206:
		return 2 // ENOENT
	case 10:
		return 7 // E2BIG
	case 11, 188, 189, 190, 191, 192, 193, 194, 195, 196, 197, 198, 199, 200, 201, 202:
		return 8 // ENOEXEC
	case 6, 114, 130:
		return 9 // EBADF
	case 128, 129:
		return 10 // ECHILD
	case 89, 164, 215:
		return 11 // EAGAIN
	case 7, 8, 9, 1816:
		return 12 // ENOMEM
	case 5, 16, 19, 20, 21, 22, 23, 24, 25, 26, 27, 28, 29, 30, 31, 32, 33, 34, 36, 65, 82, 83, 108, 132, 158, 167, 35:
		return 13 // EACCES
	case 80, 183:
		return 17 // EEXIST
	case 17:
		return 18 // EXDEV
	case 267:
		return 20 // ENOTDIR
	case 4:
		return 24 // EMFILE
	case 112:
		return 28 // ENOSPC
	case 109, 232:
		return 32 // EPIPE
	case 145:
		return 41 // ENOTEMPTY
	case 1113:
		return 42 // EILSEQ
	}
	return 22 // EINVAL
}
