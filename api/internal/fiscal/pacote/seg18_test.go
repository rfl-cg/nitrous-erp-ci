package pacote

import (
	"encoding/base64"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/segredo"
)

func TestTokenPacoteSeg18(t *testing.T) {
	const seg = "segredo-de-teste-com-mais-de-32-caracteres"
	s := New(nil, nil, nil, seg, "https://api.nitrous.test")
	tenant, id := uuid.New(), uuid.New()
	exp := time.Now().Add(time.Hour)

	if _, _, v, err := s.conferirToken(s.assinar(tenant, id, exp, 3)); err != nil || v != 3 {
		t.Fatalf("token novo: %v", err)
	}
	payload := fmt.Sprintf("%s.%s.%d.%d", tenant, id, exp.Unix(), 3)
	antigo := base64.RawURLEncoding.EncodeToString([]byte(payload)) + "." + macCom([]byte("pacote-contador:"+seg), payload)
	if _, _, _, err := s.conferirToken(antigo); err != nil {
		t.Fatalf("link já enviado deveria abrir na janela: %v", err)
	}
	outra, _ := segredo.Subchave([]byte(seg), "nitrous-descadastro")
	cruzado := base64.RawURLEncoding.EncodeToString([]byte(payload)) + "." + macCom(outra, payload)
	if _, _, _, err := s.conferirToken(cruzado); err == nil {
		t.Fatal("assinatura de outra finalidade não pode abrir o pacote")
	}
	s.AssinaturaLegada(false)
	if _, _, _, err := s.conferirToken(antigo); err == nil {
		t.Fatal("fora da janela o link antigo não abre")
	}
	if _, _, _, err := s.conferirToken(s.assinar(tenant, id, exp, 3)); err != nil {
		t.Fatalf("token novo segue abrindo: %v", err)
	}
}
