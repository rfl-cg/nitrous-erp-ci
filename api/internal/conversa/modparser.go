package conversa

import (
	"strings"
	"time"

	"nitrous/api/internal/platform/texto"
)

// CO-02: interpretador local dos comandos dos outros módulos (financeiro, estoque, compras, agenda). Sem IA e sem custo. Ele só
// reconhece o que a pessoa disse e separa os campos; quem confere ids, permissões e regras é o service de cada módulo, na hora de
// montar a proposta. O texto livre que sobra (descrição, título) nunca vira instrução: é só dado do registro.

const (
	ModFinanceiro = "financeiro"
	ModEstoque    = "estoque"
	ModCompras    = "compras"
	ModAgenda     = "agenda"
)

// CmdModulo é um comando dos outros módulos já separado em campos. Os campos são texto (nomes como a pessoa falou); os ids ficam em
// Fixos, preenchidos só quando a pessoa escolheu num cartão, e o servidor confere cada um de novo no banco.
type CmdModulo struct {
	Modulo       string            `json:"modulo"`
	Acao         string            `json:"acao"` // lancar, baixar, ajustar, entrada, saida, saldo, transferir, cotacao, pedido, compromisso, lembrete, tarefa
	Tipo         string            `json:"tipo,omitempty"`
	Valor        string            `json:"valor,omitempty"`
	Pessoa       string            `json:"pessoa,omitempty"`
	Descricao    string            `json:"descricao,omitempty"`
	Termo        string            `json:"termo,omitempty"`
	Quantidade   string            `json:"quantidade,omitempty"`
	Unidade      string            `json:"unidade,omitempty"`
	Origem       string            `json:"origem,omitempty"`
	Destino      string            `json:"destino,omitempty"`
	Fornecedores []string          `json:"fornecedores,omitempty"`
	Preco        string            `json:"preco,omitempty"`
	Titulo       string            `json:"titulo,omitempty"`
	Numero       int64             `json:"numero,omitempty"`
	Inicio       string            `json:"inicio,omitempty"` // AAAA-MM-DDTHH:MM:SS-03:00 ou AAAA-MM-DD (dia todo)
	Fim          string            `json:"fim,omitempty"`
	DiaTodo      bool              `json:"dia_todo,omitempty"`
	SemQuando    bool              `json:"sem_quando,omitempty"` // a pessoa não disse quando: a proposta mostra o padrão e avisa
	Fixos        map[string]string `json:"fixos,omitempty"`
}

// frase guarda os tokens normalizados (n, para reconhecer) e os originais com acento e maiúsculas (o, para o texto livre).
type frase struct {
	n []string
	o []string
}

// preservar limpa a frase como normalizar, mas mantém caixa e acentos (o texto livre do pedido).
func preservar(s string) string { return limparFrase(s) }

func novaFrase(s string) frase {
	n := strings.Fields(normalizar(s))
	o := strings.Fields(preservar(s))
	if len(o) != len(n) {
		o = n
	}
	return frase{n: n, o: o}
}

func (f frase) texto(i, j int, usados map[int]bool) string {
	var p []string
	for k := i; k < j && k < len(f.o); k++ {
		if !usados[k] {
			p = append(p, f.o[k])
		}
	}
	return strings.TrimSpace(strings.Join(p, " "))
}

func indice(n []string, de int, palavras ...string) int {
	for i := de; i < len(n); i++ {
		for _, w := range palavras {
			if n[i] == w {
				return i
			}
		}
	}
	return -1
}

// conj é um conjunto de palavras já normalizadas.
type conj map[string]bool

func (c conj) tem(s string) bool { return c[s] }

func conjunto(ws ...string) conj {
	m := make(conj, len(ws))
	for _, w := range ws {
		m[w] = true
	}
	return m
}

func ehNumeroTok(s string) bool { return reNumero.MatchString(s) }

// numeroTokens lê um número (algarismos ou por extenso) em n[i:]; devolve o valor com ponto decimal e quantos tokens gastou.
func numeroTokens(n []string, i int) (string, int) {
	if i >= len(n) {
		return "", 0
	}
	return lerQuantidade(n[i:])
}

var moedaProibidaAntes conj = conjunto("dia", "ate", "em", "as", "vence", "vencimento", "dias", "ha", "daqui", "mes", "no", "na")
var moedaProibidaDepois = conjunto("h", "hora", "horas", "x", "vezes", "parcelas", "parcela", "dias", "dia", "unidades", "un", "caixas", "caixa", "kg", "reais", "real")

// lerValor acha o valor em reais: «R$ 350,50», «350 reais», «de 1.200», «trezentos e cinquenta».
func lerValor(n []string, de int, ate int, usados map[int]bool) (string, bool) {
	if ate <= 0 || ate > len(n) {
		ate = len(n)
	}
	for i := de; i < ate; i++ {
		if usados[i] {
			continue
		}
		ini := i
		if n[i] == "r" && i+1 < ate {
			ini = i + 1
		}
		q, k := numeroTokens(n[:ate], ini)
		if k == 0 {
			continue
		}
		if ini == i {
			if i > 0 && moedaProibidaAntes[n[i-1]] {
				continue
			}
			fim := i + k
			if fim < ate && (moedaProibidaDepois[n[fim]] && n[fim] != "reais" && n[fim] != "real") {
				continue
			}
			if fim+1 < ate && n[fim] == "de" {
				if _, mes := mesesDoAno[n[fim+1]]; mes {
					continue
				}
			}
		}
		for j := i; j < ini+k; j++ {
			usados[j] = true
		}
		if ini+k < ate && (n[ini+k] == "reais" || n[ini+k] == "real") {
			usados[ini+k] = true
		}
		return q, true
	}
	return "", false
}

func nomeAte(f frase, de int, paradas map[string]bool, usados map[int]bool) (string, int) {
	n := f.n
	i := de
	for i < len(n) {
		if usados[i] || paradas[n[i]] {
			break
		}
		if (n[i] == "de" || n[i] == "no" || n[i] == "por") && i+1 < len(n) && ehNumeroTok(n[i+1]) {
			break
		}
		if _, dia := diasDaSemana[n[i]]; dia {
			break
		}
		if ehNumeroTok(n[i]) || reDataBarr.MatchString(n[i]) || reHoraH.MatchString(n[i]) {
			break
		}
		i++
	}
	return f.texto(de, i, nil), i
}

var paradasNome = conjunto("vence", "vencimento", "vencendo", "vencida", "dia", "hoje", "amanha", "referente", "ref", "descricao", "categoria", "plano",
	"parcelado", "ate", "valor", "sobre", "r", "reais", "real", "cada", "custo", "preco", "por", "no", "na", "em", "as", "e")

// InterpretarModulo entende a frase como comando de um dos outros módulos. Devolve nil quando não é (o chamador segue para o
// interpretador de vendas ou para a conversa livre). `agora` entra para o teste fixar o relógio.
func InterpretarModulo(texto string, agora time.Time) *CmdModulo {
	f := novaFrase(texto)
	if len(f.n) < 2 {
		return nil
	}
	for _, p := range []func(frase, time.Time) *CmdModulo{parseTransferir, parseBaixar, parseLancarConta, parseEstoque, parseCompras, parseAgenda} {
		if c := p(f, agora); c != nil {
			return c
		}
	}
	return nil
}

// ---------- financeiro ----------

var prepsPessoa = conjunto("para", "pro", "pra", "do", "da", "de", "ao", "fornecedor", "cliente", "com")
var fillersPessoa = conjunto("o", "a", "fornecedor", "fornecedora", "cliente", "do", "da")

var verbosCriar = conjunto("lanca", "lancar", "lance", "cria", "criar", "crie", "nova", "novo", "registra", "registrar", "registre", "anota", "anotar", "anote", "inclui", "incluir", "inclua", "cadastra", "cadastrar", "adiciona", "adicionar", "gera", "gerar")

func parseLancarConta(f frase, agora time.Time) *CmdModulo {
	n := f.n
	iConta := -1
	for i := 0; i+2 < len(n); i++ {
		if n[i] == "conta" && n[i+1] == "a" && (n[i+2] == "pagar" || n[i+2] == "receber") {
			iConta = i
			break
		}
	}
	if iConta < 0 {
		return nil
	}
	if iConta > 0 {
		ok := false
		for k := 0; k < iConta && k < 5; k++ {
			if verbosCriar[n[k]] {
				ok = true
			}
		}
		if !ok {
			return nil
		}
	}
	c := &CmdModulo{Modulo: ModFinanceiro, Acao: "lancar", Tipo: n[iConta+2]}
	base := iConta + 3
	usados := map[int]bool{}
	q, dq := lerQuando(n, base, agora)
	for k := range dq {
		usados[k] = true
	}
	// descrição: «referente a X», «descrição X», «sobre X» (vai até o fim da frase)
	if i := indice(n, base, "referente", "ref", "descricao", "sobre"); i >= 0 && !usados[i] {
		j := i + 1
		if j < len(n) && n[j] == "a" {
			j++
		}
		fim := len(n)
		for k := j; k < len(n); k++ {
			if n[k] == "vence" || n[k] == "vencimento" {
				fim = k
				break
			}
		}
		c.Descricao = texto.Capitalizar(strings.TrimSpace(f.texto(j, fim, usados)))
		for k := i; k < fim; k++ {
			usados[k] = true
		}
	}
	if v, ok := lerValor(n, base, len(n), usados); ok {
		c.Valor = v
	}
	// quem: depois de «para / pro / do / da / de / fornecedor / cliente»
	for i := base; i < len(n); i++ {
		if usados[i] {
			continue
		}
		if !prepsPessoa.tem(n[i]) {
			continue
		}
		j := i + 1
		for j < len(n) && fillersPessoa.tem(n[j]) {
			j++
		}
		if j >= len(n) || usados[j] || ehNumeroTok(n[j]) || paradasNome[n[j]] {
			continue
		}
		nome, fim := nomeAte(f, j, paradasNome, usados)
		if nome == "" {
			continue
		}
		c.Pessoa = nome
		for k := i; k < fim; k++ {
			usados[k] = true
		}
		break
	}
	if d, _, ok := q.resolver(agora); ok {
		c.Inicio = d.Format("2006-01-02")
	} else {
		c.SemQuando = true
	}
	return c
}
