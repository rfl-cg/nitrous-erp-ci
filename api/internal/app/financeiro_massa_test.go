package app_test

import (
	"context"
	"strings"
	"testing"
)

// GAP-03: ajuste em massa, duplicar com novo vencimento e importação de contas por planilha.

func massaLanc(t *testing.T, c *client, tipo string, corpo map[string]any) string {
	t.Helper()
	r := c.do("POST", "/v1/financeiro/contas-a-"+tipo, corpo)
	expect(t, r, 201)
	return r.M()["id"].(string)
}

func massaLancamento(t *testing.T, c *client, tipo, id string) map[string]any {
	t.Helper()
	r := c.do("GET", "/v1/financeiro/contas-a-"+tipo+"/"+id, nil)
	expect(t, r, 200)
	return r.M()
}

// resultado devolve a linha do resultado do ajuste para o id.
func linhaAjuste(t *testing.T, r resp, id string) map[string]any {
	t.Helper()
	for _, it := range r.M()["itens"].([]any) {
		m := it.(map[string]any)
		if m["id"] == id {
			return m
		}
	}
	t.Fatalf("o id %s não veio no resultado: %s", id, r.Body)
	return nil
}

func TestAjusteEmMassaLancamentos(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Fin Ajuste Massa")
	b := montarFin(t, c)
	const ajustar = "/v1/financeiro/contas-a-pagar/ajustar-em-massa"

	a := massaLanc(t, c, "pagar", b.pagar(map[string]any{"descricao": "A", "competencia": "2026-12-05"}))
	bb := massaLanc(t, c, "pagar", b.pagar(map[string]any{"descricao": "B", "competencia": "2026-12-05"}))
	antigo := massaLanc(t, c, "pagar", b.pagar(map[string]any{"descricao": "Antigo", "competencia": "2026-11-01"}))
	pago := massaLanc(t, c, "pagar", b.pagar(map[string]any{"descricao": "Pago", "competencia": "2026-12-05", "valor": "100,00"}))
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/"+pago+"/baixas", map[string]any{}), 200)
	rec := massaLanc(t, c, "receber", b.receber(nil))

	// nada escolhido
	expect(t, c.do("POST", ajustar, map[string]any{"ids": []string{a}}), 422)
	// centro e limpar juntos
	expect(t, c.do("POST", ajustar, map[string]any{"ids": []string{a}, "centro_custo_id": b.centro, "limpar_centro_custo": true}), 422)

	fecharArea(t, c, "financeiro", "2026-11-30")
	r := c.do("POST", ajustar, map[string]any{"ids": []string{a, bb, antigo, pago, rec, a}, "plano_conta_id": b.despesa2, "centro_custo_id": b.centro, "vencimento": "2027-01-20"})
	expect(t, r, 200)
	if n := len(r.M()["itens"].([]any)); n != 5 { // o id repetido vale uma vez
		t.Fatalf("itens: %d (%s)", n, r.Body)
	}
	for _, id := range []string{a, bb} {
		if l := linhaAjuste(t, r, id); l["ok"] != true {
			t.Fatalf("%s deveria ajustar: %v", id, l)
		}
		m := massaLancamento(t, c, "pagar", id)
		if m["plano_conta_id"] != b.despesa2 || m["centro_custo_id"] != b.centro || m["vencimento"] != "2027-01-20" {
			t.Fatalf("lançamento %s não mudou: %v", id, m)
		}
	}
	// período fechado: recusa só este
	if l := linhaAjuste(t, r, antigo); l["ok"] == true || !strings.Contains(l["erro"].(string), "fechado") {
		t.Fatalf("período fechado: %v", l)
	}
	if m := massaLancamento(t, c, "pagar", antigo); m["plano_conta_id"] != b.despesa || m["vencimento"] != "2026-12-10" {
		t.Fatalf("o lançamento do período fechado mudou: %v", m)
	}
	// quitado não muda de vencimento
	if l := linhaAjuste(t, r, pago); l["ok"] == true || l["erro"] == "" {
		t.Fatalf("quitado: %v", l)
	}
	// o id do outro lado (a receber) não é achado nas contas a pagar
	if l := linhaAjuste(t, r, rec); l["ok"] == true {
		t.Fatalf("conta a receber ajustada pelo a pagar: %v", l)
	}
	if got := r.M()["atualizados"].(float64); got != 2 {
		t.Fatalf("atualizados: %v", got)
	}
	if got := r.M()["recusados"].(float64); got != 3 {
		t.Fatalf("recusados: %v", got)
	}

	// plano do outro lado (receita) numa conta a pagar: recusa a linha, não o lote
	fecharArea(t, c, "financeiro", "")
	r = c.do("POST", ajustar, map[string]any{"ids": []string{a, bb}, "plano_conta_id": b.receita})
	expect(t, r, 200)
	if r.M()["atualizados"].(float64) != 0 || r.M()["recusados"].(float64) != 2 {
		t.Fatalf("plano do lado errado: %s", r.Body)
	}
	// limpar o centro de custo
	r = c.do("POST", ajustar, map[string]any{"ids": []string{a}, "limpar_centro_custo": true})
	expect(t, r, 200)
	if m := massaLancamento(t, c, "pagar", a); m["centro_custo_id"] != nil {
		t.Fatalf("centro não saiu: %v", m["centro_custo_id"])
	}
	// situação: só pendente
	sit := c.do("POST", "/v1/financeiro/situacoes", map[string]any{"nome": "Aguardando nota", "cor": "azul"})
	expect(t, sit, 201)
	sid := sit.M()["id"].(string)
	r = c.do("POST", ajustar, map[string]any{"ids": []string{a}, "situacao_id": sid})
	expect(t, r, 200)
	if m := massaLancamento(t, c, "pagar", a); m["situacao_id"] != sid {
		t.Fatalf("situação não mudou: %v", m["situacao_id"])
	}
	var quitada string
	for _, s := range lista(t, c, "/v1/financeiro/situacoes") {
		if s["quitado"] == true {
			quitada = s["id"].(string)
		}
	}
	r = c.do("POST", ajustar, map[string]any{"ids": []string{bb}, "situacao_id": quitada})
	expect(t, r, 200)
	if l := linhaAjuste(t, r, bb); l["ok"] == true {
		t.Fatalf("não pode ir para situação quitada: %v", l)
	}
	// o histórico guarda o ajuste em massa
	r = c.do("GET", "/v1/financeiro/contas-a-pagar/"+a+"/eventos", nil)
	expect(t, r, 200)
	if !strings.Contains(string(r.Body), "em_massa") {
		t.Fatalf("o histórico não marca o ajuste em massa: %s", r.Body)
	}

	// outra empresa não enxerga estes ids
	o, _ := h.empresa("Fin Ajuste Massa Outra")
	montarFin(t, o)
	r = o.do("POST", ajustar, map[string]any{"ids": []string{a}, "vencimento": "2030-01-01"})
	expect(t, r, 200)
	if l := linhaAjuste(t, r, a); l["ok"] == true {
		t.Fatalf("a outra empresa ajustou o lançamento: %v", l)
	}
	if m := massaLancamento(t, c, "pagar", a); m["vencimento"] != "2027-01-20" {
		t.Fatalf("vencimento mudou: %v", m["vencimento"])
	}
}

// Permissão de editar vale por lado: quem edita só contas a receber não ajusta contas a pagar, e vice-versa.
func TestAjusteEmMassaPermissaoPorLado(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Fin Ajuste Perm")
	b := montarFin(t, c)
	p := massaLanc(t, c, "pagar", b.pagar(nil))
	rc := massaLanc(t, c, "receber", b.receber(nil))
	soReceber, _ := usuarioNoGrupo(t, h, c, "Cobranca Ajuste", []string{"financeiro.receber.ver", "financeiro.receber.editar", "financeiro.auxiliares.ver"})
	soPagar, _ := usuarioNoGrupo(t, h, c, "Pagamentos Ajuste", []string{"financeiro.pagar.ver", "financeiro.pagar.editar", "financeiro.auxiliares.ver"})
	semEditar, _ := usuarioNoGrupo(t, h, c, "Leitura Ajuste", []string{"financeiro.pagar.ver", "financeiro.receber.ver"})
	corpoP := map[string]any{"ids": []string{p}, "vencimento": "2027-02-01"}
	corpoR := map[string]any{"ids": []string{rc}, "vencimento": "2027-02-01"}
	expect(t, soReceber.do("POST", "/v1/financeiro/contas-a-pagar/ajustar-em-massa", corpoP), 403)
	expect(t, soReceber.do("POST", "/v1/financeiro/contas-a-receber/ajustar-em-massa", corpoR), 200)
	expect(t, soPagar.do("POST", "/v1/financeiro/contas-a-receber/ajustar-em-massa", corpoR), 403)
	expect(t, soPagar.do("POST", "/v1/financeiro/contas-a-pagar/ajustar-em-massa", corpoP), 200)
	expect(t, semEditar.do("POST", "/v1/financeiro/contas-a-pagar/ajustar-em-massa", corpoP), 403)
	expect(t, semEditar.do("POST", "/v1/financeiro/contas-a-receber/ajustar-em-massa", corpoR), 403)
	if m := massaLancamento(t, c, "pagar", p); m["vencimento"] != "2027-02-01" {
		t.Fatalf("vencimento: %v", m["vencimento"])
	}
}

// Alçada (OE-19): o ajuste em massa não mexe em valor; a baixa de conta acima do limite continua pedindo aprovação.
func TestAjusteEmMassaNaoContornaAlcada(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Fin Ajuste Alcada")
	b := montarFin(t, c)
	definirAlcada(t, c, "pagamento", "500,00", true, nil)
	id := massaLanc(t, c, "pagar", b.pagar(nil)) // R$ 1.000
	r := c.do("POST", "/v1/financeiro/contas-a-pagar/ajustar-em-massa", map[string]any{"ids": []string{id}, "vencimento": "2027-03-01", "plano_conta_id": b.despesa2})
	expect(t, r, 200)
	if l := linhaAjuste(t, r, id); l["ok"] != true {
		t.Fatalf("ajuste: %v", l)
	}
	if m := massaLancamento(t, c, "pagar", id); m["valor"] != "1000.00" {
		t.Fatalf("o valor mudou: %v", m["valor"])
	}
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/"+id+"/baixas", map[string]any{}), 409)
}

func TestDuplicarLancamentoComNovoVencimento(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Fin Duplicar Venc")
	b := montarFin(t, c)
	orig := massaLanc(t, c, "pagar", b.pagar(map[string]any{"competencia": "2026-11-01"}))
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/"+orig+"/baixas", map[string]any{"valor": "400,00"}), 200)

	// sem corpo: cópia igual, em aberto e sem baixas
	r := c.do("POST", "/v1/financeiro/contas-a-pagar/"+orig+"/duplicar", nil)
	expect(t, r, 201)
	m := r.M()
	if m["id"] == orig || m["vencimento"] != "2026-12-10" || m["valor_pago"] != "0.00" || len(m["baixas"].([]any)) != 0 || m["status"] == "confirmado" {
		t.Fatalf("cópia: %v", m)
	}
	// com novo vencimento: a competência acompanha
	r = c.do("POST", "/v1/financeiro/contas-a-pagar/"+orig+"/duplicar", map[string]any{"vencimento": "2027-01-15"})
	expect(t, r, 201)
	m = r.M()
	if m["vencimento"] != "2027-01-15" || m["competencia"] != "2027-01-15" || m["valor"] != "1000.00" || m["valor_pago"] != "0.00" {
		t.Fatalf("cópia com vencimento: %v", m)
	}
	// competência própria
	r = c.do("POST", "/v1/financeiro/contas-a-pagar/"+orig+"/duplicar", map[string]any{"vencimento": "2027-02-15", "competencia": "2027-02-01"})
	expect(t, r, 201)
	if r.M()["competencia"] != "2027-02-01" {
		t.Fatalf("competência: %v", r.M()["competencia"])
	}
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/"+orig+"/duplicar", map[string]any{"vencimento": "15/01/2027"}), 422)
	// o original não mudou
	if o := massaLancamento(t, c, "pagar", orig); o["valor_pago"] != "400.00" || o["vencimento"] != "2026-12-10" {
		t.Fatalf("original: %v", o)
	}
	// período fechado: a cópia da competência fechada é recusada; com vencimento adiante, passa
	fecharArea(t, c, "financeiro", "2026-11-30")
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/"+orig+"/duplicar", nil), 409)
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/"+orig+"/duplicar", map[string]any{"vencimento": "2027-03-10"}), 201)
	// permissão: quem só vê não duplica
	leitor, _ := usuarioNoGrupo(t, h, c, "Leitor Duplicar", []string{"financeiro.pagar.ver"})
	expect(t, leitor.do("POST", "/v1/financeiro/contas-a-pagar/"+orig+"/duplicar", map[string]any{"vencimento": "2027-03-10"}), 403)
}

func TestImportarLancamentosPorPlanilha(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Fin Importar Lanc")
	montarFin(t, c)
	forn := fornecedor(t, c, "04221987000125", "Espumil Importacao")
	_ = forn
	fecharArea(t, c, "financeiro", "2026-10-31")

	// modelo
	r := c.do("GET", "/v1/financeiro/contas-a-pagar/importacoes/modelo", nil)
	expect(t, r, 200)
	if len(r.Body) < 500 {
		t.Fatalf("modelo vazio: %d bytes", len(r.Body))
	}

	csv := "Histórico;Data de vencimento;Qtd Reais;Plano de contas;Fornecedor;Competência;Centro de custo\n" +
		"Aluguel jan;10/01/2027;2.500,00;1.1.1;Espumil Importacao;01/01/2027;Loja principal\n" +
		"Luz jan;15/01/2027;480,90;1.1.2;;;\n" +
		"Data ruim;31/02/2027;100,00;1.1.1;;;\n" +
		"Plano inexistente;10/01/2027;100,00;9.9.9;;;\n" +
		"Período fechado;10/11/2026;100,00;1.1.1;;05/10/2026;\n" +
		"Pessoa inexistente;10/01/2027;100,00;1.1.1;Fulano Que Não Existe;;\n" +
		"Sem valor;10/01/2027;;1.1.1;;;\n"
	up := c.upload("/v1/financeiro/contas-a-pagar/importacoes", "contas.csv", []byte(csv))
	expect(t, up, 201)
	id := up.M()["id"].(string)
	mapa := up.M()["mapeamento"].(map[string]any)
	if mapa["Histórico"] != "descricao" || mapa["Data de vencimento"] != "vencimento" || mapa["Plano de contas"] != "plano" {
		t.Fatalf("mapeamento sugerido: %v", mapa)
	}
	if _, ok := mapa["Qtd Reais"]; ok {
		t.Fatalf("Qtd Reais não deveria ser sugerida: %v", mapa)
	}
	// valor sem mapear: recusa
	expect(t, c.do("PUT", "/v1/importacoes-financeiro/"+id+"/mapeamento", map[string]any{"mapeamento": mapa}), 422)
	mapa["Qtd Reais"] = "valor"
	r = c.do("PUT", "/v1/importacoes-financeiro/"+id+"/mapeamento", map[string]any{"mapeamento": mapa})
	expect(t, r, 200)
	if r.M()["total"].(float64) != 7 || r.M()["validas"].(float64) != 2 || r.M()["invalidas"].(float64) != 5 {
		t.Fatalf("prévia: %s", r.Body)
	}
	linhas := r.M()["linhas"].([]any)
	if l := linhas[0].(map[string]any); l["valida"] != true || l["plano"] == "" {
		t.Fatalf("linha 2: %v", l)
	}
	if l := linhas[4].(map[string]any); !strings.Contains(strings.Join(massaTextos(l["erros"]), " "), "echado") {
		t.Fatalf("período fechado na prévia: %v", l)
	}
	if l := linhas[5].(map[string]any); !strings.Contains(strings.Join(massaTextos(l["erros"]), " "), "não encontrado") {
		t.Fatalf("pessoa: %v", l)
	}
	// nada foi criado antes de confirmar
	if n := c.do("GET", "/v1/financeiro/contas-a-pagar?de=2027-01-01&ate=2027-01-31", nil).M()["total"].(float64); n != 0 {
		t.Fatalf("a prévia gravou %v lançamentos", n)
	}
	r = c.do("POST", "/v1/importacoes-financeiro/"+id+"/confirmar", nil)
	expect(t, r, 200)
	if r.M()["importados"].(float64) != 2 || len(r.M()["erros"].([]any)) != 5 {
		t.Fatalf("resultado: %s", r.Body)
	}
	if e := r.M()["erros"].([]any)[0].(map[string]any); e["linha"].(float64) != 4 {
		t.Fatalf("erro da linha da planilha: %v", e)
	}
	expect(t, c.do("POST", "/v1/importacoes-financeiro/"+id+"/confirmar", nil), 409) // não repete
	l := c.do("GET", "/v1/financeiro/contas-a-pagar?de=2027-01-01&ate=2027-01-31", nil)
	expect(t, l, 200)
	if l.M()["total"].(float64) != 2 {
		t.Fatalf("lançamentos: %s", l.Body)
	}
	for _, it := range l.M()["items"].([]any) {
		m := it.(map[string]any)
		if m["status"] == "confirmado" || m["valor_pago"] != "0.00" {
			t.Fatalf("a importação não deve baixar: %v", m)
		}
	}
	// a ligação das colunas fica salva para a próxima planilha igual
	up2 := c.upload("/v1/financeiro/contas-a-pagar/importacoes", "contas2.csv", []byte(csv))
	expect(t, up2, 201)
	if up2.M()["mapeamento"].(map[string]any)["Qtd Reais"] != "valor" {
		t.Fatalf("ligação não foi lembrada: %v", up2.M()["mapeamento"])
	}
	hist := c.do("GET", "/v1/financeiro/contas-a-pagar/importacoes", nil)
	expect(t, hist, 200)
	var hl []any
	hist.JSON(&hl)
	if len(hl) < 2 {
		t.Fatalf("histórico: %s", hist.Body)
	}
	// permissão e isolamento
	semCriar, _ := usuarioNoGrupo(t, h, c, "Sem Criar Imp", []string{"financeiro.pagar.ver", "financeiro.receber.criar", "financeiro.receber.ver"})
	expect(t, semCriar.upload("/v1/financeiro/contas-a-pagar/importacoes", "x.csv", []byte(csv)), 403)
	expect(t, semCriar.do("PUT", "/v1/importacoes-financeiro/"+id+"/mapeamento", map[string]any{"mapeamento": mapa}), 403)
	o, _ := h.empresa("Fin Importar Lanc Outra")
	expect(t, o.do("GET", "/v1/importacoes-financeiro/"+up2.M()["id"].(string), nil), 404)
}

func massaTextos(v any) []string {
	var out []string
	for _, x := range v.([]any) {
		out = append(out, x.(string))
	}
	return out
}

// Revisão do GAP-03: dois cliques em «Importar» não importam duas vezes; uma importação parada pode ser retomada sem duplicar;
// «1.500» é mil e quinhentos; o ajuste em massa limita a 1 a 500 ids.
func TestImportarLancamentosSemDuplicarERetomada(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Fin Importar Dup")
	montarFin(t, c)
	csv := "Descrição;Vencimento;Valor;Plano de contas\nUm;10/01/2027;1.500;1.1.1\nDois;11/01/2027;20,50;1.1.1\nTres;12/01/2027;1.234.567;1.1.1\n"
	novo := func() string {
		up := c.upload("/v1/financeiro/contas-a-pagar/importacoes", "dup.csv", []byte(csv))
		expect(t, up, 201)
		id := up.M()["id"].(string)
		expect(t, c.do("PUT", "/v1/importacoes-financeiro/"+id+"/mapeamento", map[string]any{"mapeamento": up.M()["mapeamento"]}), 200)
		return id
	}
	total := func() float64 {
		return c.do("GET", "/v1/financeiro/contas-a-pagar?de=2027-01-01&ate=2027-01-31", nil).M()["total"].(float64)
	}

	// duas confirmações ao mesmo tempo: uma passa, a outra recebe 409
	id := novo()
	status := make(chan int, 2)
	for i := 0; i < 2; i++ {
		go func() { status <- c.do("POST", "/v1/importacoes-financeiro/"+id+"/confirmar", nil).Status }()
	}
	a, b := <-status, <-status
	if !(a == 200 && b == 409) && !(a == 409 && b == 200) {
		t.Fatalf("esperava um 200 e um 409, veio %d e %d", a, b)
	}
	if n := total(); n != 3 {
		t.Fatalf("lançamentos: %v (esperava 3, sem duplicar)", n)
	}
	l := c.do("GET", "/v1/financeiro/contas-a-pagar?de=2027-01-01&ate=2027-01-31&sort=valor&order=desc", nil)
	if l.M()["items"].([]any)[0].(map[string]any)["valor"] != "1234567.00" {
		t.Fatalf("1.234.567 deveria ser 1234567: %s", l.Body)
	}
	if l.M()["items"].([]any)[1].(map[string]any)["valor"] != "1500.00" {
		t.Fatalf("1.500 deveria ser 1500: %s", l.Body)
	}

	// importação parada no meio (queda): a linha 2 já tinha entrado; a retomada cria só as outras
	id2 := novo()
	ctx := context.Background()
	if _, err := h.db.Sys.Exec(ctx, `UPDATE importacoes SET status = 'importando', iniciada_at = now(), criados = jsonb_build_object('2', gen_random_uuid()::text) WHERE id = $1`, id2); err != nil {
		t.Fatal(err)
	}
	expect(t, c.do("POST", "/v1/importacoes-financeiro/"+id2+"/confirmar", nil), 409) // ainda em andamento
	if _, err := h.db.Sys.Exec(ctx, `UPDATE importacoes SET iniciada_at = now() - interval '10 minutes' WHERE id = $1`, id2); err != nil {
		t.Fatal(err)
	}
	r := c.do("POST", "/v1/importacoes-financeiro/"+id2+"/confirmar", nil)
	expect(t, r, 200)
	if r.M()["importados"].(float64) != 3 || r.M()["status"] != "concluida" {
		t.Fatalf("retomada: %s", r.Body)
	}
	if n := total(); n != 5 { // 3 da primeira + 2 novas (a linha 2 já estava)
		t.Fatalf("lançamentos depois da retomada: %v (esperava 5)", n)
	}

	// limite de ids no ajuste em massa
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/ajustar-em-massa", map[string]any{"ids": []string{}, "vencimento": "2027-02-01"}), 422)
}
