package runtime

import (
	"errors"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/samyfodil/warp/internal/mem"
)

// A long Go-side builtin polls the interrupt flag, so a deadline or Interrupt stops it within a few
// milliseconds, with the same uncatchable error the dispatch loop raises.
type builtinPollCase struct{ name, setup, call string }

var builtinPollCases = []builtinPollCase{
	{"regexp backtrack", `var s = "a".repeat(34) + "c"`, `/^(a+)+\1b$/.test(s)`},
	{"regexp exec backtrack", `var s = "a".repeat(34) + "c"`, `/(a|aa)+\1b/.exec(s)`},
	{"regexp replace backtrack", `var s = "a".repeat(34) + "c"`, `s.replace(/(a+)+\1b/g, "x")`},
	{"regexp split backtrack", `var s = "a".repeat(34) + "c"`, `s.split(/(a+)+\1b/)`},
	{"sort default", `var a = []; for (var i = 0; i < 4e6; i++) a.push((i * 7919) % 1000003)`, `a.sort()`},
	{"json stringify", `var a = []; for (var i = 0; i < 1e6; i++) a.push({k: i, s: "v" + i})`, `JSON.stringify(a)`},
	{"json parse", `var a = []; for (var i = 0; i < 1e6; i++) a.push({k: i, s: "v" + i}); var j = JSON.stringify(a); a = null`, `JSON.parse(j)`},
	{"array join", `var a = []; for (var i = 0; i < 4e6; i++) a.push(i * 1.5)`, `a.join(",")`},
	{"array-like indexOf", `var o = {length: 2 ** 40}`, `Array.prototype.indexOf.call(o, 1)`},
	{"array-like join", `var o = {length: 2 ** 40}`, `Array.prototype.join.call(o, "")`},
	{"typed array sort", `var t = new Float64Array(4e6); for (var i = 0; i < t.length; i++) t[i] = (i * 7919) % 1000003`, `t.sort()`},
	{"typed array fill", `var t = new Uint8Array(1 << 29)`, `t.fill(1)`},
	{"string replaceAll", `var s = "a".repeat(1 << 24)`, `s.replaceAll("a", "cc")`},
	{"string split", `var s = "a".repeat(1 << 24)`, `s.split("a")`},
	{"string normalize", `var s = "\u00e9".repeat(1 << 23)`, `s.normalize("NFD")`},
	{"regexp replace global", `var s = "a".repeat(1 << 24)`, `s.replace(/a/g, "cc")`},
	{"setFromBase64", `var s = "QUJD".repeat(1 << 26), t = new Uint8Array(1 << 28)`, `t.setFromBase64(s)`},
	{"setFromHex", `var s = "ff".repeat(1 << 27), t = new Uint8Array(1 << 27)`, `t.setFromHex(s)`},
	{"setFromHex not ASCII", `var s = "ff".repeat(1 << 27) + "\u00e9\u00e9", t = new Uint8Array(1 << 27); s.length`, `t.setFromHex(s)`},
	{"setFromBase64 not ASCII", `var s = "QUJD".repeat(1 << 25) + "\u00e9\u00e9", t = new Uint8Array(1 << 27); s.length`, `t.setFromBase64(s)`},
}

func newPollVM(t *testing.T) *VM {
	t.Helper()
	v := New(mem.New(1<<30, 1<<20))
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	return v
}

// TestBuiltinPollBaseline times each call without a deadline (ZZ_POLL_BASELINE=1): each must take
// seconds for the bound tests to mean anything.
func TestBuiltinPollBaseline(t *testing.T) {
	if os.Getenv("ZZ_POLL_BASELINE") == "" {
		t.Skip("ZZ_POLL_BASELINE=1")
	}
	for _, tc := range builtinPollCases {
		v := newPollVM(t)
		if _, err := v.EvalScript(tc.setup); err != nil {
			t.Fatal(tc.name, err)
		}
		t0 := time.Now()
		v.SetDeadline(time.Now().Add(5 * time.Second))
		_, err := v.EvalScript(tc.call)
		t.Logf("%-26s %v err=%v", tc.name, time.Since(t0), err)
		v.Close()
	}
}

// pollTail is how long before a call returned its stop must have been requested for a returned call
// to count as one that ran on past it. Native code polls only the interrupt word, which a timer sets,
// and a timer starved of a P while native code runs (one P, or every P busy) fires late: at the first
// Go code after the kernel, as the call makes its result after its last poll. Every case runs at
// least 100ms, so a timer on time at 50ms falls well before that stretch.
const pollTail = 25 * time.Millisecond

// runPollCase runs tc's call after stop has arranged for the stop 50ms in; stop returns when that stop
// was requested, once it was.
func runPollCase(t *testing.T, tc builtinPollCase, wrap bool, stop func(v *VM) (requested func() (time.Time, bool))) {
	v := newPollVM(t)
	defer v.Close()
	if _, err := v.EvalScript(tc.setup); err != nil {
		t.Fatal(err)
	}
	call := tc.call
	if wrap {
		call = `var caught = false; try { ` + call + ` } catch (e) { caught = true }; caught`
	}
	t0 := time.Now()
	requested := stop(v)
	_, err := v.EvalScript(call)
	end := time.Now()
	at, ok := requested()
	if !ok {
		at = t0.Add(50 * time.Millisecond)
	}
	if err == nil && (!ok || end.Sub(at) < pollTail) {
		t.Skipf("the stop was requested only %v before the call returned, %v after its start: this machine runs the timer too late to tell", end.Sub(at), end.Sub(t0))
	}
	if err == nil {
		t.Fatalf("err = nil %v after the stop was requested, want an interrupt error", end.Sub(at))
	}
	want := ErrDeadlineExceeded
	if errors.Is(err, ErrInterrupted) {
		want = ErrInterrupted
	}
	if !errors.Is(err, want) {
		t.Fatalf("err = %v, want an interrupt error", err)
	}
	if over := end.Sub(at); over > 350*time.Millisecond && boundsHold() {
		t.Errorf("stopped %v after the stop was requested (%v after the start), want a few ms", over, end.Sub(t0))
	}
	v.SetDeadline(time.Time{})
	v.ClearInterrupt()
	r, err := v.EvalScript(`[1, 2, 3].map(x => x * 2).join("-")`)
	if err != nil {
		t.Fatalf("VM unusable afterwards: %v", err)
	}
	if got := v.ToString(r); got != "2-4-6" {
		t.Fatalf("VM afterwards: got %q", got)
	}
}

func TestBuiltinPollDeadline(t *testing.T) {
	for _, tc := range builtinPollCases {
		for _, wrap := range []bool{false, true} {
			name := tc.name
			if wrap {
				name += "/try"
			}
			t.Run(name, func(t *testing.T) {
				runPollCase(t, tc, wrap, func(v *VM) func() (time.Time, bool) {
					v.SetDeadline(time.Now().Add(50 * time.Millisecond))
					return v.DeadlineFiredAt
				})
			})
		}
	}
}

func TestBuiltinPollInterrupt(t *testing.T) {
	for _, tc := range builtinPollCases {
		t.Run(tc.name, func(t *testing.T) {
			runPollCase(t, tc, true, func(v *VM) func() (time.Time, bool) {
				v.EnableInterrupt()
				var at atomic.Pointer[time.Time]
				time.AfterFunc(50*time.Millisecond, func() {
					now := time.Now()
					at.Store(&now)
					v.Interrupt()
				})
				return func() (time.Time, bool) {
					if p := at.Load(); p != nil {
						return *p, true
					}
					return time.Time{}, false
				}
			})
		})
	}
}

// padStart and padEnd against a reference that builds the padding unit by unit, for receivers and
// fillers of one byte, two bytes, a pair, a lone surrogate half and a combining mark; the cut in the
// middle of a pair leaves a lone surrogate, which must come out as the units a JS string holds. A
// filler that starts with a lone low surrogate and ends with a lone high one joins itself into a pair
// at every seam, and the receiver at the seam it shares with the padding.
func TestStringPadMatchesReference(t *testing.T) {
	const src = `
var parts = ["", "a", "ab", " ", "é", "😀", "\ud83d", "\ude00", "́", "xyz", "\ude00\ud83d", "\ude00é😀\ud83d"];
function ref(s, n, f, atStart) {
  if (n <= s.length || f === "") return s;
  var need = n - s.length, pad = [];
  for (var i = 0; pad.length < need; i++) pad.push(f.charCodeAt(i % f.length));
  var p = ""; for (var j = 0; j < pad.length; j++) p += String.fromCharCode(pad[j]);
  return atStart ? p + s : s + p;
}
var bad = "";
for (var a = 0; a < parts.length; a++)
  for (var b = 0; b < parts.length; b++)
    for (var n = 0; n < 14; n++) {
      var s = parts[a], f = parts[b];
      if (s.padStart(n, f) !== ref(s, n, f, true) || s.padEnd(n, f) !== ref(s, n, f, false))
        bad += a + "/" + b + "/" + n + " ";
    }
var long = "abc".repeat(70000), longBad = 0;
for (var k = 0; k < long.length; k++) if (long.charCodeAt(k) !== 97 + k % 3) longBad++;
var w1 = "x".padStart(150000, "ab"), w2 = "x".padEnd(150000, "\u00e9"), wideBad = 0;
if (w1.length !== 150000 || w2.length !== 150000) wideBad++;
if (w1 !== "ab".repeat(74999) + "ax" || w2 !== "x" + "é".repeat(149999)) wideBad++;
var seam = "\ude00x\ud83d";
if ("\ude00".padStart(150000, seam) !== ref("\ude00", 150000, seam, true) || "\ud83d".padEnd(150001, seam) !== ref("\ud83d", 150001, seam, false)) wideBad++;
(bad === "" && longBad === 0 && wideBad === 0 ? "ok" : "bad pad: " + bad + " longBad=" + longBad + " wideBad=" + wideBad)`
	for name, opts := range map[string][]Option{"bytecode": nil, "native": {WithNative()}} {
		if got := evalStrTier(t, src, opts...); got != "ok" {
			t.Errorf("%s: %s", name, got)
		}
	}
}

// A builtin whose Go loop polls fails with ErrInterrupted as soon as the interrupt word is set, whatever
// the clock says. The inputs only need the few thousand steps that reach a poll, so this runs in
// milliseconds where the deadline tests above need seconds of work, and it pins every loop that polls:
// remove one poll and its case returns a result.
var builtinPollOnRequestCases = []builtinPollCase{
	{"replace regexp", `var s = "a".repeat(40000)`, `s.replace(/a/g, "cc")`},
	{"replace regexp function", `var s = "a".repeat(40000)`, `s.replace(/a/g, function (m) { return "c" })`},
	{"replace regexp subclass", `var s = "a".repeat(40000); class R extends RegExp {}`, `s.replace(new R("a", "g"), "cc")`},
	{"match regexp", `var s = "a".repeat(40000)`, `s.match(/a/g)`},
	{"split regexp", `var s = ",".repeat(40000)`, `s.split(/,/)`},
	{"split regexp non-ASCII", `var s = "é,".repeat(20000)`, `s.split(/,/)`},
	{"split regexp captures", `var s = ",".repeat(40000)`, `s.split(/(,)/)`},
	{"split regexp subclass", `var s = ",".repeat(40000); class R extends RegExp {}`, `s.split(new R(","))`},
	{"replaceAll", `var s = "a".repeat(40000)`, `s.replaceAll("a", "cc")`},
	{"replaceAll template", `var s = "a".repeat(40000)`, `s.replaceAll("a", "$&$&")`},
	{"replaceAll empty search", `var s = "a".repeat(40000)`, `s.replaceAll("", "-")`},
	{"split", `var s = "a".repeat(40000)`, `s.split("a")`},
	{"split empty separator", `var s = "a".repeat(40000)`, `s.split("")`},
	{"normalize", `var s = "é".repeat(40000)`, `s.normalize("NFD")`},
	{"normalize one segment", `var s = "a" + "̣́".repeat(20000)`, `s.normalize("NFC")`},
	{"padStart", ``, `"x".padStart(200000, "ab")`},
	{"padEnd non-ASCII filler", ``, `"x".padEnd(200000, "é")`},
	{"repeat", ``, `"ab".repeat(100000)`},
	{"encodeURIComponent", `var s = "ab c".repeat(20000)`, `encodeURIComponent(s)`},
	{"decodeURIComponent", `var s = "%41".repeat(20000)`, `decodeURIComponent(s)`},
	{"escape", `var s = "ab c".repeat(20000)`, `escape(s)`},
	{"unescape", `var s = "%41".repeat(20000)`, `unescape(s)`},
	{"isWellFormed", `var s = "abé".repeat(20000)`, `s.isWellFormed()`},
	{"toWellFormed", `var s = "abé".repeat(20000)`, `s.toWellFormed()`},
	{"lastIndexOf", `var s = "a".repeat(40000)`, `s.lastIndexOf("zzz")`},
	{"lastIndexOf wide", `var s = "\u00e9" + "a".repeat(40000)`, `s.lastIndexOf("zzz")`},
	{"lastIndexOf long needle", `var s = "a".repeat(12000), n = "a".repeat(6000) + "b"`, `s.lastIndexOf(n)`},
	{"lastIndexOf long needle wide", `var s = "\u00e9" + "a".repeat(12000), n = "a".repeat(6000) + "b"`, `s.lastIndexOf(n)`},
	{"indexOf long needle wide", `var s = "\u00e9" + "a".repeat(12000), n = "a".repeat(6000) + "b"`, `s.indexOf(n)`},
	{"includes long needle wide", `var s = "\u00e9" + "a".repeat(12000), n = "a".repeat(6000) + "b"`, `s.includes(n)`},
	{"typed array fill", `var t = new Uint8Array(40000)`, `t.fill(1)`},
	{"typed array set", `var t = new Uint8Array(40000), u = new Uint8Array(40000)`, `t.set(u)`},
	{"typed array set overlapping", `var t = new Uint8Array(40000)`, `t.set(t.subarray(1))`},
	{"typed array set array", `var t = new Uint8Array(40000), a = new Array(40000).fill(1)`, `t.set(a)`},
	{"typed array slice", `var t = new Uint8Array(40000)`, `t.slice()`},
	{"typed array reverse", `var t = new Uint8Array(40000)`, `t.reverse()`},
	{"typed array toReversed", `var t = new Uint8Array(40000)`, `t.toReversed()`},
	{"typed array map", `var t = new Uint8Array(40000)`, `t.map(Math.abs)`},
	{"typed array filter", `var t = new Uint8Array(40000)`, `t.filter(Boolean)`},
	{"typed array from typed array", `var t = new Uint8Array(40000)`, `new Uint16Array(t)`},
	{"typed array from array", `var a = new Array(40000).fill(1)`, `new Float64Array(a)`},
	{"typed array sort", `var t = new Float64Array(40000)`, `t.sort()`},
	{"typed array toSorted", `var t = new Float64Array(40000)`, `t.toSorted()`},
	{"typed array toLocaleString", `var t = new Uint8Array(40000)`, `t.toLocaleString()`},
	{"array unshift", `var a = new Array(40000).fill(1)`, `a.unshift(0)`},
	{"array toSpliced", `var a = new Array(40000).fill(1)`, `a.toSpliced(0, 1)`},
	{"array toReversed", `var a = new Array(40000).fill(1)`, `a.toReversed()`},
	{"array with", `var a = new Array(40000).fill(1)`, `a.with(0, 2)`},
	{"array copyWithin", `var a = new Array(40000).fill(1)`, `a.copyWithin(0, 1)`},
	{"typed array includes", `var t = new Uint8Array(40000)`, `t.includes(1)`},
	{"typed array indexOf", `var t = new Float64Array(40000)`, `t.indexOf(1)`},
	{"typed array lastIndexOf", `var t = new BigInt64Array(40000)`, `t.lastIndexOf(1n)`},
	{"array literal spread", `var a = new Array(40000).fill(1)`, `[...a]`},
	{"array literal spread of an iterator", `var a = new Array(40000).fill(1)`, `[...a.keys()]`},
	{"Set from array", `var a = new Array(40000).fill(1)`, `new Set(a)`},
	{"Object.assign", `var o = {}; for (var i = 0; i < 40000; i++) o["k" + i] = i`, `Object.assign({}, o)`},
	{"Object.values", `var o = {}; for (var i = 0; i < 40000; i++) o["k" + i] = i`, `Object.values(o)`},
	{"Object.entries", `var o = {}; for (var i = 0; i < 40000; i++) o["k" + i] = i`, `Object.entries(o)`},
	{"Object.fromEntries", `var a = []; for (var i = 0; i < 40000; i++) a.push(["k" + i, i])`, `Object.fromEntries(a)`},
	{"object spread of an object", `var o = {}; for (var i = 0; i < 10000; i++) o["k" + i] = i`, `({...o})`},
	{"object spread of an array", `var a = new Array(10000).fill(1)`, `({...a})`},
	{"object spread of a typed array", `var t = new Uint8Array(10000)`, `({...t})`},
	{"object spread of a string", `var s = "a".repeat(10000)`, `({...s})`},
	{"Object.getOwnPropertyNames of an object", `var o = {}; for (var i = 0; i < 40000; i++) o["k" + i] = i`, `Object.getOwnPropertyNames(o)`},
	{"Object.freeze", `var o = {}; for (var i = 0; i < 40000; i++) o["k" + i] = i`, `Object.freeze(o)`},
	{"Object.isFrozen", `var o = {}; for (var i = 0; i < 40000; i++) o["k" + i] = i; Object.freeze(o)`, `Object.isFrozen(o)`},
	{"Object.defineProperties", `var p = {}; for (var i = 0; i < 40000; i++) p["k" + i] = {value: i}`, `Object.defineProperties({}, p)`},
	{"Object.getOwnPropertyNames of an array", `var a = new Array(40000).fill(1)`, `Object.getOwnPropertyNames(a)`},
	{"Object.getOwnPropertyNames of a typed array", `var t = new Uint8Array(40000)`, `Object.getOwnPropertyNames(t)`},
	{"Object.groupBy", `var a = new Array(40000).fill(1)`, `Object.groupBy(a, Math.abs)`},
	{"Map.groupBy", `var a = new Array(40000).fill(1)`, `Map.groupBy(a, Math.abs)`},
	{"iterator reduce", `var a = new Array(40000).fill(1)`, `a.values().reduce(Math.max)`},
	{"iterator forEach", `var a = new Array(40000).fill(1)`, `a.values().forEach(Math.abs)`},
	{"iterator some", `var a = new Array(40000).fill(1)`, `a.values().some(Number.isNaN)`},
	{"iterator every", `var a = new Array(40000).fill(1)`, `a.values().every(Boolean)`},
	{"iterator find", `var a = new Array(40000).fill(1)`, `a.values().find(Number.isNaN)`},
	{"iterator drop", `var a = new Array(40000).fill(1)`, `a.values().drop(39999).next()`},
	{"iterator filter", `var a = new Array(40000).fill(1)`, `a.values().filter(Number.isNaN).next()`},
	{"call spread to a builtin", `var a = new Array(40000).fill(1)`, `Math.max(...a)`},
	{"call spread to a function", `var a = new Array(40000).fill(1); function f() {}`, `f(...a)`},
	{"array literal spread of a string", `var s = "\u00e9".repeat(10000)`, `[...s]`},
	{"Array.from of a string", `var s = "\u00e9".repeat(10000)`, `Array.from(s)`},
	{"Object.keys", `var a = new Array(40000).fill(1)`, `Object.keys(a)`},
	{"Reflect.ownKeys", `var a = new Array(40000).fill(1)`, `Reflect.ownKeys(a)`},
	{"Object.getOwnPropertyDescriptors", `var a = new Array(10000).fill(1)`, `Object.getOwnPropertyDescriptors(a)`},
	{"for-in over an array", `var a = new Array(40000).fill(1)`, `(function () { for (var k in a) return k })()`},
	{"object spread of a sparse array", `var a = []; for (var i = 0; i < 10000; i++) a[i * 1000] = 1`, `({...a})`},
	{"rest element of an array pattern", `var a = new Array(40000).fill(1)`, `(function () { var [h, ...r] = a; return r.length })()`},
	{"Iterator toArray", `var a = new Array(40000).fill(1)`, `a.values().toArray()`},
	{"Promise.all", `var a = new Array(40000).fill(1)`, `Promise.all(a)`},
	{"Promise.allSettled", `var a = new Array(40000).fill(1)`, `Promise.allSettled(a)`},
	{"Promise.any", `var a = new Array(40000).fill(1)`, `Promise.any(a)`},
	{"Promise.race", `var a = new Array(40000).fill(1)`, `Promise.race(a)`},
	{"Math.sumPrecise", `var a = new Array(40000).fill(1)`, `Math.sumPrecise(a)`},
	{"Intl.ListFormat", `var a = new Array(40000).fill("x")`, `new Intl.ListFormat().format(a)`},
	{"Set union", `var s = new Set(); for (var i = 0; i < 40000; i++) s.add(i)`, `s.union(s)`},
	{"Set isSubsetOf", `var s = new Set(); for (var i = 0; i < 40000; i++) s.add(i)`, `s.isSubsetOf(s)`},
	{"Set forEach", `var s = new Set(); for (var i = 0; i < 40000; i++) s.add(i)`, `s.forEach(Math.abs)`},
}

func TestBuiltinPollsOnRequest(t *testing.T) {
	for _, tc := range builtinPollOnRequestCases {
		t.Run(tc.name, func(t *testing.T) {
			v := newPollVM(t)
			defer v.Close()
			if _, err := v.EvalScript(tc.setup); err != nil {
				t.Fatal(err)
			}
			if _, err := v.EvalScript(tc.call); err != nil {
				t.Fatalf("with no request: %v", err)
			}
			v.Interrupt()
			_, err := v.EvalScript(tc.call)
			v.ClearInterrupt()
			if !errors.Is(err, ErrInterrupted) {
				t.Fatalf("with a request: err = %v, want ErrInterrupted", err)
			}
		})
	}
}

// A run stopped by its deadline's timer reports ErrDeadlineExceeded even when the clock check
// (deadlinePassed) does not see the deadline yet: the timer and the check race. Both tiers.
//
// Ablate: judge the deadline by deadlinePassed alone in interruptErr; the run reports ErrInterrupted.
func TestDeadlineCheckTrailingTimer(t *testing.T) {
	for _, native := range []bool{false, true} {
		var opts []Option
		if native {
			opts = append(opts, WithNative())
		}
		v := New(mem.New(1<<30, 1<<20), opts...)
		if err := v.InstallBuiltins(); err != nil {
			t.Fatal(err)
		}
		v.SetDeadline(time.Now().Add(20 * time.Millisecond))
		v.deadline = v.deadline.Add(time.Hour) // the check an hour behind the timer
		_, err := v.EvalScript(`for (var i = 0; ; i++) {}`)
		v.Close()
		if !errors.Is(err, ErrDeadlineExceeded) {
			t.Fatalf("native=%v: err = %v, want ErrDeadlineExceeded", native, err)
		}
	}
}
