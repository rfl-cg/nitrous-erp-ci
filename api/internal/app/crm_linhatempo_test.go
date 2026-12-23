package app_test

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// CRM-G01: a linha do tempo única do cliente. Leitura pura: junta os fatos dos módulos, cada um sob a permissão da tela de origem.

type ltItem struct {
	ID     string
	Tipo   string
	Evento string
	Titulo string
	Quando time.Time
	Link   string
}

type ltPagina struct {
	Itens    []ltItem
	Cursor   string
	Tipos    []string
	Detalhes map[string]string
}

func linhaTempo(t *testing.T, c *client, cliente, query string, status int) ltPagina {
	t.Helper()
	r := c.do("GET", "/v1/clientes/"+cliente+"/linha-do-tempo"+query, nil)
	expect(t, r, status)
	var p ltPagina
	p.Detalhes = map[string]string{}
	if status != 200 {
		return p
	}
	m := r.M()
	for _, i := range m["itens"].([]any) {
		x := i.(map[string]any)
		q, err := time.Parse(time.RFC3339Nano, x["quando"].(string))
		if err != nil {
			t.Fatal(err)
		}
		p.Itens = append(p.Itens, ltItem{ID: x["id"].(string), Tipo: x["tipo"].(string), Evento: x["evento"].(string), Titulo: x["titulo"].(string), Quando: q, Link: x["link"].(string)})
		p.Detalhes[x["id"].(string)] = x["detalhe"].(string)
	}
	p.Cursor, _ = m["proximo_cursor"].(string)
	for _, d := range m["tipos_disponiveis"].([]any) {
		p.Tipos = append(p.Tipos, d.(map[string]any)["chave"].(string))
	}
	return p
}

func (p ltPagina) tem(tipo, evento string) bool {
	for _, i := range p.Itens {
		if i.Tipo == tipo && (evento == "" || i.Evento == evento) {
			return true
		}
	}
	return false
}

func (p ltPagina) so(t *testing.T, quem string, tipos ...string) {
	t.Helper()
	ok := map[string]bool{}
	for _, x := range tipos {
		ok[x] = true
	}
	for _, i := range p.Itens {
		if !ok[i.Tipo] {
			t.Fatalf("%s viu um item de %q que não podia: %+v", quem, i.Tipo, i)
		}
	}
}

// titulo cria um título a receber em aberto da loja A.
func (c cenarioRotas) titulo(t *testing.T, h *harness, cliente string, numero, vencidoHa int) {
	t.Helper()
	if _, err := h.db.Sys.Exec(context.Background(), `INSERT INTO lancamentos(id,tenant_id,loja_id,numero,tipo,descricao,competencia,vencimento,valor,pessoa_id,plano_conta_id,forma_pagamento_id,conta_bancaria_id,situacao_id,origem)
		SELECT gen_random_uuid(), l.tenant_id, l.id, $3::int, 'receber', 'Duplicata ' || $3::text, (now() AT TIME ZONE 'America/Sao_Paulo')::date - $4::int - 10, (now() AT TIME ZONE 'America/Sao_Paulo')::date - $4::int, 100.50, $2,
		       (SELECT id FROM plano_contas WHERE tenant_id = l.tenant_id ORDER BY id LIMIT 1), (SELECT id FROM formas_pagamento WHERE tenant_id = l.tenant_id ORDER BY id LIMIT 1),
		       (SELECT id FROM contas_bancarias WHERE tenant_id = l.tenant_id ORDER BY id LIMIT 1),
		       (SELECT id FROM situacoes_financeiro WHERE tenant_id = l.tenant_id AND NOT quitado ORDER BY ordem LIMIT 1), 'manual'
		FROM lojas l WHERE l.id = $1`, c.x.lojaA, cliente, numero, vencidoHa); err != nil {
		t.Fatal(err)
	}
}

func TestLinhaTempoJuntaOsModulosEmOrdem(t *testing.T) {
	h := setup(t)
	c := novoCenarioRotas(t, h, "LT Junta")
	cli := c.clientes[0]
	ctx := context.Background()

	c.venda(t, h, cli, 9100, 5, "250.00")
	c.titulo(t, h, cli, 9101, 12)
	// oportunidade: criar, mover, perder (o vendedor é o dono)
	o := c.vend.do("POST", "/v1/crm-campo/oportunidades", map[string]any{"titulo": "Gôndola nova", "cliente_id": cli, "valor": "1500"})
	expect(t, o, 201)
	oid := o.M()["id"].(string)
	expect(t, c.vend.do("POST", "/v1/crm-campo/oportunidades/"+oid+"/mover", map[string]any{"etapa_id": etapaDe(t, c.vend, "Negociação")}), 200)
	expect(t, c.vend.do("POST", "/v1/crm-campo/oportunidades/"+oid+"/mover", map[string]any{"etapa_id": etapaDe(t, c.vend, "Perdido"), "perda_obs": "Foi para o concorrente"}), 200)
	// visita com check-in e check-out
	perto := aoNorte(pontoBase, 10)
	in := visitaIn(cli, &perto, 10, map[string]any{"resultado": "sem_pedido", "motivo_sem_pedido": "Preço", "nota": "Pediu desconto"})
	expect(t, c.vend.do("POST", "/v1/campo/visitas", in), 200)
	// retorno agendado (com o cliente) e execução concluída
	expect(t, c.x.admin.do("POST", "/v1/agenda/itens", map[string]any{"tipo": "retorno", "titulo": "Ligar sobre a gôndola", "inicio": time.Now().Add(48 * time.Hour).UTC().Format(time.RFC3339), "pessoa_id": cli}), 201)
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO crm_exec_campanhas(id, tenant_id, nome) SELECT gen_random_uuid(), tenant_id, 'Campanha LT' FROM lojas WHERE id = $1`, c.x.lojaA); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO crm_execucoes(id, tenant_id, campanha_id, pessoa_id, vendedor_id, status, concluida_em, ausentes)
		SELECT gen_random_uuid(), cp.tenant_id, cp.id, $2, $3, 'concluida', now(), 2 FROM crm_exec_campanhas cp WHERE cp.nome = 'Campanha LT' AND cp.tenant_id = (SELECT tenant_id FROM lojas WHERE id = $1)`, c.x.lojaA, cli, c.vendID); err != nil {
		t.Fatal(err)
	}
	// anotação no cadastro e mensagem na fila do WhatsApp
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO anotacoes(id, tenant_id, entidade, entidade_id, texto, ator_nome) SELECT gen_random_uuid(), tenant_id, 'pessoa', $2, 'Prefere entrega à tarde', 'Admin' FROM lojas WHERE id = $1`, c.x.lojaA, cli); err != nil {
		t.Fatal(err)
	}
	c.mensagem(t, h, cli, "5571988887777", "Olá, segue o boleto de novembro")

	p := linhaTempo(t, c.x.admin, cli, "", 200)
	for _, par := range [][2]string{{"vendas", "criado"}, {"financeiro", "emitido"}, {"financeiro", "vencido"}, {"oportunidades", "criada"}, {"oportunidades", "mover"}, {"oportunidades", "perdida"},
		{"visitas", "checkin"}, {"agenda", "agendado"}, {"execucao", "concluida"}, {"notas", "anotacao"}, {"mensagens", "enviada"}} {
		if !p.tem(par[0], par[1]) {
			t.Fatalf("faltou %s/%s na linha do tempo: %+v", par[0], par[1], p.Itens)
		}
	}
	// do mais recente para o mais antigo, com id único e link da origem
	vistos := map[string]bool{}
	for i, it := range p.Itens {
		if vistos[it.ID] {
			t.Fatalf("id repetido %s", it.ID)
		}
		vistos[it.ID] = true
		if i > 0 && it.Quando.After(p.Itens[i-1].Quando) {
			t.Fatalf("fora de ordem na posição %d: %v depois de %v", i, it.Quando, p.Itens[i-1].Quando)
		}
		if it.Tipo != "notas" && it.Link == "" {
			t.Fatalf("item sem link: %+v", it)
		}
	}
	if len(p.Tipos) != 9 {
		t.Fatalf("o administrador deveria ver os 9 tipos: %v", p.Tipos)
	}
	// filtro por tipo e por período
	f := linhaTempo(t, c.x.admin, cli, "?tipos=financeiro,visitas", 200)
	f.so(t, "filtro por tipo", "financeiro", "visitas")
	if len(f.Itens) < 3 {
		t.Fatalf("filtro por tipo: %+v", f.Itens)
	}
	if n := len(linhaTempo(t, c.x.admin, cli, "?de=2000-01-01&ate=2000-01-31", 200).Itens); n != 0 {
		t.Fatalf("período vazio trouxe %d itens", n)
	}
	if n := len(linhaTempo(t, c.x.admin, cli, "?de="+diaMais(-1)+"&ate="+diaMais(1), 200).Itens); n == 0 {
		t.Fatal("o período de hoje trouxe zero itens")
	}
	linhaTempo(t, c.x.admin, cli, "?tipos=inexistente", 422)
	linhaTempo(t, c.x.admin, cli, "?de=01/01/2026", 422)
	linhaTempo(t, c.x.admin, cli, "?cursor=lixo", 422)
	linhaTempo(t, c.x.admin, uuid.NewString(), "", 404)
}

// mensagem põe uma mensagem de WhatsApp na fila (canal falso) para o número dado e liga o celular ao cliente.
func (c cenarioRotas) mensagem(t *testing.T, h *harness, cliente, destino, texto string) {
	t.Helper()
	ctx := context.Background()
	if _, err := h.db.Sys.Exec(ctx, `UPDATE pessoas SET celular = '(71) 98888-7777' WHERE id = $1`, cliente); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO msg_canais(id, tenant_id, tipo, provedor, ativo, remetente) SELECT gen_random_uuid(), tenant_id, 'whatsapp', 'fake', true, '5571900000000' FROM lojas WHERE id = $1
		ON CONFLICT DO NOTHING`, c.x.lojaA); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO msg_outbox(id, tenant_id, canal_id, canal_tipo, tipo_mensagem, destino, texto, chave_idempotencia, estado, enviado_em)
		SELECT gen_random_uuid(), ch.tenant_id, ch.id, 'whatsapp', 'texto', $2, $3, gen_random_uuid()::text, 'enviada', now() FROM msg_canais ch WHERE ch.tenant_id = (SELECT tenant_id FROM lojas WHERE id = $1) AND ch.tipo = 'whatsapp'`,
		c.x.lojaA, destino, texto); err != nil {
		t.Fatal(err)
	}
}

func TestLinhaTempoCursorEstavelComMuitosEventos(t *testing.T) {
	h := setup(t)
	c := novoCenarioRotas(t, h, "LT Cursor")
	cli := c.clientes[0]
	ctx := context.Background()
	const nPed, nTit = 300, 150
	// 300 vendas em grupos de 5 com o MESMO horário (empate) e 150 títulos também em grupos
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO pedidos(id,tenant_id,loja_id,cliente_id,vendedor_id,etapa,numero_venda,situacao_venda_id,data_venda,total,total_produtos,token,created_at)
		SELECT gen_random_uuid(), l.tenant_id, l.id, $2, $3, 'venda', 20000 + g,
		       (SELECT id FROM situacoes_pedido WHERE tenant_id = l.tenant_id AND etapa = 'venda' ORDER BY id LIMIT 1),
		       (now() AT TIME ZONE 'America/Sao_Paulo')::date, 10, 10, gen_random_uuid()::text, date_trunc('minute', now()) - make_interval(mins => g / 5)
		FROM lojas l, generate_series(1, $4::int) g WHERE l.id = $1`, c.x.lojaA, cli, c.vendID, nPed); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO lancamentos(id,tenant_id,loja_id,numero,tipo,descricao,competencia,vencimento,valor,pessoa_id,plano_conta_id,forma_pagamento_id,conta_bancaria_id,situacao_id,origem,created_at)
		SELECT gen_random_uuid(), l.tenant_id, l.id, 30000 + g, 'receber', 'Duplicata', (now() AT TIME ZONE 'America/Sao_Paulo')::date - 40, (now() AT TIME ZONE 'America/Sao_Paulo')::date - 30, 50, $2,
		       (SELECT id FROM plano_contas WHERE tenant_id = l.tenant_id ORDER BY id LIMIT 1), (SELECT id FROM formas_pagamento WHERE tenant_id = l.tenant_id ORDER BY id LIMIT 1),
		       (SELECT id FROM contas_bancarias WHERE tenant_id = l.tenant_id ORDER BY id LIMIT 1),
		       (SELECT id FROM situacoes_financeiro WHERE tenant_id = l.tenant_id AND NOT quitado ORDER BY ordem LIMIT 1), 'manual', date_trunc('minute', now()) - make_interval(mins => g / 3)
		FROM lojas l, generate_series(1, $3::int) g WHERE l.id = $1`, c.x.lojaA, cli, nTit); err != nil {
		t.Fatal(err)
	}
	esperado := nPed + 2*nTit // vendas criadas + títulos emitidos + títulos vencidos

	percorre := func(query string, limite int) []ltItem {
		var todos []ltItem
		cursor := ""
		for pg := 0; pg < 200; pg++ {
			q := fmt.Sprintf("?limite=%d%s", limite, query)
			if cursor != "" {
				q += "&cursor=" + url.QueryEscape(cursor)
			}
			p := linhaTempo(t, c.x.admin, cli, q, 200)
			if len(p.Itens) > limite {
				t.Fatalf("a página passou do limite: %d", len(p.Itens))
			}
			todos = append(todos, p.Itens...)
			if p.Cursor == "" {
				return todos
			}
			if len(p.Itens) != limite {
				t.Fatalf("página incompleta com cursor: %d", len(p.Itens))
			}
			cursor = p.Cursor
		}
		t.Fatal("o cursor não terminou")
		return nil
	}
	confere := func(todos []ltItem, n int, nome string) {
		t.Helper()
		if len(todos) != n {
			t.Fatalf("%s: %d itens, esperava %d", nome, len(todos), n)
		}
		vistos := map[string]bool{}
		for i, it := range todos {
			if vistos[it.ID] {
				t.Fatalf("%s: item repetido entre páginas: %s", nome, it.ID)
			}
			vistos[it.ID] = true
			if i > 0 {
				a := todos[i-1]
				if it.Quando.After(a.Quando) || (it.Quando.Equal(a.Quando) && it.ID > a.ID) {
					t.Fatalf("%s: ordem quebrada na posição %d (%v %s depois de %v %s)", nome, i, it.Quando, it.ID, a.Quando, a.ID)
				}
			}
		}
	}
	// o mesmo conjunto, na mesma ordem, com páginas de tamanhos diferentes (inclusive 1: o pior caso para empates)
	grande := percorre("", 100)
	confere(grande, esperado, "limite 100")
	for _, lim := range []int{7, 25} {
		pequena := percorre("", lim)
		confere(pequena, esperado, fmt.Sprintf("limite %d", lim))
		for i := range grande {
			if grande[i].ID != pequena[i].ID {
				t.Fatalf("limite %d mudou a ordem na posição %d", lim, i)
			}
		}
	}
	confere(percorre("&tipos=vendas", 40), nPed, "só vendas")
	confere(percorre("&tipos=financeiro", 40), 2*nTit, "só títulos")
	// a página 1 de 1 item não repete o cursor mesmo com os empates
	p1 := linhaTempo(t, c.x.admin, cli, "?limite=1", 200)
	p2 := linhaTempo(t, c.x.admin, cli, "?limite=1&cursor="+url.QueryEscape(p1.Cursor), 200)
	if len(p1.Itens) != 1 || len(p2.Itens) != 1 || p1.Itens[0].ID == p2.Itens[0].ID {
		t.Fatalf("cursor de 1 em 1: %+v %+v", p1.Itens, p2.Itens)
	}
}

func TestLinhaTempoPermissaoPorProvedor(t *testing.T) {
	h := setup(t)
	c := novoCenarioRotas(t, h, "LT Perm")
	cli := c.clientes[0]
	ctx := context.Background()

	c.venda(t, h, cli, 9200, 3, "80.00")
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO pedidos(id,tenant_id,loja_id,cliente_id,vendedor_id,etapa,numero_orcamento,data_orcamento,total,total_produtos,token)
		SELECT gen_random_uuid(), l.tenant_id, l.id, $2, $3, 'orcamento', 9201, (now() AT TIME ZONE 'America/Sao_Paulo')::date, 40, 40, gen_random_uuid()::text FROM lojas l WHERE l.id = $1`, c.x.lojaA, cli, c.vendID); err != nil {
		t.Fatal(err)
	}
	c.titulo(t, h, cli, 9202, 8)
	o := c.vend.do("POST", "/v1/crm-campo/oportunidades", map[string]any{"titulo": "Do vendedor A", "cliente_id": cli, "valor": "700"})
	expect(t, o, 201)
	perto := aoNorte(pontoBase, 10)
	expect(t, c.vend.do("POST", "/v1/campo/visitas", visitaIn(cli, &perto, 10, nil)), 200)
	c.mensagem(t, h, cli, "5571988887777", "Segue o boleto, tudo certo?")

	// sem cadastros.clientes.ver não abre a linha do tempo
	linhaTempo(t, c.soVer, cli, "", 403)

	// o vendedor: só o CRM dele (visitas, oportunidades, execução) e as anotações; nada de vendas, títulos ou mensagens
	pv := linhaTempo(t, c.vend, cli, "", 200)
	pv.so(t, "vendedor", "visitas", "oportunidades", "execucao", "notas")
	if !pv.tem("visitas", "checkin") || !pv.tem("oportunidades", "criada") {
		t.Fatalf("o vendedor não viu o próprio CRM: %+v", pv.Itens)
	}
	// outro vendedor com a mesma permissão não vê as visitas e oportunidades do A
	b, _ := funcionarioComAcesso(t, h, c.x.admin, "Vendedor B LT", []string{"rotas.visitar", "cadastros.clientes.ver"}, []string{c.x.lojaA})
	if pb := linhaTempo(t, b, cli, "", 200); len(pb.Itens) != 0 {
		t.Fatalf("o vendedor B viu itens do A: %+v", pb.Itens)
	}
	// quem tem rotas.ver (gerente) vê o CRM de todos
	pg := linhaTempo(t, c.ger, cli, "", 200)
	pg.so(t, "gerente", "visitas", "oportunidades", "execucao", "notas")
	if !pg.tem("visitas", "checkin") || !pg.tem("oportunidades", "criada") {
		t.Fatalf("o gerente não viu o CRM do vendedor: %+v", pg.Itens)
	}

	// só vendas.vendas.ver: a venda aparece, o orçamento e o título não
	pvd := linhaTempo(t, usuarioComLojas(t, h, c.x.admin, "Só Vendas LT", []string{"cadastros.clientes.ver", "vendas.vendas.ver"}, []string{c.x.lojaA}), cli, "", 200)
	pvd.so(t, "só vendas", "vendas", "notas")
	if !pvd.tem("vendas", "criado") {
		t.Fatalf("a venda não apareceu: %+v", pvd.Itens)
	}
	for _, it := range pvd.Itens {
		if strings.Contains(it.Titulo, "Orçamento") || strings.Contains(it.Titulo, "9201") {
			t.Fatalf("a venda-só viu o orçamento: %+v", it)
		}
	}
	// só financeiro.receber.ver: títulos (emitido e vencido), nada de vendas
	pf := linhaTempo(t, usuarioComLojas(t, h, c.x.admin, "Só Receber LT", []string{"cadastros.clientes.ver", "financeiro.receber.ver"}, []string{c.x.lojaA}), cli, "", 200)
	pf.so(t, "só títulos", "financeiro", "notas")
	if !pf.tem("financeiro", "vencido") {
		t.Fatalf("o título vencido não apareceu: %+v", pf.Itens)
	}
	// mensagens: a fila só para quem vê os canais, e o trecho vem junto
	pc := linhaTempo(t, usuarioComLojas(t, h, c.x.admin, "Só Canais LT", []string{"cadastros.clientes.ver", "config.canais.ver"}, []string{c.x.lojaA}), cli, "", 200)
	pc.so(t, "só canais", "mensagens", "notas")
	achou := false
	for _, it := range pc.Itens {
		achou = achou || (it.Tipo == "mensagens" && strings.Contains(pc.Detalhes[it.ID], "Segue o boleto"))
	}
	if !achou {
		t.Fatalf("a mensagem (com o trecho) não apareceu: %+v", pc.Itens)
	}
	if pn := linhaTempo(t, usuarioComLojas(t, h, c.x.admin, "Sem Canais LT", []string{"cadastros.clientes.ver", "vendas.vendas.ver", "financeiro.receber.ver"}, []string{c.x.lojaA}), cli, "?tipos=mensagens", 200); len(pn.Itens) != 0 {
		t.Fatalf("sem config.canais.ver viu a fila: %+v", pn.Itens)
	}

	// loja: quem só tem a loja B não enxerga pedidos nem títulos da loja A
	pb := linhaTempo(t, usuarioComLojas(t, h, c.x.admin, "Só Loja B LT", []string{"cadastros.clientes.ver", "vendas.vendas.ver", "vendas.orcamentos.ver", "financeiro.receber.ver", "fiscal.notas.ver"}, []string{c.x.lojaB}), cli, "", 200)
	pb.so(t, "loja B", "notas")
	// com a loja A, os dois aparecem
	pa := linhaTempo(t, c.x.soA, cli, "?tipos=vendas,financeiro", 200)
	if !pa.tem("vendas", "criado") || !pa.tem("financeiro", "emitido") {
		t.Fatalf("a loja A deveria ver a venda e o título: %+v", pa.Itens)
	}

	// agenda: item privado só do dono; o de equipe, de quem vê a equipe
	expect(t, c.x.admin.do("POST", "/v1/agenda/itens", map[string]any{"tipo": "retorno", "titulo": "Retorno privado", "visibilidade": "privado", "inicio": time.Now().Add(24 * time.Hour).UTC().Format(time.RFC3339), "pessoa_id": cli}), 201)
	expect(t, c.x.admin.do("POST", "/v1/agenda/itens", map[string]any{"tipo": "tarefa", "titulo": "Tarefa da equipe", "visibilidade": "equipe", "inicio": time.Now().Add(24 * time.Hour).UTC().Format(time.RFC3339), "pessoa_id": cli}), 201)
	titulosAgenda := func(p ltPagina) string {
		var s []string
		for _, it := range p.Itens {
			if it.Tipo == "agenda" {
				s = append(s, p.Detalhes[it.ID])
			}
		}
		return strings.Join(s, "|")
	}
	if a := titulosAgenda(linhaTempo(t, c.x.admin, cli, "?tipos=agenda", 200)); !strings.Contains(a, "Retorno privado") || !strings.Contains(a, "Tarefa da equipe") {
		t.Fatalf("o dono deveria ver os dois: %s", a)
	}
	semEquipe := linhaTempo(t, usuarioComLojas(t, h, c.x.admin, "Agenda Simples LT", []string{"cadastros.clientes.ver", "agenda.ver"}, []string{c.x.lojaA}), cli, "?tipos=agenda", 200)
	if a := titulosAgenda(semEquipe); a != "" {
		t.Fatalf("sem agenda.equipe.ver só vê o que é dele: %s", a)
	}
	comEquipe := linhaTempo(t, usuarioComLojas(t, h, c.x.admin, "Agenda Equipe LT", []string{"cadastros.clientes.ver", "agenda.ver", "agenda.equipe.ver"}, []string{c.x.lojaA}), cli, "?tipos=agenda", 200)
	if a := titulosAgenda(comEquipe); !strings.Contains(a, "Tarefa da equipe") || strings.Contains(a, "Retorno privado") {
		t.Fatalf("agenda.equipe.ver vê a de equipe e não a privada: %s", a)
	}
	// telefone repartido com outro cadastro: a conversa não é atribuída a ninguém
	if _, err := h.db.Sys.Exec(ctx, `UPDATE pessoas SET celular = '71988887777' WHERE id = $1`, c.clientes[1]); err != nil {
		t.Fatal(err)
	}
	canais := usuarioComLojas(t, h, c.x.admin, "Canais Dup LT", []string{"cadastros.clientes.ver", "config.canais.ver"}, []string{c.x.lojaA})
	if p := linhaTempo(t, canais, cli, "?tipos=mensagens", 200); len(p.Itens) != 0 {
		t.Fatalf("telefone de dois cadastros não pode trazer mensagens: %+v", p.Itens)
	}
	// pedir um tipo que a pessoa não pode ver não vaza nada
	if p := linhaTempo(t, c.vend, cli, "?tipos=vendas,financeiro,fiscal,mensagens", 200); len(p.Itens) != 0 {
		t.Fatalf("o vendedor pediu tipos que não pode ver e levou: %+v", p.Itens)
	}
}

func TestLinhaTempoIsolamentoEMCP(t *testing.T) {
	h := setup(t)
	a := novoCenarioRotas(t, h, "LT Iso A")
	b, _ := h.empresa("LT Iso B")
	cli := a.clientes[0]
	a.venda(t, h, cli, 9300, 2, "10.00")
	a.mensagem(t, h, cli, "5571988887777", "Mensagem confidencial da empresa A")

	// outra empresa não abre o cliente (404) nem vê o que é da A
	linhaTempo(t, b, cli, "", 404)
	rb := b.do("POST", "/v1/clientes", clientePJ("42407426000104", "Cliente da B"))
	expect(t, rb, 201)
	idB := rb.M()["id"].(string)
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE pessoas SET celular = '(71) 98888-7777' WHERE id = $1`, idB); err != nil {
		t.Fatal(err)
	}
	if p := linhaTempo(t, b, idB, "", 200); p.tem("mensagens", "") || p.tem("vendas", "") {
		t.Fatalf("a empresa B viu fatos da A pelo mesmo telefone: %+v", p.Itens)
	}

	// MCP: lê a mesma linha do tempo, sem o texto das mensagens nem o telefone
	s := h.sessaoMCPNome(t, a.x.admin, "Agente LT")
	res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: "linha_do_tempo_cliente", Arguments: map[string]any{"cliente_id": cli, "limite": 10}})
	if err != nil || res.IsError {
		t.Fatalf("linha_do_tempo_cliente: %v %s", err, textoMCP(res))
	}
	txt := textoMCP(res)
	if !strings.Contains(txt, "Venda nº 9300") || !strings.Contains(txt, "WhatsApp enviado") {
		t.Fatalf("o MCP não trouxe a venda e a mensagem: %s", txt)
	}
	for _, proibido := range []string{"confidencial", "71988887777"} {
		if strings.Contains(txt, proibido) {
			t.Fatalf("o MCP vazou %q: %s", proibido, txt)
		}
	}
	res, _ = s.CallTool(context.Background(), &mcp.CallToolParams{Name: "linha_do_tempo_cliente", Arguments: map[string]any{"cliente_id": "xx"}})
	if res == nil || !res.IsError {
		t.Fatal("id inválido deveria dar erro")
	}
}
