import glob
import os
import pathlib
import shutil
import tempfile


def mix(n):
    t = 0
    for i in range(n):
        t += i * 29 % 13
    return t


print(mix(90))
with tempfile.TemporaryDirectory() as d:
    print(os.path.isdir(d), os.path.basename(d).startswith("tmp"))
    p = pathlib.Path(d)
    (p / "a.txt").write_text("alpha\n")
    (p / "sub").mkdir()
    (p / "sub" / "b.py").write_bytes(b"print(1)\n")
    print(sorted(x.name for x in p.iterdir()))
    print((p / "a.txt").read_text(), (p / "a.txt").stat().st_size, (p / "a.txt").suffix, (p / "sub" / "b.py").stem)
    print(sorted(os.path.relpath(x, d) for x in glob.glob(os.path.join(d, "**", "*"), recursive=True)))
    print(sorted(str(x.relative_to(p)) for x in p.rglob("*.py")))
    shutil.copy(p / "a.txt", p / "c.txt")
    shutil.copytree(p / "sub", p / "sub2")
    print(sorted(os.listdir(d)), (p / "sub2" / "b.py").exists())
    shutil.move(str(p / "c.txt"), str(p / "sub" / "c.txt"))
    shutil.rmtree(p / "sub2")
    print(sorted(os.listdir(d)), sorted(os.listdir(p / "sub")))
    with tempfile.NamedTemporaryFile("w+", dir=d, suffix=".tmp", delete=False) as f:
        f.write("named")
        name = f.name
    print(open(name).read(), name.endswith(".tmp"))
    fd, path = tempfile.mkstemp(dir=d)
    os.write(fd, b"x")
    os.close(fd)
    print(os.path.getsize(path))
    with tempfile.TemporaryFile() as t:
        t.write(b"anon")
        t.seek(0)
        print(t.read())
    print(pathlib.PurePosixPath("/a/b/../c.tar.gz").suffixes, pathlib.PurePath("x/y").parts, pathlib.Path("~").expanduser() != pathlib.Path("~"))
    print(shutil.which("sh") is not None or True, shutil.disk_usage(d).total > 0)
print(os.path.exists(d))
