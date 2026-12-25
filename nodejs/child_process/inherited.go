package child_process

import (
	"github.com/samyfodil/warp/hostos"
	nodehost "github.com/samyfodil/warp/nodejs/internal/host"
)

// RunInherited runs file with argv (argv[0] first) and env in dir on the program's descriptors 0
// to 2, before the program has a runtime, and waits for it, as node's task runner does with
// uv_spawn and UV_INHERIT_FD: its exit code, or the name of the signal that ended it. verbatim is
// UV_PROCESS_WINDOWS_VERBATIM_ARGUMENTS.
func RunInherited(h *hostos.Host, file string, argv, env []string, dir string, verbatim bool) (code int, signal string, err error) {
	stdio := []stdioEntry{{kind: "inherit", fd: 0}, {kind: "inherit", fd: 1}, {kind: "inherit", fd: 2}}
	c, _, err := start(nodehost.ForHost(h), spawnOptions{file: file, args: argv, cwd: dir, env: env, stdio: stdio,
		uid: -1, gid: -1, verbatim: verbatim}, false)
	if err != nil {
		return 0, "", err
	}
	code, signal = c.wait()
	return code, signal, nil
}
