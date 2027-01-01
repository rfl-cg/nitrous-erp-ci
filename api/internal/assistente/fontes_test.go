package assistente

import (
	"reflect"
	"strings"
	"testing"
)

// IA-V2-07: no máximo 3 sugestões, sem dados pessoais, vazio quando o modelo não escreve nenhuma, e a resposta sai sem as marcas.
func TestIASugestoesExtracao(t *testing.T) {
	texto, s := ExtrairSugestoes("Pronto. [[sugestao:Quais contas vencem esta semana?]] [[sugestao:Quanto vendi este mês?]] [[sugestao:quais contas vencem esta semana?]] " +
		"[[sugestao:Mande para maria@cliente.nitrous.test]] [[sugestao:Ligar para (71) 99999-1234]] [[sugestao:Ver o cliente 123.456.789-09]] [[sugestao:Cadastrar um cliente]] [[sugestao:Quarta]]")
	if texto != "Pronto." {
		t.Errorf("texto: %q", texto)
	}
	if want := []string{"Quais contas vencem esta semana?", "Quanto vendi este mês?", "Cadastrar um cliente"}; !reflect.DeepEqual(s, want) {
		t.Errorf("sugestões: %q", s)
	}
	texto, s = ExtrairSugestoes("Sem sugestões aqui.")
	if texto != "Sem sugestões aqui." || len(s) != 0 || s == nil {
		t.Errorf("sem marcas: %q %v", texto, s)
	}
	if _, s = ExtrairSugestoes("x [[sugestao:" + strings.Repeat("a", 200) + "]]"); len(s) != 0 {
		t.Errorf("sugestão longa demais deveria cair: %v", s)
	}
}

func TestIAStreamOcultaMarcasLongas(t *testing.T) {
	var f filtroMarcas
	for _, d := range []string{"Veja [", "[memoria:", strings.Repeat("á", 130), "]]", "aqui"} {
		if v := f.Empurrar(d); v != "" && v != "Veja " && v != "aqui" {
			t.Fatalf("trecho indevido no fluxo: %q", v)
		}
	}
}
