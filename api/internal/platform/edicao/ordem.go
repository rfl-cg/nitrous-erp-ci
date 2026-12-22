package edicao

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
)

type PrecondicaoColecao struct {
	Ordens  map[string]int       `json:"ordens,omitempty" doc:"Mapa de IDs para ordem da coleção carregada."`
	Versoes map[string]time.Time `json:"versoes,omitempty" doc:"Mapa de IDs para atualizado_em da coleção carregada."`
}

// TravarColecao serializa mudanças de ordem, de padrão e de membros da coleção.
// A trava por empresa e coleção é leve e vale mesmo sem versão: duas gravações
// simultâneas de padrão precisam limpar e definir a marcação em sequência.
func TravarColecao(ctx context.Context, tx pgx.Tx, escopo string) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended(app_tenant()::text || ':' || $1::text, 0))`, escopo)
	return err
}

// ValidarOrdem exige uma permutação da coleção quando o chamador envia uma precondição.
func ValidarOrdem(ids []uuid.UUID, pre PrecondicaoColecao) error {
	if pre.Versoes == nil && pre.Ordens == nil {
		return nil
	}
	vistos := make(map[uuid.UUID]bool, len(ids))
	for _, id := range ids {
		if _, presente := pre.Versoes[id.String()]; !presente || vistos[id] {
			return apperr.Invalid(map[string]string{"ids": "Informe cada registro da coleção uma única vez."})
		}
		if _, presente := pre.Ordens[id.String()]; !presente {
			return apperr.Invalid(map[string]string{"ordens": "Informe a ordem carregada de cada registro."})
		}
		vistos[id] = true
	}
	if len(ids) != len(pre.Versoes) || len(ids) != len(pre.Ordens) {
		return apperr.Invalid(map[string]string{"ids": "Informe todos os registros da coleção."})
	}
	return nil
}

// ConferirColecao compara membros, versões e posições com a coleção carregada.
func ConferirColecao(ctx context.Context, tx pgx.Tx, pre PrecondicaoColecao, consulta string, args ...any) error {
	if pre.Versoes == nil && pre.Ordens == nil {
		return nil
	}
	rows, err := tx.Query(ctx, consulta, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	n := 0
	for rows.Next() {
		var id uuid.UUID
		var atual time.Time
		var ordem int
		if err := rows.Scan(&id, &atual, &ordem); err != nil {
			return err
		}
		esperada, ok := pre.Versoes[id.String()]
		ordemEsperada, temOrdem := pre.Ordens[id.String()]
		if !ok || !temOrdem || ordem != ordemEsperada {
			return conflito()
		}
		if err := Conferir(&esperada, atual); err != nil {
			return err
		}
		n++
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if n != len(pre.Versoes) {
		return conflito()
	}
	return nil
}

// Ordenacao descreve uma coleção ordenável pela coluna `ordem`. Tabela e Filtro
// entram no SQL como texto: vêm sempre de constantes do serviço, nunca de entrada
// do usuário. Filtro usa os parâmetros $1..$n de Args (ex.: "etapa = $1").
type Ordenacao struct {
	Tabela string
	Filtro string
	Args   []any
	Passo  int // incremento entre posições: 1 (padrão) ou 10
}

// consultaColecao é a leitura travada que ConferirColecao compara com a precondição.
func (o Ordenacao) consultaColecao() string {
	q := `SELECT id, updated_at, ordem FROM ` + o.Tabela
	if o.Filtro != "" {
		q += ` WHERE ` + o.Filtro
	}
	return q + ` ORDER BY id FOR UPDATE`
}

// comandoAtualizar grava a ordem de um registro; ordem e id vêm depois de Args.
func (o Ordenacao) comandoAtualizar() string {
	n := len(o.Args)
	//posicional:ok o Filtro e os Args vêm prontos do chamador, com os $1..$n escritos nele; a ordem e o id entram depois (DUP-200)
	q := fmt.Sprintf(`UPDATE %s SET ordem = $%d WHERE id = $%d`, o.Tabela, n+1, n+2)
	if o.Filtro != "" {
		q += ` AND ` + o.Filtro
	}
	return q
}

// Reordenar grava a nova ordem de uma coleção: valida a permutação, trava a
// coleção, confere a versão carregada e atualiza `ordem` na sequência de ids
// (posição * Passo). Deve rodar dentro da transação do serviço.
func Reordenar(ctx context.Context, tx pgx.Tx, o Ordenacao, ids []uuid.UUID, pre PrecondicaoColecao) error {
	if err := ValidarOrdem(ids, pre); err != nil {
		return err
	}
	if err := TravarColecao(ctx, tx, o.Tabela); err != nil {
		return err
	}
	if err := ConferirColecao(ctx, tx, pre, o.consultaColecao(), o.Args...); err != nil {
		return err
	}
	passo := o.Passo
	if passo <= 0 {
		passo = 1
	}
	cmd := o.comandoAtualizar()
	for i, id := range ids {
		args := append(append(make([]any, 0, len(o.Args)+2), o.Args...), (i+1)*passo, id)
		if _, err := tx.Exec(ctx, cmd, args...); err != nil {
			return err
		}
	}
	return nil
}
