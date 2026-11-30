package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

// closureBirthRows are programs whose functions are born in a hot loop -- the inline birth of
// compile.lowerMakeFuncCaps: the function object, its FuncCell and its upvalue array in one bump
// region, every word written once. Each want is what node prints. They read back everything the
// birth wrote: the own-property list, length/name and their attributes, a redefinition and a
// deletion on the compact cell, the lazy .prototype tail, toString, identity, and the upvalue array
// at one, two and three captures (the odd counts carry the zeroed align8 pad slot). The rows that
// list own keys are strict: a sloppy function's own caller/arguments accessors are this engine's
// choice (node has none); the sloppy row reads them through the accessors instead.
var closureBirthRows = []struct{ name, src, want string }{
	{"own keys and attributes", `(function(){ "use strict"; var r=""; for(var i=0;i<300;i=i+1){ var f=function(a,b){ return a+b+i; }; if(i===299){ var d=Object.getOwnPropertyDescriptor(f,"length"); var n=Object.getOwnPropertyDescriptor(f,"name"); r=Object.getOwnPropertyNames(f).join()+"|"+d.value+d.writable+d.enumerable+d.configurable+"|"+n.value+n.writable+n.enumerable+n.configurable; } } return r; })()`,
		"length,name,prototype|2falsefalsetrue|ffalsefalsetrue"},
	{"arrow has no prototype", `(function(){ var r=""; for(var i=0;i<300;i=i+1){ var f=(x)=>x+i; if(i===7){ r=Object.getOwnPropertyNames(f).join()+"|"+f.length+"|"+f.name+"|"+("prototype" in f); } } return r; })()`,
		"length,name|1|f|false"},
	{"redefine and delete", `(function(){ "use strict"; var r=""; for(var i=0;i<300;i=i+1){ var f=function(){ return i; }; if(i===5){ Object.defineProperty(f,"name",{value:"zz"}); delete f.length; r=f.name+"|"+f.length+"|"+Object.getOwnPropertyNames(f).join()+"|"+f(); } } return r; })()`,
		"zz|0|name,prototype|5"},
	{"props added while lazy", `(function(){ "use strict"; var r=""; for(var i=0;i<300;i=i+1){ var f=function(){ return i; }; if(i===6){ f.extra=1; f.more=2; r=Object.getOwnPropertyNames(f).join()+"|"+Object.keys(f).join()+"|"+f(); } } return r; })()`,
		"length,name,prototype,extra,more|extra,more|6"},
	{"sloppy legacy accessors", `(function(){ var r=""; for(var i=0;i<300;i=i+1){ var f=function(){ return i; }; if(i===4){ r=f.caller+"|"+f.arguments+"|"+f()+"|"+(function(){ return f.caller; })(); } } return r; })()`,
		"null|null|4|null"},
	{"lazy prototype tail", `(function(){ "use strict"; var r=""; for(var i=0;i<300;i=i+1){ var f=function(){ this.v=i; }; if(i===9){ var o=new f(); r=(o instanceof f)+"|"+(f.prototype.constructor===f)+"|"+o.v+"|"+Object.getOwnPropertyNames(f).join(); } } return r; })()`,
		"true|true|9|length,name,prototype"},
	{"toString", `(function(){ var r=""; for(var i=0;i<300;i=i+1){ var f=function g(q){ return q*i; }; if(i===3){ r=String(f)+"|"+f.name; } } return r; })()`,
		"function g(q){ return q*i; }|g"},
	{"identity", `(function(){ var a=[]; for(var i=0;i<300;i=i+1){ var f=function(){ return 1; }; a.push(f); } var same=0; for(var j=1;j<a.length;j=j+1){ if(a[j]===a[j-1]) same=same+1; } return same+"|"+(a[0]===a[0])+"|"+a.length; })()`,
		"0|true|300"},
	{"one capture shared", `(function(){ var c=0; var fs=[]; for(var i=0;i<300;i=i+1){ fs.push(function(){ c=c+1; return c; }); } var s=0; for(var j=0;j<fs.length;j=j+1){ s=s+fs[j](); } return s+"|"+c; })()`,
		"45150|300"},
	{"two captures", `(function(){ var a=1, b=10; var fs=[]; for(var i=0;i<300;i=i+1){ fs.push(function(){ a=a+1; return a+b; }); } var s=0; for(var j=0;j<fs.length;j=j+1){ s=s+fs[j](); } return s+"|"+a+"|"+b; })()`,
		"48450|301|10"},
	{"three captures", `(function(){ var a=1, b=2, c=3; var fs=[]; for(var i=0;i<300;i=i+1){ fs.push(function(){ c=c+a+b; return c; }); } var s=0; for(var j=0;j<fs.length;j=j+1){ s=s+fs[j](); } return s+"|"+c; })()`,
		"136350|903"},
	{"per-iteration let", `(function(){ var fs=[]; for(let i=0;i<300;i=i+1){ fs.push(function(){ return i; }); } var s=0; for(var j=0;j<fs.length;j=j+1){ s=s+fs[j](); } return s+"|"+fs[7](); })()`,
		"44850|7"},
	{"class ctor (eager prototype)", `(function(){ var r=""; for(var i=0;i<300;i=i+1){ var C=class { constructor(){ this.k=i; } }; if(i===11){ var o=new C(); r=o.k+"|"+Object.getOwnPropertyNames(C).join()+"|"+(C.prototype.constructor===C)+"|"+Object.getOwnPropertyDescriptor(C,"prototype").writable; } } return r; })()`,
		"11|length,name,prototype|true|false"},
	{"keep escapes", `(function(){ var keep; var s=0; for(let i=0;i<128;i=i+1){ var f=function(){ return i; }; keep=f; s=s+f(); } return s+keep(); })()`,
		"8255"},
}

// TestClosureBirthTiers runs closureBirthRows on bytecode, native and the emulator, and native and
// bytecode under GC stress (every safe point collects, so a cell the birth left unrooted or a word
// it left stale is swept or traced into garbage).
func TestClosureBirthTiers(t *testing.T) {
	for _, r := range closureBirthRows {
		t.Run(r.name, func(t *testing.T) {
			p := compileProgram(t, "String("+r.src+")")
			for _, tier := range []struct {
				name   string
				stress bool
				opts   []Option
			}{{"bytecode", false, nil}, {"native", false, []Option{WithNative()}},
				{"native gc-stress", true, []Option{WithNative()}}, {"bytecode gc-stress", true, nil}} {
				if got := runStrProgram(t, p, tier.stress, tier.opts...); got != r.want {
					t.Errorf("%s: got %q, want %q", tier.name, got, r.want)
				}
			}
		})
	}
}

// TestClosureBirthServiceArm runs the rows in an arena small enough that the inline bump misses
// and the birth takes the service arm (separate allocations) part of the time, interleaved with
// the inline arm in one run.
func TestClosureBirthServiceArm(t *testing.T) {
	for _, r := range closureBirthRows {
		t.Run(r.name, func(t *testing.T) {
			p := compileProgram(t, "String("+r.src+")")
			v := New(mem.New(1<<21, 1<<16), WithNative())
			if err := v.LoadProgram(p); err != nil {
				t.Fatal(err)
			}
			if err := v.InstallBuiltins(); err != nil {
				t.Fatal(err)
			}
			got, err := v.Run()
			if err != nil {
				t.Fatal(err)
			}
			s, err := v.toStringErr(got)
			if err != nil {
				t.Fatal(err)
			}
			if s != r.want {
				t.Errorf("got %q, want %q", s, r.want)
			}
		})
	}
}
