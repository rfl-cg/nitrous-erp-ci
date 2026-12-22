package melhorenvio

import (
	"encoding/json"
	"fmt"
	"hash/crc32"
	"io"
	"net/http"
	"net/url"
	"nitrous/api/internal/platform/falsos"
	"nitrous/api/internal/platform/token"
	"strings"
	"sync"

	"github.com/shopspring/decimal"
)

// Falso é um Melhor Envio de mentira, em memória, para os testes Go e o E2E: fala o mesmo HTTP do real (autorização, token,
// renovação, perfil e cálculo de frete) com preços determinísticos. Nunca é montado em produção (a configuração recusa
// NITROUS_ME_FALSO lá). Nada aqui fala com a rede externa.
//
// Preços: PAC = 18,90 + 4,50 por kg; SEDEX = 32,50 + 7,00 por kg; Jadlog .Package = 24,00 + 5,00 por kg e NÃO atende CEP de destino
// que começa com «99» (devolve o serviço com «error»). Prazo: PAC 6 a 8 dias; SEDEX 2 a 3; Jadlog 4 a 5.
type Falso struct {
	mu           sync.Mutex
	ClientID     string
	ClientSecret string
	UsuarioFixo  string // se preenchido, toda autorização é da mesma conta; vazio = uma conta por autorização
	ExpirarToken bool   // o próximo access_token vence já (testa a renovação)
	Falha        int    // se > 0, toda chamada responde com este status (indisponibilidade)

	Chamadas map[string]int
	// UltimaCotacao guarda o corpo da última chamada de cálculo (o teste confere o que o Nitrous mandou).
	UltimaCotacao map[string]any

	codigos map[string]string
	tokens  map[string]string
	refresh map[string]string
}

func NovoFalso(clientID, clientSecret string) *Falso {
	f := &Falso{ClientID: clientID, ClientSecret: clientSecret}
	f.Reiniciar()
	return f
}

// Reiniciar limpa o estado (a configuração fica).
func (f *Falso) Reiniciar() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Chamadas, f.codigos, f.tokens, f.refresh = map[string]int{}, map[string]string{}, map[string]string{}, map[string]string{}
	f.Falha, f.ExpirarToken, f.UltimaCotacao = 0, false, nil
}

func (f *Falso) Contagem(op string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.Chamadas[op]
}

// RevogarRenovacoes faz o falso recusar toda renovação (a pessoa revogou a autorização no site).
func (f *Falso) RevogarRenovacoes() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.refresh = map[string]string{}
}

func aleatorio(n int) string { return token.Hex(n) }

// ServeHTTP atende o falso; o caminho já vem sem o prefixo de montagem (use http.StripPrefix).
func (f *Falso) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	if f.Falha > 0 {
		st := f.Falha
		f.mu.Unlock()
		falsos.JSON(w, st, map[string]string{"message": "indisponível"})
		return
	}
	f.mu.Unlock()
	switch p := r.URL.Path; {
	case p == "/oauth/authorize" && r.Method == http.MethodGet:
		f.autorizar(w, r)
	case p == "/oauth/token" && r.Method == http.MethodPost:
		f.token(w, r)
	case p == "/api/v2/me" && r.Method == http.MethodGet:
		f.perfil(w, r)
	case p == "/api/v2/me/shipment/calculate" && r.Method == http.MethodPost:
		f.calcular(w, r)
	default:
		falsos.JSON(w, http.StatusNotFound, map[string]string{"message": "não encontrado"})
	}
}

func (f *Falso) autorizar(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f.mu.Lock()
	f.Chamadas["autorizar"]++
	if q.Get("client_id") != f.ClientID || q.Get("redirect_uri") == "" || q.Get("response_type") != "code" {
		f.mu.Unlock()
		http.Error(w, "aplicativo inválido", http.StatusBadRequest)
		return
	}
	code := "cod-" + aleatorio(8)
	f.codigos[code] = fmt.Sprintf("9%06d", crc32.ChecksumIEEE([]byte(q.Get("state")))%1000000)
	if f.UsuarioFixo != "" {
		f.codigos[code] = f.UsuarioFixo
	}
	f.mu.Unlock()
	u, err := url.Parse(q.Get("redirect_uri"))
	if err != nil {
		http.Error(w, "redirect_uri inválida", http.StatusBadRequest)
		return
	}
	qq := u.Query()
	qq.Set("code", code)
	qq.Set("state", q.Get("state"))
	u.RawQuery = qq.Encode()
	http.Redirect(w, r, u.String(), http.StatusFound)
}

func (f *Falso) token(w http.ResponseWriter, r *http.Request) {
	var in map[string]string
	_ = json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&in)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Chamadas["token"]++
	if in["client_id"] != f.ClientID || in["client_secret"] != f.ClientSecret {
		falsos.JSON(w, http.StatusUnauthorized, map[string]string{"message": "invalid_client"})
		return
	}
	var usuario string
	switch in["grant_type"] {
	case "authorization_code":
		u, ok := f.codigos[in["code"]]
		if !ok {
			falsos.JSON(w, http.StatusBadRequest, map[string]string{"message": "invalid_grant"})
			return
		}
		delete(f.codigos, in["code"])
		usuario = u
	case "refresh_token":
		u, ok := f.refresh[in["refresh_token"]]
		if !ok {
			falsos.JSON(w, http.StatusBadRequest, map[string]string{"message": "invalid_grant"})
			return
		}
		delete(f.refresh, in["refresh_token"])
		usuario = u
	default:
		falsos.JSON(w, http.StatusBadRequest, map[string]string{"message": "unsupported_grant_type"})
		return
	}
	acc, ref := "ME-ACC-"+aleatorio(12), "ME-REF-"+aleatorio(12)
	f.tokens[acc], f.refresh[ref] = usuario, usuario
	exp := int64(2592000)
	if f.ExpirarToken {
		exp = 60
	}
	falsos.JSON(w, http.StatusOK, map[string]any{"token_type": "Bearer", "access_token": acc, "refresh_token": ref, "expires_in": exp})
}

func (f *Falso) usuarioDe(r *http.Request) (string, bool) {
	u, ok := f.tokens[strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")]
	return u, ok
}

func (f *Falso) perfil(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Chamadas["perfil"]++
	u, ok := f.usuarioDe(r)
	if !ok {
		falsos.JSON(w, http.StatusUnauthorized, map[string]string{"message": "Unauthenticated."})
		return
	}
	falsos.JSON(w, http.StatusOK, map[string]any{"id": u, "firstname": "Loja", "lastname": "Teste " + u[len(u)-3:], "email": "loja" + u + "@nitrous.test"})
}

func (f *Falso) calcular(w http.ResponseWriter, r *http.Request) {
	var in struct {
		From struct {
			CEP string `json:"postal_code"`
		} `json:"from"`
		To struct {
			CEP string `json:"postal_code"`
		} `json:"to"`
		Products []struct {
			Width, Height, Length, Weight float64
			Quantity                      int
		} `json:"products"`
	}
	raw, _ := io.ReadAll(io.LimitReader(r.Body, 1<<18))
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Chamadas["calcular"]++
	if _, ok := f.usuarioDe(r); !ok {
		falsos.JSON(w, http.StatusUnauthorized, map[string]string{"message": "Unauthenticated."})
		return
	}
	if json.Unmarshal(raw, &in) != nil || len(in.From.CEP) != 8 || len(in.To.CEP) != 8 || len(in.Products) == 0 {
		falsos.JSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "The given data was invalid."})
		return
	}
	_ = json.Unmarshal(raw, &f.UltimaCotacao)
	kg := 0.0
	for _, p := range in.Products {
		q := p.Quantity
		if q < 1 {
			q = 1
		}
		if p.Weight <= 0 || p.Width <= 0 || p.Height <= 0 || p.Length <= 0 {
			falsos.JSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "The given data was invalid."})
			return
		}
		kg += p.Weight * float64(q)
	}
	preco := func(base, porKg float64) string {
		return decimal.NewFromFloat(base + porKg*kg).Round(2).StringFixed(2)
	}
	cia := func(id int, nome string) map[string]any { return map[string]any{"id": id, "name": nome} }
	jad := map[string]any{"id": 3, "name": ".Package", "price": preco(24, 5), "custom_price": preco(24, 5), "delivery_time": 5, "delivery_range": map[string]int{"min": 4, "max": 5}, "company": cia(2, "Jadlog")}
	if strings.HasPrefix(in.To.CEP, "99") {
		jad = map[string]any{"id": 3, "name": ".Package", "error": "Serviço não disponível para o trecho informado.", "company": cia(2, "Jadlog")}
	}
	falsos.JSON(w, http.StatusOK, []any{
		map[string]any{"id": 2, "name": "SEDEX", "price": preco(36, 7), "custom_price": preco(32.5, 7), "discount": "3.50", "currency": "R$", "delivery_time": 3, "delivery_range": map[string]int{"min": 2, "max": 3}, "company": cia(1, "Correios")},
		map[string]any{"id": 1, "name": "PAC", "price": preco(20, 4.5), "custom_price": preco(18.9, 4.5), "discount": "1.10", "currency": "R$", "delivery_time": 8, "delivery_range": map[string]int{"min": 6, "max": 8}, "company": cia(1, "Correios")},
		jad,
	})
}
