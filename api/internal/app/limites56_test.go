package app_test

// limites-56: os tetos acumulados de pagamento no dia (financeiro.pagamentos_dia_valor) e de compra no mês (compras.mensal_valor), e os
// limites de IA que o editor passa a gravar (PERM-12, PERM-36/39).

import (
	"context"
	"fmt"
	"math/rand"
	"strings"
	"testing"
	"time"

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

// oraculo56 é o modelo independente: cada documento guarda de quem é, quanto consome e quanto disso o gerente liberou. O saldo da
// pessoa é a soma dos documentos dela; passa livre o que, sem o já liberado, cabe no livre; acima do teto nada passa.
type oraculo56 struct {
	limites map[string][2]int // usuário → livre, teto (sem entrada = sem limite)
	docs    map[string]doc56
}

type doc56 struct {
	dono            string
	valor, liberado int
}

func (o *oraculo56) saldo(u string) (soma, liberado int) {
	for _, d := range o.docs {
		if d.dono == u {
			soma, liberado = soma+d.valor, liberado+d.liberado
		}
	}
	return soma, liberado
}

// subir diz o que acontece quando u faz o documento id valer v: 0 (passa), 422 (pede o código) ou 409 (teto). Só muda o modelo se passar.
func (o *oraculo56) subir(id, u string, v int, codigo bool) int {
	d := o.docs[id]
	if d.dono != u {
		d = doc56{dono: u}
	}
	soma, liberado := o.saldo(u)
	total := soma - d.valor + v
	if l, ok := o.limites[u]; ok {
		if total > l[1] {
			return 409
		}
		if exigido := total - liberado; exigido > l[0] {
			if !codigo {
				return 422
			}
			d.liberado += min(v-d.valor, exigido-l[0])
		}
	}
	d.valor = v
	o.docs[id] = d
	return 0
}

// descer devolve a quem tinha o que o documento deixou de valer.
func (o *oraculo56) descer(id string, v int) {
	d, ok := o.docs[id]
	if !ok || d.valor <= v {
		return
	}
	d.liberado = max(0, d.liberado-(d.valor-v))
	d.valor = v
	o.docs[id] = d
}

func conferir56(t *testing.T, x cenario56, o *oraculo56, chave, passo string) {
	t.Helper()
	for _, u := range []string{x.a.id, x.b.id, x.dono.id} {
		soma, liberado := o.saldo(u)
		if got := x.consumido(t, u, chave); got != soma*100 {
			t.Fatalf("%s: saldo de %s é %d centavos, o modelo diz %d", passo, u, got, soma*100)
		}
		if got := contar8(t, x.h, `SELECT coalesce(sum(aprovado_extra)*100, 0)::int FROM limite_consumos WHERE tenant_id = $1 AND usuario_id = $2 AND chave = $3`, x.tenant, u, chave); got != liberado*100 {
			t.Fatalf("%s: liberado de %s é %d centavos, o modelo diz %d", passo, u, got, liberado*100)
		}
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
	o := &oraculo56{limites: map[string][2]int{x.a.id: {60, 100}, x.b.id: {50, 90}}, docs: map[string]doc56{}}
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

	// conciliação: não tem campo de código, então acima do livre ela é recusada; desfazer devolve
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
		m["forma_pagamento"] = "parcelado"
		m["parcelas"] = []map[string]any{{"vencimento": "2026-11-01", "valor": fmt.Sprintf("%d,00", qtd*10), "forma": "pix"}}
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
	o := &oraculo56{limites: map[string][2]int{x.a.id: {60, 100}, x.b.id: {50, 90}}, docs: map[string]doc56{}}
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
	expect(t, limites8(c, "usuario", outra, linha8("ia.gasto_dia", "valor", "200000", "")), 200)
	x.modo(t, `{"ia":"ativo"}`)
	r = c.do("GET", "/v1/eu/ia/uso", nil)
	expect(t, r, 200)
	if r.M()["teto_dia"] != float64(300_000) || r.M()["teto_mes"] != float64(900_000) {
		t.Fatalf("teto em vigor: %s", r.Body)
	}
}
