package eventos

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/getsentry/sentry-go"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/observ"
)

type consumidorComFalha struct{ panico bool }

func (consumidorComFalha) Nome() string { return "consumidor_teste" }

func (c consumidorComFalha) Tratar(context.Context, EventoSistema) error {
	if c.panico {
		panic("falha de teste")
	}
	return errors.New("falha de teste")
}

func TestDespachanteReportaUltimaTentativa(t *testing.T) {
	for _, caso := range []struct {
		nome  string
		nivel sentry.Level
	}{{"erro", sentry.LevelError}, {"panico", sentry.LevelFatal}} {
		t.Run(caso.nome, func(t *testing.T) {
			eventos := make(chan sentry.Event, 2)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				linhas := bufio.NewScanner(r.Body)
				linhas.Scan() // cabeçalho do envelope
				linhas.Scan() // cabeçalho do item
				var evento sentry.Event
				if !linhas.Scan() || json.Unmarshal(linhas.Bytes(), &evento) != nil {
					t.Error("envelope sem evento válido")
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				eventos <- evento
			}))
			defer srv.Close()
			t.Setenv("NITROUS_SENTRY_DSN", strings.Replace(srv.URL, "http://", "http://teste@", 1)+"/1")
			t.Setenv("NITROUS_SENTRY_TRACES_SAMPLE_RATE", "0")
			o, err := observ.Abrir(t.Context(), "test")
			if err != nil {
				t.Fatal(err)
			}
			ctx := o.Contexto(t.Context())
			x := Despachante{Cfg: ConfigPadrao()}
			c := consumidorComFalha{panico: caso.nivel == sentry.LevelFatal}
			tenantFinal := uuid.New()
			for _, ultima := range []bool{false, true} {
				relato := ctx
				if ultima {
					relato = authctx.With(ctx, authctx.Principal{TenantID: tenantFinal})
				}
				if err := x.tratar(ctx, relato, c, EventoSistema{UltimaTentativa: ultima}); err == nil {
					t.Error("consumidor deveria falhar")
				}
			}
			if err := o.Fechar(); err != nil {
				t.Fatal(err)
			}
			if len(eventos) != 1 {
				t.Fatalf("esperava um evento na última tentativa, recebi %d", len(eventos))
			}
			e := <-eventos
			if e.Level != caso.nivel || e.Tags["consumidor"] != c.Nome() || e.Transaction != "eventos.entrega" || e.Tags["tenant_id"] != tenantFinal.String() {
				t.Fatalf("evento inesperado: nível %s, operação %s, etiquetas %v", e.Level, e.Transaction, e.Tags)
			}
		})
	}
}
