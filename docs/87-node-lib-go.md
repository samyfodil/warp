# 87. node's remaining lib in Go

Status: steps 1 and 2 done (12-14). Follows docs/84 (net), 85 (http) and 86 (fewer API operations),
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
