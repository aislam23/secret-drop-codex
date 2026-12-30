package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

func createPrivate(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
}
func dialog(r request) (string, string) {
	exe, err := os.Executable()
	if err != nil {
		return "", "error"
	}
	l := display(r)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, filepath.Join(filepath.Dir(exe), "secret-window"), l.title, l.body, l.save, l.skip, l.cancel)
	// Only a private pipe between the two executables carries the result.
	raw, err := cmd.Output()
	if err != nil || len(raw) == 0 {
		return "", "error"
	}
	defer clear(raw)
	switch raw[0] {
	case '1':
		return string(raw[1:]), "save"
	case '2':
		return "", "skip"
	case '3':
		return "", "cancel"
	}
	return "", "error"
}
