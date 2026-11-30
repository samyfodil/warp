package mem

import "errors"

var (
	ErrOutOfMemory   = errors.New("mem: allocation exceeds memory cap")
	ErrStackOverflow = errors.New("mem: call stack exceeds stack limit")
	ErrNoInlineAlloc = errors.New("mem: no inline allocation without a births log")
)
