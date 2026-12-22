package app_test

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"nitrous/api/internal/platform/db/dbtest"
	"nitrous/api/internal/platform/mail"
)

// MCP-39: as ferramentas novas da Agenda e do pacote do contador. As leituras devolvem o que o HTTP devolve (é o mesmo service), as
// escritas passam pela fila de aprovação do MCP e cada empresa só vê as suas coisas. Usa os ajudantes de agenda_test.go,
// agenda_origem_test.go, pacote_contador_test.go, mcp_aprovacao_test.go e mcp_leitura_dominios_test.go.

func TestAgendaMCPParidade(t *testing.T) {
	h := setup(t)
	o := montarOrigensAgenda(t, h, "Agenda MCP Paridade A")
	c := o.x.admin
	colega := usuarioComLojas(t, h, c, "Colega MCP Agenda", []string{"agenda.ver", "agenda.editar"}, []string{o.x.lojaA})
	_ = colega
	regrasMCP(t, c, true, map[string]string{"sistema": "liberar"})
	ag, _ := novoAgente(t, h, c, "Agente agenda")

	tarefa := mapaMCP(t, ag, "criar_tarefa", map[string]any{"titulo": "Cobrar fornecedor", "prazo": diaRelogio(1), "origem_tipo": "lancamento", "origem_id": o.ids["lancamento"]})
	idTarefa := tarefa["id"].(string)
	comp := mapaMCP(t, ag, "criar_compromisso", map[string]any{"titulo": "Reunião de metas", "inicio": horaAg(2, 10, 0), "fim": horaAg(2, 11, 0), "local": "Sala 1", "lembrete_min": 30})
	idComp := comp["id"].(string)

	// ver_item_agenda = GET /agenda/itens/{id}
	got, err := chamarMCP(ag.s, "ver_item_agenda", map[string]any{"id": idTarefa})
	if err != nil {
		t.Fatal(err)
	}
	if want := jsonHTTP(t, c, "/v1/agenda/itens/"+idTarefa); !reflect.DeepEqual(normalizaJSON(got), normalizaJSON(want)) {
		t.Fatalf("ver_item_agenda difere do HTTP:\nmcp:  %v\nhttp: %v", got, want)
	}
	if _, err := chamarMCP(ag.s, "ver_item_agenda", map[string]any{"id": "nao-e-uuid"}); err == nil {
		t.Fatal("id inválido devia ser recusado")
	}

	// agenda_por_origem = GET /agenda/origem
	got, err = chamarMCP(ag.s, "agenda_por_origem", map[string]any{"origem_tipo": "lancamento", "origem_id": o.ids["lancamento"]})
	if err != nil {
		t.Fatal(err)
	}
	if want := jsonHTTP(t, c, "/v1/agenda/origem?origem_tipo=lancamento&origem_id="+o.ids["lancamento"]); !reflect.DeepEqual(normalizaJSON(got), normalizaJSON(want)) || len(got.(map[string]any)["itens"].([]any)) != 1 {
		t.Fatalf("agenda_por_origem difere do HTTP:\nmcp:  %v\nhttp: %v", got, want)
	}
	if _, err := chamarMCP(ag.s, "agenda_por_origem", map[string]any{"origem_tipo": "pedido", "origem_id": o.ids["item"]}); err == nil {
		t.Fatal("origem_tipo desconhecido devia ser recusado")
	}

	// pessoas_da_agenda = GET /agenda/pessoas (a lista vem dentro de «pessoas»)
	got, err = chamarMCP(ag.s, "pessoas_da_agenda", map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	if want := jsonHTTP(t, c, "/v1/agenda/pessoas"); !reflect.DeepEqual(normalizaJSON(got.(map[string]any)["pessoas"]), normalizaJSON(want)) {
		t.Fatalf("pessoas_da_agenda difere do HTTP:\nmcp:  %v\nhttp: %v", got, want)
	}
	idColega := ""
	for _, p := range got.(map[string]any)["pessoas"].([]any) {
		if m := p.(map[string]any); strings.Contains(m["nome"].(string), "Colega MCP Agenda") {
			idColega = m["id"].(string)
		}
	}
	if idColega == "" {
		t.Fatalf("o colega não aparece nas pessoas da agenda: %v", got)
	}

	// alterar_item_agenda: muda só o que veio; reagendar manda início e fim; erros são os do HTTP
	m := mapaMCP(t, ag, "alterar_item_agenda", map[string]any{"id": idComp, "titulo": "Reunião de metas (nova)", "local": "Sala 2", "inicio": horaAg(3, 14, 0), "fim": horaAg(3, 15, 0), "visibilidade": "privado", "sem_lembrete": true})
	if m["titulo"] != "Reunião de metas (nova)" || m["local"] != "Sala 2" || m["visibilidade"] != "privado" || m["dia_todo"] != false {
		t.Fatalf("alterar_item_agenda: %v", m)
	}
	if hm := jsonHTTP(t, c, "/v1/agenda/itens/"+idComp).(map[string]any); hm["titulo"] != "Reunião de metas (nova)" || hm["local"] != "Sala 2" {
		t.Fatalf("o HTTP não vê a alteração do MCP: %v", hm)
	}
	m = mapaMCP(t, ag, "alterar_item_agenda", map[string]any{"id": idComp, "inicio": diaRelogio(4), "sem_fim": true}) // só o dia: vira dia todo
	if m["dia_todo"] != true {
		t.Fatalf("AAAA-MM-DD sem dia_todo vira dia inteiro: %v", m)
	}
	for nome, args := range map[string]map[string]any{
		"início fora do formato": {"id": idComp, "inicio": "amanhã"},
		"loja inválida":          {"id": idComp, "loja_id": "nao-e-uuid"},
	} {
		if _, err := chamarMCP(ag.s, "alterar_item_agenda", args); err == nil {
			t.Errorf("alterar_item_agenda (%s) devia ser recusado", nome)
		}
	}

	// concluir e reabrir
	if m = mapaMCP(t, ag, "concluir_item_agenda", map[string]any{"id": idTarefa}); m["concluido"] != true {
		t.Fatalf("concluir: %v", m)
	}
	if m = mapaMCP(t, ag, "reabrir_item_agenda", map[string]any{"id": idTarefa}); m["concluido"] != false {
		t.Fatalf("reabrir_item_agenda: %v", m)
	}

	// adiar_item_agenda: 1 a 1440 minutos, e item concluído não adia
	if m = mapaMCP(t, ag, "adiar_item_agenda", map[string]any{"id": idTarefa, "minutos": 15}); m["id"] != idTarefa {
		t.Fatalf("adiar_item_agenda: %v", m)
	}
	for _, min := range []int{0, 1441} {
		if _, err := chamarMCP(ag.s, "adiar_item_agenda", map[string]any{"id": idTarefa, "minutos": min}); err == nil {
			t.Errorf("%d minutos devia ser recusado", min)
		}
	}
	mapaMCP(t, ag, "concluir_item_agenda", map[string]any{"id": idTarefa})
	if _, err := chamarMCP(ag.s, "adiar_item_agenda", map[string]any{"id": idTarefa, "minutos": 10}); err == nil {
		t.Fatal("item concluído não adia o aviso")
	}
	mapaMCP(t, ag, "reabrir_item_agenda", map[string]any{"id": idTarefa})

	// atribuir_item_agenda: a tarefa vai para o colega; a lista de convidados do compromisso substitui a atual
	m = mapaMCP(t, ag, "atribuir_item_agenda", map[string]any{"id": idTarefa, "atribuir_a": idColega})
	if !strings.Contains(fmt.Sprint(m), idColega) {
		t.Fatalf("a tarefa não ficou atribuída ao colega: %v", m)
	}
	m = mapaMCP(t, ag, "atribuir_item_agenda", map[string]any{"id": idComp, "convidados": []string{idColega}})
	if !strings.Contains(fmt.Sprint(m), idColega) {
		t.Fatalf("o colega não foi convidado: %v", m)
	}
	if _, err := chamarMCP(ag.s, "atribuir_item_agenda", map[string]any{"id": idComp, "convidados": []string{"nao-e-uuid"}}); err == nil {
		t.Fatal("convidado inválido devia ser recusado")
	}

	// ver_estado_agenda_ical: sem link, depois do link gerado pela pessoa na tela; a resposta nunca leva o token
	got, err = chamarMCP(ag.s, "ver_estado_agenda_ical", map[string]any{})
	if err != nil || got.(map[string]any)["ativo"] != false {
		t.Fatalf("estado do link antes de gerar: %v %v", got, err)
	}
	r := c.do("POST", "/v1/agenda/ical", nil)
	expect(t, r, 201)
	link := r.M()["url"].(string)
	token := strings.TrimSuffix(link[strings.LastIndex(link, "/")+1:], ".ics")
	got, err = chamarMCP(ag.s, "ver_estado_agenda_ical", map[string]any{})
	if err != nil || got.(map[string]any)["ativo"] != true || strings.Contains(fmt.Sprint(got.(map[string]any)), token) {
		t.Fatalf("estado do link depois de gerar (e sem o token): %v %v", got, err)
	}
	// gerar e revogar o link não existem como ferramenta (o link é segredo)
	for _, proibida := range []string{"gerar_agenda_ical", "revogar_agenda_ical", "gerar_link_agenda_ical"} {
		if _, err := chamarMCP(ag.s, proibida, map[string]any{}); err == nil {
			t.Fatalf("%s não pode existir no MCP", proibida)
		}
	}

	// a chave só de leitura lê, mas não grava (escrita, aprovação e exclusão ficam de fora)
	leitor, _ := novoAgente(t, h, c, "Agenda só leitura", "mcp:read")
	mapaMCP(t, leitor, "ver_item_agenda", map[string]any{"id": idComp})
	mapaMCP(t, leitor, "ver_estado_agenda_ical", map[string]any{})
	for nome, args := range map[string]map[string]any{
		"alterar_item_agenda":  {"id": idComp, "titulo": "Não deve"},
		"reabrir_item_agenda":  {"id": idTarefa},
		"adiar_item_agenda":    {"id": idTarefa, "minutos": 5},
		"atribuir_item_agenda": {"id": idTarefa, "atribuir_a": idColega},
		"excluir_item_agenda":  {"id": idComp},
	} {
		if r := leitor.chama(nome, args); !r.IsError {
			t.Errorf("a chave mcp:read não pode chamar %s", nome)
		}
	}

	// excluir_item_agenda: com a classe em «pedir», fica pendente e só sai depois da aprovação
	regrasMCP(t, c, true, map[string]string{"sistema": "pedir"})
	pid := pendenteDe(t, ag.chama("excluir_item_agenda", map[string]any{"id": idComp}))
	expect(t, c.do("GET", "/v1/agenda/itens/"+idComp, nil), 200)
	expect(t, c.do("POST", "/v1/aprovacoes-mcp/"+pid+"/aprovar", map[string]any{}), 200)
	expect(t, c.do("GET", "/v1/agenda/itens/"+idComp, nil), 404)
	if _, err := chamarMCP(ag.s, "ver_item_agenda", map[string]any{"id": idComp}); err == nil {
		t.Fatal("o item excluído não pode mais ser visto")
	}
	// série: escopo e ocorrência valem como no HTTP (so_esta pede a ocorrência)
	regrasMCP(t, c, true, map[string]string{"sistema": "liberar"})
	serie := mapaMCP(t, ag, "criar_compromisso", map[string]any{"titulo": "Daily MCP", "inicio": horaAg(1, 9, 0), "repetir": "FREQ=DAILY;COUNT=3"})["id"].(string)
	if _, err := chamarMCP(ag.s, "excluir_item_agenda", map[string]any{"id": serie, "escopo": "so_esta"}); err == nil {
		t.Fatal("so_esta sem ocorrência devia ser recusado")
	}
	if m = mapaMCP(t, ag, "excluir_item_agenda", map[string]any{"id": serie}); m["excluido"] != true {
		t.Fatalf("excluir a série inteira: %v", m)
	}

	// isolamento: a empresa B não vê nem mexe no item da A
	b, _ := h.empresa("Agenda MCP Paridade B")
	regrasMCP(t, b, true, map[string]string{"sistema": "liberar"})
	agB, _ := novoAgente(t, h, b, "Agente agenda B")
	for nome, args := range map[string]map[string]any{
		"ver_item_agenda":      {"id": idTarefa},
		"alterar_item_agenda":  {"id": idTarefa, "titulo": "Invadido"},
		"reabrir_item_agenda":  {"id": idTarefa},
		"adiar_item_agenda":    {"id": idTarefa, "minutos": 5},
		"atribuir_item_agenda": {"id": idTarefa, "atribuir_a": idColega},
		"excluir_item_agenda":  {"id": idTarefa},
	} {
		if r := agB.chama(nome, args); !r.IsError {
			t.Errorf("a empresa B conseguiu chamar %s na tarefa da A: %s", nome, textoMCP(r))
		}
	}
	if r := agB.chama("agenda_por_origem", map[string]any{"origem_tipo": "lancamento", "origem_id": o.ids["lancamento"]}); !r.IsError {
		t.Errorf("a empresa B listou as tarefas do lançamento da A: %s", textoMCP(r))
	}
	if got, err := chamarMCP(agB.s, "ver_estado_agenda_ical", map[string]any{}); err != nil || got.(map[string]any)["ativo"] != false {
		t.Fatalf("a empresa B viu o link da A: %v %v", got, err)
	}
	if hm := jsonHTTP(t, c, "/v1/agenda/itens/"+idTarefa).(map[string]any); hm["titulo"] != "Cobrar fornecedor" {
		t.Fatalf("a tarefa da A mudou: %v", hm)
	}
}

func TestPacoteContadorMCPParidade(t *testing.T) {
	h := setup(t)
	c := semearPacote(t, h, "Pacote MCP Paridade")
	adm := c.x.admin
	regrasMCP(t, adm, true, map[string]string{"sistema": "pedir"})
	ag, _ := novoAgente(t, h, adm, "Agente pacote paridade")

	// um pacote pronto, gerado pelo HTTP (sem e-mail de destino)
	r := adm.do("POST", "/v1/fiscal/pacote-contador", map[string]any{"mes": mesPacote})
	expect(t, r, 200)
	id := r.M()["id"].(string)
	esperarPacote(t, adm, id)

	// ver_pacote_contador = GET /fiscal/pacote-contador/{id}: traz o nome e o tamanho do ZIP, nunca o arquivo
	got, err := chamarMCP(ag.s, "ver_pacote_contador", map[string]any{"id": id})
	if err != nil {
		t.Fatal(err)
	}
	want := jsonHTTP(t, adm, "/v1/fiscal/pacote-contador/"+id)
	if !reflect.DeepEqual(normalizaJSON(got), normalizaJSON(want)) {
		t.Fatalf("ver_pacote_contador difere do HTTP:\nmcp:  %v\nhttp: %v", got, want)
	}
	if m := got.(map[string]any); m["status"] != "pronto" || m["nome_arquivo"] == "" || m["bytes"] == nil || m["arquivo_disponivel"] != true {
		t.Fatalf("ver_pacote_contador: %v", m)
	}
	if _, err := chamarMCP(ag.s, "ver_pacote_contador", map[string]any{"id": "nao-e-uuid"}); err == nil {
		t.Fatal("id inválido devia ser recusado")
	}
	// o ZIP e a configuração do envio automático não viram ferramenta
	for _, proibida := range []string{"baixar_pacote_contador", "ler_config_pacote_contador", "salvar_config_pacote_contador"} {
		if _, err := chamarMCP(ag.s, proibida, map[string]any{}); err == nil {
			t.Fatalf("%s não pode existir no MCP", proibida)
		}
	}

	// reenviar_pacote_contador: sem e-mail de destino, recusa; nada sai
	pid := pendenteDe(t, ag.chama("reenviar_pacote_contador", map[string]any{"id": id}))
	antes := len(h.app.Mail.(*mail.Memoria).Todas())
	pedido := adm.do("POST", "/v1/aprovacoes-mcp/"+pid+"/aprovar", map[string]any{}).M()
	if pedido["estado"] != "falhou" || !strings.Contains(strings.ToLower(pedido["erro_execucao"].(string)), "e-mail de destino") {
		t.Fatalf("pacote sem e-mail de destino devia recusar o reenvio: %v", pedido)
	}
	if depois := len(h.app.Mail.(*mail.Memoria).Todas()); depois != antes {
		t.Fatalf("o reenvio recusado mandou e-mail (%d -> %d)", antes, depois)
	}

	// com o destino gravado (como depois de um enviar), o pedido espera uma pessoa e só então o e-mail sai ao mesmo endereço
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE pacotes_contador SET email_para = 'contador@escritorio.nitrous.test', envio_status = 'falhou', envio_erro = 'Caixa cheia' WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	pid = pendenteDe(t, ag.chama("reenviar_pacote_contador", map[string]any{"id": id}))
	if n := len(emailsPara(h, "contador@escritorio.nitrous.test", "Pacote do contador")); n != 0 {
		t.Fatalf("o e-mail não pode sair antes da aprovação: %d", n)
	}
	expect(t, adm.do("POST", "/v1/aprovacoes-mcp/"+pid+"/aprovar", map[string]any{}), 200)
	var ms int
	dbtest.Esperar(t, func() bool {
		ms = len(emailsPara(h, "contador@escritorio.nitrous.test", "Pacote do contador"))
		return ms == 1
	}, 5*time.Second, func() string { return "o e-mail do reenvio não saiu" }, 100*time.Millisecond)
	if p := jsonHTTP(t, adm, "/v1/fiscal/pacote-contador/"+id).(map[string]any); p["situacao"] != "enviado" {
		t.Fatalf("situação depois do reenvio: %v", p)
	}

	// a chave só de leitura vê o pacote, mas não reenvia
	leitor, _ := novoAgente(t, h, adm, "Pacote só leitura", "mcp:read")
	mapaMCP(t, leitor, "ver_pacote_contador", map[string]any{"id": id})
	if res := leitor.chama("reenviar_pacote_contador", map[string]any{"id": id}); !res.IsError {
		t.Fatal("a chave mcp:read não pode reenviar o pacote")
	}

	// isolamento: a empresa B não vê nem reenvia o pacote da A
	b, _ := h.empresa("Pacote MCP Paridade B")
	regrasMCP(t, b, true, map[string]string{"sistema": "liberar"})
	agB, _ := novoAgente(t, h, b, "Agente pacote B")
	if res := agB.chama("ver_pacote_contador", map[string]any{"id": id}); !res.IsError {
		t.Fatalf("a empresa B viu o pacote da A: %s", textoMCP(res))
	}
	// o reenvio sempre espera uma pessoa (mesmo em «liberar»); aprovado na B, não acha o pacote da A
	pidB := pendenteDe(t, agB.chama("reenviar_pacote_contador", map[string]any{"id": id}))
	if p := b.do("POST", "/v1/aprovacoes-mcp/"+pidB+"/aprovar", map[string]any{}).M(); p["estado"] != "falhou" {
		t.Fatalf("a empresa B reenviou o pacote da A: %v", p)
	}
	if n := len(emailsPara(h, "contador@escritorio.nitrous.test", "Pacote do contador")); n != 1 {
		t.Fatalf("e-mails ao contador da A: %d", n)
	}
}
