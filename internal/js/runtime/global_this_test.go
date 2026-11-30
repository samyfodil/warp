package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

func TestTopLevelThis(t *testing.T) {
	for _, c := range []struct {
		name, src string
		want      float64
	}{
		{"this.p sets global", `this.p1 = 5; p1`, 5},
		{"this===globalThis", `this === globalThis ? 1 : 0`, 1},
		{"global read via this", `q = 7; this.q`, 7},
	} {
		m := mem.New(1<<20, 1<<16)
		v := loadVM(t, m, c.src)
		if err := v.InstallBuiltins(); err != nil {
			t.Fatal(err)
		}
		got, err := v.Run()
		if err != nil {
			t.Errorf("%s: run err %v", c.name, err)
			continue
		}
		if !got.IsNumber() || got.Number() != c.want {
			t.Errorf("%s: got %v want %v", c.name, got, c.want)
		}
	}
}
