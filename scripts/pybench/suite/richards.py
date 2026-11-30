# Richards (the classic operating-system scheduler benchmark, as in pyperformance): task control
# blocks, packet queues, subclass method dispatch and attribute traffic on small objects.
import sys
import time

I_IDLE, I_WORK, I_HANDLERA, I_HANDLERB, I_DEVA, I_DEVB = 1, 2, 3, 4, 5, 6
K_DEV, K_WORK = 1000, 1001
BUFSIZE = 4


class Packet:
    def __init__(self, link, ident, kind):
        self.link = link
        self.ident = ident
        self.kind = kind
        self.datum = 0
        self.data = [0] * BUFSIZE

    def append_to(self, lst):
        self.link = None
        if lst is None:
            return self
        p = lst
        nxt = p.link
        while nxt is not None:
            p = nxt
            nxt = p.link
        p.link = self
        return lst


class Scheduler:
    def __init__(self):
        self.tasks = [None] * 10
        self.task_list = None
        self.current = None
        self.current_id = 0
        self.hold_count = 0
        self.qpkt_count = 0

    def add(self, task):
        task.link = self.task_list
        self.task_list = task
        self.tasks[task.ident] = task

    def find(self, ident):
        return self.tasks[ident]

    def run(self):
        t = self.task_list
        while t is not None:
            if t.held_or_suspended():
                t = t.link
            else:
                self.current = t
                self.current_id = t.ident
                t = t.step()

    def release(self, ident):
        t = self.find(ident)
        t.held = False
        if t.priority > self.current.priority:
            return t
        return self.current

    def hold_self(self):
        self.hold_count += 1
        self.current.held = True
        return self.current.link

    def wait(self):
        self.current.waiting = True
        return self.current

    def qpkt(self, pkt):
        t = self.find(pkt.ident)
        self.qpkt_count += 1
        pkt.link = None
        pkt.ident = self.current_id
        return t.add_packet(pkt, self.current)


class Task:
    def __init__(self, sched, ident, priority, queue):
        self.sched = sched
        self.ident = ident
        self.priority = priority
        self.input = queue
        self.link = None
        self.pending = queue is not None
        self.waiting = False
        self.held = False
        sched.add(self)

    def held_or_suspended(self):
        return self.held or (not self.pending and self.waiting)

    def waiting_with_packet(self):
        return self.pending and self.waiting and not self.held

    def add_packet(self, pkt, old):
        if self.input is None:
            self.input = pkt
            self.pending = True
            if self.priority > old.priority:
                return self
        else:
            pkt.append_to(self.input)
        return old

    def step(self):
        if self.waiting_with_packet():
            pkt = self.input
            self.input = pkt.link
            self.pending = self.input is not None
            self.waiting = False
        else:
            pkt = None
        return self.fn(pkt)


class IdleTask(Task):
    def __init__(self, sched, ident, priority, queue, count):
        Task.__init__(self, sched, ident, priority, queue)
        self.v1 = 1
        self.count = count

    def fn(self, pkt):
        s = self.sched
        self.count -= 1
        if self.count == 0:
            return s.hold_self()
        if self.v1 & 1 == 0:
            self.v1 = self.v1 >> 1
            return s.release(I_DEVA)
        self.v1 = (self.v1 >> 1) ^ 0xD008
        return s.release(I_DEVB)


class WorkTask(Task):
    def __init__(self, sched, ident, priority, queue):
        super().__init__(sched, ident, priority, queue)
        self.dest = I_HANDLERA
        self.count = 0

    def fn(self, pkt):
        s = self.sched
        if pkt is None:
            return s.wait()
        self.dest = I_HANDLERB if self.dest == I_HANDLERA else I_HANDLERA
        pkt.ident = self.dest
        pkt.datum = 0
        for i in range(BUFSIZE):
            self.count += 1
            if self.count > 26:
                self.count = 1
            pkt.data[i] = ord("A") + self.count - 1
        return s.qpkt(pkt)


class HandlerTask(Task):
    def __init__(self, sched, ident, priority, queue):
        super().__init__(sched, ident, priority, queue)
        self.work_in = None
        self.device_in = None

    def fn(self, pkt):
        s = self.sched
        if pkt is not None:
            if pkt.kind == K_WORK:
                self.work_in = pkt.append_to(self.work_in)
            else:
                self.device_in = pkt.append_to(self.device_in)
        work = self.work_in
        if work is not None:
            count = work.datum
            if count < BUFSIZE:
                dev = self.device_in
                if dev is not None:
                    self.device_in = dev.link
                    dev.datum = work.data[count]
                    work.datum = count + 1
                    return s.qpkt(dev)
            else:
                self.work_in = work.link
                return s.qpkt(work)
        return s.wait()


class DeviceTask(Task):
    def __init__(self, sched, ident, priority, queue):
        super().__init__(sched, ident, priority, queue)
        self.pending_pkt = None

    def fn(self, pkt):
        s = self.sched
        if pkt is None:
            pkt = self.pending_pkt
            if pkt is None:
                return s.wait()
            self.pending_pkt = None
            return s.qpkt(pkt)
        self.pending_pkt = pkt
        return s.hold_self()


def richards(count):
    s = Scheduler()
    IdleTask(s, I_IDLE, 0, None, count)
    wq = Packet(None, 0, K_WORK)
    wq = Packet(wq, 0, K_WORK)
    WorkTask(s, I_WORK, 1000, wq)
    wq = Packet(None, I_DEVA, K_DEV)
    wq = Packet(wq, I_DEVA, K_DEV)
    wq = Packet(wq, I_DEVA, K_DEV)
    HandlerTask(s, I_HANDLERA, 2000, wq)
    wq = Packet(None, I_DEVB, K_DEV)
    wq = Packet(wq, I_DEVB, K_DEV)
    wq = Packet(wq, I_DEVB, K_DEV)
    HandlerTask(s, I_HANDLERB, 3000, wq)
    DeviceTask(s, I_DEVA, 4000, None)
    DeviceTask(s, I_DEVB, 5000, None)
    s.tasks[I_IDLE].held = False
    s.tasks[I_IDLE].pending = True
    s.run()
    return s.qpkt_count, s.hold_count


def bench(n):
    total = (0, 0)
    for _ in range(n):
        q, h = richards(10000)
        total = (total[0] + q, total[1] + h)
    return "%d/%d" % total


if __name__ == "__main__":
    n = int(sys.argv[1]) if len(sys.argv) > 1 else 5
    t = time.perf_counter()
    r = bench(n)
    print("richards", round(time.perf_counter() - t, 4), r)
