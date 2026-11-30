def mix10(n):
    t = 0
    for i in range(n):
        t += i * 29 % 17
    return t


print(mix10(68))
import re

m = re.search(r"(?P<w>\w+) (\d+)", "ab 12 cd")
print(repr(m), m.group(), m.group(1, 2), m.groups(), m.groupdict(), m.span(2), m.start("w"), m.lastindex, m.lastgroup, m[0], m.re, m.string, m.pos, m.endpos)
print(repr(re.compile("a+", re.I)), repr(re.compile("x", re.I | re.M)), re.compile("a").flags, re.compile("(a)(?P<b>c)").groupindex, re.compile("(a)(b)").groups)
print(re.findall(r"\d", "a1b2"), re.findall(r"(\w)(\d)", "a1b2"), re.findall(r"(\d)", "x"), re.findall(r"", "ab"))
print(re.sub(r"(\w)(\d)", r"\2\1", "a1 b2"), re.sub(r"(?P<x>a)", r"[\g<x>]", "bab"), re.subn("a", "b", "aaa", count=2), re.sub("", "-", "ab"), re.sub(r"x*", "-", "abxd"))
print(re.split(r",\s*", "a, b,c"), re.split(r"(,)", "a,b"), re.split(r"x*", "axbc"), re.split(",", "a,b,c", maxsplit=1), re.split(r"\b", "a b"))
print([m.span() for m in re.finditer(r"\d+", "a12b345")], re.fullmatch(r"\d+", "123"), re.fullmatch(r"a|ab", "ab"), re.match("b", "ab"))
print(re.escape("a.b*c?d e"), re.escape("x-y_z"))
try:
    re.compile("(a")
except re.error as e:
    print("error", type(e).__name__, isinstance(e, Exception))
print(re.sub(r"\d", lambda m: str(int(m.group()) * 2), "a1b5"), re.match(r"(a)?b", "b").groups(), re.match(r"(a)?b", "b").groups("-"))
print(re.search(r"^b", "a\nb", re.M).span(), re.search(r"a.b", "a\nb", re.S).group(), re.findall(r"A", "aA", re.I), re.search(r"\Aab\Z", "ab").group())
print(re.findall(r"(?P<a>x)(?P=a)", "xx yy xx"), re.sub(r"\s+", " ", "a   b\t\nc"), re.match(r"\d{,2}", "1234").group(), re.findall(r"[^\]]+", "a]b"))
words = re.compile(r"\b[a-z]+\b", re.IGNORECASE)
print(words.findall("Hello World, 42 times"), words.sub(lambda m: m.group().upper(), "go on"), bool(re.match(r"(?i)hello", "HELLO")))
date = re.compile(r"""
    (\d{4})  # year
    -(\d{2}) # month
""", re.VERBOSE)
print(date.match("2024-05").groups(), re.compile(r"(?x) a b ").match("ab").group())
print(re.match(r"(\w+)@(\w+)\.com", "me@site.com").expand(r"\2 at \1"), re.sub(r"(a)", r"\1\n", "xa"))
