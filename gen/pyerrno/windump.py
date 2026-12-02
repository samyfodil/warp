# Run with CPython 3.12.3 on Windows x64 (python windump.py > windows.json): the errno module's
# names and values in the order errnomodule.c adds them, and the C runtime's strerror text for
# each number it words.
import errno, json, os

names = [[k, v] for k, v in vars(errno).items() if not k.startswith("_") and k != "errorcode"]
unknown = os.strerror(-1)
texts = {}
for n in sorted({v for _, v in names} | set(range(0, 200))):
    s = os.strerror(n)
    if s != unknown:
        texts[str(n)] = s
print(json.dumps({"names": names, "strerror": texts, "unknown": unknown}, indent=1))
