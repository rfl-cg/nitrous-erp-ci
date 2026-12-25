package arquitetura

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// PERM-18: toda rota que gera arquivo de lista passa pelo guarda único aprovacao.ProtegerSaida (motivo, limite, aprovação, marca).
// Rota nova de exportação precisa entrar em uma das duas listas: protegida, ou liberada com o motivo.
var (
	reRotaExportacao = regexp.MustCompile(`"((?:exportar|baixar-exportacao|extrato-pessoa-arquivo|contador-exportar|contador-depara-csv|contador-conferencia-cfop-csv|divergencias-fiscais-csv)[a-z0-9-]*)"`)

	exportacoesProtegidas = map[string]bool{
		"exportar":                         true, // clientes, fornecedores, transportadoras, funcionários e itens (cadastros/itens http.go)
		"exportar-emails-clientes":         true,
		"exportar-relatorio":               true,
		"exportar-relatorio-personalizado": true,
		"exportar-previa-personalizado":    true,
		"exportar-rastreio-lote":           true,
		"exportar-oportunidades":           true,
		"exportar-xmls-nfse":               true,
		"exportar-compras-produtos":        true,
		"exportar-compras-servicos":        true,
		"exportar-cotacoes":                true,
	}
	exportacoesLiberadas = map[string]string{
		"exportar-previa-reajuste-precos": "preços do próprio cadastro, sem dado pessoal",
		"extrato-pessoa-arquivo":          "extrato de uma única pessoa, já moldado pelos campos do acesso (PERM-17)",
		"baixar-exportacao-empresa":       "EXP-01: cópia completa da empresa, só do dono, com permissão e auditoria próprias",
		"contador-exportar":               "arquivo para o contador: permissão fiscal própria",
		"contador-exportar-layout":        "arquivo para o contador: permissão fiscal própria",
		"contador-depara-csv":             "de-para contábil, sem dado pessoal",
		"contador-conferencia-cfop-csv":   "conferência fiscal, sem dado pessoal",
		"exportar-joinha-ia":              "avaliações de respostas da IA (sem dado de cadastro), permissão própria do assistente",
		"exportar-politica":               "política de acesso da empresa (configuração, sem dado de pessoas), permissão própria",
		"divergencias-fiscais-csv":        "divergências do cadastro fiscal, sem dado pessoal",
	}
)

func TestArquiteturaExportacaoPassaPeloGuardaUnico(t *testing.T) {
	achadas := map[string]string{}
	err := filepath.Walk(filepath.Join("..", "..", "internal"), func(p string, i os.FileInfo, err error) error {
		if err != nil || i.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") || !strings.Contains(filepath.Base(p), "http") {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		for _, m := range reRotaExportacao.FindAllStringSubmatch(string(b), -1) {
			if !strings.HasPrefix(m[1], "pedir-") {
				achadas[m[1]] = p
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for id := range achadas {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		if exportacoesProtegidas[id] {
			continue
		}
		if _, ok := exportacoesLiberadas[id]; ok {
			continue
		}
		// prefixos de família («exportar-danfes-…»): o fiscal tem permissão e arquivo próprios
		if strings.HasPrefix(id, "exportar-danfes-") {
			continue
		}
		t.Errorf("a rota de exportação %q (%s) não passa por aprovacao.ProtegerSaida: proteja-a e liste em exportacoesProtegidas, ou justifique em exportacoesLiberadas", id, achadas[id])
	}
	for id := range exportacoesProtegidas {
		if _, ok := achadas[id]; !ok {
			t.Errorf("a rota protegida %q não existe mais: tire-a da lista", id)
		}
	}
}
