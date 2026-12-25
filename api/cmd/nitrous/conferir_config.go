package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"nitrous/api/internal/platform/config"
)

// conferirConfig é o pré-voo do deploy: roda o Validate da API sobre um arquivo de variáveis, sem subir nada,
// sem banco e sem tocar no ambiente do processo. Imprime só nomes de variável e motivos fixos, NUNCA um valor.
// Devolve erro (saída 1) se algo falhar.
func conferirConfig(args []string, saida io.Writer) error {
	flags := flag.NewFlagSet("conferir-config", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	arquivo := flags.String("arquivo", "", "arquivo de variáveis (ex.: deploy/.env.production)")
	ambiente := flags.String("ambiente", "prod", "ambiente a validar (prod; «production» também vale)")
	modelo := flags.String("modelo", "deploy/.env.production.example", "modelo que diz quais variáveis são obrigatórias; vazio desliga")
	if err := flags.Parse(args); err != nil || flags.NArg() != 0 || *arquivo == "" {
		return errors.New("uso: nitrous conferir-config --arquivo <env> [--ambiente prod] [--modelo <exemplo>]")
	}
	amb := strings.ToLower(strings.TrimSpace(*ambiente))
	if amb == "production" {
		amb = "prod"
	}
	vars, err := config.LerArquivoEnv(*arquivo)
	if err != nil {
		return errors.New("não foi possível ler o arquivo de variáveis")
	}
	var obrigatorias []string
	if *modelo != "" {
		if obrigatorias, err = config.ObrigatoriasDoModelo(*modelo); err != nil {
			return errors.New("não foi possível ler o modelo de variáveis (use --modelo ou --modelo=)")
		}
	}
	r := config.Conferir(vars, amb, obrigatorias)
	for _, p := range r.Problemas {
		fmt.Fprintln(saida, "FALHOU  "+p)
	}
	for _, k := range r.Ausentes {
		fmt.Fprintln(saida, "AUSENTE "+k)
	}
	if !r.OK() {
		fmt.Fprintf(saida, "conferência: %d problema(s), %d variável(is) obrigatória(s) ausente(s)\n", len(r.Problemas), len(r.Ausentes))
		return errors.New("configuração não confere")
	}
	fmt.Fprintln(saida, "conferência: ok")
	return nil
}
