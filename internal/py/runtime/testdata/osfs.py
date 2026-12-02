import os, sys, errno, stat


def mix(n):
    t = 0
    for i in range(n):
        t += i * 29 % 13
    return t


print(mix(90))


def main():
    print(os.name, os.sep, os.path.join("a", "b"))
    print("posix" in sys.builtin_module_names, errno.ENOENT, errno.errorcode[2])
    d = os.getcwd()
    print(os.path.isabs(d), os.path.realpath(".") == d)
    base = os.path.join(os.environ.get("TMPDIR", os.environ.get("TEMP", "/tmp")), "warp_os_%d" % os.getpid())
    if os.path.exists(base):
        for n in os.listdir(base):
            os.unlink(os.path.join(base, n))
        os.rmdir(base)
    os.mkdir(base)
    fd = os.open(os.path.join(base, "f.txt"), os.O_WRONLY | os.O_CREAT, 0o644)
    print(os.write(fd, b"hello\n"))
    os.close(fd)
    st = os.stat(os.path.join(base, "f.txt"))
    print(st.st_size, stat.S_ISREG(st.st_mode), oct(st.st_mode & 0o777), type(st).__name__, len(st))
    print(sorted(os.listdir(base)))
    with os.scandir(base) as it:
        for e in it:
            print(e.name, e.is_file(), e.is_dir(), e.path == os.path.join(base, "f.txt"), repr(e))
    try:
        os.stat("/nonexistent/x")
    except FileNotFoundError as e:
        print("FNF", e.errno, e.filename, e)
    try:
        os.mkdir(base)
    except FileExistsError as e:
        print("FEE", e.errno, e.filename == base, e.strerror)
    os.symlink("f.txt", os.path.join(base, "l"))
    print(os.readlink(os.path.join(base, "l")), os.path.islink(os.path.join(base, "l")))
    os.rename(os.path.join(base, "f.txt"), os.path.join(base, "g.txt"))
    print(sorted(os.listdir(base)))
    fd = os.open(os.path.join(base, "g.txt"), os.O_RDONLY)
    print(os.read(fd, 100))
    os.close(fd)
    os.environ["WARP_PROBE"] = "1"
    print(os.environ.get("WARP_PROBE"), os.getenv("WARP_PROBE"), "PATH" in os.environ)
    os.chdir(base)
    print(os.getcwd() == os.path.realpath(base), os.path.exists("g.txt"))
    for n in os.listdir("."):
        os.unlink(n)
    os.chdir(d)
    os.rmdir(base)
    print(os.path.exists(base))
    print(list(os.walk("/nonexistent")))
    print(os.fspath(os.path.join("x", "y")), os.path.splitext("a/b.txt"), os.path.expanduser("~") != "~")
    print(isinstance(os.getpid(), int), os.cpu_count() > 0, len(os.urandom(4)))
    try:
        os.close(9999)
    except OSError as e:
        print("EBADF", e.errno == errno.EBADF)

    print(os.path.realpath(".") == d, os.path.abspath("x") == os.path.join(d, "x"))
    # The file system's error handler: surrogateescape over bytes names, surrogatepass over Windows'
    # UTF-16 ones, where a byte that is not UTF-8 names nothing.
    try:
        print(os.fsencode("a\udcff"), os.fsdecode(b"a\xff") == "a\udcff")
    except UnicodeDecodeError as e:
        print(sys.getfilesystemencodeerrors(), os.fsencode("a\udcff"), e.reason)
    print(os.strerror(errno.ENOENT), os.access(d, os.R_OK), os.access("/nonexistent", os.F_OK))
    print(isinstance(os.stat_result, type), os.stat_result.n_sequence_fields, os.stat_result.n_unnamed_fields)
    fd = os.open(os.devnull, os.O_RDONLY)
    print(os.read(fd, 10), os.isatty(fd))
    fd2 = os.dup(fd)
    print(fd2 != fd, os.get_inheritable(fd2))
    os.close(fd)
    os.close(fd2)
    r, w = os.pipe()
    os.write(w, b"piped")
    os.close(w)
    print(os.read(r, 100), os.read(r, 100))
    os.close(r)
    hooks = []
    sys.addaudithook(lambda ev, args: hooks.append(ev) if ev.startswith("warp.") else None)
    sys.audit("warp.test", 1, 2)
    print(hooks)


main()
