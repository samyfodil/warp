package verifytest

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/value"
	"github.com/samyfodil/warp/internal/warpfile"
	"github.com/samyfodil/warp/js"
)

// farBits is a Number whose payload, taken as a ref, lies past any arena: an op that uses it as one
// reads or writes outside the arena.
const farBits = 0x40000000FFFFFFF0

var farNum = strconv.FormatFloat(math.Float64frombits(farBits), 'g', -1, 64)

// forge compiles src and points field of the first op of the function that loads farNum at the
// register holding it.
func forge(t *testing.T, src string, module bool, op bytecode.Op, field int) *bytecode.Artifact {
	t.Helper()
	a, err := compileJS("r.js", src, module)
	if err != nil {
		t.Fatal(err)
	}
	a = cloneArt(a)
	for _, f := range a.Funcs {
		far, at := -1, -1
		for pc := int(f.Entry); pc < int(f.Entry+f.Length); pc += bytecode.InstrSize {
			o, x, k, _ := bytecode.DecodeAt(a.Code, pc)
			if o == bytecode.OpLoadConst && a.Constants[k].Kind == value.KindNumber && a.Constants[k].Payload == farBits {
				far = int(x)
			}
			if o == op && at < 0 {
				at = pc
			}
		}
		if far >= 0 && at >= 0 {
			setField(a, at, field, uint16(far))
			return a
		}
	}
	t.Fatalf("no function loads %s and has a %v", farNum, op)
	return nil
}

// forgeProducer compiles the module src and turns the last op of the function that loads farNum
// into a load of farNum: the register op makes holds the number where its consumers take an object.
func forgeProducer(t *testing.T, src string, op bytecode.Op) *bytecode.Artifact {
	t.Helper()
	a, err := compileJS("r.mjs", src, true)
	if err != nil {
		t.Fatal(err)
	}
	a = cloneArt(a)
	for _, f := range a.Funcs {
		far, at := -1, -1
		for pc := int(f.Entry); pc < int(f.Entry+f.Length); pc += bytecode.InstrSize {
			o, _, k, _ := bytecode.DecodeAt(a.Code, pc)
			if o == bytecode.OpLoadConst && a.Constants[k].Kind == value.KindNumber && a.Constants[k].Payload == farBits {
				far = int(k)
			}
			if o == op {
				at = pc
			}
		}
		if far >= 0 && at >= 0 {
			setOp(a, at, bytecode.OpLoadConst)
			setField(a, at, 1, uint16(far))
			setField(a, at, 2, 0)
			return a
		}
	}
	t.Fatalf("no function loads %s and has a %v", farNum, op)
	return nil
}

// runModule evaluates the module encoded in data as /m.mjs, its "./re.mjs" linked to a module of
// one export, on the interpreter or as native code.
func runModule(data []byte, native bool) error {
	p, err := js.LoadProgram(data)
	if err != nil {
		return err
	}
	opts := []js.Option{js.WithMemoryLimit(256 << 20), js.WithTimeout(2 * time.Second)}
	if !native {
		opts = append(opts, js.WithInterpreterOnly())
	}
	r, err := js.New(opts...)
	if err != nil {
		return err
	}
	defer r.Close()
	m, err := r.NewProgramModule("/m.mjs", p)
	if err != nil {
		return err
	}
	dep, err := r.NewSourceModule("/re.mjs", "export const re = 1;\n")
	if err != nil {
		return err
	}
	m.Link(map[string]*js.Module{"./re.mjs": dep})
	if err := m.Instantiate(); err != nil {
		return err
	}
	if _, err := m.Evaluate(); err != nil {
		return err
	}
	if err := r.RunJobs(); err != nil {
		return err
	}
	if m.Status() != js.ModuleEvaluated {
		e, err := m.Error()
		if err != nil {
			return err
		}
		return fmt.Errorf("module status %v: %v", m.Status(), e)
	}
	return nil
}

// runsSafely runs art on the interpreter and as native code: Verify accepts it, neither run may end
// in a Go runtime error, a panic or a memory fault, and each ends in an error holding want, which
// shows it reached the op.
func runsSafely(t *testing.T, name string, art *bytecode.Artifact, module bool, want string) {
	t.Helper()
	if err := bytecode.Verify(art); err != nil {
		t.Fatalf("%s: Verify refuses it: %v", name, err)
	}
	data, err := warpfile.EncodeCode(art)
	if err != nil {
		t.Fatal(err)
	}
	for _, native := range []bool{false, true} {
		err := func() (err error) {
			defer func() {
				if p := recover(); p != nil {
					err = fmt.Errorf("panic: %v", p)
				}
			}()
			if module {
				return runModule(data, native)
			}
			return runMutant(data, native)
		}()
		switch {
		case err == nil:
			t.Errorf("%s (native %v): no error, want %q", name, native, want)
		case errors.Is(err, js.ErrFault) || strings.Contains(err.Error(), "runtime error") ||
			strings.Contains(err.Error(), "panic") || strings.Contains(err.Error(), "fault"):
			t.Errorf("%s (native %v): %v", name, native, err)
		case !strings.Contains(err.Error(), want):
			t.Errorf("%s (native %v): %v, want %q", name, native, err, want)
		}
	}
}

// TestRuntimeChecksKinds runs artifacts Verify accepts whose ops take a register of a kind no compiler
// gives them there: each op's interpreter step and kernel must test the kind, not use the payload as a
// ref.
func TestRuntimeChecksKinds(t *testing.T) {
	n := "var far = " + farNum + ";\n"
	for _, c := range []struct {
		name   string
		src    string
		module bool
		op     bytecode.Op
		field  int
		want   string
	}{
		// SETHOME's home: super.x then reads the home's [[Prototype]].
		{"sethome-home", "function t() {\n" + n + "var o = { m() { return super.x } };\nfor (var i = 0; i < 50; i++) o.m();\nreturn o.m();\n}\nt();\n", false, bytecode.OpSetHome, 1, "Cannot read properties of null (reading 'x')"},
		// DEFINEINDEX's receiver: a class's computed method key.
		{"defineindex-obj", "function t() {\n" + n + "var k = 'm' + 1;\nclass C { [k]() { return 1 } }\nreturn C;\n}\nfor (var i = 0; i < 50; i++) t();\n", false, bytecode.OpDefineIndex, 0, "DEFINEINDEX of no object"},
	} {
		runsSafely(t, c.name, forge(t, c.src, c.module, c.op, c.field), c.module, c.want)
	}
	// The namespace object FINISHNAMESPACE and REEXPORTSTAR finish (the trailer's NEWOBJECT), and the
	// source namespace REEXPORTSTAR copies (its REQUIREMODULE).
	star := n + "export * from \"./re.mjs\";\n"
	runsSafely(t, "finishnamespace", forgeProducer(t, n, bytecode.OpNewObject), true, "FINISHNS of no object")
	runsSafely(t, "reexportstar-ns", forgeProducer(t, star, bytecode.OpNewObject), true, "REEXPORTSTAR of no object")
	runsSafely(t, "reexportstar-src", forgeProducer(t, star, bytecode.OpRequireModule), true, "REEXPORTSTAR of no object")
}

// TestRuntimeChecksUpvalIndex runs a closure splice whose CLOSUREUPVALBOX names an upvalue past the
// callee's: the interpreter and the kernel bound it by the array's count.
func TestRuntimeChecksUpvalIndex(t *testing.T) {
	a, err := compileJS("r.js", "(function () {\nfunction mk() { var c = 0; return function () { c = c + 1; return c } }\nvar f = mk(), s = 0;\nfor (var i = 0; i < 3000; i++) s = s + f();\nreturn s;\n})();\n", false)
	if err != nil {
		t.Fatal(err)
	}
	a = cloneArt(a)
	n := 0
	for _, f := range a.Funcs {
		for pc := int(f.Entry); pc < int(f.Entry+f.Length); pc += bytecode.InstrSize {
			if o, _, _, _ := bytecode.DecodeAt(a.Code, pc); o == bytecode.OpClosureUpvalBox {
				setField(a, pc, 2, 1001)
				n++
			}
		}
	}
	if n == 0 {
		t.Fatal("no CLOSUREUPVALBOX")
	}
	runsSafely(t, "closureupvalbox-index", a, false, "CLOSUREUPVALBOX of no function with that upvalue")
}

// TestRuntimeChecksPyPop runs a Python function whose try handler is never pushed, so its POPHANDLER
// pops an empty stack.
func TestRuntimeChecksPyPop(t *testing.T) {
	a, err := compilePy("r.py", "def f():\n    try:\n        x = 1\n    except Exception:\n        x = 2\n    return x\nfor i in range(50):\n    f()\nraise ValueError('popped')\n")
	if err != nil {
		t.Fatal(err)
	}
	a = cloneArt(a)
	n := 0
	for _, f := range a.Funcs {
		for pc := int(f.Entry); pc < int(f.Entry+f.Length); pc += bytecode.InstrSize {
			if o, _, _, _ := bytecode.DecodeAt(a.Code, pc); o == bytecode.OpPushHandler {
				setOp(a, pc, bytecode.OpNop)
				n++
			}
		}
	}
	if n == 0 {
		t.Fatal("no PUSHHANDLER")
	}
	runsSafely(t, "py-pop-empty", a, false, "popped")
}
