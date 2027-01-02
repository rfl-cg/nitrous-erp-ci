package migracao

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/financeiro"
	gc "nitrous/api/internal/migracao/gestaoclick"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/eventos"
	pt "nitrous/api/internal/platform/texto"
)

// Contas em aberto (gestaoclick-63; decisão do Rafael de 25/12/2026): só entram em aberto as vencidas a partir do corte (padrão:
// 90 dias antes do dia em que a migração roda) e as que ainda vão vencer. As mais antigas, e as que a pessoa desmarcar na revisão
// porque já pagou, entram só no histórico para consulta, como «em aberto no GestãoClick, não conferida»: ficam fora de saldo,
// atraso, cobrança, limite de crédito, fluxo de caixa e DRE porque não são lançamentos. Nada é avisado nem cobrado.

// DiasDoCorte é o quanto de atraso ainda entra como conta em aberto quando a pessoa não escolhe a data.
const DiasDoCorte = 90

const (
	situacaoNaoConferida = "Em aberto no GestãoClick, não conferida"
	situacaoJaPaga       = "Em aberto no GestãoClick, marcada como já paga na revisão"
)

// corteDe é a data (AAAA-MM-DD) do corte para uma execução criada hoje.
func corteDe(o OpcoesGC, hoje string) string {
	if o.ContasDesde != "" {
		return o.ContasDesde
	}
	return mustData(hoje).AddDate(0, 0, -DiasDoCorte).Format("2006-01-02")
}

// jaPagas são as contas que a pessoa já marcou como pagas numa migração: não voltam a entrar em aberto numa nova rodada (senão
// seriam cobradas de novo).
func jaPagas(ctx context.Context, tx pgx.Tx) (map[string]bool, error) {
	rows, err := tx.Query(ctx, `SELECT externo_id FROM migracao_gc_historico WHERE tipo IN ('receber_aberto', 'pagar_aberto') AND situacao = $1`, situacaoJaPaga)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	var ext string
	_, err = pgx.ForEachRow(rows, []any{&ext}, func() error {
		out[ext] = true
		return nil
	})
	return out, err
}

// comJaPagas soma às desmarcadas da execução as que já foram marcadas antes.
func (s *Service) comJaPagas(ctx context.Context, o OpcoesGC) (OpcoesGC, map[string]bool, error) {
	var antes map[string]bool
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		antes, err = jaPagas(ctx, tx)
		return err
	}); err != nil {
		return o, nil, err
	}
	o.ContasDesmarcadas = append(slices.Clone(o.ContasDesmarcadas), slices.Sorted(maps.Keys(antes))...)
	return o, antes, nil
}

// foraDasAbertas diz por que a conta não entra em aberto («» = entra).
func foraDasAbertas(o OpcoesGC, externo, venc string) string {
	if slices.Contains(o.ContasDesmarcadas, externo) {
		return situacaoJaPaga
	}
	if venc < corteDe(o, br.Hoje()) {
		return situacaoNaoConferida
	}
	return ""
}

// contaDaAPI é o que a migração entende de uma conta em aberto.
type contaDaAPI struct {
	l             gc.Lancamento
	valor         string
	venc, comp    string
	ref, parte    string
	nomePlano     string
	nomeFormaPgto string
}

func lerConta(raw json.RawMessage) (contaDaAPI, error) {
	var c contaDaAPI
	if err := gc.Decodificar(raw, &c.l); err != nil {
		return c, inesperado()
	}
	l := c.l
	c.ref = strings.TrimSpace(l.Codigo.S() + " " + l.Descricao.S())
	for _, n := range []gc.Txt{l.NomeCliente, l.NomeFornecedor, l.NomeTransportadora, l.NomeFuncionario} {
		if c.parte == "" {
			c.parte = n.S()
		}
	}
	v := decAPI(l.ValorTotal)
	if v.IsZero() {
		v = decAPI(l.Valor)
	}
	if v.IsPositive() {
		c.valor = v.StringFixed(2)
	}
	c.venc = dataAPI(l.DataVencimento)
	c.comp = dataAPI(l.DataCompetencia)
	if c.comp == "" {
		c.comp = c.venc
	}
	c.nomePlano, c.nomeFormaPgto = l.NomePlanoConta.S(), l.NomeFormaPagamento.S()
	return c, nil
}

// nomesDoFinanceiro são as formas de pagamento e as contas do plano do Nitrous, pelo nome (sem acento nem caixa).
type nomesDoFinanceiro struct {
	formas, planos map[string]uuid.UUID
}

func (r *rodada) nomesDe(ctx context.Context, tx pgx.Tx, tipo string) (nomesDoFinanceiro, error) {
	if n, ok := r.nomes[tipo]; ok {
		return n, nil
	}
	n := nomesDoFinanceiro{formas: map[string]uuid.UUID{}, planos: map[string]uuid.UUID{}}
	movimento := map[string]string{"receber": "recebimento", "pagar": "pagamento"}[tipo]
	for _, q := range []struct {
		sql, arg string
		dst      map[string]uuid.UUID
	}{
		{`SELECT id, nome FROM formas_pagamento WHERE ativo AND disponivel_em IN ('pagar_receber', $1) ORDER BY ordem, nome`, tipo, n.formas},
		{`SELECT id, nome FROM plano_contas WHERE nivel = 3 AND ativo AND movimentacao = $1 ORDER BY codigo`, movimento, n.planos},
	} {
		rows, err := tx.Query(ctx, q.sql, q.arg)
		if err != nil {
			return n, err
		}
		var id uuid.UUID
		var nome string
		if _, err := pgx.ForEachRow(rows, []any{&id, &nome}, func() error {
			if k := br.Normalize(nome); q.dst[k] == uuid.Nil {
				q.dst[k] = id
			}
			return nil
		}); err != nil {
			return n, err
		}
	}
	r.nomes[tipo] = n
	return n, nil
}

// procContaAberta cria a conta em aberto pelo financeiro (CriarEmTx), na loja do mapa, com as regras do lançamento comum; a
// forma de pagamento e a conta do plano vêm pelo nome (sem correspondência, o padrão da loja, com o nome antigo na observação).
func procContaAberta(tipo string) procGC {
	historico := tipo + "_aberto"
	return func(ctx context.Context, tx pgx.Tx, r *rodada, u unidadeGC, raw json.RawMessage) (resultadoGC, error) {
		c, err := lerConta(raw)
		if err != nil {
			return resultadoGC{}, err
		}
		l := c.l
		if l.Liquidado.Bool() {
			return resultadoGC{acao: "ignorar", ref: c.ref}, nil // baixada depois da listagem: não é conta em aberto
		}
		if c.valor == "" {
			return resultadoGC{acao: "ignorar", ref: c.ref, avisos: []string{"Conta com valor zero (ou ilegível) no GestãoClick: não foi lançada."}}, nil
		}
		if c.venc == "" {
			return resultadoGC{ref: c.ref}, apperr.Invalid(map[string]string{"vencimento": "Conta sem vencimento no GestãoClick."})
		}
		if situacao := foraDasAbertas(r.opcoes, l.ID.S(), c.venc); situacao != "" {
			return r.guardarAberta(ctx, tx, u, historico, situacao, c, raw)
		}
		pessoa, tinha, err := r.pessoaDe(ctx, tx, [2]string{"clientes", l.ClienteID.S()}, [2]string{"fornecedores", l.FornecedorID.S()}, [2]string{"transportadoras", l.TransportadoraID.S()})
		if err != nil {
			return resultadoGC{ref: c.ref}, err
		}
		if pessoa == nil && tinha {
			// o nome vai na identificação (mascarada para agentes), não na mensagem
			return resultadoGC{ref: strings.TrimSpace(c.ref + " · " + c.parte)}, errDependencia{fmt.Sprintf("Cliente ou fornecedor da conta ainda não migrado (conta %s no GestãoClick, vencimento %s, valor %s): migre ou corrija o cadastro e execute a migração novamente.", l.ID.S(), c.venc, c.valor)}
		}
		var funcionario *uuid.UUID
		if pessoa == nil && tipo == "pagar" {
			if funcionario, _, err = r.pessoaDe(ctx, tx, [2]string{"funcionarios", l.FuncionarioID.S()}); err != nil {
				return resultadoGC{ref: c.ref}, err
			}
		}
		ctx = ctxLoja(ctx, u.loja)
		pad, err := r.padraoContas(ctx, tx, tipo, u.loja)
		if err != nil {
			return resultadoGC{ref: c.ref}, err
		}
		nomes, err := r.nomesDe(ctx, tx, tipo)
		if err != nil {
			return resultadoGC{ref: c.ref}, err
		}
		obs := "Migrado do GestãoClick (API)"
		forma, plano := pad.forma, pad.plano
		if id, ok := nomes.formas[br.Normalize(c.nomeFormaPgto)]; ok {
			forma = id
		} else if c.nomeFormaPgto != "" {
			obs += ". Forma de pagamento no GestãoClick: " + c.nomeFormaPgto
		}
		if id, ok := nomes.planos[br.Normalize(c.nomePlano)]; ok {
			plano = id
		} else if c.nomePlano != "" {
			obs += ". Plano de contas no GestãoClick: " + c.nomePlano
		}
		if funcionario == nil && pessoa == nil && c.parte != "" {
			obs += ". De/para no GestãoClick: " + c.parte
		}
		pago := false
		lc, err := r.s.fin.CriarEmTx(ctx, tx, tipo, financeiro.LancamentoInput{Descricao: descricaoDaConta(l), Competencia: c.comp, Vencimento: c.venc, Valor: c.valor, PessoaID: pessoa,
			FuncionarioID: funcionario, PlanoContaID: &plano, FormaPagamentoID: forma, ContaBancariaID: pad.conta, Observacao: pt.Limitar(obs, 2000), Pago: &pago})
		if err != nil {
			return resultadoGC{ref: c.ref}, err
		}
		// nada de aviso de atraso nem régua de cobrança por causa da importação
		if err := eventos.MarcarContaImportadaTx(ctx, tx, lc.ID, br.Hoje()); err != nil {
			return resultadoGC{ref: c.ref}, err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM migracao_gc_historico WHERE tipo = $1 AND externo_id = $2`, historico, l.ID.S()); err != nil {
			return resultadoGC{ref: c.ref}, err
		}
		return resultadoGC{acao: "criar", id: lc.ID, ref: c.ref}, nil
	}
}

func descricaoDaConta(l gc.Lancamento) string {
	desc := "GC"
	if c := l.Codigo.S(); c != "" {
		desc += " " + c
	}
	if d := l.Descricao.S(); d != "" {
		desc += " " + d
	}
	return pt.Limitar(desc, 200)
}

// guardarAberta põe a conta antiga (ou desmarcada) só no histórico. Não vai para o mapa de ids: se a pessoa escolher uma data
// anterior depois, a conta entra em aberto e sai do histórico.
func (r *rodada) guardarAberta(ctx context.Context, tx pgx.Tx, u unidadeGC, tipo, situacao string, c contaDaAPI, raw json.RawMessage) (resultadoGC, error) {
	desc := c.l.Descricao.S()
	if c.nomePlano != "" {
		desc = strings.TrimSpace(desc + " · " + c.nomePlano)
	}
	h := historicoGC{externo: c.l.ID.S(), numero: c.l.Codigo.S(), data: c.venc, pessoa: c.parte, situacao: situacao, descricao: desc, valor: decAPI(gc.Txt(c.valor))}
	res, err := r.gravarHistorico(ctx, tx, u, tipo, h, [][2]string{{"clientes", c.l.ClienteID.S()}, {"fornecedores", c.l.FornecedorID.S()}, {"transportadoras", c.l.TransportadoraID.S()}}, raw)
	if err != nil {
		return res, err
	}
	if res.acao == "criar" {
		res.acao = "historico"
	}
	res.id, res.ref = uuid.Nil, c.ref
	return res, nil
}
