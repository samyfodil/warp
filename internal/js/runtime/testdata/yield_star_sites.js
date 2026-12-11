// What V8's CallPrinter prints for a yield* whose operand fails to iterate: "yield* (intermediate
// value)", and then, as finding the yield* does not stop it, what every node around it prints after
// it up to the generator, and three statements more in an async generator. Each case prints its
// message and the frame of the generator.
const out = [];
const f = () => 5;
const o = { x: 5, f };
const five = 5;
const nf = 5;
let z;
const nx = () => ({ [Symbol.iterator]() { return { next: 1 }; } });
const anx = () => ({ [Symbol.asyncIterator]() { return { next: 1 }; } });
const cases = {
  lit: function* () { yield* 5; },
  id: function* () { yield* five; },
  paren: function* () { yield* (five); },
  call: function* () { yield* f(); },
  member: function* () { yield* o.x; },
  method: function* () { yield* o.f(); },
  trail: function* () { yield* f(); five; },
  trailEmpty: function* () { yield* f(); ; function q() {} five; },
  trailReturn: function* () { yield* f(); return five + 1; },
  binaryLeft: function* () { const r = (yield* f()) + five; },
  binaryRight: function* () { const r = five * (yield* f()); },
  notCallable: function* () { yield* nf(); },
  assign: function* () { z = yield* 5; },
  assignCall: function* () { z = yield* f(); },
  compound: function* () { z += yield* f(); five; },
  memberStore: function* () { (yield* f()).x = five; },
  memberStoreKey: function* () { o[yield* f()] = five; },
  inIf: function* () { if (five) { yield* f(); five; } five; },
  inIfElse: function* () { if (five) { yield* f(); } else { five; } },
  inIfCond: function* () { if (yield* f()) five; else five; },
  inTry: function* () { try { yield* f(); } catch (e) { throw e; } finally { five; } },
  inCatch: function* () { try { throw 1; } catch (e) { yield* f(); five; } finally { five; } },
  inFinally: function* () { try { five; } finally { yield* f(); five; } },
  inCall: function* () { o.f(yield* f(), five, five); },
  inCallee: function* () { (yield* f())(five); },
  inNew: function* () { new o.f(five, yield* f(), five); },
  inArr: function* () { [yield* f(), five, o.x]; },
  inArrHole: function* () { [yield* f(), , five]; },
  inObj: function* () { ({ a: yield* f(), b: five }); },
  inMember: function* () { (yield* f()).x; },
  inIndex: function* () { o[yield* f()]; },
  inCond: function* () { five ? yield* f() : five; },
  inCondTest: function* () { (yield* f()) ? five : five; },
  inSeq: function* () { (yield* f(), five, o.x); },
  inUnary: function* () { -(yield* f()); five; },
  inTypeof: function* () { typeof (yield* f()); },
  inTemplate: function* () { `a${yield* f()}b${five}c${o.x}`; },
  inSpread: function* () { o.f(...(yield* f()), five); },
  inDecl: function* () { const a = yield* f(), b = five; let c; var d; },
  inVar: function* () { var a = yield* f(), b, c = five; five; },
  inWhile: function* () { while (yield* f()) { five; } five; },
  inDoWhile: function* () { do { yield* f(); five; } while (five); five; },
  inFor: function* () { for (let i = yield* f(); i < five; i++) { five; } },
  inForTest: function* () { for (let i = 0; yield* f(); i++) { five; } },
  inForBody: function* () { for (;;) { yield* f(); five; } },
  inForOf: function* () { for (const v of yield* f()) { five; } },
  inForOfBody: function* () { for (const v of [1]) { yield* f(); five; } five; },
  inForIn: function* () { for (const k in yield* f()) { five; } },
  inSwitch: function* () { switch (yield* f()) { case 1: five; five; case 2: five; default: five; } },
  inSwitchCase: function* () { switch (five) { case 5: yield* f(); five; case 2: five; default: five; } },
  inLabel: function* () { l: { yield* f(); five; } five; },
  inReturn: function* () { return yield* f(); },
  inThrow: function* () { throw yield* f(); },
  inYield: function* () { yield yield* f(); five; },
  nextNotFn: function* () { yield* nx(); five; },
  agen: async function* () { yield* f(); },
  agen2: async function* () { yield* f(); five; },
  agenLit: async function* () { yield* 5; },
  agenNx: async function* () { yield* anx(); },
  agenSyncNx: async function* () { yield* nx(); },
  agenCall: async function* () { o.f(yield* f()); },
  agenIf: async function* () { if (five) { yield* f(); five; } five; },
};
class K {
  *gen() { yield* f(); five; }
  static *sgen() { five; yield* o.f(); }
  async *agen() { yield* f(); }
}
const ob = { *gen() { yield* o.f(); five; five; } };
cases.classGen = () => new K().gen();
cases.classStatic = () => K.sgen();
cases.classAsync = () => new K().agen();
cases.objMethod = () => ob.gen();
const first = (s) => {
  const l = String(s).split('\n')[1];
  return l === undefined ? '' : l.trim().replace(/ \(.*?(:\d+:\d+)\)$/, ' $1').replace(/^at .*?(:\d+:\d+)$/, 'at <anon>$1');
};
(async () => {
  for (let round = 0; round < 2; round++) {
    for (const [k, g] of Object.entries(cases)) {
      let s;
      try { await g().next(); s = 'ok'; } catch (e) { s = e.constructor.name + ': ' + e.message + ' | ' + first(e.stack); }
      out.push(k + ': ' + s);
    }
  }
})().then(() => { if (typeof process === 'object') console.log(out.join('\n')); });
