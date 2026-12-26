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

	"nitrous/api/internal/notificacoes"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/eventos"
)

// W-02: o sino do ERP. O consumidor «sino» roda no despachante de verdade (entregaTudo chama Rodada); os eventos são
// publicados na mesma transação como o negócio faria.

type notifPagina struct {
	Items []struct {
		ID          string  `json:"id"`
		Aviso       string  `json:"aviso"`
		Categoria   string  `json:"categoria"`
		Importancia string  `json:"importancia"`
		Titulo      string  `json:"titulo"`
		Texto       string  `json:"texto"`
		Link        string  `json:"link"`
		LojaID      *string `json:"loja_id"`
		LojaNome    string  `json:"loja_nome"`
		Lida        bool    `json:"lida"`
	} `json:"items"`
	Total    int `json:"total"`
	NaoLidas int `json:"nao_lidas"`
}

func notifs(t *testing.T, c *client, query string) notifPagina {
	t.Helper()
	var p notifPagina
	r := c.do("GET", "/v1/notificacoes"+query, nil)
	expect(t, r, 200)
	r.JSON(&p)
	return p
}

func selo(t *testing.T, c *client) int {
	t.Helper()
	var o struct {
		NaoLidas int `json:"nao_lidas"`
	}
	r := c.do("GET", "/v1/notificacoes/nao-lidas", nil)
	expect(t, r, 200)
	r.JSON(&o)
	return o.NaoLidas
}

// publicaNaLoja grava o evento na transação da empresa, como os módulos fazem (evento da loja do documento).
func publicaNaLoja(t *testing.T, h *harness, tenant uuid.UUID, tipo string, agregado uuid.UUID, loja *string, carga map[string]any) {
	t.Helper()
	txEmpresa(t, h, tenant, true, func(ctx context.Context, tx pgx.Tx) error {
		if loja == nil {
			return eventos.PublicarNaLoja(ctx, tx, tipo, agregado, nil, carga)
		}
		id := uuid.MustParse(*loja)
		carga["loja_id"] = id
		return eventos.PublicarNaLoja(ctx, tx, tipo, agregado, &id, carga)
	})
}

func limpaEventos(t *testing.T, h *harness) {
	t.Helper()
	if _, err := h.db.Sys.Exec(context.Background(), `TRUNCATE eventos CASCADE`); err != nil {
		t.Fatal(err)
	}
}

// Cada pessoa recebe só o que a permissão e as lojas dela liberam, e o aviso não duplica quando o evento é entregue de novo.
func TestNotificacoesFanOutPorPermissaoELojaEIdempotencia(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	x := novoCenarioLojas(t, h, "Notif FanOut")
	soB := usuarioComLojas(t, h, x.admin, "So B", gruposAmplos, []string{x.lojaB})
	semPerm := usuarioComLojas(t, h, x.admin, "Sem Perm", []string{"cadastros.clientes.ver"}, []string{x.lojaA, x.lojaB})
	var tid uuid.UUID
	if err := h.db.Sys.QueryRow(ctx, `SELECT tenant_id FROM lojas WHERE id = $1`, x.lojaA).Scan(&tid); err != nil {
		t.Fatal(err)
	}
	limpaEventos(t, h)

	notaA, notaB := uuid.New(), uuid.New()
	publicaNaLoja(t, h, tid, eventos.NotaRejeitada, notaA, &x.lojaA, map[string]any{"tipo": "nfe", "numero": 1482, "motivo": "Rejeição 539: duplicidade de NF-e"})
	publicaNaLoja(t, h, tid, eventos.NotaRejeitada, notaB, &x.lojaB, map[string]any{"tipo": "nfce", "numero": 7})
	entregaTudo(t, h)

	// administrador ("*") e quem tem as duas lojas: os dois avisos; só A: o da A; só B: o da B; sem permissão fiscal: nenhum
	for nome, esperado := range map[string]struct {
		c *client
		n int
	}{"admin": {x.admin, 2}, "ambas": {x.ambas, 2}, "soA": {x.soA, 1}, "soB": {soB, 1}, "semPerm": {semPerm, 0}} {
		if p := notifs(t, esperado.c, ""); p.Total != esperado.n || len(p.Items) != esperado.n || p.NaoLidas != esperado.n {
			t.Fatalf("%s: total %d, não lidas %d (esperava %d): %+v", nome, p.Total, p.NaoLidas, esperado.n, p.Items)
		}
		if selo(t, esperado.c) != esperado.n {
			t.Fatalf("%s: o selo do sino não bate com a lista", nome)
		}
	}
	a := notifs(t, x.soA, "")
	n := a.Items[0]
	if n.Titulo != "NF-e 1.482 rejeitada pela SEFAZ" || n.Texto != "Rejeição 539: duplicidade de NF-e" || n.Link != "/fiscal/nfe/"+notaA.String() ||
		n.Categoria != "fiscal" || n.Importancia != "critica" || n.Aviso != "nota_rejeitada" || n.LojaNome == "" || n.Lida {
		t.Fatalf("aviso da nota rejeitada: %+v", n)
	}
	if b := notifs(t, soB, "").Items[0]; b.Titulo != "NFC-e 7 rejeitada pela SEFAZ" || b.Link != "/fiscal/nfce/"+notaB.String() {
		t.Fatalf("aviso da nota B: %+v", b)
	}

	// o mesmo evento entregue de novo (pelo menos uma vez) não duplica nada
	var evento uuid.UUID
	if err := h.db.Sys.QueryRow(ctx, `SELECT id FROM eventos WHERE agregado_id = $1`, notaA).Scan(&evento); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if ok, err := h.app.Eventos.Reenviar(ctx, evento, "sino"); err != nil || !ok {
			t.Fatalf("reenviar: %v %v", ok, err)
		}
		entregaTudo(t, h)
	}
	if n := contar(t, h, `SELECT count(*) FROM notificacoes WHERE evento_id = $1`, evento); n != 3 { // admin, ambas, soA
		t.Fatalf("a redelivery duplicou ou perdeu avisos: %d (esperava 3)", n)
	}

	// no momento de ler vale a permissão de agora: quem a perdeu deixa de ver o aviso (perder a loja derruba a própria sessão, S-04)
	if _, err := h.db.Sys.Exec(ctx, `UPDATE grupos_acesso SET permissoes = '{cadastros.clientes.ver}' WHERE nome = 'So B'`); err != nil {
		t.Fatal(err)
	}
	if p := notifs(t, soB, ""); p.Total != 0 {
		t.Fatalf("soB perdeu a permissão fiscal e ainda vê os avisos: %+v", p)
	}
}

// Marcar como lido: por usuário, idempotente, só os próprios avisos; filtros, busca e paginação da lista.
func TestNotificacoesMarcarLidaFiltrosEPaginacao(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	x := novoCenarioLojas(t, h, "Notif Lidas")
	var tid uuid.UUID
	if err := h.db.Sys.QueryRow(ctx, `SELECT tenant_id FROM lojas WHERE id = $1`, x.lojaA).Scan(&tid); err != nil {
		t.Fatal(err)
	}
	limpaEventos(t, h)
	for i := range 5 {
		id := uuid.New()
		publicaNaLoja(t, h, tid, eventos.BoletoPago, id, &x.lojaA, map[string]any{"valor_pago": fmt.Sprintf("%d.50", 100+i)})
	}
	certificado := uuid.New()
	publicaNaLoja(t, h, tid, eventos.NotaCompraRecebida, certificado, &x.lojaA, map[string]any{"chave": "35261100000000000000550010000007731040007731"})
	entregaTudo(t, h)

	p := notifs(t, x.soA, "?ordem=recentes")
	if p.Total != 6 || p.NaoLidas != 6 {
		t.Fatalf("esperava 6 avisos não lidos: %+v", p)
	}
	if p.Items[0].Titulo != "Nova nota de compra recebida" || p.Items[0].Texto != "Chave final …7731. Falta lançar a entrada." {
		t.Fatalf("o mais recente deveria ser a nota de compra: %+v", p.Items[0])
	}
	if !strings.HasPrefix(p.Items[1].Texto, "Retorno bancário liquidou R$ 1") {
		t.Fatalf("texto do boleto: %q", p.Items[1].Texto)
	}

	// um aviso lido pela pessoa: o selo cai, a lista mantém, e marcar de novo não muda nada
	primeiro := p.Items[0].ID
	expect(t, x.soA.do("POST", "/v1/notificacoes/"+primeiro+"/lida", nil), 204)
	var lidaEm1, lidaEm2 time.Time
	h.db.Sys.QueryRow(ctx, `SELECT lida_em FROM notificacoes WHERE id = $1`, primeiro).Scan(&lidaEm1)
	expect(t, x.soA.do("POST", "/v1/notificacoes/"+primeiro+"/lida", nil), 204)
	h.db.Sys.QueryRow(ctx, `SELECT lida_em FROM notificacoes WHERE id = $1`, primeiro).Scan(&lidaEm2)
	if !lidaEm1.Equal(lidaEm2) || selo(t, x.soA) != 5 || notifs(t, x.soA, "").Total != 6 {
		t.Fatalf("marcar como lida: selo %d, lida_em %v → %v", selo(t, x.soA), lidaEm1, lidaEm2)
	}
	// o lido é por usuário: o administrador continua com 6 não lidos, e não marca o aviso de outra pessoa
	if selo(t, x.admin) != 6 {
		t.Fatalf("o lido do soA vazou para o administrador: %d", selo(t, x.admin))
	}
	expect(t, x.admin.do("POST", "/v1/notificacoes/"+primeiro+"/lida", nil), 404)
	expect(t, x.soA.do("POST", "/v1/notificacoes/"+uuid.NewString()+"/lida", nil), 404)
	expect(t, h.anon().do("GET", "/v1/notificacoes", nil), 401)

	// filtros e busca
	if p := notifs(t, x.soA, "?lida=nao"); p.Total != 5 {
		t.Fatalf("lida=nao: %d", p.Total)
	}
	if p := notifs(t, x.soA, "?lida=sim"); p.Total != 1 {
		t.Fatalf("lida=sim: %d", p.Total)
	}
	if p := notifs(t, x.soA, "?categoria=financeiro"); p.Total != 5 {
		t.Fatalf("categoria=financeiro: %d", p.Total)
	}
	if p := notifs(t, x.soA, "?categoria=compras"); p.Total != 1 {
		t.Fatalf("categoria=compras: %d", p.Total)
	}
	if p := notifs(t, x.soA, "?importancia=critica"); p.Total != 0 {
		t.Fatalf("importancia=critica: %d", p.Total)
	}
	if p := notifs(t, x.soA, "?busca=%7731"); p.Total != 0 { // o curinga do LIKE não é curinga
		t.Fatalf("busca com %%: %d", p.Total)
	}
	if p := notifs(t, x.soA, "?busca=final"); p.Total != 1 {
		t.Fatalf("busca=final: %d", p.Total)
	}
	if p := notifs(t, x.soA, "?loja_id="+x.lojaA); p.Total != 6 {
		t.Fatalf("loja_id A: %d", p.Total)
	}
	expect(t, x.soA.do("GET", "/v1/notificacoes?loja_id="+x.lojaB, nil), 403)
	hoje := br.Hoje() // o filtro de/ate é pelo dia de Brasília
	if p := notifs(t, x.soA, "?de="+hoje+"&ate="+hoje); p.Total != 6 {
		t.Fatalf("de/ate hoje: %d", p.Total)
	}
	if p := notifs(t, x.soA, "?ate=2020-01-01"); p.Total != 0 {
		t.Fatalf("ate 2020: %d", p.Total)
	}
	// paginação; a ordem padrão põe os não lidos primeiro
	p = notifs(t, x.soA, "?per_page=4&page=2")
	if p.Total != 6 || len(p.Items) != 2 || !p.Items[1].Lida {
		t.Fatalf("página 2: %+v", p)
	}
	if p := notifs(t, x.soA, "?per_page=4"); p.Items[0].Lida || p.NaoLidas != 5 {
		t.Fatalf("não lidos primeiro: %+v", p)
	}

	// marcar todas
	var m struct {
		Marcadas int `json:"marcadas"`
	}
	r := x.soA.do("POST", "/v1/notificacoes/lidas", map[string]any{"ids": []string{p.Items[0].ID}})
	expect(t, r, 200)
	r.JSON(&m)
	if m.Marcadas != 1 || selo(t, x.soA) != 4 {
		t.Fatalf("marcar só um: %+v selo %d", m, selo(t, x.soA))
	}
	r = x.soA.do("POST", "/v1/notificacoes/lidas", map[string]any{})
	expect(t, r, 200)
	r.JSON(&m)
	if m.Marcadas != 4 || selo(t, x.soA) != 0 {
		t.Fatalf("marcar todas: %+v selo %d", m, selo(t, x.soA))
	}
	if selo(t, x.admin) != 6 {
		t.Fatal("marcar todas do soA mexeu nos avisos do administrador")
	}
}

// O texto de cada tipo de evento e a ligação com a tela do fato.
func TestNotificacoesTextosDosEventos(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	x := novoCenarioLojas(t, h, "Notif Textos")
	b := carregarBase(t, x.admin)
	r := x.admin.do("POST", "/v1/produtos", produto(b, "Detergente Neutro 500 ml", nil))
	expect(t, r, 201)
	prod := uuid.MustParse(r.M()["id"].(string))
	var tid uuid.UUID
	if err := h.db.Sys.QueryRow(ctx, `SELECT tenant_id FROM lojas WHERE id = $1`, x.lojaA).Scan(&tid); err != nil {
		t.Fatal(err)
	}
	limpaEventos(t, h)

	lanc, cert, boleto, dev := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	publicaNaLoja(t, h, tid, eventos.EstoqueAbaixoDoMinimo, prod, &x.lojaA, map[string]any{"id": prod, "saldo": "3.000", "minimo": "12.000"})
	publicaNaLoja(t, h, tid, eventos.LancamentoVencendo, lanc, &x.lojaA, map[string]any{"numero": 41, "tipo": "pagar", "valor": "4320.00", "vencimento": "2026-11-26", "dias": 3})
	publicaNaLoja(t, h, tid, eventos.LancamentoVencido, uuid.New(), &x.lojaA, map[string]any{"numero": 42, "tipo": "receber", "valor": "99.90", "vencimento": "2026-11-21", "dias": -2})
	publicaNaLoja(t, h, tid, eventos.CertificadoVencendo, cert, &x.lojaB, map[string]any{"id": cert, "valido_ate": "2026-12-03", "dias": 15})
	publicaNaLoja(t, h, tid, eventos.BoletoPago, boleto, &x.lojaA, map[string]any{"data": "2026-11-20", "valor_pago": "4320.00"})
	publicaNaLoja(t, h, tid, eventos.DevolucaoCriada, dev, &x.lojaA, map[string]any{"codigo": "DEV-0031", "venda": "4118", "valor": "56.90"})
	// eventos sem aviso (negócio comum) não geram nada
	publicaNaLoja(t, h, tid, eventos.VendaCriada, uuid.New(), &x.lojaA, map[string]any{"total": "10.00"})
	entregaTudo(t, h)

	p := notifs(t, x.admin, "?per_page=50")
	if p.Total != 6 {
		t.Fatalf("esperava 6 avisos, vieram %d: %+v", p.Total, p.Items)
	}
	por := map[string]struct{ Titulo, Texto, Link, Categoria, Importancia string }{}
	for _, n := range p.Items {
		por[n.Aviso+"|"+n.Titulo] = struct{ Titulo, Texto, Link, Categoria, Importancia string }{n.Titulo, n.Texto, n.Link, n.Categoria, n.Importancia}
	}
	for chave, esp := range map[string][4]string{
		"estoque_minimo|Abaixo do mínimo: Detergente Neutro 500 ml":             {"Saldo 3 contra mínimo de 12 na ", "/itens/produtos/" + prod.String(), "estoque", "atencao"},
		"conta_vencendo|Conta a pagar nº 41 vence em 3 dias":                    {"R$ 4.320,00, vencimento 26/11/2026.", "/financeiro/contas-a-pagar/" + lanc.String(), "financeiro", "atencao"},
		"conta_vencida|Conta a receber nº 42 venceu há 2 dias":                  {"R$ 99,90, vencimento 21/11/2026.", "", "financeiro", "atencao"},
		"certificado_vencendo|Certificado digital de Filial B vence em 15 dias": {"Válido até 03/12/2026. Envie o novo arquivo antes disso.", "/fiscal/auxiliares", "fiscal", "critica"},
		"boleto_pago|Boleto pago":                                               {"Retorno bancário liquidou R$ 4.320,00.", "/financeiro/boletos", "financeiro", "info"},
		"devolucao_registrada|Devolução DEV-0031 registrada":                    {"venda 4118, R$ 56,90", "/vendas/devolucoes", "vendas", "info"},
	} {
		got, ok := por[chave]
		if !ok {
			t.Errorf("faltou o aviso %q; vieram %v", chave, por)
			continue
		}
		if !strings.Contains(got.Texto, esp[0]) || !strings.HasPrefix(got.Link, esp[1]) || got.Categoria != esp[2] || got.Importancia != esp[3] {
			t.Errorf("%s: %+v (esperava %v)", chave, got, esp)
		}
		// nenhum aviso carrega custo de item (S-08): só valores de contas e boletos, que o módulo financeiro já mostra
		if strings.Contains(strings.ToLower(got.Titulo+got.Texto), "custo") {
			t.Errorf("%s menciona custo: %+v", chave, got)
		}
	}
	// a Filial B: o certificado dela só chega a quem acessa a B
	if p := notifs(t, x.soA, "?per_page=50"); p.Total != 5 {
		t.Fatalf("soA (só loja A) deveria ver 5 avisos, viu %d", p.Total)
	}
}

// Preferências: padrão tudo ligado; desligar um aviço comum para de gerar o aviso; o crítico não se desliga; só os tipos da permissão.
func TestNotificacoesPreferencias(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	x := novoCenarioLojas(t, h, "Notif Prefs")
	semFin := usuarioComLojas(t, h, x.admin, "Sem Fin", []string{"fiscal.notas.ver"}, []string{x.lojaA})
	var tid uuid.UUID
	if err := h.db.Sys.QueryRow(ctx, `SELECT tenant_id FROM lojas WHERE id = $1`, x.lojaA).Scan(&tid); err != nil {
		t.Fatal(err)
	}
	limpaEventos(t, h)

	type prefs struct {
		Avisos []struct {
			Chave   string `json:"chave"`
			Critico bool   `json:"critico"`
			Sino    bool   `json:"sino"`
		} `json:"avisos"`
	}
	ler := func(c *client) prefs {
		var p prefs
		r := c.do("GET", "/v1/notificacoes/preferencias", nil)
		expect(t, r, 200)
		r.JSON(&p)
		return p
	}
	adm := ler(x.admin)
	if len(adm.Avisos) != len(notificacoes.Avisos()) {
		t.Fatalf("o administrador vê todos os tipos: %d de %d", len(adm.Avisos), len(notificacoes.Avisos()))
	}
	for _, a := range adm.Avisos {
		// NOT-02: os avisos de acompanhamento de vendas vêm desligados até a pessoa ligar; todos os outros, ligados
		desligado := a.Chave == "pedido_parado" || a.Chave == "meta_em_risco" || a.Chave == "credito_estourado" || a.Chave == "custo_subiu"
		if a.Sino == desligado {
			t.Fatalf("padrão: tudo ligado, menos os avisos de vendas e de custo (NOT-02, NOT-03): %+v", a)
		}
	}
	// fiscal.notas.ver vê a nota rejeitada (crítica) e, desde o FIS-04 (8b593b80e), os dois avisos da consulta agendada
	// e o comunicado da equipe (LX-12), que chega a todas as pessoas e não depende de permissão
	esperados := map[string]bool{"nota_rejeitada": true, "consulta_notas_falhando": false, "consulta_notas_voltou": false, "comunicado": true} // chave → crítico
	if p := ler(semFin); len(p.Avisos) != len(esperados) {
		t.Fatalf("quem só tem fiscal.notas.ver vê só os avisos fiscais das notas: %+v", p)
	} else {
		for _, a := range p.Avisos {
			if critico, ok := esperados[a.Chave]; !ok || a.Critico != critico {
				t.Fatalf("quem só tem fiscal.notas.ver vê só os avisos fiscais das notas: %+v", p)
			}
		}
	}

	// desligar o boleto pago: não recebe mais; o crítico não se desliga; tipo que a permissão não libera é recusado
	expect(t, x.soA.do("PUT", "/v1/notificacoes/preferencias", map[string]any{"avisos": []map[string]any{{"aviso": "boleto_pago", "sino": false}}}), 200)
	r := x.soA.do("PUT", "/v1/notificacoes/preferencias", map[string]any{"avisos": []map[string]any{{"aviso": "nota_rejeitada", "sino": false}}})
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "crítico") {
		t.Fatalf("a mensagem deveria explicar o aviso crítico: %s", r.Body)
	}
	expect(t, semFin.do("PUT", "/v1/notificacoes/preferencias", map[string]any{"avisos": []map[string]any{{"aviso": "boleto_pago", "sino": false}}}), 403)
	expect(t, x.soA.do("PUT", "/v1/notificacoes/preferencias", map[string]any{"avisos": []map[string]any{{"aviso": "inventado", "sino": false}}}), 422)

	publicaNaLoja(t, h, tid, eventos.BoletoPago, uuid.New(), &x.lojaA, map[string]any{"valor_pago": "10.00"})
	publicaNaLoja(t, h, tid, eventos.NotaRejeitada, uuid.New(), &x.lojaA, map[string]any{"tipo": "nfe", "numero": 9})
	entregaTudo(t, h)
	if p := notifs(t, x.soA, ""); p.Total != 1 || p.Items[0].Aviso != "nota_rejeitada" {
		t.Fatalf("soA desligou o boleto pago: %+v", p.Items)
	}
	if p := notifs(t, x.admin, ""); p.Total != 2 {
		t.Fatalf("a preferência do soA não vale para o administrador: %d", p.Total)
	}

	// restaurar o padrão
	for _, a := range func() prefs {
		var p prefs
		r := x.soA.do("DELETE", "/v1/notificacoes/preferencias", nil)
		expect(t, r, 200)
		r.JSON(&p)
		return p
	}().Avisos {
		if a.Sino == (a.Chave == "pedido_parado" || a.Chave == "meta_em_risco" || a.Chave == "credito_estourado" || a.Chave == "custo_subiu") {
			t.Fatalf("depois de restaurar tudo volta ao padrão: %+v", a)
		}
	}
	publicaNaLoja(t, h, tid, eventos.BoletoPago, uuid.New(), &x.lojaA, map[string]any{"valor_pago": "11.00"})
	entregaTudo(t, h)
	if p := notifs(t, x.soA, "?categoria=financeiro"); p.Total != 1 {
		t.Fatalf("restaurado, o boleto pago volta a avisar: %d", p.Total)
	}
}

// Aprovações (OE-19): quem pede não recebe o próprio pedido; quem aprova recebe; a decisão volta a quem pediu.
func TestNotificacoesAprovacoes(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Notif Aprovacao")
	x := montarAlcada(t, c)
	aprovador, _ := usuarioNoGrupo(t, h, c, "Aprovador", []string{"alcada.aprovar", "alcada.ver"})
	outro, _ := usuarioNoGrupo(t, h, c, "Outro", []string{"cadastros.clientes.ver"})
	definirAlcada(t, c, "compra", "100,00", true, nil)
	limpaEventos(t, h)

	r := c.do("POST", "/v1/compras-produtos", x.compra(x.emAberto, "12"))
	expect(t, r, 201)
	ap := solicitar(t, c, "compra", r.M()["id"].(string))
	entregaTudo(t, h)
	if p := notifs(t, aprovador, ""); p.Total != 1 || p.Items[0].Aviso != "aprovacao_pedida" || !strings.HasPrefix(p.Items[0].Titulo, "Aprovação pedida: compra nº") ||
		!strings.Contains(p.Items[0].Texto, "R$ 120,00") || !strings.Contains(p.Items[0].Texto, "Reposição urgente") || p.Items[0].Link != "/estoque/compras-produtos?compra="+r.M()["id"].(string) {
		t.Fatalf("o aprovador deveria receber o pedido: %+v", p.Items)
	}
	if p := notifs(t, c, ""); p.Total != 0 {
		t.Fatalf("quem pediu não recebe o próprio pedido (nem o administrador, que também aprovaria): %+v", p.Items)
	}
	if p := notifs(t, outro, ""); p.Total != 0 {
		t.Fatalf("quem não aprova não recebe: %+v", p.Items)
	}

	expect(t, aprovador.do("POST", "/v1/aprovacoes/"+ap+"/aprovar", map[string]any{"motivo": "ok"}), 200)
	entregaTudo(t, h)
	if p := notifs(t, c, ""); p.Total != 1 || p.Items[0].Aviso != "aprovacao_decidida" || !strings.HasPrefix(p.Items[0].Titulo, "Aprovado: compra nº") {
		t.Fatalf("a decisão volta a quem pediu: %+v", p.Items)
	}
	if p := notifs(t, aprovador, ""); p.Total != 1 {
		t.Fatalf("o aprovador não recebe a própria decisão: %+v", p.Items)
	}

	r = c.do("POST", "/v1/compras-produtos", x.compra(x.emAberto, "30"))
	expect(t, r, 201)
	ap2 := solicitar(t, c, "compra", r.M()["id"].(string))
	expect(t, aprovador.do("POST", "/v1/aprovacoes/"+ap2+"/rejeitar", map[string]any{"motivo": "Preço acima do combinado"}), 200)
	entregaTudo(t, h)
	p := notifs(t, c, "?lida=nao")
	if p.Total != 2 || !strings.HasPrefix(p.Items[0].Titulo, "Rejeitado: compra nº") && !strings.HasPrefix(p.Items[1].Titulo, "Rejeitado: compra nº") {
		t.Fatalf("a rejeição também volta: %+v", p.Items)
	}
}

// MCP: a chave lê os avisos da pessoa dona dela, só dos tipos que o escopo da chave libera; marcar como lido não existe por lá.
func TestNotificacoesMCP(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	x := novoCenarioLojas(t, h, "Notif MCP")
	var tid uuid.UUID
	if err := h.db.Sys.QueryRow(ctx, `SELECT tenant_id FROM lojas WHERE id = $1`, x.lojaA).Scan(&tid); err != nil {
		t.Fatal(err)
	}
	limpaEventos(t, h)
	publicaNaLoja(t, h, tid, eventos.NotaRejeitada, uuid.New(), &x.lojaA, map[string]any{"tipo": "nfe", "numero": 5})
	publicaNaLoja(t, h, tid, eventos.CertificadoVencendo, uuid.New(), &x.lojaA, map[string]any{"valido_ate": "2026-12-03", "dias": 7})
	entregaTudo(t, h)
	if p := notifs(t, x.soA, ""); p.Total != 2 {
		t.Fatalf("a pessoa vê os dois avisos: %d", p.Total)
	}

	s := h.sessaoMCP(t, x.soA)
	res, err := s.CallTool(ctx, &mcp.CallToolParams{Name: "listar_notificacoes", Arguments: map[string]any{"lida": "nao"}})
	if err != nil || res.IsError {
		t.Fatalf("listar_notificacoes: %v %v", err, res)
	}
	txt := textoMCP(res)
	if !strings.Contains(txt, "NF-e 5 rejeitada") {
		t.Fatalf("a chave deveria ler o aviso da nota: %s", txt)
	}
	if strings.Contains(txt, "Certificado digital") { // mcp:read não inclui fiscal.certificado.ver
		t.Fatalf("a chave leu um aviso que o escopo dela não libera: %s", txt)
	}
	res, err = s.CallTool(ctx, &mcp.CallToolParams{Name: "contar_notificacoes_nao_lidas"})
	if err != nil || res.IsError || !strings.Contains(textoMCP(res), `"nao_lidas":1`) {
		t.Fatalf("contar_notificacoes_nao_lidas: %v %v", err, res)
	}
	tools, _ := s.ListTools(ctx, nil)
	for _, tl := range tools.Tools {
		if strings.Contains(tl.Name, "notificac") && tl.Name != "listar_notificacoes" && tl.Name != "contar_notificacoes_nao_lidas" &&
			tl.Name != "ler_preferencias_notificacao" && tl.Name != "salvar_preferencias_notificacao" { // NOT-04: preferências não marcam lido
			t.Fatalf("o MCP não marca avisos como lidos: %s", tl.Name)
		}
	}
}

// Isolamento: cada empresa só enxerga os próprios avisos e preferências; o expurgo (nitrous_sys) apaga só o que passou dos 90 dias.
func TestIsolamentoNotificacoes(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	a, emailA := h.empresa("Notif Iso A")
	b, emailB := h.empresa("Notif Iso B")
	tA, tB := tenantDe(t, h, emailA), tenantDe(t, h, emailB)
	limpaEventos(t, h)
	publicaNaLoja(t, h, tA, eventos.NotaRejeitada, uuid.New(), nil, map[string]any{"tipo": "nfe", "numero": 3})
	entregaTudo(t, h)
	pa := notifs(t, a, "")
	if pa.Total != 1 {
		t.Fatalf("empresa A deveria ter 1 aviso: %+v", pa)
	}
	expect(t, a.do("PUT", "/v1/notificacoes/preferencias", map[string]any{"avisos": []map[string]any{{"aviso": "boleto_pago", "sino": false}}}), 200)
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO usuario_notificacao_envios (tenant_id, user_id, tipo, dia) SELECT tenant_id, id, 'resumo', current_date FROM users WHERE tenant_id = $1 LIMIT 1`, tA); err != nil {
		t.Fatal(err)
	}

	for _, tabela := range []string{"notificacoes", "notificacao_preferencias", "usuario_notificacao_envios"} {
		txEmpresa(t, h, tB, false, func(ctx context.Context, tx pgx.Tx) error {
			var n int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM `+tabela).Scan(&n); err != nil {
				return err
			}
			if n != 0 {
				return fmt.Errorf("a empresa B enxerga %d linha(s) de %s da empresa A", n, tabela)
			}
			return nil
		})
		// e a B não grava com o tenant da A
		txEmpresa(t, h, tB, false, func(ctx context.Context, tx pgx.Tx) error {
			var err error
			if tabela == "notificacoes" {
				_, err = tx.Exec(ctx, `INSERT INTO notificacoes (id, tenant_id, user_id, evento_id, aviso, categoria, importancia, titulo, ocorrida_em)
					SELECT gen_random_uuid(), $1, id, gen_random_uuid(), 'boleto_pago', 'financeiro', 'info', 'x', now() FROM users LIMIT 1`, tA)
			} else if tabela == "usuario_notificacao_envios" {
				_, err = tx.Exec(ctx, `INSERT INTO usuario_notificacao_envios (tenant_id, user_id, tipo, dia) SELECT $1, id, 'resumo', current_date FROM users LIMIT 1`, tA)
			} else {
				_, err = tx.Exec(ctx, `INSERT INTO notificacao_preferencias (tenant_id, user_id, aviso, sino) VALUES ($1, gen_random_uuid(), 'boleto_pago', false)`, tA)
			}
			if err == nil {
				return fmt.Errorf("a empresa B gravou em %s com o tenant da A", tabela)
			}
			return nil
		})
	}
	if pb := notifs(t, b, ""); pb.Total != 0 || selo(t, b) != 0 {
		t.Fatalf("API: a empresa B vê avisos da A: %+v", pb)
	}
	expect(t, b.do("POST", "/v1/notificacoes/"+pa.Items[0].ID+"/lida", nil), 404)
	if n := contar(t, h, `SELECT count(*) FROM notificacoes WHERE lida_em IS NOT NULL`); n != 0 {
		t.Fatalf("a empresa B marcou o aviso da A como lido: %d", n)
	}
	// os dois ficam sem permissão de alterar o aviso de outro usuário por SQL direto (RLS por tenant)
	if _, err := h.db.App.Exec(ctx, `UPDATE notificacoes SET titulo = 'x'`); err != nil {
		t.Fatal(err)
	}
	if n := contar(t, h, `SELECT count(*) FROM notificacoes WHERE titulo = 'x'`); n != 0 {
		t.Fatalf("o papel da aplicação sem empresa alterou %d aviso(s)", n)
	}

	// expurgo: o aviso de 91 dias sai, o de hoje fica
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO notificacoes (id, tenant_id, user_id, evento_id, aviso, categoria, importancia, titulo, ocorrida_em)
		SELECT gen_random_uuid(), tenant_id, id, gen_random_uuid(), 'boleto_pago', 'financeiro', 'info', 'antigo', now() - interval '91 days' FROM users WHERE tenant_id = $1 LIMIT 1`, tA); err != nil {
		t.Fatal(err)
	}
	if err := notificacoes.NewService(h.api).Consumidor().Expurgar(ctx); err != nil {
		t.Fatal(err)
	}
	if n := contar(t, h, `SELECT count(*) FROM notificacoes WHERE titulo = 'antigo'`); n != 0 {
		t.Fatal("o expurgo não apagou o aviso de 91 dias")
	}
	if n := contar(t, h, `SELECT count(*) FROM notificacoes WHERE titulo <> 'antigo'`); n != 1 {
		t.Fatalf("o expurgo apagou o aviso recente: %d", n)
	}
}
