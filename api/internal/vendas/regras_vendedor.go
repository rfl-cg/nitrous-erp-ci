package vendas

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/num"
)

// REG-01 (LX-13b): regras de venda por funcionário (pedido mínimo, preço travado, máximo de parcelas, formas e tabelas
// permitidas), lidas de cadastros.RegrasVendaDoUsuario. Regra ausente nada muda. O código de gerente libera como libera o
// desconto (autorizacaoGerente/codigoGerenteValido). Pedido já gravado não é reavaliado: na edição só vale o que mudou.

// pedidoParaRegras é o que a conferência precisa do pedido que está sendo gravado.
type pedidoParaRegras struct {
	in       PedidoInput
	linhas   []linha
	parcelas []parc
	total    decimal.Decimal
	antes    *Pedido // nil na criação
	// enviouParcelas: o usuário mandou parcelas (as geradas pela condição não trazem forma e não contam)
	enviouParcelas bool
}

// ConferirRegrasVendedor confere as regras do funcionário logado e põe os erros por campo em f.
func ConferirRegrasVendedor(ctx context.Context, tx pgx.Tx, f apperr.Fields, p pedidoParaRegras) error {
	dono := authctx.Atual(ctx).DonoID() // a chave de API vale as regras de quem a criou (SEG-20)
	// duplicar e agrupar copiam pedido já válido: não reavaliam, salvo o que a cópia precificou de novo (o pedido mínimo e essas linhas)
	copia := p.in.semRegras
	if dono == uuid.Nil || copia && len(p.in.precoDeHoje) == 0 {
		return nil
	}
	r, err := cadastros.RegrasVendaDoUsuario(ctx, tx, dono)
	if err != nil || r == nil {
		return err
	}
	liberado := strings.TrimSpace(p.in.CodigoGerente) != "" && codigoGerenteValido(ctx, p.in.CodigoGerente)
	var violacoes int
	add := func(regra, ref, campo, msg string) {
		violacoes++
		if !liberado {
			f.Add(campo, msg+" "+pecaGerente(ctx))
			anotarExigencia(ctx, apperr.CodigoGerenteExigido)
			return
		}
		registrarLiberacao(ctx, regra, ref) // GER-01: quem liberou (a referência é um valor curto, não a frase)
	}
	nome := func(tabela string, id uuid.UUID) (string, error) { // só para a referência da liberação; registro que sumiu fica com a referência vazia, como antes
		var n string
		_, err := db.Opcional(tx.QueryRow(ctx, `SELECT nome FROM `+tabela+` WHERE id = $1`, id), &n) // tabela vem dos dois literais das chamadas abaixo (formas_pagamento, tabelas_preco)
		return n, err
	}
	if r.PedidoMinimo != nil {
		min := num.DecOuZero(*r.PedidoMinimo)
		if p.total.LessThan(min) && (p.antes == nil || p.total.LessThan(num.DecOuZero(p.antes.Total))) {
			add(LibPedidoMinimo, num.S2(p.total), "total", fmt.Sprintf("Pedido de %s abaixo do seu mínimo (%s).", br.Reais(p.total), br.Reais(min)))
		}
	}
	if !copia && r.MaxParcelas != nil && len(p.parcelas) > *r.MaxParcelas && (p.antes == nil || len(p.parcelas) > len(p.antes.Parcelas)) {
		add(LibParcelas, fmt.Sprintf("%d parcelas", len(p.parcelas)), "parcelas", fmt.Sprintf("%d parcelas: o seu máximo é %d.", len(p.parcelas), *r.MaxParcelas))
	}
	if !copia && len(r.Formas) > 0 {
		anteriores := map[uuid.UUID]bool{}
		if p.antes != nil {
			for _, x := range p.antes.Parcelas {
				if x.FormaID != nil {
					anteriores[*x.FormaID] = true
				}
			}
		}
		for i, x := range p.parcelas {
			switch {
			case x.forma == nil:
				if p.antes == nil && p.enviouParcelas {
					add(LibForma, "sem forma", fmt.Sprintf("parcelas.%d.forma_id", i), "Escolha uma das formas de pagamento permitidas para você.")
				}
			case !slices.Contains(r.Formas, *x.forma) && !anteriores[*x.forma]:
				ref, err := nome("formas_pagamento", *x.forma)
				if err != nil {
					return err
				}
				add(LibForma, ref, fmt.Sprintf("parcelas.%d.forma_id", i), "Forma de pagamento não permitida para você.")
			}
		}
	}
	for i, l := range p.linhas {
		if copia && !p.in.precoDeHoje[i] {
			continue
		}
		campo := fmt.Sprintf("itens.%d.", i)
		var antes *PedidoItem // a mesma posição, se for o mesmo item; senão, o primeiro com o mesmo item
		if p.antes != nil {
			if i < len(p.antes.Itens) && p.antes.Itens[i].ItemID == l.itemID {
				antes = &p.antes.Itens[i]
			} else {
				for k := range p.antes.Itens {
					if p.antes.Itens[k].ItemID == l.itemID {
						antes = &p.antes.Itens[k]
						break
					}
				}
			}
		}
		if len(r.Tabelas) > 0 && l.tabela != nil && !slices.Contains(r.Tabelas, *l.tabela) &&
			(antes == nil || antes.TabelaID == nil || *antes.TabelaID != *l.tabela) {
			ref, err := nome("tabelas_preco", *l.tabela)
			if err != nil {
				return err
			}
			add(LibTabela, ref, campo+"tabela_id", "Tabela de preço não permitida para você.")
		}
		if r.PrecoTravado && l.mudouPreco && (antes == nil || !l.valor.Equal(num.DecOuZero(antes.ValorUnit))) {
			add(LibPrecoTravado, num.S2(l.valor), campo+"valor_unit", "Seu preço está bloqueado:  não altere o valor da tabela.")
		}
	}
	if violacoes > 0 && strings.TrimSpace(p.in.CodigoGerente) != "" && !liberado {
		f.Add("codigo_gerente", "Código de gerente inválido.")
		anotarExigencia(ctx, apperr.CodigoGerenteExigido)
	}
	return nil
}
