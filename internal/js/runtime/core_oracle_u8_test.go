//go:build (amd64 || arm64) && coreoracle

package runtime

var jsU8HexCalls = []string{"''", "'00'", "'0a1B'", "'abc'", "'zz'", "'0g'", "'g0'", "'AB cd'", "' 00'", "'00 '", "'é'", "'abé'", "'abcé'", "'😀'", "'ab😀'", "'\\ud800a'",
	"'ff'.repeat(5000)", "'ab' + 'cd'", "'ff'.repeat(40) + 'g'", "'0123456789abcdefABCDEF'", "'/0'", "':0'", "'`0'", "'@0'", "'G0'", "'00', {}", "'00', undefined", "'00', null",
	"'00', {get alphabet() { __log.push('a'); return 'base64' }}", "'00', 5", "1", "{toString() { __log.push('s'); return '00' }}", "[]", "'zz', {get alphabet() { __log.push('a'); return 'x' }}",
	"'ff'.repeat(1100000)", "'0'.repeat(1100001)"}

var jsU8Base64Calls = []string{"''", "'AAAA'", "'QQ=='", "'QQ'", "'QUI='", "'QUI'", "'QUJD'", "'QQ==='", "'Q'", "'Q==='", "'QR=='", "'QUJ='", "'QUK='", "' Q Q = = '", "'QUJD\\n'",
	"'\\tQU\\fJD\\r'", "'QU\\vJD'", "'-_-_'", "'+/+/'", "'QUJDRA=='", "'QUJDRA'", "'QUJDREU'", "'QUJDREU='", "'='", "'=='", "'A=B='", "'QQ==QQ=='", "'QQ= ='", "'QQ=\\n='",
	"'QQ==\\n'", "'QQ=='.repeat(2)", "'é'", "'QUJDé'", "'QQ==x'", "'QUJD' + 'RA=='", "'QUJD'.repeat(30000)", "'QUJD'.repeat(300000)", "'QUJD'.repeat(280000) + 'Q'",
	"'Zm9vYmFy'", "'Zm9vYg=='", "'Zm9vYmE='", "'Zm9v YmFy'", "'Zm9vYmFy', {}", "'Zm9vYmFy', undefined", "'Zm9vYg', {lastChunkHandling: 'strict'}", "'Zm9vYg==', {lastChunkHandling: 'strict'}",
	"'Zm9vYh==', {lastChunkHandling: 'strict'}", "'Zm9vYh==', {lastChunkHandling: 'loose'}", "'Zm9vYg', {lastChunkHandling: 'stop-before-partial'}", "'Zm9vYmFy', {get alphabet() { __u.buffer.resize(2); return 'base64' }}", "'Zm9vYmFy', {get lastChunkHandling() { __u.buffer.transfer(); return 'strict' }}", "'Zm9vYmFy', {lastChunkHandling: 'stop-before-partial'}", "'Zm9vYmFyAAAA', {lastChunkHandling: 'stop-before-partial'}", "'Zm9vYmFyAA', {lastChunkHandling: 'stop-before-partial'}", "'Zm9vYmFyAA=', {lastChunkHandling: 'strict'}", "'Zm9vYmFyAA==', {lastChunkHandling: 'stop-before-partial'}", "'Zm9vYmFyAB==', {lastChunkHandling: 'strict'}", "'Zm9vYmFyAAE=', {lastChunkHandling: 'strict'}", "'Zm9vYmFyAAE', {lastChunkHandling: 'stop-before-partial'}", "'Zm9vYmFyAAE', {lastChunkHandling: 'loose'}", "'Zm9vYg=', {lastChunkHandling: 'stop-before-partial'}", "'Zm9vYg= ', {lastChunkHandling: 'strict'}", "'-_-_-_', {alphabet: 'base64url', lastChunkHandling: 'strict'}", "'QUJD', {lastChunkHandling: 'bogus'}", "'Zm9vYg==', {lastChunkHandling: 'stop-before-partial'}",
	"'-_8', {alphabet: 'base64url'}", "'+/8', {alphabet: 'base64url'}", "'-_8'", "'+/8'", "'AA', {alphabet: 'other'}", "'AA', {alphabet: 5}", "'AA', null", "'AA', 5", "'AA', 'x'",
	"'AA', {get alphabet() { __log.push('a'); return 'base64' }, get lastChunkHandling() { __log.push('l'); return 'loose' }}", "1", "{toString() { __log.push('s'); return 'QQ==' }}", "[]",
	"'Q'.repeat(1400000)", "'AAAA'.repeat(400000)", "'-_-_'.repeat(400000), {get alphabet() { __log.push('a'); return 'base64url' }, get lastChunkHandling() { __log.push('l'); return 'strict' }}"}

func init() {
	jsCoreMethodCalls["toBase64"] = jsU8ToBase64Calls
	jsCoreMethodCalls["fromHex"] = jsU8HexCalls
	jsCoreMethodCalls["setFromHex"] = jsU8HexCalls
	jsCoreMethodCalls["fromBase64"] = jsU8Base64Calls
	jsCoreMethodCalls["setFromBase64"] = jsU8Base64Calls
	jsCoreSelves["Uint8Array.prototype"] = append(jsCoreSelves["Uint8Array.prototype"], "new Uint8Array(1)", "new Uint8Array(2)", "new Uint8Array(3)", "new Uint8Array(4)", "new Uint8Array(6)", "new Uint8Array(8)",
		"(__b = new ArrayBuffer(2, {maxByteLength: 8}), new Uint8Array(__b))", "new Uint8Array(new ArrayBuffer(16), 3, 5)",
		"(ArrayBuffer.prototype.transferToImmutable ? new Uint8Array(new Uint8Array([1, 2]).buffer.transferToImmutable()) : new Uint8Array(1))",
		"(__u = new Uint8Array(new ArrayBuffer(8, {maxByteLength: 16})), __u)", "new Uint8Array(300000)", "new Uint8Array(1200000)")
}

var jsU8ToBase64Calls = []string{"", "undefined", "{}", "{alphabet: 'base64url'}", "{alphabet: 'base64'}", "{omitPadding: true}", "{omitPadding: false}", "{alphabet: 'base64url', omitPadding: true}",
	"{omitPadding: 1}", "{omitPadding: 'false'}", "{omitPadding: 0}", "{alphabet: 'other'}", "{alphabet: 5}", "{alphabet: null}", "null", "5", "'x'", "true", "[]", "{alphabet: undefined}",
	"{get alphabet() { __log.push('a'); return 'base64url' }, get omitPadding() { __log.push('o'); return true }}",
	"{get alphabet() { throw new Error('alpha') }}", "{get omitPadding() { throw new Error('omit') }}", "{alphabet: {toString() { return 'base64' }}}", "{get alphabet() { __u.buffer.resize(2); return 'base64url' }}", "{get omitPadding() { __u.buffer.transfer(); return true }}",
	"{get lastChunkHandling() { __u.buffer.resize(1); return 'loose' }}", "{get alphabet() { __log.push('g'); __u.buffer.resize(5); return 'base64' }}",
	"new Proxy({}, {get(t, k) { __log.push(String(k)); return undefined }})", "Object.create({alphabet: 'base64url'})"}
