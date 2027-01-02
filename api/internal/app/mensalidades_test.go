package app_test

// SAAS-06: a cobrança das mensalidades com o Asaas falso e o relógio fixo. Nada sai do processo.

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/integracoes/asaas"
	"nitrous/api/internal/mensalidades"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/config"
	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/mail"
)

const rotaAvisoAsaas = "/v1/publico/cobranca/asaas"

type cobranca struct {
	t      *testing.T
	h      *harness
	c      *client
	falso  *asaas.Falso
	svc    *mensalidades.Service
	tenant uuid.UUID
	ctx    context.Context
	agora  *atomic.Int64
}

func cobrancaCfg(c *config.Config) {
	c.CobrancaModo, c.AsaasFalso = "sandbox", true
}

// segunda-feira, dia útil: teste vencido → primeiro vencimento na quinta, 04/03/2027
var inicioDaCobranca = time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC)

func setupCobranca(t *testing.T, mais ...func(*config.Config)) *cobranca {
	t.Helper()
	h := setupCfg(t, func(c *config.Config) {
		cobrancaCfg(c)
		for _, m := range mais {
			m(c)
		}
	})
	limpar := func() {
		for _, q := range []string{
			`TRUNCATE plataforma_faturas, plataforma_assinaturas, plataforma_cobranca_eventos`,
			`TRUNCATE plataforma_termos CASCADE`,
			`DELETE FROM plataforma_config WHERE chave = 'cobranca_regua'`,
			`UPDATE plataforma_planos SET preco_mensal = NULL, preco_anual = NULL`,
		} {
			execSys(t, h, q)
		}
	}
	limpar()
	t.Cleanup(limpar)
	execSys(t, h, `UPDATE plataforma_planos SET preco_mensal = 100, preco_anual = 1000 WHERE codigo = 'essencial'`)
	execSys(t, h, `UPDATE plataforma_planos SET preco_mensal = 300, preco_anual = 3000 WHERE codigo = 'pro'`)
	execSys(t, h, `INSERT INTO plataforma_termos (id, versao, titulo, texto, publicado_em, publicado_por)
		VALUES (gen_random_uuid(), 1, 'Termos de teste', 'Texto inventado para o teste.', now(), 'teste@nitrous.test')`)
	x := &cobranca{t: t, h: h, svc: h.app.Mensalidades, falso: h.app.AsaasFalso, agora: &atomic.Int64{}}
	x.agora.Store(inicioDaCobranca.Unix())
	relogio := func() time.Time { return time.Unix(x.agora.Load(), 0).UTC() }
	h.app.Plataforma.Now = relogio
	x.falso.Now = relogio
	x.c, x.tenant, x.ctx = x.empresa("Loja Mensalidade")
	return x
}

// empresa cadastra uma empresa com CNPJ e o teste já vencido.
func (x *cobranca) empresa(nome string) (*client, uuid.UUID, context.Context) {
	x.t.Helper()
	c, email := x.h.empresa(nome)
	var tenant, usuario uuid.UUID
	if err := x.h.db.Sys.QueryRow(context.Background(), `SELECT tenant_id, id FROM users WHERE email = $1`, email).Scan(&tenant, &usuario); err != nil {
		x.t.Fatal(err)
	}
	execSys(x.t, x.h, `UPDATE tenants SET plano = 'essencial', situacao = 'teste', teste_ate = $2 WHERE id = $1`, tenant, inicioDaCobranca.AddDate(0, 0, -2))
	execSys(x.t, x.h, `UPDATE lojas SET cnpj = '11222333000181' WHERE tenant_id = $1`, tenant)
	ctx := authctx.With(context.Background(), authctx.Principal{TenantID: tenant, UserID: usuario, Nome: "Admin", Tipo: "usuario", Canal: "api", Perms: []string{"*"}})
	return c, tenant, ctx
}

// dia leva o relógio ao meio-dia de uma data.
func (x *cobranca) dia(data string) {
	x.t.Helper()
	d, err := time.Parse("2006-01-02", data)
	if err != nil {
		x.t.Fatal(err)
	}
	x.agora.Store(d.Add(12 * time.Hour).Unix())
}

func (x *cobranca) pedido(plano string) mensalidades.PedidoAssinatura {
	return mensalidades.PedidoAssinatura{Ciclo: mensalidades.CicloMensal, Plano: plano, TermosVersao: 1}
}

func (x *cobranca) contratar() mensalidades.ContaAssinatura {
	x.t.Helper()
	o, err := x.svc.Contratar(x.ctx, x.pedido("essencial"))
	if err != nil {
		x.t.Fatal(err)
	}
	return o
}

func (x *cobranca) conta() mensalidades.ContaAssinatura {
	x.t.Helper()
	o, err := x.svc.Conta(x.ctx)
	if err != nil {
		x.t.Fatal(err)
	}
	return o
}

func (x *cobranca) rodar() {
	x.t.Helper()
	if err := x.svc.Rodar(context.Background()); err != nil {
		x.t.Fatal(err)
	}
}

// vivas são as cobranças não excluídas no Asaas falso.
func (x *cobranca) vivas() []asaas.Cobranca {
	var out []asaas.Cobranca
	for _, c := range x.falso.Cobrancas() {
		if !c.Excluida {
			out = append(out, c)
		}
	}
	return out
}

func (x *cobranca) unica() asaas.Cobranca {
	x.t.Helper()
	l := x.vivas()
	if len(l) != 1 {
		x.t.Fatalf("esperava uma cobrança no provedor, há %d: %+v", len(l), l)
	}
	return l[0]
}

func (x *cobranca) pagar(id string) {
	x.t.Helper()
	if err := x.falso.Confirmar(id, asaas.FormaPix); err != nil {
		x.t.Fatal(err)
	}
}

func (x *cobranca) texto(consulta string, args ...any) string {
	x.t.Helper()
	var v string
	if err := x.h.db.Sys.QueryRow(context.Background(), consulta, args...).Scan(&v); err != nil {
		x.t.Fatal(err)
	}
	return v
}

func (x *cobranca) situacaoDaEmpresa() string {
	return x.texto(`SELECT situacao || '/' || cobranca_status FROM tenants WHERE id = $1`, x.tenant)
}

func (x *cobranca) faturas() string {
	return x.texto(`SELECT coalesce(string_agg(tipo || ':' || estado || ':' || valor::text, ' ' ORDER BY criada_em, id), '') FROM plataforma_faturas WHERE empresa_id = $1`, x.tenant)
}

func (x *cobranca) gravacao() resp {
	return x.c.do("POST", "/v1/chaves-api", map[string]any{"nome": "k", "escopos": []string{"mcp:read"}})
}

func ato() mensalidades.Ato {
	return mensalidades.Ato{Quem: uuid.New(), Motivo: "motivo de teste", Auditar: func(context.Context, pgx.Tx) error { return nil }}
}

func TestCobrancaDesligadaNaoTemAvisoNemRotina(t *testing.T) {
	h := setup(t)
	expect(t, h.anon().do("POST", rotaAvisoAsaas, map[string]any{"id": "evt_1", "event": "PAYMENT_RECEIVED"}), 404)
	if h.app.AsaasFalso != nil || h.app.Mensalidades.Ligada() {
		t.Fatal("sem NITROUS_COBRANCA não há provedor nem cobrança")
	}
	select {
	case <-h.app.Mensalidades.Iniciar(context.Background()):
	default:
		t.Fatal("desligada não programa rotina")
	}
	_, email := h.empresa("Loja Desligada")
	var tenant uuid.UUID
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT tenant_id FROM users WHERE email = $1`, email).Scan(&tenant); err != nil {
		t.Fatal(err)
	}
	o, err := h.app.Mensalidades.Conta(authctx.With(context.Background(), authctx.Principal{TenantID: tenant, Tipo: "usuario", Perms: []string{"*"}}))
	if err != nil || o.Ligada || o.Situacao != mensalidades.SituacaoDesligada {
		t.Fatalf("conta desligada: %+v %v", o, err)
	}
}

func TestCobrancaAvisoDoAsaas(t *testing.T) {
	x := setupCobranca(t)
	if s := x.conta().Situacao; s != mensalidades.SituacaoSemAssinatura {
		t.Fatalf("antes de contratar: %s", s)
	}
	o := x.contratar()
	if o.Situacao != mensalidades.SituacaoAguardandoPagamento || o.FaturaAberta == nil || o.FaturaAberta.Valor != "100.00" ||
		o.FaturaAberta.Vencimento != "2027-03-04" || !strings.HasPrefix(o.FaturaAberta.Link, "https://sandbox.asaas.com/") {
		t.Fatalf("contratação: %+v %+v", o, o.FaturaAberta)
	}
	c := x.unica()
	if x.situacaoDaEmpresa() != "teste/nenhuma" {
		t.Fatalf("contratar não ativa: %s", x.situacaoDaEmpresa())
	}
	expect(t, x.gravacao(), 409) // o teste venceu: continua só consulta até pagar (R7)

	// segredo errado ou ausente: recusado antes de qualquer efeito
	req, _ := http.NewRequest("POST", x.h.srv.URL+rotaAvisoAsaas, strings.NewReader(`{"id":"evt_x","event":"PAYMENT_RECEIVED","payment":{"id":"`+c.ID+`"}}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("asaas-access-token", strings.Repeat("a", 48))
	expect(t, x.c.h.anon().send(req), 401)
	expect(t, x.h.anon().do("POST", rotaAvisoAsaas, map[string]any{"id": "evt_y", "event": "PAYMENT_RECEIVED"}), 401)
	if n := x.texto(`SELECT count(*)::text FROM plataforma_cobranca_eventos`); n != "0" {
		t.Fatalf("aviso sem segredo não é guardado: %s", n)
	}

	// corpo forjado: diz «recebido», o provedor diz «pendente»
	if s := x.falso.Entregar(asaas.Evento{ID: "evt_forjado", Evento: "PAYMENT_RECEIVED", Cobranca: &asaas.Cobranca{ID: c.ID, Status: asaas.StatusRecebida}}); s >= 300 {
		t.Fatalf("aviso: %d", s)
	}
	// cobrança desconhecida: 200 e ignorado
	if s := x.falso.Entregar(asaas.Evento{ID: "evt_alheio", Evento: "PAYMENT_RECEIVED", Cobranca: &asaas.Cobranca{ID: "pay_inexistente"}}); s >= 300 {
		t.Fatalf("aviso desconhecido: %d", s)
	}
	if got := x.faturas(); got != "mensalidade:aberta:100.00" {
		t.Fatalf("corpo não muda o estado: %s", got)
	}
	if got := x.texto(`SELECT estado FROM plataforma_cobranca_eventos WHERE id = 'evt_alheio'`); got != "ignorado" {
		t.Fatalf("desconhecido: %s", got)
	}

	x.pagar(c.ID)
	if got := x.faturas(); got != "mensalidade:paga:100.00" {
		t.Fatalf("paga: %s", got)
	}
	if got := x.situacaoDaEmpresa(); got != "ativa/em_dia" {
		t.Fatalf("o pagamento ativa: %s", got)
	}
	expect(t, x.gravacao(), 201)

	// repetido e fora de ordem: sem efeito
	ev := x.falso.Eventos()[len(x.falso.Eventos())-1]
	antes := x.texto(`SELECT versao::text FROM plataforma_faturas WHERE empresa_id = $1`, x.tenant)
	consultas := x.falso.Contagem("obter_cobranca")
	if s := x.falso.Entregar(ev); s >= 300 {
		t.Fatalf("repetido: %d", s)
	}
	if x.falso.Contagem("obter_cobranca") != consultas || x.texto(`SELECT versao::text FROM plataforma_faturas WHERE empresa_id = $1`, x.tenant) != antes {
		t.Fatal("evento repetido teve efeito")
	}
	x.falso.Avisar("PAYMENT_OVERDUE", c.ID)
	if got := x.faturas(); got != "mensalidade:paga:100.00" {
		t.Fatalf("aviso de vencida depois de paga: %s", got)
	}

	// outra empresa não vê nada
	_, _, outra := x.empresa("Loja Vizinha")
	l, err := x.svc.Faturas(outra, httpapi.ListParams{})
	if err != nil || l.Total != 0 || len(l.Items) != 0 {
		t.Fatalf("isolamento: %+v %v", l, err)
	}
	if o, err := x.svc.Conta(outra); err != nil || o.FaturaAberta != nil || o.Plano != "" {
		t.Fatalf("isolamento da conta: %+v %v", o, err)
	}
	if l, err := x.svc.Faturas(x.ctx, httpapi.ListParams{}); err != nil || l.Total != 1 || l.Items[0].Estado != mensalidades.FaturaPaga {
		t.Fatalf("minhas faturas: %+v %v", l, err)
	}
}

func TestCobrancaRespostaPerdidaNaoDuplica(t *testing.T) {
	x := setupCobranca(t)
	x.falso.PerderResposta = 1
	o := x.contratar()
	if !o.ProvedorComFalha || x.faturas() != "mensalidade:a_enviar:100.00" {
		t.Fatalf("sem resposta a fatura fica para enviar: %+v %s", o, x.faturas())
	}
	x.rodar()
	x.unica()
	if x.falso.Contagem("criar_cobranca") != 1 || x.faturas() != "mensalidade:aberta:100.00" {
		t.Fatalf("repetiu o POST: %d %s", x.falso.Contagem("criar_cobranca"), x.faturas())
	}
	x.rodar()
	x.unica()
}

func TestCobrancaEmpresasIsentas(t *testing.T) {
	const dono = "dono.cobranca@nitrous.test"
	x := setupCobranca(t, func(c *config.Config) { c.AdminProdutoEmails = []string{dono} })
	isenta := func(nome string) {
		t.Helper()
		if s := x.conta().Situacao; s != mensalidades.SituacaoIsenta {
			t.Fatalf("%s: %s", nome, s)
		}
		if _, err := x.svc.Contratar(x.ctx, x.pedido("essencial")); err == nil {
			t.Fatalf("%s: isenta não contrata", nome)
		}
	}
	execSys(t, x.h, `UPDATE tenants SET sem_limites = true WHERE id = $1`, x.tenant)
	isenta("sem limites")
	execSys(t, x.h, `UPDATE tenants SET sem_limites = false WHERE id = $1`, x.tenant)
	execSys(t, x.h, `INSERT INTO plataforma_liberacoes (id, empresa_id, servico, origem, motivo) VALUES (gen_random_uuid(), $1, '*', 'manual', 'cortesia de teste')`, x.tenant)
	isenta("liberação manual de tudo")
	execSys(t, x.h, `DELETE FROM plataforma_liberacoes WHERE empresa_id = $1`, x.tenant)
	execSys(t, x.h, `UPDATE users SET email = $2 WHERE tenant_id = $1`, x.tenant, dono)
	isenta("empresa do dono")
	if len(x.falso.Cobrancas()) != 0 {
		t.Fatal("isenta não é cobrada")
	}
}

func TestCobrancaSemPrecoSemTermos(t *testing.T) {
	x := setupCobranca(t)
	execSys(t, x.h, `UPDATE plataforma_planos SET preco_mensal = NULL, preco_anual = NULL`)
	if s := x.conta().Situacao; s != mensalidades.SituacaoSemPreco {
		t.Fatalf("sem preço: %s", s)
	}
	if _, err := x.svc.Contratar(x.ctx, x.pedido("essencial")); err == nil {
		t.Fatal("sem preço não contrata")
	}
	execSys(t, x.h, `UPDATE plataforma_planos SET preco_mensal = 100 WHERE codigo = 'essencial'`)
	execSys(t, x.h, `UPDATE plataforma_termos SET retirado_em = now()`)
	if s := x.conta().Situacao; s != mensalidades.SituacaoSemTermos {
		t.Fatalf("sem termos: %s", s)
	}
	if _, err := x.svc.Contratar(x.ctx, x.pedido("essencial")); err == nil {
		t.Fatal("sem termos não contrata")
	}
	anual := x.pedido("essencial")
	anual.Ciclo = mensalidades.CicloAnual
	execSys(t, x.h, `UPDATE plataforma_termos SET retirado_em = NULL`)
	if _, err := x.svc.Contratar(x.ctx, anual); err == nil {
		t.Fatal("sem preço anual só há o mensal")
	}
	if len(x.falso.Cobrancas()) != 0 {
		t.Fatal("nada foi cobrado")
	}
}

func TestCobrancaReguaRestricaoEReativacao(t *testing.T) {
	x := setupCobranca(t)
	x.contratar() // vence em 04/03
	x.pagar(x.unica().ID)
	execSys(t, x.h, `TRUNCATE plataforma_cobranca_eventos`)
	x.dia("2027-03-25") // dez dias antes do próximo vencimento (04/04, domingo → 05/04)
	x.rodar()
	if got := x.faturas(); got != "mensalidade:paga:100.00 mensalidade:aberta:100.00" {
		t.Fatalf("a próxima fatura sai com antecedência: %s", got)
	}
	segunda := x.vivas()[1]
	if segunda.Vencimento != "2027-04-05" {
		t.Fatalf("fim de semana passa para o dia útil: %s", segunda.Vencimento)
	}
	correio := x.h.app.Mail.(*mail.Memoria)
	passo := func(data, passo string) {
		t.Helper()
		x.dia(data)
		antes := len(correio.Todas())
		x.rodar()
		x.rodar()
		if got := x.texto(`SELECT avisos->>$2 FROM plataforma_faturas WHERE empresa_id = $1 AND estado <> 'paga'`, x.tenant, passo); got != data {
			t.Fatalf("passo %s em %s: %q", passo, data, got)
		}
		if n := len(correio.Todas()) - antes; n != 1 {
			t.Fatalf("passo %s: um e-mail só, saíram %d", passo, n)
		}
	}
	passo("2027-04-02", "antes")
	passo("2027-04-05", "vencimento")
	passo("2027-04-12", "depois") // cinco dias depois cai no sábado: sai na segunda
	x.dia("2027-04-19")           // 14 dias: ainda grava
	x.rodar()
	if s := x.conta(); s.Situacao != mensalidades.SituacaoEmAtraso || s.RestricaoEm != "2027-04-20" || x.situacaoDaEmpresa() != "ativa/pendente" {
		t.Fatalf("na carência: %+v %s", s, x.situacaoDaEmpresa())
	}
	expect(t, x.gravacao(), 201)

	x.dia("2027-04-20")
	x.falso.FalharProximas(100, 500)
	_ = x.svc.Rodar(context.Background())
	expect(t, x.gravacao(), 201) // o provedor não respondeu: não restringe (R11)
	x.falso.FalharProximas(0, 0)
	x.rodar()
	if s := x.conta().Situacao; s != mensalidades.SituacaoSomenteConsulta || x.situacaoDaEmpresa() != "ativa/atrasada" {
		t.Fatalf("restrita: %s %s", s, x.situacaoDaEmpresa())
	}
	r := x.gravacao()
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "plano-somente-leitura") || !strings.Contains(string(r.Body), "mensalidade em atraso") {
		t.Fatalf("mensagem da restrição: %s", r.Body)
	}
	plano := x.c.do("GET", "/v1/conta/plano", nil)
	expect(t, plano, 200)
	if plano.M()["motivo_somente_leitura"] != "atraso" {
		t.Fatalf("meu plano: %s", plano.Body)
	}
	// contratar de novo não serve para fugir do atraso
	if _, err := x.svc.Contratar(x.ctx, x.pedido("essencial")); err == nil {
		t.Fatal("já há assinatura")
	}

	x.pagar(segunda.ID)
	if x.situacaoDaEmpresa() != "ativa/em_dia" {
		t.Fatalf("reativada: %s", x.situacaoDaEmpresa())
	}
	expect(t, x.gravacao(), 201)
}

func TestCobrancaCancelarEVoltarNoMesmoMesNaoCobraDuasVezes(t *testing.T) {
	x := setupCobranca(t)
	x.contratar()
	x.pagar(x.unica().ID)
	x.dia("2027-03-10")
	o, err := x.svc.Cancelar(x.ctx, mensalidades.CancelamentoAssinatura{Motivo: "sem uso"})
	if err != nil || o.Situacao != mensalidades.SituacaoCancelamentoAgendado || o.CancelaEm != "2027-04-03" {
		t.Fatalf("cancelamento no fim do período pago: %+v %v", o, err)
	}
	o = x.contratar()
	if o.Situacao != mensalidades.SituacaoEmDia || x.faturas() != "mensalidade:paga:100.00" {
		t.Fatalf("mês pago não é cobrado de novo: %s %s", o.Situacao, x.faturas())
	}

	// mês não pago: fica exatamente uma fatura nova
	_, tenant, ctx := x.empresa("Loja Sem Pagar")
	x.tenant, x.ctx = tenant, ctx
	x.contratar()
	if _, err := x.svc.Cancelar(x.ctx, mensalidades.CancelamentoAssinatura{Motivo: "sem uso"}); err != nil {
		t.Fatal(err)
	}
	x.contratar()
	if got := x.faturas(); got != "mensalidade:cancelada:100.00 mensalidade:aberta:100.00" {
		t.Fatalf("uma fatura nova: %s", got)
	}
}

func TestCobrancaAmpliacaoProporcionalEEstorno(t *testing.T) {
	x := setupCobranca(t)
	x.contratar()
	primeira := x.unica()
	x.pagar(primeira.ID)
	x.dia("2027-03-19") // 16 dos 31 dias do período de 04/03 a 03/04
	o, err := x.svc.Alterar(x.ctx, x.pedido("pro"))
	if err != nil || o.Plano != "pro" || o.Valor != "300.00" {
		t.Fatalf("ampliação vale na hora: %+v %v", o, err)
	}
	// 200 × 16 ÷ 31 = 103,2258: arredonda a favor da empresa
	if got := x.faturas(); got != "mensalidade:paga:100.00 proporcional:aberta:103.22" {
		t.Fatalf("proporcional: %s", got)
	}
	if p := x.texto(`SELECT plano FROM tenants WHERE id = $1`, x.tenant); p != "pro" {
		t.Fatalf("plano da empresa: %s", p)
	}
	// reduzir só vale na renovação
	o, err = x.svc.Alterar(x.ctx, x.pedido("essencial"))
	if err != nil || o.Plano != "pro" || o.Mudanca == nil || o.Mudanca.Plano != "essencial" || o.Mudanca.ValeEm != "2027-04-04" {
		t.Fatalf("redução agendada: %+v %v", o, err)
	}

	var id uuid.UUID
	if err := x.h.db.Sys.QueryRow(context.Background(), `SELECT id FROM plataforma_faturas WHERE empresa_id = $1 AND estado = 'paga'`, x.tenant).Scan(&id); err != nil {
		t.Fatal(err)
	}
	e, err := x.svc.Estornar(context.Background(), id, mensalidades.EntradaEstornoMensalidade{Valor: "30.00"}, ato())
	if err != nil || !e.Concluido || e.Fatura.Estornado != "30.00" || e.Fatura.Estado != mensalidades.FaturaPaga {
		t.Fatalf("estorno parcial: %+v %v", e, err)
	}
	if _, err := x.svc.Estornar(context.Background(), id, mensalidades.EntradaEstornoMensalidade{Valor: "80.00"}, ato()); err == nil {
		t.Fatal("não devolve mais do que foi pago")
	}
	if x.situacaoDaEmpresa() != "ativa/em_dia" {
		t.Fatalf("estorno não muda o acesso: %s", x.situacaoDaEmpresa())
	}

	prop := x.vivas()[1]
	if err := x.falso.Confirmar(prop.ID, asaas.FormaBoleto); err != nil {
		t.Fatal(err)
	}
	if err := x.h.db.Sys.QueryRow(context.Background(), `SELECT id FROM plataforma_faturas WHERE empresa_id = $1 AND tipo = 'proporcional'`, x.tenant).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if _, err := x.svc.Estornar(context.Background(), id, mensalidades.EntradaEstornoMensalidade{Valor: "10.00"}, ato()); err == nil {
		t.Fatal("boleto só tem estorno total")
	}
	e, err = x.svc.Estornar(context.Background(), id, mensalidades.EntradaEstornoMensalidade{}, ato())
	if err != nil || e.Concluido || !strings.HasPrefix(e.Endereco, "https://sandbox.asaas.com/") {
		t.Fatalf("boleto: %+v %v", e, err)
	}
}

func TestCobrancaCupomPorCompetencia(t *testing.T) {
	x := setupCobranca(t)
	cupom := uuid.New()
	execSys(t, x.h, `DELETE FROM plataforma_cupom_usos WHERE cupom_id IN (SELECT id FROM plataforma_cupons WHERE codigo = 'MEIO-TESTE')`)
	execSys(t, x.h, `DELETE FROM plataforma_cupons WHERE codigo = 'MEIO-TESTE'`)
	execSys(t, x.h, `INSERT INTO plataforma_cupons (id, codigo, tipo, percentual, meses) VALUES ($1, 'MEIO-TESTE', 'percentual', 50, 1)`, cupom)
	t.Cleanup(func() {
		execSys(t, x.h, `DELETE FROM plataforma_cupom_usos WHERE cupom_id = $1`, cupom)
		execSys(t, x.h, `DELETE FROM plataforma_cupons WHERE id = $1`, cupom)
	})
	execSys(t, x.h, `INSERT INTO plataforma_cupom_usos (id, cupom_id, empresa_id, unico, acumulavel, origem, beneficio, em, inicio, fim)
		VALUES (gen_random_uuid(), $1, $2, true, false, 'console', '{"tipo":"percentual","percentual":"50","meses":1}', now(), '2027-03-01', '2027-04-01')`, cupom, x.tenant)
	if o := x.contratar(); o.FaturaAberta == nil || o.FaturaAberta.Valor != "50.00" || o.FaturaAberta.Desconto != "50.00" {
		t.Fatalf("competência de março com cupom: %+v", o.FaturaAberta)
	}
	x.pagar(x.unica().ID)
	x.dia("2027-03-25")
	x.rodar()
	if got := x.faturas(); got != "mensalidade:paga:50.00 mensalidade:aberta:100.00" {
		t.Fatalf("competência de abril sem cupom: %s", got)
	}
}

// registroDeTeste guarda o que foi para o log.
type registroDeTeste struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (r *registroDeTeste) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.b.Write(p)
}

func (r *registroDeTeste) texto() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.b.String()
}

func TestCobrancaNaoRegistraChaveNemCorpo(t *testing.T) {
	x := setupCobranca(t)
	x.contratar()
	c := x.unica()
	saida := &registroDeTeste{}
	antes := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(io.Writer(saida), &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(antes) })
	x.falso.FalharProximas(1, 500)
	x.falso.Entregar(asaas.Evento{ID: "evt_segredo", Evento: "PAYMENT_RECEIVED", Cobranca: &asaas.Cobranca{ID: c.ID, Link: "https://exemplo.nitrous.test/corpo-do-aviso", Valor: decimal.NewFromInt(100)}})
	if got := x.texto(`SELECT estado || ' ' || erro FROM plataforma_cobranca_eventos WHERE id = 'evt_segredo'`); got != "erro sem_resposta" {
		t.Fatalf("falha fica no evento: %s", got)
	}
	log := saida.texto()
	for _, proibido := range []string{x.falso.Chave, x.falso.TokenWebhook, "corpo-do-aviso", "11222333000181"} {
		if strings.Contains(log, proibido) {
			t.Fatalf("o registro traz %q", proibido)
		}
	}
	x.rodar()
	if _, err := x.svc.Conciliar(context.Background(), uuid.Nil, true); err != nil {
		t.Fatal(err)
	}
	if got := x.texto(`SELECT estado FROM plataforma_cobranca_eventos WHERE id = 'evt_segredo'`); got != "processado" {
		t.Fatalf("a conciliação repete o aviso com erro: %s", got)
	}
}

func TestCobrancaAvisoRespondeComSomenteLeituraDeEmergencia(t *testing.T) {
	x := setupCobranca(t, consoleCfg)
	execSys(t, x.h, `TRUNCATE plataforma_auditoria, plataforma_sessoes, plataforma_metricas`)
	dono := donoComDuasEtapas(t, x.h)
	x.contratar()
	var pagamento asaas.Cobranca
	for _, c := range x.vivas() {
		pagamento = c
	}
	ligar := func(v bool) {
		expect(t, dono.do("PUT", "/v1/plataforma/protecao/somente-leitura", map[string]any{"ligada": v, "motivo": "ensaio da emergência"}), 200)
	}
	ligar(true)
	t.Cleanup(func() { ligar(false) })
	x.pagar(pagamento.ID)
	if got := x.faturas(); got != "mensalidade:paga:100.00" {
		t.Fatalf("o aviso do provedor continua valendo: %s", got)
	}
}
