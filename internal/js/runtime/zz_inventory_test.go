package runtime

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

func TestZZInventory(t *testing.T) {
	out := os.Getenv("ZZ_INVENTORY")
	if out == "" {
		t.Skip()
	}
	const src = `(function(){
  const hs = ["Object","Function","Array","String","Number","Boolean","Symbol","BigInt","Math","JSON","Reflect",
    "Map","Set","WeakMap","WeakSet","WeakRef","FinalizationRegistry","Promise","RegExp","Date","Error","ArrayBuffer",
    "SharedArrayBuffer","DataView","Atomics","Intl","Proxy","Iterator",
    "Int8Array","Uint8Array","Uint8ClampedArray","Int16Array","Uint16Array","Int32Array","Uint32Array",
    "Float32Array","Float64Array","BigInt64Array","BigUint64Array"];
  const out = [];
  const g = globalThis;
  const H = g.__invHolders = [g];
  for (const n of Object.getOwnPropertyNames(g)) if (typeof g[n] === "function" && !n.startsWith("__")) out.push("0\t\t" + n);
  const P = Object.getPrototypeOf;
  const pairs = [];
  for (const h of hs) {
    const c = g[h]; if (c === undefined) continue;
    pairs.push([h, c], [h + ".prototype", c.prototype]);
  }
  pairs.push(["%TypedArray%", P(Int8Array)], ["%TypedArray%.prototype", P(Int8Array.prototype)],
    ["%ArrayIteratorPrototype%", P([].values())], ["%StringIteratorPrototype%", P(""[Symbol.iterator]())],
    ["%MapIteratorPrototype%", P(new Map().values())], ["%SetIteratorPrototype%", P(new Set().values())],
    ["%RegExpStringIteratorPrototype%", P(/a/g[Symbol.matchAll]("a"))], ["%GeneratorPrototype%", P(P((function*(){})()))],
    ["%IteratorHelperPrototype%", P([].values().map(x => x))], ["%WrapForValidIteratorPrototype%", P(Iterator.from({next() {}}))]);
  for (const [hn, o] of pairs) {
      if (o === undefined || o === null) continue;
      const i = H.push(o) - 1;
      const at = i + "\t" + hn + "\t";
      for (const k of Object.getOwnPropertySymbols(o)) {
        const d = Object.getOwnPropertyDescriptor(o, k);
        if (typeof d.value === "function") out.push(at + "@@" + k.description.slice(7));
        else if (d.get) out.push(at + "get @@" + k.description.slice(7));
      }
      for (const n of Object.getOwnPropertyNames(o)) {
        const d = Object.getOwnPropertyDescriptor(o, n);
        if (typeof d.value === "function" && n !== "constructor" && n !== "prototype") out.push(at + n);
        else if (d.get) out.push(at + "get " + n);
      }
  }
  return out.join("\n");
})()`
	p := compileProgram(t, src)
	v := New(mem.New(1<<25, 1<<19), WithNative())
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
	s, err := v.toStringErr(value.Value(got))
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(out)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	holders, err := v.getMember(v.GlobalThis().Ref(), "__invHolders")
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(s, "\n") {
		parts := strings.SplitN(line, "\t", 3)
		holder, name := parts[1], parts[2]
		h, err := v.getMember(holders.Ref(), parts[0])
		if err != nil || !h.IsObjectLike() {
			continue
		}
		ref := h.Ref()
		var fn value.Value
		if g, ok := strings.CutPrefix(name, "get "); ok {
			key, err := v.nativeBindingKey(g)
			if err != nil {
				continue
			}
			if cell, off, flags, found := v.ownEntry(ref, key); found && flags&value.PropAccessor != 0 {
				fn = v.accessorGetter(v.entryPayload(cell, off))
			}
		} else if sym, ok := strings.CutPrefix(name, "@@"); ok {
			s, err := v.wellKnownSymbol(sym)
			if err != nil {
				continue
			}
			fn, _ = v.getProp(ref, s.Ref())
		} else if fn, err = v.getMember(ref, name); err != nil {
			continue
		}
		cov := "-"
		if fn.IsFunction() {
			if cell := v.objInternal(fn.Ref()); cell != 0 && v.mem.Cell(mem.Ref(cell)).Tag == value.TagFuncCell {
				if v.readU32(cell, value.FuncFlagsOff)>>value.FuncFlagNativeShift != 0 {
					cov = "K"
				}
			}
		}
		fmt.Fprintf(f, "%s\t%s\t%s\n", cov, holder, name)
	}
}
