import builtins, os, sys, tempfile, threading, time, importlib

builtins.racecount = {}

sys.setswitchinterval(0.0002)

d = tempfile.mkdtemp()
sys.path.insert(0, d)

# A finder that switches threads in the find phase, so several threads miss sys.modules together.
class Yield:
    def find_spec(self, name, path, target=None):
        if name.startswith("racemod"):
            time.sleep(0.001)
        return None
sys.meta_path.insert(0, Yield())

def round_(name, n, how):
    with open(os.path.join(d, name + ".py"), "w") as f:
        f.write("import builtins, time\nbuiltins.racecount[__name__] = builtins.racecount.get(__name__, 0) + 1\ntime.sleep(0.01)\nx = 1\n")
    importlib.invalidate_caches()
    errors = []
    def task():
        try:
            if how == "import_module":
                m = importlib.import_module(name)
            else:
                m = __import__(name)
            m.x
        except Exception as e:
            errors.append(repr(e))
    ts = [threading.Thread(target=task) for _ in range(n)]
    for t in ts:
        t.start()
    for t in ts:
        t.join()
    return errors

for how in ("import", "import_module"):
    bad = 0
    for i in range(6):
        bad += len(round_("racemod_%s_%d" % (how, i), 20, how))
    print(how, "partial modules seen:", bad)

# Both import paths mixed on one module.
def mixed(name):
    with open(os.path.join(d, name + ".py"), "w") as f:
        f.write("import builtins, time\nbuiltins.racecount[__name__] = builtins.racecount.get(__name__, 0) + 1\ntime.sleep(0.01)\nx = 1\n")
    importlib.invalidate_caches()
    errors = []
    def task(i):
        try:
            m = importlib.import_module(name) if i % 2 else __import__(name)
            m.x
        except Exception as e:
            errors.append(repr(e))
    ts = [threading.Thread(target=task, args=(i,)) for i in range(20)]
    for t in ts:
        t.start()
    for t in ts:
        t.join()
    return errors

print("mixed partial modules seen:", sum(len(mixed("racemod_mixed_%d" % i)) for i in range(6)))
print("bodies run more than once:", sorted(k for k, v in builtins.racecount.items() if v != 1))

# sys.meta_path's finders run under the import lock, one thread at a time.
import _imp
class Serial:
    def __init__(self):
        self.calls = self.x = 0
        self.held = True
    def find_spec(self, name, path=None, target=None):
        if not name.startswith("racemod"):
            return None
        self.held = self.held and _imp.lock_held()
        self.calls += 1
        x = self.x
        time.sleep(0.001)
        self.x = x + 1
serial = Serial()
sys.meta_path.insert(0, serial)
for i in range(3):
    round_("racemod_serial_%d" % i, 20, "import")
sys.meta_path.remove(serial)
print("finders serialized:", serial.calls > 0 and serial.x == serial.calls, serial.held, _imp.lock_held())
_imp.acquire_lock()
_imp.acquire_lock()
_imp.release_lock()
print("re-entrant:", _imp.lock_held())
_imp.release_lock()
try:
    _imp.release_lock()
except RuntimeError as e:
    print("RuntimeError", e)

# A thread a module's body starts, importing that module, waits for the body to finish.
with open(os.path.join(d, "racemod_self.py"), "w") as f:
    f.write("import builtins, threading, time\n"
            "def run():\n"
            "    import racemod_self\n"
            "    builtins.seen = racemod_self.done\n"
            "th = threading.Thread(target=run)\n"
            "th.start()\n"
            "time.sleep(0.05)\n"
            "done = True\n")
importlib.invalidate_caches()
import racemod_self
racemod_self.th.join()
print("thread started by the body waited:", builtins.seen)
