package acesso

import (
	"testing"
	"time"
)

// PERM-30 (§23.1): a chave de API não segue horário nem rede da pessoa; o canal negado continua cortando.
func TestDecidirContextoIntegracao(t *testing.T) {
	segunda3h := time.Date(2026, 12, 21, 3, 0, 0, 0, time.UTC)
	grupos := []ContextoGrupo{{Grade: "0", SoRedesConhecidas: true, SoRedeLoja: true}}
	if d := DecidirContexto(grupos, nil, Requisicao{Quando: segunda3h, IP: "8.8.8.8", Canal: CanalMCP}, false); !d.Negado {
		t.Fatal("a pessoa seria cortada")
	}
	if d := DecidirContexto(grupos, nil, Requisicao{Quando: segunda3h, IP: "8.8.8.8", Canal: CanalMCP, Integracao: true}, false); d.Negado {
		t.Fatalf("a chave não segue horário nem rede: %+v", d)
	}
	if d := DecidirContexto([]ContextoGrupo{{NegaCanais: []string{CanalMCP}}}, nil, Requisicao{Canal: CanalMCP, Integracao: true}, false); !d.Negado || d.Codigo != ContextoCanal {
		t.Fatalf("o canal negado vale para a chave: %+v", d)
	}
}
