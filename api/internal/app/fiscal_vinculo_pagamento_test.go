package app_test

import (
	"context"
	"crypto/x509"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/fiscal/sefaz"
)

const (
	cnpjRecebedorVinculo = "11222333000181"
	basePSPVinculo       = "00416968"
)

func novaTransacaoPagamento(t *testing.T, c *client, extra map[string]any) map[string]any {
	t.Helper()
	b := map[string]any{"id_transacao": "E1234567820261201abcdef01", "meio": "17", "cnpj_receb": cnpjRecebedorVinculo, "cnpj_base_psp": basePSPVinculo}
	for k, v := range extra {
		b[k] = v
	}
	r := c.do("POST", "/v1/fiscal/transacoes-pagamento", b)
	expect(t, r, 201)
	return r.M()
}

// X-36: cadastro das transações de pagamento, com as regras 1273 (meio fora da tabela) e 1274 (CNPJ do recebedor) já na gravação.
func TestFiscalTransacoesPagamentoCadastro(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado Vinculo Cadastro")
	montarFiscal(t, c)

	tr := novaTransacaoPagamento(t, c, nil)
	if tr["meio_nome"] != "Pix QRCode" || tr["em_notas"].(float64) != 0 {
		t.Fatalf("transação: %v", tr)
	}
	expect(t, c.do("POST", "/v1/fiscal/transacoes-pagamento", map[string]any{"id_transacao": "E1234567820261201abcdef01", "meio": "17", "cnpj_receb": cnpjRecebedorVinculo, "cnpj_base_psp": basePSPVinculo}), 422) // duplicada
	base := func(m map[string]any) map[string]any {
		b := map[string]any{"id_transacao": "boleto-0002", "meio": "15", "cnpj_receb": cnpjRecebedorVinculo, "cnpj_base_psp": basePSPVinculo}
		for k, v := range m {
			b[k] = v
		}
		return b
	}
	expect(t, c.do("POST", "/v1/fiscal/transacoes-pagamento", base(map[string]any{"meio": "03"})), 422)                   // cartão fora da tabela (1273)
	expect(t, c.do("POST", "/v1/fiscal/transacoes-pagamento", base(map[string]any{"cnpj_receb": "11222333000182"})), 422) // DV errado (1274)
	expect(t, c.do("POST", "/v1/fiscal/transacoes-pagamento", base(map[string]any{"cnpj_base_psp": "0041"})), 422)
	expect(t, c.do("POST", "/v1/fiscal/transacoes-pagamento", base(map[string]any{"id_transacao": "x"})), 422)
	expect(t, c.do("POST", "/v1/fiscal/transacoes-pagamento", base(map[string]any{"banco_api_pix_id": "00000000-0000-0000-0000-000000000001"})), 422)
	// sem recebedor informado, vale o CNPJ da loja
	r := c.do("POST", "/v1/fiscal/transacoes-pagamento", base(nil))
	expect(t, r, 201)
	if r.M()["cnpj_receb"] != cnpjLoja {
		t.Fatalf("recebedor padrão: %v", r.M())
	}
	var lista struct{ Total int }
	c.do("GET", "/v1/fiscal/transacoes-pagamento", nil).JSON(&lista)
	if lista.Total != 2 {
		t.Fatalf("total %d", lista.Total)
	}
	// sem a permissão de excluir (só consulta), a exclusão é recusada; com ela, sai (204) e some (404)
	var me map[string]any
	c.do("GET", "/v1/auth/me", nil).JSON(&me)
	loja := me["loja_atual"].(map[string]any)["id"].(string)
	g := c.do("POST", "/v1/grupos-acesso", map[string]any{"nome": "Consulta fiscal", "permissoes": []string{"fiscal.notas.ver", "fiscal.auxiliares.ver"}})
	expect(t, g, 201)
	f := c.do("POST", "/v1/funcionarios", map[string]any{"nome": "Leitora", "email": "leitora@vinculo.nitrous.test", "lojas": []string{loja},
		"acesso": map[string]any{"permitir": true, "grupo_id": g.M()["id"], "senha": "leitora-123"}})
	expect(t, f, 201)
	lg := h.anon().do("POST", "/v1/auth/login", map[string]any{"email": "leitora@vinculo.nitrous.test", "senha": "leitora-123"})
	expect(t, lg, 200)
	leitor := &client{h: h, token: lg.M()["access_token"].(string)}
	id := r.M()["id"].(string)
	expect(t, leitor.do("DELETE", "/v1/fiscal/transacoes-pagamento/"+id, nil), 403)
	expect(t, c.do("DELETE", "/v1/fiscal/transacoes-pagamento/"+id, nil), 204)
	expect(t, c.do("DELETE", "/v1/fiscal/transacoes-pagamento/"+id, nil), 404)
}

// ROB-30: a situação (livre/vinculada) e o dia da criação filtram na API, junto com a paginação (a tela pagina no toque e
// filtrava no navegador só o que já tinha carregado).
func TestFiscalTransacoesPagamentoFiltros(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado Vinculo Filtros")
	x := montarFiscal(t, c)
	ctx := context.Background()

	antiga := novaTransacaoPagamento(t, c, nil)["id"].(string)
	presa := novaTransacaoPagamento(t, c, map[string]any{"id_transacao": "boleto-0009", "meio": "15"})["id"].(string)
	// a antiga foi criada há 10 dias; a presa está numa nota em transmissão, que a segura
	if _, err := h.db.Sys.Exec(ctx, `UPDATE fiscal_transacoes_pagamento SET created_at = now() - interval '10 days' WHERE id = $1`, antiga); err != nil {
		t.Fatal(err)
	}
	nota := notaBody(x, "Venda de mercadoria", destCompleto, "3", "20,00")
	nota["pagamentos"] = []map[string]any{{"meio": "15", "valor": "60.00", "transacao_id": presa}}
	rn := c.do("POST", "/v1/fiscal/nfe", nota)
	expect(t, rn, 201)
	if _, err := h.db.Sys.Exec(ctx, `UPDATE notas_fiscais SET transmitindo_desde = now() WHERE id = $1`, rn.M()["id"].(string)); err != nil {
		t.Fatal(err)
	}

	corte := diaRelogio(-5)
	ids := func(q string) (int, []string) {
		t.Helper()
		var lista struct {
			Total int
			Items []struct{ ID string }
		}
		r := c.do("GET", "/v1/fiscal/transacoes-pagamento?"+q, nil)
		expect(t, r, 200)
		r.JSON(&lista)
		out := []string{}
		for _, it := range lista.Items {
			out = append(out, it.ID)
		}
		return lista.Total, out
	}
	casos := []struct {
		q    string
		quer string
	}{
		{"situacao=livre", antiga},
		{"situacao=vinculada", presa},
		{"situacao=livre&per_page=1&page=1", antiga},
		{"de=" + corte, presa},
		{"ate=" + corte, antiga},
		{"situacao=vinculada&ate=" + corte, ""},
	}
	for _, k := range casos {
		total, got := ids(k.q)
		if k.quer == "" {
			if total != 0 || len(got) != 0 {
				t.Fatalf("%s: esperava vazio, veio %d %v", k.q, total, got)
			}
			continue
		}
		if total != 1 || len(got) != 1 || got[0] != k.quer {
			t.Fatalf("%s: esperava só %s, veio %d %v", k.q, k.quer, total, got)
		}
	}
	if total, _ := ids(""); total != 2 {
		t.Fatalf("sem filtro: %d", total)
	}
	expect(t, c.do("GET", "/v1/fiscal/transacoes-pagamento?de=31/12/2026", nil), 422)
	expect(t, c.do("GET", "/v1/fiscal/transacoes-pagamento?situacao=outra", nil), 422)
}

func TestIsolamentoTransacoesPagamento(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Vinculo A")
	b, _ := h.empresa("Vinculo B")
	xa := montarFiscal(t, a)
	xb := montarFiscal(t, b)
	ta := novaTransacaoPagamento(t, a, nil)["id"].(string)
	var lista struct{ Total int }
	b.do("GET", "/v1/fiscal/transacoes-pagamento", nil).JSON(&lista)
	if lista.Total != 0 {
		t.Fatal("B viu transações da A")
	}
	expect(t, b.do("DELETE", "/v1/fiscal/transacoes-pagamento/"+ta, nil), 404)
	// a B não aponta a transação da A no pagamento da nota
	nota := notaBody(xb, "Venda de mercadoria", destCompleto, "3", "20,00")
	nota["pagamentos"] = []map[string]any{{"meio": "17", "valor": "60.00", "transacao_id": ta}}
	expect(t, b.do("POST", "/v1/fiscal/nfe", nota), 422)
	_ = xa
	ctx := context.Background()
	var tenantB, lojaB string
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM tenants WHERE nome = 'Vinculo B'`).Scan(&tenantB)
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM lojas WHERE tenant_id = $1`, tenantB).Scan(&lojaB)
	var lojaA string
	h.db.Sys.QueryRow(ctx, `SELECT loja_id::text FROM fiscal_transacoes_pagamento WHERE id = $1`, ta).Scan(&lojaA)
	// FK composta: transação da B não aponta para loja da A
	_, err := h.db.Sys.Exec(ctx, `INSERT INTO fiscal_transacoes_pagamento (tenant_id, loja_id, id_transacao, tp_meio_pgto, cnpj_receb, cnpj_base_psp) VALUES ($1, $2, 'tx-cruzada', '17', $3, $4)`, tenantB, lojaA, cnpjRecebedorVinculo, basePSPVinculo)
	if err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta da loja deveria barrar: %v", err)
	}
	var n int
	if err := h.db.App.QueryRow(ctx, `SELECT count(*) FROM fiscal_transacoes_pagamento`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("RLS falhou em fiscal_transacoes_pagamento: %d linhas sem tenant (%v)", n, err)
	}
}

// X-36: com a chave da loja desligada (padrão) a nota sai sem YC mesmo com transação apontada; ligada, o XML oficial leva o grupo
// gPgtoVinc, preserva o pagamento YA e passa no XSD. A mesma transação não vincula duas notas autorizadas.
func TestFiscalVinculoPagamentoNoXML(t *testing.T) {
	var ultimo atomicXML
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		b, _ := io.ReadAll(req.Body)
		corpo := string(b)
		res := ""
		if strings.Contains(corpo, "<enviNFe") {
			ultimo.set(corpo)
			m := reChaveNoXML.FindStringSubmatch(corpo)
			if m == nil {
				t.Errorf("lote sem a chave: %s", corpo)
				return
			}
			res = fmt.Sprintf(`<retEnviNFe xmlns="http://www.portalfiscal.inf.br/nfe" versao="4.00"><cStat>104</cStat><xMotivo>Lote processado</xMotivo><protNFe versao="4.00"><infProt><tpAmb>2</tpAmb><cStat>100</cStat><xMotivo>Autorizado</xMotivo><chNFe>%s</chNFe><dhRecbto>%s</dhRecbto><nProt>135260000000001</nProt></infProt></protNFe></retEnviNFe>`, m[1], time.Now().Add(-5*time.Second).Format("2006-01-02T15:04:05-07:00"))
		}
		w.Header().Set("Content-Type", "application/soap+xml")
		fmt.Fprintf(w, `<s:Envelope xmlns:s="http://www.w3.org/2003/05/soap-envelope"><s:Body>%s</s:Body></s:Envelope>`, res)
	}))
	defer srv.Close()
	schemas, err := filepath.Abs("../fiscal/sefaz/schemas")
	if err != nil {
		t.Fatal(err)
	}
	schemasMinimos(t)
	roots := x509.NewCertPool()
	roots.AddCert(srv.Certificate())
	fab := func(sc sefaz.Config) (fiscal.Emissor, error) {
		sc.DiretorioSchemas = schemas
		sc.Raizes = roots
		sc.URLs = map[string]string{}
		for _, s := range []string{"Autorizacao", "RetAutorizacao", "Consulta", "Evento", "Inutilizacao", "Status"} {
			sc.URLs[s] = srv.URL
		}
		return sefaz.Novo(sc)
	}
	h, c, x := cenarioEmissao(t, "Mercado Vinculo XML", fab, false)
	tr := novaTransacaoPagamento(t, c, nil)["id"].(string)

	emitir := func(transacao string) (string, string) {
		nota := notaBody(x, "Venda de mercadoria", destCompleto, "3", "20,00")
		nota["pagamentos"] = []map[string]any{{"meio": "17", "valor": "60.00", "transacao_id": transacao}}
		r := c.do("POST", "/v1/fiscal/nfe", nota)
		expect(t, r, 201)
		id := r.M()["id"].(string)
		r = c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil)
		return id, string(r.Body)
	}
	// chave desligada: sem YC
	id, corpo := emitir(tr)
	if !strings.Contains(corpo, `"status":"autorizada"`) {
		t.Fatalf("nota sem vínculo não autorizou: %s", corpo)
	}
	if xml := ultimo.get(); strings.Contains(xml, "gPgtoVinc") || !strings.Contains(xml, "<tPag>17</tPag>") {
		t.Fatalf("chave desligada não pode gerar YC: %.800s", xml)
	}
	// ouro: com a chave desligada o XML é idêntico (fora chave, número, data e assinatura) ao da nota sem transação apontada
	xmlComTransacao := normalizarXMLVinculo(ultimo.get())
	semTransacao := notaBody(x, "Venda de mercadoria", destCompleto, "3", "20,00")
	semTransacao["pagamentos"] = []map[string]any{{"meio": "17", "valor": "60.00"}}
	rs := c.do("POST", "/v1/fiscal/nfe", semTransacao)
	expect(t, rs, 201)
	if rr := c.do("POST", "/v1/fiscal/nfe/"+rs.M()["id"].(string)+"/emitir", nil); !strings.Contains(string(rr.Body), `"status":"autorizada"`) {
		t.Fatalf("nota sem transação não autorizou: %s", rr.Body)
	}
	if xmlSem := normalizarXMLVinculo(ultimo.get()); xmlSem != xmlComTransacao {
		i := 0
		for i < len(xmlSem) && i < len(xmlComTransacao) && xmlSem[i] == xmlComTransacao[i] {
			i++
		}
		ini := max(i-80, 0)
		t.Fatalf("com a chave desligada o XML mudou em %d:\n%.300s\n%.300s", i, xmlSem[ini:], xmlComTransacao[ini:])
	}
	_ = id
	// liga a chave: o YC entra, o YA continua
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"vincular_pagamento": true})), 200)
	// a transação já está numa nota autorizada: a segunda não pode usá-la
	nova := novaTransacaoPagamento(t, c, map[string]any{"id_transacao": "boleto-0001", "meio": "15"})["id"].(string)
	if _, corpo = emitir(tr); strings.Contains(corpo, `"status":"autorizada"`) {
		t.Fatalf("a mesma transação vinculou duas notas: %s", corpo)
	}
	if _, corpo = emitir(nova); !strings.Contains(corpo, `"status":"autorizada"`) {
		t.Fatalf("nota com vínculo não autorizou (XSD oficial?): %s", corpo)
	}
	xml := ultimo.get()
	if !strings.Contains(xml, `<gPgtoVinc><gPgto nPag="1" idTransacao="boleto-0001"><tpMeioPgto>15</tpMeioPgto><CNPJReceb>`+cnpjRecebedorVinculo+`</CNPJReceb><CNPJBasePSP>`+basePSPVinculo+`</CNPJBasePSP></gPgto></gPgtoVinc>`) ||
		!strings.Contains(xml, "<detPag><tPag>17</tPag>") {
		t.Fatalf("XML com vínculo: %.1500s", xml)
	}
	// transação em nota autorizada não se exclui
	expect(t, c.do("DELETE", "/v1/fiscal/transacoes-pagamento/"+nova, nil), 409)
	// o erro aponta o campo do pagamento
	_, corpo = emitir(tr)
	if !strings.Contains(corpo, "pagamentos[0].transacao_id") || !strings.Contains(corpo, "já está vinculada") {
		t.Fatalf("erro sem o ponteiro do campo: %s", corpo)
	}
	// nota cancelada libera a transação: exclui (e reutilizaria)
	ctx := context.Background()
	if _, err := h.db.Sys.Exec(ctx, `UPDATE notas_fiscais SET status = 'cancelada' WHERE pagamentos @> jsonb_build_array(jsonb_build_object('transacao_id', $1::text))`, nova); err != nil {
		t.Fatal(err)
	}
	expect(t, c.do("DELETE", "/v1/fiscal/transacoes-pagamento/"+nova, nil), 204)
	// nota em transmissão (processando) segura a transação: outra nota não a usa e ela não se exclui
	t3 := novaTransacaoPagamento(t, c, map[string]any{"id_transacao": "boleto-0003", "meio": "15"})["id"].(string)
	nota := notaBody(x, "Venda de mercadoria", destCompleto, "3", "20,00")
	nota["pagamentos"] = []map[string]any{{"meio": "15", "valor": "60.00", "transacao_id": t3}}
	ra := c.do("POST", "/v1/fiscal/nfe", nota)
	expect(t, ra, 201)
	if _, err := h.db.Sys.Exec(ctx, `UPDATE notas_fiscais SET transmitindo_desde = now() WHERE id = $1`, ra.M()["id"].(string)); err != nil {
		t.Fatal(err)
	}
	if _, corpo = emitir(t3); strings.Contains(corpo, `"status":"autorizada"`) || !strings.Contains(corpo, "já está vinculada") {
		t.Fatalf("transação de nota em transmissão foi reutilizada: %s", corpo)
	}
	expect(t, c.do("DELETE", "/v1/fiscal/transacoes-pagamento/"+t3, nil), 409)
	// transação apagada entre o rascunho e a emissão: erro no campo
	if _, err := h.db.Sys.Exec(ctx, `UPDATE notas_fiscais SET transmitindo_desde = NULL WHERE id = $1`, ra.M()["id"].(string)); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Sys.Exec(ctx, `DELETE FROM fiscal_transacoes_pagamento WHERE id = $1`, t3); err != nil {
		t.Fatal(err)
	}
	rr := c.do("POST", "/v1/fiscal/nfe/"+ra.M()["id"].(string)+"/emitir", nil)
	if !strings.Contains(string(rr.Body), "pagamentos[0].transacao_id") || !strings.Contains(string(rr.Body), "não existe mais") {
		t.Fatalf("transação apagada: %s", rr.Body)
	}
}

var reVariaveisXML = regexp.MustCompile(`(?s)Id="NFe\d+"|<idLote>\d+</idLote>|<cNF>\d+</cNF>|<cDV>\d</cDV>|<nNF>\d+</nNF>|<dhEmi>[^<]*</dhEmi>|<dhSaiEnt>[^<]*</dhSaiEnt>|<Signature.*?</Signature>`)

// normalizarXMLVinculo tira do lote o que muda de nota para nota (chave, número, data, assinatura) para comparar o restante byte a byte.
func normalizarXMLVinculo(x string) string { return reVariaveisXML.ReplaceAllString(x, "·") }
