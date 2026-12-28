package pagseguro

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/adquirentes"
)

// TEST-100: eventoDe e metodoDe do PagBank. O valor zero cai para o valor original, a taxa de cancelamento não cancela nada e o
// evento que a tabela não conhece sai sem tipo (o chamador já descarta antes, mas o teste fixa o que a função faz).

func registro(kv map[string]string) map[string]any {
	m := map[string]any{}
	for k, v := range kv {
		m[k] = json.Number(v)
	}
	return m
}

func TestEventoDe(t *testing.T) {
	dia := time.Date(2026, 11, 16, 0, 0, 0, 0, time.UTC)
	dz := func(s string) decimal.Decimal { return decimal.RequireFromString(s) }
	for _, c := range []struct {
		nome       string
		evento     string
		m          map[string]string
		financeiro bool
		tipo       string
		valor      string
		cobrado    string
		cobranca   bool
	}{
		{"cancelamento", "6", map[string]string{"valor_total_transacao": "10.50"}, false, adquirentes.EvCancelamento, "10.50", "0", false},
		{"chargeback", "5", map[string]string{"valor_total_transacao": "20"}, false, adquirentes.EvChargeback, "20", "0", false},
		{"reembolso de chargeback", "35", map[string]string{"valor_total_transacao": "20"}, false, adquirentes.EvChargebackReemb, "20", "0", false},
		{"total zero usa o valor original", "6", map[string]string{"valor_total_transacao": "0", "valor_original_transacao": "30"}, false, adquirentes.EvCancelamento, "30", "0", false},
		{"total ausente usa o valor original", "5", map[string]string{"valor_original_transacao": "30"}, false, adquirentes.EvChargeback, "30", "0", false},
		{"os dois zerados", "6", map[string]string{}, false, adquirentes.EvCancelamento, "0", "0", false},
		{"valor negativo vira positivo", "6", map[string]string{"valor_total_transacao": "-12"}, false, adquirentes.EvCancelamento, "12", "0", false},
		{"financeiro marca quando cobra", "6", map[string]string{"valor_total_transacao": "10", "data_movimentacao": "2026-11-18"}, true, adquirentes.EvCancelamento, "10", "0", true},
		{"não financeiro ignora a data de movimentação", "6", map[string]string{"valor_total_transacao": "10", "data_movimentacao": "2026-11-18"}, false, adquirentes.EvCancelamento, "10", "0", false},
		{"taxa por cancelamento não cancela nada", "26", map[string]string{"valor_total_transacao": "10", "valor_parcela": "0.40", "data_movimentacao": "2026-11-18"}, true, adquirentes.EvCancelamento, "0", "0.40", true},
		{"taxa por cancelamento cai na intermediação", "26", map[string]string{"valor_total_transacao": "10", "taxa_intermediacao": "0.25"}, false, adquirentes.EvCancelamento, "0", "0.25", false},
		{"taxa por cancelamento sem nenhuma", "26", map[string]string{"valor_total_transacao": "10"}, false, adquirentes.EvCancelamento, "0", "0", false},
		{"evento desconhecido sai sem tipo", "99", map[string]string{"valor_total_transacao": "10"}, false, "", "10", "0", false},
	} {
		t.Run(c.nome, func(t *testing.T) {
			m := registro(c.m)
			if c.m["data_movimentacao"] != "" {
				m["data_movimentacao"] = c.m["data_movimentacao"] // data é texto no arquivo, não número
			}
			out := eventoDe(m, c.evento, "CH1", adquirentes.Credito, dia, c.financeiro)
			if len(out) != 1 || out[0].Chave != "CH1" || out[0].Metodo != adquirentes.Credito || len(out[0].Eventos) != 1 {
				t.Fatalf("%+v", out)
			}
			ev := out[0].Eventos[0]
			if ev.Tipo != c.tipo || !ev.Valor.Equal(dz(c.valor)) || !ev.Cobrado.Equal(dz(c.cobrado)) || !ev.Data.Equal(dia) || ev.Chave == "" {
				t.Fatalf("evento: %+v", ev)
			}
			if c.cobranca && ev.Cobranca.Format("2006-01-02") != "2026-11-18" || !c.cobranca && !ev.Cobranca.IsZero() {
				t.Fatalf("cobrança: %v", ev.Cobranca)
			}
		})
	}
}

func TestEventoDeChaveDistingueHoraEUR(t *testing.T) {
	dia := time.Date(2026, 11, 16, 0, 0, 0, 0, time.UTC)
	base := func(extra map[string]any) string {
		m := map[string]any{"valor_total_transacao": json.Number("5")}
		for k, v := range extra {
			m[k] = v
		}
		return eventoDe(m, "6", "CH", adquirentes.Credito, dia, false)[0].Eventos[0].Chave
	}
	a, b, c := base(nil), base(map[string]any{"hora_venda_ajuste": "101500"}), base(map[string]any{"codigo_ur": "UR1"})
	if a == b || a == c || b == c || base(nil) != a {
		t.Fatalf("a chave tem de mudar com a hora e a UR e ser estável: %q %q %q", a, b, c)
	}
}

func TestMetodoDe(t *testing.T) {
	for _, c := range []struct{ meio, esperado string }{
		{"3", adquirentes.Credito}, {"03", adquirentes.Credito}, {"12", adquirentes.Credito}, {"14", adquirentes.Credito}, {"16", adquirentes.Credito},
		{"8", adquirentes.Debito}, {"08", adquirentes.Debito}, {"13", adquirentes.Debito}, {"15", adquirentes.Debito}, {"17", adquirentes.Debito},
		{"11", ""}, {"2", ""}, {"02", ""}, // Pix e boleto ficam fora
		{"", ""}, {"99", ""}, {" 3", ""},
	} {
		if got := metodoDe(c.meio); got != c.esperado {
			t.Errorf("metodoDe(%q) = %q, esperava %q", c.meio, got, c.esperado)
		}
	}
}
