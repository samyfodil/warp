// Package child_process is Node.js's "child_process" core module: spawn, exec, execFile and fork
// (with streams for the child's stdio and an IPC channel to a node child), spawnSync, execSync and
// execFileSync, kill and signals, the exit / close / spawn / error events. It is Node v23.11.1's
// lib/child_process.js, lib/internal/child_process.js, its serialization and lib/internal/socket_list.js
// written in Go (cp.go), over the process_wrap and spawn_sync bindings node's C++ provides, on the
// host's Spawner (hostos): a spawned child is waited on by a goroutine and its exit delivered through
// the event loop, and the parent's end of each of its pipes is the stream of the pipe_wrap Pipe
// (nodejs/net) made for the stdio entry, read and written by Go, under node's net.Socket. An IPC
// channel is a socket pair whose Pipe reads and writes descriptors with its bytes, so send passes
// net servers, sockets and dgram sockets as node's does. A child started on process.execPath runs as
// node (process.Invocation.NodeArgs).
package child_process

import (
	_ "github.com/samyfodil/warp/nodejs/fs" // internal/fs/utils, for the cwd option
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	_ "github.com/samyfodil/warp/nodejs/net" // pipe_wrap
	_ "github.com/samyfodil/warp/nodejs/stream"
	_ "github.com/samyfodil/warp/nodejs/v8" // serialization
)

func init() {
	builtin.CoreModule("child_process", "child_process")
	builtin.RegisterBinding("process_wrap", processWrap)
	builtin.RegisterBinding("spawn_sync", spawnSyncBinding)
}
