package runtime

import (
	"strconv"
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

// StringContent flattens a rope and reads it through the short-string table with a collection at
// every safe point; each read gives its own content, short or long.
func TestStringContentRopesUnderGCStress(t *testing.T) {
	m := mem.New(1<<22, 1<<16)
	v := loadVM(t, m, `var out = []; for (var i = 0; i < 600; i++) { out.push("s" + i + "-" + (i % 7), "long:" + "x".repeat(i % 40) + i) } out`)
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	m.SetGCStress(true)
	arr, err := v.Run()
	if err != nil {
		t.Fatal(err)
	}
	elems := v.arrayElements(arr.Ref())
	for round := range 2 {
		for i := uint32(0); i < 600; i++ {
			want := []string{
				"s" + strconv.Itoa(int(i)) + "-" + strconv.Itoa(int(i%7)),
				"long:" + strings.Repeat("x", int(i%40)) + strconv.Itoa(int(i)),
			}
			for k := range uint32(2) {
				got, ok := v.StringContent(v.elemAt(elems, 2*i+k))
				if !ok || got != want[k] {
					t.Fatalf("round %d: StringContent(out[%d]) = %q, %v; want %q", round, 2*i+k, got, ok, want[k])
				}
			}
		}
	}
}
