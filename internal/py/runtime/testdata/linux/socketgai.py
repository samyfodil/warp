import socket

print(socket.AF_INET6, socket.AF_PACKET, socket.SOCK_NONBLOCK)
print(sorted(set(socket.getaddrinfo("127.0.0.1", 80))))
print(socket.getaddrinfo(None, "80"))
print(socket.getaddrinfo("localhost", 0, socket.AF_INET, socket.SOCK_STREAM, 0, socket.AI_CANONNAME))
print(socket.getaddrinfo("fe80::1%1", 0, socket.AF_INET6, socket.SOCK_STREAM))
for args in (("1.2.3.4", "notaservice", 0, 0, 0, socket.AI_NUMERICSERV), ("nonexistent.invalid", 80, 0, 0, 0, socket.AI_NUMERICHOST)):
    try:
        socket.getaddrinfo(*args)
    except socket.gaierror as e:
        print(e.errno, e)
s = socket.socket(socket.AF_INET, socket.SOCK_STREAM | socket.SOCK_NONBLOCK)
print(s.type, s.gettimeout(), s.getblocking())
s.close()
print(socket.getnameinfo(("::1", 22, 0, 0), socket.NI_NUMERICHOST))
print(socket.gethostbyaddr("127.0.0.1")[2])
print(socket.gethostbyname_ex("127.0.0.1"))


def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
