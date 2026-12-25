package eventloop

// The frames async_hooks' functions show in a stack trace: each runs the calls node's function makes
// in the frame that function shows there, at the line and column of node v23.11.1's lib file. An
// arrow node calls plainly shows no name ("" here).

// ahs is a call, or a throw, of one of node's async_hooks functions.
type ahs int

const (
	ahsTrampolineBefore ahs = iota
	ahsTrampolineDomain
	ahsTrampolineCall
	ahsTrampolineAfter
	ahsEmitInitNative
	ahsEmitHook
	ahsPromiseInit
	ahsPromiseInitDestroy
	ahsPromiseBefore
	ahsPromiseAfter
	ahsPromiseResolve
	ahsScopeNone
	ahsScope
	ahsEmitInitScript
	ahsEmitBeforeScript
	ahsEmitAfterScript
	ahsEmitAfterPop
	ahsPopAsyncContext
	ahsEmitBeforePush
	ahsPushAsyncContext

	ahsHookCtor
	ahsHookThrowInit
	ahsHookThrowBefore
	ahsHookThrowAfter
	ahsHookThrowDestroy
	ahsHookThrowPromiseResolve
	ahsCreateHook
	ahsResourceValidate
	ahsResourceTrigger
	ahsResourceManual
	ahsResourceBadID
	ahsResourceType
	ahsResourceInit
	ahsRunBefore
	ahsRunApply
	ahsRunAfter
	ahsBindValidate
	ahsBindMethod
	ahsBindLength
	ahsBoundRead
	ahsBound
	ahsStaticBindName
	ahsStaticBindNew
	ahsStaticBindCall

	ahsFrameBind
	ahsFrameSnapshot
	ahsFrameSnapshotArrow
	ahsFrameRunEnter
	ahsFrameRun
	ahsFrameExit

	ahsStoreInit
	ahsStoreBind
	ahsStoreSnapshot
	ahsStoreSnapshotArrow
	ahsStoreEnterEnable
	ahsStoreRunGet
	ahsStoreRunSame
	ahsStoreRunEnable
	ahsStoreRun
	ahsStoreExitOff
	ahsStoreExitDisable
	ahsStoreExit
	ahsStoreExitEnable

	ahsInitAll
	ahsInitAllThrow
	ahsRunHook
	ahsRunHookThrow
	ahsUseHook
	ahsStopHooks

	numAhs
)

const (
	scriptPromiseHooks  = "node:internal/promise_hooks"
	scriptInternalHooks = "node:internal/async_hooks"
	scriptHooks         = "node:async_hooks"
	scriptFrameStorage  = "node:internal/async_local_storage/async_context_frame"
	scriptHookStorage   = "node:internal/async_local_storage/async_hooks"
)

// ahSites is where each call is made, by which function.
var ahSites = [numAhs]struct {
	script, name, method string
	line, column         int
	construct            bool
}{
	ahsTrampolineBefore:   {script: scriptInternalHooks, name: "callbackTrampoline", line: 123, column: 5},
	ahsTrampolineDomain:   {script: scriptInternalHooks, name: "callbackTrampoline", line: 128, column: 24},
	ahsTrampolineCall:     {script: scriptInternalHooks, name: "callbackTrampoline", line: 130, column: 17},
	ahsTrampolineAfter:    {script: scriptInternalHooks, name: "callbackTrampoline", line: 134, column: 5},
	ahsEmitInitNative:     {script: scriptInternalHooks, name: "emitInitNative", line: 202, column: 43},
	ahsEmitHook:           {script: scriptInternalHooks, name: "emitHook", line: 235, column: 38},
	ahsPromiseInit:        {script: scriptInternalHooks, name: "promiseInitHook", line: 324, column: 3},
	ahsPromiseInitDestroy: {script: scriptInternalHooks, name: "promiseInitHookWithDestroyTracking", line: 328, column: 3},
	ahsPromiseBefore:      {script: scriptInternalHooks, name: "promiseBeforeHook", line: 342, column: 3},
	ahsPromiseAfter:       {script: scriptInternalHooks, name: "promiseAfterHook", line: 349, column: 5},
	ahsPromiseResolve:     {script: scriptInternalHooks, name: "promiseResolveHook", line: 364, column: 3},
	ahsScopeNone:          {script: scriptInternalHooks, name: "defaultTriggerAsyncIdScope", line: 457, column: 18},
	ahsScope:              {script: scriptInternalHooks, name: "defaultTriggerAsyncIdScope", line: 464, column: 18},
	ahsEmitInitScript:     {script: scriptInternalHooks, name: "emitInitScript", line: 505, column: 3},
	ahsEmitBeforeScript:   {script: scriptInternalHooks, name: "emitBeforeScript", line: 513, column: 5},
	ahsEmitAfterScript:    {script: scriptInternalHooks, name: "emitAfterScript", line: 519, column: 5},
	ahsEmitAfterPop:       {script: scriptInternalHooks, name: "emitAfterScript", line: 521, column: 3},
	ahsPopAsyncContext:    {script: scriptInternalHooks, name: "popAsyncContext", line: 559, column: 12},
	ahsEmitBeforePush:     {script: scriptInternalHooks, name: "emitBeforeScript", line: 510, column: 3},
	ahsPushAsyncContext:   {script: scriptInternalHooks, name: "pushAsyncContext", line: 543, column: 12},

	ahsHookCtor:                {script: scriptHooks, name: "AsyncHook", line: 76, column: 17, construct: true},
	ahsHookThrowInit:           {script: scriptHooks, name: "AsyncHook", line: 78, column: 13, construct: true},
	ahsHookThrowBefore:         {script: scriptHooks, name: "AsyncHook", line: 80, column: 13, construct: true},
	ahsHookThrowAfter:          {script: scriptHooks, name: "AsyncHook", line: 82, column: 13, construct: true},
	ahsHookThrowDestroy:        {script: scriptHooks, name: "AsyncHook", line: 84, column: 13, construct: true},
	ahsHookThrowPromiseResolve: {script: scriptHooks, name: "AsyncHook", line: 86, column: 13, construct: true},
	ahsCreateHook:              {script: scriptHooks, name: "createHook", line: 158, column: 10},
	ahsResourceValidate:        {script: scriptHooks, name: "AsyncResource", line: 169, column: 5, construct: true},
	ahsResourceTrigger:         {script: scriptHooks, name: "AsyncResource", line: 174, column: 29, construct: true},
	ahsResourceManual:          {script: scriptHooks, name: "AsyncResource", line: 176, column: 37, construct: true},
	ahsResourceBadID:           {script: scriptHooks, name: "AsyncResource", line: 182, column: 13, construct: true},
	ahsResourceType:            {script: scriptHooks, name: "AsyncResource", line: 193, column: 15, construct: true},
	ahsResourceInit:            {script: scriptHooks, name: "AsyncResource", line: 196, column: 7, construct: true},
	ahsRunBefore:               {script: scriptHooks, name: "runInAsyncScope", line: 209, column: 5},
	ahsRunApply:                {script: scriptHooks, name: "runInAsyncScope", line: 214, column: 14},
	ahsRunAfter:                {script: scriptHooks, name: "runInAsyncScope", line: 218, column: 9},
	ahsBindValidate:            {script: scriptHooks, name: "bind", line: 239, column: 5},
	ahsBindMethod:              {script: scriptHooks, name: "bind", line: 248, column: 42},
	ahsBindLength:              {script: scriptHooks, name: "bind", line: 256, column: 19},
	ahsBoundRead:               {script: scriptHooks, name: "bound", line: 245, column: 38},
	ahsBound:                   {script: scriptHooks, name: "bound", line: 245, column: 16},
	ahsStaticBindName:          {script: scriptHooks, name: "bind", line: 275, column: 17},
	ahsStaticBindNew:           {script: scriptHooks, name: "bind", line: 276, column: 13},
	ahsStaticBindCall:          {script: scriptHooks, name: "bind", line: 276, column: 62},

	ahsFrameBind:          {script: scriptFrameStorage, name: "bind", line: 12, column: 26},
	ahsFrameSnapshot:      {script: scriptFrameStorage, name: "snapshot", line: 16, column: 30},
	ahsFrameSnapshotArrow: {script: scriptFrameStorage, name: "", line: 16, column: 52},
	ahsFrameRunEnter:      {script: scriptFrameStorage, name: "run", line: 30, column: 10},
	ahsFrameRun:           {script: scriptFrameStorage, name: "run", line: 32, column: 14},
	ahsFrameExit:          {script: scriptFrameStorage, name: "exit", line: 39, column: 17},

	ahsStoreInit:          {script: scriptHookStorage, name: "init", line: 24, column: 22},
	ahsStoreBind:          {script: scriptHookStorage, name: "bind", line: 36, column: 26},
	ahsStoreSnapshot:      {script: scriptHookStorage, name: "snapshot", line: 40, column: 30},
	ahsStoreSnapshotArrow: {script: scriptHookStorage, name: "", line: 40, column: 52},
	ahsStoreEnterEnable:   {script: scriptHookStorage, name: "enterWith", line: 72, column: 10},
	ahsStoreRunGet:        {script: scriptHookStorage, name: "run", line: 79, column: 30},
	ahsStoreRunSame:       {script: scriptHookStorage, name: "run", line: 80, column: 14},
	ahsStoreRunEnable:     {script: scriptHookStorage, name: "run", line: 83, column: 10},
	ahsStoreRun:           {script: scriptHookStorage, name: "run", line: 91, column: 14},
	ahsStoreExitOff:       {script: scriptHookStorage, name: "exit", line: 99, column: 14},
	ahsStoreExitDisable:   {script: scriptHookStorage, name: "exit", line: 101, column: 10},
	ahsStoreExit:          {script: scriptHookStorage, name: "exit", line: 103, column: 14},
	ahsStoreExitEnable:    {script: scriptHookStorage, name: "exit", line: 105, column: 12},

	ahsInitAll:      {script: scriptPromiseHooks, name: "initAll", line: 31, column: 7},
	ahsInitAllThrow: {script: scriptPromiseHooks, name: "initAll", line: 40, column: 5},
	ahsRunHook:      {script: scriptPromiseHooks, line: 52, column: 9},
	ahsRunHookThrow: {script: scriptPromiseHooks, line: 61, column: 7},
	ahsUseHook:      {script: scriptPromiseHooks, line: 93, column: 5},
	ahsStopHooks:    {script: scriptPromiseHooks, line: 115, column: 7},
}
