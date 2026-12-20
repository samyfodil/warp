# 87. node's remaining lib in Go

Status: done (12-20): no lib JS of node's is left in warp. Follows docs/84 (net), 85 (http) and 86 (fewer API operations),
under the decision that warp's node API is Go behind the host interface (11-07). node v23.11.1
stays the oracle.

## Why

143 JavaScript files (50.3K lines) of node's lib are still loaded from nodejs/**/lib. Next's
request path runs a few of them on every request: AbortController and EventTarget (a signal a
request), timers, async_hooks and AsyncLocalStorage, validators, errors and util's helpers, perf's
now. The leaf profile of Next on .12 (12-14, profcg14) gives them 1.6% of the samples together, so
this program is not where Next's gap with node is; it is the design the node API was given, and each
module moved is one whose state warp controls.

## Method (as docs/84 and 85)

- Each module is Go with node's observable surface: the same exports in node's key order, the same
  classes (`goutil.Class`, prototype members with node's attributes, accessors and statics), the
  same errors (codes, messages, the frames node's functions throw them from, Runtime.FrameSite) and
  util.inspect output. node-recorded fixtures (nodetest) check every one, and the module's JS file
  is deleted in the same step.
- State only node's code reads (closures, module-level maps, `#private` fields, private symbols'
  values) is Go-native (docs/78, docs/86 means 3): internal fields of objects Go makes, read and
  written by index. A private-symbol property node defines stays a property, so
  Object.getOwnPropertySymbols lists node's keys. Its value is node's when something shows it: a
  MessagePort's inspection prints its kEvents and kHandlers, so those stay SafeMaps, which Go reads
  and writes with the js Map operations (V8's v8::Map, no JS run), their values Go records. Public
  state stays where node keeps it.
- A JavaScript lib file not moved yet that reads such state gets a Go function in place of the
  read, through the module's exports.
- Callbacks run where node runs them: a listener, a hook, `process.nextTick`; a method node looks
  up by name (`this[kNewListener]`) is still looked up, and run as Go directly when it is the
  module's own (docs/86 means 2).

## Steps (each: fixtures recorded from node on .12, the module's existing fixtures, Next smoke, A/B
of Next and the plain server on .12, 3 rounds)

1. internal/event_target and internal/abort_controller: Event, CustomEvent, EventTarget,
   NodeEventTarget, defineEventHandler; AbortSignal (abort, timeout, any, the transfer hooks),
   AbortController, aborted, the transferable variants. A target's `kEvents` is node's SafeMap of
   type to a Go type record that heads the type's linked list of Go listener records: dispatch walks
   it with the linked list's rules (a listener removed during the dispatch is skipped, one added
   after the last is not called).
2. timers (internal/timers, timers, timers/promises): Timeout and Immediate, the lists, the
   unref'd and refreshed timers, the promise forms.
3. async_hooks (internal/async_hooks, async_hooks, async_local_storage): AsyncResource, the hook
   registry, executionAsyncId and triggerAsyncId over the Go event loop.
4. validators, errors, util (internal/validators, internal/errors, internal/util, util,
   debuglog): the error classes and codes node's other modules throw, the validators' messages.
   The five files are 4.4K lines, and 60 to 73 of the lib files still loaded require each of
   internal/errors, internal/util and internal/validators, so each module keeps node's exports
   whole for them, and goes in its own sub-step: (a) internal/util (deprecate, promisify, once and
   the rest of its 56 exports; Go modules call Deprecate as Go: AsyncResource.prototype.bind wraps
   its accessor with it twice a bind), (b) internal/validators, (c) internal/errors (283 codes,
   their classes made as node's makeNodeErrorWithCode makes them, the exception factories, the
   stack helpers), (d) internal/util/debuglog, (e) util, internal/util/types and colors. A fixture
   per module checks every export under node with --expose-internals (the test hands warp the
   module), and the public API on top of it without.
5. perf (perf/observe, performance, usertiming, resource_timing, histogram, utils).
6. The rest, the largest first: util/inspect, the cjs and esm loaders, _tls_wrap and tls, readline,
   dgram, child_process, assert, worker and messaging, dns, cluster, v8, vm, source maps.

## Progress

- Step 1 (12-14): internal/event_target and internal/abort_controller are Go (nodejs/eventtarget,
  4.4K lines; the two JS files, 1,719 lines, deleted). Four node-recorded fixtures check them in
  both tiers: the classes' shapes and inspection, the kEvents and kHandlers Maps and their roots
  (event_shape), the listener rules and NodeEventTarget (event_dispatch), the errors and every frame
  node shows (event_errors), AbortController, AbortSignal and util.aborted (abort_api).
  events.getEventListeners and setMaxListeners read a target through the module's Go functions.
  Under it: the js Map and Set operations (V8's v8::Map and v8::Set), construct host frames
  (Runtime.ConstructFrameSite) with goutil's class shells hidden from traces (js.InternalScript),
  URL's constructor frames, and V8's positions for a failed private member access. A/B against the
  commit before on .12, 3 rounds: the plain server and the http client flat (instructions a request
  -0.8% to +0.7%); Next +0.3/+0.9/+0.7% instructions (24.14M to 24.29M), cycles -0.8/+1.0/-0.7%,
  `/` 200 with 4172 bytes on both. Next pays its event targets' Go: the next step looks at where.
- Step 2 (12-14): internal/timers, timers, timers/promises and internal/linkedlist are Go
  (nodejs/eventloop timerlib.go, timerlists.go, timerpromises.go, 3.1K lines; the five JS files,
  1,451 lines with priority_queue, deleted). A Timeout and an Immediate are born whole from object
  templates, already linked into their list or the immediate queue; the lists, the heap of their
  expiries (node's PriorityQueue, positions kept on the lists), knownTimersById and the immediate
  queues live in Go, and the loop's timer and check phases call processTimers and processImmediate
  as Go. The async hooks stay node's: with a JS hook on, init, before and after go through
  internal/async_hooks and its frames; without one, the loop's Go context stack. timers/promises'
  setInterval is an async generator on the agen engine streams' operators use (moved to
  nodejs/internal/agen to be shared); being a host function, it inspects as `[Function:
  setInterval]`, not node's `[AsyncGeneratorFunction: setInterval]`. streambase, net, http and
  AbortSignal.timeout call the timers as Go (eventloop.TimersOf). Three things the first cut paid
  for (Next +7.7% instructions): the loop's typed arrays JS shares (async_hook_fields,
  async_id_fields, async_ids_stack, immediateInfo, timeoutInfo) were found through Runtime.Bytes
  on every read, about 100 instructions each and some 40 an immediate; they are js.Views now
  (node's AliasedBuffer: the bytes' place found once, a detached check and an inlined slice a
  read). processImmediate and processTimers ran outside any handle scope, so every Value they made
  was pinned (a Go allocation, weak batches); they run in one as node's CheckImmediate and
  RunTimers do, each immediate and timer in its own (the queue's place kept in the queues' fields
  across them). And each timer list's object was a Keep pin, freed only by Go's collector, and its
  batch with it: under setTimeout/clearTimeout churn the heap grew 12 MB to 44 MB; a list holds a
  js.Global now, Reset when the list is dropped. Three node-recorded fixtures in
  both tiers: the classes, prototypes, properties and inspection of Timeout, Immediate and
  TimersList and of the modules' functions, with every warning and error frame (timers_shape); how
  they run, with refresh, intervals, a list growing while it runs, throws, immediates cleared from
  the queue, async_hooks' view and the active resources (timers_run); the promise forms, their
  signals and errors and scheduler (timers_promises). A/B against the commit before on .12, 3
  rounds: the plain server -2.4% instructions a request (1.207M to 1.178M), the http client
  keepAlive -2.3% (1.654M to 1.617M), without -2.6% (2.870M to 2.796M); Next -1.6/-1.2/+0.9%
  instructions (24.34M to 24.19M), cycles -1.5/-0.6/+0.5%, `/` 200 with 4172 bytes on both.
- Step 3 (12-15): async_hooks, internal/async_hooks, internal/promise_hooks and both
  internal/async_local_storage modules are Go (nodejs/eventloop, 3.4K lines; the five JS files,
  1,215 lines, deleted). The hook registry, the fields, id fields and id stack node shares with
  async_wrap (js.Views, as step 2's), AsyncResource, executionAsyncResource and the promise hooks live
  in Go; nextTick and queueMicrotask are async resources as node's are, each with its ids, its
  context around the call and its destroy hook. A tick's context is pushed only once something can
  see it (an id read, a hook, a nested context): the ticks queued since the last look get their ids
  in a batch, read off the callback queue's length. queueMicrotask has a fast variant machine code
  calls; its job is a raw method that runs the callback in the resource's frames without making the
  resource, unless a before or after hook is on or AsyncResource's runInAsyncScope or emitDestroy was
  replaced. Under it, in the runtime and js: `new Promise` runs the init promise hook as V8's
  PromiseConstructor does; observers of a callback queue's calls and QueueJobWith; a View read in
  place and as typed slices; a data property or a Map entry read without running code; the frames a
  raw body enters; a constructor with a fast variant; a job queued from a fast variant. Two
  node-recorded fixtures check it in both tiers: the module's surface, errors and frames
  (async_hooks_api), and the ids, triggers and hooks of ticks and microtasks (async_hooks_ticks).
  A/B against the commit before on .12, 3 rounds: the plain server +0.6% instructions a request
  (1.181M to 1.188M), the http client keepAlive flat (1.622M to 1.623M), without +2.1% (2.772M to
  2.830M); Next +1.05% (24.23M to 24.48M), `/` 200 with 4172 bytes on both. By operation (.12,
  instructions an operation): getStore 840 to 1,490, AsyncLocalStorage.run 10.2K to 11.5K, nextTick
  3.5K to 4.2K, queueMicrotask 2.6K to 6.4K (a job of a Go method that calls the callback back, where
  it was the callback's own job). Next pays about 88K instructions a request in the context
  bookkeeping's small helpers (47 pushes and 48 pops, 168 tick flushes a request) and about 50 more
  API calls a request. The first follow-up (12-16) makes AsyncLocalStorage.run a raw method that
  makes its frame with one construct (AsyncContextFrame's body with the class as new.target, not
  `new` of a host constructor that constructs the Map in turn), and reads the embedder's Map and Set
  lookups in place, not through the builtin's machine code: run 11.5K to 7.9K instructions (below
  the 10.2K before the step), getStore 1,490 to 1,190; Next -0.3% (24.51M to 24.44M), cycles -0.7%.
  The second (12-16) is for the rest, AsyncLocalStorage.snapshot() (twice a request, 83K
  instructions before the step, 161K after): a host function's length, name and prototype are
  appended with the engine's keys (Runtime.MakeConstructor for goutil's function expressions), not
  defined through the generic path, which looked each key up five times; and bind's deprecation
  message and code are made once. snapshot 161K to 108K, AsyncResource.prototype.bind 141K to 98K;
  Next -0.44% (24.44M to 24.33M), cycles -2.0%. Left against the commit before the step, +0.4%:
  queueMicrotask's job, a Go method calling the callback (about 54K a request; taking it back
  needs the native job drain to run the callback in the resource's frames), nextTick (about 26K),
  and util.deprecate, still node's JavaScript, which each bind calls twice (step 4).
- Step 4a (12-16): internal/util is Go (nodejs/util, 2.7K lines; the JS file, 896 lines, deleted),
  its 53 exports in node's order and shapes. The wrappers it makes a call (deprecate's,
  promisify's function and callback, once, getLazy, cachedResult, createClassWrapper, the lazy
  accessors) are instances of function templates (js.Runtime.NewConstructorTemplate, V8's
  default) whose arena data holds their state, run in node's frames with their callee (a method
  call names them "[as m]", captureStackTrace starts past them). bind and timers call deprecate as
  Go (util.Deprecate). Under it: process.emitWarning had no frames, so the warnings it made had
  none (captureStackTrace started past a frame that was not there); emitWarning,
  createWarningObject, emitWarningSync and doEmitWarning run in node's frames now, and
  internal/process/warning is a Go module. Two node-recorded fixtures in both tiers: every export
  of internal/util, its warnings and frames (internal_util), and emitWarning's frames
  (warning_frames). The port alone moved bind 96.3K to 88.9K instructions and Next not at all
  (+0.01/+0.00/+0.19%): node's deprecate cost about 20K a call, not the 40K step 3 guessed, and
  the Go one about 17K, a dozen js API operations at thousands of instructions each. A profile of
  bind found what they paid for, all generic: every host function made compared its code pointer
  with twenty builtins' through reflection to find its trait (about 1K a function; a table built
  once now); a define or `in` with a Go string key allocated the string the engine then interned
  (interned directly now); ToValue of a string went the generic conversion; and [[DefineOwnProperty]]
  of a key the object lacks looked it up five times (once now, defineAbsent). deprecate reads
  fn.prototype through an interned key. Against the commit before the step on .12: bind 97.1K to
  80.1K (83.7K before step 3), snapshot 108.9K to 91.4K; Next -0.66/-0.20/+0.10% instructions
  (24.36M to 24.30M), cycles -0.4/+1.4/+1.1%, `/` 200 with 4172 bytes on both. test262 the same
  with and without defineAbsent (51,605 of 51,692 pass), but for one timeout under load of a RegExp
  test that takes 7.7s alone in both builds.
- Step 4b (12-16): internal/validators is Go (nodejs/util/validators.go, 1.5K lines; the JS file,
  647 lines, deleted), its 35 exports in node's order and shapes: hideStackFrames' wrappedFn
  (constructible, length 0, its arrow function as withoutStackTrace) for 24, a function
  declaration's for five, and the six kValidateObject constants. A call that runs no code and throws
  nothing is answered at once, in a fast variant machine code calls and first thing in the slow one;
  any other runs the body as node's does, in node's frames (wrappedFn's at internal/errors 537:14
  over the arrow function's, moved to the line and column of each call and conversion that can run
  code or throw), and what it throws wrappedFn takes the stack of again from its caller after
  reading Error.stackTraceLimit, as node's catch does. The errors are internal/errors'
  HideStackFramesError classes. Go modules (net, http, console, the stream base, Web Crypto) call
  util.Validate by the validator's id, not the JS function they looked up at load. Under it, all
  generic: Error.captureStackTrace checks its target as V8 does (a primitive or any proxy is
  invalid_argument with no trap run, a non-extensible target "Cannot define property stack, object
  is not extensible" before a non-configurable stack's "Cannot redefine"), which the fixture found;
  js has the relational operators (Runtime.LessThan and GreaterThan, V8's Object::LessThan), Raw's
  null, boolean and array predicates, and Runtime.HasOwnProperty where answering runs no code.
  internal/util's normalizeEncoding runs an encoding that is not a string in its and slowCases'
  frames. One node-recorded fixture (validators) checks every export's shape, what each accepts,
  returns and throws, the conversions they run and their frames, in both tiers. A/B against step 4a
  on .12, 3 rounds: the plain server flat (+0.1% instructions a request, 1.187M to 1.188M), the
  http client keepAlive -0.7% (1.633M to 1.622M), without -0.5% (2.812M to 2.797M); Next first
  +0.50% (24.30M to 24.42M): a census found 24 validateInternalField calls a request
  (performance's brand checks) running the body in its frames, where node's JIT inlines the check.
  Answered at once now (the own property found through HasOwnProperty), Next is -0.38% (24.33M to
  24.24M, -0.26/-0.34/-0.53%), cycles +0.2%, `/` 200 with 4172 bytes on both: 47 validator calls a
  request, 46 from machine code, none through a body.
- Step 4c (12-16): internal/errors is Go (nodejs/util/errors*.go; the JS file, 1.9K lines,
  deleted), its 31 exports in node's order and shapes: the 284 codes of node's E table, each class
  made as makeNodeErrorWithCode makes it the first time codes[CODE] is read; the 39 message
  functions, run in node's frames at the line and column of each conversion, get and call that can
  run code or throw; SystemError and the exception helpers (UVException, ErrnoException,
  DNSException, AbortError, ...); the stack-trace callbacks and hideStackFrames. Go modules throw
  internal/errors' own classes: a code in node's table is an instance of its class, made with
  node's arguments or with the message the module formatted preset, and a code the table lacks has
  node's C++ shape (the realm's error with a code property), as the binding sites that emulate C++
  make it. The fake toString, FixStack, Restack and the goja-era argument helpers are gone. Under
  it, generic: a method call's receiver is named by its prototype chain when its constructor was not
  its new.target (a derived class's instance, Reflect.construct for another new.target), as V8 names
  it. One node-recorded fixture (internal_errors) checks every export, every code's class and message
  under each argument count, and the frames of every conversion, in both tiers. A/B against step 4b
  on .12, 3 rounds: Next flat (+0.05% instructions a request, 24.28M to 24.30M:
  +0.25/-0.08/-0.01%), cycles +0.8% (+1.7/+1.5/-0.7%, the box's noise), `/` 200 with 4172 bytes on
  both.
- Step 4d (12-16): internal/util/debuglog is Go (nodejs/util/debuglog.go; the JS file, 524 lines,
  deleted), its ten exports in node's order and shapes, NODE_DEBUG read as it loads. debuglog's
  logger is an arrow function with an enabled getter whose first call settles the section's debug
  function, as node's does; debug writes through colors' shouldColorize, inspect's
  formatWithOptions and process.stderr.write, each read off process at the call; formatTime
  converts what is no number where node's operators do; the timers call their store, hrtime and
  emitWarning as node's code does. console's own copy of formatTime is gone: it calls debuglog's.
  Under it, generic: a member past a call or `?.` sits at its dot, a parenthesized optional chain
  is "(intermediate value)", and a method call fails at V8's position with V8's message. One
  node-recorded fixture (internal_debuglog) checks every export, the patterns, loggers, timers,
  their output, warnings and frames, in both tiers. A/B against step 4c on .12, 3 rounds (the box
  at load 9): Next +0.42% instructions a request (24.32M to 24.43M: +0.15/+0.88/+0.24%), cycles
  -1.2% (-2.1/-0.9/-0.7%), `/` 200 with 4172 bytes on both.
- Step 4e (12-16): util, internal/util/types, internal/util/colors, internal/util/parse_args,
  internal/util/diff and internal/assert/myers_diff are Go (nodejs/util; lib/util.js, util/types.js,
  colors.js, the parse_args files, diff.js and myers_diff.js deleted: nodejs/util embeds no JS). The
  util module's exports are node's, in node's order and shapes, parseArgs, TextDecoder,
  TextEncoder, MIMEType, MIMEParams and diff as node's lazy properties (builtin
  DefineLazyProperties); each function runs in node's frames at the line and column of each
  conversion, get and call that can run code or throw. types' predicates answer from the value's
  kind, isKeyObject and isCryptoKey as crypto's keys.js does. The util binding gained getCallSites
  (node_util.cc's, from Runtime.CurrentStack). Under it, generic: a stack frame carries its script's
  id (V8's GetScriptId; a host frame's script has one too), Array.isArray folded to its predicate
  makes the real call over a proxy so its frame shows on a revoked one's throw, and
  internal/streams/utils' stream-kind predicates run in node's frames (isNodeStream read `on` before
  `write`, node's order is the other). TextEncoder and TextDecoder define decode and encode before
  their attributes and their toStringTag last, as node's prototypes have them. Fixtures
  util_module, internal_util_types, internal_util_colors, internal_util_parse_args,
  internal_util_diff and utils_frames are node-recorded, run in both tiers. One deviation stays: myers_diff over an input whose length
  is no number (a proxy of an array reaching util.diff) runs numerically where node's `+`
  concatenates. A/B against step 4d on .12, 3 rounds (load 6 to 8): Next +0.36% instructions a
  request (24.40M to 24.49M: +0.67/-0.15/+0.58%), cycles +1.1%, `/` 200 with 4172 bytes on both.
- Step 5 (12-16): node's perf files are Go, in the new nodejs/perf package, in three sub-steps.
  (a) internal/perf/utils, performance_entry and observe: PerformanceEntry, PerformanceNodeEntry,
  PerformanceObserver and PerformanceObserverEntryList with node's shapes, errors and frames; an
  observer's #private fields are internal fields, kObservers, kPending, the timeline buffers and
  the warned entry types the module's Go state, the observer counts written in the binding's
  Uint32Array as node's are. A dispatch looks up takeRecords, [kDispatch] and [kMaybeBuffer] on the
  observer as node does and runs Go when it finds the module's own. (b) perf_hooks,
  internal/perf/performance, usertiming and nodetiming: Performance, PerformanceMark,
  PerformanceMeasure and PerformanceNodeTiming; performance.now() is a fast method, which machine
  code calls without a Go transition once `this` has the brand (Next calls it about 24 times a
  request). (c) internal/histogram, event_loop_delay, event_loop_utilization, timerify and
  resource_timing (922 lines of JS deleted): a histogram's state stays the binding's handle; a
  timerified function is one of a constructor template whose data holds fn, the histogram and the
  function, its frames named by the function ("timerified f", Runtime.CalleeFrameSite); the
  utilization's arithmetic goes through goutil's operators (Mul and Div added), so strings, BigInts
  and mixes throw where node's do. Under it, generic: a JS throw reaching Go renders its stack when
  first read (5adbd5c0e), a function's prototype object is named by its chain (666255974), the
  performance binding's now is a method (105320180), and goutil.Destructure words a pattern's
  TypeError as V8 does. Fixtures perf_observe, perf_timing and perf_rest are node-recorded, run in
  both tiers. A/B on .12, 3 rounds each, `/` 200 with 4172 bytes throughout: (a) against step 4e,
  Next -0.1% instructions a request (24.44M to 24.42M), cycles -1.0%; (b) against (a), -0.3%
  (24.50M to 24.42M), cycles -0.1%; (c) against (b), -0.13% (24.48M to 24.45M:
  +0.14/+0.24/-0.77%), cycles -0.6% (-1.0/-0.1/-0.7%).
- Step 6 (12-16 to 12-20). (a) internal/util/inspect (2,494 lines) is Go in nodejs/util:
  inspect, format and formatWithOptions and the rest of its exports, every place node runs a
  caller's code (options' getters, custom inspectors, stylize, constructor names, getters,
  @@toStringTag, iterators, proxy traps through the real primordials, errors' fields and stacks)
  in node's order and frames; output built as Go strings. Under it, generic: an own property's
  descriptor and ForOf's BreakLoop in the js API, V8's TypeError for a sort comparator that is no
  function, and a prototype given a function before its first construct naming its instances as
  V8's initial map does. Deviations: a custom inspector or stylize gets a snapshot of the context;
  a patched Array.prototype method is not seen by the few loops node writes with plain array
  methods; getStringWidth of a non-string with a positive length throws without calling its
  charCodeAt. Fixture internal_inspect, node-recorded, both tiers. path and internal/url throw in
  node's frames (path's validate calls, fileURLToPath and its helpers).
  (b) The module loaders, in a new package, nodejs/modules: package_json_reader (its seven exports
  reading through the modules binding, the binding namespacing a package.json's path on Windows
  as node's ToNamespacedPath does), helpers (makeRequireFunction's require, resolve and
  resolve.paths from function templates whose data is the module; getBuiltinModule one function
  per runtime, process.getBuiltinModule helpers' own; toRealPath through node's realpath cache,
  which fs.realpathSync now takes under realpathCacheKey), typescript (warp is a build without
  amaro: past the validation assertTypeScript throws ERR_NO_TYPESCRIPT; internal/util reads
  noCrypto and noTypeScript once, as node does) and customization_hooks (module.registerHooks'
  ModuleHooks, the resolve and load chains, their validation and the buffer decoding; the hook
  lists stay the JS arrays the loaders read). 1,388 lines of JS deleted. Fixtures
  package_json_reader, helpers, typescript, customization_hooks (node-recorded, under
  --expose-internals, with Windows and darwin recordings where paths or the platform show) and
  register_hooks (module.registerHooks through require). cjs/loader and run_main followed
  (fixtures cjs_loader, run_main).
  (c) The ESM loader, from its leaves up: assert, formats, get_format, initialize_import_meta and
  shared_constants, then module_map's LoadCache and ResolveCache, then utils (the default
  conditions, the registries of vm's import() and import.meta callbacks under their referrers'
  symbols, and the callbacks module_wrap calls; initializeHooks and the import() callback are
  host functions shaped as async functions, which goutil.AsyncFunction brands so that
  types.isAsyncFunction, util.inspect, validatePlainFunction and the promise hooks' check see
  them as node's). Fixtures esm_leaves, esm_module_map and esm_utils, node-recorded,
  both tiers, with node's frames and microtask counts. create_dynamic_module followed (fixture
  esm_dynamic): the wasm translator's facade, whose functions keep reflect, evaluate and the ready
  callbacks in the data a FunctionTemplate gives each of them, so a facade pins nothing. load
  followed (fixture esm_load): defaultLoad is an async function as fs's are, on agen machines whose
  awaits resume in its frames (asyncfn.go), so its ticks and async traces are node's; node 23.11.1's
  load.js names an emitImportAssertionWarning that esm/assert does not export, and the port reads it
  as load.js does, so an importAssertions context throws the TypeError node throws. module_job
  followed (fixture esm_module_job): ModuleJob, ModuleJobSync and ModuleJobBase, whose async methods
  and _instantiate's addJobsToDependencyGraph run on the same machines, its per-request link
  callbacks and that arrow FunctionTemplate functions whose data holds what they close over. Its
  fixture found three engine bugs, fixed in the runtime first: a link error underlined the export
  name instead of V8's span, Module::Evaluate handed back an async module's body promise rather than
  its top-level capability a job later, and that body promise adopted an exported then. Left in
  (c): hooks, resolve, translators, worker and loader (3,678 lines). translators followed (fixture
  esm_translators): the map and its eleven translators, shaped as node's (named and anonymous
  functions with prototypes, arrows without, the async wasm one), whose ModuleWraps' evaluation
  callbacks and the require and require.resolve of a CommonJS module compiled here are
  FunctionTemplate functions carrying what they close over. Left in (c): hooks, resolve, worker
  and loader (3,124 lines). resolve followed (fixture esm_resolve): defaultResolve and the package
  exports, imports and legacy main resolution, their deprecation warnings (once per package and
  match, as emittedPackageWarnings keeps them), the realpath cache and the CommonJS hints of a
  failure, every call in node's frame. String operations on strings run in Go over UTF-16 units; a
  specifier that is no string goes through the primordials, as resolve.js does. Its segment
  patterns are resolve.js's with the i flag spelled out, since Go's (?i) takes ſ for s, which JS's
  non-unicode /i does not. The fixture found that fs's legacyMainResolve
  threw its errors as JS's NodeErrors, with [code] in the stack header; node's C++ throws them
  through THROW_ERR_*, so the stack header has no code. hooks followed (fixture esm_hooks).
  Hooks' chains of resolve and load hooks are JS objects behind private keys. Each nextResolve or
  nextLoad is an async host function that checks what its hook hands on and returns, in node's
  frames. That includes the importAssertions alias and its one-time warning, pluckHooks'
  globalPreload warning, and register, internal or imported. HooksProxy is ported whole. Its
  constructor still stops where hooks.js stopped, at InternalWorker, since warp runs no worker
  threads yet. loader followed (fixture esm_loader). ModuleLoader keeps its private fields and
  methods behind private keys: a private method's brand check gives V8's "Receiver must be an
  instance" error, and its frame shows the bare #name. The async arrows that import and
  executeModuleJob hand onImport.tracePromise are one host function each, bound to the call's
  state, so each call makes no Go closure. Their frames have V8's inferred name. The fixture found
  two engine bugs, fixed in the runtime. A module's frame showed while its dependencies were being
  evaluated, which V8 does before it enters the module. A module instantiated but not yet
  evaluated had no namespace (V8's GetModuleNamespace has one from instantiation): reading one
  now views placeholder bindings that the module's prologue adopts. Left in (c): worker (266
  lines).
  (d) internal/deps/cjs-module-lexer/lexer is require's port of the lexer (cjslexer.go), which warp's
  own loader already ran: parse, init and initSync. Its errors are lexer.js's, in its frames: the
  lexer follows its calls in a second lex of a source that failed, and parseCJS's catch adds where it
  stopped and loc. Fixed on the way to node's behaviour: its stacks grow as the JS arrays do (no
  "Nesting too deep."), an unterminated template is the ReferenceError of lexer.js's undefined
  syntaxError, quoted names decode as its sloppy eval does (octal escapes, \8 and \9, line
  continuations, \u{D800} dropped) and the source is read in UTF-16 code units, lone surrogates
  included. A non-string source fails as lexer.js's catch does; one with a charCodeAt of its own is
  lexed as the string it converts to. Deviation: lexer.js is sloppy-mode code, so its catch ignores
  a message or loc it cannot assign (on what a replaced global Error makes); here that throws.
  Fixture cjs_lexer, node-recorded, both tiers.
  (e) tls (12-17): tls, _tls_common, internal/tls/secure-context, _tls_wrap and
  internal/tls/secure-pair are Go in nodejs/tls, with node's shapes, frames and the native
  SecureContext's and TLSWrap's methods called through their objects as node's code calls them.
  tls has no JS left. Its operations from Go cost more than the JIT's JS did (about 4x on a
  handshake-heavy bench), the per-operation cost of the Go API.
  (f) readline (12-17): internal/readline/utils, emitKeypressEvents, interface, readline.js and
  readline/promises are Go in nodejs/readline; readline has no JS left. What its port shared moved
  to goutil.Lib and goutil.Run (interned keys, cached property names, a function's run in node's
  frame), for the ports that follow. 200k lines through 'line': 2.03 s (the JS readline.js on the
  Go internals: 2.18 s).
  (g) dgram (12-18): internal/dgram and dgram are Go (nodejs/net dgram.go, dgramsocket.go; the
  two JS files, 1,221 lines, deleted). Socket keeps its state object behind kStateSymbol as node's
  does, so its fields stay what a script reads and replaces; send's lookup, the queue before bind
  and connect's lookup run node's closures as host functions with their scope objects. Fixture
  dgram_public (node-recorded, both tiers): shapes, option reads, each method's errors and frames,
  lookups, the queue, listener frames and the deprecated accessors' warnings. A UDP ping-pong of
  50k round trips on .11: 13.2 to 13.4 s, against 11.3 to 11.5 s with node's JS dgram on the same
  binding (node 23: 5.9 s). On the way: udp_wrap read each datagram into a fresh 64 KiB buffer
  (from 16.6 s to 11.4 s for the JS dgram), goutil's lookups skip the maps, and Go bodies called
  in place take their arguments through Runtime.CallFunc, off the heap.
  (h) child_process, first half (12-18): the IPC channel, which warp lacked (fork and send threw
  ERR_METHOD_NOT_IMPLEMENTED). An IPC Pipe's stream reads with recvmsg and queues the descriptors
  that come with the bytes. Before onread, the first queued descriptor becomes the stream object's
  pendingHandle: a TCP, Pipe or UDP handle, by its socket's type. A write with a handle sends the
  handle's descriptor with SCM_RIGHTS, at once when the queue is empty, as uv_write2 does. stdio
  takes 'wrap' (a net handle's descriptor). An inherited descriptor that becomes fd 0, 1 or 2 is
  made blocking, as libuv's child does. A child started on process.execPath runs as node: the
  Invocation's NodeArgs (warp's node subcommand) go before its arguments. A forked warp child sets
  up its channel before its main module runs (run_main_module calls setupChildProcessIpcChannel).
  node's internal/child_process.js, internal/child_process/serialization.js and
  internal/socket_list.js run as they are. Fixture fork (node-recorded, both tiers, the child the
  test binary as node through nodetest.Main): both serializations, events, disconnects, internal
  messages, 2,000 messages and a 3 MiB one, the errors, and servers, sockets and dgram sockets
  sent. Next: those three files and child_process.js in Go, then Windows's IPC (libuv's framed
  named pipes; the child_process cases are not run on Windows yet).
  (i) child_process, second half (12-18): internal/socket_list, internal/child_process, its
  serialization and child_process.js are Go (nodejs/child_process); the module has no JS left. A
  forked child reads its channel and any other descriptor it inherited (hostos.Inheritor: fds above 2
  open without close-on-exec at start), as node's does. Fixtures ipc (malformed messages in both
  formats, _channel, Control, Symbol.dispose, socket lists) and reads (the frame of every read of an
  option: spreads, the for-in over env, template literals, an iterated execArgv, joined arguments),
  node-recorded. The port first ran a spawn with a 500-key env 4x slower than node's JS on warp:
  each key and item a for-in or for-of loop gave Go was pinned (a Go allocation each), now a local of
  the scoped call as V8's callbacks' handles are; pushes go through Value.Push, not a primordial
  call; a null-byte check that passes takes no frame. 4,000 such spawns on .11: 15.0 s to 5.0 s, node's
  JS 3.65 s. Real spawns, 1,000 each on .11: execFileSync 1.95 s (node's JS on warp 2.36 s, node
  3.44 s), execFile 2.70 s (2.63 s, node 3.48 s).
  (j) child_process on Windows (12-18): the channel is libuv's framed named pipe. Each write is a
  frame (a 16-byte header: flags, data length; then a socket's WSAPROTOCOL_INFOW and its delayed
  error when one goes with it; then the bytes) in one WriteFile; a bad header ends the channel with
  WSAECONNABORTED. Only TCP handles go (a server not yet listening is made to listen, keeping its
  error for the child, as uv_tcp_export does); anything else fails the write with ENOTSUP at once.
  The socket is shared to the pipe's peer, whose pid a parent knows from the spawn and a child reads
  from the pipe (GetNamedPipeClientProcessId, or the server's when it is the client). Spawn is
  uv_spawn's: stdio pipes are libuv's \\?\pipe\uv\ pairs (overlapped for an IPC or 'overlapped'
  entry), every descriptor goes in the C runtime's table (lpReserved2: count, a flags byte each,
  the handles) with only those handles inherited (PROC_THREAD_ATTRIBUTE_HANDLE_LIST), the
  environment block sorted as Windows compares names with the variables Windows needs added, the
  arguments quoted as quote_cmd_arg, CREATE_NO_WINDOW for a hidden child with no inherited stdio,
  the child in a kill-on-close job unless detached. A child reads its table at start
  (hostos.Inheritor: descriptors above 2 whose handle it still has, inheritable). A socket as stdio
  ('wrap') throws ENOTSUP, as node's does. A pipe write completes only once its overlapped WriteFile
  has, and its bytes count in writeQueueSize until then (hostos.PipeStreams.PipeWriting), as libuv's
  do: a child that sent 3 MiB and disconnected had the write canceled by the close. A kill that
  succeeds is the exit's signal (uv_process_kill sets exit_signal; the child's code is 1), so a killed
  child exits with signalCode 'SIGTERM' and a null code, as node's does. pipe_wrap's
  setPendingInstances and tcp_wrap's setSimultaneousAccepts are there on Windows. Fixtures fork and
  ipc run on Windows with node's Windows recordings (the dgram handle send fails with ENOTSUP; the
  unframed bytes ipc writes end the channel, with no message and no error); hostos tests the
  quoting against CommandLineToArgvW, the environment block, and a child's table (a pipe at 3, a
  closed 4, a file at 5).
  (k) The bindings' key order (12-18): Go map ranges had put the keys of internal bindings, their
  classes' prototypes and a few objects (getEmbedderOptions, getCipher, getEphemeralKeyInfo, the udp
  error context, the TLS error's library and reason, console's dirxml and groupCollapsed) in random
  order. They now go in node's C++ order (goutil.SetFuncs: the names in order; a class's constructor
  after its prototype's methods, goutil.DropConstructor and ConstructorLast; V8's sorted import
  attributes; the options table's values in node's order). Fixture binding_keys (node-recorded on
  Linux and Windows) checks the 48 bindings and prototypes whose keys are all node's. Every other
  binding differs only by what it lacks, save crypto, whose tls half (getSSLCiphers, SecureContext,
  the CA functions) comes after its x509 half (parseX509, the X509_CHECK flags) where node's comes
  before; that goes with the binding's port. What the bindings lack of node 23's:
  async_wrap setupHooks, setCallbackTrampoline, execution_async_resources; buffer 33 functions;
  builtins builtinCategories, config, getCacheUsage; config 8 keys; constants trace; contextify the
  three sigint watchdog functions; credentials the 12 posix functions; crypto ~240 keys and classes
  (warp has X509Certificate and keyObjects node has not); fs 48; heap_utils buildEmbedderGraph; icu
  5; js_stream JSStream's _externalStream; mksnapshot 2; performance the 2 GC-tracking functions;
  process_methods 21; task_queue 5; timers setupTimers; tls_wrap TLSWrap's endParser, enableTrace,
  loadSession, newSessionDone, getFinished, getPeerFinished, enablePskCallback, setPskIdentityHint,
  _externalStream; trace_events CategorySet; util 19; worker Worker; zlib 5 (and Zlib.prototype has
  a getAsyncId node's has not). event_symbols and internal_only_v8 are warp's (node 23 has neither).
  process_wrap's Process and signal_wrap's Signal keep their methods on each object, not the
  prototype; modules' getCompileCacheEntry and saveCompileCacheEntry keep nothing.
  (l) internal/util/comparisons (12-18) is Go (nodejs/util): isDeepEqual, isDeepStrictEqual and
  isPartialStrictEqual walk the values as node's do, in its order, reading what node reads, and run
  in node's frames where they call user code (getters, valueOf, Symbol.toPrimitive, iterators). The
  runtime gained Runtime.Equals (==) and own-property reads that run no code. Fixture comparisons is
  node-recorded.
  (m) assert (12-18): assert, assert/strict, internal/assert and internal/assert/{assertion_error,
  utils, calltracker} are Go (nodejs/assert); the six JS files (1,727 lines) are deleted. Each
  function runs in node's frame whenever it can run user code or throw; one whose check runs no code
  and passes takes none. ok's generated message reads the caller's source through the calls node
  makes (Buffer.allocUnsafe, fs.readSync, a StringDecoder) and finds the call with warp's parser in
  place of acorn (parser.TokenStarts, then parser.ParseExpressionAt from each token). rejects and
  doesNotReject are async machines whose continuations run in node's frames, so captureStackTrace
  cuts where node's does. CallTracker keeps its state in internal fields. The spreads and for-ofs
  over node's own arrays go through %ArrayIteratorPrototype% only once a script has patched the
  protocol (Runtime.ArrayIterationIntact, V8's array iterator protector). Fixture assert,
  node-recorded, checks the exports, every assertion passing and failing, the errors' messages,
  diffs, fields and frames, ok's source messages, AssertionError made directly, CallTracker, and the
  spreads through a patched iterator. What differs from node, each needing a script to patch node's
  internals: a patched StringDecoder export, RegExp.prototype[Symbol.replace] on Windows's CRLF
  normalization, ArraySpeciesCreate on getCalls' internal slice, and ToString of a non-string file
  name, which runs once where node's runs twice.
  (n) Export shapes (12-19): every function the public modules export is shaped as node's: a
  function declaration is constructible and owns a prototype; an arrow function, an async function,
  a method and a binding's function do neither, and node's arrows have no name (crypto's getCiphers,
  getCurves, getHashes, the RSA functions, timingSafeEqual). 80 Go functions had been made as methods
  (crypto's, zlib's, net's, diagnostics_channel's, process.finalization's and others); crypto.sign and
  verify are named signOneShot and verifyOneShot; crypto.Hash and Hmac are deprecate's wrappers
  (DEP0179, DEP0181); Blob's and the stream readers' prototypes have node's order; stdout and stderr
  share one dummyDestroy. Fixture export_shapes (node-recorded on Linux, macOS and Windows) checks the
  exports of every module warp has, skipping only what it lacks. Warp's AsyncLocalStorage is the async
  context frame one (node 24's default), whose prototype lacks the async_hooks one's _enable and
  _propagate.
  (o) WebAssembly (12-19): the namespace is node 23's whole: Tag, JSTag and Exception join it, on
  wazy's exception handling. A JS exception entering wasm is an exception of the JS tag carrying the
  value as an externref (a WebAssembly.Exception enters as its own), which catch_all and catch of
  JSTag catch; one leaving wasm throws the value it carries, or the WebAssembly.Exception of a wasm
  one, the same object each time it leaves (kept weakly). Its constructors are API functions
  (arguments and caller), and Module's statics have V8's order. Fixture exceptions is recorded with
  --experimental-wasm-exnref: wazy runs the exnref exception handling (try_table, throw_ref) that
  node 24 ships, and not the legacy opcodes (try, catch, rethrow, delegate) node 23 runs by default,
  which toolchains emitted for wasm exceptions until 2025: a wazy gap.
  (p) stream/consumers and sys (12-19): consumers' five async functions are agen machines, blob and
  text a for await (V8's "stream is not async iterable" for a source that is none), arrayBuffer,
  buffer and json an await of another, ticks as node's. Blob reads take node's ticks: node's reader
  pulls a blob's entries one at a time with a microtask between pulls (2n-1 for n entries), text()
  and bytes() are reactions to arrayBuffer's promise, and a slice keeps node's entries (it starts in
  the entry its start is in, or at the end of, as an empty piece). TextDecoder.decode words a
  non-BufferSource input by which of node's decodes gets it (decodeUTF8's "list" on the UTF-8 fast
  path, decodeLatin1's on windows-1252's, the ICU converter's after a stream: true call). sys is
  util with DEP0025.
  (q) internal/worker/io (12-19): MessagePort over NodeEventTarget (ref, unref, hasRef, close with a
  callback, its message events, inspect), setupPortReferencing's four listener closures, the worker
  stdio streams, receiveMessageOnPort, BroadcastChannel and markAsUncloneable run in node's frames:
  an assigned function is named by its inferred name for any receiver ("MessagePort.hasRef"), a
  getter or a symbol method bare. Ported with it: a port whose oninit throws closes and fails its
  MessageChannel (it was a channel without ports, its handle keeping the loop alive), a closed
  port's handle methods do nothing (node's detached wrap), the loop's handle and request wraps are
  a linked list as node's ListHead (forgetting one copied the whole list: 3.7 GB of Go allocation
  for 80k channels), and a FunctionTemplate's constructors make their prototype when first
  observed, as V8 and warp's JS functions do (368 to 144 bytes a closure). A channel is 6.7 KB of
  arena, node's 2.5 KB; 80k channels made and closed take 15 s, node 4 s.
  (r) internal/worker and worker_threads (12-19): Worker over EventEmitter (its options, the
  thread's script, env, resource limits, stdio piped to the process's, the ports to its parent and
  the LOAD_SCRIPT message, its events, terminate, ref and unref, the getters, getHeapSnapshot),
  InternalWorker, the environment data, process.chdir's shared counter, and worker_threads'
  exports, in node's frames: an arrow listener is named by its call's receiver ("MessagePort.
  <anonymous>"), the handle's onexit by its inferred name ("Worker.<computed>.onexit"), a spread in
  a call's arguments at the call. messaging has no JS left. A port's binding methods have Go bodies
  a port's Go calls run with no call, and CallFn caches each call site's body (bodyIn was 2.5% of a
  posting loop's samples, 0.8% after). A worker started and exited takes 85.5 ms (node's JS: 91.7,
  node 89.8); 1M worker.postMessage calls take 4.5 s (node's JS: 3.6 s, node 2 s): the method is
  four Go API operations at about 200 ns each where JIT code's inline caches take a few, so the
  Go API's per-operation cost is what the program owes next.
  (s) dns, dns/promises and internal/dns/{utils,callback_resolver,promises} (12-19): ResolverBase
  and the two Resolver classes (their symbol-keyed methods, the queries each a declaration named
  after its binding query), lookup and lookupService with their perf entries and DEP0118,
  setServers' address forms (utils' IPv6RE and addrSplitRE as Go string tests), the default
  resolver's bound methods, the lazy dns.promises, and promises' executors, in node's frames: a
  request's completion is named by its receiver and key ("GetAddrInfoReqWrap.onlookupall [as
  oncomplete]"), a bound query by the default resolver's class ("ResolverBase.queryA"). isIP of a
  string is Go; anything else calls internal/net's. warp's bootstrap now runs initializeDns, as
  node's prepareExecution does (the default result order was undefined), on the main thread and in
  workers. A FunctionTemplate's function may carry no data, V8's default, which the declarations
  take.
  (t) internal/net (12-19): isIP, isIPv4, isIPv6, makeSyncWrite's writer and isLoopback in node's
  frames. isIPv4 and isIPv6 run node's RegExpPrototypeTest on node's regexps, whose sources and
  identity a replaced RegExp.prototype.exec sees; a string is answered in Go instead while the regexp
  is unmodified (Runtime.RegExpExecUnmodified, V8's RegExpUtils::IsUnmodifiedRegExp) and no JS has
  held it, since that exec may recompile it. The IPv6 test is hand-written, checked against node's
  regexp. dns' setServers runs utils' addrSplitRE the same way (RegExpReplaceUnmodified for its
  replace) and calls isIP where node does: it had answered strings in Go even with exec replaced.
  (u) cluster and internal/cluster/{utils,worker,shared_handle,round_robin_handle,primary,child}
  (12-19): the primary (setupPrimary's settings and scheduling policy, fork with the worker
  process's env and inspect port, the worker's events and its removal, cluster.disconnect, the
  workers' messages: queryServer's handles, listening, close), the SharedHandle and
  RoundRobinHandle the workers' servers listen on, and a worker's side (_setupWorker, _getServer
  with a shared handle or a round-robin one's faux handle, the connections the primary hands over,
  disconnect and destroy), in node's frames ("Worker.destroy", "cluster._getServer",
  "handle.onconnection"). The module-private maps are SafeMaps the Go code reads with the Map
  operations, which run no JS; a handle's own maps are read through their methods, as node does.
  warp's run_main_module had not run initializeClusterIPC, so a worker never set itself up; it
  runs now, as node's prepareMainThreadExecution does. A host function's spread names its iterable
  in the TypeError as V8 does ("settings.execArgv is not iterable": Runtime.ForOfNamed, the host's
  side of V8's CallPrinter), and `x | 0` and `&` are goutil's BitOr and BitAnd. Two workers forked
  and listening take about 215 ms with node's JS or the Go port (node 97 ms), and 2000 round-robin
  connections 4.4 s with either (node 1.8 s): the gap to node is not in cluster's code.
  (v) internal/socketaddress and internal/blocklist (12-19): SocketAddress (its options read in
  node's order, toLowerCase of the family, parse through a replaceable URL.parse, the getters,
  inspect, clone and deserialize), BlockList (addAddress, addRange, addSubnet, check, rules, inspect,
  clone), and the Internal classes a clone is made with, in node's frames ("Object.check" for a {}
  receiver, "get address", "SocketAddress.isSocketAddress"). A first straight port cost twice what
  node's JS did; the work node's JS hands to the binding is done in Go where nothing observable can
  differ: the binding's constructors run directly (node takes them at load), detail and check run
  directly while the handle's prototype still has the binding's own (Runtime.DataProperty, as
  getStore checks Map.prototype.get), the getters read this[kDetail] and its key as own data
  properties (Runtime.OwnData) before falling back to their frames, options' own data properties
  are read the same way, an ASCII family is lowered in Go while String.prototype.toLowerCase is the
  primordial (non-ASCII text lowers to neither 'ipv4' nor 'ipv6'), and isSocketAddress's Go runs
  without a call while the class still has it; the fixture patches each of those and checks the
  slow paths. Runtime.Data lookups had been walking one probe chain: Go hashes an interface by its
  value alone, so every zero-size key type hashed alike; Data now keys by the key's type too
  (Validate's lookup fell from 8% of a construction's instructions to under 2%). On .12, per call,
  node's JS on warp / the Go port / node: new SocketAddress 15.5 / 19.5 / 4.9 µs, check(string)
  20.4 / 32.4 / 5.6 µs, check(SocketAddress) 0.95 / 1.07 / 0.16 µs, .port 0.24 / 0.60 / 0.07 µs.
  The rest is the Go API's per-operation cost (a local handle per OwnData, the VM's construct of a
  host class, an object template's instance, a getter's host call), which the per-op cost program
  owns.
  (w) tty and internal/tty (12-19): isatty, ReadStream and WriteStream as function constructors
  over net.Socket (callable without new, as node's), setRawMode, the WriteStream's size refresh and
  'resize', the readline cursor methods it loads lazily, and internal/tty's getColorDepth and
  hasColors, which read the environment's variables in node's order and at its positions
  (FORCE_COLOR's warning once per process, win32's os.release() split once, the CI signs through
  `[...].some`, which V8 names by the literal's elements when it is no function). A TTY on a
  descriptor that is no terminal fails with EBADF on Windows, as libuv's uv_tty_init there, and
  EINVAL elsewhere; the fixture is recorded on Linux and on Windows. Next on .12, 400 serial
  requests, 6 runs each: 15.42 s with the JS, 15.35 s with the Go.
  (x) v8, internal/heap_utils and internal/v8/startup_snapshot (12-19): the heap, space and code
  statistics straight from the Runtime's, setFlagsFromString, isStringOneByteRepresentation,
  getCppHeapStatistics, the heap snapshot functions and HeapSnapshotStream (a Readable over the
  snapshot's handle), queryObjects, the Serializer and Deserializer subclasses DefaultSerializer and
  DefaultDeserializer with their host-object methods (a typed array's index and bytes, read in place
  when aligned and copied when not, which needed the % operator: goutil.Mod), GCProfiler with its
  private field's brand check, serialize and deserialize, and the startup snapshot's checks and
  callbacks. ValueDeserializer.ReadHeader now takes only versions 13 to 15, as V8 12's does (it had
  taken any). A lib module's imports, function declarations and methods are now one helper
  (builtin.Take with Imp, Bind and Prim; goutil.Declare; goutil.Method.Into) where v8, child_process
  and net each had a copy. v8 is off Next's request path (it reads heap statistics per request only
  in dev): on .12, 400 serial requests, 6 runs each, 15.44 s with the JS and 15.67 s with the Go, and
  on a second run 15.58 s and 15.63 s.
  (y) vm, internal/vm and internal/vm/module (12-19): Script over ContextifyScript, createContext,
  the run functions, compileFunction and measureMemory, internal/vm's helpers, and Module,
  SourceTextModule and SyntheticModule over ModuleWrap, each in node's frames at node's positions
  (vm.js, internal/vm.js and internal/vm/module.js, 1,104 lines, deleted). ModuleWrap now takes the
  context, the line and column offsets (the runtime's NewSourceModuleAt: V8's ScriptOrigin offsets)
  and cachedData. A timeout or breakOnSigint bounds the run alone, nested runs too: RunContext from
  a host function arms its deadline and cancel for the JS it runs and ends there, as node's Watchdog
  does with TerminateExecution, and the CLI hands SIGINT to the innermost run that breaks on it.
  Fixtures module_frames and bounded_runs (node-recorded, both tiers). The Go API's cost showed in
  vm.runInContext (43 to 52 µs a call against the JS); Runtime.Data now looks a key up in a per-type
  cache, and createContext skips its option reads when there are none. On .12, gb94 to gb95: isContext
  0.60 to 0.46 µs, createContext(ctx) 0.86 to 0.53 µs, vm.runInThisContext 28 to 25 µs,
  vm.runInContext 52 to 50 µs; Next, 400 serial requests, 6 runs each, 15.57 s both.
  (z) source maps (12-19): internal/source_map/source_map (SourceMap), source_map_cache,
  source_map_cache_map and prepare_stack_trace, each in node's frames at node's positions (1,169
  lines of JS deleted). The runtime reads V8's magic comments: `//# sourceURL=` names a script in
  its frames, its eval origins and a fatal report's header, and `//# sourceMappingURL=` is the
  sourceMapURL of a Script, a module and a function, which vm and ModuleWrap now take from the
  compiled script. Node's ModifyCodeGenerationFromStrings callback hands eval'd and Function source
  to the cache while source maps are on, and allows what the context's codeGeneration.strings
  allows; a context keeps the engine's flag while they are off, so the callback costs nothing then
  (an allowed callback result without a source now compiles the original string, as V8's does). A
  fatal exception from a script with a map reports the original source's line. The cache map holds
  its entries through weak references to their module instances. Fixtures source_url,
  codegen_strings, source_map_frames, cache_frames, cache_map, prepare_frames and the exit cases
  header_source_map(_file) (node-recorded, both tiers, Linux and Windows). On .12, gb95 to gb96:
  Next, 400 serial requests, 6 runs each, 15.50 s and 15.43 s; vm.runInThisContext 28 to 24 µs and
  new Script 16 to 15 µs (the sourceMappingURL comes from the parser, not a scan of the source);
  with source maps on, a mapped Error.stack 401 to 382 µs (node 118), findSourceMap 28 to 25 µs
  (node 6.4), eval 12 to 20 µs and new Function 61 to 74 µs (node 3.4 and 7.5): the JS never had
  the callback, so eval'd code's maps were never cached. Of the callback's cost, the read of
  process.env.NODE_V8_COVERAGE that node makes per call (through the env interceptor) is most; the
  per-op cost program owns it. Direct eval itself is 13 µs with source maps off (node 0.6), much of
  it the eval origin's stack walk: a lever of its own.
  (aa) Small modules (12-19), each in node's frames: internal/buffer (FastBuffer and the prototype
  methods' assignments at node's lines, markAsUntransferable as a strict assignment that throws for
  a proxy), internal/constants and internal/options (the options binding read once per run; the
  options info's fields in node's order), module.js, internal/events/symbols (warp's own
  event_symbols binding gone), internal/process/task_queues (setupTaskQueue hands back the loop's
  nextTick and runNextTicks), internal/process/permission (a frozen null-prototype object; the
  binding answers as node's does without --permission), internal/per_context/messageport
  (emitMessage with kCurrentlyReceivingPorts set while the dispatch runs), internal/main/
  run_main_module (process.argv[1] resolved before setupUserModules, as node does, so a preloaded
  module sees the absolute path), internal/util/inspector (a build without the inspector, as node
  --without-inspector) and internal/navigator (the Navigator class's private fields as host data,
  its illegal constructor, getNavigatorPlatform). The Intl default locale became the host's as ICU
  reads it, which navigator.language and config's getDefaultLocale return.
  (ab) internal/per_context/domexception (12-19): DOMException, its message and name private fields
  of the instance (node's internalsMap), which are its brand: the constructor's reads of options in
  node's order (name, then 'cause' in options and options.cause), the template conversions of
  message and name, the getters' throwInvalidThisError (a TypeError with an ERR_INVALID_THIS code
  whose toString, a method each error gets its own of, names it), the codes and the constants. crypto
  carried a second DOMException class, Error's subclass with an own name, reachable only from a
  getRandomValues no export used; both are gone. Fixture domexception, against node's global class
  (node runs per-context scripts with their own parameters, so no require loads one). Deviation: a
  failed assignment to a constant names the class by its source text in V8's message; a class made in
  Go has none.
  (ac) internal/error_serdes (12-19): serializeError's five encodings, each step in its try as
  node's (an Error whose chain has one of the seven constructors, then a custom inspection, then
  v8.serialize, then util.inspect), GetConstructors, GetName and TryGetAllProperties up the chain
  with forEach's arrow over the real ArrayPrototypeForEach, so a getter or a proxy trap sees node's
  frames ("at node:internal/error_serdes:58:20 | at Array.forEach (<anonymous>) |
  at TryGetAllProperties (...:54:3)"); and deserializeError, its custom-inspected object's arrow
  named by its key. v8's serialize and deserialize, util's inspect and assert are read on first
  use, as node's ??= does. Fixture error_serdes (node-recorded with --expose-internals) checks
  the bytes, the rebuilt values, the traps' order and frames, and deserializeError's failures.
  (ad) internal/mime (12-19): MIMEType and MIMEParams, their private members as js.Private keys
  (goutil's Run.PrivateGet, PrivateSet and Brand give V8's messages for an object without them:
  "Cannot read private member #type ...", "Receiver must be an instance of class MIMEParams"). The
  parse works on the string's UTF-16 code units as node's regular expressions do (an invalid index
  counts code units); MIMEParams parses its string on first use. Its entries, keys and values are
  Go generators delegating to the SafeMap iterator of #data as node's yield* does: throw while
  suspended is yield*'s TypeError for an iterator with no throw method, in the generator's frame.
  The machinery of Go generator functions, which readline's emitKeys and child_process's
  parseChannelMessages each had a copy of, is goutil.GeneratorFunction now, and both run on it.
  Fixture mime (node-recorded). Deviation: a Go generator's next, return and throw are those of an
  object standing for %GeneratorPrototype% (one per runtime), which inherits from it: V8's own
  methods take only the VM's generators. So Object.getPrototypeOf(f.prototype) is that object, not
  %GeneratorPrototype%, which is in the chain one step further up.
  (ae) internal/data_url (12-19): dataURLProcessor in node's frames. URLSerializer reads href, hash
  and the hash's length in node's order; lazyEncoder makes its TextEncoder once and calls the encode
  the instance has when called; percentDecode decodes a Uint8Array in Go and anything else (a
  patched encode's array or array-like) through node's steps, each read, comparison and conversion
  at its place (isHexCharByte and hexByteToNumber frames included); isomorphicDecode goes through
  StringFromCharCodeApply in chunks of 65535, forgivingBase64 through Buffer.from as node calls it
  (the body a view of its pool); the MIME type through MIMEType, text/plain;charset=US-ASCII when it
  does not parse. Fixture data_url (node-recorded with --expose-internals). Its 70000-byte body
  found a runtime bug: a core builtin's Go entry handed a call of 65535 or more arguments the low 16
  bits of its count (String.fromCharCode, fromCodePoint and concat through apply or spread). The JS
  entry now saturates the count at mem.HdrCoreArgc as the Python one did (TestCoreManyArgs).
  (af) internal/webidl (12-19): type, the converters, convertToInt, evenRound, makeException and the
  four converter factories, each function in its frame with node's reads, calls and conversions at
  their places: the options' signed, enforceRange and clamp reads, pow2's comparison and shift for
  a bitLength that is no Number, the template conversions of makeException's prefix, context and
  message, codedTypeError's ObjectAssign, an enum's SafeSet and String, a dictionary's toSorted and
  its comparator (an arrow), the sequence's iterator protocol (V?.[SymbolIterator], iter?.next, done,
  value) and the spreads of opts at their argument, an interface's isPrototypeOf. A Number takes Go
  arithmetic between those steps, node's quirks kept: an unsigned 8-bit -1 is -1 (JS % keeps the
  dividend's sign), evenRound(-0.6) is 0 and an enforced -0.5 is -0. The made converters are
  closures over the function each made with them. Fixture webidl (node-recorded with
  --expose-internals) checks shapes, every kind through type, the convertToInt matrix (4 bit
  lengths, 9 option sets, 44 values), the factories' reads in order and their throws' frames. Its
  bitLength 33.5 found an engine difference: node 23's V8 (12.4) computes Math.pow and ** with its
  own pow (fdlibm's), V8 13 with the C library's (--use-std-math-pow), which warp had, an ulp apart
  on some inputs (2 ** 33.5). The runtime has V8's own pow as FeatureStdMathPow off (Go, and the
  MathPow kernel by mem.HdrLegacyPow), node turns it off, and the compiler folds a constant ** only
  where the two pows agree. Its reference (fdlibm legacypowref, 5625 points of node 23 on x86-64)
  is V8's C as written; node's macOS arm64 build fuses some of its products and answers one of
  those points an ulp apart, which warp does not reproduce.
  (ag) internal/process/promises (12-20): node's rejection handling on the promise reject callback.
  promiseRejectHandler is the VM's callback, so unhandledRejection, handledRejection and the
  deprecated 'multipleResolves' (DEP0160) ticks run synchronously inside the operation, in node's
  frames, and processPromiseRejections reports at the end of a checkpoint. The pending and the
  asynchronously handled rejections are arena Maps; a rejection's reason, domain and async context
  frame are private slots of its promise. UnhandledPromiseRejection and the two warnings are Error
  subclasses as node defines them. Every --unhandled-rejections mode is ported; only throw, the
  default, can run until warp takes node's options. A callback scope's close now runs the microtasks
  whenever no tick is queued, as InternalCallbackScope::Close does. The frames of a promise's
  resolving functions and of Promise.prototype.finally's thunks are V8's (<anonymous> builtin frames,
  runtime commits apart). Fixture callback_scope.
  (ah) internal/process/per_thread (12-20), with the whole process_methods binding (28 natives and
  hrtimeBuffer, where warp had 8): hrtime, hrtimeBigInt, ref, unref, wrapProcessMethods,
  buildAllowedFlags and toggleTraceCategoryState, each in node's frames. process's methods are what
  node's bootstrap puts there: the natives as they are (dlopen, uptime, reallyExit, _kill, ...) and
  wrapProcessMethods' closures over the binding, each call with its own scope and Float64Arrays. A
  wrapper whose binding function is still the native computes the values in Go instead of calling
  it; one replaced by a test is called with the array. buildAllowedFlags makes a fresh frozen
  NodeEnvironmentFlagsSet class per call, a Set subclass whose methods run in node's frames (forEach's
  arrow under Array.forEach). process.exitCode's setter throws in bootstrap/node's frame. Fixture
  per_thread (node-recorded with --expose-internals): the exports' shapes and identities, hrtime's
  reads through getters, holes, a Proxy and valueOf, wrapProcessMethods over a logging Proxy binding
  (its destructuring order, each wrapper's reads, calls and arrays), kill and exit through a replaced
  _kill and reallyExit, the flags class, and the frames of process's own methods.
  (ai) internal/process/execution (12-20): evalScript, evalModuleEntryPoint and their TypeScript
  forms, readStdin, tryGetCwd, and the global uncaught exception handler with its capture callback,
  in node's frames. process._fatalException, setUncaughtExceptionCaptureCallback and
  hasUncaughtExceptionCaptureCallback are the module's own functions over one exceptionHandlerState;
  before, the event loop kept a second capture state, so run_main's check never saw a callback set
  through process. The loop's handler is gone; the handler emits its events, schedules its noop
  immediate and runs the after hooks through internal/async_hooks as node's does. The util binding
  has shouldAbortOnUncaughtToggle. The capture callback leaves process.report alone (not in warp).
  Fixture execution (node-recorded with --expose-internals): the exports and their identities with
  process's, tryGetCwd with a throwing process.cwd, the capture callback's checks and frames in
  _fatalException, readStdin over a stand-in stdin, evalScript's module, globals, wrapper and
  frames, syntax detection, and evalModuleEntryPoint. execution's load takes what node's module
  requires, internal/async_hooks among them; a rejection's report no longer assumes that module
  loaded once the async_wrap binding exists (a promise has no async ids before it).
  (aj) internal/process/pre_execution (12-20): prepareMainThreadExecution, which run_main_module now
  calls as node's does, prepareWorkerThreadExecution, which the worker's main calls,
  prepareShadowRealmExecution, setupUserModules, loadPreloadModules, initializeFrozenIntrinsics and
  markBootstrapComplete, each step of prepareExecution in node's frame and order. The process object
  is built patched (the native patchProcessObject's properties, argv0, argv[0]), so patchProcessObject
  does the rest: exitCode and _exiting reset, argv[1] expanded, the global console bound, the option
  aliases. The default 'warning' listener moved from the process object's build to
  setupWarningHandler, and navigator from the web globals to setupNavigator; the util binding has
  its DEP0103 type checkers; NODE_V8_COVERAGE is resolved. setupSQLite, initializeReport and
  initializeReportSignalHandlers stay out with node:sqlite and process.report. Fixture pre_execution
  (node-recorded with --expose-internals): the exports, and the steps run again in a running process
  (setupUserModules' assertion, the main entry, a 'warning' listener per run, navigator, the worker's
  and the ShadowRealm's assertions).
  (ak) internal/legacy/processbinding (12-20), which warp lacked, so process.binding('util') and
  process.binding('natives') threw: util() is util.types' sixteen legacy type checkers, natives() the
  builtins binding's sources with its configs. The binding's natives and builtinIds are native data
  properties, fresh on every read, as node's are. Fixture processbinding.
  (al) internal/bootstrap/realm (12-20), the builtin loader itself: process.moduleLoadList, binding
  and _linkedBinding, internalBinding, BuiltinModule (its SafeMap of modules, the SafeSets of the ids
  users may require, the static and prototype methods, the ESM facade) and requireBuiltin, in node's
  frames; its state lives in the realm's objects as node's does. The Runtime's realm makes its
  bindings and runs its modules in Go: builtin.Require and Binding call it directly (no call into a
  JS requireBuiltin), a module written in Go runs with no function made for it, a binding made from
  Go is recorded in moduleLoadList as lib code's internalBinding records it, and a loaded module's
  exports come back with no frame entered. compileFunction('internal/bootstrap/realm') gives the
  realm's function, which runs a realm over the process and bindings it is called with, as node's
  does. With it: internal/test/binding, which warp lacked; GetInternalBinding's and
  GetLinkedBinding's ERR_INVALID_MODULE errors; builtinIds without the ids it listed twice (an
  internal module also registered as a core module); DefineLazyProperties keeps the id and keys its
  getters read after the caller returned. Fixture realm (node-recorded with --expose-internals): the
  process's loaders, and a realm compileFunction made run over a process and bindings of the test's.
  (am) internalBinding('builtins') in full (12-20): builtinCategories (src/node_builtins.cc's
  GetBuiltinCategories over warp's ids), config (the serialized config.gypi, recorded per platform by
  builtinsconfig.gen.js; process.config is now parsed from it, as node.js parses it, in place of a
  recording of its own) and getCacheUsage (every builtin compiled without a code cache, none being
  built in, and the modules of node's startup snapshot). The binding is frozen, as node freezes it,
  and so is permission's; natives, builtinIds and builtinCategories stay native data properties,
  made afresh on every read (the runtime keeps a native data property native through a freeze or a
  define of its attributes, as V8 keeps an AccessorInfo). Every binding's exports is now an instance
  of its own template's constructor, a function of no name owning arguments and caller as V8's API
  functions do (js.FunctionTemplate.LegacyAccessors), as GetInternalBindingExportObject makes them;
  constants keeps its null prototype. Found on the way: the option table had been recorded with the
  --expose-internals its generator runs under, so since pre_execution's port every program had
  node's internals exposed (require('internal/util') loaded, builtinModules listed 162 internal
  ids). Fixture builtins_binding.
  builtinIds is warp's 220 ids against node's 353: node's internal modules that warp's Go modules
  do the work of without the ids (internal/crypto/*, internal/fs/*, internal/http2/*,
  internal/test_runner/*, internal/main/*, internal/repl/*, internal/debugger/*, internal/inspector/*,
  internal/process/promises and others), the deps (acorn, undici, minimatch, amaro, the v8 tools),
  and the public modules below; warp alone has internal/fetch and internal/net/{server,socket}.
  (an) internal/modules/esm/worker (12-20), the hooks thread module.register starts:
  setupModuleWorker, its process.exit that wakes the main thread first, initializeHooks' outcome
  posted, handleMessage (a hook's answer or its error serialized, a primitive thrown as itself, a
  source's ArrayBuffer transferred unless marked untransferable, a failed post answered with its
  error), the polling of the port between messages, beforeExit's never-settle answers, and
  errorHandler; an async function in Go (modules/asyncfn.go), so a hook's error shows `async
  handleMessage` as node's does. No fixture had run module.register end to end: register_worker,
  register_never and register_uncaught do, and passed on node's JS before the port. Node takes a
  request either as the port's message event or by polling it, whichever comes first, so the
  fixtures cut a stack at handleMessage.
  (ao) crypto's internal/crypto/hashnames, util, keys and x509 (12-20): normalizeHashName and its
  table; util's exports in node's order (the hash cache and getCachedHashId, getCiphers, getCurves
  and getHashes as OpenSSL lists them, setEngine, secureHeapUsed, jobPromise with onDone bound
  through the primordial, normalizeAlgorithm returning webidl's dictionary, BufferSources copied
  where node copies them, validators at their frames); keys' parse*KeyEncoding, prepare*Key and
  importGenericSecretKey; and X509Certificate and InternalX509Certificate with their
  [kInternalState] maps, getFlags and node's frames on every read and call. crypto has no lib JS left
  and no embedded lib. Found on the way: an empty secret key reported type 'public' and exported
  and compared as none (keyData told secret by a nil slice); parseX509 failed every input with
  "header too long", where node's X509Pointer::Parse reads PEM, then DER, and reports the PEM
  pass's first error (ossl.ParseX509; tls shares its reader and OpenSSLError); InternalCryptoKey was
  a plain function of length 0, node's is a class of length 4 whose prototype names CryptoKey its
  constructor; webidl.converters held no converters, so a frame took the first dictionary's name
  that ran at its line (each dictionary now has its converter, which a frame is the call of); and a
  strict write failing on a lazy data property computed its value (runtime, 2315b4edf). Fixture
  internals (505 lines).
  (ap) internal/per_context/primordials (12-20), the last lib file: the copies in node's order
  (statics renamed, Promise's bound, prototypes' members uncurried, accessors in Get and Set
  halves, the varargs' Apply forms), the Safe classes made by makeSafe (their iterator methods
  wrapped in SafeIterator classes made as node's createSafeIterator makes them), the SafePromise
  helpers settling on node's ticks, RegExpLikeForStringSplitting, hardenRegExp and
  SafeStringPrototypeSearch, each in its frames in primordials.js. The builtin loader no longer
  compiles source: every builtin id is an internal module or a core module written in Go, and
  internalBinding('builtins').natives is empty. Making the primordials takes 19.3ms a Runtime
  against 22.2ms for node's JS on warp (.12, 4 rounds each), 363KB against 426KB; the build runs
  in a HandleScope per intrinsic, so its locals die with each. Fixture primordials (265 lines of
  node's output) checks the object, every kind of copy, the Safe classes and helpers and their
  errors in both tiers. Found on the way: builtins took their own keys sorted or in install order,
  where V8 has its own (Reflect.ownKeys(Promise), Intl.Locale.prototype's getters), so the copies
  came out in another order; the runtime now orders them as V8 12.9 does (2d03595d3). Next A/B
  (.12, 3 rounds each): main 24.67M instructions and 51.15M cycles a request, the key order
  24.71M and 51.18M, the primordials in Go 24.66M and 50.97M: neutral.
  (aq) node's command line (12-20), nodejs/internal/builtin/cliargs.go: `warp node` reads its
  arguments as node's InitializeNodeWithArgsInternal does before any JavaScript runs. The
  variables HandleEnvOptions reads; --env-file and --env-file-if-exists (the whole argv scanned, a
  later file winning, its NODE_OPTIONS taken); the config file (--experimental-config-file,
  --experimental-default-config-file); NODE_OPTIONS over both; then argv. OptionsParser::Parse with
  node's aliases and implications, CheckOptions, then V8's own parse of the flags left (flags.cc
  and its messages, over the flag tables recorded per architecture from node's --v8-options), what
  V8 leaves a bad option; exit 9, or 12 for --security-revert and --disable-proto. getOptionValue
  answers the parse, process.execArgv is node's, and StartExecution picks the main as node does:
  --eval and --print (eval_string), stdin (eval_stdin), the main module; the mains not ported
  (inspect, print_help, prof_process, check_syntax, test_runner, watch_mode, repl) say so. A Worker
  parses its execArgv and its env's NODE_OPTIONS as Worker::New does: the per-isolate parser, which
  knows no per-process option, and V8's flags refused in an execArgv, the errors the constructor's
  ERR_WORKER_INVALID_EXEC_ARGV. --max-old-space-size and --stack-size size the arena and the call
  stack as a Worker's resourceLimits do. V8's flags are the process's, one store its threads
  share (builtin/engineflags.go), with V8's implications enforced at the start only, over a flag
  given too (--harmony and --js-staging the staged features, --expose-gc-as --expose-gc): the
  features node's V8 has behind a flag (--harmony-temporal, --harmony-shadow-realm,
  --js-explicit-resource-management, --js-float16array, and the staged --js-atomics-pause and
  --harmony-intl-locale-info-func), --stack-trace-limit, and V8's gc extension (--expose-gc,
  --expose-gc-as; the runtime's gcext.go: options read and collections as gc-extension.cc's, async
  ones on the task runner, major-snapshot through the heap snapshot). v8.setFlagsFromString parses
  with the same code in V8's non-removing mode and its messages, and the flags it sets reach the
  realms made, the code parsed and the Workers started after, as in V8; the extension's name stays
  the start's. Checked against node: testdata/cliargs.node.json (75 command lines
  node 23.11.1 ran: the option values, execArgv, stderr and exit status), the worker case
  options.js, nodejs/v8's setflags.js, and cmd/warp's TestNodeCommandLine. Found in node: --experimental-config-file=<path>
  keeps its path as a view of a freed string (the space form is sound), and an unknown key in a
  config file prints followed by what simdjson's block copy left after it (32 or 64 bytes by the
  CPU); warp prints the path and the key.
  (ar) node's early mains and V8's help (12-20). node.Early does what node.cc does with the command
  line before any JavaScript, in its order: V8's messages, V8's help when the parse set -help (V8
  prints it and exits 0), node's refusals, --run, --version, --completion-bash (GetBashCompletion
  over the option table's order, aliases after), --v8-options. --run is node_task_runner.cc
  (builtin/taskrunner.go): the nearest non-empty package.json below the root, each
  node_modules/.bin on the way put before PATH, its script read as simdjson's on-demand parse
  reads it (lazily: a script runs from a file whose end is broken; keys matched as written, so a
  key with an escape is found only by its escape, while the list of scripts shows it unescaped;
  the first of two equal keys wins), NODE_RUN_SCRIPT_NAME and NODE_RUN_PACKAGE_JSON_PATH set, the
  arguments after -- escaped by EscapeShell (with node's quoting of a single quote, which /bin/sh
  reads as an open string), /bin/sh -c or cmd.exe /d /s /c in the package's directory, exit 1 for
  a status above 0, 0 for a signal. V8's help is FlagList::PrintHelp (builtin/v8help.go): the
  flag tables are re-recorded per architecture on Linux with each flag's comment, its value at the
  start and its value once V8 is initialized (v8flags.gen.js; arm64's stack-size default is 864,
  not the 984 warp assumed, which scaled --stack-size), values printed as V8 prints them (bools as
  --flag and --no-flag, maybe_bool's unset, C++'s %g floats, std::quoted strings, uint64 past
  2^53), on x64 after the CPU features V8 probed (cpuid and xgetbv in v8cpu_amd64.s, through
  ProbeImpl's chain of --enable-* flags and --mcpu). At the start the flags are the command line's;
  v8.setFlagsFromString('--help') prints the flags now with the CPU features of the start, then
  ends the process with 0. V8's implications of its language features are enforced as its
  ImplicationProcessor does, to a fixed point, weak ones yielding to the command line
  (builtin/v8implications.go: the in-progress features' --experimental, --harmony's --js-staging
  and the staged features, --no-harmony-shipping's and --no-js-shipping's shipping features,
  --expose-gc-as's --expose-gc). node's C++ writes through the C library, so on Windows its lines
  end in \r\n (builtin.CStdio): V8's messages and help, the task runner's, --version's, the
  refusals', a fatal exception's report. --help lists the environment variables node's
  print_help.js does: not NODE_OPTIONS nor OpenSSL's, whose list its SafeMap constructor takes as an
  ignored argument. Checked against node on Linux x64, macOS arm64 and Windows x64
  (cmd/warp: TestNodeV8Help, TestNodeCompletionBash, TestNodeRun, testdata node-v8-*.<os>-<arch>).
  Found while checking: an exception thrown in node's lib lost node's report header since the lib
  went to Go. V8 places a throw in the innermost frame with a script, which node's lib functions
  are: node prints "node:fs:563" and the line `  return binding.open(` where warp printed the
  user's line, or the line of its own URL helper. The runtime now takes the site of a host frame
  as a throw's place when the throw leaves it (NoteHostThrow; a throw JS made keeps its own), a
  host frame as the first frame with a script for a rejection's, and frames of internal helper
  scripts as none (V8's builtins have no script); the host gives the source of its scripts
  (js.WithScriptSource). node gives the source of the 181 lib scripts its Go names
  (internal/libsrc: libsrc.gz, 566 KB, written by libsrc.gen.js from node's own builtins; a test
  checks it covers every script the Go names). The report reads the error's own arrow message
  first and leaves it out when the stack has it (ReportFatalException), so a module's SyntaxError
  shows its line, as ModuleWrap attaches it.
  The features V8 12.9 ships turn off with their flags as in node, and with --no-harmony-shipping
  and --no-js-shipping, each of which turns off all seven (the runtime's FeatureIteratorHelpers,
  FeatureSetMethods, FeaturePromiseTry, FeatureIntlDurationFormat, FeatureImportAttributes,
  FeatureRegExpModifiers, FeatureRegExpDuplicateNamedGroups): their builtins are not installed, and
  their syntax is V8's syntax error in the parser (ast.Syntax, which a unit's parse spec records for
  its later parse for names) and in the RegExp constructor (regexp2.Without; a pattern's check is
  cached per syntax, so a RegExp made after a flag went off is checked again).
  Owed from this step: V8's other implications (about 370 in flag-definitions.h, behind its build
  configuration), so the help after V8 is initialized shows only the ones above; the in-progress
  features warp has no engine for (cleanupSome, structs, import assertions, decorators, source
  phase imports, Intl's best-fit matcher and the removal of Locale's info getters); a Worker's
  setFlagsFromString('--help') ends the Worker, where V8 exits the process.
  Not in warp, and not yet in this program: amaro (TypeScript stripping), and the builtins
  http2, inspector, repl, trace_events, wasi, node:test and node:sqlite. V8's API constructors made outside a template (FSReqCallback,
  the wraps) own no arguments and caller yet. Of the
  modules warp has: crypto's Diffie-Hellman and ECDH classes and functions,
  checkPrime and generatePrime, Certificate, setFips, fips and the deprecated prng, rng and
  pseudoRandomBytes, Cipher and Decipher; of node's 131 ciphers, 82 curves and 52 hashes warp
  lists 25, 3 and 41; encrypted PKCS#8 keys; http's WebSocket,
  CloseEvent and MessageEvent (undici's); process.report; v8.takeCoverage and stopCoverage.
