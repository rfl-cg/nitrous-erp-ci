//go:build !linux

package plataforma

func medirDisco(string) (total, usado int64, ok bool) { return 0, 0, false }
