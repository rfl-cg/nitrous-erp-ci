package plataforma

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"nitrous/api/internal/melhoria"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/observ"
	"nitrous/api/internal/platform/texto"
	"nitrous/api/internal/platform/token"
)

// ---------- Texto que vai para o GitHub (CD-25) ----------
//
// montarPrevia é a única função que monta o título e o texto da issue de uma ideia: a tela mostra o resultado dela antes da
// aprovação, e o envio só aceita um texto que ela não alteraria. Assim, o que é enviado é o que foi mostrado.
//
// Regra dos nomes de empresas (nome da conta, nome de loja, razão social, nome fantasia e remetente dos e-mails de TODAS as
// empresas; apelidos de contas de integração ficam de fora, porque costumam ser o nome do próprio canal):
//   - vale a palavra inteira, sem diferença de maiúsculas ou acentos, com ou sem LTDA, ME, EPP, EIRELI, MEI ou S.A.;
//   - «e» e «&» se equivalem, o nome pode estar partido por uma quebra de linha e o CPF ou número das pontas da razão social
//     (MEI) não é exigido;
//   - nome com menos de 3 letras ou números não é trocado;
//   - nome formado só por palavras comuns do comércio («Matriz», «Loja Centro») só é trocado quando aparece com o sufixo
//     jurídico, para não destruir o texto.
//
// Nomes de pessoas não são reconhecidos: por isso o dono confere e pode editar o texto antes do envio.

const (
	nomeOculto  = "[empresa]"
	rodapeIdeia = "\n\n---\nAprovada no quadro «Ideias e novas funções» do console do dono."
	rodapeAnexo = " Os anexos ficam apenas no console."
)

var palavrasComuns = func() map[string]bool {
	m := map[string]bool{}
	for _, p := range strings.Fields(`a o as os e de da do das dos em no na para por com
		contato atendimento financeiro fiscal suporte
		loja lojas matriz filial unidade principal unica centro norte sul leste oeste brasil cidade bairro
		empresa empresas grupo casa comercio comercial industria distribuidora atacado varejo servicos solucoes
		materiais material construcao construcoes mercado supermercado mercearia padaria farmacia oficina auto pecas
		moveis modas roupas calcados bebidas alimentos produtos vendas estoque pedido pedidos cliente clientes
		teste demonstracao nova novo`) {
		m[p] = true
	}
	return m
}()

type palavra struct {
	inicio, fim int // posição em bytes no texto original
	crua, base  string
}

// palavrasDe separa as sequências de letras e números, com a forma sem acento e em minúsculas para comparar.
func palavrasDe(s string) []palavra {
	var out []palavra
	inicio := -1
	fechar := func(fim int) {
		if inicio >= 0 {
			crua := s[inicio:fim]
			out = append(out, palavra{inicio, fim, crua, strings.ToLower(br.SemAcento(crua))})
			inicio = -1
		}
	}
	for i, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || (inicio >= 0 && unicode.IsMark(r)) {
			if inicio < 0 {
				inicio = i
			}
			continue
		}
		fechar(i)
	}
	fechar(len(s))
	return out
}

// sufixoJuridico diz quantas palavras, a partir de p[0], formam um sufixo jurídico. No texto, «me» e «sa» em minúsculas são
// palavras comuns; só contam como sufixo dentro do próprio nome cadastrado (noNome) ou escritas em maiúsculas.
func sufixoJuridico(s string, p []palavra, noNome bool) int {
	if len(p) == 0 {
		return 0
	}
	switch c := strings.ToLower(p[0].crua); c {
	case "ltda", "eireli", "epp", "mei", "cia":
		return 1
	case "me", "sa":
		if noNome || p[0].crua == strings.ToUpper(c) {
			return 1
		}
	case "s":
		if len(p) > 1 && strings.EqualFold(p[1].crua, "a") {
			if sep := s[p[0].fim:p[1].inicio]; sep == "." || sep == "/" {
				return 2
			}
		}
	}
	return 0
}

type nomeAlvo struct {
	original    string
	palavras    []string // sem «e», que é opcional dos dois lados
	exigeSufixo bool
}

// filtroNomes são os nomes preparados uma vez, do mais longo para o mais curto.
type filtroNomes []nomeAlvo

// CPF, CNPJ ou inscrição que o MEI leva na razão social
const digitosDeDocumento = 8

func soDigitos(s string) bool {
	return strings.IndexFunc(s, func(r rune) bool { return !unicode.IsDigit(r) }) < 0
}

func prepararNome(n string) (nomeAlvo, bool) {
	p := palavrasDe(n)
	comSufixo := false
	for len(p) > 0 {
		k := len(p) - 1
		switch {
		case sufixoJuridico(n, p[k:], true) == 1:
			comSufixo = true
		case k > 0 && sufixoJuridico(n, p[k-1:], true) == 2:
			k, comSufixo = k-1, true
		case p[k].base == "e": // «Silva e Cia»
		default:
			k = -1
		}
		if k < 0 {
			break
		}
		p = p[:k]
	}
	ini, fim, digitos := 0, len(p), 0
	for fim > 0 && soDigitos(p[fim-1].base) {
		fim--
		digitos += len(p[fim].base)
	}
	for ini < fim && soDigitos(p[ini].base) {
		digitos += len(p[ini].base)
		ini++
	}
	if digitos >= digitosDeDocumento {
		p = p[ini:fim]
	}
	a := nomeAlvo{original: strings.TrimSpace(n)}
	letras, comum := 0, true
	for _, w := range p {
		if w.base == "e" {
			continue
		}
		a.palavras = append(a.palavras, w.base)
		letras += utf8.RuneCountInString(w.base)
		comum = comum && palavrasComuns[w.base]
	}
	if letras < 3 || (comum && !comSufixo) {
		return a, false
	}
	a.exigeSufixo = comum
	return a, true
}

func prepararNomes(nomes []string) filtroNomes {
	var f filtroNomes
	for _, n := range nomes {
		if a, ok := prepararNome(n); ok {
			f = append(f, a)
		}
	}
	// os mais longos primeiro: «Loja Serra Azul» antes de «Serra»
	slices.SortStableFunc(f, func(a, b nomeAlvo) int {
		if d := len(b.palavras) - len(a.palavras); d != 0 {
			return d
		}
		return len(b.original) - len(a.original)
	})
	return f
}

// marcas que este texto já recebeu: só elas, entre colchetes, não são trocadas de novo
var marcasDoTexto = map[string]bool{"empresa": true, "email": true, "cnpj": true, "cpf": true, "jwt": true, "segredo": true, "ip": true, "telefone": true}

// mesmaFrase: entre duas palavras de um nome cabe no máximo uma quebra de linha.
func mesmaFrase(s string, a, b palavra) bool { return strings.Count(s[a.fim:b.inicio], "\n") <= 1 }

// trecho devolve o índice da palavra seguinte ao nome que começa em p[i], ou 0 se ele não começa ali.
func (a nomeAlvo) trecho(s string, p []palavra, i int) int {
	if p[i].base != a.palavras[0] {
		return 0
	}
	j := i + 1
	for _, w := range a.palavras[1:] {
		for j < len(p) && p[j].base == "e" && mesmaFrase(s, p[j-1], p[j]) {
			j++
		}
		if j >= len(p) || p[j].base != w || !mesmaFrase(s, p[j-1], p[j]) {
			return 0
		}
		j++
	}
	return j
}

// mascarar troca os nomes por «[empresa]» e devolve os nomes encontrados. O texto só é separado de novo depois de uma troca.
func (f filtroNomes) mascarar(s string) (string, []string) {
	var achados []string
	p := palavrasDe(s)
	tem := map[string]bool{}
	for _, w := range p {
		tem[w.base] = true
	}
	for _, a := range f {
		if !tem[a.palavras[0]] {
			continue
		}
		var b strings.Builder
		copiado := 0
		for i := 0; i < len(p); i++ {
			j := a.trecho(s, p, i)
			if j == 0 {
				continue
			}
			sufixos := 0
			for j < len(p) && mesmaFrase(s, p[j-1], p[j]) {
				k := sufixoJuridico(s, p[j:], false)
				if k == 0 {
					break
				}
				j, sufixos = j+k, sufixos+1
			}
			ini, fim := p[i].inicio, p[j-1].fim
			marca := ini > 0 && s[ini-1] == '[' && fim < len(s) && s[fim] == ']' && marcasDoTexto[s[ini:fim]]
			if (a.exigeSufixo && sufixos == 0) || marca {
				continue
			}
			b.WriteString(s[copiado:ini])
			b.WriteString(nomeOculto)
			copiado = fim
			i = j - 1
		}
		if copiado > 0 {
			b.WriteString(s[copiado:])
			s = b.String()
			p = palavrasDe(s)
			achados = append(achados, a.original)
		}
	}
	return s, achados
}

// tituloDaIssue e corpoDaIssue fazem no texto o que a abertura da issue também faz (dados pessoais, menções, referências e corte).
func tituloDaIssue(s string) string {
	return texto.Reticencias(strings.TrimSpace(melhoria.Sanitizar(texto.UmaLinha(s))), maxTituloIssue)
}

func corpoDaIssue(s string) string {
	return texto.Reticencias(melhoria.Sanitizar(strings.TrimSpace(s)), maxCorpoIssue)
}

// IdeiaPrevia é o texto exato que a aprovação envia ao GitHub.
type IdeiaPrevia struct {
	Titulo string `json:"titulo"`
	Corpo  string `json:"corpo"`
	Marca  string `json:"marca" doc:"Linha de identificação acrescentada ao final do texto"`
	Codigo string `json:"codigo" doc:"Devolva na aprovação: muda quando o texto calculado muda"`
}

func previaDaIdeia(l ideiaLinha, f filtroNomes) IdeiaPrevia {
	corpo := strings.TrimSpace(l.texto)
	if corpo == "" {
		corpo = "(sem descrição)"
	}
	rodape := rodapeIdeia
	if l.imagem != "" || l.audio != "" {
		rodape += rodapeAnexo
	}
	corpo, _ = f.mascarar(melhoria.Sanitizar(corpo))
	// o corte recai sobre o texto da ideia, nunca sobre o rodapé
	corpo = texto.Reticencias(corpo, maxCorpoIssue-utf8.RuneCountInString(rodape))
	titulo, _ := f.mascarar(melhoria.Sanitizar(texto.UmaLinha(l.titulo)))
	corpo, _ = f.mascarar(corpo + rodape) // o envio confere o texto inteiro, rodapé incluído
	p := IdeiaPrevia{Titulo: tituloDaIssue(titulo), Corpo: corpoDaIssue(corpo), Marca: marcaDaIssue(etiquetaIdeia, l.id.String())}
	p.Codigo = token.HashHex(p.Titulo + "\x00" + p.Corpo)[:32]
	return p
}

// textoComoMostrado compara o que a pessoa viu com o que seria enviado: só diferem fim de linha, espaço nas pontas e o
// caractere invisível que neutraliza menções.
func textoComoMostrado(s string) string {
	return strings.TrimSpace(strings.NewReplacer("\r\n", "\n", "\u200b", "").Replace(s))
}

// conferirEnvio devolve o texto a enviar, ou a mensagem que explica por que ele não pode ser enviado como foi mostrado.
func conferirEnvio(visto, final string, f filtroNomes) (string, string) {
	if _, achados := f.mascarar(visto); len(achados) > 0 {
		return "", "Há nome de empresa no texto, que não pode ir para o GitHub: " + strings.Join(achados, ", ") + ". Retire o nome e aprove novamente."
	}
	if textoComoMostrado(final) == textoComoMostrado(visto) {
		return final, ""
	}
	switch {
	case observ.RedigirPII(visto, func(string) string { return "" }) != visto:
		return "", "Há dado pessoal ou chave de acesso no texto (e-mail, telefone, CPF, CNPJ ou senha). Retire o trecho e aprove novamente."
	case melhoria.NeutralizarReferencias(visto) != visto:
		return "", "Há referência a outra issue («#12», «GH-12» ou endereço de issue). Ajuste o trecho e aprove novamente."
	}
	return "", "O texto excede o limite permitido. Reduza o texto e aprove novamente."
}
