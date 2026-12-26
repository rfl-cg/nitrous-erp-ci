package correios

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/espera"
	"nitrous/api/internal/platform/falsos"
	"nitrous/api/internal/platform/token"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/shopspring/decimal"
)

// Falso é um Correios de mentira, em memória, para os testes Go e o E2E: fala o mesmo HTTP do real (token pelo cartão de postagem,
// preço e prazo nacionais em lote) com preços determinísticos. Nunca é montado em produção (a configuração recusa
// NITROUS_CORREIOS_FALSO lá). Nada aqui fala com a rede externa.
//
// Preço por objeto: PAC (03298) = 16,40 + 3,20 por kg; SEDEX (03220) = 29,80 + 6,10 por kg; outro código de 5 dígitos que comece
// com 03 (serviço de contrato) = 21,00 + 4,00 por kg; código fora disso: «serviço não contratado». CEP de destino que começa com «99»
// não é atendido. Prazo: PAC 5 dias, SEDEX 2, outros 4.
type Falso struct {
	mu      sync.Mutex
	Usuario string // padrão e2e-correios
	Codigo  string // código de acesso; padrão e2e-codigo-acesso
	Cartao  string // cartão de postagem; padrão 0067599079
	Falha   int    // se > 0, preço e prazo respondem com este status (indisponibilidade)
	Atraso  time.Duration

	Chamadas map[string]int
	// UltimoPreco guarda o corpo do último pedido de preço (o teste confere o que o Nitrous mandou).
	UltimoPreco map[string]any

	tokens map[string]bool
}

func NovoFalso() *Falso {
	f := &Falso{Usuario: "e2e-correios", Codigo: "e2e-codigo-acesso", Cartao: "0067599079"}
	f.Reiniciar()
	return f
}

// Reiniciar limpa o estado (a configuração de acesso fica).
func (f *Falso) Reiniciar() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Chamadas, f.tokens, f.UltimoPreco = map[string]int{}, map[string]bool{}, nil
	f.Falha, f.Atraso = 0, 0
}

func (f *Falso) Contagem(op string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.Chamadas[op]
}

// RevogarTokens faz o falso recusar os tokens já emitidos (testa o pedido de outro token).
func (f *Falso) RevogarTokens() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.tokens = map[string]bool{}
}

// ServeHTTP atende o falso; o caminho já vem sem o prefixo de montagem (use http.StripPrefix).
func (f *Falso) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	atraso := f.Atraso
	f.mu.Unlock()
	if atraso > 0 && r.URL.Path != "/token/v1/autentica/cartaopostagem" {
		if espera.Dormir(r.Context(), atraso) != nil {
			return
		}
	}
	switch p := r.URL.Path; {
	case p == "/token/v1/autentica/cartaopostagem" && r.Method == http.MethodPost:
		f.token(w, r)
	case p == "/preco/v1/nacional" && r.Method == http.MethodPost:
		f.preco(w, r)
	case p == "/prazo/v1/nacional" && r.Method == http.MethodPost:
		f.prazo(w, r)
	default:
		falsos.JSON(w, http.StatusNotFound, map[string]string{"msgs": "não encontrado"})
	}
}

func (f *Falso) token(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Numero string `json:"numero"`
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&in)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Chamadas["token"]++
	esperado := "Basic " + base64.StdEncoding.EncodeToString([]byte(f.Usuario+":"+f.Codigo))
	if r.Header.Get("Authorization") != esperado {
		falsos.JSON(w, http.StatusUnauthorized, map[string]string{"msgs": "Usuário ou código de acesso inválido."})
		return
	}
	if in.Numero != f.Cartao {
		falsos.JSON(w, http.StatusBadRequest, map[string]string{"msgs": "Cartão de postagem inválido."})
		return
	}
	tok := "COR-TOK-" + token.Hex(12)
	f.tokens[tok] = true
	falsos.JSON(w, http.StatusCreated, map[string]any{"token": tok, "expiraEm": time.Now().Add(24 * time.Hour).Format("2006-01-02T15:04:05"), "cartaoPostagem": map[string]string{"numero": f.Cartao}})
}

// autenticado confere o Bearer e a indisponibilidade simulada; devolve false (já respondeu) se não passar.
func (f *Falso) autenticado(w http.ResponseWriter, r *http.Request, op string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Chamadas[op]++
	if f.Falha > 0 {
		falsos.JSON(w, f.Falha, map[string]string{"msgs": "indisponível"})
		return false
	}
	if !f.tokens[strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")] {
		falsos.JSON(w, http.StatusUnauthorized, map[string]string{"msgs": "Token inválido ou vencido."})
		return false
	}
	return true
}

func virgula(d decimal.Decimal) string {
	return br.VirgulaDe(d.Round(2), 2)
}

func (f *Falso) preco(w http.ResponseWriter, r *http.Request) {
	if !f.autenticado(w, r, "preco") {
		return
	}
	raw, _ := io.ReadAll(io.LimitReader(r.Body, 1<<19))
	var in struct {
		Itens []struct {
			CoProduto    string `json:"coProduto"`
			NuRequisicao string `json:"nuRequisicao"`
			PsObjeto     string `json:"psObjeto"`
			TpObjeto     string `json:"tpObjeto"`
			CEPOrigem    string `json:"cepOrigem"`
			CEPDestino   string `json:"cepDestino"`
		} `json:"parametrosProduto"`
	}
	if json.Unmarshal(raw, &in) != nil || len(in.Itens) == 0 || len(in.Itens) > 100 {
		falsos.JSON(w, http.StatusBadRequest, map[string]string{"msgs": "Lote inválido."})
		return
	}
	f.mu.Lock()
	_ = json.Unmarshal(raw, &f.UltimoPreco)
	f.mu.Unlock()
	parcial := false
	var out []map[string]any
	for _, it := range in.Itens {
		g, _ := strconv.Atoi(it.PsObjeto)
		if g <= 0 || len(it.CEPOrigem) != 8 || len(it.CEPDestino) != 8 {
			falsos.JSON(w, http.StatusBadRequest, map[string]string{"msgs": "Parâmetros inválidos."})
			return
		}
		item := map[string]any{"coProduto": it.CoProduto, "nuRequisicao": it.NuRequisicao}
		base, porKg := 0.0, 0.0
		switch {
		case it.CoProduto == "03298":
			base, porKg = 16.40, 3.20
		case it.CoProduto == "03220":
			base, porKg = 29.80, 6.10
		case len(it.CoProduto) == 5 && strings.HasPrefix(it.CoProduto, "03"):
			base, porKg = 21.00, 4.00
		default:
			item["txErro"] = "ERP-004: Serviço não contratado."
			parcial = true
		}
		if item["txErro"] == nil && strings.HasPrefix(it.CEPDestino, "99") {
			item["txErro"] = "ERP-006: CEP de origem nao pode postar para CEP de destino."
			parcial = true
		}
		if item["txErro"] == nil {
			kg := decimal.NewFromInt(int64(g)).Div(decimal.NewFromInt(1000))
			item["pcFinal"] = virgula(decimal.NewFromFloat(base).Add(decimal.NewFromFloat(porKg).Mul(kg)))
		}
		out = append(out, item)
	}
	st := http.StatusOK
	if parcial {
		st = http.StatusPartialContent
	}
	falsos.JSON(w, st, out)
}

func (f *Falso) prazo(w http.ResponseWriter, r *http.Request) {
	if !f.autenticado(w, r, "prazo") {
		return
	}
	var in struct {
		Itens []struct {
			CoProduto    string `json:"coProduto"`
			NuRequisicao string `json:"nuRequisicao"`
			CEPOrigem    string `json:"cepOrigem"`
			CEPDestino   string `json:"cepDestino"`
		} `json:"parametrosPrazo"`
	}
	if json.NewDecoder(io.LimitReader(r.Body, 1<<18)).Decode(&in) != nil || len(in.Itens) == 0 || len(in.Itens) > 20 {
		falsos.JSON(w, http.StatusBadRequest, map[string]string{"msgs": "Lote inválido."})
		return
	}
	parcial := false
	var out []map[string]any
	for _, it := range in.Itens {
		item := map[string]any{"coProduto": it.CoProduto, "nuRequisicao": it.NuRequisicao}
		switch {
		case strings.HasPrefix(it.CEPDestino, "99"):
			item["txErro"] = "PRZ-008: Serviço indisponível para o trecho informado"
			parcial = true
		case it.CoProduto == "03298":
			item["prazoEntrega"] = 5
		case it.CoProduto == "03220":
			item["prazoEntrega"] = 2
		default:
			item["prazoEntrega"] = 4
		}
		out = append(out, item)
	}
	st := http.StatusOK
	if parcial {
		st = http.StatusPartialContent
	}
	falsos.JSON(w, st, out)
}

// DefinirFalha faz preço e prazo responderem com este status (0 desliga); seguro para uso concorrente.
func (f *Falso) DefinirFalha(status int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Falha = status
}

// DefinirAtraso faz preço e prazo demorarem (0 desliga); seguro para uso concorrente.
func (f *Falso) DefinirAtraso(d time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Atraso = d
}
