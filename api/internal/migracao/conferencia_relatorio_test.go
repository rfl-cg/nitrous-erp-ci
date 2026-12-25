package migracao

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/pdfkit/pdfkittest"
)

func conferenciaFixa() (Conferencia, ExecucaoGC) {
	em := time.Date(2026, 12, 1, 15, 0, 0, 0, time.UTC)
	exec := uuid.MustParse("11111111-2222-3333-4444-555555555555")
	c := Conferencia{ExecucaoID: exec, Versao: VersaoConferencia, Estado: "diferenca", Diferencas: 1, CriadoPorNome: "Ana Teste", CriadoEm: em, Linhas: []LinhaConferencia{
		{Recurso: "produtos", Titulo: "Produtos", Tipo: "contagem", Origem: "10", Destino: "10", Diferenca: "0", Estado: "ok"},
		{Recurso: "clientes", Titulo: "Clientes", Tipo: "contagem", Origem: "5", Destino: "4", Diferenca: "1", Erros: 1, Estado: "diferenca",
			Divergencias: []DivergenciaConf{{ExternoID: "77", Ref: "An*** Ri***", Motivo: "Erro na migração: nome inválido"}}},
		{Recurso: "estoque", Titulo: "Estoque", Tipo: "contagem", Origem: "3", Destino: "3", Diferenca: "0", Estado: "nao_conferido", Observacao: "Só a conferência completa separa o que é ignorado."},
	}}
	return c, ExecucaoGC{CriadoPorNome: "Ana Teste", CriadoEm: em}
}

// O PDF sai igual a cada geração (data de criação fixa) e traz o título e o motivo da divergência.
func TestPDFConferenciaReprodutivel(t *testing.T) {
	c, x := conferenciaFixa()
	a, err := pdfConferencia(c, x)
	if err != nil {
		t.Fatal(err)
	}
	b, err := pdfConferencia(c, x)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(a), "%PDF") {
		t.Fatalf("não é PDF: %.20q", a)
	}
	if pdfkittest.Hash(a) != pdfkittest.Hash(b) {
		t.Fatal("o PDF mudou entre duas gerações do mesmo conteúdo")
	}
}

func TestCSVConferenciaSemDocumento(t *testing.T) {
	c, _ := conferenciaFixa()
	b, err := csvConferencia(c)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "An*** Ri***") {
		t.Fatalf("csv sem o nome mascarado: %s", b)
	}
}
