package avisos

import (
	"strings"
	"testing"

	"nitrous/api/internal/platform/authctx"
)

func TestAssunto(t *testing.T) {
	casos := []struct {
		tipo string
		n    int
		want string
	}{
		{TipoPagar, 1, "Nitrous — contas a pagar vencendo (1)"},
		{TipoPagar, 12, "Nitrous — contas a pagar vencendo (12)"},
		{TipoReceber, 3, "Nitrous — contas a receber vencendo (3)"},
		{TipoEstoque, 2, "Nitrous — estoque abaixo do mínimo (2)"},
		{TipoCertificado, 1, "Nitrous — certificado digital vencendo (1)"},
	}
	for _, c := range casos {
		if got := assunto(c.tipo, c.n); got != c.want {
			t.Errorf("assunto(%q,%d)=%q, esperava %q", c.tipo, c.n, got, c.want)
		}
	}
	// tipo desconhecido não pode derrubar o envio
	if got := assunto("x", 1); !strings.HasSuffix(got, "(1)") {
		t.Errorf("assunto desconhecido=%q", got)
	}
}

func TestCorpo(t *testing.T) {
	rodape := "Configurações › Avisos por e-mail."
	casos := []struct {
		tipo   string
		dias   int
		linhas []string
		intro  string
	}{
		{TipoPagar, 7, []string{"A", "B"}, "Contas a pagar com vencimento nos próximos 7 dias:"},
		{TipoReceber, 1, []string{"A"}, "Contas a receber com vencimento no próximo dia:"},
		{TipoReceber, 0, []string{"A"}, "Contas a receber com vencimento nos próximos 0 dias:"},
		{TipoCertificado, 1, []string{"A"}, "Certificados A1 que vencem no próximo dia:"},
		{TipoCertificado, 2, []string{"A"}, "Certificados A1 que vencem nos próximos 2 dias:"},
		{TipoEstoque, 0, []string{"A"}, "Itens com saldo abaixo do mínimo:"},
		{TipoCertificado, 30, []string{"A"}, "Certificados A1 que vencem nos próximos 30 dias:"},
		{TipoPagar, 7, nil, "Contas a pagar com vencimento nos próximos 7 dias:"},
	}
	for _, c := range casos {
		got := corpo(c.tipo, c.dias, c.linhas)
		if !strings.HasPrefix(got, c.intro+"\n\n") {
			t.Errorf("corpo(%q) começa com %q", c.tipo, got)
		}
		if !strings.Contains(got, rodape) {
			t.Errorf("corpo(%q) sem rodapé", c.tipo)
		}
		for _, l := range c.linhas {
			if !strings.Contains(got, "\n"+l+"\n") {
				t.Errorf("corpo(%q) sem a linha %q", c.tipo, l)
			}
		}
	}
	// muitas linhas: todas entram, uma por linha
	muitas := make([]string, 500)
	for i := range muitas {
		muitas[i] = "item"
	}
	if got := corpo(TipoEstoque, 0, muitas); strings.Count(got, "\nitem") != 500 {
		t.Errorf("corpo com 500 linhas perdeu linhas")
	}
}

func TestPodeReceber(t *testing.T) {
	casos := []struct {
		nome string
		ps   []string
		tipo string
		want bool
	}{
		{"lista vazia pagar", nil, TipoPagar, false},
		{"lista vazia receber", []string{}, TipoReceber, false},
		{"lista vazia estoque", nil, TipoEstoque, false},
		{"lista vazia certificado", nil, TipoCertificado, false},
		{"pagar com permissão", []string{"financeiro.pagar.ver"}, TipoPagar, true},
		{"pagar com a de receber", []string{"financeiro.receber.ver"}, TipoPagar, false},
		{"receber com permissão", []string{"financeiro.receber.ver"}, TipoReceber, true},
		{"estoque por produtos", []string{"itens.produtos.ver"}, TipoEstoque, true},
		{"estoque por movimentações", []string{"estoque.movimentacoes.ver"}, TipoEstoque, true},
		{"estoque sem nenhuma", []string{"financeiro.pagar.ver"}, TipoEstoque, false},
		{"certificado", []string{"fiscal.certificado.ver"}, TipoCertificado, true},
		{"coringa total", []string{"*"}, TipoCertificado, true},
		{"coringa de módulo", []string{"financeiro.*"}, TipoReceber, true},
		{"coringa de outro módulo", []string{"fiscal.*"}, TipoReceber, false},
		{"tipo desconhecido mesmo com coringa", []string{"*"}, "x", false},
		{"tipo vazio", []string{"*"}, "", false},
	}
	for _, c := range casos {
		if got := principalPodeReceber(authctx.Principal{Perms: c.ps}, c.tipo); got != c.want {
			t.Errorf("%s: principalPodeReceber=%v", c.nome, got)
		}
	}
}
