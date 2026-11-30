package runtime

import (
	"testing"
)

// TestModuleNamespaceOwnKeysCodeUnitOrder pins ModuleNamespaceCreate step 7: the export names are
// sorted with SortStringListByCodeUnit (6.1.4.2), i.e. by UTF-16 code UNITS.
//
// Go compares BYTES (code-POINT order), which differs from UTF-16 code-unit order exactly for the
// supplementary planes: U+1F600 is UTF-8 F0 9F 98 80 (above U+E000's EE 80 80) but UTF-16 D83D DE00
// (below it). The comparator is wtf8.Compare, which streams the UTF-16 units of WTF-8 strings.
func TestModuleNamespaceOwnKeysCodeUnitOrder(t *testing.T) {
	entry := `globalThis.__out = "";
import("./m1.js").then(function (ns) {
  globalThis.__out += Object.keys(ns).map(function (s) { return s.charCodeAt(0).toString(16); }).join(",");
}, function (e) { globalThis.__out += "ERR:" + e.constructor.name; });`
	for _, tc := range []struct {
		name  string
		files map[string]string
		want  string
	}{
		{
			// 'a' 61, 'default' 64, 'z' 7a, U+1F600 d83d, U+E000 e000, U+FFFF ffff.
			name: "supplementary_sorts_before_private_use",
			files: map[string]string{
				"./m1.js": `const a = 1; export { a as "\uE000", a as "\u{1F600}", a as "z", a as "default", a as "\uFFFF", a as "a" };`,
			},
			want: "61,64,7a,d83d,e000,ffff",
		},
		{
			// The same divergence through two `export * from` sources, whose names are merged at link
			// time rather than listed in one export clause.
			name: "supplementary_through_star_reexports",
			files: map[string]string{
				"./m1.js": `export * from "./m2.js"; export * from "./m3.js";`,
				"./m2.js": `const a = 1; export { a as "\uE000" };`,
				"./m3.js": `const a = 1; export { a as "\u{1F600}" };`,
			},
			want: "d83d,e000",
		},
		// NEGATIVE: a BMP-only export list is ordered identically by bytes and by code units.
		{
			name: "neg_bmp_only_unchanged",
			files: map[string]string{
				"./m1.js": `const a = 1; export { a as "b", a as "A", a as "default", a as "_", a as "\u00E9", a as "\u4E00" };`,
			},
			want: "41,5f,62,64,e9,4e00",
		},
	} {
		for _, tier := range moduleTiers {
			t.Run(tc.name+"/"+tier.name, func(t *testing.T) {
				if got := runModuleGraphOut(t, entry, tc.files, tier.opts...); got != tc.want {
					t.Fatalf("keys = %q, want %q", got, tc.want)
				}
			})
		}
	}
}
