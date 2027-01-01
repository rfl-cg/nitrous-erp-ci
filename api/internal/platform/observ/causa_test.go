package observ_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"reflect"
	"strings"
	"testing"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/observ"
	"nitrous/api/internal/platform/observ/observtest"
	"nitrous/api/internal/platform/registro"
)

// MCP-32: cada tipo de erro com causa avisa o Sentry com o próprio nome e agrupamento, nos dois canais; sem causa, nada.
func TestCausaDoErro(t *testing.T) {
	o, eventos := observtest.Abrir(t)
	ctx := o.Contexto(context.Background())
	causa := errors.New("falha")
	casos := []struct {
		nome, canal string
		e           *apperr.Error
		operacao    string
		tipo        string
	}{
		{"inválido http", "http", &apperr.Error{Kind: apperr.KindInvalid, Msg: "x", Causa: causa}, "http.entrada_ilegivel", "entrada-ilegivel"},
		{"inválido mcp", "mcp", &apperr.Error{Kind: apperr.KindInvalid, Msg: "x", Causa: causa}, "mcp.entrada_ilegivel", "entrada-ilegivel"},
		{"conflito agrupa pela frase", "http", &apperr.Error{Kind: apperr.KindConflict, Msg: "frase fixa", Causa: causa}, "http.conflito_com_causa", "frase fixa"},
		{"conflito agrupa pelo código", "mcp", &apperr.Error{Kind: apperr.KindConflict, Code: "cod", Msg: "frase", Causa: causa}, "mcp.conflito_com_causa", "cod"},
		{"outro tipo", "mcp", &apperr.Error{Kind: apperr.KindForbidden, Msg: "negado", Causa: causa}, "mcp.erro_com_causa", "tipo-4"},
	}
	for i, c := range casos {
		observ.CausaDoErro(ctx, c.canal, c.e)
		ev := eventos.Eventos()
		if len(ev) != i+1 {
			t.Fatalf("%s: esperava %d eventos, veio %d", c.nome, i+1, len(ev))
		}
		got := ev[i]
		if got.Transaction != c.operacao || !reflect.DeepEqual(got.Fingerprint[:3], []string{"{{ default }}", c.operacao, c.tipo}) {
			t.Fatalf("%s: operação/agrupamento errados: %q %v", c.nome, got.Transaction, got.Fingerprint)
		}
	}
	observ.CausaDoErro(ctx, "mcp", &apperr.Error{Kind: apperr.KindInvalid, Msg: "x"})
	observ.CausaDoErro(ctx, "mcp", nil)
	// a falha de infraestrutura já foi ao Sentry por quem criou o erro (ROB-67): aqui só o log
	observ.CausaDoErro(ctx, "http", &apperr.Error{Kind: apperr.KindUnavailable, Msg: "fora", Causa: causa})
	if n := len(eventos.Eventos()); n != len(casos) {
		t.Fatalf("erro sem causa, ou Unavailable, avisou o Sentry: %d eventos", n)
	}
}

// SEG-11: a causa de baixo (texto de erro do banco com o valor da linha) vai ao log mascarada, pela mesma lista do Sentry.
func TestCausaDoErroMascaraOLog(t *testing.T) {
	var buf bytes.Buffer
	antes := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(antes) })
	causa := errors.New("Key (email)=(maria.privada@nitrous.test) cpf 529.982.247-25 tel (11) 98765-4321")
	observ.CausaDoErro(context.Background(), "http", &apperr.Error{Kind: apperr.KindUnavailable, Msg: "fora", Causa: causa})
	log := buf.String()
	for _, vaza := range []string{"maria.privada", "529.982.247-25", "98765-4321"} {
		if strings.Contains(log, vaza) {
			t.Fatalf("o log trouxe %q: %s", vaza, log)
		}
	}
	if !strings.Contains(log, "[e-mail]") || !strings.Contains(log, "[documento]") {
		t.Fatalf("o log não trouxe as marcas: %s", log)
	}
}

// SEG-11: o handler do processo mascara todo erro e todo texto, e mantém o que ajuda a depurar.
func TestHandlerDoProcessoMascaraErro(t *testing.T) {
	var buf bytes.Buffer
	l := slog.New(registro.Novo(slog.NewJSONHandler(&buf, nil)))
	l.Error("falha", "err", errors.New(`ERROR: duplicate key value violates unique constraint "clientes_email_uk" (SQLSTATE 23505) Key (email)=(maria.privada@nitrous.test) já existe`), "erro", "cpf 529.982.247-25", "tenant", "0b9c1f2e-1111-4222-8333-444455556666")
	log := buf.String()
	if strings.Contains(log, "maria.privada") || strings.Contains(log, "529.982.247-25") {
		t.Fatalf("o log vazou dado pessoal: %s", log)
	}
	for _, fica := range []string{"clientes_email_uk", "SQLSTATE 23505", "0b9c1f2e-1111-4222-8333-444455556666", "[e-mail]", "[documento]"} {
		if !strings.Contains(log, fica) {
			t.Fatalf("o log perdeu %q: %s", fica, log)
		}
	}
}
