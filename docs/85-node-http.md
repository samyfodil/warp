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
