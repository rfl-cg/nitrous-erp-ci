package app_test

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/platform/pdfkit/pdfkittest"
)

// VENDA-77B e REGRAS-78: o limite no extrato do cliente (tela, MCP e PDF) considera a empresa toda, também para quem atende só
// algumas lojas, e nada para quem ficou sem loja.
func TestVenda77BLimiteNoExtratoPorLojasDaPessoa(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "Extrato Limite")
	b := montarFin(t, x.admin)
	dados := clientePJ("11444777000161", "Cliente Com Limite")
	dados["limite_credito"] = "1000,00"
	r := x.admin.do("POST", "/v1/clientes", dados)
	expect(t, r, 201)
	cli := r.M()["id"].(string)
	expect(t, x.admin.do("POST", "/v1/financeiro/contas-a-receber", b.receber(map[string]any{"pessoa_id": cli, "competencia": "2026-11-02", "valor": "100,00"})), 201)
	bB := b
	bB.conta = contaNaLoja(t, x.adminB, "Banco Loja B")
	expect(t, x.adminB.do("POST", "/v1/financeiro/contas-a-receber", bB.receber(map[string]any{"pessoa_id": cli, "competencia": "2026-11-03", "valor": "70,00"})), 201)

	semLojas := usuarioComLojas(t, h, x.admin, "Sem Lojas", gruposAmplos, []string{x.lojaA})
	// a API exige ao menos uma loja no cadastro: os vínculos saem do banco (a permissão lê user_lojas a cada requisição)
	execSys(t, h, `DELETE FROM user_lojas WHERE user_id IN (SELECT id FROM users WHERE email LIKE 'semlojas%@nitrous.test')`)

	type limite struct {
		EmUso      string  `json:"em_uso"`
		Disponivel *string `json:"disponivel"`
	}
	confere := func(onde string, l *limite, emUso, disponivel string) {
		t.Helper()
		if l == nil || l.Disponivel == nil || l.EmUso != emUso || *l.Disponivel != disponivel {
			got, _ := json.Marshal(l)
			t.Errorf("%s: esperava em uso %s e disponível %s, veio %s", onde, emUso, disponivel, got)
		}
	}
	const periodo = "de=2026-11-01&ate=2026-11-30"
	emUsoNoPDF := regexp.MustCompile(`\(Em uso\)[^(]*\(R\$ ([0-9.,]+)\)`)

	for _, caso := range []struct {
		nome                   string
		c                      *client
		emUso, disponivel, pdf string
	}{
		{"todas as lojas", x.admin, "170.00", "830.00", "170,00"},
		{"vinculado às duas lojas", x.ambas, "170.00", "830.00", "170,00"},
		{"só a loja A", x.soA, "170.00", "830.00", "170,00"}, // REGRAS-78: o usado no limite é o da empresa toda
		{"sem loja", semLojas, "0.00", "1000.00", "0,00"},
	} {
		// a pessoa sem loja pode ser recusada antes de chegar ao extrato; se não for, não vê valor de loja nenhuma
		recusaOK := caso.c == semLojas

		r := caso.c.do("GET", "/v1/pessoas/"+cli+"/extrato?"+periodo, nil)
		if recusaOK && r.Status >= 400 && r.Status < 500 {
			continue
		}
		expect(t, r, 200)
		var e struct {
			Limite *limite `json:"limite"`
		}
		r.JSON(&e)
		confere(caso.nome+" (HTTP)", e.Limite, caso.emUso, caso.disponivel)

		r = caso.c.do("GET", "/v1/pessoas/"+cli+"/extrato/arquivo?formato=pdf&"+periodo, nil)
		expect(t, r, 200)
		paginas, err := pdfkittest.Paginas(r.Body)
		if err != nil {
			t.Fatal(err)
		}
		if m := emUsoNoPDF.FindStringSubmatch(strings.Join(paginas, "\n")); m == nil || m[1] != caso.pdf {
			t.Errorf("%s (PDF): esperava em uso %s, veio %q", caso.nome, caso.pdf, m)
		}

		s := h.sessaoMCPNome(t, caso.c, "extrato "+caso.nome, "mcp:read")
		res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: "extrato_pessoa", Arguments: map[string]any{"pessoa_id": cli, "de": "2026-11-01", "ate": "2026-11-30"}})
		if err != nil || res.IsError {
			t.Fatalf("%s (MCP): %v %s", caso.nome, err, textoMCP(res))
		}
		e.Limite = nil
		if err := json.Unmarshal([]byte(textoMCP(res)), &e); err != nil {
			t.Fatalf("%s (MCP): %v %s", caso.nome, err, textoMCP(res))
		}
		confere(caso.nome+" (MCP)", e.Limite, caso.emUso, caso.disponivel)
	}
}
