package painel

import (
	"testing"
	"time"

	"nitrous/api/internal/platform/br"
)

func TestVersiculo(t *testing.T) {
	for _, m := range modelosDef {
		for _, item := range m.itens {
			if item.Tipo == "versiculo" {
				t.Fatalf("ativo por padrão em %s", m.id)
			}
		}
	}
	item := PainelItem{UID: "v", Tipo: "versiculo", Tamanho: "S"}
	if _, err := validarLayout("Pessoal", []PainelItem{item}); err != nil {
		t.Fatal(err)
	}
	s := &Service{}
	ler := func(hora, minuto int) PainelItemLista {
		s.DefinirHoje(func() time.Time { return br.DiaEmBrasilia(time.Date(2027, 1, 1, hora, minuto, 0, 0, time.UTC)) })
		v, err := runVersiculo(s, nil)
		if err != nil {
			t.Fatal(err)
		}
		return v.(PainelLista).Itens[0]
	}
	if a, b := ler(2, 59), ler(3, 0); a != ler(0, 0) || a == b || b.Titulo == "" || b.Subtitulo == "" {
		t.Fatalf("virada em Brasília: %v / %v", a, b)
	}
}
