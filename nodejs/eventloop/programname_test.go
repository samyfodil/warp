package eventloop

import (
	"path/filepath"
	"testing"
)

// The name node's --trace-uncaught hint gives the program: argv0's file name without its extension,
// as std::filesystem's replace_extension and filename make it.
func TestProgramName(t *testing.T) {
	cases := map[string]string{
		"":                                  "node",
		"node":                              "node",
		"/home/u/node-v23/bin/node":         "node",
		"./nodex.exe":                       "nodex",
		"./warp":                            "warp",
		"/x/.hidden":                        ".hidden",
		"a.b.c":                             "a.b",
		"/x/..":                             "..",
		"dir/":                              "",
		filepath.Join("bin", "node.cmd"):    "node",
		filepath.Join("bin", "my.node.exe"): "my.node",
	}
	for in, want := range cases {
		if got := programName(in); got != want {
			t.Errorf("programName(%q) = %q, want %q", in, got, want)
		}
	}
}
