package app_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/platform/config"
	"nitrous/api/internal/platform/mensageria"
	"nitrous/api/internal/platform/whatsapp"
)

// CH: canais de mensagem sobre a base V-04. Provedor simulado (Fake): nada sai para cliente de verdade.

const segredoCH = "segredo-do-webhook-com-mais-de-32-caracteres-ch"

func setupCH(t *testing.T) (*harness, string) {
	t.Helper()
	dir := t.TempDir()
	h := setupCfg(t, func(c *config.Config) { c.UploadDir = dir; c.WhatsAppWebhookSegredo = segredoCH })
	return h, dir
}

func instanciaDe(t *testing.T, h *harness, tenant uuid.UUID) string {
	t.Helper()
	var inst string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT coalesce(instancia, '') FROM msg_canais WHERE tenant_id = $1 AND tipo = 'whatsapp'`, tenant).Scan(&inst); err != nil || inst == "" {
		t.Fatalf("instância do canal: %q %v", inst, err)
	}
	return inst
}

// webhookCH chama o webhook como a Evolution: Bearer compartilhado e a assinatura da instância (HMAC do nome dela com o segredo).
func webhookCH(t *testing.T, h *harness, auth string, corpo any) resp {
	t.Helper()
	assin := ""
	if m, ok := corpo.(map[string]any); ok {
		if inst, ok := m["instance"].(string); ok {
			assin = whatsapp.AssinaturaInstancia(segredoCH, inst)
		}
	}
	return webhookCHAssinado(t, h, auth, assin, corpo)
}

func webhookCHAssinado(t *testing.T, h *harness, auth, assin string, corpo any) resp {
	t.Helper()
	b, _ := json.Marshal(corpo)
	req, _ := http.NewRequest("POST", h.srv.URL+"/v1/publico/whatsapp/evolution", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	if assin != "" {
		req.Header.Set(whatsapp.CabecalhoAssinatura, assin)
	}
	return (&client{h: h}).send(req)
}

func entradaWA(inst, id, numero, texto string) map[string]any {
	return map[string]any{"event": "messages.upsert", "instance": inst, "data": map[string]any{
		"key": map[string]any{"remoteJid": numero + "@s.whatsapp.net", "fromMe": false, "id": id}, "pushName": "Cliente do WhatsApp",
		"message": map[string]any{"conversation": texto}, "messageTimestamp": time.Now().Unix()}}
}

func conversasDe(t *testing.T, c *client, query string) mensageria.PaginaConversasContato {
	t.Helper()
	var pg mensageria.PaginaConversasContato
	r := c.do("GET", "/v1/conversas"+query, nil)
	expect(t, r, 200)
	r.JSON(&pg)
	return pg
}

func TestCHModelos(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("CH Modelos")
	var ms []mensageria.Modelo
	r := c.do("GET", "/v1/canais-mensagem/modelos", nil)
	expect(t, r, 200)
	r.JSON(&ms)
	if len(ms) != 4 || ms[0].Editado || !strings.Contains(ms[0].Previa, "responda SAIR") {
		t.Fatalf("modelos padrão: %+v", ms)
	}
	expect(t, c.do("PUT", "/v1/canais-mensagem/modelos/pedido", map[string]any{"texto": "Oi {cliente}, veja {fantasma}"}), 422)
	r = c.do("PUT", "/v1/canais-mensagem/modelos/cobranca", map[string]any{"texto": "Oi {cliente}, a conta {numero} de {valor} vence em {vencimento}."})
	expect(t, r, 200)
	if r.M()["editado"] != true || !strings.Contains(r.M()["previa"].(string), "Oi Maria, a conta 88") {
		t.Fatalf("modelo salvo: %s", r.Body)
	}
	expect(t, c.do("PUT", "/v1/canais-mensagem/modelos/cobranca", map[string]any{"texto": ""}), 200) // volta ao padrão
	r = c.do("GET", "/v1/canais-mensagem/modelos", nil)
	r.JSON(&ms)
	if ms[2].Editado {
		t.Fatal("texto vazio deveria voltar ao padrão")
	}
	// quem não tem config.canais não mexe
	u, _ := usuarioComPerms(t, h, c, "Sem Canais", "semcanais@nitrous.test", []string{"vendas.vendas.ver"})
	expect(t, u.do("PUT", "/v1/canais-mensagem/modelos/pedido", map[string]any{"texto": "x"}), 403)
	expect(t, u.do("GET", "/v1/conversas", nil), 403)
}

func TestCHCanalRegrasEEnvioRealDesligado(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("CH Regras")
	// a Evolution só existe com NITROUS_MENSAGERIA_ENVIO_REAL: sem a chave o provedor nem aparece e o canal não liga
	var canais []map[string]any
	c.do("GET", "/v1/canais-mensagem", nil).JSON(&canais)
	for _, p := range canais[0]["provedores_disponiveis"].([]any) {
		if p == "evolution" {
			t.Fatalf("a Evolution apareceu sem a chave do envio real: %v", canais[0])
		}
	}
	expect(t, c.do("PUT", "/v1/canais-mensagem/whatsapp", map[string]any{"provedor": "evolution", "ativo": true}), 409)
	expect(t, c.do("PUT", "/v1/canais-mensagem/whatsapp", map[string]any{"provedor": "fake", "ativo": true, "silencio_inicio": "25:00", "silencio_fim": "08:00"}), 422)
	r := c.do("PUT", "/v1/canais-mensagem/whatsapp", map[string]any{"provedor": "fake", "ativo": true, "silencio_inicio": "21:00", "silencio_fim": "08:00", "limite_por_dia": 50, "limite_por_contato_dia": 2, "cobranca_ativa": true})
	expect(t, r, 200)
	m := r.M()
	if m["silencio_inicio"] != "21:00" || m["silencio_fim"] != "08:00" || m["limite_por_dia"] != float64(50) || m["limite_por_contato_dia"] != float64(2) || m["cobranca_ativa"] != true || m["tem_instancia"] != true {
		t.Fatalf("regras do canal: %s", r.Body)
	}
	// omitido = mantém
	r = c.do("PUT", "/v1/canais-mensagem/whatsapp", map[string]any{"provedor": "fake", "ativo": true})
	if r.M()["silencio_inicio"] != "21:00" || r.M()["cobranca_ativa"] != true {
		t.Fatalf("regravar sem as regras deve mantê-las: %s", r.Body)
	}
	r = c.do("PUT", "/v1/canais-mensagem/whatsapp", map[string]any{"provedor": "fake", "ativo": true, "silencio_inicio": "", "silencio_fim": "", "cobranca_ativa": false})
	if r.M()["silencio_inicio"] != "" || r.M()["cobranca_ativa"] != false {
		t.Fatalf("desligar o silêncio: %s", r.Body)
	}
}

func TestCHConexaoDoNumero(t *testing.T) {
	h := setup(t)
	x := montarMsg(t, h, "CH Conexao", 0)
	var cx map[string]any
	r := x.c.do("GET", "/v1/canais-mensagem/whatsapp/conexao", nil)
	expect(t, r, 200)
	r.JSON(&cx)
	if cx["situacao"] != "desconectado" {
		t.Fatalf("estado inicial: %v", cx)
	}
	r = x.c.do("POST", "/v1/canais-mensagem/whatsapp/conectar", nil)
	expect(t, r, 200)
	if !strings.HasPrefix(r.M()["qr_imagem"].(string), "data:image/png;base64,") || r.M()["conectado"] != true {
		t.Fatalf("conectar: %s", r.Body)
	}
	r = x.c.do("POST", "/v1/canais-mensagem/whatsapp/desconectar", nil)
	expect(t, r, 200)
	if r.M()["situacao"] != "desconectado" {
		t.Fatalf("desconectar: %s", r.Body)
	}
	if contar(t, h, `SELECT count(*) FROM audit_log WHERE tenant_id = $1 AND entidade = 'canal_mensagem' AND acao IN ('conexao_pedida', 'desconectado')`, x.tenant) != 2 {
		t.Fatal("conectar e desconectar vão para a auditoria")
	}
}

func TestCHEnviarPedidoPDF(t *testing.T) {
	h, dir := setupCH(t)
	x := montarMsg(t, h, "CH Pedido PDF", 0)
	cen := montarVendas(t, x.c)
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE pessoas SET telefone = '(75) 99999-0031' WHERE id = $1`, cen.cliente); err != nil {
		t.Fatal(err)
	}
	r := x.c.do("POST", "/v1/vendas", map[string]any{"cliente_id": cen.cliente, "data": "2026-12-01", "situacao_id": cen.sitVen["Em aberto"], "itens": []map[string]any{{"item_id": cen.arroz, "quantidade": "2"}}})
	expect(t, r, 201)
	venda := r.M()["id"].(string)

	// sem consentimento: nada é enfileirado e a pessoa é avisada
	r = x.c.do("POST", "/v1/vendas/"+venda+"/enviar-whatsapp", map[string]any{"chave": "a"})
	expect(t, r, 201)
	if r.M()["bloqueada"] != true || r.M()["aviso"] == "" {
		t.Fatalf("sem opt-in deveria avisar: %s", r.Body)
	}
	if contar(t, h, `SELECT count(*) FROM msg_outbox WHERE tenant_id = $1 AND origem = 'pedido'`, x.tenant) != 0 {
		t.Fatal("sem consentimento não enfileira")
	}
	x.rodar(t)
	if len(x.fake.Enviadas()) != 0 {
		t.Fatal("saiu sem consentimento")
	}
	// o vendedor confirma que o cliente aceitou: grava o consentimento e envia o PDF
	r = x.c.do("POST", "/v1/vendas/"+venda+"/enviar-whatsapp", map[string]any{"chave": "b", "consentimento_confirmado": true})
	expect(t, r, 201)
	if r.M()["bloqueada"] != false {
		t.Fatalf("com o consentimento confirmado não retém: %s", r.Body)
	}
	// repetir a mesma chave não duplica a fila
	expect(t, x.c.do("POST", "/v1/vendas/"+venda+"/enviar-whatsapp", map[string]any{"chave": "b"}), 201)
	if contar(t, h, `SELECT count(*) FROM msg_outbox WHERE tenant_id = $1 AND origem = 'pedido'`, x.tenant) != 1 {
		t.Fatal("a mesma chave duplicou a fila")
	}
	if contar(t, h, `SELECT count(*) FROM msg_consentimentos WHERE tenant_id = $1 AND contato = '5575999990031' AND situacao = 'concedido' AND observacao LIKE 'Confirmado por%'`, x.tenant) != 1 {
		t.Fatal("o consentimento não foi registrado com quem confirmou")
	}
	x.rodar(t)
	env := x.fake.Enviadas()
	var doc *mensageria.Enviada
	for i := range env {
		if env[i].Mensagem.Tipo == mensageria.TipoDocumento {
			doc = &env[i]
		}
	}
	if doc == nil || doc.Mensagem.Destino != "5575999990031" || doc.Mensagem.ArquivoTipo != "application/pdf" || !strings.HasPrefix(doc.Mensagem.ArquivoNome, "venda-") {
		t.Fatalf("envios: %+v", env)
	}
	if !strings.Contains(doc.Mensagem.Texto, "Mercado Serra") || !strings.Contains(doc.Mensagem.Texto, "responda SAIR") {
		t.Fatalf("texto do modelo (cliente e aviso de saída): %q", doc.Mensagem.Texto)
	}
	pdf, err := os.ReadFile(filepath.Join(dir, doc.Mensagem.ArquivoRef))
	if err != nil || !bytes.HasPrefix(pdf, []byte("%PDF")) || len(pdf) < 800 {
		t.Fatalf("o PDF guardado: %v (%d bytes)", err, len(pdf))
	}
	// aparece na aba Envios do documento e na conversa do cliente
	var envios []map[string]any
	x.c.do("GET", "/v1/vendas/"+venda+"/envios", nil).JSON(&envios)
	if len(envios) == 0 || envios[0]["canal"] != "whatsapp" {
		t.Fatalf("aba Envios: %v", envios)
	}
	pg := conversasDe(t, x.c, "")
	if pg.Total != 1 || pg.Items[0].Contato != "5575999990031" || pg.Items[0].PessoaID == nil || pg.Items[0].NaoLidas != 0 {
		t.Fatalf("a conversa do cliente: %+v", pg)
	}

	// orçamento usa o modelo de orçamento; sem telefone pede o número
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE pessoas SET telefone = NULL, celular = NULL WHERE id = $1`, cen.cliente); err != nil {
		t.Fatal(err)
	}
	r = x.c.do("POST", "/v1/orcamentos", map[string]any{"cliente_id": cen.cliente, "data": "2026-12-01", "situacao_id": cen.sitOrc["Em aberto"], "itens": []map[string]any{{"item_id": cen.arroz, "quantidade": "1"}}})
	expect(t, r, 201)
	orc := r.M()["id"].(string)
	expect(t, x.c.do("POST", "/v1/orcamentos/"+orc+"/enviar-whatsapp", map[string]any{}), 422)
	expect(t, x.c.do("POST", "/v1/orcamentos/"+orc+"/enviar-whatsapp", map[string]any{"para": "123"}), 422)
	// o orçamento não se envia pela rota da venda
	expect(t, x.c.do("POST", "/v1/vendas/"+orc+"/enviar-whatsapp", map[string]any{"para": "75999990031"}), 404)
	r = x.c.do("POST", "/v1/orcamentos/"+orc+"/enviar-whatsapp", map[string]any{"para": "(75) 99999-0031"})
	expect(t, r, 201)
	if r.M()["bloqueada"] != false { // o consentimento do contato já existe
		t.Fatalf("orçamento: %s", r.Body)
	}
	// canal desligado: erro claro
	expect(t, x.c.do("PUT", "/v1/canais-mensagem/whatsapp", map[string]any{"provedor": "fake", "ativo": false}), 200)
	expect(t, x.c.do("POST", "/v1/orcamentos/"+orc+"/enviar-whatsapp", map[string]any{"para": "75999990031"}), 409)
	// retenção: o PDF de um pedido enviado há mais de 90 dias sai do armazenamento (a mensagem e o histórico ficam)
	if _, err := os.Stat(filepath.Join(dir, doc.Mensagem.ArquivoRef)); err != nil {
		t.Fatal(err)
	}
	if n, err := h.app.Mensageria.LimparPDFs(context.Background()); err != nil || n != 0 {
		t.Fatalf("PDF recente não sai: %d %v", n, err)
	}
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE msg_outbox SET criado_em = now() - interval '100 days' WHERE tenant_id = $1 AND origem = 'pedido'`, x.tenant); err != nil {
		t.Fatal(err)
	}
	if n, err := h.app.Mensageria.LimparPDFs(context.Background()); err != nil || n < 1 {
		t.Fatalf("limpeza de PDFs: %d %v", n, err)
	}
	if _, err := os.Stat(filepath.Join(dir, doc.Mensagem.ArquivoRef)); !os.IsNotExist(err) {
		t.Fatalf("o PDF antigo deveria ter saído: %v", err)
	}
	if contar(t, h, `SELECT count(*) FROM msg_outbox WHERE tenant_id = $1 AND origem = 'pedido' AND arquivo_apagado_em IS NOT NULL`, x.tenant) < 1 {
		t.Fatal("o apagamento deve ficar marcado")
	}
	// quem só pode ver o documento não confirma consentimento
	u, _ := usuarioComPerms(t, h, x.c, "Vê Vendas", "vevendas@nitrous.test", []string{"vendas.vendas.ver", "vendas.orcamentos.ver"})
	expect(t, u.do("POST", "/v1/orcamentos/"+orc+"/enviar-whatsapp", map[string]any{"para": "75999990031", "consentimento_confirmado": true}), 403)
}

func TestCHSilencioELimites(t *testing.T) {
	h := setup(t)
	x := montarMsg(t, h, "CH Silencio", 0)
	x.consentir(t, "75999990041", "concedido")
	x.consentir(t, "75999990042", "concedido")
	agora := time.Now().In(time.FixedZone("BRT", -3*3600))
	janela := func(de, ate time.Duration) map[string]any {
		return map[string]any{"provedor": "fake", "ativo": true, "silencio_inicio": agora.Add(de).Format("15:04"), "silencio_fim": agora.Add(ate).Format("15:04")}
	}
	// silêncio agora: a mensagem a cliente espera (sem gastar tentativa); a equipe não é afetada
	expect(t, x.c.do("PUT", "/v1/canais-mensagem/whatsapp", janela(-time.Hour, time.Hour)), 200)
	m := x.enfileirar(t, "ch-sil-1", "75999990041")
	eq, err := h.app.Mensageria.Enfileirar(x.ctx, mensageria.Entrada{Canal: "whatsapp", Finalidade: "equipe", Destino: "75999990049", Texto: "Aviso interno", Chave: "ch-sil-eq", Origem: "teste"})
	if err != nil {
		t.Fatal(err)
	}
	x.rodar(t)
	if l := x.linha(t, m.ID); l.estado != "pendente" || l.tentativas != 0 || time.Until(l.proxima) < 30*time.Minute {
		t.Fatalf("no silêncio a mensagem a cliente deveria esperar o fim: %+v", l)
	}
	if l := x.linha(t, eq.ID); l.estado != "enviada" {
		t.Fatalf("o aviso da equipe não respeita o silêncio de cliente: %+v", l)
	}
	// fora do silêncio, sai
	expect(t, x.c.do("PUT", "/v1/canais-mensagem/whatsapp", janela(2*time.Hour, 3*time.Hour)), 200)
	x.vencer(t, m.ID)
	x.rodar(t)
	if l := x.linha(t, m.ID); l.estado != "enviada" {
		t.Fatalf("fora do silêncio deveria sair: %+v", l)
	}
	// teto por contato (1): a segunda mensagem ao mesmo contato espera 1 h; outro contato passa
	expect(t, x.c.do("PUT", "/v1/canais-mensagem/whatsapp", map[string]any{"provedor": "fake", "ativo": true, "silencio_inicio": "", "silencio_fim": "", "limite_por_contato_dia": 1}), 200)
	m2 := x.enfileirar(t, "ch-lim-2", "75999990041")
	m3 := x.enfileirar(t, "ch-lim-3", "75999990042")
	x.rodar(t)
	if l := x.linha(t, m2.ID); l.estado != "pendente" || l.tentativas != 0 || time.Until(l.proxima) < 30*time.Minute {
		t.Fatalf("o 2º envio ao mesmo contato deveria esperar: %+v", l)
	}
	if l := x.linha(t, m3.ID); l.estado != "enviada" {
		t.Fatalf("outro contato não é afetado: %+v", l)
	}
	// teto por dia no canal (2 já enviados hoje + o aviso da equipe: o limite de 3 barra o próximo)
	expect(t, x.c.do("PUT", "/v1/canais-mensagem/whatsapp", map[string]any{"provedor": "fake", "ativo": true, "limite_por_contato_dia": 50, "limite_por_dia": 3}), 200)
	m4 := x.enfileirar(t, "ch-lim-4", "75999990042")
	x.rodar(t)
	if l := x.linha(t, m4.ID); l.estado != "pendente" || l.tentativas != 0 {
		t.Fatalf("o teto diário do canal deveria segurar: %+v", l)
	}
}

func TestCHConversasWebhookERespostas(t *testing.T) {
	h, _ := setupCH(t)
	x := montarMsg(t, h, "CH Conversas", 0)
	inst := instanciaDe(t, h, x.tenant)
	// cliente com celular cadastrado: a conversa o reconhece (sem o nono dígito também)
	r := x.c.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Maria da Loja", "celular": "(75) 99999-0050"})
	expect(t, r, 201)
	cliente := r.M()["id"].(string)
	// o mesmo final em outro DDD é outra pessoa (cadastrada depois: casando só o final, ela ganharia)
	expect(t, x.c.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Outra de Outro DDD", "celular": "(11) 99999-0050"}), 201)

	// autenticidade
	expect(t, webhookCH(t, h, "", entradaWA(inst, "m1", "5575999990050", "Oi")), 401)
	expect(t, webhookCH(t, h, "Bearer errado", entradaWA(inst, "m1", "5575999990050", "Oi")), 401)
	if pg := conversasDe(t, x.c, ""); pg.Total != 0 {
		t.Fatal("webhook sem credencial criou conversa")
	}
	auth := "Bearer " + segredoCH
	expect(t, webhookCH(t, h, auth, entradaWA(inst, "m1", "5575999990050", "Oi, quero 2 caixas")), 204)
	expect(t, webhookCH(t, h, auth, entradaWA(inst, "m1", "5575999990050", "Oi, quero 2 caixas")), 204) // reenvio do webhook: dedup
	pg := conversasDe(t, x.c, "")
	if pg.Total != 1 || pg.NaoLidas != 1 || pg.Items[0].NaoLidas != 1 || pg.Items[0].Nome != "Maria da Loja" || pg.Items[0].PessoaID == nil || pg.Items[0].PessoaID.String() != cliente ||
		pg.Items[0].JanelaAte == nil || pg.Items[0].Previa != "Oi, quero 2 caixas" {
		t.Fatalf("conversa criada: %+v", pg)
	}
	id := pg.Items[0].ID
	var det mensageria.ConversaContatoDetalhe
	r = x.c.do("GET", "/v1/conversas/"+id.String(), nil)
	expect(t, r, 200)
	r.JSON(&det)
	if len(det.Mensagens) != 1 || det.Mensagens[0].Direcao != "entrada" || det.Mensagens[0].Texto != "Oi, quero 2 caixas" || det.NaoLidas != 1 {
		t.Fatalf("mensagens (ver não marca como lida): %+v", det)
	}
	// busca por nome e por telefone
	if conversasDe(t, x.c, "?busca=maria").Total != 1 || conversasDe(t, x.c, "?busca=0050").Total != 1 || conversasDe(t, x.c, "?busca=zzz").Total != 0 {
		t.Fatal("busca da caixa")
	}
	// responder dentro da janela, sem opt-in: sai pela fila com a finalidade «resposta»
	r = x.c.do("POST", "/v1/conversas/"+id.String()+"/responder", map[string]any{"texto": "Claro! Separo agora.", "chave": "r1"})
	expect(t, r, 201)
	if r.M()["finalidade"] != "resposta" || r.M()["estado"] != "pendente" {
		t.Fatalf("resposta: %s", r.Body)
	}
	expect(t, x.c.do("POST", "/v1/conversas/"+id.String()+"/responder", map[string]any{"texto": "Claro! Separo agora.", "chave": "r1"}), 201)
	if contar(t, h, `SELECT count(*) FROM msg_outbox WHERE tenant_id = $1 AND finalidade = 'resposta'`, x.tenant) != 1 {
		t.Fatal("a mesma chave duplicou a resposta")
	}
	x.rodar(t)
	env := x.fake.Enviadas()
	if len(env) != 1 || env[0].Mensagem.Texto != "Claro! Separo agora." || env[0].Mensagem.Destino != "5575999990050" {
		t.Fatalf("resposta enviada: %+v", env)
	}
	// recibos: entregue e lida avançam o estado da mensagem enviada
	recibo := func(status string) {
		expect(t, webhookCH(t, h, auth, map[string]any{"event": "messages.update", "instance": inst, "data": map[string]any{"keyId": env[0].IDExterno, "fromMe": true, "status": status}}), 204)
	}
	recibo("DELIVERY_ACK")
	det = detalheConversa(t, x.c, id)
	if det.Mensagens[len(det.Mensagens)-1].Estado != "entregue" {
		t.Fatalf("recibo de entrega: %+v", det.Mensagens)
	}
	recibo("READ")
	det = detalheConversa(t, x.c, id)
	if det.Mensagens[len(det.Mensagens)-1].Estado != "lida" || len(det.Mensagens) != 2 {
		t.Fatalf("recibo de leitura: %+v", det.Mensagens)
	}
	// lida / arquivar
	expect(t, x.c.do("POST", "/v1/conversas/"+id.String()+"/lida", map[string]any{"lida": true}), 204)
	if conversasDe(t, x.c, "").NaoLidas != 0 {
		t.Fatal("marcar como lida")
	}
	expect(t, x.c.do("POST", "/v1/conversas/"+id.String()+"/arquivar", map[string]any{"arquivar": true}), 204)
	if conversasDe(t, x.c, "").Total != 0 || conversasDe(t, x.c, "?arquivadas=true").Total != 1 {
		t.Fatal("arquivar")
	}
	expect(t, webhookCH(t, h, auth, entradaWA(inst, "m2", "557599990050", "Cheguei")), 204) // sem o nono dígito: casa com o mesmo contato e reabre
	if pg = conversasDe(t, x.c, ""); pg.Total != 1 || pg.Items[0].NaoLidas != 1 {
		t.Fatalf("mensagem nova reabre a conversa: %+v", pg)
	}

	// janela de 24 h fechada: não responde
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE msg_conversas SET ultima_entrada_em = now() - interval '25 hours' WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	expect(t, x.c.do("POST", "/v1/conversas/"+id.String()+"/responder", map[string]any{"texto": "Tarde demais"}), 409)
	if pg = conversasDe(t, x.c, ""); pg.Items[0].JanelaAte != nil {
		t.Fatalf("janela fechada: %+v", pg.Items[0])
	}

	// opt-out: «SAIR» revoga o consentimento, e a resposta e as mensagens ativas ficam barradas
	x.consentir(t, "75999990050", "concedido")
	pend := x.enfileirar(t, "ch-sair-1", "75999990050")
	expect(t, webhookCH(t, h, auth, entradaWA(inst, "m3", "5575999990050", "SAIR")), 204)
	var hist []mensageria.ConsentimentoMensagem
	x.c.do("GET", "/v1/canais-mensagem/consentimentos?canal=whatsapp&contato=75999990050", nil).JSON(&hist)
	if len(hist) < 2 || hist[0].Situacao != "revogado" || hist[0].Origem != "resposta_do_contato" {
		t.Fatalf("opt-out: %+v", hist)
	}
	x.rodar(t)
	if l := x.linha(t, pend.ID); l.estado != "bloqueada" {
		t.Fatalf("depois do SAIR a mensagem ativa fica bloqueada: %+v", l)
	}
	expect(t, x.c.do("POST", "/v1/conversas/"+id.String()+"/responder", map[string]any{"texto": "Posso ajudar?"}), 409)
	// mensagens sem texto (imagem) entram como tal
	img := entradaWA(inst, "m4", "5575999990051", "")
	img["data"].(map[string]any)["message"] = map[string]any{"imageMessage": map[string]any{"mimetype": "image/jpeg"}}
	expect(t, webhookCH(t, h, auth, img), 204)
	if pg = conversasDe(t, x.c, "?busca=0051"); pg.Total != 1 || pg.Items[0].Previa != "[imagem]" {
		t.Fatalf("imagem: %+v", pg)
	}
	// grupo, número de fora e mensagem nossa são ignorados
	grupo := entradaWA(inst, "m5", "120363000000000000", "oi grupo")
	grupo["data"].(map[string]any)["key"].(map[string]any)["remoteJid"] = "120363000000000000@g.us"
	expect(t, webhookCH(t, h, auth, grupo), 204)
	expect(t, webhookCH(t, h, auth, entradaWA(inst, "m6", "14155550100", "hi")), 204)
	nossa := entradaWA(inst, "m7", "5575999990052", "eco")
	nossa["data"].(map[string]any)["key"].(map[string]any)["fromMe"] = true
	expect(t, webhookCH(t, h, auth, nossa), 204)
	if conversasDe(t, x.c, "").Total != 2 {
		t.Fatalf("ignorados criaram conversa: %+v", conversasDe(t, x.c, ""))
	}
	// a fila não mostra o texto, mas a conversa mostra o fio
}

func detalheConversa(t *testing.T, c *client, id uuid.UUID) mensageria.ConversaContatoDetalhe {
	t.Helper()
	var det mensageria.ConversaContatoDetalhe
	r := c.do("GET", "/v1/conversas/"+id.String(), nil)
	expect(t, r, 200)
	r.JSON(&det)
	return det
}

func TestCHWebhookSemSegredoOuInstanciaDesconhecida(t *testing.T) {
	h := setup(t) // sem NITROUS_WHATSAPP_WEBHOOK_SEGREDO: a rota responde 404
	expect(t, webhookCH(t, h, "Bearer qualquer", map[string]any{"event": "messages.upsert", "instance": "x"}), 404)

	h2, _ := setupCH(t)
	x := montarMsg(t, h2, "CH Instancia", 0)
	auth := "Bearer " + segredoCH
	// instância desconhecida: ignorada sem erro e sem gravar nada
	expect(t, webhookCH(t, h2, auth, entradaWA("nx-inexistente", "z1", "5575999990060", "oi")), 204)
	// canal desligado: a mensagem não entra
	inst := instanciaDe(t, h2, x.tenant)
	expect(t, x.c.do("PUT", "/v1/canais-mensagem/whatsapp", map[string]any{"provedor": "fake", "ativo": false}), 200)
	expect(t, webhookCH(t, h2, auth, entradaWA(inst, "z2", "5575999990060", "oi")), 204)
	if n := contar(t, h2, `SELECT count(*) FROM msg_conversas`); n != 0 {
		t.Fatalf("conversas gravadas: %d", n)
	}
}

func TestIsolamentoCanaisCH(t *testing.T) {
	h, _ := setupCH(t)
	a := montarMsg(t, h, "CH Iso A", 0)
	b := montarMsg(t, h, "CH Iso B", 0)
	instA, instB := instanciaDe(t, h, a.tenant), instanciaDe(t, h, b.tenant)
	if instA == instB || !strings.HasPrefix(instA, "nx") {
		t.Fatalf("instâncias: %q %q", instA, instB)
	}
	auth := "Bearer " + segredoCH
	// o mesmo contato escreve para os dois números: cada empresa só vê a própria conversa
	expect(t, webhookCH(t, h, auth, entradaWA(instA, "iso1", "5575999990070", "para a A")), 204)
	expect(t, webhookCH(t, h, auth, entradaWA(instB, "iso1", "5575999990070", "para a B")), 204) // mesmo id externo: não colide entre empresas
	pa, pb := conversasDe(t, a.c, ""), conversasDe(t, b.c, "")
	if pa.Total != 1 || pb.Total != 1 || pa.Items[0].Previa != "para a A" || pb.Items[0].Previa != "para a B" {
		t.Fatalf("A: %+v B: %+v", pa, pb)
	}
	expect(t, b.c.do("GET", "/v1/conversas/"+pa.Items[0].ID.String(), nil), 404)
	expect(t, b.c.do("POST", "/v1/conversas/"+pa.Items[0].ID.String()+"/responder", map[string]any{"texto": "intruso"}), 404)
	expect(t, b.c.do("POST", "/v1/conversas/"+pa.Items[0].ID.String()+"/lida", map[string]any{"lida": true}), 404)
	// o modelo de uma empresa não vaza para a outra
	expect(t, a.c.do("PUT", "/v1/canais-mensagem/modelos/pedido", map[string]any{"texto": "Texto só da A {cliente}"}), 200)
	var ms []mensageria.Modelo
	b.c.do("GET", "/v1/canais-mensagem/modelos", nil).JSON(&ms)
	if ms[0].Editado {
		t.Fatal("o modelo da A apareceu na B")
	}
	for _, tabela := range []string{"msg_modelos", "msg_conversas", "msg_conversa_msgs"} {
		txEmpresa(t, h, b.tenant, false, func(ctx context.Context, tx pgx.Tx) error {
			var n int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM `+tabela+` WHERE tenant_id = $1`, a.tenant).Scan(&n); err != nil {
				return err
			}
			if n != 0 {
				return fmt.Errorf("a empresa B enxerga %d linha(s) de %s da empresa A", n, tabela)
			}
			return nil
		})
	}
	// B não grava conversa apontando para o canal da A (FK composta) nem com o tenant da A
	var canalA uuid.UUID
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT id FROM msg_canais WHERE tenant_id = $1`, a.tenant).Scan(&canalA); err != nil {
		t.Fatal(err)
	}
	txEmpresa(t, h, b.tenant, false, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO msg_conversas (id, tenant_id, canal_id, contato) VALUES (gen_random_uuid(), $1, $2, '5575')`, b.tenant, canalA); err == nil {
			return fmt.Errorf("B criou conversa no canal da A")
		}
		return nil
	})
	txEmpresa(t, h, b.tenant, false, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO msg_modelos (id, tenant_id, tipo, texto) VALUES (gen_random_uuid(), $1, 'pedido', 'x')`, a.tenant); err == nil {
			return fmt.Errorf("B gravou modelo com o tenant da A")
		}
		return nil
	})
	// o papel entre empresas (nitrous_sys) só enxerga id, empresa, instância, provedor e ativo dos canais: nada de conversas, modelos nem texto
	for _, sql := range []string{`SELECT count(*) FROM msg_conversas`, `SELECT count(*) FROM msg_conversa_msgs`, `SELECT count(*) FROM msg_modelos`, `SELECT remetente FROM msg_canais`, `SELECT credenciais_cifradas FROM msg_canais`} {
		if _, err := h.api.Sys.Exec(context.Background(), sql); err == nil {
			t.Fatalf("o papel sys leu %q", sql)
		}
	}
	var n int
	if err := h.api.Sys.QueryRow(context.Background(), `SELECT count(*) FROM msg_canais WHERE instancia IS NOT NULL`).Scan(&n); err != nil || n < 2 {
		t.Fatalf("o papel sys precisa achar a empresa pela instância: %d %v", n, err)
	}
}

func TestCHCobrancaPorWhatsApp(t *testing.T) {
	h := setup(t)
	x := novaCobranca(t, h, "CH Cobranca")
	preparaTempo(t, h)
	x.politica(t, "2", "1", 0, true, true, "")
	x.passos(t, passoT(1, "Venceu {numero}", "Oi {cliente}, venceu em {vencimento}"), passoT(7, "Atrasada", "Oi {cliente}, valor {total}"))
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE pessoas SET celular = '(75) 99999-0080' WHERE id = $1`, x.cliente); err != nil {
		t.Fatal(err)
	}
	h.app.MensageriaFake.Reiniciar()
	canal := func(cobranca bool) {
		expect(t, x.c.do("PUT", "/v1/canais-mensagem/whatsapp", map[string]any{"provedor": "fake", "ativo": true, "cobranca_ativa": cobranca}), 200)
	}
	expect(t, x.c.do("PUT", "/v1/canais-mensagem/modelos/cobranca", map[string]any{"texto": "Oi {cliente}, a conta {numero} ({valor}) está em atraso há {atraso} dias. Total hoje: {total}."}), 200)

	// canal ligado mas «lembretes de cobrança» desligado (padrão): só o e-mail
	canal(false)
	x.receberVencida(t, h, x.cliente, "1.000,00", -8)
	rodaTempo(t, h, time.Now())
	rodadas(t, h, 2)
	if n := contar(t, h, `SELECT count(*) FROM msg_outbox WHERE tenant_id = $1 AND origem = 'cobranca'`, x.tenant); n != 0 {
		t.Fatalf("com os lembretes desligados enfileirou %d", n)
	}
	// ligado: a mesma régua enfileira o WhatsApp; sem opt-in fica retido
	canal(true)
	b := x.receberVencida(t, h, x.cliente, "200,00", -8)
	novaRodada(t, h)
	rodaTempo(t, h, time.Now())
	rodadas(t, h, 4)
	if n := contar(t, h, `SELECT count(*) FROM msg_outbox WHERE tenant_id = $1 AND origem = 'cobranca' AND origem_id = $2 AND estado = 'bloqueada'`, x.tenant, b); n != 1 {
		t.Fatalf("sem consentimento o lembrete deveria ficar retido (%d)", n)
	}
	// com consentimento: reenviar a mensagem retida manda o texto do modelo, com o aviso de saída
	expect(t, x.c.do("POST", "/v1/canais-mensagem/consentimentos", map[string]any{"canal": "whatsapp", "contato": "75999990080", "situacao": "concedido", "origem": "formulario"}), 201)
	var id uuid.UUID
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT id FROM msg_outbox WHERE tenant_id = $1 AND origem_id = $2`, x.tenant, b).Scan(&id); err != nil {
		t.Fatal(err)
	}
	expect(t, x.c.do("POST", "/v1/canais-mensagem/fila/"+id.String()+"/reenviar", nil), 200)
	if _, err := h.app.Mensageria.Rodada(context.Background()); err != nil {
		t.Fatal(err)
	}
	env := h.app.MensageriaFake.Enviadas()
	if len(env) != 1 || env[0].Mensagem.Destino != "5575999990080" || !strings.Contains(env[0].Mensagem.Texto, "a conta") || !strings.Contains(env[0].Mensagem.Texto, "atraso há 8 dias") ||
		!strings.Contains(env[0].Mensagem.Texto, "R$ 204,53") || !strings.Contains(env[0].Mensagem.Texto, "responda SAIR") {
		t.Fatalf("lembrete por WhatsApp: %+v", env)
	}
	// o mesmo passo da mesma conta não gera outra mensagem (chave de idempotência)
	if n := contar(t, h, `SELECT count(*) FROM msg_outbox WHERE tenant_id = $1 AND origem_id = $2`, x.tenant, b); n != 1 {
		t.Fatalf("mensagens da conta: %d", n)
	}
}

func TestCHMCP(t *testing.T) {
	h, _ := setupCH(t)
	x := montarMsg(t, h, "CH MCP", 0)
	inst := instanciaDe(t, h, x.tenant)
	expect(t, webhookCH(t, h, "Bearer "+segredoCH, entradaWA(inst, "mcp1", "5575999990090", "Preciso de ajuda")), 204)
	leitura := h.sessaoMCPNome(t, x.c, "Leitura", "mcp:read")
	res, err := leitura.CallTool(context.Background(), &mcp.CallToolParams{Name: "listar_conversas", Arguments: map[string]any{}})
	if err != nil || res.IsError || !strings.Contains(res.Content[0].(*mcp.TextContent).Text, "Preciso de ajuda") {
		t.Fatalf("listar_conversas: %v %+v", err, res)
	}
	pg := conversasDe(t, x.c, "")
	// o escopo de leitura não responde (a ferramenta nem existe para ele ou recusa)
	res, err = leitura.CallTool(context.Background(), &mcp.CallToolParams{Name: "responder_conversa", Arguments: map[string]any{"id": pg.Items[0].ID.String(), "texto": "oi"}})
	if err == nil && !res.IsError {
		t.Fatalf("escopo de leitura respondeu uma conversa: %+v", res)
	}
	// falar com o cliente exige aprovação humana: o agente só pede, e nada entra na fila antes do «sim»
	ag, _ := novoAgente(t, h, x.c, "Escrita")
	pedido := pendenteDe(t, ag.chama("responder_conversa", map[string]any{"id": pg.Items[0].ID.String(), "texto": "Já te ajudo!", "chave": "mcp-r1"}))
	if contar(t, h, `SELECT count(*) FROM msg_outbox WHERE tenant_id = $1`, x.tenant) != 0 {
		t.Fatal("a resposta do agente foi enfileirada antes da aprovação")
	}
	aprovarPedidoMCP(t, x.c, pedido)
	x.rodar(t)
	if env := x.fake.Enviadas(); len(env) != 1 || env[0].Mensagem.Texto != "Já te ajudo!" {
		t.Fatalf("resposta pelo MCP: %+v", env)
	}
}

// Quem pediu para sair (SAIR) vence: nem o vendedor nem o agente o reativam; só um consentimento manual, com motivo, de quem tem config.canais.
func TestCHSairVence(t *testing.T) {
	h, _ := setupCH(t)
	x := montarMsg(t, h, "CH Sair", 0)
	cen := montarVendas(t, x.c)
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE pessoas SET telefone = '(75) 99999-0077' WHERE id = $1`, cen.cliente); err != nil {
		t.Fatal(err)
	}
	r := x.c.do("POST", "/v1/vendas", map[string]any{"cliente_id": cen.cliente, "data": "2026-12-01", "situacao_id": cen.sitVen["Em aberto"], "itens": []map[string]any{{"item_id": cen.arroz, "quantidade": "1"}}})
	expect(t, r, 201)
	venda := r.M()["id"].(string)
	inst := instanciaDe(t, h, x.tenant)
	x.consentir(t, "75999990077", "concedido")
	expect(t, webhookCH(t, h, "Bearer "+segredoCH, entradaWA(inst, "sair1", "5575999990077", "SAIR")), 204)

	// o vendedor «confirma» o consentimento: recusado, e nada é enfileirado
	r = x.c.do("POST", "/v1/vendas/"+venda+"/enviar-whatsapp", map[string]any{"chave": "s1", "consentimento_confirmado": true})
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "SAIR") {
		t.Fatalf("a mensagem deve explicar: %s", r.Body)
	}
	if err := h.app.Mensageria.ConcederConsentimento(x.ctx, "75999990077", nil, "x"); err == nil {
		t.Fatal("ConcederConsentimento reativou quem pediu para sair")
	}
	// sem confirmar: segue bloqueado
	r = x.c.do("POST", "/v1/vendas/"+venda+"/enviar-whatsapp", map[string]any{"chave": "s2"})
	expect(t, r, 201)
	if r.M()["bloqueada"] != true {
		t.Fatalf("quem saiu continua bloqueado: %s", r.Body)
	}
	if contar(t, h, `SELECT count(*) FROM msg_outbox WHERE tenant_id = $1 AND origem = 'pedido'`, x.tenant) != 0 {
		t.Fatal("nada pode ser enfileirado para quem saiu")
	}
	// reativação manual: exige motivo
	novo := map[string]any{"canal": "whatsapp", "contato": "75999990077", "situacao": "concedido", "origem": "manual"}
	expect(t, x.c.do("POST", "/v1/canais-mensagem/consentimentos", novo), 422)
	novo["origem"] = "resposta_do_contato"
	novo["observacao"] = "Cliente pediu por telefone"
	expect(t, x.c.do("POST", "/v1/canais-mensagem/consentimentos", novo), 422)
	novo["origem"] = "manual"
	expect(t, x.c.do("POST", "/v1/canais-mensagem/consentimentos", novo), 201)
	if ok, err := h.app.Mensageria.TemConsentimento(x.ctx, "75999990077"); err != nil || !ok {
		t.Fatalf("reativado manualmente: %v %v", ok, err)
	}
	if contar(t, h, `SELECT count(*) FROM msg_consentimentos WHERE tenant_id = $1 AND observacao LIKE 'Reativação manual%'`, x.tenant) != 1 {
		t.Fatal("a reativação deve levar o motivo")
	}
}

// O agente (MCP) só confere o consentimento: a ferramenta nem aceita concedê-lo.
func TestCHMCPNaoConcedeConsentimento(t *testing.T) {
	h, _ := setupCH(t)
	x := montarMsg(t, h, "CH MCP Consent", 0)
	cen := montarVendas(t, x.c)
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE pessoas SET telefone = '(75) 99999-0078' WHERE id = $1`, cen.cliente); err != nil {
		t.Fatal(err)
	}
	r := x.c.do("POST", "/v1/vendas", map[string]any{"cliente_id": cen.cliente, "data": "2026-12-01", "situacao_id": cen.sitVen["Em aberto"], "itens": []map[string]any{{"item_id": cen.arroz, "quantidade": "1"}}})
	expect(t, r, 201)
	venda := r.M()["id"].(string)
	ag, _ := novoAgente(t, h, x.c, "Escrita")
	sess := ag.s
	tools, err := sess.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	achou := false
	for _, tl := range tools.Tools {
		if tl.Name == "enviar_pedido_whatsapp" {
			achou = true
			if b, _ := json.Marshal(tl.InputSchema); strings.Contains(string(b), "consentimento_confirmado") {
				t.Fatalf("a ferramenta não pode oferecer a concessão do consentimento: %s", b)
			}
		}
	}
	if !achou {
		t.Fatal("enviar_pedido_whatsapp não existe")
	}
	res, err := sess.CallTool(context.Background(), &mcp.CallToolParams{Name: "enviar_pedido_whatsapp", Arguments: map[string]any{"id": venda, "chave": "m1", "consentimento_confirmado": true}})
	if err == nil && !res.IsError && !strings.Contains(res.Content[0].(*mcp.TextContent).Text, `"bloqueada":true`) {
		t.Fatalf("o agente conseguiu enviar sem consentimento: %+v", res)
	}
	// o pedido aprovado, sem a concessão, sai bloqueado: a aprovação humana da ação não vale como consentimento do cliente
	pedido := pendenteDe(t, ag.chama("enviar_pedido_whatsapp", map[string]any{"id": venda, "chave": "m2"}))
	if saida := aprovarPedidoMCP(t, x.c, pedido); !strings.Contains(saida, `"bloqueada":true`) {
		t.Fatalf("sem consentimento o envio aprovado tem de sair bloqueado: %s", saida)
	}
	if contar(t, h, `SELECT count(*) FROM msg_consentimentos WHERE tenant_id = $1`, x.tenant) != 0 || contar(t, h, `SELECT count(*) FROM msg_outbox WHERE tenant_id = $1 AND origem = 'pedido'`, x.tenant) != 0 {
		t.Fatal("o agente não pode conceder consentimento nem enfileirar sem ele")
	}
}

// A assinatura da instância: o Bearer compartilhado sozinho não fala por nenhuma empresa.
func TestCHWebhookAssinaturaDaInstancia(t *testing.T) {
	h, _ := setupCH(t)
	x := montarMsg(t, h, "CH Assinatura", 0)
	inst := instanciaDe(t, h, x.tenant)
	auth := "Bearer " + segredoCH
	corpo := entradaWA(inst, "as1", "5575999990066", "oi")
	expect(t, webhookCHAssinado(t, h, auth, "", corpo), 401)
	expect(t, webhookCHAssinado(t, h, auth, whatsapp.AssinaturaInstancia(segredoCH, "outra-instancia"), corpo), 401)
	expect(t, webhookCHAssinado(t, h, auth, whatsapp.AssinaturaInstancia("segredo-errado", inst), corpo), 401)
	if n := contar(t, h, `SELECT count(*) FROM msg_conversas`); n != 0 {
		t.Fatalf("webhook sem a assinatura certa gravou conversa: %d", n)
	}
	expect(t, webhookCHAssinado(t, h, auth, whatsapp.AssinaturaInstancia(segredoCH, inst), corpo), 204)
	if n := contar(t, h, `SELECT count(*) FROM msg_conversas`); n != 1 {
		t.Fatalf("webhook assinado: %d conversas", n)
	}
}

// evolutionFalsa simula a Evolution: instâncias criadas, estado, webhook e remoção.
type evolutionFalsa struct {
	semEstado bool // connectionState responde 502
	mu        sync.Mutex
	existe    map[string]bool
	estado    map[string]string
	webhooks  map[string]map[string]any
	removidas []string
}

func novaEvolutionFalsa() (*evolutionFalsa, *httptest.Server) {
	f := &evolutionFalsa{existe: map[string]bool{}, estado: map[string]string{}, webhooks: map[string]map[string]any{}}
	return f, httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		partes := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
		nome := partes[len(partes)-1]
		var corpo map[string]any
		_ = json.NewDecoder(r.Body).Decode(&corpo)
		const qr = `{"base64":"data:image/png;base64,AAAA","code":"X"}`
		switch {
		case r.Method == "GET" && strings.HasPrefix(r.URL.Path, "/instance/connectionState/"):
			if f.semEstado {
				http.Error(w, "fora do ar", http.StatusBadGateway)
				return
			}
			if !f.existe[nome] {
				http.NotFound(w, r)
				return
			}
			st := f.estado[nome]
			if st == "" {
				st = "close"
			}
			_, _ = fmt.Fprintf(w, `{"instance":{"state":%q}}`, st)
		case r.Method == "POST" && r.URL.Path == "/instance/create":
			f.existe[fmt.Sprint(corpo["instanceName"])] = true
			_, _ = w.Write([]byte(qr))
		case r.Method == "GET" && strings.HasPrefix(r.URL.Path, "/instance/connect/"):
			_, _ = w.Write([]byte(qr))
		case r.Method == "POST" && strings.HasPrefix(r.URL.Path, "/webhook/set/"):
			f.webhooks[nome], _ = corpo["webhook"].(map[string]any)
			_, _ = w.Write([]byte(`{}`))
		case r.Method == "DELETE" && strings.HasPrefix(r.URL.Path, "/instance/delete/"):
			delete(f.existe, nome)
			f.removidas = append(f.removidas, nome)
			_, _ = w.Write([]byte(`{}`))
		case r.Method == "DELETE" && strings.HasPrefix(r.URL.Path, "/instance/logout/"):
			_, _ = w.Write([]byte(`{}`))
		default:
			http.Error(w, "inesperado", http.StatusTeapot)
		}
	}))
}

func (f *evolutionFalsa) apagadas() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.removidas...)
}

// Teto de instâncias, limite de pedidos de conexão, assinatura no webhook da instância e remoção da instância parada.
func TestCHCicloDeVidaDasInstancias(t *testing.T) {
	h, _ := setupCH(t)
	evo, srv := novaEvolutionFalsa()
	defer srv.Close()
	h.app.Mensageria.RegistrarProvedor(&mensageria.Evolution{URL: srv.URL, Chave: "chave-global", WebhookURL: "http://nitrous-api/v1/publico/whatsapp/evolution", Segredo: segredoCH})
	h.app.Mensageria.MaxInstancias = 2
	ligar := func(nome string) (cenarioMsg, string) {
		c, email := h.empresa(nome)
		tenant := tenantDe(t, h, email)
		expect(t, c.do("PUT", "/v1/canais-mensagem/whatsapp", map[string]any{"provedor": "evolution", "ativo": true}), 200)
		return cenarioMsg{h: h, c: c, tenant: tenant}, instanciaDe(t, h, tenant)
	}
	a, instA := ligar("CH Ciclo A")
	b, instB := ligar("CH Ciclo B")
	c, _ := ligar("CH Ciclo C")

	expect(t, a.c.do("POST", "/v1/canais-mensagem/whatsapp/conectar", nil), 200)
	expect(t, b.c.do("POST", "/v1/canais-mensagem/whatsapp/conectar", nil), 200)
	// o teto da plataforma (2) foi atingido: a terceira empresa espera
	r := c.c.do("POST", "/v1/canais-mensagem/whatsapp/conectar", nil)
	expect(t, r, 409)
	if contar(t, h, `SELECT count(*) FROM msg_canais WHERE tenant_id = $1 AND instancia_criada`, c.tenant) != 0 {
		t.Fatal("a recusa não pode reservar lugar")
	}
	// quem já tem instância reconecta sem gastar o teto
	expect(t, a.c.do("POST", "/v1/canais-mensagem/whatsapp/conectar", nil), 200)
	// o webhook da instância leva a assinatura dela (e o Bearer)
	evo.mu.Lock()
	cab, _ := evo.webhooks[instA]["headers"].(map[string]any)
	evo.mu.Unlock()
	if cab[whatsapp.CabecalhoAssinatura] != whatsapp.AssinaturaInstancia(segredoCH, instA) || cab["Authorization"] != "Bearer "+segredoCH {
		t.Fatalf("cabeçalhos do webhook: %v", cab)
	}
	// limite de pedidos de conexão por empresa
	limitou := false
	for i := 0; i < 8 && !limitou; i++ {
		limitou = a.c.do("POST", "/v1/canais-mensagem/whatsapp/conectar", nil).Status == 429
	}
	if !limitou {
		t.Fatal("o pedido de conexão repetido deveria ser limitado (429)")
	}

	// sem nada parado, a limpeza não apaga
	if n, err := h.app.Mensageria.LimparInstancias(context.Background()); err != nil || n != 0 {
		t.Fatalf("nada parado: %d %v", n, err)
	}
	// canal desligado há mais de 7 dias: a instância é apagada na Evolution e libera o lugar
	expect(t, a.c.do("PUT", "/v1/canais-mensagem/whatsapp", map[string]any{"provedor": "evolution", "ativo": false}), 200)
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE msg_canais SET atualizado_em = now() - interval '8 days' WHERE tenant_id = $1`, a.tenant); err != nil {
		t.Fatal(err)
	}
	if n, err := h.app.Mensageria.LimparInstancias(context.Background()); err != nil || n != 1 {
		t.Fatalf("canal desligado: %d %v", n, err)
	}
	if ap := evo.apagadas(); len(ap) != 1 || ap[0] != instA {
		t.Fatalf("instâncias apagadas na Evolution: %v", ap)
	}
	if contar(t, h, `SELECT count(*) FROM msg_canais WHERE tenant_id = $1 AND instancia_criada`, a.tenant) != 0 {
		t.Fatal("a instância apagada deixa de contar")
	}
	expect(t, c.c.do("POST", "/v1/canais-mensagem/whatsapp/conectar", nil), 200) // o lugar foi liberado

	// número desconectado há mais de 7 dias: apaga; mas se estiver conectado de verdade, não apaga
	expect(t, b.c.do("POST", "/v1/canais-mensagem/whatsapp/desconectar", nil), 200)
	if contar(t, h, `SELECT count(*) FROM msg_canais WHERE tenant_id = $1 AND desconectado_em IS NOT NULL`, b.tenant) != 1 {
		t.Fatal("desconectar deve marcar desde quando")
	}
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE msg_canais SET desconectado_em = now() - interval '8 days' WHERE tenant_id = $1`, b.tenant); err != nil {
		t.Fatal(err)
	}
	evo.mu.Lock()
	evo.estado[instB] = "open"
	evo.mu.Unlock()
	if n, err := h.app.Mensageria.LimparInstancias(context.Background()); err != nil || n != 0 {
		t.Fatalf("número conectado não se apaga: %d %v", n, err)
	}
	evo.mu.Lock()
	evo.estado[instB] = "close"
	evo.semEstado = true // a Evolution não responde o estado: sem certeza, não se apaga
	evo.mu.Unlock()
	// o relógio foi zerado ao ver o número conectado: marca de novo
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE msg_canais SET desconectado_em = now() - interval '8 days' WHERE tenant_id = $1`, b.tenant); err != nil {
		t.Fatal(err)
	}
	if n, err := h.app.Mensageria.LimparInstancias(context.Background()); err != nil || n != 0 {
		t.Fatalf("estado desconhecido não se apaga: %d %v", n, err)
	}
	evo.mu.Lock()
	evo.semEstado = false
	evo.mu.Unlock()
	if n, err := h.app.Mensageria.LimparInstancias(context.Background()); err != nil || n != 1 {
		t.Fatalf("número desconectado: %d %v", n, err)
	}
	// remoção da empresa: apaga a instância dela já
	if err := h.app.Mensageria.RemoverInstanciaDaEmpresa(context.Background(), c.tenant); err != nil {
		t.Fatal(err)
	}
	if ap := evo.apagadas(); len(ap) != 3 {
		t.Fatalf("instâncias apagadas: %v", ap)
	}
}
