package hostos

import (
	"os"
	"strconv"
)

func (realProc) FdPath(fd int) (string, error) {
	return os.Readlink("/proc/self/fd/" + strconv.Itoa(fd))
}
