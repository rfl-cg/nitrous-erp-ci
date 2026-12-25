package app_test

import (
	"context"
	"maps"
	"strings"
	"testing"

	"github.com/shopspring/decimal"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const rotaNFeDevolucao = "/v1/fiscal/nfe/de-devolucao"

func TestFiscalDevolucaoAutomaticaVenda(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Devolução fiscal de venda")
	x := montarFiscal(t, c)
	r := c.do("POST", "/v1/produtos", produto(x.b, "Segundo produto fiscal", map[string]any{"ncm": "10063021"}))
	expect(t, r, 201)
	outroProduto := r.M()["id"].(string)
	r = c.do("POST", "/v1/clientes", map[string]any{"nome": "Cliente sem documento", "tipo_pessoa": "PF"})
	expect(t, r, 201)
	anonimo := r.M()["id"].(string)
	terceiro, _ := h.empresa("Outra empresa")

	for _, tc := range []struct {
		nome      string
		multiplas bool
		anonima   bool
	}{
		{"uma chave no cabeçalho", false, false},
		{"duas chaves por item", true, false},
		{"NFC-e sem cliente identificado", false, true},
	} {
		t.Run(tc.nome, func(t *testing.T) {
			itens := []map[string]any{{"item_id": x.arroz, "quantidade": "2", "valor_unit": "20"}}
			if tc.multiplas {
				itens = append(itens, map[string]any{"item_id": outroProduto, "quantidade": "2", "valor_unit": "20"})
			}
			venda := map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "itens": itens}
			if tc.anonima {
				venda["cliente_id"] = anonimo
			}
			r := c.do("POST", "/v1/vendas", venda)
			expect(t, r, 201)
			pedido := r.M()["id"].(string)
			var chaves []string
			var devolver []map[string]any
			for i, item := range itens {
				body := notaBody(x, "Venda de mercadoria", destCompleto, "2", "20")
				body["itens"] = []map[string]any{item}
				r = c.do("POST", "/v1/fiscal/nfe", body)
				expect(t, r, 201)
				n := r.M()
				chave := chaveTeste(cnpjLoja, 55, 1, int(n["numero"].(float64)))
				chaves = append(chaves, chave)
				modelo := 55
				if i == 1 || tc.anonima {
					modelo = 65
					chave = chaveTeste(cnpjLoja, 65, 1, int(n["numero"].(float64)))
					chaves[i] = chave
				}
				if _, err := h.db.Sys.Exec(context.Background(), `UPDATE notas_fiscais SET pedido_id=$2,status='autorizada',chave=$3,modelo=$4 WHERE id=$1`, n["id"], pedido, chave, modelo); err != nil {
					t.Fatal(err)
				}
				if tc.anonima {
					if _, err := h.db.Sys.Exec(context.Background(), `UPDATE notas_fiscais SET destinatario=NULL WHERE id=$1`, n["id"]); err != nil {
						t.Fatal(err)
					}
				}
				devolver = append(devolver, map[string]any{"ordem": i + 1, "quantidade": "1"})
			}
			r = c.do("POST", "/v1/devolucoes", map[string]any{"pedido_id": pedido, "tipo": "devolucao", "destino": "vale", "itens": devolver})
			expect(t, r, 201)
			dev := r.M()["id"].(string)
			in := map[string]any{"id": dev, "tipo": "venda"}
			expect(t, terceiro.do("POST", rotaNFeDevolucao, in), 404)
			r = c.do("POST", rotaNFeDevolucao, in)
			expect(t, r, 200)
			n := r.M()
			if n["status"] != "rascunho" || n["tipo_operacao"] != float64(0) || n["finalidade"] != float64(4) || n["devolucao_venda_id"] != dev {
				t.Fatalf("NF-e de devolução: %s", r.Body)
			}
			if tc.anonima && (n["destinatario"] != nil || n["emitivel"] != false) {
				t.Fatalf("O rascunho da NFC-e anônima precisa ficar pendente de destinatário: %s", r.Body)
			}
			refs := n["nfe_referenciadas"].([]any)
			if tc.multiplas && len(refs) != 0 || !tc.multiplas && (len(refs) != 1 || refs[0] != chaves[0]) {
				t.Fatalf("Referências no cabeçalho: %v", refs)
			}
			for i, item := range n["itens"].([]any) {
				linha := item.(map[string]any)
				if tc.multiplas {
					ref := linha["dfe_referenciado"].(map[string]any)
					if ref["chave_acesso"] != chaves[i] || ref["n_item"] != float64(1) {
						t.Fatalf("Referência do item: %v", ref)
					}
				} else if linha["dfe_referenciado"] != nil {
					t.Fatalf("Referência duplicada: %v", linha)
				}
				if linha["impostos"].(map[string]any)["icms"].(map[string]any)["situacao"] != "900" {
					t.Fatalf("ICMS: %v", linha)
				}
			}
			segunda := c.do("POST", rotaNFeDevolucao, in)
			expect(t, segunda, 200)
			if segunda.M()["id"] != n["id"] || c.do("GET", "/v1/devolucoes/"+dev, nil).M()["nota_fiscal_id"] != n["id"] {
				t.Fatal("A nota ativa precisa ser reaproveitada e vinculada à devolução.")
			}
			rotaNota := "/v1/fiscal/nfe/" + n["id"].(string)
			expect(t, c.do("POST", rotaNota+"/duplicar", nil), 422)
			if tc.anonima {
				dest := maps.Clone(destCompleto)
				dest["uf"], dest["cidade"], dest["codigo_municipio"], dest["cep"] = "RJ", "Rio de Janeiro", "3304557", "20040002"
				edicao := map[string]any{"natureza_id": n["natureza_id"], "destinatario": dest,
					"itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1", "valor_unit": "20"}},
				}
				atualizada := c.do("PUT", rotaNota, edicao)
				expect(t, atualizada, 200)
				nota := atualizada.M()
				if nota["destino"] != float64(2) || nota["itens"].([]any)[0].(map[string]any)["cfop"] != "2202" ||
					nota["nfe_referenciadas"].([]any)[0] != chaves[0] || nota["devolucao_venda_id"] != dev {
					t.Fatalf("Devolução interestadual sem destinatário na origem: %s", atualizada.Body)
				}
				// X-51: o destinatário de outra UF pode ser corrigido até a emissão; destino e CFOP voltam à operação interna.
				dest["uf"], dest["cidade"], dest["codigo_municipio"], dest["cep"] = "SP", "São Paulo", "3550308", "01310100"
				corrigida := c.do("PUT", rotaNota, edicao)
				expect(t, corrigida, 200)
				nota = corrigida.M()
				if nota["destino"] != float64(1) || nota["itens"].([]any)[0].(map[string]any)["cfop"] != "1202" ||
					nota["destinatario"].(map[string]any)["uf"] != "SP" || nota["nfe_referenciadas"].([]any)[0] != chaves[0] {
					t.Fatalf("Correção do destinatário da devolução sem cliente na origem: %s", corrigida.Body)
				}
				edicao["itens"] = []map[string]any{{"item_id": x.arroz, "quantidade": "2", "valor_unit": "20"}}
				expect(t, c.do("PUT", rotaNota, edicao), 422)
			}
			statusFinal := "denegada"
			if tc.multiplas {
				statusFinal = "cancelada"
			}
			if _, err := h.db.Sys.Exec(context.Background(), `UPDATE notas_fiscais SET status=$2 WHERE id=$1`, n["id"], statusFinal); err != nil {
				t.Fatal(err)
			}
			terceira := c.do("POST", rotaNFeDevolucao, in)
			expect(t, terceira, 200)
			if terceira.M()["id"] == n["id"] {
				t.Fatalf("O status %s deve liberar outra NF-e.", statusFinal)
			}
		})
	}
}

func TestFiscalDevolucaoAutomaticaCompra(t *testing.T) {
	h := setup(t)
	x := montarDevCompra(t, h, "Devolução fiscal de compra")
	c := x.c
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"crt": 3})), 200)
	cfg := c.do("GET", "/v1/estoque/configuracoes", nil).M()
	cfg["compra_ratear"], cfg["xml_frete"] = "valor", false
	expect(t, c.do("PUT", "/v1/estoque/configuracoes", cfg), 200)
	xml := xmlNFeTeste("04221987000125", "Espumil", cnpjLoja, "Mercado", 8712, true)
	xml = []byte(strings.Replace(string(xml), "<vUnCom>10.0000000000</vUnCom>", "<vUnCom>10.0000000001</vUnCom>", 1))
	r := c.upload("/v1/compras/xml", "compra.xml", xml)
	expect(t, r, 200)
	previa := r.M()
	r = c.do("POST", "/v1/compras-produtos", map[string]any{
		"fornecedor_id": x.forn, "situacao_id": x.confirm, "data_emissao": "2026-11-05",
		"nfe_chave": previa["nfe_chave"], "comprovante_xml": previa["comprovante_xml"], "frete": "8",
		"itens": []map[string]any{
			{"item_id": x.esponja, "quantidade": "1", "custo_unit": "10", "n_item_xml": 1},
			{"item_id": x.esponja, "quantidade": "1", "custo_unit": "10", "n_item_xml": 1},
		},
	})
	expect(t, r, 201)
	compra := r.M()["id"].(string)
	if r.M()["itens"].([]any)[0].(map[string]any)["rateio"] != "4.00" {
		t.Fatalf("A compra precisa ratear o frete do cabeçalho: %s", r.Body)
	}
	r = c.do("POST", "/v1/compras-produtos/"+compra+"/devolucoes", map[string]any{
		"itens": []map[string]any{{"ordem": 1, "quantidade": "1"}, {"ordem": 2, "quantidade": "1"}},
	})
	expect(t, r, 201)
	dev := r.M()["id"]
	r = c.do("POST", rotaNFeDevolucao, map[string]any{"id": dev, "tipo": "compra"})
	expect(t, r, 200)
	n := r.M()
	if n["tipo_operacao"] != float64(1) || n["finalidade"] != float64(4) || n["devolucao_compra_id"] != dev || n["compra_da_devolucao_id"] != compra ||
		n["nfe_referenciadas"].([]any)[0] != previa["nfe_chave"] {
		t.Fatalf("NF-e de devolução de compra: %s", r.Body)
	}
	linhas := n["itens"].([]any)
	if len(linhas) != 1 {
		t.Fatalf("Os lotes do mesmo item XML precisam gerar uma linha fiscal: %v", linhas)
	}
	item := linhas[0].(map[string]any)
	if item["quantidade"] != "2" || item["valor_unit"] != "10.0000000001" || item["subtotal"] != "20.00" || item["desconto"] != "0.00" || item["frete"] != "0.00" {
		t.Fatalf("O rateio interno pertence ao custo da compra: %v", item)
	}
	regrasMCP(t, c, true, map[string]string{"fiscal": "liberar"})
	sessao := h.sessaoMCP(t, c, "mcp:read", "mcp:write")
	res, err := sessao.CallTool(context.Background(), &mcp.CallToolParams{Name: "gerar_nfe_devolucao", Arguments: map[string]any{"id": dev, "tipo": "compra"}})
	if err != nil {
		t.Fatal(err)
	}
	texto := textoMCP(res)
	if res.IsError || !strings.Contains(texto, n["id"].(string)) {
		t.Fatalf("O MCP precisa devolver o mesmo rascunho ativo: %s", texto)
	}

}

// origemAutorizada cria uma NF-e de venda do pedido e a marca como autorizada, como se a SEFAZ tivesse respondido.
func origemAutorizada(t *testing.T, h *harness, c *client, pedido string, body map[string]any) string {
	t.Helper()
	r := c.do("POST", "/v1/fiscal/nfe", body)
	expect(t, r, 201)
	n := r.M()
	chave := chaveTeste(cnpjLoja, 55, 1, int(n["numero"].(float64)))
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE notas_fiscais SET pedido_id=$2,status='autorizada',chave=$3 WHERE id=$1`, n["id"], pedido, chave); err != nil {
		t.Fatal(err)
	}
	return chave
}

// X-51: o rateio das devoluções parciais é acumulado; a soma das NF-e nunca passa do item de origem e a última leva o resto.
func TestFiscalDevolucaoParcialAcumulaArredondamento(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Devolução fiscal parcial")
	x := montarFiscal(t, c)
	r := c.do("POST", "/v1/vendas", map[string]any{"cliente_id": x.cliente, "data": "2026-11-08",
		"itens": []map[string]any{{"item_id": x.arroz, "quantidade": "3", "valor_unit": "20"}}})
	expect(t, r, 201)
	pedido := r.M()["id"].(string)
	body := notaBody(x, "Venda de mercadoria", destCompleto, "3", "3.33")
	body["itens"].([]map[string]any)[0]["frete"] = "0.05"
	origemAutorizada(t, h, c, pedido, body)

	gerar := func() (string, map[string]any) {
		r := c.do("POST", "/v1/devolucoes", map[string]any{"pedido_id": pedido, "tipo": "devolucao", "destino": "vale", "itens": []map[string]any{{"ordem": 1, "quantidade": "1"}}})
		expect(t, r, 201)
		dev := r.M()["id"].(string)
		r = c.do("POST", rotaNFeDevolucao, map[string]any{"id": dev, "tipo": "venda"})
		expect(t, r, 200)
		return dev, r.M()["itens"].([]any)[0].(map[string]any)
	}
	var fretes []string
	var notas []string
	soma := map[string]decimal.Decimal{}
	for range 3 {
		dev, item := gerar()
		fretes = append(fretes, item["frete"].(string))
		notas = append(notas, dev)
		for _, campo := range []string{"frete", "subtotal"} {
			v, _ := decimal.NewFromString(item[campo].(string))
			soma[campo] = soma[campo].Add(v)
		}
	}
	if strings.Join(fretes, " ") != "0.02 0.01 0.02" || !soma["frete"].Equal(decimal.RequireFromString("0.05")) || !soma["subtotal"].Equal(decimal.RequireFromString("9.99")) {
		t.Fatalf("Rateio acumulado das devoluções parciais: fretes %v, soma %v", fretes, soma)
	}
	// Cancelada a segunda NF-e, a nova nota da mesma devolução fica com o que falta para fechar o original.
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE notas_fiscais SET status='cancelada' WHERE devolucao_venda_id=$1`, notas[1]); err != nil {
		t.Fatal(err)
	}
	r = c.do("POST", rotaNFeDevolucao, map[string]any{"id": notas[1], "tipo": "venda"})
	expect(t, r, 200)
	if item := r.M()["itens"].([]any)[0].(map[string]any); item["frete"] != "0.01" || item["subtotal"] != "3.33" {
		t.Fatalf("Nova NF-e depois do cancelamento: %v", item)
	}
}

// X-51: a regra de IBS/CBS da natureza de devolução não recalcula o item; seus erros não bloqueiam a nota com valores da origem.
func TestFiscalDevolucaoIBSCBSDaOrigemSemBloqueioDaNatureza(t *testing.T) {
	h := setup(t)
	emissaoEm2026(h) // a devolução leva as alíquotas da origem, aqui uma nota de 2026
	c, _ := h.empresa("Devolução fiscal IBS CBS")
	x := montarFiscal(t, c)
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"crt": 3, "ibscbs_modo": "emitir"})), 200)
	corpo, _ := notaIBSCBS(t, c, x, "000001")
	r := c.do("POST", "/v1/fiscal/tributacoes", map[string]any{"nome": "Devolução sem cClassTrib válido", "regras": []map[string]any{regraIBSCBS("999999")}})
	expect(t, r, 201)
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE fiscal_naturezas SET grupo_id=$2 WHERE id=$1`, x.natureza["Devolução de venda"], r.M()["id"]); err != nil {
		t.Fatal(err)
	}
	r = c.do("POST", "/v1/vendas", map[string]any{"cliente_id": x.cliente, "data": "2026-11-08",
		"itens": []map[string]any{{"item_id": x.arroz, "quantidade": "5", "valor_unit": "20"}}})
	expect(t, r, 201)
	pedido := r.M()["id"].(string)
	origemAutorizada(t, h, c, pedido, corpo)
	r = c.do("POST", "/v1/devolucoes", map[string]any{"pedido_id": pedido, "tipo": "devolucao", "destino": "vale", "itens": []map[string]any{{"ordem": 1, "quantidade": "2"}}})
	expect(t, r, 201)
	r = c.do("POST", rotaNFeDevolucao, map[string]any{"id": r.M()["id"], "tipo": "venda"})
	expect(t, r, 200)
	n := r.M()
	ib := n["itens"].([]any)[0].(map[string]any)["impostos"].(map[string]any)["ibscbs"].(map[string]any)
	if ib["emite"] != true || ib["estado"] != "CALCULADO" || ib["valor_cbs"] != "0.30" {
		t.Fatalf("A devolução precisa levar o IBS/CBS proporcional da origem: %v", ib)
	}
	for _, b := range n["bloqueios_emissao"].([]any) {
		if strings.Contains(b.(string), "IBS/CBS") {
			t.Fatalf("Bloqueio de IBS/CBS da natureza de devolução: %s", r.Body)
		}
	}
}
