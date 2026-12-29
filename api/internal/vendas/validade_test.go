package vendas

import (
	"testing"
	"time"

	"nitrous/api/internal/platform/apperr"
)

// TEST-108: resolverValidade decide a data em que o orçamento deixa de valer. Sem relógio: a data do documento vem por parâmetro.

func diaUTC(a int, m time.Month, d int) time.Time { return time.Date(a, m, d, 0, 0, 0, 0, time.UTC) }

func ptrTexto(s string) *string { return &s }

func TestResolverValidadeOmitidaNaEdicaoMantem(t *testing.T) {
	f := apperr.Fields{}
	antes := &Pedido{ValidadeAte: "2026-12-20"}
	got := resolverValidade(f, PedidoInput{}, antes, ptrData(diaUTC(2026, 12, 1)), 15)
	if got == nil || !got.Equal(diaUTC(2026, 12, 20)) || f.Err() != nil {
		t.Fatalf("omitida na edição: %v (erro %v), queria 2026-12-20", got, f)
	}
	// O orçamento gravado sem validade segue sem validade: os dias da configuração não preenchem uma edição.
	f = apperr.Fields{}
	if got := resolverValidade(f, PedidoInput{}, &Pedido{}, ptrData(diaUTC(2026, 12, 1)), 15); got != nil || f.Err() != nil {
		t.Fatalf("edição sem validade gravada: %v (erro %v), queria nula", got, f)
	}
	// Texto gravado que não é data também não vira data.
	f = apperr.Fields{}
	if got := resolverValidade(f, PedidoInput{}, &Pedido{ValidadeAte: "lixo"}, nil, 0); got != nil || f.Err() != nil {
		t.Fatalf("validade gravada ilegível: %v (erro %v), queria nula", got, f)
	}
}

func TestResolverValidadeInformada(t *testing.T) {
	doc := ptrData(diaUTC(2026, 12, 1))
	casos := []struct {
		nome    string
		entrada *string
		antes   *Pedido
		dataDoc *time.Time
		quer    *time.Time
		erro    string
	}{
		{"depois da data do orçamento", ptrTexto("2026-12-10"), nil, doc, ptrData(diaUTC(2026, 12, 10)), ""},
		{"no mesmo dia do orçamento", ptrTexto("2026-12-01"), nil, doc, ptrData(diaUTC(2026, 12, 1)), ""},
		{"com espaços em volta", ptrTexto("  2026-12-10 "), nil, doc, ptrData(diaUTC(2026, 12, 10)), ""},
		{"anterior à data do orçamento", ptrTexto("2026-11-30"), nil, doc, nil, "A validade não pode ser anterior à data do orçamento."},
		{"antes da data na edição", ptrTexto("2026-11-30"), &Pedido{ValidadeAte: "2026-12-20"}, doc, nil, "A validade não pode ser anterior à data do orçamento."},
		{"sem data do orçamento não compara", ptrTexto("2020-01-01"), nil, nil, ptrData(diaUTC(2020, 1, 1)), ""},
		{"data inválida", ptrTexto("31/12/2026"), nil, doc, nil, "Data inválida (use AAAA-MM-DD)."},
		{"dia que não existe", ptrTexto("2027-02-29"), nil, doc, nil, "Data inválida (use AAAA-MM-DD)."},
	}
	for _, c := range casos {
		f := apperr.Fields{}
		got := resolverValidade(f, PedidoInput{ValidadeAte: c.entrada}, c.antes, c.dataDoc, 30)
		if c.erro != "" {
			if f["validade_ate"] != c.erro || got != nil {
				t.Errorf("%s: campo validade_ate = %q (data %v), queria o erro %q", c.nome, f["validade_ate"], got, c.erro)
			}
			continue
		}
		if f.Err() != nil || got == nil || !got.Equal(*c.quer) {
			t.Errorf("%s: %v (erro %v), queria %v", c.nome, got, f, c.quer)
		}
	}
}

func TestResolverValidadeVaziaRemove(t *testing.T) {
	// Informada vazia (ou só espaços) na edição: remove a validade, mesmo com os dias da configuração.
	for _, v := range []string{"", "   "} {
		f := apperr.Fields{}
		antes := &Pedido{ValidadeAte: "2026-12-20"}
		if got := resolverValidade(f, PedidoInput{ValidadeAte: ptrTexto(v)}, antes, ptrData(diaUTC(2026, 12, 1)), 15); got != nil || f.Err() != nil {
			t.Errorf("validade %q na edição: %v (erro %v), queria nula", v, got, f)
		}
	}
}

func TestResolverValidadeOrcamentoNovoSomaOsDiasDaConfiguracao(t *testing.T) {
	casos := []struct {
		nome    string
		dataDoc time.Time
		dias    int
		quer    time.Time
	}{
		{"15 dias no mesmo mês", diaUTC(2026, 12, 1), 15, diaUTC(2026, 12, 16)},
		{"vira o ano", diaUTC(2026, 12, 31), 1, diaUTC(2027, 1, 1)},
		{"29/02 + 365 dias cai em 28/02 do ano seguinte", diaUTC(2028, 2, 29), 365, diaUTC(2029, 2, 28)},
		{"29/02 + 366 dias cai em 01/03", diaUTC(2028, 2, 29), 366, diaUTC(2029, 3, 1)},
		{"28/02 de ano comum + 1 dia", diaUTC(2027, 2, 28), 1, diaUTC(2027, 3, 1)},
		{"29/02 + 1 dia", diaUTC(2028, 2, 29), 1, diaUTC(2028, 3, 1)},
		{"um dia antes da virada do ano bissexto", diaUTC(2027, 12, 31), 60, diaUTC(2028, 2, 29)},
	}
	for _, c := range casos {
		f := apperr.Fields{}
		dd := c.dataDoc
		got := resolverValidade(f, PedidoInput{}, nil, &dd, c.dias)
		if f.Err() != nil || got == nil || !got.Equal(c.quer) {
			t.Errorf("%s: %v (erro %v), queria %s", c.nome, got, f, c.quer.Format("2006-01-02"))
		}
		if got != nil && !c.dataDoc.Equal(dd) {
			t.Errorf("%s: a data do documento foi alterada para %s", c.nome, dd)
		}
	}
}

func TestResolverValidadeOrcamentoNovoNaoPreenche(t *testing.T) {
	doc := ptrData(diaUTC(2026, 12, 1))
	casos := []struct {
		nome    string
		in      PedidoInput
		dataDoc *time.Time
		dias    int
	}{
		{"dias = 0 não preenche", PedidoInput{}, doc, 0},
		{"dias negativos não preenchem", PedidoInput{}, doc, -5},
		{"sem data do orçamento", PedidoInput{}, nil, 15},
		{"com a validade em texto (ex.: 10 dias)", PedidoInput{Validade: "10 dias"}, doc, 15},
	}
	for _, c := range casos {
		f := apperr.Fields{}
		if got := resolverValidade(f, c.in, nil, c.dataDoc, c.dias); got != nil || f.Err() != nil {
			t.Errorf("%s: %v (erro %v), queria nula", c.nome, got, f)
		}
	}
	// Só espaços na validade em texto conta como sem validade em texto.
	f := apperr.Fields{}
	if got := resolverValidade(f, PedidoInput{Validade: "   "}, nil, doc, 15); got == nil || !got.Equal(diaUTC(2026, 12, 16)) {
		t.Errorf("validade em texto só com espaços: %v, queria 2026-12-16", got)
	}
}

// A data do documento chega sem hora (num.Data devolve meia-noite UTC): validade no próprio dia do orçamento vale, e o prazo
// da configuração vira o ano sem erro.
func TestResolverValidadePertoDaMeiaNoite(t *testing.T) {
	doc := diaUTC(2026, 12, 31)
	f := apperr.Fields{}
	got := resolverValidade(f, PedidoInput{}, nil, &doc, 1)
	if f.Err() != nil || got == nil || got.Format("2006-01-02") != "2027-01-01" {
		t.Errorf("novo + 1 dia: %v (erro %v), queria 2027-01-01", got, f)
	}
	f = apperr.Fields{}
	got = resolverValidade(f, PedidoInput{ValidadeAte: ptrTexto("2026-12-31")}, nil, &doc, 0)
	if f.Err() != nil || got == nil || got.Format("2006-01-02") != "2026-12-31" {
		t.Errorf("validade no próprio dia: %v (erro %v), queria 2026-12-31", got, f)
	}
}

// Defeito conhecido (latente): resolverValidade compara a validade (meia-noite) com a data do documento por instante. Se algum
// dia a data do documento chegar com hora (hoje chega sem: num.Data), a validade no próprio dia do orçamento é recusada.
// O teste fixa o comportamento de hoje; ver PENDENCIAS.md (TEST-108).
func TestDefeitoConhecidoValidadeDataDocComHora(t *testing.T) {
	doc := time.Date(2026, 12, 31, 23, 59, 59, 0, time.UTC)
	f := apperr.Fields{}
	got := resolverValidade(f, PedidoInput{ValidadeAte: ptrTexto("2026-12-31")}, nil, &doc, 0)
	if got != nil || f["validade_ate"] != "A validade não pode ser anterior à data do orçamento." {
		t.Fatalf("comportamento mudou: data %v, erro %v; se o defeito foi corrigido, troque este teste por um que exija o aceite", got, f)
	}
}

func ptrData(t time.Time) *time.Time { return &t }
