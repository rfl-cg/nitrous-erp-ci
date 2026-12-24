package app_test

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// CRM-G15: campos personalizados (motor de campos extras) em cliente, oportunidade e prospecção; etapas que exigem campos e checklist.

func campoCRM(t *testing.T, c *client, entidade, nome, tipo string, extra map[string]any) string {
	t.Helper()
	body := map[string]any{"entidade": entidade, "nome": nome, "tipo": tipo}
	for k, v := range extra {
		body[k] = v
	}
	r := c.do("POST", "/v1/campos-extras", body)
	expect(t, r, 201)
	return r.M()["id"].(string)
}

func TestCRMCamposPersonalizadosValidacaoEFiltro(t *testing.T) {
	h := setup(t)
	c := novoCenarioRotas(t, h, "CRM G15 Campos")
	seg := campoCRM(t, c.ger, "oportunidade", "Segmento", "lista", map[string]any{"opcoes": []string{"Varejo", "Atacado"}, "filtravel": true})
	qtd := campoCRM(t, c.ger, "oportunidade", "Pontos de venda", "numero", map[string]any{"filtravel": true})
	assin := campoCRM(t, c.ger, "oportunidade", "Contrato assinado", "sim_nao", map[string]any{"filtravel": true})
	data := campoCRM(t, c.ger, "oportunidade", "Visita técnica", "data", nil)
	obs := campoCRM(t, c.ger, "oportunidade", "Concorrente atual", "texto", nil) // não filtrável
	// o vendedor (sem rotas.editar) não define campos
	expect(t, c.vend.do("POST", "/v1/campos-extras", map[string]any{"entidade": "oportunidade", "nome": "X", "tipo": "texto"}), 403)

	nova := func(extras map[string]any) resp {
		return c.vend.do("POST", "/v1/crm-campo/oportunidades", map[string]any{"titulo": "Gôndola", "cliente_id": c.clientes[0], "campos_extras": extras})
	}
	// validação por tipo
	expect(t, nova(map[string]any{seg: "Indústria"}), 422)
	expect(t, nova(map[string]any{qtd: "muitos"}), 422)
	expect(t, nova(map[string]any{assin: "talvez"}), 422)
	expect(t, nova(map[string]any{data: "03/12/2026"}), 422)
	r := nova(map[string]any{seg: "Varejo", qtd: "12", assin: true, data: "2026-12-10", obs: "Marca X", "inexistente": "lixo"})
	expect(t, r, 201)
	ex := r.M()["campos_extras"].(map[string]any)
	if ex[seg] != "Varejo" || ex[qtd] != float64(12) || ex[assin] != true || ex[data] != "2026-12-10" || ex[obs] != "Marca X" || len(ex) != 5 {
		t.Fatalf("campos_extras gravados: %v", ex)
	}
	expect(t, nova(map[string]any{seg: "Atacado", assin: false}), 201)
	expect(t, nova(nil), 201)

	// filtro: só campos marcados como filtráveis; o resto responde 422 com a explicação
	total := func(q string) float64 {
		r := c.vend.do("GET", "/v1/crm-campo/oportunidades?"+q, nil)
		expect(t, r, 200)
		return r.M()["total"].(float64)
	}
	f := func(par string) string { return "campo=" + url.QueryEscape(par) }
	if n := total(f(seg + ":Varejo")); n != 1 {
		t.Fatalf("filtro lista: %v", n)
	}
	if n := total(f(assin + ":não")); n != 1 {
		t.Fatalf("filtro sim/não: %v", n)
	}
	if n := total(f(qtd+":12") + "&" + f(seg+":Varejo")); n != 1 {
		t.Fatalf("filtro combinado: %v", n)
	}
	if n := total(f(qtd+":13") + "&" + f(seg+":Varejo")); n != 0 {
		t.Fatalf("filtro combinado sem resultado: %v", n)
	}
	r = c.vend.do("GET", "/v1/crm-campo/oportunidades?"+f(obs+":Marca X"), nil)
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "Concorrente atual") {
		t.Fatalf("a mensagem deveria citar o campo: %s", r.Body)
	}
	expect(t, c.vend.do("GET", "/v1/crm-campo/oportunidades?"+f("00000000-0000-0000-0000-000000000000:x"), nil), 422)

	// exportação com uma coluna por campo
	r = c.ger.do("GET", "/v1/crm-campo/oportunidades/exportar?formato=csv", nil)
	expect(t, r, 200)
	csv := string(r.Body)
	if !strings.Contains(csv, "Segmento") || !strings.Contains(csv, "Pontos de venda") || !strings.Contains(csv, "Varejo") || !strings.Contains(csv, "10/12/2026") || !strings.Contains(csv, "Sim") {
		t.Fatalf("csv sem os campos personalizados: %s", csv)
	}

	// editar mantém os valores quando a edição não fala deles; com campos_extras, troca
	mantida := c.vend.do("POST", "/v1/crm-campo/oportunidades", map[string]any{"titulo": "Para editar", "cliente_id": c.clientes[1], "campos_extras": map[string]any{seg: "Atacado"}})
	expect(t, mantida, 201)
	id := mantida.M()["id"].(string)
	expect(t, c.vend.do("PUT", "/v1/crm-campo/oportunidades/"+id, map[string]any{"titulo": "Editada", "cliente_id": c.clientes[1]}), 200)
	if g := c.vend.do("GET", "/v1/crm-campo/oportunidades/"+id, nil).M()["campos_extras"].(map[string]any); g[seg] != "Atacado" {
		t.Fatalf("a edição apagou os campos: %v", g)
	}
	expect(t, c.vend.do("PUT", "/v1/crm-campo/oportunidades/"+id, map[string]any{"titulo": "Editada", "cliente_id": c.clientes[1], "campos_extras": map[string]any{seg: "Varejo"}}), 200)
	if g := c.vend.do("GET", "/v1/crm-campo/oportunidades/"+id, nil).M()["campos_extras"].(map[string]any); g[seg] != "Varejo" {
		t.Fatalf("a edição não trocou o campo: %v", g)
	}

	// cliente: campo filtrável na lista e coluna na exportação
	cs := campoCRM(t, c.x.admin, "cliente", "Rede", "texto", map[string]any{"filtravel": true})
	cx := campoCRM(t, c.x.admin, "cliente", "Obs interna", "texto", nil)
	expect(t, c.x.admin.do("PUT", "/v1/clientes/"+c.clientes[0], clienteComExtras(t, c.x.admin, c.clientes[0], map[string]any{cs: "Rede Sul", cx: "x"})), 200)
	rl := c.x.admin.do("GET", "/v1/clientes?"+f(cs+":Rede Sul"), nil)
	expect(t, rl, 200)
	if rl.M()["total"] != float64(1) {
		t.Fatalf("filtro de cliente por campo extra: %s", rl.Body)
	}
	if it := rl.M()["items"].([]any)[0].(map[string]any); it["campos_extras"].(map[string]any)[cs] != "Rede Sul" {
		t.Fatalf("a lista deveria trazer os campos extras (coluna): %v", it)
	}
	expect(t, c.x.admin.do("GET", "/v1/clientes?"+f(cx+":x"), nil), 422)
	re := c.x.admin.do("GET", "/v1/clientes/exportar?formato=csv", nil)
	expect(t, re, 200)
	if !strings.Contains(string(re.Body), "Rede Sul") || !strings.Contains(string(re.Body), "Rede") {
		t.Fatalf("exportação de clientes sem o campo extra: %s", re.Body)
	}

	// prospecção: campo na criação, filtro na lista
	pc := campoCRM(t, c.x.admin, "prospeccao", "Tem balcão refrigerado", "sim_nao", map[string]any{"filtravel": true})
	in := entradaProspeccao("Mercadinho G15", -38.60)
	in["campos_extras"] = map[string]any{pc: true}
	expect(t, c.x.admin.do("POST", prospecURL, in), 200)
	in2 := entradaProspeccao("Outro G15", -38.70)
	expect(t, c.x.admin.do("POST", prospecURL, in2), 200)
	rp := c.x.admin.do("GET", prospecURL+"?"+f(pc+":sim"), nil)
	expect(t, rp, 200)
	if itens := rp.M()["items"].([]any); len(itens) != 1 || itens[0].(map[string]any)["nome"] != "Mercadinho G15" {
		t.Fatalf("filtro de prospecção: %s", rp.Body)
	}
	bad := entradaProspeccao("Inválida", -38.80)
	bad["campos_extras"] = map[string]any{pc: "talvez"}
	expect(t, c.x.admin.do("POST", prospecURL, bad), 422)
}

func r0id(t *testing.T, c *client) string {
	t.Helper()
	r := c.do("GET", "/v1/crm-campo/oportunidades", nil)
	expect(t, r, 200)
	return r.M()["items"].([]any)[0].(map[string]any)["id"].(string)
}

// clienteComExtras monta o corpo do PUT do cliente (os campos editáveis da leitura) com os campos extras trocados.
func clienteComExtras(t *testing.T, c *client, id string, extras map[string]any) map[string]any {
	t.Helper()
	r := c.do("GET", "/v1/clientes/"+id, nil)
	expect(t, r, 200)
	m := r.M()
	return map[string]any{"tipo_pessoa": m["tipo_pessoa"], "nome": m["nome"], "vendedor_id": m["vendedor_id"], "enderecos": m["enderecos"], "campos_extras": extras, "versao": m["atualizado_em"]}
}

func TestCRMEtapaExigenteBloqueiaEntrada(t *testing.T) {
	h := setup(t)
	c := novoCenarioRotas(t, h, "CRM G15 Etapa")
	seg := campoCRM(t, c.ger, "oportunidade", "Segmento", "texto", nil)
	prazo := campoCRM(t, c.ger, "oportunidade", "Prazo do contrato", "numero", nil)
	negoc := etapaDe(t, c.ger, "Negociação")

	r := c.ger.do("PUT", "/v1/crm-campo/oportunidade-etapas/"+negoc, map[string]any{"nome": "Negociação", "campos_exigidos": []string{seg, prazo}, "checklist": []map[string]any{{"texto": "Proposta enviada"}, {"texto": "Decisor identificado"}}})
	expect(t, r, 200)
	if len(r.M()["campos_exigidos"].([]any)) != 2 || len(r.M()["checklist"].([]any)) != 2 {
		t.Fatalf("etapa: %v", r.M())
	}
	itens := r.M()["checklist"].([]any)
	idProposta, idDecisor := itens[0].(map[string]any)["id"].(string), itens[1].(map[string]any)["id"].(string)
	if idProposta == "" || idDecisor == "" || idProposta == idDecisor {
		t.Fatalf("os itens do checklist deveriam ter id estável: %v", itens)
	}
	// só campos da oportunidade e da própria empresa
	cli := campoCRM(t, c.x.admin, "cliente", "Rede", "texto", nil)
	expect(t, c.ger.do("PUT", "/v1/crm-campo/oportunidade-etapas/"+negoc, map[string]any{"nome": "Negociação", "campos_exigidos": []string{cli}}), 422)
	// o vendedor não configura etapa
	expect(t, c.vend.do("PUT", "/v1/crm-campo/oportunidade-etapas/"+negoc, map[string]any{"nome": "Negociação", "checklist": []map[string]any{}}), 403)

	o := c.vend.do("POST", "/v1/crm-campo/oportunidades", map[string]any{"titulo": "Contrato de reposição", "cliente_id": c.clientes[0]})
	expect(t, o, 201)
	id := o.M()["id"].(string)
	mover := func(body map[string]any) resp {
		body["etapa_id"] = negoc
		return c.vend.do("POST", "/v1/crm-campo/oportunidades/"+id+"/mover", body)
	}
	// sem nada: a mensagem diz o que falta, campo e item pelo nome
	r = mover(map[string]any{})
	expect(t, r, 422)
	for _, esperado := range []string{"Segmento", "Prazo do contrato", "Proposta enviada", "Decisor identificado"} {
		if !strings.Contains(string(r.Body), esperado) {
			t.Fatalf("a mensagem deveria citar %q: %s", esperado, r.Body)
		}
	}
	// só o campo, sem o checklist
	expect(t, mover(map[string]any{"campos_extras": map[string]any{seg: "Varejo", prazo: 12}}), 422)
	// o checklist parcial também não passa
	expect(t, mover(map[string]any{"campos_extras": map[string]any{seg: "Varejo", prazo: 12}, "checklist": []string{idProposta}}), 422)
	if g := c.vend.do("GET", "/v1/crm-campo/oportunidades/"+id, nil).M(); g["etapa"] != "Proposta" || len(g["campos_extras"].(map[string]any)) != 0 {
		t.Fatalf("o bloqueio não pode mudar nada: %v", g)
	}
	// completo: entra e grava os campos (e o que foi cumprido fica guardado por id)
	r = mover(map[string]any{"campos_extras": map[string]any{seg: "Varejo", prazo: 12}, "checklist": []string{idProposta, idDecisor}})
	expect(t, r, 200)
	if r.M()["etapa"] != "Negociação" || r.M()["campos_extras"].(map[string]any)[seg] != "Varejo" {
		t.Fatalf("mover: %v", r.M())
	}
	var cumpridas string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT exigencias_cumpridas::text FROM crm_oportunidades WHERE id = $1`, id).Scan(&cumpridas); err != nil || !strings.Contains(cumpridas, idProposta) || !strings.Contains(cumpridas, idDecisor) || !strings.Contains(cumpridas, "Varejo") {
		t.Fatalf("o cumprimento da etapa deveria ficar guardado com os ids: %v %s", err, cumpridas)
	}
	// renomear o texto mantém o id (o histórico não se perde)
	rr := c.ger.do("PUT", "/v1/crm-campo/oportunidade-etapas/"+negoc, map[string]any{"nome": "Negociação", "checklist": []map[string]any{{"id": idProposta, "texto": "Proposta enviada ao decisor"}, {"id": idDecisor, "texto": "Decisor identificado"}}})
	expect(t, rr, 200)
	if rr.M()["checklist"].([]any)[0].(map[string]any)["id"] != idProposta {
		t.Fatalf("o id do item deveria ser mantido: %v", rr.M()["checklist"])
	}
	// abrir já numa etapa exigente também exige (etapa explícita)
	expect(t, c.vend.do("POST", "/v1/crm-campo/oportunidades", map[string]any{"titulo": "Direto", "cliente_id": c.clientes[1], "etapa_id": negoc}), 422)
	expect(t, c.vend.do("POST", "/v1/crm-campo/oportunidades", map[string]any{"titulo": "Direto", "cliente_id": c.clientes[1], "etapa_id": negoc, "campos_extras": map[string]any{seg: "Varejo", prazo: 3}, "checklist": []string{idProposta, idDecisor}}), 201)
	// campos já preenchidos antes não precisam vir de novo; outra etapa sem exigência continua livre
	perdido := etapaDe(t, c.ger, "Perdido")
	expect(t, c.vend.do("POST", "/v1/crm-campo/oportunidades/"+id+"/mover", map[string]any{"etapa_id": perdido, "perda_obs": "Sem verba"}), 200)
	expect(t, mover(map[string]any{"checklist": []string{idProposta, idDecisor}}), 200)
	// tirar a exigência libera
	expect(t, c.ger.do("PUT", "/v1/crm-campo/oportunidade-etapas/"+negoc, map[string]any{"nome": "Negociação", "campos_exigidos": []string{}, "checklist": []map[string]any{}}), 200)
}

func TestCRMCamposPersonalizadosMCP(t *testing.T) {
	h := setup(t)
	c := novoCenarioRotas(t, h, "CRM G15 MCP")
	seg := campoCRM(t, c.ger, "oportunidade", "Segmento", "texto", map[string]any{"filtravel": true})
	negoc := etapaDe(t, c.ger, "Negociação")
	rp := c.ger.do("PUT", "/v1/crm-campo/oportunidade-etapas/"+negoc, map[string]any{"nome": "Negociação", "campos_exigidos": []string{seg}, "checklist": []map[string]any{{"texto": "Proposta enviada"}}})
	expect(t, rp, 200)
	idItem := rp.M()["checklist"].([]any)[0].(map[string]any)["id"].(string)

	s := h.sessaoMCPNome(t, c.x.admin, "Agente G15", "mcp:read", "mcp:write")
	ctx := context.Background()
	chama := func(nome string, args map[string]any) (string, bool) {
		res, err := s.CallTool(ctx, &mcp.CallToolParams{Name: nome, Arguments: args})
		if err != nil {
			t.Fatalf("%s: %v", nome, err)
		}
		return textoMCP(res), res.IsError
	}
	txt, erro := chama("listar_campos_extras", map[string]any{"entidade": "oportunidade"})
	if erro || !strings.Contains(txt, "Segmento") || !strings.Contains(txt, seg) || !strings.Contains(strings.ReplaceAll(txt, " ", ""), `"filtravel":true`) {
		t.Fatalf("listar_campos_extras da oportunidade: %v %s", erro, txt)
	}
	// o agente também cria e edita o campo da oportunidade (e a edição não apaga a marca «filtrável»)
	txt, erro = chama("salvar_campo_extra", map[string]any{"entidade": "oportunidade", "nome": "Canal", "tipo": "sim_nao", "filtravel": true})
	if erro || !strings.Contains(strings.ReplaceAll(txt, " ", ""), `"filtravel":true`) {
		t.Fatalf("salvar_campo_extra sim_nao filtrável: %v %s", erro, txt)
	}
	txt, erro = chama("criar_oportunidade", map[string]any{"titulo": "Via agente", "cliente_id": c.clientes[0], "vendedor_id": c.vendID, "campos_extras": map[string]any{seg: "Atacado"}})
	if erro || !strings.Contains(txt, "Atacado") {
		t.Fatalf("criar_oportunidade com campos: %v %s", erro, txt)
	}
	id := r0id(t, c.ger)
	txt, erro = chama("mover_oportunidade", map[string]any{"id": id, "etapa_id": negoc})
	if !erro || !strings.Contains(txt, "Proposta enviada") {
		t.Fatalf("a etapa exigente deveria bloquear pelo MCP e dizer o item: %v %s", erro, txt)
	}
	if txt, erro = chama("mover_oportunidade", map[string]any{"id": id, "etapa_id": negoc, "checklist": []string{idItem}}); erro || !strings.Contains(txt, "Negociação") {
		t.Fatalf("mover com checklist: %v %s", erro, txt)
	}
	if txt, erro = chama("listar_oportunidades", map[string]any{"campo": []string{seg + ":Atacado"}}); erro || !strings.Contains(txt, "Via agente") {
		t.Fatalf("listar_oportunidades com filtro: %v %s", erro, txt)
	}
	if txt, erro = chama("listar_oportunidades", map[string]any{"campo": []string{seg + ":Outro"}}); erro || strings.Contains(txt, "Via agente") {
		t.Fatalf("filtro deveria excluir: %v %s", erro, txt)
	}
	// chave só de leitura não grava campos
	s2 := h.sessaoMCPNome(t, c.x.admin, "Leitura G15")
	res, _ := s2.CallTool(ctx, &mcp.CallToolParams{Name: "criar_oportunidade", Arguments: map[string]any{"titulo": "x", "cliente_id": c.clientes[0], "campos_extras": map[string]any{seg: "y"}}})
	if res == nil || !res.IsError {
		t.Fatal("a chave só de leitura gravou campos personalizados")
	}
}

func TestIsolamentoCRMCamposPersonalizados(t *testing.T) {
	h := setup(t)
	a := novoCenarioRotas(t, h, "CRM G15 Iso A")
	b := novoCenarioRotas(t, h, "CRM G15 Iso B")
	seg := campoCRM(t, a.ger, "oportunidade", "Segmento A", "texto", map[string]any{"filtravel": true})
	expect(t, a.vend.do("POST", "/v1/crm-campo/oportunidades", map[string]any{"titulo": "Da A", "cliente_id": a.clientes[0], "campos_extras": map[string]any{seg: "Varejo"}}), 201)
	// a empresa B não vê a definição, não filtra nem exige o campo da A, e seu valor não vaza
	if strings.Contains(string(b.ger.do("GET", "/v1/campos-extras", nil).Body), "Segmento A") {
		t.Fatal("B viu a definição da A")
	}
	expect(t, b.ger.do("GET", "/v1/crm-campo/oportunidades?campo="+url.QueryEscape(seg+":Varejo"), nil), 422)
	expect(t, b.ger.do("PUT", "/v1/crm-campo/oportunidade-etapas/"+etapaDe(t, b.ger, "Negociação"), map[string]any{"nome": "Negociação", "campos_exigidos": []string{seg}}), 422)
	o := b.vend.do("POST", "/v1/crm-campo/oportunidades", map[string]any{"titulo": "Da B", "cliente_id": b.clientes[0], "campos_extras": map[string]any{seg: "x"}})
	expect(t, o, 201)
	if len(o.M()["campos_extras"].(map[string]any)) != 0 {
		t.Fatalf("o campo da A foi gravado na B: %v", o.M())
	}
	// o papel da aplicação, sem empresa, não enxerga as definições nem as linhas
	for _, tabela := range []string{"campos_extras", "crm_oportunidades", "crm_oport_etapas", "prospeccoes"} {
		var n int
		if err := h.db.App.QueryRow(context.Background(), `SELECT count(*) FROM `+tabela).Scan(&n); err != nil || n != 0 {
			t.Fatalf("%s sem empresa: %d %v", tabela, n, err)
		}
	}
}

func TestCRMCampoObrigatorioDepoisNaoTravaOportunidadeAntiga(t *testing.T) {
	h := setup(t)
	c := novoCenarioRotas(t, h, "CRM G15 Obrigatorio")
	o := c.vend.do("POST", "/v1/crm-campo/oportunidades", map[string]any{"titulo": "Antiga", "cliente_id": c.clientes[0]})
	expect(t, o, 201)
	id := o.M()["id"].(string)
	// o campo vira obrigatório depois: a oportunidade antiga continua editável e movível (só vale ao abrir ou no campo tocado)
	campoCRM(t, c.ger, "oportunidade", "Segmento", "texto", map[string]any{"obrigatorio": true})
	negoc := etapaDe(t, c.ger, "Negociação")
	expect(t, c.vend.do("PUT", "/v1/crm-campo/oportunidades/"+id, map[string]any{"titulo": "Antiga 2", "cliente_id": c.clientes[0]}), 200)
	expect(t, c.vend.do("POST", "/v1/crm-campo/oportunidades/"+id+"/mover", map[string]any{"etapa_id": negoc}), 200)
	// abrir uma nova sem o campo obrigatório não passa
	expect(t, c.vend.do("POST", "/v1/crm-campo/oportunidades", map[string]any{"titulo": "Nova", "cliente_id": c.clientes[0]}), 422)
}

func TestCRMFiltroDataEProspeccaoOfflineSemObrigatorio(t *testing.T) {
	h := setup(t)
	c := novoCenarioRotas(t, h, "CRM G15 Data")
	dt := campoCRM(t, c.ger, "oportunidade", "Visita técnica", "data", map[string]any{"filtravel": true})
	expect(t, c.vend.do("GET", "/v1/crm-campo/oportunidades?campo="+url.QueryEscape(dt+":amanhã"), nil), 422)
	expect(t, c.vend.do("GET", "/v1/crm-campo/oportunidades?campo="+url.QueryEscape(dt+":2026-12-10"), nil), 200)
	// prospecção vinda da fila sem sinal: campo que virou obrigatório não barra o cadastro (o tipo continua conferido)
	po := campoCRM(t, c.x.admin, "prospeccao", "Balcão", "texto", map[string]any{"obrigatorio": true})
	expect(t, c.x.admin.do("POST", prospecURL, entradaProspeccao("Sem campo", -38.90)), 200)
	_ = po
}

// financeiro-55: o filtro de número lê em português nas listas de cadastro e do CRM: «1.000» é mil, não um.
func TestCRMCamposFiltroNumeroEmPortugues(t *testing.T) {
	h := setup(t)
	c := novoCenarioRotas(t, h, "Filtro milhar")
	opo := campoCRM(t, c.ger, "oportunidade", "Pontos de venda", "numero", map[string]any{"filtravel": true})
	cli := campoCRM(t, c.x.admin, "cliente", "Funcionários", "numero", map[string]any{"filtravel": true})
	for nome, valor := range map[string]string{"Um": "1", "Mil": "1000", "Mil e meio": "1000.5", "Um e meio": "1.5"} {
		expect(t, c.x.admin.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PJ", "nome": nome, "razao_social": nome + " Ltda", "campos_extras": map[string]any{cli: valor}}), 201)
		expect(t, c.vend.do("POST", "/v1/crm-campo/oportunidades", map[string]any{"titulo": nome, "cliente_id": c.clientes[0], "campos_extras": map[string]any{opo: valor}}), 201)
	}
	for digitado, quer := range map[string]string{"1.000": "Mil", "1000": "Mil", "1.000,50": "Mil e meio", "1": "Um", "1.5": "Um e meio", "1,5": "Um e meio"} {
		for rota, par := range map[string][2]string{"/v1/clientes": {cli, "nome"}, "/v1/crm-campo/oportunidades": {opo, "titulo"}} {
			r := c.x.admin.do("GET", rota+"?campo="+url.QueryEscape(par[0]+":"+digitado), nil)
			expect(t, r, 200)
			m := r.M()
			itens, _ := m["items"].([]any)
			if len(itens) != 1 || itens[0].(map[string]any)[par[1]] != quer {
				t.Errorf("%s com «%s»: queria só %q, veio %s", rota, digitado, quer, r.Body)
			}
		}
	}
	// a vírgula do valor não separa filtros; repetidos ou juntos por vírgula, todos valem
	rede := campoCRM(t, c.x.admin, "cliente", "Rede", "texto", map[string]any{"filtravel": true})
	expect(t, c.x.admin.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PJ", "nome": "Com vírgula", "razao_social": "Com vírgula Ltda",
		"campos_extras": map[string]any{cli: "7", rede: "Silva, Filho"}}), 201)
	p := func(par string) string { return "campo=" + url.QueryEscape(par) }
	for q, quer := range map[string]float64{
		p(rede + ":Silva, Filho"):                      1,
		p(cli+":7") + "&" + p(rede+":Silva, Filho"):    1,
		p(cli+":1") + "&" + p(rede+":Silva, Filho"):    0,
		p(cli + ":7," + rede + ":Silva, Filho"):        1,
		p(cli + ":1," + rede + ":Silva, Filho"):        0,
		p(rede+":Silva, Filho") + "&" + p(cli+":1000"): 0,
	} {
		r := c.x.admin.do("GET", "/v1/clientes?"+q, nil)
		expect(t, r, 200)
		if r.M()["total"] != quer {
			t.Errorf("%s: queria %v, veio %s", q, quer, r.Body)
		}
	}
	for _, ruim := range []string{"mil", "1.000.00", "1e3"} {
		expect(t, c.x.admin.do("GET", "/v1/clientes?campo="+url.QueryEscape(cli+":"+ruim), nil), 422)
	}
}
