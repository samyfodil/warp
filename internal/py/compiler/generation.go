package compiler

// Generation is a hand-bumped counter for the Python compiler, as CPython bumps its magic number:
// bump it whenever the compiler, or the parser under it, emits different bytecode for the same
// source. The runtime folds it into the cache tag and magic number of the .pyc files it writes, so
// it never loads code an older compiler wrote for a source that has not changed since.
// TestPyBytecodeGolden fails until it moves.
const Generation = 10
