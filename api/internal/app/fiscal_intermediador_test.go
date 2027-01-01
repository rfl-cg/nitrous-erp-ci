package app_test

import (
	"context"
	"crypto/x509"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/fiscal/sefaz"
)

const (
	cnpjIntermediador  = "03007331000141"
	cnpjIntermediadorB = "11222333000181"
)

func novoIntermediador(t *testing.T, c *client, nome, cnpj, id string) map[string]any {
	t.Helper()
	r := c.do("POST", "/v1/fiscal/intermediadores", map[string]any{"nome": nome, "cnpj": cnpj, "id_cad_int_tran": id, "canal": "mercado_livre"})
	expect(t, r, 201)
	return r.M()
}

func notaComIntermediador(x cenarioFiscal, extra map[string]any) map[string]any {
	b := notaBody(x, "Venda de mercadoria", destCompleto, "3", "20,00")
	for k, v := range extra {
		b[k] = v
	}
	return b
}

type atomicXML struct {
	mu sync.Mutex
	v  string
}

func (a *atomicXML) set(s string) { a.mu.Lock(); a.v = s; a.mu.Unlock() }
func (a *atomicXML) get() string  { a.mu.Lock(); defer a.mu.Unlock(); return a.v }

// CV-02: cadastro de intermediadores e coerência de indPres x indIntermed na nota.
func TestFiscalIntermediadorCadastroENota(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado Intermediador")
	x := montarFiscal(t, c)

	// cadastro: validações, duplicidade, edição e exclusão
	expect(t, c.do("POST", "/v1/fiscal/intermediadores", map[string]any{"nome": "ML", "cnpj": "123", "id_cad_int_tran": "VEND-1"}), 422)
	expect(t, c.do("POST", "/v1/fiscal/intermediadores", map[string]any{"nome": "ML", "cnpj": cnpjIntermediador, "id_cad_int_tran": "X"}), 422)
	expect(t, c.do("POST", "/v1/fiscal/intermediadores", map[string]any{"nome": " ", "cnpj": cnpjIntermediador, "id_cad_int_tran": "VEND-1"}), 422)
	ml := novoIntermediador(t, c, "Mercado Livre", "03.007.331/0001-41", "VEND-1")
	if ml["cnpj"] != cnpjIntermediador || ml["em_notas"].(float64) != 0 || ml["canal"] != "mercado_livre" {
		t.Fatalf("intermediador criado: %v", ml)
	}
	expect(t, c.do("POST", "/v1/fiscal/intermediadores", map[string]any{"nome": "Mercado Livre", "cnpj": cnpjIntermediadorB, "id_cad_int_tran": "VEND-2"}), 422)
	expect(t, c.do("POST", "/v1/fiscal/intermediadores", map[string]any{"nome": "ML 2", "cnpj": cnpjIntermediador, "id_cad_int_tran": "VEND-1"}), 422)
	shopee := novoIntermediador(t, c, "Shopee", cnpjIntermediadorB, "LOJA-77")
	var lista struct {
		Total int
		Items []map[string]any
	}
	c.do("GET", "/v1/fiscal/intermediadores?q=shop", nil).JSON(&lista)
	if lista.Total != 1 || lista.Items[0]["nome"] != "Shopee" {
		t.Fatalf("busca: %+v", lista)
	}
	id := ml["id"].(string)
	r := c.do("PUT", "/v1/fiscal/intermediadores/"+id, map[string]any{"nome": "Mercado Livre", "cnpj": cnpjIntermediador, "id_cad_int_tran": "VEND-1", "canal": "", "versao": ml["atualizado_em"]})
	expect(t, r, 200)
	expect(t, c.do("GET", "/v1/fiscal/intermediadores/"+uuid.NewString(), nil), 404)

	// indPres 0 e 5 (B25c-20, rejeição 435): o indicador é proibido
	r = c.do("POST", "/v1/fiscal/nfe", notaComIntermediador(x, map[string]any{"presenca": 0, "ind_intermed": 0}))
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "ind_intermed") {
		t.Fatalf("o erro deve apontar o campo: %s", r.Body)
	}
	expect(t, c.do("POST", "/v1/fiscal/nfe", notaComIntermediador(x, map[string]any{"presenca": 5, "ind_intermed": 1, "intermediador_id": id})), 422)
	// indPres 0 e 5 sem indicador: nada é informado
	for _, p := range []int{0, 5} {
		r = c.do("POST", "/v1/fiscal/nfe", notaComIntermediador(x, map[string]any{"presenca": p}))
		expect(t, r, 201)
		if r.M()["ind_intermed"] != nil {
			t.Fatalf("indPres %d não informa indIntermed: %s", p, r.Body)
		}
	}
	// presencial (indPres 1), saída normal, sem indicador: assume 0 (B25c-10, rejeição 434)
	r = c.do("POST", "/v1/fiscal/nfe", notaComIntermediador(x, map[string]any{"presenca": 1}))
	expect(t, r, 201)
	if r.M()["ind_intermed"] == nil || r.M()["ind_intermed"].(float64) != 0 {
		t.Fatalf("padrão no presencial de saída normal é 0: %s", r.Body)
	}
	// presencial pode informar o marketplace
	r = c.do("POST", "/v1/fiscal/nfe", notaComIntermediador(x, map[string]any{"presenca": 1, "intermediador_id": id}))
	expect(t, r, 201)
	if r.M()["ind_intermed"].(float64) != 1 {
		t.Fatalf("presencial com intermediador: %s", r.Body)
	}
	// finalidade complementar (2): sem padrão
	r = c.do("POST", "/v1/fiscal/nfe", notaComIntermediador(x, map[string]any{"presenca": 1, "finalidade": 2}))
	if r.Status == 201 && r.M()["ind_intermed"] != nil {
		t.Fatalf("finalidade 2 não assume indIntermed: %s", r.Body)
	}
	// CFOP da exceção em todos os itens: sem padrão
	r = c.do("POST", "/v1/fiscal/nfe", func() map[string]any {
		b := notaComIntermediador(x, map[string]any{"presenca": 1})
		b["itens"].([]map[string]any)[0]["cfop"] = "5258"
		return b
	}())
	expect(t, r, 201)
	if r.M()["ind_intermed"] != nil {
		t.Fatalf("CFOP 5258 dispensa indIntermed: %s", r.Body)
	}
	// não presencial sem indicador: assume 0 (site próprio)
	r = c.do("POST", "/v1/fiscal/nfe", notaComIntermediador(x, map[string]any{"presenca": 2}))
	expect(t, r, 201)
	if r.M()["ind_intermed"] == nil || r.M()["ind_intermed"].(float64) != 0 {
		t.Fatalf("padrão em operação não presencial é 0: %s", r.Body)
	}
	// incoerências do indicador 1 e do 0
	expect(t, c.do("POST", "/v1/fiscal/nfe", notaComIntermediador(x, map[string]any{"presenca": 2, "ind_intermed": 1})), 422)
	expect(t, c.do("POST", "/v1/fiscal/nfe", notaComIntermediador(x, map[string]any{"presenca": 2, "ind_intermed": 0, "intermediador_id": id})), 422)
	expect(t, c.do("POST", "/v1/fiscal/nfe", notaComIntermediador(x, map[string]any{"presenca": 2, "ind_intermed": 1, "intermediador_id": uuid.NewString()})), 422)
	expect(t, c.do("POST", "/v1/fiscal/nfe", notaComIntermediador(x, map[string]any{"presenca": 2, "ind_intermed": 1, "intermediador_id": id, "id_cad_int_tran": "X"})), 422)
	expect(t, c.do("POST", "/v1/fiscal/nfe", notaComIntermediador(x, map[string]any{"presenca": 2, "ind_intermed": 2})), 422)

	// indicador 1: o intermediador vira vínculo e cópia; só o intermediador_id já basta
	r = c.do("POST", "/v1/fiscal/nfe", notaComIntermediador(x, map[string]any{"presenca": 2, "intermediador_id": id}))
	expect(t, r, 201)
	n := r.M()
	if n["ind_intermed"].(float64) != 1 || n["intermediador_id"] != id || n["intermediador_cnpj"] != cnpjIntermediador || n["id_cad_int_tran"] != "VEND-1" || n["intermediador_nome"] != "Mercado Livre" {
		t.Fatalf("nota com intermediador: %s", r.Body)
	}
	nid := n["id"].(string)
	// identificador próprio da nota
	r = c.do("PUT", "/v1/fiscal/nfe/"+nid, notaComIntermediador(x, map[string]any{"presenca": 3, "ind_intermed": 1, "intermediador_id": id, "id_cad_int_tran": "OUTRO-99", "versao": n["atualizado_em"]}))
	expect(t, r, 200)
	if r.M()["id_cad_int_tran"] != "OUTRO-99" || r.M()["presenca"].(float64) != 3 {
		t.Fatalf("identificador próprio: %s", r.Body)
	}
	// trocar para «não se aplica» (indPres 0) exige limpar o indicador
	expect(t, c.do("PUT", "/v1/fiscal/nfe/"+nid, notaComIntermediador(x, map[string]any{"presenca": 0, "ind_intermed": 1, "intermediador_id": id})), 422)
	var guardada map[string]any
	c.do("GET", "/v1/fiscal/nfe/"+nid, nil).JSON(&guardada)
	if guardada["ind_intermed"].(float64) != 1 {
		t.Fatalf("a nota rejeitada pela validação não pode mudar: %v", guardada)
	}
	// duplicar leva o intermediador junto
	r = c.do("POST", "/v1/fiscal/nfe/"+nid+"/duplicar", nil)
	expect(t, r, 201)
	if r.M()["intermediador_id"] != id || r.M()["ind_intermed"].(float64) != 1 {
		t.Fatalf("duplicada: %s", r.Body)
	}

	// em uso: não exclui; sem uso: exclui
	c.do("GET", "/v1/fiscal/intermediadores/"+id, nil).JSON(&ml)
	if ml["em_notas"].(float64) < 2 {
		t.Fatalf("em_notas: %v", ml)
	}
	expect(t, c.do("DELETE", "/v1/fiscal/intermediadores/"+id, nil), 409)
	expect(t, c.do("DELETE", "/v1/fiscal/intermediadores/"+shopee["id"].(string), nil), 204)
	_ = h
}

func TestIsolamentoIntermediadores(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Interm A")
	bc, _ := h.empresa("Interm B")
	xa := montarFiscal(t, a)
	xb := montarFiscal(t, bc)
	ia := novoIntermediador(t, a, "Mercado Livre", cnpjIntermediador, "VEND-A")["id"].(string)
	var lista struct{ Total int }
	bc.do("GET", "/v1/fiscal/intermediadores", nil).JSON(&lista)
	if lista.Total != 0 {
		t.Fatal("B viu intermediadores da A")
	}
	expect(t, bc.do("GET", "/v1/fiscal/intermediadores/"+ia, nil), 404)
	expect(t, bc.do("PUT", "/v1/fiscal/intermediadores/"+ia, map[string]any{"nome": "X", "cnpj": cnpjIntermediador, "id_cad_int_tran": "VEND-A"}), 404)
	expect(t, bc.do("DELETE", "/v1/fiscal/intermediadores/"+ia, nil), 404)
	// a B não usa o intermediador da A na nota
	expect(t, bc.do("POST", "/v1/fiscal/nfe", notaComIntermediador(xb, map[string]any{"presenca": 2, "intermediador_id": ia})), 422)
	// mesmo nome e CNPJ em outra empresa é permitido
	novoIntermediador(t, bc, "Mercado Livre", cnpjIntermediador, "VEND-A")

	ctx := context.Background()
	nota := notaComIntermediador(xa, map[string]any{"presenca": 2, "intermediador_id": ia})
	r := a.do("POST", "/v1/fiscal/nfe", nota)
	expect(t, r, 201)
	var tenantB, lojaB string
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM tenants WHERE nome = 'Interm B'`).Scan(&tenantB)
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM lojas WHERE tenant_id = $1`, tenantB).Scan(&lojaB)
	// FK composta: nota da B não aponta para intermediador da A
	_, err := h.db.Sys.Exec(ctx, `INSERT INTO notas_fiscais (id, tenant_id, loja_id, modelo, numero, token, intermediador_id, emissao) VALUES (gen_random_uuid(), $1, $2, 55, 97, 'tok-iso-int', $3, now())`, tenantB, lojaB, ia)
	if err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta do intermediador deveria barrar: %v", err)
	}
	var n int
	if err := h.db.App.QueryRow(ctx, `SELECT count(*) FROM fiscal_intermediadores`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("RLS falhou em fiscal_intermediadores: %d linhas sem tenant (%v)", n, err)
	}
}

// CV-02: o XML emitido pelo motor real passa nos XSD oficiais com indIntermed 0 e 1 e traz infIntermed só com 1.
func TestFiscalIntermediadorXMLNoMotor(t *testing.T) {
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
	schemasMinimos(t) // pula o teste sem xmllint (a CI exige)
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
	_, c, x := cenarioEmissao(t, "Mercado Interm XML", fab, false)
	ml := novoIntermediador(t, c, "Mercado Livre", cnpjIntermediador, "VEND-1")["id"].(string)

	emitir := func(extra map[string]any) string {
		r := c.do("POST", "/v1/fiscal/nfe", notaComIntermediador(x, extra))
		expect(t, r, 201)
		id := r.M()["id"].(string)
		r = c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil)
		expect(t, r, 200)
		if r.M()["status"] != "autorizada" {
			t.Fatalf("o XSD oficial reprovou ou a nota não foi autorizada: %s", r.Body)
		}
		return ultimo.get()
	}
	xml := emitir(map[string]any{"presenca": 2, "ind_intermed": 0})
	if !strings.Contains(xml, "<indPres>2</indPres><indIntermed>0</indIntermed>") || strings.Contains(xml, "infIntermed") {
		t.Fatalf("indIntermed 0: %.600s", xml)
	}
	xml = emitir(map[string]any{"presenca": 2, "intermediador_id": ml})
	if !strings.Contains(xml, "<indPres>2</indPres><indIntermed>1</indIntermed>") ||
		!strings.Contains(xml, "<infIntermed><CNPJ>"+cnpjIntermediador+"</CNPJ><idCadIntTran>VEND-1</idCadIntTran></infIntermed>") {
		t.Fatalf("indIntermed 1: %.600s", xml)
	}
	// presencial de saída normal: B25c-10 exige indIntermed 0
	xml = emitir(map[string]any{"presenca": 1})
	if !strings.Contains(xml, "<indPres>1</indPres><indIntermed>0</indIntermed>") || strings.Contains(xml, "infIntermed") {
		t.Fatalf("presencial: %.600s", xml)
	}
	// indPres 0 e 5: o campo não existe (B25c-20)
	for _, p := range []int{0, 5} {
		xml = emitir(map[string]any{"presenca": p})
		if strings.Contains(xml, "indIntermed") || strings.Contains(xml, "infIntermed") {
			t.Fatalf("indPres %d: %.600s", p, xml)
		}
	}
	// NFC-e (modelo 65): o rascunho presencial de saída normal já nasce com indIntermed 0 (o XML da NFC-e é coberto em sefaz.TestXSDOficialNFCe)
	corpo := notaBody(x, "Venda balcão", nil, "2", "20")
	corpo["pagamentos"] = []map[string]any{{"meio": "01", "valor": "40.00"}}
	r := c.do("POST", "/v1/fiscal/nfce", corpo)
	expect(t, r, 201)
	if r.M()["ind_intermed"] == nil || r.M()["ind_intermed"].(float64) != 0 {
		t.Fatalf("NFC-e presencial: %s", r.Body)
	}
}
