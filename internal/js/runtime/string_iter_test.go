package runtime

import (
	"github.com/samyfodil/warp/internal/mem"
	"testing"
)

func TestStringIteration(t *testing.T) {
	cases := []struct {
		name, src string
		want      float64
	}{
		{"for-of count", `var n=0; for (var c of "abc") { n++; } n`, 3},
		{"for-of concat len", `var s=""; for (var c of "hi") { s = c + s; } s.length`, 2},
		{"spread length", `[..."hello"].length`, 5},
		{"spread elem", `[..."abc"][1] === "b" ? 1 : 0`, 1},
		{"destructure", `var [a,b] = "xy"; (a==="x" && b==="y") ? 1 : 0`, 1},
		{"astral code points", `[..."a\u{1F600}b"].length`, 3},
		{"astral elem is 2 units", `[..."\u{1F600}"][0].length`, 2},
		{"has Symbol.iterator", `typeof "x"[Symbol.iterator] === "function" ? 1 : 0`, 1},
		{"iterator self", `var it = "ab"[Symbol.iterator](); it[Symbol.iterator]() === it ? 1 : 0`, 1},
		{"empty string", `var n=0; for (var c of "") { n++; } n`, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := mem.New(1<<20, 1<<16)
			v := loadVM(t, m, tc.src)
			if err := v.InstallBuiltins(); err != nil {
				t.Fatal(err)
			}
			got, err := v.Run()
			if err != nil {
				t.Fatalf("run: %v", err)
			}
			if !got.IsNumber() || got.Number() != tc.want {
				t.Errorf("got %v want %v", got, tc.want)
			}
		})
	}
}
