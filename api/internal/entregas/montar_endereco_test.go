package entregas

import (
	"strings"
	"testing"
)

func TestMontarEndereco(t *testing.T) {
	casos := []struct{ nome, lg, nu, ba, ci, uf, quer string }{
		{"completo", "Rua das Flores", "123", "Centro", "Campinas", "SP", "Rua das Flores 123, Centro, Campinas - SP"},
		{"sem número", "Rua das Flores", "", "Centro", "Campinas", "SP", "Rua das Flores, Centro, Campinas - SP"},
		{"sem bairro", "Rua das Flores", "123", "", "Campinas", "SP", "Rua das Flores 123, Campinas - SP"},
		{"só cidade e UF", "", "", "", "Campinas", "SP", "Campinas - SP"},
		{"só UF", "", "", "", "", "SP", "SP"},
		{"tudo vazio", "", "", "", "", "", ""},
		{"sem UF", "Rua das Flores", "123", "Centro", "Campinas", "", "Rua das Flores 123, Centro, Campinas"},
		{"com espaços", "  Rua das Flores ", " 123 ", "  Centro", " Campinas ", " SP ", "Rua das Flores 123, Centro, Campinas - SP"},
		{"só UF com espaços", " ", " ", " ", " ", " SP ", "SP"},
		{"só número e UF", "", "45", "", "", "RJ", "45 - RJ"},
	}
	for _, c := range casos {
		if got := montarEndereco(c.lg, c.nu, c.ba, c.ci, c.uf); got != c.quer {
			t.Errorf("%s: montarEndereco = %q, quer %q", c.nome, got, c.quer)
		}
	}
}

func TestLinkMapa(t *testing.T) {
	lat, lng := -22.9, -47.06
	casos := []struct {
		nome, end, cep string
		lat, lng       *float64
		quer           string // prefixo; vazio = sem link
	}{
		{"porta guardada", "SP", "", &lat, &lng, "https://www.openstreetmap.org/directions?to=-22.900000%2C-47.060000"},
		{"endereço completo", "Rua A 1, Campinas - SP", "13000000", nil, nil, "https://www.openstreetmap.org/search?query=Rua+A+1%2C+Campinas+-+SP+13000000"},
		{"só cidade e UF", "Campinas - SP", "", nil, nil, "https://www.openstreetmap.org/search?query=Campinas+-+SP"},
		{"vazio", "", "", nil, nil, ""},
		{"só espaços", "  ", "", nil, nil, ""},
		{"só UF", "SP", "", nil, nil, ""},
		{"só UF com espaços", " SP ", " ", nil, nil, ""},
		{"só UF com CEP (a busca pelo CEP ainda acha)", "SP", "13000000", nil, nil, "https://www.openstreetmap.org/search?query=SP+13000000"},
		{"nome curto que não é UF", "Rua X", "", nil, nil, "https://www.openstreetmap.org/search?query=Rua+X"},
	}
	for _, c := range casos {
		got := linkMapa(c.end, c.cep, c.lat, c.lng)
		if c.quer == "" && got != "" || c.quer != "" && !strings.HasPrefix(got, c.quer) {
			t.Errorf("%s: linkMapa = %q, quer %q", c.nome, got, c.quer)
		}
	}
}

// O texto que o motorista lê nunca começa com « - »: o endereço só com UF é a sigla, e dela não sai link de busca.
func TestEnderecoSoUFNaoComecaComTraco(t *testing.T) {
	e := montarEndereco("", "", "", "", "SP")
	if strings.HasPrefix(e, " ") || strings.HasPrefix(e, "-") {
		t.Fatalf("endereço só com UF = %q", e)
	}
	if l := linkMapa(e, "", nil, nil); l != "" {
		t.Fatalf("link de endereço só com UF = %q, quer vazio", l)
	}
}
