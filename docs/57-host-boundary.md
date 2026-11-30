# 57. The host boundary

Both engines and the Node.js layer reach the operating system through one interface,
`hostos.Host`, which the embedder supplies. Untrusted code then touches exactly what that host
allows: a program's file system, environment, processes, network, terminal, clocks and kernel
objects are the host's to grant, refuse or emulate. This note fixes the contract; docs/56 §7.49
introduced `hostos` for the Python `os` module.

## The rule

Library code (everything but `cmd/`, generators and tests) makes no system call and touches no OS
resource except through `hostos`. The engine's own memory is not a host resource: the arena's
reservation (`mem`) and the executable code mappings (`internal/codegen/*/exec_*.go`) map memory no
program can name, and stay where they are. The standard streams are the embedder's, as the engine's
debugging output is. `hostos` itself is the only package that imports `os`, `syscall`,
`golang.org/x/sys/unix` or `golang.org/x/sys/windows` for calls; others may import them for
constants and pure helpers (an errno's name, `unix.CmsgSpace`). `TestHostBoundary` enforces this by
scanning the library's Go sources for calls into those packages, `net`, `os/exec` and `os/signal`,
against a short allowlist of pure functions.

What crosses the boundary:

| Resource | Where it lives |
| --- | --- |
| Files, directories, links, file metadata | `Host.FS` (`Fs`, `File`) and its capabilities (`Lstater`, `Symlinker`, `AtFS`, ...) |
| Environment | `Host.Env` |
| Process identity, cwd, umask, uname, limits, credentials | `Host.Proc` and its capabilities (`Limiter`, `Credentials`, ...) |
| Other processes: signals, spawning, waiting | `Killer`, `Spawner` on `Host.Proc` |
| Sockets, name resolution, interfaces | `Host.Net` |
| Kernel objects: pipes, eventfd, memfd, pidfd, epoll/kqueue | capabilities on `Host.Proc` (below) |
| Operations on a descriptor the host handed out: positional and vectored I/O, poll, locks, fcntl, sendfile, splice, copy_file_range, fallocate, fadvise, mmap | capabilities on `Host.Proc` (below) |
| Clocks other than the engine's own wall and monotonic time, resource usage | capabilities on `Host.Proc` |
| Time zone, system information (load, memory, CPUs, uptime), terminal modes | capabilities on `Host.Proc` |

## Shape

`Host{FS, Env, Proc, Net}` stays the required core. Everything else is an optional capability: an
interface the value in the owning field may implement, found by type assertion. A host that lacks a
capability refuses the operation the way a system without the call does: `ENOSYS`, or `EPERM` where
that is the system's answer to a refusal (`Killer`). The engine never substitutes another route for
a missing capability: a program sees the refusal.

Descriptors are the host's. `Fs.OpenFile` gives a `File`; `Net.Socket` and the kernel-object
capabilities give descriptors the host numbers. A capability that operates on a descriptor takes
that number, so a host that emulates files or sockets answers for its own descriptors, and `Real`
passes them to the kernel. The engine keeps its own descriptor table (Python's `fds`, Node's fd
table) mapping the program's numbers to the host's.

New capabilities for the Python bypasses (docs/56 §7.49 lists the existing ones):

- `Piper`: `Pipe(flags) ([2]File, error)`: os.pipe, pipe2, subprocess's pipes.
- `KernelObjects`: `Eventfd`, `MemfdCreate`, `PidfdOpen` (Linux): each gives a `File`.
- `Poller`: `Poll(fds []PollFd, timeout) (int, error)`: select, poll, the waits of blocking I/O.
- `EventQueue`: epoll (`EpollCreate`, `EpollCtl`, `EpollWait`) and kqueue (`Kqueue`, `Kevent`).
- `FdIO`: `Pread`, `Pwrite`, `Preadv`, `Pwritev` (with flags where the system has them).
- `FdControl`: `FcntlInt`, `SetNonblock`, `Dup`, `Fstat` (the system's stat of a descriptor).
- `FdLocker`: `Lock` (fcntl F_SETLK/F_SETLKW/F_GETLK, as lockf uses them).
- `FdTransfer`: `Sendfile`, `Splice`, `CopyFileRange`, `Fallocate`, `Fadvise`.
- `Clocks`: `ClockGettime(id)`, `Getrusage(who)`.

A socket's reads and writes go through `Net` (`Recvfrom`, `Sendto`) or `FdIO`; the runtime's file
view of a socket uses those, not the kernel.

The Node.js layer adds what its modules need as it moves over (system information, terminal modes,
priority, directory streams), each as a capability with `Real` behind it.

## How each side gets its host

- Python: `runtime.Options.Host` (exists).
- JavaScript: an `engine` option sets the host the VM uses for the time zone and, through the
  module host, for everything the Node layer does.
- Node.js: its options take the `*hostos.Host`; every module (`fs`, `os`, `process`,
  `child_process`, `require`, the event loop's waits) uses it.

## Default

A host must be passed. A runtime given none (`engine.WithHost`, `vm.WithHost`, the Python
`Options.Host` left nil) runs on `hostos.None()`: `NoHost` for the file system, environment and
process, and no sockets. Every call fails with ENOSYS, the environment is empty, the process ids are
-1 (CPython's `(uid_t)-1`), uname is empty, and the local time zone is UTC. `cmd/warp` passes
`hostos.Real()`, the process's own rights; an embedder passes `Real`, a wrapper over it, or its own.

Python's `site` takes `os.path.abspath(sys.executable)`, which needs a working directory: on `None`
a program runs with `-S` (`Config.Flags.NoSite`), as CPython would fail at start-up without one.

## Stages

1. `hostos` gains the capabilities above; the Python runtime's bypasses go through them.
2. The JavaScript core's time zone lookup goes through the host.
3. The Node.js layer moves module by module (`fs`, `os`, `process`, `child_process`, `require`,
   `internal`, the event loop).
4. `TestHostBoundary` runs over every library package.
