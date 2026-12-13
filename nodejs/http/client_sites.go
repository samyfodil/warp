package http

// csite is a call of _http_client that may run JavaScript or makes an error, at node's position: Go
// runs it in the frame node's function has there.
type csite uint8

const (
	cEmitError csite = iota
	cPublishError
	cValidateHost
	cNew
	cURLNew
	cURLOptions
	cIsURL
	cURLOptionsOf
	cAssign
	cNewAgent
	cAgentType
	cPathThrow
	cProtocolThrow
	cValidateHostname
	cValidateHost2
	cTimeout
	cAbortSignal
	cMethodType
	cMethodToken
	cMaxHeaderSize
	cInsecure
	cJoin
	cOnceResponse
	cObjectKeys
	cSetHeader
	cGetHostHeader
	cSetHostHeader
	cGetAuth
	cBufferFrom
	cBase64
	cSetAuth
	cGetExpect
	cExpectSent
	cStoreExpect
	cStoreArray
	cUnique
	cAddRequest
	cCreateConnection
	cOncreateNext
	cOncreateErr
	cNetCreate
	cOnSocketNew
	cCreated
	cOncreate
	cFinishObserver
	cFinishPerf
	cFinishStart
	cFinishTraceID
	cFinishTraceBegin
	cImplicitSent
	cImplicitStore
	cAbortTick
	cAbortDestroy
	cDestroyDump
	cDestroySocket
	cAbortNT
	cDrainEmit
	cCloseNew
	cCloseDestroy
	cCloseEmitRes
	cClosePush
	cCloseHadError
	cCloseEmitErr
	cCloseEmit
	cErrorEmit
	cErrorRemoveData
	cErrorRemoveEnd
	cErrorDestroy
	cEndEmit
	cEndFinish
	cEndDestroy
	cDataAssert
	cDataExecute
	cDataRemoveData
	cDataRemoveEnd
	cDataDestroy
	cDataEmit
	cUpRemoveData
	cUpRemoveEnd
	cUpRemoveDrain
	cUpRemoveCb
	cUpRemoveTimeout
	cUpSlice
	cUpCount
	cUpAgentRemove
	cUpRemoveClose
	cUpRemoveError
	cUpEmit
	cUpClose
	cUpDestroy
	cDoneRemoveData
	cDoneRemoveEnd
	cDoneRemoveDrain
	cIncDestroy
	cIncContinue
	cIncInformation
	cIncObserver
	cIncStopPerf
	cIncFinish
	cIncTraceEnd
	cIncOnEnd
	cIncOnFinish
	cIncOnTimeout
	cIncResponse
	cIncDump
	cKeepSetTimeout
	cKeepRemoveClose
	cKeepRemoveError
	cKeepRemoveData
	cKeepRemoveEnd
	cKeepAsync
	cKeepScope
	cOnEndRemoveCb
	cOnEndRemove
	cOnEndDestroySoon
	cOnEndEnd
	cOnEndAssert
	cOnEndAssert2
	cOnEndKeepAlive
	cTimeoutEmit
	cFinishedKeep
	cFreeClose
	cFreeEmit
	cTickAlloc
	cTickInit
	cTickOnError
	cTickOnData
	cTickOnEnd
	cTickOnClose
	cTickOnDrain
	cTickListen
	cTickEmit
	cReqTimeoutEmit
	cListenOnce
	cListenOn
	cListenOnce2
	cOnSocketTick
	cNTNew
	cNTEmitError
	cNTClose
	cNTFree
	cNTDestroy
	cNTFinished
	cNTFlush
	cDeferCall
	cDeferCallLater
	cDeferOnce
	cSetTimeoutListen
	cSetTimeoutDuration
	cSetTimeoutOnce
	cSetTimeoutSocket
	cSetTimeoutSocketOnce
	cSetSocketOnce
	cSetSocketTimeout
	cSetSocketTimeout2
	cSetSocketNow
	cSetNoDelay
	cSetKeepAlive
	cClearTimeout
	cOncreateTick
	cNTTick
	cFinishBase
	cDeferApply
	cDeferNow
	cNTDestroyNow
	cNTFinishedCb
	cCloseFree
	cErrorFree
	cEndFree
	cDataFree
	cUpFree
	cDoneFree
	nCSites
)

// clientSites are the sites' functions and positions in node v23.11.1's lib/_http_client.js; V8 shows
// a function with no name without one.
var clientSites = [nCSites]struct {
	name         string
	line, column int
}{
	cEmitError:            {"emitErrorEvent", 104, 11},
	cPublishError:         {"emitErrorEvent", 99, 33},
	cValidateHost:         {"validateHost", 123, 11},
	cNew:                  {"new ClientRequest", 138, 19},
	cURLNew:               {"new ClientRequest", 142, 30},
	cURLOptions:           {"new ClientRequest", 142, 13},
	cIsURL:                {"new ClientRequest", 143, 14},
	cURLOptionsOf:         {"new ClientRequest", 145, 13},
	cAssign:               {"new ClientRequest", 156, 15},
	cNewAgent:             {"new ClientRequest", 162, 13},
	cAgentType:            {"new ClientRequest", 170, 11},
	cPathThrow:            {"new ClientRequest", 185, 13},
	cProtocolThrow:        {"new ClientRequest", 190, 11},
	cValidateHostname:     {"new ClientRequest", 199, 41},
	cValidateHost2:        {"new ClientRequest", 200, 41},
	cTimeout:              {"new ClientRequest", 213, 20},
	cAbortSignal:          {"new ClientRequest", 217, 5},
	cMethodType:           {"new ClientRequest", 223, 11},
	cMethodToken:          {"new ClientRequest", 228, 13},
	cMaxHeaderSize:        {"new ClientRequest", 237, 5},
	cInsecure:             {"new ClientRequest", 242, 5},
	cJoin:                 {"new ClientRequest", 248, 5},
	cOnceResponse:         {"new ClientRequest", 255, 10},
	cObjectKeys:           {"new ClientRequest", 297, 20},
	cSetHeader:            {"new ClientRequest", 302, 14},
	cGetHostHeader:        {"new ClientRequest", 306, 23},
	cSetHostHeader:        {"new ClientRequest", 322, 12},
	cGetAuth:              {"new ClientRequest", 325, 31},
	cBufferFrom:           {"new ClientRequest", 327, 29},
	cBase64:               {"new ClientRequest", 327, 48},
	cSetAuth:              {"new ClientRequest", 326, 12},
	cGetExpect:            {"new ClientRequest", 330, 14},
	cExpectSent:           {"new ClientRequest", 332, 15},
	cStoreExpect:          {"new ClientRequest", 335, 12},
	cStoreArray:           {"new ClientRequest", 339, 10},
	cUnique:               {"new ClientRequest", 343, 26},
	cAddRequest:           {"new ClientRequest", 347, 16},
	cCreateConnection:     {"new ClientRequest", 371, 32},
	cOncreateNext:         {"new ClientRequest", 373, 11},
	cOncreateErr:          {"new ClientRequest", 376, 9},
	cNetCreate:            {"new ClientRequest", 380, 25},
	cOnSocketNew:          {"new ClientRequest", 380, 12},
	cCreated:              {"new ClientRequest", 384, 35},
	cOncreate:             {"", 366, 16},
	cFinishObserver:       {"_finish", 394, 7},
	cFinishPerf:           {"_finish", 395, 5},
	cFinishStart:          {"_finish", 408, 33},
	cFinishTraceID:        {"_finish", 413, 26},
	cFinishTraceBegin:     {"_finish", 414, 5},
	cImplicitSent:         {"_implicitHeader", 420, 11},
	cImplicitStore:        {"_implicitHeader", 422, 8},
	cAbortTick:            {"abort", 431, 11},
	cAbortDestroy:         {"abort", 432, 8},
	cDestroyDump:          {"destroy", 443, 14},
	cDestroySocket:        {"destroy", 447, 16},
	cAbortNT:              {"emitAbortNT", 453, 7},
	cDrainEmit:            {"ondrain", 460, 9},
	cCloseNew:             {"socketCloseListener", 478, 19},
	cCloseDestroy:         {"socketCloseListener", 478, 11},
	cCloseEmitRes:         {"socketCloseListener", 481, 9},
	cClosePush:            {"socketCloseListener", 483, 11},
	cCloseHadError:        {"socketCloseListener", 491, 27},
	cCloseEmitErr:         {"socketCloseListener", 491, 7},
	cCloseEmit:            {"socketCloseListener", 494, 9},
	cErrorEmit:            {"socketErrorListener", 518, 5},
	cErrorRemoveData:      {"socketErrorListener", 528, 10},
	cErrorRemoveEnd:       {"socketErrorListener", 529, 10},
	cErrorDestroy:         {"socketErrorListener", 530, 10},
	cEndEmit:              {"socketOnEnd", 542, 25},
	cEndFinish:            {"socketOnEnd", 542, 5},
	cEndDestroy:           {"socketOnEnd", 548, 10},
	cDataAssert:           {"socketOnData", 556, 3},
	cDataExecute:          {"socketOnData", 558, 22},
	cDataRemoveData:       {"socketOnData", 563, 12},
	cDataRemoveEnd:        {"socketOnData", 564, 12},
	cDataDestroy:          {"socketOnData", 565, 12},
	cDataEmit:             {"socketOnData", 567, 5},
	cUpRemoveData:         {"socketOnData", 574, 12},
	cUpRemoveEnd:          {"socketOnData", 575, 12},
	cUpRemoveDrain:        {"socketOnData", 576, 12},
	cUpRemoveCb:           {"socketOnData", 578, 31},
	cUpRemoveTimeout:      {"socketOnData", 579, 12},
	cUpSlice:              {"socketOnData", 584, 24},
	cUpCount:              {"socketOnData", 587, 13},
	cUpAgentRemove:        {"socketOnData", 591, 14},
	cUpRemoveClose:        {"socketOnData", 592, 14},
	cUpRemoveError:        {"socketOnData", 593, 14},
	cUpEmit:               {"socketOnData", 598, 11},
	cUpClose:              {"socketOnData", 601, 11},
	cUpDestroy:            {"socketOnData", 604, 14},
	cDoneRemoveData:       {"socketOnData", 613, 12},
	cDoneRemoveEnd:        {"socketOnData", 614, 12},
	cDoneRemoveDrain:      {"socketOnData", 615, 12},
	cIncDestroy:           {"parserOnIncomingClient", 638, 12},
	cIncContinue:          {"parserOnIncomingClient", 659, 11},
	cIncInformation:       {"parserOnIncomingClient", 662, 9},
	cIncObserver:          {"parserOnIncomingClient", 682, 40},
	cIncStopPerf:          {"parserOnIncomingClient", 683, 5},
	cIncFinish:            {"parserOnIncomingClient", 694, 35},
	cIncTraceEnd:          {"parserOnIncomingClient", 700, 5},
	cIncOnEnd:             {"parserOnIncomingClient", 709, 7},
	cIncOnFinish:          {"parserOnIncomingClient", 710, 7},
	cIncOnTimeout:         {"parserOnIncomingClient", 711, 10},
	cIncResponse:          {"parserOnIncomingClient", 716, 27},
	cIncDump:              {"parserOnIncomingClient", 717, 9},
	cKeepSetTimeout:       {"responseKeepAlive", 736, 12},
	cKeepRemoveClose:      {"responseKeepAlive", 739, 10},
	cKeepRemoveError:      {"responseKeepAlive", 740, 10},
	cKeepRemoveData:       {"responseKeepAlive", 741, 10},
	cKeepRemoveEnd:        {"responseKeepAlive", 742, 10},
	cKeepAsync:            {"responseKeepAlive", 749, 51},
	cKeepScope:            {"responseKeepAlive", 752, 3},
	cOnEndRemoveCb:        {"responseOnEnd", 767, 31},
	cOnEndRemove:          {"responseOnEnd", 768, 12},
	cOnEndDestroySoon:     {"responseOnEnd", 777, 16},
	cOnEndEnd:             {"responseOnEnd", 779, 16},
	cOnEndAssert:          {"responseOnEnd", 781, 5},
	cOnEndAssert2:         {"responseOnEnd", 783, 5},
	cOnEndKeepAlive:       {"responseOnEnd", 792, 5},
	cTimeoutEmit:          {"responseOnTimeout", 801, 7},
	cFinishedKeep:         {"requestOnFinish", 810, 5},
	cFreeClose:            {"emitFreeNT", 815, 7},
	cFreeEmit:             {"emitFreeNT", 817, 16},
	cTickAlloc:            {"tickOnSocket", 822, 26},
	cTickInit:             {"tickOnSocket", 826, 10},
	cTickOnError:          {"tickOnSocket", 845, 10},
	cTickOnData:           {"tickOnSocket", 846, 10},
	cTickOnEnd:            {"tickOnSocket", 847, 10},
	cTickOnClose:          {"tickOnSocket", 848, 10},
	cTickOnDrain:          {"tickOnSocket", 849, 10},
	cTickListen:           {"tickOnSocket", 855, 5},
	cTickEmit:             {"tickOnSocket", 857, 7},
	cReqTimeoutEmit:       {"emitRequestTimeout", 863, 9},
	cListenOnce:           {"listenSocketTimeout", 875, 16},
	cListenOn:             {"listenSocketTimeout", 877, 9},
	cListenOnce2:          {"", 878, 14},
	cOnSocketTick:         {"onSocket", 886, 11},
	cNTNew:                {"_destroy", 895, 15},
	cNTEmitError:          {"_destroy", 898, 9},
	cNTClose:              {"_destroy", 901, 11},
	cNTFree:               {"onSocketNT", 906, 16},
	cNTDestroy:            {"onSocketNT", 908, 25},
	cNTFinished:           {"onSocketNT", 908, 9},
	cNTFlush:              {"onSocketNT", 921, 9},
	cDeferCall:            {"onSocket", 940, 7},
	cDeferCallLater:       {"onSocket", 942, 19},
	cDeferOnce:            {"_deferToConnect", 947, 10},
	cSetTimeoutListen:     {"setTimeout", 958, 3},
	cSetTimeoutDuration:   {"setTimeout", 959, 11},
	cSetTimeoutOnce:       {"setTimeout", 960, 22},
	cSetTimeoutSocket:     {"setTimeout", 963, 5},
	cSetTimeoutSocketOnce: {"setTimeout", 965, 10},
	cSetSocketOnce:        {"", 965, 35},
	cSetSocketTimeout:     {"setSocketTimeout", 973, 10},
	cSetSocketTimeout2:    {"", 974, 12},
	cSetSocketNow:         {"setSocketTimeout", 977, 10},
	cSetNoDelay:           {"setNoDelay", 982, 8},
	cSetKeepAlive:         {"setSocketKeepAlive", 987, 12},
	cClearTimeout:         {"clearTimeout", 991, 8},
	cOncreateTick:         {"", 364, 34},
	cNTTick:               {"onSocketNT", 920, 5},
	cFinishBase:           {"_finish", 393, 37},
	cDeferApply:           {"callSocketMethod", 935, 7},
	cDeferNow:             {"_deferToConnect", 949, 5},
	cNTDestroyNow:         {"onSocketNT", 918, 5},
	cNTFinishedCb:         {"", 912, 11},
	cCloseFree:            {"socketCloseListener", 505, 5},
	cErrorFree:            {"socketErrorListener", 524, 5},
	cEndFree:              {"socketOnEnd", 546, 5},
	cDataFree:             {"socketOnData", 562, 5},
	cUpFree:               {"socketOnData", 582, 5},
	cDoneFree:             {"socketOnData", 616, 5},
}
