package app_test

import (
	"testing"
)

// EST-02: transferência em dois passos (opt-in). Desligado, a transferência segue instantânea (TestTransferencias etc.).

func ligarTransito(t *testing.T, c *client) {
	t.Helper()
	cfg := c.do("GET", "/v1/estoque/configuracoes", nil).M()
	cfg["transferencia_transito"] = true
	expect(t, c.do("PUT", "/v1/estoque/configuracoes", cfg), 200)
}

func TestTransferenciaTransito(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Rede Trânsito")
	b := carregarBase(t, c)
	r := c.do("POST", "/v1/lojas", map[string]any{"nome": "Loja Destino"})
	expect(t, r, 201)
	destino := r.M()["id"].(string)
	r = c.do("POST", "/v1/produtos", produto(b, "Sabão", map[string]any{"lojas": []map[string]string{{"loja_id": b.loja, "atual": "20"}}}))
	expect(t, r, 201)
	item := r.M()["id"].(string)
	nova := func(q string) map[string]any {
		r := c.do("POST", "/v1/transferencias", map[string]any{"loja_origem_id": b.loja, "loja_destino_id": destino, "itens": []map[string]any{{"item_id": item, "quantidade": q}}})
		expect(t, r, 201)
		return r.M()
	}

	// modo desligado: instantânea, como sempre
	tr := nova("2")
	if tr["situacao"] != "concluida" || saldo(t, c, destino, item) != "2" {
		t.Fatalf("modo desligado: %v / %s", tr["situacao"], saldo(t, c, destino, item))
	}
	expect(t, c.do("POST", "/v1/transferencias/"+tr["id"].(string)+"/receber", map[string]any{}), 409)

	ligarTransito(t, c)
	// em trânsito não aumenta o saldo do destino; a origem baixa; a caminho aparece
	tr = nova("5")
	id := tr["id"].(string)
	if tr["situacao"] != "em_transito" || saldo(t, c, b.loja, item) != "13" || saldo(t, c, destino, item) != "2" {
		t.Fatalf("em trânsito: %v origem=%s destino=%s", tr["situacao"], saldo(t, c, b.loja, item), saldo(t, c, destino, item))
	}
	var ac []map[string]any
	c.do("GET", "/v1/transferencias-a-caminho?item_id="+item, nil).JSON(&ac)
	if len(ac) != 1 || ac[0]["loja_id"] != b.loja || ac[0]["quantidade"] != "5" {
		t.Fatalf("a caminho: %v", ac)
	}
	var lista struct{ Total int }
	c.do("GET", "/v1/transferencias?situacao=em_transito", nil).JSON(&lista)
	if lista.Total != 1 {
		t.Fatalf("filtro por situação: %d", lista.Total)
	}

	// cancelar devolve à origem
	r = c.do("POST", "/v1/transferencias/"+id+"/cancelar", nil)
	expect(t, r, 200)
	if r.M()["situacao"] != "cancelada" || saldo(t, c, b.loja, item) != "18" || saldo(t, c, destino, item) != "2" {
		t.Fatalf("cancelada: %s %s", saldo(t, c, b.loja, item), saldo(t, c, destino, item))
	}
	expect(t, c.do("POST", "/v1/transferencias/"+id+"/cancelar", nil), 409)
	expect(t, c.do("POST", "/v1/transferencias/"+id+"/receber", map[string]any{}), 409)

	// recebimento total
	id = nova("4")["id"].(string)
	r = c.do("POST", "/v1/transferencias/"+id+"/receber", map[string]any{})
	expect(t, r, 200)
	if r.M()["situacao"] != "recebida" || saldo(t, c, destino, item) != "6" || saldo(t, c, b.loja, item) != "14" {
		t.Fatalf("recebida: %v %s %s", r.M()["situacao"], saldo(t, c, destino, item), saldo(t, c, b.loja, item))
	}

	// parcial: exige motivo; falta vira perda (a origem não recupera)
	id = nova("6")["id"].(string) // origem 8
	expect(t, c.do("POST", "/v1/transferencias/"+id+"/receber", map[string]any{"itens": []map[string]any{{"ordem": 1, "qtd_recebida": "4"}}}), 422)
	r = c.do("POST", "/v1/transferencias/"+id+"/receber", map[string]any{"itens": []map[string]any{{"ordem": 1, "qtd_recebida": "4", "motivo": "Caixa avariada"}}})
	expect(t, r, 200)
	it := r.M()["itens"].([]any)[0].(map[string]any)
	if r.M()["situacao"] != "recebida_com_divergencia" || it["qtd_recebida"] != "4" || it["motivo"] != "Caixa avariada" || saldo(t, c, destino, item) != "10" || saldo(t, c, b.loja, item) != "8" {
		t.Fatalf("parcial: %v %s %s", r.M(), saldo(t, c, destino, item), saldo(t, c, b.loja, item))
	}

	// parcial devolvendo a falta à origem
	id = nova("3")["id"].(string) // origem 5
	expect(t, c.do("POST", "/v1/transferencias/"+id+"/receber", map[string]any{"resolucao_falta": "devolver_origem", "itens": []map[string]any{{"ordem": 1, "qtd_recebida": "1", "motivo": "Extravio"}}}), 200)
	if saldo(t, c, b.loja, item) != "7" || saldo(t, c, destino, item) != "11" {
		t.Fatalf("falta devolvida: %s %s", saldo(t, c, b.loja, item), saldo(t, c, destino, item))
	}

	// sobra: o destino ganha o que chegou e a origem ajusta a diferença
	id = nova("2")["id"].(string) // origem 5
	expect(t, c.do("POST", "/v1/transferencias/"+id+"/receber", map[string]any{"itens": []map[string]any{{"ordem": 1, "qtd_recebida": "3", "motivo": "Veio uma a mais"}}}), 200)
	if saldo(t, c, b.loja, item) != "4" || saldo(t, c, destino, item) != "14" {
		t.Fatalf("sobra: %s %s", saldo(t, c, b.loja, item), saldo(t, c, destino, item))
	}

	// só quem tem acesso à loja de destino recebe (S-04)
	id = nova("1")["id"].(string)
	base := []string{"estoque.transferencias.ver", "estoque.transferencias.criar", "itens.produtos.ver"}
	soOrigem := usuarioComLojas(t, h, c, "So origem", base, []string{b.loja})
	expect(t, soOrigem.do("POST", "/v1/transferencias/"+id+"/receber", map[string]any{}), 403)
	noDestino := usuarioComLojas(t, h, c, "No destino", base, []string{destino})
	expect(t, noDestino.do("POST", "/v1/transferencias/"+id+"/receber", map[string]any{}), 200)

	// quem só tem a loja de destino também recebe com falta devolvida e com sobra (os movimentos na origem são consequência)
	antes := saldo(t, c, b.loja, item)
	id = nova("3")["id"].(string)
	expect(t, noDestino.do("POST", "/v1/transferencias/"+id+"/receber", map[string]any{"resolucao_falta": "devolver_origem", "itens": []map[string]any{{"ordem": 1, "qtd_recebida": "1", "motivo": "Falta"}}}), 200)
	id = nova("1")["id"].(string)
	expect(t, noDestino.do("POST", "/v1/transferencias/"+id+"/receber", map[string]any{"itens": []map[string]any{{"ordem": 1, "qtd_recebida": "2", "motivo": "Sobra"}}}), 200)
	if saldo(t, c, b.loja, item) == antes {
		t.Fatal("os movimentos na origem não aconteceram")
	}

	// a sobra respeita «estoque negativo desligado»: a origem não pode ficar abaixo de zero
	cfg := c.do("GET", "/v1/estoque/configuracoes", nil).M()
	cfg["estoque_negativo"] = false
	expect(t, c.do("PUT", "/v1/estoque/configuracoes", cfg), 200)
	r = c.do("POST", "/v1/produtos", produto(b, "Item raro", map[string]any{"lojas": []map[string]string{{"loja_id": b.loja, "atual": "1"}}}))
	expect(t, r, 201)
	raro := r.M()["id"].(string)
	r = c.do("POST", "/v1/transferencias", map[string]any{"loja_origem_id": b.loja, "loja_destino_id": destino, "itens": []map[string]any{{"item_id": raro, "quantidade": "1"}}})
	expect(t, r, 201)
	idRaro := r.M()["id"].(string)
	expect(t, c.do("POST", "/v1/transferencias/"+idRaro+"/receber", map[string]any{"itens": []map[string]any{{"ordem": 1, "qtd_recebida": "3", "motivo": "Sobra"}}}), 409)
	// o item nasceu só na origem: sem linha no destino («sem loja») também prova que o destino não foi mexido
	if s := saldo(t, c, destino, raro); s != "0" && s != "sem loja" {
		t.Fatalf("recebimento recusado não pode mexer no destino: %s", saldo(t, c, destino, raro))
	}

	// L1: a NF-e não nasce de transferência cancelada
	expect(t, c.do("POST", "/v1/transferencias/"+idRaro+"/cancelar", nil), 200)
	expect(t, c.do("POST", "/v1/fiscal/nfe/de-transferencia", map[string]any{"transferencia_id": idRaro}), 404)
}

func TestTransferenciaTransitoLotes(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Lotes Trânsito")
	b := carregarBase(t, c)
	r := c.do("POST", "/v1/lojas", map[string]any{"nome": "Loja Shopping"})
	expect(t, r, 201)
	shopping := r.M()["id"].(string)
	p := produtoLote(t, c, b, "Biscoito", "0", nil)
	expect(t, entradaLote(c, p, "10", "B1", diaEm(20)), 201)
	expect(t, entradaLote(c, p, "10", "B2", diaEm(40)), 201)
	ligarTransito(t, c)
	r = c.do("POST", "/v1/transferencias", map[string]any{"loja_origem_id": b.loja, "loja_destino_id": shopping, "itens": []map[string]any{{"item_id": p, "quantidade": "14"}}})
	expect(t, r, 201)
	id := r.M()["id"].(string)
	if saldosLote(t, c, b.loja, p) != "B2=6" || saldosLote(t, c, shopping, p) != "" {
		t.Fatalf("em trânsito: %s | %s", saldosLote(t, c, b.loja, p), saldosLote(t, c, shopping, p))
	}
	// chegaram 12 de 14: a falta (2) sai do último lote e volta à origem no lote certo
	expect(t, c.do("POST", "/v1/transferencias/"+id+"/receber", map[string]any{"resolucao_falta": "devolver_origem", "itens": []map[string]any{{"ordem": 1, "qtd_recebida": "12", "motivo": "Quebra"}}}), 200)
	if saldosLote(t, c, shopping, p) != "B1=10 B2=2" || saldosLote(t, c, b.loja, p) != "B2=8" {
		t.Fatalf("lotes: %s | %s", saldosLote(t, c, b.loja, p), saldosLote(t, c, shopping, p))
	}
	if lotesDe(t, c, shopping, p)["B1"]["validade"] != diaEm(20) {
		t.Fatal("a validade acompanha o lote")
	}
	// cancelar devolve aos mesmos lotes
	r = c.do("POST", "/v1/transferencias", map[string]any{"loja_origem_id": b.loja, "loja_destino_id": shopping, "itens": []map[string]any{{"item_id": p, "quantidade": "3"}}})
	expect(t, r, 201)
	expect(t, c.do("POST", "/v1/transferencias/"+r.M()["id"].(string)+"/cancelar", nil), 200)
	if saldosLote(t, c, b.loja, p) != "B2=8" {
		t.Fatalf("cancelar: %s", saldosLote(t, c, b.loja, p))
	}
}

// M2: a sobra sai da origem no mesmo lote (o último) que o destino recebe.
func TestTransferenciaTransitoSobraNoLote(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Sobra Lote")
	b := carregarBase(t, c)
	r := c.do("POST", "/v1/lojas", map[string]any{"nome": "Loja Shopping"})
	expect(t, r, 201)
	shopping := r.M()["id"].(string)
	p := produtoLote(t, c, b, "Biscoito", "0", nil)
	expect(t, entradaLote(c, p, "10", "B1", diaEm(20)), 201)
	expect(t, entradaLote(c, p, "10", "B2", diaEm(40)), 201)
	ligarTransito(t, c)
	r = c.do("POST", "/v1/transferencias", map[string]any{"loja_origem_id": b.loja, "loja_destino_id": shopping, "itens": []map[string]any{{"item_id": p, "quantidade": "14"}}})
	expect(t, r, 201)
	// chegaram 15 de 14: a sobra vem do B2 nos dois lados
	expect(t, c.do("POST", "/v1/transferencias/"+r.M()["id"].(string)+"/receber", map[string]any{"itens": []map[string]any{{"ordem": 1, "qtd_recebida": "15", "motivo": "Veio uma a mais"}}}), 200)
	if saldosLote(t, c, shopping, p) != "B1=10 B2=5" || saldosLote(t, c, b.loja, p) != "B2=5" {
		t.Fatalf("lotes: origem %s | destino %s", saldosLote(t, c, b.loja, p), saldosLote(t, c, shopping, p))
	}
}
