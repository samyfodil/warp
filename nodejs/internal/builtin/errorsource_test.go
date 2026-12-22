package builtin

import (
	"testing"

	"github.com/samyfodil/warp/js"
)

// TestThrowSiteSource: the source line of a throw's message is node's GetErrorSource: a script with
// no name (JSON text, eval code) is "<anonymous_script>"; the caret is padded by the place's count in
// UTF-16 units, a tab where the line's byte at that index is one; a place past the line's end (the
// end of a JSON text) gets no caret line. The wants are node's reports.
func TestThrowSiteSource(t *testing.T) {
	cases := []struct {
		site js.ThrowSite
		want string
	}{
		{js.ThrowSite{Script: "/a/b.js", Line: 3, Text: "throw e;", Start: 0}, "/a/b.js:3\nthrow e;\n^\n"},
		{js.ThrowSite{Line: 1, Text: "", Start: 0}, "<anonymous_script>:1\n\n"},
		{js.ThrowSite{Line: 2, Text: " {", Start: 2}, "<anonymous_script>:2\n {\n"},
		{js.ThrowSite{Line: 1, Text: "\"é😀\" x", Start: 6}, "<anonymous_script>:1\n\"é😀\" x\n      ^\n"},
		{js.ThrowSite{Line: 1, Text: "\t{x", Start: 2}, "<anonymous_script>:1\n\t{x\n\t ^\n"},
	}
	for _, tc := range cases {
		if got := throwSiteSource(tc.site); got != tc.want {
			t.Errorf("%+v:\n got: %q\nwant: %q", tc.site, got, tc.want)
		}
	}
}
