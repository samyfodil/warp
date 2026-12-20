// Package node is warp's node layer put together: it links every core module (node's own lib over
// bindings written in Go), and Enable gives a Runtime the globals node has. A program runs on an
// event loop with them, through node's loaders (eventloop.RunMain), as `warp node` runs it.
package node

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/buffer"
	"github.com/samyfodil/warp/nodejs/console"
	"github.com/samyfodil/warp/nodejs/crypto"
	"github.com/samyfodil/warp/nodejs/internal/nodeutil"
	"github.com/samyfodil/warp/nodejs/process"
	"github.com/samyfodil/warp/nodejs/url"
	"github.com/samyfodil/warp/nodejs/wasm"
	"github.com/samyfodil/warp/nodejs/web"
	"github.com/samyfodil/warp/nodejs/worker"

	// Core modules register themselves, and their bindings, in their init.
	_ "github.com/samyfodil/warp/nodejs/assert"
	_ "github.com/samyfodil/warp/nodejs/blob"
	_ "github.com/samyfodil/warp/nodejs/child_process"
	_ "github.com/samyfodil/warp/nodejs/encoding"
	_ "github.com/samyfodil/warp/nodejs/events"
	_ "github.com/samyfodil/warp/nodejs/eventtarget"
	_ "github.com/samyfodil/warp/nodejs/fetch"
	_ "github.com/samyfodil/warp/nodejs/fs"
	_ "github.com/samyfodil/warp/nodejs/http"
	_ "github.com/samyfodil/warp/nodejs/messaging"
	_ "github.com/samyfodil/warp/nodejs/modules"
	_ "github.com/samyfodil/warp/nodejs/net"
	_ "github.com/samyfodil/warp/nodejs/os"
	_ "github.com/samyfodil/warp/nodejs/path"
	_ "github.com/samyfodil/warp/nodejs/perf"
	_ "github.com/samyfodil/warp/nodejs/punycode"
	_ "github.com/samyfodil/warp/nodejs/querystring"
	_ "github.com/samyfodil/warp/nodejs/readline"
	_ "github.com/samyfodil/warp/nodejs/sourcemap"
	_ "github.com/samyfodil/warp/nodejs/stream"
	_ "github.com/samyfodil/warp/nodejs/string_decoder"
	_ "github.com/samyfodil/warp/nodejs/tls"
	_ "github.com/samyfodil/warp/nodejs/util"
	_ "github.com/samyfodil/warp/nodejs/v8"
	_ "github.com/samyfodil/warp/nodejs/vm"
	_ "github.com/samyfodil/warp/nodejs/webstreams"
	_ "github.com/samyfodil/warp/nodejs/zlib"
)

func init() {
	// A worker's Runtime gets node's globals as the main one does.
	worker.SetEnable(Enable)
}

// Enable gives r the globals node has: process, console, WebAssembly, Buffer, URL and URLSearchParams, the web platform's
// (EventTarget, AbortController, TextEncoder, performance, ...) and crypto (the Web Crypto API).
func Enable(r *js.Runtime) error {
	for _, enable := range []func(*js.Runtime) error{nodeutil.Capture, process.Enable, console.Enable, buffer.Enable, url.Enable, web.Enable, crypto.Enable, wasm.Enable} {
		if err := enable(r); err != nil {
			return err
		}
	}
	// node has no global require: a CommonJS module gets its own, an ES module none.
	g, err := r.GlobalObject()
	if err != nil {
		return err
	}
	return g.Delete("require")
}

// EngineFeaturesOff are the language features node v23.11.1's V8 (12.4) does not ship, which a
// Runtime that runs as node is made without, its own pow among them.
const EngineFeaturesOff = js.FeatureTemporal | js.FeatureShadowRealm | js.FeatureExplicitResourceManagement |
	js.FeatureFloat16Array | js.FeatureErrorIsError | js.FeatureAtomicsPause | js.FeatureIteratorSequencing |
	js.FeatureJointIteration | js.FeatureMathSumPrecise | js.FeaturePromiseAllKeyed | js.FeatureRegExpEscape |
	js.FeatureUint8ArrayBase64 | js.FeatureImmutableArrayBuffer | js.FeatureUpsert | js.FeatureIntlLocaleInfoFunctions |
	js.FeatureIntlLocaleVariants | js.FeatureErrorStackAccessor | js.FeatureStdMathPow

// EngineOptions are the options js.New takes for a Runtime that runs as node: the language of
// node's V8.
func EngineOptions() []js.Option { return []js.Option{js.WithoutFeatures(EngineFeaturesOff)} }
