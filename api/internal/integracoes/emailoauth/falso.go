package emailoauth

// Servidor falso do Google e da Microsoft para testes e E2E (CON-09): autorização, token, userinfo, Gmail send e Graph sendMail, com
// HTTP de verdade. NUNCA chama a rede. Monte-o com http.Handler: o prefixo /google atende o Google e /ms a Microsoft.

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
)

// EnvioFalso é um e-mail que o falso recebeu.
type EnvioFalso struct {
	Provedor string
	Bearer   string
	Upload   bool   // Gmail: veio pelo envio de upload (message/rfc822)
	MIME     string // Gmail: a mensagem decodificada
	Graph    map[string]any
}

// ProvedorFalso é o Google e a Microsoft de mentira.
type ProvedorFalso struct {
	ClientID, ClientSecret     string // aplicativo do Google
	ClientIDMS, ClientSecretMS string // aplicativo da Microsoft (vazio: os mesmos do Google)
	Email                      string // conta que «autoriza»
	Escopo                     string // escopo devolvido na troca do código; vazio = o pedido

	mu           sync.Mutex
	codigos      map[string]string // code -> provedor
	escopos      map[string]string // code -> escopos pedidos na autorização (a troca devolve o que foi pedido, como o provedor)
	escoposRT    map[string]string // refresh token -> escopos concedidos
	desafios     map[string]string // code -> code_challenge (PKCE)
	acessos      map[string]string // access token -> provedor
	refresh      map[string]string // refresh token -> provedor
	contagem     map[string]int
	Expira       int  // expires_in dos acessos (padrão 3599)
	Revogado     bool // renovações devolvem invalid_grant
	Renovar5xx   int  // próximas renovações respondem 503 (contador)
	Quota        bool // envios respondem limite diário
	Sem401       bool
	Enviados     []EnvioFalso
	Autorizacoes []url.Values
}

func NovoFalso(clientID, secret string) *ProvedorFalso {
	return &ProvedorFalso{ClientID: clientID, ClientSecret: secret, Email: "loja@nitrous.test", codigos: map[string]string{}, escopos: map[string]string{}, escoposRT: map[string]string{}, desafios: map[string]string{}, acessos: map[string]string{},
		refresh: map[string]string{}, contagem: map[string]int{}, Expira: 3599}
}

func (f *ProvedorFalso) cliente(prov string) (id, secret string) {
	if prov == "ms" && f.ClientIDMS != "" {
		return f.ClientIDMS, f.ClientSecretMS
	}
	return f.ClientID, f.ClientSecret
}

func (f *ProvedorFalso) Contagem(chave string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.contagem[chave]
}

func (f *ProvedorFalso) Envios() []EnvioFalso {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]EnvioFalso(nil), f.Enviados...)
}

// Revogar invalida todos os acessos e renovações já entregues (a pessoa tirou a permissão na conta dela).
func (f *ProvedorFalso) Revogar() {
	f.mu.Lock()
	f.Revogado = true
	f.acessos = map[string]string{}
	f.mu.Unlock()
}

func (f *ProvedorFalso) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	prov, resto, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
	if prov != "google" && prov != "ms" {
		http.NotFound(w, r)
		return
	}
	switch {
	case resto == "authorize":
		f.autorizar(w, r, prov)
	case resto == "token":
		f.token(w, r, prov)
	case resto == "userinfo":
		f.userinfo(w, r, prov)
	case prov == "google" && (resto == "gmail/v1/users/me/messages/send" || resto == "upload/gmail/v1/users/me/messages/send"):
		f.gmail(w, r, strings.HasPrefix(resto, "upload/"))
	case prov == "ms" && resto == "v1.0/me/sendMail":
		f.graph(w, r)
	default:
		http.NotFound(w, r)
	}
}

func erroJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (f *ProvedorFalso) autorizar(w http.ResponseWriter, r *http.Request, prov string) {
	q := r.URL.Query()
	if id, _ := f.cliente(prov); q.Get("client_id") != id {
		http.Error(w, "client_id desconhecido", http.StatusBadRequest)
		return
	}
	f.mu.Lock()
	f.contagem["autorizar"]++
	f.Autorizacoes = append(f.Autorizacoes, q)
	f.contagem["code"]++
	code := fmt.Sprintf("code-%s-%d", prov, f.contagem["code"])
	f.codigos[code] = prov
	f.desafios[code] = q.Get("code_challenge")
	f.escopos[code] = q.Get("scope")
	f.mu.Unlock()
	dest, err := url.Parse(q.Get("redirect_uri"))
	if err != nil {
		http.Error(w, "redirect_uri inválido", http.StatusBadRequest)
		return
	}
	v := dest.Query()
	v.Set("code", code)
	v.Set("state", q.Get("state"))
	dest.RawQuery = v.Encode()
	http.Redirect(w, r, dest.String(), http.StatusFound)
}

func (f *ProvedorFalso) token(w http.ResponseWriter, r *http.Request, prov string) {
	_ = r.ParseForm()
	if id, sec := f.cliente(prov); r.PostForm.Get("client_id") != id || r.PostForm.Get("client_secret") != sec {
		erroJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid_client"})
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.contagem["token"]++
	escopo := f.Escopo
	if escopo == "" {
		escopo = "openid email https://www.googleapis.com/auth/gmail.send"
		if prov == "ms" {
			escopo = "openid email https://graph.microsoft.com/Mail.Send"
		}
	}
	nova := func(refresh string) {
		f.contagem["acesso"]++
		a := fmt.Sprintf("acesso-%s-%d", prov, f.contagem["acesso"])
		f.acessos[a] = prov
		resp := map[string]any{"access_token": a, "expires_in": f.Expira, "scope": escopo, "token_type": "Bearer"}
		if refresh != "" {
			resp["refresh_token"] = refresh
		}
		erroJSON(w, http.StatusOK, resp)
	}
	switch r.PostForm.Get("grant_type") {
	case "authorization_code":
		if f.codigos[r.PostForm.Get("code")] != prov {
			erroJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_grant"})
			return
		}
		if d := f.desafios[r.PostForm.Get("code")]; d != "" { // PKCE: como o provedor de verdade, o verificador tem de bater
			soma := sha256.Sum256([]byte(r.PostForm.Get("code_verifier")))
			if base64.RawURLEncoding.EncodeToString(soma[:]) != d {
				erroJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_grant"})
				return
			}
		}
		if pedido := f.escopos[r.PostForm.Get("code")]; f.Escopo == "" && pedido != "" {
			escopo = pedido // o serviço que pediu (Gmail, Agenda…) recebe os escopos que pediu
		}
		delete(f.codigos, r.PostForm.Get("code"))
		f.contagem["refresh_emitido"]++
		rt := fmt.Sprintf("refresh-%s-%d", prov, f.contagem["refresh_emitido"])
		f.refresh[rt] = prov
		f.escoposRT[rt] = escopo
		nova(rt)
	case "refresh_token":
		f.contagem["renovacao"]++
		if f.Renovar5xx > 0 {
			f.Renovar5xx--
			erroJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "temporarily_unavailable"})
			return
		}
		rt := r.PostForm.Get("refresh_token")
		if f.Revogado || f.refresh[rt] != prov {
			erroJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_grant"})
			return
		}
		if concedido := f.escoposRT[rt]; f.Escopo == "" && concedido != "" {
			escopo = concedido
		}
		if prov == "ms" { // a Microsoft entrega um refresh token novo a cada renovação
			delete(f.refresh, rt)
			f.contagem["refresh_emitido"]++
			rt = fmt.Sprintf("refresh-%s-%d", prov, f.contagem["refresh_emitido"])
			f.refresh[rt] = prov
			f.escoposRT[rt] = escopo
			nova(rt)
			return
		}
		nova("")
	default:
		erroJSON(w, http.StatusBadRequest, map[string]string{"error": "unsupported_grant_type"})
	}
}

// bearerValido confere o acesso. Devolve false (e já respondeu 401) quando ele não vale.
func (f *ProvedorFalso) bearerValido(w http.ResponseWriter, r *http.Request, prov string) (string, bool) {
	b := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	f.mu.Lock()
	ok := f.acessos[b] == prov
	f.mu.Unlock()
	if !ok {
		erroJSON(w, http.StatusUnauthorized, map[string]any{"error": map[string]any{"code": 401, "message": "Invalid Credentials", "status": "UNAUTHENTICATED"}})
	}
	return b, ok
}

// ValidarBearer responde 401 e devolve false quando o acesso do pedido não vale (para os falsos de outros serviços do Google, CON-08,
// que reaproveitam a autorização deste).
func (f *ProvedorFalso) ValidarBearer(w http.ResponseWriter, r *http.Request, prov string) bool {
	_, ok := f.bearerValido(w, r, prov)
	return ok
}

// Incrementar soma 1 a um contador que os testes leem em Contagem (os falsos de outros serviços contam as chamadas aqui).
func (f *ProvedorFalso) Incrementar(chave string) {
	f.mu.Lock()
	f.contagem[chave]++
	f.mu.Unlock()
}

func (f *ProvedorFalso) userinfo(w http.ResponseWriter, r *http.Request, prov string) {
	if _, ok := f.bearerValido(w, r, prov); !ok {
		return
	}
	erroJSON(w, http.StatusOK, map[string]any{"sub": "1234", "email": f.Email, "name": "Loja Teste", "email_verified": true})
}

func (f *ProvedorFalso) gmail(w http.ResponseWriter, r *http.Request, upload bool) {
	b, ok := f.bearerValido(w, r, "google")
	if !ok {
		return
	}
	corpo, _ := io.ReadAll(io.LimitReader(r.Body, 40<<20))
	f.mu.Lock()
	quota := f.Quota
	f.mu.Unlock()
	if quota {
		erroJSON(w, http.StatusForbidden, map[string]any{"error": map[string]any{"code": 403, "message": "Daily user sending quota exceeded.", "errors": []map[string]string{{"reason": "dailyLimitExceeded"}}}})
		return
	}
	mime := string(corpo)
	if !upload {
		var in struct {
			Raw string `json:"raw"`
		}
		if json.Unmarshal(corpo, &in) != nil {
			erroJSON(w, http.StatusBadRequest, map[string]any{"error": map[string]any{"code": 400, "message": "Invalid JSON"}})
			return
		}
		dec, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(in.Raw, "="))
		if err != nil {
			erroJSON(w, http.StatusBadRequest, map[string]any{"error": map[string]any{"code": 400, "message": "Invalid raw"}})
			return
		}
		mime = string(dec)
	}
	f.mu.Lock()
	f.Enviados = append(f.Enviados, EnvioFalso{Provedor: "gmail", Bearer: b, Upload: upload, MIME: mime})
	f.mu.Unlock()
	erroJSON(w, http.StatusOK, map[string]string{"id": "msg-1", "threadId": "t-1"})
}

func (f *ProvedorFalso) graph(w http.ResponseWriter, r *http.Request) {
	b, ok := f.bearerValido(w, r, "ms")
	if !ok {
		return
	}
	var in map[string]any
	if json.NewDecoder(io.LimitReader(r.Body, 8<<20)).Decode(&in) != nil {
		erroJSON(w, http.StatusBadRequest, map[string]any{"error": map[string]any{"code": "ErrorInvalidRequest", "message": "bad json"}})
		return
	}
	f.mu.Lock()
	quota := f.Quota
	f.mu.Unlock()
	if quota {
		erroJSON(w, http.StatusTooManyRequests, map[string]any{"error": map[string]any{"code": "ErrorSendQuotaExceeded", "message": "quota"}})
		return
	}
	f.mu.Lock()
	f.Enviados = append(f.Enviados, EnvioFalso{Provedor: "outlook", Bearer: b, Graph: in})
	f.mu.Unlock()
	w.WriteHeader(http.StatusAccepted)
}
