package builtin

import "github.com/samyfodil/warp/js"

// The frames diagnostics_channel's functions show in a stack trace: each runs the calls node's
// function makes in the frame that function shows there, at the line and column of node v23.11.1's
// lib/diagnostics_channel.js. An arrow node passes along or calls plainly shows no name ("" here).

// dcs is a call, or a throw, of one of node's diagnostics_channel functions.
type dcs int

const (
	dcsStoreTransform dcs = iota
	dcsStoreNext
	dcsStoreRun
	dcsSubscribeValidate
	dcsPublishCall
	dcsRunPublish
	dcsRunApply
	dcsRunStoresRun
	dcsSubscribeActivate
	dcsBindStoreActivate
	dcsIdleRunStores
	dcsChannelThrow
	dcsSubscribeChannel
	dcsSubscribeCall
	dcsUnsubscribeChannel
	dcsUnsubscribeCall
	dcsAssertThrow
	dcsFromChannel
	dcsFromGet
	dcsFromAssert
	dcsFromThrow
	dcsTracingFrom
	dcsTracingChannel
	dcsSubHandler
	dcsSubThis
	dcsSubHandlerArg
	dcsSubCall
	dcsUnsubHandler
	dcsUnsubThis
	dcsUnsubHandlerArg
	dcsUnsubCall
	dcsTraceSyncApply
	dcsTraceSyncRunStores
	dcsTraceSyncBodyApply
	dcsTraceSyncResult
	dcsTraceSyncErrorSet
	dcsTraceSyncErrorPublish
	dcsTraceSyncEnd
	dcsTracePromiseApply
	dcsRejectErrorSet
	dcsRejectErrorPublish
	dcsRejectAsyncStart
	dcsRejectAsyncEnd
	dcsRejectPromise
	dcsResolveResult
	dcsResolveAsyncStart
	dcsResolveAsyncEnd
	dcsTracePromiseRunStores
	dcsTracePromiseBodyApply
	dcsTracePromiseInstanceOf
	dcsTracePromiseResolve
	dcsTracePromiseThen
	dcsTracePromiseErrorSet
	dcsTracePromiseErrorPublish
	dcsTracePromiseEnd
	dcsTraceCallbackApply
	dcsWrappedErrorSet
	dcsWrappedErrorPublish
	dcsWrappedResult
	dcsWrappedRunStores
	dcsWrappedBodyApply
	dcsWrappedBodyEnd
	dcsTraceCallbackValidate
	dcsTraceCallbackRunStores
	dcsTraceCallbackBodyApply
	dcsTraceCallbackErrorSet
	dcsTraceCallbackErrorPublish
	dcsTraceCallbackEnd
	numDcs
)

// dcSites is where each call is made, by which function.
var dcSites = [numDcs]struct {
	name         string
	line, column int
	construct    bool
}{
	dcsStoreTransform:            {"", 86, 17, false},
	dcsStoreNext:                 {"", 91, 14, false},
	dcsStoreRun:                  {"", 94, 18, false},
	dcsSubscribeValidate:         {"subscribe", 101, 5, false},
	dcsPublishCall:               {"publish", 150, 9, false},
	dcsRunPublish:                {"run", 161, 12, false},
	dcsRunApply:                  {"run", 162, 14, false},
	dcsRunStoresRun:              {"runStores", 171, 12, false},
	dcsSubscribeActivate:         {"subscribe", 192, 10, false},
	dcsBindStoreActivate:         {"bindStore", 201, 10, false},
	dcsIdleRunStores:             {"runStores", 215, 12, false},
	dcsChannelThrow:              {"channel", 226, 11, false},
	dcsSubscribeChannel:          {"subscribe", 233, 10, false},
	dcsSubscribeCall:             {"subscribe", 233, 24, false},
	dcsUnsubscribeChannel:        {"unsubscribe", 237, 10, false},
	dcsUnsubscribeCall:           {"unsubscribe", 237, 24, false},
	dcsAssertThrow:               {"assertChannel", 257, 11, false},
	dcsFromChannel:               {"tracingChannelFrom", 263, 12, false},
	dcsFromGet:                   {"tracingChannelFrom", 267, 35, false},
	dcsFromAssert:                {"tracingChannelFrom", 268, 5, false},
	dcsFromThrow:                 {"tracingChannelFrom", 272, 9, false},
	dcsTracingFrom:               {"TracingChannel", 283, 16, true},
	dcsTracingChannel:            {"tracingChannel", 428, 10, false},
	dcsSubHandler:                {"subscribe", 299, 20, false},
	dcsSubThis:                   {"subscribe", 301, 11, false},
	dcsSubHandlerArg:             {"subscribe", 301, 37, false},
	dcsSubCall:                   {"subscribe", 301, 19, false},
	dcsUnsubHandler:              {"unsubscribe", 310, 20, false},
	dcsUnsubThis:                 {"unsubscribe", 312, 16, false},
	dcsUnsubHandlerArg:           {"unsubscribe", 312, 44, false},
	dcsUnsubCall:                 {"unsubscribe", 312, 24, false},
	dcsTraceSyncApply:            {"traceSync", 322, 14, false},
	dcsTraceSyncRunStores:        {"traceSync", 327, 18, false},
	dcsTraceSyncBodyApply:        {"", 329, 24, false},
	dcsTraceSyncResult:           {"", 330, 24, false},
	dcsTraceSyncErrorSet:         {"", 333, 23, false},
	dcsTraceSyncErrorPublish:     {"", 334, 15, false},
	dcsTraceSyncEnd:              {"", 337, 13, false},
	dcsTracePromiseApply:         {"tracePromise", 344, 14, false},
	dcsRejectErrorSet:            {"reject", 350, 21, false},
	dcsRejectErrorPublish:        {"reject", 351, 13, false},
	dcsRejectAsyncStart:          {"reject", 352, 18, false},
	dcsRejectAsyncEnd:            {"reject", 354, 16, false},
	dcsRejectPromise:             {"reject", 355, 12, false},
	dcsResolveResult:             {"resolve", 359, 22, false},
	dcsResolveAsyncStart:         {"resolve", 360, 18, false},
	dcsResolveAsyncEnd:           {"resolve", 362, 16, false},
	dcsTracePromiseRunStores:     {"tracePromise", 366, 18, false},
	dcsTracePromiseBodyApply:     {"", 368, 23, false},
	dcsTracePromiseInstanceOf:    {"", 370, 23, false},
	dcsTracePromiseResolve:       {"", 371, 21, false},
	dcsTracePromiseThen:          {"", 373, 16, false},
	dcsTracePromiseErrorSet:      {"", 375, 23, false},
	dcsTracePromiseErrorPublish:  {"", 376, 15, false},
	dcsTracePromiseEnd:           {"", 379, 13, false},
	dcsTraceCallbackApply:        {"traceCallback", 386, 14, false},
	dcsWrappedErrorSet:           {"wrappedCallback", 393, 23, false},
	dcsWrappedErrorPublish:       {"wrappedCallback", 394, 15, false},
	dcsWrappedResult:             {"wrappedCallback", 396, 24, false},
	dcsWrappedRunStores:          {"wrappedCallback", 400, 18, false},
	dcsWrappedBodyApply:          {"", 402, 18, false},
	dcsWrappedBodyEnd:            {"", 404, 20, false},
	dcsTraceCallbackValidate:     {"traceCallback", 410, 5, false},
	dcsTraceCallbackRunStores:    {"traceCallback", 413, 18, false},
	dcsTraceCallbackBodyApply:    {"", 415, 16, false},
	dcsTraceCallbackErrorSet:     {"", 417, 23, false},
	dcsTraceCallbackErrorPublish: {"", 418, 15, false},
	dcsTraceCallbackEnd:          {"", 421, 13, false},
}

// guardSites are the calls of a trace method's body around fn: fn's, the stores of context.error
// and its publish, and end's publish.
type guardSites struct{ apply, errorSet, errorPublish, end dcs }

var (
	traceSyncGuard     = guardSites{dcsTraceSyncBodyApply, dcsTraceSyncErrorSet, dcsTraceSyncErrorPublish, dcsTraceSyncEnd}
	tracePromiseGuard  = guardSites{dcsTracePromiseBodyApply, dcsTracePromiseErrorSet, dcsTracePromiseErrorPublish, dcsTracePromiseEnd}
	traceCallbackGuard = guardSites{dcsTraceCallbackBodyApply, dcsTraceCallbackErrorSet, dcsTraceCallbackErrorPublish, dcsTraceCallbackEnd}
)

// handlerSites are a TracingChannel's subscribe's or unsubscribe's: handlers[name] tested, this[name]
// read, handlers[name] read as the argument, and the channel's method called.
type handlerSites struct{ handler, this, arg, call dcs }

var (
	subscribeSites   = handlerSites{dcsSubHandler, dcsSubThis, dcsSubHandlerArg, dcsSubCall}
	unsubscribeSites = handlerSites{dcsUnsubHandler, dcsUnsubThis, dcsUnsubHandlerArg, dcsUnsubCall}
)

// site is the frame of the call s, made on first use.
func (m *dcMod) site(s dcs) js.FrameSite {
	if f := m.frames[s]; f != (js.FrameSite{}) {
		return f
	}
	d := dcSites[s]
	f := m.r.FrameSite(d.name, "node:diagnostics_channel", d.line, d.column)
	if d.construct {
		f = m.r.ConstructFrameSite(d.name, "node:diagnostics_channel", d.line, d.column)
	}
	m.frames[s] = f
	return f
}

// in runs fn in the frame of s with receiver this (the zero Value for none); move moves that frame on
// to another call of the same function.
func (m *dcMod) in(s dcs, this js.Value, fn func() error) error {
	return m.r.InFrame(m.site(s), this, fn)
}

func (m *dcMod) inV(s dcs, this js.Value, fn func() (js.Value, error)) (js.Value, error) {
	var v js.Value
	err := m.in(s, this, func() error {
		var err error
		v, err = fn()
		return err
	})
	return v, err
}

func (m *dcMod) move(s dcs) { m.r.MoveFrame(m.site(s)) }
