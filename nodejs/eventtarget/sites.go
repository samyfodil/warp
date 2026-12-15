package eventtarget

import "github.com/samyfodil/warp/js"

const (
	eventScript = "node:internal/event_target"
	abortScript = "node:internal/abort_controller"
)

// A member is where an Event member throws ERR_INVALID_THIS and where it reads or writes the private
// field that fails for an object that inherits an event's keys.
type member struct{ this, field js.FrameSite }

// sites are the positions in node's event_target.js and abort_controller.js (v23.11.1) where the
// frames of their functions stand when they throw or call out. A named call stands at the name, a
// keyed one at its `(`, a named read at the name, a keyed one at its `[`.
type sites struct {
	newEvent, newEventValidate, newEventBubbles, newEventCancelable, newEventComposed js.FrameSite
	newEventType, newEventTrust, newCustom, customSuper, customDetail                 js.FrameSite
	initEvent, initEventRead, initEventType, initEventWrite                           js.FrameSite
	stopImmediate, stopImmediateCall, getDetail, eventInspect, eventInspectRead       js.FrameSite

	target, currentTarget, srcElement, typ, composedPath, eventPhase    js.FrameSite
	cancelable, defaultPrevented, timeStamp, returnValue, bubbles       member
	composed, cancelBubble, setCancelBubble, stopPropagation, preventDf member

	add, addMissing, addOptions, addSignal, addAborted, addOnAbort, addValidate js.FrameSite
	addWarning, addEmitWarning, addType, addNewFirst, addNewLater, addEvents    js.FrameSite
	validateListener, validateHandleEvent                                       js.FrameSite
	validateOptions, optOnce, optCapture, optPassive, optSignal                 js.FrameSite
	optWeak, optResist, optNodeStyle                                            js.FrameSite

	remove, removeMissing, removeValidate, removeType, removeCapture, removeCall js.FrameSite
	removeWeak, dispatch, dispatchMissing, dispatchInstance, dispatchRecursion   js.FrameSite
	dispatchType, dispatchCall, hybrid, hybridCreate, hybridOnce, hybridCatch    js.FrameSite
	addCatch, handleEvent, handleEventRead, eventHandler, targetInspect          js.FrameSite
	newListenerWarning, newListenerEmit                                          js.FrameSite

	setMax, setMaxCall, getMax, eventNames, listenerCount, off, offCall    js.FrameSite
	removeListenerM, removeListenerCall, on, onCall, addListener, addLCall js.FrameSite
	emit, emitValidate, emitCount, emitDispatch, once, onceCall, removeAll js.FrameSite
	handlerSize, handlerRemove, handlerNew, handlerAdd                     js.FrameSite

	newSignal, validateThis, aborted, reason, throwIfAborted, signalInspect     js.FrameSite
	signalInspectRead, customInspect, abortStatic, abortStaticReason, timeout   js.FrameSite
	timeoutFire, timeoutReason, any, anyAborted, anyAbort, signalNewListener    js.FrameSite
	signalNewAborted, signalRemoveListener, transfer, transferAborted           js.FrameSite
	transferList, deserialize, abortSignal, abortDependent, runAbort, getSignal js.FrameSite
	abortMethod, abortReason, abortCall, controllerInspect, controllerSignal    js.FrameSite
	transferable, transferableMark, utilAborted, utilValidate, utilAbortedRead  js.FrameSite
	utilAdd                                                                     js.FrameSite
}

func newSites(r *js.Runtime) sites {
	e := func(fn string, line, column int) js.FrameSite { return r.FrameSite(fn, eventScript, line, column) }
	a := func(fn string, line, column int) js.FrameSite { return r.FrameSite(fn, abortScript, line, column) }
	mb := func(fn string, line, field, column int) member {
		return member{e(fn, line, 13), e(fn, field, column)}
	}
	const hybrid = "[nodejs.internal.kHybridDispatch]"
	const inspect = "[nodejs.util.inspect.custom]"
	return sites{
		newEvent: r.ConstructFrameSite("Event", eventScript, 116, 13), newEventValidate: r.ConstructFrameSite("Event", eventScript, 118, 7),
		newEventBubbles: r.ConstructFrameSite("Event", eventScript, 119, 32), newEventCancelable: r.ConstructFrameSite("Event", eventScript, 120, 35),
		newEventComposed: r.ConstructFrameSite("Event", eventScript, 121, 33), newEventType: r.ConstructFrameSite("Event", eventScript, 123, 22),
		newEventTrust: r.ConstructFrameSite("Event", eventScript, 124, 18),
		newCustom:     r.ConstructFrameSite("CustomEvent", eventScript, 389, 13), customSuper: r.ConstructFrameSite("CustomEvent", eventScript, 390, 5),
		customDetail: r.ConstructFrameSite("CustomEvent", eventScript, 391, 30),
		initEvent:    e("initEvent", 139, 13), initEventRead: e("initEvent", 141, 13), initEventType: e("initEvent", 144, 22),
		initEventWrite: e("initEvent", 145, 19),
		stopImmediate:  e("stopImmediatePropagation", 170, 13), stopImmediateCall: e("stopImmediatePropagation", 174, 10),
		getDetail: e("get detail", 399, 13), eventInspect: e(inspect, 151, 13), eventInspectRead: e(inspect, 162, 30),

		target: e("get target", 189, 13), currentTarget: e("get currentTarget", 198, 13), srcElement: e("get srcElement", 207, 13),
		typ: e("get type", 216, 13), composedPath: e("composedPath", 256, 13), eventPhase: e("get eventPhase", 292, 13),
		cancelable: mb("get cancelable", 225, 226, 17), defaultPrevented: mb("get defaultPrevented", 234, 235, 17),
		timeStamp: mb("get timeStamp", 243, 244, 17), returnValue: mb("get returnValue", 265, 266, 18),
		bubbles: mb("get bubbles", 274, 275, 17), composed: mb("get composed", 283, 284, 17),
		cancelBubble: mb("get cancelBubble", 301, 302, 17), setCancelBubble: mb("set cancelBubble", 310, 312, 32),
		stopPropagation: mb("stopPropagation", 318, 319, 30), preventDf: mb("preventDefault", 180, 181, 28),

		add: e("addEventListener", 596, 13), addMissing: e("addEventListener", 598, 13), addOptions: e("addEventListener", 610, 17),
		addSignal: e("addEventListener", 621, 7), addAborted: e("addEventListener", 624, 20), addOnAbort: e("addEventListener", 629, 16),
		addValidate: e("addEventListener", 635, 10), addWarning: e("addEventListener", 639, 17),
		addEmitWarning: e("addEventListener", 644, 15), addType: e("addEventListener", 648, 30),
		addNewFirst: e("addEventListener", 657, 25), addNewLater: e("addEventListener", 686, 23), addEvents: e("addEventListener", 650, 30),
		validateListener: e("validateEventListener", 1055, 9), validateHandleEvent: e("validateEventListener", 1043, 24),
		validateOptions: e("validateEventListenerOptions", 1064, 3), optOnce: e("validateEventListenerOptions", 1066, 27),
		optCapture: e("validateEventListenerOptions", 1067, 30), optPassive: e("validateEventListenerOptions", 1068, 30),
		optSignal: e("validateEventListenerOptions", 1069, 21), optWeak: e("validateEventListenerOptions", 1070, 18),
		optResist: e("validateEventListenerOptions", 1071, 35), optNodeStyle: e("validateEventListenerOptions", 1072, 41),

		remove: e("removeEventListener", 698, 13), removeMissing: e("removeEventListener", 700, 13),
		removeValidate: e("removeEventListener", 701, 10), removeType: e("removeEventListener", 704, 30),
		removeCapture: e("removeEventListener", 705, 30), removeCall: e("removeEventListener", 718, 30),
		removeWeak: e("[kRemoveWeakListenerHelper]", 740, 30),
		dispatch:   e("dispatchEvent", 752, 13), dispatchMissing: e("dispatchEvent", 754, 13), dispatchInstance: e("dispatchEvent", 757, 13),
		dispatchRecursion: e("dispatchEvent", 760, 13), dispatchType: e("dispatchEvent", 762, 41), dispatchCall: e("dispatchEvent", 762, 26),
		hybrid: e(hybrid, 827, 20), hybridCreate: e(hybrid, 770, 35), hybridOnce: e(hybrid, 813, 30), hybridCatch: e(hybrid, 833, 11),
		addCatch: e("addCatch", 1092, 5), handleEvent: e("", 488, 17), handleEventRead: e("", 487, 22),
		eventHandler: e("eventHandler", 1111, 12), targetInspect: e(inspect, 850, 13),
		newListenerWarning: e("[kNewListener]", 562, 17), newListenerEmit: e("[kNewListener]", 570, 15),

		setMax: e("setMaxListeners", 894, 13), setMaxCall: e("setMaxListeners", 895, 18), getMax: e("getMaxListeners", 903, 13),
		eventNames: e("eventNames", 912, 13), listenerCount: e("listenerCount", 922, 13),
		off: e("off", 937, 13), offCall: e("off", 938, 10), removeListenerM: e("removeListener", 952, 13),
		removeListenerCall: e("removeListener", 953, 10), on: e("on", 964, 13), onCall: e("on", 965, 10),
		addListener: e("addListener", 976, 13), addLCall: e("addListener", 977, 10),
		emit: e("emit", 988, 13), emitValidate: e("emit", 989, 5), emitCount: e("emit", 990, 31), emitDispatch: e("emit", 991, 26),
		once: e("once", 1002, 13), onceCall: e("once", 1003, 10), removeAll: e("removeAllListeners", 1014, 13),
		handlerSize: e("set", 1134, 34), handlerRemove: e("set", 1136, 30), handlerNew: e("set", 1142, 27), handlerAdd: e("set", 1146, 12),

		newSignal: r.ConstructFrameSite("AbortSignal", abortScript, 177, 13), validateThis: a("validateThisAbortSignal", 136, 11),
		aborted: a("get aborted", 200, 5), reason: a("get reason", 208, 5), throwIfAborted: a("throwIfAborted", 213, 5),
		signalInspect: a(inspect, 220, 12), signalInspectRead: a(inspect, 221, 21), customInspect: a("customInspect", 131, 38),
		abortStatic: a("abort", 231, 12), abortStaticReason: a("abort", 230, 14), timeout: a("timeout", 239, 5),
		timeoutFire: r.MethodFrameSite("", "_onTimeout", abortScript, 152, 7), timeoutReason: r.MethodFrameSite("", "_onTimeout", abortScript, 154, 9),
		any: a("any", 253, 61), anyAborted: a("any", 266, 18), anyAbort: a("any", 267, 9),
		signalNewListener: a("[kNewListener]", 308, 24), signalNewAborted: a("[kNewListener]", 312, 15),
		signalRemoveListener: a("[kRemoveListener]", 324, 27),
		transfer:             a("[messaging_transfer_symbol]", 332, 5), transferAborted: a("[messaging_transfer_symbol]", 333, 26),
		transferList: a("[messaging_transfer_list_symbol]", 357, 15), deserialize: a("[messaging_deserialize_symbol]", 377, 5),
		abortSignal: a("abortSignal", 435, 3), abortDependent: a("abortSignal", 440, 5), runAbort: a("runAbort", 449, 10),
		getSignal: a("get signal", 459, 9), abortMethod: a("abort", 468, 21), abortReason: a("abort", 467, 18), abortCall: a("abort", 468, 5),
		controllerInspect: a(inspect, 472, 12), controllerSignal: a(inspect, 473, 20),
		transferable: a("transferableAbortSignal", 491, 11), transferableMark: a("transferableAbortSignal", 492, 3),
		utilAborted: a("aborted", 509, 14), utilValidate: a("aborted", 510, 3), utilAbortedRead: a("aborted", 511, 14),
		utilAdd: a("aborted", 515, 10),
	}
}
