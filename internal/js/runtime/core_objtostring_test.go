//go:build amd64 || arm64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/coreout"
)

// TestCoreObjectToString: Object.prototype.toString answers in machine code with every builtin tag, a
// primitive's through its wrapper prototype, and an own or inherited string @@toStringTag, boxed on a
// scope object too; an accessor tag, a Proxy and a typed array's getter are Go's and answer as it does.
func TestCoreObjectToString(t *testing.T) {
	w := uint64(coreout.WholeObjectPrototypeToString)
	runCoreCases(t, []coreCase{
		{`var ts = Object.prototype.toString;
			[ts.call(undefined), ts.call(null), ts.call({}), ts.call([]), ts.call((function () { return arguments })()), ts.call(function () {}), ts.call(new Error('e')),
			ts.call(new Date(0)), ts.call(/x/), ts.call(new Boolean(true)), ts.call(new Number(1)), ts.call(new String('s')), ts.call(true), ts.call(5), ts.call(1.5), ts.call('s'),
			ts.call(Object.create(null)), ts.call(Object.create(Error.prototype)), ts.call(class {}), ts.call(Object(Symbol())), (a = [], a[100000] = 1, ts.call(a)), ts.call({'\0ErrorData': 1})].join('|')`,
			"[object Undefined]|[object Null]|[object Object]|[object Array]|[object Arguments]|[object Function]|[object Error]|[object Date]|[object RegExp]|[object Boolean]|" +
				"[object Number]|[object String]|[object Boolean]|[object Number]|[object Number]|[object String]|[object Object]|[object Object]|[object Function]|[object Symbol]|[object Array]|[object Object]", w, false},
		{`var ts = Object.prototype.toString; var tag = Symbol.toStringTag;
			[ts.call(new Map), ts.call(new Set), ts.call(Promise.resolve()), ts.call(JSON), ts.call(Math), ts.call(Symbol()), ts.call(10n), ts.call({[tag]: 'Mine'}),
			ts.call(Object.create({[tag]: 'Up'})), ts.call({[tag]: 5}), ts.call(Object.assign(Object.create({[tag]: 'Up'}), {[tag]: null})), ts.call(Object.assign([], {[tag]: 'Arr'})),
			ts.call({[tag]: 'é☃'}), ts.call({[tag]: 'é☃'}).length, ts.call({[tag]: ''}), ts.call(Object.assign(new Error, {[tag]: 'E2'})), '' + {}, ` + "`${[].values()}`" + `, (globalThis[tag] = 'G', ts.call(globalThis))].join('|')`,
			"[object Map]|[object Set]|[object Promise]|[object JSON]|[object Math]|[object Symbol]|[object BigInt]|[object Mine]|[object Up]|[object Object]|[object Object]|" +
				"[object Arr]|[object é☃]|11|[object ]|[object E2]|[object Object]|[object Array Iterator]|[object G]", w, false},
		{`var ts = Object.prototype.toString; class T { get [Symbol.toStringTag]() { return 'Got' } }
			[ts.call(new T), ts.call(new Proxy([], {})), ts.call(new Proxy({}, {})), ts.call(new Uint8Array(1))].join('|')`,
			"[object Got]|[object Array]|[object Object]|[object Uint8Array]", w, true},
	})
}
