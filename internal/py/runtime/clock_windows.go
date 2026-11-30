package runtime

// Windows has no clock_gettime; CPython defines no clock functions there.
const (
	clockRealtime   = -1
	clockMonotonic  = -2
	clockProcessCPU = -3
	clockThreadCPU  = -4
)

var clockIDs []struct {
	name string
	id   int64
}
