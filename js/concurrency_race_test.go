package js

import (
	"fmt"
	"sync"
	"testing"
)

type concProg struct {
	name, src string
	want      string
}

var concProgs = []concProg{
	{"loop", `var s=0; for (var i=0;i<200000;i++) { s = (s + i*3) | 0; } s`, "-129842144"},
	{"closure", `function mk(k){ return function(x){ return x + k; }; }
var f = mk(3), s = 0; for (var i=0;i<20000;i++) { s = f(s) & 0xffff; } s`, "60000"},
	{"class", `class P { constructor(x,y){ this.x=x; this.y=y; } len(){ return this.x*this.x+this.y*this.y; } }
var s=0; for (var i=0;i<20000;i++) { s += new P(i&7, 1).len(); } s`, "370000"},
	{"regexp", `var re=/a(b+)c/, n=0; for (var i=0;i<5000;i++) { if (re.test("xxabbbc"+i)) n++; var m=re.exec("abbc"); n += m[1].length; } n`, "15000"},
	{"json", `var n=0; for (var i=0;i<2000;i++) { var o=JSON.parse(JSON.stringify({a:i,b:[1,2,3],c:"x"})); n += o.b.length + (o.a&1); } n`, "7000"},
	{"array", `var a=[]; for (var i=0;i<5000;i++) a.push(i); var s=a.map(function(x){return x*2;}).filter(function(x){return x%3==0;}).reduce(function(p,c){return p+c;},0); s`, "8331666"},
	{"trycatch", `var n=0; function t(i){ if (i%100==0) throw new Error("e"); return i; }
for (var i=0;i<20000;i++) { try { n += t(i) & 1; } catch (e) { n += 1000; } } n`, "210000"},
	{"generator", `function* g(n){ for (var i=0;i<n;i++) yield i; } var s=0; for (var k=0;k<200;k++) { for (var v of g(50)) s += v; } s`, "245000"},
	{"osr", `function h(){ var s=0; for (var i=0;i<3000000;i++) { s = (s + (i ^ 5)) | 0; } return s; } h()`, ""},
	{"eval", `var s=0; for (var i=0;i<300;i++) { s += eval("i*2+1"); } s`, "90000"},
	{"forin", `var o={a:1,b:2,c:3,d:4}, s=0; for (var i=0;i<20000;i++) { for (var k in o) s += o[k]; } s`, "200000"},
	{"strings", `var s="", n=0; for (var i=0;i<5000;i++) { s = "k" + (i%10); n += s.length + s.charCodeAt(1); } n`, "272500"},
}

func runConcurrent(t *testing.T, workers, rounds int) {
	shared := make([]*Program, len(concProgs))
	for i, p := range concProgs {
		pr, err := Compile(p.name+".js", p.src)
		if err != nil {
			t.Fatal(err)
		}
		shared[i] = pr
	}
	var wg sync.WaitGroup
	errs := make(chan error, workers*rounds*len(concProgs))
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for r := 0; r < rounds; r++ {
				rt, err := New()
				if err != nil {
					errs <- err
					return
				}
				for k := range concProgs {
					i := (k + w) % len(concProgs)
					p := concProgs[i]
					prog := shared[i]
					if w%2 == 1 {
						// A distinct source per worker: lowering of different units runs concurrently.
						prog, err = Compile(fmt.Sprintf("%s-%d.js", p.name, w), fmt.Sprintf("/*%d*/", w)+p.src)
						if err != nil {
							errs <- err
							continue
						}
					}
					v, err := rt.RunProgram(prog)
					if err != nil {
						errs <- fmt.Errorf("worker %d %s: %v", w, p.name, err)
						continue
					}
					if p.want != "" && v.String() != p.want {
						errs <- fmt.Errorf("worker %d %s: got %s want %s", w, p.name, v.String(), p.want)
					}
				}
				rt.Close()
			}
		}(w)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
}

func TestConcurrentRuntimes(t *testing.T) {
	runConcurrent(t, 16, 2)
}
