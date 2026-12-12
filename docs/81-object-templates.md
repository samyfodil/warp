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

## 5. Properties: Template::Set and a boilerplate

`t.Set(name, value)` is V8's `Template::Set`: every instance gets an own data property `name` (a
string or symbol) holding `value` (a primitive, as V8 requires), enumerable, configurable and
writable, in the order of the calls; integer keys come first in own-key order, as in any object.
`t.NewInstanceWith(proto, values...)` is `NewInstance` with those properties holding `values`
instead, one per `Set` in its order. An embedder that would make an object and then set its
properties one at a time (node's constructors in Go, docs/85) gets it born with them.

V8 caches a template's first instance and clones it. A template with properties and no hooks does
the same here: its first instance makes a boilerplate (`vm.TemplateBoilerplate`), an object holding
the properties in one exact-fit cell, the cell a template object literal (`newObjectLit`) is born
in; each instance is one allocation and a copy of its body (`vm.BoilerplateInstance`), the values
written over it, the shape kept when the prototype is the boilerplate's. The boilerplate is a root
(`vm.objTemplates`) until a later `Set` releases it. Only a template of at most 31 properties has
one: an object of 32 keeps a hash index, which no copy may share, so a larger template's instances
gain theirs one at a time. A template with hooks adds the properties to each instance before an
interceptor sees it.

`t.Configure(obj, values...)` gives an object that already exists the template's properties, as V8
configures an API constructor's receiver from its instance template (`ApiNatives::ConfigureInstance`):
node's `OutgoingMessage.call(this)` from `new ServerResponse`, whose receiver JavaScript made. It is
the assignment of each property in turn, done as appends (`vm.ConfigureInstance`) with no lookup on
the receiver: it has no own property yet, and a name its chain holds as a writable data property
(node's `EventEmitter.prototype._events`) or not at all is one an assignment defines on it; the chain
cache answers the names no object of the chain has, so the chain is walked once per name. Any other
receiver, or a name the chain holds as an accessor or a read-only property, where an assignment is
no definition, is refused with nothing done, and the caller assigns them one at a time.
