package vendas

import (
	"context"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/financeiro"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
)

// COMIS-01: fechamento e pagamento de comissões. O CÁLCULO é o do relatório (ComissoesTx, V-06): o fechamento só congela o que o
// relatório mostra para o período, gera uma conta a pagar por vendedor pelo caminho comum do Financeiro (CriarEmTx) e marca cada
// venda como comissionada. Venda de comissão integral já fechada não entra de novo; devolução que chega depois do fechamento vira
// desconto no fechamento seguinte (só o estorno de devolução reduz a comissão: a comissão de pedido feito fica com quem vendeu).
const (
	permComissoesFechar = "vendas.comissoes.fechar"
	planoComissoes      = "1.2.1" // «Comissão de vendedores» do plano de contas de fábrica
)

// ComFinanceiro liga o service do Financeiro, que cria e cancela a conta a pagar do fechamento (sem ele o fechamento é recusado).
func (s *Service) ComFinanceiro(f *financeiro.Service) { s.fin = f }

type FiltroPreviaFechamento struct {
	De         string `query:"de" doc:"Primeiro dia do período (AAAA-MM-DD)"`
	Ate        string `query:"ate" doc:"Último dia do período (AAAA-MM-DD, até hoje)"`
	VendedorID string `query:"vendedor_id" doc:"Apenas um vendedor (funcionário). Vazio: todos"`
}

type FecharComissoesInput struct {
	De          string      `json:"de" doc:"Primeiro dia do período (AAAA-MM-DD)"`
	Ate         string      `json:"ate" doc:"Último dia do período (AAAA-MM-DD, até hoje)"`
	VendedorIDs []uuid.UUID `json:"vendedor_ids,omitempty" maxItems:"1000" required:"false" doc:"Vendedores a fechar. Vazio: todos os que têm saldo no período"`
}

type FechamentoComissao struct {
	ID               uuid.UUID  `json:"id"`
	VendedorID       uuid.UUID  `json:"vendedor_id"`
	VendedorNome     string     `json:"vendedor_nome"`
	De               string     `json:"de"`
	Ate              string     `json:"ate"`
	Bruto            string     `json:"bruto"`
	Estornos         string     `json:"estornos"`
	SaldoAnterior    string     `json:"saldo_anterior" doc:"Saldo a descontar de fechamentos anteriores que entrou neste"`
	Total            string     `json:"total"`
	ValorPago        string     `json:"valor_pago" doc:"Quanto da conta a pagar já foi pago"`
	QtdVendas        int        `json:"qtd_vendas"`
	QtdEstornos      int        `json:"qtd_estornos"`
	LancamentoID     uuid.UUID  `json:"lancamento_id" doc:"Conta a pagar gerada"`
	LancamentoNumero int64      `json:"lancamento_numero"`
	Pagamento        string     `json:"pagamento" enum:"em_aberto,parcial,pago,cancelado"`
	FechadoPor       string     `json:"fechado_por"`
	FechadoEm        time.Time  `json:"fechado_em"`
	DesfeitoPor      string     `json:"desfeito_por,omitempty"`
	DesfeitoEm       *time.Time `json:"desfeito_em"`
	PodeDesfazer     bool       `json:"pode_desfazer" doc:"Apenas enquanto a conta a pagar não tiver baixa"`
	lojaDaConta      uuid.UUID  // loja da conta a pagar
}

type FiltroFechamentos struct {
	VendedorID string `query:"vendedor_id" doc:"Apenas um vendedor. Quem não vê todos vê apenas os próprios"`
	Situacao   string `query:"situacao" enum:"ativos,desfeitos,todos" doc:"Padrão: ativos"`
}

func periodoFechamento(f apperr.Fields, de, ate string) (time.Time, time.Time) {
	d, a := num.Data(f, "de", de, true), num.Data(f, "ate", ate, true)
	if d == nil || a == nil {
		return time.Time{}, time.Time{}
	}
	hoje, _ := br.DataISO(br.Hoje())
	if a.Before(*d) {
		f.Add("ate", "A data final não pode ser anterior à inicial.")
	}
	if a.After(hoje) {
		f.Add("ate", "É possível fechar apenas períodos até hoje.")
	}
	return *d, *a
}

// PreviaFechamento mostra o que o fechamento congelaria, sem gravar nada.
func (s *Service) PreviaFechamento(ctx context.Context, fl FiltroPreviaFechamento) (PreviaFechamento, error) {
	var out PreviaFechamento
	if err := perms.Require(ctx, permComissoes+"|"+permComissoesTodos); err != nil { // só leitura: a própria prévia (chave de API incluída) ou a de todos
		return out, err
	}
	err := s.db.LeituraConsistente(ctx, func(tx pgx.Tx) error {
		var vendedor *uuid.UUID
		if fl.VendedorID != "" {
			id, err := uuid.Parse(fl.VendedorID)
			if err != nil {
				return apperr.Invalid(map[string]string{"vendedor_id": "Vendedor inválido."})
			}
			vendedor = &id
		}
		// sem «todos», o escopo já limita aqui: a prévia busca também saldos, devoluções tardias e avisos por vendedor, que só
		// ficam restritos se a lista chegar a previaFechamentoTx.
		pred, err := acesso.Escopo(ctx, tx, acesso.DomComissoes, acesso.OpVer)
		if err != nil {
			return err
		}
		vendedores, err := pred.VendedoresVisiveis(vendedor, "Seu usuário não está vinculado a um funcionário; por isso não há prévia a exibir.", "Você pode consultar apenas a própria prévia.")
		if err != nil {
			return err
		}
		out, err = previaFechamentoTx(ctx, tx, fl.De, fl.Ate, fl.VendedorID, vendedores)
		return err
	})
	return out, err
}

// vendasFechadas: as vendas que já estão num fechamento (ou saldo) ativo, com a liberação com que foram pagas ("integral" vale mais que "parcial").
// Cobre também o vendedor que mudou de «ao receber» para «integral»: a venda paga em parcelas não é paga de novo.
func vendasFechadas(ctx context.Context, tx pgx.Tx) (map[uuid.UUID]string, error) {
	rows, err := tx.Query(ctx, `SELECT pedido_id, CASE WHEN bool_or(liberacao = 'integral') THEN 'integral' ELSE 'parcial' END FROM comissao_fechamento_itens
		WHERE desfeito_em IS NULL AND estorno_de_devolucao_id IS NULL GROUP BY pedido_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	m := map[uuid.UUID]string{}
	for rows.Next() {
		var id uuid.UUID
		var l string
		if err := rows.Scan(&id, &l); err != nil {
			return nil, err
		}
		m[id] = l
	}
	return m, rows.Err()
}

func estornosFechados(ctx context.Context, tx pgx.Tx) (map[uuid.UUID]bool, error) {
	rows, err := tx.Query(ctx, `SELECT estorno_de_devolucao_id FROM comissao_fechamento_itens WHERE desfeito_em IS NULL AND estorno_de_devolucao_id IS NOT NULL`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	m := map[uuid.UUID]bool{}
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		m[id] = true
	}
	return m, rows.Err()
}

const fechamentoSQL = `SELECT f.id, f.vendedor_id, fu.nome, f.periodo_de, f.periodo_ate, f.bruto, f.estornos, f.saldo_anterior, f.total,
	(SELECT count(*) FROM comissao_fechamento_itens i WHERE i.fechamento_id = f.id AND i.estorno_de_devolucao_id IS NULL),
	(SELECT count(*) FROM comissao_fechamento_itens i WHERE i.fechamento_id = f.id AND i.estorno_de_devolucao_id IS NOT NULL),
	f.lancamento_id, l.numero, l.valor_pago, l.cancelado_em IS NOT NULL, f.fechado_por, f.fechado_em, coalesce(f.desfeito_por, ''), f.desfeito_em, l.loja_id
	FROM comissao_fechamentos f JOIN funcionarios fu ON fu.id = f.vendedor_id JOIN lancamentos l ON l.id = f.lancamento_id`

func lerFechamento(r pgx.Row) (FechamentoComissao, error) {
	var x FechamentoComissao
	var de, ate time.Time
	var bruto, estornos, anterior, total, pago decimal.Decimal
	var cancelado bool
	if err := r.Scan(&x.ID, &x.VendedorID, &x.VendedorNome, &de, &ate, &bruto, &estornos, &anterior, &total, &x.QtdVendas, &x.QtdEstornos,
		&x.LancamentoID, &x.LancamentoNumero, &pago, &cancelado, &x.FechadoPor, &x.FechadoEm, &x.DesfeitoPor, &x.DesfeitoEm, &x.lojaDaConta); err != nil {
		return x, err
	}
	x.De, x.Ate = de.Format("2006-01-02"), ate.Format("2006-01-02")
	x.Bruto, x.Estornos, x.SaldoAnterior, x.Total, x.ValorPago = num.S2(bruto), num.S2(estornos), num.S2(anterior), num.S2(total), num.S2(pago)
	switch {
	case cancelado:
		x.Pagamento = "cancelado"
	case pago.GreaterThanOrEqual(total):
		x.Pagamento = "pago"
	case pago.IsPositive():
		x.Pagamento = "parcial"
	default:
		x.Pagamento = "em_aberto"
	}
	x.PodeDesfazer = x.DesfeitoEm == nil && !pago.IsPositive()
	return x, nil
}

func obterFechamento(ctx context.Context, tx pgx.Tx, id uuid.UUID) (FechamentoComissao, error) {
	x, err := lerFechamento(tx.QueryRow(ctx, fechamentoSQL+` WHERE f.id = $1`, id))
	if err == pgx.ErrNoRows {
		return x, apperr.NotFound("Fechamento")
	}
	return x, err
}

// ListarFechamentos: quem tem «todos» vê os de todos os vendedores; quem só vê a própria comissão enxerga apenas os seus.
func (s *Service) ListarFechamentos(ctx context.Context, fl FiltroFechamentos) ([]FechamentoComissao, error) {
	if err := perms.Require(ctx, permComissoes+"|"+permComissoesTodos+"|"+permComissoesFechar); err != nil {
		return nil, err
	}
	out := []FechamentoComissao{}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		f := apperr.Fields{}
		var vendedor *uuid.UUID
		if fl.VendedorID != "" {
			id, err := uuid.Parse(fl.VendedorID)
			if err != nil {
				return apperr.Invalid(map[string]string{"vendedor_id": "Vendedor inválido."})
			}
			vendedor = &id
		}
		pred, err := acesso.Escopo(ctx, tx, acesso.DomComissoes, acesso.OpVer)
		if err != nil {
			return err
		}
		vendedores, err := pred.VendedoresVisiveis(vendedor, "Seu usuário não está vinculado a um funcionário; por isso não há fechamento a exibir.", "Você pode consultar apenas os próprios fechamentos.")
		if err != nil {
			return err
		}
		if !pred.Restrito() && vendedor != nil {
			if err := confere(ctx, tx, f, "vendedor_id", "funcionarios", *vendedor); err != nil {
				return err
			}
			if err := f.Err(); err != nil {
				return err
			}
		}
		lojas, restrito, err := perms.Restrito(ctx, tx)
		if err != nil {
			return err
		}
		// A conta a pagar nasce na loja ativa de quem fechou, não na do vendedor: o próprio fechamento aparece sempre, e quem o escopo
		// de registro já limita a vendedores (o próprio ou a equipe) não é filtrado por loja.
		var proprio *uuid.UUID
		if id, ok, err := db.FuncionarioDoUsuario(ctx, tx, authctx.Atual(ctx).Beneficiado()); err != nil {
			return err
		} else if ok {
			proprio = &id
		}
		rows, err := tx.Query(ctx, fechamentoSQL+` WHERE ($1::uuid[] IS NULL OR f.vendedor_id = ANY($1))
			AND (($2 = 'ativos' AND f.desfeito_em IS NULL) OR ($2 = 'desfeitos' AND f.desfeito_em IS NOT NULL) OR $2 = 'todos')
			AND (NOT $3::boolean OR l.loja_id = ANY($4) OR f.vendedor_id = $5)
			ORDER BY f.periodo_ate DESC, fu.nome, f.fechado_em DESC`, vendedores, valorOu(fl.Situacao, "ativos"), restrito && !pred.Restrito(), lojas, proprio)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			x, err := lerFechamento(rows)
			if err != nil {
				return err
			}
			if !perms.Has(ctx, permComissoesFechar) || (restrito && !slices.Contains(lojas, x.lojaDaConta)) { // desfazer cancela a conta da outra loja
				x.PodeDesfazer = false
			}
			out = append(out, x)
		}
		return rows.Err()
	})
	return out, err
}

func valorOu(v, padrao string) string {
	if v == "" {
		return padrao
	}
	return v
}

// DesfazerFechamento cancela a conta a pagar (pelo caminho normal do Financeiro) e libera as vendas e os estornos para um novo
// fechamento. Só vale enquanto a conta a pagar não tiver baixa; nada é apagado.
func (s *Service) DesfazerFechamento(ctx context.Context, id uuid.UUID) (FechamentoComissao, error) {
	var out FechamentoComissao
	if err := exigirFechar(ctx, "financeiro.pagar.editar"); err != nil {
		return out, err
	}
	if s.fin == nil {
		return out, apperr.Conflict("O Financeiro não está disponível para cancelar a conta a pagar.")
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var lanc, loja uuid.UUID
		var desfeito *time.Time
		err := tx.QueryRow(ctx, `SELECT f.lancamento_id, l.loja_id, f.desfeito_em FROM comissao_fechamentos f JOIN lancamentos l ON l.id = f.lancamento_id WHERE f.id = $1 FOR UPDATE OF f`, id).Scan(&lanc, &loja, &desfeito)
		if err == pgx.ErrNoRows {
			return apperr.NotFound("Fechamento")
		}
		if err != nil {
			return err
		}
		if err := perms.RequireLoja(ctx, tx, loja); err != nil {
			return err
		}
		if desfeito != nil {
			return apperr.Conflict("Este fechamento já foi desfeito.")
		}
		var cancelado bool
		if err := tx.QueryRow(ctx, `SELECT cancelado_em IS NOT NULL FROM lancamentos WHERE id = $1`, lanc).Scan(&cancelado); err != nil {
			return err
		}
		if !cancelado {
			var pago decimal.Decimal
			if err := tx.QueryRow(ctx, `SELECT valor_pago FROM lancamentos WHERE id = $1`, lanc).Scan(&pago); err != nil {
				return err
			}
			if pago.IsPositive() {
				return apperr.Conflict("A conta a pagar deste fechamento já tem baixa: cancele o pagamento no Financeiro antes de desfazer o fechamento.")
			}
			// outros impedimentos (período contábil fechado, boleto ativo) voltam com a mensagem do Financeiro
			if _, err := s.fin.CancelarEmTx(ctx, tx, financeiro.Pagar, lanc); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE comissao_fechamento_itens SET desfeito_em = now() WHERE fechamento_id = $1`, id); err != nil {
			return err
		}
		// o saldo a descontar que este fechamento consumiu volta a valer
		if _, err := tx.Exec(ctx, `UPDATE comissao_saldos SET consumido_fechamento_id = NULL WHERE consumido_fechamento_id = $1`, id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE comissao_fechamentos SET desfeito_em = now(), desfeito_por = $2 WHERE id = $1`, id, authctx.Atual(ctx).Nome); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "comissao_fechamento", id, "desfeito", nil); err != nil {
			return err
		}
		out, err = obterFechamento(ctx, tx, id)
		return err
	})
	return out, err
}

// FechamentosDosPedidosTx devolve, por venda, a data em que a comissão foi fechada (a do fechamento ativo mais recente): é a coluna
// «Fechado em» do relatório de comissões. Venda sem fechamento não aparece no mapa.
func FechamentosDosPedidosTx(ctx context.Context, tx pgx.Tx, pedidos []uuid.UUID) (map[uuid.UUID]string, error) {
	out := map[uuid.UUID]string{}
	if len(pedidos) == 0 {
		return out, nil
	}
	rows, err := tx.Query(ctx, `SELECT i.pedido_id, (max(f.fechado_em) AT TIME ZONE 'America/Sao_Paulo')::date FROM comissao_fechamento_itens i JOIN comissao_fechamentos f ON f.id = i.fechamento_id
		WHERE i.desfeito_em IS NULL AND i.estorno_de_devolucao_id IS NULL AND i.pedido_id = ANY($1) GROUP BY i.pedido_id`, pedidos)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id uuid.UUID
		var d time.Time
		if err := rows.Scan(&id, &d); err != nil {
			return nil, err
		}
		out[id] = d.Format("2006-01-02")
	}
	return out, rows.Err()
}
