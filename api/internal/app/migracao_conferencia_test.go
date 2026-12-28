package app_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/platform/db/dbtest"
	"nitrous/api/internal/platform/pdfkit/pdfkittest"
)

// MIG-02: conferência da migração pela API (GestãoClick falso de migracao_gestaoclick_api_test.go).

const rotaConf = "/v1/migracao-gestaoclick/api/conferencias"

// conferenciaAuto espera a conferência automática do fim da execução (ela roda logo depois de a execução ficar concluída).
func (k *cenarioGC) conferenciaAuto(t *testing.T, execID string, quantas int) map[string]any {
	t.Helper()
	var achada map[string]any
	dbtest.Esperar(t, func() bool {
		l := k.historico(t, execID)
		if len(l) < quantas {
			return false
		}
		c := k.c.do("GET", rotaConf+"/"+l[0]["id"].(string), nil)
		expect(t, c, 200)
		achada = c.M()
		return true
	}, 60*time.Second, func() string { return "a conferência automática não apareceu" })
	return achada
}

// historico devolve as conferências (sem as linhas) da execução, a mais recente primeiro; a lista é paginada.
func (k *cenarioGC) historico(t *testing.T, execID string) []map[string]any {
	t.Helper()
	var pg struct {
		Items   []map[string]any `json:"items"`
		Total   int              `json:"total"`
		Page    int              `json:"page"`
		PerPage int              `json:"per_page"`
	}
	r := k.c.do("GET", rotaConf+"?execucao_id="+execID, nil)
	expect(t, r, 200)
	r.JSON(&pg)
	if pg.Total != len(pg.Items) || pg.Page != 1 || pg.PerPage == 0 {
		t.Fatalf("a lista deveria vir paginada: %s", r.Body)
	}
	return pg.Items
}

func linhaConf(c map[string]any, recurso string) map[string]any {
	for _, l := range c["linhas"].([]any) {
		if l.(map[string]any)["recurso"] == recurso {
			return l.(map[string]any)
		}
	}
	return nil
}

func (k *cenarioGC) conferirAgora(t *testing.T) map[string]any {
	t.Helper()
	r := k.c.do("POST", rotaConf, map[string]any{})
	expect(t, r, 200)
	return r.M()
}

func TestMigracaoGCConferenciaFechaComZeroDiferenca(t *testing.T) {
	k := novoCenarioGC(t, "GC Conf Zero")
	k.conectar(t)
	// sem execução concluída não há o que conferir
	expect(t, k.c.do("POST", rotaConf, map[string]any{}), 409)

	x := k.rodar(t, todosRecursosGC, "2026-01-01")
	if x["status"] != "concluida" {
		t.Fatalf("migração: %v", x)
	}
	auto := k.conferenciaAuto(t, x["id"].(string), 1)
	if auto["automatica"] != true || auto["versao"].(float64) != 1 || auto["tem_relatorio"] != true {
		t.Fatalf("conferência automática: %v", auto)
	}
	// a automática é leve: só conta (não lê a origem inteira), e diz o que a completa faz
	if auto["leve"] != true || linhaConf(auto, "clientes_ativos") != nil || linhaConf(auto, "estoque_qtd:10") != nil {
		t.Fatalf("a automática deveria ser leve (sem linhas de valor): %v", auto)
	}
	if auto["estado"] != "ok" || linhaConf(auto, "clientes")["origem"] != "3" || linhaConf(auto, "estoque")["estado"] != "nao_conferido" || linhaConf(auto, "contas_receber")["estado"] != "nao_conferido" {
		t.Fatalf("conferência leve: %v", auto)
	}
	completa := k.conferirAgora(t)
	if completa["leve"] != false || completa["automatica"] != false {
		t.Fatalf("a manual deveria ser completa: %v", completa)
	}
	for _, c := range []map[string]any{completa} {
		if c["estado"] != "ok" || c["diferencas"].(float64) != 0 {
			for _, l := range c["linhas"].([]any) {
				t.Logf("linha: %v", l)
			}
			t.Fatalf("a migração completa deveria fechar: estado %v, %v diferença(s)", c["estado"], c["diferencas"])
		}
		for _, rec := range todosRecursosGC {
			if l := linhaConf(c, rec); l == nil || l["estado"] != "ok" || l["tipo"] != "contagem" {
				t.Fatalf("recurso %s: %v", rec, l)
			}
		}
		if l := linhaConf(c, "clientes"); l["origem"] != "3" || l["destino"] != "3" || l["diferenca"] != "0" {
			t.Fatalf("clientes: %v", l)
		}
		if l := linhaConf(c, "estoque"); l["origem"] != "4" || l["ignorados"].(float64) != 1 || l["destino"] != "3" {
			t.Fatalf("estoque (o saldo zero é ignorado de propósito): %v", l)
		}
		if l := linhaConf(c, "clientes_ativos"); l["origem"] != "3" || l["destino"] != "3" {
			t.Fatalf("clientes ativos: %v", l)
		}
		if l := linhaConf(c, "contas_receber_aberto_valor"); l["origem"] != "150.00" || l["destino"] != "150.00" {
			t.Fatalf("contas a receber: %v", l)
		}
		if l := linhaConf(c, "contas_pagar_aberto_qtd"); l["origem"] != "1" || l["destino"] != "1" {
			t.Fatalf("contas a pagar: %v", l)
		}
		if l := linhaConf(c, "estoque_qtd:10"); l["origem"] != "13" || l["destino"] != "13" || !strings.Contains(l["titulo"].(string), "Luxus") {
			t.Fatalf("estoque da Luxus: %v", l)
		}
		if l := linhaConf(c, "estoque_custo:10"); l["origem"] != "455.00" || l["destino"] != "455.00" {
			t.Fatalf("custo do estoque da Luxus: %v", l)
		}
		if l := linhaConf(c, "estoque_qtd:20"); l["origem"] != "5" || l["destino"] != "5" {
			t.Fatalf("estoque da RDM: %v", l)
		}
	}
	// histórico: duas conferências da mesma execução
	hist := k.historico(t, x["id"].(string))
	if len(hist) != 2 || hist[0]["criado_por_nome"] == "" {
		t.Fatalf("histórico: %v", hist)
	}
	// os relatórios: PDF e CSV, sem CPF nem CNPJ
	pdf := k.c.do("GET", rotaConf+"/"+hist[0]["id"].(string)+"/relatorio?formato=pdf", nil)
	expect(t, pdf, 200)
	if !strings.HasPrefix(string(pdf.Body), "%PDF") {
		t.Fatalf("PDF: %.20q", pdf.Body)
	}
	csv := k.c.do("GET", rotaConf+"/"+hist[0]["id"].(string)+"/relatorio?formato=csv", nil)
	expect(t, csv, 200)
	if !strings.Contains(string(csv.Body), "Conferência;Estado;Origem") || !strings.Contains(string(csv.Body), "Clientes") {
		t.Fatalf("CSV: %s", csv.Body)
	}
	expect(t, k.c.do("GET", rotaConf+"/"+hist[0]["id"].(string)+"/relatorio?formato=xml", nil), 422)
	// nada a reprocessar quando fecha
	expect(t, k.c.do("POST", rotaConf+"/"+hist[0]["id"].(string)+"/reprocessar", nil), 409)
}

func TestMigracaoGCConferenciaAcusaClientesQueSumiramEReprocessa(t *testing.T) {
	k := novoCenarioGC(t, "GC Conf Dif")
	k.conectar(t)
	x := k.rodar(t, []string{"categorias", "clientes", "fornecedores", "produtos", "estoque", "contas_receber"}, "")
	if x["status"] != "concluida" {
		t.Fatalf("migração: %v", x)
	}
	if c := k.conferenciaAuto(t, x["id"].(string), 1); c["estado"] != "ok" {
		t.Fatalf("antes de mexer deveria fechar: %v", c)
	}
	// os 3 clientes migrados somem do Nitrous (apagados depois de migrar)
	if _, err := k.h.db.Sys.Exec(context.Background(), `UPDATE pessoas SET deleted_at = now() WHERE tenant_id = $1 AND papel = 'cliente'`, k.tenant); err != nil {
		t.Fatal(err)
	}
	c := k.conferirAgora(t)
	l := linhaConf(c, "clientes")
	if c["estado"] != "diferenca" || l["estado"] != "diferenca" || l["origem"] != "3" || l["destino"] != "0" || l["diferenca"] != "3" {
		t.Fatalf("esperava diferença 3 em clientes: %v", l)
	}
	div := l["divergencias"].([]any)
	if len(div) != 3 {
		t.Fatalf("divergências: %v", div)
	}
	for _, d := range div {
		dm := d.(map[string]any)
		if dm["obsoleto"] != true || !strings.Contains(dm["motivo"].(string), "não existe mais") || !strings.Contains(dm["ref"].(string), "***") && dm["ref"].(string) != "" {
			t.Fatalf("divergência: %v", dm)
		}
	}
	if a := linhaConf(c, "clientes_ativos"); a["diferenca"] != "3" {
		t.Fatalf("clientes ativos: %v", a)
	}
	// o CSV da divergência traz id e nome mascarado, nunca CPF/CNPJ nem o nome inteiro
	csv := k.c.do("GET", rotaConf+"/"+c["id"].(string)+"/relatorio?formato=csv", nil)
	expect(t, csv, 200)
	corpo := string(csv.Body)
	for _, proibido := range []string{"529.982.247-25", "52998224725", "42.407.426/0001-04", "42407426000104", "Mercado Bom Preço", "Ana Ribeiro", "nitrous.test"} {
		if strings.Contains(corpo, proibido) {
			t.Fatalf("o CSV de divergência vazou %q: %s", proibido, corpo)
		}
	}
	if !strings.Contains(corpo, "101;Me***") && !strings.Contains(corpo, "Me*** Bo***") {
		t.Fatalf("o CSV deveria trazer o id e o nome mascarado: %s", corpo)
	}
	// reprocessar só estes: roda a migração só para o recurso com diferença e a conferência seguinte fecha
	r := k.c.do("POST", rotaConf+"/"+c["id"].(string)+"/reprocessar", nil)
	expect(t, r, 202)
	exec := r.M()
	if rs := exec["recursos"].([]any); len(rs) != 1 || rs[0] != "clientes" {
		t.Fatalf("o reprocessamento deveria ser só dos clientes: %v", exec["recursos"])
	}
	y := k.esperar(t, exec["id"].(string))
	if y["status"] != "concluida" || y["qtd_erros"].(float64) != 0 {
		t.Fatalf("reprocessamento: %v", y)
	}
	if p := progressoDe(y, "clientes"); p["criados"].(float64) != 3 {
		t.Fatalf("os 3 clientes deveriam voltar: %v", p)
	}
	depois := k.conferenciaAuto(t, y["id"].(string), 1)
	if depois["estado"] != "ok" || depois["diferencas"].(float64) != 0 {
		t.Fatalf("depois de reprocessar a diferença deveria zerar: %v", depois)
	}
	if l := linhaConf(depois, "clientes"); l["destino"] != "3" || l["diferenca"] != "0" {
		t.Fatalf("clientes depois: %v", l)
	}
}

func TestMigracaoGCConferenciaAcusaErrosEMCP(t *testing.T) {
	k := novoCenarioGC(t, "GC Conf Erros")
	k.conectar(t)
	// estoque sem os produtos migrados: as 3 linhas dão erro e a conferência diz o motivo de cada uma
	x := k.rodar(t, []string{"estoque"}, "")
	if a := k.conferenciaAuto(t, x["id"].(string), 1); linhaConf(a, "estoque")["estado"] != "nao_conferido" || linhaConf(a, "estoque")["erros"].(float64) != 3 {
		t.Fatalf("a leve só informa os erros do estoque: %v", linhaConf(a, "estoque"))
	}
	c := k.conferirAgora(t)
	l := linhaConf(c, "estoque")
	if l["estado"] != "diferenca" || l["erros"].(float64) != 3 || l["diferenca"] != "3" {
		t.Fatalf("estoque com erro: %v", l)
	}
	div := l["divergencias"].([]any)
	if len(div) != 3 || !strings.Contains(div[0].(map[string]any)["motivo"].(string), "Produto ainda não migrado") {
		t.Fatalf("motivos: %v", div)
	}
	if q := linhaConf(c, "estoque_qtd:10"); q == nil || q["estado"] != "diferenca" {
		t.Fatalf("o saldo da loja também deveria divergir: %v", q)
	}

	antes := len(k.historico(t, x["id"].(string)))
	// MCP de leitura: devolve a conferência guardada, sem rodar outra
	s := k.h.sessaoMCP(t, k.c, "mcp:read")
	res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: "conferir_migracao", Arguments: map[string]any{}})
	if err != nil || res.IsError {
		t.Fatalf("conferir_migracao: %v %v %s", err, res, textoMCP(res))
	}
	txt := textoMCP(res)
	if !strings.Contains(txt, `"recurso":"estoque"`) || !strings.Contains(txt, c["id"].(string)) || strings.Contains(txt, gcToken) {
		t.Fatalf("conferir_migracao: %s", txt)
	}
	if depois := len(k.historico(t, x["id"].(string))); depois != antes {
		t.Fatalf("conferir_migracao é de leitura e não pode gravar conferência: %d -> %d", antes, depois)
	}
	// O MCP lista todas as ferramentas a qualquer chave e a de escrita recusa a de só leitura (escritas.go, «falta mcp:write»): a que
	// roda a conferência tem de constar como de escrita (sem ReadOnlyHint) e a chamada abaixo tem de falhar.
	if lt, err := s.ListTools(context.Background(), nil); err == nil {
		for _, ft := range lt.Tools {
			if ft.Name == "iniciar_conferencia_migracao" && ft.Annotations != nil && ft.Annotations.ReadOnlyHint {
				t.Fatal("iniciar_conferencia_migracao não pode constar como ferramenta de leitura")
			}
		}
	}
	if res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: "iniciar_conferencia_migracao", Arguments: map[string]any{}}); err == nil && !res.IsError {
		t.Fatal("iniciar_conferencia_migracao não pode rodar com a chave só de leitura")
	}
}

func TestMigracaoGCConferenciaNaoVazaDadoPessoal(t *testing.T) {
	k := novoCenarioGC(t, "GC Conf Mascara")
	k.conectar(t)
	x := k.rodar(t, []string{"estoque"}, "")
	l := linhaConf(k.conferirAgora(t), "estoque")
	ext := l["divergencias"].([]any)[0].(map[string]any)["externo_id"].(string)
	// a mensagem de erro do service pode repetir o dado que falhou: CPF, e-mail e telefone não podem sair
	_, err := k.h.db.Sys.Exec(context.Background(), `UPDATE migracao_gc_erros SET mensagem = 'Cliente 529.982.247-25 joao.silva@nitrous.test fone 11987654321 inválido' WHERE tenant_id = $1 AND execucao_id = $2 AND recurso = 'estoque' AND externo_id = $3`, k.tenant, x["id"], ext)
	if err != nil {
		t.Fatal(err)
	}
	c := k.conferirAgora(t)
	id := c["id"].(string)
	obtida := k.c.do("GET", rotaConf+"/"+id, nil)
	expect(t, obtida, 200)
	csv := k.c.do("GET", rotaConf+"/"+id+"/relatorio?formato=csv", nil)
	expect(t, csv, 200)
	pdf := k.c.do("GET", rotaConf+"/"+id+"/relatorio?formato=pdf", nil)
	expect(t, pdf, 200)
	folhas, err := pdfkittest.Paginas(pdf.Body)
	if err != nil {
		t.Fatal(err)
	}
	saidas := map[string]string{"json": string(obtida.Body), "csv": string(csv.Body), "pdf": strings.Join(folhas, "\n")}
	for nome, corpo := range saidas {
		for _, proibido := range []string{"529.982.247-25", "52998224725", "joao.silva", "nitrous.test", "11987654321"} {
			if strings.Contains(corpo, proibido) {
				t.Fatalf("%s vazou %q", nome, proibido)
			}
		}
	}
	if !strings.Contains(saidas["json"], "[documento]") || !strings.Contains(saidas["json"], "[e-mail]") {
		t.Fatalf("o motivo deveria sair mascarado: %s", saidas["json"])
	}
}

func TestMigracaoGCReprocessarConferenciaNaoApagaMapaComExecucaoAtiva(t *testing.T) {
	k := novoCenarioGC(t, "GC Conf Ativa")
	k.conectar(t)
	x := k.rodar(t, []string{"clientes"}, "")
	if x["status"] != "concluida" {
		t.Fatalf("migração: %v", x)
	}
	k.conferenciaAuto(t, x["id"].(string), 1)
	ctx := context.Background()
	if _, err := k.h.db.Sys.Exec(ctx, `UPDATE pessoas SET deleted_at = now() WHERE tenant_id = $1 AND papel = 'cliente'`, k.tenant); err != nil {
		t.Fatal(err)
	}
	c := k.conferirAgora(t)
	antes := k.contar(t, `SELECT count(*) FROM migracao_gc_ids WHERE tenant_id = $1 AND recurso = 'clientes'`)
	// outra execução está em andamento: reprocessar tem de recusar sem mexer no mapa de ids
	if _, err := k.h.db.Sys.Exec(ctx, `INSERT INTO migracao_gc_execucoes (tenant_id, status, recursos, atualizado_em) VALUES ($1, 'executando', ARRAY['clientes'], now())`, k.tenant); err != nil {
		t.Fatal(err)
	}
	expect(t, k.c.do("POST", rotaConf+"/"+c["id"].(string)+"/reprocessar", nil), 409)
	if depois := k.contar(t, `SELECT count(*) FROM migracao_gc_ids WHERE tenant_id = $1 AND recurso = 'clientes'`); depois != antes || antes == 0 {
		t.Fatalf("o mapa de ids não pode mudar quando a execução é recusada: %d -> %d", antes, depois)
	}
}

func TestIsolamentoMigracaoConferencia(t *testing.T) {
	k := novoCenarioGC(t, "GC Conf Isola A")
	k.conectar(t)
	x := k.rodar(t, []string{"clientes", "contas_receber"}, "")
	if x["status"] != "concluida" {
		t.Fatalf("migração: %v", x)
	}
	c := k.conferenciaAuto(t, x["id"].(string), 1)
	id := c["id"].(string)

	b, _ := k.h.empresa("GC Conf Isola B")
	var lista struct {
		Items []any `json:"items"`
	}
	expect(t, b.do("GET", rotaConf, nil), 200)
	b.do("GET", rotaConf, nil).JSON(&lista)
	if len(lista.Items) != 0 {
		t.Fatal("B viu conferências da A")
	}
	expect(t, b.do("GET", rotaConf+"/"+id, nil), 404)
	expect(t, b.do("GET", rotaConf+"/"+id+"/relatorio?formato=pdf", nil), 404)
	expect(t, b.do("POST", rotaConf+"/"+id+"/reprocessar", nil), 404)
	// B não confere a execução da A
	expect(t, b.do("PUT", "/v1/migracao-gestaoclick/api/conexao", map[string]any{"access_token": gcToken, "secret_access_token": gcSegredo}), 200)
	expect(t, b.do("POST", rotaConf, map[string]any{"execucao_id": x["id"]}), 404)

	ctx := context.Background()
	var tenantB string
	k.h.db.Sys.QueryRow(ctx, `SELECT id::text FROM tenants WHERE nome = 'GC Conf Isola B'`).Scan(&tenantB)
	_, err := k.h.db.Sys.Exec(ctx, `INSERT INTO migracao_conferencia_rodadas (tenant_id, execucao_id, versao, estado) VALUES ($1, $2, 1, 'ok')`, tenantB, x["id"])
	if err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta deveria barrar a rodada: %v", err)
	}
	_, err = k.h.db.Sys.Exec(ctx, `INSERT INTO migracao_conferencias (tenant_id, rodada_id, execucao_id, recurso, tipo, estado) VALUES ($1, $2, $3, 'x', 'contagem', 'ok')`, tenantB, id, x["id"])
	if err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta deveria barrar a linha: %v", err)
	}
	for _, tabela := range []string{"migracao_conferencia_rodadas", "migracao_conferencias"} {
		var n int
		if err := k.h.db.App.QueryRow(ctx, `SELECT count(*) FROM `+tabela).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 0 {
			t.Fatalf("RLS falhou em %s: %d linhas sem tenant", tabela, n)
		}
	}
}

// Quem tem só migracao.ver (a permissão que o escopo mcp:read leva) lê a conferência guardada, em HTTP e no MCP, mas não roda a
// conferência, não baixa o relatório de divergências (traz identificação) nem reprocessa.
func TestMigracaoGCConferenciaSoVerLeSemRodarNemBaixar(t *testing.T) {
	k := novoCenarioGC(t, "GC Conf SoVer")
	k.conectar(t)
	x := k.rodar(t, []string{"categorias", "clientes"}, "")
	if x["status"] != "concluida" {
		t.Fatalf("migração: %v", x)
	}
	exec := x["id"].(string)
	auto := k.conferenciaAuto(t, exec, 1)
	id := auto["id"].(string)
	antes := len(k.historico(t, exec))

	so, _ := usuarioNoGrupo(t, k.h, k.c, "So Ver Migracao", []string{"migracao.ver", "config.chaves_api"})
	expect(t, so.do("GET", rotaConf+"?execucao_id="+exec, nil), 200)
	expect(t, so.do("GET", rotaConf+"/"+id, nil), 200)
	expect(t, so.do("POST", rotaConf, map[string]any{}), 403)
	expect(t, so.do("GET", rotaConf+"/"+id+"/relatorio?formato=csv", nil), 403)
	expect(t, so.do("POST", rotaConf+"/"+id+"/reprocessar", nil), 403)
	if depois := len(k.historico(t, exec)); depois != antes {
		t.Fatalf("a chamada recusada gravou conferência: %d -> %d", antes, depois)
	}

	// MCP com a chave dessa pessoa: lê a conferência guardada, e a que roda a conferência é recusada
	s := k.h.sessaoMCP(t, so, "mcp:read")
	res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: "conferir_migracao", Arguments: map[string]any{}})
	if err != nil || res.IsError || !strings.Contains(textoMCP(res), id) {
		t.Fatalf("conferir_migracao só com migracao.ver: %v %v %s", err, res, textoMCP(res))
	}
	if res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: "iniciar_conferencia_migracao", Arguments: map[string]any{}}); err == nil && !res.IsError {
		t.Fatal("iniciar_conferencia_migracao não pode rodar só com migracao.ver")
	}
	if depois := len(k.historico(t, exec)); depois != antes {
		t.Fatalf("o MCP de leitura gravou conferência: %d -> %d", antes, depois)
	}
}
