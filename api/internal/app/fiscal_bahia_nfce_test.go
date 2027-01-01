package app_test

import (
	"context"
	"maps"
	"strings"
	"testing"
	"time"

	"nitrous/api/internal/fiscal/notas"
)

func fiscalBahia(t *testing.T) (*harness, *client, cenarioFiscal) {
	t.Helper()
	h, c, x := cenarioEmissao(t, "Mercado Bahia", nil, true)
	cfg := configBody(map[string]any{"uf": "BA", "cidade": "Salvador", "codigo_municipio": "2927408", "cep": "40020000"})
	expect(t, c.do("PUT", "/v1/fiscal/config", cfg), 200)
	return h, c, x
}

func TestFiscalBahiaPrazosCancelamento(t *testing.T) {
	h, c, x := fiscalBahia(t)
	emitir := func(rota string, corpo map[string]any) string {
		t.Helper()
		r := c.do("POST", rota, corpo)
		expect(t, r, 201)
		id := r.M()["id"].(string)
		expect(t, c.do("POST", rota+"/"+id+"/emitir", nil), 200)
		return rota + "/" + id
	}
	nfceBody := notaBody(x, "Venda balcão", nil, "1", "20")
	nfceBody["pagamentos"] = []map[string]any{{"meio": "01", "valor": "20.00"}}
	nfce := emitir("/v1/fiscal/nfce", nfceBody)
	nfceNoPrazo := emitir("/v1/fiscal/nfce", nfceBody)
	nfe := emitir("/v1/fiscal/nfe", notaBody(x, "Venda de mercadoria", destCompleto, "1", "20"))
	cancelamento := map[string]any{"justificativa": "Cancelamento para teste fiscal"}
	expect(t, c.do("POST", nfceNoPrazo+"/cancelar", cancelamento), 200)

	for _, nota := range []struct {
		rota  string
		prazo time.Duration
	}{
		{nfce, 30 * time.Minute},
		{nfe, 24 * time.Hour},
	} {
		r := c.do("GET", nota.rota, nil)
		expect(t, r, 200)
		inicio, err := time.Parse(time.RFC3339Nano, r.M()["autorizada_em"].(string))
		if err != nil {
			t.Fatal(err)
		}
		fim, err := time.Parse(time.RFC3339Nano, r.M()["prazo_cancelamento"].(string))
		if err != nil || fim.Sub(inicio) != nota.prazo {
			t.Fatalf("prazo de %s: %v (erro: %v)", nota.rota, fim.Sub(inicio), err)
		}
	}

	h.app.Fiscal.ConfigurarEmissao(notas.ConfigEmissao{Simulado: true, PrazoCancelamento: 48 * time.Hour})
	for _, rota := range []string{nfce, nfe} {
		id := rota[strings.LastIndex(rota, "/")+1:]
		if _, err := h.db.Sys.Exec(context.Background(), "UPDATE notas_fiscais SET autorizada_em=now()-interval '25 hours' WHERE id=$1", id); err != nil {
			t.Fatal(err)
		}
	}
	r := c.do("POST", nfce+"/cancelar", cancelamento)
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "regularizar o estoque") {
		t.Fatalf("faltou orientação de regularização: %s", r.Body)
	}
	expect(t, c.do("POST", nfe+"/cancelar", cancelamento), 200)
}

func TestFiscalPrazoCancelamentoNFCeForaDaBahia(t *testing.T) {
	h, c, x := cenarioEmissao(t, "Mercado São Paulo", nil, true)
	corpo := notaBody(x, "Venda balcão", nil, "1", "20")
	corpo["pagamentos"] = []map[string]any{{"meio": "01", "valor": "20.00"}}
	r := c.do("POST", "/v1/fiscal/nfce", corpo)
	expect(t, r, 201)
	rota := "/v1/fiscal/nfce/" + r.M()["id"].(string)
	expect(t, c.do("POST", rota+"/emitir", nil), 200)
	for _, horas := range []time.Duration{24, 48} {
		if horas == 48 {
			h.app.Fiscal.ConfigurarEmissao(notas.ConfigEmissao{Simulado: true, PrazoCancelamento: horas * time.Hour})
		}
		r = c.do("GET", rota, nil)
		expect(t, r, 200)
		inicio, err := time.Parse(time.RFC3339Nano, r.M()["autorizada_em"].(string))
		if err != nil {
			t.Fatal(err)
		}
		fim, err := time.Parse(time.RFC3339Nano, r.M()["prazo_cancelamento"].(string))
		if err != nil || fim.Sub(inicio) != horas*time.Hour {
			t.Fatalf("prazo da NFC-e fora da Bahia: %v, esperado %dh (erro: %v)", fim.Sub(inicio), horas, err)
		}
	}
}

func TestFiscalBahiaRegrasNFCe(t *testing.T) {
	_, c, x := fiscalBahia(t)
	r := c.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PJ", "nome": "Órgão de Teste", "orgao_publico": true})
	expect(t, r, 201)
	orgao := r.M()["id"].(string)
	if r.M()["orgao_publico"] != true {
		t.Fatalf("marcação de órgão público não persistida: %s", r.Body)
	}

	r = c.do("POST", "/v1/produtos", produto(x.b, "Veículo de teste", map[string]any{"ncm": "87032100", "origem": 0, "valor_venda": "20.00"}))
	expect(t, r, 201)
	veiculo := r.M()["id"].(string)
	casos := []struct {
		nome, valor, item, mensagem string
		dest                        map[string]any
	}{
		{nome: "abaixo do limite", valor: "499.99", item: x.arroz},
		{nome: "sem documento no limite", valor: "500.00", item: x.arroz, mensagem: "R$ 500,00"},
		{nome: "com CPF no limite", valor: "500.00", item: x.arroz, dest: map[string]any{"documento": "52998224725", "nome": "Cliente de Teste", "codigo_municipio": "2927408", "uf": "BA"}},
		{nome: "com CNPJ alfanumérico no limite", valor: "500.00", item: x.arroz, dest: map[string]any{"documento": "12ABC34501DE35", "nome": "Cliente de Teste", "codigo_municipio": "2927408", "uf": "BA"}},
		{nome: "órgão público avulso", valor: "20.00", item: x.arroz, dest: map[string]any{"orgao_publico": true}, mensagem: "administração pública"},
		{nome: "órgão público cadastrado", valor: "20.00", item: x.arroz, dest: map[string]any{"pessoa_id": orgao}, mensagem: "administração pública"},
		{nome: "veículo", valor: "20.00", item: veiculo, mensagem: "saída de veículo"},
	}
	for _, ncm := range []string{"87089990", "87149990", "87168000", "87169090", "87163900"} {
		r := c.do("POST", "/v1/produtos", produto(x.b, "Produto "+ncm, map[string]any{"ncm": ncm, "origem": 0, "valor_venda": "20.00"}))
		expect(t, r, 201)
		caso := casos[0]
		caso.nome, caso.valor, caso.item = ncm, "20.00", r.M()["id"].(string)
		if ncm == "87163900" {
			caso.mensagem = "saída de veículo"
		}
		casos = append(casos, caso)
	}
	for _, tc := range casos {
		t.Run(tc.nome, func(t *testing.T) {
			rota := "/v1/fiscal/nfce"
			corpo := notaBody(x, "Venda balcão", tc.dest, "1", tc.valor)
			corpo["itens"].([]map[string]any)[0]["item_id"] = tc.item
			corpo["pagamentos"] = []map[string]any{{"meio": "01", "valor": tc.valor}}
			r := c.do("POST", rota, corpo)
			expect(t, r, 201)
			id := r.M()["id"].(string)
			r = c.do("POST", rota+"/"+id+"/emitir", nil)
			if tc.mensagem == "" {
				expect(t, r, 200)
				return
			}
			expect(t, r, 422)
			if !strings.Contains(string(r.Body), tc.mensagem) {
				t.Fatalf("mensagem esperada %q: %s", tc.mensagem, r.Body)
			}
			if n := c.do("GET", rota+"/"+id, nil).M(); n["chave"] != "" || n["status"] != "rascunho" {
				t.Fatalf("nota reservada apesar da recusa: %v", n)
			}
		})
	}
}

func TestFiscalBahiaOrgaoPublico(t *testing.T) {
	_, c, x := fiscalBahia(t)
	dest := maps.Clone(destCompleto)
	maps.Copy(dest, map[string]any{
		"orgao_publico": true, "cidade": "Salvador", "uf": "BA",
		"codigo_municipio": "2927408", "cep": "40020000",
	})
	r := c.do("POST", "/v1/fiscal/nfe", notaBody(x, "Venda de mercadoria", dest, "1", "20"))
	expect(t, r, 201)
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+r.M()["id"].(string)+"/emitir", nil), 200)

	r = c.do("POST", "/v1/clientes", map[string]any{
		"tipo_pessoa": "PJ", "nome": "Órgão Público sem Documento", "orgao_publico": true,
	})
	expect(t, r, 201)
	var formas []map[string]any
	c.do("GET", "/v1/formas-pagamento", nil).JSON(&formas)
	r = c.do("POST", "/v1/vendas", map[string]any{
		"cliente_id": r.M()["id"], "data": "2026-11-26",
		"itens":    []map[string]any{{"item_id": x.arroz, "quantidade": "1", "valor_unit": "20.00"}},
		"parcelas": []map[string]any{{"vencimento": "2026-11-26", "valor": "20.00", "forma_id": formas[0]["id"]}},
	})
	expect(t, r, 201)
	r = c.do("POST", "/v1/fiscal/nfce/de-venda", map[string]any{"pedido_id": r.M()["id"]})
	expect(t, r, 201)
	if dest, ok := r.M()["destinatario"].(map[string]any); !ok || dest["orgao_publico"] != true {
		t.Fatalf("órgão público sem documento deveria ser preservado: %s", r.Body)
	}
	r = c.do("POST", "/v1/fiscal/nfce/"+r.M()["id"].(string)+"/emitir", nil)
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "administração pública") {
		t.Fatalf("faltou apontar a vedação ao órgão público: %s", r.Body)
	}
}
