package rotuloslog

import (
	"go/types"
	"os"
	"regexp"
	"slices"
	"testing"
)

// O histórico do produto e do serviço mostra o rótulo de `ACOES_EVENTOS_ITEM` (pages/itens/item-ficha-dados.tsx): toda ação que o
// código grava nessas entidades, inclusive a montada em variável, precisa estar no mapa.
func TestHistoricoDoItemTemRotuloParaTodaAcao(t *testing.T) {
	b, err := os.ReadFile("../../../../apps/web/src/pages/itens/item-ficha-dados.tsx")
	if err != nil {
		t.Fatal(err)
	}
	mapa := regexp.MustCompile(`(?s)ACOES_EVENTOS_ITEM[^{]*\{(.*?)\n\};`).FindSubmatch(b)
	if mapa == nil {
		t.Fatal("mapa ACOES_EVENTOS_ITEM não encontrado")
	}
	rotuladas := map[string]bool{}
	for _, m := range regexp.MustCompile(`(?m)^\s*"?([a-z0-9_:]+)"?:\s`).FindAllSubmatch(mapa[1], -1) {
		rotuladas[string(m[1])] = true
	}
	// chamadas em que a entidade é uma variável que nunca é produto nem serviço
	foraDoItem := []string{"iam/minha_senha_service.go", "platform/acesso/consumo/consumo.go"}
	achadas := 0
	for _, p := range lerCodigo(t) {
		for _, c := range p.chamada {
			if slices.Contains(foraDoItem, c.arquivo) {
				continue
			}
			entidades, _ := valores(p, c.corpo, c.entidade, 0)
			entidades = uniao(entidades, entidadesDe[types.ExprString(c.entidade)])
			if !slices.Contains(entidades, "produto") && !slices.Contains(entidades, "servico") {
				continue
			}
			acoes, _ := valores(p, c.corpo, c.acao, 0)
			for _, declaradas := range []map[string][]string{acoesDe, prefixados} {
				acoes = uniao(acoes, declaradas[c.arquivo+"|"+types.ExprString(c.acao)])
			}
			for _, a := range acoes {
				achadas++
				if !rotuladas[a] {
					t.Errorf("ação %q (%s) sem rótulo em ACOES_EVENTOS_ITEM", a, c.arquivo)
				}
			}
		}
	}
	if achadas < 20 {
		t.Fatalf("o teste achou só %d ações de item: o padrão do código mudou", achadas)
	}
}
