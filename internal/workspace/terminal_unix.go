//go:build !windows

package workspace

import (
	"io"
	"os"
	"os/exec"

	"github.com/creack/pty"
)

func TerminalAvailable() bool { return true }

func startTerminal(dir string) (io.ReadWriteCloser, error) {
	c := exec.Command("/bin/sh", "-i")
	c.Dir = dir
	c.Env = []string{"HOME=" + os.Getenv("HOME"), "PATH=" + os.Getenv("PATH"), "TERM=dumb", "PS1=$ ", "LANG=en_US.UTF-8"}
	f, err := pty.Start(c)
	if err != nil {
		return nil, err
	}
	go func() { c.Wait(); f.Close() }()
	return f, nil
}
