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

	"nitrous/api/internal/financeiro/cnab"
)

// boletoEnv é uma empresa pronta para emitir boletos do Banco do Brasil (CNAB 240).
type boletoEnv struct {
	c       *client
	h       *harness
	b       finBase
	cliente string
	forma   string
}

func montarBoletos(t *testing.T, h *harness, nome string) boletoEnv {
	t.Helper()
	c, _ := h.empresa(nome)
	b := montarFin(t, c)
	ctx := context.Background()
	if _, err := h.db.Sys.Exec(ctx, `UPDATE lojas SET razao_social = 'Loja Boleto Teste Ltda', cnpj = '11222333000181' WHERE tenant_id = (SELECT id FROM tenants WHERE nome = $1)`, nome); err != nil {
		t.Fatal(err)
	}
	expect(t, c.do("PUT", "/v1/financeiro/contas-bancarias/"+b.conta2, map[string]any{"nome": "Banco Teste PJ", "banco": "Banco do Brasil", "agencia": "1234-5", "conta": "12345-6"}), 200)
	b.conta = b.conta2
	r := c.do("PUT", "/v1/financeiro/formas-pagamento/"+b.boleto, map[string]any{"nome": "Boleto Banco do Brasil", "tipo": "boleto", "conta_bancaria_id": b.conta, "emite_boleto": true,
		"juros_mora_pct": "1,00", "juros_multa_pct": "2,00"})
	expect(t, r, 200)
	r = c.do("PUT", "/v1/financeiro/formas-pagamento/"+b.boleto+"/boleto", configBB(b.conta))
	expect(t, r, 200)
	r = c.do("POST", "/v1/clientes", clientePJ("11444777000161", "Mercado Exemplo"))
	expect(t, r, 201)
	return boletoEnv{c: c, h: h, b: b, cliente: r.M()["id"].(string), forma: b.boleto}
}

func configBB(conta string) map[string]any {
	return map[string]any{"conta_bancaria_id": conta, "banco": "001", "formato": "cnab240", "carteira": "17", "variacao": "019", "convenio": "1234567",
		"especie": "DM", "dias_protesto": 5, "instrucao1": "Não receber após o vencimento", "instrucao2": "Cobrar juros e multa de mora"}
}

// receber cria uma conta a receber de boleto e devolve os ids dos lançamentos (um por parcela).
func (e boletoEnv) receber(t *testing.T, extra map[string]any) []string {
	t.Helper()
	// o vencimento padrão acompanha o relógio (hoje + 10 em Brasília): o banco só registra boleto com vencimento de hoje em diante
	body := e.b.receber(map[string]any{"pessoa_id": e.cliente, "vencimento": diaRelogio(10)})
	for k, v := range extra {
		body[k] = v
	}
	r := e.c.do("POST", "/v1/financeiro/contas-a-receber", body)
	expect(t, r, 201)
	m := r.M()
	if l, ok := m["parcelas_grupo"].([]any); ok && len(l) > 1 { // parcelado: uma conta por parcela
		var ids []string
		for _, x := range l {
			ids = append(ids, x.(map[string]any)["id"].(string))
		}
		return ids
	}
	return []string{m["id"].(string)}
}

func (e boletoEnv) gerar(t *testing.T, ids ...string) map[string]any {
	t.Helper()
	r := e.c.do("POST", "/v1/financeiro/boletos", map[string]any{"lancamento_ids": ids})
	expect(t, r, 201)
	return r.M()
}

func (e boletoEnv) boletos(t *testing.T, query string) []map[string]any {
	t.Helper()
	r := e.c.do("GET", "/v1/financeiro/boletos?"+query, nil)
	expect(t, r, 200)
	var out []map[string]any
	for _, x := range r.M()["items"].([]any) {
		out = append(out, x.(map[string]any))
	}
	return out
}

func (e boletoEnv) remessa(t *testing.T, ids ...string) map[string]any {
	t.Helper()
	r := e.c.do("POST", "/v1/financeiro/boletos/remessas", map[string]any{"forma_pagamento_id": e.forma, "boleto_ids": ids})
	expect(t, r, 201)
	return r.M()
}

func (e boletoEnv) importar(t *testing.T, nome string, arq []byte) resp {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	fw, _ := w.CreateFormFile("arquivo", nome)
	fw.Write(arq)
	w.Close()
	req, _ := http.NewRequest(http.MethodPost, e.h.srv.URL+"/v1/financeiro/boletos/retornos?forma_pagamento_id="+e.forma, &buf)
	req.Header.Set("Content-Type", w.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+e.c.token)
	return e.c.send(req)
}

func texto(r resp) string { return string(r.Body) }

// retornoBB monta um arquivo de retorno CNAB 240 do Banco do Brasil pelas posições do manual.
func retornoBB(nsa int, liquidados []map[string]any) []byte {
	set := func(l []byte, ini, fim int, s string) { copy(l[ini-1:fim], s) }
	zeros := func(n int, w int) string { return fmt.Sprintf("%0*d", w, n) }
	cent := func(v string) string { // "1.000,00" ou "1000.00" → centavos
		v = strings.ReplaceAll(strings.ReplaceAll(v, ".", ""), ",", "")
		return v
	}
	nova := func() []byte { return []byte(strings.Repeat(" ", 240)) }
	var linhas []string
	h := nova()
	set(h, 1, 3, "001")
	set(h, 4, 7, "0000")
	set(h, 8, 8, "0")
	// a conta de cobrança de montarBoletos: convênio 1234567, agência 1234-5 e conta 12345-6
	set(h, 33, 41, "001234567")
	set(h, 53, 57, "01234")
	set(h, 59, 70, "000000012345")
	set(h, 73, 102, "LOJA BOLETO TESTE LTDA")
	set(h, 143, 143, "2")
	set(h, 144, 151, "12122026")
	set(h, 158, 163, zeros(nsa, 6))
	linhas = append(linhas, string(h))
	seq := 0
	for _, l := range liquidados {
		cod := "06"
		if c, ok := l["codigo"].(string); ok {
			cod = c
		}
		seq++
		tt := nova()
		set(tt, 1, 3, "001")
		set(tt, 4, 7, "0001")
		set(tt, 8, 8, "3")
		set(tt, 9, 13, zeros(seq, 5))
		set(tt, 14, 14, "T")
		set(tt, 16, 17, cod)
		set(tt, 38, 57, l["nosso"].(string))
		set(tt, 74, 81, l["venc"].(string))
		set(tt, 82, 96, zeros(0, 15-len(cent(l["valor"].(string))))+cent(l["valor"].(string)))
		set(tt, 199, 213, zeros(210, 15))
		set(tt, 214, 223, "")
		linhas = append(linhas, string(tt))
		seq++
		u := nova()
		set(u, 1, 3, "001")
		set(u, 4, 7, "0001")
		set(u, 8, 8, "3")
		set(u, 9, 13, zeros(seq, 5))
		set(u, 14, 14, "U")
		set(u, 16, 17, cod)
		campo := func(chave string) string {
			v, _ := l[chave].(string)
			if v == "" {
				v = "0"
			}
			return zeros(0, 15-len(cent(v))) + cent(v)
		}
		set(u, 18, 32, campo("juros"))
		set(u, 33, 47, campo("desconto"))
		pago := l["pago"].(string)
		set(u, 78, 92, zeros(0, 15-len(cent(pago)))+cent(pago))
		set(u, 138, 145, "11122026")
		set(u, 146, 153, "12122026")
		linhas = append(linhas, string(u))
	}
	t := nova()
	set(t, 1, 3, "001")
	set(t, 4, 7, "9999")
	set(t, 8, 8, "9")
	linhas = append(linhas, string(t))
	return []byte(strings.Join(linhas, "\r\n") + "\r\n")
}

func lancamentoStatus(t *testing.T, c *client, id string) map[string]any {
	t.Helper()
	r := c.do("GET", "/v1/financeiro/contas-a-receber/"+id, nil)
	expect(t, r, 200)
	return r.M()
}

func TestBoletosRemessaERetornoDeUmBoleto(t *testing.T) {
	h := setup(t)
	e := montarBoletos(t, h, "Boleto Fluxo")
	ids := e.receber(t, map[string]any{"valor": "1.000,00", "parcelamento": map[string]any{"quantidade": 2, "intervalo_dias": 30}})
	if len(ids) != 2 {
		t.Fatalf("parcelas: %v", ids)
	}

	// elegíveis: as duas parcelas, sem aviso
	r := e.c.do("GET", "/v1/financeiro/boletos/elegiveis", nil)
	expect(t, r, 200)
	if r.M()["total"].(float64) != 2 {
		t.Fatalf("elegíveis: %s", r.Body)
	}
	for _, x := range r.M()["items"].([]any) {
		if x.(map[string]any)["aviso"] != "" {
			t.Fatalf("aviso inesperado: %v", x)
		}
	}

	res := e.gerar(t, ids...)
	if len(res["gerados"].([]any)) != 2 || len(res["erros"].([]any)) != 0 {
		t.Fatalf("gerar: %v", res)
	}
	bs := e.boletos(t, "sort=numero")
	if len(bs) != 2 {
		t.Fatalf("boletos: %v", bs)
	}
	for i, b := range bs {
		nosso := b["nosso_numero"].(string)
		if nosso != fmt.Sprintf("1234567%010d", i+1) || b["situacao"] != "nao_enviado" || b["banco"] != "001" || len(b["linha_digitavel"].(string)) != 54 {
			t.Fatalf("boleto %d: %v", i, b)
		}
		// detalhe para imprimir: código de barras e linha digitável conferem
		var det map[string]any
		d := e.c.do("GET", "/v1/financeiro/boletos/"+b["id"].(string), nil)
		expect(t, d, 200)
		d.JSON(&det)
		barras := det["codigo_barras"].(string)
		linha, _ := cnab.LinhaDigitavel(barras)
		if !cnab.ValidarBarras(barras) || linha != det["linha_digitavel"] || det["banco_dv"] != "9" || det["cedente"].(map[string]any)["nome"] != "Loja Boleto Teste Ltda" ||
			det["pagador"].(map[string]any)["documento"] != "11444777000161" || det["homologado"] != false || len(det["instrucoes"].([]any)) != 4 {
			t.Fatalf("detalhe: %v", det)
		}
	}
	// segundo boleto para a mesma parcela: já existe
	r = e.c.do("POST", "/v1/financeiro/boletos", map[string]any{"lancamento_ids": []string{ids[0]}})
	expect(t, r, 201)
	if erros := r.M()["erros"].([]any); len(erros) != 1 || !strings.Contains(erros[0].(map[string]any)["mensagem"].(string), "já tem um boleto") {
		t.Fatalf("boleto duplicado: %s", r.Body)
	}

	// remessa só da primeira parcela
	b1, b2 := bs[0]["id"].(string), bs[1]["id"].(string)
	rem := e.remessa(t, b1)
	if rem["numero"].(float64) != 1 || rem["quantidade"].(float64) != 1 || rem["banco"] != "001" || rem["aviso"] == "" {
		t.Fatalf("remessa: %v", rem)
	}
	arq := e.c.do("GET", "/v1/financeiro/boletos/remessas/"+rem["id"].(string)+"/arquivo", nil)
	expect(t, arq, 200)
	linhas := strings.Split(strings.TrimSpace(string(arq.Body)), "\r\n")
	if len(linhas) != 2+3+2 || len(linhas[0]) != 240 || !strings.Contains(arq.Header.Get("Content-Disposition"), ".REM") {
		t.Fatalf("arquivo: %d linhas, %v", len(linhas), arq.Header)
	}
	if !strings.Contains(linhas[2], "12345670000000001") || !strings.Contains(linhas[3], "MERCADO EXEMPLO") {
		t.Fatalf("segmentos P e Q: %q / %q", linhas[2], linhas[3])
	}
	bs = e.boletos(t, "sort=numero")
	if bs[0]["situacao"] != "enviado" || bs[1]["situacao"] != "nao_enviado" || bs[0]["enviado_em"] == nil {
		t.Fatalf("situações depois da remessa: %v", bs)
	}
	// o mesmo boleto não entra em outra remessa
	expect(t, e.c.do("POST", "/v1/financeiro/boletos/remessas", map[string]any{"forma_pagamento_id": e.forma, "boleto_ids": []string{b1}}), 409)
	// segunda remessa: NSA sequencial
	rem2 := e.remessa(t, b2)
	if rem2["numero"].(float64) != 2 {
		t.Fatalf("NSA: %v", rem2)
	}

	// retorno: o primeiro boleto pago com juros e desconto; confirmação do segundo
	b1d := bs[0]
	file := retornoBB(7, []map[string]any{
		{"nosso": b1d["nosso_numero"], "venc": "10122026", "valor": "500.00", "pago": "501.25", "juros": "1.50", "desconto": "0.25"},
		{"nosso": bs[1]["nosso_numero"], "venc": "09012027", "valor": "500.00", "pago": "0.00", "codigo": "02"},
		{"nosso": "99999990000000009", "venc": "10122026", "valor": "10.00", "pago": "10.00"},
	})
	rr := e.importar(t, "CB121226.RET", file)
	expect(t, rr, 201)
	ret := rr.M()
	itens := ret["itens"].([]any)
	if ret["status"] != "conferencia" || len(itens) != 3 || ret["pendentes"].(float64) != 2 {
		t.Fatalf("conferência: %s", rr.Body)
	}
	i0, i1, i2 := itens[0].(map[string]any), itens[1].(map[string]any), itens[2].(map[string]any)
	if i0["acao"] != "baixar" || i0["tipo"] != "liquidada" || i0["lancamento_numero"] == nil || i0["tarifa"] != "2.10" || i0["diferenca"] != "0.00" ||
		i1["acao"] != "atualizar" || i1["tipo"] != "confirmada" || i2["resultado"] != "nao_encontrado" || i2["acao"] != "nenhuma" {
		t.Fatalf("linhas da conferência: %v", itens)
	}
	// nada foi baixado só de ler
	if lancamentoStatus(t, e.c, ids[0])["status"] != "em_aberto" {
		t.Fatal("a leitura do retorno baixou o lançamento")
	}
	// o mesmo arquivo em conferência volta a mesma conferência
	again := e.importar(t, "CB121226.RET", file)
	expect(t, again, 201)
	if again.M()["id"] != ret["id"] || again.M()["reimportado_de"] != ret["id"] {
		t.Fatalf("reimportar em conferência: %s", again.Body)
	}

	// confirma: baixa o pagamento com a tarifa informada
	id := ret["id"].(string)
	ap := e.c.do("POST", "/v1/financeiro/boletos/retornos/"+id+"/aplicar", map[string]any{"itens": []map[string]any{
		{"id": i0["id"], "baixar": true, "juros": "1,50", "desconto": "0,25", "tarifa": "2,10"}}})
	expect(t, ap, 200)
	if ap.M()["status"] != "processado" || ap.M()["baixados"].(float64) != 1 || ap.M()["atualizados"].(float64) != 1 {
		t.Fatalf("aplicar: %s", ap.Body)
	}
	l := lancamentoStatus(t, e.c, ids[0])
	baixas := l["baixas"].([]any)
	if l["status"] != "confirmado" || len(baixas) != 1 {
		t.Fatalf("lançamento depois do retorno: %v", l)
	}
	bx := baixas[0].(map[string]any)
	if bx["valor"] != "500.00" || bx["juros"] != "1.50" || bx["desconto"] != "0.25" || bx["tarifa"] != "2.10" || bx["data"] != "2026-12-11" ||
		!strings.Contains(bx["observacao"].(string), "CB121226.RET") || bx["conta_nome"] != "Banco Teste PJ" {
		t.Fatalf("baixa: %v", bx)
	}
	bs = e.boletos(t, "sort=numero")
	if bs[0]["situacao"] != "pago" || bs[0]["pago_em"] != "2026-12-11" || bs[0]["valor_pago"] != "501.25" || bs[1]["situacao"] != "enviado" || bs[1]["confirmado_em"] == nil {
		t.Fatalf("boletos depois do retorno: %v", bs)
	}

	// reimportar o mesmo arquivo: bloqueado, e nenhuma baixa nova
	expect(t, e.importar(t, "CB121226.RET", file), 409)
	// outro arquivo com o mesmo pagamento: o boleto pago não baixa de novo
	file2 := retornoBB(8, []map[string]any{{"nosso": b1d["nosso_numero"], "venc": "10122026", "valor": "500.00", "pago": "500.00"}})
	rr = e.importar(t, "CB131226.RET", file2)
	expect(t, rr, 201)
	it := rr.M()["itens"].([]any)[0].(map[string]any)
	if it["acao"] != "nenhuma" || !strings.Contains(it["aviso"].(string), "já foi baixado") {
		t.Fatalf("pagamento repetido: %v", it)
	}
	ap = e.c.do("POST", "/v1/financeiro/boletos/retornos/"+rr.M()["id"].(string)+"/aplicar", map[string]any{"itens": []map[string]any{{"id": it["id"], "baixar": true}}})
	expect(t, ap, 200)
	if ap.M()["itens"].([]any)[0].(map[string]any)["resultado"] != "ja_baixado" || len(lancamentoStatus(t, e.c, ids[0])["baixas"].([]any)) != 1 {
		t.Fatalf("baixa repetida: %s", ap.Body)
	}
	// retorno processado não aplica de novo
	expect(t, e.c.do("POST", "/v1/financeiro/boletos/retornos/"+id+"/aplicar", map[string]any{"itens": []map[string]any{}}), 409)
	// histórico
	l2 := e.c.do("GET", "/v1/financeiro/boletos/retornos", nil)
	expect(t, l2, 200)
	if l2.M()["total"].(float64) != 2 {
		t.Fatalf("retornos: %s", l2.Body)
	}
}

func TestBoletosRetornoComDiferencaEArquivoInvalido(t *testing.T) {
	h := setup(t)
	e := montarBoletos(t, h, "Boleto Diferenca")
	ids := e.receber(t, nil)
	e.gerar(t, ids...)
	b := e.boletos(t, "")[0]
	e.remessa(t, b["id"].(string))

	// pagou R$ 400,00 de um boleto de R$ 500,00: a diferença aparece e dá para recusar a baixa
	rr := e.importar(t, "R.RET", retornoBB(1, []map[string]any{{"nosso": b["nosso_numero"], "venc": "10122026", "valor": "500.00", "pago": "400.00"}}))
	expect(t, rr, 201)
	it := rr.M()["itens"].([]any)[0].(map[string]any)
	if it["diferenca"] != "-100.00" {
		t.Fatalf("diferença: %v", it)
	}
	// valor do banco diferente do boleto: aviso
	rr = e.importar(t, "R2.RET", retornoBB(2, []map[string]any{{"nosso": b["nosso_numero"], "venc": "10122026", "valor": "450.00", "pago": "450.00"}}))
	expect(t, rr, 201)
	if aviso := rr.M()["itens"].([]any)[0].(map[string]any)["aviso"].(string); !strings.Contains(aviso, "450.00") {
		t.Fatalf("aviso de valor: %q", aviso)
	}
	// linha não marcada continua pendente: o retorno não fecha
	id := rr.M()["id"].(string)
	ap := e.c.do("POST", "/v1/financeiro/boletos/retornos/"+id+"/aplicar", map[string]any{"itens": []map[string]any{}})
	expect(t, ap, 200)
	if ap.M()["status"] != "conferencia" || ap.M()["pendentes"].(float64) != 1 || lancamentoStatus(t, e.c, ids[0])["status"] != "em_aberto" {
		t.Fatalf("sem marcar nada: %s", ap.Body)
	}
	// descartar a conferência libera o arquivo para ler de novo
	expect(t, e.c.do("DELETE", "/v1/financeiro/boletos/retornos/"+id, nil), 204)
	expect(t, e.c.do("GET", "/v1/financeiro/boletos/retornos/"+id, nil), 404)

	// arquivos que não servem
	r := e.importar(t, "lixo.ret", []byte("isto não é CNAB\r\n"))
	expect(t, r, 422)
	if !strings.Contains(texto(r), "header CNAB 240") {
		t.Fatalf("mensagem: %s", r.Body)
	}
	rem, _ := cnab.Obter("001", "cnab240")
	_ = rem
	remessa := e.c.do("GET", "/v1/financeiro/boletos/remessas", nil).M()["items"].([]any)[0].(map[string]any)
	arq := e.c.do("GET", "/v1/financeiro/boletos/remessas/"+remessa["id"].(string)+"/arquivo", nil)
	r = e.importar(t, "remessa.rem", arq.Body)
	expect(t, r, 422)
	if !strings.Contains(texto(r), "remessa, não um retorno") {
		t.Fatalf("remessa como retorno: %s", r.Body)
	}
	expect(t, e.importar(t, "vazio.ret", nil), 422)
}

// retornoItau monta um retorno CNAB 400 do Itaú de uma conta, com uma liquidação normal (valores em centavos, 13
// posições).
func retornoItau(agencia, conta, nosso, pago string) []byte {
	return retornoItauOc(agencia, conta, nosso, "06", pago)
}

func retornoItauOc(agencia, conta, nosso, codigo, pago string) []byte {
	set := func(l []byte, ini, fim int, s string) { copy(l[ini-1:fim], s) }
	nova := func() []byte { return []byte(strings.Repeat(" ", 400)) }
	h := nova()
	set(h, 1, 9, "02RETORNO")
	set(h, 27, 30, agencia)
	set(h, 31, 32, "00")
	set(h, 33, 37, conta)
	set(h, 47, 76, "LOJA BOLETO TESTE LTDA")
	set(h, 77, 79, "341")
	set(h, 95, 100, "121226")
	d := nova()
	set(d, 1, 1, "1")
	set(d, 63, 70, nosso)
	set(d, 109, 110, codigo)
	set(d, 111, 116, "111226")
	set(d, 147, 152, "101226")
	set(d, 153, 165, "0000000050000")
	set(d, 254, 266, pago)
	t := nova()
	set(t, 1, 1, "9")
	return []byte(string(h) + "\r\n" + string(d) + "\r\n" + string(t) + "\r\n")
}

func TestBoletosRetornoDeOutraContaEhRecusado(t *testing.T) {
	h := setup(t)
	e := montarBoletos(t, h, "Boleto Duas Contas")
	itau := func(nome, conta string) (boletoEnv, map[string]any) {
		r := e.c.do("POST", "/v1/financeiro/contas-bancarias", map[string]any{"nome": nome, "banco": "Itaú", "agencia": "0057", "conta": conta})
		expect(t, r, 201)
		contaID := r.M()["id"].(string)
		r = e.c.do("POST", "/v1/financeiro/formas-pagamento", map[string]any{"nome": "Boleto " + nome, "tipo": "boleto", "conta_bancaria_id": contaID, "emite_boleto": true})
		expect(t, r, 201)
		forma := r.M()["id"].(string)
		expect(t, e.c.do("PUT", "/v1/financeiro/formas-pagamento/"+forma+"/boleto", map[string]any{"conta_bancaria_id": contaID, "banco": "341", "formato": "cnab400", "carteira": "109"}), 200)
		out := e
		out.forma = forma
		ids := out.receber(t, map[string]any{"forma_pagamento_id": forma, "conta_bancaria_id": contaID})
		res := out.gerar(t, ids...)
		if len(res["gerados"].([]any)) != 1 {
			t.Fatalf("gerar boleto Itaú: %v", res)
		}
		return out, out.boletos(t, "lancamento_id="+ids[0])[0]
	}
	contaA, boletoA := itau("Itaú A", "72040-3")
	contaB, boletoB := itau("Itaú B", "11111-2")
	for _, b := range []map[string]any{boletoA, boletoB} {
		if !strings.HasPrefix(b["nosso_numero"].(string), "109/00000001-") {
			t.Fatalf("as duas contas têm o boleto 00000001: %v", b["nosso_numero"])
		}
	}

	arq := retornoItau("0057", "72040", "00000001", "0000000050000")
	r := contaB.importar(t, "A.RET", arq)
	expect(t, r, 422)
	if !strings.Contains(texto(r), "outra conta de cobrança") || !strings.Contains(texto(r), "72040") {
		t.Fatalf("retorno da conta A na forma da conta B: %s", r.Body)
	}
	r = contaA.importar(t, "A.RET", arq)
	expect(t, r, 201)
	if it := r.M()["itens"].([]any)[0].(map[string]any); it["boleto_id"] != boletoA["id"] || it["acao"] != "baixar" {
		t.Fatalf("o retorno da conta A casa com o boleto da conta A: %v", it)
	}
	// Itaú 07 é liquidação parcial: baixa o que foi pago e o boleto continua registrado; o restante chega depois
	contaA.remessa(t, boletoA["id"].(string))
	rr := contaA.importar(t, "A07.RET", retornoItauOc("0057", "72040", "00000001", "07", "0000000020000"))
	expect(t, rr, 201)
	aplicar := func(rr resp) map[string]any {
		t.Helper()
		it := rr.M()["itens"].([]any)[0].(map[string]any)
		ap := e.c.do("POST", "/v1/financeiro/boletos/retornos/"+rr.M()["id"].(string)+"/aplicar", map[string]any{"itens": []map[string]any{{"id": it["id"], "baixar": true}}})
		expect(t, ap, 200)
		return ap.M()["itens"].([]any)[0].(map[string]any)
	}
	if got := aplicar(rr); got["resultado"] != "baixado" || !strings.Contains(got["mensagem"].(string), "continua registrado") {
		t.Fatalf("Itaú 07: %v", got)
	}
	lancA := boletoA["lancamento_id"].(string)
	if l := lancamentoStatus(t, e.c, lancA); l["saldo"] != "300.00" {
		t.Fatalf("Itaú 07, lançamento: %v", l)
	}
	if b := contaA.boletos(t, "lancamento_id="+lancA)[0]; b["situacao"] != "enviado" {
		t.Fatalf("Itaú 07, o boleto continua registrado: %v", b)
	}
	rr = contaA.importar(t, "A06.RET", retornoItau("0057", "72040", "00000001", "0000000030000"))
	expect(t, rr, 201)
	if got := aplicar(rr); got["resultado"] != "baixado" || got["mensagem"] != "" {
		t.Fatalf("Itaú 06 do restante: %v", got)
	}
	if l := lancamentoStatus(t, e.c, lancA); l["saldo"] != "0.00" || len(l["baixas"].([]any)) != 2 {
		t.Fatalf("Itaú 06 do restante, lançamento: %v", l)
	}
	if b := contaA.boletos(t, "lancamento_id="+lancA)[0]; b["situacao"] != "pago" {
		t.Fatalf("Itaú 06 do restante, boleto: %v", b)
	}

	// o Banco do Brasil confere convênio, agência e conta
	for nome, muda := range map[string]func([]byte){
		"convênio": func(l []byte) { copy(l[32:41], "007654321") },
		"agência":  func(l []byte) { copy(l[52:57], "09999") },
		"conta":    func(l []byte) { copy(l[58:70], "000000099999") },
	} {
		bb := retornoBB(40, []map[string]any{{"nosso": "1", "venc": "10122026", "valor": "1.00", "pago": "1.00"}})
		muda(bb)
		r = e.importar(t, "BB.RET", bb)
		expect(t, r, 422)
		if !strings.Contains(texto(r), "outra conta de cobrança") {
			t.Fatalf("BB com %s diferente: %s", nome, r.Body)
		}
	}
}

func TestBoletosPagamentoParcialEEstorno(t *testing.T) {
	h := setup(t)
	e := montarBoletos(t, h, "Boleto Parcial")
	ids := e.receber(t, nil)
	e.gerar(t, ids...)
	b := e.boletos(t, "")[0]
	e.remessa(t, b["id"].(string))

	rr := e.importar(t, "R.RET", retornoBB(1, []map[string]any{{"nosso": b["nosso_numero"], "venc": "10122026", "valor": "500.00", "pago": "400.00", "juros": "10.00", "desconto": "5.00"}}))
	expect(t, rr, 201)
	it := rr.M()["itens"].([]any)[0].(map[string]any)
	ap := e.c.do("POST", "/v1/financeiro/boletos/retornos/"+rr.M()["id"].(string)+"/aplicar", map[string]any{"itens": []map[string]any{{"id": it["id"], "baixar": true}}})
	expect(t, ap, 200)
	linha := ap.M()["itens"].([]any)[0].(map[string]any)
	if linha["resultado"] != "baixado" || linha["baixa_id"] == nil || !strings.Contains(linha["mensagem"].(string), "Baixa parcial") || !strings.Contains(linha["mensagem"].(string), "R$ 105,00") {
		t.Fatalf("linha da baixa parcial: %v", linha)
	}
	// principal = 400 - 10 de juros + 5 de desconto = 395; ficam 105 em aberto
	l := lancamentoStatus(t, e.c, ids[0])
	baixas := l["baixas"].([]any)
	if len(baixas) != 1 || baixas[0].(map[string]any)["valor"] != "395.00" || baixas[0].(map[string]any)["id"] != linha["baixa_id"] || l["saldo"] != "105.00" || l["status"] == "confirmado" {
		t.Fatalf("lançamento depois do pagamento parcial: %v", l)
	}
	depois := e.boletos(t, "")[0]
	if depois["situacao"] != "pago" || depois["valor_pago"] != "400.00" || depois["pago_em"] != "2026-12-11" {
		t.Fatalf("boleto depois do pagamento parcial: %v", depois)
	}

	// estornar a baixa volta o boleto para enviado e o lançamento para o saldo inteiro
	expect(t, e.c.do("POST", "/v1/financeiro/contas-a-receber/"+ids[0]+"/cancelar-confirmacao", map[string]any{}), 200)
	depois = e.boletos(t, "")[0]
	if depois["situacao"] != "enviado" || depois["valor_pago"] != "" || depois["pago_em"] != "" {
		t.Fatalf("boleto depois do estorno: %v", depois)
	}
	if l = lancamentoStatus(t, e.c, ids[0]); l["saldo"] != "500.00" {
		t.Fatalf("lançamento depois do estorno: %v", l)
	}
	ev := e.c.do("GET", "/v1/financeiro/boletos/"+b["id"].(string)+"/eventos", nil)
	expect(t, ev, 200)
	if !strings.Contains(texto(ev), "pagamento_estornado") {
		t.Fatalf("eventos do boleto: %s", ev.Body)
	}

	// pago acima do devido só quita o saldo; pago que não cobre os juros não baixa
	rr = e.importar(t, "R2.RET", retornoBB(2, []map[string]any{{"nosso": b["nosso_numero"], "venc": "10122026", "valor": "500.00", "pago": "10.00", "juros": "10.00"}}))
	expect(t, rr, 201)
	it = rr.M()["itens"].([]any)[0].(map[string]any)
	ap = e.c.do("POST", "/v1/financeiro/boletos/retornos/"+rr.M()["id"].(string)+"/aplicar", map[string]any{"itens": []map[string]any{{"id": it["id"], "baixar": true}}})
	expect(t, ap, 200)
	if got := ap.M()["itens"].([]any)[0].(map[string]any); got["resultado"] != "erro" || len(lancamentoStatus(t, e.c, ids[0])["baixas"].([]any)) != 1 {
		t.Fatalf("pago só com juros: %v", got)
	}
	rr = e.importar(t, "R3.RET", retornoBB(3, []map[string]any{{"nosso": b["nosso_numero"], "venc": "10122026", "valor": "500.00", "pago": "700.00"}}))
	expect(t, rr, 201)
	it = rr.M()["itens"].([]any)[0].(map[string]any)
	ap = e.c.do("POST", "/v1/financeiro/boletos/retornos/"+rr.M()["id"].(string)+"/aplicar", map[string]any{"itens": []map[string]any{{"id": it["id"], "baixar": true}}})
	expect(t, ap, 200)
	if l = lancamentoStatus(t, e.c, ids[0]); l["status"] != "confirmado" || l["saldo"] != "0.00" {
		t.Fatalf("pago acima do saldo: %v", l)
	}
}

func TestBoletosLancamentoComBoletoAtivoNaoMudaCobranca(t *testing.T) {
	h := setup(t)
	e := montarBoletos(t, h, "Boleto Edicao")
	ids := e.receber(t, nil)
	e.gerar(t, ids...)
	bid := e.boletos(t, "")[0]["id"].(string)
	url := "/v1/financeiro/contas-a-receber/" + ids[0]
	corpo := func(extra map[string]any) map[string]any {
		m := e.b.receber(map[string]any{"pessoa_id": e.cliente, "vencimento": diaRelogio(10)}) // o mesmo vencimento do lançamento criado por e.receber
		for k, v := range extra {
			m[k] = v
		}
		return m
	}
	outro := e.c.do("POST", "/v1/clientes", clientePJ("11222333000181", "Outro Cliente"))
	expect(t, outro, 201)

	// o que não muda a cobrança continua editável
	expect(t, e.c.do("PUT", url, corpo(map[string]any{"descricao": "Venda a prazo revisada"})), 200)
	for campo, extra := range map[string]map[string]any{
		"valor":      {"valor": "600,00"},
		"juros":      {"juros": "5,00"},
		"desconto":   {"desconto": "5,00"},
		"vencimento": {"vencimento": diaRelogio(20)}, // difere do vencimento do lançamento (hoje + 10)
		"cliente":    {"pessoa_id": outro.M()["id"]},
		"forma":      {"forma_pagamento_id": e.b.din},
	} {
		r := e.c.do("PUT", url, corpo(extra))
		expect(t, r, 409)
		if !strings.Contains(texto(r), "boleto em aberto") {
			t.Fatalf("%s: %s", campo, r.Body)
		}
	}
	expect(t, e.c.do("POST", "/v1/financeiro/boletos/"+bid+"/cancelar", nil), 200)
	r := e.c.do("PUT", url, corpo(map[string]any{"valor": "600,00"}))
	expect(t, r, 200)
	if r.M()["saldo"] != "600.00" {
		t.Fatalf("edição depois de cancelar o boleto: %s", r.Body)
	}
}

func TestBoletosNossoNumeroNaoRepeteAoMudarContaOuCarteira(t *testing.T) {
	h := setup(t)
	e := montarBoletos(t, h, "Boleto Escopo")
	ids := e.receber(t, nil)
	gerarECancelar := func(esperado string, cancelar bool) string {
		t.Helper()
		if res := e.gerar(t, ids...); len(res["gerados"].([]any)) != 1 {
			t.Fatalf("gerar: %v", res)
		}
		b := e.boletos(t, "lancamento_id="+ids[0]+"&situacao=nao_enviado")[0]
		if b["nosso_numero"] != esperado {
			t.Fatalf("nosso número %v, esperado %s", b["nosso_numero"], esperado)
		}
		if cancelar {
			expect(t, e.c.do("POST", "/v1/financeiro/boletos/"+b["id"].(string)+"/cancelar", nil), 200)
		}
		return b["id"].(string)
	}
	gerarECancelar("12345670000000001", true)

	// no BB a numeração é do convênio: trocar a carteira não recomeça
	cfg := configBB(e.b.conta)
	cfg["carteira"] = "18"
	expect(t, e.c.do("PUT", "/v1/financeiro/formas-pagamento/"+e.forma+"/boleto", cfg), 200)
	gerarECancelar("12345670000000002", true)

	// nem trocar a conta
	r := e.c.do("POST", "/v1/financeiro/contas-bancarias", map[string]any{"nome": "Outra conta BB", "banco": "Banco do Brasil", "agencia": "4321-0", "conta": "54321-9"})
	expect(t, r, 201)
	conta3 := r.M()["id"].(string)
	expect(t, e.c.do("PUT", "/v1/financeiro/formas-pagamento/"+e.forma+"/boleto", configBB(conta3)), 200)
	bid := gerarECancelar("12345670000000003", false)

	// com boleto ativo, agência e conta da conta bancária ficam travadas; o resto pode mudar
	url := "/v1/financeiro/contas-bancarias/" + conta3
	r = e.c.do("PUT", url, map[string]any{"nome": "Outra conta BB", "banco": "Banco do Brasil", "agencia": "9999-0", "conta": "54321-9"})
	expect(t, r, 409)
	if !strings.Contains(texto(r), "boletos em aberto") {
		t.Fatalf("trocar agência: %s", r.Body)
	}
	expect(t, e.c.do("PUT", url, map[string]any{"nome": "Outra conta BB", "banco": "Banco do Brasil", "agencia": "4321-0", "conta": "99999-9"}), 409)
	expect(t, e.c.do("PUT", url, map[string]any{"nome": "Conta BB renomeada", "banco": "Banco do Brasil", "agencia": "4321-0", "conta": "54321-9"}), 200)

	// boleto cancelado depois de enviado ainda precisa ir ao banco como pedido de baixa: a conta continua travada
	e.remessa(t, bid)
	expect(t, e.c.do("POST", "/v1/financeiro/boletos/"+bid+"/cancelar", nil), 200)
	expect(t, e.c.do("PUT", url, map[string]any{"nome": "Conta BB renomeada", "banco": "Banco do Brasil", "agencia": "9999-0", "conta": "54321-9"}), 409)
	e.remessa(t, bid)
	expect(t, e.c.do("PUT", url, map[string]any{"nome": "Conta BB renomeada", "banco": "Banco do Brasil", "agencia": "9999-0", "conta": "54321-9"}), 200)
}

func TestBoletosRegrasDeGeracaoCancelamentoEProtesto(t *testing.T) {
	h := setup(t)
	e := montarBoletos(t, h, "Boleto Regras")

	// forma sem emissão de boleto e lançamento sem cliente
	semCliente := e.c.do("POST", "/v1/financeiro/contas-a-receber", e.b.receber(nil))
	expect(t, semCliente, 201)
	r := e.c.do("POST", "/v1/financeiro/boletos", map[string]any{"lancamento_ids": []string{semCliente.M()["id"].(string)}})
	if erros := r.M()["erros"].([]any); len(erros) != 1 || !strings.Contains(erros[0].(map[string]any)["mensagem"].(string), "cliente") {
		t.Fatalf("sem cliente: %s", r.Body)
	}
	din := e.c.do("POST", "/v1/financeiro/contas-a-receber", e.b.receber(map[string]any{"pessoa_id": e.cliente, "forma_pagamento_id": e.b.din}))
	expect(t, din, 201)
	r = e.c.do("POST", "/v1/financeiro/boletos", map[string]any{"lancamento_ids": []string{din.M()["id"].(string)}})
	if erros := r.M()["erros"].([]any); len(erros) != 1 || !strings.Contains(erros[0].(map[string]any)["mensagem"].(string), "não emite boletos") {
		t.Fatalf("forma sem boleto: %s", r.Body)
	}
	// cliente sem CPF/CNPJ válido
	semDoc := e.c.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Cliente Sem Documento"})
	expect(t, semDoc, 201)
	ld := e.receber(t, map[string]any{"pessoa_id": semDoc.M()["id"]})
	r = e.c.do("POST", "/v1/financeiro/boletos", map[string]any{"lancamento_ids": ld})
	if erros := r.M()["erros"].([]any); len(erros) != 1 || !strings.Contains(erros[0].(map[string]any)["mensagem"].(string), "CPF ou CNPJ") {
		t.Fatalf("cliente sem documento: %s", r.Body)
	}
	if el := e.c.do("GET", "/v1/financeiro/boletos/elegiveis", nil).M()["items"].([]any); len(el) != 2 {
		t.Fatalf("elegíveis (sem a forma dinheiro): %v", el)
	}

	// boleto que ainda não foi ao banco: cancela na hora e libera outro
	ids := e.receber(t, map[string]any{"vencimento": relogioFixo(t).AddDate(0, 0, 40).Format("2006-01-02")})
	e.gerar(t, ids...)
	b := e.boletos(t, "lancamento_id="+ids[0])[0]
	bid := b["id"].(string)
	// lançamento com boleto em aberto não cancela nem exclui
	expect(t, e.c.do("POST", "/v1/financeiro/contas-a-receber/"+ids[0]+"/cancelar", nil), 409)
	expect(t, e.c.do("POST", "/v1/financeiro/contas-a-receber/excluir", map[string]any{"ids": ids}), 409)
	r = e.c.do("POST", "/v1/financeiro/boletos/"+bid+"/cancelar", nil)
	expect(t, r, 200)
	if r.M()["situacao"] != "cancelado" || r.M()["instrucao"] != "" {
		t.Fatalf("cancelar não enviado: %s", r.Body)
	}
	expect(t, e.c.do("POST", "/v1/financeiro/boletos/"+bid+"/cancelar", nil), 409)
	e.gerar(t, ids...)
	novo := e.boletos(t, "lancamento_id="+ids[0]+"&situacao=nao_enviado")
	if len(novo) != 1 || novo[0]["nosso_numero"] != "12345670000000002" {
		t.Fatalf("novo boleto: %v", novo)
	}

	// enviado: cancelar pede baixa na próxima remessa, uma vez só
	nid := novo[0]["id"].(string)
	e.remessa(t, nid)
	expect(t, e.c.do("POST", "/v1/financeiro/boletos/"+nid+"/protestar", nil), 409) // ainda não venceu (o vencimento padrão é hoje + 10)
	r = e.c.do("POST", "/v1/financeiro/boletos/"+nid+"/cancelar", nil)
	expect(t, r, 200)
	if r.M()["situacao"] != "cancelado" || r.M()["instrucao"] != "baixa" {
		t.Fatalf("cancelar enviado: %s", r.Body)
	}
	if p := e.boletos(t, "situacao=pendente_remessa"); len(p) != 1 || p[0]["id"] != nid {
		t.Fatalf("pendentes de remessa: %v", p)
	}
	rem := e.remessa(t, nid)
	if it := rem["itens"].([]any)[0].(map[string]any); it["movimento"] != "baixa" {
		t.Fatalf("movimento: %v", rem)
	}
	arq := e.c.do("GET", "/v1/financeiro/boletos/remessas/"+rem["id"].(string)+"/arquivo", nil)
	if !strings.Contains(strings.Split(string(arq.Body), "\r\n")[2], "P 02") {
		t.Fatalf("segmento P da baixa: %q", strings.Split(string(arq.Body), "\r\n")[2])
	}
	expect(t, e.c.do("POST", "/v1/financeiro/boletos/remessas", map[string]any{"forma_pagamento_id": e.forma, "boleto_ids": []string{nid}}), 409)
	if b := e.boletos(t, "lancamento_id="+ids[0]+"&situacao=cancelado"); len(b) != 2 || b[0]["instrucao"] != "" {
		t.Fatalf("depois da remessa de baixa: %v", b)
	}
	// com o boleto cancelado o lançamento pode ser cancelado
	expect(t, e.c.do("POST", "/v1/financeiro/contas-a-receber/"+ids[0]+"/cancelar", nil), 200)

	// protesto: só boleto enviado e vencido
	vencido := e.receber(t, map[string]any{"vencimento": "2026-01-10"})
	e.gerar(t, vencido...)
	vb := e.boletos(t, "lancamento_id="+vencido[0])[0]["id"].(string)
	expect(t, e.c.do("POST", "/v1/financeiro/boletos/"+vb+"/protestar", nil), 409) // não enviado
	e.remessa(t, vb)
	r = e.c.do("POST", "/v1/financeiro/boletos/"+vb+"/protestar", nil)
	expect(t, r, 200)
	if r.M()["instrucao"] != "protesto" || r.M()["situacao"] != "enviado" {
		t.Fatalf("protestar: %s", r.Body)
	}
	expect(t, e.c.do("POST", "/v1/financeiro/boletos/"+vb+"/protestar", nil), 409) // já pendente
	rem = e.remessa(t, vb)
	if rem["itens"].([]any)[0].(map[string]any)["movimento"] != "protesto" {
		t.Fatalf("remessa de protesto: %v", rem)
	}
	// o banco confirma o protesto no retorno
	bv := e.boletos(t, "lancamento_id="+vencido[0])[0]
	rr := e.importar(t, "P.RET", retornoBB(3, []map[string]any{{"nosso": bv["nosso_numero"], "venc": "10012026", "valor": "500.00", "pago": "0.00", "codigo": "19"}}))
	expect(t, rr, 201)
	expect(t, e.c.do("POST", "/v1/financeiro/boletos/retornos/"+rr.M()["id"].(string)+"/aplicar", map[string]any{"itens": []map[string]any{}}), 200)
	if got := e.boletos(t, "lancamento_id="+vencido[0])[0]["situacao"]; got != "protestado" {
		t.Fatalf("situação depois do retorno de protesto: %v", got)
	}
	// rejeição pelo banco: o boleto volta a poder ser emitido de novo
	rj := e.receber(t, nil)
	e.gerar(t, rj...)
	rb := e.boletos(t, "lancamento_id="+rj[0])[0]
	e.remessa(t, rb["id"].(string))
	rr = e.importar(t, "J.RET", retornoBB(4, []map[string]any{{"nosso": rb["nosso_numero"], "venc": "10122026", "valor": "500.00", "pago": "0.00", "codigo": "03"}}))
	expect(t, rr, 201)
	expect(t, e.c.do("POST", "/v1/financeiro/boletos/retornos/"+rr.M()["id"].(string)+"/aplicar", map[string]any{"itens": []map[string]any{}}), 200)
	if got := e.boletos(t, "lancamento_id="+rj[0])[0]["situacao"]; got != "rejeitado" {
		t.Fatalf("rejeitado: %v", got)
	}
	if res := e.gerar(t, rj...); len(res["gerados"].([]any)) != 1 {
		t.Fatalf("regerar depois da rejeição: %v", res)
	}
}

func TestBoletosConfiguracao(t *testing.T) {
	h := setup(t)
	e := montarBoletos(t, h, "Boleto Config")

	r := e.c.do("GET", "/v1/financeiro/boletos/bancos", nil)
	expect(t, r, 200)
	var bancos []map[string]any
	r.JSON(&bancos)
	pendentes, prontos := 0, 0
	for _, b := range bancos {
		if b["homologado"] != false {
			t.Fatalf("banco homologado sem arquivo real: %v", b)
		}
		if len(b["formatos"].([]any)) == 0 {
			pendentes++
		} else {
			prontos++
		}
	}
	// F-20: o Banco Inter (077, layout «api») entra no catálogo ao lado dos 9 layouts CNAB e do HSBC pendente; F-21: o C6 (336) também
	if len(bancos) != 12 || prontos != 11 || pendentes != 1 {
		t.Fatalf("catálogo: %d bancos, %d prontos, %d pendentes", len(bancos), prontos, pendentes)
	}

	cfg := e.c.do("GET", "/v1/financeiro/formas-pagamento/"+e.forma+"/boleto", nil)
	expect(t, cfg, 200)
	m := cfg.M()
	if m["configurado"] != true || m["banco_nome"] != "Banco do Brasil" || m["homologado"] != false || len(m["pendencias"].([]any)) != 0 || m["juros_mora_pct"] != "1.00" {
		t.Fatalf("config: %v", m)
	}
	// banco sem layout, layout que o banco não tem, campos do banco inválidos
	pend := configBB(e.b.conta)
	pend["banco"] = "399"
	expect(t, e.c.do("PUT", "/v1/financeiro/formas-pagamento/"+e.forma+"/boleto", pend), 422)
	bad := configBB(e.b.conta)
	bad["formato"] = "cnab400"
	expect(t, e.c.do("PUT", "/v1/financeiro/formas-pagamento/"+e.forma+"/boleto", bad), 422)
	bad = configBB(e.b.conta)
	bad["convenio"], bad["carteira"] = "123", "7"
	r = e.c.do("PUT", "/v1/financeiro/formas-pagamento/"+e.forma+"/boleto", bad)
	expect(t, r, 422)
	if !strings.Contains(texto(r), "convenio") || !strings.Contains(texto(r), "carteira") {
		t.Fatalf("campos do banco: %s", r.Body)
	}
	// só a modalidade boleto emite
	expect(t, e.c.do("PUT", "/v1/financeiro/formas-pagamento/"+e.b.din+"/boleto", configBB(e.b.conta)), 422)

	// com boleto em aberto não dá para trocar de convênio
	ids := e.receber(t, nil)
	e.gerar(t, ids...)
	troca := configBB(e.b.conta)
	troca["convenio"] = "7654321"
	expect(t, e.c.do("PUT", "/v1/financeiro/formas-pagamento/"+e.forma+"/boleto", troca), 409)
	// mas as instruções podem mudar
	instr := configBB(e.b.conta)
	instr["instrucao1"] = "Protestar após 5 dias"
	expect(t, e.c.do("PUT", "/v1/financeiro/formas-pagamento/"+e.forma+"/boleto", instr), 200)

	// loja sem CNPJ aparece como pendência e impede o boleto
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE lojas SET cnpj = '' WHERE tenant_id = (SELECT id FROM tenants WHERE nome = 'Boleto Config')`); err != nil {
		t.Fatal(err)
	}
	cfg = e.c.do("GET", "/v1/financeiro/formas-pagamento/"+e.forma+"/boleto", nil)
	if p := cfg.M()["pendencias"].([]any); len(p) != 1 || !strings.Contains(p[0].(string), "CNPJ") {
		t.Fatalf("pendências: %s", cfg.Body)
	}
	novo := e.receber(t, nil)
	r = e.c.do("POST", "/v1/financeiro/boletos", map[string]any{"lancamento_ids": novo})
	if erros := r.M()["erros"].([]any); len(erros) != 1 || !strings.Contains(erros[0].(map[string]any)["mensagem"].(string), "CNPJ") {
		t.Fatalf("sem CNPJ: %s", r.Body)
	}
}

func TestBoletosNossoNumeroSobConcorrencia(t *testing.T) {
	h := setup(t)
	e := montarBoletos(t, h, "Boleto Concorrencia")
	const n = 10
	var ids []string
	for i := 0; i < n; i++ {
		ids = append(ids, e.receber(t, nil)...)
	}
	var wg sync.WaitGroup
	status := make([]int, n)
	for i := range ids {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			status[i] = e.c.do("POST", "/v1/financeiro/boletos", map[string]any{"lancamento_ids": []string{ids[i]}}).Status
		}(i)
	}
	wg.Wait()
	for i, s := range status {
		if s != 201 {
			t.Fatalf("geração %d: %d", i, s)
		}
	}
	vistos := map[string]bool{}
	for _, b := range e.boletos(t, "per_page=100") {
		vistos[b["nosso_numero"].(string)] = true
	}
	if len(vistos) != n {
		t.Fatalf("%d nossos números distintos para %d boletos: %v", len(vistos), n, vistos)
	}
	for i := 1; i <= n; i++ {
		if !vistos[fmt.Sprintf("1234567%010d", i)] {
			t.Fatalf("sequência com buraco: faltou %d em %v", i, vistos)
		}
	}
	// o mesmo lançamento gerado em paralelo vira um boleto só
	um := e.receber(t, nil)
	var codes [6]int
	for i := range codes {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			codes[i] = e.c.do("POST", "/v1/financeiro/boletos", map[string]any{"lancamento_ids": um}).Status
		}(i)
	}
	wg.Wait()
	if b := e.boletos(t, "lancamento_id="+um[0]); len(b) != 1 {
		t.Fatalf("%d boletos para o mesmo lançamento", len(b))
	}
}

func TestBoletosRetornoEmParaleloBaixaUmaVez(t *testing.T) {
	h := setup(t)
	e := montarBoletos(t, h, "Boleto Retorno Paralelo")
	ids := e.receber(t, nil)
	e.gerar(t, ids...)
	b := e.boletos(t, "")[0]
	e.remessa(t, b["id"].(string))
	rr := e.importar(t, "P.RET", retornoBB(1, []map[string]any{{"nosso": b["nosso_numero"], "venc": "10122026", "valor": "500.00", "pago": "500.00"}}))
	expect(t, rr, 201)
	id := rr.M()["id"].(string)
	item := rr.M()["itens"].([]any)[0].(map[string]any)["id"]
	var wg sync.WaitGroup
	codes := make([]int, 5)
	for i := range codes {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			codes[i] = e.c.do("POST", "/v1/financeiro/boletos/retornos/"+id+"/aplicar", map[string]any{"itens": []map[string]any{{"id": item, "baixar": true}}}).Status
		}(i)
	}
	wg.Wait()
	ok := 0
	for _, c := range codes {
		if c == 200 {
			ok++
		}
	}
	if ok != 1 {
		t.Fatalf("aplicações simultâneas: %v (esperava exatamente uma com sucesso, as outras 409)", codes)
	}
	if n := len(lancamentoStatus(t, e.c, ids[0])["baixas"].([]any)); n != 1 {
		t.Fatalf("%d baixas", n)
	}
	// importações simultâneas do mesmo arquivo viram uma conferência só
	file := retornoBB(2, []map[string]any{{"nosso": b["nosso_numero"], "venc": "10122026", "valor": "500.00", "pago": "500.00"}})
	results := make([]resp, 4)
	for i := range results {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			results[i] = e.importar(t, "S.RET", file)
		}(i)
	}
	wg.Wait()
	novos := 0
	for _, r := range results {
		if r.Status == 201 && r.M()["reimportado_de"] == nil {
			novos++
		}
	}
	if novos != 1 {
		t.Fatalf("importações simultâneas do mesmo arquivo: %d novas", novos)
	}
	if n := e.c.do("GET", "/v1/financeiro/boletos/retornos", nil).M()["total"].(float64); n != 2 {
		t.Fatalf("%v retornos guardados", n)
	}
}

func TestBoletosPermissoes(t *testing.T) {
	h := setup(t)
	e := montarBoletos(t, h, "Boleto Perm")
	ids := e.receber(t, nil)
	e.gerar(t, ids...)
	b := e.boletos(t, "")[0]["id"].(string)

	var me map[string]any
	e.c.do("GET", "/v1/auth/me", nil).JSON(&me)
	loja := me["loja_atual"].(map[string]any)["id"].(string)
	r := e.c.do("POST", "/v1/grupos-acesso", map[string]any{"nome": "Só ver boletos", "permissoes": []string{"financeiro.boletos.ver", "financeiro.receber.ver"}})
	expect(t, r, 201)
	grupo := r.M()["id"].(string)
	expect(t, e.c.do("POST", "/v1/funcionarios", map[string]any{"nome": "Consulta", "email": "consulta@boleto.nitrous.test", "lojas": []string{loja},
		"acesso": map[string]any{"permitir": true, "grupo_id": grupo, "senha": "consulta-123"}}), 201)
	r = h.anon().do("POST", "/v1/auth/login", map[string]any{"email": "consulta@boleto.nitrous.test", "senha": "consulta-123"})
	expect(t, r, 200)
	u := &client{h: h, token: r.M()["access_token"].(string)}
	expect(t, u.do("GET", "/v1/financeiro/boletos", nil), 200)
	expect(t, u.do("GET", "/v1/financeiro/boletos/"+b, nil), 200)
	expect(t, u.do("POST", "/v1/financeiro/boletos", map[string]any{"lancamento_ids": ids}), 403)
	expect(t, u.do("POST", "/v1/financeiro/boletos/"+b+"/cancelar", nil), 403)
	expect(t, u.do("POST", "/v1/financeiro/boletos/"+b+"/protestar", nil), 403)
	expect(t, u.do("POST", "/v1/financeiro/boletos/remessas", map[string]any{"forma_pagamento_id": e.forma, "boleto_ids": []string{b}}), 403)
	expect(t, u.do("GET", "/v1/financeiro/boletos/remessas/"+uuidZero+"/arquivo", nil), 403)
	expect(t, u.do("PUT", "/v1/financeiro/formas-pagamento/"+e.forma+"/boleto", configBB(e.b.conta)), 403)
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	fw, _ := w.CreateFormFile("arquivo", "x.ret")
	fw.Write([]byte("x"))
	w.Close()
	req, _ := http.NewRequest(http.MethodPost, h.srv.URL+"/v1/financeiro/boletos/retornos?forma_pagamento_id="+e.forma, &buf)
	req.Header.Set("Content-Type", w.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+u.token)
	expect(t, u.send(req), 403)
}

const uuidZero = "00000000-0000-0000-0000-000000000000"

func TestIsolamentoBoletos(t *testing.T) {
	h := setup(t)
	a := montarBoletos(t, h, "Boleto A")
	bb := montarBoletos(t, h, "Boleto B")
	ids := a.receber(t, nil)
	a.gerar(t, ids...)
	boleto := a.boletos(t, "")[0]
	bid := boleto["id"].(string)
	rem := a.remessa(t, bid)
	rr := a.importar(t, "A.RET", retornoBB(1, []map[string]any{{"nosso": boleto["nosso_numero"], "venc": "10122026", "valor": "500.00", "pago": "500.00"}}))
	expect(t, rr, 201)
	rid := rr.M()["id"].(string)

	// B não vê nada da A e não consegue usar os ids dela
	if bb.c.do("GET", "/v1/financeiro/boletos", nil).M()["total"].(float64) != 0 {
		t.Fatal("B viu boletos da A")
	}
	expect(t, bb.c.do("GET", "/v1/financeiro/boletos/"+bid, nil), 404)
	expect(t, bb.c.do("POST", "/v1/financeiro/boletos/"+bid+"/cancelar", nil), 404)
	expect(t, bb.c.do("GET", "/v1/financeiro/boletos/remessas/"+rem["id"].(string), nil), 404)
	expect(t, bb.c.do("GET", "/v1/financeiro/boletos/remessas/"+rem["id"].(string)+"/arquivo", nil), 404)
	expect(t, bb.c.do("GET", "/v1/financeiro/boletos/retornos/"+rid, nil), 404)
	expect(t, bb.c.do("POST", "/v1/financeiro/boletos/retornos/"+rid+"/aplicar", map[string]any{"itens": []map[string]any{}}), 404)
	expect(t, bb.c.do("DELETE", "/v1/financeiro/boletos/retornos/"+rid, nil), 404)
	r := bb.c.do("POST", "/v1/financeiro/boletos", map[string]any{"lancamento_ids": ids})
	if erros := r.M()["erros"].([]any); len(erros) != 1 {
		t.Fatalf("B gerou boleto de lançamento da A: %s", r.Body)
	}
	expect(t, bb.c.do("POST", "/v1/financeiro/boletos/remessas", map[string]any{"forma_pagamento_id": bb.forma, "boleto_ids": []string{bid}}), 422)
	expect(t, bb.c.do("PUT", "/v1/financeiro/formas-pagamento/"+a.forma+"/boleto", configBB(bb.b.conta)), 404)
	expect(t, bb.c.do("PUT", "/v1/financeiro/formas-pagamento/"+bb.forma+"/boleto", configBB(a.b.conta)), 422)
	// o mesmo arquivo de retorno é do tenant: a B pode importar os mesmos bytes sem conflito com a A
	rb := bb.importar(t, "A.RET", retornoBB(1, []map[string]any{{"nosso": boleto["nosso_numero"], "venc": "10122026", "valor": "500.00", "pago": "500.00"}}))
	expect(t, rb, 201)
	if it := rb.M()["itens"].([]any)[0].(map[string]any); it["resultado"] != "nao_encontrado" {
		t.Fatalf("a B casou o retorno com boleto da A: %v", it)
	}

	ctx := context.Background()
	var tenantB, lojaB string
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM tenants WHERE nome = 'Boleto B'`).Scan(&tenantB)
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM lojas WHERE tenant_id = $1`, tenantB).Scan(&lojaB)
	// FK composta: nem direto no banco um boleto da B aponta para lançamento da A
	_, err := h.db.Sys.Exec(ctx, `INSERT INTO boletos (id, tenant_id, loja_id, lancamento_id, forma_pagamento_id, conta_bancaria_id, banco, formato, carteira, escopo, sequencial,
			nosso_numero, nosso_impresso, nosso_chave, numero_documento, emissao, vencimento, valor, codigo_barras, linha_digitavel)
		SELECT gen_random_uuid(), $1, $2, $3, f.id, c.id, '001', 'cnab240', '17', 'x', 99, '1', '1', '1', '1', now(), now(), 1, 'x', 'x'
		FROM formas_pagamento f, contas_bancarias c WHERE f.tenant_id = $1 AND c.tenant_id = $1 LIMIT 1`, tenantB, lojaB, ids[0])
	if err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta deveria barrar: %v", err)
	}
	for _, tabela := range []string{"boleto_configuracoes", "boletos", "boleto_remessas", "boleto_remessa_itens", "boleto_retornos", "boleto_retorno_itens", "boleto_envios"} {
		var n int
		if err := h.db.App.QueryRow(ctx, `SELECT count(*) FROM `+tabela).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 0 {
			t.Fatalf("RLS falhou em %s: %d linhas sem tenant", tabela, n)
		}
	}
}

func TestMCPBoletos(t *testing.T) {
	h := setup(t)
	e := montarBoletos(t, h, "Boleto MCP")
	ids := e.receber(t, nil)
	e.gerar(t, ids...)
	b := e.boletos(t, "")[0]

	s := h.sessaoMCP(t, e.c)
	ctx := context.Background()
	res, _ := s.CallTool(ctx, &mcp.CallToolParams{Name: "listar_boletos", Arguments: map[string]any{"situacao": "nao_enviado"}})
	if res.IsError || !strings.Contains(textoMCP(res), `"total":1`) || !strings.Contains(textoMCP(res), "Mercado Exemplo") || !strings.Contains(textoMCP(res), b["nosso_numero"].(string)) {
		t.Fatalf("listar_boletos: %s", textoMCP(res))
	}
	res, err := s.CallTool(ctx, &mcp.CallToolParams{Name: "consultar_boleto", Arguments: map[string]any{"id": b["id"]}})
	if err != nil {
		t.Fatalf("consultar_boleto: %v", err)
	}
	if res.IsError || !strings.Contains(textoMCP(res), b["linha_digitavel"].(string)) || !strings.Contains(textoMCP(res), "codigo_barras") {
		t.Fatalf("consultar_boleto: %s", textoMCP(res))
	}
	res, _ = s.CallTool(ctx, &mcp.CallToolParams{Name: "listar_boletos", Arguments: map[string]any{"situacao": "pago"}})
	if res.IsError || !strings.Contains(textoMCP(res), `"total":0`) {
		t.Fatalf("listar_boletos pagos: %s", textoMCP(res))
	}
}
