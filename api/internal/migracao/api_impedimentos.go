package migracao

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
)

// impedimentosDasContas roda, para cada loja ligada e cada lado escolhido, a mesma conferência que a execução faz em cada conta em
// aberto (padraoContas e a validação do lançamento): o que faltar faria todas as contas daquela loja falharem.
func (r *rodada) impedimentosDasContas(ctx context.Context, tx pgx.Tx, defs []defRecurso) ([]ImpedimentoGC, error) {
	out := []ImpedimentoGC{}
	defs = slices.DeleteFunc(slices.Clone(defs), func(d defRecurso) bool { return d.Grupo != "contas" })
	if len(defs) == 0 {
		return out, nil
	}
	type lojaNome struct {
		id   uuid.UUID
		nome string
	}
	lojas := make([]lojaNome, 0, len(r.lojas))
	for _, id := range r.lojas {
		nome, achou, err := db.NomeDe(ctx, tx, "lojas", id)
		if err != nil {
			return nil, err
		}
		if !achou {
			return nil, pgx.ErrNoRows
		}
		lojas = append(lojas, lojaNome{id: id, nome: nome})
	}
	slices.SortStableFunc(lojas, func(a, b lojaNome) int { return strings.Compare(a.nome, b.nome) })
	vistos := map[string]bool{}
	for _, l := range lojas {
		loja, nome := l.id, l.nome
		for _, d := range defs {
			tipo := strings.TrimPrefix(d.Chave, "contas_")
			lctx := ctxLoja(ctx, loja)
			pad, err := r.padraoContas(lctx, tx, tipo, loja)
			if err == nil {
				err = r.s.fin.ConferirDestinoTx(lctx, tx, tipo, pad.plano, pad.forma, pad.conta)
			}
			if err == nil {
				continue
			}
			ae, ok := apperr.As(err)
			if !ok || len(ae.Fields) == 0 {
				return nil, err
			}
			for _, campo := range slices.Sorted(maps.Keys(ae.Fields)) {
				onde, msg, err := r.textoDoImpedimento(lctx, tx, campo, ae.Fields[campo], tipo)
				if err != nil {
					return nil, err
				}
				msg = fmt.Sprintf("Loja «%s»: %s", nome, msg)
				if !vistos[msg] {
					vistos[msg] = true
					out = append(out, ImpedimentoGC{LojaID: loja, Loja: nome, Onde: onde, Mensagem: msg})
				}
			}
		}
	}
	return out, nil
}

// textoDoImpedimento diz o que falta e onde corrigir; «padrao» é a mensagem da validação, para o que não tem texto próprio.
func (r *rodada) textoDoImpedimento(ctx context.Context, tx pgx.Tx, campo, padrao, tipo string) (onde, msg string, err error) {
	lado := map[string]string{"receber": "contas a receber", "pagar": "contas a pagar"}[tipo]
	switch campo {
	case "conta_bancaria_id":
		if r.opcoes.ContaBancariaID != nil {
			return "contas", "a conta bancária escolhida não está disponível nesta loja. Vincule a conta à loja em Financeiro › Contas bancárias.", nil
		}
		return "contas", "nenhuma conta bancária vinculada. Vincule uma conta a esta loja em Financeiro › Contas bancárias.", nil
	case "forma_pagamento_id":
		if r.opcoes.FormaPagamentoID != nil {
			return "formas", "a forma de pagamento escolhida não está disponível para " + lado + ". Ajuste em Financeiro › Formas de pagamento.", nil
		}
		return "formas", "nenhuma forma de pagamento ativa para " + lado + ". Ative uma em Financeiro › Formas de pagamento.", nil
	case "plano_conta_id":
		codigo := map[string]string{"receber": "2.1.1", "pagar": "1.2.2"}[tipo]
		return "plano", "a conta " + codigo + " do plano de contas (" + lado + ") não está disponível. Reative a conta em Financeiro › Plano de contas.", nil
	}
	// campo extra obrigatório: a migração não tem valor para preencher, então a correção é no cadastro do campo
	if id, ok := strings.CutPrefix(campo, "campos_extras."); ok {
		var nome string
		if err := tx.QueryRow(ctx, `SELECT nome FROM campos_extras WHERE id = $1`, id).Scan(&nome); err != nil {
			return "", "", err
		}
		return "extras", "há campo extra obrigatório nos lançamentos (" + lado + "): " + nome + ". Torne o campo opcional em Financeiro › Campos extras.", nil
	}
	return "extras", padrao + " (" + lado + ")", nil
}

// impedimentos é o impedimentosDasContas para uma escolha guardada ou pedida, no estado atual dos cadastros.
func (s *Service) impedimentos(ctx context.Context, tx pgx.Tx, recursos []string, mapa map[string]uuid.UUID, o OpcoesGC) ([]ImpedimentoGC, error) {
	return s.novaRodada(uuid.Nil, o, mapa, authctx.Atual(ctx).LojaID).impedimentosDasContas(ctx, tx, recursosEmOrdem(recursos))
}
