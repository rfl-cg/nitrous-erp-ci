package ai

import (
	"encoding/json"
	"maps"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/num"
)

// Numeros é o que uma resposta pode citar: os valores decimais exatos (confere presença, não o significado do indicador) e, à parte,
// os nomes e códigos com dígitos («Cimento CP-II 50kg», «P003», «dezembro de 2026»). O dígito que só existe dentro de um nome não vira
// número solto: repetir o nome passa, «temos 50 sacos» continua barrado.
type Numeros struct {
	valores map[string]bool
	codigos map[string]bool       // palavra que mistura letra e dígito («50kg», «650w», «p003»); true = veio de uma consulta
	pessoa  map[string]bool       // as que a pessoa escreveu: o dígito vale como número enquanto nenhuma consulta as der como nome
	nomes   map[string][][]string // textos das consultas com letra e dígito, em pedaços, pelo primeiro
	total   int                   // quantos nomes (teto: maxNomes)
}

// Tetos dos nomes guardados: uma ferramenta pode devolver muitas linhas. O que passa do teto ainda deixa os seus códigos.
const (
	maxNomes      = 3000
	maxRunesNome  = 200
	separadorNome = " _ " // o que fica no lugar do nome mascarado
)

// pedacos: uma palavra (letras e dígitos grudados, com decimais) ou um sinal; o espaço não conta.
var rePedaco = regexp.MustCompile(`(?:\p{N}+(?:[.,]\p{N}+)*|\p{L}+)+|[^\s\p{Zs}\p{L}\p{N}]`)

type pedaco struct {
	t        string // em minúsculas
	ini, fim int
}

func pedacos(s string) []pedaco {
	idx := rePedaco.FindAllStringIndex(s, -1)
	out := make([]pedaco, len(idx))
	for i, x := range idx {
		out[i] = pedaco{strings.ToLower(s[x[0]:x[1]]), x[0], x[1]}
	}
	return out
}

func temLetra(s string) bool  { return strings.IndexFunc(s, unicode.IsLetter) >= 0 }
func temDigito(s string) bool { return strings.IndexFunc(s, unicode.IsNumber) >= 0 }

// ehCodigo: «50kg», «650w», «p003».
func ehCodigo(palavra string) bool { return temLetra(palavra) && temDigito(palavra) }

// Códigos alfanuméricos como ROB04 não são quantidades. Preserve números isolados.
var codigoAlfanumerico = regexp.MustCompile(`\b[A-Z]{2,}[0-9]+\b`)

// marcaEstruturada é uma marca que o servidor lê e tira da resposta antes de mostrá-la.
var marcaEstruturada = regexp.MustCompile(`\[\[[a-z]+:[^\]]*\]\]`)
var reNumero = regexp.MustCompile(`(?:(?:^|\s)[-−](?:R\$\s*)?)?\d+(?:[.,]\d+)*`)
var decimalDados = regexp.MustCompile(`^-?\d+(?:[.,]\d+)?$`)

// NumerosDoTexto lê a apresentação brasileira do resumo e do assistente: todo dígito do texto é um número.
func NumerosDoTexto(s string) Numeros { return Numeros{valores: numerosDe(s)} }

// NumerosDosDados lê um texto montado com dados (o resumo do dia, uma resposta anterior): o dígito grudado num nome ou código fica
// como rótulo, que se pode repetir, e não como número solto.
func NumerosDosDados(s string) Numeros {
	n := Numeros{}
	n.anotarTexto(s, nil)
	return n
}

// anotarTexto soma os números soltos de s e guarda os códigos; «pessoa» recebe os que foram escritos por ela.
func (n *Numeros) anotarTexto(s string, pessoa map[string]bool) {
	var b strings.Builder
	ult := 0
	for _, p := range pedacos(s) {
		if ehCodigo(p.t) {
			n.anotarCodigo(p.t, false)
			if pessoa != nil {
				pessoa[s[p.ini:p.fim]] = true // como escrito: «ROB04» nunca foi número
			}
			b.WriteString(s[ult:p.ini] + separadorNome)
			ult = p.fim
		}
	}
	b.WriteString(s[ult:])
	n.somar(numerosDe(b.String()))
}

// anotarPessoa é o que a pessoa escreveu.
func (n *Numeros) anotarPessoa(s string) {
	if n.pessoa == nil {
		n.pessoa = map[string]bool{}
	}
	n.anotarTexto(s, n.pessoa)
}

// juntar soma a evidência de outro texto (sem os nomes, que só as consultas dão).
func (n *Numeros) juntar(o Numeros) {
	n.somar(o.valores)
	for c, deConsulta := range o.codigos {
		n.anotarCodigo(c, deConsulta)
	}
}

func (n *Numeros) somar(valores map[string]bool) {
	if n.valores == nil {
		n.valores = map[string]bool{}
	}
	maps.Copy(n.valores, valores)
}

func (n *Numeros) anotarCodigo(c string, deConsulta bool) {
	if n.codigos == nil {
		n.codigos = map[string]bool{}
	}
	n.codigos[c] = n.codigos[c] || deConsulta
}

// anotarRotulo guarda um texto que uma consulta devolveu: o texto inteiro e cada código dele.
func (n *Numeros) anotarRotulo(s string) {
	if !temDigito(s) || !temLetra(s) {
		return
	}
	ps := pedacos(s)
	nome := make([]string, len(ps))
	for i, p := range ps {
		nome[i] = p.t
		if ehCodigo(p.t) {
			n.anotarCodigo(p.t, true)
		}
	}
	if n.total >= maxNomes || utf8.RuneCountInString(s) > maxRunesNome {
		return
	}
	if n.nomes == nil {
		n.nomes = map[string][][]string{}
	}
	n.total++
	n.nomes[nome[0]] = append(n.nomes[nome[0]], nome)
}

// nomeEm devolve onde termina o nome ou código que começa em ps[i] (i = nenhum). Valor depois de «$» é dinheiro, nunca rótulo.
func (n Numeros) nomeEm(s string, ps []pedaco, i int) int {
	if i > 0 && ps[i-1].t == "$" && temDigito(ps[i].t[:1]) {
		return i
	}
	fim := i
	if _, ok := n.codigos[ps[i].t]; ok {
		fim = i + 1
	}
	// «50 kg» vale como «50kg»
	if i+1 < len(ps) && !temLetra(ps[i].t) && temDigito(ps[i].t) && !temDigito(ps[i+1].t) && !strings.Contains(s[ps[i].fim:ps[i+1].ini], "\n") {
		if _, ok := n.codigos[ps[i].t+ps[i+1].t]; ok {
			fim = i + 2
		}
	}
	for _, nome := range n.nomes[ps[i].t] { // o mais longo ganha
		if i+len(nome) <= fim || i+len(nome) > len(ps) {
			continue
		}
		if slices.EqualFunc(nome, ps[i:i+len(nome)], func(a string, p pedaco) bool { return a == p.t }) {
			fim = i + len(nome)
		}
	}
	return fim
}

// semNomes tira da resposta os nomes e códigos conhecidos, antes de ler os números dela.
func (n Numeros) semNomes(s string) string {
	ps := pedacos(s)
	var b strings.Builder
	ult := 0
	for i := 0; i < len(ps); {
		fim := n.nomeEm(s, ps, i)
		if fim == i {
			i++
			continue
		}
		b.WriteString(s[ult:ps[i].ini] + separadorNome)
		ult, i = ps[fim-1].fim, fim
	}
	b.WriteString(s[ult:])
	return b.String()
}

func numerosDe(s string) map[string]bool {
	out := map[string]bool{}
	s = marcaEstruturada.ReplaceAllString(s, " ") // «[[fonte:…]]» e «[[sugestao:…]]» (IA-V2-06/07) não são números da resposta
	for _, m := range reNumero.FindAllString(codigoAlfanumerico.ReplaceAllString(s, " "), -1) {
		m = strings.TrimSpace(m)
		m = strings.ReplaceAll(m, "−", "-")
		if valor, ok := strings.CutPrefix(m, "-R$"); ok {
			m = "-" + strings.TrimSpace(valor)
		}
		if strings.Contains(m, ",") || strings.Count(m, ".") > 1 || len(m) > 4 && m[len(m)-4] == '.' {
			m = strings.ReplaceAll(m, ".", "")
		}
		out[normalizar(m)] = true
	}
	return out
}

func normalizar(m string) string {
	m = strings.ReplaceAll(m, ",", ".")
	m = num.SemZeros(m)
	valor, negativo := strings.CutPrefix(m, "-")
	valor = strings.TrimLeft(valor, "0")
	if valor == "" {
		return "0"
	}
	if strings.HasPrefix(valor, ".") {
		valor = "0" + valor
	}
	if negativo {
		return "-" + valor
	}
	return valor
}

func (n Numeros) Confere(s string) bool {
	return len(n.Faltantes(s)) == 0
}

// Faltantes são os números de s que a evidência não tem. É o único lugar da conferência: o Assistente e o resumo do dia passam por aqui.
func (n Numeros) Faltantes(s string) []string {
	var faltam []string
	for m := range numerosDe(n.semNomes(marcaEstruturada.ReplaceAllString(s, " "))) {
		if !n.valores[m] && !n.daPessoa(m) {
			faltam = append(faltam, m)
		}
	}
	sort.Strings(faltam)
	return faltam
}

// daPessoa: a quantidade que ela escreveu grudada na unidade («quero 5kg»), se nenhuma consulta der «5kg» como nome de algo.
func (n Numeros) daPessoa(m string) bool {
	for c := range n.pessoa {
		if !n.codigos[strings.ToLower(c)] && numerosDe(c)[m] {
			return true
		}
	}
	return false
}

// Como número solto só entram os escalares numéricos, inclusive decimais serializados como string. Os dígitos de nomes e de texto
// livre não viram número: o texto é guardado como rótulo, que só vale repetido (UUIDs e chaves nem isso).
func (n *Numeros) registrar(saida string) string {
	dec := json.NewDecoder(strings.NewReader(saida))
	dec.UseNumber()
	var v any
	if dec.Decode(&v) != nil {
		return "{}"
	}
	v = n.adicionar(v, true)
	b, _ := json.Marshal(v)
	return string(b)
}

func (n *Numeros) adicionar(v any, registrar bool) any {
	switch x := v.(type) {
	case []any:
		for i, e := range x {
			x[i] = n.adicionar(e, registrar)
		}
	case map[string]any:
		for k, e := range x {
			if campoPessoal.MatchString(k) && !indicador.MatchString(k) {
				delete(x, k)
				continue
			}
			x[k] = n.adicionar(e, registrar && k != "id" && !strings.HasSuffix(k, "_id"))
		}
	case json.Number:
		if registrar {
			n.somar(map[string]bool{normalizar(x.String()): true})
		}
	case string:
		limpo := RemoverDadosPessoais(x)
		if registrar {
			if d, err := time.Parse(time.RFC3339, x); err == nil {
				n.somar(numerosDe(br.DataHoraBRDe(d)))
			} else if d, ok := br.DataISO(x); ok {
				n.somar(numerosDe(br.DataBRDe(d)))
			} else if decimalDados.MatchString(x) {
				n.somar(map[string]bool{normalizar(x): true})
			} else {
				n.anotarRotulo(limpo) // o que o modelo vê é o que ele pode repetir
			}
		}
		return limpo
	}
	return v
}
