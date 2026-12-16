package runtime

import (
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// The embedder's Map and Set operations, V8's v8::Map and v8::Set: the builtins' own algorithms on
// the collection, whatever its prototype chain holds, running no JS.

// IsCollection reports whether v is a Map (isMap) or a Set, of the realm's constructor or a
// subclass's.
func (vm *VM) IsCollection(v value.Value, isMap bool) bool {
	if !v.IsObjectLike() {
		return false
	}
	cell := vm.objInternal(v.Ref())
	if cell == 0 {
		return false
	}
	want := value.TagSetTable
	if isMap {
		want = value.TagMapTable
	}
	return vm.mem.Cell(mem.Ref(cell)).Tag == want
}

// MapGet, MapHas and SetHas look the key up in place: a builtin's machine code is for compiled
// callers, and reaching it from Go costs more than the lookup.
func (vm *VM) MapGet(m, k value.Value) (value.Value, error) {
	_, table, err := vm.tableOf(m, value.TagMapTable, "Map.prototype.get")
	if err != nil {
		return value.Undefined, err
	}
	g := vm.geometry(table)
	if i := vm.htFind(g, normalizeKey(k)); i != value.HTEmpty {
		return vm.htValue(g.Ref, g.DataBase, g.Stride, i), nil
	}
	return value.Undefined, nil
}

func (vm *VM) MapHas(m, k value.Value) (bool, error) {
	_, table, err := vm.tableOf(m, value.TagMapTable, "Map.prototype.has")
	if err != nil {
		return false, err
	}
	return vm.htFind(vm.geometry(table), normalizeKey(k)) != value.HTEmpty, nil
}

func (vm *VM) MapDelete(m, k value.Value) (bool, error) {
	v, err := mapPrototypeDeleteFn(vm, m, []value.Value{k})
	return v == value.True, err
}

func (vm *VM) MapClear(m value.Value) error {
	_, err := mapPrototypeClearFn(vm, m, nil)
	return err
}

func (vm *VM) SetHas(s, v value.Value) (bool, error) {
	_, table, err := vm.tableOf(s, value.TagSetTable, "Set.prototype.has")
	if err != nil {
		return false, err
	}
	return vm.htFind(vm.geometry(table), normalizeKey(v)) != value.HTEmpty, nil
}

func (vm *VM) SetDelete(s, v value.Value) (bool, error) {
	x, err := setPrototypeDeleteFn(vm, s, []value.Value{v})
	return x == value.True, err
}

// CollectionSize is the size of the Map (isMap) or Set v.
func (vm *VM) CollectionSize(v value.Value, isMap bool) (int, error) {
	tag, method := value.TagSetTable, "get Set.prototype.size"
	if isMap {
		tag, method = value.TagMapTable, "get Map.prototype.size"
	}
	_, table, err := vm.tableOf(v, tag, method)
	if err != nil {
		return 0, err
	}
	return int(vm.readU32(table, value.HTSizeOff)), nil
}
