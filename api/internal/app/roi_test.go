package app_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/platform/br"
)

const rotaCampanhasROI = "/v1/marketing/campanhas-roi"
const rotaROI = "/v1/relatorios/roi?tipo="

func campanhaROI(t *testing.T, c *client, nome, dia string, promocao any) string {
	t.Helper()
	r := c.do("POST", rotaCampanhasROI, map[string]any{
		"nome": nome, "canal": "Instagram", "inicio": dia, "fim": dia, "ativo": true,
		"email_campanha_id": promocao,
		"custos":            []map[string]string{{"data": dia, "descricao": "Anúncio", "valor": "4.00"}},
	})
	expect(t, r, 200)
	return r.M()["id"].(string)
}

func linhaROI(t *testing.T, c *client, tipo, de, ate, id string) map[string]any {
	t.Helper()
	r := c.do("GET", rotaROI+tipo+"&de="+de+"&ate="+ate, nil)
	expect(t, r, 200)
	for _, item := range r.M()["items"].([]any) {
		linha := item.(map[string]any)
		if linha["id"] == id {
			return linha
		}
	}
	t.Fatalf("Não encontrou %s %s: %s", tipo, id, r.Body)
	return nil
}

func conferirROI(t *testing.T, linha, esperado map[string]any) {
	t.Helper()
	for chave, valor := range esperado {
		if linha[chave] != valor {
			t.Errorf("%s: esperava %v, recebeu %v (%v)", chave, valor, linha[chave], linha)
		}
	}
}

func TestROICampanhasAtribuicao(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("ROI Marketing")
	x := montarVendas(t, c)
	hoje := br.Hoje()
	manual := campanhaROI(t, c, "Manual", hoje, nil)
	promocao := func(nome string) string {
		r := c.do("POST", "/v1/marketing/campanhas", map[string]any{"nome": nome, "combinar": "e", "condicoes": []any{}, "blocos": []any{}})
		expect(t, r, 200)
		return r.M()["id"].(string)
	}
	email, emailAntigo := promocao("E-mail recente"), promocao("E-mail antigo")
	automatico := campanhaROI(t, c, "Automática", hoje, email)
	antigo := campanhaROI(t, c, "Antiga", hoje, emailAntigo)
	ctx := context.Background()
	instante := time.Now().UTC().Add(-time.Minute)
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := h.db.Sys.Exec(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	for _, clique := range []struct {
		email string
		dias  int
	}{{email, 2}, {emailAntigo, 8}} {
		exec(`WITH envio AS (
			INSERT INTO mk_envios(tenant_id,campanha_id,cliente_id,email)
			SELECT tenant_id,id,$2,'cliente-roi@nitrous.test' FROM mk_campanhas WHERE id=$1 RETURNING tenant_id,id
		) INSERT INTO mk_eventos(tenant_id,envio_id,tipo,url,ocorrido_em)
		SELECT tenant_id,id,'click','https://nitrous.test/oferta',$3 FROM envio`, clique.email, x.cliente, instante.AddDate(0, 0, -clique.dias))
	}
	venda := func(campanha string, quando time.Time) {
		r := c.do("POST", "/v1/vendas", map[string]any{
			"cliente_id": x.cliente, "data": hoje, "situacao_id": x.sitVen["Concretizada"], "campanha_roi_id": campanha,
			"itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1", "valor_unit": "20"}},
		})
		expect(t, r, 201)
		exec("UPDATE pedidos SET created_at=$2,convertido_em=NULL WHERE id=$1", r.M()["id"], quando)
	}
	venda(manual, instante)
	venda("", instante)
	// Depois de nove dias, mesmo o clique mais recente já está fora da janela.
	venda("", instante.AddDate(0, 0, 9))
	for _, id := range []string{manual, automatico} {
		conferirROI(t, linhaROI(t, c, "campanhas", hoje, hoje, id), map[string]any{
			"receita": "20.00", "lucro": "8.00", "investimento": "4.00", "roi_pct": "100.00",
			"vendas": float64(1), "ticket_medio": "20.00", "custo_por_venda": "4.00",
		})
	}
	conferirROI(t, linhaROI(t, c, "campanhas", hoje, hoje, antigo), map[string]any{"vendas": float64(0), "roi_pct": "-100.00"})
	r := c.do("POST", "/v1/painel/dados", map[string]any{"de": hoje, "ate": hoje, "widgets": []map[string]string{{"uid": "roi", "tipo": "kpi_roi_campanhas"}}})
	expect(t, r, 200)
}

func TestROIPromocoesECompras(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("ROI Estoque")
	x := montarVendas(t, c)
	agora := relogioFixo(t)
	hoje := br.DataEm(agora)
	ontem := agora.In(time.FixedZone("Bahia", -3*60*60)).AddDate(0, 0, -1).Format(time.DateOnly)
	venda := func(item, dia, quantidade, valor, desconto string) {
		t.Helper()
		r := c.do("POST", "/v1/vendas", map[string]any{"cliente_id": x.cliente, "data": dia, "situacao_id": x.sitVen["Concretizada"],
			"itens": []map[string]any{{"item_id": item, "quantidade": quantidade, "valor_unit": valor, "desconto": desconto}},
		})
		expect(t, r, 201)
	}
	venda(x.arroz, ontem, "1", "20", "0")
	venda(x.arroz, hoje, "2", "20", "4")
	conferirROI(t, linhaROI(t, c, "promocoes", hoje, hoje, x.arroz), map[string]any{
		"receita": "36.00", "investimento": "4.00", "lucro": "12.00", "lucro_anterior": "8.00", "lucro_extra": "4.00", "roi_pct": "100.00",
	})

	// Oito unidades do saldo anterior são vendidas primeiro. Só duas unidades vêm da compra.
	forn := fornecedor(t, c, "04221987000125", "Fornecedor ROI")
	r := c.do("POST", "/v1/compras-produtos", map[string]any{"fornecedor_id": forn, "data_emissao": hoje,
		"itens": []map[string]any{{"item_id": x.copo, "quantidade": "12", "custo_unit": "12"}},
	})
	expect(t, r, 201)
	id := r.M()["id"].(string)
	var lancamento string
	if err := h.db.Sys.QueryRow(context.Background(), "SELECT id FROM lancamentos WHERE origem='compra' AND origem_id=$1", id).Scan(&lancamento); err != nil {
		t.Fatal(err)
	}
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/"+lancamento+"/baixas", map[string]any{"data": hoje, "valor": "144"}), 200)
	venda(x.copo, hoje, "10", "20", "0")
	conferirROI(t, linhaROI(t, c, "compras", hoje, hoje, id), map[string]any{
		"receita": "40.00", "investimento": "144.00", "lucro": "16.00", "recuperado_pct": "27.78", "restante": "104.00", "dias_retorno": "3",
	})
}

func TestROIPermissaoCustos(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("ROI Permissões")
	b := carregarBase(t, c)
	r := c.do("POST", "/v1/grupos-acesso", map[string]any{"nome": "Vendas e marketing", "permissoes": []string{"marketing.campanhas.ver", "relatorios.vendas.ver", "relatorios.estoque.ver"}})
	expect(t, r, 201)
	expect(t, c.do("POST", "/v1/funcionarios", map[string]any{"nome": "Vendedor", "email": "vendedor-roi@nitrous.test", "lojas": []string{b.loja},
		"acesso": map[string]any{"permitir": true, "grupo_id": r.M()["id"], "senha": "senha-roi-123"},
	}), 201)
	r = h.anon().do("POST", "/v1/auth/login", map[string]any{"email": "vendedor-roi@nitrous.test", "senha": "senha-roi-123"})
	expect(t, r, 200)
	u := &client{h: h, token: r.M()["access_token"].(string)}
	expect(t, u.do("GET", rotaCampanhasROI, nil), 200)
	expect(t, u.do("POST", rotaCampanhasROI, map[string]any{"nome": "Sem permissão", "canal": "Rádio", "inicio": "2026-11-01", "fim": "2026-11-30", "ativo": true,
		"custos": []map[string]string{{"data": "2026-11-01", "descricao": "Spot", "valor": "10.00"}}}), 403)
	for _, tipo := range []string{"campanhas", "promocoes", "compras"} {
		expect(t, u.do("GET", rotaROI+tipo+"&de=2026-11-01&ate=2026-11-30", nil), 403)
	}
}

func dadosPainelROI(t *testing.T, c *client, dia string) map[string]any {
	t.Helper()
	r := c.do("POST", "/v1/painel/dados", map[string]any{"de": dia, "ate": dia, "widgets": []map[string]string{{"uid": "roi", "tipo": "kpi_roi_campanhas"}}})
	expect(t, r, 200)
	return r.M()["roi"].(map[string]any)
}

// Custo ligado a lançamento de loja sem acesso deixa o resultado parcial: sem ROI, sem custo por venda e com aviso no widget.
func TestROICustoParcialSemAcessoALoja(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("ROI Parcial")
	x := montarVendas(t, c)
	fin := montarFin(t, c)
	hoje := br.Hoje()
	r := c.do("POST", "/v1/lojas", map[string]any{"nome": "Filial ROI"})
	expect(t, r, 201)
	filial := r.M()["id"].(string)
	r = c.do("POST", "/v1/financeiro/contas-a-pagar", fin.pagar(nil))
	expect(t, r, 201)
	if _, err := h.db.Sys.Exec(context.Background(), "UPDATE lancamentos SET loja_id=$2 WHERE id=$1", r.M()["id"], filial); err != nil {
		t.Fatal(err)
	}
	r = c.do("POST", rotaCampanhasROI, map[string]any{"nome": "Mista", "canal": "Rádio", "inicio": hoje, "fim": hoje, "ativo": true,
		"custos": []map[string]any{{"data": hoje, "descricao": "Spot", "valor": "4.00"}, {"data": hoje, "descricao": "Boleto da filial", "lancamento_id": r.M()["id"]}}})
	expect(t, r, 200)
	id := r.M()["id"].(string)
	expect(t, c.do("POST", "/v1/vendas", map[string]any{"cliente_id": x.cliente, "data": hoje, "situacao_id": x.sitVen["Concretizada"], "campanha_roi_id": id,
		"itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1", "valor_unit": "20"}}}), 201)

	conferirROI(t, linhaROI(t, c, "campanhas", hoje, hoje, id), map[string]any{"investimento": "1004.00"})
	if dados := dadosPainelROI(t, c, hoje)["dados"].(map[string]any); dados["valor"] == nil || dados["valor"] == "" {
		t.Fatalf("a empresa toda vê o ROI: %v", dados)
	}

	perms := []string{"marketing.campanhas.ver", "relatorios.vendas.ver", "relatorios.custos.ver", "vendas.vendas.ver", "vendas.comissoes.todos"}
	u := usuarioComLojas(t, h, c, "Gerente ROI Parcial", perms, []string{x.b.loja})
	linha := linhaROI(t, u, "campanhas", hoje, hoje, id)
	conferirROI(t, linha, map[string]any{"investimento": "4.00", "parcial": true, "roi_pct": nil, "custo_por_venda": nil, "vendas": float64(1)})
	res := dadosPainelROI(t, u, hoje)
	dados, _ := res["dados"].(map[string]any)
	if res["status"] != "ok" || (dados["valor"] != nil && dados["valor"] != "") || !strings.Contains(dados["detalhe"].(string), "Custo parcial") {
		t.Fatalf("widget parcial: %v", res)
	}
}

// O widget só vale para quem vê as vendas de todos e os custos; o investimento é da empresa toda.
func TestROIPainelPermissoes(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("ROI Painel Perm")
	b := carregarBase(t, c)
	hoje := br.Hoje()
	base := []string{"marketing.campanhas.ver", "relatorios.vendas.ver", "vendas.vendas.ver"}
	semCustos := usuarioComLojas(t, h, c, "Sem Custos ROI", append(append([]string{}, base...), "vendas.comissoes.todos"), []string{b.loja})
	proprio := usuarioComLojas(t, h, c, "Vendedor ROI", append(append([]string{}, base...), "relatorios.custos.ver"), []string{b.loja})
	for nome, u := range map[string]*client{"sem custos": semCustos, "só as próprias vendas": proprio} {
		if res := dadosPainelROI(t, u, hoje); res["status"] != "proibido" || res["dados"] != nil {
			t.Errorf("%s: esperava proibido, veio %v", nome, res)
		}
	}
	if res := dadosPainelROI(t, c, hoje); res["status"] != "ok" {
		t.Fatalf("o administrador vê o widget: %v", res)
	}
}

func TestROIMCPSemCustos(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("ROI MCP")
	s := h.sessaoMCP(t, c)
	hoje := br.Hoje()
	for _, tipo := range []string{"campanhas", "promocoes", "compras"} {
		res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: "consultar_roi", Arguments: map[string]any{"tipo": tipo, "de": hoje, "ate": hoje}})
		if err != nil {
			t.Fatal(err)
		}
		if !res.IsError {
			t.Errorf("consultar_roi %s deveria negar sem acesso aos custos: %v", tipo, res.Content)
		}
	}
}

// A campanha escolhida na venda prevalece sobre o clique: a venda conta uma vez, na manual.
func TestROIManualPrevaleSobreClique(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("ROI Prevalece")
	x := montarVendas(t, c)
	hoje := br.Hoje()
	r := c.do("POST", "/v1/marketing/campanhas", map[string]any{"nome": "E-mail clicado", "combinar": "e", "condicoes": []any{}, "blocos": []any{}})
	expect(t, r, 200)
	email := r.M()["id"].(string)
	manual, automatica := campanhaROI(t, c, "Manual", hoje, nil), campanhaROI(t, c, "Automática", hoje, email)
	ctx := context.Background()
	if _, err := h.db.Sys.Exec(ctx, `WITH envio AS (
		INSERT INTO mk_envios(tenant_id,campanha_id,cliente_id,email)
		SELECT tenant_id,id,$2,'cliente-roi@nitrous.test' FROM mk_campanhas WHERE id=$1 RETURNING tenant_id,id
	) INSERT INTO mk_eventos(tenant_id,envio_id,tipo,url,ocorrido_em)
	SELECT tenant_id,id,'click','https://nitrous.test/oferta',now()-interval '1 day' FROM envio`, email, x.cliente); err != nil {
		t.Fatal(err)
	}
	expect(t, c.do("POST", "/v1/vendas", map[string]any{"cliente_id": x.cliente, "data": hoje, "situacao_id": x.sitVen["Concretizada"], "campanha_roi_id": manual,
		"itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1", "valor_unit": "20"}}}), 201)
	conferirROI(t, linhaROI(t, c, "campanhas", hoje, hoje, manual), map[string]any{"vendas": float64(1), "receita": "20.00"})
	conferirROI(t, linhaROI(t, c, "campanhas", hoje, hoje, automatica), map[string]any{"vendas": float64(0), "receita": "0.00"})
}

// A devolução ao fornecedor desconta do valor pago o que voltou como crédito.
func TestROIComprasDescontaDevolucao(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("ROI Compra Devolvida")
	x := montarVendas(t, c)
	hoje := br.Hoje()
	forn := fornecedor(t, c, "04221987000125", "Fornecedor ROI Dev")
	r := c.do("POST", "/v1/compras-produtos", map[string]any{"fornecedor_id": forn, "data_emissao": hoje,
		"itens": []map[string]any{{"item_id": x.copo, "quantidade": "12", "custo_unit": "12"}}})
	expect(t, r, 201)
	id := r.M()["id"].(string)
	var lancamento string
	if err := h.db.Sys.QueryRow(context.Background(), "SELECT id FROM lancamentos WHERE origem='compra' AND origem_id=$1", id).Scan(&lancamento); err != nil {
		t.Fatal(err)
	}
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/"+lancamento+"/baixas", map[string]any{"data": hoje, "valor": "144"}), 200)
	conferirROI(t, linhaROI(t, c, "compras", hoje, hoje, id), map[string]any{"investimento": "144.00"})
	expect(t, c.do("POST", "/v1/compras-produtos/"+id+"/devolucoes", map[string]any{"itens": []map[string]any{{"ordem": 1, "quantidade": "2"}}}), 201)
	conferirROI(t, linhaROI(t, c, "compras", hoje, hoje, id), map[string]any{"investimento": "120.00"})
}
