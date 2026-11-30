package builtin

var dlopenConstants = []namedInt{
	{"RTLD_LAZY", 1}, {"RTLD_NOW", 2}, {"RTLD_GLOBAL", 256}, {"RTLD_LOCAL", 0}, {"RTLD_DEEPBIND", 8},
}

// hasAlias: glibc's signal.h defines SIGPOLL as SIGIO and SIGIOT as SIGABRT.
func hasAlias(string) bool { return true }
