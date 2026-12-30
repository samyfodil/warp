package js

import (
	"errors"
	"testing"
	"time"

	"github.com/samyfodil/warp/hostos"
)

// pollDeadline is the WithTimeout each case runs under. A Go-side builtin that never reads the
// interrupt word runs to the end and returns success, or stops long after the deadline.
const pollDeadline = 20 * time.Millisecond

// pollSlack is how far past pollDeadline a case may stop. A builtin reads the word every few thousand
// steps, so a stop takes a few milliseconds; the slack is wide because a loaded machine starves the
// timer goroutine.
func pollSlack() time.Duration {
	if raceBuild {
		return time.Second
	}
	return 250 * time.Millisecond
}

// pollCase calls fn on an argument too large to finish within pollDeadline on the machines the suite
// runs on (a faster one skips the case: a call that returns before the deadline says nothing about
// polling). small is an argument that warms fn up (a native Runtime lowers a hot function) and big the
// expression for the one that does not. Each case runs on a Runtime of its own: on a shared one, the
// garbage a case's input left could hold the arena when the next case allocates, and nothing collects
// and retries when an allocation fails.
type pollCase struct{ name, fn, small, big string }

// bigDivisionOperands are a dividend of 32 million bits and a divisor of half that, powers of three:
// math/big divides one less than a power of two by another in a fraction of the time.
const bigDivisionOperands = `(function () { var y = 3n ** 10000000n; return [y * y + 12345n, y] })()`

var pollCases = []pollCase{
	// String.prototype.replace, replaceAll, split and normalize.
	{"replace regexp global", `function f(s) { return s.replace(/a/g, "cc") }`, `"aaa"`, `"a".repeat(1 << 23)`},
	{"replace regexp global function", `function f(s) { return s.replace(/a/g, function (m) { return "cc" }) }`, `"aaa"`, `"a".repeat(1 << 21)`},
	{"replace regexp subclass", `var R = class extends RegExp {}
function f(s) { return s.replace(new R("a", "g"), "cc") }`, `"aaa"`, `"a".repeat(1 << 18)`},
	{"match regexp global", `function f(s) { return s.match(/a/g) }`, `"aaa"`, `"a".repeat(1 << 21)`},
	{"split regexp", `function f(s) { return s.split(/,/) }`, `"a,b"`, `",".repeat(1 << 21)`},
	{"split regexp non-ASCII", `function f(s) { return s.split(/,/) }`, `"a,b"`, `"\u00e9,".repeat(1 << 20)`},
	{"split regexp subclass", `var R = class extends RegExp {}
function f(s) { return s.split(new R(",")) }`, `"a,b"`, `",".repeat(1 << 18)`},
	{"replaceAll string", `function f(s) { return s.replaceAll("a", "cc") }`, `"aaa"`, `"a".repeat(1 << 23)`},
	{"replaceAll template", `function f(s) { return s.replaceAll("a", "$&$&") }`, `"aaa"`, `"a".repeat(1 << 21)`},
	{"replaceAll empty search", `function f(s) { return s.replaceAll("", "-") }`, `"aaa"`, `"a".repeat(1 << 24)`},
	{"split string", `function f(s) { return s.split("a") }`, `"aaa"`, `"a".repeat(1 << 21)`},
	{"split empty separator", `function f(s) { return s.split("") }`, `"aaa"`, `"a".repeat(1 << 22)`},
	{"normalize NFD", `function f(s) { return s.normalize("NFD") }`, `"\u00e9"`, `"\u00e9".repeat(1 << 22)`},
	{"normalize NFC one segment", `function f(s) { return s.normalize("NFC") }`, `"\u00e9"`, `"a" + "\u0301\u0323".repeat(1 << 18)`},
	{"toLowerCase", `function f(s) { return s.toLowerCase() }`, `"AbC"`, `"A".repeat(1 << 27)`},
	{"toLowerCase of a lower-case string", `function f(s) { return s.toLowerCase() }`, `"abc"`, `"a".repeat(1 << 27)`},
	{"toUpperCase", `function f(s) { return s.toUpperCase() }`, `"aBc"`, `"a".repeat(1 << 27)`},
	{"toLowerCase non-ASCII", `function f(s) { return s.toLowerCase() }`, `"\u00c9"`, `"\u00c9".repeat(1 << 23)`},
	{"toLowerCase final sigma", `function f(s) { return s.toLowerCase() }`, `"\u03a3a"`, `"a\u03a3" + "'".repeat(1 << 24)`},
	{"trim", `function f(s) { return s.trim() }`, `" a "`, `" ".repeat(1 << 27)`},
	{"anchor quotes", `function f(s) { return "x".anchor(s) }`, `"a\"b"`, `"\"".repeat(1 << 24)`},
	{"JSON.stringify string", `function f(s) { return JSON.stringify(s) }`, `"ab"`, `"a".repeat(1 << 27)`},
	// JSON.parse's scans, over flat text: a rope's flattening is a copy that does not poll.
	{"JSON.parse white space", `function f(s) { return JSON.parse(s) }`, `" 1"`, `"1".padStart(1 << 28)`},
	{"JSON.parse string", `function f(s) { return JSON.parse(s) }`, `'"a"'`, `JSON.stringify("a".repeat(1 << 27))`},
	{"JSON.parse string escapes", `function f(s) { return JSON.parse(s) }`, `'"\\u0041"'`, `JSON.stringify("\u0001".repeat(1 << 24))`},
	{"JSON.parse number", `function f(s) { return JSON.parse(s) }`, `"1"`, `"1".repeat(1 << 27)`},
	{"parseFloat digits", `function f(s) { return parseFloat(s) }`, `"1.5"`, `"1".repeat(1 << 26)`},
	{"parseFloat white space", `function f(s) { return parseFloat(s) }`, `" 1"`, `" ".repeat(1 << 26)`},
	{"parseInt digits", `function f(s) { return parseInt(s) }`, `"15"`, `"1".repeat(1 << 26)`},

	// BigInt arithmetic, digits and StringToBigInt.
	{"BigInt multiply", `function f(p) { return p[0] * p[1] }`, `[12n, 5n]`, `[(1n << 120000000n) - 1n, (1n << 120000000n) - 3n]`},
	{"BigInt divide", `function f(p) { return p[0] / p[1] }`, `[12n, 5n]`, bigDivisionOperands},
	{"BigInt remainder", `function f(p) { return p[0] % p[1] }`, `[12n, 5n]`, bigDivisionOperands},
	{"BigInt exponent", `function f(e) { return 3n ** e }`, `5n`, `12000000n`},
	{"BigInt toString", `function f(x) { return x.toString() }`, `12n`, `(1n << 4000000n) - 1n`},
	{"BigInt toString radix", `function f(x) { return x.toString(7) }`, `12n`, `(1n << 4000000n) - 1n`},
	{"BigInt String", `function f(x) { return String(x) }`, `12n`, `(1n << 4000000n) - 1n`},
	{"BigInt template", "function f(x) { return `${x}` }", `12n`, `(1n << 4000000n) - 1n`},
	{"BigInt concatenation", `function f(x) { return "" + x }`, `12n`, `(1n << 4000000n) - 1n`},
	{"BigInt parse", `function f(s) { return BigInt(s) }`, `"12"`, `"1".repeat(1 << 21)`},
	{"BigInt compared with a string", `function f(s) { return 1n < s }`, `"12"`, `"1".repeat(1 << 21)`},

	// RegExp.prototype.source.
	{"RegExp source", `function f(r) { return r.source }`, `/ab/`, `new RegExp("a".repeat(1 << 26))`},
	{"RegExp source escapes", `function f(r) { return r.source }`, `/a\/b/`, `new RegExp("\\/".repeat(1 << 23))`},
	// A subject a RegExp has not seen is decoded to UTF-16 and then to the matcher's runes; a stopped
	// decode keeps nothing, so each attempt decodes again.
	{"RegExp subject decode", `function f(s) { return /b/.exec(s) }`, `"abc"`, `"\u00e9".repeat(1 << 24)`},
	{"RegExp subject pairs", `function f(s) { return /b/u.exec(s) }`, `"abc"`, `"\u00e9\ud83d\ude00".repeat(1 << 22)`},
	{"RegExp ASCII subject", `function f(s) { return s.replace(/(b)+c/, "x") }`, `"abc"`, `"a".repeat(1 << 25)`},
	// A literal alternation tests an all-ASCII subject in its bytes, every position a candidate here.
	// The setup's own test flattens the subject and learns it is all ASCII.
	{"RegExp literal set scan", `function f(s) { return /ab|ac|ad|ae|af|ag/.test(s) }`, `"abc"`,
		`(function () { var s = "a".repeat(1 << 24); /ab|ac|ad|ae|af|ag/.test(s); return s })()`},

	// TypedArray.
	{"Float64Array sort", `function f(t) { return t.sort() }`, `new Float64Array(3)`, `new Float64Array(2e7)`},
	{"Float64Array toSorted", `function f(t) { return t.toSorted() }`, `new Float64Array(3)`, `new Float64Array(2e7)`},
	{"Uint8Array fill", `function f(t) { return t.fill(1) }`, `new Uint8Array(3)`, `new Uint8Array(1 << 25)`},
	{"Uint8Array set", `function f(p) { return p[0].set(p[1]) }`, `[new Uint8Array(3), new Uint8Array(3)]`,
		`[new Uint8Array(1 << 26), new Uint8Array(1 << 26)]`},
	{"Uint8Array set overlapping", `function f(t) { return t.set(t.subarray(1)) }`, `new Uint8Array(3)`, `new Uint8Array(1 << 22)`},
	{"Uint8Array set array", `function f(p) { return p[0].set(p[1]) }`, `[new Uint8Array(3), [1, 2, 3]]`,
		`[new Uint8Array(1 << 21), new Array(1 << 21).fill(1)]`},
	{"Uint8Array slice", `function f(t) { return t.slice() }`, `new Uint8Array(3)`, `new Uint8Array(1 << 24)`},
	{"Uint8Array reverse", `function f(t) { return t.reverse() }`, `new Uint8Array(3)`, `new Uint8Array(1 << 24)`},
	{"Uint8Array toReversed", `function f(t) { return t.toReversed() }`, `new Uint8Array(3)`, `new Uint8Array(1 << 24)`},
	{"Uint8Array map builtin callback", `function f(t) { return t.map(Math.abs) }`, `new Uint8Array(3)`, `new Uint8Array(1 << 22)`},
	{"Uint8Array filter builtin callback", `function f(t) { return t.filter(Boolean) }`, `new Uint8Array(3)`, `new Uint8Array(1 << 22)`},
	{"Uint8Array indexOf", `function f(t) { return t.indexOf(2) }`, `new Uint8Array(3)`, `new Uint8Array(1 << 27)`},
	{"Uint8Array lastIndexOf", `function f(t) { return t.lastIndexOf(2) }`, `new Uint8Array(3)`, `new Uint8Array(1 << 27)`},
	{"Float64Array includes", `function f(t) { return t.includes(2) }`, `new Float64Array(3)`, `new Float64Array(1 << 25)`},
	{"Uint16Array from Uint8Array", `function f(t) { return new Uint16Array(t) }`, `new Uint8Array(3)`, `new Uint8Array(1 << 23)`},
	{"Float64Array from Array", `function f(a) { return new Float64Array(a) }`, `[1, 2, 3]`, `new Array(1 << 21).fill(1)`},

	// URI and Annex B escapes, well-formedness, lastIndexOf.
	{"encodeURIComponent", `function f(s) { return encodeURIComponent(s) }`, `"a b"`, `"ab c".repeat(1 << 23)`},
	{"decodeURIComponent", `function f(s) { return decodeURIComponent(s) }`, `"%41"`, `"%41".repeat(1 << 24)`},
	{"escape", `function f(s) { return escape(s) }`, `"a b"`, `"ab c".repeat(1 << 23)`},
	{"unescape", `function f(s) { return unescape(s) }`, `"%41"`, `"%41".repeat(1 << 23)`},
	{"lastIndexOf", `function f(s) { return s.lastIndexOf("zzz") }`, `"ab"`, `"abcdefgh".repeat(1 << 23)`},
	{"indexOf long needle wide", `function f(s) { return s.indexOf("a".repeat(1 << 17) + "b") }`, `"\u00e9a"`, `"\u00e9" + "a".repeat(1 << 19)`},
	{"lastIndexOf long needle", `function f(s) { return s.lastIndexOf("a".repeat(1 << 17) + "b") }`, `"ab"`, `"a".repeat(1 << 19)`},

	// String padding: the argument is the length asked for. The ASCII paths copy at memmove speed and
	// finish inside the deadline at any size a Runtime holds, so only the unit path is timed here.
	{"padEnd non-ASCII filler", `function f(n) { return "x".padEnd(n, "\u00e9") }`, `3`, `1 << 25`},
	{"repeat", `function f(n) { return "ab".repeat(n) }`, `3`, `1 << 27`},

	// Array and collections.
	{"Array indexOf", `function f(a) { return a.indexOf(2) }`, `[1, 2, 3]`, `new Array(1 << 23).fill(1)`},
	{"Array slice", `function f(a) { return a.slice() }`, `[1, 2, 3]`, `new Array(1 << 23).fill(1)`},
	{"Array slice range", `function f(a) { return a.slice(0, a.length) }`, `[1, 2, 3]`, `new Array(1 << 22).fill(1)`},
	{"Array unshift", `function f(a) { return a.unshift(0) }`, `[1, 2, 3]`, `new Array(1 << 21).fill(1)`},
	{"Array shift", `function f(a) { return a.shift() }`, `[1, 2, 3]`, `new Array(1 << 22).fill(1)`},
	{"Array toSpliced", `function f(a) { return a.toSpliced(0, 1) }`, `[1, 2, 3]`, `new Array(1 << 22).fill(1)`},
	{"Array toSpliced middle", `function f(a) { return a.toSpliced(a.length >> 1, 1, 2) }`, `[1, 2, 3]`, `new Array(1 << 22).fill(1)`},
	{"Array toReversed", `function f(a) { return a.toReversed() }`, `[1, 2, 3]`, `new Array(1 << 22).fill(1)`},
	{"Array with", `function f(a) { return a.with(0, 2) }`, `[1, 2, 3]`, `new Array(1 << 22).fill(1)`},
	{"Array concat", `function f(a) { return a.concat(a) }`, `[1, 2, 3]`, `new Array(1 << 22).fill(1)`},
	{"Array copyWithin", `function f(a) { return a.copyWithin(0, 1) }`, `[1, 2, 3]`, `new Array(1 << 23).fill(1)`},
	{"Array copyWithin overlapping", `function f(a) { return a.copyWithin(1, 0) }`, `[1, 2, 3]`, `new Array(1 << 23).fill(1)`},
	{"Array literal spread", `function f(a) { return [...a] }`, `[1, 2, 3]`, `new Array(1 << 21).fill(1)`},
	{"Object.entries", `function f(o) { return Object.entries(o) }`, `({a: 1, b: 2})`,
		`(function () { var o = {}; for (var i = 0; i < 3e5; i++) o["k" + i] = i; return o })()`},
	{"Object.assign", `function f(o) { return Object.assign({}, o) }`, `({a: 1, b: 2})`,
		`(function () { var o = {}; for (var i = 0; i < 3e5; i++) o["k" + i] = i; return o })()`},
	{"Object.defineProperties", `function f(d) { return Object.defineProperties({}, d) }`, `({a: {value: 1}})`,
		`(function () { var o = {}; for (var i = 0; i < 1 << 18; i++) o["k" + i] = {value: i}; return o })()`},
	{"Object.keys", `function f(a) { return Object.keys(a) }`, `[1, 2, 3]`, `new Array(1 << 22).fill(1)`},
	{"Object.groupBy builtin callback", `function f(a) { return Object.groupBy(a, Math.abs) }`, `[1, 2, 3]`, `new Array(1 << 21).fill(1)`},
	{"iterator reduce builtin callback", `function f(a) { return a.values().reduce(Math.max) }`, `[1, 2, 3]`, `new Array(1 << 21).fill(1)`},
	{"iterator drop", `function f(a) { return a.values().drop(1e9).next() }`, `[1, 2, 3]`, `new Array(1 << 21).fill(1)`},
	{"string spread", `function f(s) { return [...s] }`, `"\u00e9"`, `"\u00e9".repeat(1 << 19)`},
	{"Set union", `function f(s) { return s.union(s) }`, `new Set([1, 2, 3])`,
		`(function () { var s = new Set(); for (var i = 0; i < 8e5; i++) s.add(i); return s })()`},
	{"Set isSubsetOf", `function f(s) { return s.isSubsetOf(s) }`, `new Set([1, 2, 3])`,
		`(function () { var s = new Set(); for (var i = 0; i < 8e5; i++) s.add(i); return s })()`},
	{"Set forEach builtin callback", `function f(s) { return s.forEach(Math.abs) }`, `new Set([1, 2, 3])`,
		`(function () { var s = new Set(); for (var i = 0; i < 2e6; i++) s.add(i); return s })()`},
	{"Set from Float64Array", `function f(t) { return new Set(t) }`, `new Float64Array(3)`,
		`(function () { var t = new Float64Array(4e6); for (var i = 0; i < t.length; i++) t[i] = i; return t })()`},
}

var pollTiers = []struct {
	name string
	opts []Option
}{{"bytecode", []Option{WithInterpreterOnly()}}, {"native", nil}}

// pollAttempts is how many times a case calls its function on the same Runtime. A stop reads the
// interrupt word within a few tens of milliseconds of CPU, so the best attempt shows how long the
// builtin takes to notice it.
const pollAttempts = 3

var (
	errReturned  = errors.New("the call returned instead of failing")
	errTooFast   = errors.New("the call returned inside the deadline")
	errTimerLate = errors.New("the deadline's timer fired only as the call returned")
)

// pollTail is how long before a call returned the deadline's timer must have fired for the attempt to
// say anything: a timer starved until the call ends (its goroutine's P busy in native code) fires as
// the call returns, after the builtin's last poll.
const pollTail = 2 * time.Millisecond

// processCPU is the CPU time the process has used, false where the host does not report it.
func processCPU() (time.Duration, bool) {
	u, ok := hostos.Real().Proc.(hostos.ResourceUser)
	if !ok {
		return 0, false
	}
	ru, err := u.Getrusage(0)
	return ru.Utime + ru.Stime, err == nil
}

// runPollCase returns the overshoot of each attempt, and the last attempt's error when it was not
// ErrTimeout. The overshoot is how long the call ran on after it was asked to stop: after the deadline,
// or after the deadline's timer fired when that was later, as native code reads only the word the
// timer sets and the timer goroutine of a loaded machine runs late. It is also at most the CPU time
// the process used during the call: an oversubscribed machine leaves the caller waiting for a CPU
// between two polls, while a builtin that does not poll spends CPU on the work left. A call that
// returns past the deadline is tried again, with half the deadline: a builtin makes its result (the
// string, the array) after its last poll, so a deadline that falls in that tail says nothing. One that
// never polls returns every time; a deadline grown from the time it took could let a warm call (its
// input's memory touched) finish inside it. A call whose deadline's timer fired only as it returned, or
// not at all, says nothing either: errTimerLate, unless a later attempt shows more. A call that returns
// inside its deadline, at any attempt, is too short on this machine for a stop to show (the first
// attempt can be slow, its input's memory not yet touched): errTooFast.
func runPollCase(t *testing.T, r *Runtime, tc pollCase) (overs []time.Duration, err error) {
	t.Helper()
	setup := tc.fn + "\nfor (var k = 0; k < 3000; k++) f(" + tc.small + ")\nvar big = " + tc.big
	if _, err := r.RunString(setup); err != nil {
		t.Fatal(err)
	}
	deadline := pollDeadline
	for range pollAttempts {
		r.SetTimeout(deadline)
		cpu0, hasCPU := processCPU()
		t0 := time.Now()
		_, err = r.RunString(`f(big)`)
		end := time.Now()
		cpu1, _ := processCPU()
		elapsed := end.Sub(t0)
		over := elapsed - deadline
		fired, ok := r.vm.DeadlineFiredAt()
		if ok {
			over = min(over, end.Sub(fired))
		}
		if hasCPU {
			over = min(over, cpu1-cpu0)
		}
		r.SetTimeout(0)
		overs = append(overs, over)
		if err == nil {
			if elapsed < deadline {
				return overs, errTooFast
			}
			err = errReturned
			if !ok || end.Sub(fired) < pollTail {
				err = errTimerLate
			}
			deadline /= 2
			continue
		}
		if !errors.Is(err, ErrTimeout) {
			return overs, err
		}
		err = nil
		if over <= pollSlack() {
			break
		}
	}
	if v, verr := r.RunString(`[1, 2, 3].map(x => x * 2).join("-")`); verr != nil || v.String() != "2-4-6" {
		t.Fatalf("Runtime unusable afterwards: %v, %v", v, verr)
	}
	return overs, err
}

// Each builtin stops at the deadline with ErrTimeout on both tiers instead of running on and
// returning success.
func TestBuiltinsPollTheDeadline(t *testing.T) {
	for _, tier := range pollTiers {
		for _, tc := range pollCases {
			t.Run(tc.name+"/"+tier.name, func(t *testing.T) {
				r := newRT(t, append([]Option{WithMemoryLimit(1 << 30)}, tier.opts...)...)
				overs, err := runPollCase(t, r, tc)
				t.Logf("overshoot %v", overs)
				if errors.Is(err, errTooFast) {
					t.Skipf("an attempt finished inside its deadline: the input is too small for this machine to reach it")
				}
				if errors.Is(err, errTimerLate) {
					t.Skipf("the deadline's timer fired only as the last attempt returned: this machine runs the timer too late to tell")
				}
				if err != nil {
					t.Fatalf("err = %v, want ErrTimeout", err)
				}
				if last := overs[len(overs)-1]; last > pollSlack() {
					t.Errorf("stopped %v after each attempt's stop request (a deadline of %v at first) in each of %d attempts, want under %v", overs, pollDeadline, pollAttempts, pollSlack())
				}
			})
		}
	}
}
