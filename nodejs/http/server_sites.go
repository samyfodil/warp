package http

// The positions of the calls in node v23.11.1's lib/_http_server.js, as V8 reports them in a stack trace.

// ssite is a call of _http_server that may run JavaScript or makes an error, at node's position: Go
// runs it in the frame node's function has there.
type ssite uint8

const (
	ssCtorObserve ssite = iota
	ssCtorTrace
	ssCtorPublish
	ssCtorMethod
	ssCtorOutgoing
	ssNewObserve
	ssNewTrace
	ssNewPublish
	ssNewMethod
	ssNewOutgoing
	ssFinishStop
	ssFinishHeaders
	ssFinishCall
	ssFinishTrace
	ssCloseNT
	ssCloseEmit
	ssAssignNew
	ssAssignOn
	ssAssignSet
	ssAssignEmit
	ssAssignFlush
	ssDetachAssert
	ssDetachRemove
	ssDetachSet
	ssContinueRaw
	ssProcessingRaw
	ssHintsObject
	ssHintsLink
	ssHintsKeys
	ssHintsRaw
	ssImplicitHead
	ssHeadSent
	ssHeadCode
	ssHeadArgs
	ssHeadRemove
	ssHeadAppend
	ssHeadKeys
	ssHeadSet
	ssHeadChar
	ssHeadStore
	ssStoreMaxHeader
	ssStoreInsecure
	ssStoreRequest
	ssStoreHeaders
	ssStoreRange
	ssStoreKeepAlive
	ssStoreInterval
	ssStoreHost
	ssStoreJoin
	ssStoreReject
	ssTrackNew
	ssTrackClear
	ssTrackSet
	ssTrackUnref
	ssPreCloseIdle
	ssPreClear
	ssServerCall
	ssServerOptions
	ssServerStore
	ssServerNet
	ssServerRequest
	ssServerConnection
	ssServerListening
	ssServerUnique
	ssCallOptions
	ssCallStore
	ssCallNet
	ssCallRequest
	ssCallConnection
	ssCallListening
	ssCallUnique
	ssCloseServer
	ssCloseApply
	ssDisposePromisify
	ssDisposeCall
	ssCloseAll
	ssCloseAllDestroy
	ssCloseIdle
	ssCloseIdleDestroy
	ssSetTimeoutOn
	ssRejectNames
	ssRejectRemove
	ssRejectEnd
	ssRejectDestroy
	ssRejectDefault
	ssCheckExpired
	ssCheckTimeout
	ssConnID
	ssConnScope
	ssConnDebug
	ssConnTimeout
	ssConnOnTimeout
	ssConnAlloc
	ssConnLenient
	ssConnInit
	ssConnOnData
	ssConnOnError
	ssConnOnEnd
	ssConnOnClose
	ssConnOnDrain
	ssConnOnResume
	ssConnOnPause
	ssConnConsume
	ssSetEncoding
	ssUpdateDrain
	ssDrainMark
	ssDrainParserResume
	ssDrainResume
	ssDrainEmit
	ssTimeoutReq
	ssTimeoutRes
	ssTimeoutServer
	ssTimeoutDestroy
	ssCloseDebug
	ssCloseFree
	ssCloseAbort
	ssAbortNew
	ssAbortDestroy
	ssEndFinish
	ssEndError
	ssEndEnd
	ssEndEnd2
	ssDataAssert
	ssDataExecute
	ssDataCommon
	ssTimeoutNew
	ssTimeoutError
	ssExecUnref
	ssExecCommon
	ssParserTimeoutEmit
	ssParserTimeoutDestroy
	ssErrRemove
	ssErrCount
	ssErrNoop
	ssErrClient
	ssErrWrite
	ssErrDestroy
	ssCommonReset
	ssCommonError
	ssUpgradeBuffer
	ssUpgradeData
	ssUpgradeEnd
	ssUpgradeClose
	ssUpgradeDrain
	ssUpgradeError
	ssUpgradeTimeout
	ssUpgradeUnconsume
	ssUpgradeFinish
	ssUpgradeFree
	ssUpgradeCount
	ssUpgradeSlice
	ssUpgradeEmit
	ssUpgradeDestroy
	ssCommonPRI
	ssCommonPause
	ssClearEnd
	ssFinishPublish
	ssFinishAssert
	ssFinishShift
	ssFinishDump
	ssFinishDetach
	ssFinishClear
	ssFinishTick
	ssFinishDestroySoon
	ssFinishSocketEnd
	ssFinishSetTimeout
	ssFinishNext
	ssFinishAssign
	ssIncReset
	ssIncUpgradeCount
	ssIncPause
	ssIncNew
	ssIncPublish
	ssIncAssign
	ssIncFinish
	ssIncHost400
	ssIncHostEnd
	ssIncDrop
	ssIncDrop503
	ssIncDropEnd
	ssIncCount
	ssIncCheckContinue
	ssIncContinue
	ssIncRequestContinue
	ssIncCountExp
	ssIncCheckExpectation
	ssIncExpect417
	ssIncExpectEnd
	ssIncRequest
	ssResetTimeout
	ssResumePause
	ssResumeStart
	ssPauseStop
	ssUnconsume
	ssUnconsumePause
	ssUnconsumeResume
	ssWrapOn
	ssWrapOnUnconsume
	ssWrapAdd
	ssWrapAddUnconsume
	ssWrapPrepend
	ssWrapPrependUnconsume
	ssAssignRead
	ssDetachRead
	ssHeadRead
	ssHeadCodeInt
	ssRejectSent
	nSSites
)

// methodSites are the sites of functions a socket holds under another key: V8 shows a call of one as
// "Socket.name [as key]".
var methodSites = map[ssite]string{
	ssWrapOn: "on", ssWrapOnUnconsume: "on", ssWrapAdd: "addListener", ssWrapAddUnconsume: "addListener",
	ssWrapPrepend: "prependListener", ssWrapPrependUnconsume: "prependListener", ssSetEncoding: "setEncoding",
}

// serverSites are the sites' functions and positions in node v23.11.1's lib/_http_server.js. A name
// with a dot is V8's inferred name of a function assigned to a prototype, shown as it is.
var serverSites = [nSSites]struct {
	name         string
	line, column int
}{
	ssCtorObserve:          {"ServerResponse", 212, 5},
	ssCtorTrace:            {"ServerResponse", 226, 5},
	ssCtorPublish:          {"ServerResponse", 229, 30},
	ssCtorMethod:           {"ServerResponse", 199, 11},
	ssCtorOutgoing:         {"ServerResponse", 197, 19},
	ssNewObserve:           {"new ServerResponse", 212, 5},
	ssNewTrace:             {"new ServerResponse", 226, 5},
	ssNewPublish:           {"new ServerResponse", 229, 30},
	ssNewMethod:            {"new ServerResponse", 199, 11},
	ssNewOutgoing:          {"new ServerResponse", 197, 19},
	ssFinishStop:           {"_finish", 240, 5},
	ssFinishHeaders:        {"_finish", 245, 65},
	ssFinishCall:           {"_finish", 250, 37},
	ssFinishTrace:          {"_finish", 256, 5},
	ssCloseNT:              {"onServerResponseClose", 284, 5},
	ssCloseEmit:            {"emitCloseNT", 1033, 10},
	ssAssignNew:            {"assignSocket", 290, 11},
	ssAssignOn:             {"assignSocket", 293, 10},
	ssAssignSet:            {"assignSocket", 294, 15},
	ssAssignEmit:           {"assignSocket", 295, 8},
	ssAssignFlush:          {"assignSocket", 296, 8},
	ssDetachAssert:         {"detachSocket", 300, 3},
	ssDetachRemove:         {"detachSocket", 301, 10},
	ssDetachSet:            {"detachSocket", 303, 15},
	ssContinueRaw:          {"writeContinue", 307, 8},
	ssProcessingRaw:        {"writeProcessing", 312, 8},
	ssHintsObject:          {"writeEarlyHints", 318, 3},
	ssHintsLink:            {"writeEarlyHints", 324, 16},
	ssHintsKeys:            {"writeEarlyHints", 332, 21},
	ssHintsRaw:             {"writeEarlyHints", 340, 8},
	ssImplicitHead:         {"_implicitHeader", 344, 8},
	ssHeadSent:             {"writeHead", 351, 11},
	ssHeadCode:             {"writeHead", 358, 11},
	ssHeadArgs:             {"writeHead", 378, 15},
	ssHeadRemove:           {"writeHead", 387, 14},
	ssHeadAppend:           {"writeHead", 392, 21},
	ssHeadKeys:             {"writeHead", 395, 20},
	ssHeadSet:              {"writeHead", 400, 21},
	ssHeadChar:             {"writeHead", 411, 11},
	ssHeadStore:            {"writeHead", 436, 8},
	ssStoreMaxHeader:       {"storeHTTPOptions", 450, 5},
	ssStoreInsecure:        {"storeHTTPOptions", 455, 5},
	ssStoreRequest:         {"storeHTTPOptions", 460, 5},
	ssStoreHeaders:         {"storeHTTPOptions", 468, 5},
	ssStoreRange:           {"storeHTTPOptions", 475, 11},
	ssStoreKeepAlive:       {"storeHTTPOptions", 480, 5},
	ssStoreInterval:        {"storeHTTPOptions", 488, 5},
	ssStoreHost:            {"storeHTTPOptions", 496, 5},
	ssStoreJoin:            {"storeHTTPOptions", 504, 5},
	ssStoreReject:          {"storeHTTPOptions", 510, 5},
	ssTrackNew:             {"setupConnectionsTracking", 519, 26},
	ssTrackClear:           {"setupConnectionsTracking", 522, 5},
	ssTrackSet:             {"setupConnectionsTracking", 527, 5},
	ssTrackUnref:           {"setupConnectionsTracking", 527, 80},
	ssPreCloseIdle:         {"httpServerPreClose", 531, 10},
	ssPreClear:             {"httpServerPreClose", 532, 3},
	ssServerCall:           {"Server", 536, 41},
	ssServerOptions:        {"new Server", 544, 5},
	ssServerStore:          {"new Server", 547, 20},
	ssServerNet:            {"new Server", 548, 14},
	ssServerRequest:        {"new Server", 556, 10},
	ssServerConnection:     {"new Server", 564, 8},
	ssServerListening:      {"new Server", 565, 8},
	ssServerUnique:         {"new Server", 571, 26},
	ssCallOptions:          {"Server", 544, 5},
	ssCallStore:            {"Server", 547, 20},
	ssCallNet:              {"Server", 548, 14},
	ssCallRequest:          {"Server", 556, 10},
	ssCallConnection:       {"Server", 564, 8},
	ssCallListening:        {"Server", 565, 8},
	ssCallUnique:           {"Server", 571, 26},
	ssCloseServer:          {"Server.close", 577, 3},
	ssCloseApply:           {"Server.close", 578, 3},
	ssDisposePromisify:     {"Server.<computed>", 583, 10},
	ssDisposeCall:          {"Server.<computed>", 583, 32},
	ssCloseAll:             {"Server.closeAllConnections", 591, 42},
	ssCloseAllDestroy:      {"Server.closeAllConnections", 594, 27},
	ssCloseIdle:            {"Server.closeIdleConnections", 603, 42},
	ssCloseIdleDestroy:     {"Server.closeIdleConnections", 610, 27},
	ssSetTimeoutOn:         {"setTimeout", 617, 10},
	ssRejectNames:          {"Server.<computed>", 627, 27},
	ssRejectRemove:         {"Server.<computed>", 629, 15},
	ssRejectEnd:            {"Server.<computed>", 632, 13},
	ssRejectDestroy:        {"Server.<computed>", 634, 13},
	ssRejectDefault:        {"Server.<computed>", 640, 10},
	ssCheckExpired:         {"checkConnections", 649, 38},
	ssCheckTimeout:         {"checkConnections", 655, 7},
	ssConnID:               {"connectionListener", 662, 5},
	ssConnScope:            {"connectionListener", 661, 3},
	ssConnDebug:            {"connectionListenerInternal", 667, 3},
	ssConnTimeout:          {"connectionListenerInternal", 677, 12},
	ssConnOnTimeout:        {"connectionListenerInternal", 678, 10},
	ssConnAlloc:            {"connectionListenerInternal", 680, 26},
	ssConnLenient:          {"connectionListenerInternal", 683, 5},
	ssConnInit:             {"connectionListenerInternal", 688, 10},
	ssConnOnData:           {"connectionListenerInternal", 726, 10},
	ssConnOnError:          {"connectionListenerInternal", 727, 10},
	ssConnOnEnd:            {"connectionListenerInternal", 728, 10},
	ssConnOnClose:          {"connectionListenerInternal", 729, 10},
	ssConnOnDrain:          {"connectionListenerInternal", 730, 10},
	ssConnOnResume:         {"connectionListenerInternal", 735, 10},
	ssConnOnPause:          {"connectionListenerInternal", 736, 10},
	ssConnConsume:          {"connectionListenerInternal", 749, 12},
	ssSetEncoding:          {"socketSetEncoding", 763, 9},
	ssUpdateDrain:          {"updateOutgoingData", 768, 3},
	ssDrainMark:            {"socketOnDrain", 772, 49},
	ssDrainParserResume:    {"socketOnDrain", 778, 21},
	ssDrainResume:          {"socketOnDrain", 779, 12},
	ssDrainEmit:            {"socketOnDrain", 785, 9},
	ssTimeoutReq:           {"socketOnTimeout", 791, 50},
	ssTimeoutRes:           {"socketOnTimeout", 793, 33},
	ssTimeoutServer:        {"socketOnTimeout", 794, 37},
	ssTimeoutDestroy:       {"socketOnTimeout", 797, 10},
	ssCloseDebug:           {"socketOnClose", 801, 3},
	ssCloseFree:            {"socketOnClose", 802, 3},
	ssCloseAbort:           {"socketOnClose", 803, 3},
	ssAbortNew:             {"abortIncoming", 809, 17},
	ssAbortDestroy:         {"abortIncoming", 809, 9},
	ssEndFinish:            {"socketOnEnd", 815, 22},
	ssEndError:             {"socketOnEnd", 820, 19},
	ssEndEnd:               {"socketOnEnd", 822, 12},
	ssEndEnd2:              {"socketOnEnd", 828, 12},
	ssDataAssert:           {"socketOnData", 833, 3},
	ssDataExecute:          {"socketOnData", 836, 22},
	ssDataCommon:           {"socketOnData", 837, 3},
	ssTimeoutNew:           {"onRequestTimeout", 842, 30},
	ssTimeoutError:         {"onRequestTimeout", 842, 17},
	ssExecUnref:            {"onParserExecute", 850, 10},
	ssExecCommon:           {"onParserExecute", 852, 3},
	ssParserTimeoutEmit:    {"onParserTimeout", 856, 32},
	ssParserTimeoutDestroy: {"onParserTimeout", 859, 12},
	ssErrRemove:            {"socketOnError", 883, 8},
	ssErrCount:             {"socketOnError", 885, 12},
	ssErrNoop:              {"socketOnError", 886, 10},
	ssErrClient:            {"socketOnError", 889, 20},
	ssErrWrite:             {"socketOnError", 912, 12},
	ssErrDestroy:           {"socketOnError", 914, 10},
	ssCommonReset:          {"onParserExecuteCommon", 919, 3},
	ssCommonError:          {"onParserExecuteCommon", 924, 19},
	ssUpgradeBuffer:        {"onParserExecuteCommon", 930, 18},
	ssUpgradeData:          {"onParserExecuteCommon", 932, 12},
	ssUpgradeEnd:           {"onParserExecuteCommon", 933, 12},
	ssUpgradeClose:         {"onParserExecuteCommon", 934, 12},
	ssUpgradeDrain:         {"onParserExecuteCommon", 935, 12},
	ssUpgradeError:         {"onParserExecuteCommon", 936, 12},
	ssUpgradeTimeout:       {"onParserExecuteCommon", 937, 12},
	ssUpgradeUnconsume:     {"onParserExecuteCommon", 938, 5},
	ssUpgradeFinish:        {"onParserExecuteCommon", 939, 12},
	ssUpgradeFree:          {"onParserExecuteCommon", 940, 5},
	ssUpgradeCount:         {"onParserExecuteCommon", 944, 43},
	ssUpgradeSlice:         {"onParserExecuteCommon", 946, 26},
	ssUpgradeEmit:          {"onParserExecuteCommon", 950, 14},
	ssUpgradeDestroy:       {"onParserExecuteCommon", 953, 14},
	ssCommonPRI:            {"onParserExecuteCommon", 957, 12},
	ssCommonPause:          {"onParserExecuteCommon", 963, 19},
	ssClearEnd:             {"clearIncoming", 975, 11},
	ssFinishPublish:        {"resOnFinish", 982, 29},
	ssFinishAssert:         {"resOnFinish", 993, 3},
	ssFinishShift:          {"resOnFinish", 995, 18},
	ssFinishDump:           {"resOnFinish", 1001, 9},
	ssFinishDetach:         {"resOnFinish", 1003, 7},
	ssFinishClear:          {"resOnFinish", 1004, 3},
	ssFinishTick:           {"resOnFinish", 1005, 11},
	ssFinishDestroySoon:    {"resOnFinish", 1009, 14},
	ssFinishSocketEnd:      {"resOnFinish", 1011, 14},
	ssFinishSetTimeout:     {"resOnFinish", 1017, 14},
	ssFinishNext:           {"resOnFinish", 1022, 30},
	ssFinishAssign:         {"resOnFinish", 1024, 9},
	ssIncReset:             {"parserOnIncoming", 1041, 3},
	ssIncUpgradeCount:      {"parserOnIncoming", 1045, 26},
	ssIncPause:             {"parserOnIncoming", 1062, 14},
	ssIncNew:               {"parserOnIncoming", 1066, 15},
	ssIncPublish:           {"parserOnIncoming", 1080, 27},
	ssIncAssign:            {"parserOnIncoming", 1092, 9},
	ssIncFinish:            {"parserOnIncoming", 1097, 7},
	ssIncHost400:           {"parserOnIncoming", 1110, 11},
	ssIncHostEnd:           {"parserOnIncoming", 1111, 11},
	ssIncDrop:              {"parserOnIncoming", 1129, 14},
	ssIncDrop503:           {"parserOnIncoming", 1130, 11},
	ssIncDropEnd:           {"parserOnIncoming", 1131, 11},
	ssIncCount:             {"parserOnIncoming", 1137, 20},
	ssIncCheckContinue:     {"parserOnIncoming", 1138, 18},
	ssIncContinue:          {"parserOnIncoming", 1140, 15},
	ssIncRequestContinue:   {"parserOnIncoming", 1141, 18},
	ssIncCountExp:          {"parserOnIncoming", 1143, 25},
	ssIncCheckExpectation:  {"parserOnIncoming", 1144, 16},
	ssIncExpect417:         {"parserOnIncoming", 1146, 13},
	ssIncExpectEnd:         {"parserOnIncoming", 1147, 13},
	ssIncRequest:           {"parserOnIncoming", 1153, 12},
	ssResetTimeout:         {"resetSocketTimeout", 1163, 10},
	ssResumePause:          {"onSocketResume", 1175, 10},
	ssResumeStart:          {"onSocketResume", 1181, 18},
	ssPauseStop:            {"onSocketPause", 1188, 18},
	ssUnconsume:            {"unconsume", 1195, 14},
	ssUnconsumePause:       {"unconsume", 1197, 12},
	ssUnconsumeResume:      {"unconsume", 1198, 12},
	ssWrapOn:               {"socketListenerWrap", 1204, 54},
	ssWrapOnUnconsume:      {"socketListenerWrap", 1214, 7},
	ssWrapAdd:              {"socketListenerWrap", 1204, 54},
	ssWrapAddUnconsume:     {"socketListenerWrap", 1214, 7},
	ssWrapPrepend:          {"socketListenerWrap", 1204, 54},
	ssWrapPrependUnconsume: {"socketListenerWrap", 1214, 7},
	ssAssignRead:           {"assignSocket", 289, 14},
	ssDetachRead:           {"detachSocket", 300, 17},
	ssHeadRead:             {"writeHead", 350, 12},
	ssHeadCodeInt:          {"writeHead", 356, 3},
	ssRejectSent:           {"Server.<computed>", 625, 16},
}
