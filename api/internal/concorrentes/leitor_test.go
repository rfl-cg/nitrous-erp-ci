package concorrentes

import (
	"context"
	"testing"
)

func TestInterpretarAceitaFormatosDaIA(t *testing.T) {
	l, err := interpretar("Aqui está:\n```json\n{\"produtos\":[{\"lido\":\"A\",\"nome\":\"Arroz 5 kg\",\"preco\":\"R$ 1.234,50\",\"unidade\":\"PCT\",\"qtd\":2},{\"nome\":\"Feijão\",\"preco\":8.9},{\"nome\":\"Sem preço\",\"preco\":0},{\"nome\":\"\",\"lido\":\"\",\"preco\":1},{\"nome\":\"Negativo\",\"preco\":-3}]}\n```")
	if err != nil {
		t.Fatal(err)
	}
	if len(l) != 2 || l[0].PrecoCentavos != 123450 || l[0].Qtd != 2 || l[0].Unidade != "pct" || l[1].PrecoCentavos != 890 || l[1].Qtd != 1 || l[1].Unidade != "un" {
		t.Fatalf("linhas: %+v", l)
	}
	for _, ruim := range []string{"", "sem json", "{produtos: quebrado"} {
		if _, err := interpretar(ruim); err == nil {
			t.Errorf("%q deveria ser ilegível", ruim)
		}
	}
}

func TestCustoMicroUSD(t *testing.T) {
	if c := custoMicroUSD("openai", 1000, 200); c != 650 {
		t.Fatalf("openai: %d", c)
	}
	if c := custoMicroUSD("deepseek", 0, 0); c != 1 {
		t.Fatalf("mínimo de 1: %d", c)
	}
	if c := custoMicroUSD("desconhecido", 1000, 1000); c != 5000 {
		t.Fatalf("padrão: %d", c)
	}
}

func TestLeitorFalsoLeTexto(t *testing.T) {
	l, err := LeitorFalso{}.Ler(context.Background(), Entrada{Texto: "OFERTAS\nDetergente 500ml ... 1,99\nÁgua sanitária 1L - R$ 2,39\nrodapé"})
	if err != nil || len(l.Linhas) != 2 || l.Linhas[0].PrecoCentavos != 199 || l.Linhas[1].Nome != "Água sanitária 1L" {
		t.Fatalf("%+v %v", l, err)
	}
	if _, err := (LeitorFalso{}).Ler(context.Background(), Entrada{Texto: "nada de preço"}); err == nil {
		t.Fatal("texto sem preço deveria falhar")
	}
}
