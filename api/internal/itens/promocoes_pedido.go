package itens

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
)

// OE-22: a promoção e o cupom aplicados a um pedido (ou a uma simulação). Segue o resolvedor de preço (OE-24): o preço da linha
// já veio da tabela; aqui entram a promoção e o cupom, na ordem combinada. Pedido e simulação chamam a MESMA função.

// VersaoCalculoPromo é gravada em pedidos.promo_versao: 0 = pedido anterior às promoções (nunca é refeito sozinho); 1 = o cálculo
// deste arquivo. Uma mudança futura nas regras sobe o número e os pedidos gravados continuam como estão.
const VersaoCalculoPromo = 1

type AplicarPromocoesIn struct {
	LojaID      uuid.UUID
	Data        string // AAAA-MM-DD; vazio = hoje em Brasília
	Linhas      []LinhaPromo
	CupomCodigo string
	PedidoID    uuid.UUID // Nil = documento novo (a simulação também)
}

type CupomAplicado struct {
	ID       uuid.UUID
	Codigo   string
	Desconto decimal.Decimal
}

type PromocoesAplicadas struct {
	Linhas        []DescontoLinha
	Cupom         *CupomAplicado
	CupomErro     string
	TotalPromocao decimal.Decimal
	TotalCupom    decimal.Decimal
}

// AplicarPromocoesTx calcula promoção e cupom das linhas. Preenche PaiID e GrupoID das linhas a partir do cadastro.
func AplicarPromocoesTx(ctx context.Context, tx pgx.Tx, in AplicarPromocoesIn) (PromocoesAplicadas, error) {
	out := PromocoesAplicadas{Linhas: make([]DescontoLinha, len(in.Linhas))}
	data := strings.TrimSpace(in.Data)
	if data == "" {
		data = br.Hoje()
	}
	if _, ok := br.DataISO(data); !ok {
		return out, apperr.Invalid(map[string]string{"data": "Data inválida (use AAAA-MM-DD)."})
	}
	if len(in.Linhas) == 0 {
		return out, nil
	}
	ids := make([]uuid.UUID, len(in.Linhas))
	for i, l := range in.Linhas {
		ids[i] = l.ItemID
	}
	rows, err := tx.Query(ctx, `SELECT i.id, i.pai_id, coalesce(i.grupo_id, p.grupo_id) FROM itens i LEFT JOIN itens p ON p.id = i.pai_id WHERE i.id = ANY($1)`, ids)
	if err != nil {
		return out, err
	}
	type info struct{ pai, grupo *uuid.UUID }
	infos := map[uuid.UUID]info{}
	for rows.Next() {
		var id uuid.UUID
		var n info
		if err := rows.Scan(&id, &n.pai, &n.grupo); err != nil {
			rows.Close()
			return out, err
		}
		infos[id] = n
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return out, err
	}
	linhas := make([]LinhaPromo, len(in.Linhas))
	for i, l := range in.Linhas {
		l.PaiID, l.GrupoID = infos[l.ItemID].pai, infos[l.ItemID].grupo
		linhas[i] = l
	}
	promos, err := promocoesVigentes(ctx, tx, in.LojaID, data)
	if err != nil {
		return out, err
	}
	out.Linhas = CalcularPromocoes(linhas, promos)
	for _, d := range out.Linhas {
		out.TotalPromocao = out.TotalPromocao.Add(d.Promocao)
	}
	if strings.TrimSpace(in.CupomCodigo) == "" {
		return out, nil
	}
	c, msg, err := cupomValido(ctx, tx, in.CupomCodigo, data, in.PedidoID)
	if err != nil {
		return out, err
	}
	if msg == "" {
		var total decimal.Decimal
		if total, msg = CalcularCupom(linhas, out.Linhas, c); msg == "" {
			out.Cupom, out.TotalCupom = &CupomAplicado{ID: c.ID, Codigo: c.Codigo, Desconto: total}, total
		}
	}
	out.CupomErro = msg
	return out, nil
}

// ---------- Simulação («quanto fica») ----------

type SimularItemIn struct {
	ItemID       uuid.UUID  `json:"item_id" doc:"Produto da linha"`
	Quantidade   string     `json:"quantidade" doc:"Na unidade base do produto"`
	ValorUnit    string     `json:"valor_unit,omitempty" required:"false" doc:"Por unidade base. Vazio: o preço aplicado pelo pedido (tabela e regras da OE-24; na embalagem, o da embalagem)"`
	Desconto     string     `json:"desconto,omitempty" required:"false" doc:"Desconto manual da linha, em R$ (ou em %, com desconto_tipo «percentual»)"`
	DescontoTipo string     `json:"desconto_tipo,omitempty" required:"false" enum:"valor,percentual" doc:"Valores: valor, percentual. Vazio: valor"`
	Manual       bool       `json:"manual,omitempty" required:"false" doc:"Preço digitado manualmente: não recebe promoção"`
	EmbalagemID  *uuid.UUID `json:"embalagem_id,omitempty" required:"false" doc:"Linha digitada numa embalagem. Com valor_unit vazio, vale o preço próprio dela (ou o da unidade × fator), como na gravação"`
	Fator        string     `json:"fator,omitempty" required:"false" doc:"Linha em embalagem já salva: o fator dela. A prévia conta a caixa da linha, como a gravação" jsonschema:"unidades por embalagem da linha já salva"`
	TabelaID     *uuid.UUID `json:"tabela_id,omitempty" required:"false" doc:"Tabela de preço da linha com valor_unit vazio; sem ela, a própria da loja ou a padrão"`
}

type SimularIn struct {
	LojaID      *uuid.UUID      `json:"loja_id,omitempty" required:"false" doc:"Vazio: a loja do usuário conectado"`
	ClienteID   *uuid.UUID      `json:"cliente_id,omitempty" required:"false"`
	Data        string          `json:"data,omitempty" required:"false" doc:"AAAA-MM-DD; vazio: hoje (Brasília)"`
	CupomCodigo string          `json:"cupom_codigo,omitempty" required:"false" maxLength:"30"`
	Itens       []SimularItemIn `json:"itens" minItems:"1" maxItems:"200"`
}

type SimularLinha struct {
	ItemID           uuid.UUID  `json:"item_id"`
	ItemNome         string     `json:"item_nome"`
	Quantidade       string     `json:"quantidade"`
	ValorUnit        string     `json:"valor_unit"`
	Cheio            string     `json:"cheio" doc:"Quantidade × valor unitário"`
	DescontoManual   string     `json:"desconto_manual"`
	DescontoPromocao string     `json:"desconto_promocao"`
	PromocaoID       *uuid.UUID `json:"promocao_id,omitempty"`
	Origem           string     `json:"origem,omitempty" doc:"Ex.: «Promoção Semana do Arroz · 20%»"`
	DescontoCupom    string     `json:"desconto_cupom"`
	Subtotal         string     `json:"subtotal" doc:"Valor final cobrado na linha"`
}

type SimularCupom struct {
	Codigo   string `json:"codigo"`
	Desconto string `json:"desconto"`
}

type SimularOut struct {
	Versao        int            `json:"versao" doc:"Versão do cálculo (gravada no pedido)"`
	Linhas        []SimularLinha `json:"linhas"`
	TotalCheio    string         `json:"total_cheio"`
	TotalPromocao string         `json:"total_promocao"`
	TotalCupom    string         `json:"total_cupom"`
	Total         string         `json:"total" doc:"Soma das linhas depois do desconto manual, da promoção e do cupom (sem frete nem desconto geral)"`
	Cupom         *SimularCupom  `json:"cupom,omitempty" doc:"Presente quando o cupom foi aplicado"`
	CupomErro     string         `json:"cupom_erro,omitempty" doc:"Motivo de o cupom informado não ser válido neste pedido"`
}

// Simular mostra quanto o pedido ficaria. É a leitura da tela do pedido, do simulador e do MCP: não grava nada.
func (s *Service) Simular(ctx context.Context, in SimularIn) (SimularOut, error) {
	if !(perms.Has(ctx, permPromoVer) || perms.Has(ctx, "vendas.orcamentos.criar") || perms.Has(ctx, "vendas.orcamentos.editar") || perms.Has(ctx, "vendas.vendas.criar") || perms.Has(ctx, "vendas.vendas.editar")) {
		return SimularOut{}, perms.Require(ctx, permPromoVer)
	}
	var out SimularOut
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		out, err = SimularTx(ctx, tx, in)
		return err
	})
	return out, err
}

func SimularTx(ctx context.Context, tx pgx.Tx, in SimularIn) (SimularOut, error) {
	f := apperr.Fields{}
	loja := uuid.Nil
	if in.LojaID != nil {
		loja = *in.LojaID
	} else if p, ok := authctx.From(ctx); ok {
		loja = p.LojaID
	}
	if loja == uuid.Nil {
		f.Add("loja_id", "Informe a loja.")
	} else if err := perms.RequireLoja(ctx, tx, loja); err != nil {
		return SimularOut{}, err
	}
	data := strings.TrimSpace(in.Data)
	if data == "" {
		data = br.Hoje()
	}
	precisao, err := num.LerPrecisao(ctx, tx)
	if err != nil {
		return SimularOut{}, err
	}
	cem := decimal.NewFromInt(100)
	linhas := make([]LinhaPromo, len(in.Itens))
	valores := make([]decimal.Decimal, len(in.Itens))
	nomes := make([]string, len(in.Itens))
	antes := make([]decimal.Decimal, len(in.Itens)) // o que a linha cobra antes da promoção e do cupom
	for i, it := range in.Itens {
		campo := fmt.Sprintf("itens.%d.", i)
		q, _ := num.LerQuantidadePositiva(f, campo+"quantidade", it.Quantidade)
		man := decimal.Zero
		if strings.TrimSpace(it.Desconto) != "" {
			man = num.DecimalOperacional(f, campo+"desconto", it.Desconto)
		}
		var v, bruto decimal.Decimal
		switch {
		case strings.TrimSpace(it.ValorUnit) != "":
			v = num.DecimalOperacional(f, campo+"valor_unit", it.ValorUnit)
			bruto = q.Mul(v)
		case f.Err() != nil:
		default:
			if it.TabelaID != nil {
				if err := confere(ctx, tx, f, campo+"tabela_id", "tabelas_preco", *it.TabelaID); err != nil {
					return SimularOut{}, err
				}
			}
			if it.EmbalagemID != nil {
				var err error
				if v, bruto, err = embalagemSemPreco(ctx, tx, f, campo, loja, it, q, precisao); err != nil {
					return SimularOut{}, err
				}
				break
			}
			r, err := ResolverPrecoTx(ctx, tx, ResolverPrecoIn{ItemID: it.ItemID, ClienteID: in.ClienteID, Quantidade: q, TabelaID: it.TabelaID, LojaID: &loja, Data: data})
			if err != nil {
				return SimularOut{}, err
			}
			v = decimal.RequireFromString(r.Valor)
			bruto = q.Mul(v)
		}
		switch it.DescontoTipo {
		case "", "valor":
		case "percentual":
			if man.GreaterThan(cem) {
				f.Add(campo+"desconto", "O desconto não pode passar de 100%.")
			}
			man = bruto.Mul(man).Div(cem)
		default:
			f.Add(campo+"desconto_tipo", "Use «valor» ou «percentual».")
		}
		nome, achou, err := db.NomeDe(ctx, tx, "itens", it.ItemID)
		if err != nil {
			return SimularOut{}, err
		}
		if !achou {
			f.Add(campo+"item_id", "Item não encontrado.")
			continue
		}
		nomes[i] = nome
		valores[i] = v
		// a mesma conta da gravação (`vendas/linhas.go` e `vendas/promocoes.go`): o motor recebe o desconto manual em centavos, e a
		// linha arredonda depois de tirar o desconto
		antes[i] = bruto.Sub(man).Round(2)
		linhas[i] = LinhaPromo{ItemID: it.ItemID, Qtd: q, Cheio: bruto.Round(2), Manual: man.Round(2), Travada: it.Manual}
	}
	if err := f.Err(); err != nil {
		return SimularOut{}, err
	}
	r, err := AplicarPromocoesTx(ctx, tx, AplicarPromocoesIn{LojaID: loja, Data: data, Linhas: linhas, CupomCodigo: in.CupomCodigo})
	if err != nil {
		return SimularOut{}, err
	}
	out := SimularOut{Versao: VersaoCalculoPromo, Linhas: make([]SimularLinha, len(linhas)), CupomErro: r.CupomErro}
	cheio, total := decimal.Zero, decimal.Zero
	for i, l := range linhas {
		d := r.Linhas[i]
		sub := decimal.Max(antes[i].Sub(d.Promocao).Sub(d.Cupom), decimal.Zero)
		cheio, total = cheio.Add(l.Cheio), total.Add(sub)
		out.Linhas[i] = SimularLinha{ItemID: l.ItemID, ItemNome: nomes[i], Quantidade: l.Qtd.String(), ValorUnit: valores[i].String(), Cheio: num.S2(l.Cheio), DescontoManual: num.S2(l.Manual),
			DescontoPromocao: num.S2(d.Promocao), PromocaoID: d.PromocaoID, Origem: d.Origem, DescontoCupom: num.S2(d.Cupom), Subtotal: num.S2(sub)}
	}
	out.TotalCheio, out.TotalPromocao, out.TotalCupom, out.Total = num.S2(cheio), num.S2(r.TotalPromocao), num.S2(r.TotalCupom), num.S2(total)
	if r.Cupom != nil {
		out.Cupom = &SimularCupom{Codigo: r.Cupom.Codigo, Desconto: num.S2(r.Cupom.Desconto)}
	}
	return out, nil
}

// embalagemSemPreco é a conta da gravação (`vendas/linhas.go`) para a linha de embalagem sem preço digitado: o preço próprio da
// embalagem ou o da unidade na tabela × fator, sem regras de preço. Volta o unitário na unidade base e o valor cheio da linha.
func embalagemSemPreco(ctx context.Context, tx pgx.Tx, f apperr.Fields, campo string, loja uuid.UUID, it SimularItemIn, q decimal.Decimal, p num.Precisao) (unit, cheio decimal.Decimal, err error) {
	e, msg, err := EmbalagemDaLinha(ctx, tx, it.ItemID, *it.EmbalagemID, "venda")
	if err != nil {
		return unit, cheio, err
	}
	if msg != "" {
		f.Add(campo+"embalagem_id", msg)
		return unit, cheio, nil
	}
	base, _, achou, err := PrecoDaCaixaTx(ctx, tx, loja, it.ItemID, it.TabelaID)
	if err != nil {
		return unit, cheio, err
	}
	if !achou {
		// item sem preço em tabela: o valor de venda do cadastro, como na gravação (item inexistente é recusado adiante)
		if _, err := db.Opcional(tx.QueryRow(ctx, `SELECT coalesce(valor_venda, 0) FROM itens WHERE id = $1`, it.ItemID), &base); err != nil {
			return unit, cheio, err
		}
	}
	if fator, ok := num.Texto(it.Fator); ok {
		e = e.NaCaixaGravada(fator, base) // fator-61b: a linha salva segue na caixa dela
	}
	preco := e.PrecoDe(base)
	// a gravação multiplica a quantidade de embalagens pelo preço dela; quando ela se recupera da quantidade base, a conta é essa
	n := q.Div(e.Fator).Round(num.Casas(p.Quantidades, 3))
	cheio = n.Mul(preco)
	if !n.Mul(e.Fator).Round(CasasQtdBase(p)).Equal(q) {
		cheio = q.Mul(preco).Div(e.Fator)
	}
	return e.UnitarioBase(preco, p), cheio, nil
}
