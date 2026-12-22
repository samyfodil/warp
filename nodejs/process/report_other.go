//go:build !unix

package process

// reportRlimits are none: a report shows resource limits only on Unix.
var reportRlimits []struct {
	name string
	id   int
}

const rlimInfinity = ^uint64(0)
