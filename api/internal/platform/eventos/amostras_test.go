package eventos

import (
	"encoding/json"
	"testing"
)

func TestAmostraCobreTodoOCatalogo(t *testing.T) {
	for _, d := range Catalogo() {
		e, ok := Amostra(d.Tipo)
		if !ok || e.Tipo != d.Tipo || e.Canal != "exemplo" {
			t.Fatalf("%s: amostra inválida %+v", d.Tipo, e)
		}
		var m map[string]any
		if err := json.Unmarshal(e.Carga, &m); err != nil || len(m) != len(camposDaCarga(d.Carga)) {
			t.Fatalf("%s: carga %s (%v)", d.Tipo, e.Carga, err)
		}
	}
	if _, ok := Amostra("nao.existe"); ok {
		t.Fatal("tipo desconhecido não tem amostra")
	}
}

func TestAmostraDeNotaTemTipoEscolhido(t *testing.T) {
	e, _ := Amostra(NotaAutorizada)
	var m map[string]any
	_ = json.Unmarshal(e.Carga, &m)
	if m["tipo"] != "nfe" || m["pedido_id"] == "" {
		t.Fatalf("carga: %v", m)
	}
	v, _ := Amostra(VendaCriada)
	_ = json.Unmarshal(v.Carga, &m)
	if m["etapa"] != "venda" || m["total"] != "150.00" {
		t.Fatalf("carga: %v", m)
	}
}
