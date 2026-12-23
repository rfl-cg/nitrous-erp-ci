package app_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/config"
	"nitrous/api/internal/platform/mail/mailtest"
)

// CRM-G13: jornadas por gatilho sobre a fila do MK. Datas fixas (o dia de Brasília que o teste escolhe), nunca a data de hoje.

func configJornadas(smtp *mailtest.Servidor) func(*config.Config) {
	return func(c *config.Config) {
		c.SMTPAddr = fmt.Sprintf("%s:%d", smtp.Host, smtp.Porta)
		c.SMTPFrom = "envio@nitrous.test"
		c.MarketingMailpit = true
		c.PublicURL = "https://api.nitrous.test"
		c.AppURL = "https://app.nitrous.test"
	}
}

func modeloJornada(t *testing.T, c *client, nome string) string {
	t.Helper()
	r := c.do("POST", "/v1/marketing/campanhas", map[string]any{
		"nome": nome, "assunto": "Um presente para você", "combinar": "e", "condicoes": []any{},
		"blocos": []any{map[string]any{"tipo": "texto", "texto": "Olá, {{primeiro_nome}}!"}},
	})
	expect(t, r, 200)
	return r.M()["id"].(string)
}

func criarJornada(t *testing.T, c *client, nome, gatilho string, dias int, modelo string, silencio int) string {
	t.Helper()
	r := c.do("POST", "/v1/marketing/jornadas", map[string]any{"nome": nome, "gatilho": gatilho, "dias": dias, "campanha_modelo_id": modelo, "silencio_dias": silencio})
	expect(t, r, 200)
	if r.M()["ativa"] != false {
		t.Fatalf("a jornada nasce desativada: %s", r.Body)
	}
	return r.M()["id"].(string)
}

// clienteJornada cria um cliente com consentimento (ou sem), nascimento opcional.
func clienteJornada(t *testing.T, h *harness, c *client, email, nascimento string, consente bool) string {
	t.Helper()
	id := clienteMarketing(t, c, email)
	if consente {
		expect(t, c.do("PUT", "/v1/clientes/"+id+"/consentimento-email", map[string]any{"ativo": true, "origem": "balcao"}), 200)
	}
	if nascimento != "" {
		if _, err := h.db.Sys.Exec(context.Background(), `UPDATE pessoas SET data_nascimento=$2::date WHERE id=$1`, id, nascimento); err != nil {
			t.Fatal(err)
		}
	}
	return id
}

// vendaJornada grava uma venda na data (dia de Brasília) com situação que lança financeiro (ou não, para a venda cancelada).
func vendaJornada(t *testing.T, h *harness, cliente string, numero int, data string, lancaFinanceiro bool) {
	t.Helper()
	tag, err := h.db.Sys.Exec(context.Background(), `INSERT INTO pedidos(id,tenant_id,loja_id,cliente_id,etapa,numero_venda,situacao_venda_id,data_venda,total,total_produtos,token)
		SELECT gen_random_uuid(),p.tenant_id,(SELECT id FROM lojas WHERE tenant_id=p.tenant_id ORDER BY id LIMIT 1),p.id,'venda',$2,
		       (SELECT id FROM situacoes_pedido WHERE tenant_id=p.tenant_id AND etapa='venda' AND lanca_financeiro=$4 ORDER BY id LIMIT 1),
		       $3::date,10,10,gen_random_uuid()::text
		FROM pessoas p WHERE p.id=$1`, cliente, numero, data, lancaFinanceiro)
	if err != nil || tag.RowsAffected() != 1 {
		t.Fatalf("venda %d de %s: %v", numero, data, err)
	}
}

func tenantDoClienteJornada(t *testing.T, h *harness, cliente string) uuid.UUID {
	t.Helper()
	var tenant uuid.UUID
	if err := h.db.Sys.QueryRow(context.Background(), "SELECT tenant_id FROM pessoas WHERE id=$1", cliente).Scan(&tenant); err != nil {
		t.Fatal(err)
	}
	return tenant
}

func destinatariosDaJornada(t *testing.T, h *harness, jornada string) []string {
	t.Helper()
	rows, err := h.db.Sys.Query(context.Background(), `SELECT e.email FROM mk_envios e JOIN mk_campanhas c ON c.id=e.campanha_id WHERE c.jornada_id=$1 ORDER BY e.email`, jornada)
	if err != nil {
		t.Fatal(err)
	}
	emails, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	return emails
}

// Cada gatilho dispara no dia certo (dia de Brasília), ninguém recebe o mesmo passo duas vezes, quem não tem consentimento ou está bloqueado
// fica de fora, e a fila do MK só manda dentro da janela das 8h às 20h e respeita quem saiu (SAIR) antes do envio.
func TestMarketingJornadasGatilhosIdempotenciaEJanela(t *testing.T) {
	smtp := servidorFalso(t, mailtest.Opcoes{})
	h := setupCfg(t, configJornadas(smtp))
	ctx := context.Background()
	if _, err := h.db.Sys.Exec(ctx, "TRUNCATE mk_cota_diaria"); err != nil {
		t.Fatal(err)
	}
	a, _ := h.empresa("Marketing Jornadas")
	aniv := clienteJornada(t, h, a, "aniv@nitrous.test", "1990-12-18", true)
	clienteJornada(t, h, a, "aniv-amanha@nitrous.test", "1990-12-19", true)
	bis := clienteJornada(t, h, a, "bissexto@nitrous.test", "1992-02-29", true)
	clienteJornada(t, h, a, "sem-consentimento@nitrous.test", "1990-12-18", false)
	clienteJornada(t, h, a, "bloqueado@nitrous.test", "1990-12-18", true)
	expect(t, a.do("POST", "/v1/marketing/bloqueios", map[string]any{"emails": []string{"bloqueado@nitrous.test"}}), 204)
	ambos := clienteJornada(t, h, a, "ambos@nitrous.test", "1990-12-18", true)
	vendaJornada(t, h, ambos, 801, "2026-12-11", true)
	pos := clienteJornada(t, h, a, "pos@nitrous.test", "", true)
	vendaJornada(t, h, pos, 802, "2026-12-11", true)
	antiga := clienteJornada(t, h, a, "pos-antiga@nitrous.test", "", true)
	vendaJornada(t, h, antiga, 803, "2026-12-01", true) // 01/12 + 7 = 08/12: o gatilho morreu antes da janela
	cancelada := clienteJornada(t, h, a, "pos-cancelada@nitrous.test", "", true)
	vendaJornada(t, h, cancelada, 804, "2026-12-11", false)
	rea := clienteJornada(t, h, a, "rea@nitrous.test", "", true)
	vendaJornada(t, h, rea, 805, "2026-11-18", true)
	voltou := clienteJornada(t, h, a, "rea-voltou@nitrous.test", "", true)
	vendaJornada(t, h, voltou, 806, "2026-11-18", true)
	vendaJornada(t, h, voltou, 807, "2026-12-05", true) // comprou de novo: a última compra não completa 30 dias hoje e o pós-venda (D+7 = 12/12) já morreu antes da janela de 15/12

	modelo := modeloJornada(t, a, "Modelo das jornadas")
	jAniv := criarJornada(t, a, "Parabéns", "aniversario", 0, modelo, 7)
	jPos := criarJornada(t, a, "Pós-venda", "pos_venda", 7, modelo, 7)
	jRea := criarJornada(t, a, "Reativação", "reativacao", 30, modelo, 7)
	for _, id := range []string{jAniv, jPos, jRea} {
		expect(t, a.do("POST", "/v1/marketing/jornadas/"+id+"/ativar", nil), 200)
	}
	// a data de ativação é de hoje (relógio real): o teste usa datas fixas, então a ativação vai para antes delas.
	if _, err := h.db.Sys.Exec(ctx, `UPDATE mk_jornadas SET ativada_em='2026-01-01T12:00:00Z'`); err != nil {
		t.Fatal(err)
	}
	empresa := authctx.With(ctx, authctx.Principal{TenantID: tenantDoClienteJornada(t, h, aniv)})
	rodar := func(agora time.Time) {
		t.Helper()
		if err := h.app.Marketing.RodarJornadasEmpresa(empresa, agora); err != nil {
			t.Fatal(err)
		}
	}
	agora := time.Date(2026, 12, 18, 6, 0, 0, 0, br.Local())
	rodar(agora)

	if got := destinatariosDaJornada(t, h, jAniv); !slices.Equal(got, []string{"ambos@nitrous.test", "aniv@nitrous.test"}) {
		t.Errorf("aniversário de 18/12: %v (sem consentimento, bloqueado e o de amanhã ficam de fora)", got)
	}
	if got := destinatariosDaJornada(t, h, jPos); !slices.Equal(got, []string{"pos@nitrous.test"}) {
		t.Errorf("pós-venda D+7: %v (ambos@ está no silêncio da jornada de aniversário; a venda cancelada e a de 01/12 não contam)", got)
	}
	if got := destinatariosDaJornada(t, h, jRea); !slices.Equal(got, []string{"rea@nitrous.test"}) {
		t.Errorf("reativação em 30 dias: %v", got)
	}
	campanhas := func() int { return contarSys(t, h, `SELECT count(*) FROM mk_campanhas WHERE jornada_id IS NOT NULL`) }
	disparos := func() int { return contarSys(t, h, `SELECT count(*) FROM mk_jornada_disparos`) }
	if campanhas() != 3 || disparos() != 4 {
		t.Fatalf("primeira rodada: %d promoções filhas e %d disparos, esperava 3 e 4", campanhas(), disparos())
	}

	// Repetir a rotina (no mesmo instante e mais tarde no mesmo dia) nunca repete o passo.
	rodar(agora)
	rodar(agora.Add(9 * time.Hour))
	if campanhas() != 3 || disparos() != 4 {
		t.Fatalf("depois de repetir a rotina: %d promoções filhas e %d disparos, esperava 3 e 4", campanhas(), disparos())
	}
	// As promoções filhas não poluem a lista de promoções.
	if l := a.do("GET", "/v1/marketing/campanhas", nil); l.M()["total"] != float64(1) {
		t.Fatalf("a lista de promoções só mostra o modelo: %s", l.Body)
	}
	l := a.do("GET", "/v1/marketing/jornadas?gatilho=aniversario", nil)
	expect(t, l, 200)
	item := l.M()["items"].([]any)[0].(map[string]any)
	if item["disparos"] != float64(2) || item["totais"].(map[string]any)["publico"] != float64(2) {
		t.Fatalf("a lista da jornada mostra quem entrou e o funil: %s", l.Body)
	}
	// No dia seguinte entra quem faz aniversário nele (e só ele).
	rodar(agora.Add(24 * time.Hour))
	if disparos() != 5 || contarSys(t, h, `SELECT count(*) FROM mk_jornada_disparos d JOIN pessoas p ON p.id=d.cliente_id WHERE p.email='aniv-amanha@nitrous.test'`) != 1 {
		t.Fatalf("19/12: aniversário de aniv-amanha@: %d disparos", disparos())
	}

	// 29/02: em ano que não é bissexto o aniversário é em 28/02; em ano bissexto, só em 29/02.
	rodar(time.Date(2027, 2, 27, 6, 0, 0, 0, br.Local()))
	if disparos() != 5 {
		t.Fatalf("27/02/2027 não é aniversário de quem nasceu em 29/02: %d disparos", disparos())
	}
	rodar(time.Date(2027, 2, 28, 6, 0, 0, 0, br.Local()))
	if disparos() != 6 || contarSys(t, h, `SELECT count(*) FROM mk_jornada_disparos WHERE cliente_id=$1 AND ocorrencia='2027'`, bis) != 1 {
		t.Fatalf("28/02/2027: quem nasceu em 29/02 recebe: %d disparos", disparos())
	}
	rodar(time.Date(2028, 2, 28, 6, 0, 0, 0, br.Local()))
	if disparos() != 6 {
		t.Fatalf("28/02/2028 (ano bissexto) ainda não é o aniversário: %d disparos", disparos())
	}
	rodar(time.Date(2028, 2, 29, 6, 0, 0, 0, br.Local()))
	if disparos() != 7 {
		t.Fatalf("29/02/2028 é o aniversário: %d disparos", disparos())
	}

	// A fila do MK manda: nada antes das 8h, e quem saiu antes do envio é recusado (o consentimento é conferido na hora de mandar).
	if _, err := h.db.Sys.Exec(ctx, `UPDATE pessoas SET promo_email_consentimento=false WHERE email='rea@nitrous.test'`); err != nil {
		t.Fatal(err)
	}
	inicio := time.Date(2026, 12, 18, 8, 0, 0, 0, br.Local())
	if continua, err := h.app.Marketing.RodarFila(ctx, inicio.Add(-time.Minute)); continua || err != nil {
		t.Fatalf("fora da janela: %v %v", continua, err)
	}
	if n := len(smtp.Mensagens()); n != 0 {
		t.Fatalf("nada sai antes das 8h: %d mensagens", n)
	}
	for i := 0; i < 12; i++ {
		if _, err := h.app.Marketing.RodarFila(ctx, inicio.Add(time.Duration(i)*time.Second)); err != nil {
			t.Fatal(err)
		}
	}
	var para []string
	for _, m := range smtp.Mensagens() {
		para = append(para, m.Para)
	}
	slices.Sort(para)
	if want := []string{"ambos@nitrous.test", "aniv@nitrous.test", "pos@nitrous.test"}; !slices.Equal(para, want) {
		t.Fatalf("mensagens enviadas: %v, esperava %v (rea@ saiu antes do envio)", para, want)
	}
	if n := contarSys(t, h, `SELECT count(*) FROM mk_envios WHERE email='rea@nitrous.test' AND situacao='recusado'`); n != 1 {
		t.Fatalf("o envio de quem saiu deve ficar recusado: %d", n)
	}
	for _, m := range smtp.Mensagens() {
		if !strings.Contains(m.Dados, "List-Unsubscribe") {
			t.Errorf("a jornada manda com o link de descadastro do MK: %s", m.Para)
		}
	}
}

// Sem consentimento, nada nasce (nem promoção filha vazia na lista). A segunda chamada usa RodarJornadasEmpresa, que não olha o relógio do
// dia: a rotina agendada só volta à empresa no dia seguinte (aí o aniversário já passou; pós-venda e reativação têm 3 dias de tolerância).
func TestMarketingJornadaSemConsentimentoNaoCriaPromocaoVazia(t *testing.T) {
	smtp := servidorFalso(t, mailtest.Opcoes{})
	h := setupCfg(t, configJornadas(smtp))
	ctx := context.Background()
	a, _ := h.empresa("Marketing Jornada Consentimento")
	cli := clienteJornada(t, h, a, "tarde@nitrous.test", "1990-12-18", false)
	j := criarJornada(t, a, "Parabéns", "aniversario", 0, modeloJornada(t, a, "Modelo"), 0)
	expect(t, a.do("POST", "/v1/marketing/jornadas/"+j+"/ativar", nil), 200)
	if _, err := h.db.Sys.Exec(ctx, `UPDATE mk_jornadas SET ativada_em='2026-01-01T12:00:00Z'`); err != nil {
		t.Fatal(err)
	}
	empresa := authctx.With(ctx, authctx.Principal{TenantID: tenantDoClienteJornada(t, h, cli)})
	agora := time.Date(2026, 12, 18, 6, 0, 0, 0, br.Local())
	if err := h.app.Marketing.RodarJornadasEmpresa(empresa, agora); err != nil {
		t.Fatal(err)
	}
	if n := contarSys(t, h, `SELECT count(*) FROM mk_campanhas WHERE jornada_id IS NOT NULL`) + contarSys(t, h, `SELECT count(*) FROM mk_jornada_disparos`); n != 0 {
		t.Fatalf("sem consentimento nada nasce: %d registros", n)
	}
	expect(t, a.do("PUT", "/v1/clientes/"+cli+"/consentimento-email", map[string]any{"ativo": true, "origem": "balcao"}), 200)
	if err := h.app.Marketing.RodarJornadasEmpresa(empresa, agora.Add(3*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if n := contarSys(t, h, `SELECT count(*) FROM mk_jornada_disparos WHERE cliente_id=$1`, cli); n != 1 {
		t.Fatalf("com o consentimento dado no dia, a próxima rodada dispara: %d", n)
	}
}

// Envio real desligado (sem Brevo nem Mailpit): a jornada pode ser desenhada, mas não liga, e a rotina não faz nada nem com a jornada ativa à força.
func TestMarketingJornadasEnvioRealDesligado(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	a, _ := h.empresa("Marketing Jornada Desligada")
	cli := clienteJornada(t, h, a, "desligada@nitrous.test", "1990-12-18", true)
	j := criarJornada(t, a, "Parabéns", "aniversario", 0, modeloJornada(t, a, "Modelo"), 0)
	expect(t, a.do("POST", "/v1/marketing/jornadas/"+j+"/ativar", nil), 409)
	if _, err := h.db.Sys.Exec(ctx, `UPDATE mk_jornadas SET ativa=true,ativada_em='2026-01-01T12:00:00Z'`); err != nil {
		t.Fatal(err)
	}
	agora := time.Date(2026, 12, 18, 6, 0, 0, 0, br.Local())
	if err := h.app.Marketing.RodarJornadasEmpresa(authctx.With(ctx, authctx.Principal{TenantID: tenantDoClienteJornada(t, h, cli)}), agora); err != nil {
		t.Fatal(err)
	}
	if err := h.app.Marketing.RodarJornadas(ctx, agora); err != nil {
		t.Fatal(err)
	}
	if n := contarSys(t, h, `SELECT count(*) FROM mk_campanhas WHERE jornada_id IS NOT NULL`) + contarSys(t, h, `SELECT count(*) FROM mk_jornada_disparos`); n != 0 {
		t.Fatalf("com o envio real desligado a rotina não cria nada: %d registros", n)
	}
}

// Rotina entre empresas: só as empresas com jornada ativa e ainda não rodada hoje entram (o papel nitrous_sys só enxerga os ids), e uma
// empresa não dispara a jornada da outra.
func TestMarketingJornadasRotinaPorEmpresa(t *testing.T) {
	smtp := servidorFalso(t, mailtest.Opcoes{})
	h := setupCfg(t, configJornadas(smtp))
	ctx := context.Background()
	a, _ := h.empresa("Marketing Jornada Rotina A")
	b, _ := h.empresa("Marketing Jornada Rotina B")
	clienteA := clienteJornada(t, h, a, "rotina-a@nitrous.test", "1990-12-18", true)
	clienteB := clienteJornada(t, h, b, "rotina-b@nitrous.test", "1990-12-18", true)
	jA := criarJornada(t, a, "Parabéns A", "aniversario", 0, modeloJornada(t, a, "Modelo A"), 0)
	expect(t, a.do("POST", "/v1/marketing/jornadas/"+jA+"/ativar", nil), 200)
	criarJornada(t, b, "Parabéns B (desligada)", "aniversario", 0, modeloJornada(t, b, "Modelo B"), 0)
	if _, err := h.db.Sys.Exec(ctx, `UPDATE mk_jornadas SET ativada_em='2026-01-01T12:00:00Z'`); err != nil {
		t.Fatal(err)
	}
	agora := time.Date(2026, 12, 18, 6, 0, 0, 0, br.Local())
	if err := h.app.Marketing.RodarJornadas(ctx, agora); err != nil {
		t.Fatal(err)
	}
	if contarSys(t, h, `SELECT count(*) FROM mk_jornada_disparos WHERE cliente_id=$1`, clienteA) != 1 || contarSys(t, h, `SELECT count(*) FROM mk_jornada_disparos WHERE cliente_id=$1`, clienteB) != 0 {
		t.Fatal("só a empresa com jornada ativa dispara")
	}
	var dia time.Time
	if err := h.db.Sys.QueryRow(ctx, `SELECT ultimo_dia FROM mk_jornadas WHERE id=$1`, jA).Scan(&dia); err != nil || dia.Format("2006-01-02") != "2026-12-18" {
		t.Fatalf("a rodada marca o dia de Brasília: %v (%v)", dia, err)
	}
	// Já rodou hoje: a rotina nem olha a empresa de novo; amanhã ela volta a ser pendente.
	if n := contarSys(t, h, `SELECT count(*) FROM app_mk_jornadas_pendentes($1)`, agora.Add(time.Hour)); n != 0 {
		t.Fatalf("já rodou hoje: %d empresas pendentes", n)
	}
	if n := contarSys(t, h, `SELECT count(*) FROM app_mk_jornadas_pendentes($1)`, agora.Add(24*time.Hour)); n != 1 {
		t.Fatalf("amanhã volta a ser pendente: %d empresas", n)
	}
}

func TestMarketingJornadasPermissoesValidacaoEIsolamento(t *testing.T) {
	smtp := servidorFalso(t, mailtest.Opcoes{})
	h := setupCfg(t, configJornadas(smtp))
	ctx := context.Background()
	dono, _ := h.empresa("Marketing Jornada Permissões")
	vizinha, _ := h.empresa("Marketing Jornada Vizinha")
	modelo := modeloJornada(t, dono, "Modelo")
	j := criarJornada(t, dono, "Pós-venda", "pos_venda", 5, modelo, 7)
	base := "/v1/marketing/jornadas/" + j

	// validação
	expect(t, dono.do("POST", "/v1/marketing/jornadas", map[string]any{"nome": "x", "gatilho": "pos_venda", "dias": 0, "campanha_modelo_id": modelo, "silencio_dias": 0}), 422)
	expect(t, dono.do("POST", "/v1/marketing/jornadas", map[string]any{"nome": "x", "gatilho": "aniversario", "dias": 3, "campanha_modelo_id": modelo, "silencio_dias": 0}), 422)
	vazio := dono.do("POST", "/v1/marketing/campanhas", map[string]any{"nome": "Sem conteúdo", "combinar": "e", "condicoes": []any{}, "blocos": []any{}})
	expect(t, vazio, 200)
	expect(t, dono.do("POST", "/v1/marketing/jornadas", map[string]any{"nome": "x", "gatilho": "pos_venda", "dias": 1, "campanha_modelo_id": vazio.M()["id"], "silencio_dias": 0}), 422)
	// o modelo de uma jornada não pode ser excluído, e a versão protege a edição
	expect(t, dono.do("DELETE", "/v1/marketing/campanhas/"+modelo, nil), 409)
	lida := dono.do("GET", base, nil)
	expect(t, lida, 200)
	edicao := map[string]any{"nome": "Pós-venda 2", "gatilho": "pos_venda", "dias": 6, "campanha_modelo_id": modelo, "silencio_dias": 3, "versao": lida.M()["versao"]}
	expect(t, dono.do("PUT", base, edicao), 200)
	expect(t, dono.do("PUT", base, edicao), 409) // versão velha

	// outra empresa não enxerga nem mexe
	for _, req := range []struct{ metodo, rota string }{{"GET", base}, {"POST", base + "/ativar"}, {"POST", base + "/desativar"}} {
		expect(t, vizinha.do(req.metodo, req.rota, nil), 404)
	}
	expect(t, vizinha.do("PUT", base, edicao), 404)
	if l := vizinha.do("GET", "/v1/marketing/jornadas", nil); l.M()["total"] != float64(0) {
		t.Fatalf("a lista da vizinha: %s", l.Body)
	}
	var outra uuid.UUID
	if err := h.db.Sys.QueryRow(ctx, "SELECT id FROM tenants WHERE nome='Marketing Jornada Vizinha'").Scan(&outra); err != nil {
		t.Fatal(err)
	}
	cliente := clienteMarketing(t, dono, "isolado-jornada@nitrous.test")
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO mk_jornada_disparos(tenant_id,jornada_id,cliente_id,ocorrencia,campanha_id)
		SELECT tenant_id,$1,$2,'2026',campanha_modelo_id FROM mk_jornadas WHERE id=$1`, j, cliente); err != nil {
		t.Fatal(err)
	}
	ctxOutra := authctx.With(ctx, authctx.Principal{TenantID: outra})
	if err := h.api.Tx(ctxOutra, func(tx pgx.Tx) error {
		for _, tabela := range []string{"mk_jornadas", "mk_jornada_disparos"} {
			var total int
			if err := tx.QueryRow(ctxOutra, "SELECT count(*) FROM "+tabela).Scan(&total); err != nil {
				return err
			}
			if total != 0 {
				return fmt.Errorf("%s expôs %d registros", tabela, total)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	// permissões: ver só lê; editar cria mas não liga; ligar e desligar pedem a permissão de enviar
	ver, _ := usuarioNoGrupo(t, h, dono, "Só vê promoções", []string{"marketing.promocoes.ver"})
	editor, _ := usuarioNoGrupo(t, h, dono, "Edita promoções", []string{"marketing.promocoes.editar"})
	expect(t, ver.do("GET", "/v1/marketing/jornadas", nil), 200)
	expect(t, ver.do("GET", base, nil), 200)
	corpo := map[string]any{"nome": "Outra", "gatilho": "pos_venda", "dias": 2, "campanha_modelo_id": modelo, "silencio_dias": 0}
	expect(t, ver.do("POST", "/v1/marketing/jornadas", corpo), 403)
	expect(t, ver.do("POST", base+"/ativar", nil), 403)
	expect(t, editor.do("POST", "/v1/marketing/jornadas", corpo), 200)
	expect(t, editor.do("POST", base+"/ativar", nil), 403)
	expect(t, editor.do("POST", base+"/desativar", nil), 403)
	expect(t, dono.do("POST", base+"/ativar", nil), 200)
	// ligada, a regra não muda sem passar de novo pela ativação (gatilho, dias, modelo, silêncio); o nome pode
	ligada := dono.do("GET", base, nil)
	expect(t, ligada, 200)
	regra := func(nome string, dias int, versao any) map[string]any {
		return map[string]any{"nome": nome, "gatilho": "pos_venda", "dias": dias, "campanha_modelo_id": modelo, "silencio_dias": 3, "versao": versao}
	}
	expect(t, dono.do("PUT", base, regra("Pós-venda 3", 9, ligada.M()["versao"])), 409)
	expect(t, dono.do("PUT", base, regra("Pós-venda 3", 6, ligada.M()["versao"])), 200)
	if r := dono.do("POST", base+"/desativar", nil); r.M()["ativa"] != false {
		t.Fatalf("desativar: %s", r.Body)
	}
}

// MCP: as mesmas operações no mesmo service. Ligar uma jornada faz sair e-mail todo dia, então só roda depois de uma pessoa aprovar.
func TestMarketingJornadasMCP(t *testing.T) {
	smtp := servidorFalso(t, mailtest.Opcoes{})
	h := setupCfg(t, configJornadas(smtp))
	dono, _ := h.empresa("Marketing Jornada MCP")
	aprov, _ := usuarioNoGrupo(t, h, dono, "Aprovador Jornadas", []string{"mcp.aprovar", "mcp.aprovacoes.ver", "marketing.promocoes.enviar"})
	regrasMCP(t, dono, true, map[string]string{"sistema": "liberar"})
	ag, _ := novoAgente(t, h, dono, "Agente Jornadas")
	modelo := modeloJornada(t, dono, "Modelo MCP")

	res := ag.chama("salvar_jornada_email", map[string]any{"nome": "Pós-venda MCP", "gatilho": "pos_venda", "dias": 10, "campanha_modelo_id": modelo, "silencio_dias": 7})
	if res.IsError || !strings.Contains(textoMCP(res), "Pós-venda MCP") {
		t.Fatalf("salvar_jornada_email: %s", textoMCP(res))
	}
	var id string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT id FROM mk_jornadas WHERE nome='Pós-venda MCP'`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if res := ag.chama("listar_jornadas_email", map[string]any{}); res.IsError || !strings.Contains(textoMCP(res), "Pós-venda MCP") {
		t.Fatalf("listar_jornadas_email: %s", textoMCP(res))
	}
	if res := ag.chama("ver_jornada_email", map[string]any{"id": id}); res.IsError || !strings.Contains(textoMCP(res), "pos_venda") {
		t.Fatalf("ver_jornada_email: %s", textoMCP(res))
	}
	pedido := pendenteDe(t, ag.chama("ativar_jornada_email", map[string]any{"id": id}))
	if r := dono.do("GET", "/v1/marketing/jornadas/"+id, nil); r.M()["ativa"] != false {
		t.Fatalf("a jornada não liga antes da aprovação: %s", r.Body)
	}
	expect(t, aprov.do("POST", "/v1/aprovacoes-mcp/"+pedido+"/aprovar", map[string]any{}), 200)
	if r := dono.do("GET", "/v1/marketing/jornadas/"+id, nil); r.M()["ativa"] != true {
		t.Fatalf("a jornada liga depois da aprovação: %s", r.Body)
	}
	if res := ag.chama("desativar_jornada_email", map[string]any{"id": id}); res.IsError {
		t.Fatalf("desativar_jornada_email: %s", textoMCP(res))
	}
	if r := dono.do("GET", "/v1/marketing/jornadas/"+id, nil); r.M()["ativa"] != false {
		t.Fatalf("desativada: %s", r.Body)
	}
	if n := len(smtp.Mensagens()); n != 0 {
		t.Fatalf("nada sai durante a aprovação: %d mensagens", n)
	}
}
