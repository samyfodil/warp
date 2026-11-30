package js

import "testing"

// A private symbol's property is the object's own element: readable, writable, deletable and
// testable through the symbol (hasOwnProperty included), inherited by no one, trapped by no proxy and
// listed by no reflection, spread or JSON.
func TestPrivateSymbol(t *testing.T) {
	for _, tier := range []struct {
		name string
		opts []Option
	}{{"native", nil}, {"bytecode", []Option{WithInterpreterOnly()}}} {
		t.Run(tier.name, func(t *testing.T) {
			r := newRT(t, tier.opts...)
			sym, err := r.NewPrivateSymbol("node:test")
			if err != nil {
				t.Fatal(err)
			}
			if err := r.Set("p", sym); err != nil {
				t.Fatal(err)
			}
			got, err := r.RunString(`
				const o = { a: 1 };
				o[p] = 42;
				const proto = { [p]: 'inherited?' };
				const child = Object.create(o);
				let trapped = 0;
				const px = new Proxy({}, { get() { trapped++ }, set() { trapped++; return true }, has() { trapped++; return true }, ownKeys() { trapped++; return [] } });
				px[p] = 7;
				const frozen = Object.freeze({});
				frozen[p] = 'f';
				const before = [o[p], p in o, Object.hasOwn(o, p), o.hasOwnProperty(p), Object.getOwnPropertyDescriptor(o, p)?.value];
				const listed = [Reflect.ownKeys(o).length, Object.getOwnPropertySymbols(o).length, Object.keys({ ...o }).length,
					JSON.stringify(o), Object.assign({}, o)[p]];
				const proxyRead = [px[p], p in px, trapped];
				const inherit = [child[p], p in child, Object.create(proto)[p]];
				delete o[p];
				[before, listed, proxyRead, inherit, [o[p], p in o, frozen[p], (1)[p]]].map(String).join(' | ');
			`)
			if err != nil {
				t.Fatal(err)
			}
			want := "42,true,true,true,42 | 1,0,1,{\"a\":1}, | 7,true,0 | ,false, | ,false,f,"
			if got.String() != want {
				t.Errorf("got  %s\nwant %s", got.String(), want)
			}
		})
	}
}
