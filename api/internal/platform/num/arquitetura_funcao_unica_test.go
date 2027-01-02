package num

import (
	"go/ast"
	"path/filepath"
	"strings"
	"testing"

	"nitrous/api/internal/platform/arqtest"
)

// DUP-249 e DUP-251: funções tinham duas cópias idênticas em pacotes irmãos e hoje têm uma casa só. A guarda reprova a volta de uma
// função de pacote com o nome antigo (o método de mesmo nome não conta). Quem precisar do comportamento chama o dono.
var funcoesMovidas = map[string]string{
	"descontoAntecipacao": "num.DescontoAntecipacao",
	"splitEscopos":        "conector.SepararEscopos",
	"ordenarLiquidacoes":  "adquirentes.OrdenarLiquidacoes",
	"juntarLiquidacao":    "adquirentes.JuntarLiquidacao",
	"Ratear":              "num.RatearIgual",
	"RatearPesos":         "num.RatearTruncado",
	// DUP-253
	"catalogoAuth":      "perms.Principal",
	"exigirGerirRegras": "exigirExtrato (financeiro)",
	"exigirImportar":    "exigirExtrato (financeiro; o método do Service de lancamentos_importacao.go é outra regra)",
}

// metodosMovidos são métodos (a chave é «pacote.nome», qualquer receptor) que eram só um invólucro ou cópia de uma função comum.
var metodosMovidos = map[string]string{
	"emailconfig.tenant": "perms.Principal",
	"webhooks.principal": "perms.Principal",
	"shopify.site":       "conector.URLDaLoja",
	"tray.site":          "conector.URLDaLoja",
}

// funcoesMovidasEm devolve o nome de cada função de pacote (sem receptor) do arquivo que está na lista das movidas.
func funcoesMovidasEm(f arqtest.Fonte) []string {
	var out []string
	for _, d := range f.Arquivo.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok {
			continue
		}
		if fn.Recv == nil {
			if dono, movida := funcoesMovidas[fn.Name.Name]; movida {
				out = append(out, arqtest.Achado(f, fn.Pos(), "func "+fn.Name.Name+": use "+dono))
			}
		} else if dono, movido := metodosMovidos[f.Arquivo.Name.Name+"."+fn.Name.Name]; movido {
			out = append(out, arqtest.Achado(f, fn.Pos(), "método "+fn.Name.Name+": use "+dono))
		}
	}
	return out
}

func TestGuardaFuncaoMovidaNaoVolta(t *testing.T) {
	raiz := filepath.Join("..", "..") // api/internal
	for _, f := range arqtest.Fontes(t, raiz, arqtest.Opcoes{}) {
		if achados := funcoesMovidasEm(f); len(achados) > 0 {
			t.Errorf("%s: função que já tem dono único (DUP-249, DUP-251, DUP-253):\n  %s", f.Rel, strings.Join(achados, "\n  "))
		}
	}
}

// Casos plantados: a guarda vê a função de pacote com o nome antigo e deixa passar o método e o nome parecido.
func TestGuardaFuncaoMovidaPlantada(t *testing.T) {
	casos := []struct {
		nome, src string
		quer      int
	}{
		{"função com o nome antigo", "package x\nfunc splitEscopos(s string) []string { return nil }\n", 1},
		{"as duas ao mesmo tempo", "package x\nfunc descontoAntecipacao() {}\nfunc ordenarLiquidacoes() {}\n", 2},
		{"Ratear fora de num", "package x\nfunc Ratear() {}\n", 1},
		{"juntarLiquidacao volta", "package x\nfunc juntarLiquidacao() {}\n", 1},
		{"método com o mesmo nome", "package x\ntype T struct{}\nfunc (T) splitEscopos() {}\n", 0},
		{"nome parecido", "package x\nfunc splitEscopo() {}\nfunc RatearIgual() {}\n", 0},
		{"catalogoAuth volta", "package painel\nfunc catalogoAuth() {}\n", 1},
		{"exigirImportar de pacote", "package financeiro\nfunc exigirImportar() {}\n", 1},
		{"exigirImportar como método continua valendo", "package financeiro\ntype S struct{}\nfunc (S) exigirImportar() {}\n", 0},
		{"site volta na shopify", "package shopify\ntype C struct{}\nfunc (C) site() {}\n", 1},
		{"principal volta em webhooks", "package webhooks\ntype S struct{}\nfunc (S) principal() {}\n", 1},
		{"principal em conversa é outro", "package conversa\ntype S struct{}\nfunc (S) principal() {}\n", 0},
		{"chamada não é declaração", "package x\nfunc f() { splitEscopos() }\n", 0},
	}
	for _, c := range casos {
		if got := len(funcoesMovidasEm(arqtest.Plantada(t, "plantada.go", c.src))); got != c.quer {
			t.Errorf("%s: achou %d, quer %d", c.nome, got, c.quer)
		}
	}
}
