// Package modelosemail guarda os textos de e-mail da empresa (tabela modelos_email): listar, salvar e ler. O Financeiro (boleto,
// link_pagamento, pix) e o Estoque (cotacao, compra) usam o mesmo código, cada um com o seu Repo e os nomes que lhe pertencem (DUP-156).
// Quem escreve em modelos_email é este pacote; a permissão de quem chama continua sendo do service do módulo.
package modelosemail

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/edicao"
)

// Modelo é uma linha de modelos_email, na ordem das colunas que Listar lê.
type Modelo struct {
	Modelo       string
	Assunto      string
	Corpo        string
	AtualizadoEm time.Time
}

// Repo é o acesso de um módulo a modelos_email, limitado aos nomes que o módulo pode ler e gravar.
type Repo struct {
	Permitidos  []string // os nomes do módulo, na ordem em que aparecem na mensagem de recusa
	Decrescente bool     // Listar ordena por nome do maior para o menor (o Estoque lista compra antes de cotacao)
}

// Permite diz se o nome é de quem usa este Repo.
func (r Repo) Permite(modelo string) bool { return slices.Contains(r.Permitidos, modelo) }

// Conferir recusa (422) o nome que não é do módulo: sem isto, quem tem a permissão de um módulo gravaria o modelo de outro.
func (r Repo) Conferir(modelo string) error {
	if r.Permite(modelo) {
		return nil
	}
	return apperr.Invalid(map[string]string{"modelo": "Use " + ouLista(r.Permitidos) + "."})
}

func ouLista(nomes []string) string {
	if len(nomes) < 2 {
		return strings.Join(nomes, "")
	}
	return strings.Join(nomes[:len(nomes)-1], ", ") + " ou " + nomes[len(nomes)-1]
}

// Listar devolve os modelos já gravados da empresa que são deste Repo.
func (r Repo) Listar(ctx context.Context, tx pgx.Tx) ([]Modelo, error) {
	ordem := "ASC"
	if r.Decrescente {
		ordem = "DESC"
	}
	rows, err := tx.Query(ctx, `SELECT modelo, assunto, corpo, updated_at FROM modelos_email WHERE modelo = ANY($1) ORDER BY modelo `+ordem, r.Permitidos)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Modelo])
}

// Salvar grava (cria ou troca) o modelo e devolve o atualizado_em novo. Recusa nome fora de Permitidos e confere a versão que o
// cliente leu (edicao.Precondicao) com a linha travada na mesma transação.
func (r Repo) Salvar(ctx context.Context, tx pgx.Tx, modelo string, versao *time.Time, assunto, corpo string) (time.Time, error) {
	var atualizadoEm time.Time
	if err := r.Conferir(modelo); err != nil {
		return atualizadoEm, err
	}
	if err := edicao.TravarColecao(ctx, tx, "modelos_email:"+modelo); err != nil {
		return atualizadoEm, err
	}
	if err := edicao.ConferirLinha(ctx, tx, versao, "Modelo de e-mail", `SELECT coalesce((SELECT updated_at FROM modelos_email WHERE modelo = $1), 'epoch')`, modelo); err != nil {
		return atualizadoEm, err
	}
	err := tx.QueryRow(ctx, `INSERT INTO modelos_email (id, tenant_id, modelo, assunto, corpo, updated_at) VALUES ($1, app_tenant(), $2, $3, $4, clock_timestamp())
		ON CONFLICT (tenant_id, modelo) DO UPDATE SET assunto = EXCLUDED.assunto, corpo = EXCLUDED.corpo,
		updated_at = greatest(clock_timestamp(), modelos_email.updated_at + interval '1 microsecond')
		RETURNING updated_at`, uuid.Must(uuid.NewV7()), modelo, assunto, corpo).Scan(&atualizadoEm)
	return atualizadoEm, err
}

// Ler devolve o modelo gravado; o segundo valor diz se existe (a empresa ainda pode não ter editado o padrão).
func (r Repo) Ler(ctx context.Context, tx pgx.Tx, modelo string) (Modelo, bool, error) {
	m := Modelo{Modelo: modelo}
	err := tx.QueryRow(ctx, `SELECT assunto, corpo FROM modelos_email WHERE modelo = $1`, modelo).Scan(&m.Assunto, &m.Corpo)
	if err == pgx.ErrNoRows {
		return m, false, nil
	}
	return m, err == nil, err
}
