package app_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestEdicaoConcorrente(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Edições concorrentes")
	b := carregarBase(t, c)
	pessoa := func(nome string) map[string]any {
		return map[string]any{"tipo_pessoa": "PF", "nome": nome}
	}
	cliente := c.do("POST", "/v1/clientes", pessoa("Cliente do pedido"))
	expect(t, cliente, http.StatusCreated)
	item := c.do("POST", "/v1/produtos", produto(b, "Produto do pedido", nil))
	expect(t, item, http.StatusCreated)
	pedido := func(obs string) map[string]any {
		return map[string]any{
			"data": "2026-11-08", "cliente_id": cliente.M()["id"], "observacoes": obs,
			"itens": []map[string]any{{"item_id": item.M()["id"], "quantidade": "1"}},
		}
	}

	chave := c.do("POST", "/v1/chaves-api", map[string]any{"nome": "Agente concorrência", "escopos": []string{"mcp:read", "mcp:write"}})
	expect(t, chave, http.StatusCreated)
	sessao, err := mcpSession(t, h, chave.M()["chave"].(string))
	if err != nil {
		t.Fatal(err)
	}
	defer sessao.Close()

	for _, caso := range []struct {
		rota, campo, ferramenta string
		corpo                   func(string) map[string]any
	}{
		{"clientes", "nome", "atualizar_cliente", pessoa},
		{"fornecedores", "nome", "atualizar_fornecedor", pessoa},
		{"transportadoras", "nome", "atualizar_transportadora", pessoa},
		{"produtos", "nome", "atualizar_produto", func(nome string) map[string]any { return produto(b, nome, nil) }},
		{"servicos", "nome", "atualizar_servico", func(nome string) map[string]any {
			return map[string]any{"nome": nome, "valor_venda": "10", "lojas": []map[string]any{{"loja_id": b.loja}}}
		}},
		{"orcamentos", "observacoes", "atualizar_orcamento", pedido},
		{"vendas", "observacoes", "atualizar_venda", pedido},
	} {
		t.Run(caso.rota, func(t *testing.T) {
			base := "/v1/" + caso.rota
			criado := c.do("POST", base, caso.corpo("Original"))
			expect(t, criado, http.StatusCreated)
			path := base + "/" + criado.M()["id"].(string)
			lido := c.do("GET", path, nil)
			expect(t, lido, http.StatusOK)
			versao, ok := lido.M()["atualizado_em"].(string)
			if !ok || versao == "" {
				t.Fatalf("GET sem versão: %s", lido.Body)
			}

			atual := caso.corpo("Primeira edição")
			atual["versao"] = versao
			salvo := c.do("PUT", path, atual)
			expect(t, salvo, http.StatusOK)
			if salvo.M()["atualizado_em"] == versao {
				t.Fatal("a versão não mudou")
			}

			obsoleto := caso.corpo("Edição obsoleta")
			obsoleto["versao"] = versao
			conflito := c.do("PUT", path, obsoleto)
			expect(t, conflito, http.StatusConflict)
			if conflito.Header.Get("Content-Type") != "application/problem+json" ||
				conflito.M()["type"] != "/problemas/versao_desatualizada" ||
				conflito.M()["detail"] != "Este registro mudou desde que você abriu. Recarregue para ver a versão atual." {
				t.Fatalf("resposta de conflito: %s (%v)", conflito.Body, conflito.Header)
			}
			if got := c.do("GET", path, nil).M()[caso.campo]; got != "Primeira edição" {
				t.Fatalf("edição obsoleta mudou o registro: %v", got)
			}

			mcpObsoleto, err := sessao.CallTool(t.Context(), &mcp.CallToolParams{
				Name: caso.ferramenta, Arguments: map[string]any{"id": criado.M()["id"], "campos": obsoleto},
			})
			if err != nil {
				t.Fatal(err)
			}
			if !mcpObsoleto.IsError || !strings.Contains(textoMCP(mcpObsoleto), "Este registro mudou desde que você abriu.") {
				t.Fatalf("conflito MCP: %+v", mcpObsoleto)
			}

			legado := c.do("PUT", path, caso.corpo("Edição sem versão"))
			expect(t, legado, http.StatusOK)
			if got := legado.M()[caso.campo]; got != "Edição sem versão" {
				t.Fatalf("edição sem versão: %v", got)
			}

			// As duas requisições usam a mesma versão e são liberadas juntas.
			inicio := make(chan struct{})
			resultados := make(chan resp, 2)
			for _, valor := range []string{"Concorrente A", "Concorrente B"} {
				corpo := caso.corpo(valor)
				corpo["versao"] = legado.M()["atualizado_em"]
				go func() {
					<-inicio
					resultados <- c.do("PUT", path, corpo)
				}()
			}
			close(inicio)
			a, b := <-resultados, <-resultados
			if b.Status == http.StatusOK {
				a, b = b, a
			}
			expect(t, a, http.StatusOK)
			expect(t, b, http.StatusConflict)
			if got := c.do("GET", path, nil).M()[caso.campo]; got != a.M()[caso.campo] {
				t.Fatalf("gravação concorrente sobrescreveu a edição aceita: %v", got)
			}
		})
	}
}

func TestEdicaoConcorrenteGravacoesImediatas(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Gravações imediatas")
	b := carregarBase(t, c)
	criado := c.do("POST", "/v1/produtos", produto(b, "Produto com fotos e embalagens", nil))
	expect(t, criado, 201)
	base := "/v1/produtos/" + criado.M()["id"].(string)
	obsoleta := criado.M()["atualizado_em"].(string)
	editado := c.do("PUT", base, produto(b, "Produto editado", nil))
	expect(t, editado, 200)
	atual := editado.M()["atualizado_em"].(string)
	conflito := func(r resp) {
		t.Helper()
		expect(t, r, 409)
		if r.M()["type"] != "/problemas/versao_desatualizada" {
			t.Fatalf("conflito de edição: %s", r.Body)
		}
	}
	conferir := func(proxima string) {
		t.Helper()
		ficha := c.do("GET", base, nil)
		expect(t, ficha, 200)
		if proxima == "" || proxima == atual || proxima != ficha.M()["atualizado_em"] {
			t.Fatalf("versão retornada %q, anterior %q, ficha %v", proxima, atual, ficha.M()["atualizado_em"])
		}
		atual = proxima
	}
	png := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR")
	upload := func(versao string) resp {
		return c.upload(base+"/fotos?versao="+url.QueryEscape(versao), "foto.png", png)
	}
	conflito(upload(obsoleta))
	foto := upload(atual)
	expect(t, foto, 201)
	conferir(foto.M()["atualizado_em"].(string))
	principal := foto.M()["id"].(string)
	outra := c.upload(base+"/fotos", "outra.png", png)
	expect(t, outra, 201)
	outraID := outra.M()["id"].(string)

	ordenar := func(versao string) resp {
		body := map[string]any{"ids": []string{outraID, principal}}
		if versao != "" {
			body["versao"] = versao
		}
		return c.do("PUT", base+"/fotos/ordem", body)
	}
	conflito(ordenar(obsoleta))
	r := ordenar(atual)
	expect(t, r, 200)
	conferir(r.Header.Get("X-Atualizado-Em"))
	expect(t, ordenar(""), 200)

	anexo := "/v1/anexos/" + outraID
	excluir := func(versao string) resp {
		return c.do("DELETE", anexo+"?versao="+url.QueryEscape(versao), nil)
	}
	conflito(excluir(obsoleta))
	r = excluir(atual)
	expect(t, r, 204)
	conferir(r.Header.Get("X-Atualizado-Em"))
	expect(t, c.do("PUT", base+"/fotos/ordem", map[string]any{"ids": []string{principal}}), 200)
	expect(t, c.do("DELETE", "/v1/anexos/"+principal, nil), 204)
	atual = c.do("GET", base, nil).M()["atualizado_em"].(string)

	embBase := base + "/embalagens"
	gravar := func(metodo, caminho, sigla, fator, versao string, padrao bool) resp {
		body := emb(sigla, sigla, fator, "", map[string]any{"padrao_compra": padrao})
		if versao != "" {
			body["versao"] = versao
		}
		return c.do(metodo, caminho, body)
	}
	conflito(gravar("POST", embBase, "CX", "6", obsoleta, true))
	r = gravar("POST", embBase, "CX", "6", atual, true)
	expect(t, r, 201)
	conferir(r.M()["atualizado_em"].(string))
	embID := embalagensDe(t, c, criado.M()["id"].(string))[0]["id"].(string)
	caminho := embBase + "/" + embID

	// Tirar o padrão também altera o produto, embora o input tenha padrao_compra=false.
	conflito(gravar("PUT", caminho, "CX", "6", obsoleta, false))
	r = gravar("PUT", caminho, "CX", "6", atual, false)
	expect(t, r, 200)
	conferir(r.M()["atualizado_em"].(string))
	r = gravar("PUT", caminho, "CX", "12", "", true)
	expect(t, r, 200)
	conferir(r.M()["atualizado_em"].(string))

	conflito(c.do("DELETE", caminho+"?versao="+url.QueryEscape(obsoleta), nil))
	r = c.do("DELETE", caminho+"?versao="+url.QueryEscape(atual), nil)
	expect(t, r, 200)
	conferir(r.M()["atualizado_em"].(string))

	r = gravar("POST", embBase, "FD", "8", "", true)
	expect(t, r, 201)
	outroID := embalagensDe(t, c, criado.M()["id"].(string))[0]["id"].(string)
	expect(t, c.do("DELETE", embBase+"/"+outroID, nil), 200)
	r = gravar("POST", embBase, "PC", "2", obsoleta, false)
	expect(t, r, 201)
	if r.M()["atualizado_em"] != nil {
		t.Fatalf("a embalagem avulsa não deve avançar a versão do produto: %s", r.Body)
	}
}
