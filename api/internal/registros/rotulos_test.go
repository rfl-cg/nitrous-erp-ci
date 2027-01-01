package registros

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"

	"nitrous/api/internal/platform/eventos"
	"nitrous/api/internal/platform/rotuloslog"
)

// Guardas da central: código novo precisa de nome em português e de área.

// reCodigoInterno é o identificador de tarefa (NOT-02, CRM-G11), que não vai para a tela.
var reCodigoInterno = regexp.MustCompile(`[A-Z]{2,}-[A-Z]?\d`)

// literais devolve o primeiro grupo de cada ocorrência de re nos arquivos Go das pastas (sem os testes).
func literais(t *testing.T, re string, pastas ...string) []string {
	t.Helper()
	r := regexp.MustCompile(re)
	var out []string
	for _, p := range pastas {
		arquivos, err := filepath.Glob(filepath.Join("..", p, "*.go"))
		if err != nil || len(arquivos) == 0 {
			t.Fatalf("pasta %s: %v", p, err)
		}
		for _, a := range arquivos {
			if strings.HasSuffix(a, "_test.go") {
				continue
			}
			b, err := os.ReadFile(a)
			if err != nil {
				t.Fatal(err)
			}
			for _, m := range r.FindAllStringSubmatch(string(b), -1) {
				out = append(out, m[1])
			}
		}
	}
	return out
}

func TestRotulosDasAcoesDoConsole(t *testing.T) {
	acoes := literais(t, `(?:Nome:|\.Nome =|\.Nome, acao\.Dados =|acao :?=|nome :?=|valor, acao =)\s*"([a-z_]+\.[a-z_]+)"`, "plataforma")
	acoes = append(acoes, literais(t, `"(passkey\.(?:ligar|desligar)|empresa\.(?:suspender|reativar|mudar_plano|ativar|estender_teste)|status\.(?:publicar|despublicar|incidente_[a-z]+)|suporte\.[a-z_]+)"`, "plataforma")...)
	if len(acoes) < 35 {
		t.Fatalf("a guarda achou só %d ações: o padrão da busca mudou?", len(acoes))
	}
	for _, a := range acoes {
		if rotuloslog.Console[a] == "" {
			t.Errorf("ação do console %q sem nome: acrescente em platform/rotuloslog.Console", a)
		}
	}
}

func TestRotulosDosEventosEDasIntegracoes(t *testing.T) {
	for _, e := range eventos.Catalogo() {
		if n := nomeEvento(e.Tipo); n == "" || n == rotuloDesconhecido || reCodigoInterno.MatchString(n) || strings.ContainsAny(n, "():;") || utf8.RuneCountInString(n) > 60 {
			t.Errorf("evento %q sem nome curto, sem código interno: %q (acrescente em platform/rotuloslog.Eventos)", e.Tipo, n)
		}
	}
	tipos := literais(t, `(?:RegistrarEvento\([^,]+, [^,]+, [^,]+,|\.evento\([^,]+, tx, [^,]+, [^,]+,)\s*"([a-z_]+)"`, "integracoes", "financeiro", "emailconfig")
	if len(tipos) < 10 {
		t.Fatalf("a guarda achou só %d tipos de integração: %v", len(tipos), tipos)
	}
	for _, x := range tipos {
		if rotuloslog.TiposIntegracao[x] == "" {
			t.Errorf("tipo de integração %q sem nome", x)
		}
	}
	for _, x := range []string{"cancelamento", "carta_correcao", "cancelamento_substituicao", "vinculo_pagamento", "cancelamento_vinculo"} {
		if rotuloslog.Notas[x] == "" {
			t.Errorf("evento de nota %q sem nome", x)
		}
	}
}

// Os nomes dos acessos são os da tela «Trilha de acesso».
func TestRotulosDeAcessoIguaisAosDaTrilha(t *testing.T) {
	b, err := os.ReadFile("../../../apps/web/src/pages/TrilhaAcesso.tsx")
	if err != nil {
		t.Skip("sem o código da tela nesta cópia")
	}
	_, resto, ok := strings.Cut(string(b), "const EVENTOS")
	bloco, _, ok2 := strings.Cut(resto, "};")
	if !ok || !ok2 {
		t.Fatal("mapa EVENTOS não encontrado")
	}
	pares := regexp.MustCompile(`([a-z]+): "([^"]+)"`).FindAllStringSubmatch(bloco, -1)
	if len(pares) != len(rotuloslog.Acessos) {
		t.Fatalf("a tela tem %d eventos e a central %d", len(pares), len(rotuloslog.Acessos))
	}
	for _, p := range pares {
		if rotuloslog.Acessos[p[1]] != p[2] {
			t.Errorf("%s: tela %q, central %q", p[1], p[2], rotuloslog.Acessos[p[1]])
		}
	}
}

// Nenhuma entidade conhecida cai em «Outros» sem querer.
func TestRegistrosAreaDeCadaEntidade(t *testing.T) {
	conhecidas := rotuloslog.Entidades()
	for _, e := range eventos.Catalogo() {
		conhecidas = append(conhecidas, e.Agregado)
	}
	for _, e := range conhecidas {
		if areaDe[e] == "" && !emOutros[e] {
			t.Errorf("entidade %q sem área: acrescente em entidadesPorArea (ou, se não couber em nenhuma, em emOutros)", e)
		}
	}
}

// emOutros são as entidades que ficam de propósito em «Outros».
var emOutros = map[string]bool{"chamado_suporte": true, "config_gerais": true, "painel_layout": true, "relatorio_personalizado": true}
