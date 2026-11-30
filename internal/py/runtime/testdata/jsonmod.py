def walk(n):
    t = 0
    for i in range(n):
        t += i * 3 % 4
    return t


print(walk(50))
import json

data = {"name": "Ann", "tags": ["a", "b"], "n": 3, "f": 2.5, "ok": True, "none": None, "nested": {"x": [1, {"y": ()}]}}
print(json.dumps(data))
print(json.dumps(data, sort_keys=True, indent=2))
print(json.dumps([1, 2], indent="\t"), json.dumps({}, indent=2), json.dumps([], indent=2))
print(json.dumps({"a": 1, "b": [1, 2]}, separators=(",", ":")), json.dumps("é€😀\n\t\"\\"), json.dumps("é€😀", ensure_ascii=False))
print(json.dumps({1: "int", 2.5: "float", True: "t", None: "n"}), json.dumps(float("inf")), json.dumps([float("nan"), -float("inf")]))
print(json.dumps(10**30), json.dumps(1e100), json.dumps(0.1 + 0.2), json.dumps(-0.0), json.dumps(1.0))


class Pt:
    def __init__(self, x):
        self.x = x


print(json.dumps({"p": Pt(3)}, default=lambda o: {"x": o.x}), json.dumps({(1, 2): 1}, skipkeys=True))
for bad in [lambda: json.dumps({(1, 2): 1}), lambda: json.dumps(Pt(1)), lambda: json.dumps(float("nan"), allow_nan=False)]:
    try:
        bad()
    except (TypeError, ValueError) as e:
        print(type(e).__name__ + ":", e)
cyc = []
cyc.append(cyc)
try:
    json.dumps(cyc)
except ValueError as e:
    print("ValueError:", e)
print(json.loads('{"a": [1, 2.5, -3e2, true, false, null], "b": {"c": "d\\u00e9\\ud83d\\ude00\\n"}}'))
print(json.loads("  42 "), json.loads('"s"'), json.loads("[]"), json.loads("{}"), json.loads("-0"), json.loads("1E3"), json.loads("12345678901234567890"))
print(json.loads('{"k": 1, "k": 2}'), json.loads("[NaN, Infinity, -Infinity]"), json.loads(b'[1]'))
for doc in ['', '[1,', '{"a" 1}', '{a: 1}', '[1 2]', '"abc', '[1] x', '{"a": 1,}', '[1,]', '"\\q"', '\n\n  [tru]', '"a\x01"']:
    try:
        json.loads(doc)
    except json.JSONDecodeError as e:
        print(repr(doc), "->", e, (e.pos, e.lineno, e.colno), isinstance(e, ValueError))
import io

buf = io.StringIO()
json.dump({"z": [1]}, buf, indent=1)
print(repr(buf.getvalue()))
buf.seek(0)
print(json.load(buf))
import json.encoder, json.scanner
import enum

print(json.scanner.c_make_scanner is not None, json.encoder.c_make_encoder is not None)
print(json.loads('{"a": {"b": [1.5, 2]}}', object_hook=lambda d: sorted(d.items())))
print(json.loads('{"a": 1, "b": 2}', object_pairs_hook=lambda p: p[::-1]))
print(json.loads('[1, 2.5, NaN, -Infinity]', parse_int=lambda s: "i" + s, parse_float=lambda s: "f" + s, parse_constant=lambda s: "c" + s))
twice = json.loads('[{"key": 1}, {"key": 2}]')
print(list(twice[0])[0] is list(twice[1])[0])


class Color(enum.IntEnum):
    RED = 1


class F(float):
    def __repr__(self):
        return "F!"


class S(str):
    pass


class D(dict):
    def items(self):
        return [("z", 26), ("a", 1)]


class L(list):
    def __iter__(self):
        return iter([9, 8])


print(json.dumps([Color.RED, F(2.5), S("s"), {Color.RED: F(1.0), F(0.5): S("v")}]))
print(json.dumps(D(q=1)), json.dumps(D(q=1), sort_keys=True), json.dumps(L([1, 2, 3])), json.dumps((1, (2,))))
print(json.dumps({"b": 1, "a": {"d": 2, "c": 3}}, sort_keys=True), json.dumps({}), json.dumps([]), json.dumps(D()))
for bad in [lambda: json.dumps({1: 2, "a": 3}, sort_keys=True), lambda: json.dumps([F("inf")], allow_nan=False)]:
    try:
        bad()
    except (TypeError, ValueError) as e:
        print(type(e).__name__ + ":", e)


class Deep(json.JSONEncoder):
    def default(self, o):
        return [o]


try:
    Deep(check_circular=False).encode(5j)
except RecursionError:
    print("RecursionError")
d = {}
d["self"] = d
try:
    json.dumps(d)
except ValueError as e:
    print("ValueError:", e)
print(json.loads("[" * 50 + "]" * 50) == eval("[" * 50 + "]" * 50), json.loads('"\\ud800x"') == "\ud800x")
shrinking = [object()] * 10


def crasher(obj):
    del shrinking[-1]


print(json.dumps(shrinking, default=crasher))
import sys

for big in (sys.maxsize + 1, -sys.maxsize - 2):
    try:
        json.decoder.scanstring(b"xxx", big)
    except (OverflowError, TypeError) as e:
        print(type(e).__name__ + ":", e)
