# A FileIO whose __init__ fails owns no descriptor afterwards: the caller's fd stays the caller's,
# one it opened itself is closed (fileio_init's error path).
import io, os, tempfile

class Blocked(Exception):
    pass

class MyFileIO(io.FileIO):
    def __setattr__(self, name, value):
        if name == "name":
            raise Blocked("blocked setting name")
        return super().__setattr__(name, value)

path = tempfile.mktemp()
with open(path, "w") as f:
    f.write("x")
fd = os.open(path, os.O_RDONLY)
try:
    MyFileIO(fd)
except Blocked as e:
    print("Blocked", e)
os.close(fd)
print("fd still the caller's")
try:
    MyFileIO(path)
except Blocked as e:
    print("Blocked", e)
os.remove(path)
print("done")
