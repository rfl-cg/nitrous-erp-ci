package app_test

// sobras-58, revisão: «Liberar espaço» conta rápido mesmo com muito cadastro, apaga só o conjunto confirmado, nunca apaga o arquivo de um
// número que está em algum cadastro (cliente, fornecedor, transportadora, contato, funcionário, usuário) e não apaga duas vezes. O aviso
// de aprovação que esperou o silêncio só sai se a pessoa ainda o quer naquele número.

import (
	"context"
	"strconv"
	"sync"
	"testing"
	"time"

	"nitrous/api/internal/platform/db/dbtest"
	"nitrous/api/internal/platform/mensageria"
)

// confirmacao lê o espaço como a tela e devolve o corpo que confirma a faixa de «dias»: o que o servidor contou, e só isso.
func confirmacao(t *testing.T, c *client, dias int) map[string]any {
	t.Helper()
	r := c.do("GET", "/v1/conversas/espaco-sem-cadastro", nil)
	expect(t, r, 200)
	var e struct {
		ContadoEm string           `json:"contado_em"`
		Faixas    []map[string]any `json:"faixas"`
	}
	r.JSON(&e)
	for _, f := range e.Faixas {
		if f["dias"] != float64(dias) {
			continue
		}
		corpo := map[string]any{"antes_de": f["antes_de"]}
		if f["selo"] != nil {
			corpo["selo"], corpo["arquivos"], corpo["tamanho"], corpo["contado_em"] = f["selo"], f["arquivos"], f["tamanho"], e.ContadoEm
		}
		return corpo
	}
	t.Fatalf("sem a faixa de %d dias: %+v", dias, e.Faixas)
	return nil
}

func esperarArquivos(t *testing.T, dir string, n int) {
	t.Helper()
	dbtest.Esperar(t, func() bool { return arquivosEm(t, dir) == n }, 20*time.Second, func() string { return "o armazenamento não chegou ao esperado" })
}

// O que ainda não tinha chegado quando a confirmação contou fica.
func TestSobras58ApagarSoOQueFoiConfirmado(t *testing.T) {
	midiaEsperaCurta(t)
	h, dir := setupCH(t)
	x := montarMsg(t, h, "Confirmado", 0)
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
	corpo := confirmacao(t, x.c, 0)
	// depois da confirmação lida, o arquivo chega
	h.app.MensageriaFake.ReceberMidia("r2", midiaPDF)
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE msg_conversa_msgs SET midia_proxima = NULL WHERE midia_estado = 'aguardando'`); err != nil {
		t.Fatal(err)
	}
	retomarAte(t, h, x.c, conv, 0, mensageria.MidiaGuardada)
	r := x.c.do("POST", "/v1/conversas/espaco-sem-cadastro/apagar", corpo)
	expect(t, r, 200)
	if r.M()["arquivos"] != float64(1) {
		t.Fatalf("a confirmação mostrou 1 e apagou %v", r.M()["arquivos"])
	}
	esperarArquivos(t, dir, 1)
	if m := detalheConversa(t, x.c, conv).Mensagens[0]; m.Arquivo.Estado != mensageria.MidiaGuardada {
		t.Fatalf("o que chegou depois saiu: %+v", m.Arquivo)
	}

	// o conjunto mudou por outro caminho (um saiu pela conversa): a confirmação velha não vale
	corpo = confirmacao(t, x.c, 0)
	expect(t, x.c.do("DELETE", rotaArquivo(conv, detalheConversa(t, x.c, conv).Mensagens[0].ID), nil), 204)
	expect(t, x.c.do("POST", "/v1/conversas/espaco-sem-cadastro/apagar", corpo), 409)
}

// Número em qualquer cadastro não é «sem cadastro»: não entra na conta, não se apaga e não ocupa a fatia.
func TestSobras58NumeroDeQualquerCadastro(t *testing.T) {
	midiaEsperaCurta(t)
	teto, fatia := mensageria.TetoDesconhecido, mensageria.CotaDesconhecidos
	mensageria.TetoDesconhecido = mensageria.TetoDiario{Arquivos: 20, Bytes: 1 << 20}
	t.Cleanup(func() { mensageria.TetoDesconhecido, mensageria.CotaDesconhecidos = teto, fatia })
	h, dir := setupCH(t)
	x := montarMsg(t, h, "Qualquer Cadastro", 0)
	inst := instanciaDe(t, h, x.tenant)
	// cabem só dois arquivos de número sem cadastro
	mensageria.CotaDesconhecidos = int64(2*len(midiaPDF)) + 1

	expect(t, x.c.do("POST", "/v1/fornecedores", map[string]any{"tipo_pessoa": "PJ", "nome": "Fornecedor", "celular": "(75) 99999-0181"}), 201)
	expect(t, x.c.do("POST", "/v1/transportadoras", map[string]any{"tipo_pessoa": "PJ", "nome": "Transportadora", "telefone": "(075) 99999-0183"}), 201)
	expect(t, x.c.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PJ", "nome": "Empresa", "contatos": []map[string]any{{"nome": "Comprador", "valor": "(75) 99999-0182 / (75) 3333-4444"}}}), 201)
	var eu struct {
		Loja struct {
			ID string `json:"id"`
		} `json:"loja_atual"`
	}
	x.c.do("GET", "/v1/auth/me", nil).JSON(&eu)
	expect(t, x.c.do("POST", "/v1/funcionarios", map[string]any{"nome": "Funcionária", "celular1": "75 99999-0184", "lojas": []string{eu.Loja.ID}, "acesso": map[string]any{"permitir": false}}), 201)
	if _, err := h.db.Sys.Exec(context.Background(), `INSERT INTO usuario_celular (tenant_id, user_id, numero, verificado_em)
		SELECT $1, id, '+5575999990185', now() FROM users WHERE tenant_id = $1 LIMIT 1`, x.tenant); err != nil {
		t.Fatal(err)
	}
	expect(t, x.c.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Sem o Nono Dígito", "celular": "(75) 9999-0187"}), 201)
	// o mesmo final em outro DDD: na dúvida, o arquivo não se apaga
	expect(t, x.c.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Outro DDD", "celular": "(11) 99999-0188"}), 201)

	cadastrados := []string{"5575999990181", "5575999990182", "5575999990183", "5575999990184", "5575999990185", "5575999990187", "5575999990188"}
	for i, fone := range cadastrados {
		if _, m := mandaArquivo(t, h, x.c, inst, fone, "cad"+fone, midiaPDF); m.Arquivo.Estado != mensageria.MidiaGuardada {
			t.Fatalf("cadastrado %d (%s) preso na fatia dos sem cadastro: %+v", i, fone, m.Arquivo)
		}
	}
	// escreveu antes de ser cadastrado: ao ser cadastrado, libera a fatia
	_, antes := mandaArquivo(t, h, x.c, inst, "5575999990186", "d1", midiaPDF)
	expect(t, x.c.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Cadastrado Depois", "celular": "(75) 99999-0186"}), 201)
	// a proteção é folgada só para apagar: a conversa não passa a ser do cliente do outro DDD
	if d := detalheConversa(t, x.c, conversaDe(t, x.c, "5575999990188")); d.PessoaID != nil {
		t.Fatalf("conversa ligada a cliente de outro DDD: %v", d.PessoaID)
	}
	_, um := mandaArquivo(t, h, x.c, inst, "5575999990191", "u1", midiaPDF)
	_, dois := mandaArquivo(t, h, x.c, inst, "5575999990189", "u2", midiaPDF)
	_, tres := mandaArquivo(t, h, x.c, inst, "5575999990190", "u3", midiaPDF)
	if antes.Arquivo.Estado != mensageria.MidiaGuardada || um.Arquivo.Estado != mensageria.MidiaGuardada || dois.Arquivo.Estado != mensageria.MidiaGuardada || tres.Arquivo.Estado != mensageria.MidiaCota {
		t.Fatalf("fatia: %s %s %s %s", antes.Arquivo.Estado, um.Arquivo.Estado, dois.Arquivo.Estado, tres.Arquivo.Estado)
	}

	e := lerEspaco(t, x.c)
	if _, n, _ := e.faixa(t, 0); n != 2 || e.Arquivos != 2 {
		t.Fatalf("só os dois de desconhecidos: %+v", e)
	}
	r := x.c.do("POST", "/v1/conversas/espaco-sem-cadastro/apagar", confirmacao(t, x.c, 0))
	expect(t, r, 200)
	if r.M()["arquivos"] != float64(2) {
		t.Fatalf("apagou %s", r.Body)
	}
	esperarArquivos(t, dir, len(cadastrados)+1)
}

// Telefone colado do WhatsApp, da agenda ou do Word continua sendo o mesmo número: na dúvida, o arquivo não se apaga em lote.
func TestSobras58TelefoneColado(t *testing.T) {
	midiaEsperaCurta(t)
	h, _ := setupCH(t)
	x := montarMsg(t, h, "Telefone Colado", 0)
	inst := instanciaDe(t, h, x.tenant)
	casos := []struct{ nome, fone, contato string }{
		{"hífen não separável", "(75) 99999\u20110202", "5575999990202"},
		{"espaço não separável", "+55\u00a075\u00a099999\u00a00203", "5575999990203"},
		{"travessão", "(75) 99999\u20130204", "5575999990204"},
		{"marcas de direção", "\u202a+55 75 99999-0205\u202c", "5575999990205"},
		{"dois números com espaço", "75 99999-0206 75 98888-0000", "5575999990206"},
		{"sufixo com número", "(75) 99999-0207 - 2", "5575999990207"},
		{"ramal", "75 99999-0208 r 12", "5575999990208"},
	}
	for i, k := range casos {
		mandaArquivo(t, h, x.c, inst, k.contato, "fm"+strconv.Itoa(i), midiaPDF)
	}
	mandaArquivo(t, h, x.c, inst, "5575999990299", "fmx", midiaPDF) // este não é cadastrado: continua apagável
	for i, k := range casos {
		expect(t, x.c.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Colado " + k.nome, "celular": k.fone}), 201)
		if e := lerEspaco(t, x.c); e.Arquivos != len(casos)-i {
			t.Errorf("%s (%+q) não foi reconhecido: %d arquivos apagáveis, esperava %d", k.nome, k.fone, e.Arquivos, len(casos)-i)
		}
	}
}

// Dois pedidos ao mesmo tempo: cada arquivo sai uma vez, entra uma vez na auditoria e as contas batem.
func TestSobras58DoisApagamentos(t *testing.T) {
	h, _ := setupCH(t)
	x := montarMsg(t, h, "Apagar Duas Vezes", 0)
	semearArquivos(t, h, x.tenant, 1, 400)
	corpo := confirmacao(t, x.c, 0)
	var wg sync.WaitGroup
	var mu sync.Mutex
	apagados, recusados := 0, 0
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := x.c.do("POST", "/v1/conversas/espaco-sem-cadastro/apagar", corpo)
			mu.Lock()
			defer mu.Unlock()
			switch r.Status {
			case 200:
				apagados += int(r.M()["arquivos"].(float64))
			case 409:
				recusados++
			default:
				t.Errorf("status %d %s", r.Status, r.Body)
			}
		}()
	}
	wg.Wait()
	if apagados != 400 || recusados != 1 {
		t.Fatalf("apagados=%d recusados=%d", apagados, recusados)
	}
	if n := contar(t, h, `SELECT count(*) FROM audit_log WHERE tenant_id = $1 AND acao = 'arquivo_apagado'`, x.tenant); n != 400 {
		t.Fatalf("auditoria=%d para 400 arquivos", n)
	}
}

// semearArquivos cria direto no banco conversas de números sem cadastro (55 75 9…) com «porConversa» arquivos de 40 dias cada.
func semearArquivos(t *testing.T, h *harness, tenant any, conversas, porConversa int) {
	t.Helper()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := h.db.Sys.Exec(context.Background(), q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO msg_conversas (id, tenant_id, canal_id, contato, nome)
		SELECT gen_random_uuid(), $1, (SELECT id FROM msg_canais WHERE tenant_id = $1 AND tipo = 'whatsapp'), '55759' || lpad(g::text, 8, '0'), 'n' FROM generate_series(1, $2::int) g`, tenant, conversas)
	exec(`INSERT INTO msg_conversa_msgs (id, tenant_id, conversa_id, direcao, tipo, texto, midia_estado, criado_em)
		SELECT gen_random_uuid(), $1, c.id, 'entrada', 'documento', '', 'guardada', now() - interval '40 days' FROM msg_conversas c, generate_series(1, $2::int) WHERE c.tenant_id = $1`, tenant, porConversa)
	exec(`INSERT INTO anexos (id, tenant_id, entidade, entidade_id, nome, mime, tamanho, storage_key)
		SELECT gen_random_uuid(), $1, 'conversa_midia', m.id, 'a.pdf', 'application/pdf', 1000, 'sobras58/' || m.id FROM msg_conversa_msgs m WHERE m.tenant_id = $1`, tenant)
}

// Com 20 mil clientes e 600 números sem cadastro a conta saía em 65 s (uma busca por número). Os tetos são folgados de propósito.
func TestSobras58EspacoComVolume(t *testing.T) {
	h, _ := setupCH(t)
	x := montarMsg(t, h, "Espaco Volume", 0)
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := h.db.Sys.Exec(context.Background(), q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO pessoas (id, tenant_id, papel, codigo, tipo_pessoa, nome, celular, telefone)
		SELECT gen_random_uuid(), $1, 'cliente', 100000 + g, 'PF', 'P' || g, '(11) 98' || lpad(g::text, 7, '0'), '(11) 3' || lpad(g::text, 7, '0') FROM generate_series(1, 20000) g`, x.tenant)
	semearArquivos(t, h, x.tenant, 600, 4)
	exec(`ANALYZE pessoas`)
	exec(`ANALYZE msg_conversas`)
	exec(`ANALYZE msg_conversa_msgs`)
	exec(`ANALYZE anexos`)

	var e espacoSemCadastro
	menor := time.Hour
	for range 3 { // a menor de três: máquina de teste ocupada não reprova
		ini := time.Now()
		e = lerEspaco(t, x.c)
		menor = min(menor, time.Since(ini))
	}
	t.Logf("espaço em %s (20 mil clientes, 600 números, 2400 arquivos)", menor)
	if e.Arquivos != 2400 || menor > 2*time.Second {
		t.Fatalf("arquivos=%d em %s", e.Arquivos, menor)
	}
	corpo := confirmacao(t, x.c, 0)
	ini := time.Now()
	r := x.c.do("POST", "/v1/conversas/espaco-sem-cadastro/apagar", corpo)
	t.Logf("apagar em %s", time.Since(ini))
	expect(t, r, 200)
	if r.M()["arquivos"] != float64(2400) || time.Since(ini) > 20*time.Second {
		t.Fatalf("%s em %s", r.Body, time.Since(ini))
	}
	// o armazenamento é limpo fora do pedido, e a fila de remoção esvazia
	dbtest.Esperar(t, func() bool {
		return contar(t, h, `SELECT count(*) FROM arquivos_remocao_pendente WHERE tenant_id = $1`, x.tenant) == 0
	}, 60*time.Second, func() string { return "a fila de remoção não esvaziou" })
}
