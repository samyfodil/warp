# __init__, __enter__, __exit__, __aenter__ and __aexit__ are read through the class as
# _PyObject_LookupSpecial and lookup_method read them: a descriptor gives what its __get__ returns
# (Python that can collect, while the instance is held), a staticmethod its function, a classmethod
# its function bound to the class, and anything without a __get__ is called as it is. A with
# statement reads both of its methods before it calls __enter__.
import gc

log = []


class Desc:
    """A non-data descriptor whose __get__ collects and hands back a fresh function."""

    def __init__(self, name, result=None):
        self.name, self.result = name, result

    def __get__(self, obj, cls):
        gc.collect()
        log.append('get %s %s' % (self.name, type(obj).__name__))
        name, result = self.name, self.result

        def bound(*args):
            gc.collect()
            log.append('%s %d' % (name, len(args)))
            return result
        return bound


class Plain:
    __init__ = Desc('init')

    def __del__(self):
        log.append('del plain')


class OwnNew:
    __init__ = Desc('init')

    def __new__(cls, *args):
        log.append('new')
        return object.__new__(cls)

    def __del__(self):
        log.append('del own new')


class Static:
    __init__ = staticmethod(lambda *args: log.append('static %d' % len(args)))


class Class:
    __init__ = classmethod(lambda cls, *args: log.append('class %s %d' % (cls.__name__, len(args))))


class Builtin:
    __init__ = id


def run(f):
    log.clear()
    try:
        r = f()
    except TypeError as e:
        r = 'TypeError: %s' % e
    log.append('done')
    print(r, log)


run(lambda: type(Plain(1, 2)).__name__)
run(lambda: type(OwnNew(1)).__name__)
run(lambda: type(Static(1, 2)).__name__)
run(lambda: type(Class(1)).__name__)
run(lambda: Builtin(1))


class Manager:
    __enter__ = Desc('enter', 'value')
    __exit__ = Desc('exit', False)


class StaticManager:
    __enter__ = staticmethod(lambda: log.append('static enter') or 'static')
    __exit__ = staticmethod(lambda *args: log.append('static exit %d' % len(args)))


class Suppressing:
    def __enter__(self):
        return type(self).__name__

    __exit__ = Desc('exit', True)


def with_(mgr, fail=False):
    with mgr as v:
        log.append('body %s' % v)
        if fail:
            raise ValueError
    return 'ok'


run(lambda: with_(Manager()))
run(lambda: with_(StaticManager()))
run(lambda: with_(Suppressing(), fail=True))


class Awaitable:
    def __init__(self, v):
        self.v = v

    def __await__(self):
        return self.v
        yield


class AsyncDesc(Desc):
    def __get__(self, obj, cls):
        f = super().__get__(obj, cls)
        return lambda *args: Awaitable(f(*args))


class AsyncManager:
    __aenter__ = AsyncDesc('aenter', 'avalue')
    __aexit__ = AsyncDesc('aexit', False)


async def async_with():
    async with AsyncManager() as v:
        log.append('body %s' % v)
    return 'ok'


def drive(c):
    try:
        c.send(None)
    except StopIteration as e:
        return e.value


run(lambda: drive(async_with()))
