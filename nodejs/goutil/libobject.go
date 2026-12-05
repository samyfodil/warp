package goutil

import "github.com/samyfodil/warp/js"

// LibObject is implemented by the Go data (js.Runtime.SetHostData) of an object that node's lib
// makes in JavaScript. Structured clone and postMessage take such an object by its own properties,
// and by the transfer mode its lib may mark it with, as they take any object of a JS class; other Go
// data stands for a binding's object, a C++ BaseObject.
type LibObject interface{ LibObject() }

var transferables []func(js.Value) bool

// RegisterTransferable makes the objects is takes transferable to structured clone and postMessage,
// as node's lib marks its objects with markTransferMode(obj, false, true) as it makes them, for a
// package that tells its objects apart by what it keeps on them (a brand): a mark would cost every
// object a property. It is for a package's init.
func RegisterTransferable(is func(js.Value) bool) { transferables = append(transferables, is) }

// Transferable reports whether a test RegisterTransferable registered takes o.
func Transferable(o js.Value) bool {
	for _, is := range transferables {
		if is(o) {
			return true
		}
	}
	return false
}
