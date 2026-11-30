package runtime

import "testing"

// TestModByConstTiers holds % by a constant divisor, which the backends compute as an integer
// remainder for a dividend that is a non-negative integer (visaopt.ConstFRemDivisors), to the
// bytecode tier on every other dividend too: negative ones and -0 (the remainder takes the
// dividend's sign), fractions, NaN, the infinities, and integers past 2^31 and 2^53.
func TestModByConstTiers(t *testing.T) {
	src := `
function m7(x) { return x % 7; }
function mn10(x) { return x % -10; }
function m8(x) { return x % 8; }
function mbig(x) { return x % 2147483647; }
var xs = [0, -0, 1, -1, 6, 7, -7, 13, -13, 0.5, -0.5, 7.25, -7.25, 1e300, -1e300, NaN, Infinity, -Infinity,
  2147483647, 2147483648, -2147483648, 4294967295, 4294967296, 9007199254740991, 9007199254740992,
  9007199254740993, 123456789012345, -123456789012345, 4503599627370495.5];
var out = [];
for (var r = 0; r < 300; r++) {
  for (var j = 0; j < xs.length; j++) {
    var x = xs[j];
    var a = m7(x), b = mn10(x), c = m8(x), d = mbig(x);
    if (r === 299) out.push(Object.is(a, -0) ? "-0" : String(a), Object.is(b, -0) ? "-0" : String(b), String(c), String(d));
  }
}
var s = 0;
for (var i = 0; i < 100000; i++) s = (s + i % 7 + i % 8) | 0;
out.push(s, Object.is(-0 % 7, -0), Object.is(-14 % 7, -0), 14 % 7 === 0 && !Object.is(14 % 7, -0));
out.join(",")`
	runTierStringCases(t, []tierStringCase{{name: "mod", src: src, want: tierModWant}})
}

// tierModWant is what node 26 prints for the same program.
const tierModWant = "0,0,0,0,-0,-0,0,0,1,1,1,1,-1,-1,-1,-1,6,6,6,6,0,7,7,7,-0,-7,-7,-7,6,3,5,13,-6,-3,-5,-13,0.5,0.5,0.5,0.5,-0.5,-0.5,-0.5,-0.5,0.25,7.25,7.25,7.25,-0.25,-7.25,-7.25,-7.25,1,0,0,260391960,-1,-0,0,-260391960,NaN,NaN,NaN,NaN,NaN,NaN,NaN,NaN,NaN,NaN,NaN,NaN,1,7,7,0,2,8,0,1,-2,-8,0,-1,3,5,7,1,4,6,0,2,3,1,7,4194303,4,2,0,4194304,4,2,0,4194304,5,5,1,101629962,-5,-5,-1,-101629962,1.5,5.5,7.5,2097151.5,649995,true,true,true"
