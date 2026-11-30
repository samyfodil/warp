def mix(n):
    h = 7
    for i in range(n):
        h = (h * 33 + i) % 1000003
    return h


print(mix(50))


class Typed:
    def __init__(self, kind):
        self.kind = kind

    def __set_name__(self, owner, name):
        self.name = "_" + name

    def __get__(self, obj, objtype=None):
        if obj is None:
            return self
        return getattr(obj, self.name, None)

    def __set__(self, obj, value):
        if not isinstance(value, self.kind):
            raise TypeError(f"{self.name[1:]} must be {self.kind.__name__}")
        setattr(obj, self.name, value)

    def __delete__(self, obj):
        delattr(obj, self.name)


class Lazy:
    def __init__(self, fn):
        self.fn = fn

    def __get__(self, obj, objtype=None):
        if obj is None:
            return "lazy on class"
        value = self.fn(obj)
        obj.__dict__[self.fn.__name__] = value
        return value


class Person:
    name = Typed(str)
    age = Typed(int)

    def __init__(self, name, age):
        self.name = name
        self.age = age

    @Lazy
    def greeting(self):
        print("computing")
        return "hello " + self.name


p = Person("ann", 30)
print(p.name, p.age, p._name, isinstance(Person.name, Typed), Person.greeting)
print(p.greeting)
print(p.greeting)
try:
    p.age = "old"
except TypeError as err:
    print("TypeError:", err)
del p.age
print(p.age, "age" in p.__dict__, "_age" in p.__dict__)
p.__dict__["name"] = "shadow"
print(p.name)


class ReadOnly:
    def __get__(self, obj, objtype=None):
        return 42

    def __delete__(self, obj):
        pass


class Holder:
    answer = ReadOnly()


h = Holder()
print(h.answer, Holder.answer)
try:
    h.answer = 1
except AttributeError as err:
    print("AttributeError:", err)


class Method:
    def __init__(self, fn):
        self.fn = fn

    def __get__(self, obj, objtype=None):
        return lambda *a: self.fn(obj, *a)


class Calc:
    def __init__(self, base):
        self.base = base

    @Method
    def add(self, x):
        return self.base + x


print(Calc(10).add(5), [Calc(i).add(1) for i in range(3)])
