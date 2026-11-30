# Deleting a nested structure runs every finalizer in it at once, innermost last, as CPython's
# dealloc chain does (test_ordered_dict's highly_nested_subclass).
from collections import OrderedDict

deleted = []
class MyOD(OrderedDict):
    def __del__(self):
        deleted.append(self.i)

obj = None
for i in range(100):
    obj = MyOD([(None, obj)])
    obj.i = i
del obj
print(deleted == list(reversed(range(100))), len(deleted))

deleted.clear()
class Node:
    def __init__(self, i, nxt):
        self.i, self.nxt = i, nxt
    def __del__(self):
        deleted.append(self.i)

head = None
for i in range(1000):
    head = Node(i, head)
head = None
print(len(deleted), deleted[:3], deleted[-3:])
