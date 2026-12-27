package app_test

import (
	"context"
	"strings"
	"testing"

	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/fiscal/sefaz"
)

// Une a X-06 (contingência com substituta) e a X-09 (validação antes de reservar): a NFC-e com tributação proibida cujo envio se
// perderia (resposta perdida e consulta 217, que levaria à contingência) é barrada com 422 pela validação do modelo em paraNotaFiscal,
// antes da reserva (não é o ensaio do XML: este só entra em jogo em TestFiscalNFCeEnsaioDoXMLBarraAntesDaContingencia). Nenhuma
// tentativa sai, nenhuma substituta nasce e a nota continua rascunho, editável; corrigida, ela segue o caminho normal da contingência.
func TestFiscalNFCeProibidaNaoChegaAContingenciaNemPrendeASubstituta(t *testing.T) {
	f := &sefazEnvioPerdido{}
	h, c, x := cenarioEmissao(t, "NFCe Proibida Contingencia", func(sefaz.Config) (fiscal.Emissor, error) { return f, nil }, false)
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"crt": 1, "uf": "BA", "cidade": "Salvador", "codigo_municipio": "2927408", "csc": "12345678901234567890123456789012"})), 200)
	ruim := grupoICMS(t, c, "Proibido na contingência", map[string]any{"situacao": "101", "origem": 0, "aliquota_credito": "2"})
	bom := grupoICMS(t, c, "Corrigido na contingência", map[string]any{"situacao": "102", "origem": 0})

	r := c.do("POST", "/v1/fiscal/nfce", corpoNFCe(x, ruim, "100.00"))
	expect(t, r, 201)
	id := r.M()["id"].(string)

	estadoDasNotas := func() (notas, substitutas, incertas, transmitindo int) {
		t.Helper()
		err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*), count(contingencia_substituta_id), count(*) FILTER (WHERE emissao_incerta), count(*) FILTER (WHERE transmitindo_desde IS NOT NULL) FROM notas_fiscais WHERE modelo=65`).Scan(&notas, &substitutas, &incertas, &transmitindo)
		if err != nil {
			t.Fatal(err)
		}
		return
	}
	for i := 0; i < 2; i++ { // a segunda tentativa prova que a primeira não reservou nada
		r = c.do("POST", "/v1/fiscal/nfce/"+id+"/emitir", nil)
		expect(t, r, 422)
		if n, s, inc, tr := estadoDasNotas(); n != 1 || s != 0 || inc != 0 || tr != 0 {
			t.Fatalf("nota presa ou substituta criada: notas=%d substitutas=%d incertas=%d transmitindo=%d", n, s, inc, tr)
		}
	}
	if f.autorizar.Load() != 0 || f.consultar.Load() != 0 {
		t.Fatalf("nada deveria ir à SEFAZ: autorizar=%d consultar=%d", f.autorizar.Load(), f.consultar.Load())
	}
	var fila struct{ Total int }
	c.do("GET", "/v1/fiscal/nfce/contingencias", nil).JSON(&fila)
	if fila.Total != 0 {
		t.Fatalf("a fila de contingência deveria estar vazia: %+v", fila)
	}
	if n := c.do("GET", "/v1/fiscal/nfce/"+id, nil).M(); n["status"] != "rascunho" || n["editavel"] != true || n["emissao_incerta"] != false {
		t.Fatalf("a nota não pode ficar presa: %v", n)
	}

	// Corrigida a tributação, o envio perdido leva à contingência pelo caminho da X-06: a tentativa fica substituída e a substituta é a pendente.
	expect(t, c.do("PUT", "/v1/fiscal/nfce/"+id, corpoNFCe(x, bom, "100.00")), 200)
	emit := c.do("POST", "/v1/fiscal/nfce/"+id+"/emitir", nil)
	expect(t, emit, 200)
	if emit.M()["forma_emissao"] != float64(9) || emit.M()["id"] == id {
		t.Fatalf("esperava a substituta em contingência: %s", emit.Body)
	}
	if n, s, _, tr := estadoDasNotas(); n != 2 || s != 1 || tr != 0 {
		t.Fatalf("depois da correção: notas=%d substitutas=%d transmitindo=%d", n, s, tr)
	}
	c.do("GET", "/v1/fiscal/nfce/contingencias", nil).JSON(&fila)
	if fila.Total != 1 {
		t.Fatalf("a substituta deveria estar na fila: %+v", fila)
	}
}

// A correção de uma contingência rejeitada também passa pelas restrições do modelo: tributação proibida volta como 422 e a nota
// rejeitada fica como estava (XML, snapshot e fila), podendo ser corrigida depois com o conteúdo regular.
func TestFiscalNFCeContingenciaCorrigidaNaoAceitaTributacaoProibida(t *testing.T) {
	h, c, x := cenarioEmissao(t, "Contingencia Corrige Proibida", nil, true)
	cfg, in := preparaNFCeBahia(t, c, x, "SIMULAR INDISPONIBILIDADE")
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE itens SET ncm='00000000' WHERE id=$1`, x.arroz); err != nil {
		t.Fatal(err)
	}
	expect(t, vendaNFCe(t, h, c, x, in), 201)
	var fila struct {
		Items []map[string]any
		Total int
	}
	c.do("GET", "/v1/fiscal/nfce/contingencias", nil).JSON(&fila)
	if fila.Total != 1 {
		t.Fatalf("sem contingência: %+v", fila)
	}
	id := fila.Items[0]["id"].(string)
	cfg["razao_social"] = "Loja Bahia"
	expect(t, c.do("PUT", "/v1/fiscal/config", cfg), 200)
	rej := c.do("POST", "/v1/fiscal/nfce/"+id+"/emitir", nil)
	expect(t, rej, 200)
	if rej.M()["status"] != "rejeitada" {
		t.Fatalf("esperava rejeição: %s", rej.Body)
	}

	nota := c.do("GET", "/v1/fiscal/nfce/"+id, nil).M()
	ruim := grupoICMS(t, c, "Proibido na correção", map[string]any{"situacao": "101", "origem": 0, "aliquota_credito": "2"})
	it := nota["itens"].([]any)[0].(map[string]any)
	corpo := func(grupo any) map[string]any {
		item := map[string]any{"item_id": it["item_id"], "quantidade": it["quantidade"], "valor_unit": it["valor_unit"], "ncm": "10063021"}
		if grupo != nil {
			item["grupo_id"] = grupo
		}
		return map[string]any{"natureza_id": nota["natureza_id"], "pagamentos": nota["pagamentos"], "info_complementar": nota["info_complementar"], "itens": []map[string]any{item}}
	}
	r := c.do("PUT", "/v1/fiscal/nfce/"+id, corpo(ruim))
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "Correção inválida") {
		t.Fatalf("a recusa deveria ser das restrições do modelo: %s", r.Body)
	}
	var xml, status string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT xml,status FROM notas_fiscais WHERE id=$1`, id).Scan(&xml, &status); err != nil || status != "rejeitada" || !strings.Contains(xml, "<NCM>00000000</NCM>") {
		t.Fatalf("a nota rejeitada não pode mudar com a correção recusada: %q %v", status, err)
	}
	c.do("GET", "/v1/fiscal/nfce/contingencias", nil).JSON(&fila)
	if fila.Total != 1 || fila.Items[0]["status"] != "rejeitada" {
		t.Fatalf("fila: %+v", fila)
	}
	expect(t, c.do("PUT", "/v1/fiscal/nfce/"+id, corpo(nil)), 200)
	expect(t, c.do("POST", "/v1/fiscal/nfce/"+id+"/emitir", nil), 200)
}
