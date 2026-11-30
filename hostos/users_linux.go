package hostos

import (
	"bufio"
	"bytes"
	"os"
	"strconv"
	"strings"
)

// The user and group databases on Linux are glibc's "files" source: /etc/passwd and /etc/group, read
// as nss_files reads them, the first match winning. warp links no C library, so the other NSS sources
// (systemd-userdb, sssd, LDAP) are out of its reach.

func dbLines(path string, fields int, each func([]string) bool) error {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 64*1024), 1<<20)
	for sc.Scan() {
		line := strings.TrimLeft(sc.Text(), " \t")
		if line == "" || line[0] == '#' {
			continue
		}
		f := strings.SplitN(line, ":", fields)
		if len(f) != fields {
			continue
		}
		if !each(f) {
			break
		}
	}
	return sc.Err()
}

func parseID(s string) (uint32, bool) {
	n, err := strconv.ParseUint(s, 10, 32)
	return uint32(n), err == nil
}

func passwdOf(f []string) (Passwd, bool) {
	uid, ok1 := parseID(f[2])
	gid, ok2 := parseID(f[3])
	return Passwd{Name: f[0], Passwd: f[1], UID: uid, GID: gid, Gecos: f[4], Dir: f[5], Shell: f[6]}, ok1 && ok2
}

func groupOf(f []string) (Group, bool) {
	gid, ok := parseID(f[2])
	var mem []string
	for _, m := range strings.Split(f[3], ",") {
		if m != "" {
			mem = append(mem, m)
		}
	}
	return Group{Name: f[0], Passwd: f[1], GID: gid, Members: mem}, ok
}

func findPasswd(match func(Passwd) bool) (*Passwd, error) {
	var found *Passwd
	err := dbLines("/etc/passwd", 7, func(f []string) bool {
		if p, ok := passwdOf(f); ok && match(p) {
			found = &p
			return false
		}
		return true
	})
	return found, err
}

func findGroup(match func(Group) bool) (*Group, error) {
	var found *Group
	err := dbLines("/etc/group", 4, func(f []string) bool {
		if g, ok := groupOf(f); ok && match(g) {
			found = &g
			return false
		}
		return true
	})
	return found, err
}

func (realProc) Getpwnam(name string) (*Passwd, error) {
	return findPasswd(func(p Passwd) bool { return p.Name == name })
}

func (realProc) Getpwuid(uid uint32) (*Passwd, error) {
	return findPasswd(func(p Passwd) bool { return p.UID == uid })
}

func (realProc) Getpwall() ([]Passwd, error) {
	var out []Passwd
	err := dbLines("/etc/passwd", 7, func(f []string) bool {
		if p, ok := passwdOf(f); ok {
			out = append(out, p)
		}
		return true
	})
	return out, err
}

func (realProc) Getgrnam(name string) (*Group, error) {
	return findGroup(func(g Group) bool { return g.Name == name })
}

func (realProc) Getgrgid(gid uint32) (*Group, error) {
	return findGroup(func(g Group) bool { return g.GID == gid })
}

func (realProc) Getgrall() ([]Group, error) {
	var out []Group
	err := dbLines("/etc/group", 4, func(f []string) bool {
		if g, ok := groupOf(f); ok {
			out = append(out, g)
		}
		return true
	})
	return out, err
}
