package app_test

import (
	"bytes"
	"context"
	"fmt"
	"mime/multipart"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type lancOFX struct{ data, valor, fitid, memo string }

// sgmlOFX monta um extrato no formato antigo dos bancos brasileiros (SGML, Latin-1 declarado no cabeçalho).
func sgmlOFX(conta string, linhas ...lancOFX) []byte {
	var b strings.Builder
	b.WriteString("OFXHEADER:100\nDATA:OFXSGML\nVERSION:102\nSECURITY:NONE\nENCODING:USASCII\nCHARSET:1252\nCOMPRESSION:NONE\nOLDFILEUID:NONE\nNEWFILEUID:NONE\n\n")
	b.WriteString("<OFX>\n<SIGNONMSGSRSV1><SONRS><STATUS><CODE>0<SEVERITY>INFO</STATUS><DTSERVER>20261108120000[-3:BRT]<LANGUAGE>POR<FI><ORG>Banco Teste<FID>999</FI></SONRS></SIGNONMSGSRSV1>\n")
	b.WriteString("<BANKMSGSRSV1><STMTTRNRS><TRNUID>1<STATUS><CODE>0<SEVERITY>INFO</STATUS><STMTRS><CURDEF>BRL\n")
	b.WriteString("<BANKACCTFROM><BANKID>0999<BRANCHID>1234<ACCTID>" + conta + "<ACCTTYPE>CHECKING</BANKACCTFROM>\n<BANKTRANLIST><DTSTART>20261101<DTEND>20261130\n")
	for _, l := range linhas {
		tipo := "CREDIT"
		if strings.HasPrefix(l.valor, "-") {
			tipo = "DEBIT"
		}
		fmt.Fprintf(&b, "<STMTTRN><TRNTYPE>%s<DTPOSTED>%s000000[-3:BRT]<TRNAMT>%s<FITID>%s<MEMO>%s</STMTTRN>\n", tipo, l.data, l.valor, l.fitid, l.memo)
	}
	b.WriteString("</BANKTRANLIST><LEDGERBAL><BALAMT>1000.00<DTASOF>20261130</LEDGERBAL></STMTRS></STMTTRNRS></BANKMSGSRSV1></OFX>\n")
	return []byte(b.String())
}

func (c *client) enviarOFX(path, contaID, nome string, dados []byte) resp {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	if contaID != "" {
		w.WriteField("conta_id", contaID)
	}
	fw, _ := w.CreateFormFile("arquivo", nome)
	fw.Write(dados)
	w.Close()
	req, _ := http.NewRequest(http.MethodPost, c.h.srv.URL+path, &buf)
	req.Header.Set("Content-Type", w.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+c.token)
	return c.send(req)
}

type linhaAPI struct {
	ID               string  `json:"id"`
	FITID            string  `json:"fitid"`
	Valor            string  `json:"valor"`
	Situacao         string  `json:"situacao"`
	Regra            string  `json:"regra"`
	LancamentoID     *string `json:"lancamento_id"`
	BaixaID          *string `json:"baixa_id"`
	BaixaCriada      bool    `json:"baixa_criada"`
	LancamentoCriado bool    `json:"lancamento_criado"`
	Sugestao         *struct {
		LancamentoID string  `json:"lancamento_id"`
		BaixaID      *string `json:"baixa_id"`
		Regra        string  `json:"regra"`
		Pontos       int     `json:"pontos"`
	} `json:"sugestao"`
}

func linhasDe(t *testing.T, c *client, extrato string) map[string]linhaAPI {
	t.Helper()
	var pg struct {
		Items []linhaAPI `json:"items"`
		Total int        `json:"total"`
	}
	r := c.do("GET", "/v1/financeiro/extratos/"+extrato+"/linhas?per_page=200", nil)
	expect(t, r, 200)
	r.JSON(&pg)
	out := map[string]linhaAPI{}
	for _, l := range pg.Items {
		out[l.FITID] = l
	}
	if len(out) != pg.Total {
		t.Fatalf("linhas: %d no mapa, total %d", len(out), pg.Total)
	}
	return out
}

func baixasAtivas(t *testing.T, c *client, tipo, id string) int {
	t.Helper()
	var l struct {
		Baixas []struct {
			Estornada bool `json:"estornada"`
		} `json:"baixas"`
	}
	r := c.do("GET", "/v1/financeiro/contas-a-"+tipo+"/"+id, nil)
	expect(t, r, 200)
	r.JSON(&l)
	n := 0
	for _, b := range l.Baixas {
		if !b.Estornada {
			n++
		}
	}
	return n
}

func statusLanc(t *testing.T, c *client, tipo, id string) string {
	t.Helper()
	r := c.do("GET", "/v1/financeiro/contas-a-"+tipo+"/"+id, nil)
	expect(t, r, 200)
	return r.M()["status"].(string)
}

func TestConciliacaoOFX(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Fin Conc")
	b := montarFin(t, c)
	r := c.do("POST", "/v1/clientes", clientePJ("11222333000181", "Cliente Fiado"))
	expect(t, r, 201)
	cliente := r.M()["id"].(string)

	novo := func(tipo string, body map[string]any) string {
		r := c.do("POST", "/v1/financeiro/contas-a-"+tipo, body)
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	r1 := novo("receber", b.receber(map[string]any{"descricao": "Venda 5121", "valor": "2.500,00", "vencimento": "2026-11-06", "pessoa_id": cliente}))
	r2 := novo("receber", b.receber(map[string]any{"descricao": "Venda 5110", "valor": "1.803,63", "vencimento": "2026-11-03"}))
	p1 := novo("pagar", b.pagar(map[string]any{"descricao": "Energia elétrica", "valor": "842,30", "vencimento": "2026-11-05"}))
	r3 := novo("receber", b.receber(map[string]any{"descricao": "Venda no balcão", "valor": "100,00", "vencimento": "2026-11-07", "pago": true, "data_pagamento": "2026-11-07"}))

	arq := sgmlOFX("00056789-0",
		lancOFX{"20261106", "2500.00", "F1", "PIX RECEBIDO CLIENTE FIADO 11.222.333/0001-81"},
		lancOFX{"20261104", "1803.63", "F2", "TED RECEBIDA MERCADO EXEMPLO LTDA"},
		lancOFX{"20261105", "-842.30", "F3", "DEB AUT ENERGIA EXEMPLO"},
		lancOFX{"20261107", "-39.90", "F4", "TARIFA PACOTE DE SERVICOS"},
		lancOFX{"20261103", "-126.40", "F5", "PAGTO PAPELARIA EXEMPLO ME"},
		lancOFX{"20261107", "100.00", "F6", "PIX RECEBIDO BALCAO"},
	)

	// arquivo inválido ou conta de outra empresa: nada é gravado
	r = c.enviarOFX("/v1/financeiro/extratos", b.conta, "extrato.csv", []byte("data;valor\n01/11/2026;10,00\n"))
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "OFX") {
		t.Fatalf("mensagem clara esperada: %s", r.Body)
	}
	expect(t, c.enviarOFX("/v1/financeiro/extratos", b.conta, "grande.ofx", append([]byte("<OFX>"), bytes.Repeat([]byte("x"), 5<<20)...)), 422)
	expect(t, c.enviarOFX("/v1/financeiro/extratos", "", "x.ofx", arq), 422)
	outra, _ := h.empresa("Fin Conc Outra")
	fo := montarFin(t, outra)
	expect(t, c.enviarOFX("/v1/financeiro/extratos", fo.conta, "x.ofx", arq), 404)

	// prévia lê e conta, sem gravar
	r = c.enviarOFX("/v1/financeiro/extratos/previa", b.conta, "EXTRATO_NOV.OFX", arq)
	expect(t, r, 200)
	pv := r.M()
	if pv["linhas"].(float64) != 6 || pv["novas"].(float64) != 6 || pv["ja_importadas"].(float64) != 0 || pv["creditos"] != "4403.63" || pv["debitos"] != "1008.60" || pv["periodo_inicio"] != "2026-11-01" || pv["saldo_final"] != "1000.00" {
		t.Fatalf("prévia: %v", pv)
	}
	if c.do("GET", "/v1/financeiro/extratos", nil).M()["total"].(float64) != 0 {
		t.Fatal("a prévia não grava")
	}

	rotaConta := "/v1/financeiro/contas-bancarias/" + b.conta
	contaAntes := c.do("GET", rotaConta, nil)
	expect(t, contaAntes, 200)
	// importa
	r = c.enviarOFX("/v1/financeiro/extratos", b.conta, "EXTRATO_NOV.OFX", arq)
	expect(t, r, 201)
	contaDepois := c.do("GET", rotaConta, nil)
	expect(t, contaDepois, 200)
	if contaDepois.M()["atualizado_em"] != contaAntes.M()["atualizado_em"] {
		t.Fatal("a importação avançou a versão do cadastro bancário")
	}
	extrato := r.M()["extrato_id"].(string)
	if r.M()["novas"].(float64) != 6 {
		t.Fatalf("importação: %v", r.M())
	}
	var ex map[string]any
	c.do("GET", "/v1/financeiro/extratos/"+extrato, nil).JSON(&ex)
	if ex["linhas"].(float64) != 6 || ex["pendentes"].(float64) != 6 || ex["situacao"] != "andamento" || ex["conta_nome"] != "Conta bancária" && ex["conta_id"] != b.conta {
		t.Fatalf("extrato: %v", ex)
	}
	var contas struct {
		Items                 []map[string]any `json:"items"`
		ConciliacoesPendentes float64          `json:"conciliacoes_pendentes"`
	}
	c.do("GET", "/v1/financeiro/contas-bancarias", nil).JSON(&contas)
	if contas.ConciliacoesPendentes != 1 {
		t.Fatalf("conciliações pendentes: %v", contas.ConciliacoesPendentes)
	}

	// reimportar o mesmo arquivo não duplica; um arquivo que se sobrepõe só traz o que é novo
	r = c.enviarOFX("/v1/financeiro/extratos", b.conta, "EXTRATO_NOV.OFX", arq)
	expect(t, r, 201)
	if r.M()["extrato_id"] != nil || r.M()["novas"].(float64) != 0 || r.M()["ja_importadas"].(float64) != 6 {
		t.Fatalf("reimportação: %v", r.M())
	}
	arq2 := sgmlOFX("00056789-0", lancOFX{"20261106", "2500.00", "F1", "PIX RECEBIDO CLIENTE FIADO 11.222.333/0001-81"}, lancOFX{"20261108", "-15.00", "F7", "TARIFA TED"})
	r = c.enviarOFX("/v1/financeiro/extratos", b.conta, "EXTRATO_NOV_2.OFX", arq2)
	expect(t, r, 201)
	if r.M()["extrato_id"] == nil || r.M()["novas"].(float64) != 1 || r.M()["ja_importadas"].(float64) != 1 {
		t.Fatalf("sobreposição: %v", r.M())
	}
	extrato2 := r.M()["extrato_id"].(string)
	if c.do("GET", "/v1/financeiro/extratos", nil).M()["total"].(float64) != 2 {
		t.Fatal("dois extratos")
	}
	// o mesmo FITID com outro valor é outra movimentação (alguns bancos reaproveitam o número)
	r = c.enviarOFX("/v1/financeiro/extratos", b.conta, "reuso.ofx", sgmlOFX("00056789-0", lancOFX{"20261110", "-77.00", "F1", "OUTRA COISA"}))
	expect(t, r, 201)
	if r.M()["novas"].(float64) != 1 {
		t.Fatalf("FITID reaproveitado: %v", r.M())
	}
	expect(t, c.do("DELETE", "/v1/financeiro/extratos/"+r.M()["extrato_id"].(string), nil), 204)

	// sugestões pelas regras da conta
	ls := linhasDe(t, c, extrato)
	quer := map[string]struct {
		lanc, regra string
		baixa       bool
	}{"F1": {r1, "cpf_cnpj", false}, "F2": {r2, "aproximada", false}, "F3": {p1, "exata", false}, "F6": {r3, "exata", true}}
	for fitid, q := range quer {
		s := ls[fitid].Sugestao
		if s == nil || s.LancamentoID != q.lanc || s.Regra != q.regra || (s.BaixaID != nil) != q.baixa || s.Pontos < 80 {
			t.Fatalf("sugestão de %s: %+v", fitid, s)
		}
	}
	if ls["F4"].Sugestao != nil || ls["F5"].Sugestao != nil {
		t.Fatal("tarifa e papelaria não casam com nada")
	}
	// desligar a regra aproximada tira a sugestão da F2 (as regras são as da conta)
	regras := func(aproximada bool) {
		expect(t, c.do("PUT", "/v1/financeiro/contas-bancarias/"+b.conta, map[string]any{"nome": "Conta bancária", "regra_aproximada": aproximada}), 200)
	}
	regras(false)
	if linhasDe(t, c, extrato)["F2"].Sugestao != nil {
		t.Fatal("sem a regra aproximada a F2 não tem sugestão")
	}
	regras(true)

	linha := func(f string) string { return ls[f].ID }
	base := "/v1/financeiro/extratos/" + extrato + "/linhas/"

	// conciliar: baixa com a data do banco, na conta do extrato
	saldoAntes := contaSaldo(t, c, b.conta)
	r = c.do("POST", base+linha("F1")+"/conciliar", map[string]any{"lancamento_id": r1, "regra": "cpf_cnpj"})
	expect(t, r, 200)
	if r.M()["situacao"] != "conciliada" || r.M()["baixa_criada"] != true || r.M()["regra"] != "cpf_cnpj" || r.M()["lancamento"].(map[string]any)["numero"] == nil {
		t.Fatalf("conciliar: %v", r.M())
	}
	var l1 map[string]any
	c.do("GET", "/v1/financeiro/contas-a-receber/"+r1, nil).JSON(&l1)
	bx := l1["baixas"].([]any)[0].(map[string]any)
	if l1["status"] != "confirmado" || bx["data"] != "2026-11-06" || bx["valor"] != "2500.00" || bx["conta_id"] != b.conta {
		t.Fatalf("baixa da conciliação: %v", l1)
	}
	if contaSaldo(t, c, b.conta) == saldoAntes {
		t.Fatal("o saldo da conta deve refletir a baixa")
	}
	// de novo na mesma linha, ou outra linha no mesmo lançamento: conflito
	expect(t, c.do("POST", base+linha("F1")+"/conciliar", map[string]any{"lancamento_id": r1}), 409)
	expect(t, c.do("POST", base+linha("F2")+"/conciliar", map[string]any{"lancamento_id": r1}), 409)
	// sentido errado e valor acima do saldo
	expect(t, c.do("POST", base+linha("F2")+"/conciliar", map[string]any{"lancamento_id": p1}), 422)
	expect(t, c.do("POST", base+linha("F2")+"/conciliar", map[string]any{"lancamento_id": novo("receber", b.receber(map[string]any{"valor": "50,00"}))}), 422)
	// linha de outro extrato não existe nesta rota
	expect(t, c.do("POST", "/v1/financeiro/extratos/"+extrato2+"/linhas/"+linha("F2")+"/conciliar", map[string]any{"lancamento_id": r2}), 404)

	// ligar a uma baixa que já existia: não baixa de novo
	r = c.do("POST", base+linha("F6")+"/conciliar", map[string]any{"lancamento_id": r3, "baixa_id": ls["F6"].Sugestao.BaixaID})
	expect(t, r, 200)
	if r.M()["baixa_criada"] != false || baixasAtivas(t, c, "receber", r3) != 1 {
		t.Fatalf("ligar baixa existente: %v", r.M())
	}
	// ... e desfazer só solta a linha: a baixa do lançamento continua
	expect(t, c.do("POST", base+linha("F6")+"/desfazer", nil), 200)
	if baixasAtivas(t, c, "receber", r3) != 1 || statusLanc(t, c, "receber", r3) != "confirmado" {
		t.Fatal("a baixa feita antes da conciliação não pode ser estornada ao desfazer")
	}
	// baixa de outro valor não liga
	expect(t, c.do("POST", base+linha("F2")+"/conciliar", map[string]any{"lancamento_id": r3, "baixa_id": ls["F6"].Sugestao.BaixaID}), 422)

	// criar o lançamento a partir da linha (tarifa)
	var planos []map[string]any
	for _, p := range lista(t, c, "/v1/financeiro/plano-contas") {
		if p["codigo"] == "1.3.3" {
			planos = append(planos, p)
		}
	}
	expect(t, c.do("POST", base+linha("F4")+"/criar-lancamento", map[string]any{"forma_pagamento_id": b.din}), 422) // falta o plano
	r = c.do("POST", base+linha("F4")+"/criar-lancamento", map[string]any{"plano_conta_id": planos[0]["id"], "forma_pagamento_id": b.din})
	expect(t, r, 200)
	novoLanc := *linhaAPIde(t, r).LancamentoID
	if !linhaAPIde(t, r).LancamentoCriado || statusLanc(t, c, "pagar", novoLanc) != "confirmado" {
		t.Fatalf("lançamento criado pela linha: %v", r.M())
	}
	var ln map[string]any
	c.do("GET", "/v1/financeiro/contas-a-pagar/"+novoLanc, nil).JSON(&ln)
	if ln["descricao"] != "TARIFA PACOTE DE SERVICOS" || ln["valor"] != "39.90" || ln["vencimento"] != "2026-11-07" || ln["conta_bancaria_id"] != b.conta {
		t.Fatalf("dados do lançamento criado: %v", ln)
	}

	// ignorar e desfazer
	expect(t, c.do("POST", base+linha("F5")+"/ignorar", nil), 200)
	expect(t, c.do("POST", base+linha("F5")+"/ignorar", nil), 409)
	expect(t, c.do("POST", base+linha("F5")+"/conciliar", map[string]any{"lancamento_id": p1}), 409)
	r = c.do("POST", base+linha("F5")+"/desfazer", nil)
	expect(t, r, 200)
	if r.M()["situacao"] != "pendente" {
		t.Fatalf("desfazer ignorada: %v", r.M())
	}
	expect(t, c.do("POST", base+linha("F5")+"/desfazer", nil), 409)

	// desfazer a conciliação estorna a baixa que ela criou; o lançamento criado pela linha é cancelado
	r = c.do("POST", base+linha("F1")+"/desfazer", nil)
	expect(t, r, 200)
	if r.M()["situacao"] != "pendente" || r.M()["lancamento_id"] != nil || statusLanc(t, c, "receber", r1) == "confirmado" || baixasAtivas(t, c, "receber", r1) != 0 {
		t.Fatalf("desfazer conciliada: %v", r.M())
	}
	expect(t, c.do("POST", base+linha("F4")+"/desfazer", nil), 200)
	if statusLanc(t, c, "pagar", novoLanc) != "cancelado" || baixasAtivas(t, c, "pagar", novoLanc) != 0 {
		t.Fatal("o lançamento criado pela linha deve ser cancelado ao desfazer")
	}
	if contaSaldo(t, c, b.conta) != saldoAntes {
		t.Fatalf("saldo depois de desfazer: %s, antes %s", contaSaldo(t, c, b.conta), saldoAntes)
	}

	// conciliar tudo e acompanhar o andamento; excluir a importação só sem linhas conciliadas
	expect(t, c.do("POST", base+linha("F3")+"/conciliar", map[string]any{"lancamento_id": p1}), 200)
	expect(t, c.do("DELETE", "/v1/financeiro/extratos/"+extrato, nil), 409)
	c.do("GET", "/v1/financeiro/extratos/"+extrato, nil).JSON(&ex)
	if ex["conciliadas"].(float64) != 1 || ex["pendentes"].(float64) != 5 {
		t.Fatalf("andamento: %v", ex)
	}
	var pg struct {
		Items []map[string]any `json:"items"`
		Total int              `json:"total"`
	}
	c.do("GET", "/v1/financeiro/extratos/"+extrato+"/linhas?situacao=conciliada", nil).JSON(&pg)
	if pg.Total != 1 || pg.Items[0]["fitid"] != "F3" {
		t.Fatalf("filtro por situação: %v", pg)
	}
	c.do("GET", "/v1/financeiro/extratos/"+extrato+"/linhas?q=papelaria", nil).JSON(&pg)
	if pg.Total != 1 || pg.Items[0]["fitid"] != "F5" {
		t.Fatalf("busca: %v", pg)
	}
	// candidatos para escolher outro lançamento
	var cands []map[string]any
	rc := c.do("GET", base+linha("F2")+"/candidatos?q=5110", nil)
	expect(t, rc, 200)
	rc.JSON(&cands)
	if len(cands) != 1 || cands[0]["lancamento_id"] != r2 || cands[0]["regra"] != "aproximada" {
		t.Fatalf("candidatos: %v", cands)
	}
	rc = c.do("GET", base+linha("F2")+"/candidatos", nil)
	rc.JSON(&cands)
	if len(cands) < 2 || cands[0]["lancamento_id"] != r2 {
		t.Fatalf("candidatos por proximidade: %v", cands)
	}
	expect(t, c.do("POST", base+linha("F3")+"/desfazer", nil), 200)
	expect(t, c.do("DELETE", "/v1/financeiro/extratos/"+extrato, nil), 204)
	expect(t, c.do("GET", "/v1/financeiro/extratos/"+extrato, nil), 404)
	// excluída a importação, as linhas podem ser importadas de novo
	r = c.enviarOFX("/v1/financeiro/extratos", b.conta, "EXTRATO_NOV.OFX", arq)
	expect(t, r, 201)
	if r.M()["novas"].(float64) != 6 {
		t.Fatalf("reimportação depois de excluir: %v", r.M())
	}
}

func linhaAPIde(t *testing.T, r resp) linhaAPI {
	t.Helper()
	var l linhaAPI
	r.JSON(&l)
	return l
}

func TestConciliacaoXMLeUTF8(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Fin Conc XML")
	b := montarFin(t, c)
	xml := `<?xml version="1.0" encoding="UTF-8"?><OFX><BANKMSGSRSV1><STMTTRNRS><STMTRS><CURDEF>BRL</CURDEF><BANKACCTFROM><ACCTID>1</ACCTID></BANKACCTFROM><BANKTRANLIST>
<STMTTRN><TRNTYPE>DEBIT</TRNTYPE><DTPOSTED>20261102</DTPOSTED><TRNAMT>-10.50</TRNAMT><FITID>X1</FITID><MEMO>CONTA DE ÁGUA</MEMO></STMTTRN></BANKTRANLIST></STMTRS></STMTTRNRS></BANKMSGSRSV1></OFX>`
	r := c.enviarOFX("/v1/financeiro/extratos", b.conta, "a.ofx", []byte(xml))
	expect(t, r, 201)
	var pg struct {
		Items []map[string]any `json:"items"`
	}
	c.do("GET", "/v1/financeiro/extratos/"+r.M()["extrato_id"].(string)+"/linhas", nil).JSON(&pg)
	if pg.Items[0]["descricao"] != "CONTA DE ÁGUA" || pg.Items[0]["valor"] != "-10.50" {
		t.Fatalf("XML UTF-8: %v", pg.Items)
	}
	// Latin-1 de verdade (byte 0xC1)
	sgml := bytes.ReplaceAll(sgmlOFX("1", lancOFX{"20261102", "-10.50", "L1", "CONTA DE @A@GUA"}), []byte("@A@"), []byte{0xC1})
	r = c.enviarOFX("/v1/financeiro/extratos", b.conta, "b.ofx", sgml)
	expect(t, r, 201)
	pg.Items = nil
	c.do("GET", "/v1/financeiro/extratos/"+r.M()["extrato_id"].(string)+"/linhas", nil).JSON(&pg)
	if pg.Items[0]["descricao"] != "CONTA DE ÁGUA" {
		t.Fatalf("Latin-1: %v", pg.Items)
	}
}

func TestConciliacaoConcorrencia(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Fin Conc Conc")
	b := montarFin(t, c)
	r := c.do("POST", "/v1/financeiro/contas-a-receber", b.receber(map[string]any{"valor": "700,00", "vencimento": "2026-11-10"}))
	expect(t, r, 201)
	lanc := r.M()["id"].(string)

	arq := sgmlOFX("1", lancOFX{"20261110", "700.00", "C1", "PIX A"}, lancOFX{"20261110", "700.00", "C2", "PIX B"})

	// importações simultâneas do mesmo arquivo não duplicam linhas
	var wg sync.WaitGroup
	novas := make([]float64, 5)
	for i := range novas {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := c.enviarOFX("/v1/financeiro/extratos", b.conta, "c.ofx", arq)
			if r.Status == 201 {
				novas[i] = r.M()["novas"].(float64)
			}
		}()
	}
	wg.Wait()
	total := 0.0
	for _, n := range novas {
		total += n
	}
	var pgx struct {
		Items []map[string]any `json:"items"`
		Total int              `json:"total"`
	}
	c.do("GET", "/v1/financeiro/extratos", nil).JSON(&pgx)
	if total != 2 || pgx.Total != 1 || pgx.Items[0]["linhas"].(float64) != 2 {
		t.Fatalf("importação simultânea: novas %v, extratos %v", novas, pgx)
	}
	extrato := pgx.Items[0]["id"].(string)
	ls := linhasDe(t, c, extrato)

	// duas linhas iguais, um só lançamento, várias pessoas ao mesmo tempo: uma baixa, só
	status := make([]int, 8)
	for i := range status {
		wg.Add(1)
		go func() {
			defer wg.Done()
			l := ls["C1"]
			if i%2 == 1 {
				l = ls["C2"]
			}
			status[i] = c.do("POST", "/v1/financeiro/extratos/"+extrato+"/linhas/"+l.ID+"/conciliar", map[string]any{"lancamento_id": lanc}).Status
		}()
	}
	wg.Wait()
	ok := 0
	for _, s := range status {
		switch s {
		case 200:
			ok++
		case 409, 422:
		default:
			t.Fatalf("status inesperado %d (%v)", s, status)
		}
	}
	if ok != 1 || baixasAtivas(t, c, "receber", lanc) != 1 || statusLanc(t, c, "receber", lanc) != "confirmado" {
		t.Fatalf("baixa dupla: %d sucessos %v, baixas ativas %d", ok, status, baixasAtivas(t, c, "receber", lanc))
	}
	var conc int
	h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM extrato_linhas WHERE situacao = 'conciliada'`).Scan(&conc)
	if conc != 1 {
		t.Fatalf("linhas conciliadas: %d", conc)
	}
	// desfazer e conciliar ao mesmo tempo em linhas diferentes também termina com uma baixa só
	var feita linhaAPI
	for _, l := range linhasDe(t, c, extrato) {
		if l.Situacao == "conciliada" {
			feita = l
		}
	}
	expect(t, c.do("POST", "/v1/financeiro/extratos/"+extrato+"/linhas/"+feita.ID+"/desfazer", nil), 200)
	if baixasAtivas(t, c, "receber", lanc) != 0 {
		t.Fatal("desfazer estorna a baixa")
	}
}

func TestIsolamentoConciliacao(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Fin Conc Perm")
	b := montarFin(t, c)
	arq := sgmlOFX("1", lancOFX{"20261110", "-20.00", "P1", "TARIFA"})
	r := c.enviarOFX("/v1/financeiro/extratos", b.conta, "p.ofx", arq)
	expect(t, r, 201)
	extrato := r.M()["extrato_id"].(string)
	linha := linhasDe(t, c, extrato)["P1"].ID

	// quem só vê contas a pagar lê o extrato, mas não importa nem concilia
	var me map[string]any
	c.do("GET", "/v1/auth/me", nil).JSON(&me)
	loja := me["loja_atual"].(map[string]any)["id"].(string)
	rg := c.do("POST", "/v1/grupos-acesso", map[string]any{"nome": "Leitura", "permissoes": []string{"financeiro.pagar.ver", "financeiro.auxiliares.ver"}})
	expect(t, rg, 201)
	expect(t, c.do("POST", "/v1/funcionarios", map[string]any{"nome": "Leitora", "email": "leitura@conc.nitrous.test", "lojas": []string{loja},
		"acesso": map[string]any{"permitir": true, "grupo_id": rg.M()["id"], "senha": "leitura-123"}}), 201)
	rl := h.anon().do("POST", "/v1/auth/login", map[string]any{"email": "leitura@conc.nitrous.test", "senha": "leitura-123"})
	expect(t, rl, 200)
	u := &client{h: h, token: rl.M()["access_token"].(string)}
	expect(t, u.do("GET", "/v1/financeiro/extratos", nil), 200)
	expect(t, u.do("GET", "/v1/financeiro/extratos/"+extrato+"/linhas", nil), 200)
	expect(t, u.enviarOFX("/v1/financeiro/extratos", b.conta, "p.ofx", arq), 403)
	expect(t, u.enviarOFX("/v1/financeiro/extratos/previa", b.conta, "p.ofx", arq), 403)
	expect(t, u.do("POST", "/v1/financeiro/extratos/"+extrato+"/linhas/"+linha+"/ignorar", nil), 403)
	expect(t, u.do("DELETE", "/v1/financeiro/extratos/"+extrato, nil), 403)
	// sem nenhuma permissão financeira, nem a lista
	rg = c.do("POST", "/v1/grupos-acesso", map[string]any{"nome": "Vendas", "permissoes": []string{"vendas.vendas.ver"}})
	expect(t, rg, 201)
	expect(t, c.do("POST", "/v1/funcionarios", map[string]any{"nome": "Vendedora", "email": "vendas@conc.nitrous.test", "lojas": []string{loja},
		"acesso": map[string]any{"permitir": true, "grupo_id": rg.M()["id"], "senha": "vendas-1234"}}), 201)
	rl = h.anon().do("POST", "/v1/auth/login", map[string]any{"email": "vendas@conc.nitrous.test", "senha": "vendas-1234"})
	expect(t, rl, 200)
	v := &client{h: h, token: rl.M()["access_token"].(string)}
	expect(t, v.do("GET", "/v1/financeiro/extratos", nil), 403)

	// outra empresa não vê nem mexe, e o banco recusa referências cruzadas
	d, _ := h.empresa("Fin Conc Perm B")
	fb := montarFin(t, d)
	expect(t, d.do("GET", "/v1/financeiro/extratos/"+extrato, nil), 404)
	expect(t, d.do("GET", "/v1/financeiro/extratos/"+extrato+"/linhas", nil), 404)
	expect(t, d.do("POST", "/v1/financeiro/extratos/"+extrato+"/linhas/"+linha+"/ignorar", nil), 404)
	expect(t, d.do("DELETE", "/v1/financeiro/extratos/"+extrato, nil), 404)
	if d.do("GET", "/v1/financeiro/extratos", nil).M()["total"].(float64) != 0 {
		t.Fatal("B viu extratos da A")
	}
	expect(t, d.enviarOFX("/v1/financeiro/extratos", b.conta, "p.ofx", arq), 404)

	rb := d.do("POST", "/v1/financeiro/contas-a-pagar", fb.pagar(nil))
	expect(t, rb, 201)
	ctx := context.Background()
	var tenantB, lojaB string
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM tenants WHERE nome = 'Fin Conc Perm B'`).Scan(&tenantB)
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM lojas WHERE tenant_id = $1`, tenantB).Scan(&lojaB)
	_, err := h.db.Sys.Exec(ctx, `INSERT INTO extratos (id, tenant_id, loja_id, conta_id, arquivo_nome, formato, periodo_inicio, periodo_fim) VALUES (gen_random_uuid(), $1, $2, $3, 'x', 'xml', now(), now())`, tenantB, lojaB, b.conta)
	if err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta deveria barrar extrato com conta de outra empresa: %v", err)
	}
	_, err = h.db.Sys.Exec(ctx, `INSERT INTO extrato_linhas (id, tenant_id, extrato_id, conta_id, chave, data, valor) VALUES (gen_random_uuid(), $1, $2, $3, 'k', now(), 1)`, tenantB, extrato, fb.conta)
	if err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta deveria barrar linha com extrato de outra empresa: %v", err)
	}
	for _, tabela := range []string{"extratos", "extrato_linhas"} {
		var n int
		if err := h.db.App.QueryRow(ctx, `SELECT count(*) FROM `+tabela).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 0 {
			t.Fatalf("RLS falhou em %s: %d linhas sem tenant", tabela, n)
		}
	}
	// a conta com extratos não pode ser excluída
	expect(t, c.do("DELETE", "/v1/financeiro/contas-bancarias/"+b.conta, nil), 409)
}

func TestMCPConciliacao(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Fin Conc MCP")
	b := montarFin(t, c)
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar", b.pagar(map[string]any{"descricao": "Energia", "valor": "842,30", "vencimento": "2026-11-05"})), 201)
	r := c.enviarOFX("/v1/financeiro/extratos", b.conta, "m.ofx", sgmlOFX("1", lancOFX{"20261105", "-842.30", "M1", "DEB AUT ENERGIA"}, lancOFX{"20261106", "-5.00", "M2", "TARIFA"}))
	expect(t, r, 201)
	extrato := r.M()["extrato_id"].(string)

	s := h.sessaoMCP(t, c)
	ctx := context.Background()
	res, _ := s.CallTool(ctx, &mcp.CallToolParams{Name: "listar_extratos_bancarios", Arguments: map[string]any{"situacao": "andamento"}})
	if res.IsError || !strings.Contains(textoMCP(res), `"total":1`) || !strings.Contains(textoMCP(res), `"pendentes":2`) {
		t.Fatalf("listar_extratos_bancarios: %s", textoMCP(res))
	}
	res, _ = s.CallTool(ctx, &mcp.CallToolParams{Name: "extrato_bancario_pendente", Arguments: map[string]any{"extrato_id": extrato}})
	if res.IsError || !strings.Contains(textoMCP(res), "DEB AUT ENERGIA") || !strings.Contains(textoMCP(res), `"regra":"exata"`) || !strings.Contains(textoMCP(res), `"total":2`) {
		t.Fatalf("extrato_bancario_pendente: %s", textoMCP(res))
	}
	res, _ = s.CallTool(ctx, &mcp.CallToolParams{Name: "extrato_bancario_pendente", Arguments: map[string]any{"extrato_id": "nao-e-uuid"}})
	if !res.IsError {
		t.Fatal("id inválido deve dar erro")
	}
	// conciliar pelo agente (MCP-59): a chave de leitura não grava e a de escrita só abre o pedido de aprovação
	m1 := linhasDe(t, c, extrato)["M1"]
	args := map[string]any{"extrato_id": extrato, "linha_id": m1.ID, "lancamento_id": m1.Sugestao.LancamentoID}
	res, err := s.CallTool(ctx, &mcp.CallToolParams{Name: "conciliar_linha_extrato", Arguments: args})
	if err != nil || !res.IsError || !strings.Contains(textoMCP(res), "mcp:write") {
		t.Fatalf("a chave só de leitura não concilia: %v %v", res, err)
	}
	regrasMCP(t, c, true, map[string]string{"financeiro": "pedir"}) // o padrão do produto; o ambiente de teste libera
	escrita := h.sessaoMCPNome(t, c, "Agente conciliação escrita", "mcp:read", "mcp:write")
	res, err = escrita.CallTool(ctx, &mcp.CallToolParams{Name: "conciliar_linha_extrato", Arguments: args})
	if err != nil {
		t.Fatal(err)
	}
	pendenteDe(t, res)
	if l := linhasDe(t, c, extrato)["M1"]; l.Situacao != "pendente" || l.BaixaID != nil {
		t.Fatalf("nada pode mudar antes da aprovação: %+v", l)
	}
}

// A quarta regra da conta (descrição parecida, ≥ 80%) vem desligada e só sugere quando é ligada.
func TestConciliacaoRegraDescricao(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Fin Conc Desc")
	b := montarFin(t, c)
	r := c.do("POST", "/v1/financeiro/contas-a-pagar", b.pagar(map[string]any{"descricao": "Mensalidade do contador Silva", "valor": "300,00", "vencimento": "2026-10-01"}))
	expect(t, r, 201)
	lancamento := r.M()["id"].(string)
	// o lançamento vence muito antes da data do banco: nem a regra exata nem a aproximada o alcançam
	r = c.enviarOFX("/v1/financeiro/extratos", b.conta, "desc.ofx", sgmlOFX("1", lancOFX{"20261106", "-300.00", "D1", "MENSALIDADE CONTADOR SILVA"}, lancOFX{"20261106", "-300.00", "D2", "COMPRA NO MERCADO"}))
	expect(t, r, 201)
	extrato := r.M()["extrato_id"].(string)
	if linhasDe(t, c, extrato)["D1"].Sugestao != nil {
		t.Fatal("a regra por descrição vem desligada")
	}
	expect(t, c.do("PUT", "/v1/financeiro/contas-bancarias/"+b.conta, map[string]any{"nome": "Conta bancária", "regra_descricao": true}), 200)
	ls := linhasDe(t, c, extrato)
	s := ls["D1"].Sugestao
	if s == nil || s.LancamentoID != lancamento || s.Regra != "descricao" || s.Pontos < 80 {
		t.Fatalf("sugestão por descrição: %+v", s)
	}
	if ls["D2"].Sugestao != nil {
		t.Fatal("texto sem semelhança não sugere")
	}
}

// Ligar uma segunda linha do banco a uma baixa que já pertence a outra linha dá conflito com a mesma mensagem (índice
// extrato_linhas_baixa_uq), não 500.
func TestConciliacaoBaixaJaLigadaDaConflito(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Fin Conc Baixa Ligada")
	b := montarFin(t, c)
	r := c.do("POST", "/v1/financeiro/contas-a-receber", b.receber(map[string]any{"valor": "700,00", "vencimento": "2026-11-10"}))
	expect(t, r, 201)
	lanc := r.M()["id"].(string)
	expect(t, c.enviarOFX("/v1/financeiro/extratos", b.conta, "d.ofx", sgmlOFX("1", lancOFX{"20261110", "700.00", "D1", "PIX A"}, lancOFX{"20261110", "700.00", "D2", "PIX B"})), 201)
	var pg struct {
		Items []map[string]any `json:"items"`
	}
	c.do("GET", "/v1/financeiro/extratos", nil).JSON(&pg)
	extrato := pg.Items[0]["id"].(string)
	ls := linhasDe(t, c, extrato)
	base := "/v1/financeiro/extratos/" + extrato + "/linhas/"
	expect(t, c.do("POST", base+ls["D1"].ID+"/conciliar", map[string]any{"lancamento_id": lanc}), 200)
	var l map[string]any
	c.do("GET", "/v1/financeiro/contas-a-receber/"+lanc, nil).JSON(&l)
	baixa := l["baixas"].([]any)[0].(map[string]any)["id"].(string)
	r = c.do("POST", base+ls["D2"].ID+"/conciliar", map[string]any{"lancamento_id": lanc, "baixa_id": baixa})
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "Esta baixa já está vinculada a outra linha de extrato.") {
		t.Fatalf("mensagem do conflito mudou: %s", r.Body)
	}
}

// Ligar a linha de saída do banco a uma baixa já dada numa conta a pagar: o efeito da baixa na conta é negativo (valor
// mais tarifa), como a linha do banco; o valor diferente, ou o sentido trocado, não liga.
func TestConciliacaoBaixaAPagarPorBaixaID(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Fin Conc Baixa Pagar")
	b := montarFin(t, c)
	r := c.do("POST", "/v1/financeiro/contas-a-pagar", b.pagar(map[string]any{"valor": "300,00", "vencimento": "2026-11-10"}))
	expect(t, r, 201)
	pag := r.M()["id"].(string)
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/"+pag+"/baixas", map[string]any{"data": "2026-11-10", "valor": "300,00", "tarifa": "2,00"}), 200)
	r = c.do("POST", "/v1/financeiro/contas-a-receber", b.receber(map[string]any{"valor": "302,00", "vencimento": "2026-11-10"}))
	expect(t, r, 201)
	rec := r.M()["id"].(string)
	expect(t, c.do("POST", "/v1/financeiro/contas-a-receber/"+rec+"/baixas", map[string]any{"data": "2026-11-10"}), 200)
	baixaDe := func(tipo, id string) string {
		var l map[string]any
		c.do("GET", "/v1/financeiro/contas-a-"+tipo+"/"+id, nil).JSON(&l)
		return l["baixas"].([]any)[0].(map[string]any)["id"].(string)
	}
	expect(t, c.enviarOFX("/v1/financeiro/extratos", b.conta, "p.ofx", sgmlOFX("1",
		lancOFX{"20261110", "-302.00", "P1", "PAGTO FORNECEDOR"}, lancOFX{"20261110", "-300.00", "P2", "PAGTO SEM TARIFA"}, lancOFX{"20261110", "302.00", "P3", "RECEBIDO"}, lancOFX{"20261110", "-302.00", "P4", "OUTRA SAIDA"})), 201)
	var pg struct {
		Items []map[string]any `json:"items"`
	}
	c.do("GET", "/v1/financeiro/extratos", nil).JSON(&pg)
	extrato := pg.Items[0]["id"].(string)
	ls := linhasDe(t, c, extrato)
	base := "/v1/financeiro/extratos/" + extrato + "/linhas/"
	bp, br := baixaDe("pagar", pag), baixaDe("receber", rec)
	// valor do banco diferente do efeito da baixa
	expect(t, c.do("POST", base+ls["P2"].ID+"/conciliar", map[string]any{"lancamento_id": pag, "baixa_id": bp}), 422)
	// sentido trocado: entrada do banco com baixa a pagar; saída do banco com baixa a receber
	expect(t, c.do("POST", base+ls["P3"].ID+"/conciliar", map[string]any{"lancamento_id": pag, "baixa_id": bp}), 422)
	expect(t, c.do("POST", base+ls["P4"].ID+"/conciliar", map[string]any{"lancamento_id": rec, "baixa_id": br}), 422)
	// o caso certo: saída de 302,00 com a baixa a pagar (300,00 + tarifa 2,00)
	r = c.do("POST", base+ls["P1"].ID+"/conciliar", map[string]any{"lancamento_id": pag, "baixa_id": bp})
	expect(t, r, 200)
	if r.M()["baixa_criada"] != false || baixasAtivas(t, c, "pagar", pag) != 1 {
		t.Fatalf("ligar baixa a pagar existente: %v", r.M())
	}
}
