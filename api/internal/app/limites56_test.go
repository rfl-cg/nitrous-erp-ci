package app_test

// limites-56: os tetos acumulados de pagamento no dia (financeiro.pagamentos_dia_valor) e de compra no mês (compras.mensal_valor), e os
// limites de IA que o editor passa a gravar (PERM-12, PERM-36/39).

import (
	"context"
	"fmt"
	"maps"
	"math/rand"
	"slices"
	"strings"
	"testing"
	"time"

	"nitrous/api/internal/platform/acesso/consumo"
	"nitrous/api/internal/platform/br"
)

const (
	pagDia56    = "financeiro.pagamentos_dia_valor"
	comprMes56  = "compras.mensal_valor"
	codigo56    = "7070"
	codigoCampo = "codigo_gerente"
)

type pessoa56 struct {
	c  *client
	id string
}

type cenario56 struct {
	p22
	dono pessoa56
	a, b pessoa56
}

// montar56 cria a empresa, duas pessoas com as permissões dadas e um gerente com código.
func montar56(t *testing.T, nome string, permissoes []string) cenario56 {
	t.Helper()
	x := cenario56{p22: novoP22(t, nome)}
	me := x.admin.do("GET", "/v1/auth/me", nil).M()
	x.dono = pessoa56{c: x.admin, id: me["user_id"].(string)}
	x.a.c, x.a.id = x.pessoa(t, "Alfa56", permissoes)
	x.b.c, x.b.id = x.pessoa(t, "Beta56", permissoes)
	loja := me["loja_atual"].(map[string]any)["id"]
	email := fmt.Sprintf("gerente56-%d@nitrous.test", seq.Add(1))
	expect(t, x.admin.do("POST", "/v1/funcionarios", map[string]any{"nome": "Gerente Cinco Seis", "email": email, "lojas": []any{loja},
		codigoCampo: codigo56, "acesso": map[string]any{"permitir": false}}), 201)
	// o relógio do consumo fica parado num dia do meio do mês: a virada do dia ou do mês durante o teste não muda o período
	fixarRelogio56(t, 2026, 3, 10, 12, 0)
	return x
}

func (x cenario56) teto(t *testing.T, usuario, chave string, livre, teto int) {
	t.Helper()
	expect(t, limites8(x.admin, "usuario", usuario, linha8(chave, "valor", fmt.Sprint(livre), fmt.Sprint(teto))), 200)
}

// consumido é o saldo da pessoa na chave, em centavos (todos os períodos: o teste roda num dia só).
func (x cenario56) consumido(t *testing.T, usuario, chave string) int {
	t.Helper()
	return contar8(t, x.h, `SELECT coalesce(sum(consumido)*100, 0)::int FROM limite_consumos WHERE tenant_id = $1 AND usuario_id = $2 AND chave = $3`, x.tenant, usuario, chave)
}

// relogio56 fixa o instante em que o consumo é registrado; quem chama o adianta entre um pedido e outro.
type relogio56 struct{ agora time.Time }

func fixarRelogio56(t *testing.T, ano int, mes time.Month, dia, hora, minuto int) *relogio56 {
	t.Helper()
	r := &relogio56{time.Date(ano, mes, dia, hora, minuto, 0, 0, br.Fuso)}
	t.Cleanup(consumo.ComRelogio(func() time.Time { return r.agora }))
	return r
}

func (r *relogio56) dia() string { return r.agora.In(br.Fuso).Format(time.DateOnly) }
func (r *relogio56) mes() string { return r.dia()[:8] + "01" }

// oraculo56 é o modelo independente: cada documento guarda de quem é e, por período (dia ou mês), quanto consome e quanto disso o
// gerente liberou. O aumento entra no período de agora; o que diminui sai do período mais novo para o mais antigo. O saldo da pessoa no
// período é a soma dos documentos dela; passa livre o que, sem o já liberado, cabe no livre; acima do teto nada passa.
type oraculo56 struct {
	limites map[string][2]int // usuário → livre, teto (sem entrada = sem limite)
	docs    map[string]doc56
	periodo func() string
}

type doc56 struct {
	dono   string
	partes []parte56 // em ordem de período
}

type parte56 struct {
	periodo         string
	valor, liberado int
}

func (d doc56) total() (s int) {
	for _, p := range d.partes {
		s += p.valor
	}
	return s
}

func (o *oraculo56) saldo(u, periodo string) (soma, liberado int) {
	for _, d := range o.docs {
		for _, p := range d.partes {
			if d.dono == u && p.periodo == periodo {
				soma, liberado = soma+p.valor, liberado+p.liberado
			}
		}
	}
	return soma, liberado
}

// subir diz o que acontece quando u faz o documento id valer v: 0 (passa), 422 (pede o código) ou 409 (teto). Só muda o modelo se passar.
func (o *oraculo56) subir(id, u string, v int, codigo bool) int {
	d := o.docs[id]
	if d.dono != u {
		d = doc56{dono: u} // quem aumenta assume o documento inteiro
	}
	falta, agora := v-d.total(), o.periodo()
	d.partes = slices.Clone(d.partes)
	i := slices.IndexFunc(d.partes, func(p parte56) bool { return p.periodo == agora })
	if i < 0 {
		d.partes, i = append(d.partes, parte56{periodo: agora}), len(d.partes)
	}
	soma, liberado := o.saldo(u, agora)
	total := soma + falta
	if l, ok := o.limites[u]; ok {
		if total > l[1] {
			return 409
		}
		if exigido := total - liberado; exigido > l[0] {
			if !codigo {
				return 422
			}
			d.partes[i].liberado += min(falta, exigido-l[0])
		}
	}
	d.partes[i].valor += falta
	o.docs[id] = d
	return 0
}

// descer devolve a quem tinha o que o documento deixou de valer.
func (o *oraculo56) descer(id string, v int) {
	d, ok := o.docs[id]
	if !ok {
		return
	}
	d.partes = slices.Clone(d.partes)
	sobra := d.total() - v
	for i := len(d.partes) - 1; i >= 0 && sobra > 0; i-- {
		tira := min(d.partes[i].valor, sobra)
		d.partes[i].valor, d.partes[i].liberado, sobra = d.partes[i].valor-tira, max(0, d.partes[i].liberado-tira), sobra-tira
	}
	o.docs[id] = d
}

// saldos56 é o que o banco guarda na chave: usuário e período → consumido e liberado, em centavos.
func saldos56(t *testing.T, x cenario56, chave string) map[string][2]int {
	t.Helper()
	rows, err := x.h.db.Sys.Query(context.Background(), `SELECT usuario_id::text, periodo::text, (consumido*100)::int, (aprovado_extra*100)::int
		FROM limite_consumos WHERE tenant_id = $1 AND chave = $2 AND (consumido <> 0 OR aprovado_extra <> 0)`, x.tenant, chave)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	m := map[string][2]int{}
	for rows.Next() {
		var u, p string
		var v, l int
		if err := rows.Scan(&u, &p, &v, &l); err != nil {
			t.Fatal(err)
		}
		m[u+"|"+p] = [2]int{v, l}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return m
}

func conferir56(t *testing.T, x cenario56, o *oraculo56, chave, passo string) {
	t.Helper()
	modelo := map[string][2]int{}
	for _, d := range o.docs {
		for _, p := range d.partes {
			if p.valor != 0 || p.liberado != 0 {
				k := d.dono + "|" + p.periodo
				modelo[k] = [2]int{modelo[k][0] + p.valor*100, modelo[k][1] + p.liberado*100}
			}
		}
	}
	if banco := saldos56(t, x, chave); !maps.Equal(banco, modelo) {
		t.Fatalf("%s: o banco guarda %v, o modelo diz %v", passo, banco, modelo)
	}
}

// esperado56 confere a resposta contra o modelo: a recusa do código vem no campo e a do teto, no tipo do problema.
func esperado56(t *testing.T, r resp, status, ok int, passo string) {
	t.Helper()
	switch status {
	case 0:
		if r.Status != ok {
			t.Fatalf("%s: esperava %d, veio %d: %s", passo, ok, r.Status, r.Body)
		}
	case 422:
		if r.Status != 422 || camposDe(t, r)[codigoCampo] == "" {
			t.Fatalf("%s: esperava o pedido do código de gerente, veio %d: %s", passo, r.Status, r.Body)
		}
	default:
		if r.Status != status || !strings.Contains(string(r.Body), "limite-negado") {
			t.Fatalf("%s: esperava %d do teto, veio %d: %s", passo, status, r.Status, r.Body)
		}
	}
}

var perms56Fin = []string{"financeiro.pagar.ver", "financeiro.pagar.criar", "financeiro.pagar.editar", "financeiro.pagar.excluir", "financeiro.baixar",
	"financeiro.receber.ver", "financeiro.receber.criar", "financeiro.auxiliares.ver", "config.chaves_api"}

func (x cenario56) conta(t *testing.T, fin finBase, valor string, extra map[string]any) string {
	t.Helper()
	m := map[string]any{"valor": valor, "forma_pagamento_id": fin.din}
	for k, v := range extra {
		m[k] = v
	}
	r := x.admin.do("POST", "/v1/financeiro/contas-a-pagar", fin.pagar(m))
	expect(t, r, 201)
	return r.M()["id"].(string)
}

func (x cenario56) ultimaBaixa(t *testing.T, lanc string) string {
	t.Helper()
	var id string
	if err := x.h.db.Sys.QueryRow(context.Background(), `SELECT id::text FROM lancamento_baixas WHERE lancamento_id = $1 AND estornada_em IS NULL ORDER BY id DESC LIMIT 1`, lanc).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func comGerente56(m map[string]any, codigo bool) map[string]any {
	if codigo {
		m[codigoCampo] = codigo56
	}
	return m
}

// Sequências aleatórias de baixa, baixa em lote e estorno, por duas pessoas com limites diferentes e pelo dono, conferidas passo a passo
// contra o modelo; no fim, baixas simultâneas.
func TestAcessoLimites56PagamentosAleatorio(t *testing.T) {
	x := montar56(t, "Tetos Pagar Aleatorio", perms56Fin)
	fin := montarFin(t, x.admin)
	x.teto(t, x.a.id, pagDia56, 60, 100)
	x.teto(t, x.b.id, pagDia56, 50, 90)
	x.modo(t, `{"financeiro":"ativo"}`)
	rel := fixarRelogio56(t, 2026, 3, 10, 9, 0)
	o := &oraculo56{limites: map[string][2]int{x.a.id: {60, 100}, x.b.id: {50, 90}}, docs: map[string]doc56{}, periodo: rel.dia}
	pessoas := []pessoa56{x.a, x.a, x.b, x.b, x.dono}
	var grandes []string
	for range 4 {
		grandes = append(grandes, x.conta(t, fin, "1000,00", nil))
	}
	lancDe := map[string]string{} // baixa → lançamento
	ativas := []string{}
	rng := rand.New(rand.NewSource(56))
	novaBaixa := func(u pessoa56, lanc string, v, juros, desconto int, codigo bool, passo string) {
		corpo := comGerente56(map[string]any{"valor": fmt.Sprint(v), "juros": fmt.Sprint(juros), "desconto": fmt.Sprint(desconto), "conta_bancaria_id": fin.conta, "forma_pagamento_id": fin.din}, codigo)
		st := o.subir("nova", u.id, v+juros-desconto, codigo)
		r := u.c.do("POST", "/v1/financeiro/contas-a-pagar/"+lanc+"/baixas", corpo)
		esperado56(t, r, st, 200, passo)
		if st == 0 {
			id := x.ultimaBaixa(t, lanc)
			o.docs[id] = o.docs["nova"]
			delete(o.docs, "nova")
			lancDe[id], ativas = lanc, append(ativas, id)
		}
	}
	for i := range 70 {
		if rng.Intn(8) == 0 {
			rel.agora = rel.agora.AddDate(0, 0, 1+rng.Intn(3))
		}
		u := pessoas[rng.Intn(len(pessoas))]
		codigo := rng.Intn(3) == 0 && u.id != x.dono.id
		passo := fmt.Sprintf("passo %d", i)
		switch op := rng.Intn(10); {
		case op < 5: // baixa parcial, com juros e desconto
			novaBaixa(u, grandes[rng.Intn(len(grandes))], 2+rng.Intn(40), rng.Intn(4), rng.Intn(2), codigo, passo)
		case op < 7: // lote de duas contas pequenas, na ordem dos ids
			v1, v2 := 1+rng.Intn(30), 1+rng.Intn(30)
			l1, l2 := x.conta(t, fin, fmt.Sprintf("%d,00", v1), nil), x.conta(t, fin, fmt.Sprintf("%d,00", v2), nil)
			antes := map[string]doc56{}
			for k, d := range o.docs {
				antes[k] = d
			}
			st := o.subir("lote1", u.id, v1, codigo)
			if st == 0 {
				st = o.subir("lote2", u.id, v2, codigo)
			}
			r := u.c.do("POST", "/v1/financeiro/contas-a-pagar/baixar-lote", comGerente56(map[string]any{"ids": []string{l1, l2}}, codigo))
			esperado56(t, r, st, 200, passo)
			if st != 0 {
				o.docs = antes // o lote é tudo ou nada
				break
			}
			for k, l := range map[string]string{"lote1": l1, "lote2": l2} {
				id := x.ultimaBaixa(t, l)
				o.docs[id] = o.docs[k]
				delete(o.docs, k)
				lancDe[id], ativas = l, append(ativas, id)
			}
		default: // estorno de uma baixa qualquer, por qualquer um: volta a quem pagou
			if len(ativas) == 0 {
				continue
			}
			n := rng.Intn(len(ativas))
			id := ativas[n]
			expect(t, u.c.do("POST", "/v1/financeiro/contas-a-pagar/"+lancDe[id]+"/cancelar-confirmacao", map[string]any{"baixa_id": id}), 200)
			o.descer(id, 0)
			ativas = append(ativas[:n], ativas[n+1:]...)
		}
		conferir56(t, x, o, pagDia56, passo)
	}
	for _, id := range ativas {
		expect(t, x.admin.do("POST", "/v1/financeiro/contas-a-pagar/"+lancDe[id]+"/cancelar-confirmacao", map[string]any{"baixa_id": id}), 200)
		o.descer(id, 0)
	}
	conferir56(t, x, o, pagDia56, "tudo estornado")

	// simultâneas: 20 baixas de R$ 10 da mesma pessoa; só as 6 que cabem no livre passam
	respostas := make(chan resp, 20)
	for i := range 20 {
		lanc := grandes[i%len(grandes)]
		go func() {
			respostas <- x.a.c.do("POST", "/v1/financeiro/contas-a-pagar/"+lanc+"/baixas", map[string]any{"valor": "10"})
		}()
	}
	passaram := 0
	for range 20 {
		r := <-respostas
		switch r.Status {
		case 200:
			passaram++
		case 422:
		default:
			t.Errorf("baixa simultânea: %d %s", r.Status, r.Body)
		}
	}
	if passaram != 6 || x.consumido(t, x.a.id, pagDia56) != 6000 {
		t.Fatalf("simultâneas: passaram %d, saldo %d", passaram, x.consumido(t, x.a.id, pagDia56))
	}
}

// Os outros caminhos de pagamento: conta que nasce paga, conciliação, pagamento automático da compra e MCP. Fora de «ativo» nada muda,
// e o que é recebimento não conta.
func TestAcessoLimites56PagamentosCaminhos(t *testing.T) {
	x := montar56(t, "Tetos Pagar Caminhos", append(append([]string{}, perms56Fin...), "estoque.compras.ver", "estoque.compras.criar", "estoque.compras.editar", "estoque.auxiliares.ver", "itens.produtos.ver", "cadastros.fornecedores.ver"))
	al := montarAlcada(t, x.admin)
	fin := al.fin
	x.teto(t, x.a.id, pagDia56, 100, 200)
	paga := func(u pessoa56, valor string, codigo bool) resp {
		return u.c.do("POST", "/v1/financeiro/contas-a-pagar", comGerente56(fin.pagar(map[string]any{"valor": valor, "forma_pagamento_id": fin.din, "pago": true, "data_pagamento": br.HojeData().Format(time.DateOnly)}), codigo))
	}
	saldo := func(passo string, centavos int) {
		t.Helper()
		if got := x.consumido(t, x.a.id, pagDia56); got != centavos {
			t.Fatalf("%s: saldo %d, esperava %d", passo, got, centavos)
		}
	}

	// compat: o limite gravado não muda nada nem registra consumo
	expect(t, paga(x.a, "500,00", false), 201)
	saldo("compat", 0)

	x.modo(t, `{"financeiro":"ativo"}`)
	r := paga(x.a, "150,00", false)
	esperado56(t, r, 422, 201, "conta paga acima do livre")
	esperado56(t, paga(x.a, "250,00", true), 409, 201, "conta paga acima do teto")
	r = paga(x.a, "70,00", false)
	expect(t, r, 201)
	criada := r.M()["id"].(string)
	saldo("conta que nasce paga", 7000)
	expect(t, x.a.c.do("POST", "/v1/financeiro/contas-a-pagar/"+criada+"/cancelar-confirmacao", map[string]any{}), 200)
	saldo("estorno", 0)

	// recebimento não é pagamento
	r = x.admin.do("POST", "/v1/financeiro/contas-a-receber", fin.receber(map[string]any{"valor": "900,00", "forma_pagamento_id": fin.din}))
	expect(t, r, 201)
	expect(t, x.a.c.do("POST", "/v1/financeiro/contas-a-receber/"+r.M()["id"].(string)+"/baixas", map[string]any{}), 200)
	saldo("recebimento", 0)

	// conciliação sem o código: acima do livre ela é recusada; desfazer devolve
	grande := x.conta(t, fin, "150,00", map[string]any{"conta_bancaria_id": fin.conta2})
	menor := x.conta(t, fin, "40,00", map[string]any{"conta_bancaria_id": fin.conta2})
	hoje := br.HojeData().Format("20060102")
	extrato, _ := importarOFX(t, x.admin, fin.conta2, lancOFX{hoje, "-150.00", "T1", "Fornecedor"}, lancOFX{hoje, "-40.00", "T2", "Fornecedor"})
	linhas := linhasDe(t, x.admin, extrato)
	base := "/v1/financeiro/extratos/" + extrato + "/linhas/"
	esperado56(t, x.a.c.do("POST", base+linhas["T1"].ID+"/conciliar", map[string]any{"lancamento_id": grande}), 422, 200, "conciliar acima do livre")
	saldo("conciliação recusada", 0)
	expect(t, x.a.c.do("POST", base+linhas["T2"].ID+"/conciliar", map[string]any{"lancamento_id": menor}), 200)
	saldo("conciliação", 4000)
	expect(t, x.a.c.do("POST", base+linhas["T2"].ID+"/desfazer", nil), 200)
	saldo("conciliação desfeita", 0)

	// compra paga no ato: a baixa automática também conta, e o código da compra libera
	pix := formasPorTipo(t, x.admin)["pix"]
	expect(t, x.admin.do("PUT", "/v1/financeiro/formas-pagamento/"+pix, map[string]any{"nome": "Pix", "tipo": "pix", "confirmacao_automatica": "sempre"}), 200)
	compra := func(qtd int, codigo bool) resp {
		m := al.compra(al.confirm, fmt.Sprint(qtd))
		m["forma_pagamento"] = "avista"
		m["parcelas"] = []map[string]any{{"vencimento": "2026-11-12", "valor": fmt.Sprintf("%d,00", qtd*10), "forma": "pix"}}
		return x.a.c.do("POST", "/v1/compras-produtos", comGerente56(m, codigo))
	}
	esperado56(t, compra(15, false), 422, 201, "compra paga no ato acima do livre")
	r = compra(15, true)
	expect(t, r, 201)
	saldo("compra paga no ato", 15000)
	expect(t, x.admin.do("POST", "/v1/compras-produtos/excluir", map[string]any{"ids": []string{r.M()["id"].(string)}}), 200)
	saldo("compra excluída", 0)

	// MCP: a chave vale a pessoa que a criou; sem código, a execução é recusada acima do livre
	regrasMCP(t, x.admin, true, map[string]string{"financeiro": "pedir"})
	ag, _ := novoAgente(t, x.h, x.a.c, "Agente56")
	pelo := func(lanc string) map[string]any {
		t.Helper()
		id := pendenteDe(t, ag.chama("baixar_lancamento", map[string]any{"tipo": "pagar", "id": lanc, "campos": map[string]any{}}))
		r := x.admin.do("POST", "/v1/aprovacoes-mcp/"+id+"/aprovar", map[string]any{})
		expect(t, r, 200)
		return r.M()
	}
	if m := pelo(grande); m["estado"] != "falhou" || !strings.Contains(fmt.Sprint(m["erro_execucao"]), "Pagamentos no dia") {
		t.Fatalf("MCP acima do livre: %v", m)
	}
	saldo("MCP recusado", 0)
	if m := pelo(menor); m["estado"] != "aprovada" {
		t.Fatalf("MCP dentro do livre: %v", m)
	}
	saldo("MCP", 4000)

	// voltando a compat: não barra nem consome, mas o estorno ainda devolve
	x.modo(t, `{"financeiro":"compat"}`)
	expect(t, x.a.c.do("POST", "/v1/financeiro/contas-a-pagar/"+grande+"/baixas", map[string]any{}), 200)
	saldo("compat depois de ativo", 4000)
	expect(t, x.a.c.do("POST", "/v1/financeiro/contas-a-pagar/"+menor+"/cancelar-confirmacao", map[string]any{}), 200)
	saldo("estorno em compat", 0)
}

var perms56Compra = []string{"estoque.compras.ver", "estoque.compras.criar", "estoque.compras.editar", "estoque.compras.excluir", "estoque.auxiliares.ver",
	"itens.produtos.ver", "cadastros.fornecedores.ver"}

// Sequências aleatórias de criar, trocar a situação, editar o valor e excluir compras, por duas pessoas e pelo dono (um mexe na compra do
// outro), conferidas passo a passo contra o modelo; no fim, gravações simultâneas.
func TestAcessoLimites56ComprasAleatorio(t *testing.T) {
	x := montar56(t, "Tetos Compra Aleatorio", perms56Compra)
	al := montarAlcada(t, x.admin)
	x.teto(t, x.a.id, comprMes56, 60, 100)
	x.teto(t, x.b.id, comprMes56, 50, 90)
	x.modo(t, `{"compras":"ativo"}`)
	rel := fixarRelogio56(t, 2026, 3, 10, 9, 0)
	o := &oraculo56{limites: map[string][2]int{x.a.id: {60, 100}, x.b.id: {50, 90}}, docs: map[string]doc56{}, periodo: rel.mes}
	type compra struct {
		valor   int
		lancada bool
	}
	compras := map[string]compra{}
	ids := []string{}
	corpo := func(c compra) map[string]any {
		sit := al.emAberto
		if c.lancada {
			sit = al.confirm
		}
		return map[string]any{"fornecedor_id": al.forn, "data_emissao": "2026-11-12", "situacao_id": sit,
			"itens": []map[string]any{{"item_id": al.prod, "quantidade": fmt.Sprint(c.valor), "custo_unit": "1,00"}}}
	}
	conta := func(c compra) int {
		if c.lancada {
			return c.valor
		}
		return 0
	}
	// decidir aplica ao modelo a gravação que leva a compra de antes a depois
	decidir := func(id, u string, antes, depois int, codigo bool) int {
		if depois > antes {
			return o.subir(id, u, depois, codigo)
		}
		o.descer(id, depois)
		return 0
	}
	pessoas := []pessoa56{x.a, x.a, x.b, x.b, x.dono}
	rng := rand.New(rand.NewSource(560))
	for i := range 90 {
		if rng.Intn(6) == 0 {
			rel.agora = rel.agora.AddDate(0, 0, 5+rng.Intn(25))
		}
		u := pessoas[rng.Intn(len(pessoas))]
		codigo := rng.Intn(3) == 0 && u.id != x.dono.id
		passo := fmt.Sprintf("passo %d", i)
		op := rng.Intn(10)
		if len(ids) == 0 {
			op = 0
		}
		switch {
		case op < 3:
			c := compra{valor: 10 + rng.Intn(30), lancada: rng.Intn(3) > 0}
			st := decidir("nova", u.id, 0, conta(c), codigo)
			r := u.c.do("POST", "/v1/compras-produtos", comGerente56(corpo(c), codigo))
			esperado56(t, r, st, 201, passo+" criar")
			if st == 0 {
				id := r.M()["id"].(string)
				if d, ok := o.docs["nova"]; ok {
					o.docs[id] = d
					delete(o.docs, "nova")
				}
				compras[id], ids = c, append(ids, id)
			}
		case op < 6:
			id := ids[rng.Intn(len(ids))]
			antes := compras[id]
			depois := antes
			depois.lancada = !antes.lancada
			sit := corpo(depois)["situacao_id"]
			st := decidir(id, u.id, conta(antes), conta(depois), codigo)
			r := u.c.do("PUT", "/v1/compras-produtos/"+id+"/situacao", comGerente56(map[string]any{"situacao_id": sit}, codigo))
			esperado56(t, r, st, 200, passo+" situação")
			if st == 0 {
				compras[id] = depois
			}
		case op < 9:
			id := ids[rng.Intn(len(ids))]
			antes := compras[id]
			depois := antes
			depois.valor = 10 + rng.Intn(30)
			if rng.Intn(4) == 0 {
				depois.valor = antes.valor // salvar sem mudar o valor não mexe em nada
			}
			st := decidir(id, u.id, conta(antes), conta(depois), codigo)
			r := u.c.do("PUT", "/v1/compras-produtos/"+id, comGerente56(corpo(depois), codigo))
			esperado56(t, r, st, 200, passo+" editar")
			if st == 0 {
				compras[id] = depois
			}
		default:
			n := rng.Intn(len(ids))
			id := ids[n]
			expect(t, u.c.do("POST", "/v1/compras-produtos/excluir", map[string]any{"ids": []string{id}}), 200)
			o.descer(id, 0)
			delete(compras, id)
			ids = append(ids[:n], ids[n+1:]...)
		}
		conferir56(t, x, o, comprMes56, passo)
	}
	if len(ids) > 0 {
		expect(t, x.admin.do("POST", "/v1/compras-produtos/excluir", map[string]any{"ids": ids}), 200)
		for _, id := range ids {
			o.descer(id, 0)
		}
	}
	conferir56(t, x, o, comprMes56, "tudo excluído")

	// simultâneas: 8 compras de R$ 30 da mesma pessoa; só as 2 que cabem no livre passam
	respostas := make(chan resp, 8)
	for range 8 {
		go func() {
			respostas <- x.a.c.do("POST", "/v1/compras-produtos", corpo(compra{valor: 30, lancada: true}))
		}()
	}
	passaram := 0
	for range 8 {
		r := <-respostas
		switch r.Status {
		case 201:
			passaram++
		case 422:
		default:
			t.Errorf("compra simultânea: %d %s", r.Status, r.Body)
		}
	}
	if passaram != 2 || x.consumido(t, x.a.id, comprMes56) != 6000 {
		t.Fatalf("simultâneas: passaram %d, saldo %d", passaram, x.consumido(t, x.a.id, comprMes56))
	}
}

// O recebimento de uma compra em aberto a faz valer no teto de quem a comprou (e não de quem recebeu); o estorno devolve.
func TestAcessoLimites56ComprasRecebimento(t *testing.T) {
	x := montar56(t, "Tetos Compra Recebe", perms56Compra)
	al := montarAlcada(t, x.admin)
	x.teto(t, x.a.id, comprMes56, 500, 800)
	x.modo(t, `{"compras":"ativo"}`)
	r := x.a.c.do("POST", "/v1/compras-produtos", al.compra(al.emAberto, "20")) // R$ 200, sem lançar
	expect(t, r, 201)
	id := r.M()["id"].(string)
	saldo := func(passo string, a, b int) {
		t.Helper()
		if ga, gb := x.consumido(t, x.a.id, comprMes56), x.consumido(t, x.b.id, comprMes56); ga != a || gb != b {
			t.Fatalf("%s: saldos %d e %d, esperava %d e %d", passo, ga, gb, a, b)
		}
	}
	saldo("compra em aberto", 0, 0)
	r = x.b.c.do("POST", "/v1/compras-produtos/"+id+"/recebimentos", map[string]any{"restante": true})
	expect(t, r, 201)
	saldo("recebida por outra pessoa", 20000, 0)
	var rec string
	if err := x.h.db.Sys.QueryRow(context.Background(), `SELECT id::text FROM compra_recebimentos WHERE compra_id = $1`, id).Scan(&rec); err != nil {
		t.Fatal(err)
	}
	expect(t, x.b.c.do("POST", "/v1/compras-produtos/"+id+"/recebimentos/"+rec+"/estornar", nil), 200)
	saldo("recebimento estornado", 0, 0)
}

// Os limites de IA passam a ser gravados pelo editor, com as mesmas travas dos outros.
func TestAcessoLimites56IA(t *testing.T) {
	x := novoP22(t, "Tetos IA")
	c, uid := x.pessoa(t, "Ia56", []string{"ia.usar", "config.grupos"})
	_, outra := x.pessoa(t, "Outra56", []string{"ia.usar"})
	expect(t, limites8(x.admin, "usuario", uid, linha8("ia.gasto_dia", "valor", "300000", "300000"), linha8("ia.proposta_valor_max", "valor", "100", "200")), 200)
	expect(t, limites8(x.admin, "empresa", "", linha8("ia.gasto_mes", "teto", "", "900000")), 200)
	expect(t, limites8(x.admin, "usuario", uid, linha8("ia.gasto_dia", "valor", "1", "2")), 422)
	// quem tem limite não dá a outra pessoa mais do que o seu
	r := limites8(c, "usuario", outra, linha8("ia.gasto_dia", "valor", "400000", ""))
	expect(t, r, 403)
	if !strings.Contains(string(r.Body), "US$ 0,30") {
		t.Fatalf("a recusa deveria falar em dólares: %s", r.Body)
	}
	expect(t, limites8(c, "usuario", outra, linha8("ia.gasto_dia", "valor", "200000", "200000")), 200) // um valor só, como a tela manda
	x.modo(t, `{"ia":"ativo"}`)
	r = c.do("GET", "/v1/eu/ia/uso", nil)
	expect(t, r, 200)
	if r.M()["teto_dia"] != float64(300_000) || r.M()["teto_mes"] != float64(900_000) {
		t.Fatalf("teto em vigor: %s", r.Body)
	}
}

// A virada do mês (revisão do limites-56): aumentar uma compra de um mês anterior conta no mês em que se aumenta, e diminuir não abre
// espaço em outro mês.
func TestAcessoLimites56ViradaDoMes(t *testing.T) {
	x := montar56(t, "Tetos Virada Mes", perms56Compra)
	al := montarAlcada(t, x.admin)
	x.teto(t, x.a.id, comprMes56, 100, 100)
	x.modo(t, `{"compras":"ativo"}`)
	rel := fixarRelogio56(t, 2026, 11, 30, 23, 30)
	corpo := func(v int) map[string]any {
		return map[string]any{"fornecedor_id": al.forn, "data_emissao": "2026-11-12", "situacao_id": al.confirm,
			"itens": []map[string]any{{"item_id": al.prod, "quantidade": fmt.Sprint(v), "custo_unit": "1,00"}}}
	}
	criar := func(v int) string {
		t.Helper()
		r := x.a.c.do("POST", "/v1/compras-produtos", corpo(v))
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	editar := func(id string, v, status int) {
		t.Helper()
		esperado56(t, x.a.c.do("PUT", "/v1/compras-produtos/"+id, corpo(v)), status, 200, fmt.Sprintf("editar para %d", v))
	}
	excluir := func(id string) {
		t.Helper()
		expect(t, x.a.c.do("POST", "/v1/compras-produtos/excluir", map[string]any{"ids": []string{id}}), 200)
	}
	saldos := func(passo string, novembro, dezembro int) {
		t.Helper()
		quer := map[string][2]int{}
		if novembro > 0 {
			quer[x.a.id+"|2026-11-01"] = [2]int{novembro * 100, 0}
		}
		if dezembro > 0 {
			quer[x.a.id+"|2026-12-01"] = [2]int{dezembro * 100, 0}
		}
		if banco := saldos56(t, x, comprMes56); !maps.Equal(banco, quer) {
			t.Fatalf("%s: o banco guarda %v, esperava %v", passo, banco, quer)
		}
	}

	antiga := criar(1) // 30/11 às 23h30 de Brasília (já 01/12 em UTC)
	saldos("compra de novembro", 1, 0)
	rel.agora = rel.agora.Add(time.Hour)
	cheia := criar(100)
	saldos("dezembro cheio", 1, 100)
	editar(antiga, 100, 409) // o aumento é de dezembro, que já está no teto
	saldos("aumento recusado", 1, 100)
	excluir(cheia)
	editar(antiga, 60, 0)
	saldos("só o aumento conta em dezembro", 1, 59)
	editar(antiga, 30, 0)
	saldos("a redução sai de dezembro primeiro", 1, 29)
	editar(antiga, 1, 0)
	saldos("volta ao que era", 1, 0)
	editar(antiga, 100, 0)
	saldos("aumentar de novo conta de novo", 1, 99)
	excluir(antiga)
	saldos("excluída", 0, 0)

	rel.agora = time.Date(2026, 11, 10, 9, 0, 0, 0, br.Fuso)
	grande := criar(80)
	rel.agora = time.Date(2026, 12, 2, 9, 0, 0, 0, br.Fuso)
	editar(grande, 10, 0) // o que sai de novembro não vira espaço em dezembro
	saldos("redução de compra antiga", 10, 0)
	criar(100)
	editar(grande, 11, 409)
	saldos("dezembro continua com o limite dele", 10, 100)
}

// A virada do dia (horário de Brasília) nos pagamentos: o estorno de ontem não abre espaço hoje.
func TestAcessoLimites56ViradaDoDia(t *testing.T) {
	x := montar56(t, "Tetos Virada Dia", perms56Fin)
	fin := montarFin(t, x.admin)
	x.teto(t, x.a.id, pagDia56, 60, 60)
	x.modo(t, `{"financeiro":"ativo"}`)
	rel := fixarRelogio56(t, 2026, 3, 10, 23, 59) // já 11/03 em UTC
	lanc := x.conta(t, fin, "1000,00", nil)
	paga := func(v string, status int) {
		t.Helper()
		esperado56(t, x.a.c.do("POST", "/v1/financeiro/contas-a-pagar/"+lanc+"/baixas", map[string]any{"valor": v}), status, 200, "pagar "+v)
	}
	paga("60", 0)
	ontem := x.ultimaBaixa(t, lanc)
	paga("1", 409)
	rel.agora = rel.agora.Add(2 * time.Minute)
	paga("60", 0)
	expect(t, x.admin.do("POST", "/v1/financeiro/contas-a-pagar/"+lanc+"/cancelar-confirmacao", map[string]any{"baixa_id": ontem}), 200)
	paga("1", 409)
	if banco := saldos56(t, x, pagDia56); !maps.Equal(banco, map[string][2]int{x.a.id + "|2026-03-11": {6000, 0}}) {
		t.Fatalf("saldos: %v", banco)
	}
}

// Todo caminho que pede o código de gerente tem como recebê-lo e, com Idempotency-Key, a repetição de quem perdeu a resposta (a tela
// reenvia primeiro sem o código) devolve a original em vez de pagar de novo.
func TestAcessoLimites56CodigoERepeticao(t *testing.T) {
	x := montar56(t, "Tetos Outros Caminhos", append(append([]string{}, perms56Fin...), "financeiro.cheques.ver", "financeiro.cheques.editar",
		"vendas.devolucoes.ver", "vendas.devolucoes.criar", "vendas.vendas.ver", "cadastros.clientes.ver", "estoque.compras.ver", "estoque.compras.criar",
		"estoque.auxiliares.ver", "itens.produtos.ver", "cadastros.fornecedores.ver"))
	al := montarAlcada(t, x.admin)
	fin := al.fin
	v := montarVendas(t, x.admin)
	venda := vendaArroz(t, x.admin, v, "2", nil)["id"].(string)
	r := x.admin.do("POST", "/v1/financeiro/creditos-cliente", map[string]any{"cliente_id": v.cliente, "valor": "50,00", "data": br.Hoje(), "conta_bancaria_id": fin.conta, "forma_pagamento_id": fin.din})
	expect(t, r, 201)
	credito := r.M()["id"].(string)
	pix := formasPorTipo(t, x.admin)["pix"]
	expect(t, x.admin.do("PUT", "/v1/financeiro/formas-pagamento/"+pix, map[string]any{"nome": "Pix", "tipo": "pix", "confirmacao_automatica": "sempre"}), 200)
	x.teto(t, x.a.id, pagDia56, 0, 100000) // todo pagamento pede o código
	x.modo(t, `{"financeiro":"ativo"}`)

	efeitos := func() int {
		t.Helper()
		return contar8(t, x.h, `SELECT (SELECT count(*) FROM lancamento_baixas WHERE tenant_id = $1) + (SELECT count(*) FROM devolucoes WHERE tenant_id = $1)
			+ (SELECT count(*) FROM compras WHERE tenant_id = $1)`, x.tenant)
	}
	repete := func(nome, rota string, ok int, corpo map[string]any) {
		t.Helper()
		sem := x.a.c.doChave("POST", rota, nome+"-1", corpo)
		esperado56(t, sem, 422, ok, nome+" sem código")
		com := maps.Clone(corpo)
		com[codigoCampo] = codigo56
		feito := x.a.c.doChave("POST", rota, nome+"-2", com)
		expect(t, feito, ok)
		antes := efeitos()
		for _, reenvio := range []map[string]any{corpo, com} {
			r := x.a.c.doChave("POST", rota, nome+"-2", reenvio)
			if r.Status != ok || r.Header.Get("Idempotent-Replayed") != "true" || efeitos() != antes {
				t.Fatalf("%s: a repetição gravou de novo ou falhou: %d %s (%d efeitos, eram %d)", nome, r.Status, r.Body, efeitos(), antes)
			}
		}
	}

	lanc := x.conta(t, fin, "100,00", nil)
	repete("baixa", "/v1/financeiro/contas-a-pagar/"+lanc+"/baixas", 200, map[string]any{"valor": "10,00"})
	repete("lote", "/v1/financeiro/contas-a-pagar/baixar-lote", 200, map[string]any{"ids": []string{lanc}})
	repete("conta-paga", "/v1/financeiro/contas-a-pagar", 201, fin.pagar(map[string]any{"valor": "12,00", "forma_pagamento_id": fin.din, "pago": true, "data_pagamento": br.Hoje()}))
	repete("adiantamento", "/v1/financeiro/adiantamentos", 201, map[string]any{"fornecedor_id": al.forn, "valor": "15,00", "conta_bancaria_id": fin.conta2, "forma_pagamento_id": fin.din})
	repete("devolver-credito", "/v1/financeiro/creditos-cliente/"+credito+"/devolver", 200, map[string]any{"valor": "10,00"})
	repete("devolucao-venda", "/v1/devolucoes", 201, map[string]any{"pedido_id": venda, "tipo": "devolucao", "destino": "estorno", "itens": []map[string]any{{"ordem": 1, "quantidade": "1"}}})
	compra := al.compra(al.confirm, "3")
	compra["forma_pagamento"] = "avista"
	compra["parcelas"] = []map[string]any{{"vencimento": "2026-11-12", "valor": "30,00", "forma": "pix"}}
	repete("compra-paga", "/v1/compras-produtos", 201, compra)

	// sem repetição possível (o documento só aceita uma vez): o campo basta
	libera := func(nome, rota string, corpo map[string]any) {
		t.Helper()
		esperado56(t, x.a.c.do("POST", rota, corpo), 422, 200, nome+" sem código")
		corpo[codigoCampo] = codigo56
		expect(t, x.a.c.do("POST", rota, corpo), 200)
	}
	r = x.admin.do("POST", "/v1/financeiro/contas-a-receber", fin.receber(map[string]any{"pessoa_id": v.cliente, "valor": "40,00", "vencimento": diaRelogio(30)}))
	expect(t, r, 201)
	r = x.admin.do("POST", "/v1/financeiro/cheques", map[string]any{"cliente_id": v.cliente, "numero": "000561", "banco": "341", "agencia": "0712", "conta": "45678-9",
		"emitente": "Mercado Serra", "valor": "40,00", "bom_para": diaRelogio(30), "lancamento_id": r.M()["id"]})
	expect(t, r, 201)
	libera("repasse de cheque", "/v1/financeiro/cheques/"+r.M()["id"].(string)+"/repassar", map[string]any{"lancamento_id": x.conta(t, fin, "100,00", nil)})

	naConta := map[string]any{"conta_bancaria_id": fin.conta2}
	conciliada := x.conta(t, fin, "41,00", naConta)
	g1, g2 := x.conta(t, fin, "11,00", naConta), x.conta(t, fin, "12,00", naConta)
	// a proposta do lote: vence no dia da linha do extrato (longe disso não há proposta)
	x.conta(t, fin, "33,00", map[string]any{"conta_bancaria_id": fin.conta2, "vencimento": br.Hoje()})
	hoje := br.HojeData().Format("20060102")
	extrato, _ := importarOFX(t, x.admin, fin.conta2, lancOFX{hoje, "-41.00", "T1", "Fornecedor"}, lancOFX{hoje, "-27.00", "T2", "Tarifa"},
		lancOFX{hoje, "-23.00", "T3", "Varios"}, lancOFX{hoje, "-33.00", "T4", "Fornecedor"})
	linhas := linhasDe(t, x.admin, extrato)
	base := "/v1/financeiro/extratos/" + extrato + "/linhas/"
	libera("conciliar", base+linhas["T1"].ID+"/conciliar", map[string]any{"lancamento_id": conciliada})
	libera("criar da linha", base+linhas["T2"].ID+"/criar-lancamento", map[string]any{"plano_conta_id": fin.despesa, "forma_pagamento_id": fin.din})
	libera("dividir", base+linhas["T3"].ID+"/agrupar", map[string]any{"itens": []map[string]any{{"lancamento_id": g1}, {"lancamento_id": g2}}})

	lote := func(corpo map[string]any) (string, bool) {
		t.Helper()
		var res struct {
			Modo  string `json:"modo"`
			Itens []struct {
				PedeCodigo bool `json:"pede_codigo_gerente"`
			} `json:"itens"`
		}
		r := x.a.c.do("POST", "/v1/financeiro/extratos/"+extrato+"/lote", corpo)
		expect(t, r, 200)
		r.JSON(&res)
		return res.Modo, len(res.Itens) == 1 && res.Itens[0].PedeCodigo
	}
	if modo, pede := lote(map[string]any{"linha_ids": []string{linhas["T4"].ID}}); modo != "revertido" || !pede {
		t.Fatalf("lote sem código: %s, pede=%v", modo, pede)
	}
	if modo, pede := lote(map[string]any{"linha_ids": []string{linhas["T4"].ID}, codigoCampo: codigo56}); modo != "aplicado" || pede {
		t.Fatalf("lote com código: %s, pede=%v", modo, pede)
	}
}

// Sem «baixar», o código de gerente nem é conferido: conciliar, agrupar e criar pela linha respondem 403 com qualquer código.
func TestAcessoLimites56SemBaixarNaoTestaCodigo(t *testing.T) {
	semBaixar := slices.DeleteFunc(slices.Clone(perms56Fin), func(p string) bool { return p == "financeiro.baixar" })
	x := montar56(t, "Tetos Sem Baixar", semBaixar)
	fin := montarFin(t, x.admin)
	x.modo(t, `{"financeiro":"ativo"}`)
	naConta := map[string]any{"conta_bancaria_id": fin.conta2}
	a, b := x.conta(t, fin, "11,00", naConta), x.conta(t, fin, "12,00", naConta)
	hoje := br.HojeData().Format("20060102")
	extrato, _ := importarOFX(t, x.admin, fin.conta2, lancOFX{hoje, "-23.00", "T1", "Varios"})
	base := "/v1/financeiro/extratos/" + extrato + "/linhas/" + linhasDe(t, x.admin, extrato)["T1"].ID
	for rota, corpo := range map[string]map[string]any{
		"/conciliar":        {"lancamento_id": a},
		"/agrupar":          {"itens": []map[string]any{{"lancamento_id": a}, {"lancamento_id": b}}},
		"/criar-lancamento": {"plano_conta_id": fin.despesa, "forma_pagamento_id": fin.din},
	} {
		corpo[codigoCampo] = "0000"
		expect(t, x.a.c.do("POST", base+rota, corpo), 403)
		// quem pode baixar tem o código conferido
		if r := x.admin.do("POST", base+rota, corpo); r.Status != 422 || camposDe(t, r)[codigoCampo] == "" {
			t.Fatalf("%s com código errado: %d %s", rota, r.Status, r.Body)
		}
	}
	// a conta criada em aberto não paga nada: o código não entra na conta
	expect(t, x.a.c.do("POST", "/v1/financeiro/contas-a-pagar", fin.pagar(map[string]any{"valor": "13,00", codigoCampo: "0000"})), 201)
}

// Compra gravada antes de o teto valer não tem registro: aumentá-la cobra só o aumento, e diminuir devolve o que foi cobrado.
func TestAcessoLimites56CompraSemRegistro(t *testing.T) {
	x := montar56(t, "Tetos Compra Antiga", perms56Compra)
	al := montarAlcada(t, x.admin)
	criar := func() string {
		t.Helper()
		r := x.a.c.do("POST", "/v1/compras-produtos", al.compra(al.confirm, "10"))
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	antiga, outra := criar(), criar() // R$ 100 cada, em compat
	x.teto(t, x.a.id, comprMes56, 30, 30)
	x.modo(t, `{"compras":"ativo"}`)
	edita := func(u pessoa56, id string, qtd, status int) {
		t.Helper()
		esperado56(t, u.c.do("PUT", "/v1/compras-produtos/"+id, al.compra(al.confirm, fmt.Sprint(qtd))), status, 200, fmt.Sprintf("editar para %d", qtd))
	}
	saldo := func(passo string, a, b int) {
		t.Helper()
		if ga, gb := x.consumido(t, x.a.id, comprMes56), x.consumido(t, x.b.id, comprMes56); ga != a || gb != b {
			t.Fatalf("%s: saldos %d e %d, esperava %d e %d", passo, ga, gb, a, b)
		}
	}
	saldo("antes", 0, 0)
	edita(x.a, antiga, 12, 0)
	saldo("só o aumento", 2000, 0)
	edita(x.a, antiga, 14, 409)
	edita(x.a, antiga, 13, 0)
	saldo("o aumento seguinte soma só a diferença", 3000, 0)
	edita(x.a, antiga, 11, 0)
	saldo("diminuir devolve", 1000, 0)
	edita(x.a, antiga, 5, 0)
	saldo("abaixo do que já valia", 0, 0)
	edita(x.a, antiga, 7, 0)
	saldo("volta a subir", 2000, 0)
	expect(t, x.admin.do("POST", "/v1/compras-produtos/excluir", map[string]any{"ids": []string{antiga}}), 200)
	saldo("excluída", 0, 0)
	edita(x.b, outra, 12, 0)
	saldo("outra pessoa aumenta a compra sem registro", 0, 2000)
	edita(x.a, outra, 13, 0)
	saldo("quem aumenta assume o que estava registrado", 3000, 0)
}

// As ferramentas de adiantamento, devolução de crédito e devolução de venda aceitam idempotency_key, como as outras que mexem em
// dinheiro: a repetição aprovada de novo devolve a original.
func TestAcessoLimites56MCPChaveDeIdempotencia(t *testing.T) {
	x := montar56(t, "Tetos MCP Chave", perms56Fin)
	al := montarAlcada(t, x.admin)
	fin := al.fin
	v := montarVendas(t, x.admin)
	venda := vendaArroz(t, x.admin, v, "2", nil)["id"].(string)
	r := x.admin.do("POST", "/v1/financeiro/creditos-cliente", map[string]any{"cliente_id": v.cliente, "valor": "50,00", "data": br.Hoje(), "conta_bancaria_id": fin.conta, "forma_pagamento_id": fin.din})
	expect(t, r, 201)
	credito := r.M()["id"].(string)
	regrasMCP(t, x.admin, true, map[string]string{"financeiro": "pedir", "vendas_compras": "pedir"})
	ag, _ := novoAgente(t, x.h, x.admin, "Agente56Chave")
	efeitos := func() int {
		t.Helper()
		return contar8(t, x.h, `SELECT (SELECT count(*) FROM lancamento_baixas WHERE tenant_id = $1) + (SELECT count(*) FROM devolucoes WHERE tenant_id = $1)
			+ (SELECT count(*) FROM lancamentos WHERE tenant_id = $1)`, x.tenant)
	}
	for nome, args := range map[string]map[string]any{
		"registrar_adiantamento_fornecedor": {"campos": map[string]any{"fornecedor_id": al.forn, "valor": "15,00", "conta_bancaria_id": fin.conta2, "forma_pagamento_id": fin.din}},
		"devolver_adiantamento_cliente":     {"credito_id": credito, "campos": map[string]any{"valor": "10,00"}},
		"registrar_devolucao":               {"pedido_id": venda, "tipo": "devolucao", "destino": "estorno", "itens": []map[string]any{{"ordem": 1, "quantidade": "1"}}},
	} {
		args["idempotency_key"] = "mcp56-" + nome
		aprova := func() string {
			t.Helper()
			return aprovarPedidoMCP(t, x.admin, pendenteDe(t, ag.chama(nome, args)))
		}
		antes := efeitos()
		primeira := aprova()
		feito := efeitos()
		if feito == antes {
			t.Fatalf("%s: nada foi gravado: %s", nome, primeira)
		}
		// dentro de 24 horas a repetição devolve o pedido já aprovado; depois disso é um pedido novo, e a chave repete a resposta na execução
		res := ag.chama(nome, args)
		m, ok := res.StructuredContent.(map[string]any)
		if !ok || m["estado"] != "aprovada" || m["aguardando_aprovacao"] != false || efeitos() != feito {
			t.Fatalf("%s: a repetição não devolveu o pedido aprovado: %s", nome, textoMCP(res))
		}
		if _, err := x.h.db.Sys.Exec(context.Background(), `UPDATE mcp_aprovacoes SET decidida_em = now() - interval '25 hours' WHERE id = $1`, m["pedido_id"]); err != nil {
			t.Fatal(err)
		}
		if segunda := aprova(); efeitos() != feito || segunda != primeira {
			t.Fatalf("%s: a repetição gravou de novo ou mudou a resposta (%d efeitos, eram %d)\n%s\n%s", nome, efeitos(), feito, primeira, segunda)
		}
	}
}
