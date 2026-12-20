//go:build amd64 || arm64

package runtime

import (
	"math"
	"strconv"
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// TestCoreIteratorGettersAndRawJSON: get Iterator.prototype.constructor and @@toStringTag, and
// JSON.isRawJSON, answer in machine code; an ordinary property under the [[IsRawJSON]] key's name is
// no [[IsRawJSON]].
func TestCoreIteratorGettersAndRawJSON(t *testing.T) {
	runCoreCases(t, []coreCase{
		{`var d = Object.getOwnPropertyDescriptor(Iterator.prototype, 'constructor'), g = Object.getOwnPropertyDescriptor(Iterator.prototype, Symbol.toStringTag);
			[d.get.call(1) === Iterator, d.get() === Iterator, g.get.call({}), Object.prototype.toString.call(Iterator.prototype), [].values().constructor === Iterator,
				Iterator.prototype[Symbol.toStringTag], typeof d.get].join()`, "true,true,Iterator,[object Iterator],true,Iterator,function", 0, false},
		{`[JSON.isRawJSON(JSON.rawJSON('1')), JSON.isRawJSON(JSON.rawJSON('"x"')), JSON.isRawJSON({}), JSON.isRawJSON(1), JSON.isRawJSON(), JSON.isRawJSON(null),
			JSON.isRawJSON(Object.create(JSON.rawJSON('2'))), JSON.isRawJSON({'\x00IsRawJSON': 1}), JSON.isRawJSON([]), JSON.isRawJSON(function () {}),
			JSON.isRawJSON(new Proxy(JSON.rawJSON('3'), {})), JSON.isRawJSON(Object.freeze({rawJSON: '1'}))].join()`,
			"true,true,false,false,false,false,false,false,false,false,false,false", 0, false},
	})
}

// TestCoreNoArgument: a builtin called with an argument missing treats it as undefined in native code too,
// where the argument slot past the count still holds the last call's argument.
func TestCoreNoArgument(t *testing.T) {
	for _, c := range []struct{ src, want string }{
		{`var r = JSON.rawJSON('1'); [JSON.isRawJSON(r), JSON.isRawJSON()].join()`, "true,false"},
		{`var r = JSON.rawJSON('1'), f = JSON.isRawJSON; [f(r), f()].join()`, "true,false"},
		{`var r = JSON.rawJSON('1'); [JSON.isRawJSON.call(JSON, r), JSON.isRawJSON.call(JSON)].join()`, "true,false"},
		{`var e = RegExp.escape.call(RegExp, 'a.b'); try { RegExp.escape.call(RegExp) } catch (x) { e += x.constructor.name } e`, `\x61\.bTypeError`},
		{`var t = {}, r = Object.assign.call(Object, t, {a: 1}) === t; try { Object.assign.call(Object); r = 'no' } catch (x) { r += x.constructor.name } r`, "trueTypeError"},
		{`var o = {}, d = {value: 1, enumerable: true}; function f() { Object.defineProperty(o, 'a', d); Object.defineProperty(o, 'b') } try { f(); o = 'no' } catch (x) { o = Object.keys(o).join() + x.constructor.name } o`, "aTypeError"},
		{`var o = {}, d = {value: 1, enumerable: true}; function f() { Reflect.defineProperty(o, 'a', d); Reflect.defineProperty(o, 'b') } try { f(); o = 'no' } catch (x) { o = Object.keys(o).join() + x.constructor.name } o`, "aTypeError"},
		{`var o = {}, g = function () { return 1 }; function f() { o.__defineGetter__('a', g); o.__defineGetter__('b') } try { f(); o = 'no' } catch (x) { o = Object.keys(o).join() + x.constructor.name } o`, "aTypeError"},
		{`var o = {}, g = function () {}; function f() { o.__defineSetter__('a', g); o.__defineSetter__('b') } try { f(); o = 'no' } catch (x) { o = Object.keys(o).join() + x.constructor.name } o`, "aTypeError"},
	} {
		src := c.src
		for _, opts := range [][]Option{nil, {WithNative()}} {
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
			if s := v.ToString(got); s != c.want {
				t.Errorf("%s (native %v): got %q", src, opts != nil, s)
			}
		}
	}
}

// TestCoreMathRandom: Math.random in machine code and its Go body both take V8's xorshift128+ step
// over the header's state, and InstallBuiltins seeds each VM's own.
func TestCoreMathRandom(t *testing.T) {
	ref := func(s0, s1 uint64, n int) []float64 {
		var out []float64
		for range n {
			a, b := s0, s1
			s0 = b
			a ^= a << 23
			a ^= a >> 17
			a ^= b
			a ^= b >> 26
			s1 = a
			out = append(out, math.Float64frombits(s0>>12|0x3FF0000000000000)-1)
		}
		return out
	}
	newVM := func(src string) *VM {
		v := New(mem.New(1<<24, 1<<18))
		if err := v.LoadProgram(compileProgram(t, src)); err != nil {
			t.Fatal(err)
		}
		if err := v.InstallBuiltins(); err != nil {
			t.Fatal(err)
		}
		return v
	}
	want := ref(0x9E3779B97F4A7C15, 0xD1B54A32D192ED03, 2000)
	v := newVM(`var r = []; for (var i = 0; i < 2000; i++) r.push(Math.random()); r.join()`)
	v.mem.WriteUint64(mem.HdrMathRandom, 0x9E3779B97F4A7C15)
	v.mem.WriteUint64(mem.HdrMathRandom+8, 0xD1B54A32D192ED03)
	got, err := v.Run()
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(v.ToString(got), ",")
	for i, w := range want {
		f, err := strconv.ParseFloat(parts[i], 64)
		if err != nil || f != w || f < 0 || f >= 1 {
			t.Fatalf("machine code draw %d: got %s, want %v", i, parts[i], w)
		}
	}
	g := newVM(`0`)
	g.mem.WriteUint64(mem.HdrMathRandom, 0x9E3779B97F4A7C15)
	g.mem.WriteUint64(mem.HdrMathRandom+8, 0xD1B54A32D192ED03)
	for i, w := range want {
		r, err := hostMathRandom(g, value.Undefined, nil)
		if err != nil || r.Number() != w {
			t.Fatalf("Go draw %d: got %v, want %v", i, r.Number(), w)
		}
	}
	a, b := newVM(`0`), newVM(`0`)
	if a.mem.ReadUint64(mem.HdrMathRandom) == b.mem.ReadUint64(mem.HdrMathRandom) || a.mem.ReadUint64(mem.HdrMathRandom+8) == 0 {
		t.Fatal("two VMs share a Math.random seed")
	}
}

// TestCoreManyArgs: a core builtin called through apply or spread with as many arguments as the
// ops register's 16 bits count, or more, sees them all (mem.HdrCoreArgc, docs/80 §2.2).
func TestCoreManyArgs(t *testing.T) {
	var cases []coreCase
	for _, n := range []int{1<<16 - 2, 1<<16 - 1, 1 << 16, 100_000} {
		count := strconv.Itoa(n)
		cases = append(cases,
			coreCase{`var a = new Uint8Array(` + count + `).fill(65); a[a.length - 1] = 66; var s = String.fromCharCode.apply(null, a);
				[s.length, s.charCodeAt(s.length - 1)].join()`, count + ",66", 0, false},
			coreCase{`String.fromCodePoint(...Array(` + count + `).fill(0x1F600)).length`, strconv.Itoa(2 * n), 0, false},
			coreCase{`'x'.concat(...Array(` + count + `).fill('a')).length`, strconv.Itoa(n + 1), 0, false},
		)
	}
	runCoreCases(t, cases)
}
