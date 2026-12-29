package app_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	platnum "nitrous/api/internal/platform/num"
)

// fator-61: a linha de uma compra gravada guarda o fator de embalagem com que entrou. Corrigir o cadastro depois (a caixa passou de 12
// para 6) não pode mudar o estoque quando a compra é salva de novo sem mexer na linha.

type cenarioFator struct {
	c          *client
	b          base
	forn, item string
	emb        string // vazio = a caixa é a do cadastro (fator_compra)
}

// montarFator cria o produto com a caixa de 12 (do cadastro, ou uma embalagem cadastrada).
func montarFator(t *testing.T, c *client, b base, forn, nome string, cadastrada bool) cenarioFator {
	t.Helper()
	x := cenarioFator{c: c, b: b, forn: forn}
	extra := map[string]any{"lojas": []map[string]any{{"loja_id": b.loja}}}
	if !cadastrada {
		extra["fator_compra"] = "12"
	}
	r := c.do("POST", "/v1/produtos", produto(b, nome, extra))
	expect(t, r, 201)
	x.item = r.M()["id"].(string)
	if cadastrada {
		expect(t, c.do("POST", "/v1/produtos/"+x.item+"/embalagens", emb("Caixa "+nome, "CXF", "12", "", map[string]any{"uso": "compra"})), 201)
		x.emb = embalagensDe(t, c, x.item)[0]["id"].(string)
	}
	return x
}

// mudarFator corrige o cadastro depois da compra.
func (x cenarioFator) mudarFator(t *testing.T, nome, fator string) {
	t.Helper()
	if x.emb != "" {
		expect(t, x.c.do("PUT", "/v1/produtos/"+x.item+"/embalagens/"+x.emb, emb("Caixa "+nome, "CXF", fator, "", map[string]any{"uso": "compra"})), 200)
		return
	}
	expect(t, x.c.do("PUT", "/v1/produtos/"+x.item, produto(x.b, nome, map[string]any{"fator_compra": fator, "lojas": []map[string]any{{"loja_id": x.b.loja}}})), 200)
}

func (x cenarioFator) linha(qtd, custo string, extra ...any) map[string]any {
	m := map[string]any{"item_id": x.item, "quantidade": qtd, "custo_unit": custo}
	if x.emb != "" {
		m["embalagem_id"] = x.emb
	} else {
		m["em_embalagem"] = true
	}
	for i := 0; i+1 < len(extra); i += 2 {
		m[extra[i].(string)] = extra[i+1]
	}
	return m
}

func (x cenarioFator) corpo(obs string, linhas ...map[string]any) map[string]any {
	return map[string]any{"fornecedor_id": x.forn, "data_emissao": diaRelogio(0), "observacoes": obs, "itens": linhas}
}

func (x cenarioFator) criar(t *testing.T) string {
	t.Helper()
	r := x.c.do("POST", "/v1/compras-produtos", x.corpo("", x.linha("2", "30,00")))
	expect(t, r, 201)
	return r.M()["id"].(string)
}

// confere olha o que ficou gravado: fator de cada linha, total e saldo.
func (x cenarioFator) confere(t *testing.T, quando, id, total, estoque string, fatores ...string) {
	t.Helper()
	r := x.c.do("GET", "/v1/compras-produtos/"+id, nil)
	expect(t, r, 200)
	var achados []string
	for _, l := range r.M()["itens"].([]any) {
		achados = append(achados, l.(map[string]any)["fator"].(string))
	}
	if len(achados) != len(fatores) {
		t.Fatalf("%s: fatores %v, esperado %v", quando, achados, fatores)
	}
	for i := range fatores {
		if achados[i] != fatores[i] {
			t.Errorf("%s: fator da linha %d = %s, esperado %s", quando, i+1, achados[i], fatores[i])
		}
	}
	if r.M()["total"] != total {
		t.Errorf("%s: total %v, esperado %s", quando, r.M()["total"], total)
	}
	if s := saldo(t, x.c, x.b.loja, x.item); s != estoque {
		t.Errorf("%s: saldo %s, esperado %s", quando, s, estoque)
	}
}

func TestCompraFatorSalvo(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado Fator Salvo")
	b := carregarBase(t, c)
	forn := fornecedor(t, c, "04221987000125", "Atacado Brasil")
	for _, caso := range []struct {
		nome       string
		cadastrada bool
	}{{"caixa do cadastro", false}, {"embalagem cadastrada", true}} {
		t.Run(caso.nome, func(t *testing.T) {
			x := montarFator(t, c, b, forn, "Pano "+caso.nome, caso.cadastrada)
			id := x.criar(t)
			x.confere(t, "criada", id, "60.00", "24", "12")
			x.mudarFator(t, "Pano "+caso.nome, "6")

			r := c.do("PUT", "/v1/compras-produtos/"+id, x.corpo("só a observação", x.linha("2", "30,00")))
			expect(t, r, 200)
			x.confere(t, "só a observação", id, "60.00", "24", "12")

			// mudar só a quantidade continua sendo a mesma caixa comprada
			expect(t, c.do("PUT", "/v1/compras-produtos/"+id, x.corpo("três caixas", x.linha("3", "30,00"))), 200)
			x.confere(t, "quantidade", id, "90.00", "36", "12")

			s := h.sessaoMCP(t, c, "mcp:read", "mcp:write")
			res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: "atualizar_compra",
				Arguments: map[string]any{"id": id, "compra": x.corpo("pelo agente", x.linha("3", "30,00"))}})
			if err != nil || res.IsError {
				t.Fatalf("atualizar_compra: %v %s", err, textoMCP(res))
			}
			x.confere(t, "MCP", id, "90.00", "36", "12")

			// a linha nova usa o fator de hoje; a antiga, ao lado, o dela
			expect(t, c.do("PUT", "/v1/compras-produtos/"+id, x.corpo("mais uma linha", x.linha("3", "30,00"), x.linha("1", "15,00"))), 200)
			x.confere(t, "linha nova", id, "105.00", "42", "12", "6")
			// salvar de novo não mistura as duas
			expect(t, c.do("PUT", "/v1/compras-produtos/"+id, x.corpo("de novo", x.linha("3", "30,00"), x.linha("1", "15,00"))), 200)
			x.confere(t, "duas caixas diferentes", id, "105.00", "42", "12", "6")
		})
	}

	t.Run("fator de compra tirado do cadastro", func(t *testing.T) {
		x := montarFator(t, c, b, forn, "Pano sem fator", false)
		id := x.criar(t)
		x.mudarFator(t, "Pano sem fator", "1")
		expect(t, c.do("PUT", "/v1/compras-produtos/"+id, x.corpo("o cadastro já não tem caixa", x.linha("2", "30,00"))), 200)
		x.confere(t, "sem fator", id, "60.00", "24", "12")
	})

	t.Run("embalagem excluída", func(t *testing.T) {
		x := montarFator(t, c, b, forn, "Pano sem embalagem", true)
		id := x.criar(t)
		expect(t, c.do("DELETE", "/v1/produtos/"+x.item+"/embalagens/"+x.emb, nil), 200)
		x.emb = "" // a linha gravada passa a ser lida como caixa, sem o id
		expect(t, c.do("PUT", "/v1/compras-produtos/"+id, x.corpo("embalagem excluída", x.linha("2", "30,00"))), 200)
		x.confere(t, "embalagem excluída", id, "60.00", "24", "12")
		r := c.do("GET", "/v1/compras-produtos/"+id, nil)
		if l := r.M()["itens"].([]any)[0].(map[string]any); l["embalagem_sigla"] != "CXF" || l["unidade"] != "CXF" {
			t.Errorf("a linha guarda a sigla da caixa comprada: %v %v", l["embalagem_sigla"], l["unidade"])
		}
	})
}

// O campo «fator» diz com que caixa a linha foi montada: é o que a tela manda, e a escolha feita de novo leva o fator de hoje.
func TestCompraFatorInformado(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado Fator Informado")
	b := carregarBase(t, c)
	forn := fornecedor(t, c, "04221987000125", "Atacado Brasil")
	for _, caso := range []struct {
		nome       string
		cadastrada bool
		campo      string
	}{{"caixa do cadastro", false, "em_embalagem"}, {"embalagem cadastrada", true, "embalagem_id"}} {
		t.Run(caso.nome, func(t *testing.T) {
			x := montarFator(t, c, b, forn, "Sabão "+caso.nome, caso.cadastrada)
			id := x.criar(t)
			x.mudarFator(t, "Sabão "+caso.nome, "6")
			salvar := func(fator string) resp {
				return c.do("PUT", "/v1/compras-produtos/"+id, x.corpo("fator "+fator, x.linha("2", "30,00", "fator", fator)))
			}
			expect(t, salvar("12"), 200)
			x.confere(t, "o gravado", id, "60.00", "24", "12")
			expect(t, salvar("6"), 200)
			x.confere(t, "o de hoje", id, "60.00", "12", "6")
			// nem o gravado nem o de hoje: a tela estava desatualizada
			r := salvar("12")
			expect(t, r, 422)
			if !strings.Contains(string(r.Body), "itens.0."+caso.campo) {
				t.Fatalf("o erro aponta a linha: %s", r.Body)
			}
			x.confere(t, "recusada", id, "60.00", "12", "6")
			// na compra nova só vale o de hoje
			expect(t, c.do("POST", "/v1/compras-produtos", x.corpo("", x.linha("1", "30,00", "fator", "12"))), 422)
			expect(t, c.do("POST", "/v1/compras-produtos", x.corpo("", x.linha("1", "30,00", "fator", "6"))), 201)
		})
	}

	// duas linhas da mesma caixa com fatores diferentes: sem «fator» e sem como saber qual é qual, o servidor não adivinha
	t.Run("linhas ambíguas", func(t *testing.T) {
		x := montarFator(t, c, b, forn, "Sabão ambíguo", false)
		id := x.criar(t)
		x.mudarFator(t, "Sabão ambíguo", "6")
		expect(t, c.do("PUT", "/v1/compras-produtos/"+id, x.corpo("", x.linha("2", "30,00"), x.linha("5", "15,00"))), 200)
		x.confere(t, "duas", id, "135.00", "54", "12", "6")
		expect(t, c.do("PUT", "/v1/compras-produtos/"+id, x.corpo("", x.linha("4", "30,00"))), 422)
		x.confere(t, "nada mudou", id, "135.00", "54", "12", "6")
		expect(t, c.do("PUT", "/v1/compras-produtos/"+id, x.corpo("", x.linha("4", "30,00", "fator", "12"))), 200)
		x.confere(t, "com o fator", id, "120.00", "48", "12")
	})
}

// Quem não vê o custo também não troca o fator: salva a linha como está; escolher a caixa de hoje muda o custo por unidade e é recusado.
func TestCompraFatorCustoOculto(t *testing.T) {
	s := montar58(t, "Fator Oculto")
	for _, caso := range []struct {
		nome       string
		cadastrada bool
	}{{"caixa do cadastro", false}, {"embalagem cadastrada", true}} {
		t.Run(caso.nome, func(t *testing.T) {
			s.verCusto(t)
			x := montarFator(t, s.x.admin, s.b, s.forn, "Vela "+caso.nome, caso.cadastrada)
			corpo := func(l map[string]any) map[string]any {
				m := x.corpo("", l)
				m["parcelas"] = []map[string]any{{"vencimento": diaRelogio(0), "valor": ""}}
				return m
			}
			id := x.criar(t)
			x.mudarFator(t, "Vela "+caso.nome, "6")
			s.ocultarCusto(t)
			expect(t, s.x.admin.do("PUT", "/v1/compras-produtos/"+id, corpo(x.linha("2", ""))), 200)
			s.verCusto(t)
			x.confere(t, "sem ver o custo", id, "60.00", "24", "12")
			s.ocultarCusto(t)
			r := s.x.admin.do("PUT", "/v1/compras-produtos/"+id, corpo(x.linha("2", "", "fator", "6")))
			expect(t, r, 422)
			s.verCusto(t)
			x.confere(t, "escolha recusada", id, "60.00", "24", "12")
		})
	}
}

// Duas linhas do mesmo produto com caixas diferentes (2 × 12 a 30,00 e 5 × 6 a 15,00): o fator de uma não vale na outra para quem não
// vê o custo, e quem não informa o fator não as troca em silêncio.
func TestCompraFatorDuasCaixas(t *testing.T) {
	s := montar58(t, "Fator Duas")
	for _, caso := range []struct {
		nome       string
		cadastrada bool
	}{{"caixa do cadastro", false}, {"embalagem cadastrada", true}} {
		t.Run(caso.nome, func(t *testing.T) {
			s.verCusto(t)
			x := montarFator(t, s.x.admin, s.b, s.forn, "Pote "+caso.nome, caso.cadastrada)
			corpo := func(linhas ...map[string]any) map[string]any { return x.corpo("", linhas...) }
			// quem não vê o custo não manda o valor da parcela
			oculto := func(linhas ...map[string]any) map[string]any {
				m := x.corpo("", linhas...)
				m["parcelas"] = []map[string]any{{"vencimento": diaRelogio(0), "valor": ""}}
				return m
			}
			id := x.criar(t)
			x.mudarFator(t, "Pote "+caso.nome, "6")
			expect(t, s.x.admin.do("PUT", "/v1/compras-produtos/"+id, corpo(x.linha("2", "30,00"), x.linha("5", "15,00", "fator", "6"))), 200)
			intacta := func(quando string) { x.confere(t, quando, id, "135.00", "54", "12", "6") }
			intacta("as duas caixas")

			s.ocultarCusto(t)
			expect(t, s.x.admin.do("PUT", "/v1/compras-produtos/"+id, oculto(x.linha("2", "", "fator", "12"), x.linha("5", "", "fator", "6"))), 200)
			// a caixa de 6 na linha que tinha a de 12 dobraria o custo por unidade
			expect(t, s.x.admin.do("PUT", "/v1/compras-produtos/"+id, oculto(x.linha("2", "", "fator", "6"), x.linha("5", "", "fator", "6"))), 422)
			s.verCusto(t)
			intacta("sem ver o custo")
			// tirar a de 6 e deixar a de 12 com a quantidade dela: o custo é o da linha de 12, não o da que saiu
			s.ocultarCusto(t)
			expect(t, s.x.admin.do("PUT", "/v1/compras-produtos/"+id, oculto(x.linha("5", "", "fator", "12"))), 200)
			s.verCusto(t)
			x.confere(t, "só a de 12", id, "150.00", "60", "12")
			expect(t, s.x.admin.do("PUT", "/v1/compras-produtos/"+id, corpo(x.linha("2", "30,00", "fator", "12"), x.linha("5", "15,00", "fator", "6"))), 200)

			// cliente sem o fator: sem mexer grava; mudando as quantidades não se adivinha qual é qual
			expect(t, s.x.admin.do("PUT", "/v1/compras-produtos/"+id, corpo(x.linha("2", "30,00"), x.linha("5", "15,00"))), 200)
			r := s.x.admin.do("PUT", "/v1/compras-produtos/"+id, corpo(x.linha("5", "30,00"), x.linha("7", "15,00")))
			if r.Status != 422 || !strings.Contains(string(r.Body), "«fator»") {
				t.Errorf("sem saber qual linha é qual, pede o fator: %d %s", r.Status, r.Body)
			}
			intacta("sem o fator")
		})
	}
}

// Quem não vê o custo muda quantidades de duas linhas do mesmo produto, inclusive deixando-as iguais: cada linha segue com o seu custo,
// sejam as caixas diferentes ou a mesma.
func TestCompraFatorCustoOcultoMesmaQuantidade(t *testing.T) {
	s := montar58(t, "Fator Iguais")
	for _, caso := range []struct {
		nome, fatorDaPrimeira, custoDaPrimeira string
	}{{"caixas diferentes", "12", "30,00"}, {"mesma caixa", "6", "20,00"}} {
		t.Run(caso.nome, func(t *testing.T) {
			s.verCusto(t)
			x := montarFator(t, s.x.admin, s.b, s.forn, "Jarra "+caso.nome, false)
			id := x.criar(t) // 2 caixas de 12 a 30,00
			x.mudarFator(t, "Jarra "+caso.nome, "6")
			expect(t, s.x.admin.do("PUT", "/v1/compras-produtos/"+id,
				x.corpo("", x.linha("2", caso.custoDaPrimeira, "fator", caso.fatorDaPrimeira), x.linha("5", "15,00", "fator", "6"))), 200)
			for _, qtd := range []string{"5", "7"} {
				s.ocultarCusto(t)
				m := x.corpo("", x.linha(qtd, "", "fator", caso.fatorDaPrimeira), x.linha("5", "", "fator", "6"))
				m["parcelas"] = []map[string]any{{"vencimento": diaRelogio(0), "valor": ""}}
				expect(t, s.x.admin.do("PUT", "/v1/compras-produtos/"+id, m), 200)
				s.verCusto(t)
				r := s.x.admin.do("GET", "/v1/compras-produtos/"+id, nil)
				expect(t, r, 200)
				var custos []string
				for _, l := range r.M()["itens"].([]any) {
					custos = append(custos, platnum.DecOuZero(l.(map[string]any)["custo_unit"].(string)).String())
				}
				if quer := []string{platnum.DecOuZero(caso.custoDaPrimeira).String(), "15"}; !slices.Equal(custos, quer) {
					t.Errorf("quantidade %s: custos %v, esperado %v", qtd, custos, quer)
				}
			}
		})
	}
}

// Sem «fator», a linha nova antes da gravada não troca as caixas de lugar; a edição simples segue gravando.
func TestCompraFatorLinhaNovaSemFator(t *testing.T) {
	s := montar58(t, "Fator Nova")
	x := montarFator(t, s.x.admin, s.b, s.forn, "Cesto", false)
	id := x.criar(t)
	x.mudarFator(t, "Cesto", "6")
	r := s.x.admin.do("PUT", "/v1/compras-produtos/"+id, x.corpo("", x.linha("1", "15,00"), x.linha("3", "30,00")))
	if r.Status != 422 || !strings.Contains(string(r.Body), "«fator»") {
		t.Errorf("linha nova antes da gravada pede o fator: %d %s", r.Status, r.Body)
	}
	expect(t, s.x.admin.do("PUT", "/v1/compras-produtos/"+id, x.corpo("", x.linha("3", "30,00"))), 200)
	x.confere(t, "a mesma linha, outra quantidade", id, "90.00", "36", "12")
}

// A venda já lançada tem os itens travados («ficam como estão»): a caixa que saiu do estoque continua sendo a dela.
func TestVendaTravadaFatorMantido(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado Fator Venda")
	x := montarVendas(t, c)
	b := x.b
	r := c.do("POST", "/v1/produtos", produto(b, "Biscoito", map[string]any{"valor_venda": "1,70", "lojas": []map[string]any{{"loja_id": b.loja, "atual": "100"}}}))
	expect(t, r, 201)
	p := r.M()["id"].(string)
	caixa := func(fator string) map[string]any {
		return emb("Caixa", "CX", fator, "", map[string]any{"preco_venda": "20,00", "uso": "venda"})
	}
	expect(t, c.do("POST", "/v1/produtos/"+p+"/embalagens", caixa("12")), 201)
	cx := embalagensDe(t, c, p)[0]["id"].(string)
	corpo := func(obs string) map[string]any {
		return map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "observacoes": obs, "itens": []map[string]any{{"item_id": p, "quantidade": "2", "embalagem_id": cx}}}
	}
	r = c.do("POST", "/v1/vendas", corpo(""))
	expect(t, r, 201)
	id := r.M()["id"].(string)
	if r.M()["travado"] != true {
		t.Fatalf("a venda lançada é travada: %s", r.Body)
	}
	expect(t, c.do("PUT", "/v1/produtos/"+p+"/embalagens/"+cx, caixa("6")), 200)
	r = c.do("PUT", "/v1/vendas/"+id, corpo("entregar de manhã"))
	expect(t, r, 200)
	l := r.M()["itens"].([]any)[0].(map[string]any)
	if l["quantidade"] != "24" || l["embalagem_fator"] != "12" || r.M()["total"] != "40.00" {
		t.Errorf("linha travada: quantidade %v, fator %v, total %v", l["quantidade"], l["embalagem_fator"], r.M()["total"])
	}
	if s := saldo(t, c, b.loja, p); s != "76" {
		t.Errorf("o estoque baixou 24 e a venda diz o mesmo: saldo %s", s)
	}
}

// Terceira revisão: a linha nova sem «fator», ao lado da salva que manda o dela, leva a caixa de hoje.
func TestCompraFatorNovaSemFatorAoLadoDaSalva(t *testing.T) {
	s := montar58(t, "Fator Lado")
	for _, caso := range []struct {
		nome       string
		cadastrada bool
	}{{"caixa do cadastro", false}, {"embalagem cadastrada", true}} {
		t.Run(caso.nome, func(t *testing.T) {
			x := montarFator(t, s.x.admin, s.b, s.forn, "Bule "+caso.nome, caso.cadastrada)
			id := x.criar(t) // 2 caixas de 12 a 30,00
			x.mudarFator(t, "Bule "+caso.nome, "6")
			expect(t, x.c.do("PUT", "/v1/compras-produtos/"+id, x.corpo("", x.linha("2", "30,00", "fator", "12"), x.linha("1", "15,00"))), 200)
			x.confere(t, "salva e nova", id, "75.00", "30", "12", "6")
		})
	}
}

// Duas linhas da mesma caixa com a mesma quantidade e custos diferentes: quem não vê o custo pode tirar uma e acrescentar outra no
// fim, e o que chega é igual a mudar a quantidade da segunda. Nesse caso recusa; mudar a da primeira segue gravando.
func TestCompraFatorCustoOcultoNaoAdivinha(t *testing.T) {
	s := montar58(t, "Fator Sem Palpite")
	x := montarFator(t, s.x.admin, s.b, s.forn, "Tigela", false)
	r := x.c.do("POST", "/v1/compras-produtos", x.corpo("", x.linha("5", "30,00"), x.linha("5", "15,00")))
	expect(t, r, 201)
	id := r.M()["id"].(string)
	salvar := func(primeira, segunda string) resp {
		s.ocultarCusto(t)
		m := x.corpo("", x.linha(primeira, "", "fator", "12"), x.linha(segunda, "", "fator", "12"))
		m["parcelas"] = []map[string]any{{"vencimento": diaRelogio(0), "valor": ""}}
		r := s.x.admin.do("PUT", "/v1/compras-produtos/"+id, m)
		s.verCusto(t)
		return r
	}
	custos := func(quando string) {
		r := x.c.do("GET", "/v1/compras-produtos/"+id, nil)
		expect(t, r, 200)
		var achados []string
		for _, l := range r.M()["itens"].([]any) {
			achados = append(achados, platnum.DecOuZero(l.(map[string]any)["custo_unit"].(string)).String())
		}
		if quer := []string{"30", "15"}; !slices.Equal(achados, quer) {
			t.Errorf("%s: custos %v, esperado %v", quando, achados, quer)
		}
	}
	expect(t, salvar("5", "3"), 422)
	custos("recusada")
	expect(t, salvar("7", "5"), 200)
	custos("primeira mudou")
}
