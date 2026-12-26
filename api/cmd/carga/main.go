// Comando carga (D-09): semeia uma empresa de teste com volume realista e mede a API sob carga.
//
//	carga semear -api http://127.0.0.1:18481 -admin-url postgres://...@127.0.0.1:5433/nitrous_test_d09
//	carga medir  -api http://127.0.0.1:18481 [-c 10] [-n 60] [-saida relatorio.md]
//
// Só roda contra banco de teste (nome começando em nitrous_test_ ou nitrous_e2e_) em máquina local; recusa o banco `nitrous`
// e qualquer endereço que não seja local. Os dados são fictícios (@nitrous.test).
package main

import (
	"fmt"
	"os"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "uso: carga semear|medir [opções]")
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "semear":
		err = semear(os.Args[2:])
	case "medir":
		err = medir(os.Args[2:])
	default:
		err = fmt.Errorf("comando desconhecido: %s", os.Args[1])
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "carga:", err)
		os.Exit(1)
	}
}
