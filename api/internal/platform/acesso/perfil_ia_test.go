package acesso

import (
	"context"
	"nitrous/api/internal/platform/authctx"
	"testing"
)

func TestAcessoPERM36(t *testing.T) {
	for _, nega := range []bool{true, false} {
		r := RegraIA{Tipo: "grupo", Modulos: []string{"vendas"}, Dias: 60}
		if nega {
			r.Negados = []string{"vendas"}
		}
		f := compilarIA([]RegraIA{r, {Tipo: "empresa", Modulos: []string{"vendas"}, Dias: 30}, {Tipo: "usuario", Modulos: []string{"financeiro"}}})
		if f.permite("vendas", false) == nega || f.permite("financeiro", false) || f.Dias != 30 {
			t.Fatal(f)
		}
	}
}
func TestIAPerfilCompat(t *testing.T) {
	ctx := context.Background()
	if PerfilIADe(ctx) != nil || MoldarParaIA(ctx) != ctx || ExigirFerramentaIA(ctx, IATipoFerramenta, "desconhecida") != nil {
		t.Fatal("compat alterado")
	}
	ctx = authctx.With(ctx, authctx.Principal{AcessoModos: map[string]string{"ia": "ativo"}, PerfilIA: compilarIA(nil)})
	if ExigirFerramentaIA(ctx, IATipoFerramenta, "desconhecida") == nil {
		t.Fatal("permitiu ferramenta desconhecida")
	}
}
