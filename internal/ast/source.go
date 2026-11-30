package ast

// Pos is a source position: the parser's 1-based byte offset into the program text (file.Idx), with
// 0 meaning unknown. Only the nodes a stack frame can be suspended at, or an error can be raised by,
// carry one; the compiler turns them into each function's pc→position side table
// (bytecode.FuncProto.Positions), which only a stack trace ever reads.
type Pos int32

// SourceInfo is the text a Program was parsed from and the name it was parsed under.
//
// It is declared here rather than in ast.go so internal/ast/gen does not see it: the generated walker
// visits every string field as a candidate identifier for capture analysis, and a whole program's
// text is not one.
type SourceInfo struct {
	Name string
	Text string
}
