package vendas

import (
	"github.com/google/uuid"

	cadItens "nitrous/api/internal/itens"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/num"
)

// fator-61b: a linha em embalagem de um orçamento ou de uma venda já salvos fica na caixa com que foi salva. `PedidoItemInput.Fator`
// diz em qual caixa a linha foi vista (o da linha gravada ou o do cadastro de hoje); sem ele, vale o da linha gravada de onde ela vem.

// emCaixaGravada: a linha foi salva numa embalagem (que pode ter saído do cadastro depois).
func emCaixaGravada(it PedidoItem) bool { return it.EmbalagemFator != "" }

// mesmaEmbalagem: a entrada e a linha gravada são do mesmo produto na mesma embalagem (as duas sem id = embalagem excluída).
func mesmaEmbalagem(it PedidoItemInput, g PedidoItem) bool {
	return emCaixaGravada(g) && g.ItemID == it.ItemID && num.IgualPtr(it.EmbalagemID, g.EmbalagemID)
}

// caixasDasLinhas devolve, para cada linha da entrada, a gravada de onde vem a caixa (nil = a caixa de hoje).
func caixasDasLinhas(in []PedidoItemInput, gravadas []PedidoItem) ([]*PedidoItem, error) {
	out := make([]*PedidoItem, len(in))
	usada := make([]bool, len(gravadas))
	falta := false
	for i, it := range in {
		if fator, ok := num.Texto(it.Fator); ok {
			for j, g := range gravadas {
				if mesmaEmbalagem(it, g) && num.DecOuZero(g.EmbalagemFator).Equal(fator) {
					out[i], usada[j] = &gravadas[j], true
					break
				}
			}
		} else if it.EmbalagemID != nil {
			falta = true
		}
	}
	if !falta || len(gravadas) == 0 {
		return out, nil
	}
	qtd := func(v string) string {
		if d, ok := num.Texto(v); ok {
			return d.String()
		}
		return v
	}
	chave := func(item uuid.UUID, emb uuid.UUID, resto string) string {
		return item.String() + "/" + emb.String() + "|" + resto
	}
	// do mais preciso ao mais geral: quantidade e preço da caixa, quantidade, só a embalagem
	entrada := [][]string{make([]string, len(in)), make([]string, len(in)), make([]string, len(in))}
	salva := [][]string{make([]string, len(gravadas)), make([]string, len(gravadas)), make([]string, len(gravadas))}
	for i, it := range in {
		if it.Fator == "" && it.EmbalagemID != nil {
			entrada[0][i] = chave(it.ItemID, *it.EmbalagemID, qtd(it.Quantidade)+"|"+qtd(it.ValorUnit))
			entrada[1][i] = chave(it.ItemID, *it.EmbalagemID, qtd(it.Quantidade))
			entrada[2][i] = chave(it.ItemID, *it.EmbalagemID, "*")
		}
	}
	fatores := make([]string, len(gravadas))
	for j, g := range gravadas {
		fatores[j] = g.EmbalagemFator
		if !usada[j] && emCaixaGravada(g) && g.EmbalagemID != nil {
			salva[0][j] = chave(g.ItemID, *g.EmbalagemID, qtd(g.EmbalagemQuantidade)+"|"+qtd(g.EmbalagemValor))
			salva[1][j] = chave(g.ItemID, *g.EmbalagemID, qtd(g.EmbalagemQuantidade))
			salva[2][j] = chave(g.ItemID, *g.EmbalagemID, "*")
		}
	}
	par, ok := cadItens.CasarLinhas(entrada, salva, fatores, 1) // só quantidade e preço iguais dão certeza
	if !ok {
		return nil, apperr.InvalidMsg("Há linhas do mesmo produto em embalagens com fatores diferentes e não dá para saber qual é qual. Informe o «fator» de cada linha.")
	}
	for i, j := range par {
		if j >= 0 {
			out[i] = &gravadas[j]
		}
	}
	return out, nil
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
