//go:build unix

package hostos

import (
	"bufio"
	"os"
	"os/user"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

// getPasswd is uv_os_get_passwd: the passwd entry of the effective user. The entry is read from
// /etc/passwd; where the user is not in it (a directory-service account on macOS), the name and
// home directory come from os/user and the shell from $SHELL.
func (realProc) UserInfo() (UserInfo, error) {
	uid := os.Geteuid()
	if f, err := os.Open("/etc/passwd"); err == nil {
		defer f.Close()
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			fields := strings.Split(sc.Text(), ":")
			if len(fields) < 7 || strings.HasPrefix(fields[0], "#") {
				continue
			}
			if u, err := strconv.Atoi(fields[2]); err != nil || u != uid {
				continue
			}
			gid, _ := strconv.ParseInt(fields[3], 10, 64)
			shell := fields[6]
			return UserInfo{UID: int64(uid), GID: gid, Username: fields[0], Homedir: fields[5], Shell: &shell}, nil
		}
	}
	u, err := user.LookupId(strconv.Itoa(uid))
	if err != nil {
		return UserInfo{}, unix.ENOENT
	}
	gid, _ := strconv.ParseInt(u.Gid, 10, 64)
	pw := UserInfo{UID: int64(uid), GID: gid, Username: u.Username, Homedir: u.HomeDir}
	if sh, ok := os.LookupEnv("SHELL"); ok {
		pw.Shell = &sh
	}
	return pw, nil
}

func (realProc) SetProcessPriority(pid, prio int) error {
	return unix.Setpriority(unix.PRIO_PROCESS, pid, prio)
}
