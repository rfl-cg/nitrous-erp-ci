package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/canais/conector"
)

// CV-04: vínculo dos anúncios com os produtos, regras de estoque e de preço, de ponta a ponta contra o canal falso.

// prodCanal cria um produto com código, saldo, custo e preço de venda (tabela padrão) e devolve o id.
func prodCanal(t *testing.T, x *cenarioCanais, b base, nome, codigo, saldo, custo, preco string, extra map[string]any) string {
	t.Helper()
	e := map[string]any{"codigo": codigo, "custo": custo, "despesas_acessorias": "0",
		"lojas":  []map[string]any{{"loja_id": b.loja, "atual": saldo}},
		"precos": []map[string]any{{"tabela_id": b.tabela, "valor": preco}}}
	for k, v := range extra {
		e[k] = v
	}
	r := x.c.do("POST", "/v1/produtos", produto(b, nome, e))
	expect(t, r, 201)
	return r.M()["id"].(string)
}

// importar pede a importação da conta e roda o trabalhador até o fim.
func (x *cenarioCanais) importar(t *testing.T, conta uuid.UUID) {
	t.Helper()
	expect(t, x.c.do("POST", "/v1/canais/anuncios/importar", map[string]any{"conta_id": conta}), 202)
	rodadasCanais(t, x.h, 3)
}

func (x *cenarioCanais) anuncio(t *testing.T, ext string) map[string]any {
	t.Helper()
	var pag struct{ Items []map[string]any }
	x.c.do("GET", "/v1/canais/anuncios?busca="+ext+"&per_page=50", nil).JSON(&pag)
	for _, a := range pag.Items {
		if a["ext_id"] == ext {
			r := x.c.do("GET", "/v1/canais/anuncios/"+a["id"].(string), nil)
			expect(t, r, 200)
			return r.M()
		}
	}
	t.Fatalf("anúncio %s não encontrado: %v", ext, pag.Items)
	return nil
}

func (x *cenarioCanais) contaPronta(t *testing.T, vendedor string) uuid.UUID {
	t.Helper()
	conta := x.conectar(t, vendedor, "PJ")
	limparJobs(t, x.h)
	return conta
}

func anuncioFake(ext, sku, preco string, qtd int, vars ...conector.Variacao) conector.Anuncio {
	return conector.Anuncio{ExtID: ext, Titulo: "Anúncio " + ext, SKU: sku, Estado: "ativo", Preco: decimal.RequireFromString(preco), Qtd: qtd, Variacoes: vars}
}

func TestCanaisAnunciosVinculoAutomaticoPorSKU(t *testing.T) {
	h := setup(t)
	x := novoCenarioCanais(t, h, "Canais Vinculo")
	conta := x.contaPronta(t, "V1")
	b := carregarBase(t, x.c)
	p1 := prodCanal(t, x, b, "Camiseta", "CAM-01", "10", "20", "50", nil)
	p2 := prodCanal(t, x, b, "Caneca", "CAN-01", "7", "5", "30", map[string]any{"codigo_barras": "7896000000019"})
	prodCanal(t, x, b, "Duplicado minúsculo", "dup-1", "1", "1", "10", nil)
	prodCanal(t, x, b, "Duplicado maiúsculo", "DUP-1", "1", "1", "10", nil)
	// produto com grade: as variações têm código próprio
	rg := x.c.do("POST", "/v1/produtos", produto(b, "Tênis", map[string]any{"codigo": "TEN-001", "possui_variacoes": true, "precos": []map[string]any{{"tabela_id": b.tabela, "valor": "200,00"}},
		"variacoes": []map[string]any{
			{"variacao": "Preto 40", "estoque": []map[string]any{{"loja_id": b.loja, "atual": "8"}}},
			{"variacao": "Preto 41", "estoque": []map[string]any{{"loja_id": b.loja, "atual": "5"}}},
		}}))
	expect(t, rg, 201)
	vs := rg.M()["variacoes"].([]any)
	cod40, cod41 := vs[0].(map[string]any)["codigo"].(string), vs[1].(map[string]any)["codigo"].(string)

	x.mundo.SemearAnuncios([]conector.Anuncio{
		anuncioFake("A-SKU", "cam-01", "60", 99),        // código (sem diferenciar maiúsculas)
		anuncioFake("A-EAN", "7896000000019", "40", 99), // código de barras
		anuncioFake("A-SEMSKU", "", "10", 3),
		anuncioFake("A-NADA", "NAO-EXISTE", "10", 3),
		anuncioFake("A-DUP", "dup-1", "10", 3), // dois produtos (dup-1 e DUP-1)
		anuncioFake("A-VAR", "", "200", 0, conector.Variacao{ExtID: "V40", SKU: cod40, Qtd: 0}, conector.Variacao{ExtID: "V41", SKU: cod41, Qtd: 0}),
		anuncioFake("A-VARPARC", "", "200", 0, conector.Variacao{ExtID: "W40", SKU: cod40}, conector.Variacao{ExtID: "W99", SKU: "NAO-EXISTE"}),
	})
	x.importar(t, conta)

	a := x.anuncio(t, "A-SKU")
	if a["vinculo"] != "ok" || a["vinculo_origem"] != "sku" || a["item_id"] != p1 || a["situacao"] != "ok" || a["saldo_nitrous"] != "10.000" {
		t.Fatalf("vínculo por SKU: %v", a)
	}
	if a := x.anuncio(t, "A-EAN"); a["vinculo"] != "ok" || a["vinculo_origem"] != "ean" || a["item_id"] != p2 {
		t.Fatalf("vínculo por EAN: %v", a)
	}
	if a := x.anuncio(t, "A-SEMSKU"); a["vinculo"] != "sem" || a["situacao"] != "precisa_vinculo" || !strings.Contains(a["vinculo_motivo"].(string), "sem SKU") || a["item_id"] != nil {
		t.Fatalf("sem SKU precisa de vínculo: %v", a)
	}
	if a := x.anuncio(t, "A-NADA"); a["vinculo"] != "sem" || !strings.Contains(a["vinculo_motivo"].(string), "Nenhum produto") {
		t.Fatalf("SKU sem produto: %v", a)
	}
	if a := x.anuncio(t, "A-DUP"); a["vinculo"] != "divergente" || a["situacao"] != "conflito" || a["item_id"] != nil || !strings.Contains(a["vinculo_motivo"].(string), "2 produtos") {
		t.Fatalf("SKU em dois produtos é conflito, nada ligado: %v", a)
	}
	v := x.anuncio(t, "A-VAR")
	if v["vinculo"] != "ok" || v["item_id"] != nil || v["variacoes_total"].(float64) != 2 || v["variacoes_ligadas"].(float64) != 2 {
		t.Fatalf("variações ligadas a variações do produto: %v", v)
	}
	if p := x.anuncio(t, "A-VARPARC"); p["vinculo"] != "divergente" || !strings.Contains(p["vinculo_motivo"].(string), "1 de 2") {
		t.Fatalf("variações só em parte ligadas: %v", p)
	}

	// o estoque já foi enviado para o que ficou ligado, pelo saldo da loja da conta
	rodadasCanais(t, h, 2)
	if an, _ := x.mundo.Anuncio("A-SKU"); an.Qtd != 10 {
		t.Fatalf("o saldo 10 deveria ir ao canal: %d", an.Qtd)
	}
	if an, _ := x.mundo.Anuncio("A-VAR"); an.Variacoes[0].Qtd+an.Variacoes[1].Qtd != 13 {
		t.Fatalf("cada variação recebe o saldo da variação do produto (8 e 5): %v", an.Variacoes)
	}
	if an, _ := x.mundo.Anuncio("A-NADA"); an.Qtd != 3 {
		t.Fatalf("sem vínculo, o estoque do canal não é mexido: %d", an.Qtd)
	}

	// filtros da lista
	cont := func(q string) int {
		var pag struct{ Total int }
		x.c.do("GET", "/v1/canais/anuncios?"+q, nil).JSON(&pag)
		return pag.Total
	}
	for q, n := range map[string]int{"filtro=vinculados": 3, "filtro=sem_vinculo": 2, "filtro=conflitos": 2, "": 7, "busca=cam-01": 1, "estado=ativo": 7, "conta_id=" + conta.String(): 7} {
		if got := cont(q); got != n {
			t.Fatalf("filtro %q: esperava %d, veio %d", q, n, got)
		}
	}
	expect(t, x.c.do("GET", "/v1/canais/anuncios?filtro=qualquer", nil), 422)
	expect(t, x.c.do("GET", "/v1/canais/anuncios?ordem=-preco&per_page=2&page=2", nil), 200)
}

func TestCanaisAnunciosVinculoManual(t *testing.T) {
	h := setup(t)
	x := novoCenarioCanais(t, h, "Canais Manual")
	conta := x.contaPronta(t, "V1")
	b := carregarBase(t, x.c)
	p1 := prodCanal(t, x, b, "Produto um", "UM-01", "10", "5", "50", nil)
	p2 := prodCanal(t, x, b, "Produto dois", "DOIS-01", "4", "5", "50", nil)
	servico := x.c.do("POST", "/v1/servicos", map[string]any{"nome": "Instalação", "custo": "80", "valor_venda": "250,00", "lojas": []map[string]any{{"loja_id": b.loja}}})
	expect(t, servico, 201)
	grade := x.c.do("POST", "/v1/produtos", produto(b, "Com grade", map[string]any{"codigo": "GR-1", "possui_variacoes": true, "variacoes": []map[string]any{{"variacao": "A"}}}))
	expect(t, grade, 201)
	x.mundo.SemearAnuncios([]conector.Anuncio{
		anuncioFake("M1", "UM-01", "50", 0),
		anuncioFake("M2", "", "50", 0),
		anuncioFake("MV", "", "50", 0, conector.Variacao{ExtID: "X1", SKU: ""}, conector.Variacao{ExtID: "X2", SKU: ""}),
	})
	x.importar(t, conta)
	m1, m2, mv := x.anuncio(t, "M1"), x.anuncio(t, "M2"), x.anuncio(t, "MV")
	if m1["item_id"] != p1 || m2["vinculo"] != "sem" || mv["vinculo"] != "sem" {
		t.Fatalf("estado inicial: %v %v %v", m1, m2, mv)
	}

	// ligar à mão
	id2 := m2["id"].(string)
	r := x.c.do("PUT", "/v1/canais/anuncios/"+id2+"/vinculo", map[string]any{"item_id": p2})
	expect(t, r, 200)
	if r.M()["vinculo"] != "ok" || r.M()["vinculo_origem"] != "manual" || r.M()["item_id"] != p2 {
		t.Fatalf("vínculo manual: %s", r.Body)
	}
	rodadasCanais(t, h, 2)
	if an, _ := x.mundo.Anuncio("M2"); an.Qtd != 4 {
		t.Fatalf("ligar passa a enviar o estoque: %d", an.Qtd)
	}
	// o manual sobrevive à importação (o SKU do canal continua vazio) e à troca de SKU no canal
	x.mundo.AdicionarAnuncio(anuncioFake("M2", "UM-01", "50", 0))
	x.importar(t, conta)
	if a := x.anuncio(t, "M2"); a["item_id"] != p2 || a["vinculo_origem"] != "manual" {
		t.Fatalf("o vínculo manual não pode ser refeito pelo SKU: %v", a)
	}
	// desligar de propósito também sobrevive
	expect(t, x.c.do("PUT", "/v1/canais/anuncios/"+m1["id"].(string)+"/vinculo", map[string]any{}), 200)
	x.importar(t, conta)
	if a := x.anuncio(t, "M1"); a["vinculo"] != "sem" || a["item_id"] != nil || a["vinculo_origem"] != "manual" {
		t.Fatalf("desvinculado à mão continua desvinculado: %v", a)
	}
	// voltar ao automático
	r = x.c.do("PUT", "/v1/canais/anuncios/"+m1["id"].(string)+"/vinculo", map[string]any{"automatico": true})
	expect(t, r, 200)
	if r.M()["item_id"] != p1 || r.M()["vinculo_origem"] != "sku" {
		t.Fatalf("automático refaz pelo SKU: %s", r.Body)
	}

	// validações: produto de outra empresa, serviço, produto com grade, variação em anúncio sem variações, corpo em anúncio com variações
	outra := h.outraEmpresaCanais(t, "Canais Manual Outra", x.mundo)
	bo := carregarBase(t, outra.c)
	ro := outra.c.do("POST", "/v1/produtos", produto(bo, "Alheio", nil))
	expect(t, ro, 201)
	for nome, corpo := range map[string]map[string]any{
		"outra empresa": {"item_id": ro.M()["id"]},
		"inexistente":   {"item_id": uuid.NewString()},
		"serviço":       {"item_id": servico.M()["id"]},
		"grade":         {"item_id": grade.M()["id"]},
		"variações":     {"variacoes": []map[string]any{{"variacao_id": uuid.NewString()}}},
	} {
		if r := x.c.do("PUT", "/v1/canais/anuncios/"+id2+"/vinculo", corpo); r.Status != 422 {
			t.Fatalf("%s deveria dar 422: %d %s", nome, r.Status, r.Body)
		}
	}
	expect(t, x.c.do("PUT", "/v1/canais/anuncios/"+mv["id"].(string)+"/vinculo", map[string]any{"item_id": p1}), 422)
	expect(t, x.c.do("PUT", "/v1/canais/anuncios/"+uuid.NewString()+"/vinculo", map[string]any{"item_id": p1}), 404)

	// anúncio com variações: liga uma, deixa a outra «não enviar»
	vars := mv["variacoes"].([]any)
	v1, v2 := vars[0].(map[string]any)["id"].(string), vars[1].(map[string]any)["id"].(string)
	r = x.c.do("PUT", "/v1/canais/anuncios/"+mv["id"].(string)+"/vinculo", map[string]any{"variacoes": []map[string]any{{"variacao_id": v1, "item_id": p1}}})
	expect(t, r, 200)
	if r.M()["vinculo"] != "divergente" || r.M()["variacoes_ligadas"].(float64) != 1 {
		t.Fatalf("uma de duas ligada: %s", r.Body)
	}
	r = x.c.do("PUT", "/v1/canais/anuncios/"+mv["id"].(string)+"/vinculo", map[string]any{"variacoes": []map[string]any{{"variacao_id": v2, "enviar": false}}})
	expect(t, r, 200)
	if r.M()["vinculo"] != "ok" {
		t.Fatalf("a variação «não enviar» não conta como pendência: %s", r.Body)
	}
	rodadasCanais(t, h, 2)
	an, _ := x.mundo.Anuncio("MV")
	if an.Variacoes[0].Qtd != 10 || an.Variacoes[1].Qtd != 0 || x.mundo.Chamadas("anuncio-estoque") == 0 {
		t.Fatalf("só a variação ligada recebe estoque: %v", an.Variacoes)
	}
}

func TestCanaisAnunciosEstoqueRegrasEPausa(t *testing.T) {
	h := setup(t)
	x := novoCenarioCanais(t, h, "Canais Estoque Regras")
	conta := x.contaPronta(t, "V1")
	b := carregarBase(t, x.c)
	item := prodCanal(t, x, b, "Camiseta", "CAM-01", "10", "20", "50", nil)
	// kit de 2 copos: o kit envia quantos kits os componentes formam
	copo := prodCanal(t, x, b, "Copo", "COPO-1", "9", "2", "5", nil)
	prodCanal(t, x, b, "Kit copos", "KIT-1", "0", "4", "15", map[string]any{"possui_composicao": true, "componentes": []map[string]any{{"item_id": copo, "quantidade": "2"}}})
	x.mundo.SemearAnuncios([]conector.Anuncio{anuncioFake("E1", "CAM-01", "50", 0), anuncioFake("EK", "KIT-1", "15", 0)})
	x.importar(t, conta)
	rodadasCanais(t, h, 2)
	if an, _ := x.mundo.Anuncio("EK"); an.Qtd != 4 {
		t.Fatalf("kit de 2 copos com 9 copos: 4 kits: %d", an.Qtd)
	}
	// venda do componente move o kit (coalescido: 3 saídas, 1 chamada)
	chamadas := x.mundo.Chamadas("anuncio-estoque")
	for range 3 {
		expect(t, x.c.do("POST", "/v1/ajustes-estoque", map[string]any{"tipo": "saida", "itens": []map[string]any{{"item_id": copo, "quantidade": "1"}}}), 201)
	}
	rodadas(t, h, 5)
	if contaSQL(t, h, `SELECT count(*) FROM mkt_jobs j JOIN mkt_anuncios a ON a.id::text = j.alvo WHERE j.conta_id = $1 AND j.tipo = 'estoque' AND j.estado = 'pendente' AND a.ext_id = 'EK'`, conta) != 1 {
		t.Fatal("as 3 saídas do componente deveriam coalescer num job do kit")
	}
	rodadasCanais(t, h, 1)
	if an, _ := x.mundo.Anuncio("EK"); an.Qtd != 3 || x.mundo.Chamadas("anuncio-estoque") != chamadas+1 {
		t.Fatalf("6 copos: 3 kits, uma chamada só: %d (%d chamadas)", an.Qtd, x.mundo.Chamadas("anuncio-estoque")-chamadas)
	}

	id := x.anuncio(t, "E1")["id"].(string)
	// venda do produto ligado: o canal recebe o saldo novo
	expect(t, x.c.do("POST", "/v1/ajustes-estoque", map[string]any{"tipo": "saida", "itens": []map[string]any{{"item_id": item, "quantidade": "4"}}}), 201)
	rodadas(t, h, 5)
	rodadasCanais(t, h, 1)
	if an, _ := x.mundo.Anuncio("E1"); an.Qtd != 6 {
		t.Fatalf("saldo 6: %d", an.Qtd)
	}
	// pausar a sincronização: a venda seguinte não chega ao canal, e a ação explícita é recusada
	expect(t, x.c.do("POST", "/v1/canais/anuncios/"+id+"/pausar", map[string]any{"pausada": true}), 200)
	expect(t, x.c.do("POST", "/v1/ajustes-estoque", map[string]any{"tipo": "saida", "itens": []map[string]any{{"item_id": item, "quantidade": "1"}}}), 201)
	rodadas(t, h, 5)
	rodadasCanais(t, h, 1)
	if an, _ := x.mundo.Anuncio("E1"); an.Qtd != 6 {
		t.Fatalf("pausado não recebe estoque: %d", an.Qtd)
	}
	if a := x.anuncio(t, "E1"); a["sync_pausada"] != true || a["situacao"] != "sync_pausada" {
		t.Fatalf("situação pausada: %v", a)
	}
	expect(t, x.c.do("POST", "/v1/canais/anuncios/"+id+"/reenviar", map[string]any{"estoque": true}), 409)
	// retomar reenvia o saldo atual (5)
	expect(t, x.c.do("POST", "/v1/canais/anuncios/"+id+"/pausar", map[string]any{"pausada": false}), 200)
	rodadasCanais(t, h, 1)
	if an, _ := x.mundo.Anuncio("E1"); an.Qtd != 5 {
		t.Fatalf("retomar envia o saldo atual: %d", an.Qtd)
	}
	// «enviar estoque» desligado: ignora as mudanças, mas o reenvio explícito vale
	expect(t, x.c.do("PUT", "/v1/canais/anuncios/"+id+"/regras", map[string]any{"envia_estoque": false, "envia_preco": false}), 200)
	expect(t, x.c.do("POST", "/v1/ajustes-estoque", map[string]any{"tipo": "saida", "itens": []map[string]any{{"item_id": item, "quantidade": "1"}}}), 201)
	rodadas(t, h, 5)
	rodadasCanais(t, h, 1)
	if an, _ := x.mundo.Anuncio("E1"); an.Qtd != 5 {
		t.Fatalf("estoque desligado: %d", an.Qtd)
	}
	expect(t, x.c.do("POST", "/v1/canais/anuncios/"+id+"/reenviar", map[string]any{"estoque": true}), 202)
	rodadasCanais(t, h, 1)
	if an, _ := x.mundo.Anuncio("E1"); an.Qtd != 4 {
		t.Fatalf("reenvio explícito: %d", an.Qtd)
	}

	// regra reservado: quantidade fixa, nunca acima do saldo disponível; reserva de segurança desconta
	expect(t, x.c.do("PUT", "/v1/canais/anuncios/"+id+"/regras", map[string]any{"envia_estoque": true, "envia_preco": false, "qtd_fixa": 3}), 200)
	r := x.c.do("PUT", "/v1/canais/contas/"+conta.String()+"/config", map[string]any{"preco": map[string]any{"ajuste_pct": "0", "margem_minima_pct": "0"}, "estoque": map[string]any{"regra": "reservado", "reserva_seguranca": 2, "pausar_a_zero": true}})
	expect(t, r, 200)
	expect(t, x.c.do("POST", "/v1/canais/anuncios/lote", map[string]any{"anuncio_ids": []string{id}, "acao": "estoque"}), 200)
	rodadasCanais(t, h, 1)
	if an, _ := x.mundo.Anuncio("E1"); an.Qtd != 2 { // min(fixa 3, saldo 4 - reserva 2)
		t.Fatalf("fixa 3 limitada ao disponível (4-2): %d", an.Qtd)
	}
	h.db.Sys.Exec(context.Background(), `UPDATE item_lojas SET atual = 0 WHERE item_id = $1`, item)
	expect(t, x.c.do("POST", "/v1/canais/anuncios/lote", map[string]any{"anuncio_ids": []string{id}, "acao": "estoque"}), 200)
	rodadasCanais(t, h, 1)
	if an, _ := x.mundo.Anuncio("E1"); an.Qtd != 0 {
		t.Fatalf("nunca negativo: %d", an.Qtd)
	}
}

func TestCanaisAnunciosPrecoRegraMargemEDivergencia(t *testing.T) {
	h := setup(t)
	x := novoCenarioCanais(t, h, "Canais Preco")
	conta := x.contaPronta(t, "V1")
	b := carregarBase(t, x.c)
	prodCanal(t, x, b, "Camiseta", "CAM-01", "10", "60", "100", nil)
	x.mundo.SemearAnuncios([]conector.Anuncio{anuncioFake("P1", "CAM-01", "100", 0)})
	x.importar(t, conta)
	rodadasCanais(t, h, 2)
	a := x.anuncio(t, "P1")
	id := a["id"].(string)
	if a["preco_status"] != "" || a["preco_esperado"] != nil {
		t.Fatalf("sem «enviar preço», o preço não é gerido: %v", a)
	}

	// regra do canal: +8%, arredonda para ,90, margem mínima 12% sobre o custo
	cfg := func(ajuste, margem string, auto bool) {
		r := x.c.do("PUT", "/v1/canais/contas/"+conta.String()+"/config", map[string]any{
			"preco":   map[string]any{"ajuste_pct": ajuste, "arredondar_90": true, "margem_minima_pct": margem, "enviar_automatico": auto},
			"estoque": map[string]any{"regra": "compartilhado", "reserva_seguranca": 0, "pausar_a_zero": true}})
		expect(t, r, 200)
	}
	cfg("8", "12", false)
	expect(t, x.c.do("PUT", "/v1/canais/anuncios/"+id+"/regras", map[string]any{"envia_estoque": true, "envia_preco": true}), 200)
	a = x.anuncio(t, "P1")
	if a["preco_esperado"] != "108.90" || a["preco_status"] != "divergente" || a["situacao"] != "preco_divergente" || !strings.Contains(a["preco_motivo"].(string), "100,00") {
		t.Fatalf("108 vira 108,90 e o canal está em 100: %v", a)
	}
	var cont struct{ Total int }
	x.c.do("GET", "/v1/canais/anuncios?filtro=preco_divergente", nil).JSON(&cont)
	if cont.Total != 1 {
		t.Fatal("o filtro de preço divergente deveria achar o anúncio")
	}
	// reenviar o preço: vai o calculado e o estado volta a «ok»
	expect(t, x.c.do("POST", "/v1/canais/anuncios/"+id+"/reenviar", map[string]any{"preco": true}), 202)
	rodadasCanais(t, h, 1)
	if an, _ := x.mundo.Anuncio("P1"); !an.Preco.Equal(decimal.RequireFromString("108.90")) {
		t.Fatalf("preço enviado: %s", an.Preco)
	}
	if a = x.anuncio(t, "P1"); a["preco_status"] != "ok" || a["preco_canal"] != "108.90" {
		t.Fatalf("depois de enviar: %v", a)
	}

	// margem mínima: custo 60, margem de 12% exige preço >= 68,18; com a margem a 40% o preço de 108,90 (margem 44,9%) passa e a 50% não passa
	cfg("8", "50", false)
	if a = x.anuncio(t, "P1"); a["preco_status"] != "abaixo_margem" || a["situacao"] != "abaixo_margem" {
		t.Fatalf("abaixo da margem de 50%%: %v", a)
	}
	chamadas := x.mundo.Chamadas("anuncio-preco")
	expect(t, x.c.do("POST", "/v1/canais/anuncios/"+id+"/reenviar", map[string]any{"preco": true}), 202)
	rodadasCanais(t, h, 1)
	if x.mundo.Chamadas("anuncio-preco") != chamadas {
		t.Fatal("preço abaixo da margem mínima não pode ser enviado")
	}
	if contaSQL(t, h, `SELECT count(*) FROM mkt_jobs WHERE conta_id = $1 AND tipo = 'preco' AND estado = 'falhou' AND erro_publico ILIKE '%abaixo da margem mínima%'`, conta) != 1 {
		t.Fatal("o job deveria falhar com «abaixo da margem mínima»")
	}
	if contaSQL(t, h, `SELECT count(*) FROM mkt_log WHERE conta_id = $1 AND nivel = 'erro' AND mensagem ILIKE '%abaixo da margem mínima%'`, conta) != 1 {
		t.Fatal("a recusa deveria aparecer na atividade da conta")
	}
	if an, _ := x.mundo.Anuncio("P1"); !an.Preco.Equal(decimal.RequireFromString("108.90")) {
		t.Fatalf("o preço do canal não muda: %s", an.Preco)
	}

	// preço fixo do anúncio vale no lugar do cálculo (e passa pela mesma margem)
	cfg("8", "10", false)
	expect(t, x.c.do("PUT", "/v1/canais/anuncios/"+id+"/regras", map[string]any{"envia_estoque": true, "envia_preco": true, "preco_fixo": "199.90"}), 200)
	if a = x.anuncio(t, "P1"); a["preco_esperado"] != "199.90" || a["preco_status"] != "divergente" {
		t.Fatalf("preço fixo: %v", a)
	}
	expect(t, x.c.do("PUT", "/v1/canais/anuncios/"+id+"/regras", map[string]any{"envia_estoque": true, "envia_preco": true, "preco_fixo": "0"}), 422)

	// divergência vinda do canal: alguém mexeu no preço lá; com «enviar automaticamente», a sincronização corrige
	expect(t, x.c.do("PUT", "/v1/canais/anuncios/"+id+"/regras", map[string]any{"envia_estoque": true, "envia_preco": true}), 200)
	cfg("8", "10", true)
	x.mundo.AdicionarAnuncio(anuncioFake("P1", "CAM-01", "150", 0))
	x.importar(t, conta)
	rodadasCanais(t, h, 2)
	if an, _ := x.mundo.Anuncio("P1"); !an.Preco.Equal(decimal.RequireFromString("108.90")) {
		t.Fatalf("a sincronização corrige o preço quando é automático: %s", an.Preco)
	}
	if a = x.anuncio(t, "P1"); a["preco_status"] != "ok" {
		t.Fatalf("estado depois da correção: %v", a)
	}
	// com a pausa, a divergência fica à vista e nada é enviado
	expect(t, x.c.do("POST", "/v1/canais/anuncios/"+id+"/pausar", map[string]any{"pausada": true}), 200)
	x.mundo.AdicionarAnuncio(anuncioFake("P1", "CAM-01", "150", 0))
	x.importar(t, conta)
	rodadasCanais(t, h, 2)
	if an, _ := x.mundo.Anuncio("P1"); !an.Preco.Equal(decimal.RequireFromString("150")) {
		t.Fatalf("pausado, o preço não é corrigido: %s", an.Preco)
	}
	// validações da configuração
	for nome, corpo := range map[string]map[string]any{
		"ajuste": {"preco": map[string]any{"ajuste_pct": "9999"}, "estoque": map[string]any{"regra": "compartilhado"}},
		"margem": {"preco": map[string]any{"ajuste_pct": "0", "margem_minima_pct": "120"}, "estoque": map[string]any{"regra": "compartilhado"}},
		"regra":  {"preco": map[string]any{"ajuste_pct": "0"}, "estoque": map[string]any{"regra": "outra"}},
		"tabela": {"preco": map[string]any{"ajuste_pct": "0", "tabela_id": uuid.NewString()}, "estoque": map[string]any{"regra": "compartilhado"}},
	} {
		if r := x.c.do("PUT", "/v1/canais/contas/"+conta.String()+"/config", corpo); r.Status != 422 {
			t.Fatalf("config com %s inválido deveria dar 422: %d %s", nome, r.Status, r.Body)
		}
	}
	var lida map[string]any
	x.c.do("GET", "/v1/canais/contas/"+conta.String()+"/config", nil).JSON(&lida)
	if lida["loja_id"] != x.loja || lida["preco"].(map[string]any)["enviar_automatico"] != true {
		t.Fatalf("config lida: %v", lida)
	}
}

func TestCanaisAnunciosPrecoDeVariacoes(t *testing.T) {
	h := setup(t)
	x := novoCenarioCanais(t, h, "Canais Preco Var")
	conta := x.contaPronta(t, "V1")
	b := carregarBase(t, x.c)
	rg := x.c.do("POST", "/v1/produtos", produto(b, "Calça", map[string]any{"codigo": "CAL-1", "possui_variacoes": true,
		"variacoes": []map[string]any{{"variacao": "P", "valor": "80,00", "estoque": []map[string]any{{"loja_id": b.loja, "atual": "3"}}}, {"variacao": "M", "valor": "90,00", "estoque": []map[string]any{{"loja_id": b.loja, "atual": "2"}}}}}))
	expect(t, rg, 201)
	vs := rg.M()["variacoes"].([]any)
	x.mundo.SemearAnuncios([]conector.Anuncio{anuncioFake("CV", "", "85", 0, conector.Variacao{ExtID: "P", SKU: vs[0].(map[string]any)["codigo"].(string)}, conector.Variacao{ExtID: "M", SKU: vs[1].(map[string]any)["codigo"].(string)})})
	x.importar(t, conta)
	rodadasCanais(t, h, 2)
	a := x.anuncio(t, "CV")
	if a["vinculo"] != "ok" {
		t.Fatalf("variações ligadas: %v", a)
	}
	expect(t, x.c.do("POST", "/v1/canais/anuncios/"+a["id"].(string)+"/reenviar", map[string]any{"preco": true}), 202)
	rodadasCanais(t, h, 2)
	if x.mundo.Chamadas("anuncio-preco") != 2 {
		t.Fatalf("um envio de preço por variação: %d", x.mundo.Chamadas("anuncio-preco"))
	}
}

func TestCanaisAnunciosRessincronizarTudoELote(t *testing.T) {
	h := setup(t)
	x := novoCenarioCanais(t, h, "Canais Resync")
	conta := x.contaPronta(t, "V1")
	b := carregarBase(t, x.c)
	prodCanal(t, x, b, "Um", "UM-1", "5", "1", "10", nil)
	prodCanal(t, x, b, "Dois", "DOIS-1", "6", "1", "10", nil)
	x.mundo.SemearAnuncios([]conector.Anuncio{anuncioFake("R1", "UM-1", "10", 0), anuncioFake("R2", "DOIS-1", "10", 0), anuncioFake("R3", "", "10", 7)})
	x.importar(t, conta)
	rodadasCanais(t, h, 2)
	// o canal é mexido por fora; a ressincronização completa devolve o saldo do Nitrous aos anúncios ligados
	x.mundo.AdicionarAnuncio(anuncioFake("R1", "UM-1", "10", 99))
	x.mundo.AdicionarAnuncio(anuncioFake("R2", "DOIS-1", "10", 99))
	r := x.c.do("POST", "/v1/canais/contas/"+conta.String()+"/ressincronizar", nil)
	expect(t, r, 202)
	if r.M()["anuncios"].(float64) != 2 {
		t.Fatalf("os dois anúncios ligados entram na fila: %s", r.Body)
	}
	rodadasCanais(t, h, 4)
	a1, _ := x.mundo.Anuncio("R1")
	a2, _ := x.mundo.Anuncio("R2")
	a3, _ := x.mundo.Anuncio("R3")
	if a1.Qtd != 5 || a2.Qtd != 6 || a3.Qtd != 7 {
		t.Fatalf("saldo de volta nos ligados; o sem vínculo fica como está: %d %d %d", a1.Qtd, a2.Qtd, a3.Qtd)
	}
	// lote: um sem vínculo volta nas recusas, os outros seguem; pausar e retomar em lote
	ids := []string{x.anuncio(t, "R1")["id"].(string), x.anuncio(t, "R3")["id"].(string), uuid.NewString()}
	r = x.c.do("POST", "/v1/canais/anuncios/lote", map[string]any{"anuncio_ids": ids, "acao": "estoque"})
	expect(t, r, 200)
	if r.M()["feitos"].(float64) != 1 || len(r.M()["recusas"].([]any)) != 2 {
		t.Fatalf("lote: %s", r.Body)
	}
	expect(t, x.c.do("POST", "/v1/canais/anuncios/lote", map[string]any{"anuncio_ids": ids[:1], "acao": "pausar"}), 200)
	if x.anuncio(t, "R1")["sync_pausada"] != true {
		t.Fatal("pausar em lote")
	}
	expect(t, x.c.do("POST", "/v1/canais/anuncios/lote", map[string]any{"anuncio_ids": ids[:1], "acao": "qualquer"}), 422)
	expect(t, x.c.do("POST", "/v1/canais/anuncios/lote", map[string]any{"anuncio_ids": []string{}, "acao": "estoque"}), 422)
	// conta desconectada não importa nem ressincroniza
	expect(t, x.c.do("POST", "/v1/canais/contas/"+conta.String()+"/desconectar", nil), 204)
	expect(t, x.c.do("POST", "/v1/canais/contas/"+conta.String()+"/ressincronizar", nil), 409)
	expect(t, x.c.do("POST", "/v1/canais/anuncios/importar", map[string]any{"conta_id": conta}), 409)
}

func TestCanaisAnunciosIsolamentoEPermissoes(t *testing.T) {
	h := setup(t)
	a := novoCenarioCanais(t, h, "Canais Anuncios Iso A")
	b := h.outraEmpresaCanais(t, "Canais Anuncios Iso B", a.mundo)
	contaA := a.contaPronta(t, "VA")
	contaB := b.conectar(t, "VB", "PJ")
	limparJobs(t, h)
	ba := carregarBase(t, a.c)
	prodCanal(t, a, ba, "Camiseta", "CAM-01", "10", "20", "50", nil)
	a.mundo.SemearAnuncios([]conector.Anuncio{anuncioFake("I1", "CAM-01", "50", 0)})
	a.importar(t, contaA)
	an := a.anuncio(t, "I1")
	id := an["id"].(string)

	// a B não vê nem mexe nos anúncios nem na configuração da A
	var pag struct{ Total int }
	b.c.do("GET", "/v1/canais/anuncios", nil).JSON(&pag)
	if pag.Total != 0 {
		t.Fatalf("a B viu anúncio da A: %d", pag.Total)
	}
	expect(t, b.c.do("GET", "/v1/canais/anuncios/"+id, nil), 404)
	expect(t, b.c.do("PUT", "/v1/canais/anuncios/"+id+"/vinculo", map[string]any{}), 404)
	expect(t, b.c.do("PUT", "/v1/canais/anuncios/"+id+"/regras", map[string]any{"envia_estoque": true, "envia_preco": false}), 404)
	expect(t, b.c.do("POST", "/v1/canais/anuncios/"+id+"/pausar", map[string]any{"pausada": true}), 404)
	expect(t, b.c.do("POST", "/v1/canais/anuncios/"+id+"/reenviar", map[string]any{"estoque": true}), 404)
	expect(t, b.c.do("POST", "/v1/canais/anuncios/importar", map[string]any{"conta_id": contaA}), 404)
	expect(t, b.c.do("POST", "/v1/canais/contas/"+contaA.String()+"/ressincronizar", nil), 404)
	expect(t, b.c.do("GET", "/v1/canais/contas/"+contaA.String()+"/config", nil), 404)
	expect(t, b.c.do("PUT", "/v1/canais/contas/"+contaA.String()+"/config", map[string]any{"preco": map[string]any{"ajuste_pct": "0"}, "estoque": map[string]any{"regra": "compartilhado"}}), 404)
	// a B não liga o próprio anúncio a produto da A
	bb := carregarBase(t, b.c)
	_ = bb
	b.mundo.AdicionarAnuncio(anuncioFake("IB", "", "10", 1))
	b.importar(t, contaB)
	pa := a.c.do("GET", "/v1/produtos?q=Camiseta", nil)
	var lista struct{ Items []map[string]any }
	pa.JSON(&lista)
	expect(t, b.c.do("PUT", "/v1/canais/anuncios/"+b.anuncio(t, "IB")["id"].(string)+"/vinculo", map[string]any{"item_id": lista.Items[0]["id"]}), 422)

	// permissões
	sem, _ := usuarioNoGrupo(t, h, a.c, "Sem canais anúncios", []string{})
	ver, _ := usuarioNoGrupo(t, h, a.c, "Ver anúncios", []string{"canais.ver", "canais.anuncios.ver"})
	edt, _ := usuarioNoGrupo(t, h, a.c, "Editar anúncios", []string{"canais.ver", "canais.anuncios.ver", "canais.anuncios.editar"})
	somenteEditar, _ := usuarioNoGrupo(t, h, a.c, "Só editar anúncios", []string{"canais.anuncios.editar"})
	cfg := map[string]any{"preco": map[string]any{"ajuste_pct": "0"}, "estoque": map[string]any{"regra": "compartilhado"}}
	for nome, rq := range map[string]resp{
		"listar":         sem.do("GET", "/v1/canais/anuncios", nil),
		"obter":          sem.do("GET", "/v1/canais/anuncios/"+id, nil),
		"vincular":       ver.do("PUT", "/v1/canais/anuncios/"+id+"/vinculo", map[string]any{}),
		"regras":         ver.do("PUT", "/v1/canais/anuncios/"+id+"/regras", map[string]any{"envia_estoque": true, "envia_preco": false}),
		"pausar":         ver.do("POST", "/v1/canais/anuncios/"+id+"/pausar", map[string]any{"pausada": true}),
		"reenviar":       ver.do("POST", "/v1/canais/anuncios/"+id+"/reenviar", map[string]any{"estoque": true}),
		"lote":           ver.do("POST", "/v1/canais/anuncios/lote", map[string]any{"anuncio_ids": []string{id}, "acao": "estoque"}),
		"importar":       ver.do("POST", "/v1/canais/anuncios/importar", map[string]any{"conta_id": contaA}),
		"ressincron":     ver.do("POST", "/v1/canais/contas/"+contaA.String()+"/ressincronizar", nil),
		"config-ver":     sem.do("GET", "/v1/canais/contas/"+contaA.String()+"/config", nil),
		"config-salvar":  edt.do("PUT", "/v1/canais/contas/"+contaA.String()+"/config", cfg),
		"listar-sem-ver": somenteEditar.do("GET", "/v1/canais/anuncios", nil),
	} {
		if rq.Status != 403 {
			t.Fatalf("%s deveria dar 403: %d %s", nome, rq.Status, rq.Body)
		}
	}
	expect(t, ver.do("GET", "/v1/canais/anuncios", nil), 200)
	expect(t, ver.do("GET", "/v1/canais/anuncios/"+id, nil), 200)
	expect(t, ver.do("GET", "/v1/canais/contas/"+contaA.String()+"/config", nil), 200)
	expect(t, edt.do("PUT", "/v1/canais/anuncios/"+id+"/regras", map[string]any{"envia_estoque": true, "envia_preco": false}), 200)
	expect(t, edt.do("POST", "/v1/canais/anuncios/importar", map[string]any{"conta_id": contaA}), 202)

	// loja sem acesso: quem só acessa a loja da A não vê anúncios de conta de outra loja
	r := a.c.do("POST", "/v1/lojas", map[string]any{"nome": "Filial Anúncios"})
	expect(t, r, 201)
	h.db.Sys.Exec(context.Background(), `UPDATE mkt_contas SET loja_id = $2 WHERE id = $1`, contaA, r.M()["id"])
	var vazio struct{ Total int }
	ver.do("GET", "/v1/canais/anuncios", nil).JSON(&vazio)
	if vazio.Total != 0 {
		t.Fatalf("sem acesso à loja da conta, sem anúncios: %d", vazio.Total)
	}
	expect(t, ver.do("GET", "/v1/canais/anuncios/"+id, nil), 403)
	expect(t, edt.do("PUT", "/v1/canais/anuncios/"+id+"/regras", map[string]any{"envia_estoque": true, "envia_preco": false}), 403)
	a.c.do("GET", "/v1/canais/anuncios", nil).JSON(&vazio)
	if vazio.Total != 1 {
		t.Fatalf("o administrador vê: %d", vazio.Total)
	}
}

func TestCanaisAnunciosMCP(t *testing.T) {
	h := setup(t)
	x := novoCenarioCanais(t, h, "Canais Anuncios MCP")
	conta := x.contaPronta(t, "V1")
	b := carregarBase(t, x.c)
	p := prodCanal(t, x, b, "Camiseta", "CAM-01", "10", "20", "50", nil)
	x.mundo.SemearAnuncios([]conector.Anuncio{anuncioFake("N1", "", "50", 0), anuncioFake("N2", "CAM-01", "50", 0)})
	x.importar(t, conta)
	rodadasCanais(t, h, 2)

	leit := x.c.do("POST", "/v1/chaves-api", map[string]any{"nome": "Leitura anúncios", "escopos": []string{"mcp:read"}})
	expect(t, leit, 201)
	escr := x.c.do("POST", "/v1/chaves-api", map[string]any{"nome": "Escrita anúncios", "escopos": []string{"mcp:read", "mcp:write"}})
	expect(t, escr, 201)
	ctx := context.Background()
	sl, err := mcpSession(t, h, leit.M()["chave"].(string))
	if err != nil {
		t.Fatal(err)
	}
	defer sl.Close()
	res, err := sl.CallTool(ctx, &mcp.CallToolParams{Name: "listar_anuncios_canais", Arguments: map[string]any{"filtro": "sem_vinculo"}})
	if err != nil || res.IsError {
		t.Fatalf("listar: %v %+v", err, res)
	}
	txt := textoMCP(res)
	if !strings.Contains(txt, "N1") || strings.Contains(txt, `"ext_id":"N2"`) || !strings.Contains(txt, "precisa_vinculo") {
		t.Fatalf("a lista deveria trazer só o anúncio sem vínculo: %s", txt)
	}
	if res, _ = sl.CallTool(ctx, &mcp.CallToolParams{Name: "vincular_anuncio_canal", Arguments: map[string]any{"anuncio_id": uuid.NewString()}}); res != nil && !res.IsError {
		t.Fatal("a chave só de leitura não vincula")
	}
	sw, err := mcpSession(t, h, escr.M()["chave"].(string))
	if err != nil {
		t.Fatal(err)
	}
	defer sw.Close()
	id := x.anuncio(t, "N1")["id"].(string)
	res, err = sw.CallTool(ctx, &mcp.CallToolParams{Name: "vincular_anuncio_canal", Arguments: map[string]any{"anuncio_id": id, "item_id": p}})
	if err != nil || res.IsError || !strings.Contains(textoMCP(res), `"vinculo":"ok"`) {
		t.Fatalf("vincular: %v %+v", err, res)
	}
	if res, _ = sw.CallTool(ctx, &mcp.CallToolParams{Name: "vincular_anuncio_canal", Arguments: map[string]any{"anuncio_id": id, "item_id": "x"}}); !res.IsError {
		t.Fatal("id inválido deveria dar erro")
	}
	rodadasCanais(t, h, 2)
	x.mundo.AdicionarAnuncio(anuncioFake("N1", "", "50", 77))
	res, err = sw.CallTool(ctx, &mcp.CallToolParams{Name: "sincronizar_anuncio_canal", Arguments: map[string]any{"anuncio_id": id, "estoque": true}})
	if err != nil || res.IsError {
		t.Fatalf("sincronizar: %v %+v", err, res)
	}
	rodadasCanais(t, h, 1)
	if an, _ := x.mundo.Anuncio("N1"); an.Qtd != 10 {
		t.Fatalf("o MCP reenviou o saldo: %d", an.Qtd)
	}
	res, err = sw.CallTool(ctx, &mcp.CallToolParams{Name: "sincronizar_anuncio_canal", Arguments: map[string]any{"conta_id": conta.String()}})
	if err != nil || res.IsError || !strings.Contains(textoMCP(res), `"anuncios":2`) {
		t.Fatalf("ressincronizar a conta: %v %+v", err, res)
	}
}

// SEG-34: o permalink que o canal devolve só fica gravado quando é http(s); javascript:, data: e afins viram vazio e o anúncio
// continua sincronizando (o link do fake, https, segue igual).
func TestCanaisAnunciosPermalinkSoHTTP(t *testing.T) {
	h := setup(t)
	x := novoCenarioCanais(t, h, "Canais Permalink")
	conta := x.contaPronta(t, "PL1")
	com := func(ext, link string) conector.Anuncio {
		a := anuncioFake(ext, "SKU-"+ext, "10", 1)
		a.Permalink = link
		return a
	}
	x.mundo.SemearAnuncios([]conector.Anuncio{
		com("P-OK", "https://produto.exemplo.com.br/P-OK"),
		com("P-HTTP", "http://loja.exemplo.com/p/1"),
		com("P-JS", "javascript:alert(1)"),
		com("P-DATA", "data:text/html,<script>alert(1)</script>"),
		com("P-USER", "https://u:p@loja.exemplo.com/p/1"),
		com("P-REL", "//loja.exemplo.com/p/1"),
	})
	x.importar(t, conta)
	for ext, quer := range map[string]string{
		"P-OK": "https://produto.exemplo.com.br/P-OK", "P-HTTP": "http://loja.exemplo.com/p/1",
		"P-JS": "", "P-DATA": "", "P-USER": "", "P-REL": "",
	} {
		a := x.anuncio(t, ext) // o anúncio entrou mesmo com o link recusado
		if got, _ := a["permalink"].(string); got != quer {
			t.Errorf("%s: permalink %q, quero %q", ext, got, quer)
		}
	}
}
