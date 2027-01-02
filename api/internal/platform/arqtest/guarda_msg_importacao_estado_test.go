package arqtest

import (
	"path/filepath"
	"testing"
)

// guardaMsgImportacaoEstado: as três frases de «a importação não está mais no mapeamento» (ROB-81) são de
// importacao.ExigirMapeamento. A frase do UPDATE da corrida do financeiro («…concluída ou está em andamento.») é outra e passa.
var guardaMsgImportacaoEstado = Literal{
	Frases: map[string]string{
		"Esta importação já foi concluída.":                              "",
		"Esta importação está em andamento. Aguarde a conclusão.":        "",
		"Esta importação terminou com erro. Envie a planilha novamente.": "",
	},
	Marcador:      "//importacao:ok",
	PularPrefixos: []string{"platform/importacao/"},
	Dono:          "importacao.ExigirMapeamento (ROB-81)",
}

// TestNinguemEscreveAsFrasesDoEstadoDaImportacao reprova essas frases escritas à mão fora de platform/importacao: o estado vem
// de importacao.ExigirMapeamento. Teto zero; `//importacao:ok motivo` libera uma exceção.
func TestNinguemEscreveAsFrasesDoEstadoDaImportacao(t *testing.T) {
	guardaMsgImportacaoEstado.Varrer(t, filepath.Join("..", "..")) // api/internal
}

func TestGuardaDoEstadoDaImportacaoReconhece(t *testing.T) {
	CasosDoLiteral(t, guardaMsgImportacaoEstado, "Esta importação já foi concluída.",
		Caso{"concluída à mão", `return apperr.Conflict("Esta importação já foi concluída.")`, 1},
		Caso{"em andamento à mão", `return apperr.Conflict("Esta importação está em andamento. Aguarde a conclusão.")`, 1},
		Caso{"com erro à mão", `return apperr.Conflict("Esta importação terminou com erro. Envie a planilha novamente.")`, 1},
		Caso{"a chamada passa", `return importacao.ExigirMapeamento(imp.Status)`, 0},
		Caso{"a frase da corrida passa", `return apperr.Conflict("Esta importação já foi concluída ou está em andamento.")`, 0},
		Caso{"exceção com motivo passa", "//importacao:ok motivo\n_ = \"Esta importação já foi concluída.\"", 0},
	)
}
