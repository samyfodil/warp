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
