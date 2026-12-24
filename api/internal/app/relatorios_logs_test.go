package app_test

import (
	"context"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"strings"
	"testing"
)

func TestRelatoriosLogs(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "R13")
	c := x.admin
	r := c.do("POST", "/v1/clientes", clientePF("52998224725", "Cliente R13", "Salvador"))
	expect(t, r, 201)
	id := r.M()["id"].(string)
	var ip, loja, ator, acao string
	err := h.db.Sys.QueryRow(context.Background(), `SELECT ip,loja_id::text,ator_id::text,acao FROM audit_log WHERE entidade_id=$1 ORDER BY created_at DESC LIMIT 1`, id).Scan(&ip, &loja, &ator, &acao)
	if err != nil {
		t.Fatal(err)
	}
	if ip == "" || loja != x.lojaA {
		t.Fatalf("contexto: ip=%q loja=%q", ip, loja)
	}
	base := "/v1/relatorios/logs?de=2000-01-01&ate=2100-01-01&descricao=cliente&usuario_id=" + ator + "&acao=" + acao
	g := gerarRel(t, c, base)
	if g.Total != 1 {
		t.Fatalf("filtros: %+v", g)
	}
	if vazio := gerarRel(t, c, strings.Replace(base, "&acao="+acao, "&acao=inexistente", 1)); vazio.Total != 0 {
		t.Fatal("filtro de acao")
	}
	if vazio := gerarRel(t, c, strings.Replace(base, "de=2000-01-01", "de=2100-01-01", 1)); vazio.Total != 0 {
		t.Fatal("filtro de periodo")
	}
	for _, col := range g.Blocos[0].Colunas {
		if col.ID == "dados" {
			t.Fatal("dados sensíveis expostos")
		}
	}
	expect(t, c.do("GET", strings.Replace(base, "usuario_id="+ator, "usuario_id=00000000-0000-0000-0000-000000000000", 1), nil), 422)
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE audit_log SET dados='{"token":"segredo-r13"}'::jsonb WHERE entidade_id=$1`, id); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(c.do("GET", base, nil).Body), "segredo-r13") {
		t.Fatal("dados vazaram")
	}
	if pagina := gerarRel(t, c, "/v1/relatorios/logs?per_page=1&page=2"); len(pagina.linhas()) != 1 || pagina.Page != 2 {
		t.Fatal("paginação")
	}
	outro, _ := h.empresa("R13 outra empresa")
	if g := gerarRel(t, outro, "/v1/relatorios/logs?descricao=cliente"); g.Total != 0 {
		t.Fatalf("vazamento: %+v", g)
	}
	u := usuarioComLojas(t, h, c, "R13 restrito", []string{"relatorios.logs.ver"}, []string{x.lojaA})
	if _, err := h.db.Sys.Exec(context.Background(), `INSERT INTO audit_log(id,tenant_id,entidade,entidade_id,acao,ator_tipo,ator_id,ator_nome,canal,loja_id,ip) SELECT gen_random_uuid(),tenant_id,'loja_b_r13',entidade_id,acao,ator_tipo,ator_id,ator_nome,canal,$2::uuid,ip FROM audit_log WHERE entidade_id=$1`, id, x.lojaB); err != nil {
		t.Fatal(err)
	}
	if g := gerarRel(t, u, "/v1/relatorios/logs?descricao=loja_b_r13"); g.Total != 0 {
		t.Fatal("loja B vazou")
	}
	ehProblema403(t, u.do("GET", "/v1/relatorios/logs?loja_id="+x.lojaB, nil), "logs B")
	ehProblema403(t, u.do("GET", "/v1/relatorios/logs/exportar?loja_id="+x.lojaB, nil), "CSV logs B")
	expect(t, x.soA.do("GET", "/v1/relatorios/logs", nil), 403)
	expect(t, x.soA.do("GET", "/v1/relatorios/logs/exportar", nil), 403)
	csv := c.do("GET", strings.Replace(base, "logs?", "logs/exportar?formato=csv&", 1), nil)
	expect(t, csv, 200)
	if strings.Contains(string(csv.Body), "segredo-r13") {
		t.Fatal("CSV vazou dados")
	}
	if !strings.Contains(string(csv.Body), ip) {
		t.Fatal("CSV sem IP")
	}
	sess := h.sessaoMCP(t, c)
	// Dados pessoais (IP): o escopo mcp:read não inclui os logs; só HTTP, para quem tem relatorios.logs.ver.
	res, err := sess.CallTool(context.Background(), &mcp.CallToolParams{Name: "gerar_relatorio", Arguments: map[string]any{"id": "logs", "filtros": map[string]string{"de": "2000-01-01", "ate": "2100-01-01"}}})
	if err == nil && !res.IsError {
		t.Fatalf("MCP leu os logs com mcp:read: %v", textoMCP(res))
	}
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE audit_log SET created_at=now()-interval '7 months' WHERE entidade_id=$1`, id); err != nil {
		t.Fatal(err)
	}
	if g := gerarRel(t, c, base); g.Total != 0 {
		t.Fatal("registro além dos seis meses")
	}
}

// LOGS-01: entidade e ação em português na tela, no arquivo e no serviço que o MCP chama; as chaves gravadas vêm em colunas próprias e os
// filtros aceitam o nome ou a chave.
func TestRelatoriosLogsEmPortugues(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Logs Portugues")
	expect(t, c.do("POST", "/v1/clientes", clientePF("52998224725", "Cliente PT", "Salvador")), 201)
	for _, filtro := range []string{"descricao=Cadastro", "descricao=criado", "acao=criado", "acao=Cadastro+criado"} {
		g := gerarRel(t, c, "/v1/relatorios/logs?per_page=500&"+filtro)
		if g.Total == 0 {
			t.Fatalf("%s não achou nada", filtro)
		}
	}
	csv := c.do("GET", "/v1/relatorios/logs/exportar?formato=csv&colunas=modulo,acao", nil)
	expect(t, csv, 200)
	for _, quer := range []string{"Módulo", "Chave do módulo", "Chave da ação", "Cliente;Cadastro criado;cliente;criado"} {
		if !strings.Contains(string(csv.Body), quer) {
			t.Fatalf("CSV sem %q: %s", quer, csv.Body)
		}
	}
	// ação em massa (grava «em_massa:inativar»): sai em português na tela e no arquivo
	b := carregarBase(t, c)
	ids2 := []string{prodComSaldo(t, c, b, "Massa A", "1"), prodComSaldo(t, c, b, "Massa B", "1")}
	expect(t, c.do("POST", "/v1/produtos/acoes-em-massa", map[string]any{"ids": ids2, "acao": "inativar"}), 200)
	massa := c.do("GET", "/v1/relatorios/logs/exportar?formato=csv&colunas=modulo,acao,descricao", nil)
	expect(t, massa, 200)
	if !strings.Contains(string(massa.Body), "Produto;Inativado em massa;Produto · Inativado em massa;produto;em_massa:inativar") {
		t.Fatalf("ação em massa crua no log: %s", massa.Body)
	}
	if g := gerarRel(t, c, "/v1/relatorios/logs?acao=Inativado+em+massa"); g.Total != 2 {
		t.Fatalf("filtro pela ação em massa: %d", g.Total)
	}
	// sem escolher colunas (API e MCP) as chaves vêm; na tela, que escolhe, só se marcadas
	g := gerarRel(t, c, "/v1/relatorios/logs?acao=Cadastro+criado")
	ids := []string{}
	for _, col := range g.Blocos[0].Colunas {
		ids = append(ids, col.ID)
	}
	if !strings.Contains(strings.Join(ids, ","), "chave_modulo,chave_acao") {
		t.Fatalf("colunas sem as chaves: %v", ids)
	}
	tela := gerarRel(t, c, "/v1/relatorios/logs?colunas=modulo,acao")
	if len(tela.Blocos[0].Colunas) != 2 {
		t.Fatalf("a tela não deveria receber colunas a mais: %v", tela.Blocos[0].Colunas)
	}
}
