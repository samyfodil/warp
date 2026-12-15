package url_test

import (
	"testing"

	"github.com/samyfodil/warp/nodejs/internal/nodetest"
)

// URL and URLSearchParams: their shape, brand checks, parsing, the setters, the link between a URL
// and its searchParams, URLSearchParams' constructors and methods, inspection, object URLs and the
// file-URL and domain helpers.
func TestShape(t *testing.T) { nodetest.Check(t, "testdata/shape.js", nil) }

// The frames of the errors URL's constructor throws and of the conversions it calls out for.
func TestCtorFrames(t *testing.T) { nodetest.Check(t, "testdata/ctor_frames.js", nil) }

// Inspecting URLs with showHidden more than once: the URLContext class is made when the module is.
func TestInspectHidden(t *testing.T) { nodetest.Check(t, "testdata/inspect_hidden.js", nil) }

// The legacy API: url.parse, format, resolve, resolveObject and Url, over the tables of node's own
// tests of it and the inputs they leave out.
func TestLegacy(t *testing.T) { nodetest.Check(t, "testdata/legacy.js", nil) }

// URLPattern: the URL Pattern Standard's tests (WPT's), and the shape and errors of node's class.
func TestPattern(t *testing.T) { nodetest.Check(t, "testdata/pattern.js", nil) }

// Repeated parses of the URL class, which a cache of parsed records answers.
func TestParseCache(t *testing.T) { nodetest.Check(t, "testdata/parsecache.js", nil) }
