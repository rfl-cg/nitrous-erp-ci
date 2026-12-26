package telegram

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"nitrous/api/internal/conversa"
	pt "nitrous/api/internal/platform/texto"
)

// TextoDaConversa converte o resultado da conversa que vende (mensagem e cartões) em texto de Telegram: listas numeradas para escolher
// («responda com o número») e «confirmo» para fechar. Nada de Markdown: o texto vem de cadastros e não pode virar formatação.
func TextoDaConversa(out conversa.ComandoOutput, urlApp string) string {
	var b strings.Builder
	if t := pt.UmaLinha(out.Mensagem); t != "" {
		b.WriteString(t)
	}
	for _, c := range out.Cartoes {
		if b.Len() > 0 {
			b.WriteString("\n\n")
		}
		b.WriteString(cartaoEmTexto(c, urlApp))
	}
	if !out.Entendido && b.Len() == 0 {
		b.WriteString("Mensagem não reconhecida. Informe o produto e a quantidade,  por exemplo: «duas caixas de parafuso».")
	}
	return strings.TrimSpace(b.String())
}

func cartaoEmTexto(c conversa.Cartao, urlApp string) string {
	var b strings.Builder
	linha := func(s string) {
		if s != "" {
			b.WriteString(s + "\n")
		}
	}
	linha(pt.UmaLinha(c.Titulo))
	linha(pt.UmaLinha(c.Texto))
	switch c.Tipo {
	case conversa.TipoProdutos:
		for i, p := range c.Produtos {
			est := "estoque " + pt.UmaLinha(p.Estoque)
			if p.SemEstoque {
				est = "sem estoque"
			}
			linha(fmt.Sprintf("%d) %s: %s (%s)", i+1, pt.UmaLinha(p.Nome), pt.UmaLinha(p.Preco), est))
		}
		linha("Informe a quantidade e o produto para adicionar.")
	case conversa.TipoEscolha:
		for i, o := range c.Opcoes {
			l := fmt.Sprintf("%d) %s", i+1, pt.UmaLinha(o.Rotulo))
			if d := pt.UmaLinha(o.Detalhe); d != "" {
				l += ": " + d
			}
			linha(l)
		}
		linha("Responda com o número.")
	case conversa.TipoCarrinho, conversa.TipoResumo, conversa.TipoConfirmacao:
		for _, l := range c.Linhas {
			linha(fmt.Sprintf("%d) %s %s %s: %s", l.Indice+1, pt.UmaLinha(l.Quantidade), pt.UmaLinha(l.Unidade), pt.UmaLinha(l.Nome), pt.UmaLinha(l.Subtotal)))
		}
		if c.Total != "" {
			linha("Total: " + pt.UmaLinha(c.Total))
		}
		if c.Tipo == conversa.TipoConfirmacao {
			linha("Envie «confirmo» para gerar o orçamento ou use os botões.")
		}
	case conversa.TipoCliente:
		if c.Cliente != nil {
			linha(pt.UmaLinha(c.Cliente.Nome) + " (" + pt.UmaLinha(c.Cliente.Cidade) + ")")
			if c.Cliente.SaldoAberto != "" {
				linha("Saldo em aberto: " + pt.UmaLinha(c.Cliente.SaldoAberto))
			}
			if c.Cliente.UltimoPedido != "" {
				linha("Último pedido: " + pt.UmaLinha(c.Cliente.UltimoPedido))
			}
		}
	case conversa.TipoCondicoes:
		if c.Condicoes != nil {
			linha("Condição: " + pt.UmaLinha(c.Condicoes.Atual))
			for _, p := range c.Condicoes.Parcelas {
				linha(fmt.Sprintf("Parcela %d: %s em %s", p.Numero, pt.UmaLinha(p.Valor), pt.UmaLinha(p.Vencimento)))
			}
			linha(pt.UmaLinha(c.Condicoes.AvisoAlcada))
		}
	}
	linha(pt.UmaLinha(c.Aviso))
	if c.Link != "" && strings.TrimRight(urlApp, "/") != "" {
		linha(strings.TrimRight(urlApp, "/") + c.Link)
	}
	return strings.TrimSpace(b.String())
}

// partirTexto divide em mensagens de até 3500 caracteres (o limite do Telegram é 4096), preferindo cortar em linha.
func partirTexto(t string) []string {
	t = strings.TrimSpace(t)
	var out []string
	for utf8.RuneCountInString(t) > 3500 {
		r := []rune(t)
		corte := string(r[:3500])
		i := strings.LastIndex(corte, "\n")
		if i < 1000 {
			i = len(corte)
		}
		out = append(out, strings.TrimSpace(t[:i]))
		t = strings.TrimSpace(t[i:])
	}
	if t != "" {
		out = append(out, t)
	}
	return out
}
