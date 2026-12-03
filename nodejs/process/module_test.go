package process

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/require"
)

func TestProcessEnvStructure(t *testing.T) {
	vm := newVM(t)

	enable(t, vm)

	if c, err := vm.Get("process"); err != nil || c.IsUndefined() {
		t.Fatal("process not found", err)
	}

	if c, err := vm.RunString("process.env"); !c.IsObject() || err != nil {
		t.Fatal("error accessing process.env")
	}
}

func TestProcessEnvValuesArtificial(t *testing.T) {
	os.Setenv("GOJA_IS_AWESOME", "true")
	defer os.Unsetenv("GOJA_IS_AWESOME")

	vm := newVM(t)

	enable(t, vm)

	jsRes, err := vm.RunString("process.env['GOJA_IS_AWESOME']")

	if err != nil {
		t.Fatalf("Error executing: %s", err)
	}

	if jsRes.String() != "true" {
		t.Fatalf("Error executing: got %s but expected %s", jsRes, "true")
	}
}

// A read answers the variable's value at the time of the read, also after Go changed or removed it
// and after the script assigned or deleted it.
func TestProcessEnvReadsFollowTheEnvironment(t *testing.T) {
	os.Setenv("ZZ_ENV_READS", "one")
	defer os.Unsetenv("ZZ_ENV_READS")
	vm := newVM(t)
	enable(t, vm)
	read := func(want string) {
		t.Helper()
		v, err := vm.RunString("(() => { const r = []; for (let i = 0; i < 3; i++) r.push(String(process.env.ZZ_ENV_READS)); return r.join() })()")
		if err != nil {
			t.Fatal(err)
		}
		if got := v.String(); got != want+","+want+","+want {
			t.Fatalf("got %q, want %q three times", got, want)
		}
	}
	read("one")
	os.Setenv("ZZ_ENV_READS", "two")
	read("two")
	if _, err := vm.RunString("process.env.ZZ_ENV_READS = 3"); err != nil {
		t.Fatal(err)
	}
	read("3")
	os.Unsetenv("ZZ_ENV_READS")
	read("undefined")
	os.Setenv("ZZ_ENV_READS", "3")
	read("3")
	if _, err := vm.RunString("delete process.env.ZZ_ENV_READS"); err != nil {
		t.Fatal(err)
	}
	read("undefined")
}

func TestProcessEnvValuesBrackets(t *testing.T) {
	vm := newVM(t)

	enable(t, vm)

	for _, e := range os.Environ() {
		// A Windows variable may begin with "=" (the working directory of each drive, "=C:").
		i := strings.Index(e[1:], "=") + 1
		envKeyValue := []string{e[:i], e[i+1:]}
		jsExpr := fmt.Sprintf("process.env['%s']", envKeyValue[0])

		jsRes, err := vm.RunString(jsExpr)

		if err != nil {
			t.Fatalf("Error executing %s: %s", jsExpr, err)
		}

		if jsRes.String() != envKeyValue[1] {
			t.Fatalf("Error executing %s: got %s but expected %s", jsExpr, jsRes, envKeyValue[1])
		}
	}
}

func enable(t *testing.T, vm *js.Runtime) {
	t.Helper()
	if _, err := new(require.Registry).Enable(vm); err != nil {
		t.Fatal(err)
	}
	if err := Enable(vm); err != nil {
		t.Fatal(err)
	}
}

func newVM(t *testing.T) *js.Runtime {
	t.Helper()
	vm, err := js.New(js.WithHost(hostos.Real()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(vm.Close)
	return vm
}

// The members added over goja_nodejs's process (env only): values from the Go process, and
// nextTick running its callback after the current script, as a job.
func TestProcessExtras(t *testing.T) {
	vm := newVM(t)
	enable(t, vm)
	if _, err := vm.RunString(`
	function eq(a, b, m) { if (a !== b) throw new Error(m + ": got " + a + ", want " + b); }
	eq(Array.isArray(process.argv), true, "argv");
	eq(typeof process.platform, "string", "platform");
	eq(typeof process.arch, "string", "arch");
	eq(typeof process.pid, "number", "pid");
	eq(process.uptime() >= 0, true, "uptime");
	const t = process.hrtime();
	eq(t.length, 2, "hrtime");
	const d = process.hrtime(t);
	eq(d[0] >= 0 && d[1] >= 0, true, "hrtime(prev)");
	eq(typeof process.hrtime.bigint(), "bigint", "hrtime.bigint");
	var order = [];
	process.nextTick((a, b) => order.push("tick:" + a + b), 1, 2);
	order.push("sync");
	`); err != nil {
		t.Fatal(err)
	}
	v, err := vm.RunString(`order.join()`)
	if err != nil {
		t.Fatal(err)
	}
	if v.String() != "sync,tick:12" {
		t.Fatalf("nextTick order: %q", v.String())
	}
	// node's cwd is getcwd's: the physical path, where os.Getwd may answer $PWD through a link.
	wd, _ := os.Getwd()
	if real, err := filepath.EvalSymlinks(wd); err == nil {
		wd = real
	}
	if v, _ := vm.RunString(`process.cwd()`); v.String() != wd {
		t.Fatalf("cwd: %q, want %q", v.String(), wd)
	}
	if v, _ := vm.RunString(`[process.platform, process.arch].join("/")`); !strings.Contains(v.String(), "/") || v.String() == "/" {
		t.Fatalf("platform/arch: %q", v.String())
	}
}

// TestProcessGlobalAccessor: process is node's accessor on globalThis: non-enumerable and configurable,
// its get and set JavaScript methods (named get and set, of lengths 0 and 1, with no prototype, not
// constructors), and an assignment replaces what a read gives.
func TestProcessGlobalAccessor(t *testing.T) {
	vm := newVM(t)
	enable(t, vm)
	if _, err := vm.RunString(`
	function eq(a, b, m) { if (a !== b) throw new Error(m + ": got " + a + ", want " + b); }
	const d = Object.getOwnPropertyDescriptor(globalThis, "process");
	eq(d.enumerable, false, "enumerable");
	eq(d.configurable, true, "configurable");
	eq(d.get.name + d.get.length + d.set.name + d.set.length, "get0set1", "names and lengths");
	eq("prototype" in d.get || "prototype" in d.set, false, "prototype");
	let threw = false;
	try { new d.get(); } catch (e) { threw = e instanceof TypeError; }
	eq(threw, true, "new get");
	eq(Function.prototype.toString.call(d.get), "function get() { [native code] }", "a native get");
	const p = process;
	process = 5;
	eq(globalThis.process, 5, "set");
	globalThis.process = p;
	eq(process, p, "set back");
	`); err != nil {
		t.Fatal(err)
	}
}
