CASES = []
def add(holder, name, flag, *srcs):
    for s in srcs:
        CASES.append((holder, name, flag, "lambda: " + s))

add("builtins", "any", "A", "([],)", "([0],)", "([1],)", "([0, 0, 1],)", "([None, '', b'', 0.0, -0.0, ()],)", "([0, 'x'],)",
    "(('',),)", "([[]],)", "([[0]],)", "([0.0, 1e-300],)", "([True],)", "([False, False],)", "((0, 0, 3),)", "(['0'],)",
    "([b'\\x00'],)", "([float('nan')],)", "([1, object()],)", "([0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 5],)", "(list(range(100)),)", "((),)")
add("builtins", "any", "D", "([2**70],)", "([0, object()],)", "({1},)", "({0: 1},)", "(range(3),)", "((x for x in [0, 1]),)", "('abc',)", "(iter([0]),)", "([0, {}],)", "([1], [2])", "()")
add("builtins", "all", "A", "([],)", "([0],)", "([1],)", "([1, 1, 0],)", "([1, 'a', (0,)],)", "([None],)", "([[]],)", "([[0]],)", "([0.0],)", "([-0.0],)", "([1e-300],)",
    "((1, 2, 3),)", "(('', 'a'),)", "(('a', ''),)", "([True, False],)", "([float('nan'), 1],)", "([0, object()],)", "(list(range(1, 100)),)", "(list(range(100)),)", "((),)", "([b'a', b''],)")
add("builtins", "all", "D", "([1, 2**70],)", "([1, object()],)", "({1},)", "(range(3),)", "((x for x in [1]),)", "('abc',)", "([1], [2])", "()")

sets = ["set()", "{1}", "{1, 2}", "{2, 3}", "{3, 4, 5}", "{1, 2, 3, 4}", "{'a'}", "{'a', 'b'}", "{'b', 'c'}", "{'a' * 40}", "{(1, 2)}", "{(1, 2), (3, 4)}", "{1, 'a', None, (1, 'a'), 2.5}",
        "{None, 2.5, 'a'}", "set(range(20))", "set(range(10, 30))", "set(range(5, 15))", "frozenset()", "frozenset({1, 2})", "frozenset({2})", "frozenset('abc')", "{2.5}", "{-0.0}", "{0.0}", "{1, 2, 3, 4, 5, 6, 7, 8, 9}", "{'é', 'z'}", "{2**70}", "{b'x', b'y'}"]
for name in ("isdisjoint", "issubset", "issuperset"):
    for i, a in enumerate(sets):
        for j, b in enumerate(sets):
            if (i * 7 + j * 3) % 4 == 0 or i == j or a in ("set()", "frozenset()") or b in ("set()", "frozenset()"):
                add("set" if not a.startswith("frozenset") else "frozenset", name, "?", "(%s, %s)" % (a, b))
add("set", "isdisjoint", "A", "({1, 2}, {3})", "({1, 2}, {2})", "(set(), set())", "({'a', 'b'}, {'b', 'c'})", "(set(range(20)), set(range(20, 40)))", "({1, 2}, frozenset({3}))", "({(1, 2)}, {(1, 2)})", "({'a' * 40}, {'a' * 40})", "({1, 'a'}, {None, 2})")
add("set", "issubset", "A", "({1, 2}, {1, 2, 3})", "({1, 4}, {1, 2, 3})", "(set(), {1})", "(set(range(5)), set(range(20)))", "({'a'}, {'a', 'b'})", "({1, 2, 3}, {1, 2})", "({(1, 2)}, {(1, 2), 3})", "({'a' * 40}, {'a' * 40, 'b'})")
add("set", "issuperset", "A", "({1, 2, 3}, {1, 2})", "({1, 2}, {1, 4})", "({1}, set())", "(set(range(20)), set(range(5)))", "({'a', 'b'}, {'a'})", "({1, 2}, {1, 2, 3})", "({(1, 2), 3}, {(1, 2)})")
add("frozenset", "isdisjoint", "A", "(frozenset({1}), frozenset({2}))", "(frozenset({1}), {1})")
add("frozenset", "issubset", "A", "(frozenset({1}), {1, 2})", "(frozenset({1, 3}), frozenset({1, 2}))")
add("frozenset", "issuperset", "A", "(frozenset({1, 2}), {1})", "(frozenset({1}), frozenset({1, 2}))")
for m in ("isdisjoint", "issubset", "issuperset"):
    add("set", m, "D", "({1, 2}, [1])", "({1, 2}, (1, 2))", "({1, 2}, range(3))", "({1, 2}, {1: 2})", "({1, 2},)", "({1, 2}, {1}, {2})", "({1, 2}, 5)", "({1, 2}, 'ab')", "({1, 2}, None)")
    add("set", m, "D", "({1, 2.0}, {2, 1.0})", "({True, 'a'}, {1, 'a'})", "({(1, 2.0)}, {(1.0, 2)})")

add("dict", "popitem", "A", "({'a': 1},)", "({'a': 1, 'b': 2, 'c': 3},)", "(pop_tomb(),)", "(dict.fromkeys(range(20)),)", "({(1, 2): [3], 'k': {4: 5}},)", "({1: None, 2.5: 'x', None: 1, (1, 'a'): b'z'},)", "({'a' * 40: 2**70},)", "((lambda d: (d.pop('a'), d)[1])({'a': 1, 'b': 2}),)", "({i: str(i) for i in range(100)},)", "({'x': [1, 2]},)")
add("dict", "popitem", "D", "({},)", "((lambda d: (d.pop('a'), d)[1])({'a': 1}),)", "({'a': 1}, 1)", "(pop_all(),)")
add("bytes", "hex", "A", "(b'\\x00\\xff',)", "(b'\\xde\\xad\\xbe\\xef',)", "(b'x' * 100,)", "(bytes(range(256)),)", "(b'a',)", "(b'0123456789abcdef',)")
add("bytes", "hex", "D", "(b'',)", "(b'ab', '-')", "(b'ab', '-', 1)", "(b'x' * 70000,)")
add("bytearray", "hex", "A", "(bytearray(b'abc'),)", "(bytearray(range(40)),)", "(bytearray(b'\\xff'),)")
add("bytearray", "hex", "D", "(bytearray(),)", "(bytearray(b'ab'), '-')")
add("int", "to_bytes", "A", "(1, 2, 'big')", "(258, 2, 'little')", "(0, 1, 'big')", "(255, 1, 'big')", "(2**60, 8, 'big')", "(2**60, 8, 'little')", "(1, 8, 'big')", "(True, 1, 'big')", "(False, 3, 'little')",
    "(5, 2, 'little')", "(65535, 2, 'big')", "(65536, 3, 'big')", "(65536, 3, 'little')", "(0, 64, 'big')", "(2**60 + 5, 64, 'little')", "(2**60 + 5, 9, 'big')", "(0x1234567, 4, 'big')", "(0x1234567, 4, 'little')", "(1, 16, 'little')")
add("int", "to_bytes", "D", "(256, 1, 'big')", "(-1, 2, 'big')", "(5, 0, 'big')", "(5, 4, 'BIG')", "(5, 4, 'x')", "(2**70, 16, 'big')", "(5, 65, 'big')", "(5, -1, 'big')", "(5, 2)", "(5, 2, 'big', 1)", "(5,)", "(5, 2.0, 'big')", "(5, 2, 3)", "(5, True, 'big')",
    "(65536, 2, 'big')", "(2**63 - 1, 7, 'big')")
add("int", "to_bytes", "?", "(2**62, 8, 'big')", "(2**63 - 1, 8, 'little')", "(2**63, 8, 'big')", "(-2**63, 8, 'big')", "(2**61, 8, 'big')", "(2**61 - 1, 8, 'big')")
truths = ["None", "True", "False", "0", "1", "-5", "0.0", "-0.0", "1.5", "float('nan')", "''", "'a'", "b''", "b'a'", "()", "(0,)", "[]", "[0]", "{}", "{1: 2}", "set()", "{1}", "frozenset()", "2**70", "object()", "range(0)", "range(3)", "'é'", "'a' * 400"]
for n in ("truth", "not_"):
    for x in truths:
        add("_operator", n, "?", "(%s,)" % x)
    add("_operator", n, "A", "(None,)", "(True,)", "(0,)", "(7,)", "(0.0,)", "(2.5,)", "('',)", "('x',)", "(b'',)", "(b'x',)", "((),)", "((1,),)", "([],)", "([1],)")
    add("_operator", n, "D", "()", "(1, 2)", "(object(),)", "(2**70,)", "({1},)", "(range(2),)")
for i in ["0", "1", "2", "-1", "-3", "-4", "3", "99", "True", "2**70", "1.0", "'a'", "None", "-2**62"]:
    for s in ["[10, 20, 30]", "(10, 20, 30)", "[]", "()", "['a', None, (1, 2), [3], 2.5]", "'abc'", "{0: 'z'}", "b'abc'"]:
        add("_operator", "getitem", "?", "(%s, %s)" % (s, i))
add("_operator", "getitem", "A", "([10, 20, 30], 0)", "([10, 20, 30], 2)", "([10, 20, 30], -1)", "([10, 20, 30], -3)", "((10, 20, 30), 1)", "(('a', 'b'), -2)", "([[1], [2]], 1)", "(['a', None, (1, 2), 2.5], 3)", "(list(range(100)), 99)")
add("_operator", "getitem", "D", "([10, 20, 30], 3)", "([10, 20, 30], -4)", "([], 0)", "((), -1)", "([1], True)", "('abc', 1)", "({0: 1}, 0)", "([1, 2],)", "([1, 2], slice(0, 1))", "([1], 2**70)")
vals = ["0", "1", "-1", "5", "2**60", "-2**60", "True", "False", "1.0", "2**70", "'a'", "None", "float('nan')", "[1]"]
for n in ("eq", "ne", "lt", "le", "gt", "ge"):
    for x in vals:
        for y in vals:
            add("_operator", n, "?", "(%s, %s)" % (x, y))
    add("_operator", n, "A", "(1, 2)", "(2, 1)", "(3, 3)", "(-5, 5)", "(True, 1)", "(False, True)", "(2**60, -2**60)", "(0, 0)")
    add("_operator", n, "D", "(1,)", "(1, 2, 3)", "(1, 1.0)", "(1.5, 2.5)", "('a', 'b')", "(1, 'a')", "(2**70, 1)", "(None, None)")
add("set", "clear", "A", "(set(),)", "({1, 2},)", "({'a'},)", "({1, 'a', None},)", "((lambda s: (s.discard(1), s)[1])({1, 2, 3}),)", "((lambda s: (s.add(5), s.discard(5), s)[2])({1}),)", "({(1, 2), 'a' * 40},)", "({2.5, -1},)", "((lambda s: (s.discard(1), s.discard(2), s)[2])({1, 2}),)")
add("set", "clear", "?", "({1, 2, 3, 4},)", "({1, 2, 3, 4, 5},)", "({1, 2, 3, 4, 5, 6},)")
add("set", "clear", "D", "(set(range(20)),)", "(set(range(100)),)", "({1}, 2)", "()", "(frozenset({1}),)", "((lambda s: ([s.add(i) for i in range(30)], [s.discard(i) for i in range(30)], s)[2])(set()),)")
add("int", "to_bytes", "D", "(-1, 8, 'big')", "(-1, 16, 'little')", "(0, 0, 'big')", "(5, 2, b'big')", "(5, 6, b'little')", "(-2**60, 9, 'big')")
add("set", "clear", "D", "({Dtor()},)", "({1, Dtor()},)")
add("set", "clear", "A", "({keep, 1},)")
add("set", "clear", "A", "((lambda s: ([s.pop() for _ in range(2)], s)[1])({1, 2, 3, 4}),)", "((lambda s: ([s.pop() for _ in range(3)], s)[1])({5, 6, 7, 3}),)", "((lambda s: (s.pop(), s.add(9), s.pop(), s)[3])({1, 2}),)")
