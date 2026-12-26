package app_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"nitrous/api/internal/avisos"
	"nitrous/api/internal/platform/mail"
	"nitrous/api/internal/platform/mail/mailtest"
)

// CF-13: avisos por e-mail (contas vencendo, estoque abaixo do mínimo, certificado A1 vencendo).

type usuarioAvisoT struct {
	ID, Nome, Email string
	Tipos           []string
}

func usuariosDosAvisos(t *testing.T, c *client) map[string]usuarioAvisoT {
	t.Helper()
	var cfg struct{ Usuarios []usuarioAvisoT }
	r := c.do("GET", "/v1/config/avisos-email", nil)
	expect(t, r, 200)
	r.JSON(&cfg)
	out := map[string]usuarioAvisoT{}
	for _, u := range cfg.Usuarios {
		out[u.Nome] = u
	}
	return out
}

func aviso(tipo string, ativo bool, dias int, dest ...string) map[string]any {
	return map[string]any{"tipo": tipo, "ativo": ativo, "antecedencia": dias, "destinatarios": dest}
}

// emailsPara devolve as mensagens guardadas para o destinatário cujo assunto contém o trecho.
func emailsPara(h *harness, para, trecho string) []mail.Msg {
	var out []mail.Msg
	for _, m := range h.app.Mail.(*mail.Memoria).Todas() {
		if m.Para == para && strings.Contains(m.Assunto, trecho) {
			out = append(out, m)
		}
	}
	return out
}

func TestAvisosEmail(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	x := novoCenarioLojas(t, h, "Avisos Email")
	us := usuariosDosAvisos(t, x.admin)
	soA, ambas := us["Usuário So A"], us["Usuário Ambas"]
	if soA.ID == "" || ambas.ID == "" {
		t.Fatalf("usuários dos avisos: %v", us)
	}

	// sem a permissão config.avisos nem lê nem grava
	expect(t, x.soA.do("GET", "/v1/config/avisos-email", nil), 403)
	expect(t, x.soA.do("PUT", "/v1/config/avisos-email", map[string]any{"avisos": []any{}}), 403)

	// validações
	expect(t, x.admin.do("PUT", "/v1/config/avisos-email", map[string]any{"avisos": []any{aviso("pagar", true, 3)}}), 422)                                         // ligado sem destinatário
	expect(t, x.admin.do("PUT", "/v1/config/avisos-email", map[string]any{"avisos": []any{aviso("pagar", false, 400)}}), 422)                                      // antecedência
	expect(t, x.admin.do("PUT", "/v1/config/avisos-email", map[string]any{"avisos": []any{aviso("tipo-que-nao-existe", false, 1)}}), 422)                          // tipo
	expect(t, x.admin.do("PUT", "/v1/config/avisos-email", map[string]any{"avisos": []any{aviso("pagar", true, 3, "7c0a4f3e-0000-4000-8000-000000000000")}}), 422) // usuário que não é da empresa

	// dados: um produto abaixo do mínimo nas duas lojas, um certificado em cada loja, uma conta a pagar da loja A
	b := carregarBase(t, x.admin)
	expect(t, x.admin.do("POST", "/v1/produtos", produto(b, "Arroz do aviso", map[string]any{"lojas": []map[string]any{
		{"loja_id": x.lojaA, "minimo": "5", "maximo": "100", "atual": "1"}, {"loja_id": x.lojaB, "minimo": "5", "maximo": "100", "atual": "2"}}})), 201)
	for _, loja := range []string{x.lojaA, x.lojaB} {
		_, err := h.db.Sys.Exec(ctx, `INSERT INTO fiscal_certificados (tenant_id, loja_id, titular, valido_de, valido_ate, impressao, pfx_cifrado, senha_cifrada)
			SELECT tenant_id, id, 'Titular Teste', now() - interval '300 days', now() + interval '5 days', 'imp-' || id::text, '\x00', '\x00' FROM lojas WHERE id = $1`, loja)
		if err != nil {
			t.Fatal(err)
		}
	}
	var venc string
	h.db.Sys.QueryRow(ctx, `SELECT (current_date + 5)::text`).Scan(&venc)
	fin := montarFin(t, x.admin)
	expect(t, x.admin.do("POST", "/v1/financeiro/contas-a-pagar", fin.pagar(map[string]any{"descricao": "Aluguel do aviso", "vencimento": venc})), 201)

	cfg := map[string]any{"avisos": []any{
		aviso("pagar", true, 3, ambas.ID),                // vence em 5 dias: ainda fora da antecedência
		aviso("estoque", true, 99, soA.ID, ambas.ID),     // a antecedência não vale para o estoque
		aviso("certificado", true, 10, soA.ID, ambas.ID), // dentro da antecedência
		aviso("receber", false, 7, ambas.ID),             // desligado
	}}
	expect(t, x.admin.do("PUT", "/v1/config/avisos-email", cfg), 200)
	var lida struct{ Avisos []map[string]any }
	x.admin.do("GET", "/v1/config/avisos-email", nil).JSON(&lida)
	for _, a := range lida.Avisos {
		if a["tipo"] == "estoque" && a["antecedencia"].(float64) != 0 {
			t.Fatalf("o estoque não tem antecedência: %v", a)
		}
	}

	if err := h.app.Avisos.Rodar(ctx); err != nil {
		t.Fatal(err)
	}

	// quem só tem a loja A recebe só os itens da loja A; quem tem as duas, os das duas
	if m := emailsPara(h, soA.Email, "estoque"); len(m) != 1 || strings.Count(m[0].Corpo, "Arroz do aviso") != 1 {
		t.Fatalf("estoque do soA: %+v", m)
	}
	if m := emailsPara(h, ambas.Email, "estoque"); len(m) != 1 || strings.Count(m[0].Corpo, "Arroz do aviso") != 2 {
		t.Fatalf("estoque do ambas: %+v", m)
	}
	if m := emailsPara(h, soA.Email, "certificado"); len(m) != 1 || strings.Count(m[0].Corpo, "Certificado A1") != 1 {
		t.Fatalf("certificado do soA: %+v", m)
	}
	if m := emailsPara(h, ambas.Email, "certificado"); len(m) != 1 || strings.Count(m[0].Corpo, "Certificado A1") != 2 {
		t.Fatalf("certificado do ambas: %+v", m)
	}
	// antecedência: a conta a pagar ainda não entrou; o aviso desligado não sai
	if m := emailsPara(h, ambas.Email, "pagar"); len(m) != 0 {
		t.Fatalf("pagar fora da antecedência: %+v", m)
	}
	if n := len(h.app.Mail.(*mail.Memoria).Todas()); n != 4 {
		t.Fatalf("mensagens na primeira rodada: %d", n)
	}

	// não duplica: a segunda rodada do dia não manda nada
	if err := h.app.Avisos.Rodar(ctx); err != nil {
		t.Fatal(err)
	}
	if n := len(h.app.Mail.(*mail.Memoria).Todas()); n != 4 {
		t.Fatalf("a segunda rodada repetiu avisos: %d mensagens", n)
	}

	// ampliar a antecedência traz a conta a pagar, uma vez só
	cfg["avisos"] = []any{aviso("pagar", true, 10, ambas.ID)}
	expect(t, x.admin.do("PUT", "/v1/config/avisos-email", cfg), 200)
	for i := 0; i < 2; i++ {
		if err := h.app.Avisos.Rodar(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if m := emailsPara(h, ambas.Email, "pagar"); len(m) != 1 || !strings.Contains(m[0].Corpo, "Aluguel do aviso") {
		t.Fatalf("pagar na antecedência: %+v", m)
	}
	if n := len(h.app.Mail.(*mail.Memoria).Todas()); n != 5 {
		t.Fatalf("mensagens no total: %d", n)
	}

	// a conta a pagar é da loja A: quem tem acesso à A também a recebe
	cfg["avisos"] = []any{aviso("pagar", true, 10, soA.ID)}
	expect(t, x.admin.do("PUT", "/v1/config/avisos-email", cfg), 200)
	if err := h.app.Avisos.Rodar(ctx); err != nil {
		t.Fatal(err)
	}
	if m := emailsPara(h, soA.Email, "pagar"); len(m) != 1 {
		t.Fatalf("pagar do soA (loja A): %+v", m)
	}
	// Lojas inativas não entram nos candidatos de estoque nem de certificado.
	if _, err := h.db.Sys.Exec(ctx, `UPDATE lojas SET ativo=false WHERE id=$1`, x.lojaB); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Sys.Exec(ctx, `DELETE FROM aviso_envios WHERE user_id=$1 AND tipo IN ('estoque','certificado')`, ambas.ID); err != nil {
		t.Fatal(err)
	}
	if err := h.app.Avisos.Rodar(ctx); err != nil {
		t.Fatal(err)
	}
	for _, tipo := range []string{"estoque", "certificado"} {
		ms := emailsPara(h, ambas.Email, tipo)
		if len(ms) != 2 || strings.Contains(ms[1].Corpo, "Filial B") {
			t.Fatalf("aviso de loja inativa: %+v", ms)
		}
	}

}

func TestIsolamentoAvisos(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	a, _ := h.empresa("Avisos Isolamento A")
	bc, _ := h.empresa("Avisos Isolamento B")
	ua := usuariosDosAvisos(t, a)
	ub := usuariosDosAvisos(t, bc)
	var idA, idB string
	for _, u := range ua {
		idA = u.ID
	}
	for _, u := range ub {
		idB = u.ID
	}
	expect(t, a.do("PUT", "/v1/config/avisos-email", map[string]any{"avisos": []any{aviso("pagar", true, 5, idA)}}), 200)

	// B não vê a configuração nem os usuários da A, e não pode usar um usuário da A como destinatário
	var cfg struct {
		Avisos   []map[string]any
		Usuarios []usuarioAvisoT
	}
	bc.do("GET", "/v1/config/avisos-email", nil).JSON(&cfg)
	for _, av := range cfg.Avisos {
		if av["ativo"] == true || len(av["destinatarios"].([]any)) != 0 {
			t.Fatalf("B viu a configuração da A: %v", av)
		}
	}
	if len(cfg.Usuarios) != 1 || cfg.Usuarios[0].ID != idB {
		t.Fatalf("B viu usuários da A: %v", cfg.Usuarios)
	}
	expect(t, bc.do("PUT", "/v1/config/avisos-email", map[string]any{"avisos": []any{aviso("pagar", true, 5, idA)}}), 422)

	// FK composta e RLS (com o aviso da B configurado, só o usuário de outra empresa barra)
	expect(t, bc.do("PUT", "/v1/config/avisos-email", map[string]any{"avisos": []any{aviso("pagar", true, 5, idB)}}), 200)
	var tenantB string
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM tenants WHERE nome = 'Avisos Isolamento B'`).Scan(&tenantB)
	_, err := h.db.Sys.Exec(ctx, `INSERT INTO aviso_destinatarios (tenant_id, tipo, user_id) VALUES ($1, 'pagar', $2)`, tenantB, idA)
	if err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta deveria barrar um destinatário de outra empresa: %v", err)
	}
	for _, tabela := range []string{"avisos_email", "aviso_destinatarios", "aviso_envios"} {
		var n int
		if err := h.db.App.QueryRow(ctx, `SELECT count(*) FROM `+tabela).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 0 {
			t.Fatalf("RLS falhou em %s: %d linhas sem tenant", tabela, n)
		}
	}
}

func TestMCPAvisosEmail(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Avisos MCP")
	u := usuariosDosAvisos(t, c)
	var id string
	for _, v := range u {
		id = v.ID
	}
	s := h.sessaoMCP(t, c, "mcp:read", "mcp:write")
	ctx := context.Background()
	res, _ := s.CallTool(ctx, &mcp.CallToolParams{Name: "salvar_avisos_email", Arguments: map[string]any{"avisos": []any{aviso("estoque", true, 0, id)}}})
	if res.IsError || !strings.Contains(textoMCP(res), `"ativo":true`) {
		t.Fatalf("salvar_avisos_email: %s", textoMCP(res))
	}
	res, _ = s.CallTool(ctx, &mcp.CallToolParams{Name: "ler_avisos_email", Arguments: map[string]any{}})
	if res.IsError || !strings.Contains(textoMCP(res), id) {
		t.Fatalf("ler_avisos_email: %s", textoMCP(res))
	}
}

func TestAvisosPermissaoEEnvioForaDaTransacao(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	x := novoCenarioLojas(t, h, "Avisos Permissao SMTP")
	usuarioComLojas(t, h, x.admin, "Vendas Aviso", []string{"vendas.vendas.ver"}, []string{x.lojaA})
	us := usuariosDosAvisos(t, x.admin)
	restrito, permitido := us["Usuário Vendas Aviso"], us["Usuário So A"]
	if len(restrito.Tipos) != 0 || len(permitido.Tipos) != 4 {
		t.Fatalf("tipos permitidos: restrito=%v permitido=%v", restrito.Tipos, permitido.Tipos)
	}
	expect(t, x.admin.do("PUT", "/v1/config/avisos-email", map[string]any{"avisos": []any{aviso("pagar", true, 10, restrito.ID)}}), 422)
	expect(t, x.admin.do("PUT", "/v1/config/avisos-email", map[string]any{"avisos": []any{aviso("pagar", true, 10, permitido.ID)}}), 200)
	// Simula configuração antiga ou perda da permissão depois de salvar.
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO aviso_destinatarios (tenant_id,tipo,user_id) SELECT tenant_id,'pagar',id FROM users WHERE id=$1`, restrito.ID); err != nil {
		t.Fatal(err)
	}
	var venc string
	h.db.Sys.QueryRow(ctx, `SELECT current_date::text`).Scan(&venc)
	fin := montarFin(t, x.admin)
	expect(t, x.admin.do("POST", "/v1/financeiro/contas-a-pagar", fin.pagar(map[string]any{"descricao": "Conta protegida", "vencimento": venc})), 201)
	rem := &remetenteQueOlhaOBanco{h: h}
	falha := &remetenteAvisoComFalha{remetenteQueOlhaOBanco: rem, falhar: true}
	svc := avisos.New(h.db, falha)
	if err := svc.Rodar(ctx); err == nil {
		t.Fatal("esperava erro do SMTP")
	}
	falha.falhar = false
	if err := svc.Rodar(ctx); err != nil {
		t.Fatal(err)
	}
	if !rem.foiChamado.Load() || rem.abertas.Load() != 0 {
		t.Fatalf("SMTP chamado=%v; transações=%d", rem.foiChamado.Load(), rem.abertas.Load())
	}
	msgs := rem.Todas()
	if len(msgs) != 1 || msgs[0].Para != permitido.Email {
		t.Fatalf("destinatários: %+v", msgs)
	}
	if err := svc.Rodar(ctx); err != nil {
		t.Fatal(err)
	}
	if len(rem.Todas()) != 1 {
		t.Fatal("envio duplicado")
	}
}

type remetenteAvisoComFalha struct {
	*remetenteQueOlhaOBanco
	falhar bool
}

func (r *remetenteAvisoComFalha) Enviar(ctx context.Context, m mail.Msg) error {
	if r.falhar {
		return errors.New("SMTP indisponível")
	}
	return r.remetenteQueOlhaOBanco.Enviar(ctx, m)
}

// CF-13b: resolve o SMTP sob o tenant de cada rodada e nunca faz fallback após falha.
func TestAvisosSMTPPorEmpresa(t *testing.T) {
	for _, falha := range []bool{false, true} {
		t.Run(map[bool]string{false: "sucesso", true: "falha"}[falha], func(t *testing.T) {
			h := setup(t)
			ctx := context.Background()
			srv := servidorFalso(t, mailtest.Opcoes{STARTTLS: true, ExigeAuth: "loja:" + senhaSMTP, RecusaRcpt: falha})
			h.app.EmailConfig.Raizes = srv.Raizes
			a := novoCenarioLojas(t, h, "Aviso SMTP A")
			b := novoCenarioLojas(t, h, "Aviso SMTP B")
			expect(t, a.admin.do("PUT", "/v1/config/emails", formularioSMTP(srv, nil)), 200)
			var emailB string
			for _, x := range []cenarioLojas{a, b} {
				us := usuariosDosAvisos(t, x.admin)
				u := us["Usuário So A"]
				if x == b {
					emailB = u.Email
				}
				expect(t, x.admin.do("PUT", "/v1/config/avisos-email", map[string]any{"avisos": []any{aviso("estoque", true, 0, u.ID)}}), 200)
				base := carregarBase(t, x.admin)
				expect(t, x.admin.do("POST", "/v1/produtos", produto(base, "Produto aviso SMTP", map[string]any{"lojas": []map[string]any{{"loja_id": x.lojaA, "minimo": "5", "maximo": "100", "atual": "1"}}})), 201)
			}
			err := h.app.Avisos.Rodar(ctx)
			if (err != nil) != falha {
				t.Fatalf("falha=%v erro=%v", falha, err)
			}
			msgs := srv.Mensagens()
			if !falha && (len(msgs) != 1 || msgs[0].De != "contato@loja.nitrous.test") {
				t.Fatalf("SMTP próprio: %+v", msgs)
			}
			if falha && (len(msgs) != 0 || srv.Conexoes() == 0) {
				t.Fatalf("falha não exercitada: %+v", msgs)
			}
			plataforma := h.app.Mail.(*mail.Memoria).Todas()
			if len(plataforma) != 1 || plataforma[0].Para != emailB {
				t.Fatalf("isolamento/fallback: %+v", plataforma)
			}
			if err := h.app.Avisos.Rodar(ctx); (err != nil) != falha {
				t.Fatalf("nova tentativa: %v", err)
			}
			if len(h.app.Mail.(*mail.Memoria).Todas()) != 1 {
				t.Fatal("duplicou envio da plataforma")
			}
		})
	}
}
