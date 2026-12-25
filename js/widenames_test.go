package js

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/value"
)

// widePropertyNamesProgram is a script with more static property names than an operand reaches:
// fillers names, each spelled twice by two object literals, then accesses of every kind to names
// spelled at most twice, which sort after the fillers, so that none of them gets an operand.
func widePropertyNamesProgram(fillers int) string {
	var b strings.Builder
	for i := range 2 {
		fmt.Fprintf(&b, "var filler%d = {", i)
		for i := range fillers {
			fmt.Fprintf(&b, "p%d: 0, ", i)
		}
		b.WriteString("};\n")
	}
	b.WriteString(widePropertyNamesBody)
	return b.String()
}

const widePropertyNamesBody = `var r = [], o = {};
var obj = { zData: 1, get zGet() { return 2; }, set zSet(v) { r.push("set" + v); }, zM() { return 4; } };
r.push(obj.zData, obj.zGet);
obj.zSet = 3;
r.push(obj.zM(), obj["zM"].name, Object.getOwnPropertyDescriptor(obj, "zGet").get.name, Object.keys(obj).join("/"));
o.zPlain = 5;
r.push(o.zPlain);
o.zComp = 1;
o.zComp += 5;
o.zLog ??= 7;
o.zLog2 ||= 8;
o.zInc = 1;
o.zInc++;
o.zDel = 1;
r.push(delete o.zDel, "zDel" in o, o["zComp"], o["zLog"], o["zLog2"], o["zInc"]);
o.zFn = function () { return this === o; };
r.push(o.zFn(), o.zOpt?.(), null?.zNull, o?.zMissing);
class A { zBase() { return 8; } static zStatic() { return 10; } static get zSG() { return 11; } get zEG() { return 15; } }
class B extends A { zDer() { return super.zBase() + 1; } zW() { super.zSP = 9; return super.zSP2; } }
var b = new B();
r.push(b.zDer(), b.zW(), b["zSP"], A.zStatic(), A.zSG, new A().zEG);
r.push(Object.getOwnPropertyDescriptor(A, "zStatic").enumerable, Object.getOwnPropertyDescriptor(A.prototype, "zEG").enumerable, A["zStatic"].name);
var { zDA, zDB: renamed } = { zDA: 12, zDB: 13 };
r.push(zDA, renamed);
[o.zTarget] = [14];
({ zSrc: o.zTarget2 } = { zSrc: 16 });
r.push(o["zTarget"], o["zTarget2"]);
o.zTag = function (s) { return this === o && s[0]; };
r.push(o.zTag` + "`" + `tagged` + "`" + `);
for (const f of [() => undefined.zErr, () => { null.zErr2 = 1; }, () => o.zNotFn(), () => delete null.zErr3]) {
  try { f(); r.push("no throw"); } catch (e) { r.push(e.constructor.name + ": " + e.message); }
}
r.join(",");
`

// widePropertyNamesWant is what Node.js gives for widePropertyNamesBody.
const widePropertyNamesWant = "1,2,set3,4,zM,get zGet,zData/zGet/zSet/zM,5,true,false,6,7,8,2,true,,,,9,,9,10,11,15,false,false,zStatic,12,13,14,16,tagged,TypeError: Cannot read properties of undefined (reading 'zErr'),TypeError: Cannot set properties of null (setting 'zErr2'),TypeError: o.zNotFn is not a function,TypeError: Cannot convert undefined or null to object"

// TestWidePropertyNames runs a script with more static property names than an operand reaches on
// each tier: the names it uses least load from the wide constants into a register, and every kind
// of access to them, reads, writes, definitions, deletes, calls, super, destructuring, and the
// errors they throw, gives what it gives with an operand.
func TestWidePropertyNames(t *testing.T) {
	src := widePropertyNamesProgram(66000)
	p, err := Compile("names.js", src)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"zData", "zSet", "zComp", "zDel", "zBase", "zStatic", "zSG", "zTag", "zErr2"} {
		i := slices.Index(p.art.Strings, name)
		if i < 0 {
			t.Fatalf("%s is not in the program", name)
		}
		if k := value.StringConst(uint32(i)); slices.Contains(p.art.Constants, k) || !slices.Contains(p.art.WideConstants, k) {
			t.Errorf("%s has an operand", name)
		}
	}
	tiers := []struct {
		name string
		opts []Option
	}{{"interp", []Option{WithInterpreterOnly()}}, {"native", nil}, {"jit", []Option{WithJIT()}}}
	for _, tier := range tiers {
		t.Run(tier.name, func(t *testing.T) {
			r, err := New(tier.opts...)
			if err != nil {
				t.Fatal(err)
			}
			defer r.Close()
			v, err := r.RunScript("names.js", src)
			if err != nil {
				t.Fatal(err)
			}
			if got := v.String(); got != widePropertyNamesWant {
				t.Fatalf("got  %s\nwant %s", got, widePropertyNamesWant)
			}
		})
	}
}
