package vendas

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/num"
)

// ORC-03: itens opcionais do orçamento. A linha opcional aparece para o cliente, mas só soma no total depois que ele a aceita
// no link público. O cálculo das linhas é o de sempre (`calcularLinhas`, que pula o opcional não aceito); aqui ficam a escolha do
// cliente, o recálculo do total e o descarte do que não foi aceito quando o orçamento vira venda.

// EscolhaOpcional é a marca de uma linha opcional no link público.
type EscolhaOpcional struct {
	Ordem  int  `json:"ordem" minimum:"1" maximum:"500" doc:"Posição da linha (campo ordem do item do link)"`
	Aceito bool `json:"aceito" doc:"Marcada (entra no total) ou desmarcada"`
}

type EscolherOpcionaisInput struct {
	Escolhas []EscolhaOpcional `json:"escolhas" minItems:"1" maxItems:"100"`
}

// EscolherOpcionaisReq: rota pública (sem login); o token resolve a empresa e o documento.
type EscolherOpcionaisReq struct {
	httpapi.TokenLink
	Body EscolherOpcionaisInput
}

// conferirAceitavel: o documento convertido ou cancelado não recebe mais aceite nem escolha do cliente.
func conferirAceitavel(p Pedido, verbo string) error {
	if p.ConvertidoEm != nil {
		return apperr.Conflict("Documento convertido não pode ser " + verbo + ".")
	}
	if situacaoCancela(p.Situacao) { // a marca «cancela» (migration 1120), nunca o nome da situação
		return apperr.Conflict("Documento cancelado não pode ser " + verbo + ".")
	}
	return nil
}

// totalDoDocumento é a conta do total do pedido (a mesma da gravação): linhas menos desconto geral mais frete.
func totalDoDocumento(prod, serv, desconto decimal.Decimal, tipo string, frete decimal.Decimal) (descValor, total decimal.Decimal) {
	descValor = desconto
	if tipo == "percentual" {
		descValor = prod.Add(serv).Mul(desconto).Div(decimal.NewFromInt(100)).Round(2)
	}
	return descValor, prod.Add(serv).Sub(descValor).Add(frete).Round(2)
}

func linhaAceita(it PedidoItem) bool { return it.OpcionalAceito != nil && *it.OpcionalAceito }

// EscolherOpcionais grava o que o cliente marcou no link, recalcula o total e redistribui as parcelas. Só a linha opcional do
// próprio documento do token pode ser marcada.
func (s *Service) EscolherOpcionais(ctx context.Context, tok string, in EscolherOpcionaisInput) (PedidoPublico, error) {
	var out PedidoPublico
	err := s.comoCliente(ctx, "pedidos", "Documento", tok, func(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
		p, err := obterPedido(ctx, tx, id, true)
		if err != nil {
			return err
		}
		if p.Etapa != Orcamento {
			return apperr.Conflict("Só o orçamento tem itens opcionais.")
		}
		if err := conferirAceitavel(p, "alterado"); err != nil {
			return err
		}
		mudou := []string{}
		for _, e := range in.Escolhas {
			if e.Ordem < 1 || e.Ordem > len(p.Itens) || !p.Itens[e.Ordem-1].Opcional {
				return apperr.Invalid(map[string]string{"escolhas": fmt.Sprintf("A linha %d não é um item opcional deste documento.", e.Ordem)})
			}
			it := &p.Itens[e.Ordem-1]
			if linhaAceita(*it) == e.Aceito {
				continue
			}
			v := e.Aceito
			it.OpcionalAceito = &v
			if _, err := tx.Exec(ctx, `UPDATE pedido_itens SET opcional_aceito = $3 WHERE pedido_id = $1 AND ordem = $2 AND opcional`, id, e.Ordem, e.Aceito); err != nil {
				return err
			}
			acao := "desmarcou"
			if e.Aceito {
				acao = "marcou"
			}
			mudou = append(mudou, acao+" "+it.Nome)
		}
		if len(mudou) > 0 {
			if err := recalcularTotais(ctx, tx, &p); err != nil {
				return err
			}
			if _, err := reservarPedido(ctx, tx, p, "opcionais"); err != nil { // OE-32: a linha aceita passa a reservar
				return err
			}
			if err := audit.Log(ctx, tx, "pedido", id, "opcionais_escolhidos", map[string]any{"escolhas": mudou, "total": p.Total}); err != nil {
				return err
			}
		}
		out, err = s.publico(ctx, tx, p)
		return err
	})
	out.Assinatura = out.Assinatura.paraPublico()
	return out, err
}

// recalcularTotais refaz total de produtos, de serviços e total do documento a partir das linhas que contam (a escolha do cliente
// mudou) e redistribui as parcelas, proporcionalmente, para a soma continuar igual ao total. Atualiza p.
func recalcularTotais(ctx context.Context, tx pgx.Tx, p *Pedido) error {
	prod, serv := decimal.Zero, decimal.Zero
	for _, it := range p.Itens {
		if !it.contaNoTotal() {
			continue
		}
		st := num.DecOuZero(it.Subtotal)
		if it.Tipo == "produto" {
			prod = prod.Add(st)
		} else {
			serv = serv.Add(st)
		}
	}
	desconto := num.DecOuZero(p.Desconto)
	frete := num.DecOuZero(p.Frete)
	descValor, total := totalDoDocumento(prod, serv, desconto, p.DescontoTipo, frete)
	if total.IsNegative() {
		total = decimal.Zero
	}
	if _, err := tx.Exec(ctx, `UPDATE pedidos SET total_produtos = $2, total_servicos = $3, total = $4, updated_at = now() WHERE id = $1`,
		p.ID, prod.Round(2), serv.Round(2), total); err != nil {
		return err
	}
	if err := reescalarParcelas(ctx, tx, p, total); err != nil {
		return err
	}
	p.TotalProdutos, p.TotalServicos, p.Total, p.DescontoValor = num.S2(prod), num.S2(serv), num.S2(total), num.S2(descValor)
	p.Parcelas = nil
	rows, err := tx.Query(ctx, `SELECT x.numero, x.vencimento::text, x.valor, coalesce(f.nome,''), coalesce(x.observacao,'')
		FROM pedido_parcelas x LEFT JOIN formas_pagamento f ON f.id = x.forma_id WHERE x.pedido_id = $1 ORDER BY x.numero`, p.ID)
	if err != nil {
		return err
	}
	p.Parcelas, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (ParcelaPedido, error) {
		var pc ParcelaPedido
		var v decimal.Decimal
		err := r.Scan(&pc.Numero, &pc.Vencimento, &v, &pc.FormaNome, &pc.Observacao)
		pc.Valor = num.S2(v)
		return pc, err
	})
	return err
}

// planoParcelas distribui o novo total entre as parcelas, mantendo a proporção entre as de valor positivo; a última delas absorve o
// centavo que sobra. Regra: nenhuma parcela fica com valor <= 0. Se alguma sair zerada (total muito pequeno) ou o total for zero, as
// parcelas se fundem: o total inteiro vai para a primeira parcela positiva e as outras são descartadas (total zero: fica uma parcela
// de valor zero, que o documento sem valor aceita). O resultado tem o mesmo tamanho de `valores`; 0 em posição > 0 = parcela descartada.
func planoParcelas(valores []decimal.Decimal, total decimal.Decimal) []decimal.Decimal {
	out := make([]decimal.Decimal, len(valores))
	ativas, antigo := []int{}, decimal.Zero
	for i, v := range valores {
		if v.IsPositive() {
			ativas, antigo = append(ativas, i), antigo.Add(v)
		}
	}
	if len(valores) == 0 {
		return out
	}
	if len(ativas) == 0 { // parcelas de valor zero (orçamento só com opcionais): a primeira recebe o total
		if total.IsPositive() {
			out[0] = total
		}
		return out
	}
	if !total.IsPositive() {
		return out // total zero: a primeira parcela fica com 0 (as demais são descartadas por quem chama)
	}
	resto, valido := total, true
	for k, i := range ativas {
		if k == len(ativas)-1 {
			out[i] = resto
		} else {
			out[i] = valores[i].Mul(total).Div(antigo).Round(2)
		}
		resto = resto.Sub(out[i])
		if !out[i].IsPositive() {
			valido = false
		}
	}
	if !valido {
		out = make([]decimal.Decimal, len(valores))
		out[ativas[0]] = total
	}
	return out
}

// reescalarParcelas ajusta as parcelas ao novo total (planoParcelas), descarta as zeradas, renumera e, se sobrar uma só, a condição
// «parcelado» passa a «avista» (o parcelado exige duas ou mais).
func reescalarParcelas(ctx context.Context, tx pgx.Tx, p *Pedido, total decimal.Decimal) error {
	if len(p.Parcelas) == 0 {
		return nil
	}
	valores := make([]decimal.Decimal, len(p.Parcelas))
	for i, pc := range p.Parcelas {
		valores[i] = num.DecOuZero(pc.Valor)
	}
	novos := planoParcelas(valores, total)
	manter := []int{}
	for i, v := range novos {
		if v.IsPositive() {
			manter = append(manter, i)
		}
	}
	if len(manter) == 0 { // total zero (ou parcelas todas zeradas): fica a primeira, com zero
		manter = []int{0}
	}
	fica := map[int]bool{}
	for _, i := range manter {
		fica[p.Parcelas[i].Numero] = true
		if _, err := tx.Exec(ctx, `UPDATE pedido_parcelas SET valor = $3 WHERE pedido_id = $1 AND numero = $2`, p.ID, p.Parcelas[i].Numero, novos[i]); err != nil {
			return err
		}
	}
	for _, pc := range p.Parcelas {
		if !fica[pc.Numero] {
			if _, err := tx.Exec(ctx, `DELETE FROM pedido_parcelas WHERE pedido_id = $1 AND numero = $2`, p.ID, pc.Numero); err != nil {
				return err
			}
		}
	}
	if len(manter) != len(p.Parcelas) {
		// duas passadas (negativo e depois a posição nova) para não bater na chave primária no meio da renumeração
		if _, err := tx.Exec(ctx, `UPDATE pedido_parcelas SET numero = -numero WHERE pedido_id = $1`, p.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE pedido_parcelas x SET numero = r.n FROM (SELECT numero, row_number() OVER (ORDER BY numero DESC)::int AS n FROM pedido_parcelas WHERE pedido_id = $1) r
			WHERE x.pedido_id = $1 AND x.numero = r.numero`, p.ID); err != nil {
			return err
		}
		if len(manter) == 1 {
			if _, err := tx.Exec(ctx, `UPDATE pedidos SET condicao = 'avista' WHERE id = $1 AND condicao = 'parcelado'`, p.ID); err != nil {
				return err
			}
			p.Condicao = "avista"
		}
	}
	return nil
}

// descartarOpcionais tira do documento as linhas opcionais que o cliente não aceitou (o orçamento vai virar venda) e fecha o
// buraco na numeração. Fica registrado na linha do tempo do orçamento. As aceitas ficam como linhas normais (a marca permanece
// só para o hash do aceite).
func descartarOpcionais(ctx context.Context, tx pgx.Tx, p Pedido) error {
	nomes := []string{}
	for _, it := range p.Itens {
		if !it.contaNoTotal() {
			nomes = append(nomes, it.Nome)
		}
	}
	if len(nomes) == 0 {
		return nil
	}
	if _, err := tx.Exec(ctx, `DELETE FROM pedido_itens WHERE pedido_id = $1 AND opcional AND opcional_aceito IS NOT TRUE`, p.ID); err != nil {
		return err
	}
	// duas passadas (negativo e depois a posição nova) para não bater na chave primária no meio da renumeração
	if _, err := tx.Exec(ctx, `UPDATE pedido_itens SET ordem = -ordem WHERE pedido_id = $1`, p.ID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE pedido_itens x SET ordem = r.n FROM (SELECT ordem, row_number() OVER (ORDER BY ordem DESC)::int AS n FROM pedido_itens WHERE pedido_id = $1) r
		WHERE x.pedido_id = $1 AND x.ordem = r.ordem`, p.ID); err != nil {
		return err
	}
	return audit.Log(ctx, tx, "pedido", p.ID, "opcionais_descartados", map[string]any{"itens": nomes})
}
