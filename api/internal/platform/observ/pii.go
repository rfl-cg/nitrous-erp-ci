package observ

import (
	"regexp"
	"strings"
)

// Lista única de dados pessoais e segredos (DUP-111): usada pelos eventos do Sentry (mascarar) e pelas issues do GitHub
// (melhoria.Sanitizar). A lista jq de scripts/sentry-issues.sh (MEL-01) tem de andar junto: padrão novo aqui entra lá também, e
// a tabela testdata/pii-casos.tsv (lida por pii_test.go e por scripts/testes/sentry-issues.test.sh) prova que os dois dão a
// mesma saída (DUP-113).
// RE2, sem lookaround: o que no jq é «(?<!…)»/«(?!…)» aqui é checagem do vizinho pelo índice (semDigitoAntes/Depois, acharIPv6).
// A ordem importa: e-mail; depois JWT, segredos e bearer/token, antes do CNPJ alfanumérico, que senão come um pedaço do segredo
// e deixa o resto passar (regra 11); CNPJ antes do CPF; telefone antes do IPv6 (senão o IPv6 engole o fim do número); IP por último;
// depois de todos, o CNPJ que começa por «ſ»/«K» (ROB-50), que só pega o que sobrou à vista.
// Fronteira de telefone e IP (DUP-113): dígito colado antes ou depois não deixa mascarar; letra deixa.
var padroesPII = []struct {
	re   *regexp.Regexp
	tipo string
	// manter: prefixo da expressão preservado antes da marca (só o «bearer=», «token=»…).
	manter string
	// semDigitoAntes/semDigitoDepois: o caractere antes do trecho / logo depois dele não pode ser dígito
	// (o «(?<![0-9])» / «(?![0-9])» do jq).
	semDigitoAntes, semDigitoDepois bool
	// achar, quando há, substitui re: devolve os trechos [ini, fim) que viram marca.
	achar func(string) [][]int
}{
	{re: regexp.MustCompile("(?i)[a-z0-9.!#$%&'*+/=?^_`{|}~-]+@[a-z0-9.-]+\\.[a-z]{2,}"), tipo: "email"},
	{re: regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]*`), tipo: "jwt"},
	{re: regexp.MustCompile(`\b(?:sntry[us]_|ghp_|gho_|github_pat_|sk-)[A-Za-z0-9_-]{8,}`), tipo: "segredo"},
	// ROB-50: o valor tem «ſ» (U+017F) e «K» (U+212A) na classe, escritos, porque o «(?i)» já os traz e a lista do jq (classe ASCII)
	// tem de dizer o mesmo sem depender do dobramento de caixa.
	{re: regexp.MustCompile(`(?i)(bearer|token|authorization)[=: ]+[A-Za-z0-9._~+/\x{17F}\x{212A}-]{12,}`), tipo: "segredo", manter: "${1}="},
	// CNPJ numérico (pontuação opcional) e, em outro passo, o alfanumérico (formatado inteiro ou sem pontuação nenhuma). São dois
	// padrões, como os dois gsubs do jq (ROB-50b): numa regex só, o alfanumérico via o texto de antes do numérico e comia um
	// pedaço que o jq já via mascarado («12345678909ſ12.345.678/0001-95», «12.345.678/0001-95ſaaaaaaaaaaſ10.0.0.1»), deixando
	// o resto de um CNPJ ou IP à vista.
	{re: regexp.MustCompile(`\b[0-9]{2}\.?[0-9]{3}\.?[0-9]{3}/?[0-9]{4}-?[0-9]{2}\b`), tipo: "cnpj"},
	{re: regexp.MustCompile(`(?i)\b(?:[a-z0-9]{2}\.[a-z0-9]{3}\.[a-z0-9]{3}/[a-z0-9]{4}-[0-9]{2}|[a-z0-9]{12}[0-9]{2})\b`), tipo: "cnpj"},
	{re: regexp.MustCompile(`\b[0-9]{3}\.?[0-9]{3}\.?[0-9]{3}-?[0-9]{2}\b`), tipo: "cpf"},
	{re: regexp.MustCompile(`\b[0-9]{1,3}\.[0-9]{1,3}\.[0-9]{1,3}\.[0-9]{1,3}\b`), tipo: "ip"},
	// Telefone: com «+55» ou «(DD)» o começo já é a fronteira (dígito antes não impede); sem eles, dígito antes impede.
	{re: regexp.MustCompile(`\+55[ -]?\(?[0-9]{2}\)?[ -]?[0-9]{4,5}-?[0-9]{4}`), tipo: "telefone", semDigitoDepois: true},
	{re: regexp.MustCompile(`\([0-9]{2}\)[ -]?[0-9]{4,5}-?[0-9]{4}`), tipo: "telefone", semDigitoDepois: true},
	{re: regexp.MustCompile(`[0-9]{2} [0-9]{4,5}-[0-9]{4}`), tipo: "telefone", semDigitoAntes: true, semDigitoDepois: true},
	// IPv6 completo (4 a 8 grupos, inclusive «12:34:56:78») e, depois, o abreviado e o resto (acharIPv6).
	{re: regexp.MustCompile(`\b(?:[0-9A-Fa-f]{1,4}:){3,7}[0-9A-Fa-f]{1,4}\b`), tipo: "ip"},
	{tipo: "ip", achar: acharIPv6},
	// ROB-50: CNPJ alfanumérico que começa por «ſ» (U+017F) ou «K» (Kelvin, U+212A). O `(?i)` os iguala a «s»/«k», mas o `\b` do
	// RE2 é ASCII e não vê fronteira entre o começo (ou um não-letra) e eles; o jq (ROB-47) mascara esse CNPJ em qualquer lugar.
	// Vai por último e só pega o que todos os padrões acima deixaram à vista (os trechos já mascarados têm «[» e «]», que
	// quebram a corrida de letras e dígitos): nada que era mascarado deixa de ser (regra 11). O primeiro caractere é exato,
	// fora do `(?i)`, senão pegaria «s»/«k» no meio da palavra.
	{re: regexp.MustCompile(`[\x{17F}\x{212A}](?i:[a-z0-9]\.[a-z0-9]{3}\.[a-z0-9]{3}/[a-z0-9]{4}-[0-9]{2}|[a-z0-9]{11}[0-9]{2})\b`), tipo: "cnpj"},
}

// hora: «12:29», «12:29:26» ou «1:2:3:4» sozinhos (o token inteiro) não são IP. Os de 4 grupos já viraram marca no IPv6 completo.
var hora = regexp.MustCompile(`^[0-9]{1,2}(?::[0-9]{1,2}){1,3}$`)

func ehDigito(c byte) bool { return c >= '0' && c <= '9' }
func ehHex(c byte) bool    { return ehDigito(c) || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F') }
func ehAlnum(c byte) bool  { return ehDigito(c) || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') }

// acharIPv6 é a expressão de IPv6 do jq, com lookaround, feita à mão:
//
//	(?<![0-9A-Za-z:])(?![0-9]{1,2}(:[0-9]{1,2}){1,3}(?![0-9A-Za-z:]))(?=[0-9A-Fa-f:]*[0-9])(?:[0-9A-Fa-f]{0,4}:){2,8}[0-9A-Fa-f]{0,4}(?![0-9A-Za-z])
//
// Em cada posição: o vizinho de antes não é letra, dígito nem «:»; o token não é hora; a sequência de hexadecimais e «:» tem
// algum dígito; e vale o trecho mais longo (o que o jq acha primeiro) de 2 a 8 «:», grupos de até 4 hexadecimais e nem letra
// nem dígito logo depois. Pega «2001:db8::1», «fe80::1», «::1»; deixa «std::vector», «Bad::» e «12:29:26».
func acharIPv6(s string) [][]int {
	var achados [][]int
	for i := 0; i < len(s); {
		if fim := ipv6Em(s, i); fim > i {
			achados = append(achados, []int{i, fim})
			i = fim
			continue
		}
		i++
	}
	return achados
}

// ipv6Em devolve o fim do IPv6 que começa em i, ou i se não há.
func ipv6Em(s string, i int) int {
	if !ehHex(s[i]) && s[i] != ':' {
		return i
	}
	if i > 0 && (ehAlnum(s[i-1]) || s[i-1] == ':') {
		return i
	}
	token := i
	for token < len(s) && (ehAlnum(s[token]) || s[token] == ':') {
		token++
	}
	if hora.MatchString(s[i:token]) {
		return i
	}
	corrida := i
	temDigito := false
	for corrida < len(s) && (ehHex(s[corrida]) || s[corrida] == ':') {
		temDigito = temDigito || ehDigito(s[corrida])
		corrida++
	}
	if !temDigito {
		return i
	}
	// Fins possíveis, do mais curto ao mais longo; fica o mais longo sem letra nem dígito logo depois.
	melhor, doisPontos, grupo := i, 0, 0
	for p := i; ; p++ {
		if doisPontos >= 2 && (p == len(s) || !ehAlnum(s[p])) {
			melhor = p
		}
		if p == corrida {
			break
		}
		if s[p] == ':' {
			doisPontos, grupo = doisPontos+1, 0
			if doisPontos > 8 {
				break
			}
		} else if grupo++; grupo > 4 {
			break
		}
	}
	return melhor
}

// RedigirPII troca cada dado pessoal ou segredo de s pela marca do seu tipo: email, cnpj, cpf, jwt, segredo, ip ou telefone.
// No «bearer/token/authorization», a palavra fica e só o valor vira a marca («token=» + marca).
func RedigirPII(s string, marca func(tipo string) string) string {
	for _, p := range padroesPII {
		m := marca(p.tipo)
		if p.achar == nil && !p.semDigitoAntes && !p.semDigitoDepois {
			s = p.re.ReplaceAllString(s, p.manter+strings.ReplaceAll(m, "$", "$$"))
			continue
		}
		var achados [][]int
		if p.achar != nil {
			achados = p.achar(s)
		} else {
			achados = p.re.FindAllStringIndex(s, -1)
		}
		var b strings.Builder
		ult := 0
		for _, a := range achados {
			ini, fim := a[0], a[1]
			if (p.semDigitoAntes && ini > 0 && ehDigito(s[ini-1])) || (p.semDigitoDepois && fim < len(s) && ehDigito(s[fim])) {
				continue
			}
			b.WriteString(s[ult:ini])
			b.WriteString(m)
			ult = fim
		}
		b.WriteString(s[ult:])
		s = b.String()
	}
	return s
}
