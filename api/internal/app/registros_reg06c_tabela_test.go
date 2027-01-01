package app_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/canais/conector"
	"nitrous/api/internal/canais/shopee/shopeefake"
	"nitrous/api/internal/integracoes"
	"nitrous/api/internal/marketing"
	"nitrous/api/internal/platform/config"
	"nitrous/api/internal/platform/mail/mailtest"
)

// REG-06C, uma linha de tabela por operação que passou a ser registrada: o par (entidade, ação) esperado, quem registra, nenhum
// dado pessoal ou segredo na linha, exatamente um registro no sucesso e nenhum quando a operação falha ou não muda nada.

// linha06c é uma operação. autor: "api", "mcp" ou "ia" (canal, com pessoa identificada e o código da operação), "sistema" (agendador, webhook
// ou link público) ou "" (não confere).
type linha06c struct {
	nome     string
	entidade string
	acao     string
	autor    string
	quer     int
	faz      func(t *testing.T)
	proibido []string
}

// roda06c executa as linhas em ordem: cada uma conta só o que a própria operação acrescentou.
func roda06c(t *testing.T, h *harness, empresa string, linhas []linha06c) {
	t.Helper()
	for _, l := range linhas {
		conta := func() (n int) {
			return contar(t, h, `SELECT count(*) FROM audit_log WHERE tenant_id = $1 AND entidade = $2 AND acao = $3`, empresa, l.entidade, l.acao)
		}
		antes := conta()
		l.faz(t)
		novas := conta() - antes
		if novas != l.quer {
			t.Fatalf("%s: %s/%s ganhou %d registros, esperava %d", l.nome, l.entidade, l.acao, novas, l.quer)
		}
		if l.quer == 0 {
			continue
		}
		var tipo, canal, dados string
		var ator, operacao bool
		if err := h.db.Sys.QueryRow(context.Background(), `SELECT ator_tipo, canal, ator_id IS NOT NULL, operacao_id IS NOT NULL, coalesce(dados::text,'') FROM audit_log
			WHERE tenant_id = $1 AND entidade = $2 AND acao = $3 ORDER BY id DESC LIMIT 1`, empresa, l.entidade, l.acao).Scan(&tipo, &canal, &ator, &operacao, &dados); err != nil {
			t.Fatalf("%s: %v", l.nome, err)
		}
		switch l.autor {
		case "api", "mcp", "ia":
			if canal != l.autor || !ator || !operacao {
				t.Fatalf("%s: autor do registro: canal %q, pessoa %v, operação %v", l.nome, canal, ator, operacao)
			}
		case "sistema":
			if tipo != "sistema" {
				t.Fatalf("%s: o registro é do sistema, veio %q", l.nome, tipo)
			}
		}
		for _, p := range l.proibido {
			if strings.Contains(dados, p) {
				t.Fatalf("%s: o registro guardou %q: %s", l.nome, p, dados)
			}
		}
	}
}

// pede devolve a ação de uma chamada HTTP que precisa terminar com o status dado (0 = qualquer 2xx).
func pede(c *client, status int, metodo, rota string, corpo any) func(t *testing.T) {
	return func(t *testing.T) {
		t.Helper()
		r := c.do(metodo, rota, corpo)
		if status == 0 && r.Status >= 300 || status != 0 && r.Status != status {
			t.Fatalf("%s %s: %d %s", metodo, rota, r.Status, r.Body)
		}
	}
}

func TestRegistroTabelaMarketing(t *testing.T) {
	smtp := servidorFalso(t, mailtest.Opcoes{})
	h := setupCfg(t, func(c *config.Config) {
		c.SMTPAddr = fmt.Sprintf("%s:%d", smtp.Host, smtp.Porta)
		c.SMTPFrom = "envio@nitrous.test"
		c.MarketingMailpit = true
		c.JWTSecret = segredoMarketingTeste
		c.PublicURL, c.AppURL = "https://api.nitrous.test", "https://app.nitrous.test"
		c.SMTPBrevoWebhookSecret = "segredo-webhook-campanha"
	})
	ctx := context.Background()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := h.db.Sys.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec("TRUNCATE mk_cota_diaria")
	c, login := h.empresa("Tabela Marketing")
	emp := h.tenantDe(t, "Tabela Marketing")
	exec(`UPDATE users SET email=$2 WHERE email=$1`, login, "tabela-revisao@nitrous.test")

	const email = "tabela-cliente@nitrous.test"
	cliente := clienteMarketing(t, c, email)
	expect(t, c.do("PUT", "/v1/clientes/"+cliente+"/consentimento-email", map[string]any{"ativo": true, "origem": "campo"}), 200)

	corpo := map[string]any{"nome": "Oferta", "assunto": "Ofertas", "combinar": "e", "condicoes": []any{}, "blocos": []any{map[string]any{"tipo": "texto", "texto": "Olá"}}}
	criar := func(nome string) (string, any) {
		t.Helper()
		corpo["nome"] = nome
		r := c.do("POST", "/v1/marketing/campanhas", corpo)
		expect(t, r, 200)
		return r.M()["id"].(string), r.M()["versao"]
	}
	bahia := time.FixedZone("Bahia", -3*60*60)
	hoje := relogioFixo(t).In(bahia)
	inicio := time.Date(hoje.Year(), hoje.Month(), hoje.Day()+1, 8, 0, 0, 0, bahia)
	// o relógio da fila só anda para a frente: ela espera 1 s depois da última tentativa gravada
	segundos := 0
	fila := func(vezes int) func(*testing.T) {
		return func(t *testing.T) {
			t.Helper()
			for range vezes {
				segundos += 2
				if _, err := h.app.Marketing.RodarFila(ctx, inicio.Add(time.Duration(segundos)*time.Second)); err != nil {
					t.Fatal(err)
				}
			}
		}
	}

	id, versao := criar("Oferta")
	base := "/v1/marketing/campanhas/" + id
	agendar := map[string]any{"versao": versao, "agendada_para": inicio}
	modelo := modeloJornada(t, c, "Modelo da jornada")
	jr := c.do("POST", "/v1/marketing/jornadas", map[string]any{"nome": "Aniversário", "gatilho": "aniversario", "dias": 0, "campanha_modelo_id": modelo, "silencio_dias": 0})
	expect(t, jr, 200)
	jornada := map[string]any{"nome": "Aniversariantes", "gatilho": "aniversario", "dias": 0, "campanha_modelo_id": modelo, "silencio_dias": 0, "versao": jr.M()["versao"]}
	rotaJornada := "/v1/marketing/jornadas/" + jr.M()["id"].(string)

	var envio string
	webhook := func(t *testing.T) {
		t.Helper()
		b := fmt.Sprintf(`{"event":"unsubscribed","email":%q,"X-Mailin-custom":%q,"ts_event":%d}`, email, "nitrous_envio:"+envio, inicio.Add(time.Minute).Unix())
		expect(t, requisicaoJSON(t, h, http.MethodPost, webhookBrevo, b, map[string]string{"Authorization": "Bearer segredo-webhook-campanha"}), 204)
	}

	roda06c(t, h, emp, []linha06c{
		{nome: "bloquear", entidade: "mk_bloqueio", acao: "adicionados", autor: "api", quer: 1, proibido: []string{"tabela-bloqueado"},
			faz: pede(c, 0, "POST", "/v1/marketing/bloqueios", map[string]any{"emails": []string{"tabela-bloqueado@nitrous.test"}})},
		{nome: "bloquear quem já está bloqueado", entidade: "mk_bloqueio", acao: "adicionados",
			faz: pede(c, 0, "POST", "/v1/marketing/bloqueios", map[string]any{"emails": []string{"tabela-bloqueado@nitrous.test"}})},
		{nome: "liberar o que não existe", entidade: "mk_bloqueio", acao: "liberado",
			faz: pede(c, 404, "DELETE", "/v1/marketing/bloqueios/"+uuid.NewString(), nil)},
		{nome: "teste com endereço inválido", entidade: "mk_campanha", acao: "teste_enviado",
			faz: pede(c, 422, "POST", base+"/teste", map[string]any{"emails": []string{"sem-arroba"}})},
		{nome: "teste", entidade: "mk_campanha", acao: "teste_enviado", autor: "api", quer: 1, proibido: []string{"tabela-revisao"},
			faz: pede(c, 204, "POST", base+"/teste", map[string]any{"emails": []string{"tabela-revisao@nitrous.test"}})},
		{nome: "agendar", entidade: "mk_campanha", acao: "agendada", autor: "api", quer: 1, faz: pede(c, 0, "POST", base+"/enviar", agendar)},
		{nome: "agendar com versão antiga", entidade: "mk_campanha", acao: "agendada", faz: pede(c, 409, "POST", base+"/enviar", agendar)},
		{nome: "pausar", entidade: "mk_campanha", acao: "pausada", autor: "api", quer: 1, faz: pede(c, 0, "POST", base+"/pausar", nil)},
		{nome: "pausar de novo", entidade: "mk_campanha", acao: "pausada", faz: pede(c, 409, "POST", base+"/pausar", nil)},
		{nome: "retomar", entidade: "mk_campanha", acao: "retomada", autor: "api", quer: 1, faz: pede(c, 0, "POST", base+"/retomar", nil)},
		{nome: "retomar de novo", entidade: "mk_campanha", acao: "retomada", faz: pede(c, 409, "POST", base+"/retomar", nil)},
		{nome: "fila inicia o envio", entidade: "mk_campanha", acao: "envio_iniciado", autor: "sistema", quer: 1, proibido: []string{email}, faz: fila(1)},
		{nome: "fila conclui o envio", entidade: "mk_campanha", acao: "envio_concluido", autor: "sistema", quer: 1, faz: fila(5)},
		{nome: "fila sem nada a fazer", entidade: "mk_campanha", acao: "envio_concluido", faz: fila(2)},
		{nome: "retorno do provedor bloqueia", entidade: "mk_bloqueio", acao: "bloqueado_por_retorno", autor: "sistema", quer: 1, proibido: []string{email},
			faz: func(t *testing.T) {
				t.Helper()
				envio = textoSQL(t, h, `SELECT id::text FROM mk_envios WHERE campanha_id=$1 AND email=$2`, id, email)
				webhook(t)
			}},
		{nome: "retorno repetido", entidade: "mk_bloqueio", acao: "bloqueado_por_retorno", faz: webhook},
		{nome: "jornada: salvar", entidade: "mk_jornada", acao: "alterada", autor: "api", quer: 1, faz: pede(c, 0, "PUT", rotaJornada, jornada)},
		{nome: "jornada: versão antiga", entidade: "mk_jornada", acao: "alterada", faz: pede(c, 409, "PUT", rotaJornada, jornada)},
		{nome: "jornada desativada não desativa", entidade: "mk_jornada", acao: "desativada", faz: pede(c, 0, "POST", rotaJornada+"/desativar", nil)},
	})

	// cancelar
	outra, versaoOutra := criar("Cancelável")
	expect(t, c.do("POST", "/v1/marketing/campanhas/"+outra+"/enviar", map[string]any{"versao": versaoOutra, "agendada_para": inicio.AddDate(0, 0, 5)}), 200)
	// pausa pelo sistema: a promoção fica sem assunto depois de agendada e o preparo a recusa
	quebrada, versaoQuebrada := criar("Incompleta")
	expect(t, c.do("POST", "/v1/marketing/campanhas/"+quebrada+"/enviar", map[string]any{"versao": versaoQuebrada, "agendada_para": inicio}), 200)
	exec("UPDATE mk_campanhas SET assunto='' WHERE id=$1", quebrada)
	// descadastro pelo link público
	const doLink = "tabela-link@nitrous.test"
	peloLink := clienteMarketing(t, c, doLink)
	expect(t, c.do("PUT", "/v1/clientes/"+peloLink+"/consentimento-email", map[string]any{"ativo": true, "origem": "campo"}), 200)
	token := marketing.New(h.api, nil, segredoMarketingTeste, "").LinkDescadastro(uuid.MustParse(emp), uuid.MustParse(peloLink), doLink)
	var retorno string

	roda06c(t, h, emp, []linha06c{
		{nome: "cancelar", entidade: "mk_campanha", acao: "cancelada", autor: "api", quer: 1, faz: pede(c, 0, "POST", "/v1/marketing/campanhas/"+outra+"/cancelar", nil)},
		{nome: "cancelar de novo", entidade: "mk_campanha", acao: "cancelada", faz: pede(c, 409, "POST", "/v1/marketing/campanhas/"+outra+"/cancelar", nil)},
		{nome: "pausa pelo sistema", entidade: "mk_campanha", acao: "pausada_pelo_sistema", autor: "sistema", quer: 1, faz: fila(1)},
		{nome: "pausada não pausa de novo", entidade: "mk_campanha", acao: "pausada_pelo_sistema", faz: fila(2)},
		{nome: "descadastro pelo link", entidade: "consentimento_email", acao: "revogado", autor: "sistema", quer: 1, proibido: []string{doLink},
			faz: func(t *testing.T) {
				t.Helper()
				r := h.anon().do("POST", "/v1/publico/descadastro/"+token+"/confirmar", map[string]any{})
				expect(t, r, 200)
				retorno = r.M()["retorno"].(string)
			}},
		{nome: "motivo inválido", entidade: "mk_bloqueio", acao: "motivo_informado", faz: func(t *testing.T) {
			t.Helper()
			expect(t, h.anon().do("POST", "/v1/publico/descadastro/"+retorno+"/motivo", map[string]any{"motivo": "inexistente"}), 422)
		}},
		{nome: "motivo do descadastro", entidade: "mk_bloqueio", acao: "motivo_informado", autor: "sistema", quer: 1, proibido: []string{doLink},
			faz: func(t *testing.T) {
				t.Helper()
				expect(t, h.anon().do("POST", "/v1/publico/descadastro/"+retorno+"/motivo", map[string]any{"motivo": "desinteresse"}), 204)
			}},
	})
}

// serasaInstavel é o conector falso de chaves que passa a recusar o teste quando pedido.
type serasaInstavel struct {
	serasaFalso
	falha bool
}

func (c *serasaInstavel) Testar(ctx context.Context, cred integracoes.Credenciais, amb string) (integracoes.Teste, error) {
	if c.falha {
		return integracoes.Teste{}, errors.New("o provedor recusou a chave " + cred["chave"])
	}
	return c.serasaFalso.Testar(ctx, cred, amb)
}

func TestRegistroTabelaIntegracoes(t *testing.T) {
	h, _ := setupEmailOAuth(t)
	fake := &serasaInstavel{}
	h.app.Integracoes.Registrar(fake)
	c, _ := h.empresa("Tabela Integracoes")
	emp := h.tenantDe(t, "Tabela Integracoes")
	const chave = "chave-secreta-tabela"
	r := c.do("POST", "/v1/integracoes/provedores/serasa/conexoes", map[string]any{"ambiente": "sandbox", "campos": map[string]string{"usuario": "u1", "chave": chave}})
	expect(t, r, 200)
	id := r.M()["id"].(string)
	ctx := tenantCtx(t, h, "Tabela Integracoes")
	testar := pede(c, 0, "POST", "/v1/integracoes/conexoes/"+id+"/testar", nil)
	reconectar := func(t *testing.T) {
		h.app.Integracoes.MarcarErro(ctx, uuid.MustParse(id), "reconectar", "acesso revogado")
	}

	roda06c(t, h, emp, []linha06c{
		{nome: "testar com sucesso", entidade: "integracao_teste", acao: "testada", autor: "api", quer: 1, proibido: []string{chave}, faz: testar},
		{nome: "testar com recusa do provedor", entidade: "integracao_teste", acao: "testada", autor: "api", quer: 1, proibido: []string{chave, "recusou"},
			faz: func(t *testing.T) {
				t.Helper()
				fake.falha = true
				c.do("POST", "/v1/integracoes/conexoes/"+id+"/testar", nil) // a recusa volta na resposta; o teste fica registrado
			}},
		{nome: "testar conexão inexistente", entidade: "integracao_teste", acao: "testada", faz: pede(c, 404, "POST", "/v1/integracoes/conexoes/"+uuid.NewString()+"/testar", nil)},
		{nome: "começar o OAuth", entidade: "integracao_conexao", acao: "conexao_pedida", autor: "api", quer: 1, proibido: []string{"g-secret", "state"},
			faz: pede(c, 200, "POST", "/v1/integracoes/provedores/gmail/conexoes/iniciar", map[string]any{})},
		{nome: "provedor inexistente", entidade: "integracao_conexao", acao: "conexao_pedida", faz: pede(c, 404, "POST", "/v1/integracoes/provedores/nao-existe/conexoes/iniciar", map[string]any{})},
		{nome: "conexão passa a pedir reconexão", entidade: "integracao_conexao", acao: "reconexao_necessaria", quer: 1, proibido: []string{chave}, faz: reconectar},
		{nome: "já pedia reconexão", entidade: "integracao_conexao", acao: "reconexao_necessaria", faz: reconectar},
	})
}

func TestRegistroTabelaCanais(t *testing.T) {
	x := novoCenarioPedidos(t, "Tabela Canais", comFalsa(&sefazFalsa{}))
	h := x.h
	emp := x.tenant.String()
	c := x.c

	roda06c(t, h, emp, []linha06c{
		{nome: "começar a conectar", entidade: "canal_conta", acao: "conexao_pedida", autor: "api", quer: 1, proibido: []string{"state"},
			faz: func(t *testing.T) { x.iniciar(t) }},
		{nome: "canal inexistente", entidade: "canal_conta", acao: "conexao_pedida",
			faz: pede(c, 422, "POST", "/v1/canais/contas/iniciar", map[string]any{"canal": "nao-existe", "loja_id": x.loja, "apelido": "Loja"})},
	})

	conta := x.contaPronta(t)
	x.produto(t, conta, "Camiseta", "CAM-01", "50", "60", "MLB1")
	anuncio := textoSQL(t, h, `SELECT id::text FROM mkt_anuncios WHERE conta_id = $1`, conta)
	porConta := map[string]any{"conta_id": conta}
	semConta := map[string]any{"conta_id": uuid.NewString()}

	roda06c(t, h, emp, []linha06c{
		{nome: "sincronizar", entidade: "canal_conta", acao: "sincronizacao_pedida", autor: "api", quer: 1, faz: pede(c, 0, "POST", "/v1/canais/contas/"+conta.String()+"/sincronizar", nil)},
		{nome: "sincronizar conta inexistente", entidade: "canal_conta", acao: "sincronizacao_pedida", faz: pede(c, 404, "POST", "/v1/canais/contas/"+uuid.NewString()+"/sincronizar", nil)},
		{nome: "importar anúncios", entidade: "canal_conta", acao: "importacao_anuncios_pedida", autor: "api", quer: 1, faz: pede(c, 202, "POST", "/v1/canais/anuncios/importar", porConta)},
		{nome: "importar anúncios de conta inexistente", entidade: "canal_conta", acao: "importacao_anuncios_pedida", faz: pede(c, 404, "POST", "/v1/canais/anuncios/importar", semConta)},
		{nome: "reenviar anúncio", entidade: "canal_anuncio", acao: "reenvio_pedido", autor: "api", quer: 1,
			faz: pede(c, 0, "POST", "/v1/canais/anuncios/"+anuncio+"/reenviar", map[string]any{"estoque": true, "preco": false})},
		{nome: "reenviar anúncio inexistente", entidade: "canal_anuncio", acao: "reenvio_pedido",
			faz: pede(c, 404, "POST", "/v1/canais/anuncios/"+uuid.NewString()+"/reenviar", map[string]any{"estoque": true, "preco": false})},
		{nome: "importar pedidos", entidade: "canal_conta", acao: "importacao_pedidos_pedida", autor: "api", quer: 1, faz: pede(c, 202, "POST", "/v1/canais/pedidos/importar", porConta)},
		{nome: "importar pedidos de conta inexistente", entidade: "canal_conta", acao: "importacao_pedidos_pedida", faz: pede(c, 404, "POST", "/v1/canais/pedidos/importar", semConta)},
	})

	// pedidos: dois com etiqueta e um sem envio, que o canal não aceita receber a nota
	for _, ext := range []string{"4000001", "4000002", "4000003"} {
		x.mundo.AdicionarPedido(pedidoML(ext, "pago", "MLB1", "CAM-01", 1, "60", "10", cnpjComprador))
	}
	x.mundo.SemEnvio("4000003")
	x.importarPedidos(t, conta)
	ids := []string{x.idDe(t, "4000001"), x.idDe(t, "4000002")}
	etiquetas := map[string]any{"pedido_ids": ids}
	var lote string
	gerar := func(t *testing.T) {
		t.Helper()
		r := c.do("POST", "/v1/canais/pedidos/etiquetas", etiquetas)
		expect(t, r, 200)
		lote = r.M()["lotes"].([]any)[0].(map[string]any)["id"].(string)
	}
	impressas := func(t *testing.T) {
		t.Helper()
		expect(t, c.do("POST", "/v1/canais/pedidos/etiquetas/"+lote+"/impressas", nil), 200)
	}

	roda06c(t, h, emp, []linha06c{
		{nome: "gerar etiquetas", entidade: "canal_conta", acao: "etiquetas_geradas", autor: "api", quer: 1, proibido: []string{"4000001"}, faz: gerar},
		{nome: "repetir devolve o mesmo arquivo", entidade: "canal_conta", acao: "etiquetas_geradas", faz: gerar},
		{nome: "marcar impressas", entidade: "canal_conta", acao: "etiquetas_impressas", autor: "api", quer: 1, proibido: []string{"4000001"}, faz: impressas},
		{nome: "marcar de novo", entidade: "canal_conta", acao: "etiquetas_impressas", faz: impressas},
		{nome: "arquivo inexistente", entidade: "canal_conta", acao: "etiquetas_impressas", faz: pede(c, 404, "POST", "/v1/canais/pedidos/etiquetas/"+uuid.NewString()+"/impressas", nil)},
	})

	// nota: o pedido sem envio fica com erro e pode ser reenviado; o já enviado é recusado
	r := c.do("POST", "/v1/canais/pedidos/nfe", map[string]any{"pedido_ids": []string{ids[0], x.pedido(t, "4000003")["id"].(string)}})
	expect(t, r, 202)
	esperarLoteNotas(t, c, r.M()["lote_id"].(string))
	rodadasCanais(t, h, 4)
	comErro, enviada := x.pedido(t, "4000003")["id"].(string), x.pedido(t, "4000001")["id"].(string)

	roda06c(t, h, emp, []linha06c{
		{nome: "reenviar a nota", entidade: "canal_pedido", acao: "envio_da_nota_pedido", autor: "api", quer: 1, faz: pede(c, 202, "POST", "/v1/canais/pedidos/"+comErro+"/enviar-nfe", nil)},
		{nome: "nota já enviada", entidade: "canal_pedido", acao: "envio_da_nota_pedido", faz: pede(c, 409, "POST", "/v1/canais/pedidos/"+enviada+"/enviar-nfe", nil)},
	})
}

func TestRegistroTabelaConversasDosCanais(t *testing.T) {
	h := setup(t)
	x := novoCenarioML(t, h, "Tabela Conversas")
	emp := x.tenant.String()
	conta := x.conectar(t, "1001")
	limparJobs(t, h)
	x.semearAnuncioML("MLB1", "Camiseta")
	q := x.mundo.AdicionarPergunta(conector.Pergunta{AnuncioExtID: "MLB1", Texto: "Tem no tamanho G?", CompradorExtID: "5550001"})
	aviso, _ := x.mundo.Aviso("1001", "questions", q.ExtID, "tq-1")
	x.aviso(t, aviso)
	if _, err := h.db.Sys.Exec(context.Background(), `INSERT INTO mkt_pedidos (tenant_id, conta_id, ext_pedido_id, ext_pack_id, comprador_apelido, status_canal, criado_canal_em) VALUES ($1, $2, '5000001', '5000009', 'COMPRADOR.TESTE', 'pago', now())`, x.tenant, conta); err != nil {
		t.Fatal(err)
	}
	m := x.mundo.AdicionarMensagem("5000009", "t1", "5550001", "1001", "Quando chega?")
	aviso, _ = x.mundo.Aviso("1001", "messages", m, "tm-1")
	x.aviso(t, aviso)
	rodadasCanais(t, h, 5)

	responder := "/v1/canais/perguntas/" + x.pergunta(t, q.ExtID)["id"].(string) + "/responder"
	enviar := "/v1/canais/mensagens/" + conta.String() + "/5000009/enviar"
	const resposta, mensagem = "Temos G em estoque.", "Enviamos hoje."

	roda06c(t, h, emp, []linha06c{
		{nome: "resposta com contato", entidade: "canal_pergunta", acao: "respondida", faz: pede(x.c, 422, "POST", responder, map[string]any{"texto": "Escreva para loja@nitrous.test"})},
		{nome: "o canal recusa a resposta", entidade: "canal_pergunta", acao: "respondida", faz: func(t *testing.T) {
			t.Helper()
			x.mundo.RecusarRespostas("Texto não permitido")
			expect(t, x.c.do("POST", responder, map[string]any{"texto": resposta}), 422)
			x.mundo.RecusarRespostas("")
		}},
		{nome: "responder a pergunta", entidade: "canal_pergunta", acao: "respondida", autor: "api", quer: 1, proibido: []string{resposta, "tamanho G"},
			faz: pede(x.c, 200, "POST", responder, map[string]any{"texto": resposta})},
		{nome: "responder de novo", entidade: "canal_pergunta", acao: "respondida", faz: pede(x.c, 409, "POST", responder, map[string]any{"texto": "De novo"})},
		{nome: "mensagem vazia", entidade: "mkt_mensagem", acao: "enviada", faz: pede(x.c, 422, "POST", enviar, map[string]any{"texto": " "})},
		{nome: "enviar mensagem", entidade: "mkt_mensagem", acao: "enviada", autor: "api", quer: 1, proibido: []string{mensagem, "COMPRADOR"},
			faz: pede(x.c, 200, "POST", enviar, map[string]any{"texto": mensagem})},
		{nome: "mesma mensagem em seguida", entidade: "mkt_mensagem", acao: "enviada", faz: pede(x.c, 409, "POST", enviar, map[string]any{"texto": mensagem})},
	})
	if n := contar(t, h, `SELECT count(*) FROM audit_log a JOIN mkt_pedidos m ON m.id::text = a.dados->>'pedido_canal_id' WHERE a.entidade = 'mkt_mensagem' AND m.ext_pack_id = '5000009'`); n != 1 {
		t.Fatalf("o registro da mensagem diz de qual pedido é a conversa: %d", n)
	}
}

func TestRegistroTabelaTarifasDosCanais(t *testing.T) {
	x := novoCenarioShopee(t, "Tabela Tarifas")
	conta := x.conectarShopee(t, "7001")
	prodCanal(t, x.cc, x.b, "Camiseta", "CAM-01", "30", "10", "60", map[string]any{"ncm": "10063021", "origem": 0})
	x.sh.AdicionarAnuncio(anuncioFake("1001", "CAM-01", "60", 99))
	expect(t, x.c.do("POST", "/v1/canais/anuncios/importar", map[string]any{"conta_id": conta}), 202)
	rodadasCanais(t, x.h, 3)
	x.sh.AdicionarPedido(pedidoShopee("SHP0001", "pago", "1001", "CAM-01", 2, "60", "15", cpfComprador))
	x.sh.DefinirEscrow("SHP0001", shopeefake.Escrow{Comissao: decimal.RequireFromString("18.00"), Liquido: decimal.RequireFromString("117.00")})
	x.importarPedidos(t, conta)
	atualizar := map[string]any{"conta_id": conta}

	roda06c(t, x.h, x.tenant.String(), []linha06c{
		{nome: "atualizar tarifas", entidade: "mkt_conta", acao: "tarifas_atualizadas", autor: "api", quer: 1, proibido: []string{"SHP0001"},
			faz: pede(x.c, 200, "POST", "/v1/canais/repasses/atualizar", atualizar)},
		{nome: "conta inexistente", entidade: "mkt_conta", acao: "tarifas_atualizadas", faz: pede(x.c, 404, "POST", "/v1/canais/repasses/atualizar", map[string]any{"conta_id": uuid.NewString()})},
	})
}

func TestRegistroTabelaIA(t *testing.T) {
	// resposta automática do atendimento
	at := montarIA(t, "Tabela Atendimento", true)
	const pergunta = "Quanto custa o arroz?"
	roda06c(t, at.h, at.tenant.String(), []linha06c{
		{nome: "resposta automática", entidade: "atendimento_ia", acao: "respondida", quer: 1, proibido: []string{pergunta, "arroz", at.contato},
			faz: func(t *testing.T) { at.escrever(t, at.contato, pergunta) }},
	})
	desligado := empresaIA(t, at.h, "Tabela Atendimento Desligado", false)
	roda06c(t, at.h, desligado.tenant.String(), []linha06c{
		{nome: "atendimento desligado", entidade: "atendimento_ia", acao: "respondida",
			faz: func(t *testing.T) { desligado.escrever(t, desligado.contato, pergunta) }},
	})

	// conversa do Assistente
	h := setup(t)
	novoAppAtendente(t, h, llmSimples("Resposta do assistente."), nil)
	c, _ := h.empresa("Tabela Assistente")
	roda06c(t, h, h.tenantDe(t, "Tabela Assistente"), []linha06c{
		{nome: "conversa", entidade: "ia", acao: "conversa", autor: "ia", quer: 1, proibido: []string{"pergunta reservada", "Resposta do assistente"},
			faz: func(t *testing.T) { conversar(t, c, "pergunta reservada") }},
		{nome: "mensagem vazia", entidade: "ia", acao: "conversa", faz: pede(c, 422, "POST", "/v1/ia/conversar", map[string]any{"mensagem": ""})},
	})
	if n := contar(t, h, `SELECT count(*) FROM audit_log WHERE entidade = 'ia' AND acao = 'conversa' AND jsonb_exists(dados, 'duracao_ms')`); n != 1 {
		t.Fatalf("a conversa registra a duração: %d", n)
	}
}

func TestRegistroTabelaResumoDiario(t *testing.T) {
	h := setup(t)
	novoAppResumo(t, h, nil)
	c := novoCenarioResumo(t, h, "Tabela Resumo")
	c.config(t, nil)
	emp := h.tenantDe(t, "Tabela Resumo")
	ctx := tenantCtx(t, h, "Tabela Resumo")
	exec := func(sql string) {
		t.Helper()
		if _, err := h.db.Sys.Exec(context.Background(), sql); err != nil {
			t.Fatal(err)
		}
	}
	desfazer := func() {
		exec("DROP TRIGGER IF EXISTS reg06c_falha_resumo ON ia_resumos")
		exec("DROP FUNCTION IF EXISTS reg06c_falha_resumo()")
	}
	desfazer()
	t.Cleanup(desfazer)

	roda06c(t, h, emp, []linha06c{
		{nome: "prévia sem permissão", entidade: "ia_resumo", acao: "previa_gerada", faz: pede(c.semIA, 403, "POST", "/v1/ia/resumo/previa", nil)},
		{nome: "prévia", entidade: "ia_resumo", acao: "previa_gerada", autor: "api", quer: 1, proibido: []string{"1.234,56", "Aluguel"},
			faz: pede(c.financeiro, 200, "POST", "/v1/ia/resumo/previa", nil)},
		{nome: "rodada do dia", entidade: "ia_resumo", acao: "gerado", autor: "sistema", quer: 1, proibido: []string{"1.234,56", "Aluguel"},
			faz: func(t *testing.T) {
				t.Helper()
				if err := h.app.IAResumo.Rodar(context.Background(), c.agora); err != nil {
					t.Fatal(err)
				}
			}},
		{nome: "rodada repetida no dia", entidade: "ia_resumo", acao: "gerado", faz: func(t *testing.T) {
			t.Helper()
			if err := h.app.IAResumo.Rodar(context.Background(), c.agora.Add(time.Minute)); err != nil {
				t.Fatal(err)
			}
		}},
		{nome: "rodada com falha", entidade: "ia_resumo", acao: "falhou", autor: "sistema", quer: 1, proibido: []string{"falha de teste"},
			faz: func(t *testing.T) {
				t.Helper()
				exec(`CREATE FUNCTION reg06c_falha_resumo() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'falha de teste'; END $$`)
				exec(`CREATE TRIGGER reg06c_falha_resumo BEFORE INSERT ON ia_resumos FOR EACH ROW EXECUTE FUNCTION reg06c_falha_resumo()`)
				if err := h.app.IAResumo.RodarEmpresa(ctx, c.agora.AddDate(0, 0, 1), true); err == nil {
					t.Fatal("a rodada deveria falhar")
				}
			}},
	})
}

func TestRegistroTabelaPreferenciasEAvisos(t *testing.T) {
	h, f := novoTelegram(t, "ok")
	c, _ := h.empresa("Tabela Preferencias")
	emp := h.tenantDe(t, "Tabela Preferencias")
	tgLigaEmpresa(t, c)
	tgConecta(t, h, f, c, 8800001)
	regrasMCP(t, c, true, map[string]string{"sistema": "liberar"})
	ag := h.sessaoMCP(t, c, "mcp:read", "mcp:write")

	item := c.do("POST", "/v1/agenda/itens", map[string]any{"tipo": "tarefa", "titulo": "Tarefa reservada", "inicio": horaAg(1, 9, 0)})
	expect(t, item, 201)
	soneca := "/v1/agenda/itens/" + item.M()["id"].(string) + "/soneca"
	const aparelho = "https://push.nitrous.test/tabela"
	push := map[string]any{"endpoint": aparelho, "p256dh": p256dhValido, "auth": authValido, "rotulo": "Aparelho reservado", "categorias": []string{}}
	ligaEmail := map[string]any{"avisos": []map[string]any{{"aviso": "boleto_pago", "sino": true, "email": "na_hora"}}}
	desligaEmail := func(t *testing.T) {
		t.Helper()
		if _, err := chamarMCP(ag, "salvar_preferencias_notificacao", map[string]any{"avisos": []map[string]any{{"aviso": "boleto_pago", "sino": true, "email": "nunca"}}}); err != nil {
			t.Fatal(err)
		}
	}

	roda06c(t, h, emp, []linha06c{
		{nome: "avisos por e-mail", entidade: "avisos_email", acao: "config", autor: "api", quer: 1, proibido: []string{"@"},
			faz: pede(c, 200, "PUT", "/v1/config/avisos-email", map[string]any{"avisos": []any{aviso("pagar", false, 3, []string{}...)}})},
		{nome: "avisos por e-mail inválidos", entidade: "avisos_email", acao: "config",
			faz: pede(c, 422, "PUT", "/v1/config/avisos-email", map[string]any{"avisos": []any{aviso("tipo-que-nao-existe", false, 1, []string{}...)}})},
		{nome: "restaurar sem nada alterado", entidade: "notificacao_preferencias", acao: "restauradas", faz: pede(c, 0, "DELETE", "/v1/notificacoes/preferencias", nil)},
		{nome: "ligar o e-mail de um aviso", entidade: "notificacao_preferencias", acao: "alteradas", autor: "api", quer: 1,
			faz: pede(c, 200, "PUT", "/v1/notificacoes/preferencias", ligaEmail)},
		{nome: "desligar o e-mail pela chave", entidade: "notificacao_preferencias", acao: "email_desligado", autor: "mcp", quer: 1, faz: desligaEmail},
		{nome: "e-mail já desligado", entidade: "notificacao_preferencias", acao: "email_desligado", faz: desligaEmail},
		{nome: "preferências do Telegram", entidade: "telegram", acao: "preferencias_alteradas", autor: "api", quer: 1, proibido: []string{"8800001"},
			faz: pede(c, 200, "PUT", "/v1/telegram/preferencias", map[string]any{"espelhar": true, "categorias": []map[string]any{{"categoria": "sistema", "ativo": false}}})},
		{nome: "categoria inexistente no Telegram", entidade: "telegram", acao: "preferencias_alteradas",
			faz: pede(c, 422, "PUT", "/v1/telegram/preferencias", map[string]any{"espelhar": true, "categorias": []map[string]any{{"categoria": "nao-existe", "ativo": false}}})},
		{nome: "adiar aviso", entidade: "agenda_item", acao: "aviso_adiado", autor: "api", quer: 1, proibido: []string{"reservada"},
			faz: pede(c, 200, "POST", soneca, map[string]any{"minutos": 10})},
		{nome: "adiar com prazo inválido", entidade: "agenda_item", acao: "aviso_adiado", faz: pede(c, 422, "POST", soneca, map[string]any{"minutos": 0})},
		{nome: "ativar aparelho", entidade: "push_aparelho", acao: "ativado", autor: "api", quer: 1, proibido: []string{"push.nitrous.test", "reservado", authValido},
			faz: pede(c, 200, "PUT", "/v1/notificacoes/push/aparelho", push)},
		{nome: "aparelho com chave inválida", entidade: "push_aparelho", acao: "ativado",
			faz: pede(c, 422, "PUT", "/v1/notificacoes/push/aparelho", map[string]any{"endpoint": aparelho, "p256dh": p256dhValido, "auth": "abc12345"})},
		{nome: "remover aparelho", entidade: "push_aparelho", acao: "removido", autor: "api", quer: 1, proibido: []string{"push.nitrous.test"},
			faz: pede(c, 204, "DELETE", "/v1/notificacoes/push/aparelho?endpoint="+url.QueryEscape(aparelho), nil)},
		{nome: "remover de novo", entidade: "push_aparelho", acao: "removido", faz: pede(c, 204, "DELETE", "/v1/notificacoes/push/aparelho?endpoint="+url.QueryEscape(aparelho), nil)},
	})
}

func TestRegistroTabelaImportacaoPorAPI(t *testing.T) {
	k := novoCenarioGC(t, "Tabela Importacao API")
	expect(t, k.c.do("PUT", "/v1/migracao-gestaoclick/api/conexao", map[string]any{"access_token": gcToken, "secret_access_token": gcSegredo}), 200)
	semConexao, _ := k.h.empresa("Tabela Importacao Sem Conexao")
	mapa := map[string]any{"mapa_lojas": map[string]string{"10": k.lojaA, "20": k.lojaB}}
	segredos := []string{gcToken, gcSegredo}
	interrompida := uuid.Must(uuid.NewV7())
	cancelar := "/v1/migracao-gestaoclick/api/execucoes/" + interrompida.String() + "/cancelar"

	roda06c(t, k.h, k.tenant, []linha06c{
		{nome: "testar a conexão", entidade: "migracao_gestaoclick", acao: "conexao_testada", autor: "api", quer: 1, proibido: segredos,
			faz: pede(k.c, 200, "POST", "/v1/migracao-gestaoclick/api/conexao/testar", nil)},
		{nome: "salvar o mapa de lojas", entidade: "migracao_gestaoclick", acao: "mapa_salvo", autor: "api", quer: 1, proibido: segredos,
			faz: pede(k.c, 200, "PUT", "/v1/migracao-gestaoclick/api/conexao/lojas", mapa)},
	})
	roda06c(t, k.h, k.h.tenantDe(t, "Tabela Importacao Sem Conexao"), []linha06c{
		{nome: "mapa sem conexão", entidade: "migracao_gestaoclick", acao: "mapa_salvo",
			faz: pede(semConexao, 422, "PUT", "/v1/migracao-gestaoclick/api/conexao/lojas", map[string]any{"mapa_lojas": map[string]string{}})},
	})
	roda06c(t, k.h, k.tenant, []linha06c{
		{nome: "pedir a prévia", entidade: "migracao_gestaoclick", acao: "previa_iniciada", autor: "api", quer: 1, proibido: segredos,
			faz: pede(k.c, 0, "POST", "/v1/migracao-gestaoclick/api/previa", map[string]any{"recursos": []string{"clientes"}})},
		{nome: "cancelar a migração", entidade: "migracao_gestaoclick", acao: "cancelamento_pedido", autor: "api", quer: 1,
			faz: func(t *testing.T) {
				t.Helper()
				if _, err := k.h.db.Sys.Exec(context.Background(), `INSERT INTO migracao_gc_execucoes (id, tenant_id, tipo, status, recursos, mapa_lojas, opcoes, criado_por_nome)
					VALUES ($1, $2, 'migracao', 'interrompida', '{clientes}', '{}', '{}', 'Teste')`, interrompida, k.tenant); err != nil {
					t.Fatal(err)
				}
				expect(t, k.c.do("POST", cancelar, nil), 200)
			}},
		{nome: "cancelamento já pedido", entidade: "migracao_gestaoclick", acao: "cancelamento_pedido",
			faz: func(t *testing.T) {
				t.Helper()
				outra := uuid.Must(uuid.NewV7())
				if _, err := k.h.db.Sys.Exec(context.Background(), `INSERT INTO migracao_gc_execucoes (id, tenant_id, tipo, status, cancelar, recursos, mapa_lojas, opcoes, criado_por_nome)
					VALUES ($1, $2, 'migracao', 'executando', true, '{clientes}', '{}', '{}', 'Teste')`, outra, k.tenant); err != nil {
					t.Fatal(err)
				}
				expect(t, k.c.do("POST", "/v1/migracao-gestaoclick/api/execucoes/"+outra.String()+"/cancelar", nil), 200)
			}},
		{nome: "cancelar o que já terminou", entidade: "migracao_gestaoclick", acao: "cancelamento_pedido", faz: pede(k.c, 409, "POST", cancelar, nil)},
	})
}

// Linhas acrescentadas depois da revisão: etiquetas de cliente, campanha de ROI, conta de canal sem acesso, descadastro de quem
// já estava sem autorização, troca de dados do aparelho, pedido da conversa e e-mail de teste.
func TestRegistroTabelaRevisao(t *testing.T) {
	h := setupCfg(t, func(c *config.Config) { c.JWTSecret = segredoMarketingTeste })
	c, _ := h.empresa("Tabela Revisao")
	emp := h.tenantDe(t, "Tabela Revisao")
	id := func(metodo, rota string, corpo any, destino *string) func(*testing.T) {
		return func(t *testing.T) {
			t.Helper()
			r := c.do(metodo, rota, corpo)
			if r.Status >= 300 {
				t.Fatalf("%s %s: %d %s", metodo, rota, r.Status, r.Body)
			}
			*destino = r.M()["id"].(string)
		}
	}
	chama := func(metodo string, rota func() string, corpo func() any, status int) func(*testing.T) {
		return func(t *testing.T) {
			t.Helper()
			var b any
			if corpo != nil {
				b = corpo()
			}
			pede(c, status, metodo, rota(), b)(t)
		}
	}

	cliente := clienteMarketing(t, c, "tabela-etiqueta@nitrous.test")
	var etiqueta, campanha string
	rotaEtiqueta := func() string { return "/v1/clientes/etiquetas/" + etiqueta }
	rotaVinculo := func() string { return "/v1/clientes/" + cliente + "/etiquetas" }
	nome := func(n string) func() any { return func() any { return map[string]any{"nome": n} } }
	vinculo := func() any { return map[string]any{"etiquetas": []string{etiqueta}} }
	roi := map[string]any{"nome": "Panfletagem reservada", "canal": "Panfleto", "inicio": "2027-02-01", "fim": "2027-02-28", "ativo": true,
		"observacoes": "observação reservada", "custos": []map[string]any{{"data": "2027-02-01", "descricao": "gráfica reservada", "valor": "150.00"}}}
	rotaROI := func() string { return "/v1/marketing/campanhas-roi/" + campanha }
	versaoROI := func(v int) func() any {
		return func() any {
			roi["versao"] = v
			return roi
		}
	}
	const semAutorizacao = "tabela-sem-autorizacao@nitrous.test"
	semConsentimento := clienteMarketing(t, c, semAutorizacao)
	token := marketing.New(h.api, nil, segredoMarketingTeste, "").LinkDescadastro(uuid.MustParse(emp), uuid.MustParse(semConsentimento), semAutorizacao)
	descadastrar := func(t *testing.T) {
		t.Helper()
		expect(t, h.anon().do("POST", "/v1/publico/descadastro/"+token+"/confirmar", map[string]any{}), 200)
	}
	push := map[string]any{"endpoint": "https://push.nitrous.test/revisao", "p256dh": p256dhValido, "auth": authValido, "rotulo": "Primeiro", "categorias": []string{}}
	ativar := func(rotulo string) func(*testing.T) {
		return func(t *testing.T) {
			t.Helper()
			push["rotulo"] = rotulo
			expect(t, c.do("PUT", "/v1/notificacoes/push/aparelho", push), 200)
		}
	}

	roda06c(t, h, emp, []linha06c{
		{nome: "criar etiqueta", entidade: "etiqueta_cliente", acao: "criada", autor: "api", quer: 1, proibido: []string{"Reservada"},
			faz: id("POST", "/v1/clientes/etiquetas", map[string]any{"nome": "Reservada"}, &etiqueta)},
		{nome: "renomear etiqueta", entidade: "etiqueta_cliente", acao: "alterada", autor: "api", quer: 1, proibido: []string{"Outra"},
			faz: chama("PUT", rotaEtiqueta, nome("Outra"), 200)},
		{nome: "salvar o mesmo nome", entidade: "etiqueta_cliente", acao: "alterada", faz: chama("PUT", rotaEtiqueta, nome("Outra"), 200)},
		{nome: "vincular ao cliente", entidade: "etiqueta_cliente_vinculo", acao: "alterada", autor: "api", quer: 1, faz: chama("PUT", rotaVinculo, vinculo, 200)},
		{nome: "vincular o mesmo conjunto", entidade: "etiqueta_cliente_vinculo", acao: "alterada", faz: chama("PUT", rotaVinculo, vinculo, 200)},
		{nome: "excluir etiqueta", entidade: "etiqueta_cliente", acao: "excluida", autor: "api", quer: 1, faz: chama("DELETE", rotaEtiqueta, nil, 0)},
		{nome: "excluir de novo", entidade: "etiqueta_cliente", acao: "excluida", faz: chama("DELETE", rotaEtiqueta, nil, 404)},
		{nome: "criar campanha de ROI", entidade: "campanha", acao: "criada", autor: "api", quer: 1, proibido: []string{"reservada", "Panflet", "150"},
			faz: id("POST", "/v1/marketing/campanhas-roi", roi, &campanha)},
		{nome: "alterar campanha de ROI", entidade: "campanha", acao: "alterada", autor: "api", quer: 1, proibido: []string{"reservada", "Panflet", "150"},
			faz: chama("PUT", rotaROI, func() any { roi["observacoes"] = "outra observação reservada"; return versaoROI(1)() }, 200)},
		{nome: "versão antiga", entidade: "campanha", acao: "alterada", faz: chama("PUT", rotaROI, versaoROI(1), 409)},
		{nome: "salvar a mesma campanha de ROI", entidade: "campanha", acao: "alterada", faz: chama("PUT", rotaROI, versaoROI(2), 200)},
		{nome: "descadastro de quem já estava sem autorização", entidade: "mk_bloqueio", acao: "descadastrado", autor: "sistema", quer: 1, proibido: []string{semAutorizacao}, faz: descadastrar},
		{nome: "descadastro repetido", entidade: "mk_bloqueio", acao: "descadastrado", faz: descadastrar},
		{nome: "ativar aparelho", entidade: "push_aparelho", acao: "ativado", autor: "api", quer: 1, faz: ativar("Primeiro")},
		{nome: "regravar igual", entidade: "push_aparelho", acao: "alterado", faz: ativar("Primeiro")},
		{nome: "mudar o aparelho", entidade: "push_aparelho", acao: "alterado", autor: "api", quer: 1, proibido: []string{"Segundo"}, faz: ativar("Segundo")},
		{nome: "e-mail de teste com configuração inválida", entidade: "email_config", acao: "testado", faz: pede(c, 422, "POST", "/v1/config/emails/testar", map[string]any{"modo": "proprio"})},
		{nome: "e-mail de teste", entidade: "email_config", acao: "testado", autor: "api", quer: 1, proibido: []string{"@"},
			faz: pede(c, 200, "POST", "/v1/config/emails/testar", map[string]any{"modo": "sistema"})},
	})

	// o canal recusa a renovação: a conta pede reconexão uma vez
	canal := novoCenarioCanais(t, h, "Tabela Reconexao")
	canal.mundo.VidaDoToken(2 * time.Minute)
	conta := canal.conectar(t, "V1", "PJ")
	canal.mundo.RevogarTokens()
	renovar := func(t *testing.T) {
		t.Helper()
		if _, err := h.app.Canais.Credencial(context.Background(), canal.tenant, conta); err == nil {
			t.Fatal("o canal revogou o acesso")
		}
	}
	roda06c(t, h, canal.tenant.String(), []linha06c{
		{nome: "renovação recusada", entidade: "canal_conta", acao: "reconexao_necessaria", autor: "sistema", quer: 1, faz: renovar},
		{nome: "conta já pede reconexão", entidade: "canal_conta", acao: "reconexao_necessaria", faz: renovar},
	})
}
