package runtime

// The console every realm has, V8's (builtins-console.cc): its methods hand their arguments to the
// embedder's ConsoleDelegate and do nothing without one. console.context(name) makes a console whose
// calls carry a context id and name; console.createTask(name) makes a task whose run(f) calls f.

import (
	"github.com/samyfodil/warp/internal/value"
)

// ConsoleDelegate receives the console's calls (V8's debug::ConsoleDelegate). method is the
// console method's name ("log", "timeEnd", "dirXml" for a context's dirxml, ...).
type ConsoleDelegate interface {
	ConsoleCall(method string, args []value.Value, context ConsoleContext) error
}

// ConsoleContext is the console a call came through: ID 0 and an empty Name for a realm's own,
// else what console.context made.
type ConsoleContext struct {
	ID   int
	Name string
}

// SetConsoleDelegate sets the delegate, nil for none.
func (vm *VM) SetConsoleDelegate(d ConsoleDelegate) { vm.consoleDelegate = d }

var consoleMethods = []string{"debug", "error", "info", "log", "warn", "dir", "dirxml", "table", "trace", "group",
	"groupCollapsed", "groupEnd", "clear", "count", "countReset", "assert", "profile", "profileEnd", "time",
	"timeLog", "timeEnd", "timeStamp"}

// consoleContextMethods are a console.context's, in V8's order and spelling.
var consoleContextMethods = []string{"dir", "dirXml", "table", "groupEnd", "clear", "count", "countReset", "profile",
	"profileEnd", "debug", "error", "info", "log", "warn", "trace", "group", "groupCollapsed", "assert", "time",
	"timeLog", "timeEnd", "timeStamp"}

const consoleTaskKey = "\x00console.task"

func (vm *VM) consoleCall(method string, args []value.Value, ctx ConsoleContext) error {
	if vm.consoleDelegate == nil {
		return nil
	}
	return vm.consoleDelegate.ConsoleCall(method, args, ctx)
}

// installConsole defines the realm's console: an object over an empty one, its methods own
// enumerable properties, tagged "console".
func (vm *VM) installConsole() error {
	proto, err := vm.newObject()
	if err != nil {
		return err
	}
	c, err := vm.newObject()
	if err != nil {
		return err
	}
	vm.writeU32(c.Ref(), value.ObjProtoOff, proto.Ref())
	method := func(name string, length int, fn HostFunc) (value.Value, error) {
		f, err := vm.DefineHostFunc(fn)
		if err != nil {
			return value.Undefined, err
		}
		if err := vm.setFuncLength(f.Ref(), float64(length)); err != nil {
			return value.Undefined, err
		}
		if err := vm.setFuncName(f.Ref(), name); err != nil {
			return value.Undefined, err
		}
		vm.markNonConstructor(f)
		return f, vm.defineOwnProp(c.Ref(), vm.mustKey(name), f, value.PropWritable|value.PropEnumerable|value.PropConfigurable)
	}
	for _, name := range consoleMethods {
		if _, err := method(name, 0, func(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
			return value.Undefined, vm.consoleCall(name, args, ConsoleContext{})
		}); err != nil {
			return err
		}
	}

	// A context's methods are bound over one target, which reads the method and the context from
	// its bound arguments; console.context keeps the target reachable.
	target, err := vm.DefineHostFunc(func(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
		id := int(vm.ToNumber(arg(args, 1)))
		return value.Undefined, vm.consoleCall(vm.toString(arg(args, 0)), args[3:], ConsoleContext{ID: id, Name: vm.toString(arg(args, 2))})
	})
	if err != nil {
		return err
	}
	vm.consoleTarget = target
	if _, err = method("context", 1, func(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
		target := vm.consoleTarget
		name := "anonymous"
		if n := arg(args, 0); n.IsString() {
			name = vm.toString(n)
		}
		vm.consoleContextID++
		nameV, err := vm.AllocString(name)
		if err != nil {
			return value.Undefined, err
		}
		cproto, err := vm.newObject()
		if err != nil {
			return value.Undefined, err
		}
		cc, err := vm.newObject()
		if err != nil {
			return value.Undefined, err
		}
		vm.writeU32(cc.Ref(), value.ObjProtoOff, cproto.Ref())
		for _, m := range consoleContextMethods {
			mV, err := vm.AllocString(m)
			if err != nil {
				return value.Undefined, err
			}
			f, err := vm.BindHost(target, 1, []value.Value{mV, value.Number(float64(vm.consoleContextID)), nameV})
			if err != nil {
				return value.Undefined, err
			}
			if err := vm.defineOwnProp(f.Ref(), vm.mustKey("name"), mV, value.PropConfigurable); err != nil {
				return value.Undefined, err
			}
			if err := vm.defineOwnProp(cc.Ref(), vm.mustKey(m), f, value.PropWritable|value.PropEnumerable|value.PropConfigurable); err != nil {
				return value.Undefined, err
			}
		}
		return cc, nil
	}); err != nil {
		return err
	}

	// Every task shares one run, which createTask keeps reachable.
	run, err := vm.DefineHostFunc(func(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
		if !this.IsObjectLike() {
			return value.Undefined, vm.throwError("'run' called with illegal receiver.")
		}
		if _, _, ok := vm.privateSlot(this.Ref(), consoleTaskKey); !ok {
			return value.Undefined, vm.throwError("'run' called with illegal receiver.")
		}
		f := arg(args, 0)
		if !f.IsFunction() {
			return value.Undefined, vm.throwError("First argument must be a function.")
		}
		return vm.Call(f, value.Undefined, nil)
	})
	if err != nil {
		return err
	}
	if err := vm.setFuncLength(run.Ref(), 0); err != nil {
		return err
	}
	if err := vm.setFuncName(run.Ref(), "run"); err != nil {
		return err
	}
	vm.markNonConstructor(run)
	vm.consoleRun = run
	if _, err = method("createTask", 0, func(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
		name := arg(args, 0)
		if !name.IsString() || vm.toString(name) == "" {
			return value.Undefined, vm.throwError("First argument must be a non-empty string.")
		}
		run := vm.consoleRun
		t, err := vm.newObject()
		if err != nil {
			return value.Undefined, err
		}
		if err := vm.setPrivateSlot(t.Ref(), consoleTaskKey, name); err != nil {
			return value.Undefined, err
		}
		return t, vm.defineOwnProp(t.Ref(), vm.mustKey("run"), run, value.PropWritable|value.PropEnumerable|value.PropConfigurable)
	}); err != nil {
		return err
	}
	if err := vm.setToStringTag(c.Ref(), "console"); err != nil {
		return err
	}
	return vm.DefineGlobal("console", c)
}

// throwError returns a thrown Error carrying msg.
func (vm *VM) throwError(msg string) error {
	return &ThrownError{Value: mustError(vm, "Error", msg)}
}
