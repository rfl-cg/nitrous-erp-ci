package app_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/platform/authctx"
)

// CRM-G04: cadências de contato. O passo vira item da Agenda (provedor novo, só leitura); o passo de mensagem só é oferecido com
// consentimento e só sai quando o vendedor confirma; a rotina periódica (idempotente) para a inscrição por pedido, resposta,
// oportunidade ganha ou perdida e pula o passo parado há mais de 3 dias.

type cenarioCad struct {
	cenarioRotas
	vendA   *client // vendedor com Agenda (rotas.visitar + agenda.ver)
	vendAID string
	cad     string // «Cliente novo»: ligar D+0, WhatsApp D+2, visita D+7, tarefa D+15
}

func passosCliente() []map[string]any {
	return []map[string]any{
		{"dias_depois": 0, "tipo": "ligar", "titulo": "Apresentar a empresa"},
		{"dias_depois": 2, "tipo": "mensagem", "titulo": "WhatsApp de boas-vindas", "texto": "Oi, {nome}! Foi um prazer falar com você."},
		{"dias_depois": 7, "tipo": "visita", "titulo": "Levar o catálogo"},
		{"dias_depois": 15, "tipo": "tarefa", "titulo": "Pós-venda"},
	}
}

func novoCenarioCad(t *testing.T, h *harness, nome string) cenarioCad {
	t.Helper()
	c := cenarioCad{cenarioRotas: novoCenarioRotas(t, h, nome)}
	c.vendA, c.vendAID = funcionarioComAcesso(t, h, c.x.admin, "Vendedor Cadencia", []string{"rotas.visitar", "agenda.ver", "cadastros.clientes.ver"}, []string{c.x.lojaA})
	r := c.ger.do("POST", "/v1/crm-campo/cadencias", map[string]any{"nome": "Cliente novo", "descricao": "Primeiros 15 dias", "passos": passosCliente()})
	expect(t, r, 201)
	c.cad = r.M()["id"].(string)
	return c
}

// clienteDe cria um cliente da carteira do vendedor dado, com celular (para o passo de WhatsApp).
func (c cenarioCad) clienteDe(t *testing.T, vendedor, nome, celular string) string {
	t.Helper()
	return novaPessoa(t, c.x.admin, "clientes", map[string]any{"tipo_pessoa": "PF", "nome": nome, "celular": celular, "vendedor_id": vendedor})
}

func (c cenarioCad) inscrever(t *testing.T, quem *client, corpo map[string]any, status int) map[string]any {
	t.Helper()
	corpo["cadencia_id"] = c.cad
	r := quem.do("POST", "/v1/crm-campo/cadencias/inscricoes", corpo)
	expect(t, r, status)
	return r.M()
}

func passoCad(t *testing.T, ins map[string]any) map[string]any {
	t.Helper()
	p, _ := ins["passo"].(map[string]any)
	if p == nil {
		t.Fatalf("a inscrição não tem passo pendente: %v", ins)
	}
	return p
}

func (c cenarioCad) ler(t *testing.T, quem *client, id string) map[string]any {
	t.Helper()
	r := quem.do("GET", "/v1/crm-campo/cadencias/inscricoes?situacao=todas&per_page=200", nil)
	expect(t, r, 200)
	for _, it := range r.M()["items"].([]any) {
		if m := it.(map[string]any); m["id"] == id {
			return m
		}
	}
	t.Fatalf("inscrição %s não encontrada: %s", id, r.Body)
	return nil
}

func (c cenarioCad) rodar(t *testing.T, h *harness, hoje time.Time) {
	t.Helper()
	h.app.Rotas.ComRelogio(func() time.Time { return hoje })
	if _, err := h.app.Rotas.RodarCadencias(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestCRMCadenciaModeloEPermissoes(t *testing.T) {
	h := setup(t)
	c := novoCenarioCad(t, h, "Cadencia Modelo")

	// o modelo vem com os passos na ordem; o vendedor lê mas não monta
	r := c.vend.do("GET", "/v1/crm-campo/cadencias/"+c.cad, nil)
	expect(t, r, 200)
	ps := r.M()["passos"].([]any)
	if len(ps) != 4 || ps[1].(map[string]any)["tipo"] != "mensagem" || ps[2].(map[string]any)["dias_depois"] != float64(7) || ps[0].(map[string]any)["ordem"] != float64(1) {
		t.Fatalf("passos: %v", ps)
	}
	expect(t, c.vend.do("GET", "/v1/crm-campo/cadencias", nil), 200)
	expect(t, c.vend.do("POST", "/v1/crm-campo/cadencias", map[string]any{"nome": "Do vendedor", "passos": passosCliente()}), 403)
	expect(t, c.vend.do("PUT", "/v1/crm-campo/cadencias/"+c.cad, map[string]any{"nome": "x", "passos": passosCliente()}), 403)
	expect(t, c.vend.do("DELETE", "/v1/crm-campo/cadencias/"+c.cad, nil), 403)
	expect(t, c.x.soA.do("GET", "/v1/crm-campo/cadencias", nil), 403) // sem nenhuma permissão de rotas
	expect(t, c.soVer.do("POST", "/v1/crm-campo/cadencias/inscricoes", map[string]any{"cadencia_id": c.cad, "cliente_id": c.clientes[0]}), 403)

	// validações: dias que diminuem, mensagem sem texto, nome repetido, lista vazia
	expect(t, c.ger.do("POST", "/v1/crm-campo/cadencias", map[string]any{"nome": "Dias errados", "passos": []map[string]any{
		{"dias_depois": 5, "tipo": "ligar", "titulo": "A"}, {"dias_depois": 2, "tipo": "ligar", "titulo": "B"}}}), 422)
	expect(t, c.ger.do("POST", "/v1/crm-campo/cadencias", map[string]any{"nome": "Sem texto", "passos": []map[string]any{{"dias_depois": 0, "tipo": "mensagem", "titulo": "Zap"}}}), 422)
	expect(t, c.ger.do("POST", "/v1/crm-campo/cadencias", map[string]any{"nome": "CLIENTE NOVO", "passos": passosCliente()}), 422)
	expect(t, c.ger.do("POST", "/v1/crm-campo/cadencias", map[string]any{"nome": "Vazia", "passos": []map[string]any{}}), 422)

	// com inscrição o modelo não se apaga (desativa); desativado não recebe inscrição nova, mas as ativas seguem
	ins := c.inscrever(t, c.vend, map[string]any{"cliente_id": c.clientes[0]}, 201)
	expect(t, c.ger.do("DELETE", "/v1/crm-campo/cadencias/"+c.cad, nil), 409)
	expect(t, c.ger.do("PUT", "/v1/crm-campo/cadencias/"+c.cad, map[string]any{"nome": "Cliente novo", "ativa": false, "passos": passosCliente()}), 200)
	expect(t, c.vend.do("POST", "/v1/crm-campo/cadencias/inscricoes", map[string]any{"cadencia_id": c.cad, "cliente_id": c.clientes[1]}), 422)
	if c.ler(t, c.vend, ins["id"].(string))["situacao"] != "ativa" {
		t.Fatal("a inscrição ativa deveria seguir com o modelo desativado")
	}
	// um modelo sem inscrição apaga
	r = c.ger.do("POST", "/v1/crm-campo/cadencias", map[string]any{"nome": "Descartável", "passos": passosCliente()[:1]})
	expect(t, r, 201)
	expect(t, c.ger.do("DELETE", "/v1/crm-campo/cadencias/"+r.M()["id"].(string), nil), 204)
}

func TestCRMCadenciaAvancaNoDiaCertoEAgenda(t *testing.T) {
	h := setup(t)
	c := novoCenarioCad(t, h, "Cadencia Avanca")
	hoje := relogioFixo(t)
	cli := c.clienteDe(t, c.vendAID, "Mercearia da Praça", "(75) 99111-0001")
	d0 := diaRelogio(0)

	// repetir a inscrição não duplica: devolve a que já existe
	ins := c.inscrever(t, c.vendA, map[string]any{"cliente_id": cli, "inicio": d0}, 201)
	id := ins["id"].(string)
	if again := c.inscrever(t, c.vendA, map[string]any{"cliente_id": cli, "inicio": d0}, 201); again["id"] != id {
		t.Fatalf("a inscrição repetida criou outra: %v %v", again["id"], id)
	}
	if n := contar(t, h, `SELECT count(*) FROM crm_cadencia_inscricoes WHERE cadencia_id = $1`, c.cad); n != 1 {
		t.Fatalf("inscrições: %d", n)
	}
	p := passoCad(t, ins)
	if p["ordem"] != float64(1) || p["tipo"] != "ligar" || p["dia"] != d0 || p["total"] != float64(4) || p["atrasado"] != false {
		t.Fatalf("passo 1: %v", p)
	}

	// o passo aparece na Agenda do vendedor, no dia dele, somente leitura; o outro vendedor não vê
	v := agendaDe(t, c.vendA, "de="+d0+"&ate="+d0+"&camadas=cadencias")
	if v.estado("cadencias") != "ok" || len(v.Itens) != 1 {
		t.Fatalf("agenda: estado %s, itens %+v", v.estado("cadencias"), v.Itens)
	}
	if it := v.Itens[0]; it.Camada != "cadencias" || it.Tipo != "cadencia_passo" || !it.SomenteLeitura || it.Dia != d0 || !strings.Contains(it.Titulo, "Apresentar a empresa") || !strings.Contains(it.Subtitulo, "Mercearia da Praça") {
		t.Fatalf("item da agenda: %+v", it)
	}

	// «feito» leva ao passo seguinte no dia certo (D+2), mesmo feito no D+0
	r := c.vendA.do("POST", "/v1/crm-campo/cadencias/inscricoes/"+id+"/feito", nil)
	expect(t, r, 200)
	p = passoCad(t, r.M())
	if p["ordem"] != float64(2) || p["tipo"] != "mensagem" || p["dia"] != diaRelogio(2) || r.M()["feitos"] != float64(1) {
		t.Fatalf("passo 2: %v %v", p, r.M())
	}
	if n := agendaDe(t, c.vendA, "de="+d0+"&ate="+d0+"&camadas=cadencias"); len(n.Itens) != 0 {
		t.Fatalf("o passo de D+2 não deveria aparecer hoje: %+v", n.Itens)
	}
	if n := agendaDe(t, c.vendA, "de="+diaRelogio(2)+"&ate="+diaRelogio(2)+"&camadas=cadencias"); len(n.Itens) != 1 || !strings.HasPrefix(n.Itens[0].Titulo, "Confirmar WhatsApp") {
		t.Fatalf("passo de D+2 na agenda: %+v", n.Itens)
	}
	// a rotina no D+1 não mexe em nada (o passo de D+2 ainda não venceu)
	c.rodar(t, h, hoje.AddDate(0, 0, 1))
	if got := c.ler(t, c.vendA, id); passoCad(t, got)["ordem"] != float64(2) || got["pulados"] != float64(0) {
		t.Fatalf("D+1: %v", got)
	}

	// no D+7 o passo de D+2 está 5 dias parado (> 3): é pulado e a inscrição segue para a visita (D+7). Repetir a rotina não muda mais nada
	c.rodar(t, h, hoje.AddDate(0, 0, 7))
	got := c.ler(t, c.vendA, id)
	if p = passoCad(t, got); p["ordem"] != float64(3) || p["tipo"] != "visita" || p["dia"] != diaRelogio(7) || got["pulados"] != float64(1) {
		t.Fatalf("D+7: %v", got)
	}
	c.rodar(t, h, hoje.AddDate(0, 0, 7))
	if outra := c.ler(t, c.vendA, id); outra["pulados"] != float64(1) || passoCad(t, outra)["ordem"] != float64(3) {
		t.Fatalf("a segunda rodada mudou a inscrição: %v", outra)
	}
	// a Agenda tem UM item para o passo, mesmo depois das duas rodadas
	if n := agendaDe(t, c.vendA, "de="+diaRelogio(7)+"&ate="+diaRelogio(7)+"&camadas=cadencias"); len(n.Itens) != 1 || !strings.HasPrefix(n.Itens[0].Titulo, "Visitar") {
		t.Fatalf("agenda no D+7 depois de duas rodadas: %+v", n.Itens)
	}

	// pular e fazer até o fim conclui a inscrição
	expect(t, c.vendA.do("POST", "/v1/crm-campo/cadencias/inscricoes/"+id+"/pular", nil), 200)
	r = c.vendA.do("POST", "/v1/crm-campo/cadencias/inscricoes/"+id+"/feito", nil)
	expect(t, r, 200)
	if r.M()["situacao"] != "concluida" || r.M()["passo"] != nil || r.M()["feitos"] != float64(2) || r.M()["pulados"] != float64(2) {
		t.Fatalf("concluída: %v", r.M())
	}
	expect(t, c.vendA.do("POST", "/v1/crm-campo/cadencias/inscricoes/"+id+"/feito", nil), 409)
	c.rodar(t, h, hoje.AddDate(0, 0, 40)) // nada a fazer: a rotina não mexe em inscrição concluída
	if c.ler(t, c.vendA, id)["situacao"] != "concluida" {
		t.Fatal("a rotina reabriu a inscrição concluída")
	}
}

func TestCRMCadenciaParaPorPedidoRespostaEOportunidade(t *testing.T) {
	h := setup(t)
	c := novoCenarioCad(t, h, "Cadencia Para")
	hoje := relogioFixo(t)
	jaComprou := c.clienteDe(t, c.vendID, "Cliente que já comprou", "(75) 99111-0010")
	opLoja := c.clienteDe(t, c.vendID, "Loja da oportunidade perdida", "(75) 99111-0011")
	// a compra anterior à inscrição não conta (o cliente já comprava); a posterior, sim. A inscrição grava o instante real, então
	// a anterior é a de ontem (antes da meia-noite de hoje) e as posteriores usam o instante real, nunca o meio-dia fixo do dia
	c.venda(t, h, jaComprou, 8100, 1, "40.00")
	antes := c.inscrever(t, c.vend, map[string]any{"cliente_id": jaComprou}, 201)["id"].(string)
	ped := c.inscrever(t, c.vend, map[string]any{"cliente_id": c.clientes[0]}, 201)["id"].(string)
	c.vendaEm(t, h, c.clientes[0], 8101, time.Now(), "50.00")
	// manual
	man := c.inscrever(t, c.vend, map[string]any{"cliente_id": c.clientes[2]}, 201)["id"].(string)
	expect(t, c.vend.do("POST", "/v1/crm-campo/cadencias/inscricoes/"+man+"/parar", map[string]any{"nota": "Cliente pediu para esperar"}), 200)
	expect(t, c.vend.do("POST", "/v1/crm-campo/cadencias/inscricoes/"+man+"/parar", map[string]any{}), 409)

	// oportunidades ganha e perdida, cada uma com a própria inscrição; o pedido dentro da oportunidade NÃO para a cadência dela
	opG := c.vend.do("POST", "/v1/crm-campo/oportunidades", map[string]any{"titulo": "Gôndola de café", "cliente_id": c.clientes[1], "valor": "1000"})
	expect(t, opG, 201)
	opP := c.vend.do("POST", "/v1/crm-campo/oportunidades", map[string]any{"titulo": "Linha nova", "cliente_id": opLoja, "valor": "500"})
	expect(t, opP, 201)
	insG := c.inscrever(t, c.vend, map[string]any{"oportunidade_id": opG.M()["id"]}, 201)
	insP := c.inscrever(t, c.vend, map[string]any{"oportunidade_id": opP.M()["id"]}, 201)
	if insG["alvo"] != "oportunidade" || !strings.Contains(insG["contato"].(string), "Gôndola de café") {
		t.Fatalf("inscrição da oportunidade: %v", insG)
	}
	c.vendaEm(t, h, c.clientes[1], 8102, time.Now(), "70.00")
	c.rodar(t, h, hoje)
	if x := c.ler(t, c.vend, ped); x["motivo_parada"] != "pedido" || x["situacao"] != "parada" || x["passo"] != nil {
		t.Fatalf("pedido: %v", x)
	}
	if x := c.ler(t, c.vend, antes); x["situacao"] != "ativa" {
		t.Fatalf("a compra anterior à inscrição não deveria parar a cadência: %v", x)
	}
	if x := c.ler(t, c.vend, insG["id"].(string)); x["situacao"] != "ativa" {
		t.Fatalf("o pedido não deveria parar a cadência da oportunidade: %v", x)
	}
	if x := c.ler(t, c.vend, man); x["motivo_parada"] != "manual" {
		t.Fatalf("manual: %v", x)
	}
	// ganhar e perder param cada uma com o seu motivo
	expect(t, c.vend.do("POST", "/v1/crm-campo/oportunidades/"+opG.M()["id"].(string)+"/mover", map[string]any{"etapa_id": etapaDe(t, c.vend, "Ganho")}), 200)
	expect(t, c.vend.do("POST", "/v1/crm-campo/oportunidades/"+opP.M()["id"].(string)+"/mover", map[string]any{"etapa_id": etapaDe(t, c.vend, "Perdido"), "perda_obs": "Foi para o concorrente"}), 200)
	c.rodar(t, h, hoje)
	if x := c.ler(t, c.vend, insG["id"].(string)); x["motivo_parada"] != "oportunidade_ganha" || x["passo"] != nil {
		t.Fatalf("ganha: %v", x)
	}
	if x := c.ler(t, c.vend, insP["id"].(string)); x["motivo_parada"] != "oportunidade_perdida" {
		t.Fatalf("perdida: %v", x)
	}
	// a rotina repetida não muda o que já parou nem a que segue ativa
	c.rodar(t, h, hoje)
	if c.ler(t, c.vend, ped)["motivo_parada"] != "pedido" || c.ler(t, c.vend, antes)["situacao"] != "ativa" {
		t.Fatal("a segunda rodada mudou o resultado da primeira")
	}
	// oportunidade fechada não recebe cadência
	expect(t, c.vend.do("POST", "/v1/crm-campo/cadencias/inscricoes", map[string]any{"cadencia_id": c.cad, "oportunidade_id": opG.M()["id"]}), 422)
	// o filtro por situação
	r := c.vend.do("GET", "/v1/crm-campo/cadencias/inscricoes?situacao=parada", nil)
	expect(t, r, 200)
	if r.M()["total"] != float64(4) {
		t.Fatalf("paradas: %s", r.Body)
	}
}

func TestCRMCadenciaParaQuandoOClienteResponde(t *testing.T) {
	h := setup(t)
	c := novoCenarioCad(t, h, "Cadencia Resposta")
	hoje := relogioFixo(t)
	x := c.canalDeMensagem(t, h)
	cli := c.clienteDe(t, c.vendID, "Padaria do Zé", "(75) 99104-7788")
	outro := c.clienteDe(t, c.vendID, "Mercadinho Sol", "(75) 99104-7799")
	a := c.inscrever(t, c.vend, map[string]any{"cliente_id": cli}, 201)["id"].(string)
	b := c.inscrever(t, c.vend, map[string]any{"cliente_id": outro}, 201)["id"].(string)
	if err := h.app.Mensageria.SimularEntrada(x.ctx, "75991047788", "Oi, pode me ligar amanhã?"); err != nil {
		t.Fatal(err)
	}
	c.rodar(t, h, hoje)
	if got := c.ler(t, c.vend, a); got["situacao"] != "parada" || got["motivo_parada"] != "resposta" {
		t.Fatalf("resposta: %v", got)
	}
	if got := c.ler(t, c.vend, b); got["situacao"] != "ativa" {
		t.Fatalf("a resposta de um cliente não para a cadência de outro: %v", got)
	}
}

// canalDeMensagem liga o WhatsApp de teste (provedor simulado) na empresa do cenário.
func (c cenarioCad) canalDeMensagem(t *testing.T, h *harness) cenarioMsg {
	t.Helper()
	var tenant uuid.UUID
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT tenant_id FROM pessoas WHERE id = $1`, c.clientes[0]).Scan(&tenant); err != nil {
		t.Fatal(err)
	}
	h.app.MensageriaFake.Reiniciar()
	expect(t, c.x.admin.do("PUT", "/v1/canais-mensagem/whatsapp", map[string]any{"provedor": "fake", "ativo": true, "remetente": "5575900000000", "credenciais": map[string]string{"token": "segredo-do-bot-123"}}), 200)
	x := cenarioMsg{h: h, c: c.x.admin, tenant: tenant, fake: h.app.MensageriaFake}
	x.ctx = authctx.With(context.Background(), authctx.Principal{TenantID: tenant, Nome: "Teste"})
	return x
}

func TestCRMCadenciaMensagemSoComConsentimento(t *testing.T) {
	h := setup(t)
	c := novoCenarioCad(t, h, "Cadencia Mensagem")
	// um modelo que começa pelo WhatsApp
	r := c.ger.do("POST", "/v1/crm-campo/cadencias", map[string]any{"nome": "Boas-vindas", "passos": []map[string]any{
		{"dias_depois": 0, "tipo": "mensagem", "titulo": "Boas-vindas", "texto": "Oi, {nome}! Bem-vindo."}, {"dias_depois": 1, "tipo": "ligar", "titulo": "Ligar"}}})
	expect(t, r, 201)
	c.cad = r.M()["id"].(string)
	cli := c.clienteDe(t, c.vendID, "Maria Souza", "(75) 99104-7788")

	// sem canal de WhatsApp ligado: o envio não é oferecido e confirmar recusa
	ins := c.inscrever(t, c.vend, map[string]any{"cliente_id": cli}, 201)
	id := ins["id"].(string)
	env, _ := ins["envio"].(map[string]any)
	if env == nil || env["oferecido"] != false || env["texto"] != "" || !strings.Contains(env["motivo"].(string), "canal") {
		t.Fatalf("sem canal: %v", ins["envio"])
	}
	expect(t, c.vend.do("POST", "/v1/crm-campo/cadencias/inscricoes/"+id+"/enviar", map[string]any{}), 409)

	// canal ligado, mas sem consentimento do contato: continua sem oferecer e nada entra na fila
	x := c.canalDeMensagem(t, h)
	env = c.ler(t, c.vend, id)["envio"].(map[string]any)
	if env["oferecido"] != false || !strings.Contains(env["motivo"].(string), "consentimento") || env["texto"] != "" {
		t.Fatalf("sem consentimento: %v", env)
	}
	expect(t, c.vend.do("POST", "/v1/crm-campo/cadencias/inscricoes/"+id+"/enviar", map[string]any{}), 409)
	if n := contar(t, h, `SELECT count(*) FROM msg_outbox WHERE origem = 'cadencia' AND origem_id = $1`, id); n != 0 {
		t.Fatalf("sem consentimento nada deveria entrar na fila: %d", n)
	}
	if got := c.ler(t, c.vend, id); passoCad(t, got)["ordem"] != float64(1) {
		t.Fatalf("o passo não deveria avançar sem o envio: %v", got)
	}

	// com consentimento o envio é oferecido, com o nome preenchido; nada sai até o vendedor confirmar
	x.consentir(t, "75991047788", "concedido")
	env = c.ler(t, c.vend, id)["envio"].(map[string]any)
	if env["oferecido"] != true || env["texto"] != "Oi, Maria! Bem-vindo." {
		t.Fatalf("com consentimento: %v", env)
	}
	if n := contar(t, h, `SELECT count(*) FROM msg_outbox WHERE origem = 'cadencia'`); n != 0 {
		t.Fatalf("a rotina e a listagem não enviam sozinhas: %d", n)
	}
	c.rodar(t, h, relogioFixo(t))
	if n := contar(t, h, `SELECT count(*) FROM msg_outbox WHERE origem = 'cadencia'`); n != 0 {
		t.Fatalf("a rotina não enfileira mensagem: %d", n)
	}
	// quem não é o vendedor da inscrição não confirma
	expect(t, c.vendA.do("POST", "/v1/crm-campo/cadencias/inscricoes/"+id+"/enviar", map[string]any{}), 404)
	// o vendedor confirma (com o texto ajustado): entra na fila, o passo avança
	r = c.vend.do("POST", "/v1/crm-campo/cadencias/inscricoes/"+id+"/enviar", map[string]any{"texto": "Oi, Maria! Bem-vinda à nossa lista."})
	expect(t, r, 200)
	if p := passoCad(t, r.M()); p["ordem"] != float64(2) || p["tipo"] != "ligar" || r.M()["feitos"] != float64(1) || r.M()["envio"] != nil {
		t.Fatalf("depois de enviar: %v", r.M())
	}
	if n := contar(t, h, `SELECT count(*) FROM msg_outbox WHERE origem = 'cadencia' AND origem_id = $1 AND texto = 'Oi, Maria! Bem-vinda à nossa lista.' AND finalidade = 'cliente'`, id); n != 1 {
		t.Fatalf("a fila deveria ter a mensagem confirmada: %d", n)
	}
	// o passo seguinte é uma ligação: confirmar de novo recusa e não duplica
	expect(t, c.vend.do("POST", "/v1/crm-campo/cadencias/inscricoes/"+id+"/enviar", map[string]any{}), 422)
	if n := contar(t, h, `SELECT count(*) FROM msg_outbox WHERE origem = 'cadencia'`); n != 1 {
		t.Fatalf("fila: %d", n)
	}
	// quem revoga o consentimento volta a não ter o envio oferecido (nova inscrição, mesmo contato)
	expect(t, c.vend.do("POST", "/v1/crm-campo/cadencias/inscricoes/"+id+"/parar", map[string]any{}), 200)
	x.consentir(t, "75991047788", "revogado")
	outra := c.inscrever(t, c.vend, map[string]any{"cliente_id": cli}, 201)
	if env, _ := outra["envio"].(map[string]any); env == nil || env["oferecido"] != false {
		t.Fatalf("consentimento revogado: %v", outra["envio"])
	}
}

func TestCRMCadenciaEscopoDoVendedorEMCP(t *testing.T) {
	h := setup(t)
	c := novoCenarioCad(t, h, "Cadencia Escopo")
	cli := c.clienteDe(t, c.vendAID, "Loja do Beto", "(75) 99111-0002")
	id := c.inscrever(t, c.vendA, map[string]any{"cliente_id": cli}, 201)["id"].(string)

	// o outro vendedor não vê nem mexe; quem vê tudo (rotas.ver) lê, mas só rotas.editar mexe na de outro
	if r := c.vend.do("GET", "/v1/crm-campo/cadencias/inscricoes", nil); r.M()["total"] != float64(0) {
		t.Fatalf("o outro vendedor viu a inscrição: %s", r.Body)
	}
	expect(t, c.vend.do("POST", "/v1/crm-campo/cadencias/inscricoes/"+id+"/feito", nil), 404)
	expect(t, c.vend.do("POST", "/v1/crm-campo/cadencias/inscricoes", map[string]any{"cadencia_id": c.cad, "cliente_id": cli}), 404) // cliente que não é da carteira dele
	if r := c.soVer.do("GET", "/v1/crm-campo/cadencias/inscricoes", nil); r.M()["total"] != float64(1) {
		t.Fatalf("rotas.ver deveria ver: %s", r.Body)
	}
	expect(t, c.soVer.do("POST", "/v1/crm-campo/cadencias/inscricoes/"+id+"/feito", nil), 403)
	expect(t, c.ger.do("POST", "/v1/crm-campo/cadencias/inscricoes/"+id+"/feito", nil), 200)
	// destino duplo ou vazio e cliente de outra empresa não passam
	expect(t, c.ger.do("POST", "/v1/crm-campo/cadencias/inscricoes", map[string]any{"cadencia_id": c.cad}), 422)
	expect(t, c.ger.do("POST", "/v1/crm-campo/cadencias/inscricoes", map[string]any{"cadencia_id": c.cad, "cliente_id": cli, "prospeccao_id": cli}), 422)
	// cadência «só oportunidade» não serve a cliente
	r := c.ger.do("POST", "/v1/crm-campo/cadencias", map[string]any{"nome": "Só oportunidade", "alvo": "oportunidade", "passos": passosCliente()[:1]})
	expect(t, r, 201)
	expect(t, c.ger.do("POST", "/v1/crm-campo/cadencias/inscricoes", map[string]any{"cadencia_id": r.M()["id"], "cliente_id": c.clientes[0]}), 422)

	// MCP: listar_cadencias lê; inscrever_em_cadencia só pede e a inscrição nasce quando uma pessoa aprova
	s := h.sessaoMCPNome(t, c.x.admin, "Agente Cadencias", "mcp:read", "mcp:write")
	ctx := context.Background()
	chama := func(nome string, args map[string]any) (string, bool) {
		res, err := s.CallTool(ctx, &mcp.CallToolParams{Name: nome, Arguments: args})
		if err != nil {
			t.Fatalf("%s: %v", nome, err)
		}
		return textoMCP(res), res.IsError
	}
	txt, erro := chama("listar_cadencias", nil)
	if erro || !strings.Contains(txt, "Cliente novo") || !strings.Contains(txt, "Apresentar a empresa") || strings.Contains(txt, "99111") {
		t.Fatalf("listar_cadencias: %v %s", erro, txt)
	}
	txt, erro = chama("inscrever_em_cadencia", map[string]any{"cadencia_id": c.cad, "cliente_id": c.clientes[0], "vendedor_id": c.vendID})
	var pedido struct {
		Aguardando bool   `json:"aguardando_aprovacao"`
		PedidoID   string `json:"pedido_id"`
	}
	if err := json.Unmarshal([]byte(txt), &pedido); erro || err != nil || !pedido.Aguardando || pedido.PedidoID == "" {
		t.Fatalf("inscrever_em_cadencia deveria esperar a aprovação: %v %s", erro, txt)
	}
	if n := contar(t, h, `SELECT count(*) FROM crm_cadencia_inscricoes WHERE pessoa_id = $1`, c.clientes[0]); n != 0 {
		t.Fatalf("a inscrição nasceu sem aprovação: %d", n)
	}
	ap := c.x.admin.do("POST", "/v1/aprovacoes-mcp/"+pedido.PedidoID+"/aprovar", map[string]any{})
	expect(t, ap, 200)
	if n := contar(t, h, `SELECT count(*) FROM crm_cadencia_inscricoes WHERE pessoa_id = $1 AND situacao = 'ativa'`, c.clientes[0]); n != 1 {
		t.Fatalf("a inscrição deveria nascer depois de aprovada: %d (%s)", n, ap.Body)
	}
	txt, erro = chama("listar_inscricoes_cadencia", nil)
	if erro || !strings.Contains(txt, "Loja do Beto") || strings.Contains(txt, "99111") {
		t.Fatalf("listar_inscricoes_cadencia: %v %s", erro, txt)
	}
	// a chave só de leitura não inscreve
	s2 := h.sessaoMCPNome(t, c.x.admin, "Leitura Cadencias", "mcp:read")
	res, _ := s2.CallTool(ctx, &mcp.CallToolParams{Name: "inscrever_em_cadencia", Arguments: map[string]any{"cadencia_id": c.cad, "cliente_id": c.clientes[1]}})
	if res == nil || !res.IsError {
		t.Fatal("a chave só de leitura inscreveu")
	}
}

func TestIsolamentoCRMCadencias(t *testing.T) {
	h := setup(t)
	a := novoCenarioCad(t, h, "Cadencia Iso A")
	b := novoCenarioCad(t, h, "Cadencia Iso B")
	id := a.inscrever(t, a.vend, map[string]any{"cliente_id": a.clientes[0]}, 201)["id"].(string)

	// o papel da aplicação, sem empresa definida, não enxerga nenhuma linha das tabelas novas
	for _, tabela := range []string{"crm_cadencias", "crm_cadencia_passos", "crm_cadencia_inscricoes"} {
		var n int
		if err := h.db.App.QueryRow(context.Background(), `SELECT count(*) FROM `+tabela).Scan(&n); err != nil || n != 0 {
			t.Fatalf("%s sem empresa: %d %v", tabela, n, err)
		}
	}
	// a empresa B não vê a inscrição nem o modelo da A, nem inscreve cliente da A
	if r := b.ger.do("GET", "/v1/crm-campo/cadencias/inscricoes?situacao=todas", nil); r.M()["total"] != float64(0) {
		t.Fatalf("B viu inscrições da A: %s", r.Body)
	}
	expect(t, b.ger.do("GET", "/v1/crm-campo/cadencias/"+a.cad, nil), 404)
	expect(t, b.ger.do("POST", "/v1/crm-campo/cadencias/inscricoes/"+id+"/feito", nil), 404)
	expect(t, b.ger.do("POST", "/v1/crm-campo/cadencias/inscricoes", map[string]any{"cadencia_id": b.cad, "cliente_id": a.clientes[0]}), 422)
	expect(t, b.ger.do("POST", "/v1/crm-campo/cadencias/inscricoes", map[string]any{"cadencia_id": a.cad, "cliente_id": b.clientes[0]}), 404)
	// a FK composta amarra a inscrição à empresa dos dois lados
	if _, err := h.db.Sys.Exec(context.Background(), `INSERT INTO crm_cadencia_inscricoes (tenant_id, cadencia_id, pessoa_id, vendedor_id, iniciada_em, proximo_em)
		SELECT t.id, i.cadencia_id, i.pessoa_id, i.vendedor_id, current_date, current_date FROM tenants t, crm_cadencia_inscricoes i
		WHERE i.id = $1 AND t.id <> i.tenant_id LIMIT 1`, id); err == nil {
		t.Fatal("uma inscrição cruzou empresas")
	}
	// a agenda da B não traz o passo da A
	if v := agendaDe(t, b.x.admin, "de="+diaRelogio(0)+"&ate="+diaRelogio(0)+"&camadas=cadencias"); len(v.Itens) != 0 {
		t.Fatalf("a agenda da B viu o passo da A: %+v", v.Itens)
	}
}
