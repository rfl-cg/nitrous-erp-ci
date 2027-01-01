package app_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/platform/eventos"
	"nitrous/api/internal/platform/mail"
)

// OE-17: régua de cobrança, multa e juros de atraso por loja. Os e-mails ficam na memória (mail.Memoria); a rotina diária
// roda como no despachante (RodarTempo) e as entregas, como Rodada.

type cobrancaCen struct {
	c       *client
	tenant  uuid.UUID
	loja    string
	fin     finBase
	cliente string
	email   string
	agora   time.Time // relógio fixo do cenário (meio-dia de Brasília): preparo e RodarTempo veem o mesmo dia
}

func novaCobranca(t *testing.T, h *harness, nome string) cobrancaCen {
	t.Helper()
	c, adminEmail := h.empresa(nome)
	agora := relogioFixo(t)
	h.app.Cobranca.DefinirHoje(func() time.Time { return agora }) // a régua e os encargos veem o mesmo dia do preparo
	x := cobrancaCen{agora: agora, c: c, tenant: tenantDe(t, h, adminEmail), fin: montarFin(t, c)}
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT id::text FROM lojas WHERE tenant_id = $1 ORDER BY created_at LIMIT 1`, x.tenant).Scan(&x.loja); err != nil {
		t.Fatal(err)
	}
	x.cliente, x.email = x.novoCliente(t, "Mercado "+strings.ReplaceAll(nome, " ", ""), "04.221.987/0001-25", strings.ToLower(strings.ReplaceAll(nome, " ", ""))+"@nitrous.test")
	return x
}

func (x cobrancaCen) novoCliente(t *testing.T, nome, doc, email string) (string, string) {
	t.Helper()
	m := clientePJ(doc, nome)
	m["email"] = email
	r := x.c.do("POST", "/v1/clientes", m)
	expect(t, r, 201)
	return r.M()["id"].(string), email
}

func (x cobrancaCen) politica(t *testing.T, multa, juros string, carencia int, ativa, regua bool, teto string) {
	t.Helper()
	expect(t, x.c.do("PUT", "/v1/financeiro/cobranca/lojas/"+x.loja, map[string]any{"encargos_ativo": ativa, "multa_pct": multa, "juros_mes_pct": juros,
		"carencia_dias": carencia, "juros_teto_pct": teto, "regua_ativa": regua}), 200)
}

// receberVencida cria uma conta a receber do cliente e leva o vencimento ao dia pedido (a API barra datas antigas em alguns fluxos).
func (x cobrancaCen) receberVencida(t *testing.T, h *harness, cliente, valor string, venceEm int) string {
	t.Helper()
	r := x.c.do("POST", "/v1/financeiro/contas-a-receber", x.fin.receber(map[string]any{"pessoa_id": cliente, "valor": valor, "vencimento": diaApos(x.agora, 30)}))
	expect(t, r, 201)
	id := r.M()["id"].(string)
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE lancamentos SET vencimento = $2::date WHERE id = $1`, id, diaApos(x.agora, venceEm)); err != nil {
		t.Fatal(err)
	}
	return id
}

func (x cobrancaCen) encargos(t *testing.T, id, query string) map[string]any {
	t.Helper()
	r := x.c.do("GET", "/v1/financeiro/cobranca/contas/"+id+"/encargos"+query, nil)
	expect(t, r, 200)
	return r.M()
}

func (x cobrancaCen) passos(t *testing.T, ps ...map[string]any) {
	t.Helper()
	if ps == nil {
		ps = []map[string]any{}
	}
	expect(t, x.c.do("PUT", "/v1/financeiro/cobranca/passos", map[string]any{"passos": ps}), 200)
}

// corpoLoja é o corpo completo de PUT /financeiro/cobranca/lojas/{id}; over troca campos.
func corpoLoja(over map[string]any) map[string]any {
	m := map[string]any{"encargos_ativo": true, "multa_pct": "2", "juros_mes_pct": "1", "carencia_dias": 0, "regua_ativa": false}
	for k, v := range over {
		m[k] = v
	}
	return m
}

func passoT(dias int, assunto, msg string) map[string]any {
	return map[string]any{"dias": dias, "assunto": assunto, "mensagem": msg, "ativo": true}
}

func emailsDoCliente(h *harness, para string) []mail.Msg {
	var out []mail.Msg
	for _, m := range h.app.Mail.(*mail.Memoria).Todas() {
		if m.Para == para {
			out = append(out, m)
		}
	}
	return out
}

func historico(t *testing.T, x cobrancaCen, id string) []map[string]any {
	t.Helper()
	r := x.c.do("GET", "/v1/financeiro/cobranca/contas/"+id, nil)
	expect(t, r, 200)
	var q struct{ Historico []map[string]any }
	r.JSON(&q)
	return q.Historico
}

func TestCobrancaConfig(t *testing.T) {
	h := setup(t)
	l := novoCenarioLojas(t, h, "Cobranca Config")
	x := cobrancaCen{c: l.admin, agora: relogioFixo(t)}

	// sem a permissão, nem grava
	expect(t, l.soA.do("PUT", "/v1/financeiro/cobranca/passos", map[string]any{"passos": []any{}}), 403)
	expect(t, l.soA.do("PUT", "/v1/financeiro/cobranca/lojas/"+l.lojaA, corpoLoja(nil)), 403)
	expect(t, h.anon().do("GET", "/v1/financeiro/cobranca/config", nil), 401)

	// de fábrica: tudo desligado, a sugestão de régua à mão e nenhum passo gravado
	var cfg struct {
		Lojas    []map[string]any
		Passos   []map[string]any
		Sugestao []map[string]any
	}
	r := l.admin.do("GET", "/v1/financeiro/cobranca/config", nil)
	expect(t, r, 200)
	r.JSON(&cfg)
	if len(cfg.Lojas) != 2 || len(cfg.Passos) != 0 || len(cfg.Sugestao) != 4 {
		t.Fatalf("config de fábrica: %s", r.Body)
	}
	for _, lj := range cfg.Lojas {
		if lj["encargos_ativo"] != false || lj["regua_ativa"] != false || lj["multa_pct"] != "0.00" {
			t.Fatalf("loja ligada de fábrica: %v", lj)
		}
	}

	// validações
	for _, ruim := range []map[string]any{
		{"multa_pct": "25", "juros_mes_pct": "1"}, {"multa_pct": "2", "juros_mes_pct": "31"}, {"multa_pct": "-1", "juros_mes_pct": "1"},
		{"multa_pct": "2", "juros_mes_pct": "1", "carencia_dias": 61}, {"multa_pct": "dois", "juros_mes_pct": "1"},
	} {
		expect(t, l.admin.do("PUT", "/v1/financeiro/cobranca/lojas/"+l.lojaA, corpoLoja(ruim)), 422)
	}
	expect(t, l.admin.do("PUT", "/v1/financeiro/cobranca/lojas/"+uuid.NewString(), corpoLoja(nil)), 404)
	expect(t, x.c.do("PUT", "/v1/financeiro/cobranca/lojas/"+l.lojaA, corpoLoja(map[string]any{"juros_mes_pct": "1,5", "carencia_dias": 3, "regua_ativa": true})), 200)
	r = l.admin.do("GET", "/v1/financeiro/cobranca/config", nil)
	r.JSON(&cfg)
	achou := false
	for _, lj := range cfg.Lojas {
		if lj["loja_id"] == l.lojaA {
			achou = lj["encargos_ativo"] == true && lj["multa_pct"] == "2.00" && lj["juros_mes_pct"] == "1.50" && lj["carencia_dias"] == float64(3) && lj["juros_teto_pct"] == "100.00"
		} else if lj["encargos_ativo"] == true {
			t.Fatalf("a política vazou para outra loja: %v", lj)
		}
	}
	if !achou {
		t.Fatalf("política salva: %s", r.Body)
	}

	// passos: dias repetidos, fora da faixa, sem texto
	expect(t, l.admin.do("PUT", "/v1/financeiro/cobranca/passos", map[string]any{"passos": []any{passoT(1, "a", "b"), passoT(1, "c", "d")}}), 422)
	expect(t, l.admin.do("PUT", "/v1/financeiro/cobranca/passos", map[string]any{"passos": []any{passoT(400, "a", "b")}}), 422)
	expect(t, l.admin.do("PUT", "/v1/financeiro/cobranca/passos", map[string]any{"passos": []any{passoT(1, "  ", "b")}}), 422)
	x.passos(t, passoT(7, "Sete", "Texto sete"), passoT(-3, "Antes", "Texto antes"))
	r = l.admin.do("GET", "/v1/financeiro/cobranca/config", nil)
	r.JSON(&cfg)
	if len(cfg.Passos) != 2 || cfg.Passos[0]["dias"] != float64(-3) || len(cfg.Sugestao) != 0 {
		t.Fatalf("passos salvos (em ordem, sem sugestão): %s", r.Body)
	}
	x.passos(t) // a lista inteira substitui: vazia apaga
	r = l.admin.do("GET", "/v1/financeiro/cobranca/config", nil)
	r.JSON(&cfg)
	if len(cfg.Passos) != 0 || len(cfg.Sugestao) != 4 {
		t.Fatalf("passos apagados: %s", r.Body)
	}
}

func TestCobrancaEncargosNaBaixa(t *testing.T) {
	h := setup(t)
	x := novaCobranca(t, h, "Cobranca Encargos")
	vencida := x.receberVencida(t, h, x.cliente, "1.000,00", -10)

	// desligado por padrão: a sugestão não se aplica e nada muda
	e := x.encargos(t, vencida, "")
	if e["aplicavel"] != false || e["multa"] != "0.00" || e["juros"] != "0.00" || e["dias_atraso"] != float64(10) {
		t.Fatalf("política desligada: %v", e)
	}

	// 2% de multa e 1% ao mês: 1000 × 2% = 20,00; 1000 × 1% × 10/30 = 3,33
	x.politica(t, "2", "1", 0, true, false, "")
	e = x.encargos(t, vencida, "")
	if e["aplicavel"] != true || e["multa"] != "20.00" || e["juros"] != "3.33" || e["total"] != "23.33" || e["base"] != "1000.00" || e["dias_atraso"] != float64(10) {
		t.Fatalf("encargos de 10 dias: %v", e)
	}
	// baixa parcial: os encargos seguem o valor que quita (500 × 1% × 10/30 = 1,666… → 1,67)
	e = x.encargos(t, vencida, "?valor=500")
	if e["multa"] != "10.00" || e["juros"] != "1.67" || e["base"] != "500.00" {
		t.Fatalf("encargos da parcial: %v", e)
	}
	// pagando em dia futuro, mais juros; pagando antes do vencimento, nada
	e = x.encargos(t, vencida, "?data="+diaApos(x.agora, 20))
	if e["dias_atraso"] != float64(30) || e["juros"] != "10.00" {
		t.Fatalf("juros de 30 dias (1 mês): %v", e)
	}
	e = x.encargos(t, vencida, "?data="+diaApos(x.agora, -11))
	if e["multa"] != "0.00" || e["juros"] != "0.00" || e["dias_atraso"] != float64(0) {
		t.Fatalf("antes do vencimento: %v", e)
	}
	expect(t, x.c.do("GET", "/v1/financeiro/cobranca/contas/"+vencida+"/encargos?data=ontem", nil), 422)

	// carência: até 10 dias de atraso não cobra; a partir de 11, cobra tudo
	x.politica(t, "2", "1", 10, true, false, "")
	if e = x.encargos(t, vencida, ""); e["multa"] != "0.00" || e["juros"] != "0.00" {
		t.Fatalf("dentro da carência: %v", e)
	}
	if e = x.encargos(t, vencida, "?data="+diaApos(x.agora, 1)); e["multa"] != "20.00" || e["juros"] != "3.67" {
		t.Fatalf("passou da carência (11 dias): %v", e)
	}
	// teto dos juros: 0,10% de 1000 = 1,00
	x.politica(t, "2", "1", 0, true, false, "0,1")
	if e = x.encargos(t, vencida, ""); e["juros"] != "1.00" || e["teto_aplicado"] != true {
		t.Fatalf("teto: %v", e)
	}
	x.politica(t, "2", "1", 0, true, false, "")

	// conta a pagar nunca tem encargo; conta de outra empresa não existe
	pagar := x.c.do("POST", "/v1/financeiro/contas-a-pagar", x.fin.pagar(map[string]any{"vencimento": diaApos(x.agora, 30)}))
	expect(t, pagar, 201)
	if e = x.encargos(t, pagar.M()["id"].(string), ""); e["aplicavel"] != false {
		t.Fatalf("conta a pagar: %v", e)
	}
	outra, _ := h.empresa("Cobranca Encargos Outra")
	expect(t, outra.do("GET", "/v1/financeiro/cobranca/contas/"+vencida+"/encargos", nil), 404)

	// a baixa grava o que foi cobrado (editável: a pessoa pode trocar o sugerido)
	e = x.encargos(t, vencida, "")
	r := x.c.do("POST", "/v1/financeiro/contas-a-receber/"+vencida+"/baixas", map[string]any{"juros": e["juros"], "multa": e["multa"], "observacao": "com encargos"})
	expect(t, r, 200)
	var l struct {
		Baixas []map[string]any
		Saldo  string
	}
	r.JSON(&l)
	if len(l.Baixas) != 1 || l.Baixas[0]["juros"] != "3.33" || l.Baixas[0]["multa"] != "20.00" || l.Saldo != "0.00" {
		t.Fatalf("baixa com encargos: %s", r.Body)
	}
}

func TestCobrancaRegua(t *testing.T) {
	h := setup(t)
	x := novaCobranca(t, h, "Cobranca Regua")
	preparaTempo(t, h)
	x.politica(t, "2", "1", 0, true, true, "")
	x.passos(t,
		passoT(-3, "Vence logo {numero}", "Oi {cliente}, vence em {vencimento}: {valor}"),
		passoT(1, "Venceu {numero}", "Oi {cliente}, venceu em {vencimento}"),
		passoT(7, "Atrasada há {atraso} dias", "Oi {cliente}, valor com encargos {total} ({multa} + {juros}) na {loja}"),
		passoT(15, "Aviso final", "Oi {cliente}, aviso final: {total}"),
	)

	// conta A: 8 dias de atraso → só o passo 7 (D+1 fica como pulado); conta B: vence em 2 dias → lembrete D-3
	a := x.receberVencida(t, h, x.cliente, "1.000,00", -8)
	b := x.receberVencida(t, h, x.cliente, "200,00", 2)
	// conta C: ainda longe do vencimento (10 dias): nada; conta D: loja sem régua não existe aqui; E: cliente sem e-mail
	x.receberVencida(t, h, x.cliente, "50,00", 10)
	semEmail, _ := x.novoCliente(t, "Sem Email", "11.222.333/0001-81", "")
	e := x.receberVencida(t, h, semEmail, "80,00", -2)
	// cliente que saiu da cobrança não gera nem evento
	saiu, saiuMail := x.novoCliente(t, "Saiu Cobranca", "27.865.757/0001-02", "saiu@nitrous.test")
	expect(t, x.c.do("PUT", "/v1/financeiro/cobranca/clientes/"+saiu+"/saida", map[string]any{"sair": true, "motivo": "Pediu por telefone"}), 200)
	x.receberVencida(t, h, saiu, "90,00", -9)

	res := rodaTempo(t, h, x.agora)
	if res.Cobranca != 3 {
		t.Fatalf("passos publicados: %+v", res)
	}
	if n := len(eventosDe(t, h, x.tenant, eventos.CobrancaPasso)); n != 3 {
		t.Fatalf("eventos cobranca.passo: %d", n)
	}
	rodadas(t, h, 3)

	msgs := emailsDoCliente(h, x.email)
	if len(msgs) != 2 {
		t.Fatalf("e-mails ao cliente: %d %+v", len(msgs), msgs)
	}
	var atrasada, lembrete *mail.Msg
	for i := range msgs {
		if strings.Contains(msgs[i].Assunto, "Atrasada") {
			atrasada = &msgs[i]
		} else {
			lembrete = &msgs[i]
		}
	}
	// 1000 × 2% = 20,00 e 1000 × 1% × 8/30 = 2,67
	if atrasada == nil || atrasada.Assunto != "Atrasada há 8 dias" || !strings.Contains(atrasada.Corpo, "R$ 1.022,67 (R$ 20,00 + R$ 2,67)") || !strings.Contains(atrasada.Corpo, "Oi Mercado CobrancaRegua") {
		t.Fatalf("e-mail do passo 7: %+v", atrasada)
	}
	if lembrete == nil || !strings.Contains(lembrete.Corpo, "R$ 200,00") || !strings.Contains(lembrete.Assunto, "Vence logo") {
		t.Fatalf("lembrete D-3: %+v", lembrete)
	}
	if len(emailsDoCliente(h, saiuMail)) != 0 {
		t.Fatalf("cliente fora da cobrança recebeu e-mail")
	}

	// histórico por conta
	ha := historico(t, x, a)
	if len(ha) != 1 || ha[0]["canal"] != "email" || ha[0]["status"] != "enviado" || ha[0]["passo_dias"] != float64(7) || ha[0]["destinatario"] != x.email {
		t.Fatalf("histórico da conta A: %v", ha)
	}
	if hb := historico(t, x, b); len(hb) != 1 || hb[0]["passo_dias"] != float64(-3) {
		t.Fatalf("histórico da conta B: %v", hb)
	}
	if he := historico(t, x, e); len(he) != 1 || he[0]["status"] != "ignorado" || !strings.Contains(he[0]["motivo"].(string), "e-mail") {
		t.Fatalf("histórico da conta sem e-mail: %v", he)
	}

	// idempotência: nova rodada no mesmo dia, mesma varredura e entrega repetida não mandam de novo
	novaRodada(t, h)
	if res = rodaTempo(t, h, x.agora); res.Cobranca != 0 {
		t.Fatalf("segunda varredura publicou: %+v", res)
	}
	var evA uuid.UUID
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT id FROM eventos WHERE tipo = $1 AND agregado_id = $2`, eventos.CobrancaPasso, a).Scan(&evA); err != nil {
		t.Fatal(err)
	}
	if ok, err := h.app.Eventos.Reenviar(context.Background(), evA, "cobranca"); err != nil || !ok {
		t.Fatalf("reenviar: %v %v", ok, err)
	}
	rodadas(t, h, 2)
	if n := len(emailsDoCliente(h, x.email)); n != 2 {
		t.Fatalf("entrega repetida mandou e-mail de novo: %d", n)
	}

	// oito dias depois: a conta A chega a 16 dias e sobe para o passo 15; o passo 7 não repete
	novaRodada(t, h)
	if res = rodaTempo(t, h, x.agora.AddDate(0, 0, 8)); res.Cobranca == 0 {
		t.Fatalf("passo 15 não saiu: %+v", res)
	}
	rodadas(t, h, 3)
	ha = historico(t, x, a)
	if len(ha) != 2 || ha[0]["passo_dias"] != float64(15) {
		t.Fatalf("histórico da A depois de 8 dias: %v", ha)
	}

	// quitada antes do envio: o evento sai, mas o e-mail não
	c2 := x.receberVencida(t, h, x.cliente, "10,00", -1)
	novaRodada(t, h)
	rodaTempo(t, h, x.agora)
	expect(t, x.c.do("POST", "/v1/financeiro/contas-a-receber/"+c2+"/baixas", map[string]any{}), 200)
	antes := len(emailsDoCliente(h, x.email))
	rodadas(t, h, 3)
	if h2 := historico(t, x, c2); len(emailsDoCliente(h, x.email)) != antes || len(h2) != 1 || h2[0]["status"] != "ignorado" {
		t.Fatalf("conta quitada: %v", h2)
	}
}

// entregaTudo roda o despachante até a fila de entregas esvaziar.
func entregaTudo(t *testing.T, h *harness) {
	t.Helper()
	for range 400 {
		n, err := h.app.Eventos.Rodada(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if n == 0 {
			return
		}
	}
	t.Fatal("a fila de entregas não esvaziou")
}

// Retomada de dia e repetição de lote (W-01b): o dia com mais de 100 contas volta à fila, o lote que falha desfaz as marcas
// e o evento junto, e nenhum caminho reenvia o e-mail de um passo já enviado.
func TestCobrancaReguaRetomadaSemDuplicar(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	x := novaCobranca(t, h, "Cobranca Retomada")
	preparaTempo(t, h)
	x.politica(t, "2", "1", 0, true, true, "")
	x.passos(t, passoT(1, "Venceu {numero}", "Oi {cliente}, venceu em {vencimento}"))
	modelo := x.receberVencida(t, h, x.cliente, "100,00", -3)
	const total = 151
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO lancamentos
		(id, tenant_id, loja_id, numero, tipo, descricao, competencia, vencimento, valor, pessoa_id, plano_conta_id, forma_pagamento_id, conta_bancaria_id, situacao_id)
		SELECT gen_random_uuid(), tenant_id, loja_id, numero + 1000 + n, tipo, descricao, competencia, vencimento,
			valor, pessoa_id, plano_conta_id, forma_pagamento_id, conta_bancaria_id, situacao_id
		FROM lancamentos CROSS JOIN generate_series(1, $2::int) n WHERE id = $1`, modelo, total-1); err != nil {
		t.Fatal(err)
	}
	// A conta de menor id (sempre no primeiro lote) falha ao publicar e derruba o lote inteiro: nem evento nem marca ficam para trás.
	var falha uuid.UUID
	if err := h.db.Sys.QueryRow(ctx, `SELECT id FROM lancamentos WHERE tenant_id = $1 ORDER BY id LIMIT 1`, x.tenant).Scan(&falha); err != nil {
		t.Fatal(err)
	}
	// Sobra de uma rodada interrompida antes do Cleanup faria o CREATE falhar com «já existe».
	if _, err := h.db.Sys.Exec(ctx, `DROP TRIGGER IF EXISTS teste_cobranca_falha ON eventos; DROP FUNCTION IF EXISTS teste_cobranca_falha()`); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Sys.Exec(ctx, fmt.Sprintf(`CREATE FUNCTION teste_cobranca_falha() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN RAISE EXCEPTION 'falha de teste'; END; $$;
		CREATE TRIGGER teste_cobranca_falha BEFORE INSERT ON eventos
		FOR EACH ROW WHEN (NEW.tipo = 'cobranca.passo' AND NEW.agregado_id = '%s')
		EXECUTE FUNCTION teste_cobranca_falha()`, falha)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		h.db.Sys.Exec(ctx, `DROP TRIGGER IF EXISTS teste_cobranca_falha ON eventos; DROP FUNCTION IF EXISTS teste_cobranca_falha()`)
	})
	agora := x.agora
	for range 2 {
		if _, err := h.app.Eventos.RodarTempo(ctx, agora); err == nil {
			t.Fatal("o lote com falha deveria devolver erro")
		}
	}
	if n := len(eventosDe(t, h, x.tenant, eventos.CobrancaPasso)); n != 0 {
		t.Fatalf("lote desfeito publicou %d eventos", n)
	}
	if n := contar(t, h, `SELECT count(*) FROM evento_marcas WHERE tenant_id = $1 AND chave LIKE 'cobranca.passo:%'`, x.tenant); n != 0 {
		t.Fatalf("lote desfeito deixou %d marcas", n)
	}
	if _, err := h.db.Sys.Exec(ctx, `DROP TRIGGER teste_cobranca_falha ON eventos`); err != nil {
		t.Fatal(err)
	}

	// O dia retoma em lotes de 100: 100, depois 51, depois nada; um despachante novo (reinício) vê as mesmas marcas.
	if r := rodaTempo(t, h, agora); r.Cobranca != 100 {
		t.Fatalf("primeiro lote: %+v", r)
	}
	if n := contar(t, h, `SELECT count(*) FROM eventos_tempo WHERE tenant_id = $1 AND cardinality(dias_pendentes) > 0`, x.tenant); n != 1 {
		t.Fatal("o dia saiu da fila antes do último lote")
	}
	r, err := eventos.NovoDespachante(h.api, h.app.Eventos.Cfg).RodarTempo(ctx, agora)
	if err != nil || r.Cobranca != total-100 {
		t.Fatalf("lote da retomada: %+v, %v", r, err)
	}
	if r := rodaTempo(t, h, agora); r.Cobranca != 0 {
		t.Fatalf("o dia concluído voltou à fila: %+v", r)
	}
	if n := len(eventosDe(t, h, x.tenant, eventos.CobrancaPasso)); n != total {
		t.Fatalf("eventos: %d de %d", n, total)
	}
	if n := contar(t, h, `SELECT count(DISTINCT agregado_id) FROM eventos WHERE tenant_id = $1 AND tipo = 'cobranca.passo'`, x.tenant); n != total {
		t.Fatalf("conta com mais de um evento: %d distintas", n)
	}
	// Mesmo liberando a empresa e rodando de novo, as marcas seguram.
	novaRodada(t, h)
	if r := rodaTempo(t, h, agora); r.Cobranca != 0 {
		t.Fatalf("varredura repetida publicou: %+v", r)
	}

	// Entrega: um e-mail por conta, mesmo com a fila entregue duas vezes (reenvio de todos os eventos).
	entregaTudo(t, h)
	if n := len(emailsDoCliente(h, x.email)); n != total {
		t.Fatalf("e-mails: %d de %d", n, total)
	}
	if _, err := h.db.Sys.Exec(ctx, `UPDATE evento_entregas SET estado = 'pendente', proxima_em = now() WHERE consumidor = 'cobranca'`); err != nil {
		t.Fatal(err)
	}
	entregaTudo(t, h)
	if n := len(emailsDoCliente(h, x.email)); n != total {
		t.Fatalf("a reentrega mandou de novo: %d e-mails", n)
	}
	if n := contar(t, h, `SELECT count(*) FROM cobranca_envios WHERE tenant_id = $1 AND status = 'enviado'`, x.tenant); n != total {
		t.Fatalf("histórico de envios: %d", n)
	}
}

func TestCobrancaSaidaDoCliente(t *testing.T) {
	h := setup(t)
	x := novaCobranca(t, h, "Cobranca Saida")
	preparaTempo(t, h)
	x.politica(t, "2", "1", 0, false, true, "")
	x.passos(t, passoT(1, "Venceu", "Oi {cliente}"))
	id := x.receberVencida(t, h, x.cliente, "100,00", -2)

	rodaTempo(t, h, x.agora)
	// o cliente pede para sair depois do evento e antes do envio: não sai e-mail, e o histórico diz por quê
	expect(t, x.c.do("PUT", "/v1/financeiro/cobranca/clientes/"+x.cliente+"/saida", map[string]any{"sair": true, "motivo": "Pediu"}), 200)
	rodadas(t, h, 3)
	hi := historico(t, x, id)
	if len(emailsDoCliente(h, x.email)) != 0 || len(hi) != 1 || hi[0]["status"] != "ignorado" || !strings.Contains(hi[0]["motivo"].(string), "foi removido da cobrança") {
		t.Fatalf("saída do cliente: %v", hi)
	}
	var q struct {
		SaiuDaCobranca bool   `json:"saiu_da_cobranca"`
		MotivoSaida    string `json:"motivo_saida"`
	}
	r := x.c.do("GET", "/v1/financeiro/cobranca/contas/"+id, nil)
	r.JSON(&q)
	if !q.SaiuDaCobranca || q.MotivoSaida != "Pediu" {
		t.Fatalf("quadro da conta: %s", r.Body)
	}
	// voltar a receber; cliente que não existe
	expect(t, x.c.do("PUT", "/v1/financeiro/cobranca/clientes/"+x.cliente+"/saida", map[string]any{"sair": false}), 200)
	expect(t, x.c.do("PUT", "/v1/financeiro/cobranca/clientes/"+uuid.NewString()+"/saida", map[string]any{"sair": true}), 404)
	if n := contar(t, h, `SELECT count(*) FROM cobranca_optout WHERE tenant_id = $1`, x.tenant); n != 0 {
		t.Fatalf("saída não foi desfeita: %d", n)
	}
}

// Cliente inativo ou excluído não recebe a régua: o evento sai, o e-mail não, e o histórico diz por quê.
func TestCobrancaClienteInativoOuExcluido(t *testing.T) {
	h := setup(t)
	x := novaCobranca(t, h, "Cobranca Inativo")
	preparaTempo(t, h)
	x.politica(t, "2", "1", 0, false, true, "")
	x.passos(t, passoT(1, "Venceu", "Oi {cliente}"))
	inativo, inativoMail := x.novoCliente(t, "Cliente Inativo", "27.865.757/0001-02", "inativo@nitrous.test")
	excluido, excluidoMail := x.novoCliente(t, "Cliente Excluido", "11.222.333/0001-81", "excluido@nitrous.test")
	ci := x.receberVencida(t, h, inativo, "100,00", -2)
	ce := x.receberVencida(t, h, excluido, "100,00", -2)
	cok := x.receberVencida(t, h, x.cliente, "100,00", -2)

	rodaTempo(t, h, x.agora)
	// o cadastro muda depois do evento e antes do envio
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE pessoas SET ativo = false WHERE id = $1`, inativo); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE pessoas SET deleted_at = now() WHERE id = $1`, excluido); err != nil {
		t.Fatal(err)
	}
	rodadas(t, h, 3)
	if len(emailsDoCliente(h, inativoMail)) != 0 || len(emailsDoCliente(h, excluidoMail)) != 0 {
		t.Fatal("cliente inativo ou excluído recebeu e-mail")
	}
	for id, motivo := range map[string]string{ci: "Cliente inativo", ce: "Cliente excluído"} {
		hi := historico(t, x, id)
		if len(hi) != 1 || hi[0]["status"] != "ignorado" || !strings.Contains(hi[0]["motivo"].(string), motivo) {
			t.Fatalf("histórico (%s): %v", motivo, hi)
		}
	}
	if len(emailsDoCliente(h, x.email)) != 1 {
		t.Fatalf("cliente ativo deveria receber: %v", historico(t, x, cok))
	}
}

func TestCobrancaWhatsAppEContatoManual(t *testing.T) {
	h := setup(t)
	x := novaCobranca(t, h, "Cobranca Whats")
	x.politica(t, "2", "1", 0, true, false, "")
	id := x.receberVencida(t, h, x.cliente, "300,00", -3)

	var q struct {
		MensagemSugerida string `json:"mensagem_sugerida"`
		WhatsAppLink     string `json:"whatsapp_link"`
		ReguaAtiva       bool   `json:"regua_ativa"`
		TemEmail         bool   `json:"tem_email"`
		Encargos         map[string]any
	}
	r := x.c.do("GET", "/v1/financeiro/cobranca/contas/"+id, nil)
	expect(t, r, 200)
	r.JSON(&q)
	if !strings.HasPrefix(q.WhatsAppLink, "https://wa.me/557532216181?text=") || !strings.Contains(q.MensagemSugerida, "Mercado CobrancaWhats") || q.ReguaAtiva || !q.TemEmail || q.Encargos["dias_atraso"] != float64(3) {
		t.Fatalf("quadro da conta: %s", r.Body)
	}
	// contato feito à mão entra no histórico; canal inválido, não
	expect(t, x.c.do("POST", "/v1/financeiro/cobranca/contas/"+id+"/contatos", map[string]any{"canal": "telegrama"}), 422)
	r = x.c.do("POST", "/v1/financeiro/cobranca/contas/"+id+"/contatos", map[string]any{"canal": "whatsapp_manual", "observacao": "Disse que paga sexta"})
	expect(t, r, 200)
	hi := historico(t, x, id)
	if len(hi) != 1 || hi[0]["canal"] != "whatsapp_manual" || hi[0]["motivo"] != "Disse que paga sexta" || hi[0]["ator"] == "" {
		t.Fatalf("contato manual: %v", hi)
	}
	// vários contatos manuais são permitidos (não há trava de um por passo)
	expect(t, x.c.do("POST", "/v1/financeiro/cobranca/contas/"+id+"/contatos", map[string]any{"canal": "manual"}), 200)
	if hi = historico(t, x, id); len(hi) != 2 {
		t.Fatalf("segundo contato: %v", hi)
	}
}

func TestIsolamentoCobranca(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	a := novaCobranca(t, h, "Cobranca Iso A")
	b := novaCobranca(t, h, "Cobranca Iso B")
	a.politica(t, "2", "1", 0, true, true, "")
	a.passos(t, passoT(1, "Venceu", "Oi"))
	idA := a.receberVencida(t, h, a.cliente, "100,00", -2)
	expect(t, a.c.do("PUT", "/v1/financeiro/cobranca/clientes/"+a.cliente+"/saida", map[string]any{"sair": true}), 200)
	expect(t, a.c.do("POST", "/v1/financeiro/cobranca/contas/"+idA+"/contatos", map[string]any{"canal": "manual"}), 200)

	// B não enxerga nada da A
	var cfg struct {
		Lojas  []map[string]any
		Passos []map[string]any
	}
	b.c.do("GET", "/v1/financeiro/cobranca/config", nil).JSON(&cfg)
	if len(cfg.Passos) != 0 || len(cfg.Lojas) != 1 || cfg.Lojas[0]["regua_ativa"] != false {
		t.Fatalf("B viu a configuração da A: %v", cfg)
	}
	expect(t, b.c.do("GET", "/v1/financeiro/cobranca/contas/"+idA, nil), 404)
	expect(t, b.c.do("POST", "/v1/financeiro/cobranca/contas/"+idA+"/contatos", map[string]any{"canal": "manual"}), 404)
	expect(t, b.c.do("PUT", "/v1/financeiro/cobranca/lojas/"+a.loja, corpoLoja(nil)), 404)
	expect(t, b.c.do("PUT", "/v1/financeiro/cobranca/clientes/"+a.cliente+"/saida", map[string]any{"sair": true}), 404)

	// RLS e FK composta
	for _, tabela := range []string{"cobranca_lojas", "cobranca_passos", "cobranca_optout", "cobranca_envios"} {
		txEmpresa(t, h, b.tenant, false, func(ctx context.Context, tx pgx.Tx) error {
			var outras int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM `+tabela+` WHERE tenant_id <> app_tenant()`).Scan(&outras); err != nil {
				return err
			}
			if outras != 0 {
				return fmt.Errorf("a empresa B enxerga %d linha(s) de %s da A", outras, tabela)
			}
			return nil
		})
	}
	if n := contar(t, h, `SELECT count(*) FROM cobranca_envios`); n == 0 {
		t.Fatal("o histórico da A sumiu")
	}
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO cobranca_lojas (tenant_id, loja_id) VALUES ($1, $2)`, b.tenant, a.loja); err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta deveria barrar a loja de outra empresa: %v", err)
	}
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO cobranca_optout (tenant_id, pessoa_id) VALUES ($1, $2)`, b.tenant, a.cliente); err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta deveria barrar o cliente de outra empresa: %v", err)
	}
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO cobranca_envios (id, tenant_id, lancamento_id, vencimento, canal, status) VALUES ($1, $2, $3, current_date, 'manual', 'enviado')`, uuid.New(), b.tenant, idA); err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta deveria barrar a conta de outra empresa: %v", err)
	}
	txEmpresa(t, h, b.tenant, false, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO cobranca_passos (id, tenant_id, dias, assunto, mensagem) VALUES ($1, $2, 1, 'x', 'y')`, uuid.New(), a.tenant); err == nil {
			return fmt.Errorf("B gravou passo em nome da A")
		}
		return nil
	})

	// a régua da A não publica nada da B (nem o contrário)
	preparaTempo(t, h)
	b.receberVencida(t, h, b.cliente, "10,00", -2)
	rodaTempo(t, h, b.agora)
	if n := len(eventosDe(t, h, a.tenant, eventos.CobrancaPasso)); n != 0 { // o cliente da A saiu da cobrança
		t.Fatalf("eventos da A: %d", n)
	}
	if n := len(eventosDe(t, h, b.tenant, eventos.CobrancaPasso)); n != 0 { // a B não ligou a régua
		t.Fatalf("eventos da B: %d", n)
	}
}

func TestMCPCobranca(t *testing.T) {
	h := setup(t)
	x := novaCobranca(t, h, "Cobranca MCP")
	x.politica(t, "2", "1", 0, true, false, "")
	x.passos(t, passoT(1, "Venceu", "Oi {cliente}"))
	id := x.receberVencida(t, h, x.cliente, "1.000,00", -10)

	s := h.sessaoMCP(t, x.c)
	chamar := func(nome string, args map[string]any) map[string]any {
		t.Helper()
		res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: nome, Arguments: args})
		if err != nil || res.IsError {
			t.Fatalf("%s: %v %+v", nome, err, res)
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(textoMCP(res)), &m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	// o MCP devolve o mesmo que a API
	http := x.encargos(t, id, "?valor=400")
	mcpE := chamar("calcular_encargos_atraso", map[string]any{"lancamento_id": id, "valor": "400"})
	hj, _ := json.Marshal(http)
	mj, _ := json.Marshal(mcpE)
	if string(hj) != string(mj) || mcpE["multa"] != "8.00" || mcpE["juros"] != "1.33" {
		t.Fatalf("encargos http=%s mcp=%s", hj, mj)
	}
	var cfg map[string]any
	x.c.do("GET", "/v1/financeiro/cobranca/config", nil).JSON(&cfg)
	cj, _ := json.Marshal(cfg)
	mc, _ := json.Marshal(chamar("ler_regua_cobranca", map[string]any{}))
	if string(cj) != string(mc) {
		t.Fatalf("config http=%s mcp=%s", cj, mc)
	}
	conta := chamar("ver_cobranca_conta", map[string]any{"lancamento_id": id})
	if conta["cliente_nome"] == "" || conta["historico"] == nil {
		t.Fatalf("ver_cobranca_conta: %v", conta)
	}
	if res, _ := s.CallTool(context.Background(), &mcp.CallToolParams{Name: "calcular_encargos_atraso", Arguments: map[string]any{"lancamento_id": "nao-e-uuid"}}); res == nil || !res.IsError {
		t.Fatal("id inválido deveria dar erro")
	}
}

// Quem tem a permissão mas só alcança uma loja não lê nem grava a régua de outra (API e MCP usam o mesmo service).
func TestCobrancaRestricaoDeLoja(t *testing.T) {
	h := setup(t)
	l := novoCenarioLojas(t, h, "Cobranca Restricao")
	restrito := usuarioComLojas(t, h, l.admin, "Cobranca Loja A", []string{"config.cobranca", "financeiro.receber.ver"}, []string{l.lojaA})

	var cfg struct{ Lojas []map[string]any }
	r := restrito.do("GET", "/v1/financeiro/cobranca/config", nil)
	expect(t, r, 200)
	r.JSON(&cfg)
	if len(cfg.Lojas) != 1 || cfg.Lojas[0]["loja_id"] != l.lojaA {
		t.Fatalf("restrito deveria ver só a loja A: %+v", cfg.Lojas)
	}
	ehProblema403(t, restrito.do("PUT", "/v1/financeiro/cobranca/lojas/"+l.lojaB, corpoLoja(map[string]any{"regua_ativa": true})), "PUT loja B")
	expect(t, restrito.do("PUT", "/v1/financeiro/cobranca/lojas/"+l.lojaA, corpoLoja(map[string]any{"regua_ativa": true})), 200)

	// a loja B não foi tocada; o administrador vê as duas
	r = l.admin.do("GET", "/v1/financeiro/cobranca/config", nil)
	r.JSON(&cfg)
	if len(cfg.Lojas) != 2 {
		t.Fatalf("administrador deveria ver as duas lojas: %+v", cfg.Lojas)
	}
	for _, lj := range cfg.Lojas {
		if lj["loja_id"] == l.lojaB && lj["regua_ativa"] != false {
			t.Errorf("loja B alterada pelo usuário restrito: %+v", lj)
		}
	}
}
