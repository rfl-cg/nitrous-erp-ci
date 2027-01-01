package cobranca

import (
	"net/url"
	"strconv"
	"strings"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/br"
)

// Passo é uma etapa da régua. Dias é relativo ao vencimento: -3 = três dias antes, 7 = sete dias depois.
type Passo struct {
	Dias     int    `json:"dias" minimum:"-60" maximum:"365" doc:"Relativo ao vencimento: negativo = antes; 7 = sete dias depois"`
	Assunto  string `json:"assunto" minLength:"1" maxLength:"200"`
	Mensagem string `json:"mensagem" minLength:"1" maxLength:"4000" doc:"Pode usar {cliente}, {loja}, {numero}, {vencimento}, {valor}, {atraso}, {multa}, {juros} e {total}"`
	Ativo    bool   `json:"ativo"`
}

// Variaveis são os campos que o texto do passo aceita.
var Variaveis = []string{"{cliente}", "{loja}", "{numero}", "{vencimento}", "{valor}", "{atraso}", "{multa}", "{juros}", "{total}"}

// Sugestao é a régua que a tela oferece para quem ainda não tem passos (nada é gravado até a empresa salvar).
func Sugestao() []Passo {
	rodape := "\n\nCaso o pagamento já tenha sido feito, desconsidere este aviso. Em caso de dúvida, responda a este e-mail.\n{loja}"
	return []Passo{
		{-3, "Lembrete: sua conta vence em breve", "Olá, {cliente}.\n\nLembramos que a conta nº {numero}, no valor de {valor}, vence em {vencimento}." + rodape, true},
		{1, "Conta nº {numero} venceu", "Olá, {cliente}.\n\nNão identificamos o pagamento da conta nº {numero}, de {valor}, que venceu em {vencimento}." + rodape, true},
		{7, "Conta nº {numero} em atraso há {atraso} dias", "Olá, {cliente}.\n\nA conta nº {numero}, de {valor}, venceu em {vencimento} e permanece em aberto há {atraso} dias.\nPara pagamento hoje, o valor com multa e juros é de {total} (multa {multa} e juros {juros})." + rodape, true},
		{15, "Aviso final: conta nº {numero}", "Olá, {cliente}.\n\nA conta nº {numero}, de {valor}, está em atraso há {atraso} dias.\nPara regularizar hoje, o valor com multa e juros é de {total}. Aguardamos o seu retorno para combinar o pagamento." + rodape, true},
	}
}

// DadosMensagem alimenta as variáveis do texto.
type DadosMensagem struct {
	Cliente, Loja, Numero, Vencimento string
	Valor, Multa, Juros               decimal.Decimal
	Atraso                            int
}

// brl formata em reais, no padrão brasileiro (R$ 1.234,56).
func brl(d decimal.Decimal) string { return br.ReaisSinalAntes(d) }

// Montar troca as variáveis. Variável desconhecida fica como está.
func (d DadosMensagem) Montar(texto string) string {
	atraso := d.Atraso
	if atraso < 0 {
		atraso = 0
	}
	return strings.NewReplacer(
		"{cliente}", d.Cliente, "{loja}", d.Loja, "{numero}", d.Numero, "{vencimento}", br.DataBR(d.Vencimento),
		"{valor}", brl(d.Valor), "{atraso}", strconv.Itoa(atraso), "{multa}", brl(d.Multa), "{juros}", brl(d.Juros), "{total}", brl(d.Valor.Add(d.Multa).Add(d.Juros)),
	).Replace(texto)
}

// LinkWhatsApp devolve o link wa.me com a mensagem pronta, ou "" se o telefone não serve. Só abre a conversa: quem
// manda é a pessoa (o envio automático depende da V-04). Aceita DDD + número, com ou sem o 55.
func LinkWhatsApp(telefone, mensagem string) string {
	n := br.NumeroWhatsApp(telefone)
	if n == "" {
		return ""
	}
	return "https://wa.me/" + n + "?text=" + url.QueryEscape(mensagem)
}
