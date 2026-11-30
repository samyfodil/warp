# 78. Node streams in Go with native state

Status: approved direction (user, 2026-11-21); implementation in steps, each A/B'd on Next.

## Why not a line-by-line port

Every property get, set or call Go makes through the embedding API costs ~100+ instructions:
handle bookkeeping, the fault/enter/leave frame, name hashing, the prototype walk, and often a JS
getter call. JIT'd JS does the same access in ~5. Straight ports of legacy.js and destroy.js cost
Next +0.2% (measured 2026-11-21, Mac ipcab). readable.js and writable.js run per chunk, and they
read and write a dozen state fields per call, so a straight port would cost several percent. Node
keeps them in JS for the same reason: its C++ API boundary is slow too.

A Go port pays only if the hot paths stop going through property access. So the state that
readable.js/writable.js keep in JS properties lives in **internal fields** of the state object
instead (V8's internal fields; js.Value.GetInternalField/SetInternalField, already used by
webstreams). Go reads and writes them by index: no name, no prototype, no getter, no Value for a
number. Everything stays in the arena: no Go struct per stream, no pins, no side tables.

## State layout

`ReadableState` and `WritableState` objects are made by Go with a fixed internal field count, and
the count is the brand: 11 fields is a ReadableState made here, 14 a WritableState, so Go tells its
own state objects from a userland `_readableState` lookalike with one read. Field 0 is the `kState`
bits in both. For ReadableState:

| field | holds |
|---|---|
| bits | node's `kState` bitfield (the shared kObjectMode..kConstructed bits plus readable's kEnded..kDataListening), a number |
| highWaterMark, length, bufferIndex | numbers |
| buffer, pipes | JS arrays (node's own representation; `buffer` stays a plain array of chunks) |
| awaitDrainWriters | null, a Writable or a Set |
| errored, decoder, encoding, defaultEncoding | the values behind node's `kErroredValue` etc. |

and for WritableState: `kState`, highWaterMark, length, corked, writelen, bufferedIndex and
pendingcb as numbers; onwrite (a function template instance bound to the stream); writecb; the
pending afterWrite tick's `[cb, count]` (node gives each tick its own info object, and a second tick
can be queued before the first runs); buffered, one flat array of chunk/encoding/callback triples
with bufferedIndex counting triples; errored, defaultEncoding and the end() callbacks.

## What JS still sees

Node exposes the state objects (`stream._readableState.ended`, `readableFlowing`, `writableLength`
...), and libraries read them. `ReadableState.prototype`/`WritableState.prototype` get accessors
for every name node defines, each a host getter/setter over the fields, and `state[kState]` is one
too, so JS in the tree that has not moved yet (http, net, fs streams, stdio) keeps working
unchanged. A JS read of a state property becomes a host call (~200 ns): acceptable only off the
hot path, which is the point of the next section.

## What runs in Go

All of readable.js, writable.js, duplex.js, transform.js and passthrough.js: push/unshift/addChunk,
read/howMuchToRead/fromList, emitReadable/flow/maybeReadMore, resume/pause, on/removeListener for
'data'/'readable', pipe/unpipe, write/writeOrBuffer/onwrite/afterWrite/clearBuffer, end/finish/
prefinish, cork/uncork, and the Readable/Writable prototype getters. They read the fields directly.
Calls out are what node calls out: the subclass's `_read`/`_write`/`_writev`/`_final`/
`_transform`/`_flush`/`_destroy`, `emit`, and listeners.

- **emit**: when a stream's `emit` is still EventEmitter.prototype.emit (the Go events module's),
  Go calls the events module's Go implementation directly instead of looking `emit` up and calling
  it through the API.
- **nextTick work** (emitReadable_, maybeReadMore_, afterWriteTick, endReadableNT ...) uses
  functions made once per runtime that take the stream through nextTick's arguments, as
  destroy.go does. Per-call callbacks (onwrite's state, pipe's listeners) are js.FunctionTemplate
  instances with their state in the data array.
- **destroy.go, end-of-stream, utils** read the fields when the state is branded, and fall back to
  property access otherwise.

## Steps (each: narrow tests + node oracle cases, Next smoke, Mac A/B)

1. Runtime: `Value.SetInternalFieldNumber` (store a number with no Value), separate commit.
2. Readable + ReadableState in Go; readable.js deleted; utils/destroy/eos fast paths.
3. Writable + WritableState; writable.js deleted.
4. Duplex, Transform, PassThrough.
5. The cold modules (pipeline, compose, operators, from, duplexify, duplexpair, lazy_transform) as
   straight ports.

The A/B target is "no worse than the JS", taken over steps 2–4 together (see below).

## Measured (step 2, 2026-11-21, Mac ipcab, Next)

Straight Go readable: +0.75% instructions/request. Most of it was Go reading the new state through
its own JS accessors (destroy, utils, eos); with field fast paths there, direct EventEmitter emit
and a Go nextTick queue: +0.27%. What is left is the JS/Go boundary, counted per request: JS reads
the state's accessors ~95 times (`destroyed` 59 through Duplex's getter, `length`/`ended` 25 in
Transform's write path) and calls the Go methods ~50 times (`on`, `read`, `push`), each a host call
of a few hundred instructions where the JS was a JIT'd load or call. Those callers are writable.js,
duplex.js and transform.js, so steps 2–4 are measured as one unit, and pushed together.

`util.inspect` of a ReadableState shows what node's shows (its fields as own properties), through
an inspect.custom on the prototype; `Object.keys` of a state is the one shape difference left.

## Measured (steps 2–4, 2026-11-21/22, Mac ipcab, Next)

| build | instr/req vs JS streams |
|---|---|
| Readable + Writable + Duplex/Transform/PassThrough in Go, straight | +1.54% |
| + lent host functions, direct calls of Go bodies (read, push, _read, _write, onwrite, on/removeListener), no call of node's nop | +1.55% |
| + `Value.Fields`, `PropKey` (interned names) | +0.93% |
| + `PropKey` inline cache, `GetIndex`/`Length` on arrays with no engine entry, `Push` of several values, events module on PropKeys, emitter and event loop found once | +0.15% (cycles/req −0.6%) |

The Go code was never the cost: a JS→Go call is not a costly boundary crossing. What cost was how
Go reached arena values through the embedding API, many times per operation, where the JS it
replaced had a JIT'd load behind an inline cache:

- `GetInternalField(i)` found the object's fields again on every access (a cache probe, then the
  private entry): `Value.Fields` finds them once per operation.
- `Get(name)` interned and hashed the name on every read, then searched the object's entries with
  no cache. A `PropKey` is the name interned once with a one-word cache of where it was last found
  as an own data property, validated on every read as opGetProp's per-name IC is.
- `GetKey`, `Length`, `SetIndex`, `Push` each went through the API's full engine entry (fault
  arming, enter/leave, the result wrapped), for reads that cannot run JS.
- `r.Data` (an interface-keyed map) on every emit and every nextTick.

Still uncached: Go property reads that hit a prototype (`_write`, `read` on a subclass instance)
and dynamic keys (`events[type]`).
