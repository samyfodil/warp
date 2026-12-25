package js

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"testing"
)

func TestToPrimitive(t *testing.T) {
	r := newRT(t)
	must(t)(r.RunString(`var log = [];`))
	cases := []struct{ src, want string }{
		{`({ valueOf() { log.push("valueOf"); return {}; }, toString() { log.push("toString"); return "s"; } })`, `string s valueOf,toString`},
		{`({ valueOf() { log.push("valueOf"); return 4; }, toString() { log.push("toString"); return "s"; } })`, `number 4 valueOf`},
		{`({ [Symbol.toPrimitive](h) { log.push(h); return "p"; }, valueOf() { log.push("valueOf"); return 1; } })`, `string p default`},
		{`({ valueOf() { log.push("valueOf"); return 10n; } })`, `bigint 10 valueOf`},
		{`new Date(0)`, `string ` + must(t)(r.RunString(`String(new Date(0))`)).String() + ` `},
		{`Object(3)`, `number 3 `},
		{`Object("w")`, `string w `},
	}
	for _, c := range cases {
		must(t)(r.RunString(`log.length = 0`))
		p, err := r.ToPrimitive(must(t)(r.RunString(c.src)))
		if err != nil {
			t.Fatalf("%s: %v", c.src, err)
		}
		if got := p.TypeOf() + " " + p.String() + " " + must(t)(r.RunString(`log.join()`)).String(); got != c.want {
			t.Errorf("ToPrimitive(%s) = %q, want %q", c.src, got, c.want)
		}
	}

	for _, src := range []string{`5`, `"x"`, `7n`, `true`, `null`, `undefined`, `Symbol("s")`} {
		v := must(t)(r.RunString(src))
		p, err := r.ToPrimitive(v)
		if err != nil || !p.StrictEquals(v) {
			t.Errorf("ToPrimitive(%s) = %v, %v: a primitive must come back as it is", src, p, err)
		}
	}
	if p, err := r.ToPrimitive(Value{}); err != nil || !p.IsUndefined() {
		t.Errorf("ToPrimitive(Value{}) = %v, %v", p, err)
	}

	throws := map[string]string{
		`({ valueOf() { throw new RangeError("vo"); }, toString() { return "s"; } })`: "RangeError: vo",
		`({ valueOf() { return {}; }, toString() { throw new Error("ts"); } })`:       "Error: ts",
		`({ [Symbol.toPrimitive]() { throw new SyntaxError("tp"); } })`:               "SyntaxError: tp",
		`({ get [Symbol.toPrimitive]() { throw new EvalError("get"); } })`:            "EvalError: get",
		`({ [Symbol.toPrimitive]() { return {}; } })`:                                 "TypeError: Cannot convert object to primitive value",
		`({ valueOf: null, toString: null })`:                                         "TypeError: Cannot convert object to primitive value",
		`({ [Symbol.toPrimitive]: 1 })`:                                               "TypeError: number 1 is not a function",
		`({ [Symbol.toPrimitive]: "x" })`:                                             `TypeError: string "x" is not a function`,
		`({ [Symbol.toPrimitive]: {} })`:                                              "TypeError: object is not a function",
	}
	for src, want := range throws {
		_, err := r.ToPrimitive(must(t)(r.RunString(src)))
		var ex *Exception
		if !errors.As(err, &ex) || !strings.HasPrefix(ex.Message(), want) {
			t.Errorf("ToPrimitive(%s) = %v, want a throw of %q", src, err, want)
		}
	}
	if got := must(t)(r.RunString(`1 + 1`)).String(); got != "2" {
		t.Fatalf("the runtime is unusable after the throws: %s", got)
	}
}

// A Symbol.toPrimitive that is no function throws V8's TypeError for the call, naming the value.
func TestToPrimitiveNotCallable(t *testing.T) {
	r := newRT(t)
	got := must(t)(r.RunString(`(() => {
		const out = [];
		const tryit = (f) => { try { f(); } catch (e) { out.push(e.message); } };
		for (const p of [1, "x", {}, true]) {
			const o = { [Symbol.toPrimitive]: p };
			tryit(() => o + 1);
			tryit(() => o - 1);
			tryit(() => String(o));
			tryit(() => Number(o));
			tryit(() => o < 1);
		}
		return out.join("|");
	})()`)).String()
	var want []string
	for _, w := range []string{"number 1", `string "x"`, "object", "boolean true"} {
		for range 5 {
			want = append(want, w+" is not a function")
		}
	}
	if got != strings.Join(want, "|") {
		t.Fatalf("got %s", got)
	}
}

func TestToNumeric(t *testing.T) {
	r := newRT(t)
	must(t)(r.RunString(`var log = [];`))
	cases := []struct{ src, want string }{
		{`({ valueOf() { log.push("valueOf"); return 10n; }, toString() { log.push("toString"); return "1"; } })`, `bigint 10 valueOf`},
		{`({ valueOf() { log.push("valueOf"); return {}; }, toString() { log.push("toString"); return "12"; } })`, `number 12 valueOf,toString`},
		{`({ [Symbol.toPrimitive](h) { log.push(h); return "3"; } })`, `number 3 number`},
		{`({ toString() { log.push("toString"); return "4n"; } })`, `number NaN toString`},
		{`new Date(5)`, `number 5 `},
		{`Object(8n)`, `bigint 8 `},
		{`"12"`, `number 12 `},
		{`""`, `number 0 `},
		{`true`, `number 1 `},
		{`null`, `number 0 `},
		{`undefined`, `number NaN `},
	}
	for _, c := range cases {
		must(t)(r.RunString(`log.length = 0`))
		n, err := r.ToNumeric(must(t)(r.RunString(c.src)))
		if err != nil {
			t.Fatalf("%s: %v", c.src, err)
		}
		if got := n.TypeOf() + " " + n.String() + " " + must(t)(r.RunString(`log.join()`)).String(); got != c.want {
			t.Errorf("ToNumeric(%s) = %q, want %q", c.src, got, c.want)
		}
	}

	for _, src := range []string{`5`, `-0`, `NaN`, `123456789012345678901234567890n`} {
		v := must(t)(r.RunString(src))
		n, err := r.ToNumeric(v)
		if err != nil || !n.SameAs(v) {
			t.Errorf("ToNumeric(%s) = %v, %v: a Number or a BigInt must come back as it is", src, n, err)
		}
	}
	n, err := r.ToNumeric(Value{})
	if f, _ := n.ToNumber(); err != nil || !n.IsNumber() || !math.IsNaN(f) {
		t.Errorf("ToNumeric(Value{}) = %v, %v, want NaN", n, err)
	}

	throws := map[string]string{
		`Symbol("s")`:                                                           "TypeError: Cannot convert a Symbol value to a number",
		`({ valueOf() { return Symbol(); } })`:                                  "TypeError: Cannot convert a Symbol value to a number",
		`({ valueOf() { throw new RangeError("vo"); } })`:                       "RangeError: vo",
		`({ valueOf() { return {}; }, toString() { throw new Error("ts"); } })`: "Error: ts",
		`({ [Symbol.toPrimitive]() { return []; } })`:                           "TypeError: Cannot convert object to primitive value",
	}
	for src, want := range throws {
		_, err := r.ToNumeric(must(t)(r.RunString(src)))
		var ex *Exception
		if !errors.As(err, &ex) || !strings.HasPrefix(ex.Message(), want) {
			t.Errorf("ToNumeric(%s) = %v, want a throw of %q", src, err, want)
		}
	}
}

func TestToPrimitiveForeignValue(t *testing.T) {
	r, other := newRT(t), newRT(t)
	o := must(t)(other.RunString(`({})`))
	if _, err := r.ToPrimitive(o); !errors.Is(err, ErrForeignValue) {
		t.Errorf("ToPrimitive of another Runtime's value: %v", err)
	}
	if _, err := r.ToNumeric(o); !errors.Is(err, ErrForeignValue) {
		t.Errorf("ToNumeric of another Runtime's value: %v", err)
	}
}

func TestToInt32(t *testing.T) {
	r := newRT(t)
	cases := map[string]int32{
		`5.9`: 5, `-5.9`: -5, `2147483648`: -2147483648, `4294967297`: 1, `-1e21`: 559939584, `1e300`: 0,
		`NaN`: 0, `Infinity`: 0, `undefined`: 0, `null`: 0, `true`: 1, `"12"`: 12, `" 0x10 "`: 16, `"x"`: 0,
		`({ valueOf() { return 7.5; } })`: 7, `[3]`: 3,
	}
	for src, want := range cases {
		n, err := must(t)(r.RunString(src)).ToInt32()
		if err != nil || n != want {
			t.Errorf("ToInt32(%s) = %d, %v, want %d", src, n, err, want)
		}
	}
	if n, err := (Value{}).ToInt32(); err != nil || n != 0 {
		t.Errorf("ToInt32(Value{}) = %d, %v", n, err)
	}
	throws := map[string]string{
		`1n`:       "TypeError: Cannot convert a BigInt value to a number",
		`Symbol()`: "TypeError: Cannot convert a Symbol value to a number",
		`({ valueOf() { throw new RangeError("vo"); } })`: "RangeError: vo",
	}
	for src, want := range throws {
		_, err := must(t)(r.RunString(src)).ToInt32()
		var ex *Exception
		if !errors.As(err, &ex) || !strings.HasPrefix(ex.Message(), want) {
			t.Errorf("ToInt32(%s) = %v, want a throw of %q", src, err, want)
		}
	}
}

// LessThan, GreaterThan, LessThanOrEqual and GreaterThanOrEqual answer as JS's <, >, <= and >= do on
// the same operands, converting them in the same order with the same hint.
func TestRelational(t *testing.T) {
	r := newRT(t)
	must(t)(r.RunString(`var log = [];
		var obj = (n, v) => ({ valueOf() { log.push(n + ".valueOf"); return v; }, toString() { log.push(n + ".toString"); return "z"; } });
		var hint = (n, v) => ({ [Symbol.toPrimitive](h) { log.push(n + ":" + h); return v; } });`))
	operands := []string{
		`1`, `2`, `NaN`, `-0`, `Infinity`, `"10"`, `"9"`, `"a"`, `"b"`, `"\u{1F600}"`, `"￿"`, `""`, `1n`, `10n`,
		`"x"`, `null`, `undefined`, `true`, `obj("a", 3)`, `obj("b", "5")`, `hint("h", 2)`, `new Date(5)`, `[2]`,
	}
	for _, a := range operands {
		for _, b := range operands {
			for _, op := range []string{"<", ">", "<=", ">="} {
				must(t)(r.RunString(`log.length = 0`))
				want := must(t)(r.RunString(`String(` + a + ` ` + op + ` ` + b + `) + " " + log.join()`)).String()
				must(t)(r.RunString(`log.length = 0`))
				x, y := must(t)(r.RunString(a)), must(t)(r.RunString(b))
				must(t)(r.RunString(`log.length = 0`))
				f := map[string]func(a, b Value) (bool, error){
					"<": r.LessThan, ">": r.GreaterThan, "<=": r.LessThanOrEqual, ">=": r.GreaterThanOrEqual,
				}[op]
				got, err := f(x, y)
				if err != nil {
					t.Fatalf("%s %s %s: %v", a, op, b, err)
				}
				if g := fmt.Sprint(got) + " " + must(t)(r.RunString(`log.join()`)).String(); g != want {
					t.Errorf("%s %s %s = %q, want %q", a, op, b, g, want)
				}
			}
		}
	}
	for _, src := range []string{`Symbol("s")`, `({ valueOf() { throw new RangeError("v"); } })`} {
		if _, err := r.LessThan(r.Number(1), must(t)(r.RunString(src))); err == nil {
			t.Errorf("1 < %s did not throw", src)
		}
		if _, err := r.GreaterThanOrEqual(r.Number(1), must(t)(r.RunString(src))); err == nil {
			t.Errorf("1 >= %s did not throw", src)
		}
	}
}
