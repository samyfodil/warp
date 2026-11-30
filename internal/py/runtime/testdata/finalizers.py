def mix(n):
    t = 0
    for i in range(n):
        t += i * 29 % 13
    return t


print(mix(90))
order = []


class Node:
    def __init__(self, name, other=None):
        self.name = name
        self.other = other

    def __del__(self):
        order.append(self.name)
        print("del", self.name, self.other.name if self.other else None)


class Saver:
    saved = []

    def __del__(self):
        print("resurrect", len(Saver.saved))
        Saver.saved.append(self)


class Raiser:
    def __del__(self):
        raise RuntimeError("ignored")


a = Node("a")
b = Node("b", a)
c = Node("c")
c.other = c
s = Saver()
x = Raiser()
kept = [Node("in-list-1"), Node("in-list-2")]
print("end of program")
