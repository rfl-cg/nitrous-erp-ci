package app_test

// custo-58, segunda revisão: o pedido de um agente lido por quem não vê o custo (G1), o que o autor sem custo preencheu e seria
// descartado (G2) e a recusa que quem vê o custo lê com as quantias (G3).

import (
	"context"
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"nitrous/api/internal/aprovacaomcp"
)

// valores58r2 acha qualquer quantia ou os custos do cenário, na grafia da tela e na do JSON.
var valores58r2 = regexp.MustCompile(`R\$\s*-?\d[\d.]*,\d\d|83[.,]77|99[.,]37|55[.,]19`)

func semQuantias58(t *testing.T, onde string, corpo []byte) {
	t.Helper()
	if a := valores58r2.FindString(string(corpo)); a != "" {
		t.Errorf("%s: quem não vê o custo leu %q em %.600s", onde, a, corpo)
	}
}

const (
	fraseParteOculta58 = "Parte do pedido não é mostrada para o seu perfil."
	fraseResultado58   = "Executado. O resultado tem valores que o seu perfil não mostra."
	modoCusto58        = `{"*":"ativo","ia":"compat"}`
)

type cenario58r2 struct {
	x          p22
	b          base
	forn, item string
	sits       []map[string]any
}

func montar58r2(t *testing.T, nome string) cenario58r2 {
	t.Helper()
	x := novoP22(t, nome)
	s := cenario58r2{x: x, b: carregarBase(t, x.admin)}
	r := x.admin.do("POST", "/v1/produtos", produto(s.b, "Café torrado 1 kg", map[string]any{"custo": "83,77"}))
	expect(t, r, 201)
	s.item = r.M()["id"].(string)
	s.forn = fornecedor(t, x.admin, "04221987000125", "Torrefação Serra")
	x.admin.do("GET", "/v1/situacoes-compra", nil).JSON(&s.sits)
	return s
}

func (s cenario58r2) semCusto(t *testing.T, nome string) (*client, string) {
	t.Helper()
	c, id := s.x.pessoa(t, nome, []string{"*"})
	expect(t, campos17(s.x.admin, "usuario", id, map[string]string{"custo": "ocultar"}), 200)
	s.x.modo(t, modoCusto58)
	return c, id
}

func (s cenario58r2) compra(t *testing.T) (string, map[string]any) {
	t.Helper()
	c := map[string]any{"fornecedor_id": s.forn, "data_emissao": time.Now().Format("2006-01-02"), "situacao_id": s.sits[0]["id"],
		"itens": []map[string]any{{"item_id": s.item, "quantidade": "7", "custo_unit": "83,77"}}}
	r := s.x.admin.do("POST", "/v1/compras-produtos", c)
	expect(t, r, 201)
	return r.M()["id"].(string), c
}

// G1: quem aprova sem ver o custo não o lê nem pelos argumentos nem pelo resultado, em nenhuma ferramenta.
func TestCustoOcultoPedidoResultadoEArgumentos(t *testing.T) {
	s := montar58r2(t, "Custo R2 Resultado")
	x, h := s.x, s.x.h
	outro := fornecedor(t, x.admin, "11444777000161", "Outro Fornecedor")
	expect(t, x.admin.do("PUT", "/v1/produtos/"+s.item+"/precos-fornecedor/"+outro, map[string]any{"preco": "99,37"}), 200)
	regrasMCP(t, x.admin, true, map[string]string{"cadastros": "pedir"})
	aprov, _ := s.semCusto(t, "Aprovador sem custo")
	ag, _ := novoAgente(t, h, x.admin, "Agente Produto")

	for _, c := range []struct {
		ferramenta string
		args       map[string]any
	}{
		{"atualizar_produto", map[string]any{"id": s.item, "campos": produto(s.b, "Café renomeado", map[string]any{"custo": "99,37"}), "justificativa_pedido": "O custo subiu para 99,37"}},
		{"definir_preco_fornecedor_item", map[string]any{"produto_id": s.item, "fornecedor_id": s.forn, "preco": "55,19"}},
	} {
		pedido := pendenteDe(t, ag.chama(c.ferramenta, c.args))
		rota := "/v1/aprovacoes-mcp/" + pedido
		lido := func(onde string, r resp) map[string]any {
			t.Helper()
			expect(t, r, 200)
			semQuantias58(t, c.ferramenta+": "+onde, r.Body)
			return r.M()
		}
		lido("fila", aprov.do("GET", "/v1/aprovacoes-mcp?estado=pendente", nil))
		d := lido("detalhe antes", aprov.do("GET", rota, nil))
		if d["parte_oculta"] != true || d["resumo"] != fraseParteOculta58 || d["argumentos"] != nil {
			t.Errorf("%s: o pedido escondido tem de avisar: %v", c.ferramenta, d)
		}
		d = lido("decisão", aprov.do("POST", rota+"/aprovar", map[string]any{}))
		if d["estado"] != "aprovada" {
			t.Fatalf("%s: não executou: %v", c.ferramenta, d)
		}
		for _, onde := range []string{"decisão", "detalhe depois"} {
			if onde == "detalhe depois" {
				d = lido(onde, aprov.do("GET", rota, nil))
			}
			res, _ := d["resultado"].(map[string]any)
			if len(res) != 1 || res["aviso"] != fraseResultado58 {
				t.Errorf("%s: %s: o resultado tem de sair inteiro: %v", c.ferramenta, onde, d["resultado"])
			}
		}
		lido("fila depois", aprov.do("GET", "/v1/aprovacoes-mcp", nil))

		// quem vê o custo continua com tudo: argumentos, justificativa e resultado, como antes
		r := x.admin.do("GET", rota, nil)
		cheio := r.M()
		if cheio["parte_oculta"] != nil || cheio["argumentos"] == nil || cheio["resultado"] == nil || !valores58r2.Match(r.Body) {
			t.Errorf("%s: quem vê o custo perdeu parte do pedido: %s", c.ferramenta, r.Body)
		}
	}
}

// G2: o que o autor sem custo preencheu não some calado: o pedido é recusado, e em branco continua valendo o gravado.
func TestCustoOcultoPedidoNaoDescartaValores(t *testing.T) {
	s := montar58r2(t, "Custo R2 Descarte")
	x, h := s.x, s.x.h
	id, c := s.compra(t)
	regrasMCP(t, x.admin, true, map[string]string{"vendas_compras": "pedir"})
	autor, _ := s.semCusto(t, "Autor sem custo")
	ag, _ := novoAgente(t, h, autor, "Agente Autor")
	rota := "/v1/compras-produtos/" + id
	gravada := func(onde, quantidade string) {
		t.Helper()
		f := x.admin.do("GET", rota, nil).M()
		it := f["itens"].([]any)[0].(map[string]any)
		mesmoNumero(t, onde+": quantidade", it["quantidade"].(string), quantidade)
		mesmoNumero(t, onde+": custo", it["custo_unit"].(string), "83.77")
		mesmoNumero(t, onde+": frete", f["frete"].(string), "0")
	}
	linha := func(quantidade, custo string) []map[string]any {
		return []map[string]any{{"item_id": s.item, "quantidade": quantidade, "custo_unit": custo}}
	}

	for campo, muda := range map[string]func(m map[string]any){
		"frete":    func(m map[string]any) { m["frete"] = "55,19" },
		"impostos": func(m map[string]any) { m["impostos"] = "55,19" },
		"desconto": func(m map[string]any) { m["desconto"] = "55,19" },
		"custo":    func(m map[string]any) { m["itens"] = linha("10", "99,37") },
		"parcela": func(m map[string]any) {
			m["parcelas"] = []map[string]any{{"vencimento": time.Now().Format("2006-01-02"), "valor": "99,37"}}
		},
	} {
		m := map[string]any{"fornecedor_id": s.forn, "data_emissao": c["data_emissao"], "situacao_id": c["situacao_id"], "itens": linha("10", "")}
		muda(m)
		res := ag.chama("atualizar_compra", map[string]any{"id": id, "compra": m})
		if texto := textoMCP(res); !res.IsError || !strings.Contains(texto, "em branco") {
			t.Errorf("%s: o agente tem de ser recusado antes do pedido: %s", campo, texto)
		}
		r := autor.do("PUT", rota, m)
		expect(t, r, 422)
		if !strings.Contains(string(r.Body), "em branco") {
			t.Errorf("%s: a tela tem de dizer o porquê: %s", campo, r.Body)
		}
		gravada(campo, "7")
	}
	var fila struct{ Total int }
	x.admin.do("GET", "/v1/aprovacoes-mcp", nil).JSON(&fila)
	if fila.Total != 0 {
		t.Fatalf("pedido recusado não pode entrar na fila: %d", fila.Total)
	}

	// só em branco: o pedido nasce, é aprovado e os valores gravados ficam
	c["itens"] = linha("10", "")
	pedido := pendenteDe(t, ag.chama("atualizar_compra", map[string]any{"id": id, "compra": c}))
	r := x.admin.do("POST", "/v1/aprovacoes-mcp/"+pedido+"/aprovar", map[string]any{})
	expect(t, r, 200)
	if r.M()["estado"] != "aprovada" {
		t.Fatalf("em branco tem de executar: %s", r.Body)
	}
	gravada("em branco", "10")

	// o pedido feito antes da regra, com valores: na execução é recusado, nunca aprovado pela metade
	livre, livreID := x.pessoa(t, "Autor que depois perde o custo", []string{"*"})
	ag2, _ := novoAgente(t, h, livre, "Agente Antigo")
	c["frete"], c["itens"] = "55,19", linha("12", "99,37")
	pedido = pendenteDe(t, ag2.chama("atualizar_compra", map[string]any{"id": id, "compra": c}))
	expect(t, campos17(x.admin, "usuario", livreID, map[string]string{"custo": "ocultar"}), 200)
	r = x.admin.do("POST", "/v1/aprovacoes-mcp/"+pedido+"/aprovar", map[string]any{})
	expect(t, r, 200)
	if r.M()["estado"] != "falhou" || !strings.Contains(r.M()["erro_execucao"].(string), "em branco") {
		t.Fatalf("aprovou descartando o que o agente mandou: %s", r.Body)
	}
	gravada("pedido antigo", "10")
}

// G3: a recusa por teto é gravada com as quantias: quem as vê as lê, quem não vê recebe «R$ —» em cada saída.
func TestCustoOcultoPedidoTetoMensagem(t *testing.T) {
	s := montar58r2(t, "Custo R2 Teto")
	x, h := s.x, s.x.h
	id, c := s.compra(t)
	regrasMCP(t, x.admin, true, map[string]string{"vendas_compras": "pedir"})
	autor, autorID := s.semCusto(t, "Comprador sem custo")
	outro, _ := s.semCusto(t, "Aprovador sem custo")
	expect(t, limites8(x.admin, "usuario", autorID, linha8("compras.mensal_valor", "valor", "100", "200")), 200)
	ag, _ := novoAgente(t, h, autor, "Agente Teto")
	c["situacao_id"], c["itens"] = s.sits[2]["id"], []map[string]any{{"item_id": s.item, "quantidade": "7", "custo_unit": ""}}
	pedido := pendenteDe(t, ag.chama("atualizar_compra", map[string]any{"id": id, "compra": c}))

	r := x.admin.do("POST", "/v1/aprovacoes-mcp/"+pedido+"/aprovar", map[string]any{})
	expect(t, r, 200)
	erro, _ := r.M()["erro_execucao"].(string)
	if r.M()["estado"] != "falhou" || !regexp.MustCompile(`R\$\s*\d`).MatchString(erro) || strings.Contains(erro, "R$ —") {
		t.Fatalf("quem vê o custo tem de ler as quantias: %s", r.Body)
	}
	if lido := x.admin.do("GET", "/v1/aprovacoes-mcp/"+pedido, nil).M()["erro_execucao"]; lido != erro {
		t.Fatalf("detalhe de quem vê: %v", lido)
	}
	rodadas(t, h, 1)
	for quem, c := range map[string]*client{"autor": autor, "outro sem custo": outro} {
		for _, rota := range []string{"/v1/aprovacoes-mcp/" + pedido, "/v1/aprovacoes-mcp", "/v1/notificacoes", "/v1/eventos?per_page=50"} {
			g := c.do("GET", rota, nil)
			expect(t, g, 200)
			semQuantias58(t, quem+" "+rota, g.Body)
		}
	}
	if d := autor.do("GET", "/v1/aprovacoes-mcp/"+pedido, nil).M()["erro_execucao"].(string); !strings.Contains(d, "R$ —") {
		t.Errorf("o autor sem custo tem de ler a frase sem as quantias: %q", d)
	}
}

// A lista declarada de ferramentas que mostram o pedido inteiro a quem não vê o custo não pode ter uma que receba custo.
func TestCustoOcultoFerramentasDoPedidoInteiro(t *testing.T) {
	h := setup(t)
	admin, _ := h.empresa("Custo R2 Lista")
	sessao := h.sessaoMCP(t, admin)
	ferramentas, err := sessao.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	custo := regexp.MustCompile(`"[a-z_]*(custo|cost|margem|lucro)[a-z_]*":\{`)
	livres := aprovacaomcp.FerramentasSemCustoNoPedido()
	vistas := []string{}
	for _, f := range ferramentas.Tools {
		if !slices.Contains(livres, f.Name) {
			continue
		}
		vistas = append(vistas, f.Name)
		esquema, _ := json.Marshal(f.InputSchema)
		for _, a := range custo.FindAllString(string(esquema), -1) {
			if !strings.HasPrefix(a, `"centro_custo`) { // centro de custo é classificação, não valor
				t.Errorf("%s recebe %s: não pode mostrar o pedido inteiro", f.Name, a)
			}
		}
	}
	for _, f := range livres {
		if !slices.Contains(vistas, f) {
			t.Errorf("%s não existe no MCP", f)
		}
	}
}
