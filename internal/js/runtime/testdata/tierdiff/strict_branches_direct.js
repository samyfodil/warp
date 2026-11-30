// Strict-equality branches in small functions called directly, the odd value arriving early or after
// a warm-up (the first, alone in a program, is how the forced second tier took the wrong edge).
function a1(x) { if (x === 8) { return "T"; } return "F"; }
print("a1", a1(1), a1(2), a1(3), a1(4), a1(undefined), a1(undefined), a1("8"), a1(8));
function a2(x) { if (x === 8) { return "T"; } return "F"; }
print("a2", a2(undefined), a2(undefined), a2(1), a2(undefined));
function a3(x) { if (x === 8) { return "T"; } return "F"; }
print("a3", a3(1), a3(undefined));
function a4(x) { if (x === 8) { return "T"; } return "F"; }
for (var i = 0; i < 100; i++) a4(i);
print("a4", a4(undefined), a4("8"), a4(8));
var hits = 0;
function a5(x) { if (x === 8) { hits++; } return hits; }
print("a5", a5(1), a5(undefined), a5(undefined), a5("8"), a5(8), a5(null), a5(8.5));
