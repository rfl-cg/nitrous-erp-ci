package itens

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/br"
)

// contextoItens é o retrato da empresa que a importação por planilha e a migração precisam para montar um item:
// lojas ativas (a primeira recebe o estoque inicial), tabela de preço padrão, unidades por sigla (maiúscula), unidade padrão
// e grupos por nome normalizado. Quem o lê decide quando (a planilha, antes de conferir as linhas; a migração, uma vez por
// transação) e o que faz com o que falta (a migração cria unidade e grupo; a planilha só marca o grupo novo na prévia).
type contextoItens struct {
	padrao   *uuid.UUID
	lojas    []uuid.UUID
	unidades map[string]uuid.UUID
	unPadrao *uuid.UUID
	grupos   map[string]uuid.UUID // nome normalizado → id
}

// tabelaPrecoPadrao devolve a tabela de preço padrão da empresa, ou nil se não houver (ou a consulta falhar).
func tabelaPrecoPadrao(ctx context.Context, tx pgx.Tx) *uuid.UUID {
	var p uuid.UUID
	if err := tx.QueryRow(ctx, `SELECT id FROM tabelas_preco WHERE padrao LIMIT 1`).Scan(&p); err != nil {
		return nil
	}
	return &p
}

func carregarContextoItens(ctx context.Context, tx pgx.Tx) (contextoItens, error) {
	c := contextoItens{unidades: map[string]uuid.UUID{}, grupos: map[string]uuid.UUID{}, padrao: tabelaPrecoPadrao(ctx, tx)}
	rows, err := tx.Query(ctx, `SELECT id FROM lojas WHERE ativo ORDER BY created_at`)
	if err != nil {
		return c, err
	}
	if c.lojas, err = pgx.CollectRows(rows, pgx.RowTo[uuid.UUID]); err != nil {
		return c, err
	}
	rows, err = tx.Query(ctx, `SELECT id, sigla, padrao FROM unidades`)
	if err != nil {
		return c, err
	}
	for rows.Next() {
		var id uuid.UUID
		var sigla string
		var padrao bool
		if err := rows.Scan(&id, &sigla, &padrao); err != nil {
			return c, err
		}
		c.unidades[strings.ToUpper(sigla)] = id
		if padrao {
			c.unPadrao = &id
		}
	}
	if err := rows.Err(); err != nil {
		return c, err
	}
	rows, err = tx.Query(ctx, `SELECT id, nome FROM grupos_produtos`)
	if err != nil {
		return c, err
	}
	for rows.Next() {
		var id uuid.UUID
		var nome string
		if err := rows.Scan(&id, &nome); err != nil {
			return c, err
		}
		c.grupos[br.Normalize(nome)] = id
	}
	return c, rows.Err()
}
