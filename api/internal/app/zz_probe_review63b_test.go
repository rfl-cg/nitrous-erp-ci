package app_test

import (
	"strings"
	"testing"
	"time"

	"nitrous/api/internal/migracao"
	"nitrous/api/internal/platform/db/dbtest"
)

// Throwaway review probes, second round (gestaoclick-63). Invented data only. Each asserts the DESIRED behaviour: a failure is a finding.

func probeNaLoja(t *testing.T, k *cenarioGC, loja string) *client {
	t.Helper()
	me := k.c.do("GET", "/v1/auth/me", nil)
	expect(t, me, 200)
	login := k.h.anon().do("POST", "/v1/auth/login?modo=token", map[string]any{"email": me.M()["email"], "senha": "senha-forte-123"})
	expect(t, login, 200)
	rf := k.h.anon().do("POST", "/v1/auth/refresh?modo=token", map[string]any{"refresh_token": login.M()["refresh_token"], "loja_id": loja})
	expect(t, rf, 200)
	return &client{h: k.h, token: rf.M()["access_token"].(string)}
}

// linha is what the order screen gets: the value of the price marked as default.
func probeLinha(t *testing.T, c *client, item string) string {
	t.Helper()
	var l struct {
		Precos []struct {
			Nome   string `json:"nome"`
			Padrao bool   `json:"padrao"`
			Valor  string `json:"valor"`
		} `json:"precos"`
	}
	r := c.do("GET", "/v1/vendas/item/"+item, nil)
	expect(t, r, 200)
	r.JSON(&l)
	for _, p := range l.Precos {
		if p.Padrao {
			return p.Valor + " (" + p.Nome + ")"
		}
	}
	return "nenhum padrão: " + string(r.Body)
}

func probeResolve(t *testing.T, c *client, item, loja string) string {
	t.Helper()
	r := c.do("GET", "/v1/precos/resolver?item_id="+item+"&loja_id="+loja, nil)
	expect(t, r, 200)
	return r.M()["valor"].(string)
}

func TestProbe63bCampos(t *testing.T) {
	k := novoCenarioGC(t, "Probe B Campos")
	longo := func(n int) string { return strings.Repeat("abcde ", n/6+1)[:n] }
	k.f.set("clientes",
		map[string]any{"id": "101", "tipo_pessoa": "PF", "nome": "Tres Fones", "ativo": "1", "telefone": "(75) 99999-0001 / (75) 99999-0002; (75) 99999-0003", "celular": "75 99999-0004 e 75 99999-0005"},
		map[string]any{"id": "102", "tipo_pessoa": "PF", "nome": "Fones Com Letras", "ativo": "1", "telefone": "zap 99999-0001 falar so depois das dezoito horas com a irma", "celular": "nao tem"},
		map[string]any{"id": "103", "tipo_pessoa": "PF", "nome": longo(400), "razao_social": longo(400), "ativo": "1", "cpf": "111.111.111-11", "rg": longo(500),
			"inscricao_estadual": longo(500), "inscricao_municipal": longo(500), "email": "a@nitrous.test; b@nitrous.test", "telefone": longo(80) + " 99999-0006", "data_nascimento": "31/02/1990",
			"observacoes": longo(6000), "limite_credito": "99999999999999.00", "tipo_contribuinte": "7", "vendedor_id": "999999",
			"enderecos": []any{map[string]any{"endereco": map[string]any{"cep": "123", "logradouro": longo(500), "numero": longo(100), "complemento": longo(300), "bairro": longo(300), "nome_cidade": longo(300), "estado": "XYZ"}}},
			"contatos":  []any{map[string]any{"contato": map[string]any{"nome": longo(300), "contato": longo(500)}}}},
		map[string]any{"id": "104", "nome": "", "razao_social": "", "ativo": "0", "telefone": "7599999000175999990002759999900037599999000475999990005"},
		map[string]any{"id": "105", "tipo_pessoa": "PJ", "nome": "Pontuacao", "ativo": "1", "cnpj": "ISENTO", "email": "sem email", "telefone": "////", "celular": ", , ,"},
	)
	k.f.set("fornecedores", map[string]any{"id": "201", "tipo_pessoa": "PJ", "nome": "Fornecedor Dois Fones", "ativo": "1", "telefone": "(75) 3333-0001 | (75) 3333-0002"})
	k.f.set("funcionarios", map[string]any{"id": "7", "nome": longo(400), "telefone": "(75) 99999-0001 / (75) 99999-0002", "email": longo(400), "cpf": "abc"})
	var contas []map[string]any
	for _, id := range []string{"101", "102", "103", "104", "105"} {
		contas = append(contas, map[string]any{"id": "9" + id, "codigo": "R" + id, "descricao": "Venda", "valor_total": "100.00", "cliente_id": id, "liquidado": "0", "data_vencimento": diaRelogio(5), "loja_id": "10"})
	}
	k.f.set("recebimentos?loja_id=10?liquidado=ab", contas...)
	k.f.set("produtos?loja_id=10", map[string]any{"id": "320", "nome": longo(600), "codigo_interno": longo(200), "codigo_barra": longo(200), "ativo": "1", "possui_variacao": "1", "movimenta_estoque": "1",
		"valor_custo": "99999999999.00", "valor_venda": "10.00", "peso": "5000000000", "largura": "5000000000", "altura": "-4", "comprimento": "abc", "descricao": longo(9000),
		"fiscal":    map[string]any{"ncm": "123", "cest": "9", "origem": "99"},
		"variacoes": []any{map[string]any{"variacao": map[string]any{"id": "1", "nome": longo(300), "codigo": longo(300), "codigo_barra": longo(300)}}, map[string]any{"variacao": map[string]any{"id": "2", "nome": longo(300)}}},
		"valores":   precosGC("t1", longo(300), "10.00")})
	k.f.set("produtos?loja_id=20")
	k.conectar(t)
	x := k.rodarCom(t, []string{"funcionarios", "clientes", "fornecedores", "produtos"}, nil)
	y := k.rodarCom(t, []string{"contas_receber"}, nil)
	rel := k.relatorioDe(t, x)
	conta := func(sql string) int { return k.contar(t, sql) }
	if n := conta(`SELECT count(*) FROM pessoas WHERE tenant_id = $1 AND papel = 'cliente'`); n != 5 {
		t.Errorf("B1v clients: %d of 5; report:\n%s", n, rel)
	}
	if n := conta(`SELECT count(*) FROM pessoas WHERE tenant_id = $1 AND papel = 'fornecedor'`); n != 1 {
		t.Errorf("B1v supplier: %d of 1; report:\n%s", n, rel)
	}
	if n := conta(`SELECT count(*) FROM funcionarios WHERE tenant_id = $1 AND nome LIKE 'abcde%'`); n != 1 {
		t.Errorf("B1v employee: %d of 1; report:\n%s", n, rel)
	}
	if n := conta(`SELECT count(*) FROM lancamentos WHERE tenant_id = $1`); n != 5 {
		t.Errorf("B1v accounts: %d of 5; report:\n%s", n, k.relatorioDe(t, y))
	}
	if n := conta(`SELECT count(*) FROM itens WHERE tenant_id = $1 AND pai_id IS NULL AND deleted_at IS NULL`); n != 1 {
		t.Errorf("B1v oversize product: %d of 1; report:\n%s", n, rel)
	}
}

func TestProbe63bPrecoProdutoNovoNaRDM(t *testing.T) {
	k := novoCenarioGC(t, "Probe B Novo")
	k.f.catalogoDeDuasLojas()
	k.conectar(t)
	concluiu(t, k.rodarCom(t, []string{"produtos"}, nil))
	un := k.idDe(t, `SELECT unidade_id::text FROM itens WHERE tenant_id = $1 AND codigo = 'REF01'`)
	padrao := k.idDe(t, `SELECT id::text FROM tabelas_preco WHERE tenant_id = $1 AND padrao`)
	novo := k.c.do("POST", "/v1/produtos", produto(base{loja: k.lojaA, un: un}, "Produto Novo", map[string]any{"codigo": "NOVO1",
		"lojas": []map[string]any{{"loja_id": k.lojaA}, {"loja_id": k.lojaB}}, "precos": []map[string]any{{"tabela_id": padrao, "valor": "15.00"}}}))
	expect(t, novo, 201)
	id := novo.M()["id"].(string)
	a, b := probeNaLoja(t, k, k.lojaA), probeNaLoja(t, k, k.lojaB)
	la, lb := probeLinha(t, a, id), probeLinha(t, b, id)
	if !strings.HasPrefix(la, "15.00") || !strings.HasPrefix(lb, "15.00") {
		t.Errorf("B2 new product on the ORDER SCREEN: Luxus=%s | RDM=%s (price only in the default table)", la, lb)
	}
	// seller app sync uses the same query
	r := b.do("GET", "/v1/vendas/campo/itens?per_page=100", nil)
	if r.Status == 200 && strings.Contains(string(r.Body), "NOVO1") {
		i := strings.Index(string(r.Body), "NOVO1")
		t.Logf("campo: %s", string(r.Body)[i:min(len(r.Body), i+600)])
	}
}

func TestProbe63bPrecoVariacao(t *testing.T) {
	k := novoCenarioGC(t, "Probe B Grade")
	kit := func(tipo, tabela, preco string, cores ...string) map[string]any {
		return map[string]any{"id": "330", "nome": "Kit Festa", "codigo_interno": "KIT01", "possui_variacao": "1", "movimenta_estoque": "1", "ativo": "1",
			"valor_custo": "5.0000", "valor_venda": preco, "valores": precosGC(tipo, tabela, preco), "variacoes": gradeGC(cores...), "fiscal": map[string]any{"ncm": "95059000"}}
	}
	k.f.set("produtos?loja_id=10", kit("t1", "ATACADO - LUXUS", "9.00", "Azul", "Verde"))
	k.f.set("produtos?loja_id=20", kit("t3", "ATACADO - RDM", "11.00", "Azul", "Preto"))
	k.conectar(t)
	concluiu(t, k.rodarCom(t, []string{"produtos"}, nil))
	b := probeNaLoja(t, k, k.lojaB)
	a := probeNaLoja(t, k, k.lojaA)
	for _, cor := range []string{"Azul", "Verde", "Preto"} {
		v := k.idDe(t, `SELECT id::text FROM itens WHERE tenant_id = $1 AND variacao = $2 AND deleted_at IS NULL`, cor)
		lb, la := probeLinha(t, b, v), probeLinha(t, a, v)
		rb, ra := probeResolve(t, k.c, v, k.lojaB), probeResolve(t, k.c, v, k.lojaA)
		if !strings.HasPrefix(lb, "11.00") || rb != "11.00" || !strings.HasPrefix(la, "9.00") || ra != "9.00" {
			t.Errorf("B2 variation %s: RDM screen=%s resolver=%s | Luxus screen=%s resolver=%s (want RDM 11, Luxus 9)", cor, lb, rb, la, ra)
		}
	}
}

// Informative: always fails so that the numbers are printed.
func TestProbe63bPrecoInfo(t *testing.T) {
	k := novoCenarioGC(t, "Probe B Info")
	k.f.catalogoDeDuasLojas()
	k.conectar(t)
	concluiu(t, k.rodarCom(t, []string{"produtos"}, nil))
	ref := k.idDe(t, `SELECT id::text FROM itens WHERE tenant_id = $1 AND codigo = 'REF01'`)
	padrao := k.idDe(t, `SELECT id::text FROM tabelas_preco WHERE tenant_id = $1 AND padrao`)
	b := probeNaLoja(t, k, k.lojaB)
	un := k.idDe(t, `SELECT unidade_id::text FROM itens WHERE tenant_id = $1 AND codigo = 'REF01'`)
	novo := k.c.do("POST", "/v1/produtos", produto(base{loja: k.lojaA, un: un}, "Produto Novo", map[string]any{"codigo": "NOVO1",
		"lojas": []map[string]any{{"loja_id": k.lojaA}, {"loja_id": k.lojaB}}, "precos": []map[string]any{{"tabela_id": padrao, "valor": "15.00"}}}))
	expect(t, novo, 201)
	cli := k.c.do("POST", "/v1/clientes", map[string]any{"nome": "Cliente Sonda", "tipo_pessoa": "PF"})
	expect(t, cli, 201)
	pedido := func(c *client, item string, extra map[string]any) string {
		it := map[string]any{"item_id": item, "quantidade": "1"}
		for kk, v := range extra {
			it[kk] = v
		}
		r := c.do("POST", "/v1/orcamentos", map[string]any{"cliente_id": cli.M()["id"], "data": diaRelogio(0), "condicao": "avista", "itens": []map[string]any{it}})
		if r.Status != 201 {
			return "status " + string(r.Body)
		}
		l := r.M()["itens"].([]any)[0].(map[string]any)
		return l["valor_unit"].(string)
	}
	t.Errorf("INFO order RDM, no table, no value: migrated=%s new=%s", pedido(b, ref, nil), pedido(b, novo.M()["id"].(string), nil))
	rdm := k.idDe(t, `SELECT id::text FROM tabelas_preco WHERE tenant_id = $1 AND nome = 'ATACADO - RDM'`)
	t.Errorf("INFO order RDM as the screen sends it (store table + its value 0.00) new product: %s", pedido(b, novo.M()["id"].(string), map[string]any{"tabela_id": rdm, "valor_unit": "0.00"}))
	r := b.do("GET", "/v1/itens/sugestoes?q=REF01", nil)
	t.Errorf("INFO item search in RDM: %s", r.Body)
	r = b.do("GET", "/v1/produtos?q=REF01", nil)
	t.Errorf("INFO product list in RDM: %s", r.Body)
	cat := k.c.do("POST", "/v1/catalogos", map[string]any{"nome": "RDM", "validade_dias": 3, "com_contato": true, "filtros": map[string]any{"loja_id": k.lojaB}})
	if cat.Status == 201 {
		p := k.h.anon().do("GET", "/v1/publico/catalogo/"+cat.M()["token"].(string), nil)
		for _, nome := range []string{"Refrigerante Lata", "Produto Novo"} {
			if m := itemDo(p.M(), nome); m != nil {
				t.Errorf("INFO public catalog of store RDM: %s = %v", nome, m["preco"])
			}
		}
	} else {
		t.Errorf("INFO catalog: %s", cat.Body)
	}
	// a promotion created on the default table: what does RDM charge?
	antes := probeResolve(t, k.c, ref, k.lojaB)
	rr := k.c.do("POST", "/v1/tabelas-preco/"+padrao+"/regras", map[string]any{"escopo": "geral", "tipo_ajuste": "percentual", "valor": "-10"})
	t.Errorf("INFO -10%% promo on the DEFAULT table (status %d): RDM before=%s after=%s ; Luxus after=%s", rr.Status, antes, probeResolve(t, k.c, ref, k.lojaB), probeResolve(t, k.c, ref, k.lojaA))
}

func TestProbe63bReexecucao(t *testing.T) {
	k := novoCenarioGC(t, "Probe B Rerun")
	k.f.catalogoDeDuasLojas()
	cliente := func(nome, limite string) {
		k.f.set("clientes", map[string]any{"id": "101", "tipo_pessoa": "PF", "nome": nome, "ativo": "1", "limite_credito": limite})
	}
	cliente("Nome Um", "100.00")
	k.f.set("recebimentos?loja_id=10?liquidado=ab", map[string]any{"id": "1", "codigo": "R1", "descricao": "Venda", "valor_total": "100.00", "cliente_id": "101", "liquidado": "0", "data_vencimento": diaRelogio(5), "loja_id": "10"})
	k.conectar(t)
	tudo := []string{"clientes", "produtos", "estoque", "contas_receber"}
	concluiu(t, k.rodarCom(t, tudo, nil))
	nome := func() string { return k.idDe(t, `SELECT nome FROM pessoas WHERE tenant_id = $1 AND papel = 'cliente'`) }
	produtoNome := func() string { return k.idDe(t, `SELECT nome FROM itens WHERE tenant_id = $1 AND codigo = 'REF01'`) }
	// only the origin changes: must update, with no «changed in Nitrous» warning (stock entry and accounts must not look like edits)
	muda := func(sufixo string) {
		for _, loja := range []string{"10", "20"} {
			for _, p := range k.f.dados["produtos?loja_id="+loja] {
				if p["id"] == "320" {
					p["nome"] = "Refrigerante Lata " + sufixo
				}
			}
		}
	}
	muda("v2")
	cliente("Nome Dois", "100.00")
	x := k.rodarCom(t, tudo, nil)
	if rel := k.relatorioDe(t, x); strings.Contains(rel, "Alterado ou excluído") || nome() != "Nome Dois" || produtoNome() != "Refrigerante Lata v2" {
		t.Errorf("R1 false «edited» after our own writes: client=%s product=%s\n%s", nome(), produtoNome(), rel)
	}
	edita := func(novo string) {
		if _, err := k.h.db.Sys.Exec(t.Context(), `UPDATE pessoas SET nome = $2, updated_at = now() WHERE tenant_id = $1 AND papel = 'cliente'`, k.tenant, novo); err != nil {
			t.Fatal(err)
		}
	}
	// edited here AND there
	edita("Editado Aqui")
	cliente("Nome Tres", "100.00")
	x = k.rodarCom(t, []string{"clientes"}, nil)
	if rel := k.relatorioDe(t, x); nome() != "Editado Aqui" || !strings.Contains(rel, "Alterado ou excluído") {
		t.Errorf("R2 edited here and there: name=%s\n%s", nome(), rel)
	}
	concluiu(t, k.rodarCom(t, []string{"clientes"}, map[string]any{"sobrescrever_editados": true}))
	if nome() != "Nome Tres" {
		t.Errorf("R3 overwrite after change in the origin: %s", nome())
	}
	// edited here only, unchanged there: the screen says overwrite brings the GestãoClick version back
	edita("Editado So Aqui")
	concluiu(t, k.rodarCom(t, []string{"clientes"}, map[string]any{"sobrescrever_editados": true}))
	if nome() != "Nome Tres" {
		t.Errorf("R4 overwrite with no change in GestãoClick keeps the local edit: name=%q (screen promises the GestãoClick version)", nome())
	}
}

func TestProbe63bPrevia(t *testing.T) {
	k := novoCenarioGC(t, "Probe B Previa")
	k.f.catalogoDeDuasLojas()
	k.conectar(t)
	migracao.EsperaDaPrevia = 50 * time.Millisecond
	t.Cleanup(func() { migracao.EsperaDaPrevia = 8 * time.Second })
	soltar := k.f.travarEm("produtos?loja_id=20")
	t.Cleanup(soltar)
	um := k.c.do("POST", "/v1/migracao-gestaoclick/api/previa", map[string]any{"recursos": []string{"produtos", "estoque"}})
	expect(t, um, 200)
	migracao.EsperaDaPrevia = 8 * time.Second
	dois := k.c.do("POST", "/v1/migracao-gestaoclick/api/previa", map[string]any{"recursos": []string{"clientes"}})
	expect(t, dois, 200)
	antes := k.f.pedidos.Load()
	soltar()
	dbtest.Esperar(t, func() bool {
		return k.contar(t, `SELECT count(*) FROM migracao_gc_execucoes WHERE tenant_id = $1 AND status IN ('pendente','executando')`) == 0
	}, 30*time.Second, func() string { return "ficou uma prévia presa" })
	p := k.c.do("GET", "/v1/migracao-gestaoclick/api/previa", nil)
	expect(t, p, 200)
	if p.M()["status"] != "pronta" || len(p.M()["recursos"].([]any)) != 1 {
		t.Errorf("P1 second preview must win: %s", p.Body)
	}
	time.Sleep(300 * time.Millisecond)
	if d := k.f.pedidos.Load() - antes; d > 2 {
		t.Errorf("P2 replaced preview kept reading GestãoClick: %d requests after release", d)
	}
	// app restart in the middle: an orphan «executando» row older than 5 minutes
	if _, err := k.h.db.Sys.Exec(t.Context(), `UPDATE migracao_gc_execucoes SET status = 'executando', atualizado_em = now() - interval '6 minutes' WHERE tenant_id = $1 AND tipo = 'previa'`, k.tenant); err != nil {
		t.Fatal(err)
	}
	p = k.c.do("GET", "/v1/migracao-gestaoclick/api/previa", nil)
	if p.M()["status"] != "falhou" {
		t.Errorf("P3 orphan preview: %s", p.Body)
	}
}
