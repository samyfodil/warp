//go:build amd64

package runtime

// Measure V8 on the SAME shapes, on THIS box, in the SAME window as the warp leg. See the
// ZZ_GAPMAP_V8 block in zz_gapmap_test.go for why a frozen V8 denominator is not usable.

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func zzNodeVersion() string {
	out, err := exec.Command("node", "--version").Output()
	if err != nil {
		return "?"
	}
	return strings.TrimSpace(string(out))
}

func zzMeasureV8(t *testing.T, shapes []struct{ name, src string }) (map[string]float64, error) {
	t.Helper()
	pairs := make([][2]string, 0, len(shapes))
	for _, sh := range shapes {
		pairs = append(pairs, [2]string{sh.name, sh.src})
	}
	blob, err := json.Marshal(pairs)
	if err != nil {
		return nil, err
	}
	dir := t.TempDir()
	shapesPath := filepath.Join(dir, "shapes.json")
	if err := os.WriteFile(shapesPath, blob, 0o600); err != nil {
		return nil, err
	}
	out, err := exec.Command("node", "testdata_v8gap.js", shapesPath).Output()
	if err != nil {
		return nil, fmt.Errorf("node: %w", err)
	}
	res := map[string]float64{}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		f := strings.Split(line, "\t")
		if len(f) != 2 {
			continue
		}
		v, err := strconv.ParseFloat(f[1], 64)
		if err != nil {
			return nil, err
		}
		res[f[0]] = v
	}
	if len(res) != len(shapes) {
		return nil, fmt.Errorf("node returned %d rows for %d shapes", len(res), len(shapes))
	}
	return res, nil
}
