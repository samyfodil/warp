# A class call reads __init__ once __new__, or a builtin base's constructor, has returned, as type_call
# reads tp_init: Python there may replace __init__ and let go of the old one, which then dies.
# _abc_init holds the __bases__ it reads while it looks up each base's __abstractmethods__, which can
# run Python that gives the class other bases and collects the old ones. Each Python step makes and
# drops functions, so a freed object's cell is reused.
import _abc
import abc
import gc
import weakref

log = []


def churn():
    fs = [(lambda k=k: k) for k in range(500)]
    del fs
    gc.collect()


def new_init(self, *args):
    log.append('new __init__ %s %d' % (type(self).__name__, len(args)))


def user_new():
    class C:
        def __new__(cls, *args):
            cls.__init__ = new_init
            churn()
            return object.__new__(cls)

        def __init__(self, *args):
            log.append('old __init__')

    w = weakref.ref(C.__dict__['__init__'], lambda w: log.append('old __init__ died'))
    C(1)
    C(1, 2)
    print('user __new__', log, w())
    log.clear()


def sub_new():
    class C:
        def __new__(cls, *args):
            D.__init__ = new_init
            churn()
            return object.__new__(D)

        def __init__(self, *args):
            log.append('old C __init__')

    class D(C):
        def __init__(self, *args):
            log.append('old D __init__')

    C(1)
    print('subclass __new__', log)
    log.clear()


def tuple_base():
    class T(tuple):
        def __init__(self, it):
            log.append('old __init__')

    class Items:
        def __iter__(self):
            T.__init__ = new_init
            churn()
            return iter((1, 2))

    t = T(Items())
    print('tuple base', t, log)
    log.clear()


def str_base():
    class S(str):
        def __init__(self, x):
            log.append('old __init__')

    class Named:
        def __str__(self):
            S.__init__ = new_init
            churn()
            return 'named'

    s = S(Named())
    print('str base', s, log)
    log.clear()


def object_init_back():
    class C:
        def __new__(cls, *args):
            del cls.__init__
            churn()
            return object.__new__(cls)

        def __init__(self, *args):
            log.append('old __init__')

    try:
        C(1)
    except TypeError as e:
        log.append('TypeError')
    print('__init__ deleted', log)
    log.clear()


held = {}


class BM(type):
    def __getattr__(cls, name):
        log.append('getattr %s %s' % (cls.__name__, name))
        k = held.pop('k', None)
        if k is not None:
            k.__bases__ = (N,)
            churn()
        raise AttributeError(name)

    def __del__(cls):
        log.append('del ' + cls.__name__)


class KM(BM, abc.ABCMeta):
    pass


N = BM('N', (), {})


def make_k():
    return KM('K', (BM('B1', (), {}), BM('B2', (), {}), BM('B3', (), {})), {})


def abc_bases():
    # K's bases live in K alone: the first one's __getattr__ gives K others, and the collection
    # that follows finds the old ones unreachable but for what _abc_init holds.
    k = make_k()
    log.clear()
    held['k'] = k
    _abc._abc_init(k)
    print('abc bases', log, k.__bases__)
    log.clear()
    gc.collect()
    log.clear()


user_new()
sub_new()
tuple_base()
str_base()
object_init_back()
abc_bases()
