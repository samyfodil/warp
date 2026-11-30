//go:build amd64 || arm64

package runtime

import (
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

// TestJSCoreStringMethods runs the String core builtins of docs/80 on cases whose answers the
// specification gives, each check by name: the HTML methods, String.raw and the order of its
// conversions, the locale methods, normalize in every form (Hangul, reordering, a long run, the
// compatibility forms) and replaceAll with a function and with $$.
func TestJSCoreStringMethods(t *testing.T) {
	vm := New(mem.New(64<<20, 1<<18))
	if err := vm.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	v, err := vm.EvalScript(`(function () {
		var failed = [], log = [];
		function check(name, got, want) { if (got !== want) failed.push(name + ': ' + JSON.stringify(got) + ' != ' + JSON.stringify(want)); }
		function throws(name, f, want) { try { f(); failed.push(name + ': no error') } catch (e) { var got = e.name + ': ' + e.message; if (got.indexOf(want) !== 0) failed.push(name + ': ' + got) } }
		check('bold', 'x'.bold(), '<b>x</b>');
		check('anchor', 'x'.anchor('a"b'), '<a name="a&quot;b">x</a>');
		check('anchor quotes', 'x'.anchor('""'), '<a name="&quot;&quot;">x</a>');
		check('link missing', 'x'.link(), '<a href="undefined">x</a>');
		check('fontsize', 'é'.fontsize(7), '<font size="7">é</font>');
		check('fontcolor lone', String.fromCharCode(0xd800).fontcolor(String.fromCharCode(0xdc00)).length, 24);
		check('sup', 'a😀'.sup(), '<sup>a😀</sup>');
		check('html this', String.prototype.big.call(12), '<big>12</big>');
		throws('html null', function () { String.prototype.sub.call(null) }, 'TypeError: String.prototype.sub called on null or undefined');
		check('raw', String.raw` + "`a${1}b${2}c`" + `, 'a1b2c');
		check('raw fewer', String.raw({raw: ['a', 'b', 'c']}, 1), 'a1bc');
		check('raw more', String.raw({raw: ['a', 'b']}, 1, 2, 3), 'a1b');
		check('raw array-like', String.raw({raw: {length: 2, 0: 'p', 1: 'q'}}, 'm'), 'pmq');
		check('raw empty', String.raw({raw: []}, 1), '');
		String.raw({raw: [{toString() { log.push('r0'); return 'a' }}, {toString() { log.push('r1'); return 'b' }}]}, {toString() { log.push('s0'); return '1' }});
		check('raw order', log.join(), 'r0,s0,r1');
		var arr = ['a', 'b'];
		check('raw mutation', String.raw({raw: arr}, {toString() { arr[1] = 'Z'; return 'S' }}), 'aSZ');
		var arr2 = ['a', 'b', 'c'];
		check('raw primitives', String.raw({raw: arr2}, 1, true, 3), 'a1btruec');
		check('raw hole', String.raw({raw: [, 'b']}, 1), 'undefined1b');
		check('raw getter', String.raw({raw: Object.defineProperty(['a', 'b'], 0, {get() { return 'G' }})}, 1), 'G1b');
		throws('raw undefined', function () { String.raw() }, 'TypeError');
		check('lower tr', 'I'.toLocaleLowerCase('tr'), 'ı');
		check('upper tr', 'i'.toLocaleUpperCase('tr'), 'İ');
		check('upper plain', 'aé'.toLocaleUpperCase(), 'AÉ');
		check('upper undefined', 'aé'.toLocaleUpperCase(undefined), 'AÉ');
		check('lower list', 'İ'.toLocaleLowerCase(['tr', 'en']), 'i');
		throws('locale tag', function () { 'a'.toLocaleUpperCase('x') }, 'RangeError');
		check('compare lt', 'a'.localeCompare('b'), -1);
		check('compare eq', 'a'.localeCompare('a'), 0);
		check('compare gt', 'b'.localeCompare('a'), 1);
		check('compare sv', 'ä'.localeCompare('z', 'sv'), 1);
		check('compare de', 'ä'.localeCompare('z', 'de'), -1);
		check('compare base', 'a'.localeCompare('A', undefined, {sensitivity: 'base'}), 0);
		check('compare missing', 'undefined'.localeCompare(), 0);
		check('nfc', 'é'.normalize(), 'é');
		check('nfd', 'ṩ'.normalize('NFD'), 'ṩ');
		check('nfc chain', 'ṩ'.normalize('NFC'), 'ṩ');
		check('nfkc', 'ẛ̣'.normalize('NFKC'), 'ṩ');
		check('nfkd', 'ﬁ①'.normalize('NFKD'), 'fi1');
		check('hangul nfd', '각'.normalize('NFD'), '각');
		check('hangul lv', '가'.normalize('NFD'), '가');
		check('hangul nfc', '각'.normalize(), '각');
		check('hangul lv nfc', '가'.normalize('NFC'), '가');
		check('hangul t', '각'.normalize('NFC'), '각');
		check('order', 'ạ́'.normalize('NFD'), 'ạ́');
		check('order nfc', 'ạ́'.normalize('NFC'), 'ạ́');
		check('order stable', 'a\u0323\u0301\u0323\u0302'.normalize('NFD'), 'a\u0323\u0323\u0301\u0302');
		check('long run', ('a' + '̣́'.repeat(20)).normalize('NFD'), 'a' + '̣'.repeat(20) + '́'.repeat(20));
		var hangul = '', jamo = '', bad = 0;
		for (var i = 0; i < 11172; i++) {
			var t = i % 28, d = String.fromCharCode(0x1100 + (i / 588 | 0), 0x1161 + (i % 588 / 28 | 0)) + (t ? String.fromCharCode(0x11a7 + t) : '');
			hangul += String.fromCharCode(0xac00 + i);
			jamo += d;
			if (String.fromCharCode(0xac00 + i).normalize('NFD') !== d || d.normalize('NFC') !== String.fromCharCode(0xac00 + i)) bad++;
		}
		check('hangul every syllable', bad, 0);
		check('hangul text nfd', hangul.normalize('NFD') === jamo, true);
		check('hangul text nfc', jamo.normalize('NFC') === hangul, true);
		check('surrogate', String.fromCharCode(0xd800, 0x301).normalize() === String.fromCharCode(0xd800, 0x301), true);
		check('astral', '\u{1d15e}'.normalize('NFD'), '\u{1d157}\u{1d165}');
		check('ascii', 'abc'.normalize('NFKD'), 'abc');
		check('fullwidth', 'Ａ'.normalize('NFKC'), 'A');
		throws('form', function () { 'a'.normalize('NFX') }, 'RangeError: Invalid normalization form');
		throws('form ascii', function () { 'a'.normalize('nfc') }, 'RangeError: Invalid normalization form');
		check('replaceAll fn', 'abab'.replaceAll('b', function () { return 'x' }), 'axax');
		check('replaceAll fn args', 'ab'.replaceAll('b', function (m, p, s) { return m + p + s }), 'ab1ab');
		check('replaceAll empty fn', 'ab'.replaceAll('', function (m, p) { return p }), '0a1b2');
		check('replace dollars', 'abc'.replace('b', '[$$]'), 'a[$]c');
		check('replaceAll dollars', 'abcb'.replaceAll('b', '$$$&'), 'a$bc$b');
		return failed.join('\n');
	})()`)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(vm.toString(v)); got != "" {
		t.Error("\n" + got)
	}
}

// TestJSCoreRawBatch checks that String.raw takes an Array of strings in one call when its
// substitutions are primitives (a template's frozen one too), and one call for each string otherwise.
func TestJSCoreRawBatch(t *testing.T) {
	vm := New(mem.New(64<<20, 1<<18))
	if err := vm.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	if _, err := vm.EvalScript(`var frozen = Object.freeze({raw: Object.freeze(['x', 'é', 'y'])})`); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		src, want string
		calls     uint64
	}{
		{`String.raw({raw: ['a', 'b', 'c']}, 1, 2)`, "a1b2c", 2},
		{"String.raw`a${1}b${2}c`", "a1b2c", 2},
		{`String.raw(frozen, 0, 'q')`, "x0éqy", 2},
		{`String.raw({raw: ['a', 'b', 'c']}, {toString() { return 'x' }})`, "axbc", 5},
		{`String.raw({raw: {length: 2, 0: 'p', 1: 'q'}}, 'm')`, "pmq", 5},
	} {
		before := vm.coreCalls
		v, err := vm.EvalScript(c.src)
		if err != nil {
			t.Fatalf("%s: %v", c.src, err)
		}
		if got := vm.toString(v); got != c.want {
			t.Errorf("%s: %q, want %q", c.src, got, c.want)
		}
		if got := vm.coreCalls - before; got != c.calls {
			t.Errorf("%s: %d callbacks, want %d", c.src, got, c.calls)
		}
	}
}
