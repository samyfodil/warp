package js

import "testing"

// BenchmarkBuiltinPoll times the builtins whose Go loops poll the interrupt word, on a short subject
// (the per-call cost the gap-map shapes see) and a long one (the loop). Compare two binaries built at
// two commits, not one run against another.
func BenchmarkBuiltinPoll(b *testing.B) {
	cases := []struct{ name, fn, arg string }{
		{"replace_g/short", `function f(s) { return s.replace(/a/g, "cc") }`, `"banana ".repeat(28)`},
		{"replace_g/long", `function f(s) { return s.replace(/a/g, "cc") }`, `"banana ".repeat(1 << 16)`},
		{"replaceAll/short", `function f(s) { return s.replaceAll("a", "cc") }`, `"banana ".repeat(28)`},
		{"replaceAll/long", `function f(s) { return s.replaceAll("a", "cc") }`, `"banana ".repeat(1 << 16)`},
		{"replaceAll_template/long", `function f(s) { return s.replaceAll("a", "$&$&") }`, `"banana ".repeat(1 << 16)`},
		{"split/short", `function f(s) { return s.split(",") }`, `"alpha,beta,gamma,delta,".repeat(9)`},
		{"split/long", `function f(s) { return s.split(",") }`, `"alpha,beta,gamma,delta,".repeat(1 << 15)`},
		{"split_regexp/short", `function f(s) { return s.split(/,/) }`, `"alpha,beta,gamma,delta,".repeat(9)`},
		{"split_regexp/long", `function f(s) { return s.split(/,/) }`, `"alpha,beta,gamma,delta,".repeat(1 << 15)`},
		{"match_g/long", `function f(s) { return s.match(/a/g) }`, `"banana ".repeat(1 << 16)`},
		{"normalize_NFC_ascii/long", `function f(s) { return s.normalize("NFC") }`, `"banana ".repeat(1 << 17)`},
		{"normalize_NFC_normal/long", `function f(s) { return s.normalize("NFC") }`, `"café über ".repeat(1 << 16)`},
		{"normalize_NFD/short", `function f(s) { return s.normalize("NFD") }`, `"café über"`},
		{"normalize_NFD/long", `function f(s) { return s.normalize("NFD") }`, `"café über ".repeat(1 << 16)`},
		{"normalize_NFC_decomposed/long", `function f(s) { return s.normalize("NFC") }`, `"café über ".repeat(1 << 16)`},
		{"sort_Float64Array/short", `function f(t) { return t.sort() }`, `new Float64Array([3, 1, 2, 5, 4, 9, 8, 7])`},
		{"sort_Float64Array/long", `function f(t) { return t.sort() }`,
			`(function () { var t = new Float64Array(1 << 18); for (var i = 0; i < t.length; i++) t[i] = (i * 7919) % 1000003; return t })()`},
		{"fill_Uint8Array/long", `function f(t) { return t.fill(7) }`, `new Uint8Array(1 << 20)`},
		{"set_Uint8Array/long", `function f(p) { return p[0].set(p[1]) }`, `[new Uint8Array(1 << 20), new Uint8Array(1 << 20)]`},
		{"slice_Uint8Array/long", `function f(t) { return t.slice() }`, `new Uint8Array(1 << 20)`},
		{"indexOf_ascii/short", `function f(s) { return s.indexOf("lazy") }`, `"the quick brown fox jumps over the lazy dog"`},
		{"indexOf_wide/short", `function f(s) { return s.indexOf("lazy") }`, `"the quick brown fox jumps over the lazy d\u00f6g"`},
		{"indexOf_wide/long", `function f(s) { return s.indexOf("zzz") }`, `"\u00e9" + "abcdefgh".repeat(1 << 17)`},
		{"lastIndexOf_ascii/short", `function f(s) { return s.lastIndexOf("quick") }`, `"the quick brown fox jumps over the lazy dog"`},
		{"lastIndexOf_wide/short", `function f(s) { return s.lastIndexOf("quick") }`, `"the quick brown fox jumps over the lazy d\u00f6g"`},
		{"lastIndexOf_ascii/long", `function f(s) { return s.lastIndexOf("zzz") }`, `"abcdefgh".repeat(1 << 17)`},
		{"Object.keys/short", `function f(a) { return Object.keys(a) }`, `[1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16]`},
		{"Object.keys/long", `function f(a) { return Object.keys(a) }`, `new Array(1 << 16).fill(1)`},
		{"padStart/short", `function f(s) { return s.padStart(8, "0") }`, `"42"`},
		{"padStart/long", `function f(s) { return s.padStart(1 << 20, "ab") }`, `"42"`},
		{"repeat/long", `function f(s) { return s.repeat(1 << 18) }`, `"abcd"`},
	}
	for _, tc := range cases {
		b.Run(tc.name, func(b *testing.B) {
			r, err := New()
			if err != nil {
				b.Fatal(err)
			}
			defer r.Close()
			if _, err := r.RunString(tc.fn); err != nil {
				b.Fatal(err)
			}
			f, err := r.RunString(`f`)
			if err != nil {
				b.Fatal(err)
			}
			arg, err := r.RunString(tc.arg)
			if err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			for b.Loop() {
				if _, err := r.Call(f, Value{}, arg); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
