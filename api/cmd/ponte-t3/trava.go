//go:build unix

package main

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
)

// travar impede duas pontes na mesma pasta (duas entregas da mesma ordem). A trava some sozinha quando o processo acaba.
func travar(pasta string) (func(), error) {
	f, err := os.OpenFile(filepath.Join(pasta, "trava"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		return nil, errors.New("já há outra ponte usando esta pasta")
	}
	return func() { _ = f.Close() }, nil
}
