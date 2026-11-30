//go:build (amd64 || arm64) && coreoracle

package runtime

func init() {
	each := []string{"x => x + 1", "x => x * 2.5", "(x, i, a) => i", "function(x, i, a) { __log.push(typeof x, i, a.length); return x }",
		"() => true", "() => false", "() => 0", "() => 'x'", "() => undefined", "() => null", "() => 1n", "() => ({})", "() => Symbol()",
		"() => ({valueOf() { __log.push('v'); return 3 }})", "() => ({valueOf() { throw new RangeError('v') }})", "() => { throw new Error('boom') }",
		"(x, i) => i % 2", "(x, i) => i > 1", "(x, i) => x > 1", "(x, i) => x < 3 ? x + 100 : x", "(x, i) => -x",
		"function() { __log.push(this === undefined, typeof this); return true }", "function() { return this.v }, {v: 3}", "function() { return typeof this }, 'str'",
		"x => x, 5", "x => x > 0, null", "x => x + 1, undefined", "5", "undefined", "{}", "null", ""}
	reduce := []string{"(p, c) => p + c", "(p, c) => p + c, 100", "(p, c, i, a) => (__log.push([p, c, i, a.length]), p + c), 0", "(p, c) => p + c, undefined",
		"(p, c) => ({valueOf() { return 1 }}), 0", "(p, c) => p * 2 + c, 1.5", "(p, c) => p + c, 'a'", "(p, c) => c, {}", "() => { throw new Error('boom') }, 0",
		"(p, c) => { throw new Error('boom') }", "5", "undefined", "(p, c, i) => i"}
	mut := []string{
		"(x, i) => (i == 1 && __b.resize(3), x + 1)", "(x, i) => (i == 1 && __b.resize(__b.maxByteLength), x + 1)", "(x, i) => (i == 1 && __b.transfer(), x + 1)",
		"(x, i) => (i == 0 && __b.resize(0), x > 0)", "(x, i) => (i == 1 && (__t.constructor = Int16Array), x > 1)", "(x, i) => (i == 1 && (__t[2] = 77), x > 1)",
		"(x, i) => (__t[0] = 9, x)", "(x, i) => i == 1 ? 'a' : x", "(x, i) => i == 2 ? {valueOf() { __b.resize(2); return 5 }} : x",
		"(x, i) => (i == 1 && (__b.resize(2), __t.constructor = Float64Array), true)", "(x, i) => (i == 1 && __b.resize(2), i == 2 && __b.resize(8), x != 3)",
		"(p, c, i) => (i == 1 && __b.resize(2), p + c)", "(p, c, i) => (i == 1 && __b.resize(2), p + c), 0", "(p, c, i) => (i == 1 && __b.transfer(), p + c), 0"}
	selves := []string{
		"(__b = new ArrayBuffer(8, {maxByteLength: 16}), __t = new Uint8Array(__b), __t.set([5, 1, 2, 3, 4, 5, 6, 7]), __t)",
		"(__b = new ArrayBuffer(8, {maxByteLength: 16}), __t = new Uint8Array(__b, 2, 4), __t.set([5, 1, 2, 3]), __t)",
		"(__b = new ArrayBuffer(16, {maxByteLength: 32}), __t = new Float32Array(__b), __t.set([1.5, 2.5, 3.5, 4.5]), __t)",
		"(__b = new ArrayBuffer(16), __t = new Int16Array(__b), __t.set([1, -2, 3, -4, 5, 6, 7, 8]), __t)",
		"(__b = new ArrayBuffer(8), __t = new Uint8Array(__b), __t)",
		"(__b = new ArrayBuffer(8), __t = new BigInt64Array(__b), __t)"}
	for _, name := range []string{"map", "filter", "forEach", "some", "every", "find", "findIndex", "findLast", "findLastIndex", "reduce", "reduceRight"} {
		calls := append([]string{}, each...)
		if name == "reduce" || name == "reduceRight" {
			calls = append(calls, reduce...)
		}
		jsCoreMethodCalls[name] = append(jsCoreMethodCalls[name], calls...)
		jsCoreMethodSelves[name] = append(jsCoreMethodSelves[name], selves...)
		jsCoreMethodCalls[name] = append(jsCoreMethodCalls[name], mut...)
	}
}
