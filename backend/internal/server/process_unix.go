//go:build darwin || dragonfly || freebsd || linux || netbsd || openbsd || solaris

package server

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

var loginFlagShells = map[string]bool{
	"bash": true,
	"zsh":  true,
	"sh":   true,
	"dash": true,
	"ksh":  true,
	"mksh": true,
	"ash":  true,
	"fish": true,
}

func shellArgs(shellPath string) []string {
	base := strings.ToLower(filepath.Base(shellPath))
	if loginFlagShells[base] {
		return []string{"-l"}
	}
	return nil
}

func defaultShellCommand() *exec.Cmd {
	if shell := os.Getenv("SHELL"); shell != "" {
		if resolved, err := exec.LookPath(shell); err == nil {
			return exec.Command(resolved, shellArgs(resolved)...)
		}
	}
	for _, shell := range []string{"bash", "zsh", "sh"} {
		if resolved, err := exec.LookPath(shell); err == nil {
			return exec.Command(resolved, shellArgs(resolved)...)
		}
	}
	return exec.Command("sh")
}

func terminationSignals() []os.Signal { return []os.Signal{os.Interrupt, syscall.SIGTERM} }
