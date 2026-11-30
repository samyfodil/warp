package builtin

import "github.com/samyfodil/warp/hostos"

// socketHandleType: a program descriptor on Windows is never a socket.
func socketHandleType(hostos.Net, int) int { return handleUnknown }
