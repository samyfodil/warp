package web_test

import (
	"testing"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/internal/nodetest"
)

// EventTarget / Event dispatch, AbortController and AbortSignal (abort, timeout, any), DOMException,
// and events.once / addAbortListener over them.
func TestAbort(t *testing.T) { nodetest.Check(t, "testdata/abort.js", nil) }

// The web interfaces and functions on globalThis are lazy data properties, as node's
// defineLazyProperties makes them.
func TestGlobalDescriptors(t *testing.T) { nodetest.Check(t, "testdata/globaldesc.js", nil) }

// internal/per_context/domexception: the DOMException class, against node's global one.
func TestDOMException(t *testing.T) {
	nodetest.Check(t, "testdata/domexception.js", func(r *js.Runtime) error {
		m, err := builtin.Require(r, "internal/per_context/domexception")
		if err != nil {
			return err
		}
		return r.Set("domexceptionModule", m)
	})
}

// internal/navigator: the navigator global and the Navigator class, against node with
// --expose-internals.
func TestNavigator(t *testing.T) {
	nodetest.Check(t, "testdata/navigator.js", func(r *js.Runtime) error {
		m, err := builtin.Require(r, "internal/navigator")
		if err != nil {
			return err
		}
		return r.Set("navigatorModule", m)
	})
}
