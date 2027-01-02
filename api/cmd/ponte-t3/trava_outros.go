//go:build !unix

package main

import "errors"

// travar: a prova da ponte só roda no computador com Linux.
func travar(string) (func(), error) {
	return nil, errors.New("a ponte ainda não funciona neste sistema")
}
