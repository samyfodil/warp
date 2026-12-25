package builtin

import (
	_ "embed"
	"encoding/json"
	"errors"
	"runtime"
	"slices"
	"strings"
	"sync"

	"github.com/samyfodil/warp/js"
)

// The builtins binding's members past the modules themselves (src/node_builtins.cc): the
// serialized config.gypi, the builtin ids' categories, and what was compiled.

//go:embed builtinsconfig_linux_x64.json
var configLinuxX64 []byte

//go:embed builtinsconfig_darwin_arm64.json
var configDarwinArm64 []byte

// Config is internalBinding('builtins').config, node's serialized config.gypi, from which
// process.config is parsed: the recording of node on this platform (builtinsconfig.gen.js), or
// node's linux x64 one where none was recorded, as configure writes it for a build without the
// inspector (v8_enable_inspector 0), which warp is.
var Config = sync.OnceValues(func() (string, error) {
	src := configLinuxX64
	if runtime.GOOS == "darwin" && runtime.GOARCH == "arm64" {
		src = configDarwinArm64
	}
	var rec struct {
		Config string `json:"config"`
	}
	if err := json.Unmarshal(src, &rec); err != nil {
		return "", err
	}
	const inspector = `"v8_enable_inspector": `
	i := strings.Index(rec.Config, inspector+"1")
	if i < 0 {
		return "", errors.New("builtins config: no v8_enable_inspector")
	}
	i += len(inspector)
	return rec.Config[:i] + "0" + rec.Config[i+1:], nil
})

// cannotBeRequired are the ids BuiltinLoader::GetBuiltinCategories names as never required by users
// in node's build (OpenSSL, the inspector and ICU in it, QUIC not), whether builtin ids or not.
var cannotBeRequired = []string{"internal/quic/quic", "internal/quic/symbols", "internal/quic/stats",
	"internal/quic/state", "quic", "sqlite", "sys", "wasi", "internal/test/binding", "internal/v8_prof_polyfill",
	"internal/v8_prof_processor"}

// cannotBeRequiredPrefixes are the prefixes of the builtin ids it adds to them, but for
// internal/deps/cjs-module-lexer/lexer, which it puts with the ones that can be.
var cannotBeRequiredPrefixes = []string{"internal/bootstrap/", "internal/per_context/", "internal/deps/", "internal/main/"}

const lexerID = "internal/deps/cjs-module-lexer/lexer"

// builtinCategories is builtinCategories: { cannotBeRequired, canBeRequired }, Sets of ids in order.
func builtinCategories(r *js.Runtime) (js.Value, error) {
	ids := builtinIDs()
	cannot := slices.Clone(cannotBeRequired)
	for _, id := range ids {
		if id == lexerID {
			continue
		}
		for _, p := range cannotBeRequiredPrefixes {
			if strings.HasPrefix(id, p) {
				cannot = append(cannot, id)
				break
			}
		}
	}
	slices.Sort(cannot)
	cannot = slices.Compact(cannot)
	can := []string{lexerID}
	for _, id := range ids {
		if _, found := slices.BinarySearch(cannot, id); !found {
			can = append(can, id)
		}
	}
	slices.Sort(can)
	can = slices.Compact(can)
	o, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	for _, c := range []struct {
		key string
		ids []string
	}{{"cannotBeRequired", cannot}, {"canBeRequired", can}} {
		set, err := newSet(r, c.ids)
		if err != nil {
			return js.Value{}, err
		}
		if err := o.Set(c.key, set); err != nil {
			return js.Value{}, err
		}
	}
	return o, nil
}

// newSet is a Set of ids, in their order.
func newSet(r *js.Runtime, ids []string) (js.Value, error) {
	set, err := r.NewSet()
	if err != nil {
		return js.Value{}, err
	}
	for _, id := range ids {
		v, err := r.ToValue(id)
		if err != nil {
			return js.Value{}, err
		}
		if err := set.SetAdd(v); err != nil {
			return js.Value{}, err
		}
	}
	return set, nil
}

// noteCompiled records builtin id as compiled, without a code cache (none is built in), unless node
// builds it into its startup snapshot.
func (s *state) noteCompiled(id string) {
	if inSnapshot[id] {
		return
	}
	if i, found := slices.BinarySearch(s.compiled, id); !found {
		s.compiled = slices.Insert(s.compiled, i, id)
	}
}

// cacheUsage is getCacheUsage(): { compiledWithCache, compiledWithoutCache, compiledInSnapshot },
// the ids compiled with a code cache and without one (Sets, in order), and the modules in node's
// startup snapshot.
func cacheUsage(r *js.Runtime) (js.Value, error) {
	s, err := get(r)
	if err != nil {
		return js.Value{}, err
	}
	withCache, err := newSet(r, nil)
	if err != nil {
		return js.Value{}, err
	}
	withoutCache, err := newSet(r, s.compiled)
	if err != nil {
		return js.Value{}, err
	}
	var snapshot []string
	for id := range inSnapshot {
		if !strings.HasPrefix(id, "internal/per_context/") {
			snapshot = append(snapshot, id)
		}
	}
	slices.Sort(snapshot)
	inSnap, err := r.ToValue(snapshot)
	if err != nil {
		return js.Value{}, err
	}
	o, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	for _, kv := range []struct {
		key string
		v   js.Value
	}{{"compiledWithCache", withCache}, {"compiledWithoutCache", withoutCache}, {"compiledInSnapshot", inSnap}} {
		if err := o.Set(kv.key, kv.v); err != nil {
			return js.Value{}, err
		}
	}
	return o, nil
}
