// The type name of a method call's frame, against node's (frame_type_names_node.txt): a function
// receiver's debug name (a "name" redefined to a string, else the name it was made with), the debug
// name of the function an object or a generator was made by, and the fallbacks when those are empty.
var out = [];
const name = (l) => {
  l = l.trim().replace(/^at /, '').replace(/ \(.*\)$/, '');
  return /:\d+:\d+$/.test(l) ? '<loc>' : l;
};
const top = (e) => e.stack.split('\n').slice(1, 3).map(name).join(' < ');
const t = (tag, f) => { try { f(); out.push(tag + ': none'); } catch (e) { out.push(tag + ': ' + top(e)); } };
const thrower = function () { throw new Error('x'); };

function F() {}
F.m = thrower;
t('userFnStatic', () => F.m());
class A { static m() { throw new Error('x'); } }
t('classStatic', () => A.m());
class B extends A {}
t('subclassStatic', () => B.m());
const anon = (() => function () {})();
anon.m = thrower;
t('anonFnStatic', () => anon.m());
const bound = F.bind(null);
bound.m = thrower;
t('boundStatic', () => bound.m());
const arrow = () => {};
arrow.m = thrower;
t('arrowStatic', () => arrow.m());
function G() {}
Object.defineProperty(G, 'name', { value: 'Renamed' });
G.m = thrower;
t('renamedStatic', () => G.m());
function H() {}
Object.defineProperty(H, 'name', { value: 42 });
H.m = thrower;
t('numNameStatic', () => H.m());
const o2 = {};
o2.fn = function () {};
o2.fn.m = thrower;
t('inferredFnStatic', () => o2.fn.m());
function D() {}
delete D.name;
D.m = thrower;
t('deletedNameStatic', () => D.m());
function E() {}
Object.defineProperty(E, 'name', { get() { return 'Getter'; } });
E.m = thrower;
t('getterNameStatic', () => E.m());
class S { static name() {} static m() { throw new Error('x'); } }
t('classMethodName', () => S.m());
class SF { static name = 'Field'; static m() { throw new Error('x'); } }
t('classFieldName', () => SF.m());
function Same() {}
Same.Same = thrower;
t('sameName', () => Same.Same());
function Pre() {}
Pre.m = function PreM() { throw new Error('x'); };
t('prefixName', () => Pre.m());
const asyncF = async function AF() {};
asyncF.m = thrower;
t('asyncFnStatic', () => asyncF.m());
function* GF() {}
GF.m = thrower;
t('genFnStatic', () => GF.m());

t('arrayFromCb', () => Array.from([1], () => { throw new Error('x'); }));
t('arrayFromCall', () => Array.from.call(F, [1], () => { throw new Error('x'); }));
t('arrayFromCallObj', () => Array.from.call({}, [1], () => { throw new Error('x'); }));
t('objectKeys', () => Object.keys(new Proxy({}, { ownKeys() { throw new Error('x'); } })));
t('jsonParse', () => JSON.parse('[1]', () => { throw new Error('x'); }));
t('mathMax', () => Math.max({ valueOf() { throw new Error('x'); } }));
t('mathOnFn', () => Math.max.call(thrower, { valueOf() { throw new Error('x'); } }));
t('mapGroupBy', () => Map.groupBy([1], () => { throw new Error('x'); }));
t('stringRaw', () => String.raw({ get raw() { throw new Error('x'); } }));
t('symbolFor', () => Symbol.for({ toString() { throw new Error('x'); } }));
function F2(ex) { ex(() => {}, () => {}); throw new Error('x'); }
t('promiseResolve', () => Promise.resolve.call(F2, 1));
t('dateUTC', () => Date.UTC({ valueOf() { throw new Error('x'); } }));
t('numberParse', () => Number.parseFloat({ toString() { throw new Error('x'); } }));
t('objectAssign', () => Object.assign({}, { get a() { throw new Error('x'); } }));
t('arrayProtoMap', () => [1].map(() => { throw new Error('x'); }));
const o = { m: thrower };
t('objMethod', () => o.m());

function* gen() { throw new Error('x'); }
t('genNext', () => gen().next());
const go = { *[Symbol.iterator]() { throw new Error('x'); } };
t('genSymNext', () => go[Symbol.iterator]().next());
const gm = { *named() { throw new Error('x'); } };
t('genMethodNext', () => gm.named().next());
const ganon = (() => function* () { throw new Error('x'); })();
t('genAnonNext', () => ganon().next());
class GC { *g() { throw new Error('x'); } }
t('genClassNext', () => new GC().g().next());
t('aggIter', () => new AggregateError({ *[Symbol.iterator]() { throw new Error('x'); } }, 'm'));
t('arrayFromGen', () => Array.from({ *[Symbol.iterator]() { throw new Error('x'); } }));
t('spreadGen', () => [...{ *[Symbol.iterator]() { throw new Error('x'); } }]);
function* gn() { throw new Error('x'); }
Object.defineProperty(gn, 'name', { value: 'zz' });
t('genRenamed', () => gn().next());
function* gd() { throw new Error('x'); }
delete gd.name;
t('genDeleted', () => gd().next());
function* gnum() { throw new Error('x'); }
Object.defineProperty(gnum, 'name', { value: 7 });
t('genNumName', () => gnum().next());
const k = 'dyn';
t('genComputed', () => ({ *[k]() { throw new Error('x'); } })[k]().next());
const holder = {};
holder.gen = function* () { throw new Error('x'); };
t('genInferred', () => holder.gen().next());
function* gp() { throw new Error('x'); }
const gpo = gp();
Object.setPrototypeOf(gpo, { constructor: function Other() {} });
t('genProtoSwap', () => Object.getPrototypeOf(Object.getPrototypeOf(gp())).next.call(gpo));
function* gr() { yield 1; }
const gi = gr();
gi.next();
gi.m = thrower;
t('genObjMethod', () => gi.m());

function FR() {}
Object.defineProperty(FR, 'name', { value: 'Q' });
const i1 = new FR();
i1.m = thrower;
t('newRenamed', () => i1.m());
function P() {}
const pp = { constructor: P };
Object.defineProperty(P, 'name', { value: 'PR' });
const i2 = Object.create(pp);
i2.m = thrower;
t('ctorPropRenamed', () => i2.m());
function DD() {}
delete DD.name;
const i3 = new DD();
i3.m = thrower;
t('newDeleted', () => i3.m());
const h2 = {};
h2.K = function () {};
const i4 = new h2.K();
i4.m = thrower;
t('newInferred', () => i4.m());
class CR0 {}
Object.defineProperty(CR0, 'name', { value: 'CR' });
const i5 = new CR0();
i5.m = thrower;
t('classRenamed', () => i5.m());

// An object a constructor made for another new.target is named by its chain (V8's map of it is not
// new_target_is_base): a derived class's instance, and Reflect.construct's.
class Base0 {}
class D0 extends Base0 { m() { throw new Error('x'); } }
delete D0.prototype.constructor;
t('derivedNoCtor', () => new D0().m());
class D1 extends Base0 { m() { throw new Error('x'); } }
Object.defineProperty(D1.prototype, 'constructor', { get() { return Base0; } });
t('derivedCtorGetter', () => new D1().m());
class N0 { m() { throw new Error('x'); } }
delete N0.prototype.constructor;
t('newTargetSelf', () => Reflect.construct(N0, [], N0).m());
t('newTargetOther', () => Reflect.construct(Base0, [], N0).m());
t('newTargetError', () => N0.prototype.m.call(Reflect.construct(Error, [], N0)));
t('newTargetOtherProtoChanged', () => { const o = Reflect.construct(Base0, [], N0); Object.setPrototypeOf(o, N0.prototype); o.m(); });

// A function whose prototype a script replaced before its first construct names what it makes, as
// V8's initial map has the function as its constructor: a literal prototype and a null-prototype one.
function RP() {}
RP.prototype = { m() { throw new Error('x'); } };
t('replacedProto', () => new RP().m());
function RN() {}
RN.prototype = Object.create(null);
const i6 = new RN();
i6.m = thrower;
t('replacedNullProto', () => i6.m());

const typeNames = (f) => {
  const p = Error.prepareStackTrace;
  Error.prepareStackTrace = (e, cs) => cs.slice(0, 2).map((c) => c.getTypeName() + '|' + c.getFunctionName() + '|' + c.getMethodName()).join(' < ');
  try { f(); } catch (e) { return e.stack; } finally { Error.prepareStackTrace = p; }
};
out.push('getTypeName classStatic: ' + typeNames(() => A.m()));
out.push('getTypeName userFnStatic: ' + typeNames(() => F.m()));
out.push('getTypeName arrayFrom: ' + typeNames(() => Array.from([1], () => { throw new Error('x'); })));
out.push('getTypeName genNext: ' + typeNames(() => gen().next()));
out.push('getTypeName newRenamed: ' + typeNames(() => i1.m()));

async function* ag() { throw new Error('x'); }
ag().next().catch((e) => out.push('asyncGen: ' + top(e)));
