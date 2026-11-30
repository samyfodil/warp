import json
import sys


def mix(n):
    t = 0
    for i in range(n):
        t += i * 29 % 13
    return t


print(mix(90))


def main():
    s = chr(0xdc80)
    print(len(s), hex(ord(s)), repr(s), ascii(s))
    t = "a\udcff\ud83d\ude00b"
    print(len(t), repr(t), [hex(ord(c)) for c in t])
    print(t[1] == "\udcff", t[2:4] == "\ud83d\ude00", repr(t.upper()), repr(t[::-1]))
    u = chr(0xd83d) + chr(0xde00)
    print(len(u), u == "\ud83d\ude00", u.encode("utf-8", "surrogatepass"), u != "\U0001f600")
    try:
        t.encode()
    except UnicodeEncodeError as x:
        print("UEE", x)
    try:
        "x\ud800\udc00".encode("ascii")
    except UnicodeEncodeError as x:
        print("UEE", x)
    print(b"a\xff\xfeb".decode("utf-8", "surrogateescape") == "a\udcff\udcfeb")
    print(repr(b"a\xff\xfeb".decode("utf-8", "surrogateescape")))
    print("a\udcff\udcfeb".encode("utf-8", "surrogateescape"), "\udc80".encode("ascii", "surrogateescape"))
    print("\ud800".encode("utf-8", "surrogatepass"), b"\xed\xa0\x80".decode("utf-8", "surrogatepass") == "\ud800")
    print("é€\U0001f600".encode("ascii", "backslashreplace"), "é€".encode("ascii", "xmlcharrefreplace"))
    print(b"a\xffb".decode("utf-8", "backslashreplace"))
    print(sorted(["\ue000", "\ud800", "\ud7ff", "\U00010000"]) == ["\ud7ff", "\ud800", "\ue000", "\U00010000"])
    print(json.dumps("\udc80"), json.dumps("\udc80", ensure_ascii=False) == '"\udc80"')
    print(repr("x\udc80y".split("\udc80")), "\udc80" in "ab\udc80", "ab\udc80".find("\udc80"))
    print(f"{s!r:>10}|", "%r" % s, "{:c}".format(0xdc80) == s, "\udc80".isprintable(), "\udc80".isalpha())
    print(sys.stdout.write("ok\n"))
    try:
        print("bad", s)
    except UnicodeEncodeError as x:
        print()
        print("UEE", x)


main()
