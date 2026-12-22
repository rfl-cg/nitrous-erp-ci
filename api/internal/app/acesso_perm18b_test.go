package app_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/pdfkit/pdfkittest"
)

// PERM-18b: «.imprimir» nasce igual ao «.ver». Quem imprime hoje segue imprimindo (compat e módulo ativo sem negação); só a negação
// explícita, com o módulo em «ativo», barra, e enviar ao cliente não passa pela trava.
func TestAcessoPERM18bImprimir(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	admin, email := h.empresa("Impressao Negada")
	ver := []string{"vendas.orcamentos.ver", "vendas.vendas.ver", "financeiro.receber.ver", "financeiro.receber.editar", "financeiro.pagar.ver", "financeiro.boletos.ver",
		"fiscal.notas.ver", "fiscal.nfse.ver", "estoque.compras.ver"}
	antes, _ := usuarioNoGrupo(t, h, admin, "Balcao", ver)
	tenant := tenantDe(t, h, email)
	id := uuid.NewString()
	rotas := []string{
		"/v1/orcamentos/" + id + "/impressao",
		"/v1/vendas/" + id + "/impressao",
		"/v1/financeiro/contas-a-receber/" + id + "/documento?modelo=recibo",
		"/v1/financeiro/contas-a-pagar/" + id + "/documento?modelo=recibo",
		"/v1/financeiro/boletos/" + id + "/pdf-banco",
		"/v1/fiscal/nfe/" + id + "/danfe",
		"/v1/fiscal/nfe/" + id + "/danfe/pdf",
		"/v1/fiscal/nfse/" + id + "/danfse",
		"/v1/compras-produtos/" + id + "/pedido-pdf",
	}
	barradas := func(c *client, quer bool) {
		t.Helper()
		for _, r := range rotas {
			res := c.do("GET", r, nil)
			if barrou := res.Status == http.StatusForbidden && strings.Contains(string(res.Body), "permissão para imprimir"); barrou != quer {
				t.Fatalf("%s: barrada=%v, esperava %v: %d %s", r, barrou, quer, res.Status, res.Body)
			}
		}
	}
	barradas(antes, false) // empresa que nunca mexeu
	todos := `{"vendas":"ativo","financeiro":"ativo","fiscal":"ativo","estoque":"ativo"}`
	modosPERM19(t, h, tenant, todos)
	barradas(antes, false) // módulos ativos, ninguém negou nada
	negar := []string{"vendas.orcamentos", "vendas.vendas", "financeiro.receber", "financeiro.pagar", "financeiro.boletos", "fiscal.notas", "fiscal.nfse", "estoque.compras"}
	for _, r := range negar {
		if _, err := h.db.Sys.Exec(ctx, `INSERT INTO usuario_ajustes (tenant_id, usuario_id, acao, efeito, motivo, por_id)
			SELECT u.tenant_id, u.id, $2, 'desliga', 'teste', u.id FROM users u JOIN grupos_acesso g ON g.id = u.grupo_id WHERE u.tenant_id = $1 AND g.nome = 'Balcao'`, tenant, r+".imprimir"); err != nil {
			t.Fatal(err)
		}
	}
	modosPERM19(t, h, tenant, `{}`)
	barradas(antes, false) // em compat a negação não vale
	modosPERM19(t, h, tenant, todos)
	barradas(antes, true)
	barradas(admin, false)
	// enviar ao cliente não é imprimir
	expect(t, antes.do("POST", "/v1/financeiro/contas-a-receber/"+id+"/recibo/email", map[string]any{"para": "cliente@nitrous.test"}), 404)
}

// PERM-18b: o PDF interno traz quem, empresa e quando no rodapé e na diagonal; sem a marca ligada, nada muda.
func TestAcessoPERM18bMarcaNoPDF(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	c, email := h.empresa("Marca Pdf")
	expect(t, c.do("POST", "/v1/clientes", clientePF("11144477735", "Cliente Marcado", "Salvador")), 201)
	tenant := tenantDe(t, h, email)
	texto := func() string {
		t.Helper()
		r := c.do("GET", "/v1/relatorios/clientes/exportar?formato=pdf&colunas=nome", nil)
		expect(t, r, 200)
		paginas, err := pdfkittest.Paginas(r.Body)
		if err != nil {
			t.Fatal(err)
		}
		return strings.Join(paginas, "\n")
	}
	if s := texto(); strings.Contains(s, "Admin Marca") {
		t.Fatal("sem a marca ligada o PDF não traz a pessoa")
	}
	modosPERM19(t, h, tenant, `{"relatorios":"ativo"}`)
	if s := texto(); strings.Contains(s, "Admin Marca") {
		t.Fatal("módulo ativo sem a marca não muda o PDF")
	}
	if _, err := h.db.Sys.Exec(ctx, `UPDATE acesso_config SET exportar_marca=true WHERE tenant_id=$1`, tenant); err != nil {
		t.Fatal(err)
	}
	var empresa string
	if err := h.db.Sys.QueryRow(ctx, `SELECT nome FROM tenants WHERE id=$1`, tenant).Scan(&empresa); err != nil {
		t.Fatal(err)
	}
	s := texto()
	if n := strings.Count(s, "Admin Marca"); n < 2 || !strings.Contains(s, empresa) {
		t.Fatalf("esperava pessoa e empresa no rodapé e na marca (%d): %s", n, s)
	}
}
