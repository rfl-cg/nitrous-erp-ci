package app_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/agenda"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/mail"
)

// horaAg devolve um instante de Brasília, n dias a partir de hoje, na hora dada (RFC 3339).
func horaAg(n, h, m int) string {
	d := relogioDia().AddDate(0, 0, n)
	return time.Date(d.Year(), d.Month(), d.Day(), h, m, 0, 0, br.Fuso).Format(time.RFC3339)
}

type visaoAg struct {
	Itens []struct {
		ID             string `json:"id"`
		Camada         string `json:"camada"`
		Tipo           string `json:"tipo"`
		Titulo         string `json:"titulo"`
		Subtitulo      string `json:"subtitulo"`
		Dia            string `json:"dia"`
		Concluido      bool   `json:"concluido"`
		Ocupado        bool   `json:"ocupado"`
		SomenteLeitura bool   `json:"somente_leitura"`
		Quantidade     int    `json:"quantidade"`
		Total          string `json:"total"`
		Link           string `json:"link"`
	} `json:"itens"`
	Camadas []struct {
		Chave      string `json:"chave"`
		Estado     string `json:"estado"`
		Quantidade int    `json:"quantidade"`
	} `json:"camadas"`
}

func (v visaoAg) estado(camada string) string {
	for _, c := range v.Camadas {
		if c.Chave == camada {
			return c.Estado
		}
	}
	return "?"
}

func (v visaoAg) tipo(tipo string) (n int, titulo, dia string) {
	for _, it := range v.Itens {
		if it.Tipo == tipo {
			n++
			titulo, dia = it.Titulo, it.Dia
		}
	}
	return
}

func agendaDe(t *testing.T, c *client, query string) visaoAg {
	t.Helper()
	r := c.do("GET", "/v1/agenda?"+query, nil)
	expect(t, r, 200)
	var v visaoAg
	r.JSON(&v)
	return v
}

func TestAgendaItensProprios(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Agenda Itens")
	r := c.do("POST", "/v1/agenda/itens", map[string]any{"tipo": "compromisso", "titulo": "Reunião de metas", "inicio": horaAg(1, 14, 0), "fim": horaAg(1, 15, 0), "local": "Sala 2"})
	expect(t, r, 201)
	id := r.M()["id"].(string)
	if r.M()["camada"] != "meus" || r.M()["dia"] != diaRelogio(1) {
		t.Fatalf("item criado: %s", r.Body)
	}
	v := agendaDe(t, c, fmt.Sprintf("de=%s&ate=%s", diaRelogio(0), diaRelogio(6)))
	if n, _, dia := v.tipo("compromisso"); n != 1 || dia != diaRelogio(1) {
		t.Fatalf("a visão devia trazer o compromisso de amanhã: %+v", v.Itens)
	}
	if len(v.Camadas) != 14 { // «meus», as 12 camadas do sistema (vendas … obrigações) e «cadências» (CRM-G04); Google e Outlook só entram para quem os usa
		t.Fatalf("camadas: %+v", v.Camadas)
	}
	// Reagendar (arrastar): só o início; a duração se mantém.
	r = c.do("PATCH", "/v1/agenda/itens/"+id, map[string]any{"inicio": horaAg(2, 10, 0)})
	expect(t, r, 200)
	if r.M()["dia"] != diaRelogio(2) || !strings.Contains(r.M()["fim"].(string), "T14:00:00") {
		t.Fatalf("reagendar: %s", r.Body)
	}
	// Compromisso não se conclui; tarefa e retorno sim (e repetir não muda nada).
	expect(t, c.do("POST", "/v1/agenda/itens/"+id+"/concluir", map[string]any{}), 409)
	r = c.do("POST", "/v1/agenda/itens", map[string]any{"tipo": "tarefa", "titulo": "Fechar o mês", "inicio": horaAg(0, 0, 0), "dia_todo": true})
	expect(t, r, 201)
	tid := r.M()["id"].(string)
	r = c.do("POST", "/v1/agenda/itens/"+tid+"/concluir", map[string]any{"resultado": "feito"})
	expect(t, r, 200)
	if r.M()["concluido"] != true || r.M()["resultado"] != "feito" {
		t.Fatalf("concluir: %s", r.Body)
	}
	em := r.M()["concluido_em"]
	r = c.do("POST", "/v1/agenda/itens/"+tid+"/concluir", map[string]any{})
	expect(t, r, 200)
	if r.M()["concluido_em"] != em {
		t.Fatal("concluir de novo não pode mudar a hora")
	}
	expect(t, c.do("POST", "/v1/agenda/itens/"+tid+"/reabrir", nil), 200)
	// Retorno exige o cliente.
	expect(t, c.do("POST", "/v1/agenda/itens", map[string]any{"tipo": "retorno", "titulo": "Ligar", "inicio": horaAg(1, 9, 0)}), 422)
	expect(t, c.do("POST", "/v1/agenda/itens", map[string]any{"tipo": "tarefa", "titulo": "", "inicio": horaAg(1, 9, 0)}), 422)
	// Abertos: tarefas e retornos em aberto, mesmo de dias anteriores.
	expect(t, c.do("POST", "/v1/agenda/itens", map[string]any{"tipo": "tarefa", "titulo": "Atrasada", "inicio": horaAg(-3, 0, 0), "dia_todo": true}), 201)
	v = agendaDe(t, c, fmt.Sprintf("de=%s&ate=%s&abertos=true", diaRelogio(0), diaRelogio(7)))
	if n, _, _ := v.tipo("tarefa"); n != 2 {
		t.Fatalf("tarefas em aberto: %+v", v.Itens)
	}
	var hoje struct {
		TarefasAbertas, Atrasados int
	}
	c.do("GET", "/v1/agenda/hoje", nil).JSON(&hoje)
	if hoje.Atrasados != 1 {
		t.Fatalf("hoje: %+v", hoje)
	}
	expect(t, c.do("DELETE", "/v1/agenda/itens/"+id, nil), 204)
	expect(t, c.do("GET", "/v1/agenda/itens/"+id, nil), 404)
	// intervalo grande demais
	expect(t, c.do("GET", "/v1/agenda?de=2026-01-01&ate=2026-12-31", nil), 422)
}

func TestAgendaCamadasDoSistema(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "Agenda Camadas")
	c := x.admin
	vx := montarVendas(t, c)
	amanha := diaRelogio(1)
	itens := []map[string]any{{"item_id": vx.arroz, "quantidade": "2"}}
	expect(t, c.do("POST", "/v1/orcamentos", map[string]any{"cliente_id": vx.cliente, "data": diaRelogio(0), "validade_ate": amanha, "itens": itens}), 201)
	expect(t, c.do("POST", "/v1/orcamentos", map[string]any{"cliente_id": vx.cliente, "data": diaRelogio(0), "validade_ate": amanha, "itens": itens}), 201)
	r := c.do("POST", "/v1/vendas", map[string]any{"cliente_id": vx.cliente, "data": diaRelogio(0), "prazo_entrega": diaRelogio(2), "itens": itens,
		"parcelas": []map[string]any{{"vencimento": amanha, "valor": "31,20", "forma_id": vx.formaDinheiro}}})
	expect(t, r, 201)
	// Aniversário de um cliente amanhã (o ano não importa).
	nasc := "1990" + diaRelogio(1)[4:]
	expect(t, c.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Dona Lúcia", "data_nascimento": nasc}), 201)

	v := agendaDe(t, c, fmt.Sprintf("de=%s&ate=%s", diaRelogio(0), diaRelogio(6)))
	if n, titulo, dia := v.tipo("orcamento_validade"); n != 1 || dia != amanha || !strings.Contains(titulo, "2 orçamentos") {
		t.Fatalf("os dois orçamentos do dia devem vir agrupados: %d %q %s %+v %+v", n, titulo, dia, v.Camadas, v.Itens)
	}
	if n, _, dia := v.tipo("venda_prazo_entrega"); n != 1 || dia != diaRelogio(2) {
		t.Fatalf("prazo de entrega da venda: %d %s", n, dia)
	}
	if n, titulo, dia := v.tipo("vencimento_receber"); n != 1 || dia != amanha || !strings.HasPrefix(titulo, "Vence") {
		t.Fatalf("vencimento: %d %q %s", n, titulo, dia)
	}
	if n, titulo, _ := v.tipo("aniversario"); n != 1 || !strings.Contains(titulo, "Dona Lúcia") {
		t.Fatalf("aniversário: %d %q", n, titulo)
	}
	for _, it := range v.Itens {
		if it.Camada != "meus" && (!it.SomenteLeitura || it.Link == "") {
			t.Fatalf("item do sistema deve ser só de leitura e ter link: %+v", it)
		}
	}
	for _, ch := range []string{"vendas", "financeiro", "aniversarios", "entregas", "visitas", "estoque"} {
		if v.estado(ch) != "ok" {
			t.Fatalf("camada %s: %s", ch, v.estado(ch))
		}
	}
	// Desligar a camada: o pedido pode listar só algumas; as preferências escondem as outras.
	v = agendaDe(t, c, fmt.Sprintf("de=%s&ate=%s&camadas=vendas", diaRelogio(0), diaRelogio(6)))
	if v.estado("financeiro") != "desligada" || v.estado("vendas") != "ok" {
		t.Fatalf("camadas pedidas: %+v", v.Camadas)
	}
	if n, _, _ := v.tipo("vencimento_receber"); n != 0 {
		t.Fatal("camada desligada não consulta")
	}
	expect(t, c.do("PUT", "/v1/agenda/preferencias", map[string]any{"camadas_ocultas": []string{"financeiro"}, "visao_padrao": "mes", "lembrete_min": 15, "lembrete_email": false}), 200)
	v = agendaDe(t, c, fmt.Sprintf("de=%s&ate=%s", diaRelogio(0), diaRelogio(6)))
	if v.estado("financeiro") != "desligada" {
		t.Fatalf("preferência de camada: %+v", v.Camadas)
	}
	expect(t, c.do("PUT", "/v1/agenda/preferencias", map[string]any{"camadas_ocultas": []string{"inexistente"}, "visao_padrao": "mes"}), 422)

	// Matriz de permissão: cada camada só vem para quem tem a permissão da origem; a trancada nem é consultada.
	soOrc := usuarioComLojas(t, h, c, "Vendedor Ag", []string{"agenda.ver", "agenda.editar", "agenda.equipe.ver", "vendas.orcamentos.ver"}, []string{x.lojaA})
	// «Minhas» traz só o que a pessoa vende ou criou: o orçamento é do administrador, então a equipe é que o mostra.
	if n, _, _ := agendaDe(t, soOrc, fmt.Sprintf("de=%s&ate=%s", diaRelogio(0), diaRelogio(6))).tipo("orcamento_validade"); n != 0 {
		t.Fatal("orçamento de outra pessoa não entra em «Minhas»")
	}
	v = agendaDe(t, soOrc, fmt.Sprintf("de=%s&ate=%s&escopo=equipe", diaRelogio(0), diaRelogio(6)))
	if v.estado("vendas") != "ok" || v.estado("financeiro") != "trancada" || v.estado("aniversarios") != "trancada" || v.estado("entregas") != "trancada" || v.estado("estoque") != "trancada" {
		t.Fatalf("camadas do vendedor: %+v", v.Camadas)
	}
	if n, _, _ := v.tipo("orcamento_validade"); n != 1 {
		t.Fatalf("o vendedor vê a validade dos orçamentos que a permissão libera: %+v", v.Itens)
	}
	if n, _, _ := v.tipo("venda_prazo_entrega"); n != 0 {
		t.Fatal("sem vendas.vendas.ver não vê o prazo de entrega da venda")
	}
	if n, _, _ := v.tipo("vencimento_receber"); n != 0 {
		t.Fatal("camada trancada não pode trazer nada")
	}
	// Sem agenda.ver nem a agenda abre.
	semAgenda := usuarioComLojas(t, h, c, "Sem Agenda", []string{"vendas.orcamentos.ver"}, []string{x.lojaA})
	expect(t, semAgenda.do("GET", fmt.Sprintf("/v1/agenda?de=%s&ate=%s", diaRelogio(0), diaRelogio(1)), nil), 403)
	// Loja fora do escopo: 403.
	r = soOrc.do("GET", fmt.Sprintf("/v1/agenda?de=%s&ate=%s&loja_id=%s", diaRelogio(0), diaRelogio(1), x.lojaB), nil)
	ehProblema403(t, r, "agenda de loja sem acesso")
}

func TestAgendaEntregasVisitasEstoque(t *testing.T) {
	h := setup(t)
	k := novoCenarioEntrega(t, h, "Agenda Entregas")
	v := k.venda(t)
	expect(t, k.c.do("POST", "/v1/entregas", map[string]any{"entregador_id": k.diegoFunc, "paradas": []map[string]any{{"pedido_id": v}}}), 201)
	// O gestor vê a carga na equipe; o entregador, nas dele; o outro entregador não vê a carga alheia.
	vis := agendaDe(t, k.c, fmt.Sprintf("de=%s&ate=%s&escopo=equipe", diaRelogio(0), diaRelogio(1)))
	if n, titulo, _ := vis.tipo("entrega"); n != 1 || !strings.Contains(titulo, "Diego") {
		t.Fatalf("carga na equipe: %+v", vis.Itens)
	}
	if n, _, _ := agendaDe(t, k.c, fmt.Sprintf("de=%s&ate=%s", diaRelogio(0), diaRelogio(1))).tipo("entrega"); n != 0 {
		t.Fatal("o gestor não é o entregador: nas «Minhas» não aparece")
	}
	// O entregador precisa de agenda.ver: sem ela a agenda nem abre; com ela, a carga é dele.
	ent := usuarioComLojas(t, h, k.c, "Entregador Ag", []string{"agenda.ver", "vendas.entregas.ver"}, []string{k.loja})
	if n, _, _ := agendaDe(t, ent, fmt.Sprintf("de=%s&ate=%s", diaRelogio(0), diaRelogio(1))).tipo("entrega"); n != 0 {
		t.Fatal("outro usuário não vê a carga do Diego em «Minhas»")
	}
	expect(t, ent.do("GET", fmt.Sprintf("/v1/agenda?de=%s&ate=%s&escopo=equipe", diaRelogio(0), diaRelogio(1)), nil), 403)
	// Estoque: lote que vence amanhã com saldo.
	ctx := context.Background()
	var tenant string
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM tenants WHERE nome = 'Agenda Entregas'`).Scan(&tenant)
	var item, loja string
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM itens WHERE tenant_id = $1 LIMIT 1`, tenant).Scan(&item)
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM lojas WHERE tenant_id = $1 LIMIT 1`, tenant).Scan(&loja)
	var lote string
	if err := h.db.Sys.QueryRow(ctx, `INSERT INTO item_lotes (id, tenant_id, item_id, codigo, validade) VALUES (gen_random_uuid(), $1, $2, 'L-AG', $3::date) RETURNING id::text`, tenant, item, diaRelogio(1)).Scan(&lote); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO item_lote_lojas (tenant_id, lote_id, loja_id, atual) VALUES ($1, $2, $3, 5)`, tenant, lote, loja); err != nil {
		t.Fatal(err)
	}
	vis = agendaDe(t, k.c, fmt.Sprintf("de=%s&ate=%s", diaRelogio(0), diaRelogio(2)))
	if n, titulo, dia := vis.tipo("lote_vence"); n != 1 || dia != diaRelogio(1) || !strings.Contains(titulo, "Lote vence") {
		t.Fatalf("lote que vence: %d %q %s", n, titulo, dia)
	}
}

func TestAgendaEquipeEPrivacidade(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "Agenda Equipe")
	vend := usuarioComLojas(t, h, x.admin, "Vendedor Eq", []string{"agenda.ver", "agenda.editar"}, []string{x.lojaA})
	ger := usuarioComLojas(t, h, x.admin, "Gestor Eq", []string{"agenda.ver", "agenda.editar", "agenda.equipe.ver"}, []string{x.lojaA})
	expect(t, vend.do("POST", "/v1/agenda/itens", map[string]any{"tipo": "compromisso", "titulo": "Médico", "descricao": "segredo", "inicio": horaAg(1, 9, 0), "visibilidade": "privado"}), 201)
	r := vend.do("POST", "/v1/agenda/itens", map[string]any{"tipo": "compromisso", "titulo": "Visita à Serra", "inicio": horaAg(1, 11, 0)})
	expect(t, r, 201)
	idEquipe := r.M()["id"].(string)
	q := fmt.Sprintf("de=%s&ate=%s&escopo=equipe", diaRelogio(0), diaRelogio(3))
	// O vendedor não vê a equipe (403) e o gestor vê tudo: o privado vira «Ocupado», sem título nem descrição.
	expect(t, vend.do("GET", "/v1/agenda?"+q, nil), 403)
	expect(t, vend.do("GET", "/v1/agenda/pessoas", nil), 403)
	r = ger.do("GET", "/v1/agenda?"+q, nil)
	expect(t, r, 200)
	if strings.Contains(string(r.Body), "Médico") || strings.Contains(string(r.Body), "segredo") {
		t.Fatalf("item privado vazou para a equipe: %s", r.Body)
	}
	v := agendaDe(t, ger, q)
	ocupados, visiveis := 0, 0
	for _, it := range v.Itens {
		if it.Camada != "meus" {
			continue
		}
		if it.Ocupado && it.Titulo == "Ocupado" {
			ocupados++
		}
		if it.Titulo == "Visita à Serra" && it.SomenteLeitura {
			visiveis++
		}
	}
	if ocupados != 1 || visiveis != 1 {
		t.Fatalf("equipe: %d ocupados, %d visíveis: %+v", ocupados, visiveis, v.Itens)
	}
	// «Minhas» do gestor não traz o item do vendedor; o gestor não altera o item de outro.
	if n, _, _ := agendaDe(t, ger, fmt.Sprintf("de=%s&ate=%s", diaRelogio(0), diaRelogio(3))).tipo("compromisso"); n != 0 {
		t.Fatal("«Minhas» é só a minha agenda")
	}
	expect(t, ger.do("PATCH", "/v1/agenda/itens/"+idEquipe, map[string]any{"titulo": "Trocado"}), 403)
	expect(t, ger.do("DELETE", "/v1/agenda/itens/"+idEquipe, nil), 403)
	var pessoas []map[string]any
	ger.do("GET", "/v1/agenda/pessoas", nil).JSON(&pessoas)
	if len(pessoas) < 3 {
		t.Fatalf("pessoas da equipe: %v", pessoas)
	}
}

type provedorQueQuebra struct{}

func (provedorQueQuebra) Camada() agenda.InfoCamada {
	return agenda.InfoCamada{Chave: "financeiro", Nome: "Financeiro", Permissao: "financeiro.receber.ver"}
}
func (provedorQueQuebra) Itens(ctx context.Context, tx pgx.Tx, f agenda.Filtro) ([]agenda.AgendaItem, error) {
	if _, err := tx.Exec(ctx, `SELECT * FROM tabela_que_nao_existe`); err != nil {
		return nil, err
	}
	return nil, nil
}

// O erro de uma camada não derruba a agenda: a camada vem «indisponível» e os outros itens continuam (a transação segue sã).
func TestAgendaFalhaDeProvedor(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Agenda Falha")
	expect(t, c.do("POST", "/v1/agenda/itens", map[string]any{"tipo": "compromisso", "titulo": "Segue de pé", "inicio": horaAg(0, 23, 0)}), 201)
	h.app.Agenda.Registrar(provedorQueQuebra{})
	v := agendaDe(t, c, fmt.Sprintf("de=%s&ate=%s", diaRelogio(0), diaRelogio(1)))
	if v.estado("financeiro") != "indisponivel" {
		t.Fatalf("camada com falha: %+v", v.Camadas)
	}
	if n, _, _ := v.tipo("compromisso"); n != 1 {
		t.Fatalf("o item próprio some junto: %+v", v.Itens)
	}
	if v.estado("vendas") != "ok" {
		t.Fatalf("as outras camadas seguem: %+v", v.Camadas)
	}
}

func TestAgendaLembretesDisparamUmaVez(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Agenda Lembretes")
	memoria := h.app.Mail.(*mail.Memoria)
	antes := len(memoria.Todas())
	// Começa em 20 min; avisa 60 min antes (a hora do aviso já passou: sai no próximo tick) no sino e por e-mail.
	inicio := time.Now().In(br.Fuso).Add(20 * time.Minute).Format(time.RFC3339)
	r := c.do("POST", "/v1/agenda/itens", map[string]any{"tipo": "compromisso", "titulo": "Ligar para o contador", "inicio": inicio,
		"lembretes": []map[string]any{{"antes_min": 60, "canal": "sino"}, {"antes_min": 60, "canal": "email"}}})
	expect(t, r, 201)
	id := r.M()["id"].(string)
	// Um item que só avisa daqui a muito tempo não dispara agora.
	expect(t, c.do("POST", "/v1/agenda/itens", map[string]any{"tipo": "compromisso", "titulo": "Daqui a dois dias", "inicio": horaAg(2, 10, 0),
		"lembretes": []map[string]any{{"antes_min": 15, "canal": "sino"}}}), 201)
	ctx := context.Background()
	for i := 0; i < 3; i++ { // reexecutar o agendador não repete
		if err := h.app.Agenda.Rodar(ctx); err != nil {
			t.Fatal(err)
		}
	}
	var n struct {
		Total int
		Items []struct{ Titulo, Categoria, Link string }
	}
	c.do("GET", "/v1/notificacoes?categoria=agenda", nil).JSON(&n)
	if n.Total != 1 || !strings.HasPrefix(n.Items[0].Titulo, "Ligar para o contador") || n.Items[0].Link != "/agenda?item="+id {
		t.Fatalf("o sino deveria ter um aviso do compromisso: %+v", n)
	}
	if depois := memoria.Todas(); len(depois)-antes != 1 || !strings.Contains(depois[len(depois)-1].Assunto, "Ligar para o contador") {
		t.Fatalf("e-mail do lembrete: %d novos", len(depois)-antes)
	}
	// Soneca: avisa de novo daqui a alguns minutos (aqui, forçamos a hora para já).
	expect(t, c.do("POST", "/v1/agenda/itens/"+id+"/soneca", map[string]any{"minutos": 10}), 200)
	if _, err := h.db.Sys.Exec(ctx, `UPDATE agenda_lembretes SET disparar_em = now() - interval '1 minute' WHERE item_id = $1 AND soneca`, id); err != nil {
		t.Fatal(err)
	}
	h.app.Agenda.Rodar(ctx)
	h.app.Agenda.Rodar(ctx)
	c.do("GET", "/v1/notificacoes?categoria=agenda", nil).JSON(&n)
	if n.Total != 2 {
		t.Fatalf("a soneca deveria avisar uma vez mais: %d", n.Total)
	}
	// Concluída antes da hora: o aviso pendente some.
	r = c.do("POST", "/v1/agenda/itens", map[string]any{"tipo": "tarefa", "titulo": "Já feita", "inicio": time.Now().Add(30 * time.Minute).Format(time.RFC3339), "lembretes": []map[string]any{{"antes_min": 120, "canal": "sino"}}})
	expect(t, r, 201)
	expect(t, c.do("POST", "/v1/agenda/itens/"+r.M()["id"].(string)+"/concluir", map[string]any{}), 200)
	h.app.Agenda.Rodar(ctx)
	c.do("GET", "/v1/notificacoes?categoria=agenda", nil).JSON(&n)
	if n.Total != 2 {
		t.Fatalf("tarefa concluída não avisa: %d", n.Total)
	}
}

func TestIsolamentoAgenda(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Agenda Isola A")
	b, _ := h.empresa("Agenda Isola B")
	r := a.do("POST", "/v1/agenda/itens", map[string]any{"tipo": "compromisso", "titulo": "Só da A", "inicio": horaAg(1, 9, 0), "lembretes": []map[string]any{{"antes_min": 5, "canal": "sino"}}})
	expect(t, r, 201)
	id := r.M()["id"].(string)
	expect(t, b.do("GET", "/v1/agenda/itens/"+id, nil), 404)
	expect(t, b.do("PATCH", "/v1/agenda/itens/"+id, map[string]any{"titulo": "X"}), 404)
	expect(t, b.do("DELETE", "/v1/agenda/itens/"+id, nil), 404)
	if n, _, _ := agendaDe(t, b, fmt.Sprintf("de=%s&ate=%s&escopo=equipe", diaRelogio(0), diaRelogio(3))).tipo("compromisso"); n != 0 {
		t.Fatal("B viu item da A")
	}
	ctx := context.Background()
	var tenantB, userB, pessoaA string
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM tenants WHERE nome = 'Agenda Isola B'`).Scan(&tenantB)
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM users WHERE tenant_id = $1`, tenantB).Scan(&userB)
	// FK composta: um item da B não aponta para cliente da A, e o lembrete da B não aponta para item da A.
	expect(t, a.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Cliente da A"}), 201)
	h.db.Sys.QueryRow(ctx, `SELECT p.id::text FROM pessoas p JOIN tenants t ON t.id = p.tenant_id WHERE t.nome = 'Agenda Isola A' LIMIT 1`).Scan(&pessoaA)
	_, err := h.db.Sys.Exec(ctx, `INSERT INTO agenda_itens (tenant_id, tipo, titulo, inicio, dono_id, pessoa_id) VALUES ($1, 'retorno', 'x', now(), $2, $3)`, tenantB, userB, pessoaA)
	if err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta do cliente deveria barrar: %v", err)
	}
	_, err = h.db.Sys.Exec(ctx, `INSERT INTO agenda_lembretes (tenant_id, item_id, user_id, canal, disparar_em) SELECT $1, i.id, $2, 'sino', now() FROM agenda_itens i WHERE i.titulo = 'Só da A'`, tenantB, userB)
	if err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta do item deveria barrar: %v", err)
	}
	// AGE-01: o link iCal da B não aponta para uma pessoa da A (FK composta) e o nitrous_app sem empresa não lê token nenhum.
	_, err = h.db.Sys.Exec(ctx, `INSERT INTO agenda_ical_tokens (tenant_id, user_id, token_hash) VALUES ($1, (SELECT id FROM users WHERE tenant_id <> $1 LIMIT 1), repeat('a', 64))`, tenantB)
	if err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta do link iCal deveria barrar: %v", err)
	}
	for _, tabela := range []string{"agenda_itens", "agenda_lembretes", "agenda_preferencias", "agenda_ical_tokens", "agenda_excecoes", "agenda_participantes"} {
		var n int
		if err := h.db.App.QueryRow(ctx, `SELECT count(*) FROM `+tabela).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 0 {
			t.Fatalf("RLS falhou em %s: %d linhas sem tenant", tabela, n)
		}
	}
}

func TestMCPAgenda(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Agenda MCP")
	cli := c.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Mercadinho Azul"})
	expect(t, cli, 201)
	s := h.sessaoMCP(t, c, "mcp:read", "mcp:write")
	ctx := context.Background()
	res, _ := s.CallTool(ctx, &mcp.CallToolParams{Name: "criar_compromisso", Arguments: map[string]any{"titulo": "Reunião MCP", "inicio": horaAg(1, 10, 0)}})
	if res.IsError || !strings.Contains(textoMCP(res), "Reunião MCP") {
		t.Fatalf("criar_compromisso: %s", textoMCP(res))
	}
	res, _ = s.CallTool(ctx, &mcp.CallToolParams{Name: "criar_tarefa", Arguments: map[string]any{"titulo": "Conferir caixa", "prazo": diaRelogio(1)}})
	if res.IsError || !strings.Contains(textoMCP(res), `"dia_todo":true`) {
		t.Fatalf("criar_tarefa: %s", textoMCP(res))
	}
	res, _ = s.CallTool(ctx, &mcp.CallToolParams{Name: "agendar_retorno", Arguments: map[string]any{"cliente_id": cli.M()["id"], "quando": diaRelogio(2), "origem_tipo": "pessoa", "origem_id": cli.M()["id"]}})
	if res.IsError || !strings.Contains(textoMCP(res), "Mercadinho Azul") {
		t.Fatalf("agendar_retorno: %s", textoMCP(res))
	}
	id := strings.Split(strings.Split(textoMCP(res), `"id":"`)[1], `"`)[0]
	res, _ = s.CallTool(ctx, &mcp.CallToolParams{Name: "listar_agenda", Arguments: map[string]any{"de": diaRelogio(0), "ate": diaRelogio(4), "camadas": "meus"}})
	if res.IsError || !strings.Contains(textoMCP(res), "Reunião MCP") || !strings.Contains(textoMCP(res), "Retornar para o cliente") {
		t.Fatalf("listar_agenda: %s", textoMCP(res))
	}
	res, _ = s.CallTool(ctx, &mcp.CallToolParams{Name: "concluir_item_agenda", Arguments: map[string]any{"id": id, "resultado": "ligou"}})
	if res.IsError || !strings.Contains(textoMCP(res), `"concluido":true`) {
		t.Fatalf("concluir_item_agenda: %s", textoMCP(res))
	}
	res, _ = s.CallTool(ctx, &mcp.CallToolParams{Name: "agenda_de_hoje", Arguments: map[string]any{}})
	if res.IsError {
		t.Fatalf("agenda_de_hoje: %s", textoMCP(res))
	}
	// AG-10: a anotação vira rascunho (nada é salvo), com o cliente achado pelo nome.
	res, _ = s.CallTool(ctx, &mcp.CallToolParams{Name: "interpretar_anotacao_agenda", Arguments: map[string]any{"texto": "reunião amanhã 9h com Mercadinho Azul"}})
	if res.IsError || !strings.Contains(textoMCP(res), `"entendido":true`) || !strings.Contains(textoMCP(res), `"nome":"Mercadinho Azul"`) {
		t.Fatalf("interpretar_anotacao_agenda: %s", textoMCP(res))
	}
	// Chave só de leitura: não cria.
	s2 := h.sessaoMCP(t, c)
	res, _ = s2.CallTool(ctx, &mcp.CallToolParams{Name: "criar_tarefa", Arguments: map[string]any{"titulo": "Não deve", "prazo": diaRelogio(1)}})
	if !res.IsError {
		t.Fatalf("chave só de leitura não grava: %s", textoMCP(res))
	}
}

// A camada Estoque também traz as contagens abertas (LX-08): no dia em que começaram (e, seguindo abertas, em hoje), só das lojas da
// pessoa e só com «estoque.contagens.ver». Quem só tem movimentações vê os lotes, mas não as contagens.
func TestAgendaCamadaEstoqueContagens(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "Agenda Contagens")
	ctx := context.Background()
	var tenant string
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM tenants WHERE nome = 'Agenda Contagens'`).Scan(&tenant)
	ins := func(loja string, n int, nome, status, iniciada string) {
		t.Helper()
		if _, err := h.db.Sys.Exec(ctx, `INSERT INTO contagens (id, tenant_id, loja_id, numero, nome, status, iniciada_em)
			VALUES (gen_random_uuid(), $1, $2, $3, $4, $5, $6::timestamptz)`, tenant, loja, n, nome, status, iniciada); err != nil {
			t.Fatal(err)
		}
	}
	ins(x.lojaA, 1, "Gôndola 1", "aberta", horaAg(0, 9, 0))
	ins(x.lojaA, 2, "Gôndola 2", "aberta", horaAg(0, 10, 0))
	ins(x.lojaA, 3, "Antiga", "aberta", horaAg(-5, 10, 0))
	ins(x.lojaA, 4, "Fechada", "fechada", horaAg(0, 8, 0))
	ins(x.lojaB, 1, "Só da B", "aberta", horaAg(0, 9, 0))
	q := fmt.Sprintf("de=%s&ate=%s", diaRelogio(0), diaRelogio(1))
	// Gerente da loja A com a permissão: duas contagens de hoje + a antiga ainda aberta (cai em hoje) = 3; a fechada e a da loja B não.
	ger := usuarioComLojas(t, h, x.admin, "Gestor Cont", []string{"agenda.ver", "estoque.contagens.ver"}, []string{x.lojaA})
	v := agendaDe(t, ger, q)
	if n, titulo, dia := v.tipo("contagem_aberta"); n != 1 || dia != diaRelogio(0) || !strings.Contains(titulo, "3 contagens abertas") {
		t.Fatalf("contagens abertas: %d %q %s %+v", n, titulo, dia, v.Itens)
	}
	if v.estado("estoque") != "ok" {
		t.Fatalf("estado da camada: %s", v.estado("estoque"))
	}
	// A loja B enxerga só a dela (um item com o nome da contagem).
	b := usuarioComLojas(t, h, x.admin, "Gestor ContB", []string{"agenda.ver", "estoque.contagens.ver"}, []string{x.lojaB})
	if n, titulo, _ := agendaDe(t, b, q).tipo("contagem_aberta"); n != 1 || !strings.Contains(titulo, "Só da B") {
		t.Fatalf("escopo da loja B: %d %q", n, titulo)
	}
	// Só movimentações: a camada abre (lotes), sem contagens. Sem nenhuma das duas, a camada fica trancada.
	mov := usuarioComLojas(t, h, x.admin, "Estoquista Cont", []string{"agenda.ver", "estoque.movimentacoes.ver"}, []string{x.lojaA})
	v = agendaDe(t, mov, q)
	if n, _, _ := v.tipo("contagem_aberta"); n != 0 || v.estado("estoque") != "ok" {
		t.Fatalf("sem estoque.contagens.ver: %d %s", n, v.estado("estoque"))
	}
	sem := usuarioComLojas(t, h, x.admin, "Sem Estoque Cont", []string{"agenda.ver"}, []string{x.lojaA})
	v = agendaDe(t, sem, q)
	if n, _, _ := v.tipo("contagem_aberta"); n != 0 || v.estado("estoque") != "trancada" {
		t.Fatalf("sem permissão de estoque: %d %s", n, v.estado("estoque"))
	}
}
