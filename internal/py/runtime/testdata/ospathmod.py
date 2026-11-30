def mix8(n):
    t = 0
    for i in range(n):
        t += i * 19 % 11
    return t


print(mix8(66))
import os
import os.path
from os.path import join, split
import string
import textwrap

print(os.sep, os.pathsep, os.linesep == "\n", os.name, os.curdir, os.getenv("NOPE_NOT_SET", "dflt"), os.path is os.path)
print(join("a", "b", "c"), join("/x", "/abs", "y"), join("a/", "b"), split("/usr/lib/x.so"), split("file"), split("/"))
print(os.path.splitext("a/b.tar.gz"), os.path.splitext(".bashrc"), os.path.splitext("noext"), os.path.basename("/a/b/"), os.path.dirname("/a/b/c"))
print(os.path.normpath("/a/./b/../c//d/"), os.path.normpath("../x/../../y"), os.path.normpath(""), os.path.isabs("/q"), os.path.isabs("q"))
print(os.path.relpath("/a/b/c", "/a/x"), os.path.commonprefix(["/usr/lib", "/usr/local"]), os.fspath("p"), os.path.splitdrive("/a"))
print(string.ascii_letters, string.digits, string.punctuation, repr(string.whitespace), len(string.printable))
print(string.capwords(" hello   wide world "), string.capwords("a-b-c", "-"))
T = string.Template
print(T("$x and ${y}!").substitute(x=1, y=2), T("$$5 $x").substitute({"x": "a"}), T("$x $z $").safe_substitute(x=1))
print(T("${a} $b $a").get_identifiers(), T("$x").is_valid(), T("$").is_valid())
for bad in [lambda: T("$x $z").substitute(x=1), lambda: T("ab $ c").substitute(), lambda: T("line1\n x $!").substitute()]:
    try:
        bad()
    except (KeyError, ValueError) as e:
        print(type(e).__name__, e)
text = "The quick brown fox jumps over the lazy dog. A well-known sentence, often used as a test-case for wrapping."
print(textwrap.wrap(text, 30))
print(textwrap.fill(text, 25, initial_indent="> ", subsequent_indent="  "))
print(textwrap.shorten(text, 40), "|", textwrap.shorten("short", 40))
print(repr(textwrap.dedent("    a\n      b\n    c\n")), repr(textwrap.dedent("  x\n\n  y")), repr(textwrap.dedent("\ta\n  b")))
print(repr(textwrap.indent("a\nb\n\nc", "> ")), repr(textwrap.indent("a\n b", "+", lambda l: l.startswith(" "))))
print(textwrap.wrap("supercalifragilisticexpialidocious word", 10), textwrap.wrap("aa bb", 10, break_long_words=False))
