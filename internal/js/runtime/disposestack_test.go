package runtime

// DisposableStack / AsyncDisposableStack (Explicit Resource Management built-ins). Sync behavior is
// checked via completion-value cases; async disposeAsync via a top-level-await module that asserts by
// throwing (a clean Run = pass). See disposestack.go.

import (
	"testing"

	"github.com/samyfodil/warp/internal/compiler"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/parser"
)

func TestDisposableStackSync(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want float64
	}{
		{"defer runs in reverse",
			`var s=0; var d=new DisposableStack(); d.defer(function(){s=s*10+1}); d.defer(function(){s=s*10+2}); d.dispose(); s`, 21},
		{"use calls @@dispose with this=value",
			`var d=0; var s=new DisposableStack(); s.use({v:5,[Symbol.dispose](){d=this.v}}); s.dispose(); d`, 5},
		{"adopt calls onDispose with the value",
			`var d=0; var s=new DisposableStack(); s.adopt(7,function(v){d=v}); s.dispose(); d`, 7},
		{"adopt returns its value",
			`var s=new DisposableStack(); s.adopt(9,function(){})`, 9},
		{"dispose is idempotent and sets disposed",
			`var d=0; var s=new DisposableStack(); s.defer(function(){d++}); s.dispose(); s.dispose(); (s.disposed?100:0)+d`, 101},
		{"use(null)/use(undefined) add nothing",
			`var d=0; var s=new DisposableStack(); s.use(null); s.use(undefined); s.defer(function(){d=5}); s.dispose(); d`, 5},
		{"@@dispose is the same function as dispose",
			`DisposableStack.prototype[Symbol.dispose]===DisposableStack.prototype.dispose?1:0`, 1},
		{"move transfers resources and disposes the source",
			`var d=0; var a=new DisposableStack(); a.defer(function(){d++}); var b=a.move(); a.dispose(); b.dispose(); d+(a.disposed?10:0)+(b.disposed?100:0)`, 111},
		{"interleaved use/adopt/defer dispose in reverse",
			`var s=0; var d=new DisposableStack(); d.use({[Symbol.dispose](){s=s*10+1}}); d.adopt(0,function(){s=s*10+2}); d.defer(function(){s=s*10+3}); d.dispose(); s`, 321},
		{"SuppressedError chains across two dispose throws",
			`var r=0; var s=new DisposableStack(); s.defer(function(){throw 1}); s.defer(function(){throw 2}); try{s.dispose()}catch(e){if(e instanceof SuppressedError&&e.error===1&&e.suppressed===2)r=1} r`, 1},
		{"cross-brand method call throws TypeError",
			`var r=0; try{DisposableStack.prototype.use.call({},1)}catch(e){if(e instanceof TypeError)r=1} r`, 1},
		{"use on a disposed stack throws ReferenceError",
			`var r=0; var s=new DisposableStack(); s.dispose(); try{s.use({[Symbol.dispose](){}})}catch(e){if(e instanceof ReferenceError)r=1} r`, 1},
		{"defer with a non-callable throws TypeError",
			`var r=0; var s=new DisposableStack(); try{s.defer(5)}catch(e){if(e instanceof TypeError)r=1} r`, 1},
		{"non-disposable use throws TypeError",
			`var r=0; var s=new DisposableStack(); try{s.use({})}catch(e){if(e instanceof TypeError)r=1} r`, 1},
		{"constructor without new throws TypeError",
			`var r=0; try{DisposableStack()}catch(e){if(e instanceof TypeError)r=1} r`, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := mem.New(1<<20, 1<<16)
			v := loadVM(t, m, tc.src)
			if err := v.InstallBuiltins(); err != nil {
				t.Fatalf("InstallBuiltins: %v", err)
			}
			got, err := v.Run()
			if err != nil {
				t.Fatalf("run %q: %v", tc.src, err)
			}
			wantNumber(t, tc.src, got, tc.want)
		})
	}
}

// TestAsyncDisposableStack drives disposeAsync inside a top-level-await module; each case asserts by
// throwing, so a nil Run error means it passed.
func TestAsyncDisposableStack(t *testing.T) {
	runModule := func(src string) error {
		prog, err := parser.ParseModule("test.js", src)
		if err != nil {
			t.Fatalf("parse module %q: %v", src, err)
		}
		art, err := compiler.CompileModule(prog)
		if err != nil {
			t.Fatalf("compile module %q: %v", src, err)
		}
		v := New(mem.New(1<<20, 1<<16))
		if err := v.InstallBuiltins(); err != nil {
			t.Fatalf("InstallBuiltins: %v", err)
		}
		if err := v.LoadByteCode(art); err != nil {
			t.Fatalf("load module %q: %v", src, err)
		}
		_, err = v.Run()
		return err
	}
	pass := []string{
		// disposeAsync runs deferred callbacks in reverse, awaiting an async one.
		`var log=''; var s=new AsyncDisposableStack();
		 s.defer(async function(){ await Promise.resolve(); log+='a'; });
		 s.defer(function(){ log+='b'; });
		 await s.disposeAsync();
		 if (log!=='ba') throw new Error('order '+log);`,
		// use with @@asyncDispose (awaited), this = the resource.
		`var d=0; var s=new AsyncDisposableStack();
		 s.use({ v:5, async [Symbol.asyncDispose](){ await Promise.resolve(); d=this.v; } });
		 await s.disposeAsync();
		 if (d!==5) throw new Error('d='+d);`,
		// disposed getter + idempotent.
		`var n=0; var s=new AsyncDisposableStack(); s.defer(function(){n++});
		 await s.disposeAsync(); await s.disposeAsync();
		 if (n!==1) throw new Error('n='+n);
		 if (!s.disposed) throw new Error('not disposed');`,
		// @@asyncDispose is the same function as disposeAsync.
		`if (AsyncDisposableStack.prototype[Symbol.asyncDispose]!==AsyncDisposableStack.prototype.disposeAsync) throw new Error('alias');`,
		// SuppressedError chains across async dispose throws.
		`var s=new AsyncDisposableStack();
		 s.defer(async function(){ throw 1; });
		 s.defer(async function(){ throw 2; });
		 var caught;
		 try { await s.disposeAsync(); } catch (e) { caught = e; }
		 if (!(caught instanceof SuppressedError) || caught.error!==1 || caught.suppressed!==2) throw new Error('chain');`,
		// adopt awaits its async callback with the captured value.
		`var got; var s=new AsyncDisposableStack();
		 s.adopt(42, async function(v){ await Promise.resolve(); got=v; });
		 await s.disposeAsync();
		 if (got!==42) throw new Error('got='+got);`,
	}
	for _, src := range pass {
		if err := runModule(src); err != nil {
			t.Errorf("async dispose case should pass:\n  %s\n  got: %v", src, err)
		}
	}
}
