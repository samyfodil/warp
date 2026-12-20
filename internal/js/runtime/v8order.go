package runtime

// v8Keys is a builtin object's own keys in V8's order: the object's path (featureObject) and its
// keys (featureKey).
type v8Keys struct {
	path string
	keys []string
}

// orderBuiltinKeys gives every builtin object of v8KeyOrder its own keys in the order V8 makes them,
// which [[OwnPropertyKeys]] reports; a key V8 does not have follows those it has, as it was made.
func (vm *VM) orderBuiltinKeys() error {
	var order []uint32
	for _, o := range v8KeyOrder {
		obj, ok := vm.featureObject(o.path)
		if !ok {
			continue
		}
		order = order[:0]
		for _, k := range o.keys {
			ref, err := vm.featureKey(k)
			if err != nil {
				return err
			}
			order = append(order, ref)
		}
		vm.heap.ReorderEntries(obj, order)
	}
	return nil
}

// intrinsicObject is the realm's intrinsic name (%ArrayIteratorPrototype%), 0 for one it does not
// know.
func (vm *VM) intrinsicObject(name string) uint32 {
	switch name {
	case "%TypedArray%":
		return vm.typedArrayCtor
	case "%ArrayIteratorPrototype%":
		return vm.arrayIterProto
	case "%MapIteratorPrototype%":
		return vm.mapIterProto
	case "%SetIteratorPrototype%":
		return vm.setIterProto
	case "%StringIteratorPrototype%":
		return vm.stringIterProto
	case "%RegExpStringIteratorPrototype%":
		return vm.regexpStringIterProto
	case "%GeneratorFunction.prototype%":
		return vm.genFuncProto
	case "%AsyncFunction.prototype%":
		return vm.asyncFuncProto
	case "%AsyncGeneratorFunction.prototype%":
		return vm.asyncGenFuncProto
	case "%AsyncIteratorPrototype%":
		return vm.asyncIteratorProto
	case "%IteratorPrototype%":
		return vm.iteratorProto
	case "%IteratorHelperPrototype%":
		return vm.iterHelperProto
	case "%WrapForValidIteratorPrototype%":
		return vm.wrapForValidIterProto
	case "%SegmentsPrototype%":
		return vm.segmentsProto
	case "%SegmentIteratorPrototype%":
		return vm.segmentIterProto
	}
	return 0
}
