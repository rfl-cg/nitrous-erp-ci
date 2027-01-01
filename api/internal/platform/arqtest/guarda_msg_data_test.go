package arqtest

import (
	"path/filepath"
	"testing"
)

// guardaMsgData: os três textos «use AAAA-MM-DD» que só platform/br escreve (br.MsgDataFormato, br.MsgDataCurta e
// br.MsgDataNoFormato). Outras frases com a mesma data (com o nome do campo, «Informe «de» e «ate»…») são de outra regra.
var guardaMsgData = Literal{
	Frases: map[string]string{
		"Use o formato AAAA-MM-DD.":         dicaDaData("br.MsgDataFormato"),
		"Use AAAA-MM-DD.":                   dicaDaData("br.MsgDataCurta"),
		"Use a data no formato AAAA-MM-DD.": dicaDaData("br.MsgDataNoFormato"),
	},
	Marcador:      "//data:ok",
	PularPrefixos: []string{"platform/br/"},
	Dono:          "platform/br",
}

func dicaDaData(cons string) string {
	return "frase da data escrita à mão: use " + cons + " (DUP-213), ou marque //data:ok motivo"
}

// TestNinguemEscreveAsFrasesDaData reprova as três frases «use AAAA-MM-DD» escritas à mão fora de platform/br (DUP-213): elas
// têm dono (br.MsgDataFormato, br.MsgDataCurta, br.MsgDataNoFormato) e quem já lê a data por br.ParseDataMsg só passa a
// constante. Se o texto tiver mesmo de ser escrito, `//data:ok motivo` na linha ou na de cima. Teto zero.
//
// Limites (TestGuardaDasFrasesDaDataReconhece prova): só o literal inteiro é visto; frase montada por Sprintf ou concatenação
// passa, e arquivos de teste ficam de fora (eles conferem o texto que sai).
func TestNinguemEscreveAsFrasesDaData(t *testing.T) {
	guardaMsgData.Varrer(t, filepath.Join("..", "..")) // api/internal
}

func TestGuardaDasFrasesDaDataReconhece(t *testing.T) {
	CasosDoLiteral(t, guardaMsgData, "Use AAAA-MM-DD.",
		Caso{"formato no f.Add", `f.Add("de", "Use o formato AAAA-MM-DD.")`, 1},
		Caso{"curta no apperr.Invalid", `_ = apperr.Invalid(map[string]string{"dia": "Use AAAA-MM-DD."})`, 1},
		Caso{"no formato no ParseDataMsg", `br.ParseDataMsg(f, "x", s, "Use a data no formato AAAA-MM-DD.")`, 1},
		Caso{"literal cru", "f.Add(\"de\", `Use AAAA-MM-DD.`)", 1},
		Caso{"as três juntas", `a, b, c := "Use o formato AAAA-MM-DD.", "Use AAAA-MM-DD.", "Use a data no formato AAAA-MM-DD."`, 3},
		Caso{"a constante passa", `f.Add("de", br.MsgDataFormato)`, 0},
		Caso{"a mensagem padrão passa", `f.Add("de", br.MsgDataInvalida)`, 0},
		Caso{"frase com o campo passa", `f.Add("de", "Informe «de» e «ate» como AAAA-MM-DD.")`, 0},
		Caso{"frase com Informe passa", `f.Add("data", "Informe a data no formato AAAA-MM-DD.")`, 0},
		Caso{"sem o ponto passa", `f.Add("de", "Use AAAA-MM-DD")`, 0},
	)
}
