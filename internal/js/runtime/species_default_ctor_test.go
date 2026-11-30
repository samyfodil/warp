package runtime

import (
	"errors"
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

// tierStringCase is one {name, src, want} row for runTierStringCases. The completion value is compared as a
// string, so a row can fold several observations into one line: the defects below are only visible as
// "which function ran".
type tierStringCase struct{ name, src, want string }

// runTierStringCases runs each row on bytecode, emulator and native and requires the same string from
// every one. The defects pinned live in host builtins, so the tier sweep is a regression guard.
func runTierStringCases(t *testing.T, cases []tierStringCase) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := compileProgram(t, tc.src)
			run := func(opts ...Option) string {
				v := New(mem.New(1<<24, 1<<18), opts...)
				if err := v.LoadProgram(p); err != nil {
					t.Fatalf("LoadProgram: %v", err)
				}
				if err := v.InstallBuiltins(); err != nil {
					t.Fatalf("InstallBuiltins: %v", err)
				}
				got, err := v.Run()
				if err != nil {
					// *ThrownError's Error() is the bare "uncaught exception" and ToString of an Error object is its
					// cell ref, both useless when a row turns into a spurious throw. Name the throw.
					var thrown *ThrownError
					if errors.As(err, &thrown) && thrown.Value.IsObjectLike() {
						name, _ := v.getMember(thrown.Value.Ref(), "name")
						msg, _ := v.getMember(thrown.Value.Ref(), "message")
						t.Fatalf("run: uncaught %s: %s", v.ToString(name), v.ToString(msg))
					}
					t.Fatalf("run: %v", err)
				}
				return v.ToString(got)
			}
			bc, nat := run(), run(WithNative())
			if bc != tc.want || nat != tc.want {
				t.Fatalf("bytecode=%q native=%q, want %q", bc, nat, tc.want)
			}
		})
	}
}

// A default constructor a species path falls back on must be the realm's intrinsic, by identity, not a
// writable user-visible property:
//
//   - ArraySpeciesCreate (23.1.3.1) takes its "species is plain %Array%, just ArrayCreate" shortcut
//     only against realmC.[[Intrinsics]].[[%Array%]] (step 4.c), not Get(Array.prototype, "constructor"),
//     which is writable: patching it must not make every species equal to Sub skip step 8's
//     Construct(C, «length»). Compared against vm.arrayIntrinsicCtor.
//
//   - SpeciesConstructor(rx, %RegExp%) (7.3.24 step 6, from RegExp.prototype[@@split] and [@@matchAll])
//     gets %RegExp% captured at install time (vm.regexpIntrinsicCtor), not the patchable
//     Get(RegExp.prototype, "constructor").
//
//   - BigInt (21.2.1.1 step 1) has a NewTarget guard, so a @@species of BigInt is a TypeError. BigInt
//     is still a constructor for IsConstructor (21.2.1 permits it as an `extends` value), so
//     markNonConstructor is the wrong tool and the guard lives in the ctor body, as hostSymbolCtor does.
//
// Every row's `want` was checked against node and bun, which agree on all of them.
func TestSpeciesFallsBackToIntrinsicConstructor(t *testing.T) {
	runTierStringCases(t, []tierStringCase{
		// THE BUG: a patched Array.prototype.constructor must not disable the species constructor.
		{"a patched Array.prototype.constructor still runs the species", `
			var calls = 0;
			function Sub(n) { calls++; }
			Sub.prototype = Object.create(Array.prototype);
			Sub[Symbol.species] = Sub;
			Array.prototype.constructor = Sub;
			var r = [1, 2].map(function (x) { return x; });
			calls + "," + (r instanceof Sub);`, "1,true"},
		// THE BUG: @@species is absent on the patched constructor, so the fallback is %RegExp%.
		{"a patched RegExp.prototype.constructor leaves split/matchAll alone", `
			function Fake(p, f) { this.p = p; }
			RegExp.prototype.constructor = Fake;
			"a-b-c".split(/-/).join("|") + "," + [..."aXbX".matchAll(/X/g)].length
				+ "," + "aXbX".replace(/X/g, "#") + "," + "aXb".search(/X/);`, "a|b|c,2,a#b#,1"},
		// THE BUG: BigInt is not [[Construct]]-able, in every shape that reaches it.
		{"BigInt rejects every construct entry", `
			var out = "";
			try { new BigInt(1); out += "no-throw"; } catch (e) { out += e.constructor.name; }
			out += ",";
			try { Reflect.construct(BigInt, [1]); out += "no-throw"; } catch (e) { out += e.constructor.name; }
			out += ",";
			var a = [1, 2, 3];
			a.constructor = { [Symbol.species]: BigInt };
			try { a.map(function (x) { return x; }); out += "no-throw"; } catch (e) { out += e.constructor.name; }
			out += ",";
			var re = /b/;
			re.constructor = { [Symbol.species]: BigInt };
			try { "abc".split(re); out += "no-throw"; } catch (e) { out += e.constructor.name; }
			out;`, "TypeError,TypeError,TypeError,TypeError"},

		{"a genuine @@species is still constructed", `
			var out = "";
			out += ([1, 2].map(function (x) { return x; }) instanceof Array) + ",";
			var S = class extends Array {};
			var s = new S(); s.push(1, 2);
			out += (s.map(function (x) { return x; }) instanceof S) + ",";
			out += (s.filter(function () { return true; }) instanceof S) + ",";
			out += (s.slice(0) instanceof S) + ",";
			var a = [1, 2];
			a.constructor = { [Symbol.species]: Array };
			out += (a.map(function (x) { return x; }) instanceof Array);
			out;`, "true,true,true,true,true"},
		{"a bad species is still the right rejection", `
			var out = "";
			var a = [1, 2]; a.constructor = null;
			try { a.map(function (x) { return x; }); out += "no-throw"; } catch (e) { out += e.constructor.name; }
			out += ",";
			var b = [1, 2]; b.constructor = { [Symbol.species]: 5 };
			try { b.map(function (x) { return x; }); out += "no-throw"; } catch (e) { out += e.constructor.name; }
			out += ",";
			var c = [1, 2]; c.constructor = { [Symbol.species]: null };
			out += (c.map(function (x) { return x; }) instanceof Array);
			out;`, "TypeError,TypeError,true"},
		{"a regexp @@species is still consulted and invoked", `
			var log = "";
			var re = /b/;
			function Holder() {}
			Holder[Symbol.species] = function (p, f) { log += "S"; return new RegExp(p, f); };
			re.constructor = Holder;
			"abc".split(re).join("|") + "," + log;`, "a|c,S"},
		{"plain split/replace/matchAll are untouched", `
			"abc".split(/b/).join("|") + "," + "a1b2".replace(/\d/g, "#") + ","
				+ [..."aXbX".matchAll(/X/g)].length + "," + "abc".split("b").join("|") + ","
				+ (/a/.constructor === RegExp);`, "a|c,a#b#,2,a|c,true"},
		{"BigInt called as a function is unaffected", `
			typeof BigInt(1) + "," + BigInt("12") + "," + BigInt.asIntN(8, 255n) + "," + typeof Object(1n);`,
			"bigint,12,-1,object"},
		// 21.2.1: BigInt "may be used as the value of an extends clause": IsConstructor(BigInt) stays true,
		// and only the super call fails.
		{"BigInt is still usable as an extends clause value", `
			var K = class extends BigInt {};
			var out = typeof K + ",";
			try { new K(); out += "no-throw"; } catch (e) { out += e.constructor.name; }
			out;`, "function,TypeError"},
		{"Symbol's own NewTarget guard is unchanged", `
			var out = typeof Symbol("x") + ",";
			try { new Symbol(); out += "no-throw"; } catch (e) { out += e.constructor.name; }
			out;`, "symbol,TypeError"},
		// RegExp(pattern) returns `pattern` unchanged only when Get(pattern, "constructor") is %RegExp%
		// (22.2.4.1 step 2.b.ii compares against the active function object).
		{"the RegExp() passthrough follows the intrinsic, not the patched property", `
			function Fake() {}
			RegExp.prototype.constructor = Fake;
			var r = /a/;
			(RegExp(r) === r) + "," + RegExp(r).source + "," + (/x/.constructor === Fake);`, "false,a,true"},
		{"the unpatched RegExp() passthrough still returns the same object", `
			var r = /a/;
			(RegExp(r) === r) + "," + (RegExp(r, "g") === r) + "," + (new RegExp(r) === r);`, "true,false,false"},
	})
}
