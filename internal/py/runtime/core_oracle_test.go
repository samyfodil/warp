//go:build (amd64 || arm64) && coreoracle

package runtime

import (
	"flag"
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/py/model"
)

// coreOracleHolder limits TestCoreOracle to the builtins of one holder (-oracle.holder math).
var coreOracleHolder = flag.String("oracle.holder", "", "run TestCoreOracle for this holder only")

// oracleAddr is the address a default repr shows, which differs between two fresh objects.
var oracleAddr = regexp.MustCompile(` at 0x[0-9a-fA-F]+`)

// coreModules are the holders that are modules: their functions take no receiver.
var coreModules = map[string]bool{"builtins": true, "math": true}

// coreSelves are the receivers the oracle calls a core method of each holder on, as Python source.
var coreSelves = map[string][]string{
	"list": {"[]", "[1, 2]", "[1, 2, 3, 4]", "list(range(40))", "[None, 'a', (1,)]", "[[1], [2], object()]",
		"(lambda o: [o, o, [o]])(object())"},
}

// coreArgs are the arguments the oracle passes, alone and in pairs.
var coreArgs = []string{"0", "1", "-1", "7", "-100", "True", "None", "'a'", "''", "'abc'", "3.5", "2**70",
	"2**62", "-2**63", "2**63", "[1]", "(1, 2)", "b'x'", "{1: 2}", "_OracleIndex()", "_OracleBadIndex()"}

// coreHolderArgs replace coreArgs for a holder whose methods want other arguments.
var coreHolderArgs = map[string][]string{}

// coreKeyArgs and coreKeyCalls replace and extend the holder's lists for one builtin, by holder and
// name.
var (
	coreKeyArgs  = map[[2]string][]string{}
	coreKeyCalls = map[[2]string][]string{}
)

// coreHolderCalls are argument lists the oracle also passes to every core method of a holder, after
// the receiver: the calls of three arguments and more that pairs of coreArgs do not reach.
var coreHolderCalls = map[string][]string{}

// coreSkipPairs are, by holder and method, substrings of a pair-of-arguments call the oracle does not
// make: calls that no implementation answers in reasonable time (a power of a huge exponent).
var coreSkipPairs = map[[2]string][]string{}

// coreSingleOnly are the builtins of one argument, which the oracle calls with pairs of one second
// argument only.
var coreSingleOnly = map[[2]string]bool{}

// coreOraclePreludeExtra is source other oracle files add to the prelude.
var coreOraclePreludeExtra string

// coreOraclePrelude defines the classes coreArgs makes instances of, and _OracleAbsent, which a
// call passes as an argument a keyword entry leaves absent (a zero kind).
const coreOraclePrelude = `
_OracleAbsent = object()
class _OracleIndex:
    def __index__(self): return 2
class _OracleBadIndex:
    def __index__(self): return 'x'
`

// TestCoreOracle runs each core builtin's Go entry, its machine code (docs/80), and its Go body on
// the same fresh arguments, and wants the same answer, the same exception and the same arguments
// after, by their reprs. Run it with -tags coreoracle.
func TestCoreOracle(t *testing.T) {
	r, _ := kernelRuntime(t)
	main, err := r.Main()
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Exec("<oracle>", coreOraclePrelude+coreOraclePreludeExtra); err != nil {
		t.Fatal(err)
	}
	// fresh evaluates src through one compiled statement: an Exec of each source would keep a code
	// object per call.
	absent, err := r.GetAttr(main, "_OracleAbsent")
	if err != nil {
		t.Fatal(err)
	}
	fresh := func(src string) []Value {
		sv, err := r.newStr("(" + src + ")")
		if err != nil {
			t.Fatal(err)
		}
		if err := r.SetAttr(main, "__oracle_src", sv); err != nil {
			t.Fatal(err)
		}
		if err := r.Exec("<oracle>", "__oracle = eval(__oracle_src)"); err != nil {
			t.Fatalf("%s: %v", src, err)
		}
		v, err := r.GetAttr(main, "__oracle")
		if err != nil {
			t.Fatal(err)
		}
		xs, err := r.Items(v)
		if err != nil {
			t.Fatal(err)
		}
		for i, x := range xs {
			if x == absent {
				xs[i] = Value{}
			}
		}
		return xs
	}
	// outcome calls f with args as the call path passes them to builtin id (valueSelf): a subclass
	// instance's base value for a builtin that does not take the instance itself.
	outcome := func(f func(*Runtime, []Value) (Value, error), id uint64, args []Value) string {
		call := args
		if id != 0 {
			call = r.valueSelf(id, args)
		}
		v, err := f(r, call)
		var s strings.Builder
		if err != nil {
			fmt.Fprintf(&s, "raised %v", err)
		} else {
			fmt.Fprintf(&s, "answered %s", r.repr(v))
		}
		for _, a := range args {
			if a.Kind == 0 {
				s.WriteString(" | absent")
				continue
			}
			fmt.Fprintf(&s, " | %s", r.repr(a))
		}
		return oracleAddr.ReplaceAllString(s.String(), "")
	}
	for key, fns := range coreOracle {
		if *coreOracleHolder != "" && *coreOracleHolder != key[0] {
			continue
		}
		t.Run(key[0]+"."+key[1], func(t *testing.T) {
			selves := coreSelves[key[0]]
			if coreModules[key[0]] {
				selves = []string{""}
			}
			if selves == nil {
				t.Fatalf("no receivers for %s", key[0])
			}
			var id uint64
			if !coreModules[key[0]] {
				if m := fresh(key[0] + "." + key[1] + ","); m[0].Kind == model.KBuiltin {
					id = m[0].Payload
				}
			}
			for _, self := range selves {
				args := coreArgs
				if xs, ok := coreHolderArgs[key[0]]; ok {
					args = xs
				}
				if xs, ok := coreKeyArgs[key]; ok {
					args = xs
				}
				calls := []string{self}
				skip := func(c string) bool {
					for _, sub := range coreSkipPairs[[2]string{key[0], key[1]}] {
						if strings.Contains(c, sub) {
							return true
						}
					}
					return false
				}
				for _, a := range args {
					calls = append(calls, self+", "+a)
					seconds := args
					if coreSingleOnly[key] {
						seconds = args[:1]
					}
					for _, b := range seconds {
						if c := self + ", " + a + ", " + b; !skip(c) {
							calls = append(calls, c)
						}
					}
				}
				for _, c := range coreHolderCalls[key[0]] {
					calls = append(calls, self+", "+c)
				}
				for _, c := range coreKeyCalls[key] {
					calls = append(calls, self+", "+c)
				}
				// Receivers and arguments like type('S', (str,), {})('a') make a class each, a cycle
				// only the collector frees.
				if err := r.Exec("<oracle>", "__import__('gc').collect()"); err != nil {
					t.Fatal(err)
				}
				for _, c := range calls {
					src := strings.TrimPrefix(c, ", ")
					if src == "" {
						src = "()"
					} else {
						src += ","
					}
					mark := len(r.roots)
					got, want := outcome(fns[0], id, fresh(src)), outcome(fns[1], id, fresh(src))
					r.dropRoots(mark)
					if got != want {
						t.Errorf("%s.%s(%s):\n machine code %s\n Go           %s", key[0], key[1], c, got, want)
					}
				}
			}
		})
	}
}
