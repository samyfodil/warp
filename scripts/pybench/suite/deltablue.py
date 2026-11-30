# A one-way constraint solver in the style of DeltaBlue (pyperformance's deltablue workload):
# strengths, variables, unary and binary constraints, planning by walking downstream constraints,
# and the chain and projection tests. Class hierarchies, virtual calls, list traffic.
import sys
import time


class Strength:
    def __init__(self, value, name):
        self.value = value
        self.name = name

    def stronger(self, other):
        return self.value < other.value

    def weaker(self, other):
        return self.value > other.value


REQUIRED = Strength(0, "required")
STRONG = Strength(1, "strong")
NORMAL = Strength(2, "normal")
WEAK = Strength(3, "weak")
WEAKEST = Strength(4, "weakest")


class Variable:
    def __init__(self, name, value=0):
        self.name = name
        self.value = value
        self.constraints = []
        self.determined_by = None
        self.walk_strength = WEAKEST
        self.stay = True
        self.mark = 0

    def add(self, c):
        self.constraints.append(c)

    def remove(self, c):
        self.constraints.remove(c)
        if self.determined_by is c:
            self.determined_by = None


class Constraint:
    def __init__(self, strength):
        self.strength = strength

    def is_input(self):
        return False


class UnaryConstraint(Constraint):
    def __init__(self, v, strength, planner):
        super().__init__(strength)
        self.output = v
        self.satisfied = False
        v.add(self)
        planner.incremental_add(self)

    def inputs_known(self, mark):
        return True

    def choose(self, mark):
        self.satisfied = self.output.mark != mark and self.strength.stronger(self.output.walk_strength)

    def outputs(self):
        return (self.output,)

    def mark_inputs(self, mark):
        pass

    def recalculate(self):
        self.output.walk_strength = self.strength
        self.output.stay = not self.is_input()
        if self.output.stay:
            self.execute()

    def remove(self):
        self.output.remove(self)
        self.satisfied = False

    def unsatisfy(self):
        self.satisfied = False


class StayConstraint(UnaryConstraint):
    def execute(self):
        pass


class EditConstraint(UnaryConstraint):
    def is_input(self):
        return True

    def execute(self):
        pass


class BinaryConstraint(Constraint):
    def __init__(self, a, b, strength, planner):
        super().__init__(strength)
        self.a = a
        self.b = b
        self.forward = None
        a.add(self)
        b.add(self)
        planner.incremental_add(self)

    @property
    def satisfied(self):
        return self.forward is not None

    def choose(self, mark):
        a, b = self.a, self.b
        if a.mark == mark:
            self.forward = True if b.mark != mark and self.strength.stronger(b.walk_strength) else None
        elif b.mark == mark:
            self.forward = False if self.strength.stronger(a.walk_strength) else None
        elif a.walk_strength.weaker(b.walk_strength):
            self.forward = False if self.strength.stronger(a.walk_strength) else None
        else:
            self.forward = True if self.strength.stronger(b.walk_strength) else None

    def input(self):
        return self.a if self.forward else self.b

    def output(self):
        return self.b if self.forward else self.a

    def outputs(self):
        return (self.output(),)

    def inputs_known(self, mark):
        i = self.input()
        return i.mark == mark or i.stay or i.determined_by is None

    def mark_inputs(self, mark):
        self.input().mark = mark

    def recalculate(self):
        i, o = self.input(), self.output()
        w = i.walk_strength
        o.walk_strength = self.strength if self.strength.weaker(w) else w
        o.stay = i.stay
        if o.stay:
            self.execute()

    def remove(self):
        self.a.remove(self)
        self.b.remove(self)
        self.forward = None

    def unsatisfy(self):
        self.forward = None


class EqualityConstraint(BinaryConstraint):
    def execute(self):
        self.output().value = self.input().value


class ScaleConstraint(BinaryConstraint):
    def __init__(self, src, scale, offset, dest, strength, planner):
        self.scale = scale
        self.offset = offset
        super().__init__(src, dest, strength, planner)
        scale.add(self)
        offset.add(self)

    def execute(self):
        if self.forward:
            self.b.value = self.a.value * self.scale.value + self.offset.value
        else:
            self.a.value = (self.b.value - self.offset.value) // self.scale.value

    def recalculate(self):
        i, o = self.input(), self.output()
        w = i.walk_strength
        o.walk_strength = self.strength if self.strength.weaker(w) else w
        o.stay = i.stay and self.scale.stay and self.offset.stay
        if o.stay:
            self.execute()


class Planner:
    def __init__(self):
        self.mark = 0

    def new_mark(self):
        self.mark += 1
        return self.mark

    def incremental_add(self, c):
        mark = self.new_mark()
        c.choose(mark)
        if not c.satisfied:
            return
        for o in c.outputs():
            old = o.determined_by
            if old is not None and old is not c:
                old.unsatisfy()
            o.determined_by = c
            c.mark_inputs(mark)
            o.mark = mark
        self.propagate_from(c)

    def propagate_from(self, c):
        todo = [c]
        while todo:
            d = todo.pop()
            d.recalculate()
            for o in d.outputs():
                for e in o.constraints:
                    if e is not d and e.satisfied and o.determined_by is d:
                        todo.append(e)

    def make_plan(self, sources):
        mark = self.new_mark()
        plan = []
        todo = list(sources)
        while todo:
            c = todo.pop()
            for o in c.outputs():
                if o.mark != mark and c.inputs_known(mark):
                    plan.append(c)
                    o.mark = mark
                    for d in o.constraints:
                        if d is not c and d.satisfied and d.inputs_known(mark):
                            todo.append(d)
        return plan

    def extract_plan(self, constraints):
        return self.make_plan([c for c in constraints if c.is_input() and c.satisfied])


def execute(plan):
    for c in plan:
        c.execute()


def chain_test(n):
    planner = Planner()
    prev = first = last = None
    for i in range(n + 1):
        v = Variable("v%d" % i)
        if prev is not None:
            EqualityConstraint(prev, v, REQUIRED, planner)
        if i == 0:
            first = v
        if i == n:
            last = v
        prev = v
    edit = EditConstraint(first, STRONG, planner)
    plan = planner.make_plan([edit])
    total = 0
    for i in range(100):
        first.value = i
        execute(plan)
        total += last.value
    return total


def projection_test(n):
    planner = Planner()
    scale = Variable("scale", 10)
    offset = Variable("offset", 1000)
    dests = []
    for i in range(n):
        src = Variable("src%d" % i, i)
        dst = Variable("dst%d" % i, i)
        dests.append(dst)
        StayConstraint(src, NORMAL, planner)
        ScaleConstraint(src, scale, offset, dst, REQUIRED, planner)
    for i in range(n):
        dests[i].value = dests[i].value * scale.value + offset.value
    return sum(d.value for d in dests) + len(planner.make_plan([c for d in dests for c in d.constraints]))


def bench(n):
    a = b = 0
    for _ in range(n):
        a += chain_test(1000)
        b += projection_test(1000)
    return "%d/%d" % (a, b)


if __name__ == "__main__":
    n = int(sys.argv[1]) if len(sys.argv) > 1 else 20
    t = time.perf_counter()
    r = bench(n)
    print("deltablue", round(time.perf_counter() - t, 4), r)
