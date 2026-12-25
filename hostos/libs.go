package hostos

// LibraryLister is a host that lists the shared objects its process has loaded, by the names the
// system's loader knows them by, in its order (dl_iterate_phdr, the dyld images, a process's modules).
type LibraryLister interface {
	LoadedLibraries() ([]string, error)
}
