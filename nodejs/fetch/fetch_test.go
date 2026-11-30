package fetch_test

import (
	"testing"

	"github.com/samyfodil/warp/nodejs/internal/nodetest"
	_ "github.com/samyfodil/warp/nodejs/node"
)

// Headers, Request, Response and FormData: guards, bodies, cloning, multipart and inspection.
func TestClasses(t *testing.T) { nodetest.Check(t, "testdata/classes.js", nil) }

// fetch against a local node http server: the request headers undici sends, redirects, gzip,
// set-cookie, streamed bodies both ways, abort and connection errors.
func TestFetch(t *testing.T) { nodetest.Check(t, "testdata/fetch.js", nil) }

// MessageEvent: the MessageEventInit conversion and its errors, attributes, initMessageEvent,
// subclassing, dispatch and structuredClone's refusal.
func TestMessageEvent(t *testing.T) { nodetest.Check(t, "testdata/messageevent.js", nil) }
