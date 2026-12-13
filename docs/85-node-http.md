# 85. node's http in Go

Status: in progress (12-12). Follows docs/84 (net in Go), under the decision that warp's node API is
Go behind the host interface (11-07). node v23.11.1 stays the oracle.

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
