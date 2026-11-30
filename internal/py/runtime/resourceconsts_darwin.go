package runtime

// rlimitConsts are macOS's RLIMIT_* (RLIMIT_RSS is RLIMIT_AS there).
var rlimitConsts = map[string]int64{
	"RLIMIT_CPU": 0, "RLIMIT_FSIZE": 1, "RLIMIT_DATA": 2, "RLIMIT_STACK": 3, "RLIMIT_CORE": 4, "RLIMIT_AS": 5,
	"RLIMIT_RSS": 5, "RLIMIT_MEMLOCK": 6, "RLIMIT_NPROC": 7, "RLIMIT_NOFILE": 8,
}
