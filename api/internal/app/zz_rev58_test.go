package app_test

// sondas do revisor (não vão para o repositório)

import (
	"context"
	"sync"
	"testing"
	"time"

	"nitrous/api/internal/platform/db/dbtest"
	"nitrous/api/internal/platform/mensageria"
)

// A: arquivo que ainda não tinha baixado quando a confirmação contou não pode sair junto.
func TestRev58ContadoMenosDoQueApagado(t *testing.T) {
	midiaEsperaCurta(t)
	h, dir := setupCH(t)
	x := montarMsg(t, h, "Rev Corrida", 0)
	inst := instanciaDe(t, h, x.tenant)
	mandaArquivo(t, h, x.c, inst, "5575999990171", "r1", midiaPDF)
	// o segundo falha no provedor: fica «aguardando»
	ev := entradaWA(inst, "r2", "5575999990172", "")
	ev["data"].(map[string]any)["message"] = map[string]any{"documentMessage": map[string]any{"fileName": "r2.pdf"}}
	expect(t, webhookCH(t, h, "Bearer "+segredoCH, ev), 204)
	conv := conversaDe(t, x.c, "5575999990172")
	dbtest.Esperar(t, func() bool {
		return detalheConversa(t, x.c, conv).Mensagens[0].Arquivo.Estado == mensageria.MidiaAguardando
	}, 20*time.Second, func() string { return "sem aguardando" })
	e := lerEspaco(t, x.c)
	antes, n, _ := e.faixa(t, 0)
	// depois da confirmação lida, o arquivo chega
	h.app.MensageriaFake.ReceberMidia("r2", midiaPDF)
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE msg_conversa_msgs SET midia_proxima = NULL WHERE midia_estado = 'aguardando'`); err != nil {
		t.Fatal(err)
	}
	retomarAte(t, h, x.c, conv, 0, mensageria.MidiaGuardada)
	r := x.c.do("POST", "/v1/conversas/espaco-sem-cadastro/apagar", map[string]any{"antes_de": antes})
	expect(t, r, 200)
	t.Logf("REV-A confirmado=%d apagado=%v restam=%d", n, r.M()["arquivos"], arquivosEm(t, dir))
	if r.M()["arquivos"] != float64(n) {
		t.Errorf("REV-A: a confirmação mostrou %d e apagou %v", n, r.M()["arquivos"])
	}
}

// B: fornecedor, contato de cliente PJ: contam como «sem cadastro»?
func TestRev58FornecedorEContato(t *testing.T) {
	midiaEsperaCurta(t)
	h, _ := setupCH(t)
	x := montarMsg(t, h, "Rev Cadastro", 0)
	inst := instanciaDe(t, h, x.tenant)
	r := x.c.do("POST", "/v1/fornecedores", map[string]any{"tipo_pessoa": "PJ", "nome": "Fornecedor Rev", "celular": "(75) 99999-0181"})
	t.Logf("REV-B fornecedor status=%d", r.Status)
	expect(t, r, 201)
	r = x.c.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PJ", "nome": "Empresa Rev", "contatos": []map[string]any{{"nome": "Comprador", "valor": "(75) 99999-0182"}}})
	t.Logf("REV-B cliente com contato status=%d %s", r.Status, r.Body)
	mandaArquivo(t, h, x.c, inst, "5575999990181", "f1", midiaPDF)
	mandaArquivo(t, h, x.c, inst, "5575999990182", "f2", midiaPDF)
	_, n, _ := lerEspaco(t, x.c).faixa(t, 0)
	t.Logf("REV-B apagáveis (fornecedor + contato de cliente) = %d", n)
}

// C: tempo do GET com volume (20 mil clientes, 600 números sem cadastro, 2400 arquivos).
func TestRev58Volume(t *testing.T) {
	h, _ := setupCH(t)
	x := montarMsg(t, h, "Rev Volume", 0)
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := h.db.Sys.Exec(context.Background(), q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO pessoas (id, tenant_id, papel, codigo, tipo_pessoa, nome, celular, telefone)
		SELECT gen_random_uuid(), $1, 'cliente', 100000+g, 'PF', 'P'||g, '(11) 9'||lpad(g::text,8,'0'), '(11) 3'||lpad(g::text,7,'0') FROM generate_series(1,20000) g`, x.tenant)
	exec(`ANALYZE pessoas`)
	exec(`INSERT INTO msg_conversas (id, tenant_id, canal_id, contato, nome)
		SELECT gen_random_uuid(), $1, (SELECT id FROM msg_canais WHERE tenant_id=$1 AND tipo='whatsapp'), '55759'||lpad(g::text,8,'0'), 'n' FROM generate_series(1,600) g`, x.tenant)
	exec(`INSERT INTO msg_conversa_msgs (id, tenant_id, conversa_id, direcao, tipo, texto, midia_estado, criado_em)
		SELECT gen_random_uuid(), $1, c.id, 'entrada', 'documento', '', 'guardada', now() - interval '40 days' FROM msg_conversas c, generate_series(1,4) WHERE c.tenant_id=$1`, x.tenant)
	exec(`INSERT INTO anexos (id, tenant_id, entidade, entidade_id, nome, mime, tamanho, storage_key)
		SELECT gen_random_uuid(), $1, 'conversa_midia', m.id, 'a.pdf', 'application/pdf', 1000, 'rev/'||m.id FROM msg_conversa_msgs m WHERE m.tenant_id=$1`, x.tenant)
	ini := time.Now()
	r := x.c.do("GET", "/v1/conversas/espaco-sem-cadastro", nil)
	t.Logf("REV-C GET status=%d em %s (20k clientes, 600 números, 2400 arquivos)", r.Status, time.Since(ini))
	ini = time.Now()
	r = x.c.do("POST", "/v1/conversas/espaco-sem-cadastro/apagar", map[string]any{"antes_de": time.Now().Add(-time.Hour)})
	t.Logf("REV-C apagar status=%d em %s %s", r.Status, time.Since(ini), r.Body)
}

// D: dois cliques / duas pessoas ao mesmo tempo.
func TestRev58DuploApagar(t *testing.T) {
	h, _ := setupCH(t)
	x := montarMsg(t, h, "Rev Duplo", 0)
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := h.db.Sys.Exec(context.Background(), q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO msg_conversas (id, tenant_id, canal_id, contato, nome)
		SELECT gen_random_uuid(), $1, (SELECT id FROM msg_canais WHERE tenant_id=$1 AND tipo='whatsapp'), '5575999990191', 'n'`, x.tenant)
	exec(`INSERT INTO msg_conversa_msgs (id, tenant_id, conversa_id, direcao, tipo, texto, midia_estado, criado_em)
		SELECT gen_random_uuid(), $1, c.id, 'entrada', 'documento', '', 'guardada', now() - interval '40 days' FROM msg_conversas c, generate_series(1,400) WHERE c.tenant_id=$1`, x.tenant)
	exec(`INSERT INTO anexos (id, tenant_id, entidade, entidade_id, nome, mime, tamanho, storage_key)
		SELECT gen_random_uuid(), $1, 'conversa_midia', m.id, 'a.pdf', 'application/pdf', 1000, 'rev/'||m.id FROM msg_conversa_msgs m WHERE m.tenant_id=$1`, x.tenant)
	antes := time.Now().Add(-time.Hour)
	var wg sync.WaitGroup
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := x.c.do("POST", "/v1/conversas/espaco-sem-cadastro/apagar", map[string]any{"antes_de": antes})
			t.Logf("REV-D status=%d %s", r.Status, r.Body)
		}()
	}
	wg.Wait()
	t.Logf("REV-D auditoria=%d para 400 arquivos", contar(t, h, `SELECT count(*) FROM audit_log WHERE tenant_id = $1 AND acao = 'arquivo_apagado'`, x.tenant))
}
