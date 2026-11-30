import asyncio, sys, socket

async def echo(reader, writer):
    data = await reader.readline()
    writer.write(data.upper())
    await writer.drain()
    writer.close()
    await writer.wait_closed()

async def main():
    server = await asyncio.start_server(echo, "127.0.0.1", 0)
    port = server.sockets[0].getsockname()[1]
    r, w = await asyncio.open_connection("127.0.0.1", port)
    w.write(b"hello\n")
    await w.drain()
    print(await r.readline())
    w.close()
    await w.wait_closed()
    server.close()
    await server.wait_closed()

    async def tick(n, d):
        await asyncio.sleep(d)
        return n
    print(await asyncio.gather(tick(1, 0.05), tick(2, 0.01), tick(3, 0.02)))
    try:
        await asyncio.wait_for(asyncio.sleep(1), 0.05)
    except TimeoutError:
        print("timeout")
    proc = await asyncio.create_subprocess_exec("echo", "sub", stdout=asyncio.subprocess.PIPE)
    out, _ = await proc.communicate()
    print(out, proc.returncode)
    loop = asyncio.get_running_loop()
    print(await loop.run_in_executor(None, sum, [1, 2, 3]))
    q = asyncio.Queue()
    async def prod():
        for i in range(3):
            await q.put(i)
        await q.put(None)
    async def cons():
        got = []
        while (x := await q.get()) is not None:
            got.append(x)
        return got
    print((await asyncio.gather(prod(), cons()))[1])
    async with asyncio.TaskGroup() as tg:
        t1 = tg.create_task(tick("a", 0.01))
        t2 = tg.create_task(tick("b", 0.02))
    print(t1.result(), t2.result())
    a, b = socket.socketpair()
    a.setblocking(False); b.setblocking(False)
    await loop.sock_sendall(a, b"raw")
    print(await loop.sock_recv(b, 10))
    a.close(); b.close()

asyncio.run(main())


def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
