package integracoes

import (
	"reflect"
	"testing"
	"time"
)

// TEST-121: os «fatos» da ficha de uma integração (contagem de conexões, ambiente, última sincronização, validade do certificado).

func hora(s string) *time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}
	return &t
}

func TestFatos(t *testing.T) {
	ok := resumo{Estado: "conectada", Ambiente: "producao"}
	sand := resumo{Estado: "conectada", Ambiente: "sandbox"}
	erro := resumo{Estado: "erro", Ambiente: "producao"}
	recon := resumo{Estado: "reconectar", Ambiente: "producao"}
	casos := []struct {
		nome string
		m    metadado
		rs   []resumo
		quer []IntegFato
	}{
		{"sem conexão não tem fato", metadado{Fonte: FonteGenerica}, nil, []IntegFato{}},
		{"lista vazia não tem fato", metadado{Fonte: FonteBancos}, []resumo{}, []IntegFato{}},
		{"genérica: conexões e ambiente da primeira", metadado{Fonte: FonteGenerica}, []resumo{sand, ok},
			[]IntegFato{{"Conexões", "2"}, {"Ambiente", "Teste (sandbox)"}}},
		{"genérica em produção", metadado{Fonte: FonteGenerica}, []resumo{ok},
			[]IntegFato{{"Conexões", "1"}, {"Ambiente", "Produção"}}},
		{"ambiente desconhecido vale produção", metadado{Fonte: FonteGenerica}, []resumo{{Estado: "conectada", Ambiente: ""}},
			[]IntegFato{{"Conexões", "1"}, {"Ambiente", "Produção"}}},
		{"banco: contas e ambiente", metadado{Fonte: FonteBancos}, []resumo{sand},
			[]IntegFato{{"Contas", "1"}, {"Ambiente", "Teste (sandbox)"}}},
		{"canais: só conexões", metadado{Fonte: FonteCanais}, []resumo{ok, ok, ok},
			[]IntegFato{{"Conexões", "3"}}},
		{"nativo: só conexões", metadado{Fonte: FonteNativo}, []resumo{ok}, []IntegFato{{"Conexões", "1"}}},
		{"arquivo: só conexões", metadado{Fonte: FonteArquivo}, []resumo{ok}, []IntegFato{{"Conexões", "1"}}},
		{"«reconectar» também conta como erro", metadado{Fonte: FonteCanais}, []resumo{ok, recon},
			[]IntegFato{{"Conexões", "2 (1 conectada, 1 com erro)"}}},
		{"banco com erro", metadado{Fonte: FonteBancos}, []resumo{erro, ok, ok},
			[]IntegFato{{"Contas", "3 (2 conectadas, 1 com erro)"}, {"Ambiente", "Produção"}}},
		{"todas com erro", metadado{Fonte: FonteGenerica}, []resumo{erro, recon},
			[]IntegFato{{"Conexões", "2 (0 conectadas, 2 com erro)"}, {"Ambiente", "Produção"}}},
		{"última sincronização é a mais recente", metadado{Fonte: FonteCanais},
			[]resumo{{Estado: "conectada", UltimaSync: hora("2026-03-01T10:00:00Z")}, {Estado: "conectada"}, {Estado: "conectada", UltimaSync: hora("2026-03-02T08:30:00Z")}, {Estado: "conectada", UltimaSync: hora("2026-02-28T23:59:59Z")}},
			[]IntegFato{{"Conexões", "4"}, {"Última sincronização", "2026-03-02T08:30:00Z"}}},
		{"validade é a mais cedo, só a data", metadado{Fonte: FonteCanais},
			[]resumo{{Estado: "conectada", Validade: hora("2027-06-30T23:00:00Z")}, {Estado: "conectada", Validade: hora("2026-12-31T12:00:00Z")}, {Estado: "conectada"}},
			[]IntegFato{{"Conexões", "3"}, {"Certificado válido até", "2026-12-31"}}},
		{"os dois, na ordem: sincronização e depois validade", metadado{Fonte: FonteGenerica},
			[]resumo{{Estado: "conectada", Ambiente: "sandbox", UltimaSync: hora("2026-03-02T08:30:00Z"), Validade: hora("2026-12-31T12:00:00Z")}},
			[]IntegFato{{"Conexões", "1"}, {"Ambiente", "Teste (sandbox)"}, {"Última sincronização", "2026-03-02T08:30:00Z"}, {"Certificado válido até", "2026-12-31"}}},
	}
	for _, c := range casos {
		if got := fatos(c.m, c.rs); !reflect.DeepEqual(got, c.quer) {
			t.Errorf("%s:\n got  %v\n quer %v", c.nome, got, c.quer)
		}
	}
}

// A lista nunca é nula: a tela itera sobre ela e o OpenAPI promete um array.
func TestFatosNuncaNulo(t *testing.T) {
	if got := fatos(metadado{Fonte: FonteGenerica}, nil); got == nil {
		t.Error("fatos sem conexão devolveu nil, quer lista vazia")
	}
}

// UX-70: «conectada» concorda com a quantidade de conectadas (1 no singular, 2 no plural).
func TestFatosContagemConcordaComONumero(t *testing.T) {
	casos := []struct {
		rs   []resumo
		quer string
	}{
		{[]resumo{{Estado: "conectada"}, {Estado: "erro"}}, "2 (1 conectada, 1 com erro)"},
		{[]resumo{{Estado: "conectada"}, {Estado: "conectada"}, {Estado: "erro"}}, "3 (2 conectadas, 1 com erro)"},
	}
	for _, c := range casos {
		got := fatos(metadado{Fonte: FonteCanais}, c.rs)
		if quer := []IntegFato{{"Conexões", c.quer}}; !reflect.DeepEqual(got, quer) {
			t.Errorf("fatos = %v, quer %v", got, quer)
		}
	}
}
