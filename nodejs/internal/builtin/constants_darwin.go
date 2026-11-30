package builtin

var dlopenConstants = []namedInt{
	{"RTLD_LAZY", 1}, {"RTLD_NOW", 2}, {"RTLD_GLOBAL", 8}, {"RTLD_LOCAL", 4},
}

// hasAlias: macOS's signal.h has SIGIOT (as SIGABRT) but no SIGPOLL outside strict POSIX mode.
func hasAlias(name string) bool { return name != "SIGPOLL" }
