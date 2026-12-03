package js

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"regexp"
	"sync"
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

const programSrc = `function f(n){ var s=0; for(var i=0;i<n;i=i+1){ s=s+i; } return s; }
var k=0; while (k < 2000) { f(100); k = k + 1; }
f(1000)`

func TestProgramRunsEverywhere(t *testing.T) {
	p, err := Compile("prog.js", programSrc)
	if err != nil {
		t.Fatal(err)
	}
	for name, r := range limitRuntimes(t) {
		for i := 0; i < 2; i++ {
			v, err := r.RunProgram(p)
			if err != nil || v.tInt(t) != 499500 {
				t.Fatalf("%s run %d: %v, %v", name, i, v, err)
			}
		}
	}
	// Separate Runtimes share the compiled form concurrently.
	var wg sync.WaitGroup
	errs := make(chan error, 4)
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func(native bool) {
			defer wg.Done()
			var opts []Option
			if !native {
				opts = append(opts, WithInterpreterOnly())
			}
			r, err := New(opts...)
			if err != nil {
				errs <- err
				return
			}
			defer r.Close()
			if v, err := r.RunProgram(p); err != nil || v.tInt(t) != 499500 {
				errs <- errors.Join(err, errors.New(v.String()))
			}
		}(i%2 == 1)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
}

func TestCompileSyntaxError(t *testing.T) {
	_, err := Compile("bad.js", `let x = ;`)
	var se *SyntaxError
	if !errors.As(err, &se) {
		t.Fatalf("err = %T %v, want *SyntaxError", err, err)
	}
}

func TestProgramMarshal(t *testing.T) {
	src := "var g = 1; let t = (s, ...v) => s.raw.join() + v; class K { #p = 2; get p() { return this.#p } } `${g}` + t`a${g}` + new K().p"
	p, err := Compile("m.js", src)
	if err != nil {
		t.Fatal(err)
	}
	want, err := newRT(t).RunProgram(p)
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
	got, err := newRT(t).RunProgram(q)
	if err != nil || got.String() != want.String() {
		t.Fatalf("loaded program = %v, %v; want %v", got, err, want)
	}

	for i := range blob {
		bad := append([]byte(nil), blob...)
		bad[i] ^= 0x01
		if _, err := LoadProgram(bad); !errors.Is(err, ErrBytecodeCorrupt) && !errors.Is(err, ErrBytecodeVersion) {
			t.Fatalf("flip at %d: err = %v", i, err)
		}
	}
	if _, err := LoadProgram(blob[:len(blob)/2]); !errors.Is(err, ErrBytecodeCorrupt) {
		t.Fatalf("truncated: %v", err)
	}
	other := append([]byte(nil), blob...)
	other[4]++
	if _, err := LoadProgram(other); !errors.Is(err, ErrBytecodeVersion) {
		t.Fatalf("version: %v", err)
	}
	if BytecodeVersion() == "" {
		t.Fatal("empty BytecodeVersion")
	}
}

// TestBytecodeVersion: the version is the container format and the bytecode fingerprint, and asking
// for it costs nothing once it is built.
func TestBytecodeVersion(t *testing.T) {
	v := BytecodeVersion()
	if !regexp.MustCompile(`^warp[0-9]+-[0-9a-f]{16}$`).MatchString(v) {
		t.Fatalf("BytecodeVersion() = %q, want warp<format>-<16 hex>", v)
	}
	if BytecodeVersion() != v {
		t.Fatal("BytecodeVersion() changes between calls")
	}
	if n := testing.AllocsPerRun(100, func() { BytecodeVersion() }); n != 0 {
		t.Fatalf("BytecodeVersion() allocates %v times per call, want 0", n)
	}
}

// TestLoadProgramRefusesOtherBytecode: a Program marshaled by a build whose bytecode differs is
// refused as another version, not decoded and not reported as corrupt, even though its container is
// intact and its checksum right.
func TestLoadProgramRefusesOtherBytecode(t *testing.T) {
	p, err := Compile("m.js", "var a = [1, 2]; a.push(3) + a.length")
	if err != nil {
		t.Fatal(err)
	}
	blob, err := p.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	at := bytes.Index(blob, binary.LittleEndian.AppendUint64(nil, bytecode.BuildFingerprint()))
	if at < 0 {
		t.Fatal("the marshaled Program does not carry the bytecode fingerprint")
	}
	blob[at] ^= 1
	binary.LittleEndian.PutUint32(blob[len(blob)-4:], crc32.ChecksumIEEE(blob[:len(blob)-4]))
	if _, err := LoadProgram(blob); !errors.Is(err, ErrBytecodeVersion) {
		t.Fatalf("LoadProgram of another build's bytecode: err = %v, want ErrBytecodeVersion", err)
	}
}

// TestStoredCodeNamesFrames: stored code reports the name it runs under, as V8 takes a script's
// resource name from the origin a code cache is consumed with: a function program run from an
// origin, and a module program registered at a URL.
func TestStoredCodeNamesFrames(t *testing.T) {
	stored := func(p *Program, err error) *Program {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		b, err := p.Marshal()
		if err != nil {
			t.Fatal(err)
		}
		if p, err = LoadProgram(b); err != nil {
			t.Fatal(err)
		}
		return p
	}
	fp := stored(CompileFunctionProgram("main.js", "return new Error('x').stack", []string{"a"}))
	mp := stored(CompileModule("src/m.mjs", "export const stack = new Error('y').stack;"))
	for _, opts := range [][]Option{{WithInterpreterOnly()}, nil} {
		r := newRT(t, opts...)
		f, err := r.RunProgramFrom(fp, ScriptOrigin{Name: "/app/main.js"})
		if err != nil {
			t.Fatal(err)
		}
		if got := must(t)(r.Call(f, Value{})).String(); got != "Error: x\n    at /app/main.js:1:8" {
			t.Errorf("function program: %q", got)
		}
		m, err := r.NewProgramModule("file:///app/src/m.mjs", mp)
		if err != nil {
			t.Fatal(err)
		}
		if err := m.Instantiate(); err != nil {
			t.Fatal(err)
		}
		if _, err := m.Evaluate(); err != nil {
			t.Fatal(err)
		}
		ns, err := m.Namespace()
		if err != nil {
			t.Fatal(err)
		}
		if got := ns.tGet(t, "stack").String(); got != "Error: y\n    at file:///app/src/m.mjs:1:22" {
			t.Errorf("module program: %q", got)
		}
	}
}

// TestLoadProgramVerifiesOperands: a Program whose container is intact but whose bytecode names a
// constant outside its pool is refused as corrupt, not run: LoadProgram is the route of a guest's
// cachedData.
func TestLoadProgramVerifiesOperands(t *testing.T) {
	p, err := Compile("m.js", "var a = 1; a + 1")
	if err != nil {
		t.Fatal(err)
	}
	blob, err := p.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := LoadProgram(blob); err != nil {
		t.Fatalf("the program as compiled: %v", err)
	}
	entry := int(p.art.Funcs[0].Entry)
	bytecode.EncodeInto(p.art.Code[entry:], bytecode.OpLoadConst, 0, 60000, 0)
	blob, err = p.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := LoadProgram(blob); !errors.Is(err, ErrBytecodeCorrupt) {
		t.Fatalf("LoadProgram of a constant outside the pool: err = %v, want ErrBytecodeCorrupt", err)
	}
}
