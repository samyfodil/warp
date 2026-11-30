package js

// HostFunctionCount is how many host functions the Runtime has made: the VM's host function table
// holds one entry per NewFunction, NewMethod, NewConstructor and their scoped forms, for the life
// of the Runtime. A host function made per call grows it without bound; Bind makes one per call
// from a shared function instead.
func (r *Runtime) HostFunctionCount() int { return r.vm.HostFuncCount() }
