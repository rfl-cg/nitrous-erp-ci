package app_test

import (
	"context"
	"encoding/base64"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// CRM de campo, fase 3: oportunidades (funil por cliente) e execução no ponto de venda (checklist, fotos de gôndola, pesquisa).

func diaMais(n int) string {
	return diaRelogio(n)
}

// etapaDe devolve o id da etapa do funil com o nome dado (as quatro padrão nascem na primeira consulta).
func etapaDe(t *testing.T, c *client, nome string) string {
	t.Helper()
	r := c.do("GET", "/v1/crm-campo/oportunidade-etapas", nil)
	expect(t, r, 200)
	var es []map[string]any
	r.JSON(&es)
	for _, e := range es {
		if e["nome"] == nome {
			return e["id"].(string)
		}
	}
	t.Fatalf("sem etapa %q: %s", nome, r.Body)
	return ""
}

func TestCRMOportunidadesFunil(t *testing.T) {
	h := setup(t)
	c := novoCenarioRotas(t, h, "CRM F3 Oport")
	proposta, negoc := etapaDe(t, c.vend, "Proposta"), etapaDe(t, c.vend, "Negociação")
	ganho, perdido := etapaDe(t, c.vend, "Ganho"), etapaDe(t, c.vend, "Perdido")

	// o vendedor abre uma oportunidade na própria carteira; a etapa padrão é a primeira
	r := c.vend.do("POST", "/v1/crm-campo/oportunidades", map[string]any{"titulo": "Implantar gôndola de café", "cliente_id": c.clientes[0], "valor": "18400,00",
		"previsao": diaMais(20), "proxima_acao": "Retornar com a proposta", "proxima_acao_em": diaMais(-1)})
	expect(t, r, 201)
	o := r.M()
	id := o["id"].(string)
	if o["etapa"] != "Proposta" || o["valor"] != "18400.00" || o["probabilidade"] != float64(30) || o["proxima_vencida"] != true || o["vendedor_id"] != c.vendID {
		t.Fatalf("oportunidade: %v", o)
	}
	// valor negativo e título vazio não passam
	expect(t, c.vend.do("POST", "/v1/crm-campo/oportunidades", map[string]any{"titulo": "x", "cliente_id": c.clientes[0], "valor": "-1"}), 422)
	expect(t, c.vend.do("POST", "/v1/crm-campo/oportunidades", map[string]any{"titulo": "  ", "cliente_id": c.clientes[0]}), 422)

	// editar e mover
	expect(t, c.vend.do("PUT", "/v1/crm-campo/oportunidades/"+id, map[string]any{"titulo": "Gôndola de café", "cliente_id": c.clientes[0], "valor": "20500", "probabilidade": 70}), 200)
	r = c.vend.do("POST", "/v1/crm-campo/oportunidades/"+id+"/mover", map[string]any{"etapa_id": negoc})
	expect(t, r, 200)
	if r.M()["etapa"] != "Negociação" || r.M()["valor"] != "20500.00" || r.M()["probabilidade"] != float64(70) {
		t.Fatalf("mover: %v", r.M())
	}

	// perder pede motivo (da lista dos orçamentos) ou observação
	expect(t, c.vend.do("POST", "/v1/crm-campo/oportunidades/"+id+"/mover", map[string]any{"etapa_id": perdido}), 422)
	mot := c.x.admin.do("POST", "/v1/motivos-perda", map[string]any{"nome": "Preço"})
	expect(t, mot, 201)
	r = c.vend.do("POST", "/v1/crm-campo/oportunidades/"+id+"/mover", map[string]any{"etapa_id": perdido, "motivo_perda_id": mot.M()["id"], "retomar_em": diaMais(60)})
	expect(t, r, 200)
	if r.M()["motivo_perda"] != "Preço" || r.M()["etapa_tipo"] != "perdida" || r.M()["perdida_em"] == nil || r.M()["retomar_em"] != diaMais(60) {
		t.Fatalf("perdida: %v", r.M())
	}
	// fechada não se edita; reabre movendo para uma etapa aberta (o motivo some)
	expect(t, c.vend.do("PUT", "/v1/crm-campo/oportunidades/"+id, map[string]any{"titulo": "x", "cliente_id": c.clientes[0]}), 422)
	r = c.vend.do("POST", "/v1/crm-campo/oportunidades/"+id+"/mover", map[string]any{"etapa_id": proposta})
	expect(t, r, 200)
	if r.M()["motivo_perda"] != "" || r.M()["perdida_em"] != nil {
		t.Fatalf("reabrir: %v", r.M())
	}

	// ganhar: o pedido tem de ser do mesmo cliente
	outro := c.venda(t, h, c.clientes[1], 7001, 3, "50.00")
	expect(t, c.vend.do("POST", "/v1/crm-campo/oportunidades/"+id+"/mover", map[string]any{"etapa_id": ganho, "pedido_id": outro}), 422)
	ped := c.venda(t, h, c.clientes[0], 7002, 1, "20500.00")
	r = c.vend.do("POST", "/v1/crm-campo/oportunidades/"+id+"/mover", map[string]any{"etapa_id": ganho, "pedido_id": ped})
	expect(t, r, 200)
	if r.M()["pedido_id"] != ped || r.M()["pedido_numero"] != float64(7002) || r.M()["ganha_em"] == nil {
		t.Fatalf("ganha: %v", r.M())
	}
	// o pedido também pode ser ligado depois, mas só em oportunidade ganha
	ped2 := c.venda(t, h, c.clientes[0], 7003, 0, "10.00")
	expect(t, c.vend.do("POST", "/v1/crm-campo/oportunidades/"+id+"/pedido", map[string]any{"pedido_id": ped2}), 200)
	aberta := c.vend.do("POST", "/v1/crm-campo/oportunidades", map[string]any{"titulo": "Linha de limpeza", "cliente_id": c.clientes[1], "valor": "9800"})
	expect(t, aberta, 201)
	expect(t, c.vend.do("POST", "/v1/crm-campo/oportunidades/"+aberta.M()["id"].(string)+"/pedido", map[string]any{"pedido_id": outro}), 422)

	// resumo e lista paginada por situação
	rs := c.vend.do("GET", "/v1/crm-campo/oportunidades/resumo", nil)
	expect(t, rs, 200)
	m := rs.M()
	if m["em_aberto_qtd"] != float64(1) || m["em_aberto"] != "9800.00" || m["ganho_mes_qtd"] != float64(1) || m["ganho_mes"] != "20500.00" || m["taxa_ganho_pct"] != float64(100) {
		t.Fatalf("resumo: %v", m)
	}
	rl := c.vend.do("GET", "/v1/crm-campo/oportunidades?situacao=abertas", nil)
	expect(t, rl, 200)
	if rl.M()["total"] != float64(1) || len(rl.M()["items"].([]any)) != 1 {
		t.Fatalf("abertas: %s", rl.Body)
	}
	if rf := c.vend.do("GET", "/v1/crm-campo/oportunidades?situacao=fechadas", nil); rf.M()["total"] != float64(1) {
		t.Fatalf("fechadas: %s", rf.Body)
	}
	expect(t, c.vend.do("DELETE", "/v1/crm-campo/oportunidades/"+aberta.M()["id"].(string), nil), 204)
	expect(t, c.vend.do("GET", "/v1/crm-campo/oportunidades/"+aberta.M()["id"].(string), nil), 404)
}

func TestCRMOportunidadesPermissoesEEtapas(t *testing.T) {
	h := setup(t)
	c := novoCenarioRotas(t, h, "CRM F3 Perm")
	b, bID := funcionarioComAcesso(t, h, c.x.admin, "Vendedor B Oport", []string{"rotas.visitar", "cadastros.clientes.ver"}, []string{c.x.lojaA})
	r := c.vend.do("POST", "/v1/crm-campo/oportunidades", map[string]any{"titulo": "Do vendedor A", "cliente_id": c.clientes[0], "valor": "100"})
	expect(t, r, 201)
	id := r.M()["id"].(string)

	// o vendedor B não vê, não move e não apaga a do A, e não abre oportunidade em cliente que não é da carteira dele
	expect(t, b.do("GET", "/v1/crm-campo/oportunidades/"+id, nil), 404)
	expect(t, b.do("POST", "/v1/crm-campo/oportunidades/"+id+"/mover", map[string]any{"etapa_id": etapaDe(t, b, "Negociação")}), 404)
	expect(t, b.do("DELETE", "/v1/crm-campo/oportunidades/"+id, nil), 404)
	expect(t, b.do("POST", "/v1/crm-campo/oportunidades", map[string]any{"titulo": "Cliente alheio", "cliente_id": c.clientes[0]}), 404)
	if rl := b.do("GET", "/v1/crm-campo/oportunidades", nil); rl.M()["total"] != float64(0) {
		t.Fatalf("B viu as do A: %s", rl.Body)
	}
	// outro vendedor como dono: só quem edita as rotas
	expect(t, c.vend.do("POST", "/v1/crm-campo/oportunidades", map[string]any{"titulo": "Para o B", "cliente_id": c.clientes[0], "vendedor_id": bID}), 403)
	// o supervisor lê tudo; só ver não escreve; quem edita cria para o vendedor da carteira
	if rl := c.soVer.do("GET", "/v1/crm-campo/oportunidades", nil); rl.M()["total"] != float64(1) {
		t.Fatalf("supervisor: %s", rl.Body)
	}
	expect(t, c.soVer.do("POST", "/v1/crm-campo/oportunidades", map[string]any{"titulo": "x", "cliente_id": c.clientes[0]}), 403)
	expect(t, c.soVer.do("POST", "/v1/crm-campo/oportunidades/"+id+"/mover", map[string]any{"etapa_id": etapaDe(t, c.soVer, "Negociação")}), 403)
	rg := c.ger.do("POST", "/v1/crm-campo/oportunidades", map[string]any{"titulo": "Do gerente", "cliente_id": c.clientes[1]})
	expect(t, rg, 201)
	if rg.M()["vendedor_id"] != c.vendID {
		t.Fatalf("o vendedor da carteira deveria ser o dono: %v", rg.M())
	}
	expect(t, c.ger.do("POST", "/v1/crm-campo/oportunidades/"+id+"/mover", map[string]any{"etapa_id": etapaDe(t, c.ger, "Negociação")}), 200)

	// etapas: só o gestor mexe; ganha e perdida não se apagam nem desativam; nome repetido não passa
	expect(t, c.vend.do("POST", "/v1/crm-campo/oportunidade-etapas", map[string]any{"nome": "Visita técnica"}), 403)
	e := c.ger.do("POST", "/v1/crm-campo/oportunidade-etapas", map[string]any{"nome": "Visita técnica", "cor": "accent", "probabilidade": 45})
	expect(t, e, 201)
	eid := e.M()["id"].(string)
	expect(t, c.ger.do("POST", "/v1/crm-campo/oportunidade-etapas", map[string]any{"nome": "Visita técnica"}), 422)
	expect(t, c.ger.do("DELETE", "/v1/crm-campo/oportunidade-etapas/"+etapaDe(t, c.ger, "Ganho"), nil), 422)
	expect(t, c.ger.do("PUT", "/v1/crm-campo/oportunidade-etapas/"+etapaDe(t, c.ger, "Perdido"), map[string]any{"nome": "Perdido", "ativa": false}), 422)
	expect(t, c.ger.do("PUT", "/v1/crm-campo/oportunidade-etapas/"+etapaDe(t, c.ger, "Ganho"), map[string]any{"nome": "Fechado", "cor": "success"}), 200)
	// etapa com oportunidade não desativa nem apaga; vazia, desativa (e deixa de receber oportunidade) e apaga
	expect(t, c.vend.do("PUT", "/v1/crm-campo/oportunidades/"+id, map[string]any{"titulo": "Do vendedor A", "cliente_id": c.clientes[0]}), 200)
	expect(t, c.vend.do("POST", "/v1/crm-campo/oportunidades/"+id+"/mover", map[string]any{"etapa_id": eid}), 200)
	expect(t, c.ger.do("PUT", "/v1/crm-campo/oportunidade-etapas/"+eid, map[string]any{"nome": "Visita técnica", "ativa": false}), 422)
	expect(t, c.ger.do("DELETE", "/v1/crm-campo/oportunidade-etapas/"+eid, nil), 422)
	expect(t, c.vend.do("POST", "/v1/crm-campo/oportunidades/"+id+"/mover", map[string]any{"etapa_id": etapaDe(t, c.vend, "Proposta")}), 200)
	expect(t, c.ger.do("PUT", "/v1/crm-campo/oportunidade-etapas/"+eid, map[string]any{"nome": "Visita técnica", "ativa": false}), 200)
	expect(t, c.vend.do("POST", "/v1/crm-campo/oportunidades/"+id+"/mover", map[string]any{"etapa_id": eid}), 422)
	// a oportunidade passou por ela: a etapa com histórico não se apaga (CRM-G09); a que nunca recebeu oportunidade apaga
	expect(t, c.ger.do("DELETE", "/v1/crm-campo/oportunidade-etapas/"+eid, nil), 422)
	vazia := c.ger.do("POST", "/v1/crm-campo/oportunidade-etapas", map[string]any{"nome": "Etapa sem passagem"})
	expect(t, vazia, 201)
	expect(t, c.ger.do("DELETE", "/v1/crm-campo/oportunidade-etapas/"+vazia.M()["id"].(string), nil), 204)
}

// campanhaExec cria a campanha de teste: dois itens de presença, o preço do concorrente, o espaço (escolha) e uma pergunta obrigatória.
func campanhaExec(t *testing.T, c cenarioRotas) (id string, itens map[string]string) {
	t.Helper()
	r := c.ger.do("POST", "/v1/crm-campo/execucao/campanhas", map[string]any{"nome": "Campanha de café", "itens": []map[string]any{
		{"tipo": "presenca", "texto": "Material de ponto de venda"},
		{"tipo": "presenca", "texto": "Ponta de gôndola da campanha"},
		{"tipo": "preco", "texto": "Preço do café concorrente (500 g)"},
		{"tipo": "escolha", "texto": "Nosso espaço na gôndola", "opcoes": []string{"Menor", "Igual", "Maior"}},
		{"tipo": "sim_nao", "texto": "Promoção do concorrente ativa?", "obrigatorio": true},
	}})
	expect(t, r, 201)
	itens = map[string]string{}
	for _, it := range r.M()["itens"].([]any) {
		m := it.(map[string]any)
		itens[m["texto"].(string)] = m["id"].(string)
	}
	return r.M()["id"].(string), itens
}

func respostasExec(it map[string]string, ausente string) []map[string]any {
	pres := func(texto string) map[string]any {
		p := "presente"
		if texto == ausente {
			p = "ausente"
		}
		return map[string]any{"item_id": it[texto], "presenca": p}
	}
	return []map[string]any{pres("Material de ponto de venda"), pres("Ponta de gôndola da campanha"),
		{"item_id": it["Preço do café concorrente (500 g)"], "valor_num": "14,90"},
		{"item_id": it["Nosso espaço na gôndola"], "valor_texto": "Igual"},
		{"item_id": it["Promoção do concorrente ativa?"], "valor_texto": "sim"}}
}

func TestCRMExecucaoNoPontoDeVenda(t *testing.T) {
	h := setup(t)
	c := novoCenarioRotas(t, h, "CRM F3 Exec")
	camp, it := campanhaExec(t, c)

	// o vendedor não monta campanha, mas lê as vigentes; campanha fora do período não aparece para ele
	expect(t, c.vend.do("POST", "/v1/crm-campo/execucao/campanhas", map[string]any{"nome": "x", "itens": []any{}}), 403)
	rv := c.vend.do("GET", "/v1/crm-campo/execucao/campanhas", nil)
	expect(t, rv, 200)
	if !strings.Contains(string(rv.Body), "Campanha de café") {
		t.Fatalf("o vendedor deveria ver a campanha vigente: %s", rv.Body)
	}
	expect(t, c.ger.do("POST", "/v1/crm-campo/execucao/campanhas", map[string]any{"nome": "Sem opções", "itens": []map[string]any{{"tipo": "escolha", "texto": "Escolha", "opcoes": []string{"A"}}}}), 422)
	vencida := c.ger.do("POST", "/v1/crm-campo/execucao/campanhas", map[string]any{"nome": "Campanha antiga", "fim": diaMais(-10), "itens": []map[string]any{{"tipo": "presenca", "texto": "Cartaz"}}})
	expect(t, vencida, 201)
	if strings.Contains(string(c.vend.do("GET", "/v1/crm-campo/execucao/campanhas", nil).Body), "Campanha antiga") {
		t.Fatal("campanha vencida apareceu para o vendedor")
	}
	if !strings.Contains(string(c.ger.do("GET", "/v1/crm-campo/execucao/campanhas", nil).Body), "Campanha antiga") {
		t.Fatal("o supervisor deveria ver todas as campanhas")
	}

	// rascunho primeiro; depois a conclusão sem a pergunta obrigatória é recusada
	exec := uuid.NewString()
	entrada := func(status string, resp []map[string]any) map[string]any {
		if resp == nil {
			resp = []map[string]any{}
		}
		m := map[string]any{"id": exec, "campanha_id": camp, "cliente_id": c.clientes[0], "status": status, "iniciada_em": time.Now().UTC().Format(time.RFC3339), "respostas": resp, "nota": "Prateleira bagunçada"}
		if status == "concluida" {
			m["concluida_em"] = time.Now().UTC().Format(time.RFC3339)
		}
		return m
	}
	r := c.vend.do("POST", "/v1/campo/execucoes", entrada("rascunho", respostasExec(it, "Material de ponto de venda")[:2]))
	expect(t, r, 200)
	if r.M()["status"] != "rascunho" || r.M()["ausentes"] != float64(1) || r.M()["pendentes"] != float64(0) {
		t.Fatalf("rascunho: %v", r.M())
	}
	expect(t, c.vend.do("POST", "/v1/campo/execucoes", entrada("concluida", respostasExec(it, "")[:2])), 422)
	// resposta fora do que o item aceita
	ruim := respostasExec(it, "")
	ruim[3]["valor_texto"] = "Enorme"
	expect(t, c.vend.do("POST", "/v1/campo/execucoes", entrada("concluida", ruim)), 422)
	// cliente que não é da carteira dele
	b, _ := funcionarioComAcesso(t, h, c.x.admin, "Vendedor B Exec", []string{"rotas.visitar", "cadastros.clientes.ver"}, []string{c.x.lojaA})
	expect(t, b.do("POST", "/v1/campo/execucoes", entrada("rascunho", nil)), 404)

	r = c.vend.do("POST", "/v1/campo/execucoes", entrada("concluida", respostasExec(it, "Ponta de gôndola da campanha")))
	expect(t, r, 200)
	if r.M()["status"] != "concluida" || r.M()["ausentes"] != float64(1) || len(r.M()["respostas"].([]any)) != 5 || r.M()["concluida_em"] == nil {
		t.Fatalf("concluída: %v", r.M())
	}
	// reenviar o mesmo id (fila sem sinal) não muda nada; concluída não volta a rascunho
	expect(t, c.vend.do("POST", "/v1/campo/execucoes", entrada("rascunho", nil)), 200)
	if g := c.vend.do("GET", "/v1/crm-campo/execucoes/"+exec, nil); g.M()["status"] != "concluida" || len(g.M()["respostas"].([]any)) != 5 {
		t.Fatalf("detalhe: %s", g.Body)
	}

	// fotos: só imagem, até 8, idempotentes; a foto vem de volta com o tipo certo
	foto := func(id string, f string) map[string]any {
		return map[string]any{"foto": f, "legenda": "Café", "tirada_em": time.Now().UTC().Format(time.RFC3339)}
	}
	f1 := uuid.NewString()
	expect(t, c.vend.do("POST", "/v1/campo/execucoes/"+exec+"/fotos/"+f1, foto(f1, "data:image/jpeg;base64,AAAA")), 422)
	expect(t, c.vend.do("POST", "/v1/campo/execucoes/"+exec+"/fotos/"+f1, foto(f1, "data:text/plain;base64,"+strings.Repeat("QQ", 20))), 422)
	grande := "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString([]byte("\xff\xd8\xff\xe0"+strings.Repeat("j", 620<<10)))
	expect(t, c.vend.do("POST", "/v1/campo/execucoes/"+exec+"/fotos/"+uuid.NewString(), foto("", grande)), 422) // acima de 600 KB
	expect(t, c.vend.do("POST", "/v1/campo/execucoes/"+exec+"/fotos/"+f1, foto(f1, jpegMini)), 200)
	expect(t, c.vend.do("POST", "/v1/campo/execucoes/"+exec+"/fotos/"+f1, foto(f1, jpegMini)), 200)
	if n := contar(t, h, `SELECT count(*) FROM crm_exec_fotos WHERE execucao_id = $1`, exec); n != 1 {
		t.Fatalf("a mesma foto duplicou: %d", n)
	}
	for i := 0; i < 7; i++ {
		expect(t, c.vend.do("POST", "/v1/campo/execucoes/"+exec+"/fotos/"+uuid.NewString(), foto("", jpegMini)), 200)
	}
	expect(t, c.vend.do("POST", "/v1/campo/execucoes/"+exec+"/fotos/"+uuid.NewString(), foto("", jpegMini)), 422)
	expect(t, b.do("POST", "/v1/campo/execucoes/"+exec+"/fotos/"+uuid.NewString(), foto("", jpegMini)), 404)
	img := c.ger.do("GET", "/v1/crm-campo/execucoes/"+exec+"/fotos/"+f1, nil)
	expect(t, img, 200)
	if img.Header.Get("Content-Type") != "image/jpeg" || len(img.Body) < 100 {
		t.Fatalf("foto: %s %d", img.Header.Get("Content-Type"), len(img.Body))
	}
	expect(t, b.do("GET", "/v1/crm-campo/execucoes/"+exec+"/fotos/"+f1, nil), 404)
	expect(t, b.do("GET", "/v1/crm-campo/execucoes/"+exec, nil), 404)

	// lista, filtro de ruptura e resumo do supervisor (ruptura por item e preço do concorrente)
	rl := c.ger.do("GET", "/v1/crm-campo/execucoes?com_ruptura=true", nil)
	expect(t, rl, 200)
	if rl.M()["total"] != float64(1) || rl.M()["items"].([]any)[0].(map[string]any)["fotos_qtd"] != float64(8) {
		t.Fatalf("lista: %s", rl.Body)
	}
	rs := c.ger.do("GET", "/v1/crm-campo/execucoes/resumo", nil)
	expect(t, rs, 200)
	s := rs.M()
	rup := s["rupturas"].([]any)
	pr := s["precos"].([]any)
	if s["concluidas"] != float64(1) || s["com_ruptura"] != float64(1) || len(rup) != 1 || rup[0].(map[string]any)["texto"] != "Ponta de gôndola da campanha" || len(pr) != 1 || pr[0].(map[string]any)["media"] != "14.90" {
		t.Fatalf("resumo: %s", rs.Body)
	}
	// o vendedor B não enxerga nada do A no resumo; sem permissão de rotas, 403
	if rb := b.do("GET", "/v1/crm-campo/execucoes/resumo", nil); rb.M()["concluidas"] != float64(0) {
		t.Fatalf("B viu o resumo do A: %s", rb.Body)
	}
	expect(t, c.x.soA.do("GET", "/v1/crm-campo/execucoes", nil), 403)
	// editar a campanha mantém as respostas já dadas: item que sai da lista é só desativado
	expect(t, c.ger.do("PUT", "/v1/crm-campo/execucao/campanhas/"+camp, map[string]any{"nome": "Campanha de café 2", "itens": []map[string]any{{"id": it["Material de ponto de venda"], "tipo": "presenca", "texto": "Material de PDV"}}}), 200)
	if g := c.ger.do("GET", "/v1/crm-campo/execucoes/"+exec, nil); len(g.M()["respostas"].([]any)) != 5 {
		t.Fatalf("a campanha editada apagou respostas: %s", g.Body)
	}
	expect(t, c.ger.do("DELETE", "/v1/crm-campo/execucao/campanhas/"+camp, nil), 204)
}

func TestCRMAlertasAntesDaVisita(t *testing.T) {
	h := setup(t)
	c := novoCenarioRotas(t, h, "CRM F3 Alertas")
	camp, it := campanhaExec(t, c)
	cli := c.clientes[0]
	tipos := func(m map[string]any) map[string]map[string]any {
		out := map[string]map[string]any{}
		for _, a := range m["alertas"].([]any) {
			x := a.(map[string]any)
			out[x["tipo"].(string)] = x
		}
		return out
	}
	// sem nada, nenhum alerta do CRM
	r := c.vend.do("GET", "/v1/crm-campo/clientes/"+cli+"/360", nil)
	expect(t, r, 200)
	if a := tipos(r.M()); a["oportunidade"] != nil || a["execucao"] != nil || a["ruptura"] != nil {
		t.Fatalf("alertas sem dados: %v", a)
	}
	// próxima ação vencida e outra para hoje → um alerta de oportunidade (warn)
	expect(t, c.vend.do("POST", "/v1/crm-campo/oportunidades", map[string]any{"titulo": "Contrato quinzenal", "cliente_id": cli, "valor": "41500", "proxima_acao": "Ligar sobre o desconto", "proxima_acao_em": diaMais(-2)}), 201)
	expect(t, c.vend.do("POST", "/v1/crm-campo/oportunidades", map[string]any{"titulo": "Pacote de fim de ano", "cliente_id": cli, "valor": "27900", "proxima_acao_em": diaMais(0)}), 201)
	expect(t, c.vend.do("POST", "/v1/crm-campo/oportunidades", map[string]any{"titulo": "Daqui a pouco", "cliente_id": cli, "proxima_acao_em": diaMais(9)}), 201)
	// execução concluída com ruptura + outra em rascunho
	exec := uuid.NewString()
	expect(t, c.vend.do("POST", "/v1/campo/execucoes", map[string]any{"id": exec, "campanha_id": camp, "cliente_id": cli, "status": "concluida", "iniciada_em": time.Now().UTC().Format(time.RFC3339),
		"concluida_em": time.Now().UTC().Format(time.RFC3339), "respostas": respostasExec(it, "Material de ponto de venda")}), 200)
	r = c.vend.do("GET", "/v1/crm-campo/clientes/"+cli+"/360", nil)
	expect(t, r, 200)
	a := tipos(r.M())
	if a["oportunidade"] == nil || a["oportunidade"]["nivel"] != "warn" || !strings.Contains(a["oportunidade"]["texto"].(string), "Contrato quinzenal") || !strings.Contains(a["oportunidade"]["texto"].(string), "R$ 41.500,00") {
		t.Fatalf("alerta de oportunidade: %v", a["oportunidade"])
	}
	// o dono da execução também recebe só o aviso simples; os itens são do gestor
	if a["ruptura"] == nil || a["ruptura"]["nivel"] != "danger" || !strings.HasPrefix(a["ruptura"]["texto"].(string), "Ruptura registrada em ") || strings.Contains(a["ruptura"]["texto"].(string), "Material") {
		t.Fatalf("alerta de ruptura do vendedor: %v", a["ruptura"])
	}
	rg := c.ger.do("GET", "/v1/crm-campo/clientes/"+cli+"/360", nil)
	expect(t, rg, 200)
	if g := tipos(rg.M())["ruptura"]; g == nil || !strings.Contains(g["texto"].(string), "Material de ponto de venda") {
		t.Fatalf("o gestor deveria ver os itens da ruptura: %v", g)
	}
	if len(r.M()["oportunidades"].([]any)) != 3 || r.M()["ultima_execucao"] == nil || r.M()["ultima_execucao"].(map[string]any)["ausentes"] != float64(1) {
		t.Fatalf("360 sem oportunidades ou execução: %v", r.M())
	}
	// o vendedor B, com o cliente na rota dele, não vê as oportunidades do A
	b, bID := funcionarioComAcesso(t, h, c.x.admin, "Vendedor B Alertas", []string{"rotas.visitar", "cadastros.clientes.ver"}, []string{c.x.lojaA})
	c.ger.do("POST", "/v1/rotas-visita", map[string]any{"vendedor_id": bID, "data": diaRelogio(0), "paradas": []map[string]any{{"cliente_id": cli}}})
	rb := b.do("GET", "/v1/crm-campo/clientes/"+cli+"/360", nil)
	expect(t, rb, 200)
	if len(rb.M()["oportunidades"].([]any)) != 0 || tipos(rb.M())["oportunidade"] != nil {
		t.Fatalf("B viu as oportunidades do A: %s", rb.Body)
	}
	// da execução do A, o B recebe só o aviso de ruptura com a data: nada de id, campanha, contagem, itens nem rascunho
	if rb.M()["ultima_execucao"] != nil || tipos(rb.M())["execucao"] != nil {
		t.Fatalf("B viu o estado da execução do A: %s", rb.Body)
	}
	if rup := tipos(rb.M())["ruptura"]; rup == nil || !strings.HasPrefix(rup["texto"].(string), "Ruptura registrada em ") || strings.Contains(string(rb.Body), exec) || strings.Contains(string(rb.Body), "Material") || strings.Contains(string(rb.Body), "Campanha de café") {
		t.Fatalf("aviso de ruptura do B: %s", rb.Body)
	}
	// a rota baixada traz o 360 com os alertas (abre sem sinal), a campanha vigente e o contador na parada
	c.montar(t, diaRelogio(0), cli)
	rc := c.vend.do("GET", "/v1/campo/rota", nil)
	expect(t, rc, 200)
	var rota struct {
		Dias []struct {
			Paradas []map[string]any `json:"paradas"`
		} `json:"dias"`
		Clientes360 []map[string]any `json:"clientes_360"`
		Execucao    []map[string]any `json:"execucao"`
	}
	rc.JSON(&rota)
	if len(rota.Execucao) != 1 || len(rota.Clientes360) != 1 || tipos(rota.Clientes360[0])["ruptura"] == nil {
		t.Fatalf("rota baixada: %s", rc.Body)
	}
	if n := rota.Dias[0].Paradas[0]["alertas_crm"]; n != float64(2) {
		t.Fatalf("alertas_crm da parada: %v", n)
	}
	// execução em rascunho mais nova vira alerta «execucao»
	expect(t, c.vend.do("POST", "/v1/campo/execucoes", map[string]any{"id": uuid.NewString(), "campanha_id": camp, "cliente_id": cli, "status": "rascunho", "iniciada_em": time.Now().Add(time.Minute).UTC().Format(time.RFC3339), "respostas": []any{}}), 200)
	r = c.vend.do("GET", "/v1/crm-campo/clientes/"+cli+"/360", nil)
	if tipos(r.M())["execucao"] == nil || tipos(r.M())["ruptura"] == nil {
		t.Fatalf("rascunho: %v", tipos(r.M()))
	}
	// o rascunho do A não aparece para o B
	if rb2 := b.do("GET", "/v1/crm-campo/clientes/"+cli+"/360", nil); tipos(rb2.M())["execucao"] != nil || rb2.M()["ultima_execucao"] != nil {
		t.Fatalf("B viu o rascunho do A: %s", rb2.Body)
	}
}

func TestCRMFase3MCP(t *testing.T) {
	h := setup(t)
	c := novoCenarioRotas(t, h, "CRM F3 MCP")
	camp, it := campanhaExec(t, c)
	exec := uuid.NewString()
	expect(t, c.vend.do("POST", "/v1/campo/execucoes", map[string]any{"id": exec, "campanha_id": camp, "cliente_id": c.clientes[0], "status": "concluida", "iniciada_em": time.Now().UTC().Format(time.RFC3339),
		"concluida_em": time.Now().UTC().Format(time.RFC3339), "respostas": respostasExec(it, "Material de ponto de venda")}), 200)
	expect(t, c.vend.do("POST", "/v1/campo/execucoes/"+exec+"/fotos/"+uuid.NewString(), map[string]any{"foto": jpegMini, "tirada_em": time.Now().UTC().Format(time.RFC3339)}), 200)

	s := h.sessaoMCPNome(t, c.x.admin, "Agente CRM F3", "mcp:read", "mcp:write")
	ctx := context.Background()
	chama := func(nome string, args map[string]any) (string, bool) {
		res, err := s.CallTool(ctx, &mcp.CallToolParams{Name: nome, Arguments: args})
		if err != nil {
			t.Fatalf("%s: %v", nome, err)
		}
		return textoMCP(res), res.IsError
	}
	txt, erro := chama("listar_etapas_oportunidade", nil)
	if erro || !strings.Contains(txt, "Negociação") {
		t.Fatalf("listar_etapas_oportunidade: %v %s", erro, txt)
	}
	negoc, perdido := etapaDe(t, c.x.admin, "Negociação"), etapaDe(t, c.x.admin, "Perdido")
	txt, erro = chama("criar_oportunidade", map[string]any{"titulo": "Gôndola de bebidas", "cliente_id": c.clientes[0], "vendedor_id": c.vendID, "valor": "21300,00", "proxima_acao_em": diaMais(3)})
	if erro || !strings.Contains(txt, "Gôndola de bebidas") || !strings.Contains(txt, "21300.00") {
		t.Fatalf("criar_oportunidade: %v %s", erro, txt)
	}
	rl := c.ger.do("GET", "/v1/crm-campo/oportunidades", nil)
	id := rl.M()["items"].([]any)[0].(map[string]any)["id"].(string)
	if _, erro = chama("mover_oportunidade", map[string]any{"id": id, "etapa_id": perdido}); !erro {
		t.Fatal("perder sem motivo deveria falhar")
	}
	if txt, erro = chama("mover_oportunidade", map[string]any{"id": id, "etapa_id": negoc}); erro || !strings.Contains(txt, "Negociação") {
		t.Fatalf("mover_oportunidade: %v %s", erro, txt)
	}
	for _, ferramenta := range []string{"listar_oportunidades", "resumo_oportunidades"} {
		if txt, erro = chama(ferramenta, nil); erro || !strings.Contains(txt, "Gôndola de bebidas") && ferramenta == "listar_oportunidades" {
			t.Fatalf("%s: %v %s", ferramenta, erro, txt)
		}
	}
	txt, erro = chama("listar_execucoes_pdv", map[string]any{"com_ruptura": true})
	if erro || !strings.Contains(txt, "Campanha de café") || strings.Contains(txt, "base64") {
		t.Fatalf("listar_execucoes_pdv: %v %s", erro, txt)
	}
	txt, erro = chama("resumo_execucao_pdv", nil)
	if erro || !strings.Contains(txt, "Material de ponto de venda") {
		t.Fatalf("resumo_execucao_pdv: %v %s", erro, txt)
	}
	// a chave só de leitura não mexe no funil
	s2 := h.sessaoMCPNome(t, c.x.admin, "Leitura CRM F3", "mcp:read")
	res, _ := s2.CallTool(ctx, &mcp.CallToolParams{Name: "criar_oportunidade", Arguments: map[string]any{"titulo": "x", "cliente_id": c.clientes[0]}})
	if res == nil || !res.IsError {
		t.Fatal("a chave só de leitura criou oportunidade")
	}
}

func TestIsolamentoCRMFase3(t *testing.T) {
	h := setup(t)
	a := novoCenarioRotas(t, h, "CRM F3 Iso A")
	b := novoCenarioRotas(t, h, "CRM F3 Iso B")
	camp, it := campanhaExec(t, a)
	expect(t, a.vend.do("POST", "/v1/crm-campo/oportunidades", map[string]any{"titulo": "Da A", "cliente_id": a.clientes[0], "valor": "10"}), 201)
	exec := uuid.NewString()
	expect(t, a.vend.do("POST", "/v1/campo/execucoes", map[string]any{"id": exec, "campanha_id": camp, "cliente_id": a.clientes[0], "status": "concluida", "iniciada_em": time.Now().UTC().Format(time.RFC3339),
		"concluida_em": time.Now().UTC().Format(time.RFC3339), "respostas": respostasExec(it, "")}), 200)
	fid := uuid.NewString()
	expect(t, a.vend.do("POST", "/v1/campo/execucoes/"+exec+"/fotos/"+fid, map[string]any{"foto": jpegMini, "tirada_em": time.Now().UTC().Format(time.RFC3339)}), 200)

	// o papel da aplicação, sem empresa definida, não enxerga nenhuma linha das tabelas novas
	for _, tabela := range []string{"crm_oport_etapas", "crm_oportunidades", "crm_exec_campanhas", "crm_exec_itens", "crm_execucoes", "crm_exec_respostas", "crm_exec_fotos"} {
		var n int
		if err := h.db.App.QueryRow(context.Background(), `SELECT count(*) FROM `+tabela).Scan(&n); err != nil || n != 0 {
			t.Fatalf("%s sem empresa: %d %v", tabela, n, err)
		}
	}
	// a empresa B não vê nada da A
	if rl := b.ger.do("GET", "/v1/crm-campo/oportunidades", nil); rl.M()["total"] != float64(0) {
		t.Fatalf("B viu oportunidades da A: %s", rl.Body)
	}
	if rl := b.ger.do("GET", "/v1/crm-campo/execucoes", nil); rl.M()["total"] != float64(0) {
		t.Fatalf("B viu execuções da A: %s", rl.Body)
	}
	if strings.Contains(string(b.ger.do("GET", "/v1/crm-campo/execucao/campanhas", nil).Body), "Campanha de café") {
		t.Fatal("B viu a campanha da A")
	}
	expect(t, b.ger.do("GET", "/v1/crm-campo/execucoes/"+exec, nil), 404)
	expect(t, b.ger.do("GET", "/v1/crm-campo/execucoes/"+exec+"/fotos/"+fid, nil), 404)
	expect(t, b.ger.do("POST", "/v1/crm-campo/oportunidades", map[string]any{"titulo": "x", "cliente_id": a.clientes[0]}), 422)
	// e a FK composta amarra cada linha à empresa dos dois lados
	if _, err := h.db.Sys.Exec(context.Background(), `INSERT INTO crm_oportunidades(tenant_id, titulo, pessoa_id, vendedor_id, etapa_id)
		SELECT t.id, 'x', e.pessoa_id, e.vendedor_id, e.etapa_id FROM tenants t, (SELECT o.pessoa_id, o.vendedor_id, o.etapa_id FROM crm_oportunidades o LIMIT 1) e
		WHERE t.id <> (SELECT tenant_id FROM funcionarios WHERE id = e.vendedor_id) LIMIT 1`); err == nil {
		t.Fatal("uma oportunidade cruzou empresas")
	}
	if _, err := h.db.Sys.Exec(context.Background(), fmt.Sprintf(`INSERT INTO crm_exec_fotos(id, tenant_id, execucao_id, foto, foto_tipo)
		SELECT gen_random_uuid(), t.id, '%s', 'x'::bytea, 'image/jpeg' FROM tenants t WHERE t.id <> (SELECT tenant_id FROM funcionarios WHERE id = '%s') LIMIT 1`, exec, a.vendID)); err == nil {
		t.Fatal("uma foto cruzou empresas")
	}
}

// Reenvios simultâneos do mesmo id (a fila sem sinal repete quando a resposta se perde) nunca dão 500 nem duplicam.
func TestCRMExecucaoReenviosSimultaneos(t *testing.T) {
	h := setup(t)
	c := novoCenarioRotas(t, h, "CRM F3 Concorrencia")
	camp, it := campanhaExec(t, c)
	exec, foto := uuid.NewString(), uuid.NewString()
	corpo := map[string]any{"id": exec, "campanha_id": camp, "cliente_id": c.clientes[0], "status": "concluida", "iniciada_em": time.Now().UTC().Format(time.RFC3339),
		"concluida_em": time.Now().UTC().Format(time.RFC3339), "respostas": respostasExec(it, "Ponta de gôndola da campanha")}
	roda := func(chamada func() resp) {
		var wg sync.WaitGroup
		codigos := make([]int, 8)
		for i := range codigos {
			wg.Add(1)
			go func() {
				defer wg.Done()
				codigos[i] = chamada().Status
			}()
		}
		wg.Wait()
		for _, st := range codigos {
			if st != 200 {
				t.Fatalf("reenvio simultâneo: %v", codigos)
			}
		}
	}
	roda(func() resp { return c.vend.do("POST", "/v1/campo/execucoes", corpo) })
	if n := contar(t, h, `SELECT count(*) FROM crm_execucoes WHERE id = $1`, exec); n != 1 {
		t.Fatalf("execuções: %d", n)
	}
	if n := contar(t, h, `SELECT count(*) FROM crm_exec_respostas WHERE execucao_id = $1`, exec); n != 5 {
		t.Fatalf("respostas: %d", n)
	}
	roda(func() resp {
		return c.vend.do("POST", "/v1/campo/execucoes/"+exec+"/fotos/"+foto, map[string]any{"foto": jpegMini, "tirada_em": time.Now().UTC().Format(time.RFC3339)})
	})
	if n := contar(t, h, `SELECT count(*) FROM crm_exec_fotos WHERE execucao_id = $1`, exec); n != 1 {
		t.Fatalf("fotos: %d", n)
	}
	// o mesmo id com outro cliente ou campanha é conflito, não erro de servidor
	outro := map[string]any{"id": exec, "campanha_id": camp, "cliente_id": c.clientes[1], "status": "rascunho", "iniciada_em": time.Now().UTC().Format(time.RFC3339), "respostas": []any{}}
	expect(t, c.vend.do("POST", "/v1/campo/execucoes", outro), 409)
	// a foto de outra execução com o mesmo id também
	exec2 := uuid.NewString()
	expect(t, c.vend.do("POST", "/v1/campo/execucoes", map[string]any{"id": exec2, "campanha_id": camp, "cliente_id": c.clientes[0], "status": "rascunho", "iniciada_em": time.Now().UTC().Format(time.RFC3339), "respostas": []any{}}), 200)
	expect(t, c.vend.do("POST", "/v1/campo/execucoes/"+exec2+"/fotos/"+foto, map[string]any{"foto": jpegMini, "tirada_em": time.Now().UTC().Format(time.RFC3339)}), 409)
}

func TestCRMMoverMesmaEtapaEPedidoDoVendedor(t *testing.T) {
	h := setup(t)
	c := novoCenarioRotas(t, h, "CRM F3 Mover")
	_, bID := funcionarioComAcesso(t, h, c.x.admin, "Vendedor B Mover", []string{"rotas.visitar", "cadastros.clientes.ver"}, []string{c.x.lojaA})
	ganho := etapaDe(t, c.vend, "Ganho")
	r := c.vend.do("POST", "/v1/crm-campo/oportunidades", map[string]any{"titulo": "Negócio", "cliente_id": c.clientes[0], "valor": "100"})
	expect(t, r, 201)
	id := r.M()["id"].(string)
	// o pedido de outro vendedor do mesmo cliente não liga ao negócio do vendedor; o gestor (rotas.editar) pode
	ped := c.venda(t, h, c.clientes[0], 7101, 1, "100.00")
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE pedidos SET vendedor_id = $2 WHERE id = $1`, ped, bID); err != nil {
		t.Fatal(err)
	}
	expect(t, c.vend.do("POST", "/v1/crm-campo/oportunidades/"+id+"/mover", map[string]any{"etapa_id": ganho, "pedido_id": ped}), 422)
	expect(t, c.vend.do("POST", "/v1/crm-campo/oportunidades/"+id+"/mover", map[string]any{"etapa_id": ganho}), 200)
	expect(t, c.vend.do("POST", "/v1/crm-campo/oportunidades/"+id+"/pedido", map[string]any{"pedido_id": ped}), 422)
	expect(t, c.ger.do("POST", "/v1/crm-campo/oportunidades/"+id+"/pedido", map[string]any{"pedido_id": ped}), 200)
	// mover para a etapa em que já está não muda nada (a data do ganho continua a mesma)
	var antes, depois string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT ganha_em::text FROM crm_oportunidades WHERE id = $1`, id).Scan(&antes); err != nil {
		t.Fatal(err)
	}
	expect(t, c.vend.do("POST", "/v1/crm-campo/oportunidades/"+id+"/mover", map[string]any{"etapa_id": ganho}), 200)
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT ganha_em::text FROM crm_oportunidades WHERE id = $1`, id).Scan(&depois); err != nil || antes != depois || antes == "" {
		t.Fatalf("a data do ganho mudou: %q -> %q (%v)", antes, depois, err)
	}
}
