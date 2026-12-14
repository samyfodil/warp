# 86. Fewer API operations on node's request path

Status: design (12-14). Follows docs/84 (net) and docs/85 (http), which put node's modules on the
request path in Go with node's objects and their properties as the state. node v23.11.1 stays the
oracle.

## Why

On .12 (12-12, JIT against JIT) a plain http server (hsrv.js: two setHeader and an end) costs node
148K instructions a request and warp 1.25M, 8.4 times as many; Next costs 16.8M and 25.9M, 1.54
times. The profile is flat (top symbol 2.2%): 60% of the cycles are the runtime, the js package's
API wrappers and the node modules in Go, driving node's JavaScript-property state from Go.

A census of the js API calls (12-14, a diagnostic build counting GetProp, SetProp, Get, GetKey,
Set, SetKey, SetKeyValue and Call by call site; requests 3000 less 1000, hsrv.js under zzload with a
connection a request) gives 921 calls a request: GetProp 458, SetProp 121, GetKey 110, Get 81, Call
and SetKeyValue 146. By calling module: http 338, net 178, stream 147, events 142 and 65 more through
goutil, streambase 29, eventloop 8. They come from 570 sites; the largest, http's invoke (o.k(...):
a GetProp and a Call), is 62. Reads are 649 of them, writes 179, calls 93. By area: the emitter
(addListener, emit, removeListener, once and their goutil reads and writes) 207, about six for each
of the 13 listeners a connection adds; http's method calls by name (invoke, callOwn) 70; stream
state lookups 40; Socket's construction 33 and the server's onconnection 19. Each costs 220
instructions (an own data property) to 2.5K (a getter called), where node's JIT'd JavaScript pays a
few: the gap is the count of operations, not any one.

Next (the same census, requests 1500 less 500 of `/`) makes 3,768 calls a request: http 860, stream
618, zlib 475, events 446 and 171 through goutil, streambase 253, net 240, webstreams 200,
diagnostics_channel 166, url 145. They follow the response's chunks: http's writeRawJS 120, zlib's
reads of its own stream and handle per chunk about 400, the writev path about 210, the writable
buffer about 170, TracingChannel's hasSubscribers 130 (five channels' getters, 13 times). At 300 to
500 instructions each that is 1.1M to 1.9M of Next's 25.9M (4 to 7%), against 37% of the plain
server's: this program closes much of the plain server's gap and a small part of Next's, whose gap is
spread over the machine code, jitcore, the collector and the host functions' own Go (docs/85's
12-09 profile).

No single lookup is left to make faster (docs/85, 12-12: a two-way property hint cost 2%). The lever
is fewer operations a request, by the means V8 gives an embedder, keeping what scripts see as node's.

## Means

1. **Objects born whole.** node builds a Socket, an IncomingMessage, a ServerResponse and an
   EventEmitter's `_events`/`_eventsCount`/`_maxListeners` by assigning their properties one by one;
   in Go each is a SetProp. ObjectTemplate.Configure (V8's instance template configuring an API
   constructor's receiver, docs/81) gives a fresh receiver all of a run of them in one operation, in
   node's order and with node's attributes, so Object.keys, getOwnPropertySymbols and util.inspect
   are node's. A run ends where node calls out (Duplex's constructor in Socket's), and an object
   whose receiver Configure declines (a prototype with a setter or read-only property of the name)
   takes the assignments as now.
2. **Go calls Go.** Where Go calls a method by name (invoke, callOwn, emit) and the function found is
   still the one the module installed (StrictEquals, as events does for Function.prototype.apply),
   Go runs its body directly: no Call through the API, no arguments array, no frame. The lookup
   stays, so a script that replaced the method still gets its own.
3. **State only node's code reads, in Go.** What node keeps where no script reaches it (closures,
   module-level maps, the parser's own state) lives in Go or in internal fields (docs/78), read and
   written by index. Symbol-keyed properties stay properties: util.inspect shows them.
4. **Reads that repeat, once.** A Go body that reads the same property of the same object twice with
   nothing in between that could change it reads it once.

## Steps (each: census before and after, narrow tests and node-recorded fixtures, Next smoke, A/B
of the plain server and the client loop on .12, 3 rounds; runtime additions in their own commits)

1. Go calls Go: http's invoke and callOwn sites whose target is net's, stream's or events' Go method
   (socket.on, setTimeout, res.emit, socket.cork/uncork/write), events' emit of a listener that is a
   Go function. Expected: 40 to 70 a request.
2. The emitter, the largest area: a Go adding several listeners in a row to an emitter with no
   'newListener' listener reads `_events` and `_eventsCount` once and writes the count once, not
   per listener; emit reads the listener once. Expected: 60 to 100 a request.
3. Born whole: Socket's first run of properties (twelve, before Duplex) through Configure, and the
   other constructors' runs on a fresh receiver. Expected: 11 to 20 a connection.
4. A census again; the next sites by count.

## Progress

- Steps 1 and 3, first sites (6aefc4f0a): the server's eight socket.on calls of a connection run
  Readable's on as Go (stream.Method), createWriteWrap gives a WriteWrap its six properties with one
  Configure, Writable's buffered entries are born whole (NewObjectWith). .12, 3 rounds against
  b22e70fab: plain server -0.75% instructions a request (-0.7% cycles), client without keep-alive
  -0.6% (-1.6% cycles), keep-alive client and Next flat.
