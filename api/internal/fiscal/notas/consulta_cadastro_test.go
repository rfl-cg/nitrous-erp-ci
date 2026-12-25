package notas

import (
	"testing"

	"nitrous/api/internal/fiscal/sefaz"
)

func TestConsultaCadastroSugestoes(t *testing.T) {
	achados, err := sugestoesCadastro(sefaz.ConsultaCadastroRetorno{CStat: 112, Inscricoes: []sefaz.CadastroICMS{
		{IE: "123456789", Situacao: "1"}, {IE: "ISENTO", Situacao: "1"}, {IE: "987654321", Situacao: "0"},
	}}, false)
	if err != nil || len(achados.Sugestoes) != 3 {
		t.Fatalf("resultado inesperado: %+v, %v", achados, err)
	}
	a, b, c := achados.Sugestoes[0], achados.Sugestoes[1], achados.Sugestoes[2]
	if a.IndicadorIE == nil || *a.IndicadorIE != 1 || a.IE != "123456789" ||
		b.IndicadorIE == nil || *b.IndicadorIE != 2 || b.IE != "" || c.IndicadorIE != nil {
		t.Fatalf("sugestões incorretas: %+v", achados.Sugestoes)
	}
	for _, cstat := range []int{259, 261} {
		r, err := sugestoesCadastro(sefaz.ConsultaCadastroRetorno{CStat: cstat}, false)
		if err != nil || len(r.Sugestoes) != 1 {
			t.Fatalf("cStat %d: %+v, %v", cstat, r, err)
		}
		ind := r.Sugestoes[0].IndicadorIE
		if (cstat == 259 && (ind == nil || *ind != 9)) || (cstat == 261 && ind != nil) {
			t.Fatalf("cStat %d: indicador inesperado", cstat)
		}
	}
	if _, err := sugestoesCadastro(sefaz.ConsultaCadastroRetorno{CStat: 108}, false); err == nil {
		t.Fatal("indisponibilidade sem erro de domínio")
	}
}
