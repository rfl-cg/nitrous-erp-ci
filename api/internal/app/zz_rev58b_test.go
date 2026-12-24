package app_test

// sondas do revisor, segunda rodada (não vão para o repositório)

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"nitrous/api/internal/platform/storage"
)

func rv2Exec(t *testing.T, h *harness, q string, args ...any) {
	t.Helper()
	if _, err := h.db.Sys.Exec(context.Background(), q, args...); err != nil {
		t.Fatal(err)
	}
}

// F: telefone colado de outro lugar (espaço não separável, hífen não separável, travessão, marcas de direção).
func TestRev58bFormatos(t *testing.T) {
	midiaEsperaCurta(t)
	h, _ := setupCH(t)
	x := montarMsg(t, h, "Rev Formatos", 0)
	inst := instanciaDe(t, h, x.tenant)
	casos := []struct{ nome, fone, contato string }{
		{"controle", "(75) 99999-0201", "5575999990201"},
		{"hifen-nao-separavel", "(75) 99999\u20110202", "5575999990202"},
		{"espaco-nao-separavel", "+55\u00a075\u00a099999\u00a00203", "5575999990203"},
		{"travessao", "(75) 99999\u20130204", "5575999990204"},
		{"marcas-de-direcao", "\u202a+55 75 99999-0205\u202c", "5575999990205"},
		{"dois-com-espaco", "75 99999-0206 75 98888-0000", "5575999990206"},
		{"sufixo-numero", "(75) 99999-0207 - 2", "5575999990207"},
		{"zero-tronco", "075 99999-0208", "5575999990208"},
		{"barra", "75 99999-0209 / 75 98888-0001", "5575999990209"},
	}
	for i, k := range casos {
		mandaArquivo(t, h, x.c, inst, k.contato, "fm"+string(rune('a'+i)), midiaPDF)
	}
	contar := func() int { _, n, _ := lerEspaco(t, x.c).faixa(t, 0); return n }
	// cliente cadastrado depois do arquivo, um por vez: o número tem de sair do conjunto apagável
	for _, k := range casos {
		antes := contar()
		r := x.c.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "F " + k.nome, "celular": k.fone})
		if r.Status != 201 {
			t.Logf("REV-F %s: cadastro recusado %d %s", k.nome, r.Status, r.Body)
			continue
		}
		var gravado string
		if err := h.db.Sys.QueryRow(context.Background(), `SELECT celular FROM pessoas WHERE tenant_id = $1 AND nome = $2`, x.tenant, "F "+k.nome).Scan(&gravado); err != nil {
			t.Fatal(err)
		}
		depois := contar()
		t.Logf("REV-F %-22s gravado=%+q reconhecido=%v", k.nome, gravado, depois == antes-1)
	}
}

// G: o que muda entre a contagem e a confirmação.
func TestRev58bMudouEntre(t *testing.T) {
	midiaEsperaCurta(t)
	h, dir := setupCH(t)
	x := montarMsg(t, h, "Rev Mudou", 0)
	inst := instanciaDe(t, h, x.tenant)
	mandaArquivo(t, h, x.c, inst, "5575999990211", "g1", midiaPDF)
	convB, m := mandaArquivo(t, h, x.c, inst, "5575999990212", "g2", midiaPDF)
	mandaArquivo(t, h, x.c, inst, "5575999990213", "g3", midiaPDF)
	apagar := func(corpo map[string]any) int {
		return x.c.do("POST", "/v1/conversas/espaco-sem-cadastro/apagar", corpo).Status
	}
	// cadastrado entre
	corpo := confirmacao(t, x.c, 0)
	expect(t, x.c.do("POST", "/v1/fornecedores", map[string]any{"tipo_pessoa": "PJ", "nome": "Forn G", "celular": "(75) 99999-0211"}), 201)
	t.Logf("REV-G cadastrado entre: %d arquivos=%d", apagar(corpo), arquivosEm(t, dir))
	// apagado um a um entre
	corpo = confirmacao(t, x.c, 0)
	expect(t, x.c.do("DELETE", "/v1/conversas/"+convB.String()+"/mensagens/"+m.ID.String()+"/arquivo", nil), 204)
	t.Logf("REV-G apagado entre: %d arquivos=%d", apagar(corpo), arquivosEm(t, dir))
	// números adulterados
	corpo = confirmacao(t, x.c, 0)
	corpo["arquivos"] = 99
	t.Logf("REV-G quantidade adulterada: %d", apagar(corpo))
	// chega outro entre; e a confirmação horas depois (contado_em antigo) continua valendo só para o conjunto
	corpo = confirmacao(t, x.c, 0)
	mandaArquivo(t, h, x.c, inst, "5575999990214", "g4", midiaPDF)
	t.Logf("REV-G chegou entre: %d arquivos=%d (esperado 200 e 2 arquivos: o novo e o do fornecedor)", apagar(corpo), func() int {
		esperarArquivos(t, dir, 2)
		return arquivosEm(t, dir)
	}())
	t.Logf("REV-G repetir a mesma confirmação: %d", apagar(corpo))
}

type rv2Quebrado struct {
	storage.Storage
	quebrado *atomic.Bool
}

func (q rv2Quebrado) Delete(ctx context.Context, k string) error {
	if q.quebrado.Load() {
		return errors.New("armazenamento fora")
	}
	return q.Storage.Delete(ctx, k)
}

// H: armazenamento falha; a fila guarda e a varredura apaga depois, sem tocar no arquivo que continua em uso.
func TestRev58bArmazenamento(t *testing.T) {
	midiaEsperaCurta(t)
	h, dir := setupCH(t)
	x := montarMsg(t, h, "Rev Disco", 0)
	inst := instanciaDe(t, h, x.tenant)
	expect(t, x.c.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Fica", "celular": "(75) 99999-0221"}), 201)
	convC, fica := mandaArquivo(t, h, x.c, inst, "5575999990221", "h0", midiaPDF)
	mandaArquivo(t, h, x.c, inst, "5575999990222", "h1", midiaPDF)
	mandaArquivo(t, h, x.c, inst, "5575999990223", "h2", midiaPDF)
	ruim := &atomic.Bool{}
	ruim.Store(true)
	h.app.Mensageria.Arquivos = rv2Quebrado{h.app.Mensageria.Arquivos, ruim}
	r := x.c.do("POST", "/v1/conversas/espaco-sem-cadastro/apagar", confirmacao(t, x.c, 0))
	expect(t, r, 200)
	time.Sleep(2 * time.Second)
	t.Logf("REV-H falhando: no disco=%d na fila=%d com tentativa=%d", arquivosEm(t, dir),
		contar(t, h, `SELECT count(*) FROM arquivos_remocao_pendente WHERE tenant_id = $1`, x.tenant),
		contar(t, h, `SELECT count(*) FROM arquivos_remocao_pendente WHERE tenant_id = $1 AND tentativas > 0`, x.tenant))
	ruim.Store(false)
	if _, err := h.app.Eventos.RodarTempo(context.Background(), time.Now()); err != nil {
		t.Logf("REV-H RodarTempo: %v", err)
	}
	t.Logf("REV-H depois da varredura: no disco=%d na fila=%d", arquivosEm(t, dir), contar(t, h, `SELECT count(*) FROM arquivos_remocao_pendente WHERE tenant_id = $1`, x.tenant))
	b := x.c.do("GET", "/v1/conversas/"+convC.String()+"/mensagens/"+fica.ID.String()+"/arquivo", nil)
	t.Logf("REV-H arquivo do cliente ainda abre: %d (%d bytes)", b.Status, len(b.Body))
}

// I: volume e dois ao mesmo tempo (A do relatório anterior está em TestSobras58ApagarSoOQueFoiConfirmado).
func TestRev58bVolumeEDuplo(t *testing.T) {
	h, _ := setupCH(t)
	x := montarMsg(t, h, "Rev Volume", 0)
	rv2Exec(t, h, `INSERT INTO pessoas (id, tenant_id, papel, codigo, tipo_pessoa, nome, celular, telefone)
		SELECT gen_random_uuid(), $1, 'cliente', 100000+g, 'PF', 'P'||g, '(11) 9'||lpad(g::text,8,'0'), '(11) 3'||lpad(g::text,7,'0') FROM generate_series(1,20000) g`, x.tenant)
	rv2Exec(t, h, `ANALYZE pessoas`)
	rv2Exec(t, h, `INSERT INTO msg_conversas (id, tenant_id, canal_id, contato, nome)
		SELECT gen_random_uuid(), $1, (SELECT id FROM msg_canais WHERE tenant_id=$1 AND tipo='whatsapp'), '55759'||lpad(g::text,8,'0'), 'n' FROM generate_series(1,600) g`, x.tenant)
	rv2Exec(t, h, `INSERT INTO msg_conversa_msgs (id, tenant_id, conversa_id, direcao, tipo, texto, midia_estado, criado_em)
		SELECT gen_random_uuid(), $1, c.id, 'entrada', 'documento', '', 'guardada', now() - interval '40 days' FROM msg_conversas c, generate_series(1,4) WHERE c.tenant_id=$1`, x.tenant)
	rv2Exec(t, h, `INSERT INTO anexos (id, tenant_id, entidade, entidade_id, nome, mime, tamanho, storage_key)
		SELECT gen_random_uuid(), $1, 'conversa_midia', m.id, 'a.pdf', 'application/pdf', 1000, 'rev/'||m.id FROM msg_conversa_msgs m WHERE m.tenant_id=$1`, x.tenant)
	ini := time.Now()
	r := x.c.do("GET", "/v1/conversas/espaco-sem-cadastro", nil)
	t.Logf("REV-I GET %d em %s", r.Status, time.Since(ini))
	corpo := confirmacao(t, x.c, 0)
	var wg sync.WaitGroup
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ini := time.Now()
			r := x.c.do("POST", "/v1/conversas/espaco-sem-cadastro/apagar", corpo)
			t.Logf("REV-I apagar %d em %s %s", r.Status, time.Since(ini), r.Body)
		}()
	}
	wg.Wait()
	t.Logf("REV-I auditoria=%d para 2400", contar(t, h, `SELECT count(*) FROM audit_log WHERE tenant_id = $1 AND acao = 'arquivo_apagado'`, x.tenant))
}
