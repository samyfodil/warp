// Package web installs the web-platform globals node has, from node's own lib run by
// nodejs/internal/builtin, as node's bootstrap/web/exposed-wildcard.js and
// exposed-window-or-worker.js expose them: each loaded on first use. (navigator is pre-execution's,
// internal/process/pre_execution.)
package web

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/eventloop"
	"github.com/samyfodil/warp/nodejs/fetch"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

type kind int

const (
	// iface is exposeLazyInterfaces: not enumerable, a data property once read or set.
	iface kind = iota
	// property is defineLazyProperties: as an interface, enumerable.
	property
	// attribute is defineReplaceableLazyAttribute: an enumerable accessor whose setter replaces
	// the value it returns.
	attribute
	// operation is defineOperation of a function of the event loop's (eventloop.DefineGlobals).
	operation
)

type global struct {
	id   string
	kind kind
	keys []string
}

var globals = []global{
	{"internal/abort_controller", iface, []string{"AbortController", "AbortSignal"}},
	{"internal/event_target", iface, []string{"EventTarget", "Event", "CustomEvent"}},
	{"internal/per_context/domexception", iface, []string{"DOMException"}},
	{"internal/encoding", iface, []string{"TextEncoder", "TextDecoder"}},
	{"internal/webstreams/transformstream", iface, []string{"TransformStream", "TransformStreamDefaultController"}},
	{"internal/webstreams/writablestream", iface, []string{"WritableStream", "WritableStreamDefaultController",
		"WritableStreamDefaultWriter"}},
	{"internal/webstreams/readablestream", iface, []string{"ReadableStream", "ReadableStreamDefaultReader",
		"ReadableStreamBYOBReader", "ReadableStreamBYOBRequest", "ReadableByteStreamController",
		"ReadableStreamDefaultController"}},
	{"internal/webstreams/queuingstrategies", iface, []string{"ByteLengthQueuingStrategy", "CountQueuingStrategy"}},
	{"internal/encoding", iface, []string{"TextEncoderStream", "TextDecoderStream"}},
	{"internal/webstreams/compression", iface, []string{"CompressionStream", "DecompressionStream"}},
	{"", operation, []string{"clearInterval", "clearTimeout", "setInterval", "setTimeout", "queueMicrotask"}},
	{"internal/worker/js_transferable", property, []string{"structuredClone"}},
	{"buffer", property, []string{"atob", "btoa"}},
	{"internal/worker/io", iface, []string{"BroadcastChannel", "MessageChannel", "MessagePort"}},
	{"internal/blob", iface, []string{"Blob"}},
	{"internal/file", iface, []string{"File"}},
	{"perf_hooks", iface, []string{"Performance", "PerformanceEntry", "PerformanceMark", "PerformanceMeasure",
		"PerformanceObserver", "PerformanceObserverEntryList", "PerformanceResourceTiming"}},
	{"perf_hooks", attribute, []string{"performance"}},
	{"internal/fetch", iface, []string{"FormData", "Headers", "Request", "Response", "MessageEvent"}},
	{"internal/crypto/webcrypto", iface, []string{"Crypto", "CryptoKey", "SubtleCrypto"}},
}

// Enable defines the globals on r's global object as node defines them, and global, the global
// object's own name for itself (bootstrap/node.js's setupGlobalProxy), with the immediate timers
// bootstrap/node.js defines after it.
func Enable(r *js.Runtime) error {
	g, err := r.GlobalObject()
	if err != nil {
		return err
	}
	tag, err := r.Symbol("toStringTag")
	if err != nil {
		return err
	}
	name, err := r.ToValue("global")
	if err != nil {
		return err
	}
	if err := g.DefineDataProperty(tag, name, false, false, true); err != nil {
		return err
	}
	if err := g.Set("global", g); err != nil {
		return err
	}
	if err := eventloop.DefineGlobals(r, "clearImmediate", "setImmediate"); err != nil {
		return err
	}
	for _, e := range globals {
		if e.kind == operation {
			if err := eventloop.DefineGlobals(r, e.keys...); err != nil {
				return err
			}
			continue
		}
		for _, key := range e.keys {
			if err := define(r, g, e, key); err != nil {
				return err
			}
		}
	}
	f, err := fetch.Fetch(r)
	if err != nil {
		return err
	}
	if err := g.DefineDataProperty("fetch", f, true, true, true); err != nil {
		return err
	}
	return nil
}

func define(r *js.Runtime, g js.Value, e global, key string) error {
	enumerable := e.kind != iface
	if e.kind == iface || e.kind == property { // node's defineLazyProperties: a lazy data property
		return g.SetLazyDataProperty(key, func() (js.Value, error) {
			mod, err := builtin.Require(r, e.id)
			if err != nil {
				return js.Value{}, err
			}
			return mod.Get(key)
		}, enumerable)
	}
	// node's defineReplaceableLazyAttribute: plain functions named "get key" and "set key" whose first
	// read loads the value, native builtins that answer it from then on with no call.
	get, set, err := r.NewValueAccessor(js.ValueAccessor{GetName: "get " + key, SetName: "set " + key, Plain: true,
		Load: func(js.FunctionCall) (js.Value, error) {
			mod, err := builtin.Require(r, e.id)
			if err != nil {
				return js.Value{}, err
			}
			return mod.Get(key)
		}})
	if err != nil {
		return err
	}
	return g.DefineAccessorProperty(key, get, set, enumerable, true)
}
