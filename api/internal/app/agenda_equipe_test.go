package app_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// AG-08: agenda da equipe. Atribuir tarefa, convidar para compromisso, aceitar ou recusar, concluir, avisos no sino e disponibilidade.

type equipeAg struct {
	dono, alvo, outro, semPerm, outraLoja *client
	idDono, idAlvo, idOutro, idOutraLoja  string
	lojaA, lojaB                          string
	admin                                 *client
}

func novaEquipeAg(t *testing.T, h *harness, nome string) equipeAg {
	t.Helper()
	x := novoCenarioLojas(t, h, nome)
	e := equipeAg{admin: x.admin, lojaA: x.lojaA, lojaB: x.lojaB}
	e.dono = usuarioComLojas(t, h, x.admin, "Dono Eq", []string{"agenda.ver", "agenda.editar", "agenda.atribuir", "agenda.equipe.ver", "config.chaves_api"}, []string{x.lojaA})
	e.alvo = usuarioComLojas(t, h, x.admin, "Alvo Eq", []string{"agenda.ver", "agenda.editar", "config.chaves_api"}, []string{x.lojaA})
	e.outro = usuarioComLojas(t, h, x.admin, "Outro Eq", []string{"agenda.ver", "agenda.editar"}, []string{x.lojaA})
	e.semPerm = usuarioComLojas(t, h, x.admin, "Sem Atribuir", []string{"agenda.ver", "agenda.editar", "agenda.equipe.ver"}, []string{x.lojaA})
	e.outraLoja = usuarioComLojas(t, h, x.admin, "Outra Loja", []string{"agenda.ver", "agenda.editar"}, []string{x.lojaB})
	var pessoas []struct{ ID, Nome string }
	x.admin.do("GET", "/v1/agenda/pessoas", nil).JSON(&pessoas)
	for _, p := range pessoas {
		switch p.Nome {
		case "Usuário Dono Eq":
			e.idDono = p.ID
		case "Usuário Alvo Eq":
			e.idAlvo = p.ID
		case "Usuário Outro Eq":
			e.idOutro = p.ID
		case "Usuário Outra Loja":
			e.idOutraLoja = p.ID
		}
	}
	if e.idDono == "" || e.idAlvo == "" || e.idOutro == "" || e.idOutraLoja == "" {
		t.Fatalf("pessoas da equipe: %+v", pessoas)
	}
	return e
}

type itemEq struct {
	ID            string `json:"id"`
	Titulo        string `json:"titulo"`
	Concluido     bool   `json:"concluido"`
	Ocupado       bool   `json:"ocupado"`
	MeuPapel      string `json:"meu_papel"`
	MinhaResposta string `json:"minha_resposta"`
	PodeConcluir  bool   `json:"pode_concluir"`
	Participantes []struct {
		UserID   string `json:"user_id"`
		Papel    string `json:"papel"`
		Resposta string `json:"resposta"`
	} `json:"participantes"`
}

func itensEq(t *testing.T, c *client, query string) []itemEq {
	t.Helper()
	r := c.do("GET", "/v1/agenda?camadas=meus&"+query, nil)
	expect(t, r, 200)
	var v struct{ Itens []itemEq }
	r.JSON(&v)
	return v.Itens
}

func acharEq(its []itemEq, titulo string) *itemEq {
	for i := range its {
		if its[i].Titulo == titulo {
			return &its[i]
		}
	}
	return nil
}

func avisosAg(c *client) (total int, titulos []string) {
	var n struct {
		Total int
		Items []struct{ Titulo string }
	}
	c.do("GET", "/v1/notificacoes?categoria=agenda", nil).JSON(&n)
	for _, i := range n.Items {
		titulos = append(titulos, i.Titulo)
	}
	return n.Total, titulos
}

func TestAgendaEquipeAtribuirTarefa(t *testing.T) {
	h := setup(t)
	e := novaEquipeAg(t, h, "Agenda Atribuir")
	q := fmt.Sprintf("de=%s&ate=%s", diaRelogio(0), diaRelogio(4))
	tarefa := map[string]any{"tipo": "tarefa", "titulo": "Conferir o caixa", "inicio": horaAg(1, 9, 0), "loja_id": e.lojaA, "visibilidade": "privado"}

	// Quem não tem agenda.atribuir não atribui; quem não tem acesso à loja do item não recebe.
	semPerm := map[string]any{"tipo": "tarefa", "titulo": "Sem permissão", "inicio": horaAg(1, 9, 0), "atribuir_a": e.idAlvo}
	expect(t, e.semPerm.do("POST", "/v1/agenda/itens", semPerm), 403)
	tarefa["atribuir_a"] = e.idOutraLoja
	expect(t, e.dono.do("POST", "/v1/agenda/itens", tarefa), 422)
	if its := itensEq(t, e.dono, q); acharEq(its, "Conferir o caixa") != nil {
		t.Fatal("a tarefa recusada não deveria ter sido gravada")
	}

	// Atribui a quem tem acesso: aparece na agenda de quem recebeu (mesmo sendo privada), pendente, e o sino avisa.
	tarefa["atribuir_a"] = e.idAlvo
	r := e.dono.do("POST", "/v1/agenda/itens", tarefa)
	expect(t, r, 201)
	id := r.M()["id"].(string)
	its := itensEq(t, e.alvo, q)
	it := acharEq(its, "Conferir o caixa")
	if it == nil || it.Ocupado || it.MeuPapel != "atribuido" || it.MinhaResposta != "pendente" || !it.PodeConcluir {
		t.Fatalf("a tarefa deveria aparecer pendente e inteira para quem recebeu: %+v", its)
	}
	if n, ts := avisosAg(e.alvo); n != 1 || !strings.Contains(ts[0], "atribuiu uma tarefa a você") || !strings.HasPrefix(ts[0], "Usuário Dono Eq") {
		t.Fatalf("sino de quem recebeu: %d %v", n, ts)
	}
	// Quem não participa continua sem ver o item privado; a equipe o vê como «Ocupado».
	if acharEq(itensEq(t, e.outro, q), "Conferir o caixa") != nil {
		t.Fatal("outra pessoa viu a tarefa atribuída")
	}
	expect(t, e.outro.do("GET", "/v1/agenda/itens/"+id, nil), 404)
	if o := itensEq(t, e.semPerm, q+"&escopo=equipe"); acharEq(o, "Conferir o caixa") != nil {
		t.Fatal("o privado vazou para a equipe")
	}
	// O dono vê o andamento (resposta de cada um).
	var dono itemEq
	e.dono.do("GET", "/v1/agenda/itens/"+id, nil).JSON(&dono)
	if len(dono.Participantes) != 2 || dono.Participantes[0].Papel != "dono" || dono.Participantes[1].Papel != "atribuido" || dono.Participantes[1].Resposta != "pendente" {
		t.Fatalf("andamento para o dono: %+v", dono.Participantes)
	}

	// Quem recebeu conclui (e reabre), mas não altera nem exclui; só o dono apaga.
	expect(t, e.alvo.do("PATCH", "/v1/agenda/itens/"+id, map[string]any{"titulo": "Trocado"}), 403)
	expect(t, e.alvo.do("DELETE", "/v1/agenda/itens/"+id, nil), 403)
	expect(t, e.alvo.do("PUT", "/v1/agenda/itens/"+id+"/participantes", map[string]any{}), 403)
	expect(t, e.outro.do("POST", "/v1/agenda/itens/"+id+"/concluir", map[string]any{}), 403)
	r = e.alvo.do("POST", "/v1/agenda/itens/"+id+"/concluir", map[string]any{"resultado": "feito"})
	expect(t, r, 200)
	if !r.M()["concluido"].(bool) {
		t.Fatalf("concluir: %s", r.Body)
	}
	if !acharEq(itensEq(t, e.dono, q), "Conferir o caixa").Concluido {
		t.Fatal("o dono deveria ver a tarefa concluída")
	}
	expect(t, e.alvo.do("POST", "/v1/agenda/itens/"+id+"/reabrir", nil), 200)

	// Recusar tira a tarefa da agenda de quem recusou e avisa quem atribuiu.
	r = e.alvo.do("POST", "/v1/agenda/itens/"+id+"/resposta", map[string]any{"resposta": "recusado"})
	expect(t, r, 200)
	if acharEq(itensEq(t, e.alvo, q), "Conferir o caixa") != nil {
		t.Fatal("a tarefa recusada deveria sair da agenda de quem recusou")
	}
	if n, ts := avisosAg(e.dono); n != 1 || !strings.Contains(ts[0], "recusou a tarefa") {
		t.Fatalf("sino do dono: %d %v", n, ts)
	}
	e.dono.do("GET", "/v1/agenda/itens/"+id, nil).JSON(&dono)
	if dono.Participantes[1].Resposta != "recusado" {
		t.Fatalf("o dono deveria ver a recusa: %+v", dono.Participantes)
	}
	expect(t, e.alvo.do("POST", "/v1/agenda/itens/"+id+"/concluir", map[string]any{}), 403)
	// Responder de novo com a mesma resposta não avisa outra vez; aceitar volta a agenda.
	expect(t, e.alvo.do("POST", "/v1/agenda/itens/"+id+"/resposta", map[string]any{"resposta": "recusado"}), 200)
	expect(t, e.alvo.do("POST", "/v1/agenda/itens/"+id+"/resposta", map[string]any{"resposta": "aceito"}), 200)
	if it := acharEq(itensEq(t, e.alvo, q), "Conferir o caixa"); it == nil || it.MinhaResposta != "aceito" {
		t.Fatal("a tarefa aceita deveria voltar à agenda")
	}
	if n, ts := avisosAg(e.dono); n != 1 || !strings.Contains(ts[0], "aceitou a tarefa") {
		t.Fatalf("o aviso de resposta é um só por pessoa e traz a última: %d %v", n, ts)
	}
	// Quem não foi convidado não responde.
	expect(t, e.outro.do("POST", "/v1/agenda/itens/"+id+"/resposta", map[string]any{"resposta": "aceito"}), 404)

	// Reatribuir troca quem recebe; remover tira a tarefa de quem tinha. Só o dono apaga.
	expect(t, e.dono.do("PUT", "/v1/agenda/itens/"+id+"/participantes", map[string]any{"atribuir_a": e.idOutro}), 200)
	if acharEq(itensEq(t, e.alvo, q), "Conferir o caixa") != nil || acharEq(itensEq(t, e.outro, q), "Conferir o caixa") == nil {
		t.Fatal("reatribuir deveria mover a tarefa para a outra pessoa")
	}
	if n, ts := avisosAg(e.alvo); n != 2 || !strings.Contains(ts[0]+ts[1], "removeu você de Conferir o caixa") {
		t.Fatalf("quem perdeu a tarefa deveria ser avisado: %d %v", n, ts)
	}
	// Mudar a loja para uma a que o participante não tem acesso é recusado.
	expect(t, e.dono.do("PATCH", "/v1/agenda/itens/"+id, map[string]any{"loja_id": e.lojaB}), 422)
	expect(t, e.dono.do("PUT", "/v1/agenda/itens/"+id+"/participantes", map[string]any{"convidados": []string{e.idAlvo}}), 422)
	expect(t, e.dono.do("DELETE", "/v1/agenda/itens/"+id, nil), 204)
	if acharEq(itensEq(t, e.outro, q), "Conferir o caixa") != nil {
		t.Fatal("excluída pelo dono, some de todos")
	}
}

func TestAgendaEquipeConvidarEDisponibilidade(t *testing.T) {
	h := setup(t)
	e := novaEquipeAg(t, h, "Agenda Convidar")
	q := fmt.Sprintf("de=%s&ate=%s", diaRelogio(0), diaRelogio(4))
	dia := diaRelogio(2)
	// O dono marca 09:00-11:00 (privado) com o alvo convidado; o alvo tem ainda 10:00-12:00 (se sobrepõe) e o outro, 14:00-15:00.
	r := e.dono.do("POST", "/v1/agenda/itens", map[string]any{"tipo": "compromisso", "titulo": "Reunião fechada", "inicio": horaAg(2, 9, 0), "fim": horaAg(2, 11, 0),
		"visibilidade": "privado", "loja_id": e.lojaA, "convidados": []string{e.idAlvo, e.idOutro}})
	expect(t, r, 201)
	id := r.M()["id"].(string)
	expect(t, e.alvo.do("POST", "/v1/agenda/itens", map[string]any{"tipo": "compromisso", "titulo": "Dentista", "inicio": horaAg(2, 10, 0), "fim": horaAg(2, 12, 0)}), 201)
	expect(t, e.outro.do("POST", "/v1/agenda/itens", map[string]any{"tipo": "compromisso", "titulo": "Banco", "inicio": horaAg(2, 14, 0), "fim": horaAg(2, 15, 0)}), 201)
	// Convidar quem não tem acesso à loja do item é recusado.
	expect(t, e.dono.do("PUT", "/v1/agenda/itens/"+id+"/participantes", map[string]any{"convidados": []string{e.idAlvo, e.idOutro, e.idOutraLoja}}), 422)

	// O convidado vê o compromisso inteiro (mesmo privado), pendente; o sino avisa.
	it := acharEq(itensEq(t, e.alvo, q), "Reunião fechada")
	if it == nil || it.Ocupado || it.MeuPapel != "participante" || it.MinhaResposta != "pendente" || it.PodeConcluir {
		t.Fatalf("convite: %+v", it)
	}
	if n, ts := avisosAg(e.alvo); n != 1 || !strings.Contains(ts[0], "convidou você para um compromisso") {
		t.Fatalf("sino do convidado: %d %v", n, ts)
	}
	// Quem foi convidado não conclui nem apaga (compromisso não conclui, e só o dono apaga).
	expect(t, e.alvo.do("DELETE", "/v1/agenda/itens/"+id, nil), 403)
	// A recusa do outro tira o compromisso da agenda e da disponibilidade dele.
	expect(t, e.outro.do("POST", "/v1/agenda/itens/"+id+"/resposta", map[string]any{"resposta": "recusado"}), 200)
	if n, ts := avisosAg(e.dono); n != 1 || !strings.Contains(ts[0], "recusou o convite") {
		t.Fatalf("sino do dono: %d %v", n, ts)
	}

	ids := e.idDono + "," + e.idAlvo + "," + e.idOutro
	var disp struct {
		Dia     string
		Pessoas []struct {
			UserID     string `json:"user_id"`
			OcupadoMin int    `json:"ocupado_min"`
			Faixas     []struct {
				Inicio, Fim string
			}
		}
	}
	r = e.dono.do("GET", "/v1/agenda/disponibilidade?dia="+dia+"&pessoas="+ids, nil)
	expect(t, r, 200)
	r.JSON(&disp)
	min := map[string]int{}
	faixas := map[string]int{}
	for _, p := range disp.Pessoas {
		min[p.UserID], faixas[p.UserID] = p.OcupadoMin, len(p.Faixas)
	}
	// Dono: 09-11 (120 min). Alvo: 09-11 e 10-12 se juntam em 09-12 (180 min, 1 faixa). Outro: recusou a reunião, só 14-15 (60 min).
	if min[e.idDono] != 120 || min[e.idAlvo] != 180 || faixas[e.idAlvo] != 1 || min[e.idOutro] != 60 {
		t.Fatalf("disponibilidade: %s", r.Body)
	}
	if strings.Contains(string(r.Body), "Reunião") || strings.Contains(string(r.Body), "Dentista") {
		t.Fatalf("a disponibilidade não mostra títulos: %s", r.Body)
	}
	// Sem pessoas, vale a própria. Ver outra pessoa exige agenda.equipe.ver.
	r = e.alvo.do("GET", "/v1/agenda/disponibilidade?dia="+dia, nil)
	expect(t, r, 200)
	expect(t, e.alvo.do("GET", "/v1/agenda/disponibilidade?dia="+dia+"&pessoas="+e.idDono, nil), 403)
	expect(t, e.dono.do("GET", "/v1/agenda/disponibilidade?dia=ontem", nil), 422)
	// O gestor vê o privado como «Ocupado» na equipe e o convidado aparece nas pessoas escolhidas.
	v := itensEq(t, e.semPerm, q+"&escopo=equipe&pessoas="+e.idAlvo)
	oc := 0
	for _, i := range v {
		if i.Ocupado {
			oc++
		}
		if i.Titulo == "Reunião fechada" {
			t.Fatal("o privado vazou")
		}
	}
	if oc != 1 {
		t.Fatalf("o alvo deveria ter 1 item ocupado (a reunião privada): %+v", v)
	}
}

// Item com repetição: a resposta do convite vale para a série inteira; concluir segue por ocorrência.
func TestAgendaEquipeSerieRepetida(t *testing.T) {
	h := setup(t)
	e := novaEquipeAg(t, h, "Agenda Serie Equipe")
	r := e.dono.do("POST", "/v1/agenda/itens", map[string]any{"tipo": "tarefa", "titulo": "Fechar o caixa", "inicio": horaAg(1, 18, 0), "repetir": "FREQ=DAILY;COUNT=5", "atribuir_a": e.idAlvo, "loja_id": e.lojaA})
	expect(t, r, 201)
	id := r.M()["id"].(string)
	its := ocorrenciasDe(t, e.alvo, diaRelogio(0), diaRelogio(6), "")
	if len(its) != 5 {
		t.Fatalf("o alvo deveria ver as 5 ocorrências: %s", resumoOc(its))
	}
	expect(t, e.alvo.do("POST", "/v1/agenda/itens/"+id+"/concluir", map[string]any{"ocorrencia": diaRelogio(2)}), 200)
	expect(t, e.alvo.do("POST", "/v1/agenda/itens/"+id+"/concluir", map[string]any{}), 422) // a série não conclui
	expect(t, e.alvo.do("PATCH", "/v1/agenda/itens/"+id, map[string]any{"titulo": "X"}), 403)
	feitos := 0
	for _, o := range ocorrenciasDe(t, e.dono, diaRelogio(0), diaRelogio(6), "") {
		if o.Concluido {
			feitos++
		}
	}
	if feitos != 1 {
		t.Fatalf("o dono deveria ver 1 ocorrência concluída: %d", feitos)
	}
	// Recusar tira a série toda do alvo.
	expect(t, e.alvo.do("POST", "/v1/agenda/itens/"+id+"/resposta", map[string]any{"resposta": "recusado"}), 200)
	if its := ocorrenciasDe(t, e.alvo, diaRelogio(0), diaRelogio(6), ""); len(its) != 0 {
		t.Fatalf("a série recusada sai da agenda: %s", resumoOc(its))
	}
	if its := ocorrenciasDe(t, e.dono, diaRelogio(0), diaRelogio(6), ""); len(its) != 5 {
		t.Fatalf("o dono segue com a série: %s", resumoOc(its))
	}
}

func TestMCPAgendaEquipe(t *testing.T) {
	h := setup(t)
	e := novaEquipeAg(t, h, "Agenda MCP Equipe")
	s := h.sessaoMCP(t, e.dono, "mcp:read", "mcp:write")
	ctx := context.Background()
	res, _ := s.CallTool(ctx, &mcp.CallToolParams{Name: "criar_tarefa", Arguments: map[string]any{"titulo": "Tarefa do agente", "prazo": diaRelogio(1), "atribuir_a": e.idAlvo}})
	if res.IsError || !strings.Contains(textoMCP(res), `"atribuido"`) {
		t.Fatalf("criar_tarefa com atribuir_a: %s", textoMCP(res))
	}
	id := strings.Split(strings.Split(textoMCP(res), `"id":"`)[1], `"`)[0]
	if it := acharEq(itensEq(t, e.alvo, fmt.Sprintf("de=%s&ate=%s", diaRelogio(0), diaRelogio(3))), "Tarefa do agente"); it == nil {
		t.Fatal("a tarefa do agente deveria aparecer para quem recebeu")
	}
	// Responder pela chave de quem recebeu (a chave age como a pessoa).
	s2 := h.sessaoMCP(t, e.alvo, "mcp:read", "mcp:write")
	res, _ = s2.CallTool(ctx, &mcp.CallToolParams{Name: "responder_convite_agenda", Arguments: map[string]any{"id": id, "resposta": "recusado"}})
	if res.IsError || !strings.Contains(textoMCP(res), `"minha_resposta":"recusado"`) {
		t.Fatalf("responder_convite_agenda: %s", textoMCP(res))
	}
	res, _ = s.CallTool(ctx, &mcp.CallToolParams{Name: "disponibilidade_agenda", Arguments: map[string]any{"dia": diaRelogio(1)}})
	if res.IsError {
		t.Fatalf("disponibilidade_agenda: %s", textoMCP(res))
	}
	// Chave só de leitura não atribui nem responde.
	s3 := h.sessaoMCP(t, e.dono)
	res, _ = s3.CallTool(ctx, &mcp.CallToolParams{Name: "criar_tarefa", Arguments: map[string]any{"titulo": "Não", "prazo": diaRelogio(1), "atribuir_a": e.idAlvo}})
	if !res.IsError {
		t.Fatalf("chave só de leitura não atribui: %s", textoMCP(res))
	}
}

// Isolamento (AG-08): outra empresa não vê nem usa participantes, e a FK composta barra o vínculo entre empresas.
func TestIsolamentoAgendaParticipantes(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Agenda Part A")
	b, _ := h.empresa("Agenda Part B")
	ctx := context.Background()
	var tenantA, tenantB, userA, userB string
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM tenants WHERE nome = 'Agenda Part A'`).Scan(&tenantA)
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM tenants WHERE nome = 'Agenda Part B'`).Scan(&tenantB)
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM users WHERE tenant_id = $1`, tenantA).Scan(&userA)
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM users WHERE tenant_id = $1`, tenantB).Scan(&userB)
	r := a.do("POST", "/v1/agenda/itens", map[string]any{"tipo": "tarefa", "titulo": "Da A", "inicio": horaAg(1, 9, 0)})
	expect(t, r, 201)
	idA := r.M()["id"].(string)
	// Atribuir a alguém de outra empresa: a pessoa não existe para a A.
	expect(t, a.do("PUT", "/v1/agenda/itens/"+idA+"/participantes", map[string]any{"atribuir_a": userB}), 422)
	// A B não responde nem atribui na tarefa da A.
	expect(t, b.do("POST", "/v1/agenda/itens/"+idA+"/resposta", map[string]any{"resposta": "aceito"}), 404)
	expect(t, b.do("PUT", "/v1/agenda/itens/"+idA+"/participantes", map[string]any{}), 404)
	// FK composta: o participante da B não aponta para item da A, nem a pessoa da A entra como participante da B.
	_, err := h.db.Sys.Exec(ctx, `INSERT INTO agenda_participantes (tenant_id, item_id, user_id, papel) VALUES ($1, $2, $3, 'atribuido')`, tenantB, idA, userB)
	if err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta do item deveria barrar: %v", err)
	}
	_, err = h.db.Sys.Exec(ctx, `INSERT INTO agenda_participantes (tenant_id, item_id, user_id, papel) VALUES ($1, $2, $3, 'atribuido')`, tenantA, idA, userB)
	if err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta da pessoa deveria barrar: %v", err)
	}
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO agenda_participantes (tenant_id, item_id, user_id, papel) VALUES ($1, $2, $3, 'participante')`, tenantA, idA, userA); err != nil {
		t.Fatalf("participante válido: %v", err)
	}
	for _, tabela := range []string{"agenda_participantes"} {
		var n int
		if err := h.db.App.QueryRow(ctx, `SELECT count(*) FROM `+tabela).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 0 {
			t.Fatalf("RLS falhou em %s: %d linhas sem tenant", tabela, n)
		}
	}
}

// «Este e os próximos» divide a série: quem participa continua nas ocorrências novas, com a resposta que deu.
func TestAgendaEquipeDivisaoDaSerieMantemParticipantes(t *testing.T) {
	h := setup(t)
	e := novaEquipeAg(t, h, "Agenda Serie Divide")
	r := e.dono.do("POST", "/v1/agenda/itens", map[string]any{"tipo": "tarefa", "titulo": "Ronda", "inicio": horaAg(1, 18, 0), "repetir": "FREQ=DAILY;COUNT=6", "atribuir_a": e.idAlvo, "loja_id": e.lojaA})
	expect(t, r, 201)
	id := r.M()["id"].(string)
	expect(t, e.alvo.do("POST", "/v1/agenda/itens/"+id+"/resposta", map[string]any{"resposta": "aceito"}), 200)
	expect(t, e.dono.do("PATCH", "/v1/agenda/itens/"+id, map[string]any{"titulo": "Ronda nova", "escopo": "esta_e_proximas", "ocorrencia": diaRelogio(4)}), 200)
	q := fmt.Sprintf("de=%s&ate=%s&camadas=meus", diaRelogio(0), diaRelogio(8))
	novas := 0
	for _, it := range itensEq(t, e.alvo, q) {
		if it.Titulo == "Ronda nova" {
			novas++
			if it.MeuPapel != "atribuido" || it.MinhaResposta != "aceito" || !it.PodeConcluir {
				t.Fatalf("participação perdida na série nova: %+v", it)
			}
		}
	}
	if novas != 3 {
		t.Fatalf("o alvo deveria ver as 3 ocorrências da série nova: %d", novas)
	}
}
