package itens

import (
	"context"
	"testing"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/perms"
)

// SEG-47: gerar um código de item gasta um número da sequência da empresa; exige criar ou editar produto ou serviço, e só «ver» não basta.
func TestGerarCodigoExigeCriarOuEditarItem(t *testing.T) {
	comPerms := func(p []string) context.Context {
		return authctx.With(context.Background(), authctx.Principal{Perms: p})
	}
	// Recusadas: o Service vem sem banco, então a conferência tem de vir antes de qualquer consulta (se vier depois, o teste quebra no s.db).
	for nome, p := range map[string][]string{
		"só vê produtos":            {"itens.produtos.ver"},
		"só vê produtos e serviços": {"itens.produtos.ver", "itens.servicos.ver"},
		"exclui produtos":           {"itens.produtos.ver", "itens.produtos.excluir"},
		"sem nenhuma":               nil,
	} {
		t.Run("recusa "+nome, func(t *testing.T) {
			var s Service
			_, err := s.GerarCodigo(comPerms(p), "interno")
			if e, ok := apperr.As(err); !ok || e.Kind != apperr.KindForbidden {
				t.Fatalf("esperava 403 (proibido), veio %v", err)
			}
		})
	}
	// Aceitas: a mesma permissão que o GerarCodigo confere (sem chegar ao banco, que o teste não tem).
	for _, p := range []string{"itens.produtos.criar", "itens.produtos.editar", "itens.servicos.criar", "itens.servicos.editar"} {
		t.Run("aceita "+p, func(t *testing.T) {
			if err := perms.Require(comPerms([]string{p}), PermGerarCodigo()); err != nil {
				t.Fatalf("%s deveria bastar para gerar código: %v", p, err)
			}
		})
	}
}
