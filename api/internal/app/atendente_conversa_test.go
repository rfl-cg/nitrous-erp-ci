package app_test

import (
	"encoding/binary"
	"fmt"
	"nitrous/api/internal/platform/config"
	"strings"
	"testing"
)

// CO-04 e CO-03: a conversa que opera o ERP pelo WhatsApp (texto, lista numerada e nota de voz). Tudo contra o WhatsApp simulado, a
// transcrição simulada e a IA falsa: nada sai para a rede.

func eventoAudio(jid, id string, seg int) map[string]any {
	return map[string]any{"event": "messages.upsert", "instance": "nitrous", "data": map[string]any{
		"key": map[string]any{"remoteJid": jid, "fromMe": false, "id": id}, "pushName": "Fulano",
		"message": map[string]any{"audioMessage": map[string]any{"seconds": seg, "ptt": true}}, "messageType": "audioMessage"}}
}

// dizAudio manda uma nota de voz cujo conteúdo (para a transcrição simulada) é o texto dado.
func dizAudio(t *testing.T, h *harness, numero, falado string, seg int) string {
	t.Helper()
	h.app.WhatsApp.Limpar()
	id := fmt.Sprintf("AUD%d", seqMsg.Add(1))
	h.app.WhatsApp.Audios = map[string][]byte{id: wavDe("SIMULADO:"+falado, 0)}
	if st := webhook(t, h, segredoWebhook, eventoAudio(jidDe(numero), id, seg)); st >= 300 {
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

func estadoVivo(t *testing.T, c *client) map[string]any {
	t.Helper()
	r := c.do("GET", "/v1/ia/pedido-vivo", nil)
	expect(t, r, 200) // resposta de erro não tem «pedido»: falha com o corpo, não com panic
	var est map[string]any
	r.JSON(&est)
	return pedidoVivoDe(est)
}

func TestAtendenteConversaOperaVendas(t *testing.T) {
	h := setup(t)
	l := llmSimples("Resposta do Assistente.")
	novoAppAtendente(t, h, l, func(cfg *config.Config) { cfg.STTProvedor = "simulado" })
	c, _ := h.empresa("Atendente Conversa")
	montarVendas(t, c)
	liberarWhatsApp(t, c, true)
	aceitarAtendente(t, h, c, celAt1)

	// frase de venda: o interpretador local resolve, sem IA, e é o MESMO pedido vivo da tela
	if r := diz(t, h, celAt1, "cliente mercado serra"); !strings.Contains(r, "Mercado Serra") {
		t.Fatalf("cliente: %q", r)
	}
	r := diz(t, h, celAt1, "duas caixas de arroz")
	if !strings.Contains(r, "R$ 31,20") {
		t.Fatalf("carrinho em texto: %q", r)
	}
	if l.chamadas() != 0 {
		t.Fatal("comando simples não usa IA")
	}
	if v := estadoVivo(t, c); v["pedido_id"] == nil || v["cliente_nome"] != "Mercado Serra" {
		t.Fatalf("a tela enxerga outro pedido: %v", v)
	}

	// «confirmo» sem resumo não gera o orçamento
	diz(t, h, celAt1, "confirmo")
	if estadoVivo(t, c)["estado"] != "aberto" {
		t.Fatal("confirmo sem resumo não pode concluir")
	}
	if r = diz(t, h, celAt1, "resumo"); !strings.Contains(r, "CONFIRMO") {
		t.Fatalf("resumo pede a palavra: %q", r)
	}
	if r = diz(t, h, celAt1, "confirmo"); estadoVivo(t, c)["estado"] == "aberto" {
		t.Fatalf("confirmo depois do resumo conclui: %q", r)
	}
}

func TestAtendenteConversaListaNumerada(t *testing.T) {
	h := setup(t)
	novoAppAtendente(t, h, llmSimples("Resposta do Assistente."), nil)
	c, _ := h.empresa("Atendente Lista")
	montarVendas(t, c)
	liberarWhatsApp(t, c, true)
	aceitarAtendente(t, h, c, celAt1)
	diz(t, h, celAt1, "cliente mercado serra")

	r := diz(t, h, celAt1, "adiciona sabonete")
	if !strings.Contains(r, "1) ") || !strings.Contains(r, "2) ") {
		t.Fatalf("lista numerada: %q", r)
	}
	if r = diz(t, h, celAt1, "2"); !strings.Contains(r, "Limão") {
		t.Fatalf("o número escolhe a opção: %q", r)
	}
	// número sem lista aberta vai ao Assistente
	if r = diz(t, h, celAt1, "7"); !strings.Contains(r, "Assistente") {
		t.Fatalf("número solto: %q", r)
	}
	// o que não é comando vai ao Assistente
	if r = diz(t, h, celAt1, "qual a política de troca?"); !strings.Contains(r, "Assistente") {
		t.Fatalf("conversa livre: %q", r)
	}
}

func TestAtendenteConversaSemPermissaoDeVenderCaiNoAssistente(t *testing.T) {
	h := setup(t)
	l := llmSimples("Resposta do Assistente.")
	novoAppAtendente(t, h, l, nil)
	c, _ := h.empresa("Atendente Sem Venda")
	montarVendas(t, c)
	liberarWhatsApp(t, c, true)
	aceitarAtendente(t, h, c, celAt1)
	// sem a permissão de criar orçamento (grupo sem vendas), a frase de venda não monta pedido: quem responde é o Assistente
	if _, err := h.db.Sys.Exec(t.Context(), `UPDATE grupos_acesso SET permissoes = ARRAY['ia.usar']`); err != nil {
		t.Fatal(err)
	}
	r := diz(t, h, celAt1, "duas caixas de arroz")
	if strings.Contains(r, "R$ 31,20") || !strings.Contains(r, "Assistente") {
		t.Fatalf("sem permissão não monta pedido e a frase cai no Assistente: %q", r)
	}
	// quem perdeu a permissão também não lê o pedido vivo (403): a prova de que nada foi montado vem do banco
	expect(t, c.do("GET", "/v1/ia/pedido-vivo", nil), 403)
	var n int
	if err := h.db.Sys.QueryRow(t.Context(), `SELECT count(*) FROM pedidos p JOIN tenants t ON t.id = p.tenant_id WHERE t.nome = 'Atendente Sem Venda'`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("nenhum pedido pode ter sido criado: %d (%v)", n, err)
	}
}

func TestAtendenteNotaDeVozConfereAntesDeExecutar(t *testing.T) {
	h := setup(t)
	novoAppAtendente(t, h, llmSimples("Resposta do Assistente."), func(cfg *config.Config) { cfg.STTProvedor = "simulado" })
	c, _ := h.empresa("Atendente Voz")
	montarVendas(t, c)
	liberarWhatsApp(t, c, true)
	aceitarAtendente(t, h, c, celAt1)

	r := dizAudio(t, h, celAt1, "duas caixas de arroz", 4)
	if !strings.Contains(r, "Ouvi: «duas caixas de arroz»") || !strings.Contains(r, "OK") {
		t.Fatalf("o texto ouvido vem para conferência: %q", r)
	}
	if estadoVivo(t, c)["estado"] != "nenhum" {
		t.Fatal("o áudio nunca executa sozinho")
	}
	// OK executa o texto ouvido; sem cliente a linha fica solta (sem valor) e o pedido nasce quando o cliente é dito
	if r = diz(t, h, celAt1, "ok"); !strings.Contains(r, "Anotei 2") {
		t.Fatalf("OK executa o texto ouvido: %q", r)
	}
	if r = diz(t, h, celAt1, "cliente mercado serra"); !strings.Contains(r, "R$ 31,20") || estadoVivo(t, c)["pedido_id"] == nil {
		t.Fatalf("com o cliente o pedido nasce com o texto ouvido: %q", r)
	}
	// «não» descarta
	antes := linhasVivoDe(t, c)
	dizAudio(t, h, celAt1, "mais 3 arroz", 3)
	if r = diz(t, h, celAt1, "não"); !strings.Contains(r, "Descartado") {
		t.Fatalf("descartar: %q", r)
	}
	if v := linhasVivoDe(t, c); v != antes || v != "2" {
		t.Fatalf("o descartado não pode mudar o pedido: quantidade %q", v)
	}
	// áudio longo é recusado antes de baixar
	if r = dizAudio(t, h, celAt1, "oi", 120); !strings.Contains(r, "60 segundos") {
		t.Fatalf("áudio longo: %q", r)
	}
	// o gasto da transcrição entrou no livro de custos de IA
	var n int
	if err := h.db.Sys.QueryRow(t.Context(), `SELECT count(*) FROM ia_gastos WHERE origem = 'voz' AND segundos_audio > 0`).Scan(&n); err != nil || n < 2 {
		t.Fatalf("gasto de voz: %d %v", n, err)
	}
}

func linhasVivoDe(t *testing.T, c *client) string {
	t.Helper()
	itens, _ := estadoVivo(t, c)["itens"].([]any)
	if len(itens) == 0 {
		return ""
	}
	q, _ := itens[0].(map[string]any)["quantidade"].(string)
	return q
}

func TestAtendenteNotaDeVozSemTranscricaoLigada(t *testing.T) {
	h := setup(t)
	novoAppAtendente(t, h, llmSimples("Resposta do Assistente."), nil)
	c, _ := h.empresa("Atendente Voz Desligada")
	liberarWhatsApp(t, c, true)
	aceitarAtendente(t, h, c, celAt1)
	if r := dizAudio(t, h, celAt1, "oi", 3); !strings.Contains(r, "mensagens de texto") {
		t.Fatalf("sem provedor de transcrição: %q", r)
	}
}

// O custo da transcrição usa a MAIOR duração entre a declarada e a do próprio arquivo Ogg/Opus; e um arquivo grande demais para a duração
// não passa (nem em /ia/transcrever, nem na nota de voz).
func TestTranscricaoCobraADuracaoDoArquivo(t *testing.T) {
	h := setup(t)
	novoAppConversa(t, h, &llmFalso{roteiro: func(int, map[string]any) string { return respTexto("ok") }}, "simulado")
	c, _ := h.empresa("Loja Voz Duracao")
	ogg := func(seg int) []byte {
		b := []byte("OggS\x00\x04")
		g := make([]byte, 8)
		binary.LittleEndian.PutUint64(g, uint64(seg*48000))
		return append(append(b, g...), []byte("SIMULADO:oi")...)
	}
	// declara 1 s, mas o arquivo diz 30 s: cobra 30
	if r := rawPost(c, "/v1/ia/transcrever?duracao_ms=1000", "audio/ogg", ogg(30)); r.Status != 200 {
		t.Fatalf("ogg: %d %s", r.Status, r.Body)
	}
	var seg int
	if err := h.db.Sys.QueryRow(t.Context(), `SELECT max(segundos_audio) FROM ia_gastos WHERE origem = 'voz'`).Scan(&seg); err != nil || seg != 30 {
		t.Fatalf("segundos cobrados: %d %v", seg, err)
	}
	// acima de 60 s no próprio arquivo: recusado
	if r := rawPost(c, "/v1/ia/transcrever?duracao_ms=1000", "audio/ogg", ogg(120)); r.Status != 422 {
		t.Fatalf("ogg de 120 s: %d", r.Status)
	}
	// 1 MB declarado como 2 s: o tamanho não bate com a duração
	grande := append(ogg(2), make([]byte, 1<<20)...)
	if r := rawPost(c, "/v1/ia/transcrever?duracao_ms=2000", "audio/ogg", grande); r.Status != 422 {
		t.Fatalf("arquivo grande demais para 2 s: %d", r.Status)
	}
}
