package app_test

import (
	"strings"
	"testing"
)

// CAD-01 e CAD-02 sobre o que o lote 38 trouxe depois dos branches de origem: rede de clientes (matriz e filiais), links do portal
// e conversas de WhatsApp. O mapa de pessoas (mesclar_vinculos.go e privacidade_mapa.go) e as guardas de varredura cobrem as demais tabelas.

// semeiaPortalEConversa cria um link do portal e uma conversa de WhatsApp com uma mensagem, ligados à pessoa.
func (h *harness) semeiaPortalEConversa(t *testing.T, tenant, pessoa, sufixo string) {
	t.Helper()
	h.sysExec(t, `INSERT INTO cliente_portal_links (tenant_id, pessoa_id, token_hash, expira_em, canal, destino) VALUES ($1, $2, repeat($3, 64), now() + interval '7 days', 'email', 'portal@serra.nitrous.test')`, tenant, pessoa, sufixo)
	h.sysExec(t, `INSERT INTO msg_canais (id, tenant_id, tipo, provedor, ativo) VALUES (gen_random_uuid(), $1, 'whatsapp', 'fake', true) ON CONFLICT DO NOTHING`, tenant)
	h.sysExec(t, `INSERT INTO msg_conversas (id, tenant_id, canal_id, contato, nome, pessoa_id, previa) SELECT gen_random_uuid(), $1, id, '5575999990001', 'Marcos da Serra', $2, 'preciso do boleto' FROM msg_canais WHERE tenant_id = $1 AND tipo = 'whatsapp'`, tenant, pessoa)
	h.sysExec(t, `INSERT INTO msg_conversa_msgs (id, tenant_id, conversa_id, direcao, tipo, texto) SELECT gen_random_uuid(), $1, id, 'entrada', 'texto', 'preciso do boleto de maio' FROM msg_conversas WHERE tenant_id = $1 AND pessoa_id = $2`, tenant, pessoa)
}

func TestMesclaRedeEPortalEConversas(t *testing.T) {
	h := setup(t)
	k := novoCenMescla(t, h, "Mescla Rede")
	liberaDocumentoRepetido(t, k.c, false)
	f1 := novaPessoa(t, k.c, "clientes", map[string]any{"tipo_pessoa": "PJ", "nome": "Filial Norte da Serra", "documento": "11222333000424", "matriz_id": k.origem})
	f2 := novaPessoa(t, k.c, "clientes", map[string]any{"tipo_pessoa": "PJ", "nome": "Filial Sul da Serra", "documento": "11222333000343", "matriz_id": k.origem})
	h.semeiaPortalEConversa(t, k.tenant, k.origem, "a")
	expect(t, k.mescla(nil), 200)

	if h.sysInt(t, `SELECT count(*) FROM pessoas WHERE id IN ($1, $2) AND matriz_id = $3`, f1, f2, k.destino) != 2 {
		t.Fatal("as filiais do absorvido passam para o cadastro que fica")
	}
	if h.sysInt(t, `SELECT count(*) FROM pessoas WHERE matriz_id = $1`, k.origem) != 0 {
		t.Fatal("o absorvido sai da rede")
	}
	if h.sysInt(t, `SELECT count(*) FROM cliente_portal_links WHERE pessoa_id = $1`, k.destino) != 1 || h.sysInt(t, `SELECT count(*) FROM cliente_portal_links WHERE pessoa_id = $1`, k.origem) != 0 {
		t.Fatal("o link do portal vai para o cadastro que fica")
	}
	if h.sysInt(t, `SELECT count(*) FROM cliente_portal_links WHERE pessoa_id = $1 AND revogado_em IS NULL`, k.destino) != 1 {
		t.Fatal("inativar o absorvido não pode revogar o link que já é do cadastro que fica")
	}
	if h.sysInt(t, `SELECT count(*) FROM msg_conversas WHERE pessoa_id = $1`, k.destino) != 1 {
		t.Fatal("a conversa de WhatsApp vai para o cadastro que fica")
	}
}

func TestMesclaRecusaRedeInvalida(t *testing.T) {
	h := setup(t)
	k := novoCenMescla(t, h, "Mescla Rede Recusa")
	liberaDocumentoRepetido(t, k.c, false)
	outraMatriz := novaPessoa(t, k.c, "clientes", map[string]any{"tipo_pessoa": "PJ", "nome": "Matriz Outra", "documento": "11444777000161"})
	// o que fica é filial de outra matriz e o absorvido é matriz de uma filial: sairia filial de filial
	expect(t, k.c.do("PUT", "/v1/clientes/"+k.destino, map[string]any{"tipo_pessoa": "PJ", "nome": "Mercado Serra", "documento": "11222333000181", "matriz_id": outraMatriz}), 200)
	novaPessoa(t, k.c, "clientes", map[string]any{"tipo_pessoa": "PJ", "nome": "Filial da Origem", "documento": "11222333000343", "matriz_id": k.origem})
	r := k.mescla(nil)
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "matriz") {
		t.Fatalf("a mensagem deveria explicar a rede: %s", r.Body)
	}
	// um é matriz do outro
	expect(t, k.c.do("PUT", "/v1/clientes/"+k.destino, map[string]any{"tipo_pessoa": "PJ", "nome": "Mercado Serra", "documento": "11222333000181", "matriz_id": ""}), 200)
	expect(t, k.c.do("PUT", "/v1/clientes/"+k.origem, map[string]any{"tipo_pessoa": "PJ", "nome": "Mercado da Serra", "documento": "11222333000181", "matriz_id": k.destino}), 422)
}

func TestPrivacidadeAnonimizaPortalEConversas(t *testing.T) {
	h := setup(t)
	k := cenPrivacidade(t, h, "Priv Portal Conversa")
	k.venda(t, k.origem)
	k.quitaContas(t, h, k.origem)
	h.semeiaPortalEConversa(t, k.tenant, k.origem, "b")
	rel := k.c.do("POST", "/v1/clientes/"+k.origem+"/privacidade/relatorio", map[string]any{"formato": "json", "solicitante": "por e-mail"})
	expect(t, rel, 200)
	if !strings.Contains(string(rel.Body), "preciso do boleto de maio") || !strings.Contains(string(rel.Body), "cliente_portal_links.pessoa_id") {
		t.Fatalf("o relatório deveria trazer as mensagens da conversa e o link do portal: %s", rel.Body)
	}
	cod := h.sysInt(t, `SELECT codigo FROM pessoas WHERE id = $1`, k.origem)
	expect(t, k.c.do("POST", "/v1/clientes/"+k.origem+"/privacidade/anonimizar", map[string]any{"confirmacao": "ANONIMIZAR " + itoa(cod)}), 200)
	if h.sysInt(t, `SELECT count(*) FROM cliente_portal_links WHERE pessoa_id = $1 AND destino = '' AND revogado_em IS NOT NULL`, k.origem) != 1 {
		t.Fatal("o link do portal é revogado e perde o e-mail de destino")
	}
	if h.sysInt(t, `SELECT count(*) FROM msg_conversas WHERE pessoa_id = $1 AND nome = '[anonimizado]' AND previa = '' AND contato LIKE 'anon-%' AND arquivada`, k.origem) != 1 ||
		h.sysInt(t, `SELECT count(*) FROM msg_conversa_msgs WHERE tenant_id = $1 AND texto = '[anonimizado]'`, k.tenant) != 1 {
		t.Fatal("a conversa e as mensagens viram marcador")
	}
}

// Revisão do porte: o destino dos envios de orçamento/venda não tem chave para a pessoa (só para o pedido) e guarda e-mail ou
// telefone. O relatório mostra e a anonimização troca por marcador.
func TestPrivacidadeAnonimizaEnviosDoPedido(t *testing.T) {
	h := setup(t)
	k := cenPrivacidade(t, h, "Priv Envios Pedido")
	ped := k.venda(t, k.origem)
	k.quitaContas(t, h, k.origem)
	h.sysExec(t, `INSERT INTO pedido_envios (id, tenant_id, pedido_id, canal, destino, assunto, status) VALUES (gen_random_uuid(), $1, $2, 'email', 'origem@serra.nitrous.test', 'Sua venda', 'enviado')`, k.tenant, ped)
	rel := k.c.do("POST", "/v1/clientes/"+k.origem+"/privacidade/relatorio", map[string]any{"formato": "json", "solicitante": "por e-mail"})
	expect(t, rel, 200)
	if !strings.Contains(string(rel.Body), "pedido_envios.destino") {
		t.Fatalf("o relatório deveria trazer os envios do pedido: %s", rel.Body)
	}
	cod := h.sysInt(t, `SELECT codigo FROM pessoas WHERE id = $1`, k.origem)
	expect(t, k.c.do("POST", "/v1/clientes/"+k.origem+"/privacidade/anonimizar", map[string]any{"confirmacao": "ANONIMIZAR " + itoa(cod)}), 200)
	if h.sysInt(t, `SELECT count(*) FROM pedido_envios WHERE pedido_id = $1 AND destino = '[anonimizado]' AND assunto = ''`, ped) != 1 {
		t.Fatal("o destino do envio vira marcador")
	}
}
