//go:build amd64 || arm64

package runtime

import (
	"fmt"
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// TestCoreStringIterator: String.prototype[@@iterator] of a string makes its String Iterator in
// machine code, and next() steps it a code point at a time there, a lone surrogate on its own; any
// other this, a rope not yet flat and a receiver that is no String Iterator are Go's.
func TestCoreStringIterator(t *testing.T) {
	si, sn := uint64(coreout.WholeStringIterator), uint64(coreout.WholeStringIteratorNext)
	steps := `function steps(s) { var r = []; for (var it = s[Symbol.iterator](), x = it.next(); !x.done; x = it.next())
		r.push(x.value.length + ':' + x.value.codePointAt(0).toString(16)); return r.join() + '|' + it.next().done }`
	runCoreCases(t, []coreCase{
		{`var it = 'ab'[Symbol.iterator](), p = Object.getPrototypeOf(it);
			[p === Object.getPrototypeOf(''[Symbol.iterator]()), p[Symbol.toStringTag], Reflect.ownKeys(it).length,
				JSON.stringify(it.next()), JSON.stringify(it.next()), JSON.stringify(it.next()), JSON.stringify(it.next())].join('|')`,
			`true|String Iterator|0|{"value":"a","done":false}|{"value":"b","done":false}|{"done":true}|{"done":true}`, si, false},
		{steps + `steps('a\u00e9\u20ac\ud83d\ude00\ud800x\udc00\udbff')`, "1:61,1:e9,1:20ac,2:1f600,1:d800,1:78,1:dc00,1:dbff|true", sn, false},
		{steps + `steps('') + ';' + steps('\u0080\u07ff\u0800\uffff\ud800\udc00\udbff\udfff')`, "|true;1:80,1:7ff,1:800,1:ffff,2:10000,2:10ffff|true", sn, false},
		{steps + `steps('\ud800\u20ac\ud800\udbff\u20ac\udc00\udc00\udc00')`, "1:d800,1:20ac,1:d800,1:dbff,1:20ac,1:dc00,1:dc00,1:dc00|true", sn, false},
		{`var sum = 0; for (var i = 0; i < 60000; i++) { var it = ('a' + 'b\ud83d\ude00')[Symbol.iterator](); it.next();
			sum += it.next().value.charCodeAt(0) + it.next().value.length } sum`, "6000000", sn, false},
		{steps + `var s = 'x'; for (var i = 0; i < 12; i++) s = s + s + i; steps(s).length`, "40974", sn, true},
		{steps + `var a = 'a'.repeat(1000), b = 'b'.repeat(1000); steps(a + b).length + ',' + steps(b + a).slice(-9)`, "10004,1:61|true", sn, true},
		{`var f = String.prototype[Symbol.iterator], r = [[...f.call(12)].join(), [...f.call(new String('ab'))].join(), [...f.call(true)].length];
			for (var v of [null, undefined]) try { f.call(v) } catch (e) { r.push(e.constructor.name) } r.join()`, "1,2,a,b,4,TypeError,TypeError", si, true},
		{`var n = ''[Symbol.iterator]().next, r = [];
			for (var o of [[].values(), {}, Object.create(Object.getPrototypeOf(''[Symbol.iterator]())), 'str'])
				try { n.call(o) } catch (e) { r.push(e.constructor.name) } r.join()`, "TypeError,TypeError,TypeError,TypeError", sn, true},
	})
}

// TestCoreStringIteratorBytes: next() over a string Go made of bytes that spell a surrogate pair as
// two lone surrogates (AllocString joins them) yields the pair as one code point in machine code, and
// over a byte that starts no character, or a truncated or overlong character, yields U+FFFD by Go.
func TestCoreStringIteratorBytes(t *testing.T) {
	for i, c := range []struct {
		raw, want string
		left      bool
	}{
		{"x\xed\xa0\xbd\xed\xb8\x80y", "1:78,2:1f600,1:79", false},
		{"x\xed\xa0\xbd\xed\xb8", "1:78,1:d83d,1:fffd,1:fffd", true},
		{"\xed\xa0\xbdz\xed\xb8\x80", "1:d83d,1:7a,1:de00", false},
		{"a\xffb\xc3", "1:61,1:fffd,1:62,1:fffd", true},
		{"\xc3a\xe2\x82a\xf0\x9f\x98a", "1:fffd,1:61,1:fffd,1:fffd,1:61,1:fffd,1:fffd,1:fffd,1:61", true},
		{"\xc0\x80a\xe0\x80\x80\xf0\x80\x80\x80\xf4\x90\x80\x80\xf5\x80\x80\x80", "1:fffd,1:fffd,1:61" + strings.Repeat(",1:fffd", 15), true},
		{"\xdf\xbf\xe0\xa0\x80\xf0\x90\x80\x80\xf4\x8f\xbf\xbf", "1:7ff,1:800,2:10000,2:10ffff", false},
	} {
		v := New(mem.New(1<<24, 1<<18), WithHandoffCensus())
		if err := v.LoadProgram(compileProgram(t, `var r = []; for (var it = $raw()[Symbol.iterator](), x = it.next(); !x.done; x = it.next())
			r.push(x.value.length + ':' + x.value.codePointAt(0).toString(16)); r.join()`)); err != nil {
			t.Fatal(err)
		}
		if err := v.InstallBuiltins(); err != nil {
			t.Fatal(err)
		}
		defineHost(t, v, "$raw", func([]value.Value) value.Value {
			s, err := v.AllocString(c.raw)
			if err != nil {
				t.Fatal(err)
			}
			return s
		})
		got, err := v.Run()
		if err != nil {
			t.Fatalf("case %d: %v", i, err)
		}
		if s := v.ToString(got); s != c.want {
			t.Errorf("case %d: got %q, want %q", i, s, c.want)
		}
		if n := v.HandoffCensus()[fmt.Sprintf("Whole %d", coreout.WholeStringIteratorNext)]; (n > 0) != c.left {
			t.Errorf("case %d: %d calls left to Go, want any: %v", i, n, c.left)
		}
	}
}
