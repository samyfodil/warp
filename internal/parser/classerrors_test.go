package parser

import (
	"errors"
	"testing"
)

func TestClassEarlyErrors(t *testing.T) {
	bad := []string{
		`class C { get constructor(){} }`,                                          // accessor constructor
		`class C { *constructor(){} }`,                                             // generator constructor
		`class C { async constructor(){} }`,                                        // async constructor
		`class C { #constructor(){} }`,                                             // private #constructor
		`class C { static prototype(){} }`,                                         // static method named prototype
		`class C { static get prototype(){} }`,                                     // static accessor named prototype
		`class C { static prototype = 1 }`,                                         // static field named prototype
		`class C { constructor(){} constructor(){} }`,                              // two constructors
		`class C { #x; #x; }`,                                                      // duplicate private field
		`class C { #x(){} #x(){} }`,                                                // duplicate private method
		`class C { constructor(){} #m(){} get #m(){} }`,                            // private method + accessor same name
		`class C { x = arguments }`,                                                // arguments in field init
		`class C { x = () => arguments }`,                                          // arguments via arrow in field init
		`class C { static x = arguments }`,                                         // arguments in static field init
		`class C { x = super() }`,                                                  // super call in field init
		`class C extends B { x = {} == super() }`,                                  // super call nested in field init
		`class C { constructor(){} foo = "constructor" in this; constructor = 1 }`, // field named constructor
		// `arguments` reached through assorted expression/statement shapes (walker coverage).
		`class C { x = [arguments] }`,
		`class C { x = {a: arguments} }`,
		`class C { x = f(arguments) }`,
		`class C { x = a ? arguments : b }`,
		`class C { x = arguments.length }`,
		`class C { x = arguments[0] }`,
		`class C { x = -arguments }`,
		`class C { x = arguments || b }`,
		`class C { x = new C(arguments) }`,
		`class C { x = (b, arguments) }`,
		`class C { x = [...arguments] }`,
		`class C { x = ` + "`${arguments}`" + ` }`,
		`class C { x = (() => { if (b) return arguments; })() }`,
		`class C { x = (() => { for (;;) { arguments; } })() }`,
		`class C { x = (() => { try { arguments } catch(e){} })() }`,
		`class C { x = (() => { var y = arguments; })() }`,
		`class C { x = a?.[arguments] }`,
		// `super(...)` only valid directly in a derived constructor.
		`class C extends B { method(){ super() } }`,
		`class C extends B { get method(){ super() } }`,
		`class C extends B { *method(){ super() } }`,
		`class C extends B { async method(){ super() } }`,
		`class C extends B { #method(){ super() } }`,
		`class C extends B { static m(){ super() } }`,
		`class C { constructor(){ super() } }`,
		`class C extends B { static { super() } }`,
	}
	for _, s := range bad {
		_, err := Parse("t.js", s)
		if err == nil {
			t.Errorf("invalid class accepted: %q", s)
		} else if errors.Is(err, ErrUnsupported) {
			t.Errorf("got ErrUnsupported, want SyntaxError: %q", s)
		}
	}
	good := []string{
		`class C { constructor(){} }`,
		`class C { get x(){} set x(v){} }`,                                                 // accessor pair
		`class C { get #x(){} set #x(v){} }`,                                               // private accessor pair
		`class C { static constructor(){} }`,                                               // static constructor is fine
		`class C { prototype(){} }`,                                                        // instance method named prototype
		`class C { ["constructor"](){} }`,                                                  // computed key not statically checked
		`class C { x = function(){ return arguments } }`,                                   // arguments in a nested function is fine
		`class C extends B { constructor(){ super() } }`,                                   // super in a derived constructor
		`class C { x = class extends B { constructor(){ super() } } }`,                     // super in a nested class's constructor
		`class C extends B { constructor(){ (() => super())() } }`,                         // arrow inherits ctor super
		`class C extends B { m(){ super.x() } }`,                                           // super.prop is fine in any method
		`class C extends B { m(){ return class extends D { constructor(){ super() } } } }`, // nested derived ctor
	}
	for _, s := range good {
		if _, err := Parse("t.js", s); err != nil {
			t.Errorf("valid class rejected: %q -> %v", s, err)
		}
	}
}
