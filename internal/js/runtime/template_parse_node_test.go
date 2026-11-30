package runtime

import "testing"

// GetTemplateObject caches per Parse Node, not per source text: two eval calls of the SAME source each
// parse their own template literal, so their tag functions get DIFFERENT template objects, while a loop
// inside one eval reuses the one object. The realm's template cache is keyed by module id, so the eval
// module cache must not share modules (language/expressions/tagged-template/cache-eval-inner-function.js).
func TestTemplateObjectIsPerParseNodeNotPerSource(t *testing.T) {
	cases := []struct{ src, want string }{
		// objs[0]/objs[1] are two turns of the loop INSIDE one eval — same site, same object;
		// objs[1]/objs[2] are different eval calls — different objects.
		{`var objs=[]; function tag(t){objs.push(t)}
		  for (let a=0;a<2;a++) eval("(function(){ for (let b=0;b<2;b++) tag` + "`${a}${b}`" + `; })();");
		  [objs[0]===objs[1], objs[1]===objs[2], objs[2]===objs[3], objs.length].join()`,
			"true,false,true,4"},
		// A function that ESCAPES its eval keeps that eval's object across later calls.
		{`function tag(t){return t}
		  var fns=[]; for (var a=0;a<2;a++) fns.push(eval("(function(){ return tag` + "`x`" + `; })"));
		  var r1=fns[0](), r2=fns[1](), r3=fns[0]();
		  [r1===r3, r1===r2].join()`,
			"true,false"},
		// new Function parses its own body too.
		{`function tag(t){return t}
		  String((new Function("t","return t` + "`y`" + `"))(tag) === (new Function("t","return t` + "`y`" + `"))(tag))`,
			"false"},
		// Ordinary (non-eval) code: one Parse Node, one object, however many evaluations.
		{`function tag(t){return t}
		  var a=[]; for (var i=0;i<3;i++) a.push(tag` + "`z`" + `);
		  [a[0]===a[1], a[1]===a[2]].join()`,
			"true,true"},
	}
	for _, c := range cases {
		if got := evalString(t, c.src); got != c.want {
			t.Errorf("%s\n = %q, want %q", c.src, got, c.want)
		}
	}
}
