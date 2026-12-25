package js

import (
	"fmt"
	"strings"
	"testing"
)

// codeLikeRT makes a runtime of opts with script(text), which makes a code-like object holding text
// as its code property, which its toString returns. With callback, a code generation callback
// compiles a code-like object's code, refuses the string "refuse", replaces the string "40" with
// "40+2", throws for a code-like object whose code is "throw", allows a string holding "keep" with no
// source of its own, and leaves other strings and objects alone, logging each call.
func codeLikeRT(t *testing.T, callback bool, opts ...Option) (*Runtime, *[]string) {
	t.Helper()
	r := newRT(t, opts...)
	tmpl := r.NewObjectTemplate()
	tmpl.SetCodeLike()
	proto := must(t)(r.RunString(`({ toString() { return this.code; } })`))
	script, err := r.NewScopedMethod("script", 1, func(c FunctionCall) (Value, error) {
		o, err := tmpl.NewInstance(proto)
		if err != nil {
			return Value{}, err
		}
		return o, o.Set("code", c.Argument(0))
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Set("script", script); err != nil {
		t.Fatal(err)
	}
	log := new([]string)
	if !callback {
		return r, log
	}
	r.SetModifyCodeGenerationFromStringsCallback(func(ctx, src Value, codeLike bool) (ModifyCodeGenerationFromStringsResult, error) {
		kind := "object"
		if src.IsString() {
			kind = src.String()
		}
		*log = append(*log, fmt.Sprintf("%s:%v", kind, codeLike))
		switch {
		case codeLike && src.IsObject():
			code, err := src.Get("code")
			if err != nil {
				return ModifyCodeGenerationFromStringsResult{}, err
			}
			if code.String() == "throw" {
				return ModifyCodeGenerationFromStringsResult{}, r.ThrowTypeError("refused %s", code.String())
			}
			return ModifyCodeGenerationFromStringsResult{CodegenAllowed: true, ModifiedSource: code}, nil
		case kind == "refuse":
			return ModifyCodeGenerationFromStringsResult{}, nil
		case strings.Contains(kind, "keep"):
			return ModifyCodeGenerationFromStringsResult{CodegenAllowed: true}, nil
		case kind == "40":
			s, err := r.ToValue("40+2")
			return ModifyCodeGenerationFromStringsResult{CodegenAllowed: true, ModifiedSource: s}, err
		case src.IsString():
			return ModifyCodeGenerationFromStringsResult{CodegenAllowed: true, ModifiedSource: src}, nil
		}
		return ModifyCodeGenerationFromStringsResult{CodegenAllowed: true}, nil
	})
	return r, log
}

// TestCodeLikeEval: eval, direct and indirect, compiles what the code generation callback gives for
// a code-like object, in the caller's scope for a direct eval, and returns another object; a string
// compiles without asking while code generation is allowed. Each tier.
func TestCodeLikeEval(t *testing.T) {
	for _, tier := range undetectableTiers {
		t.Run(tier.name, func(t *testing.T) {
			r, log := codeLikeRT(t, true, tier.opts...)
			got := must(t)(r.RunString(`[
				eval(script("1 + 2")),
				(0, eval)(script("2 + 2")),
				(function () { let a = 4; return eval(script("a + 1")); })(),
				typeof eval({ toString() { return "1"; } }),
				eval("2 * 3"),
				new Function(script("return 7"))(),
			].join()`)).String()
			if want := "3,4,5,object,6,7"; got != want {
				t.Errorf("got %s, want %s", got, want)
			}
			if got, want := strings.Join(*log, " "), "object:true object:true object:true object:false"; got != want {
				t.Errorf("callback calls %q, want %q", got, want)
			}
			if got := must(t)(r.RunString(`try { eval(script("throw")); } catch (e) { e.message }`)).String(); got != "refused throw" {
				t.Errorf("callback's error: %s", got)
			}
			s := must(t)(r.RunString(`script("1")`))
			o := must(t)(r.RunString(`({})`))
			if !s.IsCodeLike() || o.IsCodeLike() {
				t.Errorf("IsCodeLike: %v %v", s.IsCodeLike(), o.IsCodeLike())
			}
		})
	}
}

// TestCodeLikeNoCallback: with no code generation callback a code-like object is an object to eval,
// as in V8.
func TestCodeLikeNoCallback(t *testing.T) {
	r, _ := codeLikeRT(t, false)
	if got := must(t)(r.RunString(`typeof eval(script("1"))`)).String(); got != "object" {
		t.Errorf("got %s", got)
	}
}

// TestCodeLikeDisallowed: in a context that disallows code generation from strings the callback
// decides for strings too: it refuses with V8's EvalError, replaces a source, or allows it, and it
// is told a Function constructor's source is code-like only when all its arguments are. Allowing without
// a source of its own compiles the string as it is, and leaves an object as it is.
func TestCodeLikeDisallowed(t *testing.T) {
	r, log := codeLikeRT(t, true)
	g := must(t)(r.NewContext(nil))
	if err := r.AllowCodeGenerationFromStrings(g, false); err != nil {
		t.Fatal(err)
	}
	if err := g.Set("script", must(t)(r.RunString(`script`))); err != nil {
		t.Fatal(err)
	}
	run := func(src string) string {
		v, err := r.RunScriptInContext(g, "t.js", src, Value{})
		if err != nil {
			return err.Error()
		}
		return v.String()
	}
	const refused = "EvalError: Code generation from strings disallowed for this context"
	for _, c := range []struct{ src, want, log string }{
		{`eval(script("8"))`, "8", "object:true"},
		{`eval("40")`, "42", "40:false"},
		{`eval("refuse")`, refused, "refuse:false"},
		{`eval("1 + 1")`, "2", "1 + 1:false"},
		{`new Function(script("return 5"))()`, "5", "(function anonymous(\n) {\nreturn 5\n}):true"},
		{`new Function("a", script("return a"))(9)`, "9", "(function anonymous(a\n) {\nreturn a\n}):false"},
		{`eval("/*keep*/ 6")`, "6", "/*keep*/ 6:false"},
		{`new Function("/*keep*/ return 4")()`, "4", "(function anonymous(\n) {\n/*keep*/ return 4\n}):false"},
		{`typeof eval({})`, "object", "object:false"},
	} {
		*log = nil
		if got := run(c.src); !strings.HasPrefix(got, c.want) {
			t.Errorf("%s: got %s, want %s", c.src, got, c.want)
		}
		if got := strings.Join(*log, " "); got != c.log {
			t.Errorf("%s: callback calls %q, want %q", c.src, got, c.log)
		}
	}
}
