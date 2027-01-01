package app_test

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"nitrous/api/internal/platform/segredo"
	"nitrous/api/internal/platform/tokens"
)

// SEG-13: chaves e tokens por finalidade. Segredo do harness: o mesmo de setupPool.
const segredoSeg13 = "segredo-de-teste-com-tamanho-suficiente"

// claimsSeg13 reproduz os claims do JWT de acesso (iam.claims) para forjar tokens nos testes.
type claimsSeg13 struct {
	Familia  string `json:"fid,omitempty"`
	Pendente bool   `json:"email_pendente,omitempty"`
	Tenant   string `json:"tid"`
	Loja     string `json:"lid"`
	Nome     string `json:"nome"`
	jwt.RegisteredClaims
}

// payloadSeg13 lê os claims (sem conferir a assinatura) de um JWT de acesso real.
func payloadSeg13(t *testing.T, token string) claimsSeg13 {
	t.Helper()
	partes := strings.Split(token, ".")
	if len(partes) != 3 {
		t.Fatalf("não é um JWT: %q", token)
	}
	b, err := base64.RawURLEncoding.DecodeString(partes[1])
	if err != nil {
		t.Fatal(err)
	}
	var c claimsSeg13
	if err := json.Unmarshal(b, &c); err != nil {
		t.Fatal(err)
	}
	return c
}

func assinarSeg13(t *testing.T, c claimsSeg13, chave []byte) string {
	t.Helper()
	s, err := jwt.NewWithClaims(jwt.SigningMethodHS256, c).SignedString(chave)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func subchaveSeg13(t *testing.T, f string) []byte {
	t.Helper()
	k, err := segredo.Subchave([]byte(segredoSeg13), "nitrous-jwt:"+f)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

// Um token de uma finalidade não abre a rota de outra: usuário × contador × e-mail pendente × desafio do 2FA.
func TestSeg13TokenDeUmTipoNaoAbreOutro(t *testing.T) {
	h := setup(t)
	// usuário comum confirmado (acesso) e uma empresa recém-cadastrada, com o token de e-mail pendente
	usuario, _ := h.empresa("Seg13 Tipos")
	// a segunda empresa nasce antes de ligar a confirmação de e-mail: depois disso o dono dela receberia 403 até confirmar
	outra, _ := h.empresa("Seg13 Tipos B") // a empresa só aceita um contador ou convite por vez
	h.app.IAM.ConfigurarConfirmacao(h.app.Mail, h.srv.URL)
	pendente, _ := empresaE11(h, "Seg13 Pendente")
	// contador (token da conta e desafio do 2FA)
	ct, _, _ := aceitarConvite(t, h, ctConvite(t, h, usuario, "Contador Seg13", emailContador("seg13"), map[string]any{"escopos": []string{"contab.notas.ver"}}), senhaContador, true)
	r := h.anon().do("POST", "/v1/contador/convites/aceitar", map[string]any{"token": ctConvite(t, h, outra, "Contador Seg13b", emailContador("seg13b"), map[string]any{"escopos": []string{"contab.notas.ver"}}), "senha": senhaContador,
		"escritorio": "Escritório Contábil Teste", "cpf": "11144477735", "cnpj_escritorio": "45723174000110", "crc": "BA-000123"})
	expect(t, r, 200)
	desafioContador := r.M()["desafio"].(string)

	semPrefixo := strings.TrimPrefix(ct.token, "nct_")
	base := payloadSeg13(t, usuario.token)
	if base.Audience[0] != tokens.Aud(tokens.Acesso) {
		t.Fatalf("o token de acesso deve levar o aud da finalidade: %v", base.Audience)
	}
	if aud := payloadSeg13(t, pendente.token).Audience; len(aud) != 1 || aud[0] != tokens.Aud(tokens.EmailPendente) {
		t.Fatalf("o token de e-mail pendente deve levar o aud da finalidade: %v", aud)
	}

	// sanidade: cada token abre a sua rota
	expect(t, usuario.do("GET", "/v1/auth/me", nil), 200)
	expect(t, (&client{h: h, token: ct.token}).do("GET", "/v1/contador/carteira", nil), 200)
	expect(t, pendente.do("GET", "/v1/auth/email/estado", nil), 200)

	forjado := func(f, aud string, pend bool) string {
		c := base
		c.Pendente = pend
		c.Audience = jwt.ClaimStrings{aud}
		return assinarSeg13(t, c, subchaveSeg13(t, f))
	}
	recusados := map[string]string{
		"contador sem prefixo na API de usuário":       semPrefixo,
		"contador com prefixo na API de usuário":       ct.token,
		"desafio do contador na API de usuário":        desafioContador,
		"desafio do contador como token do portal":     "nct_" + desafioContador,
		"acesso assinado com a chave do contador":      forjado(tokens.Contador, tokens.Aud(tokens.Acesso), false),
		"acesso com o aud do contador":                 forjado(tokens.Acesso, tokens.Aud(tokens.Contador), false),
		"acesso com o aud do e-mail pendente":          forjado(tokens.Acesso, tokens.Aud(tokens.EmailPendente), false),
		"acesso com a chave do e-mail pendente":        forjado(tokens.EmailPendente, tokens.Aud(tokens.Acesso), false),
		"pendente com a chave do acesso":               forjado(tokens.Acesso, tokens.Aud(tokens.EmailPendente), true),
		"acesso sem aud, chave derivada":               assinarSeg13(t, func() claimsSeg13 { c := base; c.Audience = nil; return c }(), subchaveSeg13(t, tokens.Acesso)),
		"desafio do 2FA (chave e aud do desafio)":      assinarSeg13(t, func() claimsSeg13 { c := base; c.Audience = jwt.ClaimStrings{"nitrous-2fa"}; return c }(), []byte("nitrous-2fa-desafio:"+segredoSeg13)),
		"acesso de outro tipo (chave do desafio, aud)": assinarSeg13(t, base, []byte("nitrous-2fa-desafio:"+segredoSeg13)),
	}
	for nome, tk := range recusados {
		r := (&client{h: h, token: tk}).do("GET", "/v1/auth/me", nil)
		// o token do contador válido (com o prefixo nct_) é reconhecido e barrado pela regra do portal (403, desde o lote 24);
		// todos os outros nem autenticam (401). Nos dois casos a rota de usuário não abre.
		if tk == ct.token {
			if r.Status != 403 || !strings.Contains(string(r.Body), "permite apenas o portal da Contabilidade") {
				t.Errorf("%s: /auth/me respondeu %d %s, esperava 403 do portal", nome, r.Status, r.Body)
			}
			continue
		}
		if r.Status != 401 {
			t.Errorf("%s: /auth/me respondeu %d, esperava 401", nome, r.Status)
		}
	}

	// no portal do contador: o token de usuário, o de e-mail pendente e o desafio do 2FA nunca abrem
	for nome, tk := range map[string]string{
		"acesso do usuário":         "nct_" + usuario.token,
		"e-mail pendente":           "nct_" + pendente.token,
		"desafio do 2FA do usuário": "nct_" + assinarSeg13(t, func() claimsSeg13 { c := base; c.Audience = jwt.ClaimStrings{"nitrous-2fa"}; return c }(), []byte("nitrous-2fa-desafio:"+segredoSeg13)),
		"desafio do contador":       "nct_" + desafioContador,
	} {
		if r := (&client{h: h, token: tk}).do("GET", "/v1/contador/carteira", nil); r.Status != 401 {
			t.Errorf("portal com %s respondeu %d, esperava 401", nome, r.Status)
		}
	}
	// o token de e-mail pendente também não abre as rotas comuns
	expect(t, pendente.do("GET", "/v1/funcionarios", nil), 403)
}

// Token da chave antiga (sessão aberta antes do deploy) vale dentro da janela de transição e deixa de valer depois; 0 desliga.
func TestSeg13JanelaDeTransicaoDaChaveAntiga(t *testing.T) {
	h := setup(t)
	usuario, email := h.empresa("Seg13 Janela")
	login := h.anon().do("POST", "/v1/auth/login?modo=token", map[string]string{"email": email, "senha": "senha-forte-123"})
	expect(t, login, 200)
	novo := login.M()["access_token"].(string)
	c := payloadSeg13(t, novo)
	// o token como o deploy anterior o emitia: HS256 com a NITROUS_JWT_SECRET pura, sem aud, ainda dentro dos 15 minutos
	antigo := c
	antigo.Audience = nil
	token := assinarSeg13(t, antigo, []byte(segredoSeg13))
	cli := &client{h: h, token: token}

	inicio := time.Now()
	agora := inicio
	h.app.IAM.Now = func() time.Time { return agora }
	h.app.IAM.JanelaCompat(inicio, 20*time.Minute)
	expect(t, usuario.do("GET", "/v1/auth/me", nil), 200)
	expect(t, cli.do("GET", "/v1/auth/me", nil), 200) // sessão aberta antes da mudança continua entrando
	agora = inicio.Add(19 * time.Minute)
	antigo.ExpiresAt = jwt.NewNumericDate(inicio.Add(time.Hour))
	token = assinarSeg13(t, antigo, []byte(segredoSeg13))
	cli.token = token
	expect(t, cli.do("GET", "/v1/auth/me", nil), 200)
	agora = inicio.Add(21 * time.Minute) // fora da janela
	expect(t, cli.do("GET", "/v1/auth/me", nil), 401)
	// o token novo não depende da janela
	expect(t, (&client{h: h, token: novo}).do("GET", "/v1/auth/me", nil), 401) // só venceu pelo exp de 15 min (relógio fixo adiantado)

	agora = inicio
	h.app.IAM.JanelaCompat(inicio, 0) // desligada
	expect(t, cli.do("GET", "/v1/auth/me", nil), 401)
	expect(t, (&client{h: h, token: novo}).do("GET", "/v1/auth/me", nil), 200)
}

// «Sair de todos os aparelhos» derruba também o token de e-mail pendente, que não tem família de refresh token.
func TestSeg13SairDeTodosDerrubaOEmailPendente(t *testing.T) {
	h := setup(t)
	usuario, email := h.empresa("Seg13 Sair")
	login := h.anon().do("POST", "/v1/auth/login?modo=token", map[string]string{"email": email, "senha": "senha-forte-123"})
	expect(t, login, 200)
	c := payloadSeg13(t, login.M()["access_token"].(string))
	c.Familia, c.Pendente = "", true
	c.IssuedAt = jwt.NewNumericDate(time.Now().Add(-5 * time.Second))
	c.ExpiresAt = jwt.NewNumericDate(time.Now().Add(time.Hour))
	c.Audience = jwt.ClaimStrings{tokens.Aud(tokens.EmailPendente)}
	pendente := &client{h: h, token: assinarSeg13(t, c, subchaveSeg13(t, tokens.EmailPendente))}
	expect(t, pendente.do("GET", "/v1/auth/email/estado", nil), 200)
	expect(t, h.anon().do("POST", "/v1/auth/logout", map[string]any{"refresh_token": login.M()["refresh_token"]}), 204)
	expect(t, pendente.do("GET", "/v1/auth/email/estado", nil), 401)
	_ = usuario
}
