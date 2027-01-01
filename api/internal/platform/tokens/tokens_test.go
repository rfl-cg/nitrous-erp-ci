package tokens

import (
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

func cl(f string, ttl time.Duration, agora time.Time) jwt.RegisteredClaims {
	return jwt.RegisteredClaims{Subject: "u", Audience: jwt.ClaimStrings{Aud(f)}, IssuedAt: jwt.NewNumericDate(agora), ExpiresAt: jwt.NewNumericDate(agora.Add(ttl))}
}

func TestFinalidadesNaoSeMisturam(t *testing.T) {
	agora := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	k := Novas("segredo-de-teste-com-tamanho-suficiente", agora)
	k.Compat = 0
	ler := func() time.Time { return agora }
	for _, de := range []string{Acesso, Contador, EmailPendente} {
		tk, err := k.Assinar(de, cl(de, time.Hour, agora))
		if err != nil {
			t.Fatal(err)
		}
		for _, para := range []string{Acesso, Contador, EmailPendente} {
			var c jwt.RegisteredClaims
			_, err := k.Ler(tk, &c, para, ler)
			if (err == nil) != (de == para) {
				t.Errorf("token de %s lido como %s: err=%v", de, para, err)
			}
		}
	}
	// aud trocado com a chave certa também é recusado
	tk, _ := k.Assinar(Acesso, cl(Contador, time.Hour, agora))
	var c jwt.RegisteredClaims
	if _, err := k.Ler(tk, &c, Acesso, ler); err == nil {
		t.Fatal("aud de outra finalidade foi aceito")
	}
}

func TestJanelaDaChaveAntiga(t *testing.T) {
	segredo := "segredo-de-teste-com-tamanho-suficiente"
	inicio := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	k := Novas(segredo, inicio)
	antigo, _ := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.RegisteredClaims{Subject: "u", ExpiresAt: jwt.NewNumericDate(inicio.Add(24 * time.Hour))}).SignedString([]byte(segredo))
	agora := inicio
	ler := func() time.Time { return agora }
	var c jwt.RegisteredClaims
	if antigoOK, err := k.Ler(antigo, &c, Acesso, ler); err != nil || !antigoOK {
		t.Fatalf("na janela padrão (%v) o token antigo deve valer: %v", CompatPadrao, err)
	}
	agora = inicio.Add(CompatPadrao - time.Second)
	if _, err := k.Ler(antigo, &c, Acesso, ler); err != nil {
		t.Fatalf("um segundo antes do fim: %v", err)
	}
	agora = inicio.Add(CompatPadrao)
	if _, err := k.Ler(antigo, &c, Acesso, ler); err == nil {
		t.Fatal("depois da janela o token antigo não pode valer")
	}
	agora = inicio
	k.Compat = 0
	if _, err := k.Ler(antigo, &c, Acesso, ler); err == nil {
		t.Fatal("janela 0 desliga a chave antiga")
	}
	// token vencido continua vencido na janela
	k.Compat = time.Hour
	vencido, _ := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.RegisteredClaims{Subject: "u", ExpiresAt: jwt.NewNumericDate(inicio.Add(-time.Minute))}).SignedString([]byte(segredo))
	if _, err := k.Ler(vencido, &c, Acesso, ler); err == nil {
		t.Fatal("token vencido aceito pela janela")
	}
}
