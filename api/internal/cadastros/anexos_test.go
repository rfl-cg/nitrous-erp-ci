package cadastros

import (
	"strings"
	"testing"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/perms"
)

// TEST-102: a entidade do anexo vem da URL. Ela só vira permissão (permEntidade) e nome de tabela (tabelaEntidade) passando por
// um conjunto fechado; texto inventado dá erro antes de chegar ao SQL.

// permEsperada: a tabela inteira (entidade × ação), escrita à mão a partir do catálogo de permissões.
var permEsperada = []struct{ entidade, ver, editar string }{
	{"cliente", "cadastros.clientes.ver", "cadastros.clientes.editar"},
	{"fornecedor", "cadastros.fornecedores.ver", "cadastros.fornecedores.editar"},
	{"transportadora", "cadastros.transportadoras.ver", "cadastros.transportadoras.editar"},
	{"funcionario", "cadastros.funcionarios.ver", "cadastros.funcionarios.editar"},
	{"produto", "itens.produtos.ver", "itens.produtos.editar"},
	{"servico", "itens.servicos.ver", "itens.servicos.editar"},
	{"pedido", "vendas.vendas.ver|vendas.orcamentos.ver", "vendas.vendas.editar|vendas.orcamentos.editar"},
	{"compra", "estoque.compras.ver", "estoque.compras.editar"},
	{"lancamento", "financeiro.pagar.ver|financeiro.receber.ver", "financeiro.pagar.editar|financeiro.receber.editar"},
}

// entidadesHostis: nada disto é uma entidade; tudo tem de dar erro, inclusive variações de caixa, espaço e o sufixo «:foto»
// (que os chamadores tiram antes de perguntar pela permissão).
var entidadesHostis = []string{
	"", " ", "pessoas; DROP", "pessoas", "pessoa", "pessoas; DROP TABLE pessoas;--", "' OR 1=1 --", "tenant_config", "users", "usuarios",
	"Cliente", "CLIENTE", " cliente", "cliente ", "cliente:foto", "produto:foto", "clientes", "cliente\x00", "cliente\n", "cliente|produto",
	"../cliente", "cliente.ver", "itens", "pedidos", "lancamentos", "compras", "funcionarios", "*", "%",
}

func TestPermEntidadeTabelaInteira(t *testing.T) {
	for _, c := range permEsperada {
		for _, a := range []struct{ acao, want string }{{"ver", c.ver}, {"editar", c.editar}} {
			t.Run(c.entidade+"/"+a.acao, func(t *testing.T) {
				got, err := permEntidade(c.entidade, a.acao)
				if err != nil {
					t.Fatalf("erro inesperado: %v", err)
				}
				if got != a.want {
					t.Errorf("permEntidade(%q, %q) = %q, quer %q", c.entidade, a.acao, got, a.want)
				}
			})
		}
	}
}

// Toda permissão devolvida (cada alternativa de «a|b») existe no catálogo: um erro de digitação aqui negaria o anexo a todos
// ou, pior, deixaria a rota atrás de uma permissão que ninguém consegue conceder.
func TestPermEntidadeSoDevolvePermissaoDoCatalogo(t *testing.T) {
	catalogo := map[string]bool{}
	for _, m := range perms.Catalogo {
		for _, p := range m.Itens {
			catalogo[p.Chave] = true
		}
	}
	for _, c := range permEsperada {
		for _, acao := range []string{"ver", "editar"} {
			got, err := permEntidade(c.entidade, acao)
			if err != nil {
				t.Fatalf("%s/%s: %v", c.entidade, acao, err)
			}
			for _, alt := range strings.Split(got, "|") {
				if !catalogo[alt] {
					t.Errorf("%s/%s devolve %q, que não está em perms.Catalogo", c.entidade, acao, alt)
				}
			}
		}
	}
}

// Para pedido e lançamento qualquer ação que não seja «ver» cai nas permissões de edição (a escrita não pode ficar mais frouxa que a leitura).
func TestPermEntidadeAcaoQueNaoEVerExigeEdicao(t *testing.T) {
	for entidade, want := range map[string]string{
		"pedido":     "vendas.vendas.editar|vendas.orcamentos.editar",
		"lancamento": "financeiro.pagar.editar|financeiro.receber.editar",
	} {
		for _, acao := range []string{"editar", "criar", "excluir", "", "VER", "ver "} {
			if got, err := permEntidade(entidade, acao); err != nil || got != want {
				t.Errorf("permEntidade(%q, %q) = %q, %v; quer %q", entidade, acao, got, err, want)
			}
		}
	}
}

func TestPermEntidadeDesconhecidaDaErroNuncaPermissaoPadrao(t *testing.T) {
	for _, e := range entidadesHostis {
		for _, acao := range []string{"ver", "editar", ""} {
			got, err := permEntidade(e, acao)
			if err == nil {
				t.Errorf("permEntidade(%q, %q) = %q sem erro; entidade desconhecida tem de dar erro", e, acao, got)
				continue
			}
			if got != "" {
				t.Errorf("permEntidade(%q, %q) devolveu permissão %q junto do erro", e, acao, got)
			}
			ae, ok := apperr.As(err)
			if !ok || ae.Kind != apperr.KindInvalid || ae.Msg != "Entidade inválida para anexos." {
				t.Errorf("permEntidade(%q, %q): erro = %v, quer entrada inválida «Entidade inválida para anexos.»", e, acao, err)
			}
		}
	}
}

func TestTabelaEntidadeConjuntoFechado(t *testing.T) {
	fechado := map[string]bool{"pessoas": true, "funcionarios": true, "itens": true, "pedidos": true, "lancamentos": true, "compras": true}
	esperada := map[string]string{
		"cliente": "pessoas", "fornecedor": "pessoas", "transportadora": "pessoas",
		"funcionario": "funcionarios", "produto": "itens", "servico": "itens",
		"pedido": "pedidos", "lancamento": "lancamentos", "compra": "compras",
	}
	if len(esperada) != len(permEsperada) {
		t.Fatalf("a tabela de tabelas (%d) tem de cobrir as mesmas entidades da de permissões (%d)", len(esperada), len(permEsperada))
	}
	for _, c := range permEsperada {
		want, ok := esperada[c.entidade]
		if !ok {
			t.Fatalf("entidade %q sem tabela esperada", c.entidade)
		}
		if got := tabelaEntidade(c.entidade); got != want {
			t.Errorf("tabelaEntidade(%q) = %q, quer %q", c.entidade, got, want)
		}
	}
	// Qualquer texto, hostil ou não, sai num nome do conjunto fechado: a entrada nunca é concatenada ao SQL.
	for _, e := range entidadesHostis {
		got := tabelaEntidade(e)
		if !fechado[got] {
			t.Errorf("tabelaEntidade(%q) = %q, fora do conjunto fechado", e, got)
		}
		if got != "pessoas" {
			t.Errorf("tabelaEntidade(%q) = %q; o que não é entidade conhecida cai em «pessoas»", e, got)
		}
	}
}

// A entidade rejeitada por permEntidade nunca chega à tabela: quem aceita a entidade (e só ela) usa o nome do conjunto fechado.
func TestEntidadeAceitaPelaPermissaoTemTabelaDoConjunto(t *testing.T) {
	for _, e := range entidadesHostis {
		if _, err := permEntidade(e, "ver"); err == nil {
			t.Errorf("%q passou na permissão", e)
		}
	}
	for _, c := range permEsperada {
		if tab := tabelaEntidade(c.entidade); tab == "" || strings.ContainsAny(tab, " ;'\"-") {
			t.Errorf("tabela suspeita %q para %q", tab, c.entidade)
		}
	}
}
