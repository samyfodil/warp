// Command cmd is the go:generate entry point for internal/ast/gen: it runs gen.Generate and
// writes the result to disk. See internal/ast/gen/genwalk.go for what it does and why.
package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/samyfodil/warp/internal/ast/gen"
)

func main() {
	src := flag.String("src", "ast.go", "AST source file to generate a walker for")
	out := flag.String("out", "walk_generated.go", "output file")
	flag.Parse()

	data, err := gen.Generate(*src)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := os.WriteFile(*out, data, 0o644); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
