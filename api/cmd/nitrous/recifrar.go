package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"nitrous/api/internal/platform/config"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/segredo"
)

// recifrar passa os segredos cifrados (certificados, senhas, CSC, tokens) para a chave atual do cofre (SEG-16):
//
//	nitrous recifrar --simular   confere que cada segredo abre e conta quantos seriam regravados; não grava nada
//	nitrous recifrar             regrava os que ainda estão em chave anterior
//
// Idempotente e retomável: só toca o que está em chave anterior, uma linha por vez. Usa NITROUS_DATABASE_ADMIN_URL (precisa enxergar
// todas as empresas) e as chaves do ambiente. Nunca mostra chave nem texto aberto. O roteiro está em docs/PRODUCAO.md.
func recifrar(ctx context.Context, cfg config.Config, args []string) error {
	return recifrarEm(ctx, os.Stdout, cfg, args, nil)
}

// recifrarEm é o recifrar com o pool injetável (testes); pool nil abre o administrativo da configuração.
func recifrarEm(ctx context.Context, w io.Writer, cfg config.Config, args []string, pool *pgxpool.Pool) error {
	if len(args) > 0 && args[0] == "recifrar" { // «nitrous segredo recifrar»
		args = args[1:]
	}
	flags := flag.NewFlagSet("recifrar", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	simular := flags.Bool("simular", false, "só confere e conta; não grava")
	if err := flags.Parse(args); err != nil || flags.NArg() != 0 {
		return errors.New("uso: nitrous recifrar [--simular]")
	}
	cofre, err := segredo.DaConfiguracaoAnel(cfg.ChavesCofre(), cfg.Env == "prod", cfg.JWTSecret)
	if err != nil {
		return err
	}
	if pool == nil {
		if err := db.Aguardar(ctx, cfg.DatabaseAdminURL, 30*time.Second); err != nil {
			return err
		}
		pool, err = pgxpool.New(ctx, cfg.DatabaseAdminURL)
		if err != nil {
			return fmt.Errorf("conectar (admin): %w", err)
		}
		defer pool.Close()
	}
	rel, err := segredo.Recifrar(ctx, pool, cofre, *simular)
	imprimirRelatorio(w, rel)
	if err != nil {
		return err
	}
	if n := rel.TotalFalhas(); n > 0 {
		return fmt.Errorf("%d segredo(s) não puderam ser recifrados (veja acima); nada foi apagado, e rodar de novo continua de onde parou", n)
	}
	return nil
}

func imprimirRelatorio(w io.Writer, r segredo.Relatorio) {
	modo := "RECIFRAR"
	if r.Simulado {
		modo = "SIMULAÇÃO (nada foi gravado)"
	}
	fmt.Fprintf(w, "%s · chave atual: id %d\n", modo, r.Antes.ChaveAtual)
	fmt.Fprintf(w, "Antes: %d segredo(s); %d na chave atual; %d em chave anterior %v\n", r.Antes.Total, r.Antes.NaAtual, r.Antes.EmAnterior, r.Antes.PorChave)
	for _, col := range r.Colunas {
		if col.Pendentes == 0 && len(col.Falhas) == 0 {
			continue
		}
		verbo := "recifrado(s)"
		if r.Simulado {
			verbo = "seriam recifrado(s)"
		}
		fmt.Fprintf(w, "  %-48s pendentes %d, %d %s, %d falha(s)\n", col.Entrada, col.Pendentes, col.Recifrado, verbo, len(col.Falhas))
		for _, f := range col.Falhas {
			fmt.Fprintf(w, "      linha %s\n", f)
		}
	}
	if r.Depois != nil {
		fmt.Fprintf(w, "Depois: %d segredo(s); %d na chave atual; %d em chave anterior %v\n", r.Depois.Total, r.Depois.NaAtual, r.Depois.EmAnterior, r.Depois.PorChave)
		if r.Depois.EmAnterior == 0 {
			fmt.Fprintln(w, "Tudo na chave atual: já dá para tirar a chave antiga de NITROUS_FISCAL_KEYS_ANTERIORES (siga o roteiro de docs/PRODUCAO.md).")
		}
	}
}
