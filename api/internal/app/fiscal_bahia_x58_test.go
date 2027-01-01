package app_test

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/fiscal/sefaz"
	"nitrous/api/internal/platform/br"
)

// X-58 (a): contingência offline da NFC-e na Bahia: prazo até o 1º dia útil seguinte, alerta e DANFE em duas vias.
func TestNFCeContingenciaBahiaPrazoDiaUtilEDuasVias(t *testing.T) {
	f := &sefazEnvioPerdido{}
	h, c, x := cenarioEmissao(t, "Contingencia Dia Util", func(sefaz.Config) (fiscal.Emissor, error) { return f, nil }, false)
	_, in := preparaNFCeBahia(t, c, x, "Loja Bahia")
	r := vendaNFCe(t, h, c, x, in)
	expect(t, r, 201)
	var fila struct {
		Items []map[string]any
		Total int
	}
	c.do("GET", "/v1/fiscal/nfce/contingencias", nil).JSON(&fila)
	if fila.Total != 1 {
		t.Fatalf("fila: %+v", fila)
	}
	it := fila.Items[0]
	// CEL-15A: a fila diz o ambiente de cada nota, que a pergunta de transmissão no celular mostra.
	if it["ambiente"] != float64(2) {
		t.Fatalf("ambiente na fila: %v", it)
	}
	emitida, _ := time.Parse(time.RFC3339Nano, it["emitida_em"].(string))
	prazo, _ := time.Parse(time.RFC3339Nano, it["prazo"].(string))
	if esperado := br.FimDoProximoDiaUtil(emitida.In(br.Fuso), "BA"); !prazo.Equal(esperado) {
		t.Fatalf("prazo %v, esperado %v", prazo, esperado)
	}
	if !strings.Contains(it["prazo_regra"].(string), "1º dia útil") || it["alerta"] != false {
		t.Fatalf("regra/alerta: %v", it)
	}
	// Prazo vencido: o alerta acende.
	id := it["id"].(string)
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE notas_fiscais SET contingencia_em = now() - interval '10 days', emissao = now() - interval '10 days' WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	fila.Items = nil
	c.do("GET", "/v1/fiscal/nfce/contingencias", nil).JSON(&fila)
	if fila.Items[0]["alerta"] != true {
		t.Fatalf("prazo vencido sem alerta: %v", fila.Items[0])
	}
	// DANFE em duas vias, completo (a forma resumida não existe para a NFC-e).
	danfe := c.do("GET", "/v1/fiscal/nfce/"+id+"/danfe", nil)
	expect(t, danfe, 200)
	if danfe.M()["vias"] != float64(2) {
		t.Fatalf("vias: %v", danfe.M()["vias"])
	}
	pdf := c.do("GET", "/v1/fiscal/nfce/"+id+"/danfe/pdf", nil)
	expect(t, pdf, 200)
	if !bytes.Contains(pdf.Body, []byte("/Count 2")) {
		t.Fatal("o PDF da contingência da BA deve ter duas páginas (duas vias)")
	}
}

// X-58 (d): a Bahia não aceita mais inutilização; o relatório de números pulados faz o controle da numeração.
func TestFiscalBahiaInutilizacaoEncerradaENumerosPulados(t *testing.T) {
	_, c, x := fiscalBahia(t)
	for _, rota := range []string{"nfe", "nfce"} {
		r := c.do("POST", "/v1/fiscal/"+rota+"/inutilizar", map[string]any{"serie": 1, "inicial": 1, "final": 2, "justificativa": "Numeração pulada por erro"})
		expect(t, r, 422)
		if !strings.Contains(string(r.Body), "Ajuste SINIEF 38/2026 e 40/2026") || !strings.Contains(string(r.Body), "Números pulados") {
			t.Fatalf("mensagem: %s", r.Body)
		}
	}
	// Números 1 a 4 e 6 a 7 sem nota; 5 e 8 emitidos.
	for _, n := range []int{5, 8} {
		corpo := notaBody(x, "Venda de mercadoria", destCompleto, "1", "20")
		corpo["numero"] = n
		expect(t, c.do("POST", "/v1/fiscal/nfe", corpo), 201)
	}
	r := c.do("GET", "/v1/fiscal/nfe/numeros-pulados?serie=1", nil)
	expect(t, r, 200)
	var rel struct {
		UF     string
		Series []struct {
			Serie   int
			Ultimo  int64
			Pulados []struct{ Inicial, Final, Quantidade int64 }
			Total   int64 `json:"total_pulados"`
			Inut    bool  `json:"inutilizacao_disponivel"`
		}
	}
	r.JSON(&rel)
	if len(rel.Series) != 1 || rel.Series[0].Ultimo != 8 || rel.Series[0].Total != 6 || rel.Series[0].Inut || len(rel.Series[0].Pulados) != 2 ||
		rel.Series[0].Pulados[0].Inicial != 1 || rel.Series[0].Pulados[0].Final != 4 || rel.Series[0].Pulados[1].Inicial != 6 || rel.Series[0].Pulados[1].Final != 7 {
		t.Fatalf("relatório: %s", r.Body)
	}
}

// X-58 (c): fora do prazo de cancelamento a nota de regularização (RICMS-BA, art. 92, §§ 1º e 2º) substitui o «consulte o contador».
func TestFiscalBahiaNotaDeRegularizacao(t *testing.T) {
	h, c, x := fiscalBahia(t)
	r := c.do("POST", "/v1/fiscal/nfe", notaBody(x, "Venda de mercadoria", destCompleto, "1", "20"))
	expect(t, r, 201)
	id := r.M()["id"].(string)
	rota := "/v1/fiscal/nfe/" + id
	expect(t, c.do("POST", rota+"/emitir", nil), 200)
	// Dentro do prazo: cancelar; regularizar é recusado.
	n := c.do("GET", rota, nil).M()
	if n["cancelavel"] != true || n["regularizavel"] != false {
		t.Fatalf("dentro do prazo: %v", n)
	}
	expect(t, c.do("POST", rota+"/regularizar", map[string]any{"motivo": "Nota emitida com o destinatário errado"}), 409)

	envelhecer := func(horas int) {
		t.Helper()
		if _, err := h.db.Sys.Exec(context.Background(), fmt.Sprintf(`UPDATE notas_fiscais SET autorizada_em = now() - interval '%d hours' WHERE id = $1`, horas), id); err != nil {
			t.Fatal(err)
		}
	}
	envelhecer(30)
	n = c.do("GET", rota, nil).M()
	if n["cancelavel"] != false || n["regularizavel"] != true || n["prazo_regularizacao"] == nil {
		t.Fatalf("fora do prazo de 24 h: %v", n)
	}
	cancelar := c.do("POST", rota+"/cancelar", map[string]any{"justificativa": "Cancelamento fora do prazo de teste"})
	expect(t, cancelar, 422)
	if !strings.Contains(string(cancelar.Body), "Regularizar estoque") || strings.Contains(strings.ToLower(string(cancelar.Body)), "contador") {
		t.Fatalf("a orientação deve apontar a regularização, sem «contador»: %s", cancelar.Body)
	}
	expect(t, c.do("POST", rota+"/regularizar", map[string]any{"motivo": "curto"}), 422)
	reg := c.do("POST", rota+"/regularizar", map[string]any{"motivo": "Nota emitida com o destinatário errado"})
	expect(t, reg, 200)
	nova := reg.M()
	if nova["tipo_operacao"] != float64(0) || nova["status"] != "rascunho" || nova["modelo"] != float64(55) {
		t.Fatalf("regularização: %s", reg.Body)
	}
	if refs, _ := nova["nfe_referenciadas"].([]any); len(refs) != 1 || refs[0] != n["chave"] {
		t.Fatalf("a chave original precisa ir referenciada: %v", nova["nfe_referenciadas"])
	}
	if info, _ := nova["info_complementar"].(string); !strings.Contains(info, "art. 92") || !strings.Contains(info, "destinatário errado") {
		t.Fatalf("info complementar: %q", info)
	}
	for _, it := range nova["itens"].([]any) {
		if cfop := it.(map[string]any)["cfop"].(string); cfop != "2949" { // original interestadual (destinatário de SP): outra entrada não especificada
			t.Fatalf("CFOP 2949 esperado: %s", cfop)
		}
	}
	// Passados 60 dias, o prazo da regularização acabou.
	envelhecer(61 * 24)
	expect(t, c.do("POST", rota+"/regularizar", map[string]any{"motivo": "Nota emitida com o destinatário errado"}), 422)
}

// Fora da Bahia a contingência segue as 24 h de antes (cobertura do alerta de 22 h mantida).
func TestNFCeContingenciaForaDaBahiaMantem24Horas(t *testing.T) {
	f := &sefazEnvioPerdido{}
	h, c, x := cenarioEmissao(t, "Contingencia 24h", func(sefaz.Config) (fiscal.Emissor, error) { return f, nil }, false)
	cfg, in := preparaNFCeBahia(t, c, x, "Loja Sao Paulo")
	cfg["uf"], cfg["cidade"], cfg["codigo_municipio"], cfg["cep"] = "SP", "São Paulo", "3550308", "01001000"
	expect(t, c.do("PUT", "/v1/fiscal/config", cfg), 200)
	expect(t, vendaNFCe(t, h, c, x, in), 201)
	var fila struct{ Items []map[string]any }
	c.do("GET", "/v1/fiscal/nfce/contingencias", nil).JSON(&fila)
	if len(fila.Items) != 1 || fila.Items[0]["alerta"] != false || !strings.Contains(fila.Items[0]["prazo_regra"].(string), "24 horas") {
		t.Fatalf("fila: %+v", fila)
	}
	id := fila.Items[0]["id"].(string)
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE notas_fiscais SET contingencia_em = now() - interval '23 hours' WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	c.do("GET", "/v1/fiscal/nfce/contingencias", nil).JSON(&fila)
	if fila.Items[0]["alerta"] != true {
		t.Fatalf("23 h depois da emissão (1 h do prazo de 24 h) deve alertar: %v", fila.Items[0])
	}
	danfe := c.do("GET", "/v1/fiscal/nfce/"+id+"/danfe", nil)
	expect(t, danfe, 200)
	if danfe.M()["vias"] != float64(1) {
		t.Fatalf("fora da Bahia o cupom é de uma via: %v", danfe.M()["vias"])
	}
}
