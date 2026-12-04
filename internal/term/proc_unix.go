//go:build !windows

package term

import (
	"os"
	"os/exec"
	"strconv"
	"strings"
)

// claudeTTY walks up from this hook to the first ancestor with a terminal
// and returns its pid and device. Hooks run without a terminal, but the
// claude process that started them has one.
func claudeTTY() (int, string) {
	pid := os.Getppid()
	for i := 0; i < 6 && pid > 1; i++ {
		out, err := exec.Command("ps", "-o", "ppid=,tty=,comm=", "-p", strconv.Itoa(pid)).Output()
		if err != nil {
			return 0, ""
		}
		f := strings.Fields(string(out))
		if len(f) < 2 {
			return 0, ""
		}
		tty := f[1]
		if tty != "?" && tty != "??" && tty != "-" {
			if !strings.HasPrefix(tty, "/dev/") {
				tty = "/dev/" + tty
			}
			return pid, tty
		}
		ppid, err := strconv.Atoi(f[0])
		if err != nil {
			return 0, ""
		}
		pid = ppid
	}
	return 0, ""
}
