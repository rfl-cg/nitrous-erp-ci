package financeiro

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/edicao"
	"nitrous/api/internal/platform/idempotencia"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/ordem"
	"nitrous/api/internal/platform/perms"
)

// FIN-04: cartão de crédito da empresa.
//
// O cartão guarda o dia de fechamento, o de vencimento e o limite. Compras e estornos viram itens da fatura aberta (cartao_itens). Ao fechar,
// a fatura vira UMA conta a pagar (origem 'fatura_cartao', pelo mesmo `inserir` das demais origens) com o total dos itens e o vencimento do
// cartão; pagar essa conta (a baixa de sempre, com alçada, período fechado e conciliação) quita a fatura.
//
// Sem contar duas vezes: o item é a despesa (DRE por competência pela data do item; DRE por movimentação pela data em que a fatura foi paga) e a
// conta a pagar da fatura é a saída de dinheiro (fluxo de caixa, saldo e conciliação). A DRE ignora o valor principal da conta da fatura
// (só os juros, a multa e a tarifa da baixa, que são despesa de verdade); o fluxo de caixa lê só lançamentos, então só vê a fatura.

const (
	origemFatura = "fatura_cartao"

	faturaAberta  = "aberta"
	faturaFechada = "fechada"
	faturaPaga    = "paga"

	itemCompra  = "compra"
	itemEstorno = "estorno"
	itemCredito = "credito"

	maxParcelasCartao = 48
)

type CartaoEmpresa struct {
	ID               uuid.UUID  `json:"id"`
	Nome             string     `json:"nome"`
	DiaFechamento    int        `json:"dia_fechamento" doc:"Dia do mês em que a fatura fecha. Mês sem esse dia (ex.: 31 em fevereiro) fecha no último dia."`
	DiaVencimento    int        `json:"dia_vencimento" doc:"Dia do mês em que a fatura vence. Vencimento antes do fechamento cai no mês seguinte."`
	Limite           string     `json:"limite" doc:"Limite do cartão. Zero = sem controle de limite."`
	ContaPagamentoID *uuid.UUID `json:"conta_pagamento_id" doc:"Conta bancária sugerida para pagar a fatura (a baixa pode escolher outra)"`
	LojaID           uuid.UUID  `json:"loja_id" doc:"Loja do cartão: as compras e a conta a pagar da fatura são registradas nela (a loja ativa no cadastro). Não pode ser alterada depois"`
	Ativo            bool       `json:"ativo"`
	LimiteUsado      string     `json:"limite_usado" readOnly:"true" doc:"Compras menos estornos de todas as faturas ainda não pagas (inclui parcelas futuras)"`
	LimiteDisponivel string     `json:"limite_disponivel" readOnly:"true" doc:"Limite menos o usado; vazio quando o cartão não tem limite"`
	FaturaAbertaID   *uuid.UUID `json:"fatura_aberta_id" readOnly:"true" doc:"A fatura aberta que recebe as compras de hoje, se já existe"`
	AtualizadoEm     time.Time  `json:"atualizado_em"`
}

type CartaoEmpresaInput struct {
	edicao.Precondicao
	Nome             string     `json:"nome" minLength:"1" maxLength:"80"`
	DiaFechamento    int        `json:"dia_fechamento" minimum:"1" maximum:"31"`
	DiaVencimento    int        `json:"dia_vencimento" minimum:"1" maximum:"31"`
	Limite           string     `json:"limite,omitempty" required:"false"`
	ContaPagamentoID *uuid.UUID `json:"conta_pagamento_id,omitempty" required:"false"`
	LojaID           *uuid.UUID `json:"loja_id,omitempty" required:"false" doc:"Apenas no cadastro. Vazio: a loja ativa. Depois do cadastro, a loja do cartão não pode ser alterada"`
	Ativo            *bool      `json:"ativo,omitempty" required:"false"`
}

type FaturaCartaoItem struct {
	ID            uuid.UUID  `json:"id"`
	Natureza      string     `json:"natureza" enum:"compra,estorno,credito"`
	Data          string     `json:"data" doc:"Dia da compra"`
	Competencia   string     `json:"competencia" doc:"Mês em que a despesa entra na DRE; cada parcela em um mês"`
	Descricao     string     `json:"descricao"`
	Valor         string     `json:"valor" doc:"Sempre positivo; o estorno abate a fatura"`
	PlanoContaID  uuid.UUID  `json:"plano_conta_id"`
	PlanoConta    string     `json:"plano_conta"`
	CentroCustoID *uuid.UUID `json:"centro_custo_id"`
	PessoaID      *uuid.UUID `json:"pessoa_id"`
	Parcela       int        `json:"parcela"`
	Parcelas      int        `json:"parcelas"`
	GrupoID       *uuid.UUID `json:"grupo_id"`
	ItemOrigemID  *uuid.UUID `json:"item_origem_id" doc:"Estorno: a compra estornada"`
	Restante      string     `json:"restante" doc:"Compra: quanto ainda pode ser estornado (a compra parcelada soma as parcelas). Vazio nos demais"`
	Observacao    string     `json:"observacao"`
}

type FaturaCartao struct {
	ID           uuid.UUID          `json:"id"`
	CartaoID     uuid.UUID          `json:"cartao_id"`
	CartaoNome   string             `json:"cartao_nome"`
	Ref          string             `json:"ref" doc:"Primeiro dia do mês do fechamento"`
	Fechamento   string             `json:"fechamento"`
	Vencimento   string             `json:"vencimento"`
	Status       string             `json:"status" enum:"aberta,fechada,paga"`
	Total        string             `json:"total" doc:"Compras menos estornos (da fatura aberta, o parcial de hoje)"`
	LancamentoID *uuid.UUID         `json:"lancamento_id" doc:"A conta a pagar gerada ao fechar"`
	PagaEm       *string            `json:"paga_em"`
	Itens        []FaturaCartaoItem `json:"itens,omitempty"`
}

type ListaFaturasCartao struct {
	Items []FaturaCartao `json:"items"`
}

type EstornoCartaoInput struct {
	Data      string `json:"data,omitempty" required:"false" doc:"Dia do estorno (AAAA-MM-DD). Vazio: hoje. Define a fatura que recebe o crédito"`
	Valor     string `json:"valor" doc:"Até o que ainda resta da compra (parcelada: a soma das parcelas). Estorno total de compra parcelada cancela as parcelas das faturas futuras ainda abertas; o parcial se espalha pelas parcelas que restam (n/N)"`
	Descricao string `json:"descricao,omitempty" required:"false" maxLength:"200" doc:"Vazio: «Estorno:» seguido da descrição da compra"`
}

type ItemCartaoInput struct {
	Descricao     string     `json:"descricao" minLength:"1" maxLength:"200"`
	PlanoContaID  uuid.UUID  `json:"plano_conta_id"`
	CentroCustoID *uuid.UUID `json:"centro_custo_id,omitempty" required:"false"`
}

type CompraCartaoInput struct {
	Data          string     `json:"data,omitempty" required:"false" doc:"Dia da compra (AAAA-MM-DD). Vazio: hoje. Define a fatura: compra após o fechamento entra na seguinte."`
	Descricao     string     `json:"descricao" minLength:"1" maxLength:"200"`
	Valor         string     `json:"valor" doc:"Valor total da compra; no parcelamento é dividido entre as parcelas"`
	PlanoContaID  uuid.UUID  `json:"plano_conta_id" doc:"Conta de pagamento do plano de contas (a despesa)"`
	CentroCustoID *uuid.UUID `json:"centro_custo_id,omitempty" required:"false"`
	PessoaID      *uuid.UUID `json:"pessoa_id,omitempty" required:"false" doc:"Fornecedor"`
	Parcelas      int        `json:"parcelas,omitempty" required:"false" minimum:"0" maximum:"48" doc:"Parcelas n/N nas faturas seguintes. Vazio: à vista (1)"`
	Observacao    string     `json:"observacao,omitempty" required:"false" maxLength:"2000"`
}

// sinalItem é o valor do item com sinal na fatura: a compra soma; o estorno e o crédito (saldo negativo da fatura anterior) abatem.
func sinalItem(a string) string {
	return `(CASE ` + a + `.natureza WHEN 'compra' THEN ` + a + `.valor ELSE -` + a + `.valor END)`
}

// ---------- Datas da fatura ----------

// refDaCompra é o mês de fechamento da fatura que recebe uma compra feita em d: compra até o dia do fechamento (inclusive) fica na fatura do
// mês; depois dele, na do mês seguinte.
func refDaCompra(d time.Time, fechamento int) time.Time {
	ref := br.InicioMesEm(d, time.UTC)
	if d.After(br.DiaNoMes(d.Year(), d.Month(), fechamento)) {
		ref = ref.AddDate(0, 1, 0)
	}
	return ref
}

// datasDaFatura dá o fechamento e o vencimento da fatura de um mês de referência. Vencimento no dia do fechamento ou antes dele cai no mês seguinte.
func datasDaFatura(ref time.Time, fechamento, vencimento int) (time.Time, time.Time) {
	fech := br.DiaNoMes(ref.Year(), ref.Month(), fechamento)
	m := ref
	if vencimento <= fechamento {
		m = ref.AddDate(0, 1, 0)
	}
	return fech, br.DiaNoMes(m.Year(), m.Month(), vencimento)
}

// ---------- Cartões ----------

type cartaoRow struct {
	ID             uuid.UUID
	Nome           string
	Fecha, Vence   int
	Limite         decimal.Decimal
	ContaPagamento *uuid.UUID
	Ativo          bool
	Loja           uuid.UUID
	AtualizadoEm   time.Time
	Usado          decimal.Decimal
	FaturaAberta   *uuid.UUID
}

var cartaoSelect = `SELECT c.id, c.nome, c.dia_fechamento, c.dia_vencimento, c.limite, c.conta_pagamento_id, c.ativo, c.loja_id, c.updated_at,
	coalesce((SELECT sum(` + sinalItem("i") + `) FROM cartao_itens i JOIN cartao_faturas f ON f.id = i.fatura_id
		WHERE i.cartao_id = c.id AND f.status <> 'paga'), 0),
	(SELECT f.id FROM cartao_faturas f WHERE f.cartao_id = c.id AND f.status = 'aberta' ORDER BY f.ref LIMIT 1)
	FROM cartoes c`

func lerCartao(r pgx.CollectableRow) (cartaoRow, error) {
	var c cartaoRow
	err := r.Scan(&c.ID, &c.Nome, &c.Fecha, &c.Vence, &c.Limite, &c.ContaPagamento, &c.Ativo, &c.Loja, &c.AtualizadoEm, &c.Usado, &c.FaturaAberta)
	return c, err
}

func (c cartaoRow) completo() CartaoEmpresa {
	out := CartaoEmpresa{ID: c.ID, Nome: c.Nome, DiaFechamento: c.Fecha, DiaVencimento: c.Vence, Limite: num.S2(c.Limite), ContaPagamentoID: c.ContaPagamento, LojaID: c.Loja,
		Ativo: c.Ativo, LimiteUsado: num.S2(c.Usado), FaturaAbertaID: c.FaturaAberta, AtualizadoEm: c.AtualizadoEm}
	if c.Limite.IsPositive() {
		out.LimiteDisponivel = num.S2(c.Limite.Sub(c.Usado))
	}
	return out
}

func (s *Service) ListarCartoes(ctx context.Context) ([]CartaoEmpresa, error) {
	out := []CartaoEmpresa{}
	if err := permVerCartao(ctx); err != nil {
		return out, err
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		restritas, _, err := perms.Restrito(ctx, tx) // quem tem acesso a só algumas lojas vê os cartões delas
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, cartaoSelect+` WHERE ($1::uuid[] IS NULL OR c.loja_id = ANY($1)) ORDER BY c.ativo DESC, c.nome`, restritas)
		if err != nil {
			return err
		}
		cs, err := pgx.CollectRows(rows, lerCartao)
		if err != nil {
			return err
		}
		for _, c := range cs {
			out = append(out, c.completo())
		}
		return nil
	})
	return out, err
}

func carregarCartao(ctx context.Context, tx pgx.Tx, id uuid.UUID, travar bool) (cartaoRow, error) {
	q := cartaoSelect + ` WHERE c.id = $1`
	if travar {
		q += ` FOR UPDATE OF c`
	}
	rows, err := tx.Query(ctx, q, id)
	if err != nil {
		return cartaoRow{}, err
	}
	c, err := pgx.CollectExactlyOneRow(rows, lerCartao)
	if err == pgx.ErrNoRows {
		return c, apperr.NotFound("Cartão")
	}
	if err != nil {
		return c, err
	}
	return c, perms.RequireLoja(ctx, tx, c.Loja)
}

// permVerCartao: cartões e faturas são contas a pagar da empresa; quem não vê o contas a pagar não vê o cartão.
func permVerCartao(ctx context.Context) error { return perms.Require(ctx, "financeiro.pagar.ver") }

func (s *Service) ObterCartao(ctx context.Context, id uuid.UUID) (CartaoEmpresa, error) {
	if err := permVerCartao(ctx); err != nil {
		return CartaoEmpresa{}, err
	}
	var out CartaoEmpresa
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		c, err := carregarCartao(ctx, tx, id, false)
		out = c.completo()
		return err
	})
	return out, err
}

// SalvarCartao cria (id vazio) ou altera o cartão. Mudar os dias vale para as faturas que ainda não existem; as abertas guardam as datas que já têm.
func (s *Service) SalvarCartao(ctx context.Context, id uuid.UUID, in CartaoEmpresaInput) (CartaoEmpresa, error) {
	permissao := "financeiro.auxiliares.editar"
	if id == uuid.Nil {
		permissao = "financeiro.auxiliares.criar"
	}
	if err := perms.Require(ctx, permissao); err != nil {
		return CartaoEmpresa{}, err
	}
	f := apperr.Fields{}
	nome := strings.TrimSpace(in.Nome)
	if nome == "" {
		f.Add("nome", "Informe o nome do cartão.")
	}
	if in.DiaFechamento < 1 || in.DiaFechamento > 31 {
		f.Add("dia_fechamento", "Use um dia de 1 a 31.")
	}
	if in.DiaVencimento < 1 || in.DiaVencimento > 31 {
		f.Add("dia_vencimento", "Use um dia de 1 a 31.")
	}
	limite := decimal.Zero
	if strings.TrimSpace(in.Limite) != "" {
		limite = num.Moeda(f, "limite", in.Limite)
		if limite.IsNegative() {
			f.Add("limite", "O limite não pode ser negativo.")
		}
	}
	if err := f.Err(); err != nil {
		return CartaoEmpresa{}, err
	}
	var out CartaoEmpresa
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if in.ContaPagamentoID != nil {
			if err := confere(ctx, tx, f, "conta_pagamento_id", "contas", *in.ContaPagamentoID); err != nil {
				return err
			}
		}
		if err := f.Err(); err != nil {
			return err
		}
		ativo := true
		if in.Ativo != nil {
			ativo = *in.Ativo
		}
		acao := "atualizado"
		if id == uuid.Nil {
			id = uuid.Must(uuid.NewV7())
			loja := authctx.Atual(ctx).LojaID
			if in.LojaID != nil {
				if err := confere(ctx, tx, f, "loja_id", "lojas", *in.LojaID); err != nil {
					return err
				}
				loja = *in.LojaID
			}
			if err := perms.RequireLoja(ctx, tx, loja); err != nil {
				return err
			}
			if err := f.Err(); err != nil {
				return err
			}
			acao = "criado"
			var criador *uuid.UUID
			if a := authctx.Atual(ctx).AtorID(); a != uuid.Nil {
				criador = &a
			}
			if _, err := tx.Exec(ctx, `INSERT INTO cartoes (id, tenant_id, nome, dia_fechamento, dia_vencimento, limite, conta_pagamento_id, ativo, loja_id, created_by)
				VALUES ($1, app_tenant(), $2, $3, $4, $5, $6, $7, $8, $9)`, id, nome, in.DiaFechamento, in.DiaVencimento, limite, in.ContaPagamentoID, ativo, loja, criador); err != nil {
				return db.ConflitoEmCampo(err, "nome", "Já existe um cartão com este nome.", "periodo_fechado")
			}
		} else {
			antes, err := carregarCartao(ctx, tx, id, true)
			if err != nil {
				return err
			}
			if err := edicao.Conferir(in.Versao, antes.AtualizadoEm); err != nil {
				return err
			}
			if in.LojaID != nil && *in.LojaID != antes.Loja {
				return apperr.Conflict("Não é possível alterar a loja do cartão depois do cadastro.")
			}
			if !ativo && antes.Ativo && antes.Usado.IsPositive() {
				return apperr.Conflict("O cartão tem faturas em aberto. Pague as faturas antes de desativá-lo.")
			}
			if _, err := tx.Exec(ctx, `UPDATE cartoes SET nome = $2, dia_fechamento = $3, dia_vencimento = $4, limite = $5, conta_pagamento_id = $6, ativo = $7, updated_at = now() WHERE id = $1`,
				id, nome, in.DiaFechamento, in.DiaVencimento, limite, in.ContaPagamentoID, ativo); err != nil {
				return db.ConflitoEmCampo(err, "nome", "Já existe um cartão com este nome.", "periodo_fechado")
			}
		}
		if err := audit.Log(ctx, tx, "cartao", id, acao, map[string]any{"nome": nome, "fechamento": in.DiaFechamento, "vencimento": in.DiaVencimento, "limite": num.S2(limite)}); err != nil {
			return err
		}
		c, err := carregarCartao(ctx, tx, id, false)
		out = c.completo()
		return err
	})
	return out, err
}

// ---------- Faturas ----------

var faturaCols = `f.id, f.cartao_id, c.nome, f.ref, f.fechamento, f.vencimento, f.status,
	coalesce(f.total, (SELECT sum(` + sinalItem("i") + `) FROM cartao_itens i WHERE i.fatura_id = f.id), 0),
	f.lancamento_id, f.paga_em`

func lerFatura(r pgx.CollectableRow) (FaturaCartao, error) {
	var x FaturaCartao
	var ref, fech, venc time.Time
	var total decimal.Decimal
	var paga *time.Time
	if err := r.Scan(&x.ID, &x.CartaoID, &x.CartaoNome, &ref, &fech, &venc, &x.Status, &total, &x.LancamentoID, &paga); err != nil {
		return x, err
	}
	x.Ref, x.Fechamento, x.Vencimento, x.Total = ref.Format("2006-01-02"), fech.Format("2006-01-02"), venc.Format("2006-01-02"), num.S2(total)
	if paga != nil {
		p := paga.Format("2006-01-02")
		x.PagaEm = &p
	}
	return x, nil
}

// restanteSQL: quanto ainda pode ser estornado da compra i (a compra parcelada soma as parcelas): o total do grupo menos os estornos ligados a ele.
const restanteSQL = `(SELECT sum(o.valor) FROM cartao_itens o WHERE o.natureza = 'compra' AND (o.id = i.id OR (i.grupo_id IS NOT NULL AND o.grupo_id = i.grupo_id)))
	- coalesce((SELECT sum(e.valor) FROM cartao_itens e JOIN cartao_itens o ON o.id = e.item_origem_id WHERE e.natureza = 'estorno'
		AND (o.id = i.id OR (i.grupo_id IS NOT NULL AND o.grupo_id = i.grupo_id))), 0)`

func itensDaFatura(ctx context.Context, tx pgx.Tx, faturaID uuid.UUID) ([]FaturaCartaoItem, error) {
	rows, err := tx.Query(ctx, `SELECT i.id, i.natureza, i.data, i.competencia, i.descricao, i.valor, i.plano_conta_id, pc.nome, i.centro_custo_id, i.pessoa_id,
			i.parcela, i.parcelas, i.grupo_id, i.item_origem_id, CASE WHEN i.natureza = 'compra' THEN `+restanteSQL+` END, coalesce(i.observacao, '')
		FROM cartao_itens i JOIN plano_contas pc ON pc.id = i.plano_conta_id WHERE i.fatura_id = $1 ORDER BY i.data, i.created_at, i.id`, faturaID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []FaturaCartaoItem{}
	for rows.Next() {
		var it FaturaCartaoItem
		var data, comp time.Time
		var valor decimal.Decimal
		var restante *decimal.Decimal
		if err := rows.Scan(&it.ID, &it.Natureza, &data, &comp, &it.Descricao, &valor, &it.PlanoContaID, &it.PlanoConta, &it.CentroCustoID, &it.PessoaID,
			&it.Parcela, &it.Parcelas, &it.GrupoID, &it.ItemOrigemID, &restante, &it.Observacao); err != nil {
			return nil, err
		}
		it.Data, it.Competencia, it.Valor = data.Format("2006-01-02"), comp.Format("2006-01-02"), num.S2(valor)
		if restante != nil {
			it.Restante = num.S2(*restante)
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

func carregarFatura(ctx context.Context, tx pgx.Tx, id uuid.UUID, travar bool) (FaturaCartao, error) {
	q := `SELECT ` + faturaCols + ` FROM cartao_faturas f JOIN cartoes c ON c.id = f.cartao_id WHERE f.id = $1`
	if travar {
		q += ` FOR UPDATE OF f`
	}
	rows, err := tx.Query(ctx, q, id)
	if err != nil {
		return FaturaCartao{}, err
	}
	x, err := pgx.CollectExactlyOneRow(rows, lerFatura)
	if err == pgx.ErrNoRows {
		return x, apperr.NotFound("Fatura")
	}
	if err != nil {
		return x, err
	}
	var loja uuid.UUID
	if err := tx.QueryRow(ctx, `SELECT loja_id FROM cartoes WHERE id = $1`, x.CartaoID).Scan(&loja); err != nil {
		return x, err
	}
	return x, perms.RequireLoja(ctx, tx, loja) // fatura de cartão de loja a que a pessoa não tem acesso
}

// ListarFaturas devolve as faturas (sem os itens), da mais nova para a mais antiga. Filtra por cartão e por status.
func (s *Service) ListarFaturas(ctx context.Context, cartao, status string) (ListaFaturasCartao, error) {
	out := ListaFaturasCartao{Items: []FaturaCartao{}}
	if err := permVerCartao(ctx); err != nil {
		return out, err
	}
	f := apperr.Fields{}
	var cid *uuid.UUID
	if strings.TrimSpace(cartao) != "" {
		if id, err := uuid.Parse(cartao); err != nil {
			f.Add("cartao_id", "Identificador inválido.")
		} else {
			cid = &id
		}
	}
	switch status {
	case "", faturaAberta, faturaFechada, faturaPaga:
	default:
		f.Add("status", "Use aberta, fechada ou paga.")
	}
	if err := f.Err(); err != nil {
		return out, err
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		restritas, _, err := perms.Restrito(ctx, tx)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT `+faturaCols+` FROM cartao_faturas f JOIN cartoes c ON c.id = f.cartao_id
			WHERE ($1::uuid IS NULL OR f.cartao_id = $1) AND ($2 = '' OR f.status = $2) AND ($3::uuid[] IS NULL OR c.loja_id = ANY($3))
			ORDER BY f.ref DESC, c.nome LIMIT 200`, cid, status, restritas)
		if err != nil {
			return err
		}
		out.Items, err = pgx.CollectRows(rows, lerFatura)
		return err
	})
	return out, err
}

func (s *Service) ObterFatura(ctx context.Context, id uuid.UUID) (FaturaCartao, error) {
	if err := permVerCartao(ctx); err != nil {
		return FaturaCartao{}, err
	}
	var out FaturaCartao
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		if out, err = carregarFatura(ctx, tx, id, false); err != nil {
			return err
		}
		out.Itens, err = itensDaFatura(ctx, tx, id)
		return err
	})
	return out, err
}

// faturaParaItem acha (ou cria) a fatura de um mês de referência e a trava. Fatura que não está aberta não recebe item.
func faturaParaItem(ctx context.Context, tx pgx.Tx, c cartaoRow, ref time.Time) (uuid.UUID, error) {
	fech, venc := datasDaFatura(ref, c.Fecha, c.Vence)
	if _, err := tx.Exec(ctx, `INSERT INTO cartao_faturas (id, tenant_id, cartao_id, ref, fechamento, vencimento) VALUES ($1, app_tenant(), $2, $3, $4, $5)
		ON CONFLICT (tenant_id, cartao_id, ref) DO NOTHING`, uuid.Must(uuid.NewV7()), c.ID, ref, fech, venc); err != nil {
		return uuid.Nil, err
	}
	var id uuid.UUID
	var status string
	if err := tx.QueryRow(ctx, `SELECT id, status FROM cartao_faturas WHERE cartao_id = $1 AND ref = $2 FOR UPDATE`, c.ID, ref).Scan(&id, &status); err != nil {
		return uuid.Nil, err
	}
	if status != faturaAberta {
		return uuid.Nil, apperr.Conflict(fmt.Sprintf("A fatura de %s do cartão %s já está %s. Reabra a fatura (se ainda não foi paga) ou lance com data na fatura seguinte.",
			rotuloMes(ref), c.Nome, map[string]string{faturaFechada: "fechada", faturaPaga: "paga"}[status]))
	}
	return id, nil
}

// classificacaoItem confere o plano (de pagamento), o centro de custo e o fornecedor de um item.
func classificacaoItem(ctx context.Context, tx pgx.Tx, f apperr.Fields, plano uuid.UUID, centro, pessoa *uuid.UUID) error {
	if err := confere(ctx, tx, f, "plano_conta_id", "planos", plano); err != nil {
		return err
	}
	if f["plano_conta_id"] == "" {
		var mp string
		if err := tx.QueryRow(ctx, `SELECT movimentacao FROM plano_contas WHERE id = $1`, plano).Scan(&mp); err == nil && mp != movimentacao(Pagar) {
			f.Add("plano_conta_id", "Escolha uma conta de pagamento do plano de contas.")
		}
	}
	if centro != nil {
		if err := confere(ctx, tx, f, "centro_custo_id", "centros", *centro); err != nil {
			return err
		}
	}
	if pessoa != nil {
		return confere(ctx, tx, f, "pessoa_id", "pessoas", *pessoa)
	}
	return nil
}

type novoItem struct {
	faturaID, cartaoID, loja      uuid.UUID
	natureza                      string
	data, competencia             time.Time
	descricao                     string
	valor                         decimal.Decimal
	plano                         uuid.UUID
	centro, pessoa, origem, grupo *uuid.UUID
	creditoDe                     *uuid.UUID
	parcela, parcelas             int
	obs                           *string
}

func inserirItem(ctx context.Context, tx pgx.Tx, n novoItem) (uuid.UUID, error) {
	var criador *uuid.UUID
	if a := authctx.Atual(ctx).AtorID(); a != uuid.Nil {
		criador = &a
	}
	id := uuid.Must(uuid.NewV7())
	if _, err := tx.Exec(ctx, `INSERT INTO cartao_itens (id, tenant_id, fatura_id, cartao_id, loja_id, natureza, data, competencia, descricao, valor, plano_conta_id,
			centro_custo_id, pessoa_id, item_origem_id, credito_de_fatura_id, parcela, parcelas, grupo_id, observacao, created_by)
		VALUES ($1, app_tenant(), $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19)`,
		id, n.faturaID, n.cartaoID, n.loja, n.natureza, n.data, n.competencia, n.descricao, n.valor, n.plano, n.centro, n.pessoa, n.origem, n.creditoDe,
		n.parcela, n.parcelas, n.grupo, n.obs, criador); err != nil {
		return uuid.Nil, err
	}
	return id, audit.Log(ctx, tx, "cartao_item", id, "lancado", map[string]any{"natureza": n.natureza, "valor": num.S2(n.valor), "parcela": fmt.Sprintf("%d/%d", n.parcela, n.parcelas)})
}

func (n novoItem) resumo(id uuid.UUID) FaturaCartaoItem {
	return FaturaCartaoItem{ID: id, Natureza: n.natureza, Data: n.data.Format("2006-01-02"), Competencia: n.competencia.Format("2006-01-02"), Descricao: n.descricao, Valor: num.S2(n.valor),
		PlanoContaID: n.plano, CentroCustoID: n.centro, PessoaID: n.pessoa, Parcela: n.parcela, Parcelas: n.parcelas, GrupoID: n.grupo, ItemOrigemID: n.origem}
}

// LancarNoCartao lança uma compra na fatura aberta que cabe à data. Com parcelas, espalha as parcelas pelas faturas seguintes.
func (s *Service) LancarNoCartao(ctx context.Context, cartaoID uuid.UUID, in CompraCartaoInput) ([]FaturaCartaoItem, error) {
	if err := perms.Require(ctx, permLanc(Pagar, "criar")); err != nil {
		return nil, err
	}
	var out []FaturaCartaoItem
	err := idempotencia.Tx(ctx, s.db, &out, func(tx pgx.Tx) error {
		f := apperr.Fields{}
		desc := strings.TrimSpace(in.Descricao)
		if desc == "" {
			f.Add("descricao", "Informe a descrição.")
		}
		data := br.HojeData()
		if strings.TrimSpace(in.Data) != "" {
			if d := num.Data(f, "data", in.Data, true); d != nil {
				data = *d
			}
		}
		valor := num.ValorPositivo(f, "valor", num.Moeda(f, "valor", in.Valor))
		n := in.Parcelas
		if n <= 0 {
			n = 1
		}
		if n > maxParcelasCartao {
			f.Add("parcelas", fmt.Sprintf("Use até %d parcelas.", maxParcelasCartao))
		}
		if err := f.Err(); err != nil {
			return err
		}
		c, err := carregarCartao(ctx, tx, cartaoID, true)
		if err != nil {
			return err
		}
		if !c.Ativo {
			return apperr.Conflict("O cartão está desativado.")
		}
		if err := classificacaoItem(ctx, tx, f, in.PlanoContaID, in.CentroCustoID, in.PessoaID); err != nil {
			return err
		}
		if c.Limite.IsPositive() && c.Usado.Add(valor).GreaterThan(c.Limite) {
			f.Add("valor", fmt.Sprintf("Excede o limite do cartão (disponível: %s).", br.Reais(c.Limite.Sub(c.Usado))))
		}
		if err := f.Err(); err != nil {
			return err
		}
		var grupo *uuid.UUID
		if n > 1 {
			g := uuid.Must(uuid.NewV7())
			grupo = &g
		}
		base := refDaCompra(data, c.Fecha)
		partes := repartir(valor, iguais(n))
		for k := 0; k < n; k++ {
			comp := br.SomarMeses(data, k)
			if err := conferirFechamento(ctx, tx, comp); err != nil { // OE-01: período fechado não ganha despesa nova
				return err
			}
			faturaID, err := faturaParaItem(ctx, tx, c, base.AddDate(0, k, 0))
			if err != nil {
				return err
			}
			it := novoItem{faturaID: faturaID, cartaoID: c.ID, loja: c.Loja, natureza: itemCompra, data: data, competencia: comp, descricao: desc, valor: partes[k], plano: in.PlanoContaID,
				centro: in.CentroCustoID, pessoa: in.PessoaID, grupo: grupo, parcela: k + 1, parcelas: n, obs: num.Nz(strings.TrimSpace(in.Observacao))}
			id, err := inserirItem(ctx, tx, it)
			if err != nil {
				return err
			}
			out = append(out, it.resumo(id))
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

type itemRow struct {
	ID, FaturaID, CartaoID uuid.UUID
	Natureza, Descricao    string
	Competencia            time.Time
	Valor                  decimal.Decimal
	Plano                  uuid.UUID
	Centro, Pessoa, Grupo  *uuid.UUID
	Parcela, Parcelas      int
	Ref                    time.Time
	Status                 string
	PagaEm                 *time.Time
	LancamentoID           *uuid.UUID
}

const itemSelect = `SELECT i.id, i.fatura_id, i.cartao_id, i.natureza, i.descricao, i.competencia, i.valor, i.plano_conta_id, i.centro_custo_id, i.pessoa_id, i.grupo_id,
	i.parcela, i.parcelas, f.ref, f.status, f.paga_em, f.lancamento_id FROM cartao_itens i JOIN cartao_faturas f ON f.id = i.fatura_id`

func lerItem(r pgx.CollectableRow) (itemRow, error) {
	var x itemRow
	err := r.Scan(&x.ID, &x.FaturaID, &x.CartaoID, &x.Natureza, &x.Descricao, &x.Competencia, &x.Valor, &x.Plano, &x.Centro, &x.Pessoa, &x.Grupo, &x.Parcela, &x.Parcelas, &x.Ref, &x.Status, &x.PagaEm, &x.LancamentoID)
	return x, err
}

func carregarItem(ctx context.Context, tx pgx.Tx, id uuid.UUID) (itemRow, error) {
	rows, err := tx.Query(ctx, itemSelect+` WHERE i.id = $1`, id)
	if err != nil {
		return itemRow{}, err
	}
	x, err := pgx.CollectExactlyOneRow(rows, lerItem)
	if err == pgx.ErrNoRows {
		return x, apperr.NotFound("Item da fatura")
	}
	return x, err
}

// grupoDoItem devolve o item e, se for parcela, as demais parcelas do mesmo parcelamento (da mesma natureza), por parcela. Trava as faturas.
func grupoDoItem(ctx context.Context, tx pgx.Tx, x itemRow) ([]itemRow, error) {
	rows, err := tx.Query(ctx, itemSelect+` WHERE i.id = $1 OR ($2::uuid IS NOT NULL AND i.grupo_id = $2) ORDER BY i.parcela, f.ref FOR UPDATE OF f`, x.ID, x.Grupo)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, lerItem)
}

func nomeStatusFatura(st string) string {
	return map[string]string{faturaFechada: "fechada", faturaPaga: "paga"}[st]
}

// EstornarNoCartao lança o estorno de uma compra: o crédito abate a fatura (a da data do estorno) e a despesa, no mesmo plano e centro da compra.
// Não passa do que resta da compra. Na compra parcelada, o estorno total cancela as parcelas das faturas futuras ainda abertas (o que já foi
// cobrado vira crédito) e o parcial se espalha pelas parcelas que restam, n/N.
func (s *Service) EstornarNoCartao(ctx context.Context, itemID uuid.UUID, in EstornoCartaoInput) ([]FaturaCartaoItem, error) {
	if err := perms.Require(ctx, permLanc(Pagar, "criar")); err != nil {
		return nil, err
	}
	var out []FaturaCartaoItem
	err := idempotencia.Tx(ctx, s.db, &out, func(tx pgx.Tx) error {
		f := apperr.Fields{}
		data := br.HojeData()
		if strings.TrimSpace(in.Data) != "" {
			if d := num.Data(f, "data", in.Data, true); d != nil {
				data = *d
			}
		}
		valor := num.ValorPositivo(f, "valor", num.Moeda(f, "valor", in.Valor))
		if err := f.Err(); err != nil {
			return err
		}
		orig, err := carregarItem(ctx, tx, itemID)
		if err != nil {
			return err
		}
		c, err := carregarCartao(ctx, tx, orig.CartaoID, true)
		if err != nil {
			return err
		}
		if orig.Natureza != itemCompra {
			return apperr.Invalid(map[string]string{"item": "Somente compras podem ser estornadas."})
		}
		membros, err := grupoDoItem(ctx, tx, orig)
		if err != nil {
			return err
		}
		ancora := membros[0] // a primeira parcela fica: os estornos se ligam a ela
		ids := make([]uuid.UUID, len(membros))
		total := decimal.Zero
		for i, m := range membros {
			ids[i], total = m.ID, total.Add(m.Valor)
		}
		var estornado decimal.Decimal
		if err := tx.QueryRow(ctx, `SELECT coalesce(sum(valor), 0) FROM cartao_itens WHERE natureza = 'estorno' AND item_origem_id = ANY($1)`, ids).Scan(&estornado); err != nil {
			return err
		}
		restante := total.Sub(estornado)
		if valor.GreaterThan(restante) {
			return apperr.Invalid(map[string]string{"valor": fmt.Sprintf("O estorno excede o saldo da compra (%s).", br.Reais(restante))})
		}
		desc := strings.TrimSpace(in.Descricao)
		if desc == "" {
			desc = "Estorno: " + orig.Descricao
		}
		base := refDaCompra(data, c.Fecha)
		novo := func(ref, comp time.Time, v decimal.Decimal, k, m int, grupo *uuid.UUID) error {
			if err := conferirFechamento(ctx, tx, comp); err != nil {
				return err
			}
			faturaID, err := faturaParaItem(ctx, tx, c, ref)
			if err != nil {
				return err
			}
			it := novoItem{faturaID: faturaID, cartaoID: c.ID, loja: c.Loja, natureza: itemEstorno, data: data, competencia: comp, descricao: desc, valor: v, plano: orig.Plano,
				centro: orig.Centro, pessoa: orig.Pessoa, origem: &ancora.ID, grupo: grupo, parcela: k, parcelas: m}
			id, err := inserirItem(ctx, tx, it)
			if err != nil {
				return err
			}
			out = append(out, it.resumo(id))
			return nil
		}
		switch {
		case len(membros) == 1:
			return novo(base, data, valor, 1, 1, nil)
		case valor.Equal(restante): // total: as parcelas que ainda não foram cobradas (faturas futuras abertas) deixam de existir
			cancelado := decimal.Zero
			for _, m := range membros {
				if m.Parcela > 1 && m.Ref.After(base) && m.Status == faturaAberta {
					if err := conferirFechamento(ctx, tx, m.Competencia); err != nil {
						return err
					}
					if _, err := tx.Exec(ctx, `DELETE FROM cartao_itens WHERE id = $1`, m.ID); err != nil {
						return err
					}
					if err := audit.Log(ctx, tx, "cartao_item", m.ID, "cancelado_por_estorno", map[string]any{"valor": num.S2(m.Valor), "parcela": fmt.Sprintf("%d/%d", m.Parcela, m.Parcelas)}); err != nil {
						return err
					}
					cancelado = cancelado.Add(m.Valor)
				}
			}
			if resto := valor.Sub(cancelado); resto.IsPositive() {
				return novo(base, data, resto, 1, 1, nil)
			}
			return nil
		default: // parcial: espelha as parcelas que restam (as das faturas abertas, da fatura do estorno em diante)
			var alvo []itemRow
			for _, m := range membros {
				if !m.Ref.Before(base) && m.Status == faturaAberta {
					alvo = append(alvo, m)
				}
			}
			if len(alvo) <= 1 {
				return novo(base, data, valor, 1, 1, nil)
			}
			g := uuid.Must(uuid.NewV7())
			for k, v := range repartir(valor, iguais(len(alvo))) {
				if err := novo(alvo[k].Ref, alvo[k].Competencia, v, k+1, len(alvo), &g); err != nil {
					return err
				}
			}
			return nil
		}
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// EditarItemCartao muda a descrição, o plano de contas e o centro de custo de uma compra (e das demais parcelas do parcelamento), em qualquer
// situação da fatura: o fechamento do financeiro vale para o mês de cada parcela e, na fatura paga, para o dia do pagamento. A conta a pagar da
// fatura refaz o rateio. A mudança fica no histórico.
func (s *Service) EditarItemCartao(ctx context.Context, itemID uuid.UUID, in ItemCartaoInput) (FaturaCartaoItem, error) {
	var out FaturaCartaoItem
	if err := perms.Require(ctx, permLanc(Pagar, "editar")); err != nil {
		return out, err
	}
	desc := strings.TrimSpace(in.Descricao)
	f := apperr.Fields{}
	if desc == "" {
		f.Add("descricao", "Informe a descrição.")
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		x, err := carregarItem(ctx, tx, itemID)
		if err != nil {
			return err
		}
		if _, err := carregarCartao(ctx, tx, x.CartaoID, true); err != nil {
			return err
		}
		if x.Natureza == itemCredito {
			return apperr.Conflict("O crédito de fatura anterior não pode ser editado.")
		}
		if err := classificacaoItem(ctx, tx, f, in.PlanoContaID, in.CentroCustoID, nil); err != nil {
			return err
		}
		if err := f.Err(); err != nil {
			return err
		}
		alvos := []itemRow{x}
		if x.Natureza == itemCompra {
			if alvos, err = grupoDoItem(ctx, tx, x); err != nil {
				return err
			}
		}
		faturas := map[uuid.UUID]*uuid.UUID{}
		for _, a := range alvos {
			if err := conferirFechamento(ctx, tx, a.Competencia); err != nil {
				return err
			}
			if a.PagaEm != nil {
				if err := conferirFechamento(ctx, tx, *a.PagaEm); err != nil {
					return err
				}
			}
			faturas[a.FaturaID] = a.LancamentoID
		}
		for _, a := range alvos {
			if _, err := tx.Exec(ctx, `UPDATE cartao_itens SET descricao = $2, plano_conta_id = $3, centro_custo_id = $4 WHERE id = $1`, a.ID, desc, in.PlanoContaID, in.CentroCustoID); err != nil {
				return err
			}
			if err := audit.Log(ctx, tx, "cartao_item", a.ID, "editado", map[string]any{"de": map[string]any{"descricao": a.Descricao, "plano_conta_id": a.Plano, "centro_custo_id": a.Centro, "fatura_" + a.Status: true},
				"para": map[string]any{"descricao": desc, "plano_conta_id": in.PlanoContaID, "centro_custo_id": in.CentroCustoID}}); err != nil {
				return err
			}
		}
		for _, fat := range ordem.UUIDs(faturas) { // ordem fixa: as faturas travam sempre na mesma sequência (ROB-78)
			if lanc := faturas[fat]; lanc != nil {
				if err := sincronizarRateios(ctx, tx, fat, *lanc); err != nil {
					return err
				}
			}
		}
		out = FaturaCartaoItem{ID: x.ID, Natureza: x.Natureza, Descricao: desc, PlanoContaID: in.PlanoContaID, CentroCustoID: in.CentroCustoID}
		return nil
	})
	return out, err
}

// ExcluirItemCartao tira um item da fatura aberta. Parcela de um parcelamento sai junto com as demais (as faturas já fechadas não deixam:
// reabra antes). Compra com estorno e crédito de fatura anterior não se excluem.
func (s *Service) ExcluirItemCartao(ctx context.Context, itemID uuid.UUID) error {
	if err := perms.Require(ctx, permLanc(Pagar, "editar")); err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		x, err := carregarItem(ctx, tx, itemID)
		if err != nil {
			return err
		}
		if _, err := carregarCartao(ctx, tx, x.CartaoID, true); err != nil {
			return err
		}
		if x.Natureza == itemCredito {
			return apperr.Conflict("O crédito vem de uma fatura anterior de total negativo. Reabra aquela fatura para desfazê-lo.")
		}
		alvos, err := grupoDoItem(ctx, tx, x)
		if err != nil {
			return err
		}
		ids := make([]uuid.UUID, len(alvos))
		for i, a := range alvos {
			ids[i] = a.ID
		}
		var estornos int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM cartao_itens WHERE item_origem_id = ANY($1)`, ids).Scan(&estornos); err != nil {
			return err
		}
		if estornos > 0 {
			return apperr.Conflict("Esta compra tem estorno. Exclua o estorno antes.")
		}
		for _, a := range alvos {
			if a.Status != faturaAberta {
				return apperr.Conflict("A fatura deste item já está " + nomeStatusFatura(a.Status) + ". Reabra a fatura para alterar os itens.")
			}
			if err := conferirFechamento(ctx, tx, a.Competencia); err != nil {
				return err
			}
		}
		for _, a := range alvos {
			if _, err := tx.Exec(ctx, `DELETE FROM cartao_itens WHERE id = $1`, a.ID); err != nil {
				return err
			}
		}
		return audit.Log(ctx, tx, "cartao_item", itemID, "excluido", map[string]any{"descricao": x.Descricao, "itens_removidos": len(alvos)})
	})
}

// planoFatura é a conta do plano em que a conta a pagar da fatura nasce ("Pagamento de fatura de cartão", 1.5.3, fora da DRE); logo depois
// o rateio dos itens a reclassifica. Nasce na primeira fatura fechada. Se a empresa já usa o código 1.5.3 para outra coisa, recusa.
func planoFatura(ctx context.Context, tx pgx.Tx) (uuid.UUID, error) {
	var id uuid.UUID
	var nivel int
	var mov string
	err := tx.QueryRow(ctx, `SELECT id, nivel, movimentacao FROM plano_contas WHERE codigo = '1.5.3'`).Scan(&id, &nivel, &mov)
	if err == nil {
		if nivel != 3 || mov != movimentacao(Pagar) {
			return id, apperr.Conflict("A conta 1.5.3 do plano de contas não é uma conta de pagamento do último nível. Renomeie o código dela para a fatura do cartão poder usá-la.")
		}
		return id, nil
	}
	if err != pgx.ErrNoRows {
		return id, err
	}
	var pai uuid.UUID
	if err := tx.QueryRow(ctx, `SELECT id FROM plano_contas WHERE codigo = '1.5' AND nivel = 2`).Scan(&pai); err == pgx.ErrNoRows {
		return id, apperr.Conflict("A conta 1.5 do plano de contas não existe, e a fatura do cartão precisa dela para criar a conta 1.5.3. Recrie a conta 1.5 ou crie a 1.5.3 (conta de pagamento, último nível).")
	} else if err != nil {
		return id, err
	}
	id = uuid.Must(uuid.NewV7())
	_, err = tx.Exec(ctx, `INSERT INTO plano_contas (id, tenant_id, parent_id, codigo, nome, nivel, movimentacao, categoria_dre_id, sistema)
		VALUES ($1, app_tenant(), $2, '1.5.3', 'Pagamento de fatura de cartão', 3, 'pagamento', NULL, true)`, id, pai)
	return id, err
}

// sincronizarRateios classifica a conta a pagar da fatura pelos itens: uma linha de rateio por plano e centro (compras menos estornos), nos
// percentuais de cada um, para o contas a pagar, o demonstrativo do fluxo e a exportação do contador mostrarem a despesa de verdade. A DRE
// ignora a conta da fatura (origem fatura_cartao), então isto não conta duas vezes.
func sincronizarRateios(ctx context.Context, tx pgx.Tx, faturaID, lancID uuid.UUID) error {
	var total decimal.Decimal
	if err := tx.QueryRow(ctx, `SELECT valor FROM lancamentos WHERE id = $1`, lancID).Scan(&total); err != nil {
		return err
	}
	rows, err := tx.Query(ctx, `SELECT plano_conta_id, centro_custo_id, sum(CASE natureza WHEN 'compra' THEN valor ELSE -valor END) AS liquido
		FROM cartao_itens WHERE fatura_id = $1 AND natureza <> 'credito' GROUP BY 1, 2 HAVING sum(CASE natureza WHEN 'compra' THEN valor ELSE -valor END) > 0
		ORDER BY liquido DESC, plano_conta_id, centro_custo_id NULLS FIRST`, faturaID)
	if err != nil {
		return err
	}
	defer rows.Close()
	var linhas []linhaRateio
	var pesos []decimal.Decimal
	for rows.Next() {
		var l linhaRateio
		var liq decimal.Decimal
		if err := rows.Scan(&l.plano, &l.centro, &liq); err != nil {
			return err
		}
		linhas, pesos = append(linhas, l), append(pesos, liq)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	rows.Close()
	if len(linhas) == 0 {
		return nil
	}
	for i, p := range repartir(cem, pesos) {
		linhas[i].pct = p
	}
	if err := gravarRateio(ctx, tx, lancID, linhas, total); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE lancamentos SET plano_conta_id = $2, centro_custo_id = $3 WHERE id = $1`, lancID, linhas[0].plano, linhas[0].centro)
	return err
}

// FecharFatura fecha a fatura aberta e gera a conta a pagar única (soma dos itens), com o vencimento do cartão. Só vale a partir do dia do
// fechamento. Fatura de total zero fecha sem conta a pagar; de total negativo (estornos acima das compras) também, e o saldo credor segue para a
// fatura seguinte como um item de crédito.
func (s *Service) FecharFatura(ctx context.Context, id uuid.UUID) (FaturaCartao, error) {
	if err := perms.Require(ctx, permLanc(Pagar, "editar")); err != nil {
		return FaturaCartao{}, err
	}
	if err := perms.Require(ctx, permLanc(Pagar, "criar")); err != nil {
		return FaturaCartao{}, err
	}
	var out FaturaCartao
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		x, err := carregarFatura(ctx, tx, id, true)
		if err != nil {
			return err
		}
		if x.Status != faturaAberta {
			return apperr.Conflict("Esta fatura já está fechada.")
		}
		fech, _ := br.DataISO(x.Fechamento)
		venc, _ := br.DataISO(x.Vencimento)
		ref, _ := br.DataISO(x.Ref)
		if br.HojeData().Before(fech) {
			return apperr.Conflict("A fatura só pode ser fechada a partir do dia do fechamento (" + br.DataBRDe(fech) + ").")
		}
		var total decimal.Decimal
		if err := tx.QueryRow(ctx, `SELECT coalesce(sum(`+sinalItem("i")+`), 0) FROM cartao_itens i WHERE i.fatura_id = $1`, id).Scan(&total); err != nil {
			return err
		}
		c, err := carregarCartao(ctx, tx, x.CartaoID, true)
		if err != nil {
			return err
		}
		if !total.IsPositive() { // nada a pagar: a fatura nasce quitada, sem conta a pagar
			if total.IsNegative() { // o saldo credor abate a fatura seguinte
				prox, err := faturaParaItem(ctx, tx, c, ref.AddDate(0, 1, 0))
				if err != nil {
					return err
				}
				plano, err := planoFatura(ctx, tx)
				if err != nil {
					return err
				}
				if _, err := inserirItem(ctx, tx, novoItem{faturaID: prox, cartaoID: c.ID, loja: c.Loja, natureza: itemCredito, data: fech, competencia: fech,
					descricao: "Crédito da fatura " + c.Nome + " " + rotuloMes(ref), valor: total.Neg(), plano: plano, creditoDe: &id, parcela: 1, parcelas: 1}); err != nil {
					return err
				}
			}
			if _, err := tx.Exec(ctx, `UPDATE cartao_faturas SET status = 'paga', total = $3, fechada_em = now(), paga_em = $2, updated_at = now() WHERE id = $1`, id, br.HojeData(), total); err != nil {
				return err
			}
			if err := audit.Log(ctx, tx, "cartao_fatura", id, "fechada", map[string]any{"total": num.S2(total), "credito_para_a_proxima": total.IsNegative()}); err != nil {
				return err
			}
			out, err = carregarFatura(ctx, tx, id, false)
			return err
		}
		plano, err := planoFatura(ctx, tx)
		if err != nil {
			return err
		}
		forma, err := formaDaParcela(ctx, tx, Pagar, ParcelaOrigem{})
		if err != nil {
			return err
		}
		var conta uuid.UUID
		if c.ContaPagamento != nil {
			conta = *c.ContaPagamento
		} else if conta, err = contaDaForma(ctx, tx, forma, c.Loja); err != nil {
			return err
		}
		sit, err := situacaoPendente(ctx, tx)
		if err != nil {
			return err
		}
		desc := fmt.Sprintf("Fatura %s %s", c.Nome, rotuloMes(venc))
		lancID, numero, err := inserir(ctx, tx, novoLancamento{tipo: Pagar, loja: c.Loja, d: dados{descricao: desc, competencia: br.HojeData(), vencimento: venc, valor: total,
			plano: plano, forma: forma.id, conta: conta}, valor: total, vencimento: venc, parcela: 1, parcelas: 1, origem: origemFatura, origemID: &id, situacao: sit})
		if err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "lancamento", lancID, "criado", map[string]any{"numero": numero, "origem": origemFatura, "documento": desc, "valor": num.S2(total)}); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE cartao_faturas SET status = 'fechada', total = $2, lancamento_id = $3, fechada_em = now(), updated_at = now() WHERE id = $1`, id, total, lancID); err != nil {
			return err
		}
		if err := sincronizarRateios(ctx, tx, id, lancID); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "cartao_fatura", id, "fechada", map[string]any{"total": num.S2(total), "lancamento_id": lancID}); err != nil {
			return err
		}
		out, err = carregarFatura(ctx, tx, id, false)
		return err
	})
	return out, err
}

// ReabrirFatura desfaz o fechamento de uma fatura que ainda não foi paga: a conta a pagar sai e a fatura volta a receber itens. Barra
// quando algum item (ou a conta a pagar) cai em período fechado do financeiro. A fatura que fechou com saldo credor só reabre se a fatura
// seguinte ainda está aberta (o crédito sai dela).
func (s *Service) ReabrirFatura(ctx context.Context, id uuid.UUID) (FaturaCartao, error) {
	if err := perms.Require(ctx, permLanc(Pagar, "editar")); err != nil {
		return FaturaCartao{}, err
	}
	var out FaturaCartao
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		x, err := carregarFatura(ctx, tx, id, true)
		if err != nil {
			return err
		}
		if x.Status == faturaAberta || (x.Status == faturaPaga && x.LancamentoID != nil) {
			return apperr.Conflict(map[string]string{faturaAberta: "Esta fatura já está aberta.", faturaPaga: "A fatura está paga. Estorne o pagamento da conta a pagar antes de reabri-la."}[x.Status])
		}
		rows, err := tx.Query(ctx, `SELECT DISTINCT competencia FROM cartao_itens WHERE fatura_id = $1`, id)
		if err != nil {
			return err
		}
		comps, err := pgx.CollectRows(rows, pgx.RowTo[time.Time])
		if err != nil {
			return err
		}
		for _, c := range comps {
			if err := conferirFechamento(ctx, tx, c); err != nil {
				return err
			}
		}
		var naoAbertas int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM cartao_itens i JOIN cartao_faturas f ON f.id = i.fatura_id WHERE i.credito_de_fatura_id = $1 AND f.status <> 'aberta'`, id).Scan(&naoAbertas); err != nil {
			return err
		}
		if naoAbertas > 0 {
			return apperr.Conflict("O saldo credor desta fatura já está em uma fatura seguinte fechada. Reabra aquela primeiro.")
		}
		if _, err := tx.Exec(ctx, `DELETE FROM cartao_itens WHERE credito_de_fatura_id = $1`, id); err != nil {
			return err
		}
		if x.LancamentoID != nil {
			l, err := carregar(ctx, tx, Pagar, *x.LancamentoID, true)
			if err != nil {
				return err
			}
			if l.Pago.IsPositive() {
				return apperr.Conflict("A conta a pagar da fatura tem baixa. Estorne o pagamento antes de reabrir.")
			}
			if err := conferirFechamento(ctx, tx, l.Competencia); err != nil {
				return err
			}
			if err := boletoAtivoImpede(ctx, tx, l.ID, "reabrir a fatura"); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE cartao_faturas SET lancamento_id = NULL WHERE id = $1`, id); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE lancamentos SET deleted_at = now(), updated_at = now() WHERE id = $1`, l.ID); err != nil {
				return err
			}
			if err := audit.Log(ctx, tx, "lancamento", l.ID, "excluido", map[string]any{"numero": l.Numero, "motivo": "fatura reaberta"}); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE cartao_faturas SET status = 'aberta', total = NULL, fechada_em = NULL, paga_em = NULL, updated_at = now() WHERE id = $1`, id); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "cartao_fatura", id, "reaberta", nil); err != nil {
			return err
		}
		out, err = carregarFatura(ctx, tx, id, false)
		return err
	})
	return out, err
}

// PagarFatura baixa a conta a pagar da fatura pelo mesmo caminho da baixa de sempre (permissão de baixar, alçada, período fechado). A
// fatura se paga inteira: o recalcular da baixa a marca como paga.
func (s *Service) PagarFatura(ctx context.Context, id uuid.UUID, in LancamentoBaixaInput) (FaturaCartao, error) {
	if err := permVerCartao(ctx); err != nil {
		return FaturaCartao{}, err
	}
	var lancID *uuid.UUID
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		x, err := carregarFatura(ctx, tx, id, false)
		if err != nil {
			return err
		}
		switch {
		case x.Status == faturaAberta:
			return apperr.Conflict("Feche a fatura antes de pagá-la.")
		case x.Status == faturaPaga:
			return apperr.Conflict("Esta fatura já está paga.")
		}
		lancID = x.LancamentoID
		return nil
	}); err != nil {
		return FaturaCartao{}, err
	}
	if lancID == nil {
		return FaturaCartao{}, apperr.Conflict("Esta fatura não tem conta a pagar.")
	}
	if _, err := s.Baixar(ctx, Pagar, *lancID, in); err != nil {
		return FaturaCartao{}, err
	}
	return s.ObterFatura(ctx, id)
}

// atualizarVencimentoFatura é a única edição que a conta a pagar de uma fatura aceita (o banco muda a data, o feriado empurra o dia): só o
// vencimento, com a fatura ainda fechada. Os demais campos têm de vir como estão.
func atualizarVencimentoFatura(ctx context.Context, tx pgx.Tx, antes linha, in LancamentoInput) error {
	f := apperr.Fields{}
	v := num.Data(f, "vencimento", in.Vencimento, true)
	if v == nil {
		return f.Err()
	}
	if !num.Moeda(apperr.Fields{}, "valor", in.Valor).Equal(antes.Valor) || strings.TrimSpace(in.Descricao) != antes.Descricao {
		return apperr.Conflict("Esta conta vem da fatura do cartão: só o vencimento pode ser alterado. Itens e valor são alterados na fatura.")
	}
	if antes.Pago.IsPositive() || antes.Quitado {
		return apperr.Conflict("A fatura já foi paga; o vencimento não pode mais ser alterado.")
	}
	if !antes.PermiteEdicao {
		return apperr.Conflict("A situação " + antes.SituacaoNome + " bloqueia a edição deste lançamento.")
	}
	if err := conferirFechamento(ctx, tx, antes.Competencia); err != nil {
		return err
	}
	if antes.OrigemID == nil {
		return apperr.Conflict("A fatura desta conta não foi encontrada.")
	}
	if _, err := tx.Exec(ctx, `UPDATE lancamentos SET vencimento = $2, updated_at = now() WHERE id = $1`, antes.ID, *v); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE cartao_faturas SET vencimento = $2, updated_at = now() WHERE id = $1`, *antes.OrigemID, *v); err != nil {
		return err
	}
	return audit.Log(ctx, tx, "lancamento", antes.ID, "atualizado", map[string]any{"vencimento": map[string]any{"de": antes.Vencimento.Format("2006-01-02"), "para": v.Format("2006-01-02")}})
}

// sincronizarFatura reflete na fatura o estado da conta a pagar que ela gerou (chamado pelo recalcular de toda baixa e estorno de baixa).
// Só mexe em conta a pagar de origem fatura_cartao.
func sincronizarFatura(ctx context.Context, tx pgx.Tx, lancID uuid.UUID, quitado bool, data *time.Time) error {
	status := faturaFechada
	var pagaEm *time.Time
	if quitado {
		status, pagaEm = faturaPaga, data
	}
	_, err := tx.Exec(ctx, `UPDATE cartao_faturas f SET status = $2, paga_em = $3, updated_at = now()
		WHERE f.lancamento_id = $1 AND (f.status <> $2 OR f.paga_em IS DISTINCT FROM $3)
		  AND EXISTS (SELECT 1 FROM lancamentos l WHERE l.id = $1 AND l.origem = 'fatura_cartao')`, lancID, status, pagaEm)
	return err
}

// faturaAbertaDia soma as faturas ainda abertas que vencem num dia (n faturas, total líquido dos itens).
type faturaAbertaDia struct {
	vencimento time.Time
	n          int
	total      decimal.Decimal
}

// faturasAbertasPorDia lista, por vencimento, as faturas ainda abertas do período: ainda não são conta a pagar, mas o dinheiro vai sair no vencimento.
func faturasAbertasPorDia(ctx context.Context, tx pgx.Tx, ini, fim time.Time, lojas []uuid.UUID) ([]faturaAbertaDia, error) {
	rows, err := tx.Query(ctx, `SELECT t.vencimento, count(*)::int, coalesce(sum(t.liquido), 0) FROM (
			SELECT f.id, f.vencimento, sum(`+sinalItem("i")+`) AS liquido FROM cartao_faturas f JOIN cartoes c ON c.id = f.cartao_id JOIN cartao_itens i ON i.fatura_id = f.id
			WHERE f.status = 'aberta' AND f.vencimento BETWEEN $1 AND $2 AND ($3::uuid[] IS NULL OR c.loja_id = ANY($3)) GROUP BY f.id, f.vencimento HAVING sum(`+sinalItem("i")+`) > 0) t
		GROUP BY t.vencimento ORDER BY t.vencimento`, ini, fim, lojas)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []faturaAbertaDia
	for rows.Next() {
		var d faturaAbertaDia
		if err := rows.Scan(&d.vencimento, &d.n, &d.total); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// faturasAbertasPrevisao soma as faturas ainda abertas que vencem no período (o fluxo de caixa e a projeção usam a mesma leitura).
func faturasAbertasPrevisao(ctx context.Context, tx pgx.Tx, ini, fim time.Time, lojas []uuid.UUID) (n int, total decimal.Decimal, err error) {
	dias, err := faturasAbertasPorDia(ctx, tx, ini, fim, lojas)
	for _, d := range dias {
		n += d.n
		total = total.Add(d.total)
	}
	return n, total, err
}

// ---------- DRE ----------

// fatosCartao lê os itens das faturas como fatos da DRE: pela competência, no mês do item; pela movimentação, no dia em que a fatura foi paga
// (o dinheiro saiu). Compra é despesa e estorno abate a despesa (entra como o sentido contrário). O crédito de fatura anterior não entra: o
// estorno que o gerou já abateu a despesa.
//
// Pela movimentação só há item de fatura paga, então o filtro de situação "em aberto" e "em atraso" não acha nada (como uma conta sem baixa
// também não aparece na DRE de caixa); eles valem pela competência, e olham o vencimento da fatura.
func fatosCartao(ctx context.Context, tx pgx.Tx, porCompetencia bool, ini, fim time.Time, lojas []uuid.UUID, filtrarLojas bool, situacao string) ([]fatoDRE, error) {
	dataSQL := `f.paga_em`
	cond := `i.natureza <> 'credito' AND f.status = 'paga' AND f.paga_em IS NOT NULL AND f.paga_em >= $1 AND f.paga_em <= $2`
	if porCompetencia {
		dataSQL = `i.competencia`
		cond = `i.natureza <> 'credito' AND i.competencia >= $1 AND i.competencia <= $2`
	}
	switch situacao {
	case "pago":
		cond += ` AND f.status = 'paga'`
	case "em_aberto":
		cond += ` AND f.status <> 'paga' AND f.vencimento >= ` + hojeSQL()
	case "em_atraso":
		cond += ` AND f.status <> 'paga' AND f.vencimento < ` + hojeSQL()
	}
	args := []any{ini, fim}
	if filtrarLojas {
		args = append(args, lojas)
		cond += ` AND i.loja_id = ANY($3)`
	}
	rows, err := tx.Query(ctx, `SELECT i.id, CASE i.natureza WHEN 'estorno' THEN 'receber' ELSE 'pagar' END, `+dataSQL+`, i.valor, i.plano_conta_id, i.centro_custo_id
		FROM cartao_itens i JOIN cartao_faturas f ON f.id = i.fatura_id WHERE `+cond, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []fatoDRE
	for rows.Next() {
		ft := fatoDRE{}
		var plano uuid.UUID
		var centro *uuid.UUID
		if err := rows.Scan(&ft.id, &ft.tipo, &ft.data, &ft.total, &plano, &centro); err != nil { // ft.id é o item da fatura
			return nil, err
		}
		ft.origem = origemDRECartao
		ft.linhas = []linhaFato{{plano: plano, centro: centro, pct: decimal.NewFromInt(100)}}
		out = append(out, ft)
	}
	return out, rows.Err()
}
