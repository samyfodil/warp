# 81. Object templates: undetectable and callable embedder objects

Status: done.

## 1. What an embedder needs

A browser makes objects JavaScript cannot make: `document.all` (HTMLAllCollection) is callable,
intercepts its indexed and named properties, and has ECMAScript's [[IsHTMLDDA]] internal slot
(Annex B.3.6): `typeof` gives "undefined", ToBoolean gives false, and `==` takes it as equal to null
and undefined. Old scripts test `if (document.all)` to find old IE, and library code tests
`x !== document.all` to tell document.all from undefined.

V8 gives an embedder these through `ObjectTemplate`: `SetHandler` (named and indexed interceptors),
`SetCallAsFunctionHandler` and `MarkAsUndetectable`. Blink builds HTMLAllCollection from all three.
warp has the interceptors (`NewInterceptedObject`, docs/57); this adds the other two, behind one
`js.ObjectTemplate` in V8's shape. The engine keeps no browser object: the slot is a generic
capability, and document.all is the embedder's.

## 2. The API

    t := r.NewObjectTemplate()
    t.SetHandler(named, indexed)          // either nil
    t.SetCallAsFunctionHandler(fn)        // fn's FunctionCall.Data is the object called (V8's Holder)
    t.MarkAsUndetectable()
    obj, err := t.NewInstance(proto)

An instance with a call handler is callable but no function: it has no own `length` or `name`, its
prototype is `proto`, and it is no constructor (`new` and `extends` throw). With neither interceptor
it is that object itself; with one it is an intercepted object (a proxy over it, as
`NewInterceptedObject` makes).

A store to an intercepted object whose setter declines is OrdinarySet over the own property the query
reports: a read-only one refuses, which a strict store throws for, as V8 answers a WebIDL indexed
property with no setter. Before, the store fell through to the object behind the interceptor.

test262's `$262.IsHTMLDDA` (internal/test262) is such an instance: undetectable, callable, returning
null for no argument or the empty string.

## 3. The mark

An undetectable object carries `value.ObjUndetectableAux` in its cell header's Aux. An object cell's
Aux has only its high byte in use (`ObjCapExtraByteOff`), so no layout grows and nothing else moves.
The mark is set once, at `NewInstance`, and never cleared; only the object the embedder gets is
marked, not the proxy's target.

Every site that answers ToBoolean, `typeof` or a kind test of an object or a function reads the byte:

| operation | an undetectable object |
|---|---|
| ToBoolean (`if`, `!`, `&&`, `\|\|`, `?:`, `Boolean()`) | false |
| `typeof` | "undefined" |
| `==` / `!=` with null or undefined | equal |
| `===`, `??`, `?.`, a property access, a call | an ordinary object |

The compiler folds `typeof x === "…"` and `x == null` to kind-set tests (`OpTypeofIs`,
`OpNullishTest`): bit k of the mask holds when kind k satisfies the test. An undetectable object
tests as bit `value.KindBitUndetectable`, KindElemDesc's bit, a kind no tested value has. The typeof
name of that kind is "undefined", so the masks of `typeof x === "undefined"` already hold it; a loose
`== null` mask gains it; a strict `=== undefined` and the `"object"` and `"function"` masks lack it.

## 4. Tiers

| tier | change |
|---|---|
| interpreter | `vm.toBoolean`, `vm.typeOf`, `OpTypeofIs`, `OpNullishTest`, `abstractEquals` |
| baseline templates (amd64, arm64) | the truthiness branch (`OpJumpIfTrue/False`, `OpNot`), `OpTypeof`, `OpNullishTest` (and `OpTypeofIs`, which links as one): an object or function reads the byte, a marked one takes the slow path or the "undefined" answer |
| jitcore | `handTruthy` |
| tier2 / hot | `OpTruthy` and `OpKindIs` read the byte on an object or function |
| generated kernels | `truthy` (descriptor fields) and `jsTruthy` |

Loose `==` and `!=` have no machine-code path; they run `abstractEquals` on every tier.

A kind test whose mask answers an object, a function and an undetectable object alike (`typeof x ===
"number"`, `x === null`) reads no byte. The others pay one byte load, on a line the object's next use
reads anyway.
