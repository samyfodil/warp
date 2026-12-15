# 85. node's http in Go

Status: done (steps 0-5 12-12, reviewed 12-13, closed 12-14): no node JavaScript is left in
nodejs/http (lib/ is deleted). Follows docs/84 (net in Go), under the decision that warp's node API is Go behind the host
interface (11-07). node v23.11.1 stays the oracle.

## Why

http is the next of node's modules on Next's request path still in JavaScript: lib/_http_common.js,
_http_incoming.js, _http_outgoing.js, _http_server.js, _http_client.js, _http_agent.js, http.js and
internal/http.js, ~5,000 lines. A request runs the Go parser, which calls back into JavaScript
(parserOnHeadersComplete) to build the IncomingMessage from a JavaScript array of header strings the
parser made for it; the response's headers are kept, validated and rendered into the header block in
JavaScript, then written through the Go Socket.

Measured on Next (.12, 12-09 profile, each sample charged to its nearest JavaScript frame): the http
modules' own JavaScript is 0.68% of the samples, the page runtime's 8.75%. Moving http to Go is the
conversion the decision owes, not a lever by itself; the target is docs/84's, no worse than the
JavaScript, with what Go allows on top: the parser's callbacks reach Go directly, and the header
block is built in Go from the headers' own storage.

## Method

docs/84's, unchanged:

- **State stays where node keeps it.** IncomingMessage's and OutgoingMessage's fields are own
  properties, symbol-keyed ones included (`[kOutHeaders]`, `[kHeaders]`, `[kSocket]`, ...): node
  shows them (`util.inspect(res)`, Next and Express read `res._header`, `req.rawHeaders`,
  `res[kOutHeaders]` through `getHeaders`). Go reaches them through PropKeys.
- **Per-request work is Go calling Go.** The parser calls the module's own callbacks directly unless
  JavaScript replaced them, as net's handle calls onconnection.
- **NODE_DEBUG=http works from Go** (builtin.Debuglog).

## Steps (each: narrow tests + fixtures recorded from node 23.11.1, Next smoke, Mac A/B)

0. Fixtures first, on today's JavaScript: the server's request and response API (IncomingMessage's
   fields, headers, headersDistinct, trailers, rawHeaders; ServerResponse's setHeader / getHeader /
   getHeaders / appendHeader / removeHeader / writeHead forms, statusMessage, sendDate, chunked and
   fixed-length bodies, flushHeaders, writeContinue / writeProcessing / writeEarlyHints, addTrailers,
   strictContentLength, the validation errors), the events and their order, NODE_DEBUG=http's lines,
   and util.inspect of a request and a response.
1. _http_common and _http_incoming in Go: IncomingMessage, the parser callbacks, the parser pool,
   freeParser, the header checks.
2. OutgoingMessage (_http_outgoing) in Go.
3. ServerResponse and Server (_http_server) in Go.
4. ClientRequest (_http_client) and Agent (_http_agent) in Go.
5. The module (http.js, internal/http.js, freelist) in Go; lib/ deleted.

## Progress

- Steps 0 and 1 are on main (022bd7867, 12-12). An IncomingMessage clones an ObjectTemplate
  boilerplate (js: Template::Set, docs/81 section 5) rather than defining its 26 properties, and
  readMember's chain cache keeps two pairs a set (two receivers' lookups of one key no longer evict
  each other). The template took 26K instructions off a plain-server request (1.222M to 1.196M on
  .12). Against main: Mac (arm64, Next, 4 rounds)
  instructions +0.5%, cycles -0.5%; .12 (amd64) Next +1.0% instructions, plain server +2.1%. Left
  for the next steps: the headers view build, _dump, the parser's allocation, destroy.
- The Go functions that call into JavaScript run in node's frames (js.Runtime.InFrame), so a
  listener or callback sees node's stack trace (http and stream testdata/frames.js).
- Step 2 is on main (12-12): OutgoingMessage, its prototype, validateHeaderName,
  validateHeaderValue and parseUniqueHeadersOption are Go (nodejs/http/outgoing*.go); the header
  block is built in a Go buffer. `OutgoingMessage.call(this)` from `new ServerResponse` gives the
  receiver its 39 fields, EventEmitter's first, in one pass (ObjectTemplate.Configure, docs/81
  section 5) before `Stream.call(this)` sets EventEmitter's, rather than 38 assignments. Runtime
  pieces it added: js.Runtime.Concat and UTF8Length, ForOfAt, OwnPropertyNames reading an
  ordinary object's entry flags instead of building a descriptor per key, and the template's
  Configure. Cost on .12: a ServerResponse's construction 62K instructions in JavaScript, 55K in
  Go (mb.js); the plain server +5.2% instructions per request (1.200M to 1.263M), +4.4% cycles;
  Next +2% instructions (within its noise). Mac (arm64, Next, 3 rounds): instructions +0.7%,
  cycles -0.4%. What is left is the per-operation cost of Go reading node's state through the API:
  end() and _writeRaw read the socket's `destroyed` and `writable` accessors and call its cork,
  uncork and write methods, each a lookup up the prototype chain and a call, where the JIT's inline
  caches made them nearly free. A two-entry PropKey hint was tried and cost 2% on the plain server
  (a second probe on every miss); it is not in.
- Step 3 (12-12): _http_server is Go (nodejs/http/server*.go): ServerResponse, Server, the connection
  listener, the parser's and the socket's callbacks, STATUS_CODES; lib/_http_server.js is gone. A
  connection's state is an object whose internal fields hold what node's `state` object holds, a
  private value of its socket; the listeners and parser callbacks every connection shares are
  single functions that find it from their receiver (the socket, or the parser through its socket),
  where node binds nine functions per connection. A response parserOnIncoming makes is born from a
  template of its 44 fields (the message's 39, ServerResponse's 3, `_maxRequestsPerSocket` and the
  unique headers' symbol) by ObjectTemplate.Configure, with EventEmitter's four fields given in the
  template rather than set by `Stream.call(this)` (20K instructions): 44K against 55K for
  `new ServerResponse` in JavaScript. Hooks that need to see node's order (a subscriber to
  'http.server.response.created', an observer of 'http', tracing, a subclass of ServerResponse) get
  the constructor's own sequence. The diagnostics channels' `hasSubscribers` is a prototype
  comparison for a channel with no subscriber (a getter replaced on Channel.prototype is not
  consulted), and the http observers' count is read where internal/perf/observe reads it. Frames:
  every call that may run JavaScript or throw is in the frame node's function has at node's position
  (server_sites.go; testdata/server_frames.js and server_edges.js are the recordings).
  Cost on .12 (plain server, 3 rounds): 1.266M instructions per request on main and 1.272M here
  (+0.5%), 2.065M cycles and 1.925M (-6.8%), 7% more requests per second; Next (4000 requests, 3
  rounds) 26.19M and 26.16M instructions, -1.1% cycles. Each Go-API operation costs 200-900
  instructions where the JIT's inline caches cost 5-10, so the cuts were in the number of
  operations: the first port was +8% (1.36M); a template of 44 fields instantiated whole cost 86K
  (its keys made again each time; Configure keeps them), `Stream.call(this)` 20K, a
  `hasSubscribers` getter read 2K each, and the nine functions bound per connection 17K.

- Step 4, part 1 (12-12, branch h85-agent): _http_agent is Go (nodejs/http/agent.go): Agent, its prototype,
  defaultMaxSockets and globalAgent. An agent's requests, sockets and freeSockets stay own properties,
  as ClientRequest (still JavaScript) and https's Agent read and write them; the 'free' listener,
  installListeners' four listeners, the keylog listener and the callbacks node makes per call are
  function templates (js.FunctionTemplate) carrying their state in the arena. A socket's methods,
  getName, reuseSocket, removeSocket, createSocket and keepSocketAlive are called through the
  property, as node does, or as Go bodies while the prototype's method is still there. Fixtures
  recorded from node: agent_api.js (options, getName, the pool driven with stand-in requests and
  sockets) and agent_frames.js (node's frames at every call). Known gap: the frames EventEmitter's
  own Go addListener leaves out (`_addListener`, `addListener` under a 'newListener' listener) are
  not Agent's. Cost on .12, instructions: plain server 1.254M to 1.264M per request (noise), Next
  26.32M to 26.15M, and an http client doing sequential http.get against a local server in the same
  process (the agent's own work only) +6% with keepAlive (1.61M to 1.71M per request) and +4.5%
  without (2.89M to 3.02M). The agent's operations cost 3 to 5 times their JavaScript: addRequest
  reusing a free socket is 14K instructions in JavaScript and 74K in Go, the 'free' listener 43K and
  90K. A third of addRequest is `{ ...options, ...this.options }`: CopyDataProperties through the Go
  API takes the generic opSpread path (1.2K per property) where the JIT has a spread kernel
  (HandObjSpread), and a socket's `writable` and `destroyed` accessors cost 2.5K each from Go. What
  is left to cut is those two: a fast spread for plain objects behind js.Value.CopyDataProperties,
  and Go-side reads of a stream's destroyed and writable state.
- Step 4, part 1 review (12-12): fixed `freeLen >= this.maxFreeSockets` for a maxFreeSockets that is
  no number (false in JavaScript, so the socket is kept), removeSocket's two debug lines, createSocket's
  once wrapper (length 0, its node:internal/util frame, no result of the callback on success), the
  callee V8 names in "req.onSocket is not a function" and the like, and the frames of getName(null),
  reuseSocket without a request and freeSocketErrorListener without an error. agent_debug.js records
  the NODE_DEBUG=http lines. Cost after it, instructions per request on .12, main against the branch:
  client with keepAlive 1.61M to 1.70M, without 2.91M to 3.04M, plain server and Next flat.

- Step 4, ClientRequest (_http_client) is Go (nodejs/http/client*.go, 12-12; _http_agent stays
  JavaScript and is read through its properties, as node reads it): the constructor with its option
  checks and errors, the URL/options merge, `_deferToConnect`, abort / destroy, onSocket and its
  tick, the timeout methods, `_implicitHeader`, the parser's `onIncoming` for a response and the
  socket listeners (data, end, error, close, drain, timeout), responseOnEnd / responseKeepAlive,
  upgrade and CONNECT. A request's fields come from an ObjectTemplate (OutgoingMessage's, then the
  client's, one template with and one without `timeout`, as node adds the key only when it is
  given), the ones the constructor learns later set once. A request with a signal gets only the
  fields before `method` from its template and the rest one by one after addAbortSignal, as node
  has them: an aborted signal destroys the request there (its kError key comes before `method`),
  and finished() adds an 'aborted' listener to a request whose `aborted` is already a boolean.
  Cuts that made it no worse than the
  JavaScript: `req.socket` is read as `this[kSocket]` in Go rather than through OutgoingMessage's
  accessor (2.5K instructions each, a dozen a request); `hasSubscribers` is not asked of a channel
  that still has the inactive channel prototype (a constant getter); the several `on` or
  `removeListener` calls of one function look the method up once; `isURL` is a Go function.
  Client process on .12 (hcli.js, sequential http.request to a plain server, 5000 requests,
  base = main): keepAlive off 1.77M to 1.71M instructions per request (-3%, noisy), cycles -5%;
  keepAlive on 1.012M to 1.023M (+1%), cycles -2%. Plain server and Next unchanged (1.26M and
  26.2M instructions per request). Two net bugs found, not fixed here and present on main: a
  socket destroyed while it connects leaves its ConnectWrap active (the process then never
  exits), and an exception thrown by a 'data' listener stops the socket from being read again.
- Step 5 (12-12): http.js, internal/http.js and internal/freelist.js are Go (nodejs/http/http.go,
  ihttp.go, freelist.go) and nodejs/http/lib/ is deleted: the builtin loader loads no http JavaScript.
  http's exports are in node's key order, createServer / request / get / setMaxIdleHTTPParsers run in
  the frames node's functions have (node:http:63, 102, 113, 114, 142), METHODS is the sorted
  parser method list, and maxHeaderSize, globalAgent (its setter writes _http_agent's export) and
  WebSocket / CloseEvent / MessageEvent are the accessors node defines. internal/http keeps the Date
  header's once-a-second cache in Go, and OutgoingMessage reads it without a JS call; the parsers'
  FreeList is a class whose alloc and free the server and client call as Go bodies (goutil.HostFn).
  testdata/http_module.js records the module's keys, descriptors, errors and frames from node.
  WebSocket and its two events still need internal/deps/undici/undici, which warp has no module for
  (as before this step).
- Steps 3, 4 and 5 together (12-12, merged on h85-s5), .12, base main 8b2d14177: plain server (3
  rounds) 1.263M to 1.281M instructions per request (+1.4%), 2.144M to 2.026M cycles (-5.5%); Next
  (2 rounds) 26.16M to 26.13M instructions (flat), 52.4M to 51.1M cycles (-2.5%), `/` 200 with 4172
  bytes on both. The client side is still slower than the JavaScript it replaced (docs above: an
  agent's addRequest and a socket's accessor reads); the cuts left are a fast spread for plain
  objects behind CopyDataProperties and Go-side reads of a stream's destroyed and writable state.
- Review of steps 3-5 (12-13). The merge had moved ClientRequest onto the server branch's
  fieldValues, which put a request's field values on the heap again (two slices per request); they
  are on a stack buffer again. The server and client called isTraceHTTPEnabled through JS twice
  per request each; they read the flag in Go. Frames and reads made to match node, each recorded
  in testdata/freelist.js (new) or http_module.js: FreeList's constructor, alloc and free run in
  their frames and read this.list twice as node does; createServer / request / get show "new"
  frames under new; setMaxIdleHTTPParsers' store and the globalAgent accessors have their frames;
  utcDate's refresh runs in cache() / utcDate() under _storeHeader's site (seen by a patched
  Date.prototype.toUTCString); freeParser's parsers.free call and the client's six freeParser
  calls have theirs. .12 against main (warp-g5): plain server (3 rounds) 1.265M to 1.282M
  instructions per request (+1.3%), 2.077M to 2.000M cycles (-3.7%); Next (2 rounds) 26.31M to
  26.13M instructions (-0.7%), cycles flat (50.6M to 50.9M), `/` 200 with 4172 bytes on both.
- The two cuts step 4 named (12-13/14). Go's reads of a field-test getter (a stream's destroyed,
  writable and the other flags, js.FastFieldTest) answer with no call where the kernel would
  (b418ac302): the plain server and Next are flat on .12 (1.258M to 1.261M and 25.76M to 25.74M
  instructions a request, noise), the reads being the client's. Go's CopyDataProperties runs the
  spread kernel a literal's spread runs (aff6ee2f8): the client loop on .12, 3 rounds, 1.694M to
  1.683M instructions a request with keepAlive (-0.6%) and 2.941M to 2.898M without (-1.5%),
  every round lower. What is left of the gap is the count of API operations a request: docs/86.
- Close-out (12-14), main eb214016b against node 23.11.1 on .12 (JIT against JIT, vsnode.sh, 3
  rounds): the plain server 1.203M to 1.208M instructions a request against node's 148K (8.1
  times), 1.83M to 1.89M cycles against 371K to 376K, 932 to 974 requests a second against 3,483
  to 3,713; Next 24.13M to 24.30M instructions against 16.92M to 17.03M (1.43 times), 48.6M to
  49.4M cycles against 32.1M to 32.4M, 40.7 to 40.8 requests a second against 69.3 to 70.1, `/`
  200 with 4172 bytes on both. Since step 5 (12-12): the plain server 1.263M to 1.205M (-4.6%),
  Next 26.16M to 24.23M (-7.4%). The full batteries pass on eb214016b.
