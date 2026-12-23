// Package tags é o motor único de etiquetas livres (nome único por empresa sem diferenciar caixa) ligadas a um alvo:
// hoje o cliente (marketing) e o produto (itens, TAG-01). Cada alvo é um Motor com os nomes das suas duas tabelas;
// a regra (listar, criar, renomear, apagar, vincular e filtrar) mora aqui e quem usa só cuida de permissão e de conferir o alvo.
//
// Não confundir com `modelos_etiqueta` (etiqueta de impressão) nem com as etiquetas de envio dos canais.
package tags

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/db"
)

// Motor descreve o par de tabelas de um alvo. Os nomes vêm de constantes do código, nunca do usuário.
type Motor struct {
	Etiquetas string // tabela das etiquetas: id, nome (e cor, se ComCor)
	Vinculos  string // tabela dos vínculos: alvo + etiqueta_id
	Alvo      string // coluna do alvo em Vinculos (cliente_id, item_id)
	Rotulo    string // «Etiqueta» ou «Tag», para a mensagem de não encontrada
	MsgLimite string // «Use até 100 etiquetas por cliente.»
	ComCor    bool   // a tabela de etiquetas tem a coluna cor
}

// MaxVinculos é o limite de etiquetas por alvo.
const MaxVinculos = 100

// Etiqueta é a linha lida; Cor vem vazia nos motores sem cor.
type Etiqueta struct {
	ID   uuid.UUID
	Nome string
	Cor  string
}

func (m Motor) colunas(alias string) string {
	if alias != "" {
		alias += "."
	}
	if m.ComCor {
		return alias + "id," + alias + "nome,coalesce(" + alias + "cor,'')"
	}
	return alias + "id," + alias + "nome,''"
}

func ler(rows pgx.Rows) ([]Etiqueta, error) {
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Etiqueta])
}

// Listar devolve a página de etiquetas, com busca por parte do nome. Ordem pelo nome, ascendente ou descendente.
func (m Motor) Listar(ctx context.Context, tx pgx.Tx, busca string, desc bool, pagina, limite int) (out []Etiqueta, total int, err error) {
	direcao := " " + db.Direcao(desc)
	base := ` FROM ` + m.Etiquetas + ` WHERE ($1='' OR strpos(lower(nome),lower($1))>0)`
	busca = strings.TrimSpace(busca)
	if err = tx.QueryRow(ctx, "SELECT count(*)"+base, busca).Scan(&total); err != nil {
		return
	}
	lim, argsJ := db.Janela{Page: pagina, Per: limite}.SQLParam(2)
	rows, err := tx.Query(ctx, "SELECT "+m.colunas("")+base+" ORDER BY lower(nome)"+direcao+", id"+lim, append([]any{busca}, argsJ...)...)
	if err != nil {
		return
	}
	out, err = ler(rows)
	return
}

// Salvar cria (id nulo) ou renomeia a etiqueta. Cor nula mantém a cor atual (na criação, sem cor); vazia tira a cor. Nome repetido (sem diferenciar caixa) cai no índice único da tabela.
func (m Motor) Salvar(ctx context.Context, tx pgx.Tx, id uuid.UUID, nome string, cor *string) (out Etiqueta, err error) {
	nome = strings.TrimSpace(nome)
	if nome == "" || utf8.RuneCountInString(nome) > 80 {
		return out, apperr.Invalid(map[string]string{"nome": "Informe um nome de até 80 caracteres."})
	}
	var rows pgx.Rows
	switch {
	case !m.ComCor && id == uuid.Nil:
		rows, err = tx.Query(ctx, `INSERT INTO `+m.Etiquetas+` (nome,id) VALUES ($1,gen_random_uuid()) RETURNING `+m.colunas(""), nome)
	case !m.ComCor:
		rows, err = tx.Query(ctx, `UPDATE `+m.Etiquetas+` SET nome=$1 WHERE id=$2 RETURNING `+m.colunas(""), nome, id)
	case id == uuid.Nil:
		rows, err = tx.Query(ctx, `INSERT INTO `+m.Etiquetas+` (nome,cor,id) VALUES ($1,coalesce($2,''),gen_random_uuid()) RETURNING `+m.colunas(""), nome, cor)
	default:
		rows, err = tx.Query(ctx, `UPDATE `+m.Etiquetas+` SET nome=$1,cor=coalesce($2,cor) WHERE id=$3 RETURNING `+m.colunas(""), nome, cor, id)
	}
	if err != nil {
		return
	}
	l, err := ler(rows)
	if err != nil {
		return
	}
	if len(l) == 0 {
		return out, apperr.NotFound(m.Rotulo)
	}
	return l[0], nil
}

// Excluir apaga a etiqueta; os vínculos saem junto (ON DELETE CASCADE).
func (m Motor) Excluir(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
	tag, err := tx.Exec(ctx, `DELETE FROM `+m.Etiquetas+` WHERE id=$1`, id)
	if err == nil && tag.RowsAffected() == 0 {
		return apperr.NotFound(m.Rotulo)
	}
	return err
}

// DoAlvo lista as etiquetas vinculadas a um alvo (já conferido por quem chama).
func (m Motor) DoAlvo(ctx context.Context, tx pgx.Tx, alvo uuid.UUID) ([]Etiqueta, error) {
	rows, err := tx.Query(ctx, `SELECT `+m.colunas("e")+` FROM `+m.Etiquetas+` e JOIN `+m.Vinculos+` v ON v.etiqueta_id=e.id
		WHERE v.`+m.Alvo+`=$1 ORDER BY lower(e.nome),e.id`, alvo)
	if err != nil {
		return nil, err
	}
	return ler(rows)
}

// Vincular substitui as etiquetas do alvo pela lista (alvo já conferido por quem chama) e devolve o resultado.
func (m Motor) Vincular(ctx context.Context, tx pgx.Tx, alvo uuid.UUID, etiquetas []uuid.UUID) ([]Etiqueta, error) {
	if len(etiquetas) > MaxVinculos {
		return nil, apperr.Invalid(map[string]string{"etiquetas": m.MsgLimite})
	}
	if err := m.Existem(ctx, tx, etiquetas); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM `+m.Vinculos+` WHERE `+m.Alvo+`=$1 AND NOT (etiqueta_id=ANY(coalesce($2::uuid[],'{}')))`, alvo, etiquetas); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO `+m.Vinculos+`(`+m.Alvo+`,etiqueta_id)
		SELECT $1,id FROM unnest($2::uuid[]) AS ids(id) ON CONFLICT DO NOTHING`, alvo, etiquetas); err != nil {
		return nil, err
	}
	return m.DoAlvo(ctx, tx, alvo)
}

// Existem confere (sob RLS) que todas as etiquetas são da empresa.
func (m Motor) Existem(ctx context.Context, tx pgx.Tx, etiquetas []uuid.UUID) error {
	var todas bool
	if err := tx.QueryRow(ctx, `SELECT NOT EXISTS(SELECT FROM unnest($1::uuid[]) AS ids(id)
		WHERE NOT EXISTS (SELECT FROM `+m.Etiquetas+` e WHERE e.id=ids.id))`, etiquetas).Scan(&todas); err != nil {
		return err
	}
	if !todas {
		return apperr.NotFound(m.Rotulo)
	}
	return nil
}

// Acrescentar põe as etiquetas em vários alvos e Retirar as tira (ação em lote); os alvos já foram conferidos.
func (m Motor) Acrescentar(ctx context.Context, tx pgx.Tx, alvos, etiquetas []uuid.UUID) error {
	if err := m.Existem(ctx, tx, etiquetas); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `INSERT INTO `+m.Vinculos+`(`+m.Alvo+`,etiqueta_id)
		SELECT a.id,e.id FROM unnest($1::uuid[]) a(id) CROSS JOIN unnest($2::uuid[]) e(id) ON CONFLICT DO NOTHING`, alvos, etiquetas)
	return err
}

func (m Motor) Retirar(ctx context.Context, tx pgx.Tx, alvos, etiquetas []uuid.UUID) error {
	_, err := tx.Exec(ctx, `DELETE FROM `+m.Vinculos+` WHERE `+m.Alvo+`=ANY($1) AND etiqueta_id=ANY($2)`, alvos, etiquetas)
	return err
}

// Os alvos que usam o motor.
var (
	// Cliente: etiquetas de marketing do cliente (0159).
	Cliente = Motor{Etiquetas: "cliente_etiquetas", Vinculos: "cliente_etiqueta_vinculos", Alvo: "cliente_id", Rotulo: "Etiqueta",
		MsgLimite: "Use até 100 etiquetas por cliente."}
	// Item: tags do produto, com cor opcional (1265).
	Item = Motor{Etiquetas: "item_tags", Vinculos: "item_tag_vinculos", Alvo: "item_id", Rotulo: "Tag",
		MsgLimite: "Use até 100 tags por produto.", ComCor: true}
)

// Existe devolve o trecho SQL «o alvo tem a etiqueta» para filtros: colAlvo é a expressão do id do alvo na consulta
// (ex.: `p.id`) e etiqueta, o parâmetro já posicionado (ex.: `$4` ou `$4::uuid`).
func (m Motor) Existe(colAlvo, etiqueta string) string {
	return fmt.Sprintf("EXISTS(SELECT 1 FROM %s ev WHERE ev.%s=%s AND ev.etiqueta_id=%s)", m.Vinculos, m.Alvo, colAlvo, etiqueta)
}
