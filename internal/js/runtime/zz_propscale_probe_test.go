package runtime

import (
	"fmt"
	"testing"
	"time"

	"github.com/samyfodil/warp/internal/mem"
)

// Is adding N properties to ONE object linear in N? Doubling N should roughly double the time.
func TestZZPropScaling(t *testing.T) {
	for _, n := range []int{20000, 40000, 80000, 160000} {
		v := New(mem.New(256<<20, 1<<20))
		if err := v.InstallBuiltins(); err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		_, err := v.EvalScript(fmt.Sprintf(`var o={}; for(var i=0;i<%d;i++){ o["k"+i]=i; } 0`, n))
		el := time.Since(start)
		v.Close()
		if err != nil {
			t.Fatalf("n=%d: %v", n, err)
		}
		t.Logf("n=%7d: %8.3f s  (%.2f us/prop)", n, el.Seconds(), el.Seconds()*1e6/float64(n))
	}
	// Control: N distinct SHORT-lived objects with one property each — same allocation volume,
	// no single huge property table. Separates "many properties on one object" from "many strings".
	for _, n := range []int{40000, 160000} {
		v := New(mem.New(256<<20, 1<<20))
		if err := v.InstallBuiltins(); err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		_, err := v.EvalScript(fmt.Sprintf(`var s=0; for(var i=0;i<%d;i++){ var o={}; o["k"+i]=i; s+=o["k"+i]; } 0`, n))
		el := time.Since(start)
		v.Close()
		if err != nil {
			t.Fatalf("control n=%d: %v", n, err)
		}
		t.Logf("control (one prop per fresh object) n=%7d: %8.3f s", n, el.Seconds())
	}
}
