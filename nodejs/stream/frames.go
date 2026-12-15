package stream

import "github.com/samyfodil/warp/js"

// The frames node's stream functions show in a stack trace, at the calls of theirs that can reach
// JS, by the line and column of the call in node 23.11.1's lib: a Go function of these modules makes
// such a call in its node function's frame (js.Runtime.InFrame, MoveFrame), so that a listener, a
// callback or an implementation method sees the stack node's would.

// readableFrames are readable.js's.
type readableFrames struct {
	push, pushObject, unshift, unshiftObject                                   js.FrameSite
	unshiftBytesEOF, unshiftBytesInvalid, unshiftBytesValue                    js.FrameSite
	unshiftObjectEOF, unshiftObjectValue, unshiftValueAfterEnd, unshiftValue   js.FrameSite
	pushBytesEOF, pushBytesInvalid, pushBytesAfterEOF, pushBytesDecode         js.FrameSite
	pushBytesAdd, pushObjectEOF, pushObjectAfterEOF, pushObjectDecode          js.FrameSite
	pushObjectAdd, addChunk, read, readError, readData, eofDecode, eofReadable js.FrameSite
	emitReadable, emitReadableFlow, maybeReadMore, nReading, updateResume      js.FrameSite
	resumeRead, resumeEmit, resumeFlow, resumeReadMore, pause, flow            js.FrameSite
	endEmit, endDestroy, endWritable                                           js.FrameSite
	// pipe's: its listeners and the functions they call, and Readable.prototype.unpipe.
	onunpipe, onend, pipePause, ondata, ondataPause, onerrorUnpipe, onerrorDestroy js.FrameSite
	onerrorEmit, onclose, onfinish, unpipe, pipeEmit, pipePauseNow, pipeResume     js.FrameSite
	drainResume, unpipeAllPause, unpipeAllEmit, unpipePause, unpipeEmit            js.FrameSite
}

func newReadableFrames(r *js.Runtime) readableFrames {
	site := func(fn string, line, column int) js.FrameSite {
		return r.FrameSite(fn, "node:internal/streams/readable", line, column)
	}
	const (
		unshiftBytes  = "readableAddChunkUnshiftByteMode"
		unshiftObject = "readableAddChunkUnshiftObjectMode"
		unshiftValue  = "readableAddChunkUnshiftValue"
		pushBytes     = "readableAddChunkPushByteMode"
		pushObject    = "readableAddChunkPushObjectMode"
	)
	return readableFrames{
		push: site("Readable.push", 390, 5), pushObject: site("Readable.push", 391, 5),
		unshift: site("Readable.unshift", 399, 5), unshiftObject: site("Readable.unshift", 400, 5),
		unshiftBytesEOF: site(unshiftBytes, 407, 5), unshiftBytesInvalid: site(unshiftBytes, 426, 5),
		unshiftBytesValue: site(unshiftBytes, 436, 10),
		unshiftObjectEOF:  site(unshiftObject, 442, 5), unshiftObjectValue: site(unshiftObject, 447, 10),
		unshiftValueAfterEnd: site(unshiftValue, 452, 5), unshiftValue: site(unshiftValue, 456, 5),
		pushBytesEOF: site(pushBytes, 464, 5), pushBytesInvalid: site(pushBytes, 480, 5),
		pushBytesAfterEOF: site(pushBytes, 493, 5), pushBytesDecode: site(pushBytes, 503, 34),
		pushBytesAdd:  site(pushBytes, 510, 3),
		pushObjectEOF: site(pushObject, 517, 5), pushObjectAfterEOF: site(pushObject, 522, 5),
		pushObjectDecode: site(pushObject, 533, 34), pushObjectAdd: site(pushObject, 536, 3),
		addChunk: site("addChunk", 559, 12),
		read:     site("Readable.read", 737, 12), readError: site("Readable.read", 739, 7),
		readData:  site("Readable.read", 780, 10),
		eofDecode: site("onEofChunk", 791, 27), eofReadable: site("onEofChunk", 810, 5),
		emitReadable: site("emitReadable_", 832, 12), emitReadableFlow: site("emitReadable_", 845, 3),
		maybeReadMore: site("maybeReadMore_", 891, 12),
		updateResume:  site("updateReadableListening", 1212, 10),
		nReading:      site("nReadingNextTick", 1220, 8),
		resumeRead:    site("resume_", 1255, 12), resumeEmit: site("resume_", 1259, 10),
		resumeFlow: site("resume_", 1260, 3), resumeReadMore: site("resume_", 1262, 12),
		pause:   site("Readable.pause", 1272, 10),
		flow:    site("flow", 1281, 53),
		endEmit: site("endReadableNT", 1696, 12), endDestroy: site("endReadableNT", 1712, 16),
		endWritable: site("endWritableNT", 1722, 12),
		onunpipe:    site("onunpipe", 939, 9), onend: site("onend", 946, 10), pipePause: site("pause", 992, 11),
		ondata: site("ondata", 1007, 22), ondataPause: site("ondata", 1010, 7),
		onerrorUnpipe: site("onerror", 1018, 5), onerrorDestroy: site("onerror", 1024, 9),
		onerrorEmit: site("onerror", 1026, 14), onclose: site("onclose", 1037, 5), onfinish: site("onfinish", 1043, 5),
		unpipe: site("unpipe", 1049, 9), pipeEmit: site("Readable.pipe", 1053, 8),
		pipePauseNow: site("Readable.pipe", 1058, 5), pipeResume: site("Readable.pipe", 1061, 9),
		drainResume:    site("pipeOnDrainFunctionResult", 1084, 11),
		unpipeAllPause: site("Readable.unpipe", 1102, 10), unpipeAllEmit: site("Readable.unpipe", 1105, 16),
		unpipePause: site("Readable.unpipe", 1116, 10), unpipeEmit: site("Readable.unpipe", 1118, 8),
	}
}

// writableFrames are writable.js's.
type writableFrames struct {
	write, uncork, nullValues, unknownEncoding, invalidChunk, afterEnd, destroyed               js.FrameSite
	writeError, writeOrBuffer, underWrite, doWriteDestroyed, doWriteError, doWritev, doWrite    js.FrameSite
	writeErrorCb, writeErrorBuffer, writeErrorDestroy, onwriteMultiple, onwriteError            js.FrameSite
	onwriteClear, onwriteFinishNop, onwriteFinish, onwriteAfter, afterWriteTick, afterDrain     js.FrameSite
	afterCb, afterErrorBuffer, afterFinish, errorBufferCb, errorBufferFinished, writevCb        js.FrameSite
	clearWritev, clearWrite, defaultWritev, defaultWrite, endWrite, endUncork, endFinish        js.FrameSite
	endFinished, endDestroyed, onFinishMultiple, onFinishCallbacks, onFinishError, onFinishEmit js.FrameSite
	final, finalError, prefinishEmit, finalDone, prefinish, finishNow, finishTick, finishCalls  js.FrameSite
	finishEmit, finishDestroy, callFinished, onwriteMultipleNew, onFinishMultipleNew            js.FrameSite
	constructed, onConstructedClear, onConstructedFinish, destroy                               js.FrameSite
}

func newWritableFrames(r *js.Runtime) writableFrames {
	site := func(fn string, line, column int) js.FrameSite {
		return r.FrameSite(fn, "node:internal/streams/writable", line, column)
	}
	const (
		wr  = "_write"
		ow  = "onwrite"
		owe = "onwriteError"
		aw  = "afterWrite"
		eb  = "errorBuffer"
		cl  = "clearBuffer"
		end = "Writable.end"
		of  = "onFinish"
		pf  = "prefinish"
		fin = "finish"
	)
	return writableFrames{
		write: site("Writable.write", 508, 10), uncork: site("Writable.uncork", 529, 7),
		nullValues: site(wr, 459, 11), unknownEncoding: site(wr, 466, 13), invalidChunk: site(wr, 480, 13),
		afterEnd: site(wr, 487, 11), destroyed: site(wr, 489, 11), writeError: site(wr, 494, 5),
		writeOrBuffer: site(wr, 499, 10), underWrite: site("writeOrBuffer", 570, 12),
		doWriteDestroyed: site("doWrite", 592, 19), doWriteError: site("doWrite", 592, 11),
		doWritev: site("doWrite", 594, 12), doWrite: site("doWrite", 596, 12),
		writeErrorCb: site(owe, 603, 3), writeErrorBuffer: site(owe, 608, 3), writeErrorDestroy: site(owe, 610, 3),
		onwriteMultiple: site(ow, 617, 5), onwriteMultipleNew: site(ow, 617, 28), onwriteError: site(ow, 647, 7), onwriteClear: site(ow, 651, 7),
		onwriteFinishNop: site(ow, 669, 13), onwriteFinish: site(ow, 682, 11), onwriteAfter: site(ow, 686, 7),
		afterWriteTick: site("afterWriteTick", 694, 10),
		afterDrain:     site(aw, 703, 12), afterCb: site(aw, 708, 5), afterErrorBuffer: site(aw, 712, 5),
		afterFinish:   site(aw, 716, 5),
		errorBufferCb: site(eb, 731, 7), errorBufferFinished: site(eb, 736, 3),
		writevCb:    site("callback", 764, 21),
		clearWritev: site(cl, 773, 5), clearWrite: site(cl, 781, 7),
		defaultWritev: site("Writable._write", 798, 10), defaultWrite: site("Writable._write", 800, 11),
		endWrite: site(end, 821, 17), endUncork: site(end, 830, 10), endFinish: site(end, 843, 5),
		endFinished: site(end, 846, 11), endDestroyed: site(end, 848, 11),
		onFinishMultiple: site(of, 886, 5), onFinishMultipleNew: site(of, 886, 35), onFinishCallbacks: site(of, 891, 5), onFinishError: site(of, 892, 5),
		onFinishEmit: site(of, 895, 12),
		final:        site(pf, 914, 14), finalError: site(pf, 916, 7), prefinishEmit: site(pf, 922, 12),
		finalDone: site("", 914, 30),
		prefinish: site("finishMaybe", 928, 5), finishNow: site("finishMaybe", 941, 9),
		finishTick:  site("", 934, 13),
		finishCalls: site(fin, 951, 3), finishEmit: site(fin, 953, 10), finishDestroy: site(fin, 966, 14),
		callFinished: site("callFinishedCallbacks", 980, 25),
		constructed:  site("", 431, 42), onConstructedClear: site("onConstructed", 382, 5),
		onConstructedFinish: site("onConstructed", 386, 5), destroy: site("Writable.destroy", 1120, 11),
	}
}

// destroyFrames are destroy.js's.
type destroyFrames struct {
	destroyedCb, destroyOnce, destroyNow, deferred, underDestroy, underThrew, onDestroyCb       js.FrameSite
	errorClose, errorCloseClose, emitClose, emitError, autoDestroy, emitErrorNow, constructOnce js.FrameSite
	constructCount, underConstruct, constructMultiple, constructDestroy, constructError         js.FrameSite
	constructEmit, legacyClose, legacyError, destroyerReq, destroyerAbort, destroyerReqAbort    js.FrameSite
	destroyerDestroy, destroyerClose, constructMultipleNew                                      js.FrameSite
}

func newDestroyFrames(r *js.Runtime) destroyFrames {
	site := func(fn string, line, column int) js.FrameSite {
		return r.FrameSite(fn, "node:internal/streams/destroy", line, column)
	}
	return destroyFrames{
		destroyedCb: site("destroy", 60, 7), destroyOnce: site("destroy", 80, 10), destroyNow: site("destroy", 84, 5),
		deferred:     site("", 81, 7),
		underDestroy: site("_destroy", 122, 10), underThrew: site("_destroy", 124, 5),
		onDestroyCb: site("onDestroy", 112, 7),
		errorClose:  site("emitErrorCloseNT", 129, 3), errorCloseClose: site("emitErrorCloseNT", 130, 3),
		emitClose: site("emitCloseNT", 148, 10), emitError: site("emitErrorNT", 170, 8),
		autoDestroy: site("errorOrDestroy", 225, 12), emitErrorNow: site("errorOrDestroy", 239, 7),
		constructOnce: site("construct", 259, 10), constructCount: site("construct", 261, 14),
		underConstruct:    site("constructNT", 300, 12),
		constructMultiple: site("onConstruct", 274, 7), constructMultipleNew: site("onConstruct", 274, 37), constructDestroy: site("onConstruct", 291, 14),
		constructError: site("onConstruct", 293, 7), constructEmit: site("onConstruct", 295, 14),
		legacyClose: site("emitCloseLegacy", 313, 10), legacyError: site("emitErrorCloseLegacy", 317, 10),
		destroyerReq: site("destroyer", 334, 12), destroyerAbort: site("destroyer", 336, 12),
		destroyerReqAbort: site("destroyer", 338, 16), destroyerDestroy: site("destroyer", 340, 12),
		destroyerClose: site("destroyer", 343, 12),
	}
}

// transformFrames are transform.js's and passthrough.js's. final shows "[as _final]" when it runs as
// _final, and not when prefinish calls it because _final is another function.
type transformFrames struct {
	transform, pass, cbError, cbPush, cbDone, notImplemented, read          js.FrameSite
	asFinal, asFinalPush, asFinalCb, final, finalPush, finalCb, prefinish   js.FrameSite
	flushedCb, flushedDestroy, flushedPushData, flushedPushEnd, flushedDone js.FrameSite
}

func newTransformFrames(r *js.Runtime) transformFrames {
	site := func(fn string, line, column int) js.FrameSite {
		return r.FrameSite(fn, "node:internal/streams/transform", line, column)
	}
	asFinal := func(line, column int) js.FrameSite {
		return r.MethodFrameSite("final", "_final", "node:internal/streams/transform", line, column)
	}
	return transformFrames{
		transform: site("Transform._write", 171, 8),
		pass:      r.FrameSite("PassThrough._transform", "node:internal/streams/passthrough", 46, 3),
		cbError:   site("", 173, 7), cbPush: site("", 178, 12), cbDone: site("", 191, 7),
		notImplemented: site("Transform._transform", 163, 9), read: site("Transform._read", 202, 5),
		asFinal: asFinal(128, 10), asFinalPush: asFinal(147, 10), asFinalCb: asFinal(149, 7),
		final: site("final", 128, 10), finalPush: site("final", 147, 10), finalCb: site("final", 149, 7),
		prefinish: site("prefinish", 156, 11),
		flushedCb: site("", 131, 11), flushedDestroy: site("", 133, 16), flushedPushData: site("", 139, 14),
		flushedPushEnd: site("", 141, 12), flushedDone: site("", 143, 9),
	}
}

// eosFrames are end-of-stream.js's, and the frame of node:internal/util's once wrapper, which the
// callback runs in.
type eosFrames struct {
	once, onfinish, onend, onerror, oncloseErrored, oncloseRead, oncloseReadNew, oncloseWrite js.FrameSite
	oncloseWriteNew, onclose, onclosedErrored, onclosed, legacy, request, abortCleanup        js.FrameSite
	abortCall, abortNew, signalDispose, signalApply, webAbort, webAbortNew, webLater          js.FrameSite
	settleCleanup, settleReject, settleResolve, onComplete, onAbort, onRequest, onRequestNow  js.FrameSite
	onLegacyEnd, onLegacyClose, onAborted, onEnd, onFinish, onError, onClose                  js.FrameSite
	// cleanup's removeListener calls, by eosRemovals index, then the one of stream.req
	cleanup    [11]js.FrameSite
	cleanupReq js.FrameSite
}

func newEOSFrames(r *js.Runtime) eosFrames {
	site := func(fn string, line, column int) js.FrameSite {
		return r.FrameSite(fn, "node:internal/streams/end-of-stream", line, column)
	}
	f := eosFrames{
		once:     r.FrameSite("", "node:internal/util", 545, 20),
		onfinish: site("onfinish", 112, 16), onend: site("onend", 131, 16), onerror: site("onerror", 136, 14),
		oncloseErrored: site("onclose", 147, 23), oncloseRead: site("onclose", 152, 25),
		oncloseReadNew: site("onclose", 153, 30), oncloseWrite: site("onclose", 157, 25),
		oncloseWriteNew: site("onclose", 158, 30), onclose: site("onclose", 161, 14),
		onclosedErrored: site("onclosed", 170, 23), onclosed: site("onclosed", 173, 14),
		legacy: site("onlegacyfinish", 84, 7), request: site("onrequest", 177, 16),
		abortCleanup: site("abort", 249, 7), abortCall: site("abort", 250, 19), abortNew: site("abort", 252, 9),
		signalDispose: site("", 261, 19), signalApply: site("", 262, 26),
		webAbort: site("abort", 276, 16), webAbortNew: site("abort", 276, 29), webLater: site("", 292, 39),
		settleCleanup: site("", 315, 9), settleReject: site("", 318, 9), settleResolve: site("", 320, 9),
		onComplete: site("eos", 181, 12), onAbort: site("eos", 183, 14), onRequestNow: site("eos", 186, 7),
		onRequest: site("eos", 188, 14), onLegacyEnd: site("eos", 191, 12), onLegacyClose: site("eos", 192, 12),
		onAborted: site("eos", 197, 12), onEnd: site("eos", 200, 10), onFinish: site("eos", 201, 10),
		onError: site("eos", 203, 12), onClose: site("eos", 205, 10),
		cleanupReq: site("cleanup", 236, 32),
	}
	for i := range f.cleanup {
		line := 232 + i
		if i >= 4 {
			line++
		}
		f.cleanup[i] = site("cleanup", line, 12)
	}
	return f
}
