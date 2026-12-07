package runtime

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// TestFpyKernels runs each case's kernel on the values its lambda makes and checks the answer and the
// receiver's state after against what CPython 3.12.3 made of the same call (fpy_cases_test.go): a
// case flagged A must be answered, D must be declined, ? may be either.
var fpyAddr = regexp.MustCompile(` at 0x[0-9a-fA-F]+`)

func TestFpyKernels(t *testing.T) {
	r, _ := kernelRuntime(t)
	var src strings.Builder
	src.WriteString(fpyPrelude)
	src.WriteString("\nfpy_cases = [\n")
	for _, c := range fpyCases {
		src.WriteString(c.src + ",\n")
	}
	src.WriteString("]\n")
	if err := r.Exec("<fpy>", src.String()); err != nil {
		t.Fatal(err)
	}
	main, err := r.Main()
	if err != nil {
		t.Fatal(err)
	}
	get := func(name string) Value {
		v, err := r.GetAttr(main, name)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	cases, fin := get("fpy_cases"), get("fin")
	fns, err := r.Items(cases)
	if err != nil {
		t.Fatal(err)
	}
	kernels := map[[2]string]string{}
	for _, d := range kbuild.Defs() {
		for _, b := range d.Py {
			kernels[[2]string{b.Holder, b.Name}] = d.Name
		}
	}
	answered := map[string]int{}
	for i, c := range fpyCases {
		name := kernels[[2]string{c.holder, c.name}]
		if name == "" {
			t.Fatalf("no kernel binds %s.%s", c.holder, c.name)
		}
		made, err := r.Call(fns[i], nil, nil, nil)
		if err != nil {
			t.Fatalf("%s: %v", c.src, err)
		}
		args, err := r.Items(made)
		if err != nil {
			t.Fatal(err)
		}
		id, ok := pyKernelIndex(c.holder, c.name)
		if !ok {
			t.Fatalf("%s.%s is no builtin", c.holder, c.name)
		}
		region := []value.Value{{}, Value{Kind: model.KBuiltin, Payload: uint64(id)}}
		for _, a := range args {
			region = append(region, a)
		}
		if c.flag != 'D' || !strings.HasPrefix(c.want, "EXC:") {
			r.checkBuiltin(t, c, fns[i], fin, Value{Kind: model.KBuiltin, Payload: uint64(id)})
		}
		if len(args) > 0 {
			// A collection since the arguments were made may have made the receiver old, which the
			// Go entry remembers (rememberRun), and so does this, for the run to answer.
			r.rememberReceiver(args[0])
		}
		ans, declined, err := kbuild.Run(name, r.m.Bytes(), region, len(args))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if declined {
			if c.flag == 'A' {
				t.Errorf("%s %s: declined, want an answer", name, c.src)
			}
			continue
		}
		answered[name]++
		if c.flag == 'D' {
			t.Errorf("%s %s: answered %v, want a decline", name, c.src, ans)
			continue
		}
		self := None
		if len(args) > 0 {
			self = args[0]
		}
		s, err := r.Call(fin, []Value{ans, self}, nil, nil)
		if err != nil {
			t.Errorf("%s %s: %v", name, c.src, err)
			continue
		}
		got, _ := r.strValue(s)
		got = fpyAddr.ReplaceAllString(got, "")
		if want := fpyAddr.ReplaceAllString(c.want, ""); got != want {
			t.Errorf("%s %s:\n got  %s\n want %s", name, c.src, got, want)
		}
	}
	t.Log(fmt.Sprint(answered))
}

// checkBuiltin runs the Go builtin on fresh values of the case and checks it answers what CPython did,
// or raises where CPython raised.
func (r *Runtime) checkBuiltin(t *testing.T, c fpyCase, mk, fin, callee Value) {
	t.Helper()
	made, err := r.Call(mk, nil, nil, nil)
	if err != nil {
		t.Fatalf("%s: %v", c.src, err)
	}
	args, err := r.Items(made)
	if err != nil {
		t.Fatal(err)
	}
	res, err := r.Call(callee, args, nil, nil)
	if err != nil {
		if !strings.HasPrefix(c.want, "EXC:") {
			t.Errorf("builtin %s.%s %s raised %v, want %s", c.holder, c.name, c.src, err, c.want)
		}
		return
	}
	self := None
	if len(args) > 0 {
		self = args[0]
	}
	s, err := r.Call(fin, []Value{res, self}, nil, nil)
	if err != nil {
		t.Errorf("builtin %s.%s %s: %v", c.holder, c.name, c.src, err)
		return
	}
	got, _ := r.strValue(s)
	if want := fpyAddr.ReplaceAllString(c.want, ""); fpyAddr.ReplaceAllString(got, "") != want {
		t.Errorf("builtin %s.%s %s:\n got  %s\n want %s", c.holder, c.name, c.src, got, want)
	}
}

// TestFpySetClearCounts checks set.clear lets go of one reference to each key, as CPython does: the
// keys outlive the set (a list holds them), so a missing release shows in their counts. (The Go
// builtin leaves its old table, and the keys it holds, to the collector.)
func TestFpySetClearCounts(t *testing.T) {
	r, _ := kernelRuntime(t)
	if err := r.Exec("<fpy>", "ks = [tuple([1, i]) for i in range(3)]\ndef mk():\n    return set(ks)\n"); err != nil {
		t.Fatal(err)
	}
	main, err := r.Main()
	if err != nil {
		t.Fatal(err)
	}
	get := func(name string) Value {
		v, err := r.GetAttr(main, name)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	keys, err := r.Items(get("ks"))
	if err != nil {
		t.Fatal(err)
	}
	counts := func() []uint64 {
		var out []uint64
		for _, k := range keys {
			n, ok := r.refCount(k)
			if !ok {
				t.Fatal("key is not counted")
			}
			out = append(out, n)
		}
		return out
	}
	id, _ := pyKernelIndex("set", "clear")
	s, err := r.Call(get("mk"), nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	r.hold(s)
	before := counts()
	region := []value.Value{{}, Value{Kind: model.KBuiltin, Payload: uint64(id)}, s}
	if _, declined, err := kbuild.Run("PySetClear", r.m.Bytes(), region, 1); err != nil || declined {
		t.Fatalf("PySetClear: declined %v, %v", declined, err)
	}
	after := counts()
	for i := range keys {
		if after[i] != before[i]-1 {
			t.Errorf("key %d: count %d after the kernel, want %d", i, after[i], before[i]-1)
		}
	}
}
