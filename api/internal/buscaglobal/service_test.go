package buscaglobal

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
)

// Um grupo lento, quebrado ou que estoura não derruba os outros; o recusado some sem rastro.
func TestGrupoRuimNaoDerrubaOsOutros(t *testing.T) {
	antes := grupos
	t.Cleanup(func() { grupos = antes })
	achado := []AchadoBuscaGlobal{{ID: uuid.New(), Titulo: "achado"}}
	falso := func(tipo string, f func(context.Context) ([]AchadoBuscaGlobal, error)) grupo {
		return grupo{tipo: tipo, perm: "cadastros.clientes.ver", modulo: acesso.IACadastros,
			buscar: func(_ *Service, ctx context.Context, _ consulta) ([]AchadoBuscaGlobal, error) { return f(ctx) }}
	}
	bom := func(context.Context) ([]AchadoBuscaGlobal, error) { return achado, nil }
	grupos = []grupo{
		falso(GrupoClientes, bom),
		falso(GrupoProdutos, func(ctx context.Context) ([]AchadoBuscaGlobal, error) { <-ctx.Done(); return nil, ctx.Err() }),
		falso(GrupoVendas, func(context.Context) ([]AchadoBuscaGlobal, error) { return nil, errors.New("quebrou") }),
		falso(GrupoCompras, func(context.Context) ([]AchadoBuscaGlobal, error) { panic("estourou") }),
		falso(GrupoPagar, func(context.Context) ([]AchadoBuscaGlobal, error) { return nil, apperr.SemPermissao() }),
		falso(GrupoNotas, bom),
		falso(GrupoFuncionarios, func(context.Context) ([]AchadoBuscaGlobal, error) { return nil, nil }),
	}
	ctx := authctx.With(context.Background(), authctx.Principal{Tipo: "usuario", Perms: []string{"*"}})
	out, err := (&Service{}).Buscar(ctx, "serra", nil)
	if err != nil {
		t.Fatal(err)
	}
	var tipos []string
	for _, g := range out.Grupos {
		tipos = append(tipos, g.Tipo)
	}
	if !slices.Equal(tipos, []string{GrupoClientes, GrupoNotas}) {
		t.Errorf("grupos: %v", tipos)
	}
	if !slices.Equal(out.Incompletos, []string{GrupoProdutos, GrupoVendas, GrupoCompras}) {
		t.Errorf("incompletos: %v", out.Incompletos)
	}
}

// Número ou código exato, começo, palavra, trecho e só então o parecido.
func TestEscolherOrdenaECortaEmCinco(t *testing.T) {
	c := func(titulo, codigo string) candidatoBusca {
		return candidatoBusca{achado: AchadoBuscaGlobal{ID: uuid.New(), Titulo: titulo}, codigos: []string{codigo}, nomes: []string{titulo}}
	}
	cs := []candidatoBusca{c("Sr. Parecido", "1"), c("Loja do Ipezinho", "2"), c("Tripe", "3"), c("Ipê Roxo", "4"), c("Qualquer", "ipe"), c("Outro parecido", "6")}
	cs = append(cs, cs[3]) // repetido sai
	var got []string
	for _, a := range escolher("ipe", cs) {
		got = append(got, a.Titulo)
	}
	if quer := []string{"Qualquer", "Ipê Roxo", "Loja do Ipezinho", "Tripe", "Sr. Parecido"}; !slices.Equal(got, quer) {
		t.Errorf("ordem: %v", got)
	}
	if n := numeroDe("#123"); n != 123 {
		t.Errorf("#123 = %d", n)
	}
	for _, q := range []string{"12a", "", "#", "1234567890123"} {
		if n := numeroDe(q); n != 0 {
			t.Errorf("numeroDe(%q) = %d", q, n)
		}
	}
}
