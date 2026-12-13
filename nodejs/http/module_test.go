package http_test

import (
	"testing"

	_ "github.com/samyfodil/warp/nodejs/child_process" // cluster, which net requires, requires it
	_ "github.com/samyfodil/warp/nodejs/http"
	"github.com/samyfodil/warp/nodejs/internal/nodetest"
)

// http over loopback: bodies, chunked responses with trailers, more than 32 headers, HEAD and 204,
// 100-continue, a keep-alive agent, a malformed request answered 400, an upgrade.
func TestHTTP(t *testing.T) { nodetest.Check(t, "testdata/http.js", nil) }

// A server's finished requests are collected: sockets, parsers, messages and the gzip streams.
func TestHTTPCollected(t *testing.T) { nodetest.Check(t, "testdata/httpgc.js", nil) }

// IncomingMessage on a server: the prototype, a request's own properties, the header views and
// node's joining rules, the limits, a chunked body's trailers, an unread body dumped, an abort.
func TestIncomingAPI(t *testing.T) { nodetest.Check(t, "testdata/incoming_api.js", nil) }

// ServerResponse and OutgoingMessage: the prototypes, the header API and its errors, writeHead's
// forms, and the bytes each kind of response puts on the wire.
func TestOutgoingAPI(t *testing.T) { nodetest.Check(t, "testdata/outgoing_api.js", nil) }

// _http_common and _http_incoming as modules: exports, the header checks, the parser pool and
// freeParser, an IncomingMessage made by hand, and the header lines' rules on odd values.
func TestCommonAPI(t *testing.T) { nodetest.Check(t, "testdata/common_api.js", nil) }

// The http and events frames node's stack traces show under a request's handlers.
func TestFrames(t *testing.T) { nodetest.Check(t, "testdata/frames.js", nil) }

// _http_outgoing's frames: the errors its methods and validators throw, and the frames around the
// calls it makes of sockets, listeners and a message's own methods.
func TestOutgoingFrames(t *testing.T) { nodetest.Check(t, "testdata/outgoing_frames.js", nil) }

// _http_server's frames: the errors the server's constructor and ServerResponse's methods throw, and
// the frames around the listeners of the server's, the responses' and the sockets' events.
func TestServerFrames(t *testing.T) { nodetest.Check(t, "testdata/server_frames.js", nil) }

// _http_server's edges: the frames of the socket methods a connection overrides and of the response's
// pending data and 'finish', node's comparisons and conversions, and the fields of server-made responses.
func TestServerEdges(t *testing.T) { nodetest.Check(t, "testdata/server_edges.js", nil) }

// _http_agent's exports, options, getName and pool: addRequest, queued and reused sockets, the
// keep-alive hint, close, agentRemove, destroy and keylog, driven with stand-in requests and sockets.
func TestAgentAPI(t *testing.T) { nodetest.Check(t, "testdata/agent_api.js", nil) }

// _http_agent's frames: the errors Agent throws, and the frames around the calls it makes of requests,
// sockets, handles, listeners and its own methods.
func TestAgentFrames(t *testing.T) { nodetest.Check(t, "testdata/agent_frames.js", nil) }

// With NODE_DEBUG=http, an agent's debug lines through its pool's life, in node's order.
func TestAgentDebug(t *testing.T) {
	t.Setenv("NODE_DEBUG", "http")
	nodetest.Check(t, "testdata/agent_debug.js", nil)
}

// ClientRequest: the class, the constructor's option checks and the fields it leaves, the request
// line and Host header, and exchanges over loopback: keep-alive reuse, 1xx, HEAD and 304, abort and
// destroy, timeouts, upgrade and CONNECT, createConnection and errors.
func TestClientAPI(t *testing.T) { nodetest.Check(t, "testdata/client_api.js", nil) }

// _http_client's frames: the errors the constructor and the request's methods throw, and the frames
// around the calls it makes of sockets, parsers and listeners.
func TestClientFrames(t *testing.T) { nodetest.Check(t, "testdata/client_frames.js", nil) }

// ClientRequest details: the keys and listeners of a request with a signal, _deferToConnect's
// result and frames, the stream a destroyed request waits on, and the frames of 'prefinish' and of
// a destroyed request's 'error' and 'close'.
func TestClientDetails(t *testing.T) { nodetest.Check(t, "testdata/client_details.js", nil) }

// lib/http.js: the module's keys and accessors, createServer, request, get and setMaxIdleHTTPParsers
// with the frames of their own, METHODS, maxHeaderSize and globalAgent.
func TestHTTPModule(t *testing.T) { nodetest.Check(t, "testdata/http_module.js", nil) }

// internal/freelist's FreeList, through _http_common's pool: the class, a list's fields, alloc and
// free in node's order of reads and calls, and their frames, the server's and the client's included.
func TestFreeList(t *testing.T) { nodetest.Check(t, "testdata/freelist.js", nil) }
