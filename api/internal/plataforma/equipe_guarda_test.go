package plataforma_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/danielgtaylor/huma/v2"

	"nitrous/api/internal/app"
	"nitrous/api/internal/plataforma"
	"nitrous/api/internal/platform/config"
	"nitrous/api/internal/platform/db"
)

const comoDeclarar = `Declare cada uma em api/internal/plataforma/equipe_acesso.go, no mapa acessoDoConsole: "<operationID>": somenteDono, ` +
	`(só o dono; é o padrão). Libere um papel (soSuporte, soFinanceiro, soLeitura) só com decisão registrada em PENDENCIAS.md, e registre a ` +
	`rota com opDono ou plataforma.OpDono.`

// CD-44: toda rota do console está classificada, e nada sobra na classificação.
func TestGuardaConsoleRotasClassificadas(t *testing.T) {
	doc := app.New(config.Load(), &db.DB{}).API.OpenAPI()
	existentes := map[string]*huma.Operation{}
	for caminho, item := range doc.Paths {
		for _, op := range []*huma.Operation{item.Get, item.Post, item.Put, item.Patch, item.Delete} {
			if op == nil {
				continue
			}
			if strings.HasPrefix(caminho, "/plataforma") || strings.HasPrefix(op.OperationID, "plataforma-") || strings.HasPrefix(op.OperationID, "whatsapp-plataforma-") {
				existentes[op.OperationID] = op
			}
		}
	}
	if len(existentes) < 100 {
		t.Fatalf("o OpenAPI trouxe só %d rotas do console: o teste leu o documento errado", len(existentes))
	}
	var faltam, sobram []string
	for id, op := range existentes {
		_, classificada := plataforma.AcessoDoConsole[id]
		if classificada == plataforma.ForaDoPortaoDoConsole[id] { // nenhuma das duas, ou as duas
			faltam = append(faltam, id)
			continue
		}
		if len(plataforma.AcessoDoConsole[id]) > 0 && op.Metadata[plataforma.MetaOperacaoDoConsole] != true {
			t.Errorf("%s é liberada a um papel mas não foi registrada com opDono: o portão não sabe qual rota é e recusaria a equipe", id)
		}
	}
	for id := range plataforma.AcessoDoConsole {
		if existentes[id] == nil {
			sobram = append(sobram, id)
		}
	}
	for id := range plataforma.ForaDoPortaoDoConsole {
		if existentes[id] == nil {
			sobram = append(sobram, id)
		}
	}
	slices.Sort(faltam)
	slices.Sort(sobram)
	if len(faltam) > 0 {
		t.Errorf("rotas do console sem classificação (ou em duas listas): %s\n%s", strings.Join(faltam, ", "), comoDeclarar)
	}
	if len(sobram) > 0 {
		t.Errorf("a classificação cita rotas que não existem mais, apague de equipe_acesso.go: %s", strings.Join(sobram, ", "))
	}
}

// CD-44: a tela só aparece para quem pode carregá-la, e a rota da tela é uma leitura classificada.
func TestGuardaConsoleTelasDaEquipe(t *testing.T) {
	doc := app.New(config.Load(), &db.DB{}).API.OpenAPI()
	leituras := map[string]bool{}
	for _, item := range doc.Paths {
		if item.Get != nil {
			leituras[item.Get.OperationID] = true
		}
	}
	for tela, id := range plataforma.TelasDoConsole() {
		if !leituras[id] || len(plataforma.AcessoDoConsole[id]) == 0 {
			t.Errorf("tela %s: a rota %s precisa ser um GET liberado a algum papel", tela, id)
		}
	}
	// além do dono, ninguém escreve: as únicas gravações liberadas são a nota interna e o registro de contato, do suporte
	gravacoes := []string{"plataforma-clientes-contato-registrar", "plataforma-notas-criar"}
	for _, item := range doc.Paths {
		for _, op := range []*huma.Operation{item.Post, item.Put, item.Patch, item.Delete} {
			if op != nil && len(plataforma.AcessoDoConsole[op.OperationID]) > 0 && !slices.Contains(gravacoes, op.OperationID) {
				t.Errorf("%s grava e está liberada à equipe: só %v podem", op.OperationID, gravacoes)
			}
		}
	}
}
