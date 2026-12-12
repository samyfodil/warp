// Package child_process is Node.js's "child_process" core module: spawn, exec, execFile (with
// streams for the child's stdio), spawnSync, execSync and execFileSync, kill and signals, the
// exit / close / spawn / error events. It is Node v23.11.1's own lib/child_process.js and the
// spawn half of lib/internal/child_process.js (lib/), run by the builtin loader, over the
// process_wrap and spawn_sync bindings node's C++ provides, written here in Go on the host's
// Spawner (hostos): a spawned child is waited on by a goroutine and its exit delivered through the
// event loop, and the parent's end of each of its pipes is the stream of the pipe_wrap Pipe
// (nodejs/net) the JS made for the stdio entry, read and written by Go (streambase.OpenFile), under
// node's net.Socket.
//
// Not ported: IPC channels (stdio 'ipc', fork(), subprocess.send()), which throw
// ERR_METHOD_NOT_IMPLEMENTED; net handles as stdio.
package child_process

import (
	"embed"

	_ "github.com/samyfodil/warp/nodejs/fs" // internal/fs/utils, for the cwd option
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	_ "github.com/samyfodil/warp/nodejs/net" // pipe_wrap
	_ "github.com/samyfodil/warp/nodejs/stream"
)

//go:embed lib
var lib embed.FS

func init() {
	builtin.RegisterFS(lib, "lib")
	builtin.CoreModule("child_process", "child_process")
	builtin.RegisterBinding("process_wrap", processWrap)
	builtin.RegisterBinding("spawn_sync", spawnSyncBinding)
}
