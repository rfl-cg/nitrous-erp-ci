package app_test

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"io"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"nitrous/api/internal/platform/config"
	"nitrous/api/internal/platform/db/dbtest"
	"nitrous/api/internal/platform/mail"
)

// YT-05: pacote do contador (ZIP mensal de XML, resumo, e-mail, envio automático e histórico).

type cenarioPacote struct {
	x                                    cenarioLojas
	tenant                               string
	notaCancelada                        string
	chaveNFeA, chaveCancelada, chaveNFeB string
}

const mesPacote = "2026-10"

func chaveDe(n int) string { return fmt.Sprintf("%044d", n) }

// semearPacote cria notas direto no banco (como superusuário): o emissor simulado marca tudo como teste, e o pacote só leva produção.
func semearPacote(t *testing.T, h *harness, nome string) cenarioPacote {
	t.Helper()
	ctx := context.Background()
	c := cenarioPacote{x: novoCenarioLojas(t, h, nome)}
	if err := h.db.Sys.QueryRow(ctx, `SELECT id::text FROM tenants WHERE nome = $1`, nome).Scan(&c.tenant); err != nil {
		t.Fatal(err)
	}
	n := int(seq.Add(1)) * 1000
	nota := func(loja string, modelo, numero int, status, quando string, ambiente int, simulado bool) string {
		id := fmt.Sprintf("00000000-0000-4000-8000-%012d", n+numero+modelo)
		chave := chaveDe(n + numero + modelo)
		xml := "<nfeProc>" + chave + "</nfeProc>"
		_, err := h.db.Sys.Exec(ctx, `INSERT INTO notas_fiscais (id, tenant_id, loja_id, modelo, numero, status, ambiente, simulado, emissao, chave, protocolo, xml, total, destinatario, token)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9::timestamptz, $10, '135', $11, 100.50, '{"nome":"Cliente Teste","documento":"11122233344"}', $12)`,
			id, c.tenant, loja, modelo, numero, status, ambiente, simulado, quando, chave, xml, "tok"+id)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	c.chaveNFeA = chaveDe(n + 1 + 55)
	nota(c.x.lojaA, 55, 1, "autorizada", "2026-10-15 12:00-03", 1, false)
	c.notaCancelada = nota(c.x.lojaA, 55, 2, "cancelada", "2026-10-31 23:30-03", 1, false) // 31/10 à noite no Brasil (1/11 em UTC)
	c.chaveCancelada = chaveDe(n + 2 + 55)
	nota(c.x.lojaA, 65, 3, "autorizada", "2026-10-02 09:00-03", 1, false)
	nota(c.x.lojaB, 55, 4, "autorizada", "2026-10-20 09:00-03", 1, false)
	c.chaveNFeB = chaveDe(n + 4 + 55)
	nota(c.x.lojaA, 55, 5, "rascunho", "2026-10-10 09:00-03", 2, false)   // em digitação
	nota(c.x.lojaA, 55, 6, "autorizada", "2026-10-11 09:00-03", 2, false) // homologação
	nota(c.x.lojaA, 55, 7, "autorizada", "2026-10-12 09:00-03", 1, true)  // simulada
	nota(c.x.lojaA, 55, 8, "autorizada", "2026-09-30 22:00-03", 1, false) // outro mês
	nota(c.x.lojaA, 55, 9, "autorizada", "2026-11-01 00:30-03", 1, false) // outro mês
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO nota_eventos (id, tenant_id, nota_id, tipo, sequencia, texto, status, protocolo, xml, created_at)
		VALUES (gen_random_uuid(), $1, $2, 'cancelamento', 1, 'Cancelamento de teste', 'registrado', '999', '<procEventoNFe>cancelamento</procEventoNFe>', '2026-10-31 23:45-03')`, c.tenant, c.notaCancelada); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO fiscal_inutilizacoes (id, tenant_id, loja_id, modelo, serie, ano, numero_inicial, numero_final, justificativa, status, protocolo, xml, created_at)
		VALUES (gen_random_uuid(), $1, $2, 55, 1, 26, 50, 52, 'Numeração pulada por erro', 'homologada', '888', '<procInutNFe>inut</procInutNFe>', '2026-10-20 10:00-03')`, c.tenant, c.x.lojaA); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO notas_servico (id, tenant_id, loja_id, numero, status, ambiente, simulada, emissao, chave, numero_nfse, xml, valor_servicos, tomador, token)
		VALUES (gen_random_uuid(), $1, $2, 1, 'aprovada', 1, false, '2026-10-05 10:00-03', $3, '77', '<NFSe>servico</NFSe>', 300, '{"nome":"Tomador","documento":"12345678000195"}', 'tokservico'||gen_random_uuid()::text)`, c.tenant, c.x.lojaA, "NFSe"+strings.Repeat("1", 40)); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO notas_compras (id, tenant_id, loja_id, chave, numero, serie, emissao, fornecedor_nome, fornecedor_documento, valor_total, xml, created_at)
		VALUES (gen_random_uuid(), $1, $2, $3, '10', '1', '2026-10-03', 'Fornecedor X', '12345678000195', 55.00, '<nfeProc>compra</nfeProc>', '2026-10-04 10:00-03'),
		       (gen_random_uuid(), $1, $2, $4, '11', '1', '2026-10-03', 'Fornecedor Y', '12345678000195', 10.00, '<resNFe>so resumo</resNFe>', '2026-10-04 10:00-03')`, c.tenant, c.x.lojaA, chaveDe(n+900), chaveDe(n+901)); err != nil {
		t.Fatal(err)
	}
	return c
}

func esperarPacote(t *testing.T, c *client, id string) map[string]any {
	t.Helper()
	var m map[string]any
	dbtest.Esperar(t, func() bool {
		r := c.do("GET", "/v1/fiscal/pacote-contador/"+id, nil)
		expect(t, r, 200)
		m = r.M()
		return m["status"] != "gerando"
	}, 10*time.Second, func() string { return "o pacote não terminou" }, 100*time.Millisecond)
	return m
}

func abrirZIP(t *testing.T, b []byte) map[string]string {
	t.Helper()
	z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		t.Fatalf("ZIP inválido: %v", err)
	}
	out := map[string]string{}
	for _, f := range z.File {
		rc, _ := f.Open()
		d, _ := io.ReadAll(rc)
		rc.Close()
		out[f.Name] = string(d)
	}
	return out
}

func nomesZIP(m map[string]string) []string {
	var n []string
	for k := range m {
		n = append(n, k)
	}
	sort.Strings(n)
	return n
}

func TestPacoteContadorZIP(t *testing.T) {
	h := setup(t)
	c := semearPacote(t, h, "Pacote ZIP")
	adm := c.x.admin

	// permissão
	sem := usuarioComLojas(t, h, adm, "Sem Pacote", []string{"fiscal.notas.ver"}, []string{c.x.lojaA})
	expect(t, sem.do("GET", "/v1/fiscal/pacote-contador/contagem?mes="+mesPacote, nil), 200) // contar só lê: vale para quem vê as notas
	if sem.do("GET", "/v1/fiscal/pacote-contador/contagem?mes="+mesPacote, nil).M()["email_contador"] != "" {
		t.Error("o e-mail do contador é da configuração do pacote")
	}
	expect(t, usuarioComLojas(t, h, adm, "Sem Nada Pacote", []string{"vendas.vendas.ver"}, []string{c.x.lojaA}).do("GET", "/v1/fiscal/pacote-contador/contagem?mes="+mesPacote, nil), 403)
	expect(t, sem.do("POST", "/v1/fiscal/pacote-contador", map[string]any{"mes": mesPacote}), 403)
	expect(t, sem.do("GET", "/v1/fiscal/pacote-contador", nil), 403)
	expect(t, sem.do("GET", "/v1/fiscal/pacote-contador/config", nil), 403)

	// contagem: produção, no mês (fuso de Brasília), sem rascunho, homologação, simulada, outro mês nem resumo da SEFAZ
	var cont map[string]any
	r := adm.do("GET", "/v1/fiscal/pacote-contador/contagem?mes="+mesPacote, nil)
	expect(t, r, 200)
	r.JSON(&cont)
	want := map[string]float64{"nfe": 3, "nfce": 1, "nfse": 1, "recebidas": 1, "eventos_nfe": 2, "total_xml": 6, "total_eventos": 2, "em_digitacao": 1, "fora_producao": 2, "so_resumo": 1}
	for k, v := range want {
		if cont[k] != v {
			t.Errorf("contagem %s = %v, esperava %v (%v)", k, cont[k], v, cont)
		}
	}
	expect(t, adm.do("GET", "/v1/fiscal/pacote-contador/contagem?mes=2999-01", nil), 422)
	expect(t, adm.do("GET", "/v1/fiscal/pacote-contador/contagem?mes=outubro", nil), 422)

	// ZIP de todas as lojas
	r = adm.do("POST", "/v1/fiscal/pacote-contador", map[string]any{"mes": mesPacote})
	expect(t, r, 200)
	id := r.M()["id"].(string)
	p := esperarPacote(t, adm, id)
	if p["status"] != "pronto" || p["situacao"] != "pronto" || p["lojas"] != "Todas" || p["nome_arquivo"] != "nitrous-xml-2026-10-todas-lojas.zip" {
		t.Fatalf("pacote: %v", p)
	}
	r = adm.do("GET", "/v1/fiscal/pacote-contador/"+id+"/arquivo", nil)
	expect(t, r, 200)
	arq := abrirZIP(t, r.Body)
	for _, n := range []string{"nfe-emitidas/" + c.chaveNFeA + ".xml", "nfe-emitidas/" + c.chaveCancelada + ".xml", "nfe-emitidas/" + c.chaveNFeB + ".xml",
		"eventos/" + c.chaveCancelada + "-cancelamento-01.xml", "inutilizacoes/inutilizacao-55-1-50-52.xml", "resumo.csv", "resumo.pdf"} {
		if _, ok := arq[n]; !ok {
			t.Errorf("faltou %s no ZIP: %v", n, nomesZIP(arq))
		}
	}
	var pastas = map[string]int{}
	for n := range arq {
		pastas[strings.SplitN(n, "/", 2)[0]]++
	}
	if pastas["nfe-emitidas"] != 3 || pastas["nfce-emitidas"] != 1 || pastas["nfse-emitidas"] != 1 || pastas["nfe-recebidas"] != 1 || pastas["eventos"] != 1 || pastas["inutilizacoes"] != 1 || len(arq) != 10 {
		t.Errorf("conteúdo do ZIP: %v", nomesZIP(arq))
	}
	if !strings.HasPrefix(arq["resumo.pdf"], "%PDF") || !strings.Contains(arq["resumo.csv"], c.chaveCancelada) || !strings.Contains(arq["resumo.csv"], "Cancelada") || strings.Contains(arq["resumo.csv"], "so resumo") {
		t.Errorf("resumo: %.300s", arq["resumo.csv"])
	}
	if p["qtd_xml"] != 6.0 || p["qtd_eventos"] != 2.0 {
		t.Errorf("totais do pacote: %v", p)
	}

	// só a loja B, sem recebidas
	r = adm.do("POST", "/v1/fiscal/pacote-contador", map[string]any{"mes": mesPacote, "loja_ids": []string{c.x.lojaB},
		"conteudo": map[string]any{"nfe": true, "nfce": true, "nfse": true, "recebidas": false, "resumo_pdf": false, "resumo_csv": true}})
	expect(t, r, 200)
	idB := r.M()["id"].(string)
	pB := esperarPacote(t, adm, idB)
	if pB["lojas"] != "Filial B" || !strings.HasSuffix(pB["nome_arquivo"].(string), "loja-filial-b.zip") {
		t.Errorf("pacote da loja B: %v", pB)
	}
	arq = abrirZIP(t, adm.do("GET", "/v1/fiscal/pacote-contador/"+idB+"/arquivo", nil).Body)
	if len(arq) != 2 || arq["nfe-emitidas/"+c.chaveNFeB+".xml"] == "" || arq["resumo.csv"] == "" {
		t.Errorf("ZIP da loja B: %v", nomesZIP(arq))
	}

	// mês sem notas e conteúdo vazio
	expect(t, adm.do("POST", "/v1/fiscal/pacote-contador", map[string]any{"mes": "2026-08"}), 422)
	expect(t, adm.do("POST", "/v1/fiscal/pacote-contador", map[string]any{"mes": mesPacote, "conteudo": map[string]any{}}), 422)
	// loja de quem não tem acesso
	ra := usuarioComLojas(t, h, adm, "So Loja A Pacote", []string{"fiscal.pacote_contador"}, []string{c.x.lojaA})
	ehProblema403(t, ra.do("POST", "/v1/fiscal/pacote-contador", map[string]any{"mes": mesPacote, "loja_ids": []string{c.x.lojaB}}), "pacote de loja sem acesso")
	r = ra.do("GET", "/v1/fiscal/pacote-contador/contagem?mes="+mesPacote, nil)
	expect(t, r, 200)
	if r.M()["nfe"] != 2.0 { // só a loja A: a nota da B não conta
		t.Errorf("contagem de quem só acessa a A: %v", r.M())
	}

	// histórico
	var hist []map[string]any
	r = adm.do("GET", "/v1/fiscal/pacote-contador", nil)
	expect(t, r, 200)
	r.JSON(&hist)
	if len(hist) != 2 || hist[0]["id"] != idB {
		t.Errorf("histórico: %v", hist)
	}

	// o evento do sino foi publicado para quem pediu
	var n int
	h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM eventos WHERE tenant_id = $1 AND tipo = 'pacote_contador.pronto'`, c.tenant).Scan(&n)
	if n != 2 {
		t.Errorf("eventos «pronto»: %d", n)
	}
}

func TestPacoteContadorEmail(t *testing.T) {
	h := setup(t)
	c := semearPacote(t, h, "Pacote Email")
	adm := c.x.admin
	memoria := h.app.Mail.(*mail.Memoria)

	expect(t, adm.do("POST", "/v1/fiscal/pacote-contador", map[string]any{"mes": mesPacote, "enviar_para": "contador@escritorio"}), 422)
	r := adm.do("POST", "/v1/fiscal/pacote-contador", map[string]any{"mes": mesPacote, "enviar_para": "contador@escritorio.nitrous.test", "copia_para": "dono@nitrous.test"})
	expect(t, r, 200)
	id := r.M()["id"].(string)
	p := esperarPacote(t, adm, id)
	dbtest.Esperar(t, func() bool {
		p = esperarPacote(t, adm, id)
		return p["envio_status"] != ""
	}, 5*time.Second, func() string { return "o envio do pacote não terminou" }, 100*time.Millisecond)
	if p["envio_status"] != "enviado" || p["como"] != "email" || p["situacao"] != "enviado" {
		t.Fatalf("envio: %v", p)
	}
	ms := emailsPara(h, "contador@escritorio.nitrous.test", "Pacote do contador")
	if len(ms) != 1 || len(ms[0].Anexos) != 1 || !strings.HasSuffix(ms[0].Anexos[0].Nome, ".zip") || abrirZIP(t, ms[0].Anexos[0].Dados)["resumo.csv"] == "" {
		t.Fatalf("e-mail do contador: %+v", ms)
	}
	if len(emailsPara(h, "dono@nitrous.test", "Cópia")) != 1 {
		t.Errorf("cópia do e-mail")
	}
	// o e-mail do contador fica guardado
	var cfg map[string]any
	adm.do("GET", "/v1/fiscal/pacote-contador/config", nil).JSON(&cfg)
	if cfg["email"] != "contador@escritorio.nitrous.test" || cfg["ativo"] != false || cfg["dia"] != 5.0 {
		t.Errorf("config depois do envio: %v", cfg)
	}

	// pacote grande: o e-mail leva um link de 30 dias no lugar do anexo
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE pacotes_contador SET bytes = $2 WHERE id = $1`, id, 25<<20); err != nil {
		t.Fatal(err)
	}
	before := len(memoria.Todas())
	r = adm.do("POST", "/v1/fiscal/pacote-contador/"+id+"/email", map[string]any{"para": "outro@escritorio.nitrous.test"})
	expect(t, r, 200)
	if r.M()["link_expira"] == nil {
		t.Errorf("link_expira vazio: %v", r.M())
	}
	ms = emailsPara(h, "outro@escritorio.nitrous.test", "Pacote do contador")
	if len(memoria.Todas()) != before+1 || len(ms) != 1 || len(ms[0].Anexos) != 0 || !strings.Contains(ms[0].Corpo, "/v1/publico/pacote-contador/") {
		t.Fatalf("e-mail com link: %+v", ms)
	}
	linkDe := func(m mail.Msg) string { return strings.Fields(m.Corpo[strings.Index(m.Corpo, "/v1/publico/"):])[0] }
	link := linkDe(ms[0])
	rr := h.anon().do("GET", link, nil)
	expect(t, rr, 200)
	if abrirZIP(t, rr.Body)["resumo.pdf"] == "" || rr.Header.Get("X-Content-Type-Options") != "nosniff" || rr.Header.Get("Content-Type") != "application/zip" {
		t.Errorf("ZIP do link: %v", rr.Header)
	}
	var baixadas int
	h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE entidade = 'pacote_contador' AND acao = 'baixado_por_link'`).Scan(&baixadas)
	if baixadas != 1 {
		t.Errorf("download pelo link fora da auditoria: %d", baixadas)
	}
	expect(t, h.anon().do("GET", link+"x", nil), 404)
	expect(t, h.anon().do("GET", "/v1/publico/pacote-contador/qualquer.coisa", nil), 404)
	// um reenvio gera um link novo e revoga o anterior
	expect(t, adm.do("POST", "/v1/fiscal/pacote-contador/"+id+"/email", map[string]any{"para": "outro@escritorio.nitrous.test"}), 200)
	ms = emailsPara(h, "outro@escritorio.nitrous.test", "Pacote do contador")
	if len(ms) != 2 || linkDe(ms[1]) == link {
		t.Fatalf("segundo e-mail com link: %+v", ms)
	}
	expect(t, h.anon().do("GET", link, nil), 404)
	link = linkDe(ms[1])
	expect(t, h.anon().do("GET", link, nil), 200)
	// link vencido
	h.db.Sys.Exec(context.Background(), `UPDATE pacotes_contador SET link_expira = now() - interval '1 minute' WHERE id = $1`, id)
	expect(t, h.anon().do("GET", link, nil), 404)

	// falha de envio vira «falhou» e Reenviar tenta de novo
	h.db.Sys.Exec(context.Background(), `UPDATE pacotes_contador SET envio_status = 'falhou', envio_erro = 'Caixa cheia' WHERE id = $1`, id)
	r = adm.do("GET", "/v1/fiscal/pacote-contador/"+id, nil)
	if r.M()["situacao"] != "falhou" {
		t.Errorf("situação: %v", r.M())
	}
	r = adm.do("POST", "/v1/fiscal/pacote-contador/"+id+"/reenviar", nil)
	expect(t, r, 200)
	if r.M()["situacao"] != "enviado" {
		t.Errorf("reenvio: %v", r.M())
	}
}

func TestPacoteContadorEnvioAutomatico(t *testing.T) {
	h := setup(t)
	c := semearPacote(t, h, "Pacote Automatico")
	adm := c.x.admin
	ctx := context.Background()

	cfg := func(m map[string]any) map[string]any {
		b := map[string]any{"ativo": true, "dia": 5, "email": "contador@escritorio.nitrous.test"}
		for k, v := range m {
			b[k] = v
		}
		return b
	}
	expect(t, adm.do("PUT", "/v1/fiscal/pacote-contador/config", cfg(map[string]any{"email": "contador@escritorio"})), 422)
	expect(t, adm.do("PUT", "/v1/fiscal/pacote-contador/config", cfg(map[string]any{"email": ""})), 422)
	expect(t, adm.do("PUT", "/v1/fiscal/pacote-contador/config", cfg(map[string]any{"dia": 29})), 422)
	expect(t, adm.do("PUT", "/v1/fiscal/pacote-contador/config", cfg(map[string]any{"loja_ids": []string{"00000000-0000-4000-8000-000000000001"}})), 422)
	r := adm.do("PUT", "/v1/fiscal/pacote-contador/config", cfg(nil))
	expect(t, r, 200)
	if r.M()["ativo"] != true || r.M()["proximo_envio"] == nil {
		t.Fatalf("config: %v", r.M())
	}
	// o teste manda o instante: zera a reserva que o salvamento fez (a data real do computador pode já ter passado do dia 5)
	h.db.Sys.Exec(ctx, `UPDATE pacote_contador_config SET ultimo_mes = NULL WHERE tenant_id = $1`, c.tenant)
	memoria := h.app.Mail.(*mail.Memoria)
	antes := len(memoria.Todas())

	brt := time.FixedZone("BRT", -3*3600)
	// antes das 8h do dia 5: nada
	if err := h.app.Pacote.RodarEm(ctx, time.Date(2026, 11, 5, 7, 59, 0, 0, brt)); err != nil {
		t.Fatal(err)
	}
	if len(memoria.Todas()) != antes {
		t.Fatal("enviou antes da hora")
	}
	// às 8h: sai o pacote de outubro, ao e-mail do contador
	if err := h.app.Pacote.RodarEm(ctx, time.Date(2026, 11, 5, 8, 0, 0, 0, brt)); err != nil {
		t.Fatal(err)
	}
	ms := emailsPara(h, "contador@escritorio.nitrous.test", "outubro de 2026")
	if len(ms) != 1 || len(ms[0].Anexos) != 1 {
		t.Fatalf("e-mail automático: %+v", ms)
	}
	// a rodada seguinte, no mesmo mês, não repete
	if err := h.app.Pacote.RodarEm(ctx, time.Date(2026, 11, 5, 9, 0, 0, 0, brt)); err != nil {
		t.Fatal(err)
	}
	if len(emailsPara(h, "contador@escritorio.nitrous.test", "outubro de 2026")) != 1 {
		t.Fatal("repetiu o envio do mês")
	}
	var hist []map[string]any
	adm.do("GET", "/v1/fiscal/pacote-contador", nil).JSON(&hist)
	if len(hist) != 1 || hist[0]["como"] != "automatico" || hist[0]["situacao"] != "enviado" || hist[0]["mes"] != mesPacote {
		t.Fatalf("histórico: %v", hist)
	}
	// próximo mês sem nota: não manda e deixa o aviso no histórico
	if err := h.app.Pacote.RodarEm(ctx, time.Date(2026, 12, 6, 9, 0, 0, 0, brt)); err != nil { // novembro tem uma nota de teste
		t.Fatal(err)
	}
	if err := h.app.Pacote.RodarEm(ctx, time.Date(2027, 1, 6, 9, 0, 0, 0, brt)); err != nil {
		t.Fatal(err)
	}
	hist = nil
	adm.do("GET", "/v1/fiscal/pacote-contador", nil).JSON(&hist)
	if len(hist) != 3 || hist[0]["situacao"] != "falhou" || !strings.Contains(hist[0]["erro"].(string), "Nenhuma nota") || len(memoria.Todas()) != antes+2 {
		t.Fatalf("mês sem notas: %v", hist)
	}
	// há um pacote sendo gerado: a reserva do mês desfaz junto com o registro (mesma transação) e a rodada seguinte tenta de novo
	h.db.Sys.Exec(ctx, `UPDATE pacote_contador_config SET ultimo_mes = '2026-12-01' WHERE tenant_id = $1`, c.tenant) // dezembro já tratado: o próximo é janeiro (fevereiro)
	h.db.Sys.Exec(ctx, `INSERT INTO pacotes_contador (id, tenant_id, mes, status) VALUES (gen_random_uuid(), $1, '2026-12-01', 'gerando')`, c.tenant)
	antesRodada := len(memoria.Todas())
	if err := h.app.Pacote.RodarEm(ctx, time.Date(2027, 2, 6, 9, 0, 0, 0, brt)); err != nil {
		t.Fatal(err)
	}
	var reservado *time.Time
	var linhas int
	h.db.Sys.QueryRow(ctx, `SELECT ultimo_mes FROM pacote_contador_config WHERE tenant_id = $1`, c.tenant).Scan(&reservado)
	h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM pacotes_contador WHERE tenant_id = $1`, c.tenant).Scan(&linhas)
	if reservado == nil || reservado.Format("2006-01") != "2026-12" || linhas != 4 || len(memoria.Todas()) != antesRodada {
		t.Fatalf("a reserva do mês deveria ter voltado junto com o registro: ultimo=%v linhas=%d", reservado, linhas)
	}
	h.db.Sys.Exec(ctx, `DELETE FROM pacotes_contador WHERE tenant_id = $1 AND status = 'gerando'`, c.tenant)
	h.db.Sys.Exec(ctx, `UPDATE pacote_contador_config SET ultimo_mes = '2027-01-01' WHERE tenant_id = $1`, c.tenant)
	// desligado: ninguém envia
	expect(t, adm.do("PUT", "/v1/fiscal/pacote-contador/config", cfg(map[string]any{"ativo": false})), 200)
	if err := h.app.Pacote.RodarEm(ctx, time.Date(2027, 2, 6, 9, 0, 0, 0, brt)); err != nil {
		t.Fatal(err)
	}
	hist = nil
	adm.do("GET", "/v1/fiscal/pacote-contador", nil).JSON(&hist)
	if len(hist) != 3 {
		t.Fatalf("desligado ainda gerou: %v", hist)
	}
}

func TestIsolamentoPacoteContador(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	a := semearPacote(t, h, "Pacote Isolamento A")
	b, _ := h.empresa("Pacote Isolamento B")
	r := a.x.admin.do("POST", "/v1/fiscal/pacote-contador", map[string]any{"mes": mesPacote})
	expect(t, r, 200)
	id := r.M()["id"].(string)
	esperarPacote(t, a.x.admin, id)
	expect(t, a.x.admin.do("PUT", "/v1/fiscal/pacote-contador/config", map[string]any{"ativo": true, "dia": 7, "email": "a@escritorio.nitrous.test"}), 200)

	expect(t, b.do("GET", "/v1/fiscal/pacote-contador/"+id, nil), 404)
	expect(t, b.do("GET", "/v1/fiscal/pacote-contador/"+id+"/arquivo", nil), 404)
	expect(t, b.do("POST", "/v1/fiscal/pacote-contador/"+id+"/email", map[string]any{"para": "x@escritorio.nitrous.test"}), 404)
	expect(t, b.do("POST", "/v1/fiscal/pacote-contador", map[string]any{"mes": mesPacote, "loja_ids": []string{a.x.lojaA}}), 422)
	var hist []any
	b.do("GET", "/v1/fiscal/pacote-contador", nil).JSON(&hist)
	if len(hist) != 0 {
		t.Fatalf("B viu o histórico da A: %v", hist)
	}
	var cfg map[string]any
	b.do("GET", "/v1/fiscal/pacote-contador/config", nil).JSON(&cfg)
	if cfg["ativo"] != false || cfg["email"] != "" {
		t.Fatalf("B viu a configuração da A: %v", cfg)
	}
	var cont map[string]any
	b.do("GET", "/v1/fiscal/pacote-contador/contagem?mes="+mesPacote, nil).JSON(&cont)
	if cont["total_xml"] != 0.0 {
		t.Fatalf("B contou as notas da A: %v", cont)
	}
	// RLS: o papel da aplicação, sem empresa, não enxerga nada
	for _, tabela := range []string{"pacote_contador_config", "pacotes_contador"} {
		var n int
		if err := h.db.App.QueryRow(ctx, `SELECT count(*) FROM `+tabela).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 0 {
			t.Fatalf("RLS falhou em %s: %d linhas sem empresa", tabela, n)
		}
	}
}

func TestMCPPacoteContador(t *testing.T) {
	h := setup(t)
	c := semearPacote(t, h, "Pacote MCP")
	chave := func(escopos ...string) *mcp.ClientSession {
		return h.sessaoMCPNome(t, c.x.admin, "Agente pacote "+strings.Join(escopos, "+"), escopos...)
	}
	leitura, escrita := chave("mcp:read"), chave("mcp:read", "mcp:write")
	chamar := func(s *mcp.ClientSession, nome string, args map[string]any) (string, bool) {
		res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: nome, Arguments: args})
		if err != nil {
			t.Fatal(err)
		}
		return textoMCP(res), res.IsError
	}
	linhas := func() (n int) {
		h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM pacotes_contador WHERE tenant_id = $1`, c.tenant).Scan(&n)
		return
	}
	// contar e listar valem com a chave de leitura (fiscal.notas.ver e fiscal.pacote_contador.ver) e não gravam nada
	if txt, erro := chamar(leitura, "contar_pacote_contador", map[string]any{"mes": mesPacote}); erro || !strings.Contains(txt, `"total_xml":6`) {
		t.Fatalf("contar com chave de leitura: %s", txt)
	}
	if _, erro := chamar(leitura, "listar_pacotes_contador", nil); erro {
		t.Fatal("listar com chave de leitura")
	}
	if linhas() != 0 {
		t.Fatal("contar e listar não deveriam gravar")
	}
	// gerar e enviar pedem escopo de escrita
	for _, f := range []struct {
		nome string
		args map[string]any
	}{{"gerar_pacote_contador", map[string]any{"mes": mesPacote}}, {"enviar_pacote_contador", map[string]any{"id": "00000000-0000-4000-8000-000000000001", "para": "x@escritorio.nitrous.test"}}} {
		if txt, erro := chamar(leitura, f.nome, f.args); !erro {
			t.Fatalf("%s com chave de leitura deveria falhar: %s", f.nome, txt)
		}
	}
	if linhas() != 0 {
		t.Fatal("chave de leitura gerou pacote")
	}
	if txt, erro := chamar(escrita, "gerar_pacote_contador", map[string]any{"mes": mesPacote}); erro || !strings.Contains(txt, `"id"`) {
		t.Fatalf("gerar: %s", txt)
	}
	var txt string
	dbtest.Esperar(t, func() bool {
		txt, _ = chamar(escrita, "listar_pacotes_contador", nil)
		return strings.Contains(txt, `"status":"pronto"`)
	}, 5*time.Second, func() string { return fmt.Sprintf("listar: %s", txt) }, 100*time.Millisecond)
	var id string
	h.db.Sys.QueryRow(context.Background(), `SELECT id::text FROM pacotes_contador WHERE tenant_id = $1`, c.tenant).Scan(&id)
	// SEG-38: o envio a uma pessoa de fora sempre espera uma pessoa, mesmo com a classe em «liberar»; nada sai antes da aprovação.
	regrasMCP(t, c.x.admin, true, map[string]string{"sistema": "liberar"})
	res, err := escrita.CallTool(context.Background(), &mcp.CallToolParams{Name: "enviar_pacote_contador", Arguments: map[string]any{"id": id, "para": "contador@escritorio.nitrous.test"}})
	if err != nil {
		t.Fatal(err)
	}
	pedido := pendenteDe(t, res)
	if n := len(emailsPara(h, "contador@escritorio.nitrous.test", "Pacote do contador")); n != 0 {
		t.Fatalf("o e-mail não pode sair antes da aprovação: %d", n)
	}
	if txt := aprovarPedidoMCP(t, c.x.admin, pedido); !strings.Contains(txt, `"envio_status":"enviado"`) {
		t.Fatalf("enviar: %s", txt)
	}
}

func TestPacoteContadorAcessoPorLoja(t *testing.T) {
	h := setup(t)
	c := semearPacote(t, h, "Pacote Acesso Lojas")
	adm := c.x.admin
	soA := usuarioComLojas(t, h, adm, "Pacote So A", []string{"fiscal.pacote_contador"}, []string{c.x.lojaA})
	ver := usuarioComLojas(t, h, adm, "Pacote Ver", []string{"fiscal.pacote_contador.ver"}, []string{c.x.lojaA})

	gerar := func(cl *client, corpo map[string]any) string {
		r := cl.do("POST", "/v1/fiscal/pacote-contador", corpo)
		expect(t, r, 200)
		id := r.M()["id"].(string)
		esperarPacote(t, cl, id)
		return id
	}
	todas := gerar(adm, map[string]any{"mes": mesPacote})
	soB := gerar(adm, map[string]any{"mes": mesPacote, "loja_ids": []string{c.x.lojaB}})
	minha := gerar(soA, map[string]any{"mes": mesPacote})

	// quem só acessa a loja A: o pacote «todas as lojas» e o da loja B ficam invisíveis em todas as rotas
	for _, id := range []string{todas, soB} {
		expect(t, soA.do("GET", "/v1/fiscal/pacote-contador/"+id, nil), 404)
		expect(t, soA.do("GET", "/v1/fiscal/pacote-contador/"+id+"/arquivo", nil), 404)
		expect(t, soA.do("POST", "/v1/fiscal/pacote-contador/"+id+"/email", map[string]any{"para": "x@escritorio.nitrous.test"}), 404)
		expect(t, soA.do("POST", "/v1/fiscal/pacote-contador/"+id+"/reenviar", nil), 404)
	}
	expect(t, soA.do("GET", "/v1/fiscal/pacote-contador/"+minha, nil), 200)
	expect(t, soA.do("GET", "/v1/fiscal/pacote-contador/"+minha+"/arquivo", nil), 200)
	var hist []map[string]any
	soA.do("GET", "/v1/fiscal/pacote-contador", nil).JSON(&hist)
	if len(hist) != 1 || hist[0]["id"] != minha {
		t.Errorf("histórico de quem só acessa a A: %v", hist)
	}
	hist = nil
	adm.do("GET", "/v1/fiscal/pacote-contador", nil).JSON(&hist)
	if len(hist) != 3 {
		t.Errorf("o administrador vê todos: %v", hist)
	}

	// a permissão só de ver o histórico lista e vê, mas não gera, não baixa e não envia
	expect(t, ver.do("GET", "/v1/fiscal/pacote-contador", nil), 200)
	expect(t, ver.do("GET", "/v1/fiscal/pacote-contador/"+minha, nil), 200)
	expect(t, ver.do("POST", "/v1/fiscal/pacote-contador", map[string]any{"mes": mesPacote}), 403)
	expect(t, ver.do("GET", "/v1/fiscal/pacote-contador/"+minha+"/arquivo", nil), 403)
	expect(t, ver.do("POST", "/v1/fiscal/pacote-contador/"+minha+"/email", map[string]any{"para": "x@escritorio.nitrous.test"}), 403)
}

func TestPacoteContadorRotaDeTesteExigeFlag(t *testing.T) {
	for _, ligada := range []bool{false, true} {
		h := setupCfg(t, func(c *config.Config) { c.RotasTeste = ligada })
		adm, _ := h.empresa(fmt.Sprintf("Pacote Rota Teste %v", ligada))
		r := adm.do("POST", "/v1/fiscal/pacote-contador/executar", map[string]any{})
		if ligada {
			expect(t, r, 200)
		} else if r.Status != 404 && r.Status != 405 {
			t.Fatalf("rota de teste ligada sem NITROUS_ROTAS_TESTE: %d", r.Status)
		}
	}
}

// O pacote preso em «gerando» (a API reiniciou no meio) é dado como falhado pela rotina horária, mesmo sem nenhum pacote vencido.
func TestPacoteContadorLimpaPacotePreso(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	c := semearPacote(t, h, "Pacote Preso")
	var preso, recente string
	h.db.Sys.QueryRow(ctx, `INSERT INTO pacotes_contador (id, tenant_id, mes, status, created_at) VALUES (gen_random_uuid(), $1, '2026-10-01', 'gerando', now() - interval '2 hours') RETURNING id::text`, c.tenant).Scan(&preso)
	h.db.Sys.QueryRow(ctx, `INSERT INTO pacotes_contador (id, tenant_id, mes, status) VALUES (gen_random_uuid(), $1, '2026-09-01', 'gerando') RETURNING id::text`, c.tenant).Scan(&recente)
	var vencidos int
	h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM pacotes_contador WHERE tenant_id = $1 AND created_at < now() - interval '12 months'`, c.tenant).Scan(&vencidos)
	if vencidos != 0 {
		t.Fatal("o cenário não deveria ter pacote vencido")
	}
	if err := h.app.Pacote.RodarEm(ctx, time.Now()); err != nil {
		t.Fatal(err)
	}
	estado := func(id string) (st, erro string) {
		h.db.Sys.QueryRow(ctx, `SELECT status, erro FROM pacotes_contador WHERE id = $1`, id).Scan(&st, &erro)
		return
	}
	if st, erro := estado(preso); st != "falhou" || !strings.Contains(erro, "interrompida") {
		t.Errorf("pacote preso: %s %q", st, erro)
	}
	if st, _ := estado(recente); st != "gerando" {
		t.Errorf("pacote recente não pode ser dado como falhado: %s", st)
	}
}

// Quem só tem a loja A salva o envio automático sem tirar as lojas que não vê, e sem mandar as notas delas para outro e-mail.
func TestPacoteContadorConfigLojasOcultas(t *testing.T) {
	h := setup(t)
	c := semearPacote(t, h, "Pacote Lojas Ocultas")
	adm := c.x.admin
	soA := usuarioComLojas(t, h, adm, "Pacote So A Config", []string{"fiscal.pacote_contador"}, []string{c.x.lojaA})
	const contador = "contador@escritorio.nitrous.test"
	cfg := func(dia int, email string, lojas ...string) map[string]any {
		return map[string]any{"ativo": true, "dia": dia, "email": email, "loja_ids": append([]string{}, lojas...)}
	}
	lojas := func() map[string]bool {
		r := adm.do("GET", "/v1/fiscal/pacote-contador/config", nil)
		expect(t, r, 200)
		out := map[string]bool{}
		for _, l := range r.M()["loja_ids"].([]any) {
			out[l.(string)] = true
		}
		return out
	}

	expect(t, adm.do("PUT", "/v1/fiscal/pacote-contador/config", cfg(5, contador, c.x.lojaA, c.x.lojaB)), 200)
	for _, pedidas := range [][]string{{c.x.lojaA}, {}} {
		expect(t, soA.do("PUT", "/v1/fiscal/pacote-contador/config", cfg(6, contador, pedidas...)), 200)
		if l := lojas(); len(l) != 2 || !l[c.x.lojaA] || !l[c.x.lojaB] {
			t.Fatalf("a loja B não podia sair do envio (pedidas %v): %v", pedidas, l)
		}
	}
	expect(t, soA.do("PUT", "/v1/fiscal/pacote-contador/config", cfg(6, "outro@escritorio.nitrous.test", c.x.lojaA)), 403) // mudar o destino com lojas ocultas

	expect(t, adm.do("PUT", "/v1/fiscal/pacote-contador/config", cfg(5, contador)), 200)
	expect(t, soA.do("PUT", "/v1/fiscal/pacote-contador/config", cfg(7, contador)), 200)
	if l := lojas(); len(l) != 0 {
		t.Fatalf("«todas as lojas» continua: %v", l)
	}

	// gravada só a B: salvar sem mexer nas lojas não acrescenta a A
	expect(t, adm.do("PUT", "/v1/fiscal/pacote-contador/config", cfg(5, contador, c.x.lojaB)), 200)
	expect(t, soA.do("PUT", "/v1/fiscal/pacote-contador/config", cfg(6, contador)), 200)
	if l := lojas(); len(l) != 1 || !l[c.x.lojaB] {
		t.Fatalf("o envio não podia ser ampliado: %v", l)
	}

	// cópia do administrador com loja oculta: devolvida igual, salva; tirada ou trocada, 403
	const copia = "socio@empresa.nitrous.test"
	comCopia := func(dia int, para string) map[string]any {
		m := cfg(dia, contador)
		m["copia_para"] = para
		return m
	}
	expect(t, adm.do("PUT", "/v1/fiscal/pacote-contador/config", comCopia(5, copia)), 200)
	expect(t, soA.do("PUT", "/v1/fiscal/pacote-contador/config", comCopia(8, copia)), 200)
	for _, para := range []string{"", "eu@empresa.nitrous.test"} {
		expect(t, soA.do("PUT", "/v1/fiscal/pacote-contador/config", comCopia(8, para)), 403)
	}
	r := adm.do("GET", "/v1/fiscal/pacote-contador/config", nil)
	expect(t, r, 200)
	if got := r.M()["copia_para"]; got != copia {
		t.Fatalf("a cópia tinha de continuar: %v", got)
	}

	// sem loja oculta, segue como era: a pessoa muda o destino
	expect(t, adm.do("PUT", "/v1/fiscal/pacote-contador/config", cfg(5, contador, c.x.lojaA)), 200)
	expect(t, soA.do("PUT", "/v1/fiscal/pacote-contador/config", cfg(5, "outro@escritorio.nitrous.test", c.x.lojaA)), 200)
}
