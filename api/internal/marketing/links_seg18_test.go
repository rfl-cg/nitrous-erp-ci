package marketing

import (
	"encoding/base64"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/segredo"
)

// legadoLink monta o link como era antes da SEG-18: o mesmo formato, assinado direto com o segredo.
func legadoLink(s *Service, l linkEmail) string {
	dados, _ := json.Marshal(l)
	return base64.RawURLEncoding.EncodeToString(append(dados, assinaturaCom([]byte(s.segredo), dados)...))
}

func TestLinksSeg18(t *testing.T) {
	const seg = "segredo-de-teste-com-mais-de-32-caracteres"
	s := New(nil, nil, seg, "https://app.nitrous.test")
	emp, cli := uuid.New(), uuid.New()
	l := linkEmail{Empresa: emp, Cliente: cli, EmailHash: s.hashEmail(emp, "a@nitrous.test"), Expira: time.Now().Add(time.Hour).Unix(), Descadastro: true}

	if _, err := s.abrirLink(s.assinarLink(l), true, true); err != nil {
		t.Fatalf("link novo: %v", err)
	}
	// link já enviado (chave antiga, hash de e-mail antigo)
	antigo := l
	antigo.EmailHash = hashEmailCom([]byte(seg), emp, "a@nitrous.test")
	got, err := s.abrirLink(legadoLink(s, antigo), true, true)
	if err != nil || !s.emailConfere(got.EmailHash, emp, "a@nitrous.test", false) {
		t.Fatalf("link antigo na janela deveria abrir e o e-mail conferir: %v", err)
	}
	if s.emailConfere(got.EmailHash, emp, "b@nitrous.test", false) {
		t.Fatal("e-mail diferente não pode conferir")
	}
	// de outro tipo (consentimento x descadastro) segue recusado
	if _, err := s.abrirLink(s.assinarLink(l), false, false); err == nil {
		t.Fatal("link de descadastro não abre na rota de consentimento")
	}
	// de outra finalidade (subchave de outro rótulo) não abre
	dados, _ := json.Marshal(l)
	outra, _ := segredo.Subchave([]byte(seg), "nitrous-pacote-contador")
	if _, err := s.abrirLink(base64.RawURLEncoding.EncodeToString(append(dados, assinaturaCom(outra, dados)...)), true, true); err == nil {
		t.Fatal("assinatura de outra finalidade não pode abrir o link")
	}
	// depois da janela, só a subchave
	s.AssinaturaLegada(false)
	if _, err := s.abrirLink(legadoLink(s, antigo), true, true); err != nil {
		t.Fatalf("descadastro antigo abre mesmo com a janela desligada (LGPD): %v", err)
	}
	if !s.emailConfere(antigo.EmailHash, emp, "a@nitrous.test", true) || s.emailConfere(antigo.EmailHash, emp, "a@nitrous.test", false) {
		t.Fatal("o hash antigo do e-mail vale só no descadastro com a janela desligada")
	}
	consentimento := antigo
	consentimento.Descadastro = false
	if _, err := s.abrirLink(legadoLink(s, consentimento), false, false); err == nil {
		t.Fatal("fora da janela o link de consentimento antigo não abre")
	}
	if _, err := s.abrirLink(s.assinarLink(l), true, true); err != nil {
		t.Fatalf("link novo segue abrindo: %v", err)
	}
}
