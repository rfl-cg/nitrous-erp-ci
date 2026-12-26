// Package anexo grava a linha de um arquivo na tabela `anexos`, o anexo comum do sistema (cadastros, documentos e o que mais guardar
// arquivo de uma empresa). Quem chama já conferiu permissão e conteúdo e já pôs o arquivo no armazenamento, na chave de Chave.
package anexo

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Linha é um anexo a registrar.
type Linha struct {
	ID       uuid.UUID
	Entidade string
	Dono     uuid.UUID // entidade_id
	Nome     string
	Mime     string
	Tamanho  int64
	Chave    string
	Autor    any // created_by: id da pessoa, ou nil para o sistema
}

// Chave é o caminho no armazenamento: empresa/entidade/dono/anexo. Nada vem de quem mandou o arquivo.
func Chave(tenant uuid.UUID, entidade string, dono, id uuid.UUID) string {
	return tenant.String() + "/" + entidade + "/" + dono.String() + "/" + id.String()
}

// Inserir grava a linha na transação de quem chama (o RLS e o app_tenant() cuidam da empresa).
func Inserir(ctx context.Context, tx pgx.Tx, l Linha) error {
	_, err := tx.Exec(ctx, `INSERT INTO anexos (id, tenant_id, entidade, entidade_id, nome, mime, tamanho, storage_key, created_by) VALUES ($1, app_tenant(), $2, $3, $4, $5, $6, $7, $8)`,
		l.ID, l.Entidade, l.Dono, l.Nome, l.Mime, l.Tamanho, l.Chave, l.Autor)
	return err
}
