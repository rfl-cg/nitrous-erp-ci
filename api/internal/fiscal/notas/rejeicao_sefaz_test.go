package notas

import "testing"

// FIS-02: a explicação vem do catálogo; código fora dele não inventa texto (a nota mostra só a mensagem original da SEFAZ).
func TestExplicacaoRejeicao(t *testing.T) {
	e := explicacaoRejeicao(778)
	if e == nil || e.CStat != 778 || e.Causa == "" || e.Correcao == "" || e.Fonte == "" || e.Repetir != "nao" {
		t.Fatalf("778: %+v", e)
	}
	if explicacaoRejeicao(999) != nil || explicacaoRejeicao(0) != nil {
		t.Fatal("código fora do catálogo deve voltar sem explicação")
	}
}
