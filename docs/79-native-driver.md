# 79. One native driver for JavaScript and Python

Both runtimes get the same exit codes from the same templates; only their Go consumers are duplicated
(py `tier.go` `runNative`, js `native_driver.go` `driveNativeExits`). This specifies one driver
(`internal/drive`), the attention word replacing the per-crossing checks, and GC polling at exits.
Counterparts: V8's CEntry/interpreter-entry trampolines and stack-guard interrupt check; CPython's
`eval_breaker` and `_Py_ScheduleGC`.

Status: the attention word (section 4) is built (`internal/mem/attention.go`). The shared driver
(sections 2, 3 and 5) was built for both runtimes and measured slower than the two drivers it would
replace: Django +5.5% (about 300 driver instructions a run against about 110 for `runNative`, from the
interface hooks, a 56-byte `Resume` passed by value and repeated `HdrCurrent` reads) and Next.js +1.5%.
It is not in the tree; the two runtimes keep their own drivers.

## 1. The exit protocol both already share

`load.RunAt*` returns a u64 the templates build (arm64/amd64 alike, `internal/load/dispatch_*.go`):

| code | meaning | JS today | Python today |
|---|---|---|---|
| `0` | the activation returned, value in window slot 0 | `deliverReturn`: to the native caller (call record) or out of `termFrame` | error (Python's return stubs never exit with 0 to Go) |
| `HandoffExitFlag\|pc<<32\|next` | Go steps instruction `pc`; on fall-through code resumes at `next` | `PushHandoffExit`, `collectAtExit`, `baselineOp`/`hostCallOp`/`asyncCallOp`, `PopExit`, re-enter | depth 0: return `(h, step)` to `exec`; depth>0: `quickStep` or `materializeFrames`+`runChain` |
| `...\|HandoffCallFlag` | a call template's callee returned; Go does the rest of the call | host-call mark (`HdrHostCall`) picks `hostCallOp` | `finishCall` with the out-slot result, return `at+1` |
| `YieldExitFlag\|site` | a back edge saw `g.stackguard0` poked (Go preemption, `RequestInterrupt`, `PreemptRunner`) | interrupt check, `tier2Yield`, `YieldPoint`, resume | `YieldPoint`, resume, or leave at the back edge when `gil.drop` |
| `ParkExitFlag\|await` | generator/async park, operand in `HdrScratch2` | return the operand, `suspendKind` | error |
| `InterruptExitFlag` | the entry check saw `HdrInterrupt` nonzero | `interruptErr` | `ErrInterrupted`, materialize at depth>0 |

Both re-read `HdrCurrent` (frame | fn<<32) after every exit: call templates and return stubs switch
activations without Go. What differs per language is listed with the hooks in section 2.

## 2. The shared driver: `internal/drive`

Imports `internal/mem`, `internal/load`, `internal/vm` (`YieldPoint`) only. No language package.

```go
package drive

// Exit is an exit code of baseline code; its methods wrap load's: Yield, Park, Interrupt, Call,
// Await, PC() uint32, Next() int, Site() int (all inlined).
type Exit uint64

// Cur is the running activation, as HdrCurrent names it.
type Cur struct { Frame mem.Ref; Fn int }

// Code is what an entry into Cur needs: its machine code, its window's slots, its constants' offset.
type Code struct { Fn *load.CompiledFn; Slots, Consts int }

// Seg is the caller's description of one Run, opaque to the driver (JS: termFrame and the handler
// stack's base; Python: the entered frame and its root index).
type Seg struct { Term mem.Ref; Base uint32 }

type Op uint8

const (
	Enter Op = iota // enter the activation HdrCurrent names at Off
	Done            // the run is over; Val is its result
	Leave           // the interpreter continues the activation at PC (Step: it steps PC first)
)

type Resume struct { Op Op; Step bool; PC int32; Off int; Val [2]uint64 }

// Lang is one runtime's half of the driver. Every exit goes to exactly one hook. A hook that switches
// activations writes HdrCurrent; the driver re-reads it after every hook and every exit.
type Lang interface {
	Activate(c Cur) Code
	Handoff(s Seg, c Cur, x Exit, attn uint64) (Resume, error)
	Return(s Seg, c Cur) (Resume, error)
	Yield(s Seg, c Cur, site int, attn uint64) (Resume, error)
	Park(s Seg, c Cur, x Exit) (Resume, error)
	Interrupt(s Seg, c Cur) (Resume, error)
	// Attend services attention bits (EntryMask) before an entry at off; Enter goes on.
	Attend(s Seg, c Cur, attn uint64, off int) (Resume, error)
}

type Stats struct{ Runs, Entries, Handoffs, Yields, Attends uint64 }

// EntryMask: the attention bits checked before every entry (the interrupt half always is).
type Driver struct { m *mem.Memory; EntryMask uint64; Stats Stats }

func New(m *mem.Memory) *Driver
func (d *Driver) Current() Cur      // reads HdrCurrent
func (d *Driver) SetCurrent(c Cur)  // writes HdrCurrent
func (d *Driver) Run(l Lang, s Seg, c Cur, off int) (Resume, error)
func (d *Driver) RunExit(l Lang, s Seg, c Cur, x Exit) (Resume, error) // an exit Go already took
```

`l` is the runtime under a named pointer type (`(*nativeLang)(vm)`): an existing heap pointer, so
`Run` allocates nothing; per-run state goes by value in `Seg`/`Cur` (nested runs are re-entrant).

The loop (`RunExit` jumps in at the dispatch):

```go
func (d *Driver) Run(l Lang, s Seg, c Cur, off int) (Resume, error) {
	d.Stats.Runs++
	load.NoteGoroutine(d.m.Bytes()) // once per run: the goroutine cannot change inside it
	k := l.Activate(c)
	for {
		if w := d.attention(); uint32(w) != 0 || w&d.EntryMask != 0 {
			r, err := d.attend(l, s, c, w, off) // Interrupt hook for the low half, else Attend
			if err != nil || r.Op != Enter {
				return r, err
			}
			c, k, off = d.reload(l, c, k), r.Off
		}
		d.SetCurrent(c)
		d.Stats.Entries++
		x := Exit(load.RunAtNoted(k.Fn, off, d.m.WindowSlots(c.Frame, k.Slots), d.m.Bytes(), k.Consts))
		c, k = d.reload(l, c, k) // HdrCurrent changed: Activate the new one
		r, err := d.dispatch(l, s, c, x) // 0 -> Return, Yield, Interrupt, Park, else Handoff(attention())
		if err != nil || r.Op != Enter {
			return r, err
		}
		c, k, off = d.reload(l, c, k), r.Off
	}
}
```

`attention()` loads the u64 at `HdrInterrupt` (section 4). What stays per language, behind the hooks:

* JS (`nativeLang`): `Activate` = `vm.nat.Fns[fn]` (newest tier) + `useFnModule`; every hook first
  checks `HdrRealmID` and writes `drvCur`; `Handoff` = `PushHandoffExit`, `takeAsyncCall`,
  `collectAtExit`, host-call mark, `hostCallOp`/`asyncCallOp`/`baselineOp`, `recoverThrow`,
  `PopExit`, and `deliverReturn` for `stepReturned` (it writes HdrCurrent to the caller);
  `Return` = `deliverReturn` (`Done` at `s.Term`); `Yield` = `ZZYieldExitHook`, `tier2Yield`,
  `YieldPoint`; `Park` = `suspendKind`, `Done` with the operand. `driveNativeSegment` keeps
  `loweredDepth`, `curMid`, `drvCur` save/restore around `Run`; `driveNativeResume` and
  `runNativeCallee`'s first exit use `RunExit`. JS needs no hook beyond these.
* Python (`nativeLang`): `Activate` = `unitOf`, `u.nats`, window slots; the wrapper around `Run`
  (today's `runNative`) saves `HdrPyDepth`, writes `0|limit` once, restores it after `Run` (only a
  nested run clobbers it, so not per entry); `Handoff` = call handoffs (`finishCall`), `quickStep` at
  any depth when not tracing (section 3), `materializeFrames`+`runChain` returned as `Leave`;
  `Yield` = leave at the back edge on a switch, else `YieldPoint`+resume; `Interrupt` materializes
  at depth>0. No core `Materialize`: JS frames already carry the kernel's call records.

## 3. Cost per crossing

Python handoff round trip today (~450 instr; Django 2,208 runs, ~2,180 handoffs/req): `gcDue` twice
(~40 each: `GCStress`, `HeapPressure`'s `liveHeap` 5+ loads, `youngDue`), `RunAt` noting the goroutine
every entry, two header writes + `nativeDepthLimit`, the trampoline (~35), the decode, three results
back to `exec`, `exec`'s prologue twice (register clear, `pend`, zero table, `fr.pc`, tracers,
`nat.start`) around the stepped op.

JS exit today (~540 instr w/o collections; Next 1,560 `baselineOp` + 724 `hostCallOp` exits/req):
`PushHandoffExit`, `takeAsyncCall`, `collectAtExit` (`HeapPressure`), `HdrHostCall`, `baselineOp`
decode, `PopExit`, `drvCur`, `t2`, `HdrCurrent` write/read, `useFnModule`, trampoline, `HdrRealmID`.

Target, driver overhead excluding the language's own step: attention load+branch (2), `HdrCurrent`
write (1) and compare (3), trampoline (~35), decode (~6), one interface call (~6), stats (1): **≤ 60
instr per crossing**. Python additionally loses the `exec` round trip: a handoff whose step finishes
quick (`quickStep`'s ops, no owed deaths, `n.native[h+1]`, no tracer, no attention) re-enters at
`x.Next()` inside `Run` at depth 0 too, not only at depth>0. Expected: Python ≤ ~120/handoff
including the step bookkeeping (~0.7M instr/req on Django html, ~5%); JS ≤ ~200/exit including the
exit stack (~0.7M/req on Next, ~3%), plus the GC policy (section 5). A general step without the
prologue for every op is the follow-up once `interp-loop2` (handoff stepped without prologue) lands.

## 4. The attention word

The 8-byte word at `HdrInterrupt` (160): low u32 = interrupt (unchanged: templates' entry checks
read only this u32, so **no template or stencil changes**), high u32 = attention bits. `HdrJITReady`
(164) becomes `HdrAttention`; its existing flag becomes bit 0.

```go
const ( // shifted into the high u32 of the word
	AttnJITReady uint32 = 1 << iota // a compile worker published code (JS tier 2)
	AttnGC                          // HeapPressure(): liveHeap >= gcNextAt, or GC stress
	AttnYoung                       // Python generation 0 over its threshold
	AttnSwitch                      // Python: a thread or a signal asks for the GIL
)
func (m *Memory) Attention() uint64          // atomic load of the word at 160
func (m *Memory) SetAttention(bits uint32)   // record in m.attnReq, then atomic OR into the word
func (m *Memory) ClearAttention(bits uint32) // owner only: atomic AND-NOT on both
func (m *Memory) SetBirthMark(n int)         // AttnYoung once len(births) reaches n; <0 none
```

Who sets and clears:

* **AttnGC** — mem, on the owner goroutine. Set where `liveHeap` can cross `gcNextAt`: Go's `alloc`
  (bump and free-list take, which lowers `freeBytes`) and `SetGCStress(true)`. Inline bumps cannot
  cross it unseen: `publishLimit` already caps `HdrHeapLimit` at the crossing address, so the bump
  that would cross misses into Go's allocator (Python arenas have prefixes: no inline bumps at all).
  Cleared by the sweep's pacing (`finishSweep`) when below the new `gcNextAt` and not stressed. So
  the bit equals `HeapPressure()` at every safe point; `HeapPressure()` stays as the exact check.
* **AttnYoung** — mem sets it when `len(births)` reaches the mark; Python sets the mark to
  `threshold[0] + died + 1` after each collection and at `gc.enable/disable/set_threshold` (none
  while disabled). `died` grows between marks, so a stale mark only fires early: `autoGC` re-checks
  `youngDue`, re-arms the mark and clears the bit. (CPython: `_PyObject_GC_Link` schedules the GC
  in the eval breaker.)
* **AttnSwitch** — set next to every `gil.drop.Store(true)` (threads.go, signalmod.go), cleared next
  to `drop.Store(false)`; `drop` stays the GIL's own truth.
* **AttnJITReady** — `SetJITReady`/`ClearJITReady` as bit 0. Interrupt: today's protocol, unchanged.

Checks: the driver before every entry (one load: interrupt half always, `EntryMask` bits) and at
every exit (passed to the hook); Python's `exec` back edge and `callBuiltinRegs` replace
`InterruptRequested` + `gil.drop` + `gcDue` (~45 instr) with `if w := r.m.Attention(); w != 0`;
`gcDue()` becomes a bit test. Templates are not changed: cross-goroutine requesters (interrupt,
switch) already poke `g.stackguard0` (`preemptRunner`), which back edges test; owner-set bits
(GC, young) are set only in Go, and Go returns to code only through the pre-entry poll.

Races. Requester: record the request in its Go-side field, OR the bit (seq-cst), then read
`HdrGPreempt` and poke. Driver: `NoteGoroutine` (seq-cst store) at `Run` start, poll before each
entry. Dekker: either the poll sees the bit, or the requester sees the goroutine and pokes it. The
poke can be consumed by Go itself (a preemption at a function prologue resets `stackguard0`) only if
Go code with a prologue runs between the poll and the native entry: the attn track makes the
backends' `RunAtNoted`/`runAt` path `//go:nosplit` (it is a leaf over the asm `callNative`), closing
that window; the GIL requester also re-pokes every switch interval (threads.go timer loop). Clearing
is clear-then-service (owner `ClearAttention` before `autoGC`/`switchPoint`), so a request arriving
during service re-sets the bit. A grow republishes the word from the Go-side fields, as it does for
`intrReq`/`jitReq` today (`publishInterruptWord`).

## 5. GC polling at exits

`collectAtExit` is 1.34M instr/req on Next. Policy of the shared driver:

1. The poll is the attention bit passed to the hook; nothing computes `HeapPressure`/`liveHeap` per
   exit. JS's `Handoff` keeps collecting at the same exits as today (after `PushHandoffExit`, not at
   an async call's handoff, only with `hostCallDepth == hostLifted`), so collection timing tests see
   no change; JS's `EntryMask` does not include `AttnGC`.
2. A collection that defers (`ScanParked` not ok, `gcHold`) records the exit-stack position that
   blocked it; later exits skip the attempt while the exit stack is still above that position (the
   blocking frame is still parked), instead of rescanning the parked frames at every exit. The
   allocator's lifted limit (`alloc`) stays as is.
3. Python collects at a yield exit at depth 0 (a back edge: the interpreter's own safe point) when
   `AttnGC|AttnYoung` is set; at a handoff with a GC bit set it leaves to `exec` (whose next safe
   point collects, as today). Its `EntryMask` holds `AttnGC|AttnYoung|AttnSwitch`: at entry those
   leave to `exec` (today's `!gcDue()` guard), so no new collection point appears.
4. The js track first splits the 1.34M with uprobes (`collectAtExit`, `collect`, `ScanParked`
   failures, `BeginCollection`): if real collections dominate, the exit poll cannot remove them and
   the remainder is the GC pacing's work, reported as such, not hidden.
