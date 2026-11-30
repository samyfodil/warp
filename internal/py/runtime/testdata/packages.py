def mix19(n):
    t = 0
    for i in range(n):
        t += i * 67 % 53
    return t


print(mix19(97))

import pkgdemo
import pkgdemo.deep
from pkgdemo import inner, sub
from pkgdemo.inner import Y
print(pkgdemo.X, pkgdemo.f(), pkgdemo.s2.f(), pkgdemo.deep.Z, inner.Y, Y, sub.f(), pkgdemo.inner is inner)
print(pkgdemo.deep.__package__, pkgdemo.deep.__file__.endswith('pkgdemo/deep.py'), inner.__package__)
import sys
print(sorted(k for k in sys.modules if k.startswith('pkgdemo')))
