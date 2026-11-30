//go:build arm64 || amd64

package runtime

import (
	"fmt"
	"math/rand"
	"os"
	"strconv"
	"strings"
	"testing"
)

// tierFuzz builds random functions of numeric code for TestTierFuzz: locals living across nested
// loops and branches (loop phis), int32 arithmetic at its overflow edges, -0, NaN, doubles, shifts,
// small callees, and now and then a string, undefined or a throw, so a tier that keeps numbers in
// registers and speculates on their kinds must deoptimize or fall back to stay right. Some programs
// also see BigInts (most operators then throw) and objects whose valueOf calls are counted, and
// evaluate expressions for their effects only.
type tierFuzz struct {
	r       *rand.Rand
	strs    bool // the function may see strings, BigInts and objects: assignments are capped
	nvars   int
	depth   int
	loopVar int
}

var fuzzLits = []string{"0", "1", "2", "3", "-1", "7", "31", "32", "255", "65535", "65536", "46341",
	"2147483647", "-2147483648", "2147483648", "4294967295", "0.5", "-0.5", "1.5", "1e9", "-0", "NaN"}

func (g *tierFuzz) pick(xs []string) string { return xs[g.r.Intn(len(xs))] }

// leaf is a local, a parameter, a loop counter or a literal.
func (g *tierFuzz) leaf() string {
	switch n := g.r.Intn(10); {
	case n < 5:
		return "v" + strconv.Itoa(g.r.Intn(g.nvars))
	case n < 7:
		return g.pick([]string{"a", "b", "c"})
	case n < 8 && g.loopVar > 0:
		return "i" + strconv.Itoa(g.r.Intn(g.loopVar))
	default:
		return g.pick(fuzzLits)
	}
}

func (g *tierFuzz) expr(d int) string {
	if d <= 0 || g.r.Intn(4) == 0 {
		return g.leaf()
	}
	switch g.r.Intn(12) {
	case 0, 1, 2:
		return "(" + g.expr(d-1) + " " + g.pick([]string{"+", "-", "*", "+", "-"}) + " " + g.expr(d-1) + ")"
	case 3:
		return "(" + g.expr(d-1) + " " + g.pick([]string{"/", "%"}) + " " + g.expr(d-1) + ")"
	case 4, 5:
		return "(" + g.expr(d-1) + " " + g.pick([]string{"|", "&", "^", "<<", ">>", ">>>"}) + " " + g.expr(d-1) + ")"
	case 6:
		return "(" + g.pick([]string{"-", "~", "+", "!"}) + " " + g.expr(d-1) + ")"
	case 7:
		return "(" + g.cond(d-1) + " ? " + g.expr(d-1) + " : " + g.expr(d-1) + ")"
	case 8:
		return g.pick([]string{"h1", "h2", "h3"}) + "(" + g.expr(d-1) + ", " + g.expr(d-1) + ")"
	case 9:
		return "Math." + g.pick([]string{"imul", "max", "min"}) + "(" + g.expr(d-1) + ", " + g.expr(d-1) + ")"
	case 10:
		return "(" + g.expr(d-1) + " | 0)"
	default:
		return "(" + g.expr(d-1) + " >>> 0)"
	}
}

func (g *tierFuzz) cond(d int) string {
	if d > 0 && g.r.Intn(4) == 0 {
		return "(" + g.cond(d-1) + " " + g.pick([]string{"&&", "||"}) + " " + g.cond(d-1) + ")"
	}
	return "(" + g.expr(d) + " " + g.pick([]string{"<", "<=", ">", ">=", "==", "!=", "===", "!=="}) + " " + g.expr(d) + ")"
}

func (g *tierFuzz) assign(ind string) string {
	v := "v" + strconv.Itoa(g.r.Intn(g.nvars))
	var rhs string
	switch g.r.Intn(10) {
	case 0:
		return ind + v + g.pick([]string{"++", "--"}) + ";\n"
	case 8:
		return ind + g.expr(2) + ";\n"
	case 9:
		rhs = g.cond(1)
	case 1:
		rhs = v + " " + g.pick([]string{"+", "-", "*", "|", "^", "<<", ">>>"}) + " " + g.expr(2)
	default:
		rhs = g.expr(3)
	}
	if g.strs {
		rhs = "cap(" + rhs + ")"
	}
	return ind + v + " = " + rhs + ";\n"
}

func (g *tierFuzz) stmts(ind string, n int) string {
	var b strings.Builder
	for range n {
		b.WriteString(g.stmt(ind))
	}
	return b.String()
}

func (g *tierFuzz) stmt(ind string) string {
	if g.depth >= 3 {
		return g.assign(ind)
	}
	g.depth++
	defer func() { g.depth-- }()
	switch g.r.Intn(14) {
	case 0, 1:
		return ind + "if " + g.cond(2) + " {\n" + g.stmts(ind+"  ", 1+g.r.Intn(3)) + ind + "} else {\n" + g.stmts(ind+"  ", 1+g.r.Intn(2)) + ind + "}\n"
	case 2, 3:
		i := "i" + strconv.Itoa(g.loopVar)
		g.loopVar++
		body := g.stmts(ind+"  ", 1+g.r.Intn(4))
		if g.r.Intn(4) == 0 {
			body += ind + "  if " + g.cond(1) + " " + g.pick([]string{"break", "continue"}) + ";\n"
		}
		g.loopVar--
		return ind + "for (var " + i + " = 0; " + i + " < " + strconv.Itoa(1+g.r.Intn(12)) + "; " + i + "++) {\n" + body + ind + "}\n"
	case 4:
		return ind + "try {\n" + g.stmts(ind+"  ", 1+g.r.Intn(2)) + ind + "  if " + g.cond(1) + " throw v" + strconv.Itoa(g.r.Intn(g.nvars)) + ";\n" +
			ind + "} catch (e) {\n" + ind + "  v" + strconv.Itoa(g.r.Intn(g.nvars)) + " = e;\n" + ind + "}\n"
	default:
		return g.assign(ind)
	}
}

// fn is one random function f<k>(a, b, c) returning its locals, -0 told apart.
func (g *tierFuzz) fn(k int) string {
	g.nvars = 3 + g.r.Intn(4)
	if g.r.Intn(4) == 0 {
		g.nvars = 8 + g.r.Intn(7) // more live values than registers
	}
	var b strings.Builder
	fmt.Fprintf(&b, "function f%d(a, b, c) {\n", k)
	for v := range g.nvars {
		fmt.Fprintf(&b, "  var v%d = %s;\n", v, g.pick([]string{"0", "1", "a", "b", "c", "-1", "2147483647", "0.5"}))
	}
	b.WriteString(g.stmts("  ", 3+g.r.Intn(5)))
	b.WriteString("  return fmt(v0)")
	for v := 1; v < g.nvars; v++ {
		fmt.Fprintf(&b, " + \",\" + fmt(v%d)", v)
	}
	b.WriteString(";\n}\n")
	return b.String()
}

const tierFuzzPrelude = `function fmt(x) { return Object.is(x, -0) ? "-0" : typeof x === "string" ? JSON.stringify(x) : String(x); }
function cap(x) { return typeof x === "string" && x.length > 40 ? x.slice(0, 40) : typeof x === "bigint" ? x % 18446744073709551616n : x; }
var VO = 0;
function vo(n) { return { valueOf: function () { VO++; return n; } }; }
function h1(x, y) { return (x + y) | 0; }
function h2(x, y) { return x * y; }
function h3(x, y) { return x > y ? x - y : y - x; }
`

// program is one fuzz case: three functions, each run hot over argument sets that start as small
// int32s and turn into doubles, int32 edges and (sometimes) strings or undefined.
func (g *tierFuzz) program() string {
	g.strs = g.r.Intn(5) == 0
	var b strings.Builder
	b.WriteString(tierFuzzPrelude)
	for k := range 3 {
		b.WriteString(g.fn(k))
	}
	args := []string{"1, 2, 3", "5, -7, 11", "0, 0, 0", "2147483647, 1, -2147483648", "0.5, -1.5, 3", "-0, 0, NaN", "65536, 65536, 46341"}
	if g.strs {
		args = append(args, `"3", "x", 2`, "undefined, 1, null", "1n, 2n, -3n", "vo(3), vo(-0.5), 7", "vo(2147483647), 1, vo(-0)")
	}
	b.WriteString("var args = [" + "[" + strings.Join(args, "], [") + "]];\n")
	b.WriteString(`for (var k = 0; k < 3; k++) {
  var f = [f0, f1, f2][k];
  for (var w = 0; w < 30; w++) f(w & 3, w, -w);
  for (var j = 0; j < args.length; j++) {
    try { print(k, j, f(args[j][0], args[j][1], args[j][2]), VO); } catch (e) { print(k, j, "threw", typeof e === "object" ? e.constructor.name : fmt(e), VO); }
  }
}
`)
	return b.String()
}

// TestTierFuzz runs random numeric programs (tierFuzz) on every tierdiff leg and compares each with
// the bytecode tier. ZZ_TIERFUZZ_N sets how many (default 150), ZZ_TIERFUZZ_SEED the seed; a
// diverging program is printed whole.
func TestTierFuzz(t *testing.T) {
	n, seed := 150, int64(0x7a1e5)
	if v, err := strconv.Atoi(os.Getenv("ZZ_TIERFUZZ_N")); err == nil {
		n = v
	}
	if v, err := strconv.ParseInt(os.Getenv("ZZ_TIERFUZZ_SEED"), 0, 64); err == nil {
		seed = v
	}
	g := &tierFuzz{r: rand.New(rand.NewSource(seed))}
	fails := 0
	for i := range n {
		src := g.program()
		art := compileProgram(t, tierDiffPrelude+src)
		ref := runTierLeg(t, art, tierLeg{name: "bytecode"})
		stress := i%10 == 0
		for _, leg := range tierDiffLegs() {
			if leg.stress && !stress {
				continue
			}
			if got := runTierLeg(t, art, leg); got != ref {
				t.Errorf("case %d (seed %#x) %s vs bytecode: %s\n%s", i, seed, leg.name, lineDiff(ref, got), src)
				fails++
				break
			}
		}
		if fails >= 3 {
			t.Fatalf("stopping after %d diverging cases", fails)
		}
	}
}
