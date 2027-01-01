package emailconfig

import (
	"context"
	"errors"
	"testing"

	"nitrous/api/internal/platform/apperr"
)

// A senha guardada é segredo, não aparece na tela: soft hyphen, BOM ou espaço de largura zero podem fazer parte dela
// (apperr.TemQuebra). Quebra de linha continua recusada. O remetente segue com o conjunto largo (apperr.TemControle).
func TestValidarSenhaEUsuario(t *testing.T) {
	chegou := errors.New("chegou à rede")
	base := func() ConfigEmailInput {
		return ConfigEmailInput{Modo: "proprio", Host: "smtp.exemplo.test", Porta: 587, Seguranca: "starttls", Usuario: "loja",
			Senha: "se\u00adnha\ufeff\u200b", RemetenteEmail: "loja@nitrous.test", RemetenteNome: "Loja"}
	}
	s := &Service{}
	if _, err := s.validarCom(context.Background(), base(), func() error { return chegou }); !errors.Is(err, chegou) {
		t.Fatalf("senha com formatação invisível deveria passar no formulário: %v", err)
	}
	ruins := map[string]func(*ConfigEmailInput){
		"senha com quebra":   func(in *ConfigEmailInput) { in.Senha = "a\r\nb" },
		"usuário com quebra": func(in *ConfigEmailInput) { in.Usuario = "lo\nja" },
		"nome invisível":     func(in *ConfigEmailInput) { in.RemetenteNome = "Loja\u202eabc" },
	}
	for nome, mexe := range ruins {
		in := base()
		mexe(&in)
		_, err := s.validarCom(context.Background(), in, func() error { return chegou })
		var e *apperr.Error
		if !errors.As(err, &e) || e.Kind != apperr.KindInvalid {
			t.Errorf("%s: esperava inválido, veio %v", nome, err)
		}
	}
}
