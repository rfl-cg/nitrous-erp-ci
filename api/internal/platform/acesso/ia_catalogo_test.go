package acesso

import (
	"context"
	"strings"
	"testing"

	"nitrous/api/internal/platform/authctx"
)

// PERM-35: o registro comum da IA. A varredura das ferramentas reais mora em mcpserver (TestIAFerramentasDeclaradas); aqui estão os casos
// plantados que provam que metadado ausente falha.
func TestProblemasIAReprovaMetadadoAusente(t *testing.T) {
	const tipo = TipoIA("teste_p35")
	antes := Catalogo()
	DefinirCatalogo([]Modulo{{Nome: "Vendas", Acoes: []AcaoInfo{NovaAcao("vendas.vendas.ver", "Ver vendas", "Vendas")}}})
	defer DefinirCatalogo(antes)
	RegistrarIA(EntradaIA{Tipo: tipo, Nome: "ok", Modulo: IAVendas, Acao: "vendas.vendas.ver"})
	RegistrarIA(EntradaIA{Tipo: tipo, Nome: "livre", Modulo: IASistema, Acao: AcaoSemPermissao})
	RegistrarIA(EntradaIA{Tipo: tipo, Nome: "alternativas", Modulo: IAVendas, Acao: "vendas.vendas.ver|vendas.vendas.ver&*"})
	if ps := ProblemasIA(tipo); len(ps) != 0 {
		t.Fatalf("o que está declarado não deve reprovar: %v", ps)
	}
	RegistrarIA(EntradaIA{Tipo: tipo, Nome: "sem_modulo", Acao: "vendas.vendas.ver"})
	RegistrarIA(EntradaIA{Tipo: tipo, Nome: "modulo_inventado", Modulo: ModuloIA("inventado"), Acao: "vendas.vendas.ver"})
	RegistrarIA(EntradaIA{Tipo: tipo, Nome: "sem_acao", Modulo: IAVendas})
	RegistrarIA(EntradaIA{Tipo: tipo, Nome: "acao_fora_do_catalogo", Modulo: IAVendas, Acao: "vendas.nada.fazer"})
	ps := strings.Join(ProblemasIA(tipo), "\n")
	for _, esperado := range []string{"sem_modulo: módulo", "modulo_inventado: módulo", "sem_acao: ação ausente", "acao_fora_do_catalogo: a ação"} {
		if !strings.Contains(ps, esperado) {
			t.Errorf("faltou reprovar %q em:\n%s", esperado, ps)
		}
	}
	if strings.Contains(ps, "teste_p35 ok") || strings.Contains(ps, "livre") {
		t.Errorf("reprovou o que está certo:\n%s", ps)
	}
}

func TestCatalogoIAModulosEPseudoAcoes(t *testing.T) {
	mods := ModulosIA()
	if len(mods) != 12 {
		t.Fatalf("o catálogo tem 12 módulos de IA (§23.8), tem %d", len(mods))
	}
	for _, m := range mods {
		if !m.Chave.Valido() || m.Nome == "" || m.Fixo != (m.Chave == IANucleo) {
			t.Errorf("módulo mal declarado: %+v", m)
		}
	}
	if ModuloIA("inventado").Valido() {
		t.Error("módulo inventado não vale")
	}
	if a := (EntradaIA{Tipo: IATipoFerramenta, Nome: "buscar_clientes", Modulo: IACadastros}).PseudoAcao(); a != "ia.ferramenta:buscar_clientes" {
		t.Errorf("pseudo-ação da ferramenta: %s", a)
	}
	if a := (EntradaIA{Tipo: IATipoProposta, Nome: "criar_orcamento", Modulo: IAVendas}).PseudoAcao(); a != "ia.propor:vendas.criar_orcamento" {
		t.Errorf("pseudo-ação da proposta: %s", a)
	}
	if p := PartesDaAcao("a.b|c.d&e.f"); len(p) != 3 || p[0] != "a.b" || p[2] != "e.f" {
		t.Errorf("partes: %v", p)
	}
}

func TestPodeAcao(t *testing.T) {
	ctx := authctx.With(context.Background(), authctx.Principal{Perms: []string{"vendas.vendas.ver", "estoque.movimentacoes.ver"}})
	if !PodeAcao(ctx, AcaoSemPermissao) {
		t.Error("ação livre deveria passar")
	}
	if PodeAcao(ctx, "") {
		t.Error("ação vazia não pode passar")
	}
	if !PodeAcao(ctx, "vendas.vendas.ver") || PodeAcao(ctx, "financeiro.pagar.ver") {
		t.Error("ação simples")
	}
	if !PodeAcao(ctx, "financeiro.pagar.ver|vendas.vendas.ver") || PodeAcao(ctx, "financeiro.pagar.ver|fiscal.notas.ver") {
		t.Error("alternativas |")
	}
	if !PodeAcao(ctx, "vendas.vendas.ver&estoque.movimentacoes.ver") || PodeAcao(ctx, "vendas.vendas.ver&financeiro.pagar.ver") {
		t.Error("combinação &")
	}
}
