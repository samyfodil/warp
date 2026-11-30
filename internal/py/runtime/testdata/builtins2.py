def odd_sum(n):
    s = 0
    for i in range(n):
        if i % 2:
            s += i
    return s


print(odd_sum(101))
print(chr(65), chr(0x1F600), ord("a"), ord("€"), hex(255), hex(-42), oct(8), bin(10), bin(-5), hex(2 ** 70))
print(round(2.5), round(3.5), round(-2.5), round(2.675, 2), round(1234.5678, -2), round(15, -1), round(25, -1), round(1.5), round(7), round(0.1 + 0.2, 10), round(-0.0))
print(divmod(17, 5), divmod(-17, 5), divmod(17.5, 5), list(map(str, [1, 2])), list(map(lambda a, b: a * b, [1, 2, 3], [4, 5])))
print(list(filter(None, [0, 1, "", "x", [], [0]])), list(filter(lambda v: v > 2, range(6))), next(map(abs, [-9])))


class P:
    def __init__(self):
        self.a = 1


p = P()
print(getattr(p, "a"), getattr(p, "b", "dflt"), hasattr(p, "a"), hasattr(p, "zz"), id(p) == id(p), id(p) == id(P()))
setattr(p, "b", 2)
delattr(p, "a")
print(vars(p), ascii("héllo"), ascii(["ü"]))
s = "Hello, World"
print(s.count("l"), s.count("l", 4), s.count(""), s.find("o"), s.rfind("o"), s.find("o", 5, 8), s.index("W"), s.rindex("l"))
print(s.startswith(("He", "x")), s.endswith("ld"), s.startswith("World", 7), s.endswith("Hello", 0, 5), s.lower(), s.upper(), s.swapcase())
print("  pad  ".strip(), "xxhixx".strip("x"), "  l".lstrip(), "r  ".rstrip() + "|", "abc".ljust(6, "*"), "abc".rjust(6), "abc".center(8, "-"), "ab".center(5), "42".zfill(5), "-42".zfill(6))
print("hello world".title(), "hELLO".capitalize(), "Straße".casefold(), "123".isdigit(), "abc".isalpha(), "a1".isalnum(), " \t".isspace(), "ABC".isupper(), "abc".islower(), "Title Case".istitle(), "x_1".isidentifier(), "1x".isidentifier())
print("a=b=c".partition("="), "a=b=c".rpartition("="), "abc".partition("z"), "l1\nl2\r\nl3".splitlines(), "x\ny\n".splitlines(True), "a\tb".expandtabs(4))
print("a b c".rsplit(None, 1), "a,b,c".rsplit(",", 1), " a b ".rsplit(), "prefix_x".removeprefix("prefix_"), "x.py".removesuffix(".py"), "aaa".replace("a", "b", 2))
words = ["b", "a"]
words.remove("b")
print(words, (255).bit_length(), (-8).bit_length(), (2.0).is_integer(), (2.5).is_integer())
d = {"k": 1}
d.clear()
print(d, len(d))
for bad in [lambda: chr(-1), lambda: ord("ab"), lambda: [1].remove(2), lambda: "x".index("y")]:
    try:
        bad()
    except (ValueError, TypeError) as e:
        print(type(e).__name__, e)
