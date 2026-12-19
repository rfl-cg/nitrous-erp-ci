package mail

import (
	"encoding/base64"
	"testing"

	"nitrous/api/internal/platform/config"
	"nitrous/api/internal/platform/segredo"
)

func TestDescadastroSeg18(t *testing.T) {
	const seg = "segredo-de-teste-com-mais-de-32-caracteres"
	_, s := NovaPlataforma(config.Config{PublicURL: "https://api.nitrous.test", JWTSecret: seg, AssinaturaLegada: false}, nil)
	hash := hashEndereco("a@nitrous.test")

	novo := base64.RawURLEncoding.EncodeToString(append(hash[:], s.assinar(hash[:])...))
	if h, err := s.hashDescadastro(novo); err != nil || h != hash {
		t.Fatalf("link novo: %v", err)
	}
	antigo := base64.RawURLEncoding.EncodeToString(append(hash[:], assinarDescadastro([]byte(seg), hash[:])...))
	if h, err := s.hashDescadastro(antigo); err != nil || h != hash {
		t.Fatalf("descadastro já enviado deveria valer na janela: %v", err)
	}
	outra, _ := segredo.Subchave([]byte(seg), "nitrous-marketing")
	if _, err := s.hashDescadastro(base64.RawURLEncoding.EncodeToString(append(hash[:], assinarDescadastro(outra, hash[:])...))); err == nil {
		t.Fatal("assinatura de outra finalidade não pode descadastrar")
	}
	s.chaveDescadastro.AceitarLegado(false)
	if _, err := s.hashDescadastro(antigo); err != nil {
		t.Fatalf("o descadastro antigo vale mesmo com a janela desligada (LGPD): %v", err)
	}
	if _, err := s.hashDescadastro(novo); err != nil {
		t.Fatalf("link novo segue valendo: %v", err)
	}
}
