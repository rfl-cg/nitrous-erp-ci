package app_test

import (
	"bytes"
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/xuri/excelize/v2"

	"nitrous/api/internal/platform/acesso"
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
		"/v1/financeiro/boletos/" + id, // boleto local: a tela imprime a partir dele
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
	zip := antes.do("POST", "/v1/fiscal/nfe/danfes/pdf", map[string]any{"ids": []string{id}})
	if zip.Status != http.StatusForbidden || !strings.Contains(string(zip.Body), "permissão para imprimir") {
		t.Fatalf("zip de DANFEs: %d %s", zip.Status, zip.Body)
	}
	// enviar ao cliente não é imprimir
	expect(t, antes.do("POST", "/v1/financeiro/contas-a-receber/"+id+"/recibo/email", map[string]any{"para": "cliente@nitrous.test"}), 404)
}

// PERM-18b: a origem do arquivo diz quem, de que empresa e quando. É o mesmo texto que o PDF leva no rodapé e na marca d'água
// (o desenho é conferido em platform/planilha e no recall).
func TestAcessoPERM18bOrigemComEmpresa(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	c, email := h.empresa("Marca Origem")
	expect(t, c.do("POST", "/v1/clientes", clientePF("11144477735", "Cliente Marcado", "Salvador")), 201)
	tenant := tenantDe(t, h, email)
	modosPERM19(t, h, tenant, `{"relatorios":"ativo"}`)
	if _, err := h.db.Sys.Exec(ctx, `UPDATE acesso_config SET exportar_marca=true WHERE tenant_id=$1`, tenant); err != nil {
		t.Fatal(err)
	}
	var empresa string
	if err := h.db.Sys.QueryRow(ctx, `SELECT nome FROM tenants WHERE id=$1`, tenant).Scan(&empresa); err != nil {
		t.Fatal(err)
	}
	r := c.do("GET", "/v1/relatorios/clientes/exportar?colunas=nome", nil)
	expect(t, r, 200)
	x, err := excelize.OpenReader(bytes.NewReader(r.Body))
	if err != nil {
		t.Fatal(err)
	}
	defer x.Close()
	origem, err := x.GetCellValue("Origem", "A1")
	if err != nil || !strings.HasPrefix(origem, "Admin Marca Origem · "+empresa+" · ") {
		t.Fatal(origem, err)
	}
	// a identificação do papel é achada nos Logs do sistema
	partes := strings.Split(origem, " · ")
	ident := partes[len(partes)-1]
	logs := c.do("GET", "/v1/relatorios/logs?descricao="+ident, nil)
	expect(t, logs, 200)
	if !strings.Contains(string(logs.Body), "exportacao · exportada · "+ident) {
		t.Fatalf("Logs sem a identificação %s: %s", ident, logs.Body)
	}
}

// A chave de API e o agente OAuth levam a negação de quem os criou.
func TestAcessoPERM18bChaveEOAuth(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	admin, email := oauthEmpresa(h, "Impressao Agente")
	tenant := tenantDe(t, h, email)
	chave := h.sessaoMCP(t, admin)
	oauth, err := mcpSession(t, h, oauthAccess(t, admin, oauthPedido(t, admin))["access_token"].(string)) // mcp-sessao:ok token de OAuth, não chave de API
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { oauth.Close() })
	id := uuid.NewString()
	chamadas := []struct {
		nome string
		args map[string]any
	}{
		{"baixar_danfe_pdf", map[string]any{"id": id, "modelo": 55}},
		{"baixar_danfse_pdf", map[string]any{"id": id}},
		{"documento_recibo", map[string]any{"tipo": "receber", "id": id}},
	}
	barradas := func(quer bool) {
		t.Helper()
		for quem, s := range map[string]*mcp.ClientSession{"chave": chave, "oauth": oauth} {
			for _, ch := range chamadas {
				res, err := s.CallTool(ctx, &mcp.CallToolParams{Name: ch.nome, Arguments: ch.args})
				if err != nil {
					t.Fatal(quem, ch.nome, err)
				}
				if txt := textoMCP(res); !res.IsError || strings.Contains(txt, "permissão para imprimir") != quer {
					t.Fatalf("%s %s: esperava barrada=%v: %s", quem, ch.nome, quer, txt)
				}
			}
		}
	}
	barradas(false)
	for _, r := range []string{"fiscal.notas", "fiscal.nfse", "financeiro.receber", "financeiro.pagar"} {
		if _, err := h.db.Sys.Exec(ctx, `INSERT INTO usuario_ajustes (tenant_id, usuario_id, acao, efeito, motivo, por_id)
			SELECT tenant_id, id, $2, 'desliga', 'teste', id FROM users WHERE tenant_id = $1`, tenant, r+".imprimir"); err != nil {
			t.Fatal(err)
		}
	}
	modosPERM19(t, h, tenant, `{"financeiro":"ativo","fiscal":"ativo"}`)
	barradas(true)
}

// PERM-25 com PERM-18b: quem lê por delegação não imprime se o delegante não imprime.
func TestAcessoPERM18bDelegacao(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	dono, email := h.empresa("Impressao Delegada")
	tenant := tenantDe(t, h, email)
	delegante, _ := usuarioNoGrupo(t, h, dono, "Quem delega", []string{"vendas.vendas.ver", "alcada.ver"})
	delegado, _ := usuarioNoGrupo(t, h, dono, "Quem recebe", []string{"alcada.ver"})
	usuario := func(grupo string) (id uuid.UUID) {
		t.Helper()
		if err := h.db.Sys.QueryRow(ctx, `SELECT u.id FROM users u JOIN grupos_acesso g ON g.id = u.grupo_id WHERE g.nome = $1 AND u.tenant_id = $2`, grupo, tenant).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	de, para := usuario("Quem delega"), usuario("Quem recebe")
	modosPERM19(t, h, tenant, `{"delegacao":"ativo","vendas":"ativo"}`)
	expect(t, delegante.do("POST", "/v1/delegacoes", map[string]any{"para_usuario_id": para.String(), "acoes": []string{"vendas.vendas.ver"}, "motivo": "Férias do gerente",
		"fim": time.Now().Add(48 * time.Hour).UTC().Format(time.RFC3339)}), 201)
	rota := "/v1/vendas/" + uuid.NewString() + "/impressao"
	expect(t, delegado.do("GET", rota, nil), 404) // delegante imprime: o delegado também
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO usuario_ajustes (tenant_id, usuario_id, acao, efeito, motivo, por_id) VALUES ($1, $2, 'vendas.vendas.imprimir', 'desliga', 'teste', $2)`, tenant, de); err != nil {
		t.Fatal(err)
	}
	modosPERM19(t, h, tenant, `{"delegacao":"ativo","*":"ativo"}`)
	expect(t, delegante.do("GET", rota, nil), 403)
	r := delegado.do("GET", rota, nil)
	if r.Status != http.StatusForbidden || !strings.Contains(string(r.Body), "permissão para imprimir") {
		t.Fatalf("delegado: %d %s", r.Status, r.Body)
	}
}

// Em «sombra» ninguém é barrado, mas quem perderia a impressão é registrado como nas demais permissões.
func TestAcessoPERM18bSombra(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	admin, email := h.empresa("Impressao Sombra")
	tenant := tenantDe(t, h, email)
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO usuario_ajustes (tenant_id, usuario_id, acao, efeito, motivo, por_id)
		SELECT tenant_id, id, 'vendas.vendas.imprimir', 'desliga', 'teste', id FROM users WHERE tenant_id = $1`, tenant); err != nil {
		t.Fatal(err)
	}
	modosPERM19(t, h, tenant, `{"vendas":"sombra"}`)
	chave := [2]string{"vendas", acesso.MotivoSombraMaisRestrita}
	antes := acesso.DivergenciasSombraTotal()[chave]
	expect(t, admin.do("GET", "/v1/vendas/"+uuid.NewString()+"/impressao", nil), 404)
	if depois := acesso.DivergenciasSombraTotal()[chave]; depois != antes+1 {
		t.Fatalf("divergências de impressão: %d, esperava %d", depois, antes+1)
	}
}

// A negação herdada do delegante entra na mesma lista das do delegado, que Can lê por busca binária: fora de ordem, uma negação
// sem relação (aqui, ver custos) deixava de valer. «cadastros.clientes.imprimir» vem antes de «relatorios.custos.ver».
func TestAcessoPERM18bDelegacaoNaoFuraOutraNegacao(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	dono, email := h.empresa("Impressao Ordem")
	tenant := tenantDe(t, h, email)
	x := montarVendas(t, dono)
	v := dono.do("POST", "/v1/vendas", map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}}})
	expect(t, v, 201)
	delegante, _ := usuarioNoGrupo(t, h, dono, "Delega clientes", []string{"cadastros.clientes.ver", "alcada.ver"})
	delegado, _ := usuarioNoGrupo(t, h, dono, "Sem custos", []string{"vendas.vendas.ver", "relatorios.custos.ver", "alcada.ver"})
	usuario := func(grupo string) (id uuid.UUID) {
		t.Helper()
		if err := h.db.Sys.QueryRow(ctx, `SELECT u.id FROM users u JOIN grupos_acesso g ON g.id = u.grupo_id WHERE g.nome = $1 AND u.tenant_id = $2`, grupo, tenant).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	de, para := usuario("Delega clientes"), usuario("Sem custos")
	for quem, acao := range map[uuid.UUID]string{de: "cadastros.clientes.imprimir", para: "relatorios.custos.ver"} {
		if _, err := h.db.Sys.Exec(ctx, `INSERT INTO usuario_ajustes (tenant_id, usuario_id, acao, efeito, motivo, por_id) VALUES ($1, $2, $3, 'desliga', 'teste', $2)`, tenant, quem, acao); err != nil {
			t.Fatal(err)
		}
	}
	modosPERM19(t, h, tenant, `{"delegacao":"ativo","*":"ativo"}`)
	expect(t, delegante.do("POST", "/v1/delegacoes", map[string]any{"para_usuario_id": para.String(), "acoes": []string{"cadastros.clientes.ver"}, "motivo": "Férias do gerente",
		"fim": time.Now().Add(48 * time.Hour).UTC().Format(time.RFC3339)}), 201)
	r := delegado.do("GET", "/v1/vendas/"+v.M()["id"].(string), nil)
	expect(t, r, 200)
	if m := r.M(); m["custo_visivel"] != false || m["custo_total"] != "" || m["lucro"] != "" {
		t.Fatalf("custo vazou com a delegação: %v", m)
	}
	var me struct {
		Negadas []string `json:"permissoes_negadas"`
	}
	delegado.do("GET", "/v1/auth/me", nil).JSON(&me)
	if !slices.IsSorted(me.Negadas) || !slices.Contains(me.Negadas, "cadastros.clientes.imprimir") || !slices.Contains(me.Negadas, "relatorios.custos.ver") {
		t.Fatalf("negações: %v", me.Negadas)
	}
}
