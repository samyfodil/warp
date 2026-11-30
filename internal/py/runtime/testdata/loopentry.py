# A loop that starts at a function's first instruction, whose parameter changes kind on the way
# round: the back edge must not reload the parameter from its slot.


class Node:
    def __init__(self, parent):
        self.parent = parent


def depth(node):
    while node is not None:
        node = node.parent
    return node


def grow(x):
    while x < 100:
        x = x * 1.5
    return x


chain = Node(Node(Node(None)))
n = 0
for i in range(3000):
    if depth(chain) is None and depth(None) is None:
        n += 1
print(n)
print([grow(1) for i in range(3000)][-1])
print(grow(200), grow(0.5))
