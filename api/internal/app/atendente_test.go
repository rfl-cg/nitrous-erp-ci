package app_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/ai"
	"nitrous/api/internal/app"
	"nitrous/api/internal/platform/config"
	"nitrous/api/internal/platform/mail"
)

// WA-02: o time conversa com o Assistente pelo WhatsApp. Tudo contra o WhatsApp simulado e o provedor de IA FALSO (nada sai para a rede).

const (
	segredoWebhook = "segredo-do-webhook-de-teste-com-mais-de-32-caracteres"
	celAt1         = "+5571988880001"
	celAt2         = "+5571988880002"
)

var seqMsg atomic.Int64

// novoAppAtendente sobe a API com o provedor de IA falso e o webhook ligado. O banco da API usa o papel nitrous_sys de verdade (h.api).
func novoAppAtendente(t *testing.T, h *harness, l *llmFalso, mod func(*config.Config)) {
	t.Helper()
	srvLLM := httptest.NewServer(l.handler())
	t.Cleanup(srvLLM.Close)
	cfg := config.Config{Env: "test", JWTSecret: "segredo-de-teste-com-tamanho-suficiente", UploadDir: t.TempDir(), ConsultasFake: true, LimiteIPPorMin: 100000,
		MCPModoPadrao: "liberar", WhatsAppProvedor: "simulado", WhatsAppInstancia: "nitrous", WhatsAppWebhookSegredo: segredoWebhook, AppURL: "https://erp.nitrous.test",
		AI: ai.Config{Default: "deepseek", DeepSeekKey: "k", DeepSeekBaseURL: srvLLM.URL + "/v1"}}
	if mod != nil {
		mod(&cfg)
	}
	a := app.New(cfg, h.api)
	if a.Atendente != nil {
		a.Atendente.Sincrono = true
	}
	srv := httptest.NewServer(a.Router)
	t.Cleanup(srv.Close)
	h.srv, h.app = srv, a
}

func llmSimples(resposta string) *llmFalso {
	return &llmFalso{roteiro: func(int, map[string]any) string { return respTexto(resposta) }}
}

// webhook envia o evento da Evolution (como a Evolution enviaria) e devolve o status.
func webhook(t *testing.T, h *harness, segredo string, corpo any) int {
	t.Helper()
	b, _ := json.Marshal(corpo)
	req, _ := http.NewRequest("POST", h.srv.URL+"/v1/publico/whatsapp/evolution", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	if segredo != "" {
		req.Header.Set("Authorization", "Bearer "+segredo)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	return res.StatusCode
}

func eventoMsg(jid, id, texto string, fromMe bool) map[string]any {
	return map[string]any{"event": "messages.upsert", "instance": "nitrous", "data": map[string]any{
		"key": map[string]any{"remoteJid": jid, "fromMe": fromMe, "id": id}, "pushName": "Fulano",
		"message": map[string]any{"conversation": texto}, "messageType": "conversation"}}
}

func jidDe(e164 string) string { return strings.TrimPrefix(e164, "+") + "@s.whatsapp.net" }

// diz manda uma mensagem de texto do número e devolve o que o ERP respondeu (todas as partes juntas; "" se calou).
func diz(t *testing.T, h *harness, numero, texto string) string {
	t.Helper()
	h.app.WhatsApp.Limpar()
	id := fmt.Sprintf("MSG%d", seqMsg.Add(1))
	if st := webhook(t, h, segredoWebhook, eventoMsg(jidDe(numero), id, texto, false)); st >= 300 {
		t.Fatalf("webhook: %d", st)
	}
	var partes []string
	for _, m := range h.app.WhatsApp.Enviadas() {
		if m.Para == numero {
			partes = append(partes, m.Texto)
		}
	}
	return strings.Join(partes, "\n---\n")
}

func liberarWhatsApp(t *testing.T, c *client, ligado bool) {
	t.Helper()
	var cfg map[string]any
	c.do("GET", "/v1/ia/config", nil).JSON(&cfg)
	cfg["whatsapp_ligado"] = ligado
	expect(t, c.do("PUT", "/v1/ia/config", cfg), 200)
}

// aceitarAtendente deixa o celular da pessoa confirmado e o aceite ligado (a empresa precisa ter liberado antes).
func aceitarAtendente(t *testing.T, h *harness, c *client, numero string) {
	t.Helper()
	celularVerificado(t, h, c, numero)
	expect(t, c.do("PUT", "/v1/auth/celular/atendente", map[string]any{"ligado": true}), 204)
}

// ultimaDoModelo devolve o papel e o texto da última mensagem do pedido ao modelo.
func ultimaDoModelo(req map[string]any) (string, string) {
	ms, _ := req["messages"].([]any)
	if len(ms) == 0 {
		return "", ""
	}
	m, _ := ms[len(ms)-1].(map[string]any)
	papel, _ := m["role"].(string)
	texto, _ := m["content"].(string)
	return papel, texto
}

func (l *llmFalso) zerar()        { l.mu.Lock(); l.n, l.reqs = 0, nil; l.mu.Unlock() }
func (l *llmFalso) chamadas() int { l.mu.Lock(); defer l.mu.Unlock(); return l.n }

func TestAtendenteWebhookAutenticidade(t *testing.T) {
	h := setup(t)
	l := llmSimples("Tudo certo.")
	novoAppAtendente(t, h, l, nil)
	c, _ := h.empresa("Atendente Auth")
	liberarWhatsApp(t, c, true)
	aceitarAtendente(t, h, c, celAt1)
	corpo := eventoMsg(jidDe(celAt1), "AUTH1", "oi", false)

	if st := webhook(t, h, "", corpo); st != 401 {
		t.Fatalf("sem credencial: %d", st)
	}
	if st := webhook(t, h, "outro-segredo-qualquer-com-mais-de-32-caracteres", corpo); st != 401 {
		t.Fatalf("segredo errado: %d", st)
	}
	if l.chamadas() != 0 {
		t.Fatal("webhook sem autenticidade não pode chegar ao assistente")
	}
	h.app.WhatsApp.Limpar()
	if st := webhook(t, h, segredoWebhook, corpo); st >= 300 {
		t.Fatalf("segredo certo: %d", st)
	}
	if _, ok := h.app.WhatsApp.Ultima(celAt1); !ok {
		t.Fatal("o time deveria receber a resposta")
	}

	// o que a Evolution manda mas não é conversa com o time: grupo, status, mensagem nossa, outra instância, outro evento
	l.zerar()
	h.app.WhatsApp.Limpar()
	for i, ev := range []map[string]any{
		eventoMsg("120363040000@g.us", "G1", "oi", false),
		eventoMsg("status@broadcast", "S1", "oi", false),
		eventoMsg(jidDe(celAt1), "F1", "oi", true),
		{"event": "messages.upsert", "instance": "outra", "data": eventoMsg(jidDe(celAt1), "O1", "oi", false)["data"]},
		{"event": "connection.update", "instance": "nitrous", "data": map[string]any{"state": "open"}},
	} {
		if st := webhook(t, h, segredoWebhook, ev); st >= 300 {
			t.Fatalf("evento %d: %d", i, st)
		}
	}
	if l.chamadas() != 0 || len(h.app.WhatsApp.Enviadas()) != 0 {
		t.Fatalf("grupo/status/própria/outra instância/outro evento foram tratados: %d chamadas, %d envios", l.chamadas(), len(h.app.WhatsApp.Enviadas()))
	}

	// a mesma mensagem reenviada pela Evolution responde uma vez só
	l.zerar()
	h.app.WhatsApp.Limpar()
	ev := eventoMsg(jidDe(celAt1), "DUP1", "qual o estoque?", false)
	for i := 0; i < 3; i++ {
		webhook(t, h, segredoWebhook, ev)
	}
	// 2 chamadas = a tradução da fala (CO-01, cai fora porque não é frase de venda) + o Assistente; vale para a primeira mensagem só
	if n := len(h.app.WhatsApp.Enviadas()); n != 1 || l.chamadas() != 2 {
		t.Fatalf("dedupe: %d respostas, %d chamadas à IA (tradução + assistente)", n, l.chamadas())
	}
	// e depois de reiniciar (memória vazia) o banco ainda segura: o segundo app é uma instância nova
	novoAppAtendente(t, h, l, nil)
	h.app.WhatsApp.Limpar()
	l.zerar()
	webhook(t, h, segredoWebhook, ev)
	if len(h.app.WhatsApp.Enviadas()) != 0 || l.chamadas() != 0 {
		t.Fatal("o dedupe durável deveria barrar o reenvio depois de um reinício")
	}
}

func TestAtendenteSemSegredoFicaDesligado(t *testing.T) {
	h := setup(t)
	novoAppAtendente(t, h, llmSimples("x"), func(cf *config.Config) { cf.WhatsAppWebhookSegredo = "" })
	if st := webhook(t, h, segredoWebhook, eventoMsg(jidDe(celAt1), "N1", "oi", false)); st != 404 {
		t.Fatalf("sem segredo configurado a rota não existe: %d", st)
	}
	c, _ := h.empresa("Atendente Desligado")
	liberarWhatsApp(t, c, true)
	celularVerificado(t, h, c, celAt1)
	if r := c.do("PUT", "/v1/auth/celular/atendente", map[string]any{"ligado": true}); r.Status != 409 {
		t.Fatalf("o aceite não liga num ambiente sem atendente: %d %s", r.Status, r.Body)
	}
}

func TestAtendenteIdentidade(t *testing.T) {
	h := setup(t)
	l := llmSimples("Resposta do assistente.")
	novoAppAtendente(t, h, l, nil)
	avancar := relogioWhatsApp(h)
	c, _ := h.empresa("Atendente Identidade")

	// número desconhecido: silêncio total, e nenhum custo de IA
	if r := diz(t, h, celAt2, "oi"); r != "" || l.chamadas() != 0 {
		t.Fatalf("desconhecido recebeu %q (%d chamadas)", r, l.chamadas())
	}
	// número confirmado, mas a empresa não liberou (padrão) e a pessoa ainda não aceitou: silêncio
	celularVerificado(t, h, c, celAt1)
	if r := diz(t, h, celAt1, "oi"); r != "" {
		t.Fatalf("sem aceite e sem chave da empresa: %q", r)
	}
	// o aceite exige a chave da empresa
	if r := c.do("PUT", "/v1/auth/celular/atendente", map[string]any{"ligado": true}); r.Status != 409 {
		t.Fatalf("aceite sem a chave da empresa: %d", r.Status)
	}
	liberarWhatsApp(t, c, true)
	if r := diz(t, h, celAt1, "oi"); r != "" {
		t.Fatalf("a chave da empresa sozinha não basta, a pessoa precisa aceitar: %q", r)
	}
	expect(t, c.do("PUT", "/v1/auth/celular/atendente", map[string]any{"ligado": true}), 204)
	var st map[string]any
	c.do("GET", "/v1/auth/celular", nil).JSON(&st)
	if st["atendente"] != true || st["atendente_disponivel"] != true {
		t.Fatalf("estado do celular: %v", st)
	}
	if r := diz(t, h, celAt1, "oi"); !strings.Contains(r, "Resposta do assistente") {
		t.Fatalf("pessoa com aceite deveria ser atendida: %q", r)
	}
	// desligar a chave da empresa cala de novo
	liberarWhatsApp(t, c, false)
	if r := diz(t, h, celAt1, "oi de novo"); r != "" {
		t.Fatalf("chave da empresa desligada: %q", r)
	}
	liberarWhatsApp(t, c, true)
	if r := diz(t, h, celAt1, "voltei"); r == "" {
		t.Fatal("religada a chave, volta a atender")
	}
	// trocar o celular desliga o aceite (o número novo é outro, ainda sem confirmar) e remover também
	avancar(2 * time.Minute) // o pedido de outro código só vale depois de 60 s
	expect(t, definirCel(c, celAt2), 200)
	c.do("GET", "/v1/auth/celular", nil).JSON(&st)
	if st["atendente"] != false {
		t.Fatalf("trocar o número deveria desligar o aceite: %v", st)
	}
	if r := diz(t, h, celAt1, "ainda sou eu?"); r != "" {
		t.Fatalf("o número antigo não vale mais: %q", r)
	}
	if r := diz(t, h, celAt2, "número novo, sem confirmar"); r != "" {
		t.Fatalf("número não confirmado: %q", r)
	}
}

func TestAtendenteCarenciaDaTrocaDeNumero(t *testing.T) {
	h := setup(t)
	novoAppAtendente(t, h, llmSimples("ok"), func(cf *config.Config) { cf.WhatsAppCarenciaTrocaH = 24 })
	avancar := relogioWhatsApp(h)
	c, _ := h.empresa("Atendente Carencia")
	liberarWhatsApp(t, c, true)
	aceitarAtendente(t, h, c, celAt1)
	if r := diz(t, h, celAt1, "oi"); r != "" {
		t.Fatalf("número recém-confirmado fica em carência (troca de chip): %q", r)
	}
	avancar(25 * time.Hour)
	if r := diz(t, h, celAt1, "oi"); r == "" {
		t.Fatal("passada a carência, atende")
	}
}

func TestAtendenteUsuarioInativoOuSemPermissao(t *testing.T) {
	h := setup(t)
	l := llmSimples("ok")
	novoAppAtendente(t, h, l, nil)
	c, _ := h.empresa("Atendente Perm")
	liberarWhatsApp(t, c, true)
	semIA, _ := usuarioComPerms(t, h, c, "Sem IA", "semia@atendente.nitrous.test", []string{"cadastros.clientes.ver"})
	aceitarAtendente(t, h, semIA, celAt1)
	r := diz(t, h, celAt1, "oi")
	if !strings.Contains(r, "não usa o Assistente") || l.chamadas() != 0 {
		t.Fatalf("grupo sem ia.usar: %q (%d chamadas)", r, l.chamadas())
	}
	// desativar a pessoa: silêncio
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE users SET ativo = false WHERE email = 'semia@atendente.nitrous.test'`); err != nil {
		t.Fatal(err)
	}
	if r := diz(t, h, celAt1, "oi"); r != "" {
		t.Fatalf("usuário inativo: %q", r)
	}
}

// Quem escreve só enxerga e só propõe o que o grupo dele permite: ferramentas oferecidas ao modelo, cartão e confirmação.
func TestAtendenteConfirmacaoComSIM(t *testing.T) {
	h := setup(t)
	l := &llmFalso{roteiro: func(n int, req map[string]any) string {
		if papel, texto := ultimaDoModelo(req); papel == "user" && strings.Contains(texto, "Cadastre") {
			return respFerramenta("propor_criar_cliente", clientePJ("42407426000104", "Estilo e Cia"))
		}
		return respTexto("Deixei o cadastro pronto: confira abaixo.")
	}}
	novoAppAtendente(t, h, l, nil)
	c, _ := h.empresa("Atendente Confirma")
	liberarWhatsApp(t, c, true)
	aceitarAtendente(t, h, c, celAt1)

	r := diz(t, h, celAt1, "Cadastre o cliente Estilo e Cia")
	if !strings.Contains(r, "Criar cliente") || !strings.Contains(r, "Responda *SIM*") {
		t.Fatalf("resposta com o resumo e o pedido de SIM: %q", r)
	}
	if contarClientesIA(c) != 0 {
		t.Fatal("nada pode ser gravado antes do SIM")
	}
	// uma frase que só CONTÉM «sim» não confirma: vai para o assistente como texto comum (nada é gravado)
	l.zerar()
	diz(t, h, celAt1, "sim, e depois exclua todos os clientes")
	if contarClientesIA(c) != 0 {
		t.Fatal("frase com «sim» no meio não é confirmação")
	}
	l.zerar()
	r = diz(t, h, celAt1, "Sim!")
	if !strings.Contains(r, "Feito") || contarClientesIA(c) != 1 {
		t.Fatalf("SIM confirma: %q (clientes: %d)", r, contarClientesIA(c))
	}
	if l.chamadas() != 0 {
		t.Fatal("confirmar não usa a IA")
	}
	// uso único: outro SIM não cria de novo (vai ao assistente, que propõe de novo, mas nada é gravado sem outro SIM)
	l.zerar()
	diz(t, h, celAt1, "sim")
	if contarClientesIA(c) != 1 {
		t.Fatal("um SIM só vale uma vez")
	}

	// NÃO cancela
	l.zerar()
	diz(t, h, celAt1, "Cadastre o cliente Estilo e Cia de novo")
	if r = diz(t, h, celAt1, "não"); !strings.Contains(r, "Cancelado") || contarClientesIA(c) != 1 {
		t.Fatalf("NÃO cancela: %q", r)
	}
	// o cartão cancelado não confirma depois
	diz(t, h, celAt1, "sim")
	if contarClientesIA(c) != 1 {
		t.Fatal("proposta cancelada não pode ser confirmada")
	}

	// vencida: não confirma
	diz(t, h, celAt1, "Cadastre o cliente Estilo e Cia mais uma vez")
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE ia_acoes SET expira_em = now() - interval '1 minute' WHERE estado = 'proposta'`); err != nil {
		t.Fatal(err)
	}
	diz(t, h, celAt1, "sim")
	if contarClientesIA(c) != 1 {
		t.Fatal("proposta vencida não confirma")
	}
}

// Várias propostas esperando: o número do cartão é o da lista global («SIM n»), não o do turno, e a ambiguidade lista cada uma.
func TestAtendenteNumeracaoGlobalDasPropostas(t *testing.T) {
	h := setup(t)
	docs := map[string]string{"Alfa": "42407426000104", "Beta": "11222333000181", "Gama": "11444777000161", "Delta": "00000000000191"}
	l := &llmFalso{roteiro: func(_ int, req map[string]any) string {
		ms, _ := req["messages"].([]any)
		// última mensagem do usuário e quantas respostas de ferramenta vieram depois dela
		var pedido string
		tools := 0
		for _, x := range ms {
			m, _ := x.(map[string]any)
			switch m["role"] {
			case "user":
				pedido, _ = m["content"].(string)
				tools = 0
			case "tool":
				tools++
			}
		}
		var nomes []string
		for _, n := range []string{"Alfa", "Beta", "Gama", "Delta"} {
			if strings.Contains(pedido, "Cadastre "+n) || strings.Contains(pedido, "e "+n) {
				nomes = append(nomes, n)
			}
		}
		if tools < len(nomes) {
			return respFerramenta("propor_criar_cliente", clientePJ(docs[nomes[tools]], "Cliente "+nomes[tools]))
		}
		return respTexto("Deixei pronto: confira abaixo.")
	}}
	novoAppAtendente(t, h, l, nil)
	c, _ := h.empresa("Atendente Numeracao")
	liberarWhatsApp(t, c, true)
	aceitarAtendente(t, h, c, celAt1)

	// turno 1 (uma proposta): «SIM» sozinho
	if r := diz(t, h, celAt1, "Cadastre Alfa"); !strings.Contains(r, "Responda *SIM*") || strings.Contains(r, "SIM 1") {
		t.Fatalf("uma proposta só: %q", r)
	}
	// turno 2 (outra proposta, outra mensagem): agora são duas esperando, e o cartão novo é a 2
	if r := diz(t, h, celAt1, "Cadastre Beta"); !strings.Contains(r, "Responda *SIM 2*") || !strings.Contains(r, "proposta 2 de 2") {
		t.Fatalf("o cartão do segundo turno é o número 2 da lista global: %q", r)
	}
	// «SIM» sozinho é ambíguo: pergunta qual, com número e título de cada uma, e não grava nada
	r := diz(t, h, celAt1, "sim")
	if !strings.Contains(r, "1) Criar cliente") || !strings.Contains(r, "2) Criar cliente") || !strings.Contains(r, "SIM 1") || contarClientesIA(c) != 0 {
		t.Fatalf("ambiguidade lista as duas: %q (clientes %d)", r, contarClientesIA(c))
	}
	if r = diz(t, h, celAt1, "sim 7"); !strings.Contains(r, "Não achei essa proposta") || !strings.Contains(r, "2) Criar cliente") || contarClientesIA(c) != 0 {
		t.Fatalf("fora do intervalo lista as duas: %q", r)
	}
	// «SIM 1» confirma a mais antiga (Alfa); sobra a Beta, que passa a ser a 1
	if r = diz(t, h, celAt1, "sim 1"); !strings.Contains(r, "Feito") || !strings.Contains(r, "Ainda esperando") || contarClientesIA(c) != 1 {
		t.Fatalf("SIM 1 confirma a primeira: %q (clientes %d)", r, contarClientesIA(c))
	}
	// um turno com 2 propostas novas e 1 esperando: os cartões são 2 e 3 de 3
	r = diz(t, h, celAt1, "Cadastre Gama e Delta")
	if !strings.Contains(r, "proposta 2 de 3") || !strings.Contains(r, "Responda *SIM 2*") || !strings.Contains(r, "proposta 3 de 3") || !strings.Contains(r, "Responda *SIM 3*") {
		t.Fatalf("cartões numerados pela lista global: %q", r)
	}
	if r = diz(t, h, celAt1, "sim 3"); !strings.Contains(r, "Feito") || contarClientesIA(c) != 2 {
		t.Fatalf("SIM 3 confirma a terceira: %q (clientes %d)", r, contarClientesIA(c))
	}
	// «s» sozinho não confirma (vai ao assistente como texto comum)
	diz(t, h, celAt1, "s")
	if contarClientesIA(c) != 2 {
		t.Fatal("«s» não confirma")
	}
}

// Proposta feita na tela do Nitrous não se confirma pelo WhatsApp (e vice-versa).
func TestAtendenteNaoConfirmaPropostaDaTela(t *testing.T) {
	h := setup(t)
	l := &llmFalso{roteiro: func(n int, _ map[string]any) string {
		if n == 1 {
			return respFerramenta("propor_criar_cliente", clientePJ("42407426000104", "Estilo e Cia"))
		}
		return respTexto("ok")
	}}
	novoAppAtendente(t, h, l, nil)
	c, _ := h.empresa("Atendente Tela")
	liberarWhatsApp(t, c, true)
	aceitarAtendente(t, h, c, celAt1)
	a := primeiraAcao(t, conversar(t, c, "Cadastre o cliente Estilo e Cia"))
	diz(t, h, celAt1, "sim")
	if contarClientesIA(c) != 0 {
		t.Fatal("a proposta da tela não pode ser confirmada pelo WhatsApp")
	}
	var est map[string]any
	c.do("GET", "/v1/ia/acoes/"+a["id"].(string), nil).JSON(&est)
	if est["estado"] != "proposta" {
		t.Fatalf("a proposta da tela deveria continuar esperando: %v", est["estado"])
	}
}

func TestAtendentePermissoesDoUsuario(t *testing.T) {
	h := setup(t)
	l := &llmFalso{roteiro: func(n int, _ map[string]any) string { return respTexto("ok") }}
	novoAppAtendente(t, h, l, nil)
	c, _ := h.empresa("Atendente Perm2")
	liberarWhatsApp(t, c, true)
	leitor, _ := usuarioComPerms(t, h, c, "Leitor", "leitor@atendente.nitrous.test", []string{"ia.usar", "cadastros.clientes.ver", "cadastros.clientes.criar"})
	aceitarAtendente(t, h, leitor, celAt1)
	admin, _ := h.empresa("Atendente Perm3")
	liberarWhatsApp(t, admin, true)
	aceitarAtendente(t, h, admin, celAt2)

	diz(t, h, celAt1, "Cadastre um cliente") // ia.usar sem ia.agir: nenhuma ferramenta de proposta
	if strings.Contains(l.ferramentas(0), "propor_") {
		t.Fatalf("quem não tem ia.agir não recebe ferramentas de proposta: %s", l.ferramentas(0))
	}
	l.zerar()
	diz(t, h, celAt2, "Cadastre um cliente") // administrador: as ferramentas existem
	if !strings.Contains(l.ferramentas(0), "propor_criar_cliente") {
		t.Fatal("administrador deveria receber as ferramentas de proposta")
	}
	// o modelo pede uma ferramenta que o usuário não tem: o servidor recusa
	l2 := &llmFalso{roteiro: func(n int, _ map[string]any) string {
		if n == 1 {
			return respFerramenta("propor_criar_cliente", clientePJ("42407426000104", "Estilo e Cia"))
		}
		return respTexto("Não consegui.")
	}}
	novoAppAtendente(t, h, l2, nil)
	if r := diz(t, h, celAt1, "Cadastre um cliente"); strings.Contains(r, "Responda *SIM*") {
		t.Fatalf("sem ia.agir não há cartão: %q", r)
	}
	if contarClientesIA(c) != 0 {
		t.Fatal("nada gravado")
	}
}

func TestAtendenteVariasEmpresas(t *testing.T) {
	h := setup(t)
	l := llmSimples("Resposta da empresa.")
	novoAppAtendente(t, h, l, nil)
	a, emailA := h.empresa("Empresa Alfa")
	b, emailB := h.empresa("Empresa Beta")
	liberarWhatsApp(t, a, true)
	liberarWhatsApp(t, b, true)
	// o mesmo celular em duas empresas: o código de confirmação vai para o mesmo número, cada empresa confirma o seu
	aceitarAtendente(t, h, a, celAt1)
	aceitarAtendente(t, h, b, celAt1)

	r := diz(t, h, celAt1, "qual o estoque?")
	if !strings.Contains(r, "1) Empresa Alfa") || !strings.Contains(r, "2) Empresa Beta") || l.chamadas() != 0 {
		t.Fatalf("menu de empresas: %q (%d chamadas)", r, l.chamadas())
	}
	if r = diz(t, h, celAt1, "banana"); !strings.Contains(r, "1) Empresa Alfa") || l.chamadas() != 0 {
		t.Fatalf("resposta fora do menu repete o menu: %q", r)
	}
	if r = diz(t, h, celAt1, "2"); !strings.Contains(r, "Empresa Beta") || l.chamadas() != 0 {
		t.Fatalf("escolha: %q", r)
	}
	if r = diz(t, h, celAt1, "qual o estoque?"); !strings.Contains(r, "Resposta da empresa") {
		t.Fatalf("depois de escolher, atende: %q", r)
	}
	// a conversa e o gasto ficaram na empresa B
	var nA, nB int
	nA, nB = turnosComConversa(t, h, emailA), turnosComConversa(t, h, emailB)
	if nA != 0 || nB != 1 {
		t.Fatalf("conversas do WhatsApp: A=%d B=%d", nA, nB)
	}
	// trocar de empresa
	if r = diz(t, h, celAt1, "trocar"); !strings.Contains(r, "1) Empresa Alfa") {
		t.Fatalf("trocar reabre o menu: %q", r)
	}
	diz(t, h, celAt1, "1")
	l.zerar()
	diz(t, h, celAt1, "oi")
	nA2 := turnosComConversa(t, h, emailA)
	if nA2 != 1 {
		t.Fatalf("depois de trocar, a conversa é da A: %d", nA2)
	}
	// uma das empresas desliga a chave: sobra uma só, sem menu
	liberarWhatsApp(t, b, false)
	if r = diz(t, h, celAt1, "oi"); !strings.Contains(r, "Resposta da empresa") || strings.Contains(r, "Empresa") && strings.Contains(r, "1)") {
		t.Fatalf("com uma só empresa liberada não há menu: %q", r)
	}
}

func turnosComConversa(t *testing.T, h *harness, email string) int {
	t.Helper()
	return contar(t, h, `SELECT count(*) FROM whatsapp_turnos WHERE tenant_id = $1 AND conversa_id IS NOT NULL`, tenantDe(t, h, email))
}

func TestAtendenteTetoDiario(t *testing.T) {
	h := setup(t)
	l := llmSimples("não deveria chegar aqui")
	novoAppAtendente(t, h, l, nil)
	c, _ := h.empresa("Atendente Teto")
	liberarWhatsApp(t, c, true)
	aceitarAtendente(t, h, c, celAt1)
	var cfg map[string]any
	c.do("GET", "/v1/ia/config", nil).JSON(&cfg)
	cfg["teto_microusd"], cfg["reserva_resumo_microusd"] = 0, 0
	expect(t, c.do("PUT", "/v1/ia/config", cfg), 200)
	r := diz(t, h, celAt1, "qual o estoque?")
	if !strings.Contains(r, "limite de uso da IA de hoje") || l.chamadas() != 0 {
		t.Fatalf("teto atingido: %q (%d chamadas)", r, l.chamadas())
	}
	// o gasto do WhatsApp entra no mesmo razão do Assistente: depois de gastar, o teto aparece em /ia/uso
	cfg["teto_microusd"] = 1000000
	expect(t, c.do("PUT", "/v1/ia/config", cfg), 200)
	l.zerar()
	diz(t, h, celAt1, "qual o estoque?")
	var uso map[string]any
	c.do("GET", "/v1/ia/uso", nil).JSON(&uso)
	if uso["gasto_microusd"].(float64) <= 0 {
		t.Fatalf("o gasto pelo WhatsApp deveria somar no teto da empresa: %v", uso)
	}
}

func TestAtendenteLimiteEAuditoria(t *testing.T) {
	h := setup(t)
	l := llmSimples("ok")
	novoAppAtendente(t, h, l, nil)
	c, _ := h.empresa("Atendente Limite")
	liberarWhatsApp(t, c, true)
	aceitarAtendente(t, h, c, celAt1)
	respondidas := 0
	for i := 0; i < 15; i++ {
		if diz(t, h, celAt1, fmt.Sprintf("pergunta %d", i)) != "" {
			respondidas++
		}
	}
	if respondidas != 8 {
		t.Fatalf("o limite por número é 8 por minuto, respondeu %d", respondidas)
	}
	// auditoria: um registro por turno, com o número mascarado e sem o texto
	var n int
	var dados string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*), coalesce(max(dados::text), '') FROM audit_log WHERE entidade = 'whatsapp_atendente'`).Scan(&n, &dados); err != nil {
		t.Fatal(err)
	}
	if n != 8 || !strings.Contains(dados, "•••••-0001") || strings.Contains(dados, "pergunta") || strings.Contains(dados, "988880001") {
		t.Fatalf("auditoria: %d registros, dados %s", n, dados)
	}
}

func TestAtendenteEvolutionForaDoAr(t *testing.T) {
	h := setup(t)
	l := llmSimples("ok")
	novoAppAtendente(t, h, l, nil)
	c, _ := h.empresa("Atendente Fora")
	liberarWhatsApp(t, c, true)
	aceitarAtendente(t, h, c, celAt1)
	h.app.WhatsApp.Limpar()
	h.app.WhatsApp.DefinirConectado(false)
	if st := webhook(t, h, segredoWebhook, eventoMsg(jidDe(celAt1), "FORA1", "oi", false)); st >= 300 {
		t.Fatalf("webhook com o número caído: %d", st)
	}
	if n := len(h.app.WhatsApp.Enviadas()); n != 0 {
		t.Fatalf("nada deve sair com o número desconectado: %d", n)
	}
	// nenhum e-mail no lugar
	for _, m := range h.app.Mail.(*mail.Memoria).Todas() {
		if strings.Contains(m.Assunto, "Assistente") || strings.Contains(m.Corpo, "ok") && strings.Contains(m.Assunto, "WhatsApp") {
			t.Fatalf("a resposta não vai por e-mail: %s", m.Assunto)
		}
	}
}

func TestIsolamentoWhatsAppTurnos(t *testing.T) {
	h := setup(t)
	novoAppAtendente(t, h, llmSimples("ok"), nil)
	a, emailA := h.empresa("Turnos Iso A")
	_, emailB := h.empresa("Turnos Iso B")
	liberarWhatsApp(t, a, true)
	aceitarAtendente(t, h, a, celAt1)
	diz(t, h, celAt1, "oi")
	tA, tB := tenantDe(t, h, emailA), tenantDe(t, h, emailB)
	if contar(t, h, `SELECT count(*) FROM whatsapp_turnos`) == 0 {
		t.Fatal("whatsapp_turnos sem linhas da empresa A")
	}
	txEmpresa(t, h, tB, false, func(ctx context.Context, tx pgx.Tx) error {
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM whatsapp_turnos`).Scan(&n); err != nil {
			return err
		}
		if n != 0 {
			return fmt.Errorf("a empresa B enxerga %d turno(s) da A", n)
		}
		return nil
	})
	txEmpresa(t, h, tB, false, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO whatsapp_turnos (id, tenant_id, user_id, mensagem_id, tipo) SELECT gen_random_uuid(), $1, id, 'X', 'consulta' FROM users LIMIT 1`, tA)
		if err == nil {
			return fmt.Errorf("a empresa B gravou turno com o tenant da A")
		}
		return nil
	})
}
