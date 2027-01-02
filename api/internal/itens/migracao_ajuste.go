package itens

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/texto"
)

// RotuloMigracao é o nome da variação como ele entra no cadastro: a migração usa o mesmo para achar o saldo dela.
func RotuloMigracao(s string) string {
	return texto.Limitar(strings.TrimSpace(apperr.LimpaControle(s)), texto.MaxRotulo)
}

// AjustarParaMigracao deixa o item de outro sistema caber no cadastro e devolve os avisos. O produto não fica de fora por um campo longo
// ou errado: o que sai dele vai para a descrição. externo é o id na origem, para dar nome a quem veio sem nenhum.
func AjustarParaMigracao(in *ItemInput, externo string) []string {
	var notas, avisos []string
	guardar := func(rotulo, valor, aviso string) {
		notas = append(notas, rotulo+" no sistema antigo: "+valor)
		avisos = append(avisos, aviso)
	}
	in.Nome = strings.TrimSpace(apperr.LimpaControle(in.Nome))
	if in.Nome == "" {
		in.Nome = "Sem nome (" + externo + " no sistema antigo)"
		avisos = append(avisos, "Item sem nome: foi importado como «Sem nome» com o número dele no sistema antigo.")
	}
	if utf8.RuneCountInString(in.Nome) > texto.MaxNome {
		guardar("Nome", in.Nome, "O nome excedia o limite e foi truncado; o texto completo está na descrição.")
		in.Nome = texto.Limitar(in.Nome, texto.MaxNome)
	}
	// código de barras que o cadastro recusaria: longo demais, ou um EAN-13 com o dígito errado
	if motivo := barrasRuim(in.CodigoBarras); motivo != "" {
		guardar("Código de barras", in.CodigoBarras, "Código de barras "+motivo+": o item foi importado sem ele (está na descrição).")
		in.CodigoBarras = ""
	}
	if n := br.Digits(in.NCM); n != "" && len(n) != 8 {
		guardar("NCM", in.NCM, "NCM sem 8 números: o item foi importado sem NCM (está na descrição).")
		in.NCM = ""
	}
	if c := br.Digits(in.CEST); c != "" && len(c) != 7 {
		guardar("CEST", in.CEST, "CEST sem 7 números: o item foi importado sem CEST (está na descrição).")
		in.CEST = ""
	}
	if len(in.Variacoes) > texto.MaxVariacoes {
		in.Variacoes = slices.Clone(in.Variacoes[:texto.MaxVariacoes])
		avisos = append(avisos, "A grade excedia o limite de variações e foi truncada.")
	}
	vistos := map[string]bool{}
	for i := range in.Variacoes {
		v := &in.Variacoes[i]
		nome := RotuloMigracao(v.Variacao)
		if nome != strings.TrimSpace(v.Variacao) {
			avisos = append(avisos, fmt.Sprintf("O nome da variação excedia o limite e foi alterado para «%s».", nome))
		}
		for n := 2; vistos[strings.ToLower(nome)]; n++ {
			sufixo := fmt.Sprintf(" (%d)", n)
			nome = texto.Limitar(nome, texto.MaxRotulo-len(sufixo)) + sufixo
			avisos = append(avisos, fmt.Sprintf("Variação repetida: foi importada como «%s»; confira o estoque dessa variação.", nome))
		}
		vistos[strings.ToLower(nome)] = true
		v.Variacao = nome
		if motivo := barrasRuim(v.CodigoBarras); motivo != "" && utf8.RuneCountInString(v.CodigoBarras) > texto.MaxCodigoBarras {
			guardar("Código de barras da variação "+nome, v.CodigoBarras, "Código de barras de variação "+motivo+": a variação foi importada sem ele.")
			v.CodigoBarras = ""
		}
	}
	if len(notas) > 0 {
		in.Descricao = strings.TrimSpace(strings.Join(notas, "\n") + "\n" + in.Descricao)
	}
	if utf8.RuneCountInString(in.Descricao) > texto.MaxDescricaoItem {
		in.Descricao = texto.Limitar(in.Descricao, texto.MaxDescricaoItem)
		avisos = append(avisos, "A descrição excedia o limite e foi truncada.")
	}
	return avisos
}

// barrasRuim diz por que o cadastro recusaria o código de barras («» = serve).
func barrasRuim(c string) string {
	c = strings.TrimSpace(c)
	switch {
	case utf8.RuneCountInString(c) > texto.MaxCodigoBarras:
		return "longo demais"
	case br.DigitosExatos(c, 13) && !ValidEAN13(c):
		return "EAN-13 com o dígito verificador errado"
	}
	return ""
}
