package financeiro

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/idempotencia"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
)

type TransferenciaContasInput struct {
	ContaOrigemID    uuid.UUID  `json:"conta_origem_id" doc:"A conta que perde o valor"`
	PlanoOrigemID    *uuid.UUID `json:"plano_origem_id,omitempty" required:"false" doc:"Conta de pagamento do lançamento de saída. Vazio: 1.5.2 Ajuste de caixa"`
	CentroOrigemID   *uuid.UUID `json:"centro_origem_id,omitempty" required:"false" jsonschema:"id (uuid) do centro de custo da saída (vazio: nenhum)"`
	PessoaOrigemID   *uuid.UUID `json:"pessoa_origem_id,omitempty" required:"false" jsonschema:"id (uuid) da pessoa vinculada à saída (vazio: nenhuma)"`
	ContaDestinoID   uuid.UUID  `json:"conta_destino_id" doc:"A conta que recebe o valor"`
	PlanoDestinoID   *uuid.UUID `json:"plano_destino_id,omitempty" required:"false" doc:"Conta de recebimento do lançamento de entrada. Vazio: 2.3.1 Ajuste de caixa"`
	CentroDestinoID  *uuid.UUID `json:"centro_destino_id,omitempty" required:"false" jsonschema:"id (uuid) do centro de custo da entrada (vazio: nenhum)"`
	PessoaDestinoID  *uuid.UUID `json:"pessoa_destino_id,omitempty" required:"false" jsonschema:"id (uuid) da pessoa vinculada à entrada (vazio: nenhuma)"`
	Valor            string     `json:"valor" jsonschema:"valor transferido em reais, texto decimal, ex.: 500.00 (vírgula também é aceita; no máximo 2 casas)"`
	FormaPagamentoID uuid.UUID  `json:"forma_pagamento_id" doc:"Precisa estar disponível para pagar e receber"`
	Vencimento       string     `json:"vencimento,omitempty" required:"false" doc:"Data em que a transferência aconteceu (AAAA-MM-DD). Vazio: hoje"`
	Competencia      string     `json:"competencia,omitempty" required:"false" doc:"Mês a que o valor se refere nos relatórios. Vazio: hoje"`
	Descricao        string     `json:"descricao,omitempty" required:"false" maxLength:"200" doc:"Vazio: Transferência entre contas"`
	Observacao       string     `json:"observacao,omitempty" required:"false" maxLength:"2000" jsonschema:"observação livre (até 2000 caracteres)"`
}

type TransferenciaContas struct {
	ID           uuid.UUID        `json:"id" doc:"Identifica a transferência (compartilhado pelos dois lançamentos)"`
	Descricao    string           `json:"descricao"`
	Data         string           `json:"data"`
	Valor        string           `json:"valor"`
	ContaOrigem  string           `json:"conta_origem"`
	ContaDestino string           `json:"conta_destino"`
	Saida        LancamentoResumo `json:"saida" doc:"Despesa já quitada na conta de origem"`
	Entrada      LancamentoResumo `json:"entrada" doc:"Receita já quitada na conta de destino"`
}

type PaginaTransferencias struct {
	Items   []TransferenciaContas `json:"items"`
	Total   int                   `json:"total"`
	Page    int                   `json:"page"`
	PerPage int                   `json:"per_page"`
}

// planoPadrao acha uma conta de fábrica do plano pelo código (Ajuste de caixa: 1.5.2 e 2.3.1).
func planoPadrao(ctx context.Context, tx pgx.Tx, codigo string) (uuid.UUID, error) {
	var id uuid.UUID
	err := tx.QueryRow(ctx, `SELECT id FROM plano_contas WHERE codigo = $1 AND nivel = 3`, codigo).Scan(&id)
	if err == pgx.ErrNoRows {
		return id, apperr.InvalidMsg("A conta " + codigo + " do plano de contas não existe; informe o plano da transferência.")
	}
	return id, err
}

// Transferir move dinheiro entre duas contas bancárias: gera uma despesa na origem e uma receita no destino, já quitadas.
func (s *Service) Transferir(ctx context.Context, in TransferenciaContasInput) (TransferenciaContas, error) {
	for _, t := range []string{Pagar, Receber} {
		if err := perms.Require(ctx, permLanc(t, "criar")); err != nil {
			return TransferenciaContas{}, err
		}
	}
	if err := perms.Require(ctx, "financeiro.baixar"); err != nil {
		return TransferenciaContas{}, err
	}
	var out TransferenciaContas
	err := idempotencia.Tx(ctx, s.db, &out, func(tx pgx.Tx) error {
		f := apperr.Fields{}
		if in.ContaOrigemID == in.ContaDestinoID {
			f.Add("conta_destino_id", "A conta de destino precisa ser diferente da de origem.")
		}
		desc := strings.TrimSpace(in.Descricao)
		if desc == "" {
			desc = "Transferência entre contas"
		}
		venc := br.HojeData().Format("2006-01-02")
		if strings.TrimSpace(in.Vencimento) != "" {
			venc = in.Vencimento
		}
		planoO, planoD := in.PlanoOrigemID, in.PlanoDestinoID
		var err error
		if planoO == nil {
			id, e := planoPadrao(ctx, tx, "1.5.2")
			if e != nil {
				return e
			}
			planoO = &id
		}
		if planoD == nil {
			id, e := planoPadrao(ctx, tx, "2.3.1")
			if e != nil {
				return e
			}
			planoD = &id
		}
		lado := func(tipo string, conta uuid.UUID, plano *uuid.UUID, centro, pessoa *uuid.UUID, sufixo string) (dados, error) {
			ff := apperr.Fields{}
			d, err := s.validarDados(ctx, tx, tipo, LancamentoInput{Descricao: desc, Competencia: in.Competencia, Vencimento: venc, Valor: in.Valor, PessoaID: pessoa, PlanoContaID: plano,
				CentroCustoID: centro, FormaPagamentoID: in.FormaPagamentoID, ContaBancariaID: conta, Observacao: in.Observacao}, ff)
			for k, v := range ff {
				f.Add(sufixo+k, v)
			}
			return d, err
		}
		dO, err := lado(Pagar, in.ContaOrigemID, planoO, in.CentroOrigemID, in.PessoaOrigemID, "")
		if err != nil {
			return err
		}
		dD, err := lado(Receber, in.ContaDestinoID, planoD, in.CentroDestinoID, in.PessoaDestinoID, "destino_")
		if err != nil {
			return err
		}
		if err := f.Err(); err != nil {
			return err
		}
		sit, err := situacaoPendente(ctx, tx)
		if err != nil {
			return err
		}
		if err := travarSaldos(ctx, tx, in.ContaOrigemID, in.ContaDestinoID); err != nil {
			return err
		}
		tid := uuid.Must(uuid.NewV7())
		loja := authctx.Atual(ctx).LojaID
		ids := map[string]uuid.UUID{}
		// A saída (pagar) é gravada e baixada sempre antes da entrada (receber): duas transferências ao mesmo tempo seguram os locks na mesma
		// ordem e não se travam (ROB-78; o `range` sobre `map` sorteava a ordem).
		for _, perna := range []struct {
			tipo string
			d    dados
		}{{Pagar, dO}, {Receber, dD}} {
			tipo, d := perna.tipo, perna.d
			id, numero, err := inserir(ctx, tx, novoLancamento{tipo: tipo, loja: loja, d: d, valor: d.valor, vencimento: d.vencimento, parcela: 1, parcelas: 1,
				origem: "transferencia", transferenciaID: &tid, situacao: sit})
			if err != nil {
				return err
			}
			x, err := carregar(ctx, tx, "", id, true)
			if err != nil {
				return err
			}
			if _, err := registrarBaixa(ctx, tx, x, valoresBaixa{data: d.vencimento, valor: x.saldo()}); err != nil {
				return err
			}
			if err := audit.Log(ctx, tx, "lancamento", id, "criado", map[string]any{"numero": numero, "transferencia": tid}); err != nil {
				return err
			}
			ids[tipo] = id
		}
		out, err = montarTransferencia(ctx, tx, tid)
		return err
	})
	return out, err
}

func montarTransferencia(ctx context.Context, tx pgx.Tx, tid uuid.UUID) (TransferenciaContas, error) {
	rows, err := tx.Query(ctx, lancSelect()+` WHERE l.transferencia_id = $1 AND l.deleted_at IS NULL`, tid)
	if err != nil {
		return TransferenciaContas{}, err
	}
	ls, err := pgx.CollectRows(rows, lerLinha)
	if err != nil {
		return TransferenciaContas{}, err
	}
	out := TransferenciaContas{ID: tid}
	for _, x := range ls {
		if x.Tipo == Pagar {
			out.Saida, out.ContaOrigem = x.resumo(), x.ContaNome
			out.Valor, out.Descricao, out.Data = num.S2(x.total()), x.Descricao, x.Vencimento.Format("2006-01-02")
		} else {
			out.Entrada, out.ContaDestino = x.resumo(), x.ContaNome
		}
	}
	if len(ls) != 2 {
		return out, apperr.NotFound("Transferência")
	}
	return out, nil
}

func (s *Service) ListarTransferencias(ctx context.Context, page, per int) (PaginaTransferencias, error) {
	if err := perms.Require(ctx, permLanc(Pagar, "ver")+"|"+permLanc(Receber, "ver")); err != nil {
		return PaginaTransferencias{}, err
	}
	j := s.db.Janela(ctx, page, per, 200)
	page, per = j.Page, j.Per
	out := PaginaTransferencias{Items: []TransferenciaContas{}, Page: page, PerPage: per}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		loja := authctx.Atual(ctx).LojaID
		if err := tx.QueryRow(ctx, `SELECT count(*)::int FROM lancamentos WHERE tipo = 'pagar' AND transferencia_id IS NOT NULL AND deleted_at IS NULL AND loja_id = $1`, loja).Scan(&out.Total); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT transferencia_id FROM lancamentos WHERE tipo = 'pagar' AND transferencia_id IS NOT NULL AND deleted_at IS NULL AND loja_id = $1
			ORDER BY vencimento DESC, numero DESC`+j.SQL(), loja)
		if err != nil {
			return err
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
		if err != nil {
			return err
		}
		for _, id := range ids {
			t, err := montarTransferencia(ctx, tx, id)
			if err != nil {
				return err
			}
			out.Items = append(out.Items, t)
		}
		return nil
	})
	return out, err
}

// ExcluirTransferencia desfaz os dois lançamentos (as baixas são estornadas e o dinheiro volta às contas).
func (s *Service) ExcluirTransferencia(ctx context.Context, tid uuid.UUID) error {
	for _, t := range []string{Pagar, Receber} {
		if err := perms.Require(ctx, permLanc(t, "excluir")); err != nil {
			return err
		}
	}
	if err := perms.Require(ctx, "financeiro.baixar"); err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id FROM lancamentos WHERE transferencia_id = $1 AND deleted_at IS NULL FOR UPDATE`, tid)
		if err != nil {
			return err
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
		if err != nil {
			return err
		}
		if len(ids) == 0 {
			return apperr.NotFound("Transferência")
		}
		rows, err = tx.Query(ctx, `SELECT DISTINCT conta_id FROM lancamento_baixas WHERE lancamento_id = ANY($1) AND estornada_em IS NULL AND conta_id IS NOT NULL`, ids)
		if err != nil {
			return err
		}
		contas, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
		if err != nil {
			return err
		}
		if err := travarSaldos(ctx, tx, contas...); err != nil {
			return err
		}
		for _, id := range ids {
			x, err := carregar(ctx, tx, "", id, false) // confere a loja do lançamento
			if err != nil {
				return err
			}
			if err := conferirFechamento(ctx, tx, x.Competencia); err != nil { // OE-01: apagar também mexe no período fechado
				return err
			}
			if err := conferirBaixas(ctx, tx, id, nil); err != nil { // as baixas que serão estornadas também
				return err
			}
		}
		for _, id := range ids {
			if err := estornarBaixasDoLancamento(ctx, tx, id); err != nil {
				return err
			}
			if err := recalcular(ctx, tx, id); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE lancamentos SET deleted_at = now() WHERE id = $1`, id); err != nil {
				return err
			}
			if err := audit.Log(ctx, tx, "lancamento", id, "excluido", map[string]any{"transferencia": tid}); err != nil {
				return err
			}
		}
		return nil
	})
}

// travarSaldos (D-10) trava as linhas de saldo_conta das contas, SEMPRE em ordem de id, antes de uma operação que mexe em mais de
// uma conta em instruções separadas (transferência e o desfazer dela). Sem isso, duas transferências em sentidos opostos
// (A para B e B para A) travariam uma na outra: cada gatilho de baixa atualiza uma linha de saldo_conta e segura até o commit.
// Dentro de uma instrução o gatilho já aplica as diferenças ordenadas por conta.
func travarSaldos(ctx context.Context, tx pgx.Tx, contas ...uuid.UUID) error {
	if _, err := tx.Exec(ctx, `INSERT INTO saldo_conta (tenant_id, conta_id) SELECT app_tenant(), c.id FROM contas_bancarias c WHERE c.id = ANY($1) ORDER BY c.id ON CONFLICT (conta_id) DO NOTHING`, contas); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `SELECT 1 FROM saldo_conta WHERE conta_id = ANY($1) ORDER BY conta_id FOR UPDATE`, contas)
	return err
}
