//go:build amd64 || arm64

package runtime

import (
	"bytes"
	"fmt"
	"math/bits"
	"slices"
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/jitcore"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// TestCoreTypedArraySort: sort and toSorted answer as node does, of every kind and whether the kernel
// or Go sorts: integers in value order, floats with -0 before +0 and every NaN last, a negative one
// too, the elements of a view only, a length-tracking view resized, out-of-bounds and detached views,
// a comparator, a subclass, a shared buffer, arrays long enough to poll, and (past node) a view of an
// immutable buffer, which sort may not write.
func TestCoreTypedArraySort(t *testing.T) {
	runCoreCases(t, []coreCase{{`var out = [], x = 7;
function rnd() { x = (x * 1103515245 + 12345) % 2147483648; return x; }
function show(t) { return Array.prototype.map.call(t, function (v) { return Object.is(v, -0) ? '-0' : String(v); }).join(' '); }
var vals = [0, -0, 1, -1, 127, -128, 255, 256, 32767, -32768, 65535, 2147483647, -2147483648, 4294967295, 0.5, -0.5, 1e10, -1e10, Infinity, -Infinity, NaN, 3.25, -3.25, 1e-40, -1e-40, 65504, -65504, 6e-8, NaN, -0, 0];
[Int8Array, Uint8Array, Uint8ClampedArray, Int16Array, Uint16Array, Int32Array, Uint32Array, Float32Array, Float64Array, Float16Array].forEach(function (K) {
  var t = new K(vals.length + 40);
  vals.forEach(function (v, i) { t[i] = v; });
  for (var i = vals.length; i < t.length; i++) t[i] = rnd() % 1000 - 500;
  var u = t.toSorted(), s = show(t.sort());
  out.push(K.name + ': ' + s + (show(u) === s ? '' : ' toSorted differs'));
  out.push(show(new K(0).sort()) + '|' + show(new K([5]).sort()) + '|' + show(new K([2, 1]).toSorted()) + '|' + show(new K([1, 2]).sort()));
});
var bvals = [0n, -1n, 1n, 2n ** 63n - 1n, -(2n ** 63n), 2n ** 64n - 1n, 5n, -5n, 1n << 40n];
[BigInt64Array, BigUint64Array].forEach(function (K) {
  var t = new K(bvals.length + 20);
  bvals.forEach(function (v, i) { t[i] = v; });
  for (var i = bvals.length; i < t.length; i++) t[i] = BigInt(rnd() % 1000 - 500);
  var u = t.toSorted(), s = show(t.sort());
  out.push(K.name + ': ' + s + (show(u) === s ? '' : ' toSorted differs'));
});
var f64 = new Float64Array([1, 0, -1, 2]); new DataView(f64.buffer).setUint32(12, 0xFFF80000, true); out.push(show(f64.sort()));
var f32 = new Float32Array([1, 0, -1, 2]); new DataView(f32.buffer).setUint32(4, 0xFFC00001, true); out.push(show(f32.sort()));
var f16 = new Float16Array([1, 0, -1, 2]); new DataView(f16.buffer).setUint16(2, 0xFE01, true); out.push(show(f16.toSorted()));
try { Int8Array.prototype.sort.call([3, 1]); out.push('no'); } catch (e) { out.push(e.constructor.name); }
try { Int8Array.prototype.toSorted.call({length: 2}); out.push('no'); } catch (e) { out.push(e.constructor.name); }
out.push(show(new Int8Array([1, 3, 2]).sort(function (a, b) { return b - a; })), show(new Int8Array([1, 3, 2]).toSorted(function (a, b) { return b - a; })));
try { new Int8Array([1]).sort(1); out.push('no'); } catch (e) { out.push(e.constructor.name); }
try { new Int8Array([1]).toSorted(null); out.push('no'); } catch (e) { out.push(e.constructor.name); }
out.push(show(new Int8Array([2, 1]).sort(undefined)), show(new Int8Array([2, 1]).toSorted(undefined)));
var r = new Uint8Array([3, 1]); out.push(r.sort() === r, r.toSorted() !== r);
var base = new Uint8Array([9, 8, 7, 6, 5, 4]); base.subarray(1, 4).sort(); out.push(show(base), show(base.subarray(2).toSorted()));
var rab = new ArrayBuffer(4, {maxByteLength: 8}), lt = new Uint8Array(rab); lt.set([4, 3, 2, 1]); rab.resize(6); lt[4] = 9; out.push(show(lt.sort()), show(lt.toSorted()));
var fx = new Uint8Array(rab, 0, 3); rab.resize(2); try { fx.sort(); out.push('no'); } catch (e) { out.push(e.constructor.name); }
var dt = new Uint8Array([2, 1]); dt.buffer.transfer(); try { dt.sort(); out.push('no'); } catch (e) { out.push(e.constructor.name); }
try { dt.toSorted(); out.push('no'); } catch (e) { out.push(e.constructor.name); }
class MyU8 extends Uint8Array {} var m = new MyU8([2, 1]); out.push(m.toSorted().constructor === Uint8Array, m.sort().constructor === MyU8);
var sh = new Int16Array(new SharedArrayBuffer(8)); sh.set([4, -3, 2, 1]); out.push(show(sh.sort()), show(sh.toSorted()));
var bg = new Float64Array(20000); for (var i = 0; i < bg.length; i++) bg[i] = rnd() / 7 - 1e8;
var bs = bg.toSorted(), ok = true; for (var i = 1; i < bs.length; i++) if (!(bs[i - 1] <= bs[i])) ok = false;
bg.sort(); for (var i = 0; i < bs.length; i++) if (bg[i] !== bs[i]) ok = false; out.push(ok, bg[0], bg[bg.length - 1]);
out.join('\n')`, `Int8Array: -128 -128 -116 -116 -108 -100 -100 -100 -100 -92 -92 -84 -76 -76 -68 -68 -60 -52 -52 -44 -44 -44 -44 -32 -28 -28 -12 -12 -4 -4 -3 -1 -1 -1 -1 -1 -1 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 1 3 4 4 28 28 28 32 52 60 68 100 116 116 124 127
|5|1 2|1 2
Uint8Array: 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 1 3 12 20 32 36 44 52 68 68 68 76 84 84 92 92 116 124 124 124 127 128 132 132 140 148 148 164 164 172 188 196 196 204 204 204 204 204 204 212 224 228 236 236 236 236 253 255 255 255 255 255 255
|5|1 2|1 2
Uint8ClampedArray: 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 1 3 28 84 92 100 127 172 180 204 212 255 255 255 255 255 255 255 255 255 255 255 255 255 255 255 255 255 255
|5|1 2|1 2
Int16Array: -32768 -7168 -492 -420 -380 -356 -332 -324 -308 -300 -228 -212 -204 -196 -180 -172 -164 -140 -128 -92 -44 -32 -28 -3 -1 -1 -1 -1 0 0 0 0 0 0 0 0 0 0 0 0 0 0 1 3 12 12 32 44 44 76 100 124 127 140 156 164 172 180 204 244 255 256 284 308 308 340 364 396 452 7168 32767
|5|1 2|1 2
Uint16Array: 0 0 0 0 0 0 0 0 0 0 0 0 0 0 1 3 4 32 36 68 84 92 124 127 164 204 220 255 256 316 372 388 388 468 476 7168 32767 32768 58368 65100 65124 65124 65140 65140 65164 65180 65180 65188 65228 65292 65324 65324 65332 65364 65372 65380 65380 65380 65404 65408 65436 65444 65468 65484 65504 65516 65533 65535 65535 65535 65535
|5|1 2|1 2
Int32Array: -2147483648 -1410065408 -65504 -32768 -372 -364 -340 -300 -212 -212 -196 -164 -128 -124 -124 -116 -100 -100 -84 -76 -68 -68 -52 -52 -28 -3 -1 -1 0 0 0 0 0 0 0 0 0 0 0 0 0 1 3 28 28 44 44 52 52 76 84 124 127 180 188 236 252 255 256 292 292 332 428 453 460 476 32767 65504 65535 1410065408 2147483647
|5|1 2|1 2
Uint32Array: 0 0 0 0 0 0 0 0 0 0 0 0 0 1 3 36 44 60 68 76 76 76 84 116 127 148 156 188 228 252 255 256 292 356 388 428 428 468 484 492 32767 65504 65535 1410065408 2147483647 2147483648 2884901888 4294901792 4294934528 4294966820 4294966852 4294966884 4294966900 4294966932 4294967028 4294967084 4294967116 4294967140 4294967164 4294967168 4294967172 4294967180 4294967188 4294967252 4294967260 4294967260 4294967260 4294967276 4294967293 4294967295 4294967295
|5|1 2|1 2
Float32Array: -Infinity -10000000000 -2147483648 -65504 -32768 -484 -468 -364 -348 -340 -292 -252 -228 -220 -196 -148 -140 -128 -116 -60 -44 -44 -3.25 -1 -0.5 -9.99994610111476e-41 -0 -0 0 0 9.99994610111476e-41 5.99999978589949e-8 0.5 1 3.25 20 36 60 60 60 92 108 116 124 127 140 148 156 156 204 212 252 255 256 260 356 356 444 468 476 492 492 32767 65504 65535 2147483648 4294967296 10000000000 Infinity NaN NaN
|5|1 2|1 2
Float64Array: -Infinity -10000000000 -2147483648 -65504 -32768 -444 -436 -420 -396 -396 -396 -356 -300 -300 -292 -260 -252 -220 -196 -188 -172 -128 -116 -92 -60 -4 -3.25 -1 -0.5 -1e-40 -0 -0 0 0 1e-40 6e-8 0.5 1 3.25 12 20 36 76 124 127 140 180 196 228 228 244 252 255 256 292 300 300 316 356 356 364 420 32767 65504 65535 2147483647 4294967295 10000000000 Infinity NaN NaN
|5|1 2|1 2
Float16Array: -Infinity -Infinity -Infinity -65504 -32768 -500 -500 -452 -420 -364 -340 -276 -268 -252 -244 -236 -148 -128 -84 -36 -4 -3.25 -1 -0.5 -0 -0 -0 0 0 0 5.960464477539063e-8 0.5 1 3.25 20 36 44 68 100 116 127 156 188 212 244 252 255 256 276 284 284 292 308 332 356 356 412 420 436 444 444 476 32768 65504 Infinity Infinity Infinity Infinity Infinity NaN NaN
|5|1 2|1 2
BigInt64Array: -9223372036854775808 -500 -428 -380 -332 -284 -268 -260 -244 -228 -220 -196 -188 -28 -5 -1 -1 0 1 5 28 108 116 132 188 213 236 1099511627776 9223372036854775807
BigUint64Array: 0 1 5 44 92 100 116 276 276 276 292 316 324 468 484 1099511627776 9223372036854775807 9223372036854775808 18446744073709551132 18446744073709551132 18446744073709551284 18446744073709551364 18446744073709551516 18446744073709551516 18446744073709551540 18446744073709551580 18446744073709551611 18446744073709551615 18446744073709551615
-1 1 2 NaN
-1 1 2 NaN
-1 1 2 NaN
TypeError
TypeError
3 2 1
3 2 1
TypeError
TypeError
1 2
1 2
true
true
9 6 7 8 5 4
4 5 7 8
0 1 2 3 4 9
0 1 2 3 4 9
TypeError
TypeError
TypeError
true
true
-3 1 2 4
-3 1 2 4
true
-99997037.71428572
206781440`, 0, false}, {`var v = new Uint8Array(new Uint8Array([3, 1, 2]).buffer.transferToImmutable()), out = [];
try { v.sort(); out.push('no'); } catch (e) { out.push(e.constructor.name); }
out.push(v.toSorted().join(), v.join()); out.join('|')`, `TypeError|1,2,3|3,1,2`, 0, false}})
}

// TestCoreTypedArraySortInMachineCode: sort and toSorted of short arrays of every kind run in machine
// code, none left to Go, called from the bytecode tier and from baseline code (WithNative).
func TestCoreTypedArraySortInMachineCode(t *testing.T) {
	src := `var ks = [Int8Array, Uint8Array, Uint8ClampedArray, Int16Array, Uint16Array, Int32Array, Uint32Array, Float32Array, Float64Array, Float16Array], s = 0;
for (var r = 0; r < 20; r++) {
  for (var k = 0; k < ks.length; k++) {
    var a = new ks[k]([5, -1, 3, r, 0.5, -0, 2]), b = a.toSorted(); a.sort(); s += a[0] + b[6];
  }
  var c = new BigInt64Array([5n, -1n, BigInt(r)]); c.sort(); s += Number(c[0]); s += Number(new BigUint64Array([5n, 1n]).toSorted()[0]);
}
s`
	for _, native := range []bool{false, true} {
		opts := []Option{WithHandoffCensus()}
		if native {
			opts = append(opts, WithNative())
		}
		v := New(mem.New(1<<24, 1<<18), opts...)
		if err := v.LoadProgram(compileProgram(t, src)); err != nil {
			t.Fatal(err)
		}
		if err := v.InstallBuiltins(); err != nil {
			t.Fatal(err)
		}
		got, err := v.Run()
		if err != nil {
			t.Fatal(err)
		}
		if s := v.ToString(got); s != "85900663015" {
			t.Errorf("native %v: got %s", native, s)
		}
		for _, w := range []int{coreout.WholeTypedArraySort, coreout.WholeTypedArrayToSorted} {
			if n := v.HandoffCensus()[fmt.Sprintf("Whole %d", w)]; n != 0 {
				t.Errorf("native %v, whole %d: %d calls left to Go", native, w, n)
			}
		}
	}
}

// TestCoreTypedArraySortHeapFallback: a sort whose quicksort passes its bound on the work its
// partitions do, which only an input made against its pivots reaches, finishes as a heap sort, and
// one that polls resumes it where it stopped. The test makes the run loop of the Go entry with the
// interrupt word set, so the sort polls at every chunk, and raises the work the quicksort's first
// poll leaves in the resume word (its ranges' count below, its work above) past any bound.
func TestCoreTypedArraySortHeapFallback(t *testing.T) {
	vm := New(mem.New(1<<24, 1<<18))
	if err := vm.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	f, err := vm.EvalScript(`var f = new Float64Array(200000); for (var i = 0; i < f.length; i++) f[i] = (i * 7919) % 1000003 / 3 - 1e5; f`)
	if err != nil {
		t.Fatal(err)
	}
	region := []value.Value{f, value.Undefined}
	var seen []uint64
	var state, aux uint64
	vm.mem.WriteUint32(mem.HdrInterrupt, 1)
	for runs := 0; ; runs++ {
		if runs > 1000 {
			t.Fatal("the sort does not end")
		}
		vm.mem.WriteUint64(mem.HdrCoreResume, state)
		vm.mem.WriteUint64(mem.HdrCoreResumeAux, aux)
		vm.mem.WriteUint64(mem.HdrCoreOut, uint64(coreout.InGo))
		declined := jitcore.Call(jitcore.GenTypedArraySort, vm.mem.Bytes(), region, 0)
		w := vm.mem.ReadUint64(mem.HdrCoreOut)
		vm.mem.WriteUint64(mem.HdrCoreOut, 0)
		vm.mem.CloseRoom()
		if !declined {
			break
		}
		if coreout.Out(uint32(w)) != coreout.OutPoll || w>>32 == 0 {
			t.Fatalf("outcome %#x, want a poll that says where to resume", w)
		}
		state, aux = vm.mem.ReadUint64(mem.HdrCoreArgs), vm.mem.ReadUint64(mem.HdrCoreArgs+8)
		if len(seen) == 0 {
			aux |= ^uint64(0xff)
		}
		seen = append(seen, state)
	}
	vm.mem.WriteUint32(mem.HdrInterrupt, 0)
	if len(seen) < 3 || seen[1] == seen[0] || slices.ContainsFunc(seen[2:], func(s uint64) bool { return s != seen[1] }) {
		t.Errorf("the sort resumed at states %v, want its quicksort's once and then only its heap sort's", seen)
	}
	if ok, err := vm.EvalScript(`f.every((v, i) => i === 0 || f[i - 1] <= v)`); err != nil || ok != value.True {
		t.Errorf("not sorted (%v, %v)", ok, err)
	}
}

// TestCoreTypedArraySortPollsInPartition: a sort polls inside a partition, not only between them,
// so an interrupt stops it within a bounded part of a long range's partition; the run made again
// after that poll ends the sort.
func TestCoreTypedArraySortPollsInPartition(t *testing.T) {
	const n = 1 << 20
	vm := New(mem.New(1<<25, 1<<18))
	if err := vm.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	f, err := vm.EvalScript(`var f = new Float64Array(1 << 20); for (var i = 0; i < f.length; i++) f[i] = f.length - i; f`)
	if err != nil {
		t.Fatal(err)
	}
	region := []value.Value{f, value.Undefined}
	var state, aux uint64
	vm.mem.WriteUint32(mem.HdrInterrupt, 1)
	for runs := 0; ; runs++ {
		if runs > 10000 {
			t.Fatal("the sort does not end")
		}
		vm.mem.WriteUint64(mem.HdrCoreResume, state)
		vm.mem.WriteUint64(mem.HdrCoreResumeAux, aux)
		vm.mem.WriteUint64(mem.HdrCoreOut, uint64(coreout.InGo))
		declined := jitcore.Call(jitcore.GenTypedArraySort, vm.mem.Bytes(), region, 0)
		w := vm.mem.ReadUint64(mem.HdrCoreOut)
		vm.mem.WriteUint64(mem.HdrCoreOut, 0)
		vm.mem.CloseRoom()
		if !declined {
			break
		}
		if coreout.Out(uint32(w)) != coreout.OutPoll || w>>32 == 0 {
			t.Fatalf("outcome %#x, want a poll that says where to resume", w)
		}
		if runs == 0 {
			moved, err := vm.EvalScript(`var m = 0; for (var i = 0; i < f.length; i++) if (f[i] !== f.length - i) m++; m`)
			if err != nil {
				t.Fatal(err)
			}
			if m := moved.Number(); m > n/4 {
				t.Fatalf("the first poll came after %v of %d elements moved", m, n)
			}
		}
		state, aux = vm.mem.ReadUint64(mem.HdrCoreArgs), vm.mem.ReadUint64(mem.HdrCoreArgs+8)
	}
	vm.mem.WriteUint32(mem.HdrInterrupt, 0)
	if ok, err := vm.EvalScript(`f.every((v, i) => v === i + 1)`); err != nil || ok != value.True {
		t.Errorf("not sorted (%v, %v)", ok, err)
	}
}

// sortKiller is n values on which the typed array sort's quicksort, as taSort runs it, puts each
// pivot near the top of its range, so the part left of it is the large one: McIlroy's adversary, the
// values given out from the top as the comparisons need them, run until the bound on the sort's work
// sends it to its heap sort.
func sortKiller(n int) []int {
	const gas = -1
	val := make([]int, n)
	for i := range val {
		val[i] = gas
	}
	next, candidate := n-1, 0
	freeze := func(x int) {
		val[x] = next
		next--
	}
	cmp := func(x, y int) int {
		if val[x] == gas && val[y] == gas {
			if x == candidate {
				freeze(x)
			} else {
				freeze(y)
			}
		}
		if val[x] == gas {
			candidate = x
		} else if val[y] == gas {
			candidate = y
		}
		return val[x] - val[y]
	}
	a := make([]int, n)
	for i := range a {
		a[i] = i
	}
	less := func(i, j int) bool { return cmp(a[i], a[j]) < 0 }
	swap := func(i, j int) { a[i], a[j] = a[j], a[i] }
	type span struct{ lo, hi int }
	stack := []span{{0, n}}
	limit, work := 4*n*bits.Len(uint(n)), 0
	for len(stack) > 0 && work <= limit {
		r := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		m := r.hi - r.lo
		work += m
		if m <= 16 {
			for i := r.lo + 1; i < r.hi; i++ {
				v, j := a[i], i
				for j > r.lo && cmp(a[j-1], v) > 0 {
					a[j] = a[j-1]
					j--
				}
				a[j] = v
			}
			continue
		}
		mid, last := r.lo+m/2, r.hi-1
		if less(mid, r.lo) {
			swap(mid, r.lo)
		}
		if less(last, mid) {
			swap(last, mid)
			if less(mid, r.lo) {
				swap(mid, r.lo)
			}
		}
		pivotAt := last - 1
		swap(mid, pivotAt)
		p, i, j := a[pivotAt], r.lo, pivotAt
		for {
			for i++; cmp(a[i], p) < 0; i++ {
			}
			for j--; cmp(a[j], p) > 0; j-- {
			}
			if i >= j {
				break
			}
			swap(i, j)
		}
		swap(i, pivotAt)
		small, large := span{r.lo, i}, span{i + 1, r.hi}
		if i-r.lo > r.hi-i {
			small, large = large, small
		}
		stack = append(stack, large, small)
	}
	for x := range val {
		if val[x] == gas {
			freeze(x)
		}
	}
	return val
}

// TestCoreTypedArraySortAdversary: an input whose pivots all fall near the top of their ranges
// (sortKiller) sends the sort to its heap sort, and the sort's stack of ranges, the smaller one on
// top, stays in the kernel scratch: the arena past it is as it was.
func TestCoreTypedArraySortAdversary(t *testing.T) {
	vm := New(mem.New(1<<24, 1<<18))
	if err := vm.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	vals := sortKiller(100000)
	strs := make([]string, len(vals))
	for i, v := range vals {
		strs[i] = fmt.Sprint(v)
	}
	k, err := vm.EvalScript("var k = new Int32Array(JSON.parse('[" + strings.Join(strs, ",") + "]')); k")
	if err != nil {
		t.Fatal(err)
	}
	end := mem.HdrKernelScratch + 8*mem.KernelScratchWords
	before := slices.Clone(vm.mem.Bytes()[end : end+4096])
	region := []value.Value{k, value.Undefined}
	kinds := map[uint64]bool{}
	var state, aux uint64
	vm.mem.WriteUint32(mem.HdrInterrupt, 1)
	for runs := 0; ; runs++ {
		if runs > 1000 {
			t.Fatal("the sort does not end")
		}
		vm.mem.WriteUint64(mem.HdrCoreResume, state)
		vm.mem.WriteUint64(mem.HdrCoreResumeAux, aux)
		vm.mem.WriteUint64(mem.HdrCoreOut, uint64(coreout.InGo))
		declined := jitcore.Call(jitcore.GenTypedArraySort, vm.mem.Bytes(), region, 0)
		vm.mem.WriteUint64(mem.HdrCoreOut, 0)
		vm.mem.CloseRoom()
		if !declined {
			break
		}
		state, aux = vm.mem.ReadUint64(mem.HdrCoreArgs), vm.mem.ReadUint64(mem.HdrCoreArgs+8)
		kinds[state] = true
	}
	vm.mem.WriteUint32(mem.HdrInterrupt, 0)
	if len(kinds) != 2 {
		t.Errorf("the sort resumed at %d kinds of state, want its quicksort's and its heap sort's", len(kinds))
	}
	if !bytes.Equal(vm.mem.Bytes()[end:end+4096], before) {
		t.Error("the sort wrote past the kernel scratch")
	}
	if ok, err := vm.EvalScript(`k.every((v, i) => v === i)`); err != nil || ok != value.True {
		t.Errorf("not sorted (%v, %v)", ok, err)
	}
}

// TestCoreTypedArrayToSortedLong: a toSorted of more elements than its kernel sorts without polling,
// whose copy a run made again after a poll would not find, is the Go builtin's, which sorts its copy
// through sort's kernel.
func TestCoreTypedArrayToSortedLong(t *testing.T) {
	vm := New(mem.New(1<<24, 1<<18))
	if err := vm.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	for _, n := range []int{4096, 4097} {
		a, err := vm.EvalScript(fmt.Sprintf(`var a = new Uint8Array(%d); for (var i = 0; i < a.length; i++) a[i] = i * 7 & 255; a`, n))
		if err != nil {
			t.Fatal(err)
		}
		vm.mem.WriteUint64(mem.HdrCoreResume, 0)
		vm.mem.WriteUint64(mem.HdrCoreOut, uint64(coreout.InGo))
		declined := jitcore.Call(jitcore.GenTypedArrayToSorted, vm.mem.Bytes(), []value.Value{a, value.Undefined}, 0)
		w := vm.mem.ReadUint64(mem.HdrCoreOut)
		vm.mem.WriteUint64(mem.HdrCoreOut, 0)
		vm.mem.CloseRoom()
		whole := declined && coreout.Out(uint32(w)) == coreout.OutCall && coreout.Call(w>>32) == coreout.CallWhole &&
			vm.mem.ReadUint64(mem.HdrCoreCallY+8) == coreout.WholeTypedArrayToSorted
		if whole != (n > 4096) {
			t.Errorf("%d elements: left to Go %v (declined %v, outcome %#x)", n, whole, declined, w)
		}
	}
}
