package app_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"log/slog"
	"os"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"nitrous/api/internal/fiscal/notas"
	"nitrous/api/internal/platform/acessolog"
	"nitrous/api/internal/platform/httpapi"
)

// CD-17: com registros DE VERDADE, toda consulta aberta ao suporte responde e nenhuma devolve link público, token, dado pessoal,
// texto digitado ou custo.

var relatoriosAbertosAoSuporte = []string{"estoque", "integridade-estoque", "produtos-vendidos", "servicos-prestados", "curva-abc-produtos"}

// idDaLista acha o primeiro «id» numa resposta de lista (vetor, ou objeto com um vetor dentro).
func idDaLista(corpo []byte) string {
	var v any
	if json.Unmarshal(corpo, &v) != nil {
		return ""
	}
	primeiro := func(x any) string {
		l, _ := x.([]any)
		if len(l) == 0 {
			return ""
		}
		m, _ := l[0].(map[string]any)
		id, _ := m["id"].(string)
		return id
	}
	if id := primeiro(v); id != "" {
		return id
	}
	m, _ := v.(map[string]any)
	for _, k := range []string{"items", "itens", "linhas", "dados"} {
		if id := primeiro(m[k]); id != "" {
			return id
		}
	}
	return ""
}

// respostaVazia diz se a consulta respondeu sem nenhum registro: assim ela não prova nada sobre o que esconderia.
func respostaVazia(corpo []byte) bool {
	var v any
	if json.Unmarshal(corpo, &v) != nil {
		return false
	}
	if l, ok := v.([]any); ok {
		return len(l) == 0
	}
	m, _ := v.(map[string]any)
	for _, k := range []string{"items", "itens", "linhas", "dados"} {
		if x, ok := m[k]; ok {
			l, _ := x.([]any)
			return len(l) == 0
		}
	}
	return false
}

// semRegistroDaEmpresa são as consultas abertas que ficam vazias nesta prova porque não guardam dado digitado pela empresa.
var semRegistroDaEmpresa = map[string]string{
	"listar-avisos-plataforma":        "aviso escrito pelo dono da plataforma",
	"divergencias-fiscais":            "conferência calculada, sem texto da empresa",
	"/relatorios/integridade-estoque": "só tem linha quando o saldo diverge do histórico",
}

// chavesAbertas devolve os campos de link ou token que vieram preenchidos.
func chavesAbertas(v any) []string {
	var out []string
	switch x := v.(type) {
	case map[string]any:
		for k, filho := range x {
			if s, ok := filho.(string); ok && s != "" && (k == "token" || k == "link" || k == "url" || k == "cpf" && !strings.Contains(s, "•") || k == "ip" && !strings.Contains(s, "•")) {
				out = append(out, k+"="+s)
			}
			out = append(out, chavesAbertas(filho)...)
		}
	case []any:
		for _, filho := range x {
			out = append(out, chavesAbertas(filho)...)
		}
	}
	return out
}

func TestSuporteNaoVazaNadaComRegistrosDeVerdade(t *testing.T) {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, nil)))
	c := setupSuporte(t)
	h, admin := c.h, c.admin
	c.ligar(t, "todas")
	c.permitir(t, true)

	// fiscal com certificado e emissor de mentira
	x := montarNFSe(t, admin)
	senha := "senha-do-emissor-91"
	expect(t, admin.do("PUT", "/v1/fiscal/certificado", map[string]any{"arquivo": base64.StdEncoding.EncodeToString(certificadoA1(t, cnpjLoja, senha)), "senha": senha}), 200)
	h.app.Fiscal.ConfigurarEmissao(notas.ConfigEmissao{Simulado: false, Fabrica: comFalsa(&sefazFalsa{}), Mail: h.app.Mail, AppURL: "https://erp.nitrous.test"})

	criado := func(rota string, corpo map[string]any) map[string]any {
		t.Helper()
		r := admin.do("POST", rota, corpo)
		expect(t, r, 201)
		return r.M()
	}
	// cadastros auxiliares, para nenhuma consulta aberta ficar sem registro
	extra := criado("/v1/campos-extras", map[string]any{"entidade": "cliente", "nome": "Anotação do Suporte", "tipo": "texto"})["id"].(string)
	criado("/v1/grades", map[string]any{"nome": "Cores do Suporte", "valores": []string{"Azul", "Verde"}})
	criado("/v1/canais-venda", map[string]any{"nome": "Canal do Suporte"})
	criado("/v1/motivos-perda", map[string]any{"nome": "Prazo do Suporte"})
	criado("/v1/motivos-perda-estoque", map[string]any{"nome": "Avaria do Suporte"})
	criado("/v1/grupos-produtos", map[string]any{"nome": "Grupo do Suporte"})
	expect(t, admin.do("PUT", "/v1/lojas/"+x.b.loja+"/aliquotas", map[string]any{"itens": []map[string]any{{"nome": "ICMS", "percentual": "10"}}}), 200)
	criado("/v1/financeiro/categorias-dre", map[string]any{"nome": "Categoria do Suporte", "tipo": "despesa"})
	criado("/v1/metas-venda", map[string]any{"mes": diaRelogio(0)[:7], "loja_id": x.b.loja, "valor": "1000"})
	criado("/v1/eu/visoes", map[string]any{"tela": "clientes", "nome": "Visão do Suporte", "compartilhada": false, "config": map[string]any{
		"filtros": map[string]string{"q": "123.456.789-09"}, "colunas": []string{"codigo", "cidade"}, "ordem": map[string]any{"campo": "nome", "sentido": "asc"}}})
	cliente := criado("/v1/clientes", map[string]any{"tipo_pessoa": "PF", "campos_extras": map[string]any{extra: "NOTAINTERNA campo extra"}, "nome": "Ana Vazamento", "documento": "123.456.789-09", "rg": "RG9988776", "data_nascimento": "1981-03-17", "aviso_venda": "NOTAINTERNA aviso",
		"email": "segredo.cliente@nitrous.test", "celular": "(75) 99104-9960", "telefone": "(75) 3221-4455", "observacoes": "NOTAINTERNA do cadastro",
		"enderecos": []map[string]any{{"principal": true, "cep": "44001000", "logradouro": "Rua do Segredo", "numero": "4321", "bairro": "Centro", "cidade": "Feira de Santana", "uf": "BA"}},
		"contatos":  []map[string]any{{"nome": "Marcos", "valor": "(75) 98888-7766"}}})["id"].(string)
	fornecedorID := fornecedor(t, admin, "42407426000104", "Espumil")
	// razão social de MEI traz o CPF
	mei := clientePJ("11222333000181", "Bia Souza")
	mei["razao_social"] = "Bia Souza 52998224725"
	meiID := criado("/v1/clientes", mei)["id"].(string)
	produtoID := criado("/v1/produtos", produto(x.b, "Arroz do Suporte", map[string]any{"ncm": "10063021", "origem": 0, "custo": "7313,19", "despesas_acessorias": "6421,17",
		"outras_despesas": "5519,23", "valor_venda": "9177,00", "fornecedores": []map[string]any{{"fornecedor_id": fornecedorID, "preco": "4817,29"}}}))["id"].(string)
	vendedor := criado("/v1/funcionarios", map[string]any{"nome": "Vendedora Suporte", "email": "segredo.vendedora@nitrous.test", "lojas": []string{x.b.loja}, "comissao_pct": "13,79",
		"acesso": map[string]any{"permitir": false}})["id"].(string)
	// comprado: o custo da entrada aparece no produto, na movimentação e no fornecedor
	compradoID := criado("/v1/produtos", produto(x.b, "Feijão Comprado", map[string]any{"custo": "1,00"}))["id"].(string)
	var sitsCompra []map[string]any
	admin.do("GET", "/v1/situacoes-compra", nil).JSON(&sitsCompra)
	compraID := criado("/v1/compras-produtos", map[string]any{"fornecedor_id": fornecedorID, "data_emissao": "2026-11-08", "situacao_id": sitsCompra[2]["id"].(string), "forma_pagamento": "avista",
		"observacoes_internas": "NOTAINTERNA compra",
		"itens":                []map[string]any{{"item_id": compradoID, "quantidade": "3", "custo_unit": "3911,41", "detalhes": "NOTAINTERNA detalhe da compra"}}})["id"].(string)
	servicoID := criado("/v1/servicos", map[string]any{"nome": "Montagem do Suporte", "custo": "2741,37", "valor_venda": "3333,00", "lojas": []map[string]any{{"loja_id": x.b.loja}}})["id"].(string)
	criado("/v1/transportadoras", clientePJ("11444777000161", "Transporte do Suporte"))
	criado("/v1/financeiro/contas-bancarias", map[string]any{"nome": "Conta do Suporte", "banco": "Itaú", "agencia": "8761", "conta": "55443-7"})
	expect(t, admin.do("POST", "/v1/financeiro/condicoes-pagamento", map[string]any{"nome": "Condição do Suporte", "observacao": "NOTAINTERNA condição", "parcelas": []map[string]any{{"dias": 30, "percentual": "100"}}}), 200)
	criado("/v1/promocoes", map[string]any{"nome": "Promoção do Suporte", "tipo": "percentual", "valor": "5", "escopo": "pedido"})

	// orçamento assinado pelo link público, depois convertido em venda
	orc := criado("/v1/orcamentos", map[string]any{"cliente_id": cliente, "data": "2026-11-09", "observacoes": "NOTAINTERNA do orçamento", "introducao": "NOTAINTERNA introdução",
		"itens": []map[string]any{{"item_id": produtoID, "quantidade": "2", "detalhes": "NOTAINTERNA detalhe do item"}}})
	tokenPedido, orcID := orc["token"].(string), orc["id"].(string)
	sit := orc["situacao"].(map[string]any)["id"].(string)
	ligarAssinatura(t, admin, "/v1/situacoes-pedido?etapa=orcamento", "/v1/situacoes-pedido/orcamento/"+sit)
	pub := "/v1/publico/pedidos/" + tokenPedido
	r := h.anon().do("GET", pub, nil)
	expect(t, r, 200)
	expect(t, aceite(h, pub+"/assinar", map[string]any{"nome": "Maria da Silva", "cpf": "529.982.247-25", "concordo": true, "hash": assinaturaDe(r)["hash_atual"]}), 200)
	venda := criado("/v1/vendas", map[string]any{"cliente_id": cliente, "vendedor_id": vendedor, "data": "2026-11-09", "itens": []map[string]any{{"item_id": produtoID, "quantidade": "1"}}})["id"].(string)
	// venda de serviço e venda concretizada: os relatórios abertos saem com linha
	var sitsVenda []map[string]any
	admin.do("GET", "/v1/situacoes-pedido?etapa=venda", nil).JSON(&sitsVenda)
	concretizada := ""
	for _, sv := range sitsVenda {
		if sv["nome"] == "Concretizada" {
			concretizada = sv["id"].(string)
		}
	}
	concluida := criado("/v1/vendas", map[string]any{"cliente_id": cliente, "vendedor_id": vendedor, "data": "2026-11-09", "situacao_id": concretizada,
		"itens": []map[string]any{{"item_id": produtoID, "quantidade": "1"}, {"item_id": servicoID, "quantidade": "1"}}})["id"].(string)
	criado("/v1/devolucoes", map[string]any{"pedido_id": concluida, "tipo": "devolucao", "destino": "vale", "observacao": "NOTAINTERNA devolução",
		"itens": []map[string]any{{"ordem": 1, "quantidade": "1"}}})

	doMEI := criado("/v1/vendas", map[string]any{"cliente_id": meiID, "data": "2026-11-09", "situacao_id": concretizada,
		"itens": []map[string]any{{"item_id": produtoID, "quantidade": "1"}}})["id"].(string)
	criado("/v1/devolucoes", map[string]any{"pedido_id": doMEI, "tipo": "devolucao", "destino": "vale", "itens": []map[string]any{{"ordem": 1, "quantidade": "1"}}})

	// registros com custo ou texto interno que o suporte não abre
	ajusteID := criado("/v1/ajustes-estoque", map[string]any{"tipo": "entrada", "observacoes": "NOTAINTERNA ajuste", "itens": []map[string]any{{"item_id": produtoID, "quantidade": "2"}}})["id"].(string)
	contagemID := criado("/v1/contagens", map[string]any{"nome": "Contagem do Suporte", "observacao": "NOTAINTERNA contagem"})["id"].(string)
	valeID := criado("/v1/vales-compra", map[string]any{"valor": "20,00", "cliente_id": cliente, "observacao": "NOTAINTERNA vale"})["id"].(string)
	compraServicoID := criado("/v1/compras-servicos", map[string]any{"fornecedor_id": fornecedorID, "data_emissao": "2026-11-06",
		"itens": []map[string]any{{"item_id": servicoID, "quantidade": "3", "custo_unit": "2911,83"}}})["id"].(string)

	// o que pende do produto
	tag := criado("/v1/produtos/tags", map[string]any{"nome": "Marca do Suporte"})["id"].(string)
	expect(t, admin.do("PUT", "/v1/produtos/"+produtoID+"/tags", map[string]any{"tags": []string{tag}}), 200)
	criado("/v1/produtos/"+produtoID+"/embalagens", emb("Caixa do Suporte", "CX6", "6", "", nil))
	criado("/v1/produtos/"+produtoID+"/alternativos", map[string]any{"alternativo_id": compradoID, "observacao": "NOTAINTERNA alternativo"})
	var tabelas []map[string]any
	admin.do("GET", "/v1/tabelas-preco", nil).JSON(&tabelas)
	criado("/v1/tabelas-preco/"+tabelas[0]["id"].(string)+"/regras", map[string]any{"escopo": "item", "item_id": produtoID, "tipo_ajuste": "valor", "valor": "9000,00"})

	// cotação com fornecedor, notas emitidas e conta a receber
	criado("/v1/cotacoes", map[string]any{"data": "2026-11-05", "prazo": "2026-11-12",
		"fornecedores": []map[string]any{{"fornecedor_id": fornecedorID, "email": "segredo.fornecedor@nitrous.test", "celular": "(75) 97777-6655"}},
		"itens":        []map[string]any{{"item_id": produtoID, "quantidade": "4"}}})
	destino := map[string]any{}
	for k, v := range destCompleto {
		destino[k] = v
	}
	destino["documento"], destino["nome"], destino["ie"] = "12345678909", "Ana Vazamento", ""
	destino["email"], destino["telefone"], destino["logradouro"] = "segredo.nota@nitrous.test", "75991049960", "Rua do Segredo"
	nfe := criado("/v1/fiscal/nfe", notaBody(x, "Venda de mercadoria", destino, "1", "20"))["id"].(string)
	admin.do("POST", "/v1/fiscal/nfe/"+nfe+"/emitir", nil)
	criado("/v1/fiscal/nfe", notaBody(x, "Venda de mercadoria", destino, "1", "20")) // conferir só vale em rascunho
	balcao := notaBody(x, "Venda balcão", nil, "1", "20")
	balcao["pagamentos"] = []map[string]any{{"meio": "01", "valor": "20.00"}}
	nfce := admin.do("POST", "/v1/fiscal/nfce", balcao)
	if nfce.Status == 201 {
		admin.do("POST", "/v1/fiscal/nfce/"+nfce.M()["id"].(string)+"/emitir", nil)
	}
	balcaoMEI := notaBody(x, "Venda balcão", map[string]any{"nome": "Bia Souza 52998224725", "documento": "11144477735"}, "1", "20")
	balcaoMEI["pagamentos"] = []map[string]any{{"meio": "01", "valor": "20.00"}}
	criado("/v1/fiscal/nfce", balcaoMEI)
	criado("/v1/fiscal/nfse", notaServicoBody(x, map[string]any{"tomador": map[string]any{"pessoa_id": meiID}}))
	nfse := criado("/v1/fiscal/nfse", notaServicoBody(x, map[string]any{"tomador": map[string]any{"pessoa_id": cliente}}))["id"].(string)
	admin.do("POST", "/v1/fiscal/nfse/"+nfse+"/emitir", nil)
	expect(t, admin.do("POST", "/v1/fiscal/nfse/"+nfse+"/cancelar", map[string]any{"motivo": 2, "justificativa": "NOTAINTERNA cancelamento pedido pela Ana"}), 200)
	fin := montarFin(t, admin)
	criado("/v1/financeiro/contas-a-receber", fin.receber(map[string]any{"descricao": "NOTAINTERNA pagamento da Ana", "pessoa_id": cliente, "observacao": "NOTAINTERNA do título"}))
	criado("/v1/financeiro/contas-a-receber", fin.receber(map[string]any{"pessoa_id": meiID}))
	avulsaID := criado("/v1/financeiro/contas-a-pagar", fin.pagar(map[string]any{"descricao": "NOTAINTERNA despesa avulsa", "observacao": "NOTAINTERNA da despesa"}))["id"].(string)
	fixa := fin.pagar(map[string]any{"descricao": "NOTAINTERNA conta fixa", "proximo_vencimento": diaRelogio(3), "gerar_agora": true})
	delete(fixa, "vencimento")
	fixaID := criado("/v1/financeiro/contas-fixas", fixa)["id"].(string)
	// boleto de verdade
	expect(t, admin.do("PUT", "/v1/financeiro/contas-bancarias/"+fin.conta2, map[string]any{"nome": "Banco Teste PJ", "banco": "Banco do Brasil", "agencia": "1234-5", "conta": "12345-6"}), 200)
	expect(t, admin.do("PUT", "/v1/financeiro/formas-pagamento/"+fin.boleto, map[string]any{"nome": "Boleto Banco do Brasil", "tipo": "boleto", "conta_bancaria_id": fin.conta2, "emite_boleto": true}), 200)
	expect(t, admin.do("PUT", "/v1/financeiro/formas-pagamento/"+fin.boleto+"/boleto", configBB(fin.conta2)), 200)
	aReceber := criado("/v1/financeiro/contas-a-receber", fin.receber(map[string]any{"pessoa_id": cliente, "conta_bancaria_id": fin.conta2, "vencimento": diaRelogio(10)}))["id"].(string)
	criado("/v1/financeiro/boletos", map[string]any{"lancamento_ids": []string{aReceber}})
	var boletos struct{ Items []map[string]any }
	admin.do("GET", "/v1/financeiro/boletos", nil).JSON(&boletos)
	linha, _ := boletos.Items[0]["linha_digitavel"].(string)
	if len(linha) < 40 {
		t.Fatalf("boleto sem linha digitável: %v", boletos.Items)
	}

	sup := c.entrar(t)

	proibidos := []string{"123.456.789-09", "12345678909", "529.982.247-25", "52998224725", "RG9988776", "1981-03-17", "segredo.cliente@", "segredo.nota@", "segredo.fornecedor@",
		"99104-9960", "991049960", "3221-4455", "32214455", "98888-7766", "988887766", "97777-6655", "Rua do Segredo", "NOTAINTERNA", "NavegadorTeste", "/publico/", tokenPedido, "segredo.vendedora@"}
	// custo e comissão: nenhum destes pode chegar ao suporte, em consulta nenhuma
	custos := []string{"7313.19", "6421.17", "5519.23", "19253.59", "4817.29", "3911.41", "2741.37", "2911.83", "13.79"}
	proibidos = append(proibidos, custos...)
	proibidos = append(proibidos, linha)

	spec := c.h.anon().do("GET", "/v1/openapi.json", nil)
	expect(t, spec, 200)
	var doc struct {
		Paths map[string]map[string]struct {
			OperationID string `json:"operationId"`
		}
	}
	spec.JSON(&doc)
	abertas := httpapi.LeiturasDeSuporte()
	doItem := regexp.MustCompile(`\{[^}]+\}`)
	const zero = "00000000-0000-0000-0000-000000000001"
	extras := map[string]url.Values{
		"item-para-venda": {"item_id": {produtoID}}, "resolver-preco": {"item_id": {produtoID}}, "listar-visoes-lista": {"tela": {"clientes"}},
	}
	// o que pende do produto: a primeira linha da lista de produtos pode não ser o que tem os registros
	doProduto := conjuntoDe("listar-tags-do-produto", "listar-embalagens-produto", "listar-alternativos-produto", "movimentacoes-produto")
	visto := map[string]bool{}
	vazias := []string{}
	var vistoPeloAdmin strings.Builder
	quebradas := []string{}
	for caminho, ops := range doc.Paths {
		op, ok := ops["get"]
		if !ok || !slices.Contains(abertas, op.OperationID) {
			continue
		}
		rotas := []string{caminho}
		if op.OperationID == "gerar-relatorio" {
			rotas = nil
			for _, id := range relatoriosAbertosAoSuporte {
				rotas = append(rotas, "/relatorios/"+id)
			}
		}
		for _, rota := range rotas {
			rota = strings.ReplaceAll(rota, "{cstat}", "204")
			if op.OperationID == "item-para-venda" || doProduto[op.OperationID] {
				rota = doItem.ReplaceAllString(rota, produtoID)
			}
			if op.OperationID == "devolucoes-da-venda" {
				rota = doItem.ReplaceAllString(rota, concluida)
			}
			if op.OperationID == "listar-regras-preco" {
				rota = doItem.ReplaceAllString(rota, tabelas[0]["id"].(string))
			}
			for {
				m := doItem.FindStringIndex(rota)
				if m == nil {
					break
				}
				lista := admin.do("GET", "/v1"+strings.TrimSuffix(rota[:m[0]], "/"), nil)
				id := idDaLista(lista.Body)
				if id == "" {
					id = zero
				}
				rota = rota[:m[0]] + id + rota[m[1]:]
			}
			if q := extras[op.OperationID]; q != nil {
				rota += "?" + q.Encode()
			}
			a := admin.do("GET", "/v1"+rota, nil)
			vistoPeloAdmin.Write(a.Body)
			s := sup.do("GET", "/v1"+rota, nil)
			if strings.Contains(string(s.Body), httpapi.CodigoSuporte) || s.Status >= 500 || (a.Status < 300 && s.Status >= 300) {
				t.Errorf("o suporte não abre %s %s: admin %d, suporte %d %s", op.OperationID, rota, a.Status, s.Status, s.Body)
				continue
			}
			if a.Status >= 300 {
				quebradas = append(quebradas, op.OperationID+" "+rota)
				continue
			}
			visto[op.OperationID] = true
			chave := op.OperationID
			if chave == "gerar-relatorio" {
				chave = rota
			}
			if respostaVazia(a.Body) && semRegistroDaEmpresa[chave] == "" {
				vazias = append(vazias, chave)
			}
			for _, p := range proibidos {
				if strings.Contains(string(s.Body), p) {
					i := strings.Index(string(s.Body), p)
					t.Errorf("%s %s vazou %q: …%s…", op.OperationID, rota, p, s.Body[max(0, i-120):min(len(s.Body), i+80)])
				}
			}
			var v any
			if json.Unmarshal(s.Body, &v) == nil && op.OperationID != "obter-logo-loja" {
				if abertos := chavesAbertas(v); len(abertos) > 0 {
					t.Errorf("%s %s devolveu %v", op.OperationID, rota, abertos)
				}
			}
		}
	}
	// consulta aberta que o administrador não conseguiu abrir aqui não foi provada
	if len(quebradas) > 0 {
		t.Errorf("consultas abertas ao suporte sem resposta 2xx na prova: %v", quebradas)
	}
	if len(vazias) > 0 {
		t.Errorf("consultas abertas sem nenhum registro na prova (crie o registro ou justifique em semRegistroDaEmpresa): %v", vazias)
	}
	// os registros com custo, um a um: o administrador vê o valor e o suporte não
	for _, p := range []struct {
		rota    string
		valores []string
	}{
		{"/produtos/" + produtoID, []string{"7313.19", "6421.17", "5519.23", "4817.29"}},
		{"/produtos/" + compradoID + "/movimentacoes", []string{"3911.41", "11734.23"}},
		{"/servicos/" + servicoID, []string{"2741.37"}},
		{"/vendas/" + venda, []string{"13.79"}},
		{"/fiscal/nfse/" + nfse, []string{"NOTAINTERNA cancelamento"}},
		{"/orcamentos/" + orcID, []string{"NOTAINTERNA introdução", "NOTAINTERNA detalhe do item"}},
		{"/financeiro/contas-a-pagar/" + avulsaID, []string{"NOTAINTERNA despesa avulsa", "NOTAINTERNA da despesa"}},
		{"/financeiro/contas-a-pagar?q=NOTAINTERNA+conta+fixa", []string{"NOTAINTERNA conta fixa"}},
		{"/clientes/" + cliente, []string{"NOTAINTERNA campo extra"}},
		{"/eu/visoes?tela=clientes", []string{"123.456.789-09"}},
		{"/produtos/" + produtoID + "/alternativos", []string{"NOTAINTERNA alternativo"}},
	} {
		a, s := admin.do("GET", "/v1"+p.rota, nil), sup.do("GET", "/v1"+p.rota, nil)
		if strings.Contains(p.rota, "?q=") { // a descrição sai oculta: o suporte abre a lista sem buscar por ela
			s = sup.do("GET", "/v1"+p.rota[:strings.Index(p.rota, "?")], nil)
		}
		expect(t, a, 200)
		expect(t, s, 200)
		for _, v := range p.valores {
			if !strings.Contains(string(a.Body), v) {
				t.Errorf("%s: nem o administrador vê %q, a prova não vale: %s", p.rota, v, a.Body)
			}
			if i := strings.Index(string(s.Body), v); i >= 0 {
				t.Errorf("%s vazou %q: …%s…", p.rota, v, s.Body[max(0, i-120):min(len(s.Body), i+80)])
			}
		}
	}
	for _, id := range []string{"obter-clientes", "obter-produtos", "obter-fornecedores", "obter-orcamento", "obter-venda", "obter-nfe", "obter-nfse",
		"obter-conta-a-receber", "listar-nfe", "listar-clientes", "gerar-relatorio", "obter-servicos", "obter-transportadoras", "obter-devolucao", "obter-conta-bancaria", "ver-condicao-pagamento", "obter-promocao"} {
		if !visto[id] {
			t.Errorf("a consulta %s não foi aberta com um registro de verdade", id)
		}
	}
	// a conferência só vale se o administrador vê o que o suporte não pode ver
	for _, p := range []string{"52998224725", "segredo.cliente@", "99104-9960", "Rua do Segredo", "NOTAINTERNA", "/p/", tokenPedido, "NavegadorTeste", "segredo.vendedora@"} {
		if !strings.Contains(vistoPeloAdmin.String(), p) {
			t.Errorf("os registros de teste não mostram %q nem ao administrador", p)
		}
	}
	// custos, códigos que valem dinheiro e a conta da venda: a rota é fechada, o que ela devolve nem chega a ser limpo
	for _, rota := range []string{"/vendas/" + venda + "/conta", "/compras-produtos", "/compras-produtos/" + zero, "/compras-servicos", "/compras-servicos/" + zero,
		"/compras-produtos/a-chegar", "/cotacoes", "/cotacoes/" + zero, "/ajustes-estoque", "/ajustes-estoque/" + zero, "/transferencias", "/transferencias/" + zero,
		"/transferencias-a-caminho", "/contagens", "/contagens/" + zero, "/estoque/reposicao", "/lotes-estoque", "/vales-compra", "/vales-compra/" + zero, "/cupons",
		"/financeiro/contas-fixas", "/financeiro/contas-fixas/" + zero, "/financeiro/transferencias"} {
		recusadoPeloSuporte(t, sup.do("GET", "/v1"+rota, nil))
	}
	// o boleto aparece no título só para quem é da empresa
	if r := sup.do("GET", "/v1/financeiro/contas-a-receber/"+aReceber, nil); r.Status != 200 || strings.Contains(string(r.Body), linha) {
		t.Errorf("título com boleto no suporte: %d %s", r.Status, r.Body)
	}
	// cada registro fechado existe e o administrador vê o que o suporte não abre
	for _, p := range []struct{ rota, valor string }{
		{"/financeiro/contas-fixas/" + fixaID, "NOTAINTERNA conta fixa"},
		{"/financeiro/boletos", linha},
		{"/ajustes-estoque/" + ajusteID, "NOTAINTERNA ajuste"},
		{"/contagens/" + contagemID, "NOTAINTERNA contagem"},
		{"/vales-compra/" + valeID, "NOTAINTERNA vale"},
		{"/compras-produtos/" + compraID, "NOTAINTERNA compra"},
		{"/compras-servicos/" + compraServicoID, "2911.83"},
	} {
		a := admin.do("GET", "/v1"+p.rota, nil)
		expect(t, a, 200)
		if !strings.Contains(string(a.Body), p.valor) {
			t.Errorf("%s: nem o administrador vê %q: %s", p.rota, p.valor, a.Body)
		}
		s := sup.do("GET", "/v1"+p.rota, nil)
		recusadoPeloSuporte(t, s)
		if strings.Contains(string(s.Body), p.valor) {
			t.Errorf("%s vazou %q na recusa: %s", p.rota, p.valor, s.Body)
		}
	}
	// pessoas: a busca do suporte é só por nome e código; pedaço de e-mail, telefone ou documento não acha ninguém
	achados := func(cli *client, rota string) int {
		t.Helper()
		r := cli.do("GET", "/v1"+rota, nil)
		if r.Status != 200 {
			t.Errorf("busca %s: %d %s", rota, r.Status, r.Body)
			return -1
		}
		var p struct{ Total int }
		r.JSON(&p)
		return p.Total
	}
	for _, rota := range []string{"/clientes?q=segredo.cliente", "/clientes?q=99104", "/clientes?q=45678", "/funcionarios?q=segredo"} {
		if achados(admin, rota) == 0 || achados(sup, rota) != 0 {
			t.Errorf("busca %s: admin %d, suporte %d", rota, achados(admin, rota), achados(sup, rota))
		}
	}

	// SUP-01: pedaço curto de documento, de e-mail ou de texto oculto passa pela porta mas não acha ninguém
	// «52998» é o começo do CPF na razão social do MEI: o administrador acha a venda, a devolução, as notas e o título da «Bia»
	for _, rota := range []string{"/clientes?q=52998", "/vendas?q=52998", "/devolucoes?q=52998", "/fiscal/nfce?q=52998", "/fiscal/nfce?nome=52998", "/fiscal/nfse?q=52998",
		"/financeiro/contas-a-receber?q=52998", "/vendas?q=45678", "/fiscal/nfe?q=45678", "/fiscal/nfse?q=45678", "/fiscal/nfse?q=Instala",
		"/financeiro/contas-a-receber?q=NOTAINTERNA", "/financeiro/contas-a-pagar?q=NOTAINTERNA"} {
		if achados(admin, rota) == 0 || achados(sup, rota) != 0 {
			t.Errorf("busca %s: admin %d, suporte %d", rota, achados(admin, rota), achados(sup, rota))
		}
	}
	// e as buscas de todo dia seguem: nome, produto e número do documento
	for _, rota := range []string{"/clientes?q=Ana", "/clientes?q=Bia+Souza", "/vendas?q=Ana", "/vendas?q=1", "/orcamentos?q=Ana", "/devolucoes?q=Ana", "/produtos?q=Arroz",
		"/fiscal/nfe?q=Ana", "/fiscal/nfe?q=Venda", "/fiscal/nfe?nome=Ana", "/fiscal/nfse?q=Ana", "/financeiro/contas-a-receber?q=Ana", "/financeiro/contas-a-pagar?numero=1"} {
		if achados(sup, rota) == 0 {
			t.Errorf("o suporte deveria achar em %s", rota)
		}
	}
	// filtros que procuram em dado oculto: recusados com qualquer valor
	for _, rota := range []string{"/clientes?campo=" + extra + "%3ANOTA", "/vendas?campo_extra=" + extra + "&valor_extra=a", "/financeiro/contas-a-receber?descricao=Ana",
		"/produtos?campo_extra_id=" + extra + "&campo_extra_valor=a", "/clientes?telefone=99", "/clientes?bairro=Cen"} {
		recusadoPeloSuporte(t, sup.do("GET", "/v1"+rota, nil))
	}

	// busca por dado pessoal e relatório fora da lista: recusados
	recusadoPeloSuporte(t, sup.do("GET", "/v1/clientes?q=123.456.789-09", nil))
	recusadoPeloSuporte(t, sup.do("GET", "/v1/clientes?q=segredo.cliente%40nitrous.test", nil))
	recusadoPeloSuporte(t, sup.do("GET", "/v1/fiscal/nfe?documento=12345678909", nil))
	expect(t, sup.do("GET", "/v1/clientes?q=Ana", nil), 200)
	for _, id := range []string{"logs", "satisfacao", "aniversariantes", "clientes", "vendas"} {
		recusadoPeloSuporte(t, sup.do("GET", "/v1/relatorios/"+id, nil))
	}
	for _, rota := range []string{"/v1/painel/catalogo", "/v1/dre", "/v1/dados-empresa"} {
		if res := sup.do("GET", rota, nil); res.Status == 200 {
			t.Errorf("deveria estar fechado: %s", rota)
		}
	}

	// as perguntas que a tela repete sozinha não inflam a contagem que a empresa vê; uma consulta de verdade conta
	contadas := func() (n int) {
		if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM plataforma_suporte_leituras`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	antes := contadas()
	expect(t, sup.do("GET", "/v1/auth/me", nil), 200)
	expect(t, sup.do("GET", "/v1/notificacoes/nao-lidas", nil), 200)
	if contadas() != antes {
		t.Fatalf("a batida da tela entrou na contagem: %d -> %d", antes, contadas())
	}
	expect(t, sup.do("GET", "/v1/clientes", nil), 200)
	if contadas() != antes+1 {
		t.Fatalf("a consulta de verdade não entrou na contagem: %d -> %d", antes, contadas())
	}

	// nada do suporte na trilha em nome do administrador, nem recusa que alimente a detecção de anomalia
	if _, err := acessolog.Descarregar(context.Background()); err != nil {
		t.Fatal(err)
	}
	var doAdmin, negados int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FILTER (WHERE ator_tipo = 'suporte' AND usuario_id IS NOT NULL AND usuario_id <> '00000000-0000-0000-0000-000000000000'),
		count(*) FILTER (WHERE ator_tipo = 'suporte' AND evento = 'negado') FROM acesso_log`).Scan(&doAdmin, &negados); err != nil {
		t.Fatal(err)
	}
	if doAdmin != 0 || negados != 0 {
		t.Fatalf("trilha: %d linhas do suporte com pessoa da empresa, %d recusas", doAdmin, negados)
	}
}

func TestSuporteVencidoELinkPresoAQuemPediuEHistoricoSoDaEmpresa(t *testing.T) {
	c := setupSuporte(t)
	c.ligar(t, "todas")
	c.permitir(t, true)
	ctx := context.Background()

	// o link só vale de onde o dono o pediu
	r := c.dono.do("POST", "/v1/plataforma/empresas/"+c.empresa+"/suporte", map[string]any{"motivo": motivoSuporte})
	expect(t, r, 201)
	cod := reCodigoSuporte.FindStringSubmatch(r.M()["url"].(string))[1]
	execSys(t, c.h, `UPDATE plataforma_suporte_sessoes SET ip = '198.51.100.9' WHERE encerrada_em IS NULL`)
	expect(t, c.h.anon().do("POST", "/v1/auth/suporte/entrar", map[string]any{"codigo": cod}), 404)

	// vencido sem mais nenhum pedido: a rotina registra o fim com a hora do vencimento
	c.entrar(t)
	agora := c.h.app.Plataforma.Now
	c.h.app.Plataforma.Now = func() time.Time { return time.Now().Add(2 * time.Hour) }
	if err := c.h.app.Plataforma.EncerrarSuporteVencido(ctx); err != nil {
		t.Fatal(err)
	}
	c.h.app.Plataforma.Now = agora
	var certas, saidas int
	if err := c.h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM plataforma_suporte_sessoes WHERE encerrada_por = 'prazo' AND encerrada_em = expira_em`).Scan(&certas); err != nil {
		t.Fatal(err)
	}
	if err := c.h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE entidade = 'suporte' AND acao = 'saiu' AND dados->>'por' = 'prazo' AND dados->>'em' IS NOT NULL`).Scan(&saidas); err != nil {
		t.Fatal(err)
	}
	if certas != 1 || saidas != 1 {
		t.Fatalf("fim por prazo: %d sessões com a hora certa, %d saídas na auditoria", certas, saidas)
	}

	// o histórico é lido pelo papel da aplicação (sem superusuário nem BYPASSRLS) e cada empresa só vê o seu
	var poderoso bool
	if err := c.h.db.App.QueryRow(ctx, `SELECT rolsuper OR rolbypassrls FROM pg_roles WHERE rolname = current_user`).Scan(&poderoso); err != nil || poderoso {
		t.Fatalf("o teste não usa o papel de produção: %v %v", poderoso, err)
	}
	var meu, alheio struct{ Acessos []map[string]any }
	c.admin.do("GET", "/v1/configuracoes/suporte", nil).JSON(&meu)
	vizinho, _ := c.h.empresa("Vizinha Sem Historico")
	rv := vizinho.do("GET", "/v1/configuracoes/suporte", nil)
	expect(t, rv, 200)
	rv.JSON(&alheio)
	if len(meu.Acessos) != 2 || len(alheio.Acessos) != 0 {
		t.Fatalf("histórico: %d da empresa, %d da vizinha", len(meu.Acessos), len(alheio.Acessos))
	}
}

func conjuntoDe(ids ...string) map[string]bool {
	m := map[string]bool{}
	for _, id := range ids {
		m[id] = true
	}
	return m
}

// A recusa de busca não depende de como a consulta é escrita: o Huma lê o filtro de consultas que url.URL.Query() joga fora.
func TestSuporteRecusaDeBuscaNaoSeContorna(t *testing.T) {
	c := setupSuporte(t)
	c.ligar(t, "todas")
	c.permitir(t, true)
	sup := c.entrar(t)
	for _, rota := range []string{"/v1/fiscal/nfe?documento=529" + strings.Repeat("&", 10000), "/v1/fiscal/nfse?documento=529;", "/v1/clientes?descricao=a;",
		"/v1/clientes?documento=529&x=%zz"} {
		if r := sup.do("GET", rota, nil); r.Status != 403 || !strings.Contains(string(r.Body), httpapi.CodigoSuporte) {
			t.Errorf("%.60s (%d bytes) passou pela recusa: %d %.200s", rota, len(rota), r.Status, r.Body)
		}
	}
}

// Ordenar por um campo oculto ou mascarado contaria o que ele guarda: para o suporte vale a ordem padrão da lista.
func TestSuporteNaoOrdenaPorCampoOculto(t *testing.T) {
	c := setupSuporte(t)
	c.ligar(t, "todas")
	c.permitir(t, true)
	admin := c.admin
	fin := montarFin(t, admin)
	// o primeiro por vencimento é o último por descrição
	for i, d := range []string{"ZZZ oráculo", "AAA oráculo"} {
		expect(t, admin.do("POST", "/v1/financeiro/contas-a-pagar", fin.pagar(map[string]any{"descricao": d, "vencimento": diaRelogio(i + 1)})), 201)
	}
	var lojas []map[string]any
	admin.do("GET", "/v1/lojas", nil).JSON(&lojas)
	for _, f := range [][2]string{{"AAA Ordem", "zzz.ordem@nitrous.test"}, {"ZZZ Ordem", "aaa.ordem@nitrous.test"}} {
		expect(t, admin.do("POST", "/v1/funcionarios", map[string]any{"nome": f[0], "email": f[1], "lojas": []string{lojas[0]["id"].(string)}, "acesso": map[string]any{"permitir": false}}), 201)
	}
	sup := c.entrar(t)
	ordem := func(cli *client, rota string) []string {
		t.Helper()
		r := cli.do("GET", "/v1"+rota, nil)
		expect(t, r, 200)
		var p struct{ Items []struct{ ID string } }
		r.JSON(&p)
		ids := []string{}
		for _, x := range p.Items {
			ids = append(ids, x.ID)
		}
		return ids
	}
	for _, caso := range [][2]string{{"/financeiro/contas-a-pagar?order=asc", "&sort=descricao"}, {"/funcionarios?order=asc", "&sort=email"}} {
		padrao, pedido := caso[0], caso[0]+caso[1]
		if slices.Equal(ordem(admin, pedido), ordem(admin, padrao)) {
			t.Errorf("%s: a ordem pedida é igual à padrão também para o administrador, a prova não vale", pedido)
		}
		if !slices.Equal(ordem(sup, pedido), ordem(sup, padrao)) {
			t.Errorf("%s: o suporte ordenou pelo campo oculto", pedido)
		}
	}
}
