package compiler

import (
	"testing"

	"github.com/samyfodil/warp/internal/parser"
)

func TestModuleRecord(t *testing.T) {
	src := `
import d from "a";
import * as ns from "b";
import { x, y as z } from "c";
import "d";
export const e = 1;
export function f() {}
export default 42;
export { e as g };
export { p as q } from "h";
export * from "i";
export * as r from "j";
`
	prog, err := parser.ParseModule("t.js", src)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	art, err := CompileModule(prog)
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	mr := art.ModuleRecord
	if mr == nil {
		t.Fatal("nil ModuleRecord")
	}
	wantReq := []string{"a", "b", "c", "d", "h", "i", "j"}
	if got := mr.Requested; len(got) != len(wantReq) {
		t.Errorf("Requested = %v, want %v", got, wantReq)
	}
	// imports
	if len(mr.Imports) != 4 {
		t.Errorf("Imports = %d, want 4: %+v", len(mr.Imports), mr.Imports)
	}
	// local exports: e (const), f (fn), default(*default*), g->e ; total 4
	wantLocal := map[string]string{"e": "e", "f": "f", "default": "*default*", "g": "e"}
	if len(mr.LocalExports) != len(wantLocal) {
		t.Errorf("LocalExports = %d, want %d: %+v", len(mr.LocalExports), len(wantLocal), mr.LocalExports)
	}
	for _, le := range mr.LocalExports {
		if wantLocal[le.Exported] != le.Local {
			t.Errorf("LocalExport %q = %q, want %q", le.Exported, le.Local, wantLocal[le.Exported])
		}
	}
	// indirect: q<-h.p ; r<-j.*  (2)
	if len(mr.IndirectExports) != 2 {
		t.Errorf("IndirectExports = %d, want 2: %+v", len(mr.IndirectExports), mr.IndirectExports)
	}
	// star: i (1)
	if len(mr.StarExports) != 1 || mr.StarExports[0] != "i" {
		t.Errorf("StarExports = %v, want [i]", mr.StarExports)
	}
	t.Logf("OK: req=%v imports=%+v local=%+v indirect=%+v star=%v", mr.Requested, mr.Imports, mr.LocalExports, mr.IndirectExports, mr.StarExports)
}
