//go:build !arm64 && !amd64

package runtime

import "github.com/samyfodil/warp/internal/bytecode"

// nativeLinker is empty where there is no baseline tier: nothing links.
type nativeLinker struct{}

func (l *nativeLinker) link(*bytecode.Artifact, int, [][]uint16, []uint32, []uint32, nativeGlobals, []bool) (*nativeFn, error) {
	return nil, nil
}
