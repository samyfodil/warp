import os
import select

r, w = os.pipe()
kq = select.kqueue() if hasattr(select, "kqueue") else None
names = os.listdir("/dev/fd")
print(str(r) in names, str(w) in names, all(n.isdigit() for n in names))
print(kq is None or str(kq.fileno()) in names)
print(sorted(os.listdir(os.fsencode("/dev/fd")))[:1] == [b"0"])

ents = {e.name: e for e in os.scandir("/dev/fd")}
print(str(r) in ents, str(w) in ents, all(e.inode() > 0 for e in ents.values()))
if kq is None:
    print(True)
else:
    try:
        ents[str(kq.fileno())].is_dir()
        print(True)
    except OSError as e:
        print(e.errno == 9)
d = os.path.dirname(os.path.abspath(__file__))
print([e.is_file() for e in os.scandir(d) if e.name == os.path.basename(__file__)], any(e.is_dir() for e in os.scandir(d + "/..")))
