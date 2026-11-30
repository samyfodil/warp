package runtime

// Tests for Stage-2 generators: consuming an iterable via the iterator protocol — for-of and spread
// over a generator, and yield* delegation (over a generator and over an array).

import (
	"testing"

	"github.com/samyfodil/warp/internal/value"
)

func TestRunIteratorProtocol(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want float64
	}{
		{"for-of over generator", `function* g() { yield 1; yield 2; yield 3; } var s = 0; for (var x of g()) s += x; s`, 6},
		{"for-of over generator with break", `function* g() { yield 1; yield 2; yield 3; } var s = 0; for (var x of g()) { if (x === 2) break; s += x; } s`, 1},
		{"for-of over generator with continue", `function* g() { yield 1; yield 2; yield 3; } var s = 0; for (var x of g()) { if (x === 2) continue; s += x; } s`, 4},
		{"for-of over array still works", `var s = 0; for (var x of [10, 20, 30]) s += x; s`, 60},
		{"for-of destructuring over generator", `function* g() { yield [1, 2]; yield [3, 4]; } var s = 0; for (var [a, b] of g()) s += a * 10 + b; s`, 46},
		{"for-of over empty generator", `function* g() {} var n = 0; for (var x of g()) n++; n`, 0},

		{"array spread of generator", `function* g() { yield 1; yield 2; yield 3; } var a = [...g()]; a.length * 100 + a[0] * 10 + a[2]`, 313},
		{"array spread mixed", `function* g() { yield 2; yield 3; } var a = [1, ...g(), 4]; a[0] * 1000 + a[1] * 100 + a[2] * 10 + a[3]`, 1234},
		{"call spread of generator", `function* g() { yield 5; yield 6; } function f(a, b) { return a * 10 + b; } f(...g())`, 56},
		{"array spread of array still works", `var a = [...[1, 2], ...[3, 4]]; a.length`, 4},

		{"yield* generator", `function* inner() { yield 1; yield 2; } function* g() { yield* inner(); yield 3; } var s = 0; for (var x of g()) s += x; s`, 6},
		{"yield* array", `function* g() { yield* [1, 2, 3]; } var s = 0; for (var x of g()) s += x; s`, 6},
		{"yield* return value", `function* inner() { yield 1; return 99; } function* g() { var r = yield* inner(); yield r; } var it = g(); it.next(); it.next().value`, 99},
		{"yield* threads resume value", `function* inner() { var x = yield 1; return x; } function* g() { var r = yield* inner(); yield r; } var it = g(); it.next(); it.next(7).value`, 7},
		{"yield* then more", `function* g() { yield* [1, 2]; yield 3; yield 4; } var a = [...g()]; a[0] + a[1] * 10 + a[2] * 100 + a[3] * 1000`, 4321},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			wantNumber(t, tc.src, runClass(t, tc.src), tc.want)
		})
	}
}

func TestRunIteratorProtocolBooleans(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want bool
	}{
		{"non-iterable for-of throws", `var t = false; try { for (var x of 5) {} } catch (e) { t = e instanceof TypeError; } t`, true},
		{"non-iterable spread throws", `var t = false; try { var a = [...5]; } catch (e) { t = e instanceof TypeError; } t`, true},
		{"for-of over generator consumes once", `function* g() { yield 1; yield 2; } var it = g(); var s = 0; for (var x of it) s += x; var more = false; for (var y of it) more = true; !more`, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, want := runClass(t, tc.src), value.Bool(tc.want)
			if got != want {
				t.Errorf("run(%q) = %v, want %v", tc.src, got, want)
			}
		})
	}
}
