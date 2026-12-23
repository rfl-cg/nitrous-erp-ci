package app_test

import (
	"bytes"
	"context"
	"testing"

	"nitrous/api/internal/fiscal/notas"
)

func TestFiscalImportaMesmaChaveEmAmbientesSeparados(t *testing.T) {
	_, c, _ := prepararHomologacao(t, "XML de dois ambientes", 1)
	xml := xmlNFeTeste(cnpjLoja, "Empresa de teste", "99999999000191", "Destinatário de teste", 501, true)
	for _, ambiente := range []string{"2", "1"} {
		conteudo := bytes.ReplaceAll(xml, []byte("<tpAmb>2</tpAmb>"), []byte("<tpAmb>"+ambiente+"</tpAmb>"))
		r := c.uploadXMLs("/v1/fiscal/nfe/importar-xml", []arquivoXML{{"ambiente-" + ambiente + ".xml", conteudo}})
		expect(t, r, 200)
		if r.M()["importadas"] != float64(1) {
			t.Fatalf("bases confundidas na importação: %s", r.Body)
		}
		r = c.uploadXMLs("/v1/fiscal/nfe/importar-xml", []arquivoXML{{"repetida.xml", conteudo}})
		expect(t, r, 200)
		if r.M()["duplicadas"] != float64(1) {
			t.Fatalf("duplicidade no mesmo ambiente: %s", r.Body)
		}
	}
}

func TestFiscalNumeracaoSeparadaPorAmbiente(t *testing.T) {
	_, c, cfg := prepararHomologacao(t, "Ambientes independentes", 1)
	var naturezas struct{ Items []map[string]any }
	c.do("GET", "/v1/fiscal/naturezas?per_page=100", nil).JSON(&naturezas)
	var natureza string
	for _, n := range naturezas.Items {
		if n["nome"] == "Venda balcão" {
			natureza = n["id"].(string)
		}
	}
	if natureza == "" {
		t.Fatal("natureza de venda não encontrada")
	}
	entrada := map[string]any{"natureza_id": natureza, "itens": []map[string]any{{"descricao": "Produto avulso de teste", "ncm": "61091000", "unidade": "UN", "quantidade": "1", "valor_unit": "1.00"}}, "pagamentos": []map[string]any{{"meio": "01", "valor": "1.00"}}}
	entrada["destinatario"] = map[string]any{"documento": "12ABC34501DE35", "nome": "NF-E EMITIDA EM AMBIENTE DE HOMOLOGACAO - SEM VALOR FISCAL", "indicador_ie": 9, "cep": "40020000", "logradouro": "Rua de teste", "numero": "1", "bairro": "Centro", "cidade": "Salvador", "codigo_municipio": "2927408", "uf": "BA"}
	idsHomol := map[string]string{}
	for _, modelo := range []string{"nfe", "nfce"} {
		r := c.do("POST", "/v1/fiscal/"+modelo, entrada)
		expect(t, r, 201)
		if r.M()["numero"] != float64(1) || r.M()["ambiente"] != float64(2) {
			t.Fatal(string(r.Body))
		}
		idsHomol[modelo] = r.M()["id"].(string)
		cfg[modelo].(map[string]any)["ambiente"] = 1
	}
	expect(t, c.do("PUT", "/v1/fiscal/config", cfg), 200)
	for _, modelo := range []string{"nfe", "nfce"} {
		r := c.do("POST", "/v1/fiscal/"+modelo, entrada)
		expect(t, r, 201)
		if r.M()["numero"] != float64(1) || r.M()["ambiente"] != float64(1) {
			t.Fatalf("produção pulou número: %s", r.Body)
		}
		// Editar não converte a reserva antiga para Produção, nem afeta a nota nº 1 de lá.
		r = c.do("PUT", "/v1/fiscal/"+modelo+"/"+idsHomol[modelo], entrada)
		expect(t, r, 200)
		if r.M()["ambiente"] != float64(2) {
			t.Fatalf("rascunho mudou de ambiente: %s", r.Body)
		}
		expect(t, c.do("POST", "/v1/fiscal/"+modelo+"/"+idsHomol[modelo]+"/emitir", nil), 409)
		expect(t, c.do("POST", "/v1/fiscal/"+modelo+"/excluir", map[string]any{"ids": []string{idsHomol[modelo]}}), 200)
	}
	atual := c.do("GET", "/v1/fiscal/config", nil)
	expect(t, atual, 200)
	num := atual.M()["numeracao"].(map[string]any)
	if num["nfe_producao"] != float64(1) || num["nfce_producao"] != float64(1) || num["nfe_homologacao"] != float64(0) || num["nfce_homologacao"] != float64(0) {
		t.Fatalf("excluir em outro ambiente alterou contadores: %s", atual.Body)
	}
	// X-58: a Bahia não recebe mais inutilização; a separação por ambiente da faixa inutilizada é conferida numa loja de São Paulo.
	cfg["uf"], cfg["cidade"], cfg["codigo_municipio"], cfg["cep"] = "SP", "São Paulo", "3550308", "01001000"
	expect(t, c.do("PUT", "/v1/fiscal/config", cfg), 200)
	for _, modelo := range []string{"nfe", "nfce"} {
		faixa := map[string]any{"serie": cfg[modelo].(map[string]any)["serie"], "inicial": 10, "final": 12, "justificativa": "Faixa reservada ao teste de ambientes"}
		expect(t, c.do("POST", "/v1/fiscal/"+modelo+"/inutilizar", faixa), 200)
		cfg[modelo].(map[string]any)["ambiente"] = 2
	}
	expect(t, c.do("PUT", "/v1/fiscal/config", cfg), 200)
	for _, modelo := range []string{"nfe", "nfce"} {
		faixa := map[string]any{"serie": cfg[modelo].(map[string]any)["serie"], "inicial": 10, "final": 12, "justificativa": "Mesma faixa apenas no outro ambiente"}
		expect(t, c.do("POST", "/v1/fiscal/"+modelo+"/inutilizar", faixa), 200)
		entrada["numero"] = 11 // miolo da faixa, onde não há uma nota marcadora
		expect(t, c.do("POST", "/v1/fiscal/"+modelo, entrada), 422)
		delete(entrada, "numero")
		r := c.do("GET", "/v1/fiscal/"+modelo+"/inutilizacoes", nil)
		expect(t, r, 200)
		var lista []notas.InutilizacaoNumeracao
		r.JSON(&lista)
		if len(lista) != 2 || lista[0].Ambiente != 2 || lista[1].Ambiente != 1 {
			t.Fatalf("ambientes da faixa: %s", r.Body)
		}
	}
}

func TestFiscalHomologacaoCadastrosReservadosEReutilizados(t *testing.T) {
	h, c, cfg := prepararHomologacao(t, "Cadastros reservados", 1)
	var natureza string
	for range 2 {
		r := c.do("POST", "/v1/fiscal/homologacao", nil)
		expect(t, r, 200)
		var roteiro notas.RoteiroHomologacao
		r.JSON(&roteiro)
		if roteiro.Status != "concluido" {
			t.Fatalf("roteiro: %s", r.Body)
		}
		n := c.do("GET", "/v1/fiscal/nfe/"+roteiro.Passos[2].NotaID.String(), nil)
		expect(t, n, 200)
		id := n.M()["natureza_id"].(string)
		if natureza != "" && natureza != id {
			t.Fatal("criou nova natureza no segundo ensaio")
		}
		natureza = id
	}
	for _, tabela := range []string{"fiscal_naturezas", "fiscal_grupos"} {
		var n int
		if e := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM `+tabela+` WHERE somente_homologacao`).Scan(&n); e != nil || n != 1 {
			t.Fatalf("%s: %d %v", tabela, n, e)
		}
	}
	for _, rota := range []string{"naturezas", "tributacoes"} {
		r := c.do("GET", "/v1/fiscal/"+rota+"?q=Homologa&per_page=100", nil)
		expect(t, r, 200)
		if len(r.M()["items"].([]any)) != 0 {
			t.Fatalf("cadastros expostos na seleção: %s", r.Body)
		}
	}
	entrada := map[string]any{"natureza_id": natureza, "itens": []map[string]any{{"descricao": "Tentativa de usar dados de ensaio", "ncm": "61091000", "unidade": "UN", "quantidade": "1", "valor_unit": "1.00"}}}
	expect(t, c.do("POST", "/v1/fiscal/nfe", entrada), 422)
	cfg["nfe"].(map[string]any)["ambiente"] = 1
	expect(t, c.do("PUT", "/v1/fiscal/config", cfg), 200)
	expect(t, c.do("POST", "/v1/fiscal/nfe", entrada), 422)
}
