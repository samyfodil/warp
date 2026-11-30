// Derived constructors whose this is initialized by super() called directly, from an arrow (as an
// immediately invoked one, inside try/finally, inside for-of), and returned early: this lives in a
// box the arrow writes, so a tier must read it again after any call.
class A { constructor(v) { this.a = v; } }
class B0 extends A { constructor() { super(0); this.b = 1; } }
class B1 extends A { constructor() { var f = () => super(1); f(); this.b = 2; } }
class B2 extends A { constructor() { (() => super(2))(); this.b = 3; } }
class B3 extends A { constructor() { try { (() => { super(3); })(); } finally { this.b = 4; } } }
class B4 extends A { constructor() { for (var x of [1]) { (() => super(x))(); } return; } }
class B5 extends A { constructor(k) { if (k) { (() => super(5))(); } else { super(6); } this.b = k; } }
class B6 extends A { constructor() { try { this.b = 1; } catch (e) { super(7); this.b = e.constructor.name; } } }
var out = [];
for (var i = 0; i < 4; i++) {
  for (var C of [B0, B1, B2, B3, B4, B5, B6]) {
    try { var o = new C(i & 1); out.push(o.a + ":" + o.b); } catch (e) { out.push(C.name + " " + e.constructor.name); }
  }
}
print(out.join(" "));
