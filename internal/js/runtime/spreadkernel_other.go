//go:build !amd64 && !arm64

package runtime

import "github.com/samyfodil/warp/internal/value"

func (vm *VM) spreadKernel(dst, src value.Value) bool { return false }
