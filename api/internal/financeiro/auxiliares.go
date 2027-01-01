package financeiro

import (
	"context"
	"fmt"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/implantacao"
	"nitrous/api/internal/platform/texto"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/numeracao"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/edicao"
	"nitrous/api/internal/platform/modelosemail"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/sqlforma"
)

// ---------- Situações do lançamento ----------

type FinSituacao struct {
	ID               uuid.UUID   `json:"id"`
	Nome             string      `json:"nome"`
	Cor              string      `json:"cor" enum:"cinza,azul,verde,amarelo,laranja,vermelho,roxo"`
	Padrao           bool        `json:"padrao" doc:"Entre as pendentes, a sugerida em todo lançamento novo; entre as quitadas, a usada quando uma baixa quita o lançamento"`
	Quitado          bool        `json:"quitado" doc:"Conta como pago/recebido nos cartões e no fluxo de caixa"`
	PermiteEdicao    bool        `json:"permite_edicao" doc:"Se falso, o lançamento fica bloqueado nesta situação"`
	ExibirListagem   bool        `json:"exibir_listagem"`
	Sistema          bool        `json:"sistema" doc:"Situação de fábrica (Em aberto e Confirmado): não pode ser excluída"`
	GruposBloqueados []uuid.UUID `json:"grupos_bloqueados"`
	Ordem            int         `json:"ordem"`
	EmUso            int         `json:"em_uso" readOnly:"true"`
	AtualizadoEm     time.Time   `json:"atualizado_em" readOnly:"true"`
}

type FinSituacaoInput struct {
	edicao.Precondicao
	Nome             string      `json:"nome" minLength:"1" maxLength:"40"`
	Cor              string      `json:"cor" enum:"cinza,azul,verde,amarelo,laranja,vermelho,roxo"`
	Quitado          bool        `json:"quitado,omitempty" required:"false"`
	Padrao           bool        `json:"padrao,omitempty" required:"false"`
	PermiteEdicao    *bool       `json:"permite_edicao,omitempty" required:"false"`
	ExibirListagem   *bool       `json:"exibir_listagem,omitempty" required:"false"`
	GruposBloqueados []uuid.UUID `json:"grupos_bloqueados,omitempty" maxItems:"500" required:"false"`
}

const situacaoCols = `s.id, s.nome, s.cor, s.padrao, s.quitado, s.permite_edicao, s.exibir_listagem, s.sistema, s.grupos_bloqueados, s.ordem,
	(SELECT count(*) FROM lancamentos l WHERE l.situacao_id = s.id AND l.deleted_at IS NULL)::int, s.updated_at`

func (s *Service) ListarSituacoes(ctx context.Context) ([]FinSituacao, error) {
	if err := podeVerAux(ctx); err != nil {
		return nil, err
	}
	var out []FinSituacao
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT `+situacaoCols+` FROM situacoes_financeiro s ORDER BY s.ordem, s.nome`)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, pgx.RowToStructByPos[FinSituacao])
		return err
	})
	if out == nil {
		out = []FinSituacao{}
	}
	return out, err
}

func obterSituacao(ctx context.Context, tx pgx.Tx, id uuid.UUID) (FinSituacao, error) {
	rows, err := tx.Query(ctx, `SELECT `+situacaoCols+` FROM situacoes_financeiro s WHERE s.id = $1`, id)
	if err != nil {
		return FinSituacao{}, err
	}
	sc, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[FinSituacao])
	if err == pgx.ErrNoRows {
		return sc, apperr.NotFound("Situação")
	}
	return sc, err
}

func (s *Service) SalvarSituacao(ctx context.Context, id uuid.UUID, in FinSituacaoInput) (FinSituacao, error) {
	if err := perms.Require(ctx, perms.CriarOuEditar("financeiro.auxiliares", id)); err != nil {
		return FinSituacao{}, err
	}
	if f := (apperr.Fields{}); !texto.CabeLista(f, "grupos_bloqueados", len(in.GruposBloqueados), texto.MaxOpcoes, "A lista de grupos") {
		return FinSituacao{}, f.Err()
	}
	in.Nome = strings.TrimSpace(in.Nome)
	if in.Nome == "" {
		return FinSituacao{}, apperr.Invalid(map[string]string{"nome": "Informe o nome."})
	}
	b := func(p *bool) bool { return p == nil || *p }
	if in.GruposBloqueados == nil {
		in.GruposBloqueados = []uuid.UUID{}
	}
	var out FinSituacao
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := edicao.TravarColecao(ctx, tx, "situacoes_financeiro"); err != nil {
			return err
		}
		f := apperr.Fields{}
		if err := confere(ctx, tx, f, "grupos_bloqueados", "grupos_acesso", in.GruposBloqueados...); err != nil {
			return err
		}
		if err := f.Err(); err != nil {
			return err
		}
		if id != uuid.Nil {
			if err := edicao.ConferirLinha(ctx, tx, in.Versao, "Situação", `SELECT updated_at FROM situacoes_financeiro WHERE id = $1 FOR UPDATE`, id); err != nil {
				return err
			}
			antes, err := obterSituacao(ctx, tx, id)
			if err != nil {
				return err
			}
			if antes.Sistema && antes.Quitado != in.Quitado {
				return apperr.Invalid(map[string]string{"quitado": "Esta situação é padrão do sistema; o que ela confirma não pode ser alterado."})
			}
			if antes.Quitado != in.Quitado && antes.EmUso > 0 {
				return apperr.Invalid(map[string]string{"quitado": "Há lançamentos nesta situação; altere a situação deles antes de alterar o que ela confirma."})
			}
			if antes.Padrao && !in.Padrao {
				return apperr.Invalid(map[string]string{"padrao": "Escolha outra situação como padrão antes de desmarcar esta."})
			}
		}
		if in.Padrao {
			if _, err := tx.Exec(ctx, `UPDATE situacoes_financeiro SET padrao = false WHERE padrao AND quitado = $2 AND id <> $1`, id, in.Quitado); err != nil {
				return err
			}
		}
		acao := "atualizada"
		if id == uuid.Nil {
			id, acao = uuid.Must(uuid.NewV7()), "criada"
			var temPadrao bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM situacoes_financeiro WHERE padrao AND quitado = $1)`, in.Quitado).Scan(&temPadrao); err != nil {
				return err
			}
			in.Padrao = in.Padrao || !temPadrao
			if _, err := tx.Exec(ctx, `INSERT INTO situacoes_financeiro (id, tenant_id, nome, quitado, ordem)
				VALUES ($1, app_tenant(), $2, $3, (SELECT coalesce(max(ordem),0)+1 FROM situacoes_financeiro))`, id, in.Nome, in.Quitado); err != nil {
				return db.ConflitoEmCampo(err, "nome", "Já existe uma situação com este nome.", "periodo_fechado")
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE situacoes_financeiro SET nome=$2, cor=$3, padrao=$4, permite_edicao=$5, exibir_listagem=$6, grupos_bloqueados=$7, quitado=$8 WHERE id=$1`,
			id, in.Nome, in.Cor, in.Padrao, b(in.PermiteEdicao), b(in.ExibirListagem), in.GruposBloqueados, in.Quitado); err != nil {
			return db.ConflitoEmCampo(err, "nome", "Já existe uma situação com este nome.", "periodo_fechado")
		}
		var err error
		if out, err = obterSituacao(ctx, tx, id); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "situacao_financeiro", id, acao, map[string]any{"nome": in.Nome})
	})
	return out, err
}

func (s *Service) ExcluirSituacao(ctx context.Context, id uuid.UUID) error {
	if err := perms.Require(ctx, "financeiro.auxiliares.excluir"); err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := edicao.TravarColecao(ctx, tx, "situacoes_financeiro"); err != nil {
			return err
		}
		sc, err := obterSituacao(ctx, tx, id)
		if err != nil {
			return err
		}
		switch {
		case sc.Sistema:
			return apperr.Conflict("As situações padrão do sistema não podem ser excluídas.")
		case sc.Padrao:
			return apperr.Conflict("A situação padrão não pode ser excluída. Escolha outra como padrão antes.")
		case sc.EmUso > 0:
			return apperr.Conflict("Há lançamentos nesta situação. Altere a situação deles antes de excluir.")
		}
		if _, err := tx.Exec(ctx, `DELETE FROM situacoes_financeiro WHERE id = $1`, id); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "situacao_financeiro", id, "excluida", map[string]any{"nome": sc.Nome})
	})
}

func (s *Service) OrdenarSituacoes(ctx context.Context, ids []uuid.UUID, pre edicao.PrecondicaoColecao) ([]FinSituacao, error) {
	if err := perms.Require(ctx, "financeiro.auxiliares.editar"); err != nil {
		return nil, err
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		retrato, err := audit.Retratar(ctx, tx, `SELECT id, row_number() OVER (ORDER BY ordem, id) AS posicao FROM situacoes_financeiro`)
		if err != nil {
			return err
		}
		if err := edicao.Reordenar(ctx, tx, edicao.Ordenacao{Tabela: "situacoes_financeiro", Passo: 1}, ids, pre); err != nil {
			return err
		}
		if retrato.Mudou(ctx, &err) {
			return audit.Log(ctx, tx, "situacao_financeiro", authctx.Atual(ctx).TenantID, "reordenadas", map[string]any{"quantidade": len(ids)})
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return s.ListarSituacoes(ctx)
}

// ---------- Formas de pagamento (estendidas) ----------

var modalidades = map[string]bool{"dinheiro": true, "pix": true, "cartao_credito": true, "cartao_debito": true, "boleto": true, "transferencia": true, "cheque": true, "vale": true, "outro": true}

type FinFormaPagamento struct {
	ID                    uuid.UUID  `json:"id"`
	Nome                  string     `json:"nome"`
	Tipo                  string     `json:"tipo" enum:"dinheiro,pix,cartao_credito,cartao_debito,boleto,transferencia,cheque,vale,outro" doc:"Modalidade"`
	Ativo                 bool       `json:"ativo"`
	ContaBancariaID       *uuid.UUID `json:"conta_bancaria_id" doc:"Conta de destino (recebimento) ou de origem (pagamento)"`
	ContaBancariaNome     string     `json:"conta_bancaria_nome"`
	DisponivelEm          string     `json:"disponivel_em" enum:"pagar_receber,pagar,receber"`
	ConfirmacaoAutomatica string     `json:"confirmacao_automatica" enum:"nunca,sempre" doc:"sempre = o lançamento já nasce baixado"`
	MaxParcelas           int        `json:"max_parcelas"`
	IntervaloDias         int        `json:"intervalo_dias"`
	PrazoPrimeiraDias     int        `json:"prazo_primeira_dias" doc:"Dias da venda até o vencimento da 1ª parcela"`
	TaxaBanco             string     `json:"taxa_banco" doc:"R$ por baixa"`
	TaxaOperadora         string     `json:"taxa_operadora" doc:"%"`
	JurosMultaPct         string     `json:"juros_multa_pct" doc:"% de multa por atraso"`
	JurosMoraPct          string     `json:"juros_mora_pct" doc:"% de juros de mora"`
	EmiteBoleto           bool       `json:"emite_boleto"`
	Ordem                 int        `json:"ordem"`
	EmUso                 int        `json:"em_uso" readOnly:"true"`
	AtualizadoEm          time.Time  `json:"atualizado_em"`
}

type FinFormaPagamentoInput struct {
	edicao.Precondicao
	Nome                  string     `json:"nome" minLength:"1" maxLength:"60" jsonschema:"nome da forma de pagamento (até 60 caracteres)"`
	Tipo                  string     `json:"tipo" enum:"dinheiro,pix,cartao_credito,cartao_debito,boleto,transferencia,cheque,vale,outro" jsonschema:"Valores: dinheiro, pix, cartao_credito, cartao_debito, boleto, transferencia, cheque, vale, outro"`
	Ativo                 *bool      `json:"ativo,omitempty" required:"false" jsonschema:"false desativa a forma; vazio: ativa"`
	ContaBancariaID       *uuid.UUID `json:"conta_bancaria_id,omitempty" required:"false" jsonschema:"id (uuid) da conta bancária padrão desta forma (vazio: nenhuma)"`
	DisponivelEm          string     `json:"disponivel_em,omitempty" required:"false" enum:"pagar_receber,pagar,receber," jsonschema:"Onde a forma aparece. Valores: pagar_receber, pagar, receber; vazio: pagar_receber"`
	ConfirmacaoAutomatica string     `json:"confirmacao_automatica,omitempty" required:"false" enum:"nunca,sempre," jsonschema:"Baixa automática ao lançar. Valores: nunca, sempre; vazio: nunca"`
	MaxParcelas           int        `json:"max_parcelas,omitempty" required:"false" minimum:"0" maximum:"120" doc:"Vazio ou 0 = 12"`
	IntervaloDias         int        `json:"intervalo_dias,omitempty" required:"false" minimum:"0" maximum:"365" doc:"Vazio ou 0 = 30"`
	PrazoPrimeiraDias     int        `json:"prazo_primeira_dias,omitempty" required:"false" minimum:"0" maximum:"365" jsonschema:"dias até a primeira parcela (de 0 a 365)"`
	TaxaBanco             string     `json:"taxa_banco,omitempty" required:"false" jsonschema:"taxa do banco em %, texto decimal (vírgula também é aceita)"`
	TaxaOperadora         string     `json:"taxa_operadora,omitempty" required:"false" jsonschema:"taxa da operadora de cartão em %, texto decimal (vírgula também é aceita)"`
	JurosMultaPct         string     `json:"juros_multa_pct,omitempty" required:"false" jsonschema:"multa por atraso em %, texto decimal (vírgula também é aceita)"`
	JurosMoraPct          string     `json:"juros_mora_pct,omitempty" required:"false" jsonschema:"juros de mora por mês em %, texto decimal (vírgula também é aceita)"`
	EmiteBoleto           bool       `json:"emite_boleto,omitempty" required:"false" jsonschema:"true emite boleto ao usar esta forma"`
}

const formaCols = `f.id, f.nome, f.tipo, f.ativo, f.conta_bancaria_id, coalesce(c.nome,''), f.disponivel_em, f.confirmacao_automatica,
	f.max_parcelas, f.intervalo_dias, f.prazo_primeira_dias, f.taxa_banco, f.taxa_operadora, f.juros_multa_pct, f.juros_mora_pct, f.emite_boleto, f.ordem,
	((SELECT count(*) FROM pedido_parcelas p WHERE p.forma_id = f.id) + (SELECT count(*) FROM lancamentos l WHERE l.forma_pagamento_id = f.id AND l.deleted_at IS NULL)
	+ (SELECT count(*) FROM contas_fixas x WHERE x.forma_pagamento_id = f.id AND x.deleted_at IS NULL))::int, f.updated_at`

func lerForma(r pgx.CollectableRow) (FinFormaPagamento, error) {
	var f FinFormaPagamento
	var banco, op, multa, mora decimal.Decimal
	err := r.Scan(&f.ID, &f.Nome, &f.Tipo, &f.Ativo, &f.ContaBancariaID, &f.ContaBancariaNome, &f.DisponivelEm, &f.ConfirmacaoAutomatica,
		&f.MaxParcelas, &f.IntervaloDias, &f.PrazoPrimeiraDias, &banco, &op, &multa, &mora, &f.EmiteBoleto, &f.Ordem, &f.EmUso, &f.AtualizadoEm)
	f.TaxaBanco, f.TaxaOperadora, f.JurosMultaPct, f.JurosMoraPct = num.S2(banco), op.StringFixed(2), multa.StringFixed(2), mora.StringFixed(2)
	return f, err
}

func (s *Service) ListarFormas(ctx context.Context) ([]FinFormaPagamento, error) {
	if err := podeVerAux(ctx); err != nil {
		return nil, err
	}
	var out []FinFormaPagamento
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT `+formaCols+` FROM formas_pagamento f LEFT JOIN contas_bancarias c ON c.id = f.conta_bancaria_id ORDER BY f.ordem, f.nome`)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, lerForma)
		return err
	})
	if out == nil {
		out = []FinFormaPagamento{}
	}
	return out, err
}

func obterForma(ctx context.Context, tx pgx.Tx, id uuid.UUID) (FinFormaPagamento, error) {
	rows, err := tx.Query(ctx, `SELECT `+formaCols+` FROM formas_pagamento f LEFT JOIN contas_bancarias c ON c.id = f.conta_bancaria_id WHERE f.id = $1`, id)
	if err != nil {
		return FinFormaPagamento{}, err
	}
	f, err := pgx.CollectExactlyOneRow(rows, lerForma)
	if err == pgx.ErrNoRows {
		return f, apperr.NotFound("Forma de pagamento")
	}
	return f, err
}

func (s *Service) SalvarForma(ctx context.Context, id uuid.UUID, in FinFormaPagamentoInput) (FinFormaPagamento, error) {
	if err := perms.Require(ctx, perms.CriarOuEditar("financeiro.auxiliares", id)); err != nil {
		return FinFormaPagamento{}, err
	}
	f := apperr.Fields{}
	in.Nome = strings.TrimSpace(in.Nome)
	if in.Nome == "" {
		f.Add("nome", "Informe o nome.")
	}
	if !modalidades[in.Tipo] {
		f.Add("tipo", "Escolha a modalidade.")
	}
	if in.DisponivelEm == "" {
		in.DisponivelEm = "pagar_receber"
	}
	if in.ConfirmacaoAutomatica == "" {
		in.ConfirmacaoAutomatica = "nunca"
	}
	if in.MaxParcelas == 0 {
		in.MaxParcelas = 12
	}
	if in.IntervaloDias == 0 {
		in.IntervaloDias = 30
	}
	taxaBanco := num.Moeda(f, "taxa_banco", in.TaxaBanco)
	taxaOp := num.Dec(f, "taxa_operadora", in.TaxaOperadora)
	multa := num.Dec(f, "juros_multa_pct", in.JurosMultaPct)
	mora := num.Dec(f, "juros_mora_pct", in.JurosMoraPct)
	for campo, v := range map[string]decimal.Decimal{"taxa_banco": taxaBanco, "taxa_operadora": taxaOp, "juros_multa_pct": multa, "juros_mora_pct": mora} {
		if v.IsNegative() {
			f.Add(campo, "Não pode ser negativo.")
		}
	}
	if taxaOp.GreaterThan(decimal.NewFromInt(100)) {
		f.Add("taxa_operadora", "A taxa da operadora é um percentual de até 100.")
	}
	if in.EmiteBoleto && in.Tipo != "boleto" {
		f.Add("emite_boleto", "Só formas com a modalidade Boleto emitem boletos.")
	}
	if err := f.Err(); err != nil {
		return FinFormaPagamento{}, err
	}
	ativo := in.Ativo == nil || *in.Ativo
	var out FinFormaPagamento
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if in.ContaBancariaID != nil {
			if err := confere(ctx, tx, f, "conta_bancaria_id", "contas", *in.ContaBancariaID); err != nil {
				return err
			}
		}
		if id != uuid.Nil {
			if err := edicao.ConferirLinha(ctx, tx, in.Versao, "Forma de pagamento", `SELECT updated_at FROM formas_pagamento WHERE id = $1 FOR NO KEY UPDATE`, id); err != nil {
				return err
			}
			antes, err := obterForma(ctx, tx, id)
			if err != nil {
				return err
			}
			if in.Tipo == "vale" && antes.Tipo != "vale" {
				f.Add("tipo", "A modalidade Vale-compra é reservada ao vale-compra do sistema.")
			}
			if antes.Tipo != in.Tipo && antes.EmUso > 0 && (antes.Tipo == "dinheiro" || in.Tipo == "dinheiro") {
				f.Add("tipo", "Esta forma já foi usada em vendas ou lançamentos; ela não pode passar a ser nem deixar de ser dinheiro.")
			}
		} else if in.Tipo == "vale" {
			f.Add("tipo", "A modalidade Vale-compra é reservada ao vale-compra do sistema.")
		}
		if err := f.Err(); err != nil {
			return err
		}
		acao := "atualizada"
		if id == uuid.Nil {
			id, acao = uuid.Must(uuid.NewV7()), "criada"
			if _, err := tx.Exec(ctx, `INSERT INTO formas_pagamento (id, tenant_id, nome, tipo, ativo, ordem)
				VALUES ($1, app_tenant(), $2, $3, $4, (SELECT coalesce(max(ordem),0)+1 FROM formas_pagamento))`, id, in.Nome, in.Tipo, ativo); err != nil {
				return db.ConflitoEmCampo(err, "nome", "Já existe uma forma com este nome.", "periodo_fechado")
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE formas_pagamento SET nome=$2, tipo=$3, ativo=$4, conta_bancaria_id=$5, disponivel_em=$6, confirmacao_automatica=$7,
				max_parcelas=$8, intervalo_dias=$9, prazo_primeira_dias=$10, taxa_banco=$11, taxa_operadora=$12, juros_multa_pct=$13, juros_mora_pct=$14, emite_boleto=$15 WHERE id=$1`,
			id, in.Nome, in.Tipo, ativo, in.ContaBancariaID, in.DisponivelEm, in.ConfirmacaoAutomatica, in.MaxParcelas, in.IntervaloDias, in.PrazoPrimeiraDias,
			taxaBanco, taxaOp, multa, mora, in.EmiteBoleto); err != nil {
			return db.ConflitoEmCampo(err, "nome", "Já existe uma forma com este nome.", "periodo_fechado")
		}
		var err error
		if out, err = obterForma(ctx, tx, id); err != nil {
			return err
		}
		if _, err := implantacao.Marcar(ctx, tx, implantacao.FormasPagamento); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "forma_pagamento", id, acao, map[string]any{"nome": in.Nome, "tipo": in.Tipo})
	})
	return out, err
}

func (s *Service) ExcluirForma(ctx context.Context, id uuid.UUID) error {
	if err := perms.Require(ctx, "financeiro.auxiliares.excluir"); err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		fm, err := obterForma(ctx, tx, id)
		if err != nil {
			return err
		}
		// a mesma lista de Vendas (platform/sqlforma): a configuração de boleto apagaria junto com a forma
		var guardada bool
		if err := tx.QueryRow(ctx, `SELECT `+sqlforma.Guardada("$1"), id).Scan(&guardada); err != nil {
			return err
		}
		if fm.EmUso > 0 || guardada {
			return apperr.Conflict("Esta forma está em vendas, parcelas, lançamentos ou boletos. Desative em vez de excluir.")
		}
		if err := sqlforma.RecusaUnicaPermitida(ctx, tx, id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM formas_pagamento WHERE id = $1`, id); err != nil {
			return err
		}
		if _, err := implantacao.Marcar(ctx, tx, implantacao.FormasPagamento); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "forma_pagamento", id, "excluida", map[string]any{"nome": fm.Nome})
	})
}

// ---------- Tabelas de rateio ----------

type TabelaRateioItem struct {
	PlanoContaID     uuid.UUID  `json:"plano_conta_id"`
	PlanoContaCodigo string     `json:"plano_conta_codigo"`
	PlanoContaNome   string     `json:"plano_conta_nome"`
	CentroCustoID    *uuid.UUID `json:"centro_custo_id"`
	CentroCustoNome  string     `json:"centro_custo_nome"`
	Percentual       string     `json:"percentual"`
}

type TabelaRateioItemInput struct {
	PlanoContaID  uuid.UUID  `json:"plano_conta_id" jsonschema:"id (uuid) do plano de contas desta linha"`
	CentroCustoID *uuid.UUID `json:"centro_custo_id,omitempty" required:"false" jsonschema:"id (uuid) do centro de custo desta linha (vazio: nenhum)"`
	Percentual    string     `json:"percentual" doc:"Em %, até 4 casas. A soma de todas as linhas fecha em 100."`
}

type TabelaRateio struct {
	ID           uuid.UUID          `json:"id"`
	Nome         string             `json:"nome"`
	DisponivelEm string             `json:"disponivel_em" enum:"pagar,receber,pagar_receber"`
	Ativo        bool               `json:"ativo"`
	Itens        []TabelaRateioItem `json:"itens"`
	AtualizadoEm time.Time          `json:"atualizado_em"`
}

type TabelaRateioInput struct {
	edicao.Precondicao
	Nome         string                  `json:"nome" minLength:"1" maxLength:"80" jsonschema:"nome da tabela de rateio (até 80 caracteres)"`
	DisponivelEm string                  `json:"disponivel_em" enum:"pagar,receber,pagar_receber" jsonschema:"Onde a tabela aparece. Valores: pagar, receber, pagar_receber"`
	Ativo        *bool                   `json:"ativo,omitempty" required:"false" jsonschema:"false desativa a tabela; vazio: ativa"`
	Itens        []TabelaRateioItemInput `json:"itens" minItems:"1" maxItems:"50" jsonschema:"linhas do rateio (de 1 a 50); os percentuais somam 100"`
}

type linhaRateio struct {
	plano  uuid.UUID
	centro *uuid.UUID
	pct    decimal.Decimal
}

var cem = decimal.NewFromInt(100)

// validarRateio confere planos, centros e a soma de 100%. mov = movimentação exigida dos planos ("" = qualquer).
func validarRateio(ctx context.Context, tx pgx.Tx, f apperr.Fields, campo, mov string, itens []TabelaRateioItemInput) ([]linhaRateio, error) {
	var out []linhaRateio
	soma := decimal.Zero
	var planos, centros []uuid.UUID
	for i, it := range itens {
		pct := num.Dec(f, fmt.Sprintf("%s[%d].percentual", campo, i), it.Percentual)
		if !pct.IsPositive() || pct.GreaterThan(cem) {
			f.Add(campo, "A porcentagem de cada linha fica entre 0 e 100.")
		}
		pct = pct.Round(4)
		soma = soma.Add(pct)
		out = append(out, linhaRateio{plano: it.PlanoContaID, centro: it.CentroCustoID, pct: pct})
		planos = append(planos, it.PlanoContaID)
		if it.CentroCustoID != nil {
			centros = append(centros, *it.CentroCustoID)
		}
	}
	if !soma.Equal(cem) {
		f.Add(campo, fmt.Sprintf("A soma do rateio deve totalizar 100%% (atual: %s%%).", soma.StringFixed(2)))
	}
	if err := confere(ctx, tx, f, campo, "planos", planos...); err != nil {
		return nil, err
	}
	if err := confere(ctx, tx, f, campo, "centros", centros...); err != nil {
		return nil, err
	}
	if mov != "" && len(planos) > 0 {
		var erradas int
		// x:ok confere: conta as contas do rateio de movimentação errada (a da empresa já passou por confere)
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM plano_contas WHERE id = ANY($1) AND movimentacao <> $2`, planos, mov).Scan(&erradas); err != nil {
			return nil, err
		}
		if erradas > 0 {
			f.Add(campo, "Há conta do rateio incompatível com o lançamento (pagamento ou recebimento).")
		}
	}
	return out, nil
}

func (s *Service) ListarTabelasRateio(ctx context.Context) ([]TabelaRateio, error) {
	if err := podeVerAux(ctx); err != nil {
		return nil, err
	}
	var out []TabelaRateio
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		out, err = tabelasRateio(ctx, tx, uuid.Nil)
		return err
	})
	if out == nil {
		out = []TabelaRateio{}
	}
	return out, err
}

func tabelasRateio(ctx context.Context, tx pgx.Tx, id uuid.UUID) ([]TabelaRateio, error) {
	rows, err := tx.Query(ctx, `SELECT id, nome, disponivel_em, ativo, updated_at FROM tabelas_rateio WHERE ($1::uuid = '00000000-0000-0000-0000-000000000000' OR id = $1) ORDER BY nome`, id)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (TabelaRateio, error) {
		var t TabelaRateio
		err := r.Scan(&t.ID, &t.Nome, &t.DisponivelEm, &t.Ativo, &t.AtualizadoEm)
		t.Itens = []TabelaRateioItem{}
		return t, err
	})
	if err != nil || len(out) == 0 {
		return out, err
	}
	idx := map[uuid.UUID]*TabelaRateio{}
	for i := range out {
		idx[out[i].ID] = &out[i]
	}
	ir, err := tx.Query(ctx, `SELECT i.tabela_id, i.plano_conta_id, p.codigo, p.nome, i.centro_custo_id, coalesce(c.nome,''), i.percentual
		FROM tabela_rateio_itens i JOIN plano_contas p ON p.id = i.plano_conta_id LEFT JOIN centros_custo c ON c.id = i.centro_custo_id ORDER BY i.tabela_id, i.ordem`)
	if err != nil {
		return nil, err
	}
	defer ir.Close()
	for ir.Next() {
		var tid uuid.UUID
		var it TabelaRateioItem
		var pct decimal.Decimal
		if err := ir.Scan(&tid, &it.PlanoContaID, &it.PlanoContaCodigo, &it.PlanoContaNome, &it.CentroCustoID, &it.CentroCustoNome, &pct); err != nil {
			return nil, err
		}
		it.Percentual = pct.StringFixed(4)
		if t := idx[tid]; t != nil {
			t.Itens = append(t.Itens, it)
		}
	}
	return out, ir.Err()
}

func (s *Service) SalvarTabelaRateio(ctx context.Context, id uuid.UUID, in TabelaRateioInput) (TabelaRateio, error) {
	if err := perms.Require(ctx, perms.CriarOuEditar("financeiro.auxiliares", id)); err != nil {
		return TabelaRateio{}, err
	}
	in.Nome = strings.TrimSpace(in.Nome)
	if in.Nome == "" {
		return TabelaRateio{}, apperr.Invalid(map[string]string{"nome": "Informe o nome."})
	}
	var out TabelaRateio
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if id != uuid.Nil {
			if err := edicao.ConferirLinha(ctx, tx, in.Versao, "Tabela de rateio", `SELECT updated_at FROM tabelas_rateio WHERE id = $1 FOR UPDATE`, id); err != nil {
				return err
			}
		}
		f := apperr.Fields{}
		mov := map[string]string{"pagar": "pagamento", "receber": "recebimento"}[in.DisponivelEm]
		linhas, err := validarRateio(ctx, tx, f, "itens", mov, in.Itens)
		if err != nil {
			return err
		}
		if err := f.Err(); err != nil {
			return err
		}
		acao := "atualizada"
		if id == uuid.Nil {
			id, acao = uuid.Must(uuid.NewV7()), "criada"
			if _, err := tx.Exec(ctx, `INSERT INTO tabelas_rateio (id, tenant_id, nome) VALUES ($1, app_tenant(), $2)`, id, in.Nome); err != nil {
				return db.ConflitoEmCampo(err, "nome", "Já existe uma tabela com este nome.", "periodo_fechado")
			}
		} else if l, err := tabelasRateio(ctx, tx, id); err != nil {
			return err
		} else if len(l) == 0 {
			return apperr.NotFound("Tabela de rateio")
		}
		if _, err := tx.Exec(ctx, `UPDATE tabelas_rateio SET nome = $2, disponivel_em = $3, ativo = $4 WHERE id = $1`, id, in.Nome, in.DisponivelEm, in.Ativo == nil || *in.Ativo); err != nil {
			return db.ConflitoEmCampo(err, "nome", "Já existe uma tabela com este nome.", "periodo_fechado")
		}
		if _, err := tx.Exec(ctx, `DELETE FROM tabela_rateio_itens WHERE tabela_id = $1`, id); err != nil {
			return err
		}
		for i, l := range linhas {
			if _, err := tx.Exec(ctx, `INSERT INTO tabela_rateio_itens (tenant_id, tabela_id, ordem, plano_conta_id, centro_custo_id, percentual) VALUES (app_tenant(), $1, $2, $3, $4, $5)`,
				id, i+1, l.plano, l.centro, l.pct); err != nil {
				return err
			}
		}
		l, err := tabelasRateio(ctx, tx, id)
		if err != nil {
			return err
		}
		out = l[0]
		return audit.Log(ctx, tx, "tabela_rateio", id, acao, map[string]any{"nome": in.Nome})
	})
	return out, err
}

func (s *Service) ExcluirTabelaRateio(ctx context.Context, id uuid.UUID) error {
	if err := perms.Require(ctx, "financeiro.auxiliares.excluir"); err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) (err error) {
		defer func() {
			if err == nil {
				err = audit.Log(ctx, tx, "tabela_rateio", id, "excluida", nil)
			}
		}()
		tag, err := tx.Exec(ctx, `DELETE FROM tabelas_rateio WHERE id = $1`, id)
		if err == nil && tag.RowsAffected() == 0 {
			return apperr.NotFound("Tabela de rateio")
		}
		return err
	})
}

// ---------- Modelos de e-mail do Financeiro ----------

type FinModeloEmail struct {
	Modelo       string    `json:"modelo" enum:"boleto,link_pagamento,pix"`
	Assunto      string    `json:"assunto"`
	Corpo        string    `json:"corpo"`
	AtualizadoEm time.Time `json:"atualizado_em"`
}

type FinModeloEmailInput struct {
	edicao.Precondicao
	Assunto string `json:"assunto" minLength:"1" maxLength:"200"`
	Corpo   string `json:"corpo" minLength:"1" maxLength:"10000" doc:"Variáveis: [codigo], [cliente], [valor], [vencimento], [empresa], [link] e, no modelo pix, [pix] (o código copia e cola)"`
}

// modelosEmail guarda os textos de e-mail de boleto, link de pagamento e Pix; os nomes do Estoque (cotacao, compra) não são daqui (DUP-156).
var modelosEmail = modelosemail.Repo{Permitidos: []string{"boleto", "link_pagamento", "pix"}}

func (s *Service) ListarModelosEmail(ctx context.Context) ([]FinModeloEmail, error) {
	if err := podeVerAux(ctx); err != nil {
		return nil, err
	}
	out := []FinModeloEmail{}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		lista, err := modelosEmail.Listar(ctx, tx)
		if err != nil {
			return err
		}
		for _, m := range lista {
			out = append(out, FinModeloEmail(m))
		}
		if len(out) == 0 || out[len(out)-1].Modelo != "pix" { // o modelo de Pix nasce do padrão, até a empresa editar
			out = append(out, FinModeloEmail{Modelo: "pix", Assunto: assuntoPixPadrao, Corpo: corpoPixPadrao, AtualizadoEm: time.Unix(0, 0).UTC()})
		}
		return nil
	})
	return out, err
}

func (s *Service) SalvarModeloEmail(ctx context.Context, modelo string, in FinModeloEmailInput) (FinModeloEmail, error) {
	if err := perms.Require(ctx, "financeiro.auxiliares.editar"); err != nil {
		return FinModeloEmail{}, err
	}
	if err := modelosEmail.Conferir(modelo); err != nil {
		return FinModeloEmail{}, err
	}
	out := FinModeloEmail{Modelo: modelo, Assunto: strings.TrimSpace(in.Assunto), Corpo: in.Corpo}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		out.AtualizadoEm, err = modelosEmail.Salvar(ctx, tx, modelo, in.Versao, out.Assunto, out.Corpo)
		return err
	})
	return out, err
}

// ---------- Configurações e numeração ----------

type ConfigFinanceiro struct {
	AtualizadoEm *time.Time `json:"atualizado_em,omitempty" readOnly:"true" jsonschema:"data da última alteração (só leitura; ignorada ao gravar)"`
	TextoFatura  string     `json:"texto_fatura" maxLength:"2000" doc:"Observações impressas nas faturas (vazio: sem texto padrão)"`
}

func (s *Service) ObterConfig(ctx context.Context) (ConfigFinanceiro, error) {
	if err := podeVerAux(ctx); err != nil {
		return ConfigFinanceiro{}, err
	}
	var c ConfigFinanceiro
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var raw []byte
		if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT config FROM financeiro_config), '{}'::jsonb), coalesce((SELECT updated_at FROM financeiro_config), 'epoch')`).Scan(&raw, &c.AtualizadoEm); err != nil {
			return err
		}
		atual := c.AtualizadoEm
		err := jsonUnmarshal(raw, &c)
		c.AtualizadoEm = atual
		return err
	})
	return c, err
}

func (s *Service) SalvarConfig(ctx context.Context, c ConfigFinanceiro, versao *time.Time) (ConfigFinanceiro, error) {
	if err := perms.Require(ctx, "financeiro.auxiliares.editar"); err != nil {
		return c, err
	}
	c.TextoFatura = strings.TrimSpace(c.TextoFatura)
	err := s.db.Tx(ctx, func(tx pgx.Tx) (err error) {
		retrato, err := audit.Retratar(ctx, tx, `SELECT config - 'atualizado_em' AS config FROM financeiro_config`)
		if err != nil {
			return err
		}
		defer func() {
			if err == nil && retrato.Mudou(ctx, &err) {
				err = audit.Log(ctx, tx, "financeiro_config", authctx.Atual(ctx).TenantID, "alterada", nil)
			}
		}()
		if err := edicao.TravarColecao(ctx, tx, "financeiro_config"); err != nil {
			return err
		}
		if err := edicao.ConferirLinha(ctx, tx, versao, "Configuração", `SELECT coalesce((SELECT updated_at FROM financeiro_config), 'epoch')`); err != nil {
			return err
		}
		c.AtualizadoEm = nil
		return tx.QueryRow(ctx, `INSERT INTO financeiro_config (tenant_id, config, updated_at) VALUES (app_tenant(), $1, clock_timestamp())
			ON CONFLICT (tenant_id) DO UPDATE SET config = EXCLUDED.config,
			updated_at = greatest(clock_timestamp(), financeiro_config.updated_at + interval '1 microsecond')
			RETURNING updated_at`, jsonMarshal(c)).Scan(&c.AtualizadoEm)
	})
	return c, err
}

type FinNumeracao struct {
	edicao.Precondicao
	AtualizadoEm time.Time `json:"atualizado_em,omitempty" required:"false" readOnly:"true"`
	Lancamentos  int64     `json:"lancamentos" minimum:"0" doc:"Último número usado nos lançamentos (pagar e receber compartilham a mesma numeração, por loja)"`
}

var tiposNumeracao = []numeracao.Tipo{numeracao.Lancamento}

func (s *Service) ObterNumeracao(ctx context.Context) (FinNumeracao, error) {
	if err := podeVerAux(ctx); err != nil {
		return FinNumeracao{}, err
	}
	loja := authctx.Atual(ctx).LojaID
	var n FinNumeracao
	err := s.db.LeituraConsistente(ctx, func(tx pgx.Tx) error {
		if err := numeracao.VersaoEdicao(ctx, tx, loja, tiposNumeracao, &n.AtualizadoEm); err != nil {
			return err
		}
		var err error
		n.Lancamentos, err = numeracao.Ultimo(ctx, tx, numeracao.Lancamento, loja)
		return err
	})
	return n, err
}

func (s *Service) SalvarNumeracao(ctx context.Context, n FinNumeracao) (FinNumeracao, error) {
	if err := perms.Require(ctx, "financeiro.auxiliares.editar"); err != nil {
		return n, err
	}
	loja := authctx.Atual(ctx).LojaID
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := numeracao.ConferirEdicao(ctx, tx, loja, tiposNumeracao, nil, n.Versao, &n.AtualizadoEm); err != nil {
			return err
		}
		n.Versao = nil
		msg, err := numeracao.Definir(ctx, tx, numeracao.Lancamento, loja, n.Lancamentos)
		if err != nil {
			return err
		}
		if msg != "" {
			return apperr.Invalid(map[string]string{"lancamentos": msg})
		}
		return numeracao.VersaoEdicao(ctx, tx, loja, tiposNumeracao, &n.AtualizadoEm)
	})
	return n, err
}

func proximoNumero(ctx context.Context, tx pgx.Tx, loja uuid.UUID) (int64, error) {
	return numeracao.Proximo(ctx, tx, numeracao.Lancamento, loja)
}
