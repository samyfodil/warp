package buffer

import (
	"maps"

	"github.com/samyfodil/warp/js"
)

// FastBuffer is lib/internal/buffer.js's FastBuffer, the class Buffer's instances are.
func FastBuffer(r *js.Runtime) (js.Value, error) {
	s, err := stateOf(r)
	if err != nil {
		return js.Value{}, err
	}
	return s.fastBuffer, nil
}

// PrototypeMethods are the methods node's addBufferPrototypeMethods sets on a prototype, by name:
// Buffer.prototype's numeric reads and writes and encoding slices and writes, but for the one-byte
// and UTF-8 writes, which are function expressions there and so are made anew.
func PrototypeMethods(r *js.Runtime) (map[string]js.Value, error) {
	s, err := stateOf(r)
	if err != nil {
		return nil, err
	}
	m := maps.Clone(s.readWrites)
	for _, e := range encodingMethods {
		m[encMethodName(e)+"Slice"] = s.slicers[e]
		w := s.writers[e]
		if wrappers[e] != nil {
			if w, err = s.encodingWrite(e); err != nil {
				return nil, err
			}
		}
		m[encMethodName(e)+"Write"] = w
	}
	return m, nil
}

// IsBuffer is Buffer.isBuffer(v): v instanceof Buffer.
func IsBuffer(r *js.Runtime, v js.Value) (bool, error) {
	s, err := stateOf(r)
	if err != nil {
		return false, err
	}
	return s.isBuffer(v)
}
