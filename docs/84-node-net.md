# 84. node's net in Go

Status: done (12-12). Follows the decision that warp's node API is Go behind the host
interface (11-07) and the method docs/78 measured on streams.

## Why net first

`net.Socket` is what the rest stands on: http's server and client, tls, tty's streams, a child
process's stdio and the process's own stdio are each a Socket over a stream handle in node. warp's
tty.js and child_process.js used a warp-written PipeStream (internal/stream_handle.js) instead,
because net was not ported; with Socket in Go they became what node builds (step 7).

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
   deleted. Done. A stream handle's bytes may be a file of the host's instead of a descriptor its
   poller watches (streambase.OpenFile): Go reads and writes the file on goroutines of the
   handle's own and posts the handle's events as the poller would, a write completing when the
   file took it, so its error is its own. That carries the TTY handle (tty_wrap, in net), where
   libuv reopens the terminal so that making it non-blocking leaves the shell's alone, and the
   parent's end of a child's pipe under the Pipe handle getValidStdio made, on any host, the
   Windows one and an embedder's included. tty.js is node's own; process.stdin, stdout and
   stderr are made in Go (process/stdio.go) as node's is_main_thread.js makes them, an output on
   a file being node's SyncWriteStream; a write to fd 1 or 2, through it or fs, goes where the
   embedder took the fd (eventloop.Redirect). TestStdioTTY runs the stdio on a pseudo-terminal
   against node's run on one (nodetest/gen_tty.py).

The A/B target is "no worse than the JS", taken over steps 2–6 together, as docs/78 took
Readable, Writable and Duplex together.

## Per-connection cost

A connection made and closed (zzconn on .12, instructions per connection) cost 1.36M with the
JavaScript Socket (step 2's tree) and 1.77M once step 6 landed. What closed it:

| change | per connection |
|---|---|
| step 6 | 1.77M |
| options copied by Value.CopyDataProperties, not a Go spread | 1.66M |
| [[Set]] looks a key up once; NODE_DEBUG lines built only when on | 1.56M |
| undestroy resets a state's bits (no property writes) | 1.43M |
| a host's property cache reaches past the direct entries | 1.42M |
| a call from Go of a scoped or lent host function runs its body there | 1.37M |
| JavaScript Socket | 1.36M |

The last one was the large one, and it is not net's: 108 Go calls of a function per connection,
most of them host functions (the handle's readStart, getAsyncId, close, shutdown; a Socket's own
read, _read, destroy), each 1365 instructions through the engine, now 899
(js.BenchmarkCallFromHost).

What did not pay: a property index from 18 or 24 entries (heap.PropHashThreshold is 32), which
would answer the ~230 reads per connection of a name a Socket's 30 own properties lack (emit, read,
push, _unrefTimer: methods on its prototypes). The scans dropped from 7.3% to 3.9% of the
instructions, but building and keeping the index took back most of it, about 1% net.
