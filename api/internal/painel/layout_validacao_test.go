package painel

import (
	"fmt"
	"strings"
	"testing"

	"nitrous/api/internal/platform/apperr"
)

// TEST-117: o layout salvo do painel (nome, widgets, tamanhos e opções) é validado antes de gravar.

func camposInvalidos(t *testing.T, err error) map[string]string {
	t.Helper()
	ae, ok := err.(*apperr.Error)
	if !ok || ae.Kind != apperr.KindInvalid {
		t.Fatalf("esperava apperr de entrada inválida, veio %T %v", err, err)
	}
	return ae.Fields
}

func itemValido(uid string) PainelItem {
	return PainelItem{UID: uid, Tipo: "kpi_inativos", Tamanho: "S", Opcoes: map[string]string{}}
}

func TestValidarLayout(t *testing.T) {
	t.Run("válido aparara o nome", func(t *testing.T) {
		nome, err := validarLayout("  Meu painel  ", []PainelItem{itemValido("a"), itemValido("b")})
		if err != nil || nome != "Meu painel" {
			t.Fatalf("nome %q, erro %v", nome, err)
		}
	})
	t.Run("sem widgets é válido", func(t *testing.T) {
		if _, err := validarLayout("Vazio", nil); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("nome com 40 caracteres passa e com 41 não (conta letras, não bytes)", func(t *testing.T) {
		if _, err := validarLayout(strings.Repeat("ç", 40), nil); err != nil {
			t.Fatalf("40 letras acentuadas: %v", err)
		}
		_, err := validarLayout(strings.Repeat("ç", 41), nil)
		if _, ok := camposInvalidos(t, err)["nome"]; !ok {
			t.Fatalf("41 letras: %v", err)
		}
	})
	for _, nome := range []string{"", "   ", "\t\n"} {
		t.Run(fmt.Sprintf("nome vazio %q", nome), func(t *testing.T) {
			_, err := validarLayout(nome, nil)
			if _, ok := camposInvalidos(t, err)["nome"]; !ok {
				t.Fatalf("nome em branco aceito: %v", err)
			}
		})
	}
	t.Run("acima do limite de widgets", func(t *testing.T) {
		var itens []PainelItem
		for i := range maxItens {
			itens = append(itens, itemValido(fmt.Sprintf("w%d", i)))
		}
		if _, err := validarLayout("No limite", itens); err != nil {
			t.Fatalf("%d widgets: %v", maxItens, err)
		}
		itens = append(itens, itemValido("extra"))
		_, err := validarLayout("Passou", itens)
		if _, ok := camposInvalidos(t, err)["itens"]; !ok {
			t.Fatalf("%d widgets aceitos: %v", maxItens+1, err)
		}
	})
	t.Run("widget repetido", func(t *testing.T) {
		_, err := validarLayout("Repetido", []PainelItem{itemValido("a"), itemValido("b"), itemValido("a")})
		f := camposInvalidos(t, err)
		if _, ok := f["itens[2].uid"]; !ok || len(f) != 1 {
			t.Fatalf("campos %v", f)
		}
	})
	t.Run("identificador vazio ou de 41 caracteres", func(t *testing.T) {
		_, err := validarLayout("Uid", []PainelItem{itemValido(""), itemValido(strings.Repeat("u", 41))})
		f := camposInvalidos(t, err)
		if _, ok := f["itens[0].uid"]; !ok {
			t.Fatalf("uid vazio aceito: %v", f)
		}
		if _, ok := f["itens[1].uid"]; !ok {
			t.Fatalf("uid de 41 aceito: %v", f)
		}
		if _, err := validarLayout("Uid", []PainelItem{itemValido(strings.Repeat("u", 40))}); err != nil {
			t.Fatalf("uid de 40: %v", err)
		}
	})
	t.Run("widget desconhecido", func(t *testing.T) {
		it := itemValido("a")
		it.Tipo = "nao_existe"
		_, err := validarLayout("Tipo", []PainelItem{it})
		f := camposInvalidos(t, err)
		if _, ok := f["itens[0].tipo"]; !ok || len(f) != 1 {
			t.Fatalf("campos %v", f)
		}
	})
	t.Run("tamanho que o widget não aceita", func(t *testing.T) {
		it := itemValido("a")
		it.Tamanho = "L" // kpi_inativos só tem S e M
		_, err := validarLayout("Tamanho", []PainelItem{it})
		if _, ok := camposInvalidos(t, err)["itens[0].tamanho"]; !ok {
			t.Fatalf("tamanho L aceito: %v", err)
		}
		it.Tamanho = ""
		_, err = validarLayout("Tamanho", []PainelItem{it})
		if _, ok := camposInvalidos(t, err)["itens[0].tamanho"]; !ok {
			t.Fatalf("tamanho vazio aceito: %v", err)
		}
	})
	t.Run("opção inválida volta com o caminho do campo", func(t *testing.T) {
		it := PainelItem{UID: "a", Tipo: "vendas_tempo", Tamanho: "M", Opcoes: map[string]string{"grafico": "pizza"}}
		_, err := validarLayout("Opção", []PainelItem{it})
		if _, ok := camposInvalidos(t, err)["itens[0].opcoes.grafico"]; !ok {
			t.Fatalf("opção inválida aceita: %v", err)
		}
	})
	t.Run("junta todos os erros de uma vez", func(t *testing.T) {
		desconhecido := itemValido("a")
		desconhecido.Tipo = "nao_existe"
		_, err := validarLayout("", []PainelItem{desconhecido, itemValido("a")})
		f := camposInvalidos(t, err)
		for _, k := range []string{"nome", "itens[0].tipo", "itens[1].uid"} {
			if _, ok := f[k]; !ok {
				t.Fatalf("faltou %s em %v", k, f)
			}
		}
	})
}

func TestValidarOpcoes(t *testing.T) {
	vendas := porTipo["vendas_tempo"]
	if vendas == nil {
		t.Fatal("vendas_tempo sumiu do catálogo")
	}
	validar := func(d *widgetDef, op map[string]string) map[string]string {
		f := apperr.Fields{}
		d.validarOpcoes("o", op, f)
		return f
	}
	t.Run("sem opções e com opções válidas", func(t *testing.T) {
		if f := validar(vendas, nil); len(f) != 0 {
			t.Fatal(f)
		}
		ok := map[string]string{"metrica": "vendas", "grafico": "tabela", "agrupar": "mes", "comparar": "anterior", "de": "2026-01-01", "ate": "2026-03-31"}
		if f := validar(vendas, ok); len(f) != 0 {
			t.Fatal(f)
		}
	})
	t.Run("opção desconhecida", func(t *testing.T) {
		f := validar(vendas, map[string]string{"cor": "azul"})
		if _, ok := f["o.cor"]; !ok || len(f) != 1 {
			t.Fatal(f)
		}
	})
	t.Run("escolha fora dos valores", func(t *testing.T) {
		if f := validar(vendas, map[string]string{"metrica": "lucro"}); f["o.metrica"] == "" {
			t.Fatal("valor fora da lista aceito")
		}
		if f := validar(vendas, map[string]string{"metrica": ""}); f["o.metrica"] == "" {
			t.Fatal("escolha vazia aceita")
		}
	})
	t.Run("data fora do formato", func(t *testing.T) {
		if f := validar(vendas, map[string]string{"de": "01/01/2026"}); f["o.de"] == "" {
			t.Fatal("data BR aceita")
		}
		if f := validar(vendas, map[string]string{"de": ""}); len(f) != 0 {
			t.Fatalf("data vazia deve passar (herda o painel): %v", f)
		}
	})
	t.Run("data final antes da inicial", func(t *testing.T) {
		if f := validar(vendas, map[string]string{"de": "2026-03-02", "ate": "2026-03-01"}); f["o.ate"] == "" {
			t.Fatal("período invertido aceito")
		}
		if f := validar(vendas, map[string]string{"de": "2026-03-01", "ate": "2026-03-01"}); len(f) != 0 {
			t.Fatalf("mesmo dia: %v", f)
		}
	})
	t.Run("período de até 5 anos", func(t *testing.T) {
		if f := validar(vendas, map[string]string{"de": "2021-01-01", "ate": "2026-01-01"}); len(f) != 0 {
			t.Fatalf("5 anos: %v", f)
		}
		if f := validar(vendas, map[string]string{"de": "2020-01-01", "ate": "2026-01-01"}); f["o.ate"] == "" {
			t.Fatal("6 anos aceitos")
		}
	})
	t.Run("opção inteira respeita o mínimo e o máximo", func(t *testing.T) {
		d := &widgetDef{Opcoes: []PainelOpcaoDef{{ID: "n", Tipo: "inteiro", Minimo: 1, Maximo: 10}}}
		for v, quer := range map[string]bool{"1": true, "10": true, "5": true, "0": false, "11": false, "-1": false, "abc": false, "": false, "2.5": false} {
			if f := validar(d, map[string]string{"n": v}); (len(f) == 0) != quer {
				t.Fatalf("n=%q: aceito=%v, queria %v (%v)", v, len(f) == 0, quer, f)
			}
		}
	})
}
