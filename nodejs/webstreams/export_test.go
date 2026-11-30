package webstreams

import "github.com/samyfodil/warp/js"

// ErrorsMade is how many coded errors the runtime's web streams have made.
func ErrorsMade(r *js.Runtime) (int, error) {
	m, err := get(r)
	if err != nil {
		return 0, err
	}
	return m.errorsMade, nil
}
