package httpapi

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestLimparParaSuporte(t *testing.T) {
	entrada := map[string]any{
		"id": "0199aaaa-0000-7000-8000-000000000001", "numero": 52, "token": "abc123", "link": "https://erp.nitrous.test/publico/x",
		"observacoes": "segredo do cliente", "custo_final": "13.37", "centro_custo_nome": "Loja", "margem": 12.5,
		"destinatario": map[string]any{"documento": "52998224725", "email": "ana@nitrous.test", "telefone": "75991049960", "cep": "44001000", "logradouro": "Rua do Segredo", "numero": "4321"},
		"assinatura":   map[string]any{"cpf": "52998224725", "ip": "203.0.113.7", "user_agent": "NavegadorTeste/1.0", "assinado_em": "2026-11-09T10:00:00Z", "lat": -12.9},
		"descricao":    "Arroz 5 kg", "chave": "29261112345678000195550010000000011000000011", "cnpj": "11444777000161",
		"resumo": "ligar para (75) 99104-9960 ou ana@nitrous.test, CPF 529.982.247-25",
	}
	v, err := LimparParaSuporte("obter-venda", entrada)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(v)
	s := string(b)
	for _, proibido := range []string{"abc123", "/publico/", "segredo do cliente", "13.37", "12.5", "52998224725", "529.982.247-25", "ana@nitrous.test", "75991049960", "99104-9960",
		"44001000", "Rua do Segredo", "4321", "203.0.113.7", "NavegadorTeste", "-12.9"} {
		if strings.Contains(s, proibido) {
			t.Errorf("vazou %q: %s", proibido, s)
		}
	}
	for _, mantido := range []string{`"numero":52`, "Arroz 5 kg", "29261112345678000195550010000000011000000011", "11444777000161", `"centro_custo_nome":"Loja"`, "2026-11-09T10:00:00Z", TextoOcultoSuporte} {
		if !strings.Contains(s, mantido) {
			t.Errorf("sumiu %q: %s", mantido, s)
		}
	}
	v, _ = LimparParaSuporte("obter-conta-a-receber", map[string]any{"descricao": "aluguel do João"})
	if b, _ := json.Marshal(v); !strings.Contains(string(b), TextoOcultoSuporte) {
		t.Errorf("descrição do título aberta: %s", b)
	}
}

func TestBuscaPessoal(t *testing.T) {
	for _, q := range []map[string][]string{{"q": {"123.456.789-09"}}, {"q": {"991049960"}}, {"q": {"ana@nitrous.test"}}, {"documento": {"529"}}, {"telefone": {"75"}},
		{"descricao": {"aluguel"}}, {"campo": {"0199aaaa-0000-7000-8000-000000000001:azul"}}, {"valor_extra": {"529"}}, {"campo_extra_valor": {"ana"}}} {
		if !buscaPessoal(q) {
			t.Errorf("deveria recusar %v", q)
		}
	}
	for _, q := range []map[string][]string{{"q": {"Ana"}}, {"q": {"1520"}}, {"de": {"2026-11-09"}}, {"loja_id": {"00000000-0000-0000-0000-000000000001"}}, {"page": {"1"}, "per_page": {"100"}}, {"competencia": {"2026-11"}},
		{"numero": {"1520"}}, {"q": {"Arroz 5 kg"}}, {"campo_extra_id": {"0199aaaa-0000-7000-8000-000000000001"}}, {"descricao": {""}}} {
		if buscaPessoal(q) {
			t.Errorf("não deveria recusar %v", q)
		}
	}
}

func TestConsultaRecusada(t *testing.T) {
	// o Huma lê «documento=529» em todas estas; url.URL.Query() não devolve nada, e a recusa não pode depender dela
	for _, crua := range []string{"documento=529" + strings.Repeat("&", 10000), "documento=529;", "documento=529&x=%zz", "documento=529", "q=Ana&documento=529",
		"page=1" + strings.Repeat("&", consultaMaxParametros), "q=" + strings.Repeat("a", consultaMaxBytes),
		"q", "documento", "page=1&q", "q%3DAna"} {
		if !consultaRecusada(crua) {
			t.Errorf("deveria recusar %.60q (%d bytes)", crua, len(crua))
		}
	}
	for _, crua := range []string{"", "q=Ana", "q=", "q=Ana&", "q=Arroz+5+kg", "page=1&per_page=100", strings.Repeat("ids=00000000-0000-0000-0000-000000000001&", 150) + "page=1"} {
		if consultaRecusada(crua) {
			t.Errorf("não deveria recusar %.60q (%d bytes)", crua, len(crua))
		}
	}
}
