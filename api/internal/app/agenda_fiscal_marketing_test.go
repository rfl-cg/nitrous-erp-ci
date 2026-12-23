package app_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/agenda"
)

// AG-09b: camadas «Fiscal» e «Marketing» da Agenda.

type cenarioFiscalAg struct {
	x      cenarioLojas
	tenant string
	lojaC  string
}

func novoCenarioFiscalAg(t *testing.T, h *harness, nome string) cenarioFiscalAg {
	t.Helper()
	x := novoCenarioLojas(t, h, nome)
	ctx := context.Background()
	var tenant string
	if err := h.db.Sys.QueryRow(ctx, `SELECT id::text FROM tenants WHERE nome = $1`, nome).Scan(&tenant); err != nil {
		t.Fatal(err)
	}
	r := x.admin.do("POST", "/v1/lojas", map[string]any{"nome": "Filial C", "cnpj": "11444777000161"})
	expect(t, r, 201)
	return cenarioFiscalAg{x: x, tenant: tenant, lojaC: r.M()["id"].(string)}
}

func (c cenarioFiscalAg) certificado(t *testing.T, h *harness, loja string, dias int) {
	t.Helper()
	if _, err := h.db.Sys.Exec(context.Background(), `INSERT INTO fiscal_certificados (tenant_id, loja_id, titular, valido_de, valido_ate, impressao, pfx_cifrado, senha_cifrada)
		VALUES ($1, $2, 'LOJA TESTE LTDA', now() - interval '300 days', now() + make_interval(days => $3), 'abc', '\x00', '\x00')`, c.tenant, loja, dias); err != nil {
		t.Fatal(err)
	}
}

func (c cenarioFiscalAg) nota(t *testing.T, h *harness, loja string, modelo, numero int, autorizadaHa time.Duration) {
	t.Helper()
	chave := fmt.Sprintf("29%042d", numero) // UF da Bahia: o mesmo prazo do motor de emissão
	if _, err := h.db.Sys.Exec(context.Background(), `INSERT INTO notas_fiscais (id, tenant_id, loja_id, modelo, numero, status, chave, autorizada_em, token)
		VALUES ($1, $2, $3, $4, $5, 'autorizada', $6, now() - make_interval(secs => $7), $8)`,
		uuid.New(), c.tenant, loja, modelo, numero, chave, autorizadaHa.Seconds(), uuid.NewString()); err != nil {
		t.Fatal(err)
	}
}

func TestAgendaCamadaFiscal(t *testing.T) {
	h := setup(t)
	c := novoCenarioFiscalAg(t, h, "Agenda Fiscal")
	ctx := context.Background()
	c.certificado(t, h, c.x.lojaA, 29)           // vence em 29 dias: aparece
	c.certificado(t, h, c.x.lojaB, 400)          // em 400 dias: fora do intervalo
	c.certificado(t, h, c.lojaC, 29)             // loja fora do acesso de quem só tem a A
	c.nota(t, h, c.x.lojaA, 55, 1, time.Hour)    // NF-e autorizada há 1 h: prazo de 24 h ainda por vir
	c.nota(t, h, c.x.lojaA, 55, 2, 48*time.Hour) // prazo vencido: não aparece
	c.nota(t, h, c.lojaC, 55, 3, time.Hour)      // outra loja
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO pacote_contador_config (tenant_id, ativo, dia, email) VALUES ($1, true, 5, 'contador@nitrous.test')`, c.tenant); err != nil {
		t.Fatal(err)
	}
	q := fmt.Sprintf("de=%s&ate=%s", diaRelogio(0), diaRelogio(60))

	v := agendaDe(t, c.x.admin, q)
	if n, _, dia := v.tipo("certificado_vence"); n != 2 || dia != diaRelogio(29) && dia != diaRelogio(28) && dia != diaRelogio(30) {
		t.Fatalf("certificados: %d %s %+v", n, dia, v.Itens)
	}
	if n, titulo, _ := v.tipo("nota_prazo_cancelar"); n != 1 && n != 2 || !strings.Contains(titulo, "Prazo para cancelar") {
		t.Fatalf("prazo de cancelar: %d %q", n, titulo)
	}
	if n, _, _ := v.tipo("pacote_contador"); n != 1 {
		t.Fatalf("pacote do contador: %d", n)
	}
	for _, it := range v.Itens {
		if it.Camada == "fiscal" && !it.SomenteLeitura {
			t.Fatalf("item da camada deve ser somente leitura: %+v", it)
		}
	}
	// A nota vencida (2) nunca aparece: sobram as do prazo por vir (admin vê A e C).
	notas := 0
	for _, it := range v.Itens {
		if it.Tipo == "nota_prazo_cancelar" {
			notas += it.Quantidade // as notas do mesmo modelo com o prazo no mesmo dia vêm num item só
			if !strings.HasPrefix(it.Link, "/fiscal/nfe") {
				t.Fatalf("link da nota: %s", it.Link)
			}
		}
	}
	if notas != 2 {
		t.Fatalf("notas com prazo por vir (admin, lojas A e C): %d", notas)
	}

	// Quem só tem a loja A não vê o certificado nem a nota da loja C.
	soA := usuarioComLojas(t, h, c.x.admin, "Fiscal Loja A", []string{"agenda.ver", "fiscal.notas.ver"}, []string{c.x.lojaA})
	v = agendaDe(t, soA, q)
	if n, _, _ := v.tipo("certificado_vence"); n != 1 {
		t.Fatalf("escopo de lojas (certificado): %d", n)
	}
	if n, _, _ := v.tipo("nota_prazo_cancelar"); n != 1 {
		t.Fatalf("escopo de lojas (nota): %d", n)
	}
	if n, _, _ := v.tipo("pacote_contador"); n != 0 {
		t.Fatalf("o pacote exige fiscal.pacote_contador: %d", n)
	}
	// Só a loja B: o certificado dela vence em 400 dias.
	soB := usuarioComLojas(t, h, c.x.admin, "Fiscal Loja B", []string{"agenda.ver", "fiscal.notas.ver"}, []string{c.x.lojaB})
	if n, _, _ := agendaDe(t, soB, q).tipo("certificado_vence"); n != 0 {
		t.Fatalf("certificado em 400 dias não aparece: %d", n)
	}
	// Sem fiscal.notas.ver a camada fica trancada.
	sem := usuarioComLojas(t, h, c.x.admin, "Sem Fiscal Ag", []string{"agenda.ver"}, []string{c.x.lojaA})
	v = agendaDe(t, sem, q)
	if v.estado("fiscal") != "trancada" {
		t.Fatalf("camada sem permissão: %s", v.estado("fiscal"))
	}
	if n, _, _ := v.tipo("certificado_vence"); n != 0 {
		t.Fatalf("camada trancada vazou item: %d", n)
	}
	// Outra empresa não vê nada disto (RLS).
	outra, _ := h.empresa("Agenda Fiscal Outra")
	v = agendaDe(t, outra, q)
	for _, tp := range []string{"certificado_vence", "nota_prazo_cancelar", "pacote_contador"} {
		if n, _, _ := v.tipo(tp); n != 0 {
			t.Fatalf("outra empresa viu %s: %d", tp, n)
		}
	}
}

func TestAgendaCamadaMarketing(t *testing.T) {
	h := setup(t)
	c := novoCenarioFiscalAg(t, h, "Agenda Marketing")
	ctx := context.Background()
	camp := func(nome, situacao, loja string, dias int) {
		t.Helper()
		var lj any
		if loja != "" {
			lj = loja
		}
		if _, err := h.db.Sys.Exec(ctx, `INSERT INTO mk_campanhas (tenant_id, nome, situacao, condicoes, combinar, blocos, agendada_para, loja_id)
			VALUES ($1, $2, $3, '[]', 'e', '[]', now() + make_interval(days => $4), $5)`, c.tenant, nome, situacao, dias, lj); err != nil {
			t.Fatal(err)
		}
	}
	camp("Dia das Mães", "agendada", "", 3)
	camp("Só da B", "agendada", c.x.lojaB, 3)
	camp("Rascunho", "rascunho", "", 3)
	camp("Fora do intervalo", "agendada", "", 200)
	q := fmt.Sprintf("de=%s&ate=%s", diaRelogio(0), diaRelogio(10))

	v := agendaDe(t, c.x.admin, q)
	if n, _, _ := v.tipo("campanha_agendada"); n != 2 {
		t.Fatalf("campanhas agendadas (admin): %d %+v", n, v.Itens)
	}
	if v.estado("marketing") != "ok" {
		t.Fatalf("estado: %s", v.estado("marketing"))
	}
	soA := usuarioComLojas(t, h, c.x.admin, "Mkt Loja A", []string{"agenda.ver", "marketing.promocoes.ver"}, []string{c.x.lojaA})
	n, titulo, _ := agendaDe(t, soA, q).tipo("campanha_agendada")
	if n != 1 || !strings.Contains(titulo, "Dia das Mães") {
		t.Fatalf("a loja A vê só a campanha geral: %d %q", n, titulo)
	}
	sem := usuarioComLojas(t, h, c.x.admin, "Sem Mkt Ag", []string{"agenda.ver"}, []string{c.x.lojaA})
	v = agendaDe(t, sem, q)
	if v.estado("marketing") != "trancada" {
		t.Fatalf("camada sem marketing.promocoes.ver: %s", v.estado("marketing"))
	}
	if n, _, _ := v.tipo("campanha_agendada"); n != 0 {
		t.Fatalf("camada trancada vazou campanha: %d", n)
	}
	outra, _ := h.empresa("Agenda Marketing Outra")
	if n, _, _ := agendaDe(t, outra, q).tipo("campanha_agendada"); n != 0 {
		t.Fatalf("outra empresa viu campanha: %d", n)
	}
}

func TestAgendaCamadaMarketingRegua(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	x := novaCobranca(t, h, "Agenda Regua")
	x.politica(t, "2", "1", 0, false, true, "100")
	x.passos(t, passoT(3, "Lembrete", "Sua conta venceu."), passoT(7, "Segundo", "Ainda em aberto."))
	id := x.receberVencida(t, h, x.cliente, "100.00", -1) // venceu ontem: D+3 cai em hoje+2 e D+7 em hoje+6
	// Fora da seleção real da régua: conta sem cliente e conta de devolução de compra (nunca recebem lembrete).
	semPessoa := x.receberVencida(t, h, x.cliente, "50.00", -1)
	if _, err := h.db.Sys.Exec(ctx, `UPDATE lancamentos SET pessoa_id = NULL WHERE id = $1`, semPessoa); err != nil {
		t.Fatal(err)
	}
	devolucao := x.receberVencida(t, h, x.cliente, "60.00", -1)
	if _, err := h.db.Sys.Exec(ctx, `UPDATE lancamentos SET origem = 'devolucao_compra' WHERE id = $1`, devolucao); err != nil {
		t.Fatal(err)
	}
	q := fmt.Sprintf("de=%s&ate=%s", diaRelogio(0), diaRelogio(10))
	reguas := func(c *client) map[string]int {
		out := map[string]int{}
		for _, it := range agendaDe(t, c, q).Itens {
			if it.Tipo == "regua_cobranca" {
				out[it.Dia] = it.Quantidade
			}
		}
		return out
	}
	// Só a conta com cliente e de origem comum: um lembrete em cada passo, cada um no dia em que a rotina o publicaria.
	if got := reguas(x.c); len(got) != 2 || got[diaApos(x.agora, 2)] != 1 || got[diaApos(x.agora, 6)] != 1 {
		t.Fatalf("régua projetada: %v", got)
	}
	// Quem não vê contas a receber não vê a régua.
	soMkt := usuarioComLojas(t, h, x.c, "Mkt Sem Receber", []string{"agenda.ver", "marketing.promocoes.ver"}, []string{x.loja})
	if got := reguas(soMkt); len(got) != 0 {
		t.Fatalf("régua sem financeiro.receber.ver: %v", got)
	}
	// O passo já marcado pelo despachante (evento_marcas) sai da agenda.
	var venc string
	if err := h.db.Sys.QueryRow(ctx, `SELECT vencimento::text FROM lancamentos WHERE id = $1`, id).Scan(&venc); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO evento_marcas (tenant_id, chave, expira_em) VALUES ($1, $2, now() + interval '30 days')`, x.tenant, "cobranca.passo:"+id+":"+venc+":3"); err != nil {
		t.Fatal(err)
	}
	if got := reguas(x.c); len(got) != 1 || got[diaApos(x.agora, 6)] != 1 {
		t.Fatalf("passo já enviado: %v", got)
	}
	// Conta atrasada há 20 dias: só o passo mais alto alcançado (D+7) sai, hoje; os dias dos passos mais baixos (já passados) ficam vazios.
	x.receberVencida(t, h, x.cliente, "80.00", -20)
	if got := reguas(x.c); len(got) != 2 || got[diaRelogio(0)] != 1 || got[diaApos(x.agora, 6)] != 1 {
		t.Fatalf("conta atrasada há 20 dias: %v", got)
	}
	for _, it := range agendaDe(t, x.c, q).Itens {
		if it.Tipo == "regua_cobranca" && it.Dia == diaRelogio(0) && !strings.Contains(it.Subtitulo, "7 dias depois") {
			t.Fatalf("hoje só vale o passo mais alto: %+v", it)
		}
	}
	// Quem tem acesso só a outra loja não vê a régua desta.
	rl := x.c.do("POST", "/v1/lojas", map[string]any{"nome": "Filial Régua", "cnpj": "11222333000181"})
	expect(t, rl, 201)
	outraLoja := usuarioComLojas(t, h, x.c, "Mkt Outra Loja", []string{"agenda.ver", "marketing.promocoes.ver", "financeiro.receber.ver"}, []string{rl.M()["id"].(string)})
	if got := reguas(outraLoja); len(got) != 0 {
		t.Fatalf("régua de outra loja: %v", got)
	}
	// Loja com a régua desligada.
	x.politica(t, "2", "1", 0, false, false, "100")
	if got := reguas(x.c); len(got) != 0 {
		t.Fatalf("régua desligada na loja: %v", got)
	}
}

type fiscalQueQuebra struct{}

func (fiscalQueQuebra) Camada() agenda.InfoCamada {
	return agenda.InfoCamada{Chave: "fiscal", Nome: "Fiscal", Permissao: "fiscal.notas.ver"}
}
func (fiscalQueQuebra) Itens(ctx context.Context, tx pgx.Tx, f agenda.Filtro) ([]agenda.AgendaItem, error) {
	_, err := tx.Exec(ctx, `SELECT * FROM tabela_que_nao_existe`)
	return nil, err
}

// O erro do provedor Fiscal derruba só a camada dele: Marketing e os itens próprios seguem.
func TestAgendaCamadasFiscalMarketingFalha(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Agenda Fiscal Falha")
	expect(t, c.do("POST", "/v1/agenda/itens", map[string]any{"tipo": "compromisso", "titulo": "Segue de pé", "inicio": horaAg(0, 23, 0)}), 201)
	h.app.Agenda.Registrar(fiscalQueQuebra{})
	v := agendaDe(t, c, fmt.Sprintf("de=%s&ate=%s", diaRelogio(0), diaRelogio(1)))
	if v.estado("fiscal") != "indisponivel" || v.estado("marketing") != "ok" {
		t.Fatalf("camadas: %+v", v.Camadas)
	}
	if n, _, _ := v.tipo("compromisso"); n != 1 {
		t.Fatalf("o item próprio some junto: %+v", v.Itens)
	}
}

func TestMCPAgendaCamadasFiscalMarketing(t *testing.T) {
	h := setup(t)
	c := novoCenarioFiscalAg(t, h, "Agenda MCP Fiscal")
	c.certificado(t, h, c.x.lojaA, 5)
	s := h.sessaoMCP(t, c.x.admin)
	res, _ := s.CallTool(context.Background(), &mcp.CallToolParams{Name: "listar_agenda", Arguments: map[string]any{"de": diaRelogio(0), "ate": diaRelogio(10), "camadas": "fiscal,marketing"}})
	texto := textoMCP(res)
	if res.IsError || !strings.Contains(texto, "certificado_vence") || !strings.Contains(texto, `"chave":"marketing"`) {
		t.Fatalf("listar_agenda com as camadas novas: %s", texto)
	}
}
