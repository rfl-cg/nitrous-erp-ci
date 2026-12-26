package mcpserver

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"nitrous/api/internal/platform/apperr"
)

// MCP-09: a ordenação de lista e a de reordenar têm um tipo só cada; o esquema das ferramentas continua com os mesmos campos.
func TestOrdenarInValidar(t *testing.T) {
	aceitas := []string{"cliente", "dias"}
	for _, ok := range []OrdenarIn{{}, {Ordenar: "dias"}, {Ordenar: "cliente", Ordem: "asc"}, {Ordem: "desc"}} {
		if err := ok.Validar(aceitas...); err != nil {
			t.Fatalf("%+v devia valer: %v", ok, err)
		}
	}
	err := OrdenarIn{Ordenar: "nao_existe", Ordem: "cima"}.Validar(aceitas...)
	var e *apperr.Error
	if !errors.As(err, &e) || e.Kind != apperr.KindInvalid {
		t.Fatalf("esperava erro de campo, veio %v", err)
	}
	if !strings.Contains(e.Fields["ordenar"], "cliente, dias") || e.Fields["ordem"] == "" {
		t.Fatalf("o erro devia listar as colunas aceitas e o sentido: %v", e.Fields)
	}
}

func TestOrdenarEsquemasDasFerramentas(t *testing.T) {
	b := construir(depsComTudo())
	campos := func(nome string) (props map[string]bool, req map[string]bool) {
		for _, d := range b.defs {
			if d.Tool.Name != nome {
				continue
			}
			var s struct {
				Properties map[string]json.RawMessage `json:"properties"`
				Required   []string                   `json:"required"`
			}
			if err := json.Unmarshal(d.Tool.Schema, &s); err != nil {
				t.Fatal(err)
			}
			props, req = map[string]bool{}, map[string]bool{}
			for k := range s.Properties {
				props[k] = true
			}
			for _, k := range s.Required {
				req[k] = true
			}
			return
		}
		t.Fatalf("ferramenta %s não registrada", nome)
		return
	}
	for _, nome := range []string{"clientes_em_risco", "giro_estoque", "gerar_relatorio"} {
		p, _ := campos(nome)
		if !p["ordenar"] || !p["ordem"] {
			t.Errorf("%s perdeu ordenar/ordem: %v", nome, p)
		}
	}
	for _, nome := range []string{"ordenar_situacoes_compra", "ordenar_categorias_dre", "ordenar_situacoes_financeiro", "ordenar_situacoes_pedido"} {
		p, r := campos(nome)
		if !p["ids"] || !p["ordens"] || !p["versoes"] || !r["ids"] || r["ordens"] || r["versoes"] {
			t.Errorf("%s mudou o esquema de reordenar: props=%v required=%v", nome, p, r)
		}
	}
	if p, r := campos("ordenar_situacoes_pedido"); !p["etapa"] || !r["etapa"] {
		t.Errorf("ordenar_situacoes_pedido perdeu a etapa: %v %v", p, r)
	}
}
