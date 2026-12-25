package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

// TestInstallOrderStable: built-ins installed from a map (constants, getters, a host object's
// methods) take their keys in the same order in every process: V8's for a builtin, sorted for a
// host object.
func TestInstallOrderStable(t *testing.T) {
	vm := New(mem.New(64<<20, 1<<18))
	if err := vm.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	if err := vm.DefineHostObject("host", map[string]HostFunc{"d": hostNoop, "a": hostNoop, "c": hostNoop, "b": hostNoop, "e": hostNoop}); err != nil {
		t.Fatal(err)
	}
	for src, want := range map[string]string{
		"Object.getOwnPropertyNames(Math).filter(k => typeof Math[k] === 'number').join()":                                                    "E,LN10,LN2,LOG10E,LOG2E,PI,SQRT1_2,SQRT2",
		"Object.getOwnPropertyNames(Intl.Locale.prototype).filter(k => Object.getOwnPropertyDescriptor(Intl.Locale.prototype, k).get).join()": "language,script,region,baseName,calendar,caseFirst,collation,firstDayOfWeek,hourCycle,numeric,numberingSystem,variants",
		"Object.keys(host).join()": "a,b,c,d,e",
	} {
		v, err := vm.EvalScript(src)
		if err != nil {
			t.Fatal(err)
		}
		if got := vm.toString(v); got != want {
			t.Errorf("%s = %s, want %s", src, got, want)
		}
	}
}
