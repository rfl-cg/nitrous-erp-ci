package vendas

import (
	"github.com/google/uuid"

	cadItens "nitrous/api/internal/itens"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/num"
)

// fator-61b: a linha em embalagem de um orçamento ou de uma venda já salvos fica na caixa com que foi salva. `PedidoItemInput.Fator`
// diz em qual caixa a linha foi vista (o da linha gravada ou o do cadastro de hoje); sem ele, vale o da linha gravada de onde ela vem.

// EmCaixa: a linha foi salva numa embalagem, e a quantidade e o preço que a pessoa vê são os da caixa. A embalagem pode ter saído do
// cadastro depois: a linha fica sem o id e segue em caixas, por isso ninguém decide isto pelo `embalagem_id`.
func (it PedidoItem) EmCaixa() bool { return it.EmbalagemFator != "" }

// caixasDasLinhas devolve, para cada linha da entrada, a gravada de onde vem a caixa (nil = a caixa de hoje) e se esse par foi um
// palpite (cadItens.CasarLinhas).
func caixasDasLinhas(in []PedidoItemInput, gravadas []PedidoItem) ([]*PedidoItem, []bool, error) {
	out, incertas := make([]*PedidoItem, len(in)), make([]bool, len(in))
	qtd := func(v string) string {
		if d, ok := num.Texto(v); ok {
			return d.String()
		}
		return v
	}
	// a embalagem excluída do cadastro fica sem id (as duas sem id casam)
	chave := func(item uuid.UUID, emb *uuid.UUID, resto string) string {
		if emb == nil {
			return item.String() + "/|" + resto
		}
		return item.String() + "/" + emb.String() + "|" + resto
	}
	// as linhas que informam o fator: cada uma fica com uma gravada diferente
	informada := [][]string{make([]string, len(in)), make([]string, len(in)), make([]string, len(in))}
	noFator := [][]string{make([]string, len(gravadas)), make([]string, len(gravadas)), make([]string, len(gravadas))}
	falta := false
	for i, it := range in {
		if fator, ok := num.Texto(it.Fator); ok {
			informada[0][i] = chave(it.ItemID, it.EmbalagemID, fator.String()+"|"+qtd(it.Quantidade)+"|"+qtd(it.ValorUnit))
			informada[1][i] = chave(it.ItemID, it.EmbalagemID, fator.String()+"|"+qtd(it.Quantidade))
			informada[2][i] = chave(it.ItemID, it.EmbalagemID, fator.String())
		} else if it.EmbalagemID != nil {
			falta = true
		}
	}
	for j, g := range gravadas {
		if !g.EmCaixa() {
			continue
		}
		fator := num.DecOuZero(g.EmbalagemFator).String()
		noFator[0][j] = chave(g.ItemID, g.EmbalagemID, fator+"|"+qtd(g.EmbalagemQuantidade)+"|"+qtd(g.EmbalagemValor))
		noFator[1][j] = chave(g.ItemID, g.EmbalagemID, fator+"|"+qtd(g.EmbalagemQuantidade))
		noFator[2][j] = chave(g.ItemID, g.EmbalagemID, fator)
	}
	pares, usada := cadItens.Reivindicar(informada, noFator)
	for i, j := range pares {
		if j >= 0 {
			out[i] = &gravadas[j]
		}
	}
	if !falta || len(gravadas) == 0 {
		return out, incertas, nil
	}
	// do mais preciso ao mais geral: quantidade e preço da caixa, quantidade, só a embalagem
	entrada := [][]string{make([]string, len(in)), make([]string, len(in)), make([]string, len(in))}
	salva := [][]string{make([]string, len(gravadas)), make([]string, len(gravadas)), make([]string, len(gravadas))}
	for i, it := range in {
		if it.Fator == "" && it.EmbalagemID != nil {
			entrada[0][i] = chave(it.ItemID, it.EmbalagemID, qtd(it.Quantidade)+"|"+qtd(it.ValorUnit))
			entrada[1][i] = chave(it.ItemID, it.EmbalagemID, qtd(it.Quantidade))
			entrada[2][i] = chave(it.ItemID, it.EmbalagemID, "*")
		}
	}
	fatores := make([]string, len(gravadas))
	for j, g := range gravadas {
		fatores[j] = g.EmbalagemFator
		if !usada[j] && g.EmCaixa() && g.EmbalagemID != nil {
			salva[0][j] = chave(g.ItemID, g.EmbalagemID, qtd(g.EmbalagemQuantidade)+"|"+qtd(g.EmbalagemValor))
			salva[1][j] = chave(g.ItemID, g.EmbalagemID, qtd(g.EmbalagemQuantidade))
			salva[2][j] = chave(g.ItemID, g.EmbalagemID, "*")
		}
	}
	par, palpite, ok := cadItens.CasarLinhas(entrada, salva, fatores, 1) // só quantidade e preço iguais dão certeza
	if !ok {
		return nil, nil, apperr.InvalidMsg(cadItens.MsgCaixaAmbigua)
	}
	for i, j := range par {
		if j >= 0 {
			out[i], incertas[i] = &gravadas[j], palpite[i]
		}
	}
	return out, incertas, nil
}

// semCaixaGravada solta as linhas (na mesma ordem das do original) da caixa com que ele foi salvo: a cópia e o «refazer» são
// pedidos novos, na caixa de hoje. A linha cuja embalagem saiu do cadastro volta à unidade base.
func semCaixaGravada(in []PedidoItemInput, salvas []PedidoItem) {
	for i := range in {
		if in[i].Fator != "" && in[i].EmbalagemID == nil {
			in[i].Quantidade, in[i].ValorUnit = salvas[i].Quantidade, salvas[i].ValorUnit
		}
		in[i].Fator = ""
	}
}

// ManterCaixas: a entrada que o servidor montou a partir de um retrato do documento (revisão, «desfazer» do Assistente) volta à caixa
// que informa, mesmo que o cadastro tenha mudado e a linha já não esteja no documento. Não é para entrada vinda de fora.
func (in *PedidoInput) ManterCaixas() {
	in.caixas = nil
	for _, it := range in.Itens {
		if it.Fator != "" {
			in.caixas = append(in.caixas, PedidoItem{ItemID: it.ItemID, EmbalagemID: it.EmbalagemID, EmbalagemFator: it.Fator, EmbalagemQuantidade: it.Quantidade, EmbalagemValor: it.ValorUnit})
		}
	}
}
