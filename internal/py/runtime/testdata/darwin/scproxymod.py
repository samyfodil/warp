import _scproxy
import urllib.request

s = _scproxy._get_proxy_settings()
print(s is None or type(s) is dict)
if s is not None:
    print(type(s["exclude_simple"]).__name__)
    print(set(s) <= {"exclude_simple", "exceptions"})
    print(all(e is None or type(e) is str for e in s.get("exceptions", ())))
p = _scproxy._get_proxies()
print(type(p).__name__, set(p) <= {"http", "https", "ftp", "gopher", "socks"})
print(all(v.startswith("http://") for v in p.values()))
for f in (_scproxy._get_proxy_settings, _scproxy._get_proxies):
    try:
        f(1)
    except TypeError as e:
        print(e)
print(type(urllib.request.getproxies()).__name__)
print(type(urllib.request.proxy_bypass("localhost")).__name__)


def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
