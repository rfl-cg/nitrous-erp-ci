package registros

import (
	"context"
	"errors"
	"regexp"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/perms"
)

// Historico é a função de histórico do próprio módulo (a dos eventos do cadastro ou do documento). A permissão, a loja e os campos
// restritos são os dela; a central nunca lê o conteúdo gravado em audit_log. `variante` é o que a função pede além do id.
type Historico func(ctx context.Context, variante string, id uuid.UUID) ([]audit.Evento, error)

var reIDs = regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)

// variantes é a consulta do que a função do módulo pede além do id.
var variantes = map[string]string{
	"pedido":     `SELECT etapa FROM pedidos WHERE id = $1`,
	"lancamento": `SELECT tipo FROM lancamentos WHERE id = $1`,
}

// Situações do antes e depois de um registro.
const (
	detalheDisponivel   = "disponivel"
	detalheIndisponivel = "indisponivel"
	detalheNaoSeAplica  = "nao_se_aplica"
)

// DetalheRegistro é um registro com o que o histórico do módulo mostra à pessoa.
type DetalheRegistro struct {
	RegistroCentral
	Detalhe        string            `json:"detalhe" enum:"disponivel,indisponivel,nao_se_aplica" doc:"indisponivel: o histórico do módulo não mostra este registro a você (permissão, loja, tipo sem histórico ou registro antigo); nao_se_aplica: acesso ou integração, sem antes e depois"`
	Campos         []CampoDoRegistro `json:"campos" doc:"Valor de antes e de depois"`
	CamposSemValor []string          `json:"campos_sem_valor" doc:"Campos alterados sem valor para exibição"`
	OutrosCampos   int               `json:"outros_campos" doc:"Quantos campos alterados não têm nome para exibição"`
}

// Obter é um registro da própria empresa (RLS), com a mesma restrição de lojas da lista.
func (s *Service) Obter(ctx context.Context, fonte string, id uuid.UUID) (DetalheRegistro, error) {
	d := DetalheRegistro{Detalhe: detalheNaoSeAplica, Campos: []CampoDoRegistro{}, CamposSemValor: []string{}}
	if err := perms.Require(ctx, PermVer); err != nil {
		return d, err
	}
	if !slices.Contains(fontesEmpresa, fonte) {
		return d, apperr.NotFound("registro")
	}
	filtro := map[string]any{"areas": areaDe}
	if err := s.soAsLojas(ctx, filtro); err != nil {
		return d, err
	}
	var linhas []linha
	if err := s.db.Tx(ctx, func(tx pgx.Tx) (e error) { linhas, e = lerUm(ctx, tx, fonte, id, filtro); return e }); err != nil {
		return d, err
	}
	if len(linhas) == 0 {
		return d, apperr.NotFound("registro")
	}
	itens, err := s.comQuem(ctx, linhas)
	if err != nil {
		return d, err
	}
	d.RegistroCentral = itens[0]
	if fonte != "alteracoes" {
		return d, nil
	}
	d.Detalhe = detalheIndisponivel
	ev, err := s.eventoDoModulo(ctx, linhas[0])
	if err != nil || ev == nil {
		return d, err
	}
	d.Detalhe = detalheDisponivel
	nomes, err := s.nomesDosIds(ctx, ev.Dados)
	if err != nil {
		return d, err
	}
	d.Campos, d.CamposSemValor, d.OutrosCampos = camposDoEvento(linhas[0].objetoTipo, ev.Acao, ev.Dados, nomes)
	return d, nil
}

// nomesDosIds dá o nome dos vendedores e das condições de pagamento citados nos dados que o módulo já entregou à pessoa.
func (s *Service) nomesDosIds(ctx context.Context, dados []byte) (map[string]string, error) {
	nomes := map[string]string{}
	ids := reIDs.FindAllString(string(dados), -1)
	if len(ids) == 0 {
		return nomes, nil
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id::text, nome FROM funcionarios WHERE id = ANY($1::uuid[])
			UNION ALL SELECT id::text, nome FROM condicoes_pagamento WHERE id = ANY($1::uuid[])`, ids)
		if err != nil {
			return err
		}
		var id, nome string
		_, err = pgx.ForEachRow(rows, []any{&id, &nome}, func() error { nomes[id] = nome; return nil })
		return err
	})
	return nomes, err
}

// eventoDoModulo procura o registro no histórico que o módulo entrega a esta pessoa; nil quando ela não o alcança.
func (s *Service) eventoDoModulo(ctx context.Context, l linha) (*audit.Evento, error) {
	historico := s.Historicos[l.objetoTipo]
	if historico == nil || l.objeto == nil {
		return nil, nil
	}
	variante := ""
	if sql := variantes[l.objetoTipo]; sql != "" {
		err := s.db.Tx(ctx, func(tx pgx.Tx) error { return tx.QueryRow(ctx, sql, *l.objeto).Scan(&variante) })
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
	}
	evs, err := historico(ctx, variante, *l.objeto)
	if e, ok := apperr.As(err); ok && (e.Kind == apperr.KindForbidden || e.Kind == apperr.KindNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	for i := range evs {
		if evs[i].ID == l.id {
			return &evs[i], nil
		}
	}
	return nil, nil
}
