package python

import (
	"errors"
	"testing"

	"github.com/samyfodil/warp/js"
)

// TestRunProgramFromWarp: a Program run from Marshal's bytes gives the output its source gives.
func TestRunProgramFromWarp(t *testing.T) {
	srcs := map[string]string{
		"loop.py":  "def f(n):\n    s = 0\n    for i in range(n):\n        s = (s + i * 3) % 1000003\n    return s\nfor _ in range(4):\n    print(f(20000))\n",
		"calls.py": "def g(a, b):\n    return a * 2 + b\ndef h(n):\n    t = 0\n    k = 0\n    while k < n:\n        t = g(t, k) % 999983\n        k = k + 1\n    return t\nprint(h(5000), h(7000))\n",
		"mixed.py": "def m(n):\n    t = 0.0\n    for i in range(n):\n        if i % 3 == 0:\n            t = t + i / 7\n        else:\n            t = t - i // 5\n    return t\nprint(m(30000), m(30001))\n",
	}
	for name, src := range srcs {
		want := func() string {
			rt, out := newRT(t)
			if err := rt.Exec(name, src); err != nil {
				t.Fatal(err)
			}
			return out.String()
		}()
		p, err := Compile(name, src)
		if err != nil {
			t.Fatal(err)
		}
		blob, err := p.Marshal()
		if err != nil {
			t.Fatal(err)
		}
		q, err := LoadProgram(blob)
		if err != nil {
			t.Fatal(err)
		}
		rt, out := newRT(t)
		if err := rt.RunProgram(q); err != nil {
			t.Fatal(err)
		}
		if out.String() != want {
			t.Errorf("%s: printed %q, from source %q", name, out.String(), want)
		}
	}
}

func TestLoadProgramRejects(t *testing.T) {
	if _, err := LoadProgram([]byte("not a program")); !errors.Is(err, ErrBytecodeCorrupt) {
		t.Errorf("garbage: %v", err)
	}
	jp, err := js.Compile("a.js", "1 + 1")
	if err != nil {
		t.Fatal(err)
	}
	blob, err := jp.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := LoadProgram(blob); !errors.Is(err, ErrBytecodeCorrupt) {
		t.Errorf("a JavaScript program: %v", err)
	}
	var se *SyntaxError
	if _, err := Compile("bad.py", "x = = 1\n"); !errors.As(err, &se) {
		t.Errorf("bad source: %v", err)
	}
}
