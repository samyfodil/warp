//go:build unix && !linux && !darwin

package builtin

var dlopenConstants = []namedInt{{"RTLD_LAZY", 1}, {"RTLD_NOW", 2}}

func hasAlias(name string) bool { return name != "SIGPOLL" }
