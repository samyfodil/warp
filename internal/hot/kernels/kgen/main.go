// Command kgen writes internal/jitcore's generated builtin kernels (docs/76): every kernel
// registered in internal/kbuild/defs, compiled for amd64 and arm64, and the Go entries of the core
// builtins (docs/80).
package main

import (
	"flag"
	"log"
	"os"
	"path/filepath"

	"github.com/samyfodil/warp/internal/hot/kernels"
	"github.com/samyfodil/warp/internal/kbuild"
	_ "github.com/samyfodil/warp/internal/kbuild/defs"
)

func main() {
	root := flag.String("root", "..", "the internal directory")
	flag.Parse()
	files, err := kernels.Generate(kbuild.Defs())
	if err != nil {
		log.Fatal(err)
	}
	for name, b := range files {
		if err := os.WriteFile(filepath.Join(*root, name), b, 0o644); err != nil {
			log.Fatal(err)
		}
	}
}
