# x in c, for a container with no __contains__, is PySequence_Contains: a list is searched by
# index, its length read again at each step; anything else is iterated and the search stops at the
# first match, leaving the rest of an iterator unread. Each item is held while it is compared.
import itertools

log = []


def counting(n):
    for i in range(n):
        log.append('next %d' % i)
        yield i


it = iter([1, 2, 3])
print(2 in it, list(it))
g = counting(5)
print(1 in g, log, list(g))
print(7 in itertools.count(), 5 in itertools.islice(itertools.count(), 3))


class Indexed:
    def __getitem__(self, i):
        log.append('item %d' % i)
        if i == 4:
            raise IndexError
        return i * 10


log.clear()
print(20 in Indexed(), log)
log.clear()
print(25 in Indexed(), log)


class Victim:
    def __init__(self, name):
        self.name = name

    def __eq__(self, other):
        log.append('eq %s' % self.name)
        victims.clear()
        return NotImplemented

    def __del__(self):
        log.append('del %s' % self.name)


class Probe:
    def __eq__(self, other):
        log.append('probe eq %s' % other.name)
        return False


# The first item's __eq__ empties the list: the search stops, the item lives through its compare.
log.clear()
victims = [Victim('a'), Victim('b')]
print(Probe() in victims, log)
log.clear()
victims = [Victim('c'), Victim('d')]
print(Probe() in iter(victims), log)
print(3 in (1, 2, 3), 4 in (1, 2, 3))
for c in (5, None):
    try:
        1 in c
    except TypeError as e:
        print(e)
