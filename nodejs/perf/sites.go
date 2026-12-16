package perf

import "github.com/samyfodil/warp/js"

const (
	entryScript   = "node:internal/perf/performance_entry"
	observeScript = "node:internal/perf/observe"
)

// sites are the positions in node's lib (v23.11.1) where the frames of its functions stand when they
// throw or call out. A named call stands at the name, a keyed one at its `(`, a named read at the
// name, a keyed one at its `[`, an optional one at its `?.`.
type sites struct {
	newEntry, newNodeEntry, entryName, entryType, entryStart, entryDuration js.FrameSite
	entryToJSON, isEntry, nodeDetail, nodeToJSON                             js.FrameSite
	entryInspect                                                             inspectSites
	entryCtorRead, entryNameRead, entryToJSONCall                            js.FrameSite

	immediate, sorterFirst, sorterSecond, newList, listSort                       js.FrameSite
	getEntries, getEntriesSlice, byType, byTypeMissing, byTypeString, byTypeCall   js.FrameSite
	byTypeRead, byName, byNameMissing, byNameString, byNameTyped, byNameTypedName js.FrameSite
	byNameTypedType, byNameCall, byNameRead                                       js.FrameSite
	listInspect                                                                   inspectSites
	listBufferRead                                                                js.FrameSite

	newObserver, observeValidate, observeSpread, observeMissing, observeBoth, observeType js.FrameSite
	observeToMultiple, observeToSingle, observeNotArray, observeLength, observeIncludes   js.FrameSite
	observeAdd, observeIncrement, observeBuffered, observeDisconnect, disconnect         js.FrameSite
	takeRecords, maybeBuffer, maybeBufferRead, dispatchNew, dispatchTake                 js.FrameSite
	dispatchCallback, dispatchCall2                                                      js.FrameSite
	observerInspect                                                                      inspectSites
	observerInspectTypes                                                                 js.FrameSite

	enqueueCheck, enqueueCall, bufferRead, bufferWarning, bufferEmit, limitCompare js.FrameSite
	bufferFullCall, limitSubtract, clearMark, clearMarkRead, clearMeasure          js.FrameSite
	clearMeasureRead, clearResource, clearResourceRead, filterName, filterNameRead js.FrameSite
	filterSort, callbackEnqueue, callbackKeys, callbackRead, callbackDefine        js.FrameSite
	callbackDeprecateGet, callbackDeprecateSet, callbackGet, callbackSet           js.FrameSite
	startSet, startSpread, startNow, stopRead, stopStart, stopName, stopType       js.FrameSite
	stopNow, stopDetail, stopContextDetail, stopCreate, stopEnqueue                js.FrameSite
}

func newSites(r *js.Runtime) sites {
	e := func(fn string, line, column int) js.FrameSite { return r.FrameSite(fn, entryScript, line, column) }
	o := func(fn string, line, column int) js.FrameSite { return r.FrameSite(fn, observeScript, line, column) }
	const inspect = "[nodejs.util.inspect.custom]"
	inspectAt := func(at func(string, int, int) js.FrameSite, depth, spread, call int, callCol int) inspectSites {
		return inspectSites{
			fn: at(inspect, depth, 9), depth: at(inspect, depth, 9), spread: at(inspect, spread, 7),
			readDepth: at(inspect, spread+1, 22), minusDepth: at(inspect, spread+1, 53), call: at(inspect, call, callCol),
		}
	}
	return sites{
		newEntry: r.ConstructFrameSite("PerformanceEntry", entryScript, 42, 13), newNodeEntry: r.ConstructFrameSite("PerformanceNodeEntry", entryScript, 107, 1),
		entryName: e("get name", 52, 5), entryType: e("get entryType", 57, 5), entryStart: e("get startTime", 62, 5),
		entryDuration: e("get duration", 67, 5), entryToJSON: e("toJSON", 83, 5), isEntry: e("isPerformanceEntry", 64, 13),
		nodeDetail: e("get detail", 109, 5), nodeToJSON: e("toJSON", 114, 5),
		entryInspect:  inspectAt(e, 72, 75, 79, 40),
		entryCtorRead: e(inspect, 79, 20), entryNameRead: e(inspect, 79, 32), entryToJSONCall: e(inspect, 79, 53),

		immediate:   o("", 130, 25),
		sorterFirst: o("performanceObserverSorter", 175, 16), sorterSecond: o("performanceObserverSorter", 175, 35),
		newList:  r.ConstructFrameSite("PerformanceObserverEntryList", observeScript, 181, 13),
		listSort: r.ConstructFrameSite("PerformanceObserverEntryList", observeScript, 184, 21),
		getEntries: o("getEntries", 188, 5), getEntriesSlice: o("getEntries", 189, 12),
		byType: o("getEntriesByType", 193, 5), byTypeMissing: o("getEntriesByType", 195, 13),
		byTypeString: o("getEntriesByType", 197, 12), byTypeCall: o("getEntriesByType", 198, 12), byTypeRead: o("", 200, 24),
		byName: o("getEntriesByName", 204, 5), byNameMissing: o("getEntriesByName", 206, 13),
		byNameString: o("getEntriesByName", 208, 12), byNameTyped: o("getEntriesByName", 210, 14),
		byNameTypedName: o("", 212, 26), byNameTypedType: o("", 212, 49),
		byNameCall: o("getEntriesByName", 214, 12), byNameRead: o("", 216, 24),
		listInspect: inspectAt(o, 220, 223, 227, 44), listBufferRead: o(inspect, 227, 56),

		newObserver: r.ConstructFrameSite("PerformanceObserver", observeScript, 250, 5),
		observeValidate: o("observe", 255, 5), observeSpread: o("observe", 260, 11), observeMissing: o("observe", 262, 13),
		observeBoth: o("observe", 264, 13), observeType: o("observe", 269, 18), observeToMultiple: o("observe", 276, 17),
		observeToSingle: o("observe", 282, 17), observeNotArray: o("observe", 290, 15),
		observeLength: o("observe", 297, 38), observeIncludes: o("observe", 298, 68),
		observeAdd: o("observe", 299, 42), observeIncrement: o("observe", 300, 49), observeBuffered: o("observe", 309, 25),
		observeDisconnect: o("observe", 320, 12),
		disconnect: o("disconnect", 324, 39), takeRecords: o("takeRecords", 333, 23),
		maybeBuffer: o("[kMaybeBuffer]", 343, 15), maybeBufferRead: o("[kMaybeBuffer]", 343, 37),
		dispatchNew: o("[kDispatch]", 352, 23), dispatchTake: o("[kDispatch]", 352, 73),
		dispatchCallback: o("[kDispatch]", 354, 10), dispatchCall2: o("[kDispatch]", 354, 19),
		observerInspect: inspectAt(o, 358, 361, 365, 35), observerInspectTypes: o(inspect, 368, 34),

		enqueueCheck: o("enqueue", 393, 11), enqueueCall: o("enqueue", 396, 22),
		bufferRead: o("bufferUserTiming", 404, 27), bufferWarning: o("bufferUserTiming", 422, 15),
		bufferEmit: o("bufferUserTiming", 430, 13), limitCompare: o("bufferResourceTiming", 442, 35),
		bufferFullCall: o("", 452, 9), limitSubtract: o("", 456, 49),
		clearMark: o("clearEntriesFromBuffer", 494, 12), clearMarkRead: o("", 494, 67),
		clearMeasure: o("clearEntriesFromBuffer", 497, 12), clearMeasureRead: o("", 497, 70),
		clearResource: o("clearEntriesFromBuffer", 500, 12), clearResourceRead: o("", 500, 72),
		filterName: o("filterBufferMapByNameAndType", 522, 18), filterNameRead: o("", 522, 70),
		filterSort:      o("filterBufferMapByNameAndType", 527, 10),
		callbackEnqueue: o("observerCallback", 565, 3), callbackKeys: o("observerCallback", 546, 24),
		callbackRead: o("observerCallback", 550, 41), callbackDefine: o("observerCallback", 562, 5),
		callbackDeprecateGet: o("observerCallback", 554, 14), callbackDeprecateSet: o("observerCallback", 557, 14),
		callbackGet: o("", 555, 43), callbackSet: o("", 558, 36),
		startSet: o("startPerf", 577, 15), startSpread: o("startPerf", 578, 5), startNow: o("startPerf", 579, 16),
		stopRead: o("stopPerf", 584, 21), stopStart: o("stopPerf", 588, 25), stopName: o("stopPerf", 590, 9),
		stopType: o("stopPerf", 591, 9), stopNow: o("stopPerf", 593, 5), stopDetail: o("stopPerf", 594, 14),
		stopContextDetail: o("stopPerf", 594, 33), stopCreate: o("stopPerf", 589, 17), stopEnqueue: o("stopPerf", 596, 3),
	}
}
