// Comando resumos (D-10): reconstrói e verifica os resumos do painel (vendas por dia, financeiro por vencimento) e o saldo
// materializado das contas bancárias. Usa a URL de administrador do banco (NITROUS_DATABASE_ADMIN_URL), porque as funções SQL são
// do dono do banco.
//
//	go run ./cmd/resumos reconstruir -empresa <uuid|todas>   # recalcula do zero (use depois do deploy e após restaurar backup)
//	go run ./cmd/resumos verificar   -empresa <uuid|todas>   # compara resumo e soma direta; sai com código 1 se houver diferença
//	go run ./cmd/resumos ativar      -empresa <uuid|todas>   # reconstrói, confere e SÓ ENTÃO liga a leitura pelos resumos (painel e saldo das contas)
//	go run ./cmd/resumos desativar   -empresa <uuid|todas>   # volta a ler as tabelas de origem (os gatilhos continuam mantendo os resumos)
//
// A leitura pelos resumos começa DESLIGADA em toda empresa (tabela resumo_estado). `ativar` reconstrói, confere (resumo_divergencias)
// e liga; se algo divergir, a empresa continua desligada e o comando sai com código 1. `verificar` DESLIGA a empresa que divergir
// (o painel volta aos números de antes até alguém reconstruir). Roteiro em docs/PRODUCAO.md. A verificação semanal em produção
// deve alertar quando sair com código 1.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/jackc/pgx/v5"
)

func main() {
	if len(os.Args) < 2 || (os.Args[1] != "reconstruir" && os.Args[1] != "verificar" && os.Args[1] != "ativar" && os.Args[1] != "desativar") {
		fmt.Fprintln(os.Stderr, "uso: resumos reconstruir|verificar|ativar|desativar -empresa <uuid|todas>")
		os.Exit(2)
	}
	fs := flag.NewFlagSet(os.Args[1], flag.ExitOnError)
	empresa := fs.String("empresa", "todas", "uuid da empresa ou «todas»")
	url := fs.String("db", os.Getenv("NITROUS_DATABASE_ADMIN_URL"), "URL de administrador do banco (padrão: NITROUS_DATABASE_ADMIN_URL)")
	_ = fs.Parse(os.Args[2:])
	if *url == "" {
		fmt.Fprintln(os.Stderr, "resumos: informe -db ou NITROUS_DATABASE_ADMIN_URL")
		os.Exit(2)
	}
	diverge, err := rodar(context.Background(), os.Args[1], *url, *empresa)
	if err != nil {
		fmt.Fprintln(os.Stderr, "resumos:", err)
		os.Exit(1)
	}
	if diverge {
		os.Exit(1)
	}
}

func rodar(ctx context.Context, cmd, url, empresa string) (bool, error) {
	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		return false, err
	}
	defer conn.Close(ctx)
	var ids []string
	if empresa == "todas" {
		rows, err := conn.Query(ctx, `SELECT id::text FROM tenants ORDER BY created_at`)
		if err != nil {
			return false, err
		}
		if ids, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
			return false, err
		}
	} else {
		ids = []string{empresa}
	}
	diverge := false
	for _, id := range ids {
		ini := time.Now()
		switch cmd {
		case "reconstruir", "ativar":
			if _, err := conn.Exec(ctx, `SELECT resumo_reconstruir($1::uuid)`, id); err != nil {
				return diverge, fmt.Errorf("empresa %s: %w", id, err)
			}
			fmt.Printf("%s reconstruída em %s\n", id, time.Since(ini).Round(time.Millisecond))
			if cmd == "reconstruir" {
				continue
			}
		case "desativar":
			if _, err := conn.Exec(ctx, `SELECT resumo_desativar($1::uuid)`, id); err != nil {
				return diverge, fmt.Errorf("empresa %s: %w", id, err)
			}
			fmt.Printf("%s desativada: o painel e o saldo das contas leem as tabelas de origem\n", id)
			continue
		}
		n, err := divergenciasConfirmadas(ctx, conn, id)
		if err != nil {
			return diverge, err
		}
		switch {
		case n > 0 && cmd == "ativar":
			diverge = true
			fmt.Printf("%s NÃO ativada: %d divergência(s); corrija e rode de novo\n", id, n)
		case n > 0: // verificar: não deixa o painel mostrar número que não bate
			diverge = true
			if _, err := conn.Exec(ctx, `SELECT resumo_desativar($1::uuid)`, id); err != nil {
				return diverge, fmt.Errorf("empresa %s: %w", id, err)
			}
			fmt.Printf("%s DESATIVADA por divergência: o painel voltou a ler as tabelas de origem; rode «reconstruir» e «ativar»\n", id)
		case cmd == "ativar":
			if _, err := conn.Exec(ctx, `SELECT resumo_ativar($1::uuid)`, id); err != nil {
				return diverge, fmt.Errorf("empresa %s: %w", id, err)
			}
			fmt.Printf("%s ATIVADA (%s)\n", id, time.Since(ini).Round(time.Millisecond))
		default:
			fmt.Printf("%s ok (%s)\n", id, time.Since(ini).Round(time.Millisecond))
		}
	}
	return diverge, nil
}

// divergenciasConfirmadas repete a conferência (3 vezes, 2 s entre elas) antes de dar a divergência por verdadeira: a conferência lê as
// tabelas em instruções separadas, e uma venda gravada no meio dela pode parecer diferença que o próximo olhar já não vê.
func divergenciasConfirmadas(ctx context.Context, conn *pgx.Conn, id string) (int, error) {
	n := 0
	for tentativa := 0; tentativa < 3; tentativa++ {
		var err error
		if n, err = divergencias(ctx, conn, id); err != nil || n == 0 {
			return n, err
		}
		time.Sleep(2 * time.Second)
	}
	return n, nil
}

// divergencias imprime e conta as diferenças entre os resumos e a soma direta da empresa.
func divergencias(ctx context.Context, conn *pgx.Conn, id string) (int, error) {
	rows, err := conn.Query(ctx, `SELECT tabela, chave, esperado, atual FROM resumo_divergencias($1::uuid)`, id)
	if err != nil {
		return 0, fmt.Errorf("empresa %s: %w", id, err)
	}
	defer rows.Close()
	n := 0
	for rows.Next() {
		var t, c, e, a string
		if err := rows.Scan(&t, &c, &e, &a); err != nil {
			return n, err
		}
		fmt.Printf("DIVERGE %s empresa=%s chave=%s esperado=%q atual=%q\n", t, id, c, e, a)
		n++
	}
	return n, rows.Err()
}
