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

// FotoItem é a subconsulta da foto principal (a primeira da ordem) do produto ou serviço apontado por item, para a linha de produto da tela
// sair na mesma consulta da linha (sem N+1). pai, quando informado, é o produto pai da variação: a variação sem foto própria usa a dele.
// Sem foto, NULL. Usa o índice (tenant_id, entidade, entidade_id) de `anexos`; o RLS filtra a empresa.
func FotoItem(item string, pai ...string) string {
	sql := foto(item)
	for _, p := range pai {
		sql = "coalesce(" + sql + ", " + foto(p) + ")"
	}
	return sql
}

// PreencherFotos põe a foto principal em cada linha de uma resposta já montada, numa consulta só (sem N+1): para quando a linha não nasce de
// uma consulta própria onde caiba FotoItem. item devolve o produto ou serviço da linha (uuid.Nil quando não há) e o campo a preencher. A
// variação sem foto própria usa a do produto pai.
func PreencherFotos[T any](ctx context.Context, tx pgx.Tx, linhas []T, item func(*T) (uuid.UUID, **uuid.UUID)) error {
	ids := make([]uuid.UUID, 0, len(linhas))
	for i := range linhas {
		if id, _ := item(&linhas[i]); id != uuid.Nil {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	rows, err := tx.Query(ctx, `SELECT i.id, `+FotoItem("i.id", "i.pai_id")+` FROM itens i WHERE i.id = ANY($1)`, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	fotos := make(map[uuid.UUID]*uuid.UUID, len(ids))
	for rows.Next() {
		var id uuid.UUID
		var foto *uuid.UUID
		if err := rows.Scan(&id, &foto); err != nil {
			return err
		}
		fotos[id] = foto
	}
	for i := range linhas {
		id, destino := item(&linhas[i])
		*destino = fotos[id]
	}
	return rows.Err()
}

func foto(col string) string {
	return `(SELECT f.id FROM anexos f WHERE f.entidade IN ('produto:foto', 'servico:foto') AND f.entidade_id = ` + col + ` ORDER BY f.ordem, f.created_at LIMIT 1)`
}
