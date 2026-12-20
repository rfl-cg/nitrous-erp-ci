package acesso

import (
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// PERM-24 e PERM-29: a avaliação sem efeito troca o estado de um grupo e compara pela mesma álgebra das camadas.
func TestAcessoPERM24Diferenciar(t *testing.T) {
	catalogo22(t)
	vend := grupo22("Vendedor", TipoPapel, true, []string{"vendas.*"}, nil)
	cam := Camadas{Grupos: []GrupoCamada{vend}}
	modos := map[string]string{"vendas": "ativo", "financeiro": "ativo", "cadastros": "ativo", "config": "ativo"}

	novo := map[uuid.UUID]EstadoGrupo{vend.ID: {ID: vend.ID, Nome: "Vendedor", Tipo: TipoPapel, Permissoes: []string{"vendas.vendas.ver", "financeiro.pagar.ver"}, Negadas: nil}}
	d := Diferenciar(CompilarCamadas(cam), CompilarCamadas(cam.ComEstados(novo)), modos)
	if !slices.Equal(d.Ganha, []string{"financeiro.pagar.ver"}) {
		t.Fatalf("ganha = %v", d.Ganha)
	}
	if !slices.Equal(d.Perde, []string{"vendas.orcamentos.ver", "vendas.vendas.criar", "vendas.vendas.excluir"}) {
		t.Fatalf("perde = %v", d.Perde)
	}
	if !cam.TemGrupo(novo) || (Camadas{}).TemGrupo(novo) {
		t.Fatal("TemGrupo")
	}
	// grupo fora do mapa não muda, e o resultado é idêntico (nada a diferenciar)
	if d := Diferenciar(CompilarCamadas(cam), CompilarCamadas(cam.ComEstados(nil)), modos); !d.Vazia() {
		t.Fatalf("sem estados nada muda: %+v", d)
	}
	// nos módulos em compat a regra em vigor é a do grupo principal: o rascunho também a muda
	compat := map[string]string{}
	d = Diferenciar(CompilarCamadas(cam), CompilarCamadas(cam.ComEstados(novo)), compat)
	if !slices.Contains(d.Perde, "vendas.vendas.excluir") {
		t.Fatalf("compat: perde = %v", d.Perde)
	}
}

func TestAcessoPERM29TextoVeredito(t *testing.T) {
	catalogo22(t)
	rest := grupo22("Sem excluir", TipoRestricao, false, nil, []string{"vendas.vendas.excluir"})
	e := CompilarCamadas(Camadas{Grupos: []GrupoCamada{grupo22("Vendedor", TipoPapel, true, []string{"vendas.*"}, nil), rest}})
	got := TextoVeredito("vendas.vendas.excluir", e.Decidir("vendas.vendas.excluir"))
	if want := "grupo de restrição «Sem excluir»"; !contem(got, want) {
		t.Fatalf("texto = %q", got)
	}
	if got := TextoVeredito("financeiro.pagar.ver", e.Decidir("financeiro.pagar.ver")); !contem(got, "nenhum grupo") {
		t.Fatalf("texto = %q", got)
	}
}

func contem(s, sub string) bool { return strings.Contains(s, sub) }
