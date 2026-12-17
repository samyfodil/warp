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
	entryToJSON, isEntry, nodeDetail, nodeToJSON                            js.FrameSite
	entryInspect                                                            inspectSites
	entryCtorRead, entryNameRead, entryToJSONCall                           js.FrameSite

	immediate, sorterFirst, sorterSecond, newList, listSort                       js.FrameSite
	getEntries, getEntriesSlice, byType, byTypeMissing, byTypeString, byTypeCall  js.FrameSite
	byTypeRead, byName, byNameMissing, byNameString, byNameTyped, byNameTypedName js.FrameSite
	byNameTypedType, byNameCall, byNameRead                                       js.FrameSite
	listInspect                                                                   inspectSites
	listBufferRead                                                                js.FrameSite

	newObserver, observeValidate, observeSpread, observeMissing, observeBoth, observeType js.FrameSite
	observeToMultiple, observeToSingle, observeNotArray, observeLength, observeIncludes   js.FrameSite
	observeAdd, observeIncrement, observeBuffered, observeDisconnect, disconnect          js.FrameSite
	takeRecords, maybeBuffer, maybeBufferRead, dispatchNew, dispatchTake                  js.FrameSite
	dispatchCallback, dispatchCall2                                                       js.FrameSite
	observerInspect                                                                       inspectSites
	observerInspectTypes                                                                  js.FrameSite

	enqueueCheck, enqueueCall, bufferRead, bufferWarning, bufferEmit, limitCompare js.FrameSite
	bufferFullCall, limitSubtract, clearMark, clearMarkRead, clearMeasure          js.FrameSite
	clearMeasureRead, clearResource, clearResourceRead, filterName, filterNameRead js.FrameSite
	filterSort, callbackEnqueue, callbackKeys, callbackRead, callbackDefine        js.FrameSite
	callbackDeprecateGet, callbackDeprecateSet, callbackGet, callbackSet           js.FrameSite
	startSet, startSpread, startNow, stopRead, stopStart, stopName, stopType       js.FrameSite
	stopNow, stopDetail, stopContextDetail, stopCreate, stopEnqueue                js.FrameSite

	timingSites
}

func newSites(r *js.Runtime) sites {
	e := func(fn string, line, column int) js.FrameSite { return r.FrameSite(fn, entryScript, line, column) }
	o := func(fn string, line, column int) js.FrameSite { return r.FrameSite(fn, observeScript, line, column) }
	const inspect = "[nodejs.util.inspect.custom]"
	return sites{
		newEntry: r.ConstructFrameSite("PerformanceEntry", entryScript, 42, 13), newNodeEntry: r.ConstructFrameSite("PerformanceNodeEntry", entryScript, 107, 1),
		entryName: e("get name", 52, 5), entryType: e("get entryType", 57, 5), entryStart: e("get startTime", 62, 5),
		entryDuration: e("get duration", 67, 5), entryToJSON: e("toJSON", 83, 5), isEntry: e("isPerformanceEntry", 64, 13),
		nodeDetail: e("get detail", 109, 5), nodeToJSON: e("toJSON", 114, 5),
		entryInspect:  inspectAt(e, 72, 75, 79, 40),
		entryCtorRead: e(inspect, 79, 20), entryNameRead: e(inspect, 79, 32), entryToJSONCall: e(inspect, 79, 53),

		immediate:   o("", 130, 25),
		sorterFirst: o("performanceObserverSorter", 175, 16), sorterSecond: o("performanceObserverSorter", 175, 35),
		newList:    r.ConstructFrameSite("PerformanceObserverEntryList", observeScript, 181, 13),
		listSort:   r.ConstructFrameSite("PerformanceObserverEntryList", observeScript, 184, 21),
		getEntries: o("getEntries", 188, 5), getEntriesSlice: o("getEntries", 189, 12),
		byType: o("getEntriesByType", 193, 5), byTypeMissing: o("getEntriesByType", 195, 13),
		byTypeString: o("getEntriesByType", 197, 12), byTypeCall: o("getEntriesByType", 198, 12), byTypeRead: o("", 200, 24),
		byName: o("getEntriesByName", 204, 5), byNameMissing: o("getEntriesByName", 206, 13),
		byNameString: o("getEntriesByName", 208, 12), byNameTyped: o("getEntriesByName", 210, 14),
		byNameTypedName: o("", 212, 26), byNameTypedType: o("", 212, 49),
		byNameCall: o("getEntriesByName", 214, 12), byNameRead: o("", 216, 24),
		listInspect: inspectAt(o, 220, 223, 227, 44), listBufferRead: o(inspect, 227, 56),

		newObserver:     r.ConstructFrameSite("PerformanceObserver", observeScript, 250, 5),
		observeValidate: o("observe", 255, 5), observeSpread: o("observe", 260, 11), observeMissing: o("observe", 262, 13),
		observeBoth: o("observe", 264, 13), observeType: o("observe", 269, 18), observeToMultiple: o("observe", 276, 17),
		observeToSingle: o("observe", 282, 17), observeNotArray: o("observe", 290, 15),
		observeLength: o("observe", 297, 38), observeIncludes: o("observe", 298, 68),
		observeAdd: o("observe", 299, 42), observeIncrement: o("observe", 300, 49), observeBuffered: o("observe", 309, 25),
		observeDisconnect: o("observe", 320, 12),
		disconnect:        o("disconnect", 324, 39), takeRecords: o("takeRecords", 333, 23),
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

		timingSites: newTimingSites(r),
	}
}

// timingSites are the positions in node's usertiming, nodetiming and performance modules.
type timingSites struct {
	newMark, markMissing, markName, markReadOnly, markOptions, markStartRead, markStart js.FrameSite
	markNegative, markDetailRead, markClone, markSuper, newMeasure, markDetail          js.FrameSite
	measureDetail, markJSONName, markJSONType, markJSONStart, markJSONDuration          js.FrameSite
	measureJSONName, measureJSONType, measureJSONStart, measureJSONDuration             js.FrameSite
	mark, markEnqueue, markBuffer, measureName, measureCalc, measureDetailRead          js.FrameSite
	measureClone, measureEnqueue, measureBuffer, calc, calcStart, calcEnd               js.FrameSite
	calcDuration, calcEndMark, calcAll, calcGetEndMark, calcGetEnd, calcGetStart        js.FrameSite
	calcGetDuration, calcGetOptions, calcGetStart2, calcGetDuration2, getMarkNegative   js.FrameSite
	getMarkString, getMarkNodeTiming, getMarkMissing, clearMarkString                   js.FrameSite
	clearMarkReadOnly                                                                   js.FrameSite

	nodeTimingInspect     inspectSites
	nodeTimingInspectJSON js.FrameSite
	nodeTimingJSON        [9]js.FrameSite

	perfInspect                                                                          inspectSites
	perfInspectNodeTiming, perfInspectTimeOrigin, newPerformance, perfClearMarks         js.FrameSite
	perfClearMarksName, perfClearMarkTimings, perfClearMarksBuffer, perfClearMeasures    js.FrameSite
	perfClearMeasuresName, perfClearMeasuresBuffer, perfClearResources                   js.FrameSite
	perfClearResourcesName, perfClearResourcesBuffer, perfGetEntries, perfGetEntriesCall js.FrameSite
	perfByName, perfByNameMissing, perfByNameName, perfByNameType, perfByNameCall        js.FrameSite
	perfByType, perfByTypeMissing, perfByTypeType, perfByTypeCall, perfMark              js.FrameSite
	perfMarkMissing, perfMarkCall, perfMeasure, perfMeasureMissing, perfMeasureCall      js.FrameSite
	perfNow, perfSetSize, perfSetSizeMissing, perfSetSizeConvert, perfTimeOrigin         js.FrameSite
	perfToJSON, perfToJSONNodeTiming, perfToJSONTimeOrigin, perfToJSONELU, perfFullEvent js.FrameSite
	perfFullDispatch                                                                     js.FrameSite
}

// inspectAt is where a custom inspect of node's usual shape stands: `if (depth < 0)` at line depth,
// `...options` at line spread and its depth read on the next, and inspect called at call, callCol.
func inspectAt(at func(string, int, int) js.FrameSite, depth, spread, call, callCol int) inspectSites {
	const inspect = "[nodejs.util.inspect.custom]"
	return inspectSites{
		fn: at(inspect, depth, 9), depth: at(inspect, depth, 9), spread: at(inspect, spread, 7),
		readDepth: at(inspect, spread+1, 22), minusDepth: at(inspect, spread+1, 53), call: at(inspect, call, callCol),
	}
}

func newTimingSites(r *js.Runtime) timingSites {
	const (
		utScript = "node:internal/perf/usertiming"
		ntScript = "node:internal/perf/nodetiming"
		pfScript = "node:internal/perf/performance"
		inspect  = "[nodejs.util.inspect.custom]"
	)
	u := func(fn string, line, column int) js.FrameSite { return r.FrameSite(fn, utScript, line, column) }
	n := func(fn string, line, column int) js.FrameSite { return r.FrameSite(fn, ntScript, line, column) }
	p := func(fn string, line, column int) js.FrameSite { return r.FrameSite(fn, pfScript, line, column) }
	newMark := func(line, column int) js.FrameSite {
		return r.ConstructFrameSite("PerformanceMark", utScript, line, column)
	}
	return timingSites{
		newMark: newMark(72, 13), markMissing: newMark(72, 13), markName: newMark(74, 5), markReadOnly: newMark(76, 13),
		markOptions: newMark(78, 7), markStartRead: newMark(80, 30), markStart: newMark(81, 5), markNegative: newMark(83, 13),
		markDetailRead: newMark(86, 25), markClone: newMark(88, 7), markSuper: newMark(91, 5),
		newMeasure: r.ConstructFrameSite("PerformanceMeasure", utScript, 129, 13),
		markDetail: u("get detail", 96, 5), measureDetail: u("get detail", 136, 5),
		markJSONName: u("toJSON", 102, 18), markJSONType: u("toJSON", 103, 23), markJSONStart: u("toJSON", 104, 23),
		markJSONDuration: u("toJSON", 105, 22), measureJSONName: u("toJSON", 142, 18), measureJSONType: u("toJSON", 143, 23),
		measureJSONStart: u("toJSON", 144, 23), measureJSONDuration: u("toJSON", 145, 22),
		mark: u("mark", 168, 16), markEnqueue: u("mark", 169, 3), markBuffer: u("mark", 170, 3),
		measureName: u("measure", 226, 3), measureCalc: u("measure", 230, 7), measureDetailRead: u("measure", 231, 37),
		measureClone: u("measure", 232, 29), measureEnqueue: u("measure", 234, 3), measureBuffer: u("measure", 235, 3),
		calc: u("calculateStartDuration", 181, 8), calcStart: u("calculateStartDuration", 181, 8),
		calcEnd: u("calculateStartDuration", 181, 15), calcDuration: u("calculateStartDuration", 181, 20),
		calcEndMark: u("calculateStartDuration", 186, 13), calcAll: u("calculateStartDuration", 195, 13),
		calcGetEndMark: u("calculateStartDuration", 202, 11), calcGetEnd: u("calculateStartDuration", 204, 11),
		calcGetStart: u("calculateStartDuration", 206, 11), calcGetDuration: u("calculateStartDuration", 206, 28),
		calcGetOptions: u("calculateStartDuration", 212, 13), calcGetStart2: u("calculateStartDuration", 214, 13),
		calcGetDuration2: u("calculateStartDuration", 216, 19),
		getMarkNegative:  u("getMark", 57, 13), getMarkString: u("getMark", 60, 3), getMarkNodeTiming: u("getMark", 62, 22),
		getMarkMissing: u("getMark", 65, 11), clearMarkString: u("clearMarkTimings", 241, 5),
		clearMarkReadOnly: u("clearMarkTimings", 243, 13),

		nodeTimingInspect: inspectAt(n, 144, 147, 151, 37), nodeTimingInspectJSON: n(inspect, 151, 50),
		nodeTimingJSON: [9]js.FrameSite{n("toJSON", 158, 23), n("toJSON", 159, 22), n("toJSON", 160, 23), n("toJSON", 161, 21),
			n("toJSON", 162, 31), n("toJSON", 163, 25), n("toJSON", 164, 23), n("toJSON", 165, 22), n("toJSON", 166, 22)},

		perfInspect: inspectAt(p, 57, 60, 64, 27), perfInspectNodeTiming: p(inspect, 65, 24), perfInspectTimeOrigin: p(inspect, 66, 24),
		newPerformance: r.ConstructFrameSite("Performance", pfScript, 53, 11),
		perfClearMarks: p("clearMarks", 71, 5), perfClearMarksName: p("clearMarks", 73, 7),
		perfClearMarkTimings: p("clearMarks", 75, 5), perfClearMarksBuffer: p("clearMarks", 76, 5),
		perfClearMeasures: p("clearMeasures", 80, 5), perfClearMeasuresName: p("clearMeasures", 82, 7),
		perfClearMeasuresBuffer: p("clearMeasures", 84, 5), perfClearResources: p("clearResourceTimings", 88, 5),
		perfClearResourcesName: p("clearResourceTimings", 90, 7), perfClearResourcesBuffer: p("clearResourceTimings", 92, 5),
		perfGetEntries: p("getEntries", 96, 5), perfGetEntriesCall: p("getEntries", 97, 12),
		perfByName: p("getEntriesByName", 101, 5), perfByNameMissing: p("getEntriesByName", 103, 13),
		perfByNameName: p("getEntriesByName", 105, 5), perfByNameType: p("getEntriesByName", 107, 7),
		perfByNameCall: p("getEntriesByName", 109, 12), perfByType: p("getEntriesByType", 113, 5),
		perfByTypeMissing: p("getEntriesByType", 115, 13), perfByTypeType: p("getEntriesByType", 117, 5),
		perfByTypeCall: p("getEntriesByType", 118, 12), perfMark: p("mark", 122, 5), perfMarkMissing: p("mark", 124, 13),
		perfMarkCall: p("mark", 126, 12), perfMeasure: p("measure", 130, 5), perfMeasureMissing: p("measure", 132, 13),
		perfMeasureCall: p("measure", 134, 12), perfNow: p("now", 138, 5),
		perfSetSize: p("setResourceTimingBufferSize", 143, 5), perfSetSizeMissing: p("setResourceTimingBufferSize", 145, 13),
		perfSetSizeConvert: p("setResourceTimingBufferSize", 148, 15), perfTimeOrigin: p("get timeOrigin", 153, 5),
		perfToJSON: p("toJSON", 158, 5), perfToJSONNodeTiming: p("toJSON", 160, 24), perfToJSONTimeOrigin: p("toJSON", 161, 24),
		perfToJSONELU: p("toJSON", 162, 34), perfFullEvent: p("dispatchBufferFull", 236, 17),
		perfFullDispatch: p("dispatchBufferFull", 239, 15),
	}
}
