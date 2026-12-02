package runtime

import (
	"fmt"
	"os"
	"sort"
	"testing"
)

func TestZZInventory(t *testing.T) {
	out := os.Getenv("ZZ_INVENTORY")
	if out == "" {
		t.Skip()
	}
	covered := map[int]string{}
	for _, k := range pyKernels() {
		if id, ok := pyKernelIndex(k.holder, k.name); ok {
			covered[id] = k.holder + "." + k.name
		}
	}
	clsOf := map[int]string{}
	for k, id := range typeMethods {
		clsOf[id] = types[k.t].name
	}
	for t, kind := range typeKinds {
		for k, id := range methods {
			if k.kind == kind {
				clsOf[id] = types[t].name
			}
		}
	}
	var rows []string
	for id := range builtins {
		mod := builtinModule(uint64(id))
		cls := nativeMethodClass(uint64(id))
		kind := "fn"
		switch {
		case builtins[id].owner != 0:
			kind = "method"
		case cls != "":
			kind = "gomethod"
		case mod != "" && mod != "builtins":
			kind = "modfn"
		}
		cov := "-"
		if covered[id] != "" {
			cov = "K"
		}
		name := new(Runtime).functionStr(uint64(id))
		if c := clsOf[id]; c != "" && cls == "" {
			name = c + "." + builtins[id].name
		}
		rows = append(rows, fmt.Sprintf("%s\t%s\t%s\t%s", cov, kind, mod, name))
	}
	sort.Strings(rows)
	f, err := os.Create(out)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	for _, r := range rows {
		fmt.Fprintln(f, r)
	}
}
