# 84. node's net in Go

Status: in progress (12-11). Follows the decision that warp's node API is Go behind the host
interface (11-07) and the method docs/78 measured on streams.

## Why net first

`net.Socket` is what the rest stands on: http's server and client, tls, tty's streams, a child
process's stdio and the process's own stdio are each a Socket over a stream handle in node. warp's
tty.js and child_process.js use a warp-written PipeStream (internal/stream_handle.js) instead,
because net was not ported; with Socket in Go they become what node builds, and stream_handle.js
and internal/process/stdio.js go.

On Next's request path a response write runs Writable.write (Go) → Socket._write →
_writeGeneric → writeGeneric (JS) → a WriteWrap built in JS → handle.writeUtf8String (Go): two
JS functions and three host calls per chunk between two pieces of Go. Reads already skip JS (the
HTTP parser consumes the handle).

## Method

docs/78's lesson: the Go code is never the cost; reaching arena values through the embedding API
many times per operation is. So:

- **State stays where node keeps it.** A Socket's fields are own properties, symbol-keyed ones
  included (`[kHandle]`, `[kBuffer]`, `[async_id_symbol]`, ...), because node shows them:
  `util.inspect(socket)`, `Object.getOwnPropertySymbols`, and the http and tls code that reads
  `socket._handle`, `socket.connecting`, `socket._httpMessage`. Go reaches them through PropKeys
  (interned once, with an own-property cache). JS still in the tree (http, tls) reads them as before,
  so each step can land on its own.
- **Per-chunk work is Go calling Go.** Writable's write reaches Socket._write and writeGeneric as
  Go bodies, and writeGeneric reaches the handle's Stream.Write directly; a handle's read reaches
  onStreamRead's Go body through MakeCallbackDirect. A write the descriptor takes at once makes no
  request object: node's C++ makes its WriteWrap only when a write is queued, so nothing observable
  depends on one.
- **NODE_DEBUG sections work from Go** (builtin.Debuglog): node's `debug(...)` lines for `net` and
  `stream`, decided at the first one as debuglog does, a bool test when off.

## Steps (each: narrow tests + fixtures recorded from node 23.11.1, Next smoke, Mac A/B)

1. builtin.Debuglog; the stream package's debug lines. Done.
2. internal/stream_base_commons in Go (internal/streambase), for its JS users (tls, heap_utils) and
   for Go. Done. Its fixture found two gaps under it, fixed on their own: a stream's shutdown ran a
   loop iteration late (libuv runs it from the pending queue, before the check phase), and reads
   into net's onread buffer took more than the buffer holds.
3. Socket in Go (constructor, methods, getters, the read and write paths); net.js keeps Server and
   connect and takes Socket from Go (internal/net/socket). Done. A request's completion reaches a Go
   oncomplete (onWriteComplete, afterShutdown) directly (streambase.DirectOncomplete).
4. Server in Go (internal/net/server): the class, listen and its handle, close, getConnections,
   the cluster paths, and onconnection, which a listening handle's accept calls directly (conn.go)
   unless JS replaced it. net.js keeps createServer and connect, and takes Server, normalizeArgs,
   checkBindError and createServerHandle from Go. Done.
5. connect in Go (connect.go, part of internal/net/socket): Socket.prototype.connect, ref, unref,
   the _handle accessor and kReinitializeHandle, the lookup, the bind and connect under it, family
   autoselection over several addresses with its attempt timer, afterConnect, and the
   autoselection defaults. normalizeArgs and checkBindError move with it, for connect and listen.
   A connect's completion reaches afterConnect directly (conn.go) unless JS replaced it. net.js
   keeps createConnection and createServer. Done.
6. The module itself in Go (netmod.go): createServer, connect/createConnection with the
   net.client.socket channel, _setSimultaneousAccepts and the exports in node's order, with the
   lazy BlockList and SocketAddress getters. net.js deleted. Done.
7. tty's ReadStream/WriteStream and child stdio as node's Sockets; stream_handle.js and stdio.js
   deleted.

The A/B target is "no worse than the JS", taken over steps 2–6 together, as docs/78 took
Readable, Writable and Duplex together.
