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
	vistos  map[string]bool       // os nomes já guardados: linhas repetidas não gastam o teto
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

// unidadesDeMedida: as formas de escrever cada unidade que faz parte do nome de um produto («18 litros» é «18L»).
var unidadesDeMedida = func() map[string]string {
	out := map[string]string{}
	for _, u := range strings.Split("kg kgs quilo quilos kilo kilos quilograma quilogramas,g gr grs grama gramas,mg,t,l lt lts litro litros,ml mililitro mililitros,"+
		"m mt mts metro metros,cm centimetro centimetros centímetro centímetros,mm milimetro milimetros milímetro milímetros,km,w watt watts,kw,v volt volts,kv,"+
		"a,ma,ah,mah,hz,khz,mhz,ghz,kb,mb,gb,tb,pol polegada polegadas,hp,cv,btu btus,va,kva,psi,lm", ",") {
		formas := strings.Fields(u)
		for _, f := range formas {
			out[f] = formas[0]
		}
	}
	return out
}()

// unidadesDeContagem contam coisas: o número junto delas é quantidade, mesmo escrito num nome («c/ 100un», «12x»).
var unidadesDeContagem = conjuntoDe("un und unid unidade unidades cx cxs pc pç pcs peça peças pct pacote pacotes fd dz x par pares")

// palavrasDeQuantidade são as que, depois de um número, formam uma quantidade e não um nome («100 unidades em estoque»).
var palavrasDeQuantidade = conjuntoDe("un und unid unidade unidades cx cxs caixa caixas pc pç pcs peça peças pct pacote pacotes fardo fardos fd dz dúzia dúzias x par pares " +
	"saco sacos rolo rolos item itens produto produtos cliente clientes conta contas venda vendas pedido pedidos boleto boletos nota notas orçamento orçamentos " +
	"lançamento lançamentos parcela parcelas título títulos real reais mil total vez vezes dia dias mês mes meses ano anos estoque " +
	"vencido vencidos vencida vencidas aberto abertos aberta abertas restante restantes disponível disponíveis de da do das dos em no na e c com por a o")

// palavrasDeValor: um cadastro feito só delas e de números («Total 900», «Saldo 25.000») é um valor, não um nome.
var palavrasDeValor = conjuntoDe("total totais saldo valor valores preço preco quantidade qtd qtde reais real brl r mil milhão milhões de da do e em no na estoque " +
	"un und unid unidade unidades cx cxs pc pç pcs peça peças pct pacote pacotes fd dz x par pares")

func conjuntoDe(s string) map[string]bool {
	out := map[string]bool{}
	for _, x := range strings.Fields(s) {
		out[x] = true
	}
	return out
}

// sufixo separa «50kg» em número e unidade («50», «kg»); o expoente de «m²» não faz parte dela.
func sufixo(codigo string) (string, string) {
	corpo := strings.TrimRight(codigo, "²³")
	i := strings.LastIndexFunc(corpo, func(r rune) bool { return !unicode.IsLetter(r) })
	if i < 0 {
		return "", corpo // palavra sem número
	}
	_, tam := utf8.DecodeRuneInString(corpo[i:])
	return corpo[:i+tam], corpo[i+tam:]
}

// rotulo diz se o código pode ser repetido solto: os que começam por letra («p003») e as medidas («50kg»). Contagem («100un»), hora e
// prazo («10h30», «30d») não.
func rotulo(codigo string) bool {
	if unicode.IsLetter([]rune(codigo)[0]) {
		return true
	}
	_, u := sufixo(codigo)
	return unidadesDeMedida[u] != ""
}

func contagem(codigo string) bool {
	_, u := sufixo(codigo)
	return !unicode.IsLetter([]rune(codigo)[0]) && unidadesDeContagem[u]
}

// forma é o jeito único de guardar e procurar um código («18litros» → «18l»).
func forma(codigo string) string {
	if !unicode.IsLetter([]rune(codigo)[0]) {
		if num, u := sufixo(codigo); unidadesDeMedida[u] != "" {
			return num + unidadesDeMedida[u]
		}
	}
	return codigo
}

// medidaSeparada: «50 kg» ou «2,5 mm», na mesma linha. «a» fica de fora: é o artigo («2 a 5 anos»).
func medidaSeparada(s string, ps []pedaco, i int) (string, bool) {
	if i+1 >= len(ps) || temLetra(ps[i].t) || !temDigito(ps[i].t) {
		return "", false
	}
	u := unidadesDeMedida[ps[i+1].t]
	if u == "" || u == "a" || strings.Contains(s[ps[i].fim:ps[i+1].ini], "\n") {
		return "", false
	}
	return ps[i].t + u, true
}

// marcasEntreCifraoENumero é o que pode ficar entre o «$» e o valor («**R$** 500», «R$ -(500)»).
const marcasEntreCifraoENumero = "*_~`-−+("

// dinheiro: algum número de ps[de:ate] vem depois de «$» na mesma linha. Valor nunca é rótulo. O «$» de um título ou cabeçalho de
// tabela não alcança a linha nem a célula seguinte.
func dinheiro(s string, ps []pedaco, de, ate int) bool {
	for k := de; k < ate; k++ {
		if !temDigito(ps[k].t) {
			continue
		}
		for j := k - 1; j >= 0 && !strings.Contains(s[ps[j].fim:ps[j+1].ini], "\n"); j-- {
			if ps[j].t == "$" {
				return true
			}
			if !strings.Contains(marcasEntreCifraoENumero, ps[j].t) {
				break
			}
		}
	}
	return false
}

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
		if ehCodigo(p.t) && (rotulo(p.t) || contagem(p.t)) {
			n.anotarCodigo(forma(p.t), false)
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

// anotarRotulo guarda o nome de um registro: o texto inteiro e cada código ou medida dele. Um texto que é só uma quantidade
// («100 unidades») não é nome de nada.
func (n *Numeros) anotarRotulo(s string) {
	if !temDigito(s) || !temLetra(s) {
		return
	}
	ps := pedacos(s)
	nome := make([]string, len(ps))
	for i, p := range ps {
		nome[i] = p.t
		if ehCodigo(p.t) {
			n.anotarCodigo(forma(p.t), true)
		}
		if m, ok := medidaSeparada(s, ps, i); ok {
			n.anotarCodigo(m, true)
		}
	}
	if !soQuantidade(nome) && utf8.RuneCountInString(s) <= maxRunesNome {
		n.guardarNome(nome)
	}
}

func (n *Numeros) guardarNome(nome []string) {
	chave := strings.Join(nome, " ")
	if len(n.vistos) >= maxNomes || n.vistos[chave] {
		return
	}
	if n.nomes == nil {
		n.nomes, n.vistos = map[string][][]string{}, map[string]bool{}
	}
	n.vistos[chave] = true
	n.nomes[nome[0]] = append(n.nomes[nome[0]], nome)
}

// reFaixaDias são as faixas de dias que o sistema gera no aging («31–60», «>120»).
var reFaixaDias = regexp.MustCompile(`^(?:(\d{1,4})[–-](\d{1,4})|>(\d{1,4}))$`)

// anotarFaixa guarda os jeitos de dizer a faixa. Citar a faixa passa; o limite solto não.
func (n *Numeros) anotarFaixa(s string) bool {
	m := reFaixaDias.FindStringSubmatch(s)
	if m == nil {
		return false
	}
	var formas []string
	if de, ate, acima := m[1], m[2], m[3]; acima != "" {
		formas = []string{s, s + " dias", "acima de " + acima + " dias", "mais de " + acima + " dias", "após " + acima + " dias"}
	} else {
		formas = []string{s, de + "-" + ate, de + "–" + ate + " dias", de + "-" + ate + " dias", de + " a " + ate + " dias", de + " até " + ate + " dias", de + " e " + ate + " dias"}
		if de == "0" {
			formas = append(formas, "até "+ate+" dias")
		}
	}
	for _, f := range formas {
		ps := pedacos(f)
		nome := make([]string, len(ps))
		for i, p := range ps {
			nome[i] = p.t
		}
		n.guardarNome(nome)
	}
	return true
}

// soQuantidade: começa por um número e só segue com palavras de contagem, ou é feito só de palavras de valor e números.
func soQuantidade(nome []string) bool {
	if !slices.ContainsFunc(nome, func(p string) bool { return temLetra(p) && !palavrasDeValor[p] && !contagem(p) }) {
		return true
	}
	primeira := true
	for _, p := range nome {
		if !temLetra(p) && !temDigito(p) {
			continue
		}
		switch {
		case primeira && (!temLetra(p) || contagem(p)):
		case primeira:
			return false
		case temLetra(p) && !palavrasDeQuantidade[p] && !contagem(p):
			return false
		}
		primeira = false
	}
	return true
}

// nomeEm devolve onde termina o nome ou código que começa em ps[i] (i = nenhum). Dinheiro nunca é rótulo.
func (n Numeros) nomeEm(s string, ps []pedaco, i int) int {
	fim := i
	if t := ps[i].t; ehCodigo(t) && rotulo(t) {
		if _, ok := n.codigos[forma(t)]; ok && !dinheiro(s, ps, i, i+1) {
			fim = i + 1
		}
	}
	// «50 kg» vale como «50kg»
	if m, ok := medidaSeparada(s, ps, i); ok {
		if _, ok := n.codigos[m]; ok && !dinheiro(s, ps, i, i+2) {
			fim = i + 2
		}
	}
	for _, nome := range n.nomes[ps[i].t] { // o mais longo ganha
		if i+len(nome) <= fim || i+len(nome) > len(ps) {
			continue
		}
		if slices.EqualFunc(nome, ps[i:i+len(nome)], func(a string, p pedaco) bool { return a == p.t }) && !dinheiro(s, ps, i, i+len(nome)) {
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
		if !n.codigos[forma(strings.ToLower(c))] && numerosDe(c)[m] {
			return true
		}
	}
	return false
}

// Só os campos que identificam um registro dão nomes que se podem repetir. Observação, mensagem, anotação e histórico, que até gente
// de fora escreve, não comprovam nada.
var (
	campoIdentificacao = regexp.MustCompile(`^(?:nome|codigo|numero)(?:_|$)|_(?:nome|codigo|numero|fantasia|descricao|titulo)$|` +
		`^(?:sku|ean|gtin|referencia|modelo|marca|titulo|descricao|periodo|pessoa|cliente|fornecedor|produto|item|variacao|loja|conta|categoria|grupo|entidade|fantasia|razao_social|apelido|serie|rotulo)$`)
	campoTextoLivre = regexp.MustCompile(`obs|mensagem|texto|corpo|historico|anotac`)
)

func identificacao(campo string) bool {
	campo = strings.ToLower(campo)
	return campoIdentificacao.MatchString(campo) && !campoTextoLivre.MatchString(campo)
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
	v = n.adicionar(v, true, "")
	b, _ := json.Marshal(v)
	return string(b)
}

// adicionar percorre o resultado; «campo» é a chave de onde v veio.
func (n *Numeros) adicionar(v any, registrar bool, campo string) any {
	switch x := v.(type) {
	case []any:
		for i, e := range x {
			x[i] = n.adicionar(e, registrar, campo)
		}
	case map[string]any:
		for k, e := range x {
			if campoPessoal.MatchString(k) && !indicador.MatchString(k) {
				delete(x, k)
				continue
			}
			x[k] = n.adicionar(e, registrar && k != "id" && !strings.HasSuffix(k, "_id"), k)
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
			} else if campo == "faixa" && n.anotarFaixa(limpo) {
				// os limites da faixa só valem dentro dela
			} else if identificacao(campo) {
				n.anotarRotulo(limpo) // o que o modelo vê é o que ele pode repetir
			}
		}
		return limpo
	}
	return v
}
