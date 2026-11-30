def mix(n):
    t = 0
    for i in range(n):
        t += i * 43 % 29
    return t


print(mix(90))
import sys, os, tempfile, importlib
d = tempfile.mkdtemp()
def write(rel, text):
    p = os.path.join(d, rel)
    os.makedirs(os.path.dirname(p), exist_ok=True)
    with open(p, 'w') as f:
        f.write(text)
write('rtmod_a.py', 'X = 41\ndef inc(v):\n    return v + 1\n')
write('rtpkg/__init__.py', 'from . import helper\nfrom .helper import h as hh\nNAME = "pkg"\n')
write('rtpkg/helper.py', 'def h():\n    return __name__\n')
write('rtpkg/sub/__init__.py', 'from .. import helper\nVAL = helper.h()\n')
write('nspkg/inner/leaf.py', 'LEAF = 1\n')
write('badmod.py', 'x = = 1\n')
write('failmod.py', 'raise ValueError("init failed")\n')
sys.path.insert(0, d)
m = importlib.import_module('rtmod_a')
print(m.inc(m.X), m.__name__, os.path.basename(m.__file__))
p = importlib.import_module('rtpkg')
print(p.NAME, p.helper.h(), p.hh(), [os.path.basename(x) for x in p.__path__])
s = importlib.import_module('rtpkg.sub')
print(s.VAL, s.__package__)
leaf = importlib.import_module('nspkg.inner.leaf')
print(leaf.LEAF, type(sys.modules['nspkg'].__path__).__name__, repr(sys.modules['nspkg']).split(' from')[0])
print(m.__spec__.name, type(m.__loader__).__name__, m.__spec__.origin == m.__file__)
print(repr(m).startswith("<module 'rtmod_a' from '"))
mod = __import__('rtm' + 'od_a')
print(mod is m)
try:
    importlib.import_module('badmod')
except SyntaxError as e:
    print('SyntaxError', os.path.basename(e.filename), e.lineno)
try:
    importlib.import_module('failmod')
except ValueError as e:
    print('ValueError', e, 'failmod' in sys.modules)
try:
    importlib.import_module('no_such_mod_xyz')
except ModuleNotFoundError as e:
    print(e, e.name)
try:
    from rtpkg import nothing_here
except ImportError as e:
    print(str(e).split(' (')[0], e.name)
try:
    from . import x
except ImportError as e:
    print(type(e).__name__, e, e.name)
g = {'__package__': 'importlib'}
exec('from . import machinery\nprint(machinery.__name__)', g)
g2 = {'__name__': 'importlib.foo'}
exec('from .util import find_spec\nprint(find_spec.__name__)', g2)
try:
    exec('from ... import z', {'__package__': 'importlib'})
except ImportError as e:
    print(e)
tw = importlib.import_module('textwrap')
print(tw.dedent('   a\n   b'))
print(os.path.basename(__file__), __spec__, type(__loader__).__name__, __package__, __cached__)
print([k for k in globals() if k.startswith('__') and k != '__warningregistry__'])
