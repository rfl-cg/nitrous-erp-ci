package aprovacaomcp

import (
	"testing"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/authctx"
)

// PERM-30 (§23.2): a re-execução mantém as permissões do aprovador, mas o limite e o escopo contam contra quem pediu.
func TestComBeneficiario(t *testing.T) {
	gerente, vendedor := uuid.New(), uuid.New()
	px := authctx.Principal{Tipo: "usuario", UserID: gerente, Perms: []string{"*"}}
	if px.Beneficiado() != gerente {
		t.Fatal("sem beneficiário vale a própria pessoa")
	}
	r := comBeneficiario(px, &vendedor)
	if r.Beneficiado() != vendedor || r.DonoID() != gerente || r.UserID != gerente || len(r.Perms) != 1 {
		t.Fatalf("limite do vendedor, permissões do gerente: %+v", r)
	}
	if semSolicitante := comBeneficiario(r, nil); semSolicitante.Beneficiado() != gerente {
		t.Fatal("pedido sem solicitante gravado não herda beneficiário nenhum")
	}
}
