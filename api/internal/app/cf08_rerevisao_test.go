package app_test

import (
	"context"
	"strings"
	"testing"

	"nitrous/api/internal/platform/mail"
	"nitrous/api/internal/platform/mail/mailtest"
)

// Re-revisão CF-08 (Opus): cada teste reproduz um achado e garante a correção.

func ligarMensagemSituacao(t *testing.T, c *client, sitID string) {
	t.Helper()
	var sits []map[string]any
	c.do("GET", "/v1/situacoes-pedido?etapa=venda", nil).JSON(&sits)
	for _, s := range sits {
		if s["id"] != sitID {
			continue
		}
		body := map[string]any{"enviar_mensagem": true}
		for _, k := range []string{"nome", "cor", "padrao", "permite_edicao", "exibir_listagem", "exibir_link", "lanca_estoque", "lanca_financeiro",
			"nota_produto", "nota_servico", "mensagem_id", "sugere_venda_id", "grupos_bloqueados", "preencher_saida"} {
			if v, ok := s[k]; ok && v != nil {
				body[k] = v
			}
		}
		expect(t, c.do("PUT", "/v1/situacoes-pedido/venda/"+sitID, body), 200)
		return
	}
	t.Fatalf("situação %s não achada", sitID)
}

func enviosDe(c *client, id string) []map[string]any {
	var envs []map[string]any
	c.do("GET", "/v1/vendas/"+id+"/envios", nil).JSON(&envs)
	return envs
}

// A automação "Envio de mensagem" da situação: com o servidor próprio funcionando, o aviso sai e fica em "Envios";
// com a configuração ilegível (senha cifrada que não abre), o aviso não pode sumir em silêncio: tem de ficar
// registrado como falha em "Envios" (decisão do CF-08: "Volta erro claro ... e fica em Envios").
func TestRerevAvisoSituacaoConfigIlegivelFicaEmEnvios(t *testing.T) {
	h := setup(t)
	srv := servidorFalso(t, mailtest.Opcoes{STARTTLS: true, ExigeAuth: "loja:" + senhaSMTP})
	h.app.EmailConfig.Raizes = srv.Raizes
	c, _ := h.empresa("Rerev Aviso Situacao")
	x := montarVendas(t, c)
	expect(t, c.do("PUT", "/v1/config/emails", formularioSMTP(srv, nil)), 200)
	ligarMensagemSituacao(t, c, x.sitVen["Em andamento"])

	nova := func() string {
		r := c.do("POST", "/v1/vendas", map[string]any{"cliente_id": x.cliente, "data": "2026-11-12", "situacao_id": x.sitVen["Em aberto"],
			"itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}}})
		expect(t, r, 201)
		return r.M()["id"].(string)
	}

	// controle: servidor próprio ok → 1 envio automático "enviado" e a mensagem chega ao servidor da empresa
	ok := nova()
	expect(t, c.do("PUT", "/v1/vendas/"+ok+"/situacao", map[string]any{"situacao_id": x.sitVen["Em andamento"]}), 200)
	if envs := enviosDe(c, ok); len(envs) != 1 || envs[0]["status"] != "enviado" || envs[0]["automatico"] != true || len(srv.Mensagens()) != 1 {
		t.Fatalf("controle: envios %v, mensagens no servidor %d", envs, len(srv.Mensagens()))
	}

	// configuração ilegível: a senha guardada não abre mais (chave trocada, dado corrompido)
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE email_config SET senha_cifrada = '\x00ff00ff'::bytea
		WHERE tenant_id = (SELECT id FROM tenants WHERE nome = 'Rerev Aviso Situacao')`); err != nil {
		t.Fatal(err)
	}
	// o envio manual mostra o erro (409)
	r := c.do("POST", "/v1/vendas/enviar", map[string]any{"ids": []string{ok}})
	if r.Status != 409 {
		t.Fatalf("envio manual com configuração ilegível: %d %s", r.Status, r.Body)
	}
	plataformaAntes := len(h.app.Mail.(*mail.Memoria).Todas())
	falha := nova()
	expect(t, c.do("PUT", "/v1/vendas/"+falha+"/situacao", map[string]any{"situacao_id": x.sitVen["Em andamento"]}), 200)
	if n := len(h.app.Mail.(*mail.Memoria).Todas()); n != plataformaAntes {
		t.Fatalf("caiu na plataforma em silêncio (%d → %d)", plataformaAntes, n)
	}
	envs := enviosDe(c, falha)
	if len(envs) != 1 || envs[0]["status"] != "falhou" || !strings.Contains(envs[0]["erro"].(string), "configuração") {
		t.Fatalf("o aviso automático sumiu sem registro em Envios: %v", envs)
	}
}

// Pix: com o envio falhando no servidor próprio, a resposta é 400 (como na main) e o histórico do lançamento não
// ganha "Pix enviado" nem "Pix gerado" (na main a transação inteira desfazia os dois).
func TestRerevPixFalhaNoEnvioHistorico(t *testing.T) {
	h := setup(t)
	srv := servidorFalso(t, mailtest.Opcoes{RecusaRcpt: true})
	c, _ := h.empresa("Rerev Pix Falha")
	b := montarFin(t, c)
	expect(t, c.do("PUT", "/v1/financeiro/contas-bancarias/"+b.conta2, map[string]any{"nome": "Banco Teste PJ", "pix_tipo": "cnpj", "pix_chave": "42407426000104"}), 200)
	r := c.do("POST", "/v1/clientes", clientePJ("11222333000181", "Cliente Pix"))
	expect(t, r, 201)
	r = c.do("POST", "/v1/financeiro/contas-a-receber", b.receber(map[string]any{"pessoa_id": r.M()["id"], "vencimento": "2026-12-10", "valor": "100,00"}))
	expect(t, r, 201)
	id := r.M()["id"].(string)
	expect(t, c.do("PUT", "/v1/config/emails", formularioSMTP(srv, map[string]any{"seguranca": "nenhuma", "usuario": "", "senha": ""})), 200)

	r = c.do("POST", "/v1/financeiro/contas-a-receber/"+id+"/enviar-pix", map[string]any{})
	if r.Status != 422 && r.Status != 400 || !strings.Contains(string(r.Body), "Não foi possível enviar o e-mail") {
		t.Fatalf("falha do envio: %d %s", r.Status, r.Body)
	}
	t.Logf("status da falha: %d", r.Status)
	var evs []map[string]any
	c.do("GET", "/v1/financeiro/contas-a-receber/"+id+"/eventos", nil).JSON(&evs)
	acoes := []string{}
	for _, e := range evs {
		acoes = append(acoes, e["acao"].(string))
	}
	j := strings.Join(acoes, ",")
	if strings.Contains(j, "pix_enviado") {
		t.Fatalf("histórico com Pix enviado sem e-mail: %v", acoes)
	}
	if strings.Contains(j, "pix_gerado") {
		t.Errorf("o histórico ganhou \"Pix gerado\" num envio que falhou (na main, desfeito): %v", acoes)
	}
	// a tentativa que falhou fica registrada (Envios do lançamento, 03/12): é o único evento além da criação
	if j != "envio_falhou,criado" {
		t.Errorf("histórico esperado [envio_falhou criado]: %v", acoes)
	}
}

// ROB-67: configuração de e-mail ilegível (a senha guardada não abre) é problema da empresa: ao enviar o Pix continua 409, com a
// mesma frase, sem Retry-After e sem cair na plataforma (só falha de banco vira 503, coberto em platform/mail); com a configuração
// boa o Pix sai como sempre.
func TestRob67PixConfigIlegivelContinua409(t *testing.T) {
	h := setup(t)
	srv := servidorFalso(t, mailtest.Opcoes{STARTTLS: true, ExigeAuth: "loja:" + senhaSMTP})
	h.app.EmailConfig.Raizes = srv.Raizes
	c, _ := h.empresa("Rob67 Pix Config")
	b := montarFin(t, c)
	expect(t, c.do("PUT", "/v1/financeiro/contas-bancarias/"+b.conta2, map[string]any{"nome": "Banco Teste PJ", "pix_tipo": "cnpj", "pix_chave": "42407426000104"}), 200)
	r := c.do("POST", "/v1/clientes", clientePJ("11222333000181", "Cliente Pix 67"))
	expect(t, r, 201)
	r = c.do("POST", "/v1/financeiro/contas-a-receber", b.receber(map[string]any{"pessoa_id": r.M()["id"], "vencimento": "2026-12-10", "valor": "100,00"}))
	expect(t, r, 201)
	id := r.M()["id"].(string)
	expect(t, c.do("PUT", "/v1/config/emails", formularioSMTP(srv, nil)), 200)

	// controle: configuração boa, o Pix sai pelo servidor da empresa
	expect(t, c.do("POST", "/v1/financeiro/contas-a-receber/"+id+"/enviar-pix", map[string]any{}), 200)
	if n := len(srv.Mensagens()); n != 1 {
		t.Fatalf("controle: esperava 1 mensagem no servidor da empresa, vieram %d", n)
	}

	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE email_config SET senha_cifrada = '\x00ff00ff'::bytea
		WHERE tenant_id = (SELECT id FROM tenants WHERE nome = 'Rob67 Pix Config')`); err != nil {
		t.Fatal(err)
	}
	plataformaAntes := len(h.app.Mail.(*mail.Memoria).Todas())
	r = c.do("POST", "/v1/financeiro/contas-a-receber/"+id+"/enviar-pix", map[string]any{})
	if r.Status != 409 || r.Header.Get("Retry-After") != "" || !strings.Contains(string(r.Body), "não foi possível ler a configuração de e-mail da empresa") {
		t.Fatalf("Pix com configuração ilegível: %d %s", r.Status, r.Body)
	}
	if n := len(h.app.Mail.(*mail.Memoria).Todas()); n != plataformaAntes || len(srv.Mensagens()) != 1 {
		t.Fatalf("caiu em outro servidor em silêncio (plataforma %d → %d, empresa %d)", plataformaAntes, n, len(srv.Mensagens()))
	}
}
