package app_test

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/platform/eventos"
	"nitrous/api/internal/platform/mail"
)

// gestaoclick-63: a migração contra um GestãoClick falso com o formato da conta de verdade: cada loja com as suas tabelas de preço,
// produtos em comum e exclusivos, unidade só na posição de estoque, saldo negativo, contas de todas as idades e fotos. Os dados
// são inventados.

func precosGC(pares ...string) []any { // tipo_id, nome da tabela, preço
	out := []any{}
	for i := 0; i < len(pares); i += 3 {
		out = append(out, map[string]any{"tipo_id": pares[i], "nome_tipo": pares[i+1], "valor_venda": pares[i+2], "valor_custo": "1.0000"})
	}
	return out
}

func gradeGC(nomes ...string) []any {
	out := []any{}
	for i, n := range nomes {
		out = append(out, map[string]any{"variacao": map[string]any{"id": "9" + string(rune('0'+i)), "nome": n}})
	}
	return out
}

// catalogoDeDuasLojas: 320 e 330 nas duas lojas; 400 só na Luxus; 500 só na RDM (com o código e o código de barras do 400).
func (f *fakeGC) catalogoDeDuasLojas(fotos ...string) {
	lista := func(urls ...string) []any {
		out := []any{}
		for _, u := range urls {
			out = append(out, u)
		}
		return out
	}
	var comum, quebrada []any
	if len(fotos) == 3 {
		comum, quebrada = lista(fotos[0], fotos[1]), lista(fotos[2])
	}
	lata := func(venda string, v []any) map[string]any {
		return map[string]any{"id": "320", "nome": "Refrigerante Lata", "codigo_interno": "REF01", "codigo_barra": "7890000000017", "movimenta_estoque": "1", "ativo": "1",
			"valor_custo": "20.0000", "valor_venda": venda, "valores": v, "fotos": comum, "fiscal": map[string]any{"ncm": "22021000"}}
	}
	kit := func(cores ...string) map[string]any {
		return map[string]any{"id": "330", "nome": "Kit Festa", "codigo_interno": "KIT01", "possui_variacao": "1", "movimenta_estoque": "1", "ativo": "1",
			"valor_custo": "5.0000", "valor_venda": "9.0000", "variacoes": gradeGC(cores...), "fiscal": map[string]any{"ncm": "95059000"}}
	}
	f.set("produtos?loja_id=10",
		lata("30.0000", precosGC("t1", "ATACADO - LUXUS", "30.00", "t2", "VAREJO - LUXUS", "40.00")),
		kit("Azul", "Verde"),
		map[string]any{"id": "400", "nome": "Água Mineral", "codigo_interno": "AGUA1", "codigo_barra": "7890000000024", "movimenta_estoque": "1", "ativo": "1",
			"valor_custo": "1.0000", "valor_venda": "3.0000", "valores": precosGC("t1", "ATACADO - LUXUS", "3.00", "t2", "VAREJO - LUXUS", "4.00"),
			"fotos": quebrada, "fiscal": map[string]any{"ncm": "22011000"}})
	f.set("produtos?loja_id=20",
		lata("32.0000", precosGC("t3", "ATACADO - RDM", "32.00", "t4", "VAREJO 3% - RDM", "33.00", "t5", "VAREJO 2% - RDM", "34.00")),
		kit("Azul", "Preto"),
		map[string]any{"id": "500", "nome": "Suco de Uva", "codigo_interno": "AGUA1", "codigo_barra": "7890000000024", "movimenta_estoque": "1", "ativo": "1",
			"valor_custo": "2.0000", "valor_venda": "1.0000", "valores": precosGC("t3", "ATACADO - RDM", "1.00"), "fiscal": map[string]any{"ncm": ""}})
	f.set("relatorios/estoque?loja_id=10",
		map[string]any{"produto_id": "320", "nome": "Refrigerante Lata", "estoque": "10", "unidade": "CX", "estoque_minimo": "2", "estoque_maximo": "50", "valor_custo": "20"},
		map[string]any{"produto_id": "330", "nome": "Kit Festa", "variacao": "Azul", "estoque": "3", "unidade": "CX", "valor_custo": "5"},
		map[string]any{"produto_id": "400", "nome": "Água Mineral", "estoque": "-3", "unidade": "FD", "estoque_minimo": "5"})
	f.set("relatorios/estoque?loja_id=20",
		map[string]any{"produto_id": "320", "nome": "Refrigerante Lata", "estoque": "5", "unidade": "CX", "valor_custo": "20"},
		map[string]any{"produto_id": "500", "nome": "Suco de Uva", "estoque": "4", "unidade": "DZ", "estoque_minimo": "1", "valor_custo": "2"},
		map[string]any{"produto_id": "330", "nome": "Kit Festa", "variacao": "Preto", "estoque": "2", "unidade": "CX", "valor_custo": "5"})
}

func (k *cenarioGC) rodarCom(t *testing.T, recursos []string, opcoes map[string]any) map[string]any {
	t.Helper()
	r := k.c.do("POST", "/v1/migracao-gestaoclick/api/execucoes", map[string]any{"recursos": recursos, "opcoes": opcoes})
	expect(t, r, 202)
	return k.esperar(t, r.M()["id"].(string))
}

func concluiu(t *testing.T, x map[string]any) {
	t.Helper()
	if x["status"] != "concluida" || x["qtd_erros"].(float64) != 0 {
		t.Fatalf("migração: %v", x)
	}
}

// conferenciaFecha roda a conferência completa e exige zero diferença e, nas linhas pedidas, o mesmo valor nos dois lados.
func (k *cenarioGC) conferenciaFecha(t *testing.T, linhas map[string]string) {
	t.Helper()
	c := k.conferirAgora(t)
	if c["estado"] != "ok" || c["diferencas"].(float64) != 0 {
		for _, l := range c["linhas"].([]any) {
			t.Logf("linha: %v", l)
		}
		t.Fatalf("a conferência deveria fechar: %v, %v diferença(s)", c["estado"], c["diferencas"])
	}
	for recurso, v := range linhas {
		if l := linhaConf(c, recurso); l == nil || l["origem"] != v || l["destino"] != v {
			t.Fatalf("%s: %v, esperava %s dos dois lados", recurso, l, v)
		}
	}
}

func naoGravouDeNovo(t *testing.T, x map[string]any) {
	t.Helper()
	concluiu(t, x)
	for _, p := range x["progresso"].([]any) {
		pm := p.(map[string]any)
		if pm["criados"].(float64) != 0 || pm["atualizados"].(float64) != 0 {
			t.Fatalf("a reexecução gravou de novo: %v", pm)
		}
	}
}

func TestMigracaoGCContaDuasLojasUnidadesETabelas(t *testing.T) {
	k := novoCenarioGC(t, "GC Duas Lojas")
	k.f.catalogoDeDuasLojas()
	k.conectar(t)
	checar := func(sql string, quer int, args ...any) {
		t.Helper()
		if n := k.contar(t, sql, args...); n != quer {
			t.Fatalf("%s %v: %d, esperava %d", sql, args, n, quer)
		}
	}

	// a prévia conta os ids diferentes das duas lojas, lista os problemas e não grava nada
	r := k.c.do("POST", "/v1/migracao-gestaoclick/api/previa", map[string]any{"recursos": []string{"produtos", "estoque"}})
	expect(t, r, 200)
	var pv struct {
		Recursos []struct {
			Recurso string `json:"recurso"`
			Total   int    `json:"total"`
		} `json:"recursos"`
		Problemas []struct {
			Tipo      string `json:"tipo"`
			ExternoID string `json:"externo_id"`
		} `json:"problemas"`
	}
	r.JSON(&pv)
	if len(pv.Recursos) != 2 || pv.Recursos[0].Total != 4 {
		t.Fatalf("prévia: %s", r.Body)
	}
	achados := map[string]int{}
	for _, p := range pv.Problemas {
		achados[p.Tipo]++
	}
	for tipo, n := range map[string]int{"codigo_repetido": 2, "codigo_barras_repetido": 2, "sem_ncm": 1, "preco_abaixo_custo": 1, "saldo_negativo": 1} {
		if achados[tipo] != n {
			t.Fatalf("problema %s: %d, esperava %d (%v)", tipo, achados[tipo], n, achados)
		}
	}
	checar(`SELECT count(*) FROM itens WHERE tenant_id = $1`, 0)
	checar(`SELECT count(*) FROM tabelas_preco WHERE tenant_id = $1 AND nome LIKE '%LUXUS%'`, 0)

	// as contagens da tela
	rc := k.c.do("GET", "/v1/migracao-gestaoclick/api/contagens?recursos=produtos,estoque", nil)
	expect(t, rc, 200)
	if c := string(rc.Body); !strings.Contains(c, `"recurso":"produtos","total":4`) || !strings.Contains(c, `"recurso":"estoque","total":6`) {
		t.Fatalf("contagens: %s", c)
	}

	x := k.rodarCom(t, []string{"produtos", "estoque"}, nil)
	concluiu(t, x)
	if p := progressoDe(x, "produtos"); p["total"].(float64) != 4 || p["criados"].(float64) != 4 || p["avisos"].(float64) < 2 {
		t.Fatalf("produtos: %v", p)
	}
	if p := progressoDe(x, "estoque"); p["criados"].(float64) != 5 || p["avisos"].(float64) != 1 {
		t.Fatalf("estoque: %v", p)
	}
	// o id das duas lojas é um item só
	checar(`SELECT count(*) FROM itens WHERE tenant_id = $1 AND pai_id IS NULL AND deleted_at IS NULL`, 4)
	checar(`SELECT count(*) FROM itens WHERE tenant_id = $1 AND codigo = 'REF01'`, 1)
	// a grade junta as variações das duas lojas sem repetir
	checar(`SELECT count(*) FROM itens f JOIN itens p ON p.id = f.pai_id WHERE f.tenant_id = $1 AND p.codigo = 'KIT01'`, 3)
	// código e código de barras repetidos: dois cadastros, o segundo sem os repetidos
	checar(`SELECT count(*) FROM itens WHERE tenant_id = $1 AND nome = 'Suco de Uva' AND codigo = 'GC-500' AND coalesce(codigo_barras,'') = ''`, 1)
	checar(`SELECT count(*) FROM itens WHERE tenant_id = $1 AND nome = 'Água Mineral' AND codigo = 'AGUA1' AND codigo_barras = '7890000000024'`, 1)
	// a unidade vem da posição de estoque
	for nome, sigla := range map[string]string{"Refrigerante Lata": "CX", "Água Mineral": "FD", "Suco de Uva": "DZ"} {
		checar(`SELECT count(*) FROM itens i JOIN unidades u ON u.id = i.unidade_id WHERE i.tenant_id = $1 AND i.nome = $2 AND u.sigla = $3`, 1, nome, sigla)
	}
	// tabelas de preço de cada loja, ligadas à loja, com os preços de cada uma
	for tabela, c := range map[string]struct{ loja, preco string }{
		"ATACADO - LUXUS": {k.lojaA, "30"}, "VAREJO - LUXUS": {k.lojaA, "40"}, "ATACADO - RDM": {k.lojaB, "32"}, "VAREJO 3% - RDM": {k.lojaB, "33"}, "VAREJO 2% - RDM": {k.lojaB, "34"},
	} {
		checar(`SELECT count(*) FROM tabelas_preco t JOIN tabela_preco_lojas l ON l.tabela_id = t.id WHERE t.tenant_id = $1 AND t.nome = $2 AND l.loja_id = $3`, 1, tabela, c.loja)
		checar(`SELECT count(*) FROM item_precos p JOIN tabelas_preco t ON t.id = p.tabela_id JOIN itens i ON i.id = p.item_id
			WHERE p.tenant_id = $1 AND t.nome = $2 AND i.codigo = 'REF01' AND p.valor = $3::numeric`, 1, tabela, c.preco)
	}
	// o preço base é o da primeira loja que tem o produto
	checar(`SELECT count(*) FROM item_precos p JOIN tabelas_preco t ON t.id = p.tabela_id JOIN itens i ON i.id = p.item_id
		WHERE p.tenant_id = $1 AND t.padrao AND i.codigo = 'REF01' AND p.valor = 30`, 1)
	// disponível só nas lojas que têm o produto
	for codigo, n := range map[string]int{"REF01": 2, "AGUA1": 1, "GC-500": 1} {
		checar(`SELECT count(*) FROM item_lojas l JOIN itens i ON i.id = l.item_id WHERE l.tenant_id = $1 AND i.codigo = $2`, n, codigo)
	}
	// o saldo negativo não entra; o mínimo e o máximo entram
	checar(`SELECT count(*) FROM estoque_movimentos WHERE tenant_id = $1`, 5)
	checar(`SELECT count(*) FROM estoque_movimentos m JOIN itens i ON i.id = m.item_id WHERE m.tenant_id = $1 AND i.codigo = 'AGUA1'`, 0)
	checar(`SELECT count(*) FROM item_lojas l JOIN itens i ON i.id = l.item_id WHERE l.tenant_id = $1 AND i.codigo = 'REF01' AND l.loja_id = $2 AND l.minimo = 2 AND l.maximo = 50 AND l.atual = 10`, 1, k.lojaA)
	checar(`SELECT count(*) FROM item_lojas l JOIN itens i ON i.id = l.item_id WHERE l.tenant_id = $1 AND i.codigo = 'AGUA1' AND l.minimo = 5 AND l.atual = 0`, 1)
	rel := k.c.do("GET", "/v1/migracao-gestaoclick/api/execucoes/"+x["id"].(string)+"/relatorio", nil)
	expect(t, rel, 200)
	for _, trecho := range []string{"Saldo negativo (-3)", `repetido no GestãoClick`} {
		if !strings.Contains(string(rel.Body), trecho) {
			t.Fatalf("o relatório deveria citar %q: %s", trecho, rel.Body)
		}
	}

	// a conferência completa fecha, loja a loja
	k.conferenciaFecha(t, map[string]string{"estoque_qtd:10": "13", "estoque_qtd:20": "11"})

	// rodar de novo não muda nada
	antes := k.contar(t, `SELECT count(*) FROM item_precos WHERE tenant_id = $1`)
	naoGravouDeNovo(t, k.rodarCom(t, []string{"produtos", "estoque"}, nil))
	checar(`SELECT count(*) FROM item_precos WHERE tenant_id = $1`, antes)
	checar(`SELECT count(*) FROM itens WHERE tenant_id = $1 AND deleted_at IS NULL AND pai_id IS NULL`, 4)
	checar(`SELECT count(*) FROM estoque_movimentos WHERE tenant_id = $1`, 5)
}

func TestMigracaoGCContaRetomaEstoqueNoMeio(t *testing.T) {
	k := novoCenarioGC(t, "GC Retoma Estoque")
	k.f.catalogoDeDuasLojas()
	k.conectar(t)
	concluiu(t, k.rodarCom(t, []string{"produtos"}, nil))
	k.f.falharEm("relatorios/estoque?loja_id=20", 2)
	x := k.rodarCom(t, []string{"estoque"}, nil)
	if x["status"] != "interrompida" {
		t.Fatalf("esperava interrompida: %v", x)
	}
	if n := k.contar(t, `SELECT count(*) FROM estoque_movimentos WHERE tenant_id = $1`); n != 4 {
		t.Fatalf("antes de retomar: %d movimentos", n)
	}
	k.f.falharEm("", 0)
	expect(t, k.c.do("POST", "/v1/migracao-gestaoclick/api/execucoes/"+x["id"].(string)+"/retomar", nil), 202)
	y := k.esperar(t, x["id"].(string))
	concluiu(t, y)
	if n := k.contar(t, `SELECT count(*) FROM estoque_movimentos WHERE tenant_id = $1`); n != 5 {
		t.Fatalf("depois de retomar: %d movimentos", n)
	}
}

// contasDeTodasAsIdades: vencimentos relativos a hoje, para o teste não envelhecer.
func (f *fakeGC) contasDeTodasAsIdades(forma, plano string) {
	conta := func(id string, dias int, mais map[string]any) map[string]any {
		m := map[string]any{"id": id, "codigo": "R" + id, "descricao": "Venda a prazo", "valor_total": "100.00", "cliente_id": "101", "nome_cliente": "Mercado Bom Preço",
			"liquidado": "0", "data_vencimento": diaRelogio(dias), "loja_id": "10"}
		for k, v := range mais {
			m[k] = v
		}
		return m
	}
	f.set("recebimentos?loja_id=10?liquidado=ab",
		conta("1", 10, map[string]any{"nome_forma_pagamento": forma, "nome_plano_conta": plano}), // a vencer
		conta("2", -20, map[string]any{"nome_forma_pagamento": "Fiado da Casa", "nome_plano_conta": "Receita que não existe"}),
		conta("3", -89, nil),  // no corte
		conta("4", -91, nil),  // antiga
		conta("5", -400, nil)) // muito antiga
	f.set("pagamentos?loja_id=10?liquidado=ab",
		map[string]any{"id": "21", "codigo": "P21", "descricao": "Vale", "valor_total": "50.00", "entidade": "U", "funcionario_id": "7", "nome_funcionario": "Ronei Vendedor", "liquidado": "0", "data_vencimento": diaRelogio(-5)},
		map[string]any{"id": "22", "codigo": "P22", "descricao": "Aluguel", "valor_total": "900.00", "liquidado": "0", "data_vencimento": diaRelogio(-200)})
}

func TestMigracaoGCContaContasPorIdadeSemCobrarNinguem(t *testing.T) {
	k := novoCenarioGC(t, "GC Contas Idade")
	h := k.h
	forma, plano := "", ""
	for _, f := range lista(t, k.c, "/v1/financeiro/formas-pagamento") {
		if f["tipo"] == "boleto" {
			forma = f["nome"].(string)
		}
	}
	for _, p := range lista(t, k.c, "/v1/financeiro/plano-contas") {
		if p["codigo"] == "2.1.1" {
			plano = p["nome"].(string)
		}
	}
	if forma == "" || plano == "" {
		t.Fatal("a empresa nova deveria ter a forma boleto e a conta 2.1.1")
	}
	k.f.contasDeTodasAsIdades(forma, plano)
	k.conectar(t)
	concluiu(t, k.rodarCom(t, []string{"clientes", "funcionarios"}, nil))

	// a régua de cobrança está ligada antes da migração
	agora := relogioFixo(t)
	h.app.Cobranca.DefinirHoje(func() time.Time { return agora })
	preparaTempo(t, h)
	x0 := cobrancaCen{c: k.c, loja: k.lojaA, agora: agora}
	x0.politica(t, "2", "1", 0, true, true, "")
	x0.passos(t, passoT(-3, "Vence logo", "vence em {vencimento}"), passoT(1, "Venceu", "venceu em {vencimento}"), passoT(15, "Aviso final", "aviso final"))

	// prévia: por idade, com a revisão das vencidas dentro do corte
	r := k.c.do("POST", "/v1/migracao-gestaoclick/api/previa", map[string]any{"recursos": []string{"contas_receber", "contas_pagar"}, "opcoes": map[string]any{}})
	expect(t, r, 200)
	var pv struct {
		Contas struct {
			Desde  string `json:"desde"`
			Resumo []struct {
				Recurso     string `json:"recurso"`
				Entram      int    `json:"entram"`
				SoHistorico int    `json:"so_historico"`
				Faixas      []struct {
					Faixa      string `json:"faixa"`
					Quantidade int    `json:"quantidade"`
				} `json:"faixas"`
			} `json:"resumo"`
			Revisao []struct {
				ExternoID string `json:"externo_id"`
			} `json:"revisao"`
			FormasSemPar []string `json:"formas_sem_par"`
			PlanosSemPar []string `json:"planos_sem_par"`
		} `json:"contas"`
		Avisos []string `json:"avisos"`
	}
	r.JSON(&pv)
	if pv.Contas.Desde != diaRelogio(-90) || len(pv.Contas.Resumo) != 2 || len(pv.Contas.Revisao) != 3 {
		t.Fatalf("contas na prévia: %s", r.Body)
	}
	for _, s := range pv.Contas.Resumo {
		faixas := map[string]int{}
		for _, f := range s.Faixas {
			faixas[f.Faixa] = f.Quantidade
		}
		if s.Recurso == "contas_receber" && (s.Entram != 3 || s.SoHistorico != 2 || faixas["a_vencer"] != 1 || faixas["ate_30"] != 1 || faixas["de_31_a_90"] != 1 || faixas["de_91_a_365"] != 1 || faixas["mais_de_1_ano"] != 1) {
			t.Fatalf("a receber por idade: %s", r.Body)
		}
		if s.Recurso == "contas_pagar" && (s.Entram != 1 || s.SoHistorico != 1) {
			t.Fatalf("a pagar por idade: %s", r.Body)
		}
	}
	if len(pv.Contas.FormasSemPar) != 1 || pv.Contas.FormasSemPar[0] != "Fiado da Casa" || len(pv.Contas.PlanosSemPar) != 1 {
		t.Fatalf("nomes sem par: %s", r.Body)
	}
	if !strings.Contains(strings.Join(pv.Avisos, " "), "Nenhuma mensagem") {
		t.Fatalf("a prévia deveria dizer que nada é cobrado: %v", pv.Avisos)
	}

	tenant := uuid.MustParse(k.tenant)
	eventosAntes := k.contar(t, `SELECT count(*) FROM eventos WHERE tenant_id = $1`)
	emailsAntes := len(h.app.Mail.(*mail.Memoria).Todas())

	// a conta 3 já foi paga (desmarcada na revisão)
	x := k.rodarCom(t, []string{"contas_receber", "contas_pagar"}, map[string]any{"contas_desmarcadas": []string{"3"}})
	concluiu(t, x)
	if p := progressoDe(x, "contas_receber"); p["criados"].(float64) != 2 || p["historico"].(float64) != 3 {
		t.Fatalf("a receber: %v", p)
	}
	if p := progressoDe(x, "contas_pagar"); p["criados"].(float64) != 1 || p["historico"].(float64) != 1 {
		t.Fatalf("a pagar: %v", p)
	}
	checar := func(sql string, quer int, args ...any) {
		t.Helper()
		if n := k.contar(t, sql, args...); n != quer {
			t.Fatalf("%s %v: %d, esperava %d", sql, args, n, quer)
		}
	}
	// só as do corte viram lançamento (saldo, atraso, limite de crédito e fluxo só enxergam lançamentos)
	checar(`SELECT count(*) FROM lancamentos WHERE tenant_id = $1 AND tipo = 'receber'`, 2)
	checar(`SELECT count(*) FROM lancamentos WHERE tenant_id = $1 AND tipo = 'pagar'`, 1)
	checar(`SELECT count(*) FROM lancamentos l JOIN funcionarios f ON f.id = l.funcionario_id WHERE l.tenant_id = $1 AND f.nome = 'Ronei Vendedor' AND l.valor = 50`, 1)
	checar(`SELECT count(*) FROM migracao_gc_historico WHERE tenant_id = $1 AND tipo = 'receber_aberto' AND situacao LIKE '%não conferida'`, 2)
	checar(`SELECT count(*) FROM migracao_gc_historico WHERE tenant_id = $1 AND tipo = 'receber_aberto' AND situacao LIKE '%já paga%'`, 1)
	checar(`SELECT count(*) FROM migracao_gc_historico WHERE tenant_id = $1 AND tipo = 'pagar_aberto'`, 1)
	// forma e conta do plano pelo nome; sem par, o padrão com o nome antigo na observação
	checar(`SELECT count(*) FROM lancamentos l JOIN formas_pagamento fp ON fp.id = l.forma_pagamento_id JOIN plano_contas pc ON pc.id = l.plano_conta_id
		WHERE l.tenant_id = $1 AND fp.nome = $2 AND pc.nome = $3`, 1, forma, plano)
	checar(`SELECT count(*) FROM lancamentos WHERE tenant_id = $1 AND observacao LIKE '%Fiado da Casa%' AND observacao LIKE '%Receita que não existe%'`, 1)

	// a conferência completa fecha: as antigas e a desmarcada não são esperadas em aberto
	k.conferenciaFecha(t, map[string]string{"contas_receber_aberto_qtd": "2", "contas_pagar_aberto_qtd": "1"})

	// nada é avisado nem cobrado: nenhum evento na migração, nenhum depois das rotinas do dia e nenhum e-mail ao cliente migrado
	checar(`SELECT count(*) FROM eventos WHERE tenant_id = $1`, eventosAntes)
	manual, emailManual := x0.novoCliente(t, "Cliente Manual", "04.221.987/0001-25", "manual@nitrous.test")
	x0.fin = montarFin(t, k.c)
	x0.receberVencida(t, h, manual, "10,00", -2) // controle: a régua está viva
	rodaTempo(t, h, agora)
	rodadas(t, h, 3)
	if n := len(eventosDe(t, h, tenant, eventos.CobrancaPasso)); n != 1 {
		t.Fatalf("só a conta manual entra na régua: %d passos", n)
	}
	for _, tipo := range []string{eventos.LancamentoVencido, eventos.LancamentoVencendo} {
		for _, e := range eventosDe(t, h, tenant, tipo) {
			if n := k.contar(t, `SELECT count(*) FROM migracao_gc_ids WHERE tenant_id = $1 AND nitrous_id = $2`, e.Agregado); n != 0 {
				t.Fatalf("%s de conta migrada", tipo)
			}
		}
	}
	for _, m := range h.app.Mail.(*mail.Memoria).Todas()[emailsAntes:] {
		if m.Para != emailManual {
			t.Fatalf("e-mail inesperado para %q: %s", m.Para, m.Assunto)
		}
	}

	// rodar de novo não duplica
	// mesmo sem repetir a lista, a que foi marcada como paga não volta
	naoGravouDeNovo(t, k.rodarCom(t, []string{"contas_receber", "contas_pagar"}, nil))
	checar(`SELECT count(*) FROM lancamentos WHERE tenant_id = $1 AND tipo = 'receber'`, 3) // as 2 migradas e a manual
	checar(`SELECT count(*) FROM migracao_gc_historico WHERE tenant_id = $1 AND tipo = 'receber_aberto'`, 3)

	// escolhendo um corte mais antigo depois, a conta antiga entra em aberto e sai do histórico
	y := k.rodarCom(t, []string{"contas_receber"}, map[string]any{"contas_desde": diaRelogio(-100)})
	concluiu(t, y)
	checar(`SELECT count(*) FROM lancamentos WHERE tenant_id = $1 AND tipo = 'receber'`, 4)
	checar(`SELECT count(*) FROM migracao_gc_historico WHERE tenant_id = $1 AND tipo = 'receber_aberto'`, 2)

	// outra empresa não vê o histórico
	b, _ := h.empresa("GC Contas Idade B")
	if b.do("GET", "/v1/migracao-gestaoclick/api/historico?tipo=receber_aberto", nil).M()["total"].(float64) != 0 {
		t.Fatal("B viu o histórico da A")
	}

	// MCP: a prévia não devolve o nome das pessoas
	s := h.sessaoMCP(t, k.c, "mcp:read", "mcp:write")
	res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: "previa_migracao_gestaoclick_api", Arguments: map[string]any{"recursos": []string{"contas_receber"}}})
	if err != nil || res.IsError {
		t.Fatalf("prévia MCP: %v %v", err, res)
	}
	if txt := textoMCP(res); strings.Contains(txt, "Bom Preço") || !strings.Contains(txt, `"revisao"`) {
		t.Fatalf("a prévia do MCP deveria mascarar o nome: %s", txt)
	}
}

func TestMigracaoGCContaFotos(t *testing.T) {
	var img bytes.Buffer
	if err := png.Encode(&img, image.NewRGBA(image.Rect(0, 0, 8, 8))); err != nil {
		t.Fatal(err)
	}
	fotos := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "sumiu.png") {
			w.WriteHeader(404)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Write(img.Bytes())
	}))
	t.Cleanup(fotos.Close)
	k := novoCenarioGC(t, "GC Fotos")
	k.f.catalogoDeDuasLojas(fotos.URL+"/a.png", fotos.URL+"/b.png", fotos.URL+"/sumiu.png")
	k.conectar(t)
	rc := k.c.do("GET", "/v1/migracao-gestaoclick/api/contagens?recursos=fotos", nil)
	expect(t, rc, 200)
	var tot struct {
		Totais []struct {
			Total int `json:"total"`
		} `json:"totais"`
	}
	if err := json.Unmarshal(rc.Body, &tot); err != nil || len(tot.Totais) != 1 || tot.Totais[0].Total != 3 {
		t.Fatalf("contagem das fotos: %s", rc.Body)
	}
	// as fotos sem os produtos ficam no relatório, sem parar
	x := k.rodarCom(t, []string{"fotos"}, nil)
	if x["status"] != "concluida" || progressoDe(x, "fotos")["criados"].(float64) != 0 {
		t.Fatalf("fotos sem produtos: %v", x)
	}
	concluiu(t, k.rodarCom(t, []string{"produtos"}, nil))
	y := k.rodarCom(t, []string{"fotos"}, nil)
	if y["status"] != "concluida" {
		t.Fatalf("fotos: %v", y)
	}
	if p := progressoDe(y, "fotos"); p["criados"].(float64) != 2 || p["erros"].(float64) != 1 {
		t.Fatalf("fotos: %v", p)
	}
	if n := k.contar(t, `SELECT count(*) FROM anexos a JOIN itens i ON i.id = a.entidade_id WHERE a.tenant_id = $1 AND a.entidade = 'produto:foto' AND i.codigo = 'REF01'`); n != 2 {
		t.Fatalf("fotos do produto: %d", n)
	}
	// a primeira é a principal, como na tela do produto
	if n := k.contar(t, `SELECT count(*) FROM itens i JOIN anexos a ON a.id::text = i.foto_key WHERE i.tenant_id = $1 AND i.codigo = 'REF01' AND a.ordem = 0 AND a.nome = 'a.png'`); n != 1 {
		t.Fatal("a primeira foto deveria ser a principal")
	}
	// rodar de novo só tenta a que falhou
	z := k.rodarCom(t, []string{"fotos"}, nil)
	if p := progressoDe(z, "fotos"); p["criados"].(float64) != 0 || p["ignorados"].(float64) != 2 || p["erros"].(float64) != 1 {
		t.Fatalf("fotos de novo: %v", p)
	}
	if n := k.contar(t, `SELECT count(*) FROM anexos WHERE tenant_id = $1 AND entidade = 'produto:foto'`); n != 2 {
		t.Fatalf("anexos duplicados: %d", n)
	}
}
