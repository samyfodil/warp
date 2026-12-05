package goutil

// LibObject is implemented by the Go data (js.Runtime.SetHostData) of an object that node's lib
// makes in JavaScript. Structured clone and postMessage take such an object by its own properties,
// and by the transfer mode its lib may mark it with, as they take any object of a JS class; other Go
// data stands for a binding's object, a C++ BaseObject.
type LibObject interface{ LibObject() }
