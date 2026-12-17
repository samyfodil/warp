package console

import (
	"math"
	"strings"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	nutil "github.com/samyfodil/warp/nodejs/util"
)

// table is console.table (https://console.spec.whatwg.org/#table) as constructor.js lays it out:
// the rows, keyed by index or iteration index, with a column per property, or Key and Values for
// a map, Values for a set or the primitives.
func (s *state) table(call js.FunctionCall) (js.Value, error) {
	r := s.r
	this := call.This
	data, properties := call.Argument(0), call.Argument(1)
	if !properties.IsUndefined() {
		if err := s.validate(nutil.ValidateArray, properties, s.val("properties")); err != nil {
			return js.Value{}, err
		}
	}
	if !data.IsObject() || data.IsFunction() {
		return s.invoke(this, "log", data)
	}
	types, err := s.mod("internal/util/types")
	if err != nil {
		return js.Value{}, err
	}
	is := func(name string, v js.Value) (bool, error) {
		f, err := types.Get(name)
		if err != nil {
			return false, err
		}
		res, err := f.Call(js.Value{}, v)
		return res.ToBoolean(), err
	}
	stdout, err := this.Get("_stdout")
	if err != nil {
		return js.Value{}, err
	}
	inspectOpts, err := s.invoke(this, s.sym["kGetInspectOptions"], stdout)
	if err != nil {
		return js.Value{}, err
	}
	inspect, err := s.fn("internal/util/inspect", "inspect")
	if err != nil {
		return js.Value{}, err
	}
	inspectCell := func(v js.Value) (js.Value, error) {
		depth := 0
		if v.IsObject() && !v.IsFunction() {
			arr, err := s.isArrayLike(v, is)
			if err != nil {
				return js.Value{}, err
			}
			if !arr {
				keys, err := s.objectKeys.Call(js.Value{}, v)
				if err != nil {
					return js.Value{}, err
				}
				if n, err := keys.Get("length"); err == nil {
					if x, _ := n.ToNumber(); x > 2 {
						depth = -1
					}
				}
			}
		}
		opt, err := r.NewObject()
		if err != nil {
			return js.Value{}, err
		}
		for _, kv := range []struct {
			k string
			v any
		}{{"depth", depth}, {"maxArrayLength", 3}, {"breakLength", math.Inf(1)}} {
			if err := opt.Set(kv.k, kv.v); err != nil {
				return js.Value{}, err
			}
		}
		if err := s.spread(opt, inspectOpts); err != nil {
			return js.Value{}, err
		}
		return inspect.Call(js.Value{}, v, opt)
	}
	indexArray := func(n int) ([]js.Value, error) {
		out := make([]js.Value, n)
		for i := range out {
			v, err := inspectCell(s.val(i))
			if err != nil {
				return nil, err
			}
			out[i] = v
		}
		return out, nil
	}
	final := func(head []string, columns [][]js.Value) (js.Value, error) {
		t, err := s.renderTable(head, columns)
		if err != nil {
			return js.Value{}, err
		}
		return s.invoke(this, "log", s.val(t))
	}

	mapIter, err := is("isMapIterator", data)
	if err != nil {
		return js.Value{}, err
	}
	isKeyValue := false
	preview := func(v js.Value, isIterator bool) (js.Value, error) {
		util, err := builtin.Binding(r, "util")
		if err != nil {
			return js.Value{}, err
		}
		if !isIterator {
			return s.invoke(util, "previewEntries", v)
		}
		return s.invoke(util, "previewEntries", v, s.val(true))
	}
	if mapIter {
		res, err := preview(data, true)
		if err != nil {
			return js.Value{}, err
		}
		if data, err = res.Get("0"); err != nil {
			return js.Value{}, err
		}
		kv, err := res.Get("1")
		if err != nil {
			return js.Value{}, err
		}
		isKeyValue = kv.ToBoolean()
	}
	isMap, err := is("isMap", data)
	if err != nil {
		return js.Value{}, err
	}
	if isKeyValue || isMap {
		var keys, values []js.Value
		if mapIter {
			flat, err := r.Iterate(data)
			if err != nil {
				return js.Value{}, err
			}
			for i := 0; i+1 < len(flat); i += 2 {
				k, err := inspectCell(flat[i])
				if err != nil {
					return js.Value{}, err
				}
				v, err := inspectCell(flat[i+1])
				if err != nil {
					return js.Value{}, err
				}
				keys, values = append(keys, k), append(values, v)
			}
		} else {
			entries, err := r.Iterate(data)
			if err != nil {
				return js.Value{}, err
			}
			for _, e := range entries {
				k, err := e.Get("0")
				if err != nil {
					return js.Value{}, err
				}
				v, err := e.Get("1")
				if err != nil {
					return js.Value{}, err
				}
				if k, err = inspectCell(k); err != nil {
					return js.Value{}, err
				}
				if v, err = inspectCell(v); err != nil {
					return js.Value{}, err
				}
				keys, values = append(keys, k), append(values, v)
			}
		}
		idx, err := indexArray(len(keys))
		if err != nil {
			return js.Value{}, err
		}
		return final([]string{iterKey, keyKey, valuesKey}, [][]js.Value{idx, keys, values})
	}

	setIter, err := is("isSetIterator", data)
	if err != nil {
		return js.Value{}, err
	}
	if setIter {
		if data, err = preview(data, false); err != nil {
			return js.Value{}, err
		}
	}
	isSet, err := is("isSet", data)
	if err != nil {
		return js.Value{}, err
	}
	if setIter || mapIter || isSet {
		items, err := r.Iterate(data)
		if err != nil {
			return js.Value{}, err
		}
		values := make([]js.Value, len(items))
		for i, v := range items {
			if values[i], err = inspectCell(v); err != nil {
				return js.Value{}, err
			}
		}
		idx, err := indexArray(len(values))
		if err != nil {
			return js.Value{}, err
		}
		return final([]string{iterKey, valuesKey}, [][]js.Value{idx, values})
	}

	// The columns, keyed as a null-prototype object would key them: integer-like names first.
	columns, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	null, err := r.ToValue(nil)
	if err != nil {
		return js.Value{}, err
	}
	if err := columns.SetPrototype(null); err != nil {
		return js.Value{}, err
	}
	cols := map[string][]js.Value{}
	hasPrimitives := false
	keysV, err := s.objectKeys.Call(js.Value{}, data)
	if err != nil {
		return js.Value{}, err
	}
	indexKeys, err := r.Iterate(keysV)
	if err != nil {
		return js.Value{}, err
	}
	valuesCol := make([]js.Value, len(indexKeys))
	var propList []js.Value
	if !properties.IsUndefined() {
		if propList, err = r.Iterate(properties); err != nil {
			return js.Value{}, err
		}
	}
	for i, ik := range indexKeys {
		item, err := data.GetKey(ik)
		if err != nil {
			return js.Value{}, err
		}
		primitive := !item.IsObject()
		if properties.IsUndefined() && primitive {
			hasPrimitives = true
			if valuesCol[i], err = inspectCell(item); err != nil {
				return js.Value{}, err
			}
			continue
		}
		keys := propList
		if properties.IsUndefined() {
			kv, err := s.objectKeys.Call(js.Value{}, item)
			if err != nil {
				return js.Value{}, err
			}
			if keys, err = r.Iterate(kv); err != nil {
				return js.Value{}, err
			}
		}
		for _, key := range keys {
			name, err := key.ToString()
			if err != nil {
				return js.Value{}, err
			}
			if _, ok := cols[name]; !ok {
				if err := columns.Set(name, true); err != nil {
					return js.Value{}, err
				}
				cols[name] = make([]js.Value, len(indexKeys))
			}
			cell := s.val("")
			own := false
			if !(primitive && !properties.IsUndefined()) {
				o, err := s.hasOwn.Call(js.Value{}, item, key)
				if err != nil {
					return js.Value{}, err
				}
				own = o.ToBoolean()
			}
			if own {
				v, err := item.GetKey(key)
				if err != nil {
					return js.Value{}, err
				}
				if cell, err = inspectCell(v); err != nil {
					return js.Value{}, err
				}
			}
			cols[name][i] = cell
		}
	}
	order, err := columns.Keys()
	if err != nil {
		return js.Value{}, err
	}
	head := []string{indexKey}
	body := [][]js.Value{indexKeys}
	for _, k := range order {
		head = append(head, k)
		body = append(body, cols[k])
	}
	if hasPrimitives {
		head = append(head, valuesKey)
		body = append(body, valuesCol)
	}
	return final(head, body)
}

// isArrayLike is constructor.js's isArray: an array, a typed array or a Buffer.
func (s *state) isArrayLike(v js.Value, is func(string, js.Value) (bool, error)) (bool, error) {
	a, err := s.isArray.Call(js.Value{}, v)
	if err != nil || a.ToBoolean() {
		return a.ToBoolean(), err
	}
	if ta, err := is("isTypedArray", v); err != nil || ta {
		return ta, err
	}
	buffer, err := s.r.Get("Buffer")
	if err != nil {
		return false, err
	}
	b, err := s.invoke(buffer, "isBuffer", v)
	return b.ToBoolean(), err
}

// renderTable is node's internal/cli_table: the columns boxed, each padded to its widest cell, a
// missing cell (a hole, an absent value) empty.
func (s *state) renderTable(head []string, columns [][]js.Value) (string, error) {
	widthFn, err := s.fn("internal/util/inspect", "getStringWidth")
	if err != nil {
		return "", err
	}
	width := func(str string) (int, error) {
		w, err := widthFn.Call(js.Value{}, s.val(str))
		if err != nil {
			return 0, err
		}
		n, _ := w.ToNumber()
		return int(n), nil
	}
	widths := make([]int, len(head))
	for i, h := range head {
		if widths[i], err = width(h); err != nil {
			return "", err
		}
	}
	longest := 0
	for _, c := range columns {
		longest = max(longest, len(c))
	}
	rows := make([][]string, longest)
	for j := range rows {
		rows[j] = make([]string, len(head))
	}
	for i := range head {
		col := columns[i]
		for j := 0; j < longest; j++ {
			cell := ""
			if j < len(col) && col[j].Runtime() != nil {
				str, err := col[j].ToString()
				if err != nil {
					return "", err
				}
				cell = str
			}
			rows[j][i] = cell
			w, err := width(cell)
			if err != nil {
				return "", err
			}
			widths[i] = max(widths[i], w)
		}
	}
	renderRow := func(row []string) (string, error) {
		var b strings.Builder
		b.WriteString("│ ")
		for i, cell := range row {
			w, err := width(cell)
			if err != nil {
				return "", err
			}
			b.WriteString(cell)
			b.WriteString(strings.Repeat(" ", max(0, widths[i]-w)))
			if i != len(row)-1 {
				b.WriteString(" │ ")
			}
		}
		b.WriteString(" │")
		return b.String(), nil
	}
	divider := make([]string, len(widths))
	for i, w := range widths {
		divider[i] = strings.Repeat("─", w+2)
	}
	var b strings.Builder
	b.WriteString("┌" + strings.Join(divider, "┬") + "┐\n")
	hr, err := renderRow(head)
	if err != nil {
		return "", err
	}
	b.WriteString(hr + "\n")
	b.WriteString("├" + strings.Join(divider, "┼") + "┤\n")
	for _, row := range rows {
		rr, err := renderRow(row)
		if err != nil {
			return "", err
		}
		b.WriteString(rr + "\n")
	}
	b.WriteString("└" + strings.Join(divider, "┴") + "┘")
	return b.String(), nil
}
