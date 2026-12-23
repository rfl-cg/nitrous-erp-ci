package contabilidade

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"nitrous/api/internal/platform/perms"
)

// TEST-121: o que cada escopo do vínculo libera para o contador, e o CST de PIS/COFINS da compra no arquivo.

func TestPermissoesDeEscopo(t *testing.T) {
	casos := []struct {
		nome    string
		escopos []string
		quer    []string
	}{
		{"lista vazia", nil, nil},
		{"lista vazia explícita", []string{}, nil},
		{"notas", []string{EscNotas},
			[]string{EscNotas, "fiscal.notas.ver", "fiscal.compras.ver", "fiscal.nfse.ver", "relatorios.fiscal.ver", "fiscal.pacote_contador.ver"}},
		{"financeiro", []string{EscFinanceiro},
			[]string{EscFinanceiro, "financeiro.pagar.ver", "financeiro.receber.ver", "financeiro.relatorios.ver", "relatorios.financeiro.ver"}},
		{"estoque", []string{EscEstoque},
			[]string{EscEstoque, "estoque.movimentacoes.ver", "itens.produtos.ver", "relatorios.estoque.ver"}},
		{"cadastros", []string{EscCadastros}, []string{EscCadastros, "cadastros.clientes.ver", "cadastros.fornecedores.ver"}},
		{"arquivos", []string{EscArquivos}, []string{EscArquivos, "fiscal.pacote_contador", "fiscal.pacote_contador.ver"}},
		// fechar o período e as pendências não abrem nenhuma permissão dos outros módulos: valem só pelo próprio escopo
		{"período", []string{EscPeriodo}, []string{EscPeriodo}},
		{"pendências", []string{EscPendencias}, []string{EscPendencias}},
		// escopo desconhecido é repassado como veio e não libera nada
		{"desconhecido", []string{"contab.inexistente"}, []string{"contab.inexistente"}},
		{"desconhecido e conhecido", []string{"x.y", EscCadastros}, []string{"x.y", EscCadastros, "cadastros.clientes.ver", "cadastros.fornecedores.ver"}},
		{"texto vazio", []string{""}, []string{""}},
		// repetido repete: quem consome só confere se a permissão está na lista
		{"repetido", []string{EscEstoque, EscEstoque},
			[]string{EscEstoque, "estoque.movimentacoes.ver", "itens.produtos.ver", "relatorios.estoque.ver", EscEstoque, "estoque.movimentacoes.ver", "itens.produtos.ver", "relatorios.estoque.ver"}},
		{"ordem do vínculo", []string{EscCadastros, EscNotas},
			[]string{EscCadastros, "cadastros.clientes.ver", "cadastros.fornecedores.ver", EscNotas, "fiscal.notas.ver", "fiscal.compras.ver", "fiscal.nfse.ver", "relatorios.fiscal.ver", "fiscal.pacote_contador.ver"}},
	}
	for _, c := range casos {
		got := permissoesDe(c.escopos)
		if len(got) == 0 && len(c.quer) == 0 {
			continue
		}
		if !reflect.DeepEqual(got, c.quer) {
			t.Errorf("%s: permissoesDe(%v) =\n  %v\nquer\n  %v", c.nome, c.escopos, got, c.quer)
		}
	}
}

// O contador só lê: das permissões que os escopos abrem nos outros módulos, a única que não termina em «.ver» é
// «fiscal.pacote_contador» (gerar, baixar e enviar o pacote), que só o escopo «Gerar arquivos» (uma ação, que a empresa aprova) libera.
func TestPermissoesDeEscopoSoLeitura(t *testing.T) {
	var todos []string
	for _, e := range Escopos {
		todos = append(todos, e.Chave)
	}
	conhecidas := map[string]bool{}
	for _, m := range perms.Catalogo {
		for _, p := range m.Itens {
			conhecidas[p.Chave] = true
		}
	}
	for _, e := range Escopos {
		for _, p := range permissoesDe([]string{e.Chave}) {
			if strings.HasPrefix(p, "contab.") {
				if p != e.Chave {
					t.Errorf("escopo %s liberou outro escopo %s", e.Chave, p)
				}
				continue
			}
			if !conhecidas[p] {
				t.Errorf("escopo %s libera %q, que não existe no catálogo de permissões", e.Chave, p)
			}
			if !strings.HasSuffix(p, ".ver") && !(p == "fiscal.pacote_contador" && e.Chave == EscArquivos) {
				t.Errorf("escopo %s libera %q, que não é de leitura", e.Chave, p)
			}
		}
	}
	// com todos os escopos, nenhuma permissão de escrita dos módulos aparece
	for _, p := range permissoesDe(todos) {
		for _, w := range []string{".criar", ".editar", ".excluir", ".emitir", ".cancelar", ".baixar", ".importar", ".exportar"} {
			if strings.HasSuffix(p, w) {
				t.Errorf("com todos os escopos, o contador recebeu a permissão de escrita %q", p)
			}
		}
	}
	// só «Gerar arquivos» libera a permissão sem «.ver»
	for _, e := range todos {
		tem := slices.Contains(permissoesDe([]string{e}), "fiscal.pacote_contador")
		if tem != (e == EscArquivos) {
			t.Errorf("escopo %s: libera fiscal.pacote_contador = %v", e, tem)
		}
	}
}

func TestEscopoValido(t *testing.T) {
	for _, e := range Escopos {
		if !escopoValido(e.Chave) {
			t.Errorf("escopoValido(%q) = false para um escopo da lista", e.Chave)
		}
	}
	for _, e := range []string{"", "contab", "contab.notas", "CONTAB.NOTAS.VER", " contab.notas.ver", "fiscal.notas.ver"} {
		if escopoValido(e) {
			t.Errorf("escopoValido(%q) = true, esperava recusar", e)
		}
	}
	// o convite já nasce com os escopos de leitura e o de gerar arquivos; fechar o período e pendências ficam desligados
	padrao := map[string]bool{EscNotas: true, EscFinanceiro: true, EscEstoque: true, EscCadastros: true, EscArquivos: true}
	for _, e := range Escopos {
		if e.Padrao != padrao[e.Chave] {
			t.Errorf("escopo %s: Padrao = %v, quer %v", e.Chave, e.Padrao, padrao[e.Chave])
		}
	}
}

func TestCSTCompra(t *testing.T) {
	casos := map[string]string{
		"04": "70", "05": "70", "06": "73", "07": "71", "08": "74", "09": "72",
		"01": "98", "02": "98", "03": "98", "49": "98", "50": "98", "99": "98",
		"": "98", "4": "98", " 04": "98", "004": "98", "abc": "98",
	}
	for forn, quer := range casos {
		if got := cstCompra(forn); got != quer {
			t.Errorf("cstCompra(%q) = %q, quer %q", forn, got, quer)
		}
	}
}
