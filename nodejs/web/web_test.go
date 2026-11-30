package web_test

import (
	"testing"

	"github.com/samyfodil/warp/nodejs/internal/nodetest"
)

// EventTarget / Event dispatch, AbortController and AbortSignal (abort, timeout, any), DOMException,
// and events.once / addAbortListener over them.
func TestAbort(t *testing.T) { nodetest.Check(t, "testdata/abort.js", nil) }

// The web interfaces and functions on globalThis are lazy data properties, as node's
// defineLazyProperties makes them.
func TestGlobalDescriptors(t *testing.T) { nodetest.Check(t, "testdata/globaldesc.js", nil) }
