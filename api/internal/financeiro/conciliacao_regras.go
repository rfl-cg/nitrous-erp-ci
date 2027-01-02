package financeiro

import (
	"context"
	"maps"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/edicao"
	"nitrous/api/internal/platform/idempotencia"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
)

// OE-14: regras salvas da conciliação. Uma regra olha a linha do extrato (texto da descrição, faixa de valor, sentido,
// conta) e propõe o que fazer: criar o lançamento já baixado ("TARIFA → despesa bancária") ou baixar um lançamento em
// aberto de valor igual, com tolerância. As regras valem na ordem: a primeira que casa com a linha. As quatro regras da
// conta bancária (CPF/CNPJ, exata, aproximada, descrição) continuam como estavam: só entram nas linhas que nenhuma
// regra salva resolveu.

const (
	propostaRegra      = "regra"
	propostaSugestao   = "sugestao"
	propostaTolerancia = "tolerancia"
)

// ---------- Tipos ----------

type RegraConciliacao struct {
	ID                  uuid.UUID  `json:"id"`
	ContaID             *uuid.UUID `json:"conta_id" doc:"Vazio: vale para todas as contas bancárias"`
	ContaNome           string     `json:"conta_nome"`
	Nome                string     `json:"nome"`
	Ordem               int        `json:"ordem" doc:"A primeira regra ativa que casa com a linha vale"`
	Ativa               bool       `json:"ativa"`
	Texto               string     `json:"texto" doc:"A descrição do banco contém este texto (sem diferenciar maiúsculas e acentos; não é expressão regular). Vazio: qualquer descrição"`
	Sentido             string     `json:"sentido" enum:"entrada,saida,ambos"`
	ValorMin            string     `json:"valor_min" doc:"Valor mínimo da linha (sem o sinal + ou −). Vazio: sem mínimo"`
	ValorMax            string     `json:"valor_max" doc:"Valor máximo da linha (sem o sinal + ou −). Vazio: sem máximo"`
	Tolerancia          string     `json:"tolerancia" doc:"Diferença aceita entre o valor do banco e o saldo do lançamento em aberto (só na ação baixar)"`
	Acao                string     `json:"acao" enum:"criar,baixar" doc:"criar = cria o lançamento da linha já baixado; baixar = baixa o lançamento em aberto de valor igual (dentro da tolerância)"`
	PlanoContaID        *uuid.UUID `json:"plano_conta_id"`
	PlanoContaNome      string     `json:"plano_conta_nome"`
	CentroCustoID       *uuid.UUID `json:"centro_custo_id"`
	CentroCustoNome     string     `json:"centro_custo_nome"`
	FormaPagamentoID    *uuid.UUID `json:"forma_pagamento_id"`
	FormaPagamentoNome  string     `json:"forma_pagamento_nome"`
	PessoaID            *uuid.UUID `json:"pessoa_id"`
	PessoaNome          string     `json:"pessoa_nome"`
	DescricaoLancamento string     `json:"descricao_lancamento" doc:"Descrição do lançamento criado. Vazio: o texto do banco"`
	Automatica          bool       `json:"automatica" doc:"Aplica automaticamente na importação do extrato. Desativada: apenas propõe e o usuário aceita"`
	Usos                int        `json:"usos" doc:"Linhas conciliadas por esta regra"`
	CriadaEm            time.Time  `json:"criada_em"`
	AtualizadoEm        time.Time  `json:"atualizado_em"`
}

type RegraConciliacaoInput struct {
	edicao.Precondicao
	Nome                string     `json:"nome" minLength:"1" maxLength:"80"`
	ContaID             *uuid.UUID `json:"conta_id,omitempty" required:"false" doc:"Vazio: todas as contas"`
	Ativa               *bool      `json:"ativa,omitempty" required:"false" doc:"Padrão: ativa"`
	Texto               string     `json:"texto,omitempty" required:"false" maxLength:"100" doc:"A descrição do banco contém este texto"`
	Sentido             string     `json:"sentido,omitempty" required:"false" enum:"entrada,saida,ambos," doc:"Padrão: ambos (a ação criar exige entrada ou saída)"`
	ValorMin            string     `json:"valor_min,omitempty" required:"false"`
	ValorMax            string     `json:"valor_max,omitempty" required:"false"`
	Tolerancia          string     `json:"tolerancia,omitempty" required:"false" doc:"Padrão: 0,00"`
	Acao                string     `json:"acao" enum:"criar,baixar"`
	PlanoContaID        *uuid.UUID `json:"plano_conta_id,omitempty" required:"false" doc:"Obrigatório na ação criar"`
	CentroCustoID       *uuid.UUID `json:"centro_custo_id,omitempty" required:"false"`
	FormaPagamentoID    *uuid.UUID `json:"forma_pagamento_id,omitempty" required:"false" doc:"Obrigatório na ação criar"`
	PessoaID            *uuid.UUID `json:"pessoa_id,omitempty" required:"false"`
	DescricaoLancamento string     `json:"descricao_lancamento,omitempty" required:"false" maxLength:"200"`
	Automatica          bool       `json:"automatica,omitempty" required:"false"`
}

type OrdenarRegrasInput struct {
	IDs []uuid.UUID `json:"ids" minItems:"1" maxItems:"200" doc:"Todas as regras, na ordem de aplicação"`
}

// PropostaConciliacao é o que o sistema faria com uma linha pendente. É o que o lote aceita.
type PropostaConciliacao struct {
	Origem         string                `json:"origem" enum:"regra,sugestao,tolerancia,cartao" doc:"regra = regra salva; sugestao = uma das regras da conta; tolerancia = regra salva que coube na tolerância; cartao = repasse da adquirente de cartão (CON-01)"`
	Acao           string                `json:"acao" enum:"baixar,criar,cartao" doc:"cartao = baixa as contas a receber das parcelas do repasse, com a taxa como despesa"`
	Pontos         int                   `json:"pontos" doc:"Confiança, de 0 a 100"`
	RegraID        *uuid.UUID            `json:"regra_id"`
	RegraNome      string                `json:"regra_nome"`
	Automatica     bool                  `json:"automatica"`
	Candidato      *CandidatoConciliacao `json:"candidato" doc:"Lançamento (ou baixa) com que a linha casa; vazio na ação criar"`
	Diferenca      string                `json:"diferenca" doc:"Saldo do lançamento menos o valor do banco, quando a tolerância cobriu a diferença"`
	PlanoContaNome string                `json:"plano_conta_nome" doc:"Categoria do lançamento que seria criado"`

	regra *regraRow
	unica bool
	// CON-01: repasse da adquirente (cartao_pagamentos) que esta proposta concilia, e o texto do destino.
	cartaoID      uuid.UUID
	cartaoDestino string
}

// ---------- Leitura e escrita das regras ----------

type regraRow struct {
	RegraConciliacao
	min, max, tol  decimal.Decimal
	temMin, temMax bool
	textoNorm      string
}

const regraSelect = `SELECT r.id, r.conta_id, coalesce(cb.nome, ''), r.nome, r.ordem, r.ativa, r.texto, r.sentido, r.valor_min, r.valor_max, r.tolerancia, r.acao,
		r.plano_conta_id, coalesce(pc.nome, ''), r.centro_custo_id, coalesce(cc.nome, ''), r.forma_pagamento_id, coalesce(fp.nome, ''), r.pessoa_id, coalesce(p.nome, ''),
		r.descricao_lanc, r.automatica, (SELECT count(*) FROM extrato_linhas x WHERE x.regra_id = r.id AND x.situacao = 'conciliada')::int, r.created_at, r.updated_at
	FROM conciliacao_regras r
	LEFT JOIN contas_bancarias cb ON cb.id = r.conta_id
	LEFT JOIN plano_contas pc ON pc.id = r.plano_conta_id
	LEFT JOIN centros_custo cc ON cc.id = r.centro_custo_id
	LEFT JOIN formas_pagamento fp ON fp.id = r.forma_pagamento_id
	LEFT JOIN pessoas p ON p.id = r.pessoa_id`

func lerRegra(r pgx.CollectableRow) (regraRow, error) {
	var x regraRow
	var vmin, vmax *decimal.Decimal
	var tol decimal.Decimal
	err := r.Scan(&x.ID, &x.ContaID, &x.ContaNome, &x.Nome, &x.Ordem, &x.Ativa, &x.Texto, &x.Sentido, &vmin, &vmax, &tol, &x.Acao,
		&x.PlanoContaID, &x.PlanoContaNome, &x.CentroCustoID, &x.CentroCustoNome, &x.FormaPagamentoID, &x.FormaPagamentoNome, &x.PessoaID, &x.PessoaNome,
		&x.DescricaoLancamento, &x.Automatica, &x.Usos, &x.CriadaEm, &x.AtualizadoEm)
	if vmin != nil {
		x.min, x.temMin, x.ValorMin = *vmin, true, num.S2(*vmin)
	}
	if vmax != nil {
		x.max, x.temMax, x.ValorMax = *vmax, true, num.S2(*vmax)
	}
	x.tol, x.Tolerancia = tol, num.S2(tol)
	x.textoNorm = br.NormalizeSep(x.Texto)
	return x, err
}

// casa diz se a linha passa nas condições da regra (a conta já foi conferida por quem carregou a regra).
func (r *regraRow) casa(l *ExtratoLinhaBancaria) bool {
	abs := l.valor.Abs()
	switch r.Sentido {
	case "entrada":
		if !l.valor.IsPositive() {
			return false
		}
	case "saida":
		if l.valor.IsPositive() {
			return false
		}
	}
	if r.temMin && abs.LessThan(r.min) || r.temMax && abs.GreaterThan(r.max) {
		return false
	}
	return r.textoNorm == "" || strings.Contains(br.NormalizeSep(l.Descricao), r.textoNorm)
}

// regrasDaConta carrega as regras ativas que valem para a conta, na ordem de prioridade.
func regrasDaConta(ctx context.Context, tx pgx.Tx, contaID uuid.UUID) ([]*regraRow, error) {
	rows, err := tx.Query(ctx, regraSelect+` WHERE r.deleted_at IS NULL AND r.ativa AND (r.conta_id IS NULL OR r.conta_id = $1) ORDER BY r.ordem, r.created_at, r.id`, contaID)
	if err != nil {
		return nil, err
	}
	lista, err := pgx.CollectRows(rows, lerRegra)
	if err != nil {
		return nil, err
	}
	out := make([]*regraRow, len(lista))
	for i := range lista {
		out[i] = &lista[i]
	}
	return out, nil
}

func (s *Service) ListarRegrasConciliacao(ctx context.Context, contaID string) ([]RegraConciliacao, error) {
	if err := perms.Require(ctx, permVerExtrato); err != nil {
		return nil, err
	}
	out := []RegraConciliacao{}
	f := apperr.Fields{}
	conta, temConta := db.IDFiltro(f, "conta_id", contaID)
	if err := f.Err(); err != nil {
		return nil, err
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		c := &db.Condicoes{}
		where := "r.deleted_at IS NULL"
		if temConta {
			c.ComArgs(conta)
			where += " AND (r.conta_id IS NULL OR r.conta_id = $1)"
		}
		// quem tem acesso a só algumas lojas só vê as regras de contas disponíveis nelas (e as de todas as contas)
		if permitidas, restrito, err := perms.Restrito(ctx, tx); err != nil {
			return err
		} else if restrito {
			where += " AND (r.conta_id IS NULL OR EXISTS (SELECT 1 FROM conta_bancaria_lojas cl WHERE cl.conta_id = r.conta_id AND cl.loja_id = ANY(" + c.Param(permitidas) + ")))"
		}
		// x:ok sql: where/cond montado só com fragmentos literais e placeholders $n (valores em args)
		rows, err := tx.Query(ctx, regraSelect+` WHERE `+where+` ORDER BY r.ordem, r.created_at, r.id`, c.Args...)
		if err != nil {
			return err
		}
		lista, err := pgx.CollectRows(rows, lerRegra)
		for _, r := range lista {
			out = append(out, r.RegraConciliacao)
		}
		return err
	})
	return out, err
}

func obterRegra(ctx context.Context, tx pgx.Tx, id uuid.UUID) (regraRow, error) {
	rows, err := tx.Query(ctx, regraSelect+` WHERE r.id = $1 AND r.deleted_at IS NULL`, id)
	if err != nil {
		return regraRow{}, err
	}
	r, err := pgx.CollectExactlyOneRow(rows, lerRegra)
	if err == pgx.ErrNoRows {
		return r, apperr.NotFound("Regra de conciliação")
	}
	if err != nil {
		return r, err
	}
	if r.ContaID != nil {
		if _, err := obterConta(ctx, tx, *r.ContaID); err != nil { // loja sem acesso à conta da regra: 403
			return r, err
		}
	}
	return r, nil
}

// validarRegra confere o cadastro e devolve os valores prontos para gravar.
func validarRegra(ctx context.Context, tx pgx.Tx, in RegraConciliacaoInput) (RegraConciliacaoInput, *decimal.Decimal, *decimal.Decimal, decimal.Decimal, error) {
	f := apperr.Fields{}
	in.Nome = strings.TrimSpace(in.Nome)
	in.Texto = strings.TrimSpace(in.Texto)
	in.DescricaoLancamento = strings.TrimSpace(in.DescricaoLancamento)
	if in.Nome == "" {
		f.Add("nome", "Dê um nome à regra.")
	}
	if in.Sentido == "" {
		in.Sentido = "ambos"
	}
	var vmin, vmax *decimal.Decimal
	if strings.TrimSpace(in.ValorMin) != "" {
		d := num.Moeda(f, "valor_min", in.ValorMin)
		if d.IsNegative() {
			f.Add("valor_min", "Informe o valor sem o sinal + ou −.")
		}
		vmin = &d
	}
	if strings.TrimSpace(in.ValorMax) != "" {
		d := num.Moeda(f, "valor_max", in.ValorMax)
		if d.IsNegative() {
			f.Add("valor_max", "Informe o valor sem o sinal + ou −.")
		}
		vmax = &d
	}
	if vmin != nil && vmax != nil && vmin.GreaterThan(*vmax) {
		f.Add("valor_max", "O valor máximo não pode ser menor que o mínimo.")
	}
	tol := num.Moeda(f, "tolerancia", in.Tolerancia)
	if tol.IsNegative() {
		f.Add("tolerancia", "A tolerância não pode ser negativa.")
	}
	if in.Texto == "" && vmin == nil && vmax == nil {
		f.Add("texto", "Informe o texto da descrição ou uma faixa de valor: uma regra sem condição casaria com tudo.")
	}
	switch in.Acao {
	case "criar":
		if in.PlanoContaID == nil {
			f.Add("plano_conta_id", "Escolha a categoria do lançamento.")
		}
		if in.FormaPagamentoID == nil {
			f.Add("forma_pagamento_id", "Escolha a forma de pagamento.")
		}
		if in.Sentido == "ambos" {
			f.Add("sentido", "Escolha entrada ou saída: a categoria de uma despesa não serve para uma receita.")
		}
	case "baixar":
	default:
		f.Add("acao", "Escolha criar o lançamento ou baixar um lançamento em aberto.")
	}
	if len(f) > 0 {
		return in, nil, nil, tol, f.Err()
	}
	if in.ContaID != nil {
		if err := confere(ctx, tx, f, "conta_id", "contas", *in.ContaID); err != nil {
			return in, nil, nil, tol, err
		}
		if len(f) == 0 {
			if _, err := obterConta(ctx, tx, *in.ContaID); err != nil {
				return in, nil, nil, tol, err
			}
		}
	}
	for _, c := range []struct {
		campo, tipo string
		id          *uuid.UUID
	}{{"plano_conta_id", "planos", in.PlanoContaID}, {"centro_custo_id", "centros", in.CentroCustoID}, {"forma_pagamento_id", "formas", in.FormaPagamentoID}, {"pessoa_id", "pessoas", in.PessoaID}} {
		if c.id != nil {
			if err := confere(ctx, tx, f, c.campo, c.tipo, *c.id); err != nil {
				return in, nil, nil, tol, err
			}
		}
	}
	return in, vmin, vmax, tol, f.Err()
}

func (s *Service) CriarRegraConciliacao(ctx context.Context, in RegraConciliacaoInput) (RegraConciliacao, error) {
	if err := exigirExtrato(ctx); err != nil {
		return RegraConciliacao{}, err
	}
	var out RegraConciliacao
	err := idempotencia.Tx(ctx, s.db, &out, func(tx pgx.Tx) error {
		in, vmin, vmax, tol, err := validarRegra(ctx, tx, in)
		if err != nil {
			return err
		}
		ativa := in.Ativa == nil || *in.Ativa
		id := uuid.Must(uuid.NewV7())
		var criador *uuid.UUID
		if a := authctx.Atual(ctx).AtorID(); a != uuid.Nil {
			criador = &a
		}
		if _, err := tx.Exec(ctx, `INSERT INTO conciliacao_regras (id, tenant_id, conta_id, nome, ordem, ativa, texto, sentido, valor_min, valor_max, tolerancia, acao,
				plano_conta_id, centro_custo_id, forma_pagamento_id, pessoa_id, descricao_lanc, automatica, created_by)
			VALUES ($1, app_tenant(), $2, $3, (SELECT coalesce(max(ordem), 0) + 1 FROM conciliacao_regras WHERE deleted_at IS NULL), $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17)`,
			id, in.ContaID, in.Nome, ativa, in.Texto, in.Sentido, vmin, vmax, tol, in.Acao, in.PlanoContaID, in.CentroCustoID, in.FormaPagamentoID, in.PessoaID, in.DescricaoLancamento, in.Automatica, criador); err != nil {
			return err
		}
		r, err := obterRegra(ctx, tx, id)
		if err != nil {
			return err
		}
		out = r.RegraConciliacao
		return audit.Log(ctx, tx, "conciliacao_regra", id, "criada", map[string]any{"nome": in.Nome, "acao": in.Acao, "texto": in.Texto, "automatica": in.Automatica})
	})
	return out, err
}

func (s *Service) AtualizarRegraConciliacao(ctx context.Context, id uuid.UUID, in RegraConciliacaoInput) (RegraConciliacao, error) {
	if err := exigirExtrato(ctx); err != nil {
		return RegraConciliacao{}, err
	}
	var out RegraConciliacao
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		atual, err := obterRegra(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := edicao.ConferirLinha(ctx, tx, in.Versao, "Regra de conciliação", `SELECT updated_at FROM conciliacao_regras WHERE id = $1 AND deleted_at IS NULL FOR UPDATE`, id); err != nil {
			return err
		}
		in, vmin, vmax, tol, err := validarRegra(ctx, tx, in)
		if err != nil {
			return err
		}
		ativa := atual.Ativa
		if in.Ativa != nil {
			ativa = *in.Ativa
		}
		if _, err := tx.Exec(ctx, `UPDATE conciliacao_regras SET conta_id = $2, nome = $3, ativa = $4, texto = $5, sentido = $6, valor_min = $7, valor_max = $8, tolerancia = $9, acao = $10,
				plano_conta_id = $11, centro_custo_id = $12, forma_pagamento_id = $13, pessoa_id = $14, descricao_lanc = $15, automatica = $16, updated_at = now() WHERE id = $1`,
			id, in.ContaID, in.Nome, ativa, in.Texto, in.Sentido, vmin, vmax, tol, in.Acao, in.PlanoContaID, in.CentroCustoID, in.FormaPagamentoID, in.PessoaID, in.DescricaoLancamento, in.Automatica); err != nil {
			return err
		}
		r, err := obterRegra(ctx, tx, id)
		if err != nil {
			return err
		}
		out = r.RegraConciliacao
		return audit.Log(ctx, tx, "conciliacao_regra", id, "alterada", map[string]any{"nome": in.Nome, "ativa": ativa, "automatica": in.Automatica})
	})
	return out, err
}

// ExcluirRegraConciliacao tira a regra de uso. As linhas que ela resolveu continuam mostrando o nome dela.
func (s *Service) ExcluirRegraConciliacao(ctx context.Context, id uuid.UUID) error {
	if err := exigirExtrato(ctx); err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		r, err := obterRegra(ctx, tx, id)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE conciliacao_regras SET deleted_at = now(), ativa = false WHERE id = $1`, id); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "conciliacao_regra", id, "excluida", map[string]any{"nome": r.Nome})
	})
}

// OrdenarRegrasConciliacao define a ordem de prioridade: a lista traz todas as regras visíveis, na ordem desejada.
func (s *Service) OrdenarRegrasConciliacao(ctx context.Context, in OrdenarRegrasInput) ([]RegraConciliacao, error) {
	if err := exigirExtrato(ctx); err != nil {
		return nil, err
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) (err error) {
		retrato, err := audit.Retratar(ctx, tx, `SELECT id, row_number() OVER (ORDER BY ordem, id) AS posicao FROM conciliacao_regras`)
		if err != nil {
			return err
		}
		defer func() {
			if err == nil && retrato.Mudou(ctx, &err) {
				err = audit.Log(ctx, tx, "conciliacao_regra", authctx.Atual(ctx).TenantID, "reordenadas", map[string]any{"quantidade": len(in.IDs)})
			}
		}()
		vistos := map[uuid.UUID]bool{}
		for _, id := range in.IDs {
			if vistos[id] {
				return apperr.Invalid(map[string]string{"ids": "Há uma regra repetida na lista."})
			}
			vistos[id] = true
			if _, err := obterRegra(ctx, tx, id); err != nil {
				return err
			}
		}
		// Não usa edicao.Reordenar (DUP-176): a lista de regras não tem precondição de versão nem trava consultiva.
		for i, id := range in.IDs {
			if _, err := tx.Exec(ctx, `UPDATE conciliacao_regras SET ordem = $2, updated_at = now() WHERE id = $1`, id, i+1); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.ListarRegrasConciliacao(ctx, "")
}

// ---------- Propostas ----------

// candidatosDasJanelas lista, numa consulta só por tipo, os lançamentos em aberto (e as baixas já dadas, que só valem com valor
// exato) do tipo e das lojas da conta cujo valor cai em alguma das janelas [alvo - tol, alvo + tol] das linhas. O casamento fino
// de cada linha com cada regra é feito em memória (naTolerancia), em vez de uma consulta por linha e regra.
func candidatosDasJanelas(ctx context.Context, tx pgx.Tx, conta ContaBancaria, lojas []uuid.UUID, tipo string, lo, hi []string) ([]candRaw, error) {
	rows, err := tx.Query(ctx, candSQL()+` WHERE EXISTS (SELECT 1 FROM unnest($4::text[], $5::text[]) j(lo, hi) WHERE c.valor_cmp BETWEEN j.lo::numeric AND j.hi::numeric)`,
		tipo, lojas, conta.ID, lo, hi)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, lerCand)
}

// naTolerancia filtra os candidatos cujo valor difere do da linha em no máximo tol (ligar a uma baixa que já existe só vale com o
// valor exato). Devolve uma lista nova: a entrada é compartilhada entre as linhas.
func naTolerancia(cands []candRaw, alvo, tol decimal.Decimal) []candRaw {
	lo, hi := alvo.Sub(tol), alvo.Add(tol)
	var out []candRaw
	for _, k := range cands {
		if k.valorCmp.LessThan(lo) || k.valorCmp.GreaterThan(hi) {
			continue
		}
		if k.BaixaID != nil && !k.valorCmp.Equal(alvo) {
			continue
		}
		out = append(out, k)
	}
	return out
}

// propor calcula a proposta de cada linha pendente: primeiro as regras salvas, na ordem; nas linhas que sobrarem, as regras da conta.
// Cada lançamento (ou baixa) é proposto para uma linha só. Preenche Proposta (e Sugestao, nas linhas das regras da conta).
func (s *Service) propor(ctx context.Context, tx pgx.Tx, conta ContaBancaria, pend []*ExtratoLinhaBancaria) error {
	if len(pend) == 0 {
		return nil
	}
	regras, err := regrasDaConta(ctx, tx, conta.ID)
	if err != nil {
		return err
	}
	usados := map[string]bool{}
	// candidatos buscados uma vez por chamada (um por tipo), pelas janelas de valor de todas as linhas × regras "baixar"
	type janelas struct{ lo, hi []string }
	porTipo := map[string]*janelas{}
	for _, l := range pend {
		for _, r := range regras {
			if !r.casa(l) {
				continue
			}
			if r.Acao == "criar" {
				break
			}
			t, alvo := tipoDaLinha(l.valor), l.valor.Abs()
			if porTipo[t] == nil {
				porTipo[t] = &janelas{}
			}
			porTipo[t].lo, porTipo[t].hi = append(porTipo[t].lo, alvo.Sub(r.tol).String()), append(porTipo[t].hi, alvo.Add(r.tol).String())
		}
	}
	candidatos := map[string][]candRaw{}
	if len(porTipo) > 0 {
		lojas, err := lojasDaConta(ctx, tx, conta.ID)
		if err != nil {
			return err
		}
		for _, t := range slices.Sorted(maps.Keys(porTipo)) { // ordem fixa: o erro é sempre o do menor tipo (ROB-79)
			j := porTipo[t]
			if candidatos[t], err = candidatosDasJanelas(ctx, tx, conta, lojas, t, j.lo, j.hi); err != nil {
				return err
			}
		}
	}
	var restantes []*ExtratoLinhaBancaria
	for _, l := range pend {
		var achou *PropostaConciliacao
		for _, r := range regras {
			if !r.casa(l) {
				continue
			}
			if r.Acao == "criar" {
				achou = &PropostaConciliacao{Origem: propostaRegra, Acao: "criar", Pontos: 98, RegraID: &r.ID, RegraNome: r.Nome, Automatica: r.Automatica, PlanoContaNome: r.PlanoContaNome, regra: r, unica: true}
				break
			}
			cands := naTolerancia(candidatos[tipoDaLinha(l.valor)], l.valor.Abs(), r.tol)
			var livres []candRaw
			for _, k := range cands {
				if !usados[chaveCand(k.CandidatoConciliacao)] {
					livres = append(livres, k)
				}
			}
			if len(livres) == 0 {
				continue
			}
			sort.SliceStable(livres, func(a, b int) bool {
				x, y := livres[a], livres[b]
				dx, dy := x.valorCmp.Sub(l.valor.Abs()).Abs(), y.valorCmp.Sub(l.valor.Abs()).Abs()
				if c := dx.Cmp(dy); c != 0 {
					return c < 0
				}
				hx, hy := l.data.Sub(x.dataRef).Abs(), l.data.Sub(y.dataRef).Abs()
				if hx != hy {
					return hx < hy
				}
				return x.Numero < y.Numero
			})
			melhor := livres[0]
			dif := melhor.valorCmp.Sub(l.valor.Abs())
			c := melhor.CandidatoConciliacao
			c.Regra, c.Pontos = "", 96
			p := &PropostaConciliacao{Origem: propostaRegra, Acao: "baixar", Pontos: 96, RegraID: &r.ID, RegraNome: r.Nome, Automatica: r.Automatica, Candidato: &c, regra: r, unica: len(livres) == 1}
			if !dif.IsZero() {
				p.Origem, p.Pontos, c.Pontos = propostaTolerancia, 82, 82
				p.Diferenca = num.S2(dif)
			}
			usados[chaveCand(melhor.CandidatoConciliacao)] = true
			achou = p
			break
		}
		if achou != nil {
			l.Proposta = achou
			continue
		}
		restantes = append(restantes, l)
	}
	// CON-01: o que as regras salvas não resolveram e é um repasse de adquirente de cartão
	restantes, err = propostasCartao(ctx, tx, conta.ID, restantes)
	if err != nil {
		return err
	}
	if err := sugerir(ctx, tx, conta, restantes, usados); err != nil {
		return err
	}
	for _, l := range restantes {
		if sg := l.Sugestao; sg != nil {
			l.Proposta = &PropostaConciliacao{Origem: propostaSugestao, Acao: "baixar", Pontos: sg.Pontos, Candidato: sg, unica: true}
		}
	}
	return nil
}

// aplicarProposta executa a proposta numa linha já travada (a mesma ação que a pessoa faria à mão).
func (s *Service) aplicarProposta(ctx context.Context, tx pgx.Tx, extratoID uuid.UUID, l linhaTravada, p *PropostaConciliacao) error {
	switch {
	case p.cartaoID != uuid.Nil:
		return semConfirmarAqui(s.conciliarPagamentoTx(ctx, tx, extratoID, l, p.cartaoID, false)) // MP-04: aceitar propostas não confirma
	case p.Acao == "criar":
		r := p.regra
		in := CriarLancamentoLinhaInput{Descricao: r.DescricaoLancamento, CentroCustoID: r.CentroCustoID, PessoaID: r.PessoaID}
		if r.PlanoContaID != nil {
			in.PlanoContaID = *r.PlanoContaID
		}
		if r.FormaPagamentoID != nil {
			in.FormaPagamentoID = *r.FormaPagamentoID
		}
		return s.criarDaLinhaTx(ctx, tx, extratoID, l, in, "salva", &r.ID)
	case p.Origem == propostaSugestao:
		return s.conciliarTx(ctx, tx, extratoID, l, ConciliarLinhaInput{LancamentoID: p.Candidato.LancamentoID, BaixaID: p.Candidato.BaixaID, Regra: p.Candidato.Regra}, decimal.Zero, nil)
	default:
		regra := "salva"
		if p.Origem == propostaTolerancia {
			regra = "tolerancia"
		}
		return s.conciliarTx(ctx, tx, extratoID, l, ConciliarLinhaInput{LancamentoID: p.Candidato.LancamentoID, BaixaID: p.Candidato.BaixaID, Regra: regra}, p.regra.tol, &p.regra.ID)
	}
}
