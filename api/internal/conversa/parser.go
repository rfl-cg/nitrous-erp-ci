// Package conversa é a «Conversa que opera o ERP» (CO-01): o vendedor monta um orçamento falando, digitando ou tocando. Um interpretador
// local (sem IA, sem custo) entende os comandos comuns em português; a DeepSeek só entra quando ele não entende, e mesmo assim só
// traduz a frase em comandos da mesma lista. Quem grava é sempre o service de vendas, e o passo final («Gerar orçamento») só vale com a
// confirmação de uma pessoa (toque ou a palavra «confirmo»).
package conversa

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/texto"
)

// Acao é o que um comando pede. A lista é fechada: a IA também só consegue pedir estas (menos Confirmar e Cancelar).
type Acao string

const (
	AcaoNada          Acao = ""
	AcaoAdicionar     Acao = "adicionar"
	AcaoRemoverUltimo Acao = "remover_ultimo"
	AcaoRemover       Acao = "remover"
	AcaoQuantidade    Acao = "quantidade"
	AcaoDesfazer      Acao = "desfazer"
	AcaoConfirmar     Acao = "confirmar"
	AcaoCancelar      Acao = "cancelar"
	AcaoCliente       Acao = "cliente"
	AcaoCondicao      Acao = "condicao"
	AcaoDesconto      Acao = "desconto"
	AcaoRepetir       Acao = "repetir"
	AcaoCostuma       Acao = "costuma"
	AcaoDevendo       Acao = "devendo"
	AcaoEstoque       Acao = "estoque"
	AcaoMostrar       Acao = "mostrar"
	AcaoEscolher      Acao = "escolher"
	AcaoResumo        Acao = "resumo"
)

// Comando é o resultado do interpretador. Quantidade usa ponto decimal («2.5»); vazio = 1.
type Comando struct {
	Acao       Acao   `json:"acao"`
	Termo      string `json:"termo,omitempty"`
	Quantidade string `json:"quantidade,omitempty"`
	Unidade    string `json:"unidade,omitempty"`
	Percentual string `json:"percentual,omitempty"`
	Parcelas   []int  `json:"parcelas,omitempty"`
	AVista     bool   `json:"a_vista,omitempty"`
	Opcao      int    `json:"opcao,omitempty"`
}

// normalizar põe em minúsculas, tira acentos e pontuação (exceto vírgula/ponto entre dígitos, % e barra).
func normalizar(s string) string {
	return texto.Espacos(limparFrase(br.SemAcento(strings.ToLower(s))))
}

// limparFrase troca por espaço o que não é letra, dígito, %, /, - ou vírgula/ponto entre dígitos; não muda caixa nem acento
// (normalizar e preservar partem dela).
func limparFrase(s string) string {
	var b strings.Builder
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '%' || r == '/' || r == ',' || r == '.' || r == '-' {
			b.WriteRune(r)
		} else {
			b.WriteByte(' ')
		}
	}
	// vírgula e ponto que não estão entre dígitos viram espaço
	runas := []rune(b.String())
	for i, r := range runas {
		if r == ',' || r == '.' {
			if !(i > 0 && i+1 < len(runas) && unicode.IsDigit(runas[i-1]) && unicode.IsDigit(runas[i+1])) {
				runas[i] = ' '
			}
		}
	}
	return string(runas)
}

var unidadesNum = map[string]int{
	"zero": 0, "um": 1, "uma": 1, "dois": 2, "duas": 2, "tres": 3, "quatro": 4, "cinco": 5, "seis": 6, "sete": 7, "oito": 8, "nove": 9,
	"dez": 10, "onze": 11, "doze": 12, "treze": 13, "catorze": 14, "quatorze": 14, "quinze": 15, "dezesseis": 16, "dezessete": 17,
	"dezoito": 18, "dezenove": 19,
}

var dezenasNum = map[string]int{"vinte": 20, "trinta": 30, "quarenta": 40, "cinquenta": 50, "sessenta": 60, "setenta": 70, "oitenta": 80, "noventa": 90}
var centenasNum = map[string]int{"cem": 100, "cento": 100, "duzentos": 200, "duzentas": 200, "trezentos": 300, "trezentas": 300, "quatrocentos": 400, "quatrocentas": 400,
	"quinhentos": 500, "quinhentas": 500, "seiscentos": 600, "seiscentas": 600, "setecentos": 700, "setecentas": 700, "oitocentos": 800, "oitocentas": 800,
	"novecentos": 900, "novecentas": 900, "mil": 1000}

// reNumero aceita «12», «2,5», «2.5» e o milhar brasileiro «1.500» / «1.500,75» (grupos de exatamente 3 dígitos depois do ponto).
var reNumero = regexp.MustCompile(`^(?:[1-9]\d{0,2}(?:\.\d{3})+(?:,\d+)?|\d+(?:[.,]\d+)?)$`)
var reMilhar = regexp.MustCompile(`^[1-9]\d{0,2}(?:\.\d{3})+(?:,\d+)?$`)

// numeroDecimal converte o número falado ou digitado em texto com ponto decimal: «1.500» = 1500 (milhar), «2,5» = 2.5, «1.5» = 1.5.
func numeroDecimal(s string) string {
	if reMilhar.MatchString(s) {
		s = strings.ReplaceAll(s, ".", "")
	}
	return strings.ReplaceAll(s, ",", ".")
}

// eMeia diz se, a partir de i, vem «e meio» / «e meia».
func eMeia(t []string, i int) bool {
	return i+1 < len(t) && t[i] == "e" && (t[i+1] == "meio" || t[i+1] == "meia")
}

// somarMeio soma 0,5 a um inteiro em texto («1» → «1.5»); com dúzia, a «meia» é meia dúzia (6 unidades).
func somarMeio(q string, duzia bool) string {
	if duzia {
		return strconv.Itoa(atoi(q) + 6)
	}
	return q + ".5"
}

// lerQuantidade lê a quantidade no começo dos tokens e devolve o valor (como texto decimal), quantos tokens gastou e se a unidade
// da quantidade já é conhecida («dúzia» = 12 unidades).
func lerQuantidade(t []string) (string, int) {
	if len(t) == 0 {
		return "", 0
	}
	// «meia dúzia», «uma dúzia», «dúzia e meia»
	if t[0] == "meia" && len(t) > 1 && (t[1] == "duzia" || t[1] == "duzias") {
		return "6", 2
	}
	if (t[0] == "uma" || t[0] == "1") && len(t) > 1 && t[1] == "duzia" {
		if eMeia(t, 2) {
			return "18", 4
		}
		return "12", 2
	}
	if t[0] == "duzia" || t[0] == "duzias" {
		if eMeia(t, 1) {
			return "18", 3
		}
		return "12", 1
	}
	if n, ok := inteiroPorExtenso(t); ok {
		if len(t) > n.gastos && (t[n.gastos] == "duzia" || t[n.gastos] == "duzias") {
			q, g := strconv.Itoa(n.valor*12), n.gastos+1
			if eMeia(t, g) {
				return somarMeio(q, true), g + 2
			}
			return q, g
		}
		if eMeia(t, n.gastos) { // «um e meio», «dois e meio»
			return somarMeio(strconv.Itoa(n.valor), false), n.gastos + 2
		}
		return strconv.Itoa(n.valor), n.gastos
	}
	if reNumero.MatchString(t[0]) {
		v := numeroDecimal(t[0])
		inteiro := !strings.Contains(v, ".")
		if len(t) > 1 && (t[1] == "duzia" || t[1] == "duzias") && inteiro {
			q := strconv.Itoa(atoi(v) * 12)
			if eMeia(t, 2) {
				return somarMeio(q, true), 4
			}
			return q, 2
		}
		if inteiro && eMeia(t, 1) {
			return somarMeio(v, false), 3
		}
		return v, 1
	}
	if t[0] == "meio" || t[0] == "meia" {
		return "0.5", 1
	}
	return "", 0
}

type numLido struct{ valor, gastos int }

// inteiroPorExtenso entende de «zero» a «novecentos e noventa e nove» (e «mil»).
func inteiroPorExtenso(t []string) (numLido, bool) {
	i, total, achou := 0, 0, false
	for i < len(t) {
		w := t[i]
		if w == "e" && achou && i+1 < len(t) {
			if _, ok := parteNumero(t[i+1]); ok {
				i++
				continue
			}
			break
		}
		v, ok := parteNumero(w)
		if !ok {
			break
		}
		if w == "mil" {
			if total == 0 {
				total = 1000
			} else {
				total *= 1000
			}
		} else {
			total += v
		}
		achou = true
		i++
	}
	return numLido{total, i}, achou
}

func parteNumero(w string) (int, bool) {
	if v, ok := unidadesNum[w]; ok {
		return v, true
	}
	if v, ok := dezenasNum[w]; ok {
		return v, true
	}
	if v, ok := centenasNum[w]; ok {
		return v, true
	}
	return 0, false
}

func atoi(s string) int {
	n := 0
	for _, c := range s {
		if c < '0' || c > '9' {
			break
		}
		n = n*10 + int(c-'0')
	}
	return n
}

// unidades de venda que a pessoa fala depois da quantidade. Mapeiam para a sigla que a embalagem do produto costuma ter.
var unidadesFala = map[string]string{
	"caixa": "cx", "caixas": "cx", "cx": "cx", "fardo": "fd", "fardos": "fd", "fd": "fd", "pacote": "pct", "pacotes": "pct", "pct": "pct",
	"unidade": "un", "unidades": "un", "un": "un", "kg": "kg", "quilo": "kg", "quilos": "kg", "kilo": "kg", "kilos": "kg",
	"metro": "m", "metros": "m", "litro": "l", "litros": "l", "par": "par", "pares": "par", "saco": "sc", "sacos": "sc", "peca": "pc", "pecas": "pc",
	"display": "disp", "displays": "disp", "bandeja": "bdj", "bandejas": "bdj", "rolo": "rl", "rolos": "rl",
}

var preposicoes = map[string]bool{"de": true, "do": true, "da": true, "dos": true, "das": true, "d": true}
var artigos = map[string]bool{"o": true, "a": true, "os": true, "as": true, "um": true, "uma": true}

// verbosDePedido são os verbos que mostram que a frase pede item, mesmo depois de «o cliente».
var verbosDePedido = map[string]bool{"quer": true, "precisa": true, "pediu": true, "pede": true, "leva": true, "queria": true, "quero": true}

var reDesconto = regexp.MustCompile(`(\d+(?:[.,]\d+)?)\s*(?:%|por cento)`)

// Condição de pagamento: «em 3x» (abre o comando), «3x»/«3 vezes» e os separadores de «30/60/90» (parcelasDe).
var (
	reEmParcelas  = regexp.MustCompile(`^em \d+ ?(x|vezes)`)
	reVezes       = regexp.MustCompile(`^(\d{1,2}) ?(?:x|vezes)$`)
	reSepParcelas = regexp.MustCompile(`[/ -]+`)
)

var reParcelasBarra = regexp.MustCompile(`^\d{1,3}(?:[/ -]\d{1,3})+$`)

// Interpretar entende a frase localmente. Devolve AcaoNada quando não reconhece (aí o chamador decide se chama a IA).
// temPendente diz que há uma escolha esperando (chips): «o segundo» ou «2» respondem a ela.
func Interpretar(frase string, temPendente bool) Comando {
	n := normalizar(frase)
	if n == "" {
		return Comando{}
	}
	t := strings.Fields(n)
	resto := func(de int) string { return strings.Join(t[de:], " ") }

	// ----- palavras de controle (frase curta, sem outra coisa junto) -----
	switch n {
	case "confirmo", "confirma", "confirmar", "pode confirmar", "confirmo sim", "sim confirmo", "pode gerar", "gera", "gerar orcamento", "gerar o orcamento", "gera o orcamento", "fecha", "fechar", "fecha o pedido", "finaliza", "finalizar", "fecha o orcamento":
		return Comando{Acao: AcaoConfirmar}
	case "cancela", "cancelar", "cancela tudo", "cancela o pedido", "descarta", "descartar", "descarta tudo", "cancela o orcamento":
		return Comando{Acao: AcaoCancelar}
	case "volta", "voltar", "desfaz", "desfazer", "desfaz isso", "volta atras", "volta um passo", "desfaz o ultimo passo":
		return Comando{Acao: AcaoDesfazer}
	case "resumo", "mostra o resumo", "o resumo", "como esta", "como ta o pedido", "mostra o pedido", "mostra o carrinho":
		return Comando{Acao: AcaoResumo}
	}
	if n == "tira o ultimo" || n == "remove o ultimo" || n == "retira o ultimo" || n == "tira o ultimo item" || n == "remove o ultimo item" || n == "apaga o ultimo" || n == "exclui o ultimo" {
		return Comando{Acao: AcaoRemoverUltimo}
	}

	// ----- escolha entre chips: «o segundo», «2», «opção 3», «esse» -----
	if temPendente {
		ordinais := map[string]int{"primeiro": 1, "primeira": 1, "segundo": 2, "segunda": 2, "terceiro": 3, "terceira": 3, "quarto": 4, "quarta": 4, "quinto": 5, "quinta": 5, "esse": 1, "essa": 1, "este": 1, "esta": 1}
		for i := len(t) - 1; i >= 0 && i >= len(t)-2; i-- {
			if v, ok := ordinais[t[i]]; ok && len(t) <= 3 {
				return Comando{Acao: AcaoEscolher, Opcao: v}
			}
		}
		if len(t) <= 2 {
			x := t[len(t)-1]
			if (len(t) == 1 || t[0] == "opcao" || t[0] == "numero" || t[0] == "a" || t[0] == "o") && reNumero.MatchString(x) && !strings.ContainsAny(x, ",.") {
				return Comando{Acao: AcaoEscolher, Opcao: atoi(x)}
			}
			if v, ok := unidadesNum[x]; ok && (len(t) == 1 || t[0] == "opcao" || t[0] == "numero" || t[0] == "a" || t[0] == "o") {
				return Comando{Acao: AcaoEscolher, Opcao: v}
			}
		}
	}

	// ----- consultas e atalhos -----
	if strings.Contains(n, "costuma levar") || strings.Contains(n, "costuma comprar") || strings.Contains(n, "costuma pedir") {
		return Comando{Acao: AcaoCostuma, Termo: termoDepois(n, []string{"o que o ", "o que a ", "o que "}, " costuma")}
	}
	if strings.Contains(n, "esta devendo") || strings.Contains(n, "ta devendo") || strings.Contains(n, "saldo em aberto") || strings.Contains(n, "esta em aberto") || strings.Contains(n, "deve alguma") || strings.Contains(n, "tem debito") || strings.Contains(n, "tem divida") {
		return Comando{Acao: AcaoDevendo, Termo: termoDepois(n, []string{"o ", "a "}, " esta devendo")}
	}
	if strings.HasPrefix(n, "repete o ultimo pedido") || strings.HasPrefix(n, "repete o ultimo") || strings.HasPrefix(n, "repetir o ultimo pedido") || strings.HasPrefix(n, "repete o pedido") || strings.HasPrefix(n, "mesmo pedido da ultima vez") {
		cli := ""
		for _, p := range []string{"repete o ultimo pedido ", "repetir o ultimo pedido ", "repete o ultimo ", "repete o pedido "} {
			if strings.HasPrefix(n, p) {
				cli = strings.TrimSpace(n[len(p):])
				break
			}
		}
		cli = limparCliente(cli)
		if cli == "pedido" {
			cli = ""
		}
		return Comando{Acao: AcaoRepetir, Termo: cli}
	}
	for _, p := range []string{"quanto tem de ", "quanto tem do ", "quanto tem da ", "tem estoque de ", "tem estoque do ", "tem estoque da ", "estoque de ", "estoque do ", "estoque da ", "saldo de ", "saldo do ", "saldo da "} {
		if strings.HasPrefix(n, p) {
			return Comando{Acao: AcaoEstoque, Termo: strings.TrimSpace(n[len(p):])}
		}
	}
	for _, p := range []string{"mostra ", "mostrar ", "procura ", "busca ", "buscar ", "procurar ", "tem ", "ve ", "ver ", "quais "} {
		if strings.HasPrefix(n, p) && len(t) >= 2 {
			r := strings.TrimSpace(n[len(p):])
			for _, a := range []string{"o ", "a ", "os ", "as ", "de ", "do ", "da "} {
				r = strings.TrimPrefix(r, a)
			}
			if r != "" && r != "pedido" && r != "carrinho" {
				return Comando{Acao: AcaoMostrar, Termo: r}
			}
		}
	}

	// ----- remover item por nome -----
	for _, v := range []string{"tira ", "remove ", "retira ", "tirar ", "remover ", "apaga ", "exclui "} {
		if strings.HasPrefix(n, v) {
			r := strings.Fields(strings.TrimPrefix(n, v))
			for len(r) > 0 && (artigos[r[0]] || preposicoes[r[0]]) {
				r = r[1:]
			}
			if len(r) > 0 && r[0] != "ultimo" {
				return Comando{Acao: AcaoRemover, Termo: strings.Join(r, " ")}
			}
		}
	}

	// ----- desconto: «dá 10% de desconto» -----
	if strings.Contains(n, "desconto") {
		if m := reDesconto.FindStringSubmatch(n); m != nil {
			return Comando{Acao: AcaoDesconto, Percentual: strings.ReplaceAll(m[1], ",", ".")}
		}
	}

	// ----- condição de pagamento -----
	switch n {
	case "a vista", "avista", "pagamento a vista", "pagamento avista", "condicao a vista", "fica a vista", "e a vista", "pago a vista":
		return Comando{Acao: AcaoCondicao, AVista: true}
	}
	if strings.HasPrefix(n, "condicao ") || strings.HasPrefix(n, "pagamento ") || strings.HasPrefix(n, "prazo ") || strings.HasPrefix(n, "parcelado ") || strings.HasPrefix(n, "pagar em ") || strings.HasPrefix(n, "em ") && reEmParcelas.MatchString(n) {
		r := n
		for _, p := range []string{"condicao de pagamento ", "condicao ", "pagamento ", "prazo ", "parcelado em ", "parcelado ", "pagar em ", "em "} {
			if strings.HasPrefix(r, p) {
				r = strings.TrimPrefix(r, p)
				break
			}
		}
		r = strings.TrimSpace(r)
		if r == "a vista" || r == "avista" {
			return Comando{Acao: AcaoCondicao, AVista: true}
		}
		if ps := parcelasDe(r); len(ps) > 0 {
			return Comando{Acao: AcaoCondicao, Parcelas: ps, Termo: r}
		}
		return Comando{Acao: AcaoCondicao, Termo: r}
	}
	if reParcelasBarra.MatchString(n) && strings.ContainsAny(n, "/ -") {
		return Comando{Acao: AcaoCondicao, Parcelas: parcelasDe(n), Termo: n}
	}

	// ----- cliente -----
	for _, p := range []string{"cliente ", "o cliente ", "pro cliente ", "para o cliente ", "pra o cliente ", "pedido para o cliente ", "pedido pro cliente ", "pedido do cliente ", "orcamento para o cliente ", "orcamento pro cliente ", "orcamento do cliente ", "novo pedido para o cliente ", "novo pedido pro cliente ", "pedido para ", "pedido pro ", "pedido pra ", "novo pedido para ", "novo pedido pro ", "novo pedido pra ", "orcamento para ", "orcamento pro ", "orcamento pra ", "o pedido e do ", "o pedido e da ", "e pro ", "e pra ", "e para o ", "e para a "} {
		if strings.HasPrefix(n, p) {
			c := limparCliente(strings.TrimSpace(n[len(p):]))
			// «o cliente quer 3 parafusos» é um pedido de item, não o nome de um cliente
			if f := strings.Fields(c); len(f) > 1 && verbosDePedido[f[0]] {
				return Interpretar(c, temPendente)
			}
			if c != "" {
				return Comando{Acao: AcaoCliente, Termo: c}
			}
		}
	}

	// ----- adicionar: «duas caixas de parafuso», «3 do 10», «adiciona 5 x», «mais 2 x» -----
	k := 0
	for k < len(t) {
		switch t[k] {
		case "adiciona", "adicionar", "coloca", "colocar", "poe", "bota", "inclui", "incluir", "quero", "quer", "queria", "precisa", "pediu", "pede", "leva", "preciso", "manda", "mais", "soma", "lanca", "bota mais", "poe mais", "adicione", "coloque", "inclua":
			k++
			continue
		}
		break
	}
	if k < len(t) && (t[k] == "de" || t[k] == "mais") {
		k++
	}
	q, g := lerQuantidade(t[k:])
	if g > 0 {
		k += g
		cmd := Comando{Acao: AcaoAdicionar, Quantidade: q}
		if k < len(t) {
			if u, ok := unidadesFala[t[k]]; ok {
				cmd.Unidade = u
				k++
				// «um quilo e meio», «duas caixas e meia»: o meio vem depois da unidade
				if eMeia(t, k) && !strings.Contains(cmd.Quantidade, ".") {
					cmd.Quantidade = somarMeio(cmd.Quantidade, false)
					k += 2
				}
			}
		}
		for k < len(t) && (preposicoes[t[k]] || artigos[t[k]]) {
			k++
		}
		cmd.Termo = strings.Join(t[k:], " ")
		if cmd.Termo == "" {
			return Comando{}
		}
		if strings.HasPrefix(cmd.Termo, "para ") || strings.HasPrefix(cmd.Termo, "pro ") {
			return Comando{}
		}
		return cmd
	}
	// «adiciona parafuso» (sem quantidade = 1)
	if k > 0 && k < len(t) {
		r := t[k:]
		for len(r) > 0 && (artigos[r[0]] || preposicoes[r[0]]) {
			r = r[1:]
		}
		if len(r) > 0 {
			return Comando{Acao: AcaoAdicionar, Quantidade: "1", Termo: strings.Join(r, " ")}
		}
	}
	_ = resto
	return Comando{}
}

func limparCliente(s string) string {
	t := strings.Fields(s)
	for len(t) > 0 && (artigos[t[0]] || preposicoes[t[0]] || t[0] == "cliente" || t[0] == "pro" || t[0] == "pra" || t[0] == "para") {
		t = t[1:]
	}
	return strings.Join(t, " ")
}

// termoDepois pega o nome que fica entre um prefixo e uma palavra-chave: «o que o João costuma levar» → «joao».
func termoDepois(n string, prefixos []string, sufixo string) string {
	i := strings.Index(n, sufixo)
	if i < 0 {
		i = strings.Index(n, " costuma")
	}
	if i <= 0 {
		return ""
	}
	r := n[:i]
	for _, p := range prefixos {
		if strings.HasPrefix(r, p) {
			r = strings.TrimPrefix(r, p)
			break
		}
	}
	r = strings.TrimSpace(r)
	if r == "ele" || r == "ela" || r == "cliente" || r == "o cliente" || r == "o que" {
		return ""
	}
	return limparCliente(r)
}

// parcelasDe lê «30/60/90», «30 60 90» ou «3x» / «em 3 vezes» como lista de dias ou número de parcelas (negativo).
func parcelasDe(s string) []int {
	s = strings.TrimSpace(s)
	if m := reVezes.FindStringSubmatch(s); m != nil {
		return []int{-atoi(m[1])}
	}
	var out []int
	for _, p := range reSepParcelas.Split(s, -1) {
		if p == "" || !reNumero.MatchString(p) {
			return nil
		}
		out = append(out, atoi(p))
	}
	return out
}
