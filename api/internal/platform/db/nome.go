package db

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// tabelasNome são as tabelas de que NomeDe lê o nome, com o filtro de «não excluído» de cada uma (DUP-133). Lista fechada: o nome
// da tabela vai no SQL. Mesmo desenho de tabelasPai (existe.go).
var tabelasNome = map[string]string{"lojas": "true", "users": "true", "itens": "deleted_at IS NULL", "pessoas": "deleted_at IS NULL"}

// NomeDe lê o nome de um registro para compor mensagem, aviso ou linha de relatório. Roda na transação do chamador, então a RLS
// vale: registro de outra empresa, excluído (itens e pessoas) ou inexistente volta como achou = false, sem erro e com nome vazio.
// Erro de banco de verdade (contexto cancelado, transação abortada) volta em err (ROB-51). Cada chamador decide o que «não achei» vira
// (erro de domínio, vazio ou texto padrão). Tabela fora de tabelasNome é erro de programação.
func NomeDe(ctx context.Context, tx pgx.Tx, tabela string, id uuid.UUID) (nome string, achou bool, err error) {
	return nomeDe(ctx, tx, tabela, id, false)
}

// NomeDeComExcluidos é NomeDe para o fluxo que mostra o nome mesmo de item ou pessoa excluídos (aviso, lote e histórico que já
// liam sem o filtro de exclusão antes do DUP-133). Para lojas e users é igual a NomeDe.
func NomeDeComExcluidos(ctx context.Context, tx pgx.Tx, tabela string, id uuid.UUID) (nome string, achou bool, err error) {
	return nomeDe(ctx, tx, tabela, id, true)
}

func nomeDe(ctx context.Context, tx pgx.Tx, tabela string, id uuid.UUID, comExcluidos bool) (string, bool, error) {
	filtro, liberada := tabelasNome[tabela]
	if !liberada {
		return "", false, fmt.Errorf("db.NomeDe: tabela %q não liberada", tabela)
	}
	if comExcluidos {
		filtro = "true"
	}
	var nome string
	// x:ok sql: tabela e filtro vêm da lista fechada tabelasNome (conferida acima); o id vai em $1
	achou, err := Opcional(tx.QueryRow(ctx, `SELECT nome FROM `+tabela+` WHERE id = $1 AND `+filtro, id), &nome)
	return nome, achou, err
}
