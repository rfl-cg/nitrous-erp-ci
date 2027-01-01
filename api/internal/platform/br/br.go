// Package br reúne validações e formatações brasileiras (CPF, CNPJ, CEP, busca sem acento).
package br

import (
	"regexp"
	"strings"
	"sync"
	"unicode"

	"github.com/shopspring/decimal"
	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
	"nitrous/api/internal/platform/texto"
)

func Digits(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// SoDigitos diz se s tem ao menos um caractere e só dígitos ASCII (0-9). Vazio é falso.
func SoDigitos(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return s != ""
}

// DigitosExatos diz se s tem exatamente n bytes e só dígitos ASCII (0-9). Diferente de SoDigitos, n = 0 aceita o texto vazio
// (campo de tamanho fixo opcional ou recorte vazio de uma chave).
func DigitosExatos(s string, n int) bool {
	if len(s) != n {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// SoZeros diz se s é vazio ou só zeros («0»). Vale para código, variação ou conta zerados ou em branco; é o antigo
// strings.Trim(s, "0") == "" espalhado pelos pacotes.
func SoZeros(s string) bool { return strings.Trim(s, "0") == "" }

func allSame(s string) bool { return strings.Count(s, s[:1]) == len(s) }

func ValidCPF(s string) bool {
	d := Digits(s)
	if len(d) != 11 || allSame(d) {
		return false
	}
	for _, n := range []int{9, 10} {
		sum := 0
		for i := 0; i < n; i++ {
			sum += int(d[i]-'0') * (n + 1 - i)
		}
		dv := (sum * 10) % 11
		if dv == 10 {
			dv = 0
		}
		if dv != int(d[n]-'0') {
			return false
		}
	}
	return true
}

// MascararCPF esconde as pontas do CPF: «52998224725» (ou «529.982.247-25») vira «***.982.247-**». Sem 11 dígitos
// devolve vazio. É a máscara do CPF nas telas e no link público (pix, assinatura).
func MascararCPF(cpf string) string { return MascararCPFCom(cpf, "*") }

// MascararCPFCom é o MascararCPF com outra marca no lugar dos dígitos escondidos.
func MascararCPFCom(cpf, marca string) string {
	d := Digits(cpf)
	if len(d) != 11 {
		return ""
	}
	return strings.Repeat(marca, 3) + "." + d[3:6] + "." + d[6:9] + "-" + strings.Repeat(marca, 2)
}

// Doc normaliza um documento (CPF ou CNPJ, numérico ou alfanumérico): tira pontuação e espaços e deixa
// as letras em maiúsculas. O CNPJ alfanumérico (IN RFB 2.229/2024) usa letras A-Z nas 12 primeiras posições.
// Entradas com caracteres proibidos são preservadas para que a validação
// não confunda um documento inválido com um válido ou com um campo opcional vazio.
func Doc(s string) string {
	if !docPermitido(s) {
		return s
	}
	var b strings.Builder
	for _, r := range strings.ToUpper(s) {
		if (r >= '0' && r <= '9') || (r >= 'A' && r <= 'Z') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func docPermitido(s string) bool {
	for _, r := range s {
		if (r >= '0' && r <= '9') || (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || r == '.' || r == '/' || r == '-' || r == ' ' {
			continue
		}
		return false
	}
	return true
}

// DocCNPJ devolve as 14 posições do CNPJ em maiúsculas e sem pontuação (letras são mantidas).
// Use onde o documento é CNPJ; `Digits` descartaria as letras do CNPJ alfanumérico.
func DocCNPJ(s string) string { return Doc(s) }

// ValidCNPJ confere o CNPJ numérico e o alfanumérico. O valor de cada caractere é o código ASCII menos 48
// ('0'..'9' valem 0..9, 'A' vale 17...) e o módulo 11 usa os mesmos pesos do CNPJ numérico. Os 2 dígitos
// verificadores são sempre numéricos. Letras minúsculas e pontuação são aceitas na entrada.
func ValidCNPJ(s string) bool {
	if !docPermitido(s) {
		return false
	}
	d := DocCNPJ(s)
	if len(d) != 14 || allSame(d) {
		return false
	}
	for i := 12; i < 14; i++ {
		if d[i] < '0' || d[i] > '9' {
			return false
		}
	}
	w1 := []int{5, 4, 3, 2, 9, 8, 7, 6, 5, 4, 3, 2}
	w2 := []int{6, 5, 4, 3, 2, 9, 8, 7, 6, 5, 4, 3, 2}
	for _, w := range [][]int{w1, w2} {
		sum := 0
		for i, k := range w {
			sum += int(d[i]-'0') * k
		}
		dv := sum % 11
		if dv < 2 {
			dv = 0
		} else {
			dv = 11 - dv
		}
		if dv != int(d[len(w)]-'0') {
			return false
		}
	}
	return true
}

// ValidDoc diz se d (sem pontuação, ver Doc) é um CPF ou um CNPJ, numérico ou alfanumérico, com dígito verificador certo.
func ValidDoc(d string) bool {
	if len(d) == 11 {
		return ValidCPF(d)
	}
	return ValidCNPJ(d)
}

// reRotuloDoc é o rótulo que alguém põe antes do número («CPF: …», «CPF/CNPJ …») e os «:» do começo; o \b não corta o começo
// de um CNPJ alfanumérico corrido que comece com essas letras.
var reRotuloDoc = regexp.MustCompile(`(?i)^(?:(?:cpf|cnpj)\b(?:\s*/\s*(?:cpf|cnpj)\b)?)?[\s:]*`)

// DocDeTexto lê um campo que deveria ser só o documento (célula de planilha, campo do banco ou do canal de venda): tira o
// rótulo «CPF», «CNPJ» ou «CPF/CNPJ» do começo e normaliza com Doc. ok diz se o que sobrou tem forma de documento: CPF de 11
// números (o dígito do CPF não é conferido; para isso use ValidDoc) ou CNPJ com dígito certo.
func DocDeTexto(s string) (doc string, ok bool) {
	// o segundo TrimSpace tira o espaço não separável depois do rótulo, que o \s do regexp não pega
	doc = Doc(strings.TrimSpace(reRotuloDoc.ReplaceAllString(strings.TrimSpace(s), "")))
	return doc, DigitosExatos(doc, 11) || (len(doc) == 14 && ValidCNPJ(doc))
}

// SemTextoNasPontas tira as palavras sem número do começo e do fim. As do meio ficam: podem ser as letras de um CNPJ.
func SemTextoNasPontas(s string) string {
	p := strings.Fields(s)
	temNumero := func(w string) bool { return Digits(w) != "" }
	for len(p) > 0 && !temNumero(p[0]) {
		p = p[1:]
	}
	for len(p) > 0 && !temNumero(p[len(p)-1]) {
		p = p[:len(p)-1]
	}
	return strings.Join(p, " ")
}

// PedacoDeDoc devolve o que comparar com um CPF/CNPJ guardado (ver db.DocumentoSQL), ou "" quando o texto digitado não é um
// pedaço de documento: só caracteres de documento (Doc devolve o texto como veio quando há outro), com algum número e até 14
// posições. Assim «zzz-nao-existe-6ab» não casa com os CNPJs que contêm um «6», e o CNPJ alfanumérico é achado também pelas letras.
func PedacoDeDoc(q string) string {
	d := Doc(q)
	fora := func(r rune) bool { return (r < '0' || r > '9') && (r < 'A' || r > 'Z') }
	if len(d) > 14 || !strings.ContainsAny(d, "0123456789") || strings.IndexFunc(d, fora) >= 0 {
		return ""
	}
	return d
}

// reLetraAntesDeNumero: no CNPJ alfanumérico toda letra tem número depois (os 2 dígitos verificadores são numéricos).
var reLetraAntesDeNumero = regexp.MustCompile(`[A-Za-z]\D*\d`)

// CPFComLetra diz se o que foi informado como CPF tem letra no meio do documento, já sem o rótulo («CPF: …») e o texto solto em
// volta («… (meu)»). Quem só guarda os números recusa antes: `Digits` faria de um CNPJ com letras o CPF de outra pessoa (ROB-138).
// Letra sem número depois («…-09a») não conta.
func CPFComLetra(s string) bool {
	d, _ := DocDeTexto(SemTextoNasPontas(s))
	return reLetraAntesDeNumero.MatchString(d)
}

func FormatDoc(d string) string {
	switch len(d) {
	case 11:
		return d[0:3] + "." + d[3:6] + "." + d[6:9] + "-" + d[9:11]
	case 14:
		d = strings.ToUpper(d)
		return d[0:2] + "." + d[2:5] + "." + d[5:8] + "/" + d[8:12] + "-" + d[12:14]
	}
	return d
}

func FormatCEP(c string) string {
	d := Digits(c)
	if len(d) == 8 {
		return d[:5] + "-" + d[5:]
	}
	return c
}

var accents = map[rune]rune{'á': 'a', 'à': 'a', 'â': 'a', 'ã': 'a', 'ä': 'a', 'é': 'e', 'ê': 'e', 'è': 'e', 'í': 'i', 'î': 'i', 'ó': 'o', 'ô': 'o', 'õ': 'o', 'ö': 'o', 'ú': 'u', 'ü': 'u', 'ç': 'c', 'ñ': 'n'}

// semMarcas empresta uma cadeia por chamada: transform.Chain guarda estado e não pode ser dividida entre goroutines (dois
// pedidos ao mesmo tempo davam «slice bounds out of range» dentro do transform). O pool evita alocar os 8 KB de buffers da
// cadeia a cada uso: SemAcento é chamado em laço (FECEP, de-para contábil, conversa).
var semMarcas = sync.Pool{New: func() any {
	return transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC)
}}

// SemAcento tira todo acento combinante (ç vira c, ñ vira n) e mantém a caixa e o resto do texto. É o lugar único para tirar
// acento de nome de arquivo, slug e comparação de nome: ninguém mais monta strings.NewReplacer("á", ...) nem usa norm.NFD
// (guarda em acento_test.go). Texto que a transformação recusa volta como veio.
func SemAcento(s string) string {
	t := semMarcas.Get().(transform.Transformer)
	out, _, err := transform.String(t, s) // chama t.Reset antes de usar
	if err != nil {
		return s // o Reset da cadeia não limpa o erro guardado: esta não volta para o pool
	}
	semMarcas.Put(t)
	return out
}

// Normalize prepara texto para busca: minúsculas e sem acento.
// Tira só as letras da tabela accents, de propósito (não usa SemAcento): as colunas `busca` já gravadas foram normalizadas
// assim, e o termo digitado tem que sair igual; mudar a tabela exigiria reindexar tudo. busca.Norm acrescenta o que app_norm
// tira a mais no banco.
func Normalize(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if a, ok := accents[r]; ok {
			r = a
		}
		if unicode.IsPrint(r) {
			b.WriteRune(r)
		}
	}
	return texto.Espacos(b.String())
}

// NormalizeSep é o Normalize para texto livre de banco ou de extrato: antes de normalizar, tab, quebra de linha, espaço sem
// quebra e os demais espaços do Unicode viram espaço, porque o Normalize descarta o que não é imprimível e colaria as palavras
// vizinhas («PIX\tMERCADO» virava «pixmercado», ROB-115). Não troque o Normalize por esta: ele alimenta colunas `busca` e slugs já gravados.
func NormalizeSep(s string) string {
	return Normalize(strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return ' '
		}
		return r
	}, s))
}

var naoSlug = regexp.MustCompile(`[^a-z0-9]+`)

// slugDe é o miolo comum dos slugs: recebe texto já minúsculo e sem acento, troca cada trecho fora de [a-z0-9] por «-» e tira
// os «-» das pontas.
func slugDe(minusculoSemAcento string) string {
	return strings.Trim(naoSlug.ReplaceAllString(minusculoSemAcento, "-"), "-")
}

// Slug transforma um nome em slug sobre Normalize. Vazio quando não sobra letra nem dígito (só símbolos, emoji). É o slug
// gravado dos grupos de produto: não mude a saída sem migrar o que já está no banco.
func Slug(s string) string {
	return slugDe(Normalize(s))
}

// SlugArquivo é o slug para nome de arquivo exportado: minúsculo e sem acento pelo SemAcento (cobre todo acento combinante,
// diferente da tabela do Normalize) e sem descartar tab ou quebra de linha, que separam palavras. Vazio quando não sobra
// letra nem dígito; quem chama escolhe o nome de reserva.
func SlugArquivo(s string) string {
	return slugDe(strings.ToLower(SemAcento(s)))
}

// Moeda formata um decimal "1234.5" como "1.234,50" (vazio fica vazio).
func Moeda(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	inteiro, frac, _ := strings.Cut(s, ".")
	frac = (frac + "00")[:2]
	out := Milhar(inteiro) + "," + frac
	if neg {
		out = "-" + out
	}
	return out
}

// ReaisSinalAntes é o Reais com o sinal antes do símbolo ("-R$ 10,00"), como saem as mensagens de cobrança e do assistente.
func ReaisSinalAntes(d decimal.Decimal) string {
	s := d.StringFixed(2)
	if rest, neg := strings.CutPrefix(s, "-"); neg {
		return "-R$ " + Moeda(rest)
	}
	return "R$ " + Moeda(s)
}

// ReaisUnitario é o valor UNITÁRIO (preço, custo por unidade) com as casas de Configurações › Gerais (UX-20): pelo menos 2, até `casas`
// (limite 8), sem zeros além da segunda casa: 0,3333 com 4 casas; 12,50 continua «R$ 12,50». Com 2 casas é igual a `ReaisSinalAntes`.
// Espelha `brlUnit` de `apps/web/src/lib/format.ts`. Total e saldo continuam em `Reais`.
func ReaisUnitario(d decimal.Decimal, casas int32) string {
	casas = max(2, min(casas, 8))
	// `String()` do decimal já tira os zeros à direita depois do arredondamento (0,3300 → 0,33); a segunda casa volta pelo `Moeda`.
	s, neg := strings.CutPrefix(d.Round(casas).String(), "-")
	inteiro, frac, _ := strings.Cut(s, ".")
	for len(frac) < 2 {
		frac += "0"
	}
	out := "R$ " + Milhar(inteiro) + "," + frac
	if neg {
		return "-" + out
	}
	return out
}

// Reais formata um decimal como "R$ 1.234,50" (duas casas, mesmo arredondamento do StringFixed).
func Reais(d decimal.Decimal) string { return "R$ " + Moeda(d.StringFixed(2)) }
