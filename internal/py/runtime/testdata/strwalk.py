import re

ascii_text = "".join(chr(97 + i % 26) for i in range(5000))
wide = "".join("aé€😀"[i % 4] for i in range(5000))
lone = "x" * 100 + "\ud800" + "y" * 100
for s in (ascii_text, wide, lone):
    print(len(s), ascii([s[0], s[-1], s[2500 % len(s)], s[100:110], s[::997], s[-3:], s[4000:3990:-3]]))
    total = 0
    for i in range(0, len(s), 7):
        total += ord(s[i])
    print(total, sum(ord(c) for c in s) % 100003)
    word = re.compile(r"\w")
    hits = [word.match(s, i) is not None for i in range(0, len(s), 101)]
    print(sum(hits), ascii(re.compile(r".{3}").search(s, len(s) - 5).group()))
    print(ascii(re.sub(r"[a-c]", lambda m: m.group().upper() * 2 + "é" * 70 + "z" * 70, s[:200])[:60]))
print(ascii([wide[i] for i in (1, 2, 3, -1)]), wide.index("€", 4000), len(wide[1:4999]), lone[100] == "\ud800")
