package hostos

import (
	"debug/elf"
	"unsafe"

	"golang.org/x/sys/unix"
)

// The aux vector's entries for the executable's program headers and the vDSO (<elf.h>).
const (
	atPhdr        = 3
	atPhnum       = 5
	atSysinfoEhdr = 33
)

const ptr64 = unsafe.Sizeof(uintptr(0)) == 8

// LoadedLibraries is what dl_iterate_phdr lists by name: the link maps of the dynamic loader that
// started the process (r_debug's, which the executable's DT_DEBUG entry points to), the executable's
// own unnamed one left out and the vDSO's named by its soname. An executable no loader started, as a
// Go program that links no C library is, has the vDSO the kernel mapped, by its soname.
func (realProc) LoadedLibraries() ([]string, error) {
	auxv, err := unix.Auxv()
	if err != nil {
		return nil, err
	}
	var phdr, phnum, vdso uintptr
	for _, kv := range auxv {
		switch kv[0] {
		case atPhdr:
			phdr = kv[1]
		case atPhnum:
			phnum = kv[1]
		case atSysinfoEhdr:
			vdso = kv[1]
		}
	}
	if names, ok := linkMapNames(phdr, phnum); ok {
		return names, nil
	}
	names := []string{}
	if name := vdsoSoname(vdso); name != "" {
		names = append(names, name)
	}
	return names, nil
}

// mem is the memory at address a.
func mem(a uintptr) unsafe.Pointer { return unsafe.Add(unsafe.Pointer(nil), a) }

func word(a uintptr) uintptr { return *(*uintptr)(mem(a)) }

// cString is the NUL-terminated string at a.
func cString(a uintptr) string {
	n := 0
	for *(*byte)(mem(a + uintptr(n))) != 0 {
		n++
	}
	return string(unsafe.Slice((*byte)(mem(a)), n))
}

// program is a program header's type and virtual address, of an image's headers at phdr.
func program(phdr, i uintptr) (elf.ProgType, uintptr) {
	if ptr64 {
		p := (*elf.Prog64)(mem(phdr + i*unsafe.Sizeof(elf.Prog64{})))
		return elf.ProgType(p.Type), uintptr(p.Vaddr)
	}
	p := (*elf.Prog32)(mem(phdr + i*unsafe.Sizeof(elf.Prog32{})))
	return elf.ProgType(p.Type), uintptr(p.Vaddr)
}

// dynamic is the value of the first entry of tag in the dynamic section at dyn, ok false for none.
func dynamic(dyn uintptr, tag elf.DynTag) (uintptr, bool) {
	size := 2 * unsafe.Sizeof(uintptr(0))
	for e := dyn; ; e += size {
		t := elf.DynTag(int64(word(e)))
		if !ptr64 {
			t = elf.DynTag(int32(word(e)))
		}
		switch t {
		case elf.DT_NULL:
			return 0, false
		case tag:
			return word(e + size/2), true
		}
	}
}

// linkMapNames are the names of the loader's link maps, from the executable's program headers at
// phdr; ok is false for an executable with no dynamic section, or one whose DT_DEBUG no loader set.
func linkMapNames(phdr, phnum uintptr) ([]string, bool) {
	if phdr == 0 {
		return nil, false
	}
	var bias, dyn uintptr
	var hasPhdr, hasDyn bool
	for i := range phnum {
		switch typ, vaddr := program(phdr, i); typ {
		case elf.PT_PHDR:
			bias, hasPhdr = phdr-vaddr, true
		case elf.PT_DYNAMIC:
			dyn, hasDyn = vaddr, true
		}
	}
	if !hasPhdr || !hasDyn {
		return nil, false
	}
	rdebug, ok := dynamic(bias+dyn, elf.DT_DEBUG)
	if !ok || rdebug == 0 {
		return nil, false
	}
	// struct r_debug { int r_version; struct link_map *r_map; ... }; struct link_map { ElfW(Addr)
	// l_addr; char *l_name; ElfW(Dyn) *l_ld; struct link_map *l_next, *l_prev; }.
	w := unsafe.Sizeof(uintptr(0))
	names := []string{}
	for lm := word(rdebug + w); lm != 0; lm = word(lm + 3*w) {
		if name := word(lm + w); name != 0 {
			if s := cString(name); s != "" {
				names = append(names, s)
			}
		}
	}
	return names, true
}

// vdsoSoname is the soname of the vDSO image at base, "" for none.
func vdsoSoname(base uintptr) string {
	if base == 0 || *(*[4]byte)(mem(base)) != [4]byte{0x7f, 'E', 'L', 'F'} {
		return ""
	}
	var phdr, phnum uintptr
	if ptr64 {
		h := (*elf.Header64)(mem(base))
		phdr, phnum = base+uintptr(h.Phoff), uintptr(h.Phnum)
	} else {
		h := (*elf.Header32)(mem(base))
		phdr, phnum = base+uintptr(h.Phoff), uintptr(h.Phnum)
	}
	var bias, dyn uintptr
	var loaded, hasDyn bool
	for i := range phnum {
		switch typ, vaddr := program(phdr, i); typ {
		case elf.PT_LOAD:
			if !loaded {
				bias, loaded = base-vaddr, true
			}
		case elf.PT_DYNAMIC:
			dyn, hasDyn = vaddr, true
		}
	}
	if !loaded || !hasDyn {
		return ""
	}
	strtab, ok := dynamic(bias+dyn, elf.DT_STRTAB)
	if !ok {
		return ""
	}
	soname, ok := dynamic(bias+dyn, elf.DT_SONAME)
	if !ok {
		return ""
	}
	return cString(bias + strtab + soname)
}
