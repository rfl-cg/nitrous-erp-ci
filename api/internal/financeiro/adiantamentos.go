package financeiro

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/aprovacao"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/idempotencia"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
)

// FIN-10: adiantamento a fornecedor. O pagamento antecipado sai UMA vez da conta (lançamento a pagar de origem «adiantamento», quitado pela
// mesma baixa do financeiro, em registrarBaixa) e vira crédito do fornecedor. Ao baixar uma conta a pagar do mesmo fornecedor, o crédito
// abate o saldo dela por uma baixa «sem caixa» (sem segunda saída de dinheiro). Estornar o adiantamento só vale enquanto nenhum abatimento
// ativo o usou; estornar a baixa de um abatimento devolve o crédito (devolverAbatimentos, chamado de estornarBaixaTx).

// OrigemAdiantamento é a origem do lançamento que registra a saída de dinheiro do adiantamento.
const OrigemAdiantamento = "adiantamento"

type AdiantamentoInput struct {
	CodigoGerente    string     `json:"codigo_gerente,omitempty" required:"false" writeOnly:"true" doc:"Libera o que excede o seu teto de pagamentos do dia (módulo de permissões ativo)"`
	FornecedorID     uuid.UUID  `json:"fornecedor_id" doc:"Fornecedor que recebe o pagamento antecipado"`
	Valor            string     `json:"valor" doc:"Valor pago, em reais"`
	ContaBancariaID  uuid.UUID  `json:"conta_bancaria_id" doc:"Conta de saída do valor; precisa estar disponível na loja ativa"`
	FormaPagamentoID uuid.UUID  `json:"forma_pagamento_id" doc:"Forma de pagamento usada na saída do dinheiro"`
	Data             string     `json:"data,omitempty" required:"false" doc:"Dia do pagamento (AAAA-MM-DD). Vazio: hoje"`
	PlanoContaID     *uuid.UUID `json:"plano_conta_id,omitempty" required:"false" doc:"Conta de pagamento do plano. Vazio: 1.5.2 Ajuste de caixa (o adiantamento não entra na DRE)"`
	Observacao       string     `json:"observacao,omitempty" required:"false" maxLength:"500" doc:"Observação livre do adiantamento"`
}

type AdiantamentoAbatimento struct {
	ID                  uuid.UUID `json:"id"`
	LancamentoID        uuid.UUID `json:"lancamento_id" doc:"Conta a pagar que o crédito abateu"`
	LancamentoNumero    int64     `json:"lancamento_numero"`
	LancamentoDescricao string    `json:"lancamento_descricao"`
	Valor               string    `json:"valor"`
	Estornado           bool      `json:"estornado" doc:"A baixa do abatimento foi estornada e o crédito voltou ao adiantamento"`
	CriadoEm            time.Time `json:"criado_em"`
}

type Adiantamento struct {
	ID               uuid.UUID                `json:"id"`
	FornecedorID     uuid.UUID                `json:"fornecedor_id"`
	FornecedorNome   string                   `json:"fornecedor_nome"`
	Data             string                   `json:"data"`
	Valor            string                   `json:"valor"`
	Saldo            string                   `json:"saldo" doc:"Crédito que ainda pode abater contas a pagar do fornecedor"`
	Usado            string                   `json:"usado"`
	Situacao         string                   `json:"situacao" enum:"ativo,usado,estornado" doc:"ativo = com saldo; usado = saldo zerado; estornado = valor devolvido à conta"`
	ContaID          uuid.UUID                `json:"conta_id"`
	ContaNome        string                   `json:"conta_nome"`
	LancamentoID     uuid.UUID                `json:"lancamento_id" doc:"Lançamento a pagar que registra a saída do dinheiro"`
	LancamentoNumero int64                    `json:"lancamento_numero"`
	Observacao       string                   `json:"observacao"`
	AtorNome         string                   `json:"ator_nome"`
	CriadoEm         time.Time                `json:"criado_em"`
	Abatimentos      []AdiantamentoAbatimento `json:"abatimentos" doc:"Só na consulta de um adiantamento"`
}

type FiltroAdiantamentos struct {
	FornecedorID string `query:"fornecedor_id" doc:"Só os deste fornecedor"`
	Situacao     string `query:"situacao" enum:"ativo,usado,estornado," doc:"Vazio: todos"`
	Page         int    `query:"page" default:"1" minimum:"1"`
	PerPage      int    `query:"per_page" minimum:"1" maximum:"200"`
}

type PaginaAdiantamentos struct {
	Items      []Adiantamento `json:"items"`
	Total      int            `json:"total"`
	SaldoTotal string         `json:"saldo_total" doc:"Soma do saldo dos adiantamentos ativos filtrados"`
	Page       int            `json:"page"`
	PerPage    int            `json:"per_page"`
}

type SaldoAdiantamentoFornecedor struct {
	FornecedorID  uuid.UUID `json:"fornecedor_id"`
	Saldo         string    `json:"saldo" doc:"Crédito disponível para abater contas a pagar deste fornecedor"`
	Adiantamentos int       `json:"adiantamentos" doc:"Quantos adiantamentos ainda têm saldo"`
}

type AbaterAdiantamentoInput struct {
	Valor          string     `json:"valor,omitempty" required:"false" doc:"Valor a abater da conta. Vazio: o valor máximo possível, o menor entre o saldo da conta e o crédito do fornecedor"`
	AdiantamentoID *uuid.UUID `json:"adiantamento_id,omitempty" required:"false" doc:"Usa só este adiantamento. Vazio: os mais antigos primeiro"`
	Data           string     `json:"data,omitempty" required:"false" doc:"AAAA-MM-DD. Vazio: hoje"`
}

const adiantamentoCols = `a.id, a.fornecedor_id, coalesce(p.razao_social, p.nome, ''), a.data, a.valor, a.saldo, a.estornado_em IS NOT NULL, a.conta_id, c.nome,
	a.lancamento_id, l.numero, coalesce(a.observacao,''), coalesce(a.ator_nome,''), a.created_at`
const adiantamentoFrom = ` FROM adiantamentos_fornecedor a JOIN pessoas p ON p.id = a.fornecedor_id JOIN contas_bancarias c ON c.id = a.conta_id JOIN lancamentos l ON l.id = a.lancamento_id`

func lerAdiantamento(r pgx.Row) (Adiantamento, error) {
	var a Adiantamento
	var data time.Time
	var valor, saldo decimal.Decimal
	var estornado bool
	err := r.Scan(&a.ID, &a.FornecedorID, &a.FornecedorNome, &data, &valor, &saldo, &estornado, &a.ContaID, &a.ContaNome, &a.LancamentoID, &a.LancamentoNumero,
		&a.Observacao, &a.AtorNome, &a.CriadoEm)
	a.Data, a.Valor, a.Saldo, a.Usado = data.Format("2006-01-02"), num.S2(valor), num.S2(saldo), num.S2(valor.Sub(saldo))
	switch {
	case estornado:
		a.Situacao, a.Saldo, a.Usado = "estornado", "0.00", "0.00"
	case saldo.IsZero():
		a.Situacao = "usado"
	default:
		a.Situacao = "ativo"
	}
	a.Abatimentos = []AdiantamentoAbatimento{}
	return a, err
}

func exigirAdiantar(ctx context.Context) error {
	if err := perms.Require(ctx, permLanc(Pagar, "criar")); err != nil {
		return err
	}
	return perms.Require(ctx, "financeiro.baixar")
}

// CriarAdiantamento paga o fornecedor antes da compra: sai o dinheiro da conta e o valor vira crédito dele.
func (s *Service) CriarAdiantamento(ctx context.Context, in AdiantamentoInput) (Adiantamento, error) {
	if err := exigirAdiantar(ctx); err != nil {
		return Adiantamento{}, err
	}
	ctx, err := s.comGerente(ctx, in.CodigoGerente)
	if err != nil {
		return Adiantamento{}, err
	}
	var out Adiantamento
	err = idempotencia.Tx(ctx, s.db, &out, func(tx pgx.Tx) error {
		f := apperr.Fields{}
		if err := confere(ctx, tx, f, "fornecedor_id", "pessoas", in.FornecedorID); err != nil {
			return err
		}
		if f["fornecedor_id"] == "" {
			var papel string
			if err := tx.QueryRow(ctx, `SELECT papel FROM pessoas WHERE id = $1`, in.FornecedorID).Scan(&papel); err != nil {
				return err
			}
			if papel != "fornecedor" {
				f.Add("fornecedor_id", "Escolha um fornecedor.")
			}
		}
		data := lerDataOpcional(f, "data", in.Data)
		plano := in.PlanoContaID
		if plano == nil && len(f) == 0 {
			id, err := planoPadrao(ctx, tx, "1.5.2")
			if err != nil {
				return err
			}
			plano = &id
		}
		d, err := s.validarDados(ctx, tx, Pagar, LancamentoInput{Descricao: "Adiantamento a fornecedor", Competencia: data.Format("2006-01-02"), Vencimento: data.Format("2006-01-02"),
			Valor: in.Valor, PessoaID: &in.FornecedorID, PlanoContaID: plano, FormaPagamentoID: in.FormaPagamentoID, ContaBancariaID: in.ContaBancariaID, Observacao: in.Observacao}, f)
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
		id := uuid.Must(uuid.NewV7())
		lancID, numero, err := inserir(ctx, tx, novoLancamento{tipo: Pagar, loja: authctx.Atual(ctx).LojaID, d: d, valor: d.valor, vencimento: d.vencimento, parcela: 1, parcelas: 1,
			origem: OrigemAdiantamento, origemID: &id, situacao: sit})
		if err != nil {
			return err
		}
		x, err := carregar(ctx, tx, Pagar, lancID, true)
		if err != nil {
			return err
		}
		// A saída de dinheiro é a baixa comum do financeiro: conta, fechamento do período e conciliação enxergam como qualquer pagamento.
		if _, err := registrarBaixa(ctx, tx, x, valoresBaixa{data: d.vencimento, valor: x.saldo(), obs: "Adiantamento a fornecedor"}); err != nil {
			if e, ok := apperr.As(err); ok && e.Code == aprovacao.CodigoNecessaria {
				// A aprovação de pagamento é por documento e o adiantamento ainda não existe: acima da alçada, vira conta a pagar comum.
				return apperr.Conflict("Este adiantamento está acima da alçada de pagamento da empresa. Lance uma conta a pagar normal, solicite a aprovação do pagamento e baixe depois.")
			}
			return err
		}
		p := authctx.Atual(ctx)
		var criador *uuid.UUID
		if a := p.AtorID(); a != uuid.Nil {
			criador = &a
		}
		if _, err := tx.Exec(ctx, `INSERT INTO adiantamentos_fornecedor (id, tenant_id, loja_id, fornecedor_id, conta_id, lancamento_id, data, valor, saldo, observacao, ator_nome, created_by)
			VALUES ($1, app_tenant(), $2, $3, $4, $5, $6, $7, $7, $8, $9, $10)`,
			id, x.LojaID, in.FornecedorID, d.conta, lancID, d.vencimento, d.valor, num.Nz(strings.TrimSpace(in.Observacao)), p.Nome, criador); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "adiantamento_fornecedor", id, "criado", map[string]any{"valor": num.S2(d.valor), "fornecedor_id": in.FornecedorID, "lancamento": numero}); err != nil {
			return err
		}
		out, err = obterAdiantamento(ctx, tx, id)
		return err
	})
	return out, err
}

func obterAdiantamento(ctx context.Context, tx pgx.Tx, id uuid.UUID) (Adiantamento, error) {
	var loja uuid.UUID
	if err := tx.QueryRow(ctx, `SELECT loja_id FROM adiantamentos_fornecedor WHERE id = $1`, id).Scan(&loja); err != nil {
		if err == pgx.ErrNoRows {
			return Adiantamento{}, apperr.NotFound("Adiantamento")
		}
		return Adiantamento{}, err
	}
	if err := perms.RequireLoja(ctx, tx, loja); err != nil {
		return Adiantamento{}, err
	}
	a, err := lerAdiantamento(tx.QueryRow(ctx, `SELECT `+adiantamentoCols+adiantamentoFrom+` WHERE a.id = $1`, id))
	if err == pgx.ErrNoRows {
		return a, apperr.NotFound("Adiantamento")
	}
	if err != nil {
		return a, err
	}
	rows, err := tx.Query(ctx, `SELECT b.id, b.lancamento_id, l.numero, l.descricao, b.valor, b.estornado_em IS NOT NULL, b.created_at
		FROM adiantamento_abatimentos b JOIN lancamentos l ON l.id = b.lancamento_id WHERE b.adiantamento_id = $1 ORDER BY b.created_at, b.id`, id)
	if err != nil {
		return a, err
	}
	a.Abatimentos, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (AdiantamentoAbatimento, error) {
		var b AdiantamentoAbatimento
		var v decimal.Decimal
		err := r.Scan(&b.ID, &b.LancamentoID, &b.LancamentoNumero, &b.LancamentoDescricao, &v, &b.Estornado, &b.CriadoEm)
		b.Valor = num.S2(v)
		return b, err
	})
	return a, err
}

func (s *Service) ObterAdiantamento(ctx context.Context, id uuid.UUID) (Adiantamento, error) {
	if err := perms.Require(ctx, permLanc(Pagar, "ver")); err != nil {
		return Adiantamento{}, err
	}
	var out Adiantamento
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		out, err = obterAdiantamento(ctx, tx, id)
		return err
	})
	return out, err
}

func (s *Service) ListarAdiantamentos(ctx context.Context, fl FiltroAdiantamentos) (PaginaAdiantamentos, error) {
	if err := perms.Require(ctx, permLanc(Pagar, "ver")); err != nil {
		return PaginaAdiantamentos{}, err
	}
	per, page := fl.PerPage, fl.Page
	j := s.db.Janela(ctx, page, per, 200)
	page, per = j.Page, j.Per
	out := PaginaAdiantamentos{Items: []Adiantamento{}, Page: page, PerPage: per, SaldoTotal: "0.00"}
	opcoes := apperr.Fields{}
	db.OpcaoFiltro(opcoes, "situacao", fl.Situacao, "ativo", "usado", "estornado")
	if err := opcoes.Err(); err != nil {
		return out, err
	}
	var forn *uuid.UUID
	if strings.TrimSpace(fl.FornecedorID) != "" {
		u, err := uuid.Parse(fl.FornecedorID)
		if err != nil {
			return out, apperr.Invalid(map[string]string{"fornecedor_id": "Id inválido."})
		}
		forn = &u
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		lojas, restrito, err := perms.Restrito(ctx, tx)
		if err != nil {
			return err
		}
		where := ` WHERE ($1::uuid IS NULL OR a.fornecedor_id = $1) AND (NOT $2::boolean OR a.loja_id = ANY($3))`
		switch fl.Situacao {
		case "ativo":
			where += ` AND a.estornado_em IS NULL AND a.saldo > 0`
		case "usado":
			where += ` AND a.estornado_em IS NULL AND a.saldo = 0`
		case "estornado":
			where += ` AND a.estornado_em IS NOT NULL`
		}
		var saldo decimal.Decimal
		if err := tx.QueryRow(ctx, `SELECT count(*)::int, coalesce(sum(a.saldo) FILTER (WHERE a.estornado_em IS NULL), 0) FROM adiantamentos_fornecedor a`+where, forn, restrito, lojas).Scan(&out.Total, &saldo); err != nil {
			return err
		}
		out.SaldoTotal = num.S2(saldo)
		rows, err := tx.Query(ctx, `SELECT `+adiantamentoCols+adiantamentoFrom+where+` ORDER BY a.data DESC, a.created_at DESC, a.id`+j.SQL(), forn, restrito, lojas)
		if err != nil {
			return err
		}
		out.Items, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (Adiantamento, error) { return lerAdiantamento(r) })
		return err
	})
	return out, err
}

// SaldoAdiantamentos é o crédito do fornecedor: o que a tela oferece como «Abater adiantamento (R$ X disponível)».
func (s *Service) SaldoAdiantamentos(ctx context.Context, fornecedorID uuid.UUID) (SaldoAdiantamentoFornecedor, error) {
	if err := perms.Require(ctx, permLanc(Pagar, "ver")); err != nil {
		return SaldoAdiantamentoFornecedor{}, err
	}
	out := SaldoAdiantamentoFornecedor{FornecedorID: fornecedorID, Saldo: "0.00"}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		f := apperr.Fields{}
		if err := confere(ctx, tx, f, "fornecedor_id", "pessoas", fornecedorID); err != nil {
			return err
		}
		if err := f.Err(); err != nil {
			return err
		}
		var saldo decimal.Decimal
		if err := tx.QueryRow(ctx, `SELECT coalesce(sum(saldo), 0), count(*)::int FROM adiantamentos_fornecedor WHERE fornecedor_id = $1 AND estornado_em IS NULL AND saldo > 0`,
			fornecedorID).Scan(&saldo, &out.Adiantamentos); err != nil {
			return err
		}
		out.Saldo = num.S2(saldo)
		return nil
	})
	return out, err
}

// EstornarAdiantamento devolve o dinheiro à conta (estorna a baixa e cancela o lançamento). Só vale enquanto nenhum abatimento ativo o usou.
func (s *Service) EstornarAdiantamento(ctx context.Context, id uuid.UUID) (Adiantamento, error) {
	if err := exigirAdiantar(ctx); err != nil {
		return Adiantamento{}, err
	}
	var out Adiantamento
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var loja, lancID uuid.UUID
		var valor, saldo decimal.Decimal
		var estornado bool
		err := tx.QueryRow(ctx, `SELECT loja_id, lancamento_id, valor, saldo, estornado_em IS NOT NULL FROM adiantamentos_fornecedor WHERE id = $1 FOR UPDATE`, id).Scan(&loja, &lancID, &valor, &saldo, &estornado)
		if err == pgx.ErrNoRows {
			return apperr.NotFound("Adiantamento")
		}
		if err != nil {
			return err
		}
		if err := perms.RequireLoja(ctx, tx, loja); err != nil {
			return err
		}
		if estornado {
			return apperr.Conflict("Este adiantamento já foi estornado.")
		}
		var usos int
		if err := tx.QueryRow(ctx, `SELECT count(*)::int FROM adiantamento_abatimentos WHERE adiantamento_id = $1 AND estornado_em IS NULL`, id).Scan(&usos); err != nil {
			return err
		}
		if usos > 0 || !saldo.Equal(valor) {
			return apperr.Conflict("Este adiantamento já foi usado para abater contas a pagar. Estorne as baixas dos abatimentos antes de estorná-lo.")
		}
		x, err := carregar(ctx, tx, Pagar, lancID, true)
		if err != nil {
			return err
		}
		if err := conferirFechamento(ctx, tx, x.Competencia); err != nil {
			return err
		}
		if _, err := estornarBaixaTx(ctx, tx, x, nil); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE lancamentos SET cancelado_em = now(), updated_at = now() WHERE id = $1`, lancID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE adiantamentos_fornecedor SET estornado_em = now(), estornado_por = $2, saldo = 0 WHERE id = $1`, id, authctx.Atual(ctx).Nome); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "adiantamento_fornecedor", id, "estornado", map[string]any{"valor": num.S2(valor)}); err != nil {
			return err
		}
		out, err = obterAdiantamento(ctx, tx, id)
		return err
	})
	return out, err
}

// AbaterAdiantamento usa o crédito do fornecedor para quitar parte (ou todo) o saldo de uma conta a pagar dele, sem segunda saída de dinheiro.
// Os adiantamentos são travados antes da baixa, então duas baixas ao mesmo tempo não gastam o mesmo saldo.
func (s *Service) AbaterAdiantamento(ctx context.Context, lancamentoID uuid.UUID, in AbaterAdiantamentoInput) (Lancamento, error) {
	if err := exigir(ctx, Pagar, "baixar"); err != nil {
		return Lancamento{}, err
	}
	var out Lancamento
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		x, err := carregar(ctx, tx, Pagar, lancamentoID, true)
		if err != nil {
			return err
		}
		switch {
		case x.Origem == OrigemAdiantamento || x.TransfID != nil:
			return apperr.Conflict("Esta conta não aceita abatimento de adiantamento.")
		case x.PessoaID == nil:
			return apperr.Invalid(map[string]string{"valor": "A conta não tem fornecedor: informe o fornecedor antes de abater o adiantamento."})
		}
		f := apperr.Fields{}
		data := lerDataOpcional(f, "data", in.Data)
		valor := x.saldo()
		if strings.TrimSpace(in.Valor) != "" {
			valor = num.Moeda(f, "valor", in.Valor)
		}
		if err := f.Err(); err != nil {
			return err
		}
		if !valor.IsPositive() {
			return apperr.Invalid(map[string]string{"valor": num.MsgValorPositivo})
		}
		if valor.GreaterThan(x.saldo()) {
			return apperr.Invalid(map[string]string{"valor": fmt.Sprintf("O valor excede o saldo em aberto da conta (%s).", br.Reais(x.saldo()))})
		}
		rows, err := tx.Query(ctx, `SELECT id, saldo FROM adiantamentos_fornecedor WHERE fornecedor_id = $1 AND estornado_em IS NULL AND saldo > 0 AND ($2::uuid IS NULL OR id = $2)
			ORDER BY data, created_at, id FOR UPDATE`, *x.PessoaID, in.AdiantamentoID)
		if err != nil {
			return err
		}
		type credito struct {
			id    uuid.UUID
			saldo decimal.Decimal
		}
		cs, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (credito, error) {
			var c credito
			return c, r.Scan(&c.id, &c.saldo)
		})
		if err != nil {
			return err
		}
		disponivel := decimal.Zero
		for _, c := range cs {
			disponivel = disponivel.Add(c.saldo)
		}
		if valor.GreaterThan(disponivel) {
			return apperr.Conflict(fmt.Sprintf("O adiantamento disponível deste fornecedor é de %s, menos que os %s pedidos.", br.Reais(disponivel), br.Reais(valor)))
		}
		baixaID, err := registrarBaixa(ctx, tx, x, valoresBaixa{data: data, valor: valor, semCaixa: true, obs: "Abatimento de adiantamento do fornecedor"})
		if err != nil {
			return err
		}
		resto := valor
		for _, c := range cs {
			if !resto.IsPositive() {
				break
			}
			uso := decimal.Min(c.saldo, resto)
			if _, err := tx.Exec(ctx, `UPDATE adiantamentos_fornecedor SET saldo = saldo - $2 WHERE id = $1`, c.id, uso); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `INSERT INTO adiantamento_abatimentos (id, tenant_id, adiantamento_id, lancamento_id, baixa_id, valor, ator_nome)
				VALUES ($1, app_tenant(), $2, $3, $4, $5, $6)`, uuid.Must(uuid.NewV7()), c.id, x.ID, baixaID, uso, authctx.Atual(ctx).Nome); err != nil {
				return err
			}
			if err := audit.Log(ctx, tx, "adiantamento_fornecedor", c.id, "abatido", map[string]any{"valor": num.S2(uso), "lancamento_id": x.ID}); err != nil {
				return err
			}
			resto = resto.Sub(uso)
		}
		x, err = carregar(ctx, tx, Pagar, lancamentoID, false)
		if err != nil {
			return err
		}
		out, err = detalhar(ctx, tx, x)
		return err
	})
	return out, err
}

// estornarBaixasDoLancamento estorna todas as baixas ativas do lançamento que sai de cena (exclusão por documento, desfazer transferência)
// e devolve o crédito dos abatimentos de adiantamento que elas usaram: todo caminho que estorna baixa passa por aqui ou por estornarBaixaTx.
func estornarBaixasDoLancamento(ctx context.Context, tx pgx.Tx, lancID uuid.UUID) error {
	rows, err := tx.Query(ctx, `UPDATE lancamento_baixas SET estornada_em = now(), estornada_por = $2 WHERE lancamento_id = $1 AND estornada_em IS NULL RETURNING id`, lancID, authctx.Atual(ctx).Nome)
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil || len(ids) == 0 {
		return err
	}
	if err := devolverAbatimentos(ctx, tx, ids); err != nil {
		return err
	}
	return acertarPagamentos(ctx, tx, false, ids...)
}

// devolverAbatimentos devolve o crédito aos adiantamentos quando a baixa que o usou é estornada (estornarBaixaTx, o ponto único de estorno).
func devolverAbatimentos(ctx context.Context, tx pgx.Tx, baixaIDs []uuid.UUID) error {
	_, err := tx.Exec(ctx, `WITH a AS (UPDATE adiantamento_abatimentos SET estornado_em = now() WHERE baixa_id = ANY($1) AND estornado_em IS NULL RETURNING adiantamento_id, valor)
		UPDATE adiantamentos_fornecedor f SET saldo = f.saldo + s.v FROM (SELECT adiantamento_id, sum(valor) v FROM a GROUP BY adiantamento_id) s WHERE f.id = s.adiantamento_id`, baixaIDs)
	return err
}
