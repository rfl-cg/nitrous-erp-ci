package vendas

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
)

// Recompra (LX-04, «Refazer pedido»): a cópia de uma venda anterior do cliente, como ORÇAMENTO, com os preços de HOJE. Usa a mesma cópia de
// Copiar (itens linha a linha, sem fundir), mas descarta o valor antigo de cada linha para o preço atual da tabela valer, tira
// o desconto em valor e o parcelamento, e avisa o que falta no estoque da loja. O orçamento não baixa estoque nem lança financeiro: é o rascunho que a pessoa confere e converte em venda.

type RecompraAviso struct {
	ItemID     uuid.UUID `json:"item_id"`
	Nome       string    `json:"nome"`
	Necessario string    `json:"necessario" doc:"Quantidade pedida na unidade base, somando as linhas do item"`
	Saldo      string    `json:"saldo" doc:"Saldo na loja do pedido"`
}

type RecompraResultado struct {
	Pedido            Pedido          `json:"pedido" doc:"O novo orçamento (rascunho), com os preços atuais"`
	PrecosAtualizados int             `json:"precos_atualizados" doc:"Linhas cujo valor mudou em relação à venda original"`
	Removidos         []string        `json:"removidos" doc:"Itens da venda original que não podem mais ser vendidos (inativos ou excluídos) e ficaram de fora"`
	Avisos            []RecompraAviso `json:"avisos" doc:"Itens com saldo menor que a quantidade pedida; a venda é criada mesmo assim"`
}

func (s *Service) Recompra(ctx context.Context, id uuid.UUID) (RecompraResultado, error) {
	// O resultado é um ORÇAMENTO: nenhuma situação dele baixa estoque ou lança financeiro, então o documento é mesmo um rascunho.
	if err := perms.Require(ctx, perm(Orcamento, "criar")); err != nil {
		return RecompraResultado{}, err
	}
	var out RecompraResultado
	out.Removidos, out.Avisos = []string{}, []RecompraAviso{}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		p, err := obterPedido(ctx, tx, id, false)
		if err != nil {
			return err
		}
		if p.Etapa != Venda {
			return apperr.Conflict("Só uma venda pode ser refeita. Para um orçamento, use «Gerar cópia».")
		}
		in := inputDe(p)
		semCaixaGravada(in.Itens, p.Itens)
		in.Data, in.SituacaoID, in.Numero = br.Hoje(), nil, nil
		in.Condicao, in.Parcelas = "avista", nil
		in.Desconto, in.DescontoTipo = "", ""
		antigos := map[int]string{} // índice da linha nova → valor antigo
		fatores := []decimal.Decimal{}
		itens := in.Itens[:0:0]
		for i, it := range in.Itens {
			var ativo bool
			err := tx.QueryRow(ctx, `SELECT ativo AND deleted_at IS NULL FROM itens WHERE id = $1`, it.ItemID).Scan(&ativo)
			if err != nil && err != pgx.ErrNoRows {
				return err
			}
			if !ativo {
				out.Removidos = append(out.Removidos, p.Itens[i].Nome)
				continue
			}
			if it.TabelaID != nil { // tabela de preço que não existe mais (ou foi desativada): vale a padrão
				var vale bool
				if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM tabelas_preco WHERE id = $1 AND ativo)`, *it.TabelaID).Scan(&vale); err != nil {
					return err
				}
				if !vale {
					it.TabelaID = nil
				}
			}
			antigos[len(itens)] = p.Itens[i].ValorUnit
			fator := decimal.NewFromInt(1)
			if it.EmbalagemID != nil {
				if f, err := decimal.NewFromString(p.Itens[i].EmbalagemFator); err == nil && f.Sign() > 0 {
					fator = f
				}
			}
			fatores = append(fatores, fator)
			it.ValorUnit = "" // vazio = preço de hoje na tabela
			if it.DescontoTipo != "percentual" {
				it.Desconto, it.DescontoTipo = "", ""
			}
			itens = append(itens, it)
		}
		if len(itens) == 0 {
			return apperr.Conflict("Nenhum item desta venda pode mais ser vendido.")
		}
		in.Itens = itens
		// o aviso de estoque sai das quantidades do pedido, antes de gravar (na loja ativa, onde o documento nasce)
		pedidas := map[uuid.UUID]decimal.Decimal{}
		ordem := []uuid.UUID{}
		nomes := map[uuid.UUID]string{}
		for i, it := range itens {
			q := num.DecOuZero(it.Quantidade)
			if _, ok := pedidas[it.ItemID]; !ok {
				ordem = append(ordem, it.ItemID)
				nomes[it.ItemID] = nomeDaLinha(p, it.ItemID)
			}
			pedidas[it.ItemID] = pedidas[it.ItemID].Add(q.Mul(fatores[i]))
		}
		if out.Avisos, err = avisosDeSaldo(ctx, tx, authctx.Atual(ctx).LojaID, ordem, pedidas, nomes); err != nil {
			return err
		}
		novo, _, err := s.gravar(ctx, tx, Orcamento, uuid.Nil, in, &p.ID)
		if err != nil {
			return err
		}
		if err := MarcarVisitaComPedido(ctx, tx, &novo.ID, nil); err != nil { // VU-30: refazer é uma compra nova
			return err
		}
		out.Pedido = novo
		for i, it := range novo.Itens {
			if v, ok := antigos[i]; ok {
				a := num.DecOuZero(v)
				n := num.DecOuZero(it.ValorUnit)
				if !a.Equal(n) {
					out.PrecosAtualizados++
				}
			}
		}
		return nil
	})
	if err != nil {
		return RecompraResultado{}, err
	}
	s.preencherLink(ctx, &out.Pedido)
	paraSaida(ctx, &out.Pedido)
	return out, nil
}

func nomeDaLinha(p Pedido, item uuid.UUID) string {
	for _, it := range p.Itens {
		if it.ItemID == item {
			return it.Nome
		}
	}
	return ""
}

// avisosDeSaldo compara, por item que movimenta estoque, o que o pedido leva com o saldo da loja.
func avisosDeSaldo(ctx context.Context, tx pgx.Tx, loja uuid.UUID, ordem []uuid.UUID, pedidas map[uuid.UUID]decimal.Decimal, nomes map[uuid.UUID]string) ([]RecompraAviso, error) {
	avisos := []RecompraAviso{}
	if loja == uuid.Nil {
		return avisos, nil
	}
	for _, id := range ordem {
		var saldo decimal.Decimal
		err := tx.QueryRow(ctx, `SELECT coalesce((SELECT sum(l.atual) FROM item_lojas l WHERE l.item_id = i.id AND l.loja_id = $2), 0)
			FROM itens i WHERE i.id = $1 AND i.movimenta_estoque AND i.tipo = 'produto'`, id, loja).Scan(&saldo)
		if err == pgx.ErrNoRows {
			continue
		}
		if err != nil {
			return nil, err
		}
		if saldo.LessThan(pedidas[id]) {
			avisos = append(avisos, RecompraAviso{ItemID: id, Nome: nomes[id], Necessario: pedidas[id].String(), Saldo: saldo.String()})
		}
	}
	return avisos, nil
}
