package runtime

import "testing"

// TestDateKernels: Date.UTC, setTime and the UTC setters with every count of arguments, values that
// overflow a field into the next, round, are not finite, reach either end of the time values or need a
// conversion, on valid and invalid dates (whose setters but setUTCFullYear stay invalid), and
// toISOString, toUTCString and toGMTString at both ends of the years, warmed so machine code calls
// their kernels. A conversion that changes the Date leaves the setter on the time value it read
// first. The want (the count, a hash of all of them, and the first and last ones) is what node
// v26.0.0 prints.
func TestDateKernels(t *testing.T) {
	runTierStringCases(t, []tierStringCase{{"date kernels", `(function(){
var out = [];
var vals = [0, -1, 8.64e15, -8.64e15, NaN, 951782400000, -62198755200001, 1732560000000, 253402300799999, -86400000 * 146097 * 3 - 1];
var args = [[], [1], [1, 2], [1, 2, 3], [1, 2, 3, 4], [-1], [1e9], [NaN], [-0], [1.9], [-1.9], [2**40], [2**53], [1e300], [undefined], [null], [true], ['5'],
  [275760, 8, 13], [-271821, 3, 19], [1e17, -12e17], [2000, 1, 29], [1900, 1, 29], [-1, -13, -400], [24, 60, 60, 1000], [0.5, -0.5], [99], [-0.5, 7]];
var ms = ['setUTCMilliseconds', 'setUTCSeconds', 'setUTCMinutes', 'setUTCHours', 'setUTCDate', 'setUTCMonth', 'setUTCFullYear', 'setTime'];
function call(d, m, a) {
  switch (a.length) {
  case 0: return d[m]();
  case 1: return d[m](a[0]);
  case 2: return d[m](a[0], a[1]);
  case 3: return d[m](a[0], a[1], a[2]);
  default: return d[m](a[0], a[1], a[2], a[3]);
  }
}
function utc(a) {
  switch (a.length) {
  case 0: return Date.UTC();
  case 1: return Date.UTC(a[0]);
  case 2: return Date.UTC(a[0], a[1]);
  case 3: return Date.UTC(a[0], a[1], a[2]);
  default: return Date.UTC(a[0], a[1], a[2], a[3], 59, 59, 999);
  }
}
function hash(s) { var h = 0x811c9dc5; for (var i = 0; i < s.length; i++) h = Math.imul(h ^ s.charCodeAt(i), 16777619) >>> 0; return h; }
for (var r = 0; r < 3; r++) {
  out.length = 0;
  for (var v of vals) for (var m of ms) for (var a of args) { var d = new Date(v); var x = call(d, m, a); out.push(Object.is(x, d.getTime()) ? x : 'BAD') }
  for (var a of args) out.push(utc(a));
  for (var v of vals) { var d = new Date(v); try { out.push(d.toISOString()) } catch (e) { out.push(e.name) } out.push(d.toUTCString(), d.toGMTString()) }
  for (var i = 0; i < 200; i++) { var d = new Date(0); d.setUTCHours(i, i * 7, i * 13, i * 101); out.push(d.toISOString()); d.setUTCFullYear(1600 + i * 3, i % 14 - 1, i % 33); out.push(d.toUTCString()) }
}
var vo = new Date(0); out.push(vo.setUTCHours({valueOf() { vo.setTime(5e6); return 1 }}), vo.getTime());
var vn = new Date(NaN); out.push(vn.setUTCMinutes({valueOf() { vn.setTime(7); return 1 }}), vn.getTime());
var vy = new Date(NaN); out.push(vy.setUTCFullYear(2020), vy.toISOString());
var s = out.join(',');
return out.length + ':' + hash(s) + ':' + out.slice(0, 40).join(',') + ':' + out.slice(-6).join(',');
})()`,
		`2704:283684965:NaN,1,1,1,1,-1,1000000000,NaN,0,1,-1,1099511627776,NaN,NaN,NaN,0,1,5,275760,-271821,NaN,2000,1900,-1,24,0,99,0,NaN,1000,1002,1002,1002,-1000,1000000000000,NaN,0,1000,-1000,1099511627776000:3600000,3600000,NaN,7,1577836800000,2020-01-01T00:00:00.000Z`},
		// MakeDay as V8 computes it: a year past ±1e6 or a month past ±1e7, before truncation, is NaN, and
		// the days before a year before -399,999 count from a truncated quotient.
		{"makeday limits", `(function(){ var r; for (var k = 0; k < 3; k++) r = (function(){
var cases = [[1e6, -9e6], [1e6, -11e6], [1000000.5, -9e6], [999999.9, -9e6], [1e6, -1e7], [1e6, -10000000.5], [-1e6, 1e7], [-1e6, 10000000.5],
  [-1e6, 1e7 - 1], [2000, 0, 1.5], [2000, 0, -1.5], [2000, 0, 1e15], [2000, 0, 1e300], [-1e6, 0, 1, 8777000000], [-1e6, 0, 1, 8766000000], [-999999, 11, 31, 8766000000],
  [-1e6, 9999999, 1], [-1e6, 1e7, 1, 0, 0, 0, 0], [275760, 8, 13], [-271821, 3, 20], [2000.9, 0.9], [-0.9, 0], [1e6, -1e7, 1e9], [1e6, -1e7, 1, 1e10]];
var out = [];
for (var c of cases) out.push(Date.UTC.apply(null, c));
var d = new Date(0); out.push(d.setUTCFullYear(1e6, -9e6), d.setUTCFullYear(1000000.5, -9e6), d.setUTCMonth(-1e7 - 1), d.setUTCDate(2.7), d.setUTCDate(-2.7));
return out.join(',');
})(); return r })()`, `7827070780800000,NaN,NaN,7827039244800000,5197324780800000,NaN,-5321659305600000,NaN,-5321661897600000,946684800000,946512000000,NaN,NaN,-21919132800000,-61519132800000,-61456147200000,-5321661897600000,-5321659305600000,8640000000000000,-8640000000000000,946684800000,-2208988800000,NaN,NaN,7827070780800000,NaN,NaN,NaN,NaN`}})
}
