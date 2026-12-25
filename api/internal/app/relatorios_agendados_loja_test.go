package app_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// Envio agendado com o filtro de loja em «Loja atual» (vazio): a loja é gravada no agendamento, os agendamentos antigos a resolvem na
// hora de rodar e nenhum caso vira um relatório só com o cabeçalho e estado «ok».

type cenarioAgendLoja struct {
	h      *harness
	x      cenarioLojas
	ctx    context.Context
	nomeA  string
	nomeB  string
	rodada time.Time
}

func montarAgendLoja(t *testing.T, nome string) cenarioAgendLoja {
	t.Helper()
	h := setup(t)
	novoAppResumo(t, h, nil)
	h.app.RelAgendados.UsarRelogio(func() time.Time { return hojeAgend })
	c := cenarioAgendLoja{h: h, x: novoCenarioLojas(t, h, nome), rodada: time.Date(2026, 12, 3, 11, 0, 0, 0, time.UTC)}
	c.ctx = tenantCtx(t, h, nome)
	var lojas []map[string]any
	c.x.admin.do("GET", "/v1/lojas", nil).JSON(&lojas)
	for _, l := range lojas {
		switch l["id"] {
		case c.x.lojaA:
			c.nomeA = l["nome"].(string)
		case c.x.lojaB:
			c.nomeB = l["nome"].(string)
		}
	}
	v := montarVendas(t, c.x.admin)
	for i, s := range []struct{ loja, doc, cliente string }{{c.x.lojaA, "52998224725", "Cliente da Matriz"}, {c.x.lojaB, "11144477735", "Cliente da Filial"}} {
		r := c.x.admin.do("POST", "/v1/clientes", clientePF(s.doc, s.cliente, "Salvador"))
		expect(t, r, 201)
		if _, err := h.db.Sys.Exec(context.Background(), `INSERT INTO pedidos(id,tenant_id,loja_id,etapa,numero_venda,situacao_venda_id,data_venda,total,total_produtos,frete,token,cliente_id)
			SELECT gen_random_uuid(),tenant_id,id,'venda',$3,$2,'2026-11-10'::date,100,100,0,gen_random_uuid()::text,$4 FROM lojas WHERE id=$1`,
			s.loja, v.sitVen["Concretizada"], i+1, r.M()["id"]); err != nil {
			t.Fatal(err)
		}
	}
	return c
}

var permsAgendLoja = []string{"relatorios.vendas.ver", "vendas.vendas.ver", "relatorios.personalizados.editar"}

// pessoa cria um usuário com acesso às lojas informadas e devolve o cliente (na loja padrão), o id e o e-mail.
func (c cenarioAgendLoja) pessoa(t *testing.T, grupo string, lojas ...string) (*client, string, string) {
	t.Helper()
	cl := usuarioComLojas(t, c.h, c.x.admin, grupo, permsAgendLoja, lojas)
	email := emailDe(t, c.h, cl)
	return cl, pessoaAgend(t, cl, email), email
}

func (c cenarioAgendLoja) naLoja(t *testing.T, email, loja string) *client {
	t.Helper()
	r := c.h.anon().do("POST", "/v1/auth/login", map[string]any{"email": email, "senha": "senha-do-grupo-123", "loja_id": loja})
	expect(t, r, 200)
	return &client{h: c.h, token: r.M()["access_token"].(string)}
}

func vendasAgend(nome, dest string, filtros map[string]string) map[string]any {
	f := map[string]string{"de": "2026-01-01", "ate": "2026-12-31"}
	for k, v := range filtros {
		f[k] = v
	}
	return entradaAgend(nome, map[string]any{"formato": "csv", "filtros": f, "colunas": []string{"cliente", "data", "valor"}, "destinatarios": []string{dest}})
}

type agendLojaRes struct {
	ID      string            `json:"id"`
	Filtros map[string]string `json:"filtros"`
}

func criarAgend(t *testing.T, c *client, corpo map[string]any) agendLojaRes {
	t.Helper()
	r := c.do("POST", "/v1/relatorios-agendados", corpo)
	expect(t, r, 201)
	var a agendLojaRes
	r.JSON(&a)
	return a
}

// antigo apaga a loja gravada: é o agendamento salvo antes da correção.
func (c cenarioAgendLoja) antigo(t *testing.T, id string) {
	t.Helper()
	if _, err := c.h.db.Sys.Exec(context.Background(), `UPDATE relatorio_agendamentos SET filtros = filtros - 'loja_id' WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
}

// agendado roda o agendador no horário e devolve o corpo e o anexo do último e-mail do envio.
func (c cenarioAgendLoja) agendado(t *testing.T, id, nome string) (corpo, anexo string) {
	t.Helper()
	antes := len(emailsAgendados(c.h, nome))
	if _, err := c.h.db.Sys.Exec(context.Background(), `UPDATE relatorio_agendamentos SET proxima_em = $2, lease_ate = NULL WHERE id = $1`, id, c.rodada); err != nil {
		t.Fatal(err)
	}
	if err := c.h.app.RelAgendados.Rodar(c.ctx, c.rodada); err != nil {
		t.Fatal(err)
	}
	ms := emailsAgendados(c.h, nome)
	if len(ms) != antes+1 {
		t.Fatalf("%s: esperava um e-mail a mais, veio %d", nome, len(ms)-antes)
	}
	return ms[len(ms)-1].Corpo, string(ms[len(ms)-1].Anexos[0].Dados)
}

func (c cenarioAgendLoja) enviarAgora(t *testing.T, quem *client, id, nome string) string {
	t.Helper()
	r := quem.do("POST", "/v1/relatorios-agendados/"+id+"/enviar-agora", nil)
	expect(t, r, 200)
	if r.M()["status"] != "ok" {
		t.Fatalf("enviar agora: %s", r.Body)
	}
	ms := emailsAgendados(c.h, nome)
	return string(ms[len(ms)-1].Anexos[0].Dados)
}

func soTem(t *testing.T, onde, csv string, matriz, filial bool) {
	t.Helper()
	if strings.Contains(csv, "Cliente da Matriz") != matriz || strings.Contains(csv, "Cliente da Filial") != filial {
		t.Fatalf("%s: esperava matriz=%v filial=%v:\n%s", onde, matriz, filial, csv)
	}
}

func TestRelatorioAgendadoLojaAtualFicaGravada(t *testing.T) {
	c := montarAgendLoja(t, "REL59 Gravada")
	_, id, email := c.pessoa(t, "R59 Duas", c.x.lojaA, c.x.lojaB)
	naA, naB := c.naLoja(t, email, c.x.lojaA), c.naLoja(t, email, c.x.lojaB)

	ag := criarAgend(t, naB, vendasAgend("Gravada na filial", id, nil))
	if ag.Filtros["loja_id"] != c.x.lojaB {
		t.Fatalf("a loja atual não foi gravada: %v", ag.Filtros)
	}
	corpo, csv := c.agendado(t, ag.ID, "Gravada na filial")
	soTem(t, "agendado", csv, false, true)
	if !strings.Contains(corpo, "Loja: "+c.nomeB+".") {
		t.Errorf("o e-mail não diz a loja:\n%s", corpo)
	}
	// «Enviar agora» a partir de outra loja ativa: as mesmas linhas do envio agendado
	if agora := c.enviarAgora(t, naA, ag.ID, "Gravada na filial"); agora != csv {
		t.Errorf("«Enviar agora» diferente do agendado:\n%s\n---\n%s", agora, csv)
	}

	// editar com o filtro vazio grava a loja atual daquele momento
	r := naA.do("PUT", "/v1/relatorios-agendados/"+ag.ID, vendasAgend("Gravada na filial", id, nil))
	expect(t, r, 200)
	var ed agendLojaRes
	r.JSON(&ed)
	if ed.Filtros["loja_id"] != c.x.lojaA {
		t.Fatalf("edição: %v", ed.Filtros)
	}
	// loja escolhida e «todas» ficam como estão
	for _, v := range []string{c.x.lojaB, "todas"} {
		if a := criarAgend(t, naA, vendasAgend("Escolhida "+v, id, map[string]string{"loja_id": v})); a.Filtros["loja_id"] != v {
			t.Errorf("loja escolhida %s virou %v", v, a.Filtros)
		}
	}
	todas := criarAgend(t, naA, vendasAgend("Todas as duas", id, map[string]string{"loja_id": "todas"}))
	corpo, csv = c.agendado(t, todas.ID, "Todas as duas")
	soTem(t, "todas", csv, true, true)
	if !strings.Contains(corpo, c.nomeA) || !strings.Contains(corpo, c.nomeB) {
		t.Errorf("o e-mail de «todas» não diz as lojas:\n%s", corpo)
	}
	// relatório cujo vazio já significa «todas» não ganha loja
	crm := criarAgend(t, c.x.admin, entradaAgend("Funil", map[string]any{"relatorio_id": "crm-pipeline", "destinatarios": []string{id}}))
	if _, tem := crm.Filtros["loja_id"]; tem {
		t.Errorf("o funil (padrão todas) ganhou loja: %v", crm.Filtros)
	}

	// o MCP lê a loja gravada (agendar é só na tela, por uma pessoa)
	mcpAg := criarAgend(t, c.x.adminB, vendasAgend("Pela filial no MCP", id, nil))
	regrasMCP(t, c.x.admin, true, map[string]string{"sistema": "liberar"})
	agente, _ := novoAgente(t, c.h, c.x.adminB, "Agente R59", "mcp:read")
	res := agente.chama("obter_agendamento_relatorio", map[string]any{"id": mcpAg.ID})
	var out agendLojaRes
	if res.IsError || json.Unmarshal([]byte(textoMCP(res)), &out) != nil || out.Filtros["loja_id"] != c.x.lojaB {
		t.Errorf("MCP: %s", textoMCP(res))
	}
}

func TestRelatorioAgendadoAntigoSemLojaUmaSoLoja(t *testing.T) {
	c := montarAgendLoja(t, "REL59 Uma")
	dono, id, _ := c.pessoa(t, "R59 So B", c.x.lojaB)
	ag := criarAgend(t, dono, vendasAgend("Antigo de uma loja", id, nil))
	c.antigo(t, ag.ID)
	corpo, csv := c.agendado(t, ag.ID, "Antigo de uma loja")
	soTem(t, "quem só vê a filial", csv, false, true)
	if !strings.Contains(corpo, "Loja: "+c.nomeB+".") {
		t.Errorf("o e-mail não diz a loja:\n%s", corpo)
	}
	if agora := c.enviarAgora(t, dono, ag.ID, "Antigo de uma loja"); agora != csv {
		t.Errorf("«Enviar agora» diferente do agendado:\n%s\n---\n%s", agora, csv)
	}
	// período sem venda nenhuma: segue saindo só com o cabeçalho e «ok»
	vazio := criarAgend(t, dono, vendasAgend("Sem vendas no período", id, map[string]string{"de": "2025-01-01", "ate": "2025-01-31"}))
	soTem(t, "período vazio", c.enviarAgora(t, dono, vazio.ID, "Sem vendas no período"), false, false)
}

func TestRelatorioAgendadoAntigoSemLojaDuasLojas(t *testing.T) {
	c := montarAgendLoja(t, "REL59 Duas")
	_, id, email := c.pessoa(t, "R59 Ambas", c.x.lojaA, c.x.lojaB)
	// a escolha do login: a primeira loja ativa em ordem de nome
	var padrao string
	if err := c.h.db.Sys.QueryRow(context.Background(), `SELECT id::text FROM lojas WHERE id IN ($1,$2) ORDER BY nome LIMIT 1`, c.x.lojaA, c.x.lojaB).Scan(&padrao); err != nil {
		t.Fatal(err)
	}
	outra := c.x.lojaA
	if padrao == c.x.lojaA {
		outra = c.x.lojaB
	}
	sessao := c.naLoja(t, email, outra)
	ag := criarAgend(t, sessao, vendasAgend("Antigo de duas lojas", id, nil))
	c.antigo(t, ag.ID)
	_, csv := c.agendado(t, ag.ID, "Antigo de duas lojas")
	soTem(t, "loja padrão", csv, padrao == c.x.lojaA, padrao == c.x.lojaB)
	if agora := c.enviarAgora(t, sessao, ag.ID, "Antigo de duas lojas"); agora != csv {
		t.Errorf("«Enviar agora» (sessão em outra loja) diferente do agendado:\n%s\n---\n%s", agora, csv)
	}
}

func TestRelatorioAgendadoAdminSemVinculoVeTodas(t *testing.T) {
	c := montarAgendLoja(t, "REL59 Admin")
	id := pessoaAgend(t, c.x.admin, emailDe(t, c.h, c.x.admin))
	ag := criarAgend(t, c.x.admin, vendasAgend("Antigo do admin", id, nil))
	c.antigo(t, ag.ID)
	if _, err := c.h.db.Sys.Exec(context.Background(), `DELETE FROM user_lojas WHERE user_id = $1`, id); err != nil {
		t.Fatal(err)
	}
	_, csv := c.agendado(t, ag.ID, "Antigo do admin")
	soTem(t, "acesso total sem vínculo", csv, true, true)
}

func TestRelatorioAgendadoPerdeuALojaFalhaEAvisa(t *testing.T) {
	c := montarAgendLoja(t, "REL59 Perde")
	ctx := context.Background()
	for _, caso := range []struct {
		nome, grupo string
		antigo      bool
		tirar       func(t *testing.T, id string)
	}{
		{"Perdeu o acesso", "R59 Perde acesso", false, func(t *testing.T, id string) {
			if _, err := c.h.db.Sys.Exec(ctx, `DELETE FROM user_lojas WHERE user_id = $1 AND loja_id = $2`, id, c.x.lojaB); err != nil {
				t.Fatal(err)
			}
		}},
		{"Antigo sem loja alguma", "R59 Sem loja", true, func(t *testing.T, id string) {
			if _, err := c.h.db.Sys.Exec(ctx, `DELETE FROM user_lojas WHERE user_id = $1`, id); err != nil {
				t.Fatal(err)
			}
		}},
		{"Loja inativada", "R59 Loja fechada", false, func(t *testing.T, _ string) {
			if _, err := c.h.db.Sys.Exec(ctx, `UPDATE lojas SET ativo = false WHERE id = $1`, c.x.lojaB); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(caso.nome, func(t *testing.T) {
			_, id, email := c.pessoa(t, caso.grupo, c.x.lojaA, c.x.lojaB)
			ag := criarAgend(t, c.naLoja(t, email, c.x.lojaB), vendasAgend(caso.nome, id, nil))
			if caso.antigo {
				c.antigo(t, ag.ID)
			}
			caso.tirar(t, id)
			if _, err := c.h.db.Sys.Exec(ctx, `UPDATE relatorio_agendamentos SET proxima_em = $2 WHERE id = $1`, ag.ID, c.rodada); err != nil {
				t.Fatal(err)
			}
			if err := c.h.app.RelAgendados.Rodar(c.ctx, c.rodada); err != nil {
				t.Fatal(err)
			}
			if n := len(emailsAgendados(c.h, caso.nome)); n != 0 {
				t.Fatalf("enviou %d e-mails", n)
			}
			var status, erro, motivo string
			var ativo bool
			if err := c.h.db.Sys.QueryRow(ctx, `SELECT e.status, e.erro, a.ativo, a.pausado_motivo FROM relatorio_execucoes e JOIN relatorio_agendamentos a ON a.id = e.agendamento_id WHERE a.id = $1`, ag.ID).
				Scan(&status, &erro, &ativo, &motivo); err != nil {
				t.Fatal(err)
			}
			if status != "falha" || !strings.Contains(erro, "loja") || ativo || motivo != erro {
				t.Fatalf("execução %s «%s», ativo %v, motivo «%s»", status, erro, ativo, motivo)
			}
			var avisos int
			if err := c.h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM notificacoes WHERE user_id = $1 AND aviso = 'relatorio_agendado'`, id).Scan(&avisos); err != nil || avisos != 1 {
				t.Fatalf("avisos: %d %v", avisos, err)
			}
		})
	}
}

func TestRelatorioAgendadoPersonalizadoLojaAtual(t *testing.T) {
	c := montarAgendLoja(t, "REL59 Pers")
	_, id, email := c.pessoa(t, "R59 Pers", c.x.lojaA, c.x.lojaB)
	naA, naB := c.naLoja(t, email, c.x.lojaA), c.naLoja(t, email, c.x.lojaB)
	def := defVendas(map[string]any{"colunas": []string{"cliente", "data", "valor"}, "filtros": map[string]string{"de": "2026-01-01", "ate": "2026-12-31"}})
	r := naB.do("POST", "/v1/relatorios-personalizados", entradaPers("Vendas sem loja", "eu", def))
	expect(t, r, 201)
	entrada := func(nome string) map[string]any {
		return entradaAgend(nome, map[string]any{"origem": "personalizado", "relatorio_id": "", "personalizado_id": r.M()["id"], "formato": "csv", "destinatarios": []string{id}})
	}
	ag := criarAgend(t, naB, entrada("Personalizado da filial"))
	if ag.Filtros["loja_id"] != c.x.lojaB {
		t.Fatalf("a loja atual não foi gravada no personalizado: %v", ag.Filtros)
	}
	corpo, csv := c.agendado(t, ag.ID, "Personalizado da filial")
	soTem(t, "personalizado", csv, false, true)
	if !strings.Contains(corpo, "Loja: "+c.nomeB+".") {
		t.Errorf("o e-mail não diz a loja:\n%s", corpo)
	}
	if agora := c.enviarAgora(t, naA, ag.ID, "Personalizado da filial"); agora != csv {
		t.Errorf("«Enviar agora» diferente do agendado:\n%s\n---\n%s", agora, csv)
	}
	// mudar só o horário não troca a loja do envio
	ed := entrada("Personalizado da filial")
	ed["hora"] = "09:00"
	re := naA.do("PUT", "/v1/relatorios-agendados/"+ag.ID, ed)
	expect(t, re, 200)
	var depois agendLojaRes
	re.JSON(&depois)
	if depois.Filtros["loja_id"] != c.x.lojaB {
		t.Errorf("a edição trocou a loja: %v", depois.Filtros)
	}
	// antigo: resolve na hora com a loja do login, sem relatório vazio
	c.antigo(t, ag.ID)
	var padrao string
	if err := c.h.db.Sys.QueryRow(context.Background(), `SELECT id::text FROM lojas WHERE id IN ($1,$2) ORDER BY nome LIMIT 1`, c.x.lojaA, c.x.lojaB).Scan(&padrao); err != nil {
		t.Fatal(err)
	}
	_, csv = c.agendado(t, ag.ID, "Personalizado da filial")
	soTem(t, "personalizado antigo", csv, padrao == c.x.lojaA, padrao == c.x.lojaB)
}

func TestRelatorioAgendadoLojaDoDestinatarioEDeOutraEmpresa(t *testing.T) {
	c := montarAgendLoja(t, "REL59 Iso")
	_, id, email := c.pessoa(t, "R59 Iso dono", c.x.lojaA, c.x.lojaB)
	_, soA, emailSoA := c.pessoa(t, "R59 Iso so A", c.x.lojaA)
	naB := c.naLoja(t, email, c.x.lojaB)
	corpo := vendasAgend("Para quem não tem a loja", id, nil)
	corpo["destinatarios"] = []string{id, soA}
	ag := criarAgend(t, naB, corpo)
	if ag.Filtros["loja_id"] != c.x.lojaB {
		t.Fatalf("a loja atual não foi gravada: %v", ag.Filtros)
	}
	if _, err := c.h.db.Sys.Exec(context.Background(), `UPDATE relatorio_agendamentos SET proxima_em = $2 WHERE id = $1`, ag.ID, c.rodada); err != nil {
		t.Fatal(err)
	}
	if err := c.h.app.RelAgendados.Rodar(c.ctx, c.rodada); err != nil {
		t.Fatal(err)
	}
	ms := emailsAgendados(c.h, "Para quem não tem a loja")
	if len(ms) != 1 || ms[0].Para != email || ms[0].Para == emailSoA {
		t.Errorf("só quem agendou deveria receber: %+v", ms)
	}
	var status, erro string
	if err := c.h.db.Sys.QueryRow(context.Background(), `SELECT status, erro FROM relatorio_execucoes WHERE agendamento_id = $1`, ag.ID).Scan(&status, &erro); err != nil {
		t.Fatal(err)
	}
	if status != "parcial" || !strings.Contains(erro, "não tem acesso à loja «"+c.nomeB+"»") {
		t.Errorf("o motivo não diz a loja: %s «%s»", status, erro)
	}

	outra, _ := c.h.empresa("REL59 Iso outra")
	var lojas []map[string]any
	outra.do("GET", "/v1/lojas", nil).JSON(&lojas)
	alheia := lojas[0]["id"].(string)
	// loja de outra empresa: recusada ao gravar, mesmo para quem tem acesso a tudo
	adminID := pessoaAgend(t, c.x.admin, emailDe(t, c.h, c.x.admin))
	expect(t, c.x.admin.do("POST", "/v1/relatorios-agendados", vendasAgend("Loja alheia", adminID, map[string]string{"loja_id": alheia})), 422)
	// gravada por fora: a rodada falha e não envia nada
	adm := criarAgend(t, c.x.admin, vendasAgend("Loja alheia gravada", adminID, nil))
	if _, err := c.h.db.Sys.Exec(context.Background(), `UPDATE relatorio_agendamentos SET filtros = jsonb_set(filtros, '{loja_id}', to_jsonb($2::text)) WHERE id = $1`, adm.ID, alheia); err != nil {
		t.Fatal(err)
	}
	r := c.x.admin.do("POST", "/v1/relatorios-agendados/"+adm.ID+"/enviar-agora", nil)
	expect(t, r, 200)
	if r.M()["status"] != "falha" || len(emailsAgendados(c.h, "Loja alheia gravada")) != 0 {
		t.Errorf("loja de outra empresa: %s", r.Body)
	}
}
