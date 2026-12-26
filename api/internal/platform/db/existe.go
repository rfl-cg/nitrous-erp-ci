package db

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
)

// tabelasPai são as tabelas pai que ExigirExiste aceita, com o filtro de «não excluído» de cada uma. Lista fechada: o nome vai no SQL.
// Registro excluído (soft delete) conta como inexistente: nenhuma tela lê o histórico de registro excluído (não há lixeira), então 404.
var tabelasPai = map[string]string{"pessoas": "deleted_at IS NULL", "pedidos": "deleted_at IS NULL", "itens": "deleted_at IS NULL",
	"compras": "deleted_at IS NULL", "funcionarios": "deleted_at IS NULL", "boletos": "true"}

// ExigirExiste responde 404 («<nome> não encontrado.») quando o registro pai de uma rota de sub-recurso (eventos, anotações,
// envios, devoluções) não existe ou é de outra empresa (a RLS o esconde). PEN01-F04: antes essas rotas devolviam 200 [].
func ExigirExiste(ctx context.Context, tx pgx.Tx, tabela string, id uuid.UUID, nome string) error {
	filtro, liberada := tabelasPai[tabela]
	if !liberada {
		return fmt.Errorf("db.ExigirExiste: tabela %q não liberada", tabela)
	}
	var existe bool
	// x:ok sql: tabela e filtro vêm da lista fechada tabelasPai (conferida acima); o id vai em $1
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM `+tabela+` WHERE id = $1 AND `+filtro+`)`, id).Scan(&existe); err != nil {
		return err
	}
	if !existe {
		return apperr.NotFound(nome)
	}
	return nil
}
