//go:build !unix

package record

import (
	"os"
	"os/exec"
)

func processAlive(pid int) bool {
	if pid <= 1 {
		return false
	}
	p, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	_ = p.Release()
	return true
}

func prepareDetachedChild(cmd *exec.Cmd) {}
