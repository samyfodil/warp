from .sub import f
from . import sub as s2
X = 1
print("pkg init", __name__, __package__, [p.endswith("pkgdemo") for p in __path__])
