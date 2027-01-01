package app_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type origemCen struct {
	x     cenarioLojas
	ids   map[string]string // origem_tipo -> id do registro na loja A
	idsB  map[string]string // origem_tipo -> id do registro na loja B
	links map[string]string
}

// montarOrigensAgenda cria um registro de cada origem nova (lançamento, compra, item e nota) na loja A e outro na loja B.
func montarOrigensAgenda(t *testing.T, h *harness, nome string) origemCen {
	t.Helper()
	ctx := context.Background()
	x := novoCenarioLojas(t, h, nome)
	al := montarAlcada(t, x.admin)
	o := origemCen{x: x, ids: map[string]string{}, idsB: map[string]string{}}
	o.ids["lancamento"] = novoLanc(t, x.admin, "pagar", al.fin.pagar(nil))
	// a conta bancária da loja A não vale na B: o lançamento da B usa uma conta criada por quem está na B
	finB := al.fin
	finB.conta = contaNaLoja(t, x.adminB, "Banco Loja B")
	o.idsB["lancamento"] = novoLanc(t, x.adminB, "pagar", finB.pagar(nil))
	r := x.admin.do("POST", "/v1/compras-produtos", al.compra(al.emAberto, "3"))
	expect(t, r, 201)
	o.ids["compra"] = r.M()["id"].(string)
	r = x.adminB.do("POST", "/v1/compras-produtos", al.compra(al.emAberto, "3"))
	expect(t, r, 201)
	o.idsB["compra"] = r.M()["id"].(string)
	o.ids["item"], o.idsB["item"] = al.prod, al.prod
	var tenant string
	h.db.Sys.QueryRow(ctx, `SELECT tenant_id::text FROM lojas WHERE id = $1`, x.lojaA).Scan(&tenant)
	for i, l := range []struct{ loja, dest string }{{x.lojaA, "A"}, {x.lojaB, "B"}} {
		var id string
		if err := h.db.Sys.QueryRow(ctx, `INSERT INTO notas_fiscais (id, tenant_id, loja_id, modelo, numero, token, emissao) VALUES (gen_random_uuid(), $1, $2, 55, $3, $4, now()) RETURNING id::text`,
			tenant, l.loja, 700+i, fmt.Sprintf("tok-ag14-%s-%s", l.dest, nome)).Scan(&id); err != nil {
			t.Fatal(err)
		}
		if l.dest == "A" {
			o.ids["nota"] = id
		} else {
			o.idsB["nota"] = id
		}
	}
	o.links = map[string]string{
		"lancamento": "/financeiro/contas-a-pagar/" + o.ids["lancamento"],
		"compra":     "/estoque/compras-produtos/" + o.ids["compra"] + "/editar",
		"item":       "/itens/produtos/" + o.ids["item"],
		"nota":       "/fiscal/nfe/" + o.ids["nota"],
	}
	return o
}

var origensNovas = []string{"lancamento", "compra", "item", "nota"}

type porOrigemAg struct {
	Itens []struct {
		ID         string `json:"id"`
		Titulo     string `json:"titulo"`
		Tipo       string `json:"tipo"`
		Concluido  bool   `json:"concluido"`
		OrigemTipo string `json:"origem_tipo"`
		OrigemLink string `json:"origem_link"`
	} `json:"itens"`
}

func tarefasDaOrigem(t *testing.T, c *client, tipo, id string) porOrigemAg {
	t.Helper()
	r := c.do("GET", "/v1/agenda/origem?origem_tipo="+tipo+"&origem_id="+id, nil)
	expect(t, r, 200)
	var p porOrigemAg
	r.JSON(&p)
	return p
}

func TestAgendaTarefaDeCadaOrigemGravaELista(t *testing.T) {
	h := setup(t)
	o := montarOrigensAgenda(t, h, "Agenda Origem Grava")
	c := o.x.admin
	for _, tipo := range origensNovas {
		r := c.do("POST", "/v1/agenda/itens", map[string]any{"tipo": "tarefa", "titulo": "Conferir " + tipo, "inicio": horaAg(2, 9, 0), "origem_tipo": tipo, "origem_id": o.ids[tipo]})
		expect(t, r, 201)
		if r.M()["origem_tipo"] != tipo || r.M()["origem_link"] != o.links[tipo] {
			t.Fatalf("%s: origem e link do item criado: %v", tipo, r.M())
		}
		id := r.M()["id"].(string)
		p := tarefasDaOrigem(t, c, tipo, o.ids[tipo])
		if len(p.Itens) != 1 || p.Itens[0].ID != id || p.Itens[0].OrigemLink != o.links[tipo] {
			t.Fatalf("%s: «Tarefas desta conta»: %+v", tipo, p)
		}
		// Concluída continua na lista (abertas e feitas).
		expect(t, c.do("POST", "/v1/agenda/itens/"+id+"/concluir", map[string]any{}), 200)
		if p = tarefasDaOrigem(t, c, tipo, o.ids[tipo]); len(p.Itens) != 1 || !p.Itens[0].Concluido {
			t.Fatalf("%s: a tarefa feita deve continuar na lista: %+v", tipo, p)
		}
		// O mesmo registro de outra loja não mistura.
		if tipo != "item" {
			if p = tarefasDaOrigem(t, c, tipo, o.idsB[tipo]); len(p.Itens) != 0 {
				t.Fatalf("%s: tarefa de outro registro apareceu: %+v", tipo, p)
			}
		}
		// O item da própria Agenda também devolve o link.
		var it struct {
			OrigemLink string `json:"origem_link"`
		}
		g := c.do("GET", "/v1/agenda/itens/"+id, nil)
		expect(t, g, 200)
		g.JSON(&it)
		if it.OrigemLink != o.links[tipo] {
			t.Fatalf("%s: link ao obter: %q", tipo, it.OrigemLink)
		}
	}
	// A origem desconhecida e o par incompleto continuam recusados; o retorno de cliente segue igual.
	expect(t, c.do("POST", "/v1/agenda/itens", map[string]any{"tipo": "tarefa", "titulo": "x", "inicio": horaAg(2, 9, 0), "origem_tipo": "banana", "origem_id": o.ids["item"]}), 422)
	expect(t, c.do("POST", "/v1/agenda/itens", map[string]any{"tipo": "tarefa", "titulo": "x", "inicio": horaAg(2, 9, 0), "origem_tipo": "compra"}), 422)
	expect(t, c.do("GET", "/v1/agenda/origem?origem_tipo=pedido&origem_id="+o.ids["item"], nil), 422)
}

func TestAgendaTarefaOrigemOutraEmpresaELojaSemAcesso(t *testing.T) {
	h := setup(t)
	o := montarOrigensAgenda(t, h, "Agenda Origem Acesso")
	outra := montarOrigensAgenda(t, h, "Agenda Origem Outra")
	c := o.x.admin
	for _, tipo := range origensNovas {
		r := c.do("POST", "/v1/agenda/itens", map[string]any{"tipo": "tarefa", "titulo": "Alheia", "inicio": horaAg(2, 9, 0), "origem_tipo": tipo, "origem_id": outra.ids[tipo]})
		expect(t, r, 422)
		expect(t, c.do("GET", "/v1/agenda/origem?origem_tipo="+tipo+"&origem_id="+outra.ids[tipo], nil), 422)
	}
	// Quem só tem a loja A não agenda tarefa para lançamento, compra ou nota da loja B (o item é da empresa toda).
	soA := usuarioComLojas(t, h, c, "Agenda So A", []string{"agenda.ver", "agenda.editar"}, []string{o.x.lojaA})
	for _, tipo := range []string{"lancamento", "compra", "nota"} {
		expect(t, soA.do("POST", "/v1/agenda/itens", map[string]any{"tipo": "tarefa", "titulo": "Loja B", "inicio": horaAg(2, 9, 0), "origem_tipo": tipo, "origem_id": o.idsB[tipo]}), 403)
		expect(t, soA.do("GET", "/v1/agenda/origem?origem_tipo="+tipo+"&origem_id="+o.idsB[tipo], nil), 403)
		expect(t, soA.do("POST", "/v1/agenda/itens", map[string]any{"tipo": "tarefa", "titulo": "Loja A", "inicio": horaAg(2, 9, 0), "origem_tipo": tipo, "origem_id": o.ids[tipo]}), 201)
	}
	expect(t, soA.do("POST", "/v1/agenda/itens", map[string]any{"tipo": "tarefa", "titulo": "Item", "inicio": horaAg(2, 9, 0), "origem_tipo": "item", "origem_id": o.ids["item"]}), 201)
}

func TestAgendaExcluirOrigemMantemATarefaSemLink(t *testing.T) {
	h := setup(t)
	o := montarOrigensAgenda(t, h, "Agenda Origem Exclui")
	c := o.x.admin
	ctx := context.Background()
	ids := map[string]string{}
	for _, tipo := range origensNovas {
		r := c.do("POST", "/v1/agenda/itens", map[string]any{"tipo": "tarefa", "titulo": "Sobreviver " + tipo, "inicio": horaAg(2, 9, 0), "origem_tipo": tipo, "origem_id": o.ids[tipo]})
		expect(t, r, 201)
		ids[tipo] = r.M()["id"].(string)
	}
	for tabela, tipo := range map[string]string{"lancamentos": "lancamento", "compras": "compra", "itens": "item", "notas_fiscais": "nota"} {
		if _, err := h.db.Sys.Exec(ctx, `UPDATE `+tabela+` SET deleted_at = now() WHERE id = $1`, o.ids[tipo]); err != nil {
			t.Fatal(err)
		}
	}
	for _, tipo := range origensNovas {
		g := c.do("GET", "/v1/agenda/itens/"+ids[tipo], nil)
		expect(t, g, 200)
		if g.M()["titulo"] != "Sobreviver "+tipo || g.M()["origem_link"] != "" || g.M()["origem_tipo"] != tipo {
			t.Fatalf("%s: a tarefa deve ficar, sem link: %v", tipo, g.M())
		}
	}
	// E excluir de verdade (a linha some) também não leva a tarefa embora.
	if _, err := h.db.Sys.Exec(ctx, `DELETE FROM notas_fiscais WHERE id = $1`, o.ids["nota"]); err != nil {
		t.Fatal(err)
	}
	expect(t, c.do("GET", "/v1/agenda/itens/"+ids["nota"], nil), 200)
}

func TestMCPCriarTarefaComOrigem(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	o := montarOrigensAgenda(t, h, "Agenda Origem MCP")
	c := o.x.admin
	s := h.sessaoMCP(t, c, "mcp:read", "mcp:write")
	res, err := s.CallTool(ctx, &mcp.CallToolParams{Name: "criar_tarefa", Arguments: map[string]any{"titulo": "Cobrar fornecedor", "prazo": diaRelogio(3), "origem_tipo": "lancamento", "origem_id": o.ids["lancamento"]}})
	if err != nil || res.IsError {
		t.Fatalf("criar_tarefa com origem: %v %v", err, res)
	}
	if p := tarefasDaOrigem(t, c, "lancamento", o.ids["lancamento"]); len(p.Itens) != 1 || p.Itens[0].Titulo != "Cobrar fornecedor" {
		t.Fatalf("a tarefa do agente deve aparecer na conta: %+v", p)
	}
	res, err = s.CallTool(ctx, &mcp.CallToolParams{Name: "criar_tarefa", Arguments: map[string]any{"titulo": "Alheia", "prazo": diaRelogio(3), "origem_tipo": "nota", "origem_id": "00000000-0000-0000-0000-000000000001"}})
	if err == nil && !res.IsError {
		t.Fatal("origem que não existe deve ser recusada")
	}
}

func TestIsolamentoAgendaOrigem(t *testing.T) {
	h := setup(t)
	a := montarOrigensAgenda(t, h, "Agenda Origem Isola A")
	b := montarOrigensAgenda(t, h, "Agenda Origem Isola B")
	for _, tipo := range origensNovas {
		expect(t, a.x.admin.do("POST", "/v1/agenda/itens", map[string]any{"tipo": "tarefa", "titulo": "Da A", "inicio": horaAg(2, 9, 0), "origem_tipo": tipo, "origem_id": a.ids[tipo]}), 201)
		// A lista por origem da B não enxerga a tarefa da A, nem com o id do registro da A (o registro nem existe para a B).
		expect(t, b.x.admin.do("GET", "/v1/agenda/origem?origem_tipo="+tipo+"&origem_id="+a.ids[tipo], nil), 422)
	}
	var n int
	if err := h.db.App.QueryRow(context.Background(), `SELECT count(*) FROM agenda_itens WHERE origem_tipo <> ''`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("RLS: %d itens com origem sem empresa (%v)", n, err)
	}
}
