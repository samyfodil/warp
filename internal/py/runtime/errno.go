package runtime

import "github.com/samyfodil/warp/internal/mem"

// errno is Modules/errnomodule.c: each name it adds that the host's C library defines, in its order
// (errno_tables_*.go, from gen/pyerrno), with errorcode the reverse map, a later name of a number
// replacing an earlier one as PyDict_SetItem does.

func init() {
	spec("errno").consts = func(r *Runtime) ([]moduleConst, error) {
		code, err := r.newDict()
		if err != nil {
			return nil, err
		}
		var out []moduleConst
		for _, e := range errnoTable {
			out = append(out, moduleConst{e.name, Int(e.no)})
			s, err := r.newStr(e.name)
			if err != nil {
				return nil, err
			}
			if err := r.dictSet(mem.Ref(code[1]), Int(e.no), s); err != nil {
				return nil, err
			}
		}
		return append(out, moduleConst{"errorcode", code}), nil
	}
}

type errnoName struct {
	name string
	no   int64
}
