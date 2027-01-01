// Package concorrentes é o monitor de preços dos concorrentes (LX-09): o encarte (foto, PDF, print ou texto) vai para a IA, que só
// LÊ produtos e preços; a pessoa confere cada linha antes de gravar. Mostra o último preço de cada concorrente e o top-3 por item.
// A IA é a mesma camada do assistente (api/internal/ai), com teto diário de gasto por empresa.
package concorrentes

import (
	"context"
	"encoding/json"
	"math"
	"regexp"
	"strings"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/ai"
	"nitrous/api/internal/assistente"
	"nitrous/api/internal/iagasto"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/num"
)

// Entrada é o que o leitor recebe: texto colado e/ou as páginas (imagem ou PDF).
type Entrada struct {
	Empresa string
	Texto   string
	Anexos  []ai.Anexo
}

// LinhaLida é um produto que a IA leu, antes de qualquer conferência.
type LinhaLida struct {
	Nome          string
	Lido          string
	PrecoCentavos int64
	Qtd           int
	Unidade       string
}

// Leitura é o resultado de uma chamada de IA. Em erro de leitura, o custo já gasto ainda vem preenchido.
type Leitura struct {
	Linhas        []LinhaLida
	Provedor      string
	Modelo        string
	TokensEntrada int
	TokensSaida   int
	CustoMicroUSD int64
}

// Leitor lê um encarte. Em produção é o LeitorIA; nos testes e no E2E, um falso, para nunca chamar a IA de verdade.
type Leitor interface {
	// Previsao diz, antes de gastar, qual provedor receberá o encarte e o custo máximo (pior caso) da chamada, em micro-dólares: o
	// teto diário reserva esse valor antes da leitura. Erra (sem custo) quando nenhum provedor serve.
	Previsao(in Entrada) (Previsto, error)
	Ler(ctx context.Context, in Entrada) (Leitura, error)
}

// Previsto é o destino e o pior caso de custo de uma leitura.
type Previsto struct {
	Provedor        string
	ReservaMicroUSD int64
}

// maxTokensLeitura é o limite de tokens de saída pedido à IA; também fixa o pior caso de custo reservado no teto.
const maxTokensLeitura = 6000

// tokensEntradaMax estima, por excesso, os tokens de entrada: ~1.600 por página (imagem ou PDF) e 1 a cada 3 bytes de texto.
func tokensEntradaMax(in Entrada) int {
	n := 800 + len(in.Texto)/3 + len(in.Empresa)
	for _, a := range in.Anexos {
		n += 1600
		if a.PDF() {
			n += 1600
		}
	}
	return n
}

// LeitorIA usa a camada ai.
type LeitorIA struct {
	Reg      *ai.Registry
	Ledger   *iagasto.Ledger // CD-41: parada e tetos do console; o teto do monitor continua o dele
	Provedor string          // preferido (vazio = deepseek)
}

const sistemaLeitura = `Você lê encartes e listas de preços de supermercados e atacados do Brasil.
Devolva SOMENTE um JSON, sem texto antes nem depois, neste formato:
{"produtos":[{"lido":"texto como está no encarte","nome":"nome do produto com marca e tamanho, sem abreviações","preco":1.99,"unidade":"un","qtd":1}]}
Regras:
- "preco" é o preço da embalagem cheia como é vendida, em reais, número com ponto decimal. Nunca divida nem calcule.
- "unidade" é um de: un, cx, pct, kg, fardo, l.
- "qtd" é quantas unidades o preço cobre: 1 na maioria; 3 em "leve 3", "kit com 3" ou "3 por"; nunca zero.
- Ignore itens sem preço legível, rodapés, telefones e regras da promoção. Não invente produtos nem preços.
- No máximo 300 produtos.`

// escolher devolve o provedor que lerá o encarte (visão para páginas, só texto para texto colado).
func (l LeitorIA) escolher(in Entrada) (ai.Provider, error) {
	pref := l.Provedor
	if pref == "" {
		pref = "deepseek"
	}
	if len(in.Anexos) > 0 {
		pdf := false
		for _, a := range in.Anexos {
			pdf = pdf || a.PDF()
		}
		p, ok := l.Reg.ComVisao(pref, pdf)
		if !ok {
			e := apperr.Conflict("A IA configurada não lê " + map[bool]string{true: "PDF", false: "imagem"}[pdf] + ". Cole o texto do encarte ou lance os preços manualmente.")
			e.(*apperr.Error).Code = "ia-sem-visao"
			return nil, e
		}
		return p, nil
	}
	p, err := l.Reg.SoTexto(pref)
	if err != nil {
		e := apperr.Conflict("Nenhuma IA está configurada. Lance os preços manualmente.")
		e.(*apperr.Error).Code = "ia-indisponivel"
		return nil, e
	}
	return p, nil
}

func (l LeitorIA) Previsao(in Entrada) (Previsto, error) {
	p, err := l.escolher(in)
	if err != nil {
		return Previsto{}, err
	}
	return Previsto{Provedor: p.Name(), ReservaMicroUSD: custoMicroUSD(p.Name(), tokensEntradaMax(in), maxTokensLeitura)}, nil
}

// Ler manda o encarte para a IA e interpreta a resposta.
func (l LeitorIA) Ler(ctx context.Context, in Entrada) (Leitura, error) {
	p, err := l.escolher(in)
	if err != nil {
		return Leitura{}, err
	}
	msg := "Concorrente: " + in.Empresa + "."
	if t := strings.TrimSpace(in.Texto); t != "" {
		msg += "\nTexto do encarte:\n" + t
	} else {
		msg += "\nLeia as páginas anexadas."
	}
	r, err := assistente.ProvedorComTeto(p, l.Ledger, iagasto.OrigemMonitor).Chat(ctx, ai.Request{System: sistemaLeitura, MaxTokens: maxTokensLeitura, Messages: []ai.Message{{Role: ai.User, Content: msg, Anexos: in.Anexos}}})
	if err != nil {
		return Leitura{}, err
	}
	out := Leitura{Provedor: p.Name(), Modelo: r.Model, TokensEntrada: r.Usage.InputTokens, TokensSaida: r.Usage.OutputTokens,
		CustoMicroUSD: custoMicroUSD(p.Name(), r.Usage.InputTokens, r.Usage.OutputTokens)}
	linhas, err := interpretar(r.Text)
	if err != nil {
		return out, err
	}
	out.Linhas = linhas
	return out, nil
}

// custoMicroUSD estima o gasto: o preço por milhão de tokens em dólares é, ao mesmo tempo, o preço do token em micro-dólares.
func custoMicroUSD(provedor string, entrada, saida int) int64 {
	preco := map[string][2]float64{"deepseek": {0.28, 1.10}, "anthropic": {3, 15}, "openai": {0.25, 2}, "opencode": {0.28, 1.10}}
	p, ok := preco[provedor]
	if !ok {
		p = [2]float64{1, 4}
	}
	v := int64(math.Ceil(float64(entrada)*p[0] + float64(saida)*p[1]))
	return max(v, 1)
}

func respostaIlegivel() error {
	e := apperr.Conflict("A IA não retornou uma lista legível. Tente novamente ou lance os preços manualmente.").(*apperr.Error)
	e.Code = "ia-ilegivel"
	return e
}

// interpretar tira a lista de produtos do texto da resposta (aceita o JSON cercado de texto ou de ```).
func interpretar(texto string) ([]LinhaLida, error) {
	i, j := strings.Index(texto, "{"), strings.LastIndex(texto, "}")
	if i < 0 || j <= i {
		return nil, respostaIlegivel()
	}
	var raw struct {
		Produtos []struct {
			Lido    string          `json:"lido"`
			Nome    string          `json:"nome"`
			Preco   json.RawMessage `json:"preco"`
			Unidade string          `json:"unidade"`
			Qtd     json.RawMessage `json:"qtd"`
		} `json:"produtos"`
	}
	if err := json.Unmarshal([]byte(texto[i:j+1]), &raw); err != nil {
		return nil, respostaIlegivel()
	}
	var out []LinhaLida
	for _, p := range raw.Produtos {
		centavos, ok := centavosDe(p.Preco)
		nome := strings.TrimSpace(p.Nome)
		if nome == "" {
			nome = strings.TrimSpace(p.Lido)
		}
		if !ok || nome == "" {
			continue
		}
		qtd := 1
		if q, ok := numero(p.Qtd); ok && q.GreaterThanOrEqual(decimal.NewFromInt(1)) && q.LessThanOrEqual(decimal.NewFromInt(1000)) {
			qtd = int(q.Round(0).IntPart())
		}
		un := strings.ToLower(strings.TrimSpace(p.Unidade))
		if un == "" || len(un) > 12 {
			un = "un"
		}
		out = append(out, LinhaLida{Nome: limita(nome, 200), Lido: limita(strings.TrimSpace(p.Lido), 200), PrecoCentavos: centavos, Qtd: qtd, Unidade: un})
		if len(out) == 300 {
			break
		}
	}
	return out, nil
}

func limita(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

// numero lê um número JSON ou um texto como «1,99» ou «R$ 1.234,50».
func numero(raw json.RawMessage) (decimal.Decimal, bool) {
	s := strings.TrimSpace(string(raw))
	if s == "" || s == "null" {
		return decimal.Zero, false
	}
	s = strings.Trim(s, `"`)
	s = strings.NewReplacer("R$", "", " ", "").Replace(s)
	return num.Texto(s)
}

func centavosDe(raw json.RawMessage) (int64, bool) {
	v, ok := numero(raw)
	if !ok || !v.IsPositive() || v.GreaterThan(decimal.NewFromInt(1_000_000)) {
		return 0, false
	}
	c := v.Shift(2).Round(0).IntPart()
	return c, c > 0
}

// LeitorFalso é o leitor dos testes e do E2E: nunca chama IA. Com texto, lê as linhas «nome ... 1,99»; sem texto (imagem), devolve
// uma lista fixa. Só liga fora de produção (veja app.New).
type LeitorFalso struct{}

var linhaFalsa = regexp.MustCompile(`^(.+?)[\s.:\-]+(?:R\$\s*)?(\d+[.,]\d{2})\s*$`)

func (LeitorFalso) Previsao(Entrada) (Previsto, error) {
	return Previsto{Provedor: "falso", ReservaMicroUSD: 1500}, nil
}

func (LeitorFalso) Ler(_ context.Context, in Entrada) (Leitura, error) {
	out := Leitura{Provedor: "falso", Modelo: "falso", TokensEntrada: 1200, TokensSaida: 300, CustoMicroUSD: 1500}
	for _, ln := range strings.Split(in.Texto, "\n") {
		m := linhaFalsa.FindStringSubmatch(strings.TrimSpace(ln))
		if m == nil {
			continue
		}
		c, ok := centavosDe(json.RawMessage(m[2]))
		if !ok {
			continue
		}
		out.Linhas = append(out.Linhas, LinhaLida{Nome: strings.TrimSpace(m[1]), Lido: strings.ToUpper(strings.TrimSpace(m[1])), PrecoCentavos: c, Qtd: 1, Unidade: "un"})
	}
	if len(out.Linhas) == 0 && strings.TrimSpace(in.Texto) == "" && len(in.Anexos) > 0 {
		out.Linhas = []LinhaLida{
			{Nome: "Detergente líquido 500 ml", Lido: "DETERG. LIQ 500ML", PrecoCentavos: 199, Qtd: 1, Unidade: "un"},
			{Nome: "Desinfetante 2 L", Lido: "DESINF. 2L", PrecoCentavos: 749, Qtd: 1, Unidade: "un"},
			{Nome: "Café 500 g (leve 3)", Lido: "CAFE 500G L3", PrecoCentavos: 3180, Qtd: 3, Unidade: "un"},
		}
	}
	if len(out.Linhas) == 0 {
		return out, respostaIlegivel()
	}
	return out, nil
}
