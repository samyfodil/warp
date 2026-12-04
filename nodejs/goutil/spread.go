package goutil

import "github.com/samyfodil/warp/js"

// CopyDataProperties is the spread { ...source } into target: source's own enumerable keys, in
// [[OwnPropertyKeys]] order, read with [[Get]] and defined on target as data properties, as a V8
// embedder copies them (GetOwnPropertyNames with ONLY_ENUMERABLE, Get, CreateDataProperty). No
// setter on target's prototypes runs, and an own __proto__ key stays a key. A string source copies
// its characters; any other primitive, and a nullish source, copies nothing.
func CopyDataProperties(target, source js.Value) error {
	if source.IsString() {
		n, err := source.Length()
		if err != nil {
			return err
		}
		for i := range n {
			c, err := source.GetIndex(i)
			if err != nil {
				return err
			}
			if err := target.DefineDataProperty(i, c, true, true, true); err != nil {
				return err
			}
		}
		return nil
	}
	if !source.IsObject() {
		return nil
	}
	keys, err := source.OwnPropertyNames(js.OnlyEnumerable, false)
	if err != nil {
		return err
	}
	for _, k := range keys {
		v, err := source.GetKey(k)
		if err != nil {
			return err
		}
		if err := target.DefineDataProperty(k, v, true, true, true); err != nil {
			return err
		}
	}
	return nil
}
