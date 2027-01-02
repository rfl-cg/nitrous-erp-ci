package pacote

import (
	"testing"
	"time"

	"nitrous/api/internal/platform/pdfkit/pdfkittest"

	"github.com/shopspring/decimal"
)

// Dourado do PDF do resumo do mês (DUP-254): a data de criação é fixa, então o hash só muda se o PDF mudar.
func TestResumoPDFDourado(t *testing.T) {
	tot := totaisResumo{
		emitidas: map[string]*totalTipo{
			"NF-e":  {autorizadas: 10, canceladas: 1, denegadas: 0, valor: decimal.RequireFromString("1234.50")},
			"NFC-e": {autorizadas: 200, canceladas: 3, denegadas: 1, valor: decimal.RequireFromString("98765.43")},
			"NFS-e": {autorizadas: 4, valor: decimal.RequireFromString("800")},
		},
		recebidas: totalTipo{autorizadas: 7, valor: decimal.RequireFromString("4321.00")}, cancelamentos: 4, cartas: 2, inutilizacoes: 1,
	}
	lojas := []LojaPacote{{Nome: "Loja Matriz", CNPJ: "11222333000181"}, {Nome: "Filial Ação"}}
	b, err := resumoPDF("Empresa Ação Ltda", time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC), lojas, tot, 214, 10, time.Date(2026, 11, 2, 9, 30, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if got := pdfkittest.Hash(b); got != "86910bf7815c221e462cc2615513e46c47ca11ea1f8ad73bf1f0c9301e753814" {
		t.Errorf("sha256 = %s", got)
	}
}
