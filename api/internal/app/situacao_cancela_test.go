package app_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
)

// OE-22b: o cancelamento da venda é uma marca explícita da situação (situacoes_pedido.cancela), não o nome «Cancelada».

func situacaoPorNome(t *testing.T, c *client, etapa, nome string) map[string]any {
	t.Helper()
	var sits []map[string]any
	c.do("GET", "/v1/situacoes-pedido?etapa="+etapa, nil).JSON(&sits)
	for _, s := range sits {
		if s["nome"] == nome {
			return s
		}
	}
	t.Fatalf("situação %q (%s) não encontrada", nome, etapa)
	return nil
}

// salvarSituacao troca campos de uma situação mantendo o resto (o PUT HTTP substitui tudo).
func salvarSituacao(t *testing.T, c *client, etapa string, s map[string]any, mudar map[string]any) {
	t.Helper()
	body := map[string]any{}
	for _, k := range []string{"nome", "cor", "padrao", "permite_edicao", "exibir_listagem", "exibir_link", "lanca_estoque", "lanca_financeiro",
		"nota_produto", "nota_servico", "enviar_mensagem", "mensagem_id", "assinatura", "sugere_venda_id", "grupos_bloqueados", "cancela"} {
		if v, ok := s[k]; ok && v != nil {
			body[k] = v
		}
	}
	for k, v := range mudar {
		body[k] = v
	}
	expect(t, c.do("PUT", "/v1/situacoes-pedido/"+etapa+"/"+s["id"].(string), body), 200)
}

func usosCupom(t *testing.T, h *harness, id string) int {
	t.Helper()
	var n int
	h.db.Sys.QueryRow(context.Background(), `SELECT usos FROM cupons WHERE id = $1`, id).Scan(&n)
	return n
}

func TestSituacaoCancelaMarcaExplicita(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Situacao Cancela")
	x := montarVendas(t, c)
	r := c.do("POST", "/v1/cupons", map[string]any{"codigo": "CANCELA5", "tipo": "valor", "valor": "5"})
	expect(t, r, 201)
	cupom := r.M()["id"].(string)
	novaVenda := func() string {
		r := pedidoPromo(t, c, x, "vendas", map[string]any{"cupom_codigo": "CANCELA5"}, map[string]any{"item_id": x.arroz, "quantidade": "1"})
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	mudar := func(id, sit string) {
		expect(t, c.do("PUT", "/v1/vendas/"+id+"/situacao", map[string]any{"situacao_id": sit}), 200)
	}

	// a situação de fábrica já vem marcada; a de orçamento também
	fab := situacaoPorNome(t, c, "venda", "Cancelada")
	if fab["cancela"] != true || situacaoPorNome(t, c, "venda", "Em aberto")["cancela"] == true || situacaoPorNome(t, c, "orcamento", "Cancelado")["cancela"] != true {
		t.Fatalf("marcas de fábrica: %v", fab)
	}

	// renomeada, continua cancelando: devolve o cupom e o pedido volta a gastar ao reativar
	salvarSituacao(t, c, "venda", fab, map[string]any{"nome": "Anulada"})
	id := novaVenda()
	if usosCupom(t, h, cupom) != 1 {
		t.Fatal("o cupom devia estar gasto")
	}
	mudar(id, fab["id"].(string))
	if n := usosCupom(t, h, cupom); n != 0 {
		t.Fatalf("situação renomeada ainda cancela: usos %d", n)
	}
	mudar(id, x.sitVen["Em aberto"])
	if n := usosCupom(t, h, cupom); n != 1 {
		t.Fatalf("reativar gasta de novo: %d", n)
	}

	// situação nova marcada cancela e devolve o cupom
	r = c.do("POST", "/v1/situacoes-pedido/venda", map[string]any{"nome": "Desistência", "cor": "vermelho", "permite_edicao": false, "cancela": true})
	expect(t, r, 201)
	if r.M()["cancela"] != true {
		t.Fatalf("nova situação: %s", r.Body)
	}
	mudar(id, r.M()["id"].(string))
	if n := usosCupom(t, h, cupom); n != 0 {
		t.Fatalf("situação nova marcada devolve o cupom: %d", n)
	}
	if p := c.do("GET", "/v1/vendas/"+id, nil); p.M()["situacao"].(map[string]any)["cancela"] != true {
		t.Fatalf("o pedido traz a marca da situação: %s", p.Body)
	}

	// situação à mão travada e sem lançar nada, criada ANTES da 1120 (cancela=false): o preenchimento da migration a marca e o
	// cupom continua voltando (regra 11). O UPDATE abaixo repete o da migration sobre uma linha antiga inserida direto no banco.
	var tenant string
	h.db.Sys.QueryRow(context.Background(), `SELECT tenant_id::text FROM situacoes_pedido WHERE id = $1`, fab["id"]).Scan(&tenant)
	var antiga string
	if err := h.db.Sys.QueryRow(context.Background(), `INSERT INTO situacoes_pedido (id, tenant_id, etapa, nome, cor, permite_edicao, ordem)
		VALUES (gen_random_uuid(), $1, 'venda', 'Perdida (antiga)', 'cinza', false, 90) RETURNING id::text`, tenant).Scan(&antiga); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE situacoes_pedido SET cancela = true
		WHERE tenant_id = $1 AND etapa = 'venda' AND NOT permite_edicao AND NOT lanca_estoque AND NOT lanca_financeiro AND NOT padrao`, tenant); err != nil {
		t.Fatal(err)
	}
	mudar(id, x.sitVen["Em aberto"])
	mudar(id, antiga)
	if n := usosCupom(t, h, cupom); n != 0 {
		t.Fatalf("situação antiga preenchida pela migration devolve o cupom: %d", n)
	}
	mudar(id, x.sitVen["Em aberto"])

	// criada depois da migration, sem a marca, não cancela, mesmo travada e sem lançar nada (o que a regra antiga deduzia como cancelamento)
	r = c.do("POST", "/v1/situacoes-pedido/venda", map[string]any{"nome": "Aguardando retirada", "cor": "cinza", "permite_edicao": false})
	expect(t, r, 201)
	if r.M()["cancela"] == true {
		t.Fatalf("não marcada: %s", r.Body)
	}
	mudar(id, x.sitVen["Em aberto"])
	mudar(id, r.M()["id"].(string))
	if n := usosCupom(t, h, cupom); n != 1 {
		t.Fatalf("situação sem a marca não devolve o cupom: %d", n)
	}
}

func TestSituacaoCancelaRecusaAssinatura(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Situacao Cancela Assina")
	x := montarVendas(t, c)
	// «Cancelado» renomeado para «Descartado»: o orçamento nele continua sem poder ser assinado
	s := situacaoPorNome(t, c, "orcamento", "Cancelado")
	salvarSituacao(t, c, "orcamento", s, map[string]any{"nome": "Descartado", "assinatura": true})
	r := c.do("POST", "/v1/orcamentos", map[string]any{"cliente_id": x.cliente, "data": "2026-11-10", "situacao_id": s["id"],
		"itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}}})
	expect(t, r, 201)
	pub := "/v1/publico/pedidos/" + r.M()["token"].(string)
	body := map[string]any{"nome": "Cliente Teste", "concordo": true, "hash": assinaturaDe(h.anon().do("GET", pub, nil))["hash_atual"]}
	expect(t, aceite(h, pub+"/assinar", body), 409)

	// tirada a marca, o mesmo documento pode ser assinado: a regra é a marca, não o nome
	salvarSituacao(t, c, "orcamento", situacaoPorNome(t, c, "orcamento", "Descartado"), map[string]any{"cancela": false})
	expect(t, aceite(h, pub+"/assinar", body), 200)
}

// OE-22b: o pedido cancelado do canal vai para a situação marcada «cancela», mesmo renomeada.
func TestCanaisPedidoCanceladoUsaSituacaoMarcada(t *testing.T) {
	x := novoCenarioPedidos(t, "Canais Cancela Marca", comFalsa(&sefazFalsa{}))
	conta := x.contaPronta(t)
	x.produto(t, conta, "Camiseta", "CAM-01", "10", "60", "MLB1")
	salvarSituacao(t, x.c, "venda", situacaoPorNome(t, x.c, "venda", "Cancelada"), map[string]any{"nome": "Anulada"})
	x.mundo.AdicionarPedido(pedidoML("2000101", "pago", "MLB1", "CAM-01", 1, "60", "10", cpfComprador))
	x.importarPedidos(t, conta)
	venda := x.pedido(t, "2000101")["pedido_id"].(string)
	cancelado := pedidoML("2000101", "cancelado", "MLB1", "CAM-01", 1, "60", "10", cpfComprador)
	cancelado.MotivoCancel = "Comprador desistiu"
	x.mundo.AdicionarPedido(cancelado)
	x.importarPedidos(t, conta)
	if s := x.situacaoDaVenda(t, venda); s != "Anulada" {
		t.Fatalf("o cancelado do canal vai para a situação marcada, mesmo renomeada: %q", s)
	}
}

// OE-22c: o padrão de status do canal é resolvido pelo papel da situação (lança estoque/financeiro, cancela), nunca pelo nome.

func statusMapaDoCanal(t *testing.T, x *cenarioPedidos, conta uuid.UUID) map[string][2]string {
	t.Helper()
	r := x.c.do("GET", "/v1/canais/contas/"+conta.String()+"/config-pedidos", nil)
	expect(t, r, 200)
	var cfg struct {
		StatusMapa []map[string]any `json:"status_mapa"`
	}
	r.JSON(&cfg)
	out := map[string][2]string{}
	for _, l := range cfg.StatusMapa {
		sn, _ := l["situacao_nome"].(string)
		pn, _ := l["padrao_nome"].(string)
		out[l["status_canal"].(string)] = [2]string{sn, pn}
	}
	return out
}

func TestCanaisPadraoStatusPorPapelNaoPorNome(t *testing.T) {
	x := novoCenarioPedidos(t, "Canais Padrao Papel", comFalsa(&sefazFalsa{}))
	conta := x.contaPronta(t)
	x.produto(t, conta, "Camiseta", "CAM-01", "10", "60", "MLB1")
	// situações de fábrica: o mapa mostra os mesmos nomes de antes
	if m := statusMapaDoCanal(t, x, conta); m["pago"] != [2]string{"Concretizada", "Concretizada"} || m["confirmado"] != [2]string{"Em aberto", "Em aberto"} || m["cancelado"] != [2]string{"Cancelada", "Cancelada"} {
		t.Fatalf("padrões de fábrica: %v", m)
	}
	// renomear as três: a importação continua e o mapa mostra o nome real
	salvarSituacao(t, x.c, "venda", situacaoPorNome(t, x.c, "venda", "Concretizada"), map[string]any{"nome": "Fechada"})
	salvarSituacao(t, x.c, "venda", situacaoPorNome(t, x.c, "venda", "Em aberto"), map[string]any{"nome": "Aguardando"})
	salvarSituacao(t, x.c, "venda", situacaoPorNome(t, x.c, "venda", "Cancelada"), map[string]any{"nome": "Anulada"})
	if m := statusMapaDoCanal(t, x, conta); m["pago"] != [2]string{"Fechada", "Fechada"} || m["confirmado"][1] != "Aguardando" || m["cancelado"][1] != "Anulada" {
		t.Fatalf("o mapa mostra o nome real escolhido: %v", m)
	}
	x.mundo.AdicionarPedido(pedidoML("2000201", "pago", "MLB1", "CAM-01", 1, "60", "10", cpfComprador))
	x.mundo.AdicionarPedido(pedidoML("2000202", "confirmado", "MLB1", "CAM-01", 1, "60", "10", cpfComprador))
	x.importarPedidos(t, conta)
	if s := x.situacaoDaVenda(t, x.pedido(t, "2000201")["pedido_id"].(string)); s != "Fechada" {
		t.Fatalf("pago vai para a situação que lança estoque e financeiro, mesmo renomeada: %q", s)
	}
	if s := x.situacaoDaVenda(t, x.pedido(t, "2000202")["pedido_id"].(string)); s != "Aguardando" {
		t.Fatalf("confirmado vai para a situação que não lança nada, mesmo renomeada: %q", s)
	}
	// situação própria com o mesmo papel da «Fechada» (padrão de fábrica) e menor ordem não a substitui: a padrão vence
	r := x.c.do("POST", "/v1/situacoes-pedido/venda", map[string]any{"nome": "Minha concretizada", "cor": "azul", "lanca_estoque": true, "lanca_financeiro": true})
	expect(t, r, 201)
	if _, err := x.h.db.Sys.Exec(context.Background(), `UPDATE situacoes_pedido SET ordem = -1 WHERE id = $1`, r.M()["id"].(string)); err != nil {
		t.Fatal(err)
	}
	if m := statusMapaDoCanal(t, x, conta); m["pago"][1] != "Fechada" {
		t.Fatalf("a situação padrão renomeada vence a própria do mesmo papel: %v", m["pago"])
	}
	// duas situações com o mesmo papel: a de menor ordem vence («Aguardando» é a 1ª, «Em andamento» a 2ª); mudar as automações muda o papel
	if m := statusMapaDoCanal(t, x, conta); m["confirmado"][1] != "Aguardando" {
		t.Fatalf("empate de papel escolhe a de menor ordem: %v", m["confirmado"])
	}
	salvarSituacao(t, x.c, "venda", situacaoPorNome(t, x.c, "venda", "Aguardando"), map[string]any{"lanca_financeiro": true})
	if m := statusMapaDoCanal(t, x, conta); m["confirmado"][1] != "Em andamento" {
		t.Fatalf("a situação que passou a lançar financeiro deixa de ser a «aberta»: %v", m["confirmado"])
	}
	// nenhuma situação com o papel: sem padrão, e o pedido fica com pendência clara em vez de cair em outra situação
	salvarSituacao(t, x.c, "venda", situacaoPorNome(t, x.c, "venda", "Anulada"), map[string]any{"cancela": false})
	if m := statusMapaDoCanal(t, x, conta); m["cancelado"] != [2]string{"", ""} {
		t.Fatalf("sem situação que cancele, o padrão fica vazio: %v", m["cancelado"])
	}
	// a venda já importada (2000201) é cancelada no canal; um pedido que já chega cancelado nunca vira venda e só é registrado
	x.mundo.AdicionarPedido(pedidoML("2000201", "cancelado", "MLB1", "CAM-01", 1, "60", "10", cpfComprador))
	x.importarPedidos(t, conta)
	if p := x.pedido(t, "2000201"); p["pendencia"] == nil || p["pendencia"] == "" {
		t.Fatalf("sem situação com o papel, o pedido fica pendente: %v", p)
	}
	if s := x.situacaoDaVenda(t, x.pedido(t, "2000201")["pedido_id"].(string)); s != "Fechada" {
		t.Fatalf("sem situação que cancele, a venda não cai em outra situação: %q", s)
	}
}
