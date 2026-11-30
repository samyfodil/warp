//go:build arm64 || amd64

package runtime

// The SSA tier's back end registers itself as the second-tier compiler "b" (WithTier2).
import _ "github.com/samyfodil/warp/internal/hot"
