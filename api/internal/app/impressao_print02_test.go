package app_test

import (
	"bytes"
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
)

// PRINT-02: a impressão pela tela passa pelo mesmo guarda da exportação e recebe a identificação do PDF; a planilha do CRM grava a origem (o CSV de
// e-mails não muda). Com tudo desligado, nada muda.
func TestImpressaoRelatorioPrint02(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	c, email := h.empresa("Print Relatorio")
	a, _ := usuarioNoGrupo(t, h, c, "Responsavel", []string{"alcada.ver", "alcada.aprovar"})
	expect(t, c.do("POST", "/v1/clientes", clientePF("11144477735", "Cliente Impresso", "Salvador")), 201)
	tenant := tenantDe(t, h, email)

	const tela = "/v1/relatorios/clientes?colunas=nome"
	const impressao = "/v1/relatorios/clientes/impressao?colunas=nome"
	controlada := func(quer bool) {
		t.Helper()
		r := c.do("GET", tela, nil)
		expect(t, r, 200)
		if _, ok := r.M()["impressao_controlada"]; ok != quer {
			t.Fatalf("impressao_controlada = %v, quero %v", ok, quer)
		}
	}
	csvEmails := func() string {
		r := c.do("GET", "/v1/clientes/exportar-emails", nil)
		expect(t, r, 200)
		return string(r.Body)
	}
	temOrigem := func(path string) bool {
		t.Helper()
		r := c.do("GET", path, nil)
		expect(t, r, 200)
		x, err := excelize.OpenReader(bytes.NewReader(r.Body))
		if err != nil {
			t.Fatal(err)
		}
		defer x.Close()
		v, err := x.GetCellValue("Origem", "A1")
		return err == nil && strings.HasPrefix(v, "Admin Print")
	}
	const crm = "/v1/crm-campo/oportunidades/exportar?formato=xlsx"

	// tudo desligado: como antes
	controlada(false)
	antes := csvEmails()
	if strings.Contains(antes, "Exportado por") || temOrigem(crm) {
		t.Fatal("sem identificação ligada não se grava origem")
	}

	modosPERM19(t, h, tenant, `{"relatorios":"ativo","cadastros":"ativo"}`)
	controlada(false) // ativo sem política nenhuma
	if _, err := h.db.Sys.Exec(ctx, `UPDATE acesso_config SET exportar_marca=true WHERE tenant_id=$1`, tenant); err != nil {
		t.Fatal(err)
	}
	controlada(true)
	r := c.do("GET", impressao, nil)
	expect(t, r, 200)
	origem, _ := r.M()["origem"].(string)
	if !strings.HasPrefix(origem, "Admin Print Relatorio · ") {
		t.Fatalf("origem: %q", origem)
	}
	var trilha int
	if err := h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE tenant_id=$1 AND entidade='exportacao' AND dados->>'impressao'='true'`, tenant).Scan(&trilha); err != nil || trilha != 1 {
		t.Fatalf("trilha da impressão: %d %v", trilha, err)
	}
	if got := csvEmails(); got != antes { // o CSV continua só com nome e e-mail: uma linha a mais quebraria a importação em outra ferramenta
		t.Fatalf("o CSV de e-mails mudou com a identificação ligada: %s", got)
	}
	if !temOrigem(crm) {
		t.Fatal("planilha do CRM sem a aba Origem")
	}
	// carteira em risco tem consulta própria: a tela recebe o mesmo sinal e imprime pela rota do relatório
	cart := c.do("GET", "/v1/clientes/carteira-em-risco", nil)
	expect(t, cart, 200)
	if cart.M()["impressao_controlada"] != true {
		t.Fatalf("carteira sem o sinal: %v", cart.M())
	}
	expect(t, c.do("GET", "/v1/relatorios/carteira-em-risco/impressao?loja_id=todas&situacao=risco", nil), 200)
	// personalizado montado na tela
	receita := entradaPers("Impressão", "eu", defVendas(nil))
	p := c.do("POST", "/v1/relatorios-personalizados/impressao", receita)
	expect(t, p, 200)
	if o, _ := p.M()["origem"].(string); !strings.HasPrefix(o, "Admin Print") {
		t.Fatalf("origem do personalizado: %s", p.Body)
	}

	// aprovação: vale para o mesmo conteúdo da exportação, uma vez
	if _, err := h.db.Sys.Exec(ctx, `UPDATE acesso_config SET exportar_aprovar_acima=0 WHERE tenant_id=$1`, tenant); err != nil {
		t.Fatal(err)
	}
	pedir := func() resp {
		req, _ := http.NewRequest("GET", h.srv.URL+impressao, nil)
		req.Header.Set("Authorization", "Bearer "+c.token)
		req.Header.Set("X-Motivo-Exportacao", "Conferência")
		return c.send(req)
	}
	expect(t, c.do("GET", impressao, nil), 422)
	expect(t, pedir(), 409)
	expect(t, c.do("POST", "/v1/relatorios/clientes/aprovacao?colunas=nome", map[string]string{"motivo": "Conferência"}), 204)
	var id string
	if err := h.db.Sys.QueryRow(ctx, `SELECT id::text FROM aprovacoes WHERE tenant_id=$1 AND tipo='exportacao' ORDER BY solicitada_em DESC LIMIT 1`, tenant).Scan(&id); err != nil {
		t.Fatal(err)
	}
	expect(t, a.do("POST", "/v1/aprovacoes/"+id+"/aprovar", map[string]any{}), 200)
	expect(t, pedir(), 200)
	expect(t, pedir(), 409)
}
