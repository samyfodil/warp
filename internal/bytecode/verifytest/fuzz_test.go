package verifytest

import (
	"bytes"
	"context"
	"flag"
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/py/model"
	pyruntime "github.com/samyfodil/warp/internal/py/runtime"
	"github.com/samyfodil/warp/internal/value"
	"github.com/samyfodil/warp/internal/warpfile"
	"github.com/samyfodil/warp/js"
)

var (
	numMutants = flag.Int("mutants", 2000, "mutants TestVerifyMutants makes (300 with -short)")
	mutantSeed = flag.Uint64("mutant-seed", 1, "the seed of TestVerifyMutants' mutations")
)

var jsSeeds = []string{`
function fib(n) { return n < 2 ? n : fib(n - 1) + fib(n - 2) }
var s = 0
for (let i = 0; i < 20; i++) { s += fib(i % 12) }
var o = {a: 1, b: [1, 2, 3], get c() { return this.a + 1 }}
o.d = o.b.map(x => x * 2).filter(x => x > 2).reduce((a, b) => a + b, 0)
var t = ` + "`v${s}-${o.c}`" + `
`, `
class A { #p = 1; constructor(x) { this.x = x } get p() { return this.#p } m() { return this.x + this.#p } static s() { return 3 } }
class B extends A { constructor() { super(5); this.y = super.m() } m() { return super.m() * 2 } }
var b = new B(), r = [b.m(), b.p, B.s(), b instanceof A]
function* g() { let i = 0; while (i < 5) yield i++ }
var arr = [...g()], [p, q, ...rest] = arr, {x, ...others} = {x: 1, y: 2, z: 3}
try { null.f } catch (e) { r.push(e instanceof TypeError) } finally { r.push(0) }
`, `
var m = new Map([[1, 'a'], [2, 'b']]), st = new Set([1, 2, 2]), out = []
for (const [k, v] of m) out.push(k + v)
for (const k in {a: 1, b: 2}) out.push(k)
label: for (var i = 0; i < 4; i++) { switch (i) { case 1: continue label; case 3: break label; default: out.push(i) } }
var f = (a, b = 2, ...c) => a + b + c.length
out.push(f(1), f(1, 3, 4, 5), typeof f, void 0 ?? 7, out?.length, Math.max(1, 2), Math.floor(2.5), String(3).length)
var re = /a(b+)/g; out.push('xabbab'.replace(re, '$1'), JSON.stringify({a: [1, {b: 2}]}))
function outer() { let c = 0; return { inc() { return ++c }, get() { return c } } }
var cc = outer(); cc.inc(); cc.inc(); out.push(cc.get(), delete o, 'a' in {a: 1}, 2 ** 10, 7 % 3, ~5, 1 << 3, -8 >>> 1)
`, `
async function af(x) { await null; return x + 1 }
var res = []; af(1).then(v => res.push(v))
var tag = (s, ...v) => s.raw.join('|') + v.join(',')
res.push(tag` + "`a${1}b${2}c`" + `)
var sym = Symbol('s'), obj = {[sym]: 1, ['k' + 1]: 2, __proto__: {z: 9}}
res.push(obj.z, Object.keys(obj).length, Array.isArray(res), Number.isInteger(5), isNaN(NaN))
var arr2 = new Array(5).fill(0).map((_, i) => i); arr2.push(9); arr2.forEach(v => res.push(v))
with (Math) { res.push(PI > 3) }
eval('res.push(1)')
`,
}

var pySeeds = []string{`
def fib(n):
    return n if n < 2 else fib(n - 1) + fib(n - 2)
s = sum(fib(i) for i in range(15))
d = {k: v * 2 for k, v in zip('abc', range(3))}
l = [x for x in range(10) if x % 2]
t = (1, 2, *l)
a, b, *rest = t
f = f"{s}-{d['a']}-{len(l):>4}"
`, `
class A:
    def __init__(self, x):
        self.x = x
    @property
    def p(self):
        return self.x + 1
    def m(self):
        return self.x
class B(A):
    def __init__(self):
        super().__init__(5)
    def m(self):
        return super().m() * 2
b = B()
r = [b.m(), b.p, isinstance(b, A)]
try:
    1 / 0
except ZeroDivisionError as e:
    r.append(str(e))
finally:
    r.append(0)
def g():
    yield from range(3)
    yield 4
r.extend(g())
`, `
import math
def outer():
    c = 0
    def inc():
        nonlocal c
        c += 1
        return c
    return inc
i = outer(); i(); i()
x = [i(), math.floor(2.5), 2 ** 10, 7 // 2, 7 % 3, ~5, 1 << 3, -8 >> 1, 'a' in 'abc', None is None]
match x:
    case [a, b, *_]:
        x.append(a + b)
    case _:
        pass
with open.__class__ if False else type('C', (), {'__enter__': lambda s: s, '__exit__': lambda s, *a: None})() as cm:
    x.append(1)
s = {1, 2, 2}
x.append(len(s))
x.sort(key=lambda v: str(v))
`, `
def kw(a, b=2, *args, c=3, **kw):
    return a + b + c + len(args) + len(kw)
v = [kw(1), kw(1, 2, 3, 4, c=5, d=6), kw(*[1, 2], **{'c': 1})]
g = (lambda *a: a)(1, 2)
del v[0]
w = v[:]
w[0:1] = [9, 8]
async def co():
    return 1
c = co()
try:
    c.send(None)
except StopIteration as e:
    w.append(e.value)
assert w, 'empty'
global_name = 1
def readg():
    global global_name
    global_name += 1
    return global_name
w.append(readg())
`,
}

type seed struct {
	name string
	art  *bytecode.Artifact
}

func seeds(t *testing.T) []seed {
	var out []seed
	for i, src := range jsSeeds {
		art, err := compileJS(fmt.Sprintf("seed%d.js", i), src, false)
		if err != nil {
			t.Fatalf("js seed %d: %v", i, err)
		}
		out = append(out, seed{fmt.Sprintf("js%d", i), art})
	}
	for i, src := range pySeeds {
		art, err := compilePy(fmt.Sprintf("seed%d.py", i), src)
		if err != nil {
			t.Fatalf("py seed %d: %v", i, err)
		}
		out = append(out, seed{fmt.Sprintf("py%d", i), art})
	}
	return out
}

// mutate returns a copy of art with one operand, opcode or function-header field changed.
func mutate(art *bytecode.Artifact, rng *rand.Rand) (*bytecode.Artifact, string) {
	m := *art
	m.Code = append([]byte(nil), art.Code...)
	m.Funcs = append([]bytecode.FuncProto(nil), art.Funcs...)
	fi := rng.IntN(len(m.Funcs))
	fn := &m.Funcs[fi]
	n := int(fn.NumRegs)
	pick := func() uint16 {
		switch rng.IntN(8) {
		case 0:
			return uint16(rng.IntN(1 << 16))
		case 1:
			return uint16(max(n-1+rng.IntN(3), 0))
		case 2:
			return uint16(max(len(m.Constants)-1+rng.IntN(3), 0))
		case 3:
			return uint16(max(len(m.Strings)-1+rng.IntN(3), 0))
		case 4:
			return uint16(max(len(m.Funcs)-1+rng.IntN(3), 0))
		default:
			return uint16(rng.IntN(max(n+4, 8)))
		}
	}
	switch k := rng.IntN(23); {
	case k < 15: // one operand field of an instruction
		pc := int(fn.Entry) + rng.IntN(int(fn.Length)/bytecode.InstrSize)*bytecode.InstrSize
		field := rng.IntN(3)
		v := pick()
		m.Code[pc+2+2*field], m.Code[pc+3+2*field] = byte(v), byte(v>>8)
		op, _, _, _ := bytecode.DecodeAt(m.Code, pc)
		return &m, fmt.Sprintf("f%d %v@%d %c=%d", fi, op, (pc-int(fn.Entry))/8, 'A'+field, v)
	case k < 17: // the opcode, keeping the operands
		pc := int(fn.Entry) + rng.IntN(int(fn.Length)/bytecode.InstrSize)*bytecode.InstrSize
		op := allOps[rng.IntN(len(allOps))]
		hi := m.Code[pc+1] &^ byte(bytecode.OpMask>>8)
		m.Code[pc], m.Code[pc+1] = byte(op), byte(op>>8)|hi
		return &m, fmt.Sprintf("f%d @%d op=%v", fi, (pc-int(fn.Entry))/8, op)
	case k < 18: // a branch target's high bits
		pc := int(fn.Entry) + rng.IntN(int(fn.Length)/bytecode.InstrSize)*bytecode.InstrSize
		m.Code[pc+1] ^= byte(1 << (2 + rng.IntN(6)))
		return &m, fmt.Sprintf("f%d @%d target-high", fi, (pc-int(fn.Entry))/8)
	case k == 20 && len(m.Constants) > 0: // a constant's kind or payload
		m.Constants = append(m.Constants[:0:0], art.Constants...)
		i := rng.IntN(len(m.Constants))
		if rng.IntN(2) == 0 {
			kinds := []uint64{value.KindObject, value.KindString, value.KindFunction, value.KindBox,
				model.KList, model.KTuple, model.KDict, model.KLiveConst, model.KBytesConst, model.KTupleConst}
			m.Constants[i].Kind = kinds[rng.IntN(len(kinds))]
		}
		m.Constants[i].Payload = uint64(pick()) << (rng.IntN(2) * 20)
		return &m, fmt.Sprintf("constant %d = %#x/%#x", i, m.Constants[i].Kind, m.Constants[i].Payload)
	case k == 21: // the upvalues a function takes
		if rng.IntN(2) == 0 || len(fn.Upvalues) == 0 {
			fn.Upvalues = append(fn.Upvalues[:len(fn.Upvalues):len(fn.Upvalues)], bytecode.UpvalSource{Index: pick()})
		} else {
			fn.Upvalues = nil
		}
		if m.Lang == bytecode.LangPy && rng.IntN(2) == 0 {
			m.PyFuncs = append([]bytecode.PyFunc(nil), art.PyFuncs...)
			m.PyFuncs[fi].Frees = uint16(len(fn.Upvalues))
		}
		return &m, fmt.Sprintf("f%d upvalues=%d", fi, len(fn.Upvalues))
	case k == 22 && m.Lang == bytecode.LangPy: // a Python side table
		m.PyFuncs = append([]bytecode.PyFunc(nil), art.PyFuncs...)
		pf := &m.PyFuncs[fi]
		lo := uint32(pick())
		switch rng.IntN(5) {
		case 0:
			pf.Loops = append(pf.Loops[:len(pf.Loops):len(pf.Loops)], bytecode.LoopRange{Lo: lo, Hi: lo + 1})
		case 1:
			pf.Handlers = append(pf.Handlers[:len(pf.Handlers):len(pf.Handlers)], bytecode.HandlerRange{Hi: lo, Reg: pick()})
		case 2:
			pf.CompLocals = append(pf.CompLocals[:len(pf.CompLocals):len(pf.CompLocals)], bytecode.CompLocal{Reg: pick(), Name: "q", Hi: lo})
		case 3:
			pf.LiveRegs = append(pf.LiveRegs[:len(pf.LiveRegs):len(pf.LiveRegs)], pick())
		case 4:
			for range int(pick()) % 64 {
				pf.Locals = append(pf.Locals[:len(pf.Locals):len(pf.Locals)], "v")
			}
		}
		return &m, fmt.Sprintf("f%d side table", fi)
	default: // a header field
		switch rng.IntN(6) {
		case 0:
			fn.NumRegs = uint16(max(n-1-rng.IntN(3), 0))
		case 1:
			fn.NumParams = pick()
		case 2:
			fn.Length = uint32(max(int(fn.Length)-bytecode.InstrSize*(1+rng.IntN(2)), 0))
		case 3:
			fn.Entry += bytecode.InstrSize * uint32(1+rng.IntN(2))
		case 4:
			fn.UsesArguments, fn.ArgumentsReg = true, pick()
		case 5:
			fn.HasRest, fn.RestReg = true, pick()
		}
		return &m, fmt.Sprintf("f%d header", fi)
	}
}

var allOps []bytecode.Op

func init() {
	for op := bytecode.Op(0); op <= bytecode.OpMask; op++ {
		if _, ok := bytecode.OperandKinds(bytecode.LangJS, op); ok {
			allOps = append(allOps, op)
		}
	}
}

const (
	childEnv     = "WARP_VERIFY_MUTANTS"
	childModeEnv = "WARP_VERIFY_MODE"
)

// TestVerifyMutantChild runs the mutants a TestVerifyMutants child is handed, one path a line, each
// decoded through warpfile.DecodeCode as a guest's bytes are, then run. It names each mutant before it
// runs it, reports a Go runtime error that surfaces as an error, and the process dies on a fault.
func TestVerifyMutantChild(t *testing.T) {
	list := os.Getenv(childEnv)
	if list == "" {
		t.Skip("run by TestVerifyMutants")
	}
	native := os.Getenv(childModeEnv) == "native"
	b, err := os.ReadFile(list)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range strings.Fields(string(b)) {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(os.Stderr, "MUTANT %s\n", filepath.Base(f))
		if err := runMutant(data, native); err != nil && strings.Contains(err.Error(), "runtime error") {
			fmt.Fprintf(os.Stderr, "GOERROR %s: %v\n", filepath.Base(f), err)
			os.Exit(3)
		}
	}
}

func runMutant(data []byte, native bool) error {
	art, err := warpfile.DecodeCode(data)
	if err != nil {
		return err
	}
	if art.Lang == bytecode.LangPy {
		opts := pyruntime.Options{MemCap: 256 << 20, Out: io.Discard, Err: io.Discard}
		if native {
			opts.NativeEager = true
		} else {
			opts.NoNative = true
		}
		rt, err := pyruntime.New(art, opts)
		if err != nil {
			return err
		}
		stop := time.AfterFunc(2*time.Second, rt.Interrupt)
		defer stop.Stop()
		return rt.Close(rt.Run())
	}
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
	if _, err := r.RunProgram(p); err != nil {
		return err
	}
	return r.RunJobs()
}

type childResult struct {
	crashed  bool
	timedOut bool
	out      string
}

func runChild(list, mode string, deadline time.Duration) childResult {
	ctx, cancel := context.WithTimeout(context.Background(), deadline)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestVerifyMutantChild$", "-test.count=1")
	cmd.Env = append(os.Environ(), childEnv+"="+list, childModeEnv+"="+mode, "GOTRACEBACK=single")
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run()
	switch {
	case ctx.Err() != nil:
		return childResult{timedOut: true, out: out.String()}
	case err != nil:
		return childResult{crashed: true, out: out.String()}
	}
	return childResult{out: out.String()}
}

// TestVerifyMutants is the verifier's soundness check: it mutates operands, opcodes and function
// headers of compiled JS and Python artifacts, and runs every mutant Verify accepts, on the
// interpreter and as eager native code, each in a child process with a deadline. A child that dies
// (a Go panic outside the runtime's error paths, a signal, an arena fault) or reports a Go runtime
// error fails the test, naming the mutant.
func TestVerifyMutants(t *testing.T) {
	if os.Getenv(childEnv) != "" {
		t.Skip("in a child")
	}
	n := *numMutants
	if testing.Short() {
		n = min(n, 300)
	}
	sd := seeds(t)
	for _, s := range sd {
		if err := bytecode.Verify(s.art); err != nil {
			t.Fatalf("seed %s: %v", s.name, err)
		}
	}
	rng := rand.New(rand.NewPCG(*mutantSeed, 7))
	work := t.TempDir()
	type mutant struct{ path, what string }
	var (
		accepted, refused int
		all               []mutant
	)
	for i := range n {
		s := sd[rng.IntN(len(sd))]
		m, what := mutate(s.art, rng)
		if bytecode.Verify(m) != nil {
			refused++
			continue
		}
		data, err := warpfile.EncodeCode(m)
		if err != nil {
			t.Fatalf("encode %s %s: %v", s.name, what, err)
		}
		p := filepath.Join(work, fmt.Sprintf("%05d.wb", i))
		if err := os.WriteFile(p, data, 0o644); err != nil {
			t.Fatal(err)
		}
		all = append(all, mutant{p, s.name + " " + what})
		accepted++
	}
	var (
		mu      sync.Mutex
		crashes []string
		summary []string
		ran     atomic.Int64
		hung    atomic.Int64
	)
	// run runs a batch of mutants in children: a child that dies or hangs is blamed on the mutant it
	// named last, and the batch resumes after it.
	run := func(batch []mutant, mode string, n int) {
		list := filepath.Join(work, fmt.Sprintf("list-%s-%d", mode, n))
		for len(batch) > 0 {
			var paths []string
			for _, m := range batch {
				paths = append(paths, m.path)
			}
			if err := os.WriteFile(list, []byte(strings.Join(paths, "\n")), 0o644); err != nil {
				t.Error(err)
				return
			}
			r := runChild(list, mode, time.Duration(len(batch))*time.Second+20*time.Second)
			if !r.crashed && !r.timedOut {
				ran.Add(int64(len(batch)))
				return
			}
			last := strings.LastIndex(r.out, "MUTANT ")
			at := 0
			if last >= 0 {
				name := strings.Fields(r.out[last+len("MUTANT "):])[0]
				for i, m := range batch {
					if filepath.Base(m.path) == name {
						at = i
					}
				}
			}
			ran.Add(int64(at + 1))
			if r.timedOut {
				hung.Add(1)
			} else {
				name := filepath.Base(batch[at].path)
				mu.Lock()
				crashes = append(crashes, fmt.Sprintf("%s [%s] %s:\n%s", name, mode, batch[at].what, crashText(r.out, 1200)))
				summary = append(summary, fmt.Sprintf("CRASH %s [%s] %s | %s", name, mode, batch[at].what, crashSite(r.out)))
				mu.Unlock()
			}
			batch = batch[at+1:]
		}
	}
	const batchSize = 50
	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	for bi := 0; bi*batchSize < len(all); bi++ {
		batch := all[bi*batchSize : min((bi+1)*batchSize, len(all))]
		for _, mode := range []string{"interp", "native"} {
			wg.Add(1)
			sem <- struct{}{}
			go func() {
				defer func() { <-sem; wg.Done() }()
				run(batch, mode, bi)
			}()
		}
	}
	wg.Wait()
	t.Logf("%d mutants: %d refused by Verify, %d accepted; %d mutant runs (interpreter and native), %d hit the deadline, %d crashed",
		n, refused, accepted, ran.Load(), hung.Load(), len(crashes))
	sort.Strings(summary)
	for _, l := range summary {
		t.Log(l)
	}
	if len(crashes) > 0 {
		n := min(len(crashes), 12)
		t.Fatalf("accepted mutants that fault:\n%s", strings.Join(crashes[:n], "\n\n"))
	}
}

// crashSite is a dead child's fault in one line: its panic or signal line and the first warp frame.
func crashSite(s string) string {
	lines := strings.Split(crashText(s, 1<<20), "\n")
	site := strings.TrimSpace(lines[0])
	from := 1
	for i, l := range lines {
		if strings.HasPrefix(l, "panic(") || strings.Contains(l, "runtime.sigpanic") || strings.Contains(l, "runtime.panicIndex") {
			from = i + 1
		}
	}
	for _, l := range lines[min(from, len(lines)):] {
		if strings.Contains(l, "samyfodil/warp/") && !strings.Contains(l, "verifytest") && !strings.HasPrefix(strings.TrimSpace(l), "/") {
			if i := strings.LastIndex(l, "("); i > 0 {
				l = l[:i]
			}
			return site + " @ " + strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(l), "github.com/samyfodil/warp/"))
		}
	}
	return site
}

// crashText is the part of a dead child's output that says why: from the panic or fault line on.
func crashText(s string, n int) string {
	for _, mark := range []string{"GOERROR", "panic:", "fatal error:", "unexpected fault", "SIGSEGV"} {
		if i := strings.Index(s, mark); i >= 0 {
			s = s[i:]
			break
		}
	}
	if len(s) > n {
		return s[:n]
	}
	return s
}
