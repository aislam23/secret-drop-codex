package main

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
)

func createPrivate(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
}
func dialog(r request) ([]string, string) {
	exe, err := os.Executable()
	if err != nil {
		return nil, "error"
	}
	l := display(r)
	ctx, cancel := context.WithTimeout(context.Background(), r.inputTimeout())
	defer cancel()
	args := []string{l.title, l.body, l.save, l.skip, l.cancel}
	if len(r.fields()) > 1 {
		args = append(args, r.fields()...)
	}
	cmd := exec.CommandContext(ctx, filepath.Join(filepath.Dir(exe), "secret-window"), args...)
	// Only the private pipe from the native window carries the values.
	raw, err := cmd.Output()
	defer clear(raw)
	if err != nil || len(raw) == 0 {
		return nil, "error"
	}
	switch raw[0] {
	case '1':
		var values []string
		if json.Unmarshal(raw[1:], &values) == nil {
			return values, "save"
		}
	case '2':
		return nil, "skip"
	case '3':
		return nil, "cancel"
	}
	return nil, "error"
}
