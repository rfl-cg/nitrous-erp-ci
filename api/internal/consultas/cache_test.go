package consultas

import (
	"context"
	"fmt"
	"github.com/google/uuid"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/perms"
	"testing"
	"time"
)

// SEG-08 M1: o cache tem teto (LRU) e validade; chaves inventadas pelo usuário não fazem a memória crescer sem fim.
func TestCacheTemTetoEValidade(t *testing.T) {
	s := New(true)
	for i := 0; i < cacheTeto+500; i++ {
		s.put(fmt.Sprintf("cep:%08d", i), i)
	}
	if len(s.cache) != cacheTeto || s.ordem.Len() != cacheTeto {
		t.Fatalf("cache cresceu além do teto: %d / %d", len(s.cache), s.ordem.Len())
	}
	if _, ok := s.get("cep:00000000"); ok {
		t.Error("a chave mais antiga deveria ter saído")
	}
	if _, ok := s.get(fmt.Sprintf("cep:%08d", cacheTeto+499)); !ok {
		t.Error("a chave mais nova deveria estar no cache")
	}
	agora := time.Now()
	s.agora = func() time.Time { return agora.Add(cacheTTL + time.Second) }
	if _, ok := s.get(fmt.Sprintf("cep:%08d", cacheTeto+499)); ok {
		t.Error("entrada vencida não pode ser devolvida")
	}
	if len(s.cache) != cacheTeto-1 {
		t.Errorf("entrada vencida deveria sair do mapa: %d", len(s.cache))
	}
}

// A chave de API só de leitura (mcp:read) continua consultando CNPJ e CEP pelo MCP.
func TestConsultaPermitidaParaChaveMcpLeitura(t *testing.T) {
	s := New(true)
	ctx := authctx.With(context.Background(), authctx.Principal{Tipo: "chave_api", TenantID: uuid.New(), APIKeyID: uuid.New(), Perms: perms.Escopos["mcp:read"]})
	if _, err := s.CNPJ(ctx, "11222333000181"); err != nil {
		t.Errorf("mcp:read deveria consultar CNPJ: %v", err)
	}
	sem := authctx.With(context.Background(), authctx.Principal{Tipo: "usuario", TenantID: uuid.New(), UserID: uuid.New(), Perms: []string{"agenda.ver"}})
	if _, err := s.CEP(sem, "44001000"); err == nil {
		t.Error("sem permissão de cadastro não pode consultar")
	}
}
