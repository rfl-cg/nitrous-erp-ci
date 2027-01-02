package app_test

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"nitrous/api/internal/relatorios"
)

// LX-03: sobra na Curva ABC, RFM por cliente, «Quem deve comprar» e selo «sem custo».

// vendaRapida lança uma venda concretizada sem itens (basta o total) na loja, para os testes de RFM e de ciclo.
func vendaRapida(t *testing.T, h *harness, d cenarioABCDados, loja string, num int, cliente, data, total string) {
	t.Helper()
	if _, err := h.db.Sys.Exec(context.Background(), `INSERT INTO pedidos(id,tenant_id,loja_id,etapa,numero_venda,situacao_venda_id,cliente_id,data_venda,total,total_produtos,total_servicos,frete,token)
 SELECT gen_random_uuid(),tenant_id,id,'venda',$2,$3,$4,$5::date,$6::numeric,$6::numeric,0,0,gen_random_uuid()::text FROM lojas WHERE id=$1`, loja, num, d.v.sitVen["Concretizada"], cliente, data, total); err != nil {
		t.Fatal(err)
	}
}

func novoClienteRFM(t *testing.T, d cenarioABCDados, cpf, nome string) string {
	t.Helper()
	r := d.x.admin.do("POST", "/v1/clientes", clientePF(cpf, nome, "Salvador"))
	expect(t, r, 201)
	return r.M()["id"].(string)
}

func porNome(r relResp, campo string) map[string]map[string]string {
	out := map[string]map[string]string{}
	for _, m := range r.mapas() {
		out[m[campo]] = m
	}
	return out
}

func TestRelatoriosABCSobra(t *testing.T) {
	h := setup(t)
	d := montarABC(t, h, "LX03 sobra")
	custosABC(t, h, d)
	x := d.x
	base := "?loja_id=" + x.lojaA + "&de=2026-11-01&ate=2026-11-30"
	perm := []string{"relatorios.vendas.ver", "vendas.vendas.ver"}
	com := usuarioComLojas(t, h, x.admin, "LX03 Com Custo", append([]string{"relatorios.custos.ver"}, perm...), []string{x.lojaA})
	sem := usuarioComLojas(t, h, x.admin, "LX03 Sem Custo", perm, []string{x.lojaA})

	// Sem alíquotas, comissão nem taxas, a sobra é valor - custo: instalação 310, arroz 200, coco 100, copo 30. O limão e o kit não têm
	// custo gravado na venda e usam o custo do cadastro (R$ 10,00 cada, a variação herda o do produto): sobra estimada de 100 - 50 e
	// 50 - 50. A ordem padrão (valor) e as classes não mudam; ordenar pela sobra reordena só a lista.
	r := gerarRel(t, com, "/v1/relatorios/curva-abc-produtos"+base+"&sort=sobra&order=desc")
	m := r.mapas()
	if got, want := ordemMapas(r, "nome"), []string{"Instalação", "Arroz 5 kg", "Sabonete - Coco", "Sabonete - Limão", "Copo", "Kit festa"}; !mesmaLista(got, want) {
		t.Fatalf("ordem por sobra: %v (sobras %v)", got, ordemMapas(r, "sobra"))
	}
	if got, want := ordemMapas(r, "sobra"), []string{"310.00", "200.00", "100.00", "50.00", "30.00", "0.00"}; !mesmaLista(got, want) {
		t.Fatalf("sobras: %v", got)
	}
	if got, want := ordemMapas(r, "classe"), []string{"A", "A", "B", "B", "C", "C"}; !mesmaLista(got, want) {
		t.Fatalf("a classe continua pelo valor: %v", got)
	}
	if m[3]["aviso"] != "sem custo" || m[5]["aviso"] != "sem custo" || m[1]["aviso"] != "" {
		t.Fatalf("selo sem custo: %+v", m)
	}
	asc := gerarRel(t, com, "/v1/relatorios/curva-abc-produtos"+base+"&sort=sobra&order=asc")
	if got := ordemMapas(asc, "nome"); got[0] != "Kit festa" || got[5] != "Instalação" {
		t.Fatalf("ordem crescente: %v", got)
	}
	// Padrão: ranking do valor, com a sobra na coluna.
	pad := gerarRel(t, com, "/v1/relatorios/curva-abc-produtos"+base)
	if got := ordemMapas(pad, "nome"); got[0] != "Arroz 5 kg" || ordemMapas(pad, "sobra")[0] != "200.00" {
		t.Fatalf("ordem padrão: %v %v", got, ordemMapas(pad, "sobra"))
	}
	// Só quem vê custos vê e ordena pela sobra.
	nova := gerarRel(t, sem, "/v1/relatorios/curva-abc-produtos"+base)
	if _, ok := nova.mapas()[0]["sobra"]; ok {
		t.Fatalf("sem permissão de custos a sobra não aparece: %+v", nova.mapas()[0])
	}
	expect(t, sem.do("GET", "/v1/relatorios/curva-abc-produtos"+base+"&sort=sobra", nil), 422)

	// Clientes: Serra 400 (1001 e 1005), Beta 80 (200 - 120 de custo, com o custo do cadastro do limão e do kit), Gama 140 (sem o frete, que é repassado).
	c := gerarRel(t, com, "/v1/relatorios/curva-abc-clientes"+base+"&sort=sobra&order=asc")
	if got, want := ordemMapas(c, "sobra"), []string{"80.00", "140.00", "400.00"}; !mesmaLista(got, want) {
		t.Fatalf("sobra dos clientes: %v %v", got, ordemMapas(c, "nome"))
	}
	// A soma da sobra por produto é a do Sobra por pedido (vendas sem cliente incluídas nos produtos).
	var soma float64
	for _, s := range ordemMapas(pad, "sobra") {
		var v float64
		fmt.Sscan(s, &v)
		soma += v
	}
	sob := gerarRel(t, com, "/v1/relatorios/sobra"+base)
	if cartao(sob, "Margem")["valor"] != fmt.Sprintf("%.2f", soma) {
		t.Fatalf("soma %.2f ≠ cartão %v", soma, cartao(sob, "Margem"))
	}
}

func TestRelatoriosRFM(t *testing.T) {
	h := setup(t)
	d := montarABC(t, h, "LX03 RFM")
	x := d.x
	a := x.lojaA
	delta := novoClienteRFM(t, d, "39053344705", "Delta Lima")
	eps := novoClienteRFM(t, d, "86288366757", "Epsilon Reis")
	n := 3000
	extra := func(cli, total string, datas ...string) {
		for _, dt := range datas {
			n++
			vendaRapida(t, h, d, a, n, cli, dt, total)
		}
	}
	extra(delta, "10", "2026-11-18", "2026-11-19", "2026-11-20", "2026-11-21", "2026-11-22")
	extra(eps, "500", "2026-11-25")
	extra(eps, "10", "2026-11-26", "2026-11-27")
	extra(d.gama, "10", "2026-11-06")
	extra(d.v.cliente, "10", "2026-11-08", "2026-11-09")
	base := "?loja_id=" + a + "&de=2026-11-01&ate=2026-11-30"

	// Loja A (frequência = dias com compra): Beta 1×220 (11-04), Gama 2×230 (11-06), Serra 4×920 (11-09), Delta 5×50 (11-22),
	// Epsilon 3×520 (11-27). Cada dimensão tem 5 valores diferentes: as notas vão de 1 a 5 na ordem do ranking.
	r := gerarRel(t, x.admin, "/v1/relatorios/clientes-rfm"+base+"&colunas=cliente,segmento,rfm,nota_r,nota_f,nota_m,frequencia,valor_total") // as notas não vêm marcadas por padrão
	m := porNome(r, "cliente")
	esperado := map[string][4]string{ // R, F, M, segmento
		"Beta Silva": {"1", "1", "2", "Perdidos"}, "Gama Souza": {"2", "2", "3", "Em risco"}, "Epsilon Reis": {"5", "3", "4", "Campeões"},
		"Delta Lima": {"4", "5", "1", "Fiéis"}, "Comercial Serra Ltda": {"3", "4", "5", "Fiéis"},
	}
	if r.Total != 5 {
		t.Fatalf("total %d: %+v", r.Total, m)
	}
	for nome, e := range esperado {
		l := m[nome]
		if l["nota_r"] != e[0] || l["nota_f"] != e[1] || l["nota_m"] != e[2] || l["segmento"] != e[3] || l["rfm"] != e[0]+e[1]+e[2] {
			t.Fatalf("%s: %+v, esperava %v", nome, l, e)
		}
	}
	if c := cartao(r, "Fiéis"); c["valor"] != "2" {
		t.Fatalf("cartão Fiéis: %+v", c)
	}
	// Um comprador só: menos de 5 valores por dimensão, nota 3 em tudo (Fiéis), nunca «Perdidos».
	// O relatório não filtra por cliente: a janela de 04/11 só tem a compra do Beta.
	um := gerarRel(t, x.admin, "/v1/relatorios/clientes-rfm?loja_id="+a+"&de=2026-11-04&ate=2026-11-04")
	if um.Total != 1 || um.mapas()[0]["rfm"] != "333" || um.mapas()[0]["segmento"] != "Fiéis" {
		t.Fatalf("comprador único: %+v", um.mapas())
	}
	// Filtro de segmento; ordenação pelo RFM.
	f := gerarRel(t, x.admin, "/v1/relatorios/clientes-rfm"+base+"&situacao=perdidos")
	if f.Total != 1 || f.mapas()[0]["cliente"] != "Beta Silva" || cartao(f, "Fiéis")["valor"] != "2" {
		t.Fatalf("filtro de segmento: %+v", f)
	}
	o := gerarRel(t, x.admin, "/v1/relatorios/clientes-rfm"+base+"&sort=rfm&order=desc")
	if o.mapas()[0]["cliente"] != "Epsilon Reis" && o.mapas()[0]["rfm"] < o.mapas()[1]["rfm"] {
		t.Fatalf("ordem por RFM: %v", ordemMapas(o, "rfm"))
	}
	expect(t, x.admin.do("GET", "/v1/relatorios/clientes-rfm"+base+"&situacao=xx", nil), 422)

	// Filtro de loja: quem só vê a loja A tem a mesma base; a «todas» inclui as vendas da B (Serra passa a 1.000 e 5 compras).
	todas := gerarRel(t, x.admin, "/v1/relatorios/clientes-rfm?loja_id=todas&de=2026-11-01&ate=2026-11-30")
	for _, l := range todas.mapas() {
		if l["frequencia"] == "7" && l["valor_total"] != "1020.00" {
			t.Fatalf("Serra em todas as lojas (7 dias com compra): %+v", l)
		}
	}
	// gruposAmplos não traz relatorios.*: o usuário da loja A ganha a permissão do relatório (PermsRFM).
	soAUsuario := usuarioComLojas(t, h, x.admin, "RFM So A", relatorios.PermsRFM, []string{a})
	soA := gerarRel(t, soAUsuario, "/v1/relatorios/clientes-rfm?loja_id=todas&de=2026-11-01&ate=2026-11-30")
	if soA.Total != 5 {
		t.Fatalf("usuário da loja A: %+v", soA)
	}
	for _, l := range soA.mapas() {
		if l["frequencia"] == "7" {
			t.Fatalf("usuário da loja A não vê a loja B: %+v", l)
		}
	}

	// Ficha do cliente: o mesmo cálculo (janela padrão de 12 meses a partir de hoje).
	var rf struct {
		Segmento string `json:"segmento"`
		R, F, M  int
		Compras  int `json:"compras"`
	}
	resp := x.admin.do("GET", "/v1/clientes/"+d.beta+"/rfm", nil)
	expect(t, resp, 200)
	resp.JSON(&rf)
	if rf.Compras != 1 || rf.Segmento == "" || rf.R < 1 || rf.R > 5 {
		t.Fatalf("rfm do cliente: %+v", rf)
	}
	// Cliente sem compras: segmento vazio.
	novo := novoClienteRFM(t, d, "11122233396", "Zeta Nunes")
	resp = x.admin.do("GET", "/v1/clientes/"+novo+"/rfm", nil)
	expect(t, resp, 200)
	if resp.M()["segmento"] != "" {
		t.Fatalf("sem compras: %+v", resp.M())
	}
	// Sem permissão de vendas: 403.
	sem := usuarioComLojas(t, h, x.admin, "LX03 Sem Vendas", []string{"cadastros.clientes.ver"}, []string{a})
	expect(t, sem.do("GET", "/v1/clientes/"+d.beta+"/rfm", nil), 403)
	expect(t, sem.do("GET", "/v1/relatorios/clientes-rfm", nil), 403)
}

func TestRelatoriosQuemDeveComprar(t *testing.T) {
	h := setup(t)
	d := montarABC(t, h, "LX03 quem compra")
	x := d.x
	a := x.lojaA
	hoje := relogioFixo(t)
	dia := func(n int) string { return hoje.AddDate(0, 0, -n).Format("2006-01-02") }
	ritmo := novoClienteRFM(t, d, "39053344705", "Ritmo Atrasado")
	breve := novoClienteRFM(t, d, "86288366757", "Breve Chegando")
	cedo := novoClienteRFM(t, d, "11122233396", "Cedo Demais")
	dois := novoClienteRFM(t, d, "93541134780", "Dois Pedidos")
	n := 4000
	venda := func(cli string, dias ...int) {
		for _, di := range dias {
			n++
			vendaRapida(t, h, d, a, n, cli, dia(di), "100")
		}
	}
	venda(ritmo, 70, 50, 30) // ciclo 20, última há 30: esperada há 10 dias → atrasado
	venda(breve, 24, 14, 4)  // ciclo 10, última há 4: esperada em 6 dias → chega em breve
	venda(cedo, 65, 35, 5)   // ciclo 30, última há 5: esperada em 25 dias → fora da lista
	venda(dois, 40, 10)      // dois pedidos: sem ciclo → fora da lista (cliente só deste teste: a Gama já tem a venda fixa de novembro e passaria de três)
	base := "?loja_id=" + a
	r := gerarRel(t, x.admin, "/v1/relatorios/quem-deve-comprar"+base)
	m := porNome(r, "cliente")
	if r.Total != 2 || m["Ritmo Atrasado"] == nil || m["Breve Chegando"] == nil {
		t.Fatalf("lista: %+v", m)
	}
	if l := m["Ritmo Atrasado"]; l["situacao"] != "Atrasado" || l["atraso"] != "10" || l["ciclo"] != "20" || l["proxima_compra"] != dia(10) || l["ultima_compra"] != dia(30) {
		t.Fatalf("atrasado: %+v", l)
	}
	if l := m["Breve Chegando"]; l["situacao"] != "Chega em breve" || l["atraso"] != "0" || l["proxima_compra"] != hoje.AddDate(0, 0, 6).Format("2006-01-02") {
		t.Fatalf("em breve: %+v", l)
	}
	if got := ordemMapas(r, "cliente"); got[0] != "Ritmo Atrasado" {
		t.Fatalf("ordem pela data esperada: %v", got)
	}
	if cartao(r, "Já passaram da data")["valor"] != "1" || cartao(r, "Chegam em até 7 dias")["valor"] != "1" {
		t.Fatalf("cartões: %+v", r.Cartoes)
	}
	if f := gerarRel(t, x.admin, "/v1/relatorios/quem-deve-comprar"+base+"&situacao=atrasado"); f.Total != 1 || f.mapas()[0]["cliente"] != "Ritmo Atrasado" {
		t.Fatalf("filtro atrasado: %+v", f)
	}
	if f := gerarRel(t, x.admin, "/v1/relatorios/quem-deve-comprar"+base+"&situacao=proximo"); f.Total != 1 || f.mapas()[0]["cliente"] != "Breve Chegando" {
		t.Fatalf("filtro próximo: %+v", f)
	}
	// Loja: as vendas deste teste estão só na A; quem vê a B não enxerga esses clientes. (A Serra tem vendas fixas de novembro na B e,
	// conforme o dia em que o teste roda, entra como atrasada: por isso a conferência é pelos clientes daqui, não pelo total.)
	b := gerarRel(t, x.adminB, "/v1/relatorios/quem-deve-comprar?loja_id="+x.lojaB)
	for _, l := range b.mapas() {
		if l["cliente"] == "Ritmo Atrasado" || l["cliente"] == "Breve Chegando" || l["cliente"] == "Cedo Demais" || l["cliente"] == "Dois Pedidos" {
			t.Fatalf("loja B enxerga clientes da A: %+v", b)
		}
	}
	// O ciclo é o do pacote platform/ciclo; MCP pelo gerar_relatorio.
	s := h.sessaoMCPNome(t, x.admin, "Agente LX03")
	for _, id := range []string{"quem-deve-comprar", "clientes-rfm"} {
		res, err := s.CallTool(context.Background(), mcpGerar(id, map[string]string{}))
		if err != nil || res.IsError {
			t.Fatalf("%s: %v %v", id, err, textoMCP(res))
		}
	}
}

// O cache do selo RFM é de quem não tem corte: a conta de quem tem escopo de vendas não sai dele nem entra nele.
func TestRelatoriosRFMCacheEscopoDeVendas(t *testing.T) {
	x := novoEscopoCenarioCom(t, "RFM Escopo Vendas", append(slices.Clone(gruposAmplos), relatorios.PermsRFM...))
	ctx := context.Background()
	// vendas de ontem (dentro da janela em qualquer data) e, no cliente de A, uma a mais feita pelo vendedor B
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := x.h.db.Sys.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`UPDATE pedidos SET data_venda = current_date - 1 WHERE tenant_id = $1 AND etapa = 'venda'`, x.tenant)
	exec(`INSERT INTO pedidos(id,tenant_id,loja_id,etapa,numero_venda,situacao_venda_id,cliente_id,vendedor_id,data_venda,total,total_produtos,total_servicos,frete,token)
		SELECT gen_random_uuid(),tenant_id,loja_id,etapa,9001,situacao_venda_id,cliente_id,$2,current_date - 2,50,50,0,0,gen_random_uuid()::text FROM pedidos WHERE id = $1`, x.vdA, x.fB)
	x.ligar(t, "ativo", x.uA, "proprio")
	ver := func(c *client, compras int, valor string) {
		t.Helper()
		r := c.do("GET", "/v1/clientes/"+x.cliA+"/rfm", nil)
		expect(t, r, 200)
		var v relatorios.RFMCliente
		r.JSON(&v)
		if v.Compras != compras || v.Valor != valor {
			t.Fatalf("rfm: %d compras de %s, esperado %d de %s", v.Compras, v.Valor, compras, valor)
		}
	}
	ver(x.b, 2, "70.00") // B não tem regra: vê tudo e enche o cache
	ver(x.a, 1, "20.00") // A («só os meus») não lê o cache de B
	ver(x.b, 2, "70.00") // e não grava a conta dele por cima
}

// Escopo de clientes com a rede do banco ligada: a ficha de quem é restrito não grava no cache uma conta cortada.
func TestRelatoriosRFMCacheComRede(t *testing.T) {
	x := novoEscopoCenarioCom(t, "RFM Rede", append(slices.Clone(gruposAmplos), relatorios.PermsRFM...))
	ctx := context.Background()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := x.h.db.Sys.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`UPDATE pedidos SET data_venda = current_date - 1 WHERE tenant_id = $1 AND etapa = 'venda'`, x.tenant)
	x.ligar(t, "ativo", x.uA, "proprio")
	exec(`DELETE FROM escopos_registro WHERE tenant_id = $1 AND dominio <> 'clientes'`, x.tenant)
	exec(`UPDATE acesso_config SET rede_rls = true WHERE tenant_id = $1`, x.tenant)
	expect(t, x.a.do("GET", "/v1/clientes/"+x.cliB+"/rfm", nil), 404)
	expect(t, x.a.do("GET", "/v1/clientes/"+x.cliA+"/rfm", nil), 200)
	r := x.b.do("GET", "/v1/clientes/"+x.cliB+"/rfm", nil)
	expect(t, r, 200)
	var v relatorios.RFMCliente
	r.JSON(&v)
	if v.Compras != 1 || v.Segmento == "" {
		t.Fatalf("o cache ficou com a conta cortada pela rede: %+v", v)
	}
}
