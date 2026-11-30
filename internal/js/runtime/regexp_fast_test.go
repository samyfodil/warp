//go:build amd64

package runtime

import (
	"errors"
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

// The pristine-RegExp fast paths (regexp_fast.go) and their refusals, on every tier.
//
// Each row runs on bytecode, emulator, native and native under GC stress, in a fresh VM per run, and
// The expectations are what the spec path gives and equal node's, except "flags getter": node reads
// `flags` once, the current spec (ES2024: @@replace and @@match read Get(rx, "flags")) reads it per call.
//
// fast says what the pristine check must answer during the row, observed through ZZRegExpFastHook
// on the native run:
//
//	reFastMust   at least one pristine hit -- the row exercises a fast path, so a pass is not vacuous;
//	reFastNever  no hit for any check that needs a probe in forbid -- the row modifies what that
//	             probe guards (a patched exec, an overridden flag getter, a species getter) or the
//	             receiver itself (allProbes: a subclass, an own property, a frozen regexp, a
//	             swapped prototype), and the protocol must run as written. A check that needs none
//	             of them may still hit: the spec path's own RegExpExec on a pristine splitter;
//	reFastAny    either (the row mixes both, or the refusal happens past the pristine check).
const (
	reFastAny = iota
	reFastMust
	reFastNever
)

// allProbes forbids a hit for every check.
const allProbes = 1<<reGuardCount - 1

type reFastRow struct {
	name, src, want string
	fast            int
	forbid          uint32
}

func runReFastRow(t *testing.T, tc reFastRow) {
	t.Helper()
	p := compileProgram(t, tc.src)
	run := func(stress bool, opts ...Option) string {
		m := mem.New(1<<24, 1<<18)
		if stress {
			m.SetGCStress(true)
		}
		v := New(m, opts...)
		if err := v.LoadProgram(p); err != nil {
			t.Fatalf("LoadProgram: %v", err)
		}
		if err := v.InstallBuiltins(); err != nil {
			t.Fatalf("InstallBuiltins: %v", err)
		}
		got, err := v.Run()
		if err != nil {
			var thrown *ThrownError
			if errors.As(err, &thrown) && thrown.Value.IsObjectLike() {
				msg, _ := v.getMember(thrown.Value.Ref(), "message")
				t.Fatalf("run: uncaught %s", v.ToString(msg))
			}
			t.Fatalf("run: %v", err)
		}
		return v.ToString(got)
	}
	hits, refusals, violations := 0, 0, 0
	bc := run(false)
	ZZRegExpFastHook = func(need uint32, ok bool) {
		if ok {
			hits++
			if need&tc.forbid != 0 {
				violations++
			}
		} else {
			refusals++
		}
	}
	nat := run(false, WithNative())
	ZZRegExpFastHook = nil
	gc := run(true, WithNative())
	if bc != tc.want || nat != tc.want || gc != tc.want {
		t.Fatalf("bytecode=%q native=%q native+gcstress=%q, want %q", bc, nat, gc, tc.want)
	}
	switch tc.fast {
	case reFastMust:
		if hits == 0 {
			t.Fatalf("no pristine hit (%d refusals): the row never reached a fast path", refusals)
		}
	case reFastNever:
		if violations != 0 {
			t.Fatalf("%d pristine hits needing a forbidden probe: a fast path ran where the protocol is modified", violations)
		}
	}
}

func TestRegExpFastPaths(t *testing.T) {
	for _, tc := range []reFastRow{
		{"split literal", "(function(){ return JSON.stringify(\"alpha,beta,,gamma,\".split(/,/)); })()", "[\"alpha\",\"beta\",\"\",\"gamma\",\"\"]", reFastMust, 0},
		{"split limit", "(function(){ return JSON.stringify(\"a,b,c,d\".split(/,/, 2)); })()", "[\"a\",\"b\"]", reFastMust, 0},
		{"split limit 0", "(function(){ return JSON.stringify(\"a,b\".split(/,/, 0)); })()", "[]", reFastMust, 0},
		{"split captures", "(function(){ return JSON.stringify(\"a1b22c\".split(/(\\d)(x)?/)); })()", "[\"a\",\"1\",null,\"b\",\"2\",null,\"\",\"2\",null,\"c\"]", reFastMust, 0},
		{"split empty regexp", "(function(){ return JSON.stringify(\"abc\".split(/(?:)/)); })()", "[\"a\",\"b\",\"c\"]", reFastMust, 0},
		{"split empty subject", "(function(){ return JSON.stringify([\"\".split(/x/), \"\".split(/x*/)]); })()", "[[\"\"],[]]", reFastMust, 0},
		{"split empty match at p", "(function(){ return JSON.stringify(\"abc\".split(/b*/)); })()", "[\"a\",\"c\"]", reFastMust, 0},
		{"split unicode empty", "(function(){ return JSON.stringify(\"\\ud83d\\ude00x\".split(/(?:)/u).length + \",\" + \"\\ud83d\\ude00x\".split(/(?:)/).length); })()", "\"2,3\"", reFastMust, 0},
		{"split alternation", "(function(){ return JSON.stringify(\"acatbdogcbirdd\".split(/cat|dog|bird/)); })()", "[\"a\",\"b\",\"c\",\"d\"]", reFastMust, 0},
		{"split leaves lastIndex", "(function(){ var r=/,/g; r.lastIndex=3; \"a,b\".split(r); return String(r.lastIndex); })()", "3", reFastMust, 0},
		{"replace g literal", "(function(){ return \"banana banana\".replace(/a/g, \"o\"); })()", "bonono bonono", reFastMust, 0},
		{"replace g dollar", "(function(){ return \"a.b.c\".replace(/\\./g, \"[$&|$`|$'|$$|$1]\"); })()", "a[.|a|b.c|$|$1]b[.|a.b|c|$|$1]c", reFastMust, 0},
		{"replace once", "(function(){ return \"banana\".replace(/an/, \"AN\"); })()", "bANana", reFastMust, 0},
		{"replace captures", "(function(){ return \"john smith\".replace(/(\\w+)\\s(\\w+)/, \"$2, $1\"); })()", "smith, john", reFastMust, 0},
		{"replace named", "(function(){ return \"2020-10\".replace(/(?<y>\\d+)-(?<m>\\d+)/, \"$<m>/$<y>\"); })()", "10/2020", reFastMust, 0},
		{"replace fn", "(function(){ return \"a1b2\".replace(/\\d/g, function(m, i, s){ return \"<\"+m+i+s.length+\">\"; }); })()", "a<114>b<234>", reFastMust, 0},
		{"replace empty g", "(function(){ return \"abc\".replace(/x*/g, \"-\") + \"|\" + \"\\ud83d\\ude00\".replace(/(?:)/gu, \"-\").length; })()", "-a-b-c-|4", reFastMust, 0},
		{"replace no match is S", "(function(){ return \"abc\".replace(/z/g, \"-\"); })()", "abc", reFastMust, 0},
		{"replace lastIndex g", "(function(){ var r=/a/g; r.lastIndex=7; var s=\"aXa\".replace(r, function(){ return String(r.lastIndex); }); return s + \"|\" + r.lastIndex; })()", "0X0|0", reFastMust, 0},
		{"replace sticky", "(function(){ var r=/a/y; r.lastIndex=1; var s=\"aab\".replace(r,\"x\"); var t=r.lastIndex; r.lastIndex=2; var u=\"aab\".replace(r,\"x\"); return [s,t,u,r.lastIndex].join(\",\"); })()", "axb,2,aab,0", reFastMust, 0},
		{"replace sticky global", "(function(){ var r=/a/gy; return \"aaba\".replace(r,\"x\") + r.lastIndex; })()", "xxba0", reFastMust, 0},
		{"match g", "(function(){ var r=/\\d/g; r.lastIndex=3; return JSON.stringify([\"a1b2c3\".match(r), r.lastIndex, \"abc\".match(/x/g), \"aaa\".match(/a*?/g)]); })()", "[[\"1\",\"2\",\"3\"],0,null,[\"\",\"\",\"\",\"\"]]", reFastMust, 0},
		{"test lastIndex g", "(function(){ var r=/o/g; return [r.test(\"foo\"), r.lastIndex, r.test(\"foo\"), r.lastIndex, r.test(\"foo\"), r.lastIndex].join(); })()", "true,2,true,3,false,0", reFastMust, 0},
		{"exec result shape", "(function(){ var m=/(\\w+)@(\\w+)?\\.com/.exec(\"x jo@.com\"); return JSON.stringify([Object.keys(m), m.index, m.input, m.groups, m[2]===undefined]); })()", "[[\"0\",\"1\",\"2\",\"index\",\"input\",\"groups\"],2,\"x jo@.com\",null,true]", reFastAny, 0},
		{"exec in loop", "(function(){ var n=0; for (var i=0;i<50;i++){ var m=/(\\d+)-(\\d+)/.exec(\"x\"+i+\"-\"+(2*i)); n+=m[1].length+m[2].length+m.index; } return String(n); })()", "235", reFastAny, 0},
		// One subject is not ASCII: the inline matcher (lower_regexplit.go) takes the other three.
		{"test literal in loop", "(function(){ var p=[\"555-1234\",\"555\\u00e91234\",\"555-12345\",\"123-4567\"], n=0; for (var i=0;i<40;i++){ if (/^\\d{3}-\\d{4}$/.test(p[i&3])) n++; if (/cat|dog|bird/.test(p[i&3]+\"bird\")) n+=10; } return String(n); })()", "420", reFastMust, 0},
		{"literal objects are fresh", "(function(){ var a=[]; for (var i=0;i<3;i++){ var r=/x/g; a.push(r); r.lastIndex=i+1; } return [a[0]===a[1], a[0].lastIndex, a[2].lastIndex, a[1].source, a[1].flags].join(); })()", "false,1,3,x,g", reFastAny, 0},
		{"split big", "(function(){ return String(\"word \".repeat(3000).split(/ /).length); })()", "3001", reFastMust, 0},
		{"exec patched", "(function(){ var e0=RegExp.prototype.exec, log=[]; RegExp.prototype.exec=function(s){ log.push(this.lastIndex); return e0.call(this,s); }; var r=[\"a,b\".split(/,/).length, \"a,b\".replace(/,/g,\"-\"), /b/.test(\"ab\")]; RegExp.prototype.exec=e0; return r.join() + \"|\" + log.join(); })()", "2,a-b,true|0,1,2,0,2,0", reFastNever, 1 << reGuardExec},
		{"flags getter", "(function(){ var d=Object.getOwnPropertyDescriptor(RegExp.prototype,\"flags\"), n=0; Object.defineProperty(RegExp.prototype,\"flags\",{get:function(){ n++; return d.get.call(this); },configurable:true}); var r=[\"a,b\".split(/,/).length, \"a,b\".replace(/,/g,\"-\"), \"a1b2\".match(/\\d/g).length]; Object.defineProperty(RegExp.prototype,\"flags\",d); return r.join() + \"|\" + n; })()", "2,a-b,2|3", reFastNever, 1 << reGuardFlags},
		{"global getter", "(function(){ var d=Object.getOwnPropertyDescriptor(RegExp.prototype,\"global\"); Object.defineProperty(RegExp.prototype,\"global\",{get:function(){ return false; },configurable:true}); var r=\"aaa\".replace(/a/g,\"b\"); Object.defineProperty(RegExp.prototype,\"global\",d); return r; })()", "baa", reFastNever, 1 << reGuardGlobal},
		{"Symbol.split override", "(function(){ var s0=RegExp.prototype[Symbol.split]; RegExp.prototype[Symbol.split]=function(){ return [\"own\"]; }; var r=\"a,b\".split(/,/); RegExp.prototype[Symbol.split]=s0; return JSON.stringify(r); })()", "[\"own\"]", reFastNever, 1 << reGuardSplit},
		{"Symbol.replace override", "(function(){ var r0=RegExp.prototype[Symbol.replace]; RegExp.prototype[Symbol.replace]=function(s, v){ return \"own:\"+s+v; }; var r=\"a,b\".replace(/,/, \"-\"); RegExp.prototype[Symbol.replace]=r0; return r; })()", "own:a,b-", reFastNever, 1 << reGuardReplace},
		{"Symbol.match override", "(function(){ var m0=RegExp.prototype[Symbol.match]; RegExp.prototype[Symbol.match]=function(s){ return [\"own\", s]; }; var r=\"a,b\".match(/,/); RegExp.prototype[Symbol.match]=m0; return JSON.stringify(r); })()", "[\"own\",\"a,b\"]", reFastNever, 1 << reGuardMatch},
		{"Symbol.replace own", "(function(){ var r=/,/; r[Symbol.replace]=function(){ return \"own\"; }; return \"a,b\".replace(r, \"-\"); })()", "own", reFastNever, allProbes},
		{"species", "(function(){ var log=[]; var d=Object.getOwnPropertyDescriptor(RegExp,Symbol.species); Object.defineProperty(RegExp,Symbol.species,{get:function(){ log.push(\"species\"); return RegExp; },configurable:true}); var r=\"a,b\".split(/,/); Object.defineProperty(RegExp,Symbol.species,d); return JSON.stringify(r) + log.join(); })()", "[\"a\",\"b\"]species", reFastNever, 1 << reGuardSpecies},
		{"constructor own", "(function(){ var r=/,/; var C=function(p,f){ return new RegExp(\";\", f); }; C[Symbol.species]=C; r.constructor=C; return JSON.stringify(\"a,b;c\".split(r)); })()", "[\"a,b\",\"c\"]", reFastNever, 1 << reGuardCtor},
		{"subclass", "(function(){ var log=[]; class R extends RegExp { exec(s){ log.push(\"x\"); return super.exec(s); } } return JSON.stringify(\"a,b\".split(new R(\",\"))) + \"a,b\".replace(new R(\",\",\"g\"),\"-\") + log.length; })()", "[\"a\",\"b\"]a-b5", reFastNever, allProbes},
		{"own exec", "(function(){ var r=/,/g; r.exec=function(){ return null; }; return \"a,b\".replace(r,\"-\"); })()", "a,b", reFastNever, allProbes},
		{"frozen regexp", "(function(){ try { \"aa\".replace(Object.freeze(/a/g), \"b\"); return \"no throw\"; } catch (e) { return e.constructor.name; } })()", "TypeError", reFastNever, allProbes},
		{"lastIndex not writable", "(function(){ var r=/a/g; Object.defineProperty(r,\"lastIndex\",{writable:false}); try { \"aa\".match(r); return \"no throw\"; } catch (e) { return e.constructor.name; } })()", "TypeError", reFastNever, allProbes},
		{"lastIndex valueOf", "(function(){ var log=[]; var r=/a/; r.lastIndex={valueOf:function(){ log.push(\"v\"); return 0; }}; var s=\"aa\".replace(r,\"b\"); var t=r.test(\"a\"); return s+t+log.join(\"\"); })()", "batruevv", reFastAny, 0},
		{"limit valueOf patches exec", "(function(){ var e0=RegExp.prototype.exec, calls=0; var lim={valueOf:function(){ RegExp.prototype.exec=function(){ calls++; return null; }; return 9; }}; var r=\"a,b\".split(/,/, lim); RegExp.prototype.exec=e0; return JSON.stringify(r)+calls; })()", "[\"a,b\"]3", reFastAny, 0},
		{"replacer patches exec", "(function(){ var e0=RegExp.prototype.exec; var s=\"aaa\".replace(/a/g, function(m,i){ RegExp.prototype.exec=function(){ return null; }; return String(i); }); RegExp.prototype.exec=e0; return s; })()", "012", reFastAny, 0},
		{"proto swapped", "(function(){ var r=/,/g; Object.setPrototypeOf(r, Object.create(RegExp.prototype, {exec:{value:function(){ return null; }}})); return \"a,b\".replace(r,\"-\"); })()", "a,b", reFastNever, allProbes},
		{"exec deleted", "(function(){ var e0=RegExp.prototype.exec; delete RegExp.prototype.exec; var r; try { r=\"a,b\".replace(/,/g,\"-\") + \"a,b\".split(/,/).length; } catch (e) { r=e.constructor.name; } RegExp.prototype.exec=e0; return r; })()", "a-b2", reFastNever, 1 << reGuardExec},
		{"Array.prototype.index setter", "(function(){ var hit=0; Object.defineProperty(Array.prototype,\"index\",{set:function(){ hit++; },configurable:true}); var m=/b/.exec(\"ab\"); delete Array.prototype.index; return m.index + \",\" + hit; })()", "1,0", reFastAny, 0},
	} {
		t.Run(tc.name, func(t *testing.T) { runReFastRow(t, tc) })
	}
}
