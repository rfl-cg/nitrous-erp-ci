package iam

import (
	"context"
	"testing"

	"github.com/google/uuid"
)

func TestCadastroSemCupom(t *testing.T) {
	c := (&Service{}).Cupons()
	b, err := c.Conferir(context.Background(), "", "essencial", "mensal", "")
	if err != nil || b.ID != uuid.Nil || b.Tipo != "" {
		t.Fatalf("sem código: %+v %v", b, err)
	}
	if b, err = c.Resgatar(context.Background(), nil, "", "essencial", "mensal", ""); err != nil || b.ID != uuid.Nil {
		t.Fatalf("sem código no resgate: %+v %v", b, err)
	}
	if _, err = c.Conferir(context.Background(), "QUALQUER", "essencial", "mensal", ""); err == nil {
		t.Fatal("código aceito sem o pacote de cupons")
	}
	if _, err = c.Resgatar(context.Background(), nil, "QUALQUER", "essencial", "mensal", ""); err == nil {
		t.Fatal("código resgatado sem o pacote de cupons")
	}
}
