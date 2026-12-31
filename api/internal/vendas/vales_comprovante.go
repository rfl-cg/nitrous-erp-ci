package vendas

import (
	"context"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/qr"
)

// ComprovanteVale: o que sai impresso (A4 ou cupom térmico de 80 mm) quando se entrega o vale-compra ao cliente.
// Só leitura: usa o mesmo vale que a tela e o MCP consultam.
type ComprovanteVale struct {
	Logo            string    `json:"logo"`
	Empresa         string    `json:"empresa"`
	LojaNome        string    `json:"loja_nome"`
	LojaCNPJ        string    `json:"loja_cnpj"`
	Codigo          string    `json:"codigo"`
	ValorInicial    string    `json:"valor_inicial"`
	Saldo           string    `json:"saldo"`
	Situacao        string    `json:"situacao" enum:"ativo,usado,cancelado,vencido"`
	ClienteNome     string    `json:"cliente_nome" doc:"Vazio: vale-compra avulso, que qualquer pessoa pode usar"`
	Origem          string    `json:"origem" enum:"avulso,devolucao,fidelidade"`
	DevolucaoCodigo *int64    `json:"devolucao_codigo"`
	Validade        string    `json:"validade" doc:"Texto pronto para imprimir: «Válido até DD/MM/AAAA» ou «Sem prazo de validade» (vale sem validade vale até o saldo acabar ou o vale ser cancelado)"`
	EmitidoEm       time.Time `json:"emitido_em"`
	QRSVG           string    `json:"qr_svg" doc:"QR Code (SVG) com o código do vale, para ler no caixa"`
}

// ComprovanteVale monta o comprovante de um vale (por id).
func (s *Service) ComprovanteVale(ctx context.Context, id uuid.UUID) (ComprovanteVale, error) {
	// a mesma permissão de consultar o vale (quem vende entrega o comprovante); o MCP também passa por ela
	if err := perms.Require(ctx, permValeConsultar); err != nil {
		return ComprovanteVale{}, err
	}
	var out ComprovanteVale
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		v, err := obterVale(ctx, tx, "v.id = $1", id)
		if err != nil {
			return err
		}
		out = ComprovanteVale{Codigo: v.Codigo, ValorInicial: v.ValorInicial, Saldo: v.Saldo, Situacao: v.Situacao, ClienteNome: v.ClienteNome,
			Origem: v.Origem, DevolucaoCodigo: v.DevolucaoCodigo, Validade: validadeComprovante(v.Validade), EmitidoEm: v.CriadoEm}
		loja := authctx.Atual(ctx).LojaID
		var cnpj *string
		if err := tx.QueryRow(ctx, `SELECT t.nome, l.nome, l.cnpj FROM tenants t, lojas l WHERE l.id = $1`, loja).Scan(&out.Empresa, &out.LojaNome, &cnpj); err != nil {
			return err
		}
		out.LojaCNPJ = num.Str(cnpj)
		if out.Logo, err = cadastros.LogoNaTransacao(ctx, tx, s.arquivos, loja); err != nil {
			return err
		}
		if m, err := qr.Gerar(v.Codigo); err == nil {
			out.QRSVG = m.SVG(120, "QR Code do vale-compra "+v.Codigo) // #nosec G203 — SVG gerado aqui, só com números
		}
		return nil
	})
	return out, err
}

// validadeComprovante escreve a validade do vale no comprovante (VALE-03): sem validade, o vale vale até o saldo acabar.
func validadeComprovante(validade *string) string {
	if validade == nil || *validade == "" {
		return "Sem prazo de validade"
	}
	return "Válido até " + br.DataBR(*validade)
}

// ---------- Troca: abre a venda nova já com o crédito ----------

// VendaDaTroca devolve o rascunho da venda nova do cliente da troca, com o vale da devolução aplicado.
// Idempotente: a venda fica ligada à devolução de origem (`pedidos.devolucao_origem_id`); repetir devolve a mesma, e só excluí-la libera uma nova.
func (s *Service) VendaDaTroca(ctx context.Context, devolucao uuid.UUID) (Pedido, error) {
	if err := perms.Require(ctx, permDevVer); err != nil {
		return Pedido{}, err
	}
	if err := perms.Require(ctx, perm(Venda, "criar")); err != nil {
		return Pedido{}, err
	}
	var out Pedido
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		d, err := obterDevolucao(ctx, tx, devolucao)
		if err != nil {
			return err
		}
		if d.ValeID == nil || d.ClienteID == nil {
			return apperr.Conflict("Esta devolução não gerou vale-compra: não há crédito para abrir a venda.")
		}
		// serializa chamadas simultâneas sobre o mesmo vale: o segundo espera e acha o rascunho do primeiro
		var codigo string
		var ativo bool
		var saldo decimal.Decimal
		if err := tx.QueryRow(ctx, `SELECT codigo, ativo, saldo FROM vales_compra WHERE id = $1 FOR UPDATE`, *d.ValeID).Scan(&codigo, &ativo, &saldo); err != nil {
			return err
		}
		// uma venda por troca (índice único parcial): vale também para a venda que já foi confirmada; a excluída libera uma nova
		var existente uuid.UUID
		err = tx.QueryRow(ctx, `SELECT id FROM pedidos WHERE devolucao_origem_id = $1 AND cliente_id = $2 AND etapa = 'venda' AND deleted_at IS NULL`, d.ID, *d.ClienteID).Scan(&existente)
		if err == nil {
			out, err = obterPedido(ctx, tx, existente, false)
			return err
		}
		if err != pgx.ErrNoRows {
			return err
		}
		if !ativo || !saldo.IsPositive() {
			return apperr.Conflict("O vale-compra " + codigo + " já foi usado ou cancelado.")
		}
		var sit uuid.UUID
		err = tx.QueryRow(ctx, `SELECT id FROM situacoes_pedido WHERE etapa = 'venda' AND permite_edicao AND NOT lanca_estoque AND NOT lanca_financeiro
			ORDER BY padrao DESC, ordem LIMIT 1`).Scan(&sit)
		if err == pgx.ErrNoRows {
			return apperr.InvalidMsg("Cadastre uma situação de venda que permita edição e não baixe estoque nem lance no financeiro (um rascunho) antes.")
		}
		if err != nil {
			return err
		}
		var forma uuid.UUID
		err = tx.QueryRow(ctx, `SELECT id FROM formas_pagamento WHERE tipo = 'vale' AND ativo ORDER BY created_at LIMIT 1`).Scan(&forma)
		if err == pgx.ErrNoRows {
			return apperr.InvalidMsg("Ative a forma de pagamento Vale-compra antes.")
		}
		if err != nil {
			return err
		}
		hoje := br.Hoje()
		// sem itens a venda vale R$ 0,00: o vale fica ligado à parcela, e o valor entra quando o operador escolher os itens
		in := PedidoInput{Data: hoje, ClienteID: d.ClienteID, SituacaoID: &sit, Condicao: "avista", Itens: []PedidoItemInput{},
			Parcelas:    []ParcelaPedidoInput{{Vencimento: hoje, Valor: "0.00", FormaID: &forma, ValeCodigo: codigo}},
			Observacoes: "Troca nº " + strconv.FormatInt(d.Codigo, 10) + " (vale " + codigo + ")"}
		p, _, err := s.gravar(ctx, tx, Venda, uuid.Nil, in, nil)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE pedidos SET devolucao_origem_id = $2 WHERE id = $1`, p.ID, d.ID); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "pedido", p.ID, "venda_da_troca", map[string]any{"devolucao_id": d.ID, "vale": codigo}); err != nil {
			return err
		}
		out = p
		return nil
	})
	if err == nil {
		s.preencherLink(ctx, &out)
		paraSaida(ctx, &out)
	}
	return out, err
}
