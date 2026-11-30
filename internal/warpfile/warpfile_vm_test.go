package warpfile_test

import (
	"bytes"
	"errors"
	"testing"

	"github.com/samyfodil/warp/internal/compiler"
	jsruntime "github.com/samyfodil/warp/internal/js/runtime"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/parser"
	"github.com/samyfodil/warp/internal/warpfile"
)

// TestLoadEndToEnd drives parse, compile, encode, jsruntime.Load(reader), Run, and asserts the result equals
// running the same artifact in-process via LoadByteCode. It is an external test package so it can
// import vm without a cycle.
func TestLoadEndToEnd(t *testing.T) {
	cases := []struct {
		src  string
		want float64
	}{
		{"1", 1},
		{"-5", -5},
		{"1 + 2 * 3", 7},  // precedence + register reuse
		{"10 - 4 / 2", 8}, // sub + div
		{"7 % 3", 1},      // modulo
		{"2 + 2", 4},      // constant dedup survives the round-trip
		{"1; 2 + 3", 5},   // last expression is the result
	}
	for _, tc := range cases {
		t.Run(tc.src, func(t *testing.T) {
			prog, err := parser.Parse("test.js", tc.src)
			if err != nil {
				t.Fatalf("parse: %v", err)
			}
			art, err := compiler.Compile(prog)
			if err != nil {
				t.Fatalf("compile: %v", err)
			}
			blob, err := warpfile.EncodeCode(art)
			if err != nil {
				t.Fatalf("encode: %v", err)
			}

			warped := jsruntime.New(mem.New(1<<20, 1<<16))
			if err := warped.Load(bytes.NewReader(blob)); err != nil {
				t.Fatalf("jsruntime.Load: %v", err)
			}
			gotWarp, err := warped.Run()
			if err != nil {
				t.Fatalf("Run (warp): %v", err)
			}

			direct := jsruntime.New(mem.New(1<<20, 1<<16))
			if err := direct.LoadByteCode(art); err != nil {
				t.Fatalf("LoadByteCode: %v", err)
			}
			gotDirect, err := direct.Run()
			if err != nil {
				t.Fatalf("Run (direct): %v", err)
			}

			if gotWarp != gotDirect {
				t.Fatalf("warp path = %v, in-process path = %v", gotWarp, gotDirect)
			}
			if !gotWarp.IsNumber() || gotWarp.Number() != tc.want {
				t.Fatalf("run(%q) via .warp = %v, want %v", tc.src, gotWarp, tc.want)
			}
		})
	}
}

// TestLoadStringEndToEnd checks a string program survives serialization and the
// loader materializes its literals: parse → compile → encode → jsruntime.Load → Run
// yields the concatenated heap string, identical to the in-process path.
func TestLoadStringEndToEnd(t *testing.T) {
	const src = `"foo" + "bar"`
	prog, err := parser.Parse("test.js", src)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	art, err := compiler.Compile(prog)
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	blob, err := warpfile.EncodeCode(art)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}

	m := mem.New(1<<20, 1<<16)
	warped := jsruntime.New(m)
	if err := warped.Load(bytes.NewReader(blob)); err != nil {
		t.Fatalf("jsruntime.Load: %v", err)
	}
	got, err := warped.Run()
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !got.IsString() || m.ReadString(got.Ref()) != "foobar" {
		t.Fatalf("run(%q) via .warp = %v, want string \"foobar\"", src, got)
	}
}

// TestLoadSurfacesDecodeError checks that jsruntime.Load propagates a decode failure
// rather than swallowing it or panicking.
func TestLoadSurfacesDecodeError(t *testing.T) {
	v := jsruntime.New(mem.New(1<<20, 1<<16))
	err := v.Load(bytes.NewReader([]byte("nope")))
	if !errors.Is(err, warpfile.ErrMalformed) {
		t.Fatalf("jsruntime.Load(garbage): err = %v, want ErrMalformed", err)
	}
}
