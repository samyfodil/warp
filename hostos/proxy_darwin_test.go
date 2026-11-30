package hostos

import (
	"encoding/json"
	"os/exec"
	"reflect"
	"strconv"
	"testing"
)

// TestSystemProxiesMatchesScproxy compares SystemProxies with python3's _scproxy on this machine.
func TestSystemProxiesMatchesScproxy(t *testing.T) {
	py, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("no python3")
	}
	out, err := exec.Command(py, "-I", "-c", `import _scproxy, json
print(json.dumps([_scproxy._get_proxy_settings(), _scproxy._get_proxies()]))`).Output()
	if err != nil {
		t.Skip("python3 _scproxy:", err)
	}
	var want [2]map[string]any
	if err := json.Unmarshal(out, &want); err != nil {
		t.Fatal(err)
	}
	p := realProc{}.SystemProxies()
	settings, proxies := map[string]any(nil), map[string]any{}
	if p != nil {
		settings = map[string]any{"exclude_simple": p.ExcludeSimple}
		if p.Exceptions != nil {
			ex := []any{}
			for _, e := range p.Exceptions {
				if e.OK {
					ex = append(ex, e.Host)
				} else {
					ex = append(ex, nil)
				}
			}
			settings["exceptions"] = ex
		}
		for _, s := range p.Servers {
			u := "http://" + s.Host
			if s.HasPort {
				u += ":" + strconv.Itoa(int(s.Port))
			}
			proxies[s.Scheme] = u
		}
	}
	if !reflect.DeepEqual(settings, want[0]) {
		t.Errorf("settings %v; _scproxy %v", settings, want[0])
	}
	if !reflect.DeepEqual(proxies, want[1]) {
		t.Errorf("proxies %v; _scproxy %v", proxies, want[1])
	}
	t.Logf("settings %v, proxies %v", settings, proxies)
}
