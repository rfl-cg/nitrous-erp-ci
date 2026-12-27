package app_test

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/shopspring/decimal"
)

// custo-58: com o campo «custo» oculto (PERM-17), nenhuma resposta de compra entrega um valor que permita chegar ao custo
// unitário (subtotal ÷ quantidade), e gravar não zera o que a pessoa não vê.

// Valores que não se confundem com horário nem com identificador: unitário, subtotal (7 ×), frete, total e devolução (2 ×).
var marcas58 = []string{"83.77", "83,77", "586.39", "586,39", "91.23", "91,23", "677.62", "677,62", "167.54", "167,54"}

// iaCompat58 deixa a IA em compat: o teste é dos campos, não das propostas do perfil de IA.
const iaCompat58 = `{"*":"ativo","ia":"compat"}`

type cenario58 struct {
	x                                      p22
	b                                      base
	forn, item, compra, cotacao, linkToken string
	emAberto                               string
}

func montar58(t *testing.T, nome string) cenario58 {
	t.Helper()
	x := novoP22(t, nome)
	s := cenario58{x: x, b: carregarBase(t, x.admin)}
	r := x.admin.do("POST", "/v1/produtos", produto(s.b, "Café torrado 1 kg", map[string]any{"custo": "83,77"}))
	expect(t, r, 201)
	s.item = r.M()["id"].(string)
	s.forn = fornecedor(t, x.admin, "04221987000125", "Torrefação Serra")
	var sits []map[string]any
	x.admin.do("GET", "/v1/situacoes-compra", nil).JSON(&sits)
	s.emAberto = sits[0]["id"].(string)
	return s
}

// compra58 é a compra de 7 unidades a 83,77 com 91,23 de frete (total 677,62).
func (s cenario58) compra58() map[string]any {
	return map[string]any{"fornecedor_id": s.forn, "data_emissao": diaRelogio(0), "frete": "91,23",
		"itens": []map[string]any{{"item_id": s.item, "quantidade": "7", "custo_unit": "83,77"}}}
}

func (s cenario58) criar(t *testing.T, corpo map[string]any) string {
	t.Helper()
	r := s.x.admin.do("POST", "/v1/compras-produtos", corpo)
	expect(t, r, 201)
	return r.M()["id"].(string)
}

// ocultarCusto liga a regra de campo para a empresa inteira: vale até para quem tem todas as permissões.
func (s cenario58) ocultarCusto(t *testing.T) {
	t.Helper()
	expect(t, campos17(s.x.admin, "empresa", "", map[string]string{"custo": "ocultar"}), 200)
	s.x.modo(t, iaCompat58)
}

// verCusto desliga o módulo: a regra continua cadastrada, mas não vale (é como o sistema estava).
func (s cenario58) verCusto(t *testing.T) {
	t.Helper()
	s.x.modo(t, `{}`)
}

// reGeradoEm58 tira o horário de geração do relatório antes de comparar antes e depois.
var reGeradoEm58 = regexp.MustCompile(`\d{2}/\d{2}/\d{4},? (às )?\d{2}:\d{2}|\d{4}-\d{2}-\d{2}T[0-9:.]+(Z|[+-]\d{2}:\d{2})`)

func semGeradoEm58(s string) string { return reGeradoEm58.ReplaceAllString(s, "…") }

func semValores58(t *testing.T, onde string, corpo []byte) {
	t.Helper()
	texto := textoResposta(corpo)
	for _, m := range marcas58 {
		if i := strings.Index(texto, m); i >= 0 {
			t.Errorf("%s vazou %q: …%.200s", onde, m, texto[max(0, i-80):])
		}
	}
}

// leituras58 são as leituras da compra, na ordem em que a tela pede.
func (s cenario58) leituras58() []string {
	c := "/v1/compras-produtos/" + s.compra
	return []string{"/v1/compras-produtos", c, c + "/eventos", c + "/devolucao", c + "/devolucoes", c + "/recebimento", c + "/recebimentos", c + "/envios",
		"/v1/compras-produtos/exportar?formato=csv", "/v1/cotacoes/" + s.cotacao,
		"/v1/relatorios/compras?per_page=200", "/v1/relatorios/compras/exportar?formato=csv"}
}

func (s cenario58) ler(t *testing.T) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, rota := range s.leituras58() {
		r := s.x.admin.do("GET", rota, nil)
		expect(t, r, 200)
		out[rota] = semGeradoEm58(textoResposta(r.Body))
	}
	return out
}

func TestCustoOcultoCompras(t *testing.T) {
	s := montar58(t, "Custo Oculto Compras")
	x, h := s.x, s.x.h
	aberta := s.compra58()
	aberta["situacao_id"] = s.emAberto // o estoque entra pelo recebimento
	s.compra = s.criar(t, aberta)
	expect(t, x.admin.do("POST", "/v1/compras-produtos/"+s.compra+"/recebimentos", map[string]any{"restante": true}), 201)
	expect(t, x.admin.do("POST", "/v1/compras-produtos/"+s.compra+"/devolucoes", map[string]any{"itens": []map[string]any{{"ordem": 1, "quantidade": "2"}}}), 201)

	// cotação já respondida pelo fornecedor, com os mesmos valores
	r := x.admin.do("POST", "/v1/cotacoes", map[string]any{"data": diaRelogio(0), "itens": []map[string]any{{"item_id": s.item, "quantidade": "7"}},
		"fornecedores": []map[string]any{{"fornecedor_id": s.forn, "email": "vendas@fornecedor.nitrous.test"}}})
	expect(t, r, 201)
	s.cotacao = r.M()["id"].(string)
	var cot struct {
		Itens        []struct{ ID string }
		Fornecedores []struct{ Link string }
	}
	r.JSON(&cot)
	s.linkToken = tokenDoLink(cot.Fornecedores[0].Link)
	anonimo := &client{h: h}
	expect(t, anonimo.do("PUT", "/v1/publico/cotacoes/"+s.linkToken, map[string]any{"frete": "91,23",
		"itens": []map[string]any{{"id": cot.Itens[0].ID, "valor_unit": "83,77"}}}), 200)

	antes := s.ler(t)
	for _, rota := range []string{"/v1/compras-produtos", "/v1/compras-produtos/" + s.compra, "/v1/compras-produtos/exportar?formato=csv", "/v1/cotacoes/" + s.cotacao} {
		if !strings.Contains(antes[rota], "677.62") && !strings.Contains(antes[rota], "677,62") {
			t.Fatalf("o cenário não mostra o total em %s: %s", rota, antes[rota])
		}
	}

	s.ocultarCusto(t)

	// o que a pessoa precisa para comprar e receber continua vindo
	r = x.admin.do("GET", "/v1/compras-produtos/"+s.compra, nil)
	expect(t, r, 200)
	var ficha struct {
		FornecedorNome string   `json:"fornecedor_nome"`
		DataEmissao    string   `json:"data_emissao"`
		CamposOcultos  []string `json:"campos_ocultos"`
		Itens          []struct{ Nome, Quantidade, Subtotal string }
		Parcelas       []struct{ Vencimento, Valor string }
	}
	r.JSON(&ficha)
	if ficha.FornecedorNome != "Torrefação Serra LTDA" || ficha.DataEmissao != diaRelogio(0) || len(ficha.Itens) != 1 || !strings.HasPrefix(ficha.Itens[0].Quantidade, "7") ||
		ficha.Itens[0].Nome == "" || ficha.Itens[0].Subtotal != "" || !slices.Contains(ficha.CamposOcultos, "custo") {
		t.Fatalf("ficha com custo oculto: %s", r.Body)
	}
	for _, p := range ficha.Parcelas {
		if p.Vencimento == "" || p.Valor != "" {
			t.Fatalf("parcela com custo oculto: %+v", p)
		}
	}

	for rota, corpo := range s.ler(t) {
		semValores58(t, rota, []byte(corpo))
	}

	// varredura de toda leitura HTTP, relatório e planilha
	ids := []string{s.compra, s.cotacao, s.item, s.forn}
	doc := h.app.API.OpenAPI()
	visitadas := 0
	conferir := func(onde string, res resp) {
		t.Helper()
		if res.Status >= 500 {
			t.Errorf("%s: %d %.200s", onde, res.Status, res.Body)
		}
		if res.Status >= 200 && res.Status < 300 {
			visitadas++
			semValores58(t, onde, res.Body)
		}
	}
	for _, rt := range rotasComSeguranca(doc) {
		if rt.metodo != "GET" || escopoRotasSemProva[rt.id] || slices.ContainsFunc(rotasQueEntregamTudo, func(p string) bool { return strings.HasPrefix(rt.caminho, p) }) ||
			strings.HasPrefix(rt.caminho, "/financeiro") {
			continue
		}
		alvos := []string{""}
		if reParamVarredura.MatchString(rt.caminho) {
			alvos = ids
		}
		for _, alvo := range alvos {
			req := requisicaoDaRota(h, doc, rt.metodo, rt.caminho, rt.op, x.admin.token)
			if alvo != "" {
				req.URL.Path = "/v1" + reParamVarredura.ReplaceAllString(rt.caminho, alvo)
			}
			conferir(rt.metodo+" "+rt.caminho, x.admin.send(req))
		}
	}
	var catalogo []map[string]any
	x.admin.do("GET", "/v1/relatorios", nil).JSON(&catalogo)
	for _, rel := range catalogo {
		id := rel["id"].(string)
		if rel["grupo"] == "financeiro" { // o a pagar tem permissão própria: lá o valor é legítimo
			continue
		}
		conferir("relatório "+id, x.admin.do("GET", "/v1/relatorios/"+id+"?per_page=200", nil))
		for _, f := range []string{"csv", "xlsx"} {
			conferir("relatório "+id+" "+f, x.admin.do("GET", "/v1/relatorios/"+id+"/exportar?formato="+f, nil))
		}
	}
	conferir("compras xlsx", x.admin.do("GET", "/v1/compras-produtos/exportar?formato=xlsx", nil))
	if visitadas < 100 {
		t.Fatalf("a varredura visitou pouco: %d", visitadas)
	}

	// MCP: toda ferramenta de leitura, sem argumentos e com cada id
	chave, _ := h.chaveMCP(t, x.admin, "Varredura de custo")
	sessao, err := mcp.NewClient(&mcp.Implementation{Name: "teste", Version: "1"}, nil).Connect(context.Background(),
		&mcp.StreamableClientTransport{Endpoint: h.srv.URL + "/mcp", HTTPClient: &http.Client{Transport: &ipRodando{token: chave}}, DisableStandaloneSSE: true, MaxRetries: -1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sessao.Close() })
	ferramentas, err := sessao.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range ferramentas.Tools {
		if f.Annotations == nil || !f.Annotations.ReadOnlyHint {
			continue
		}
		args := []map[string]any{{}}
		for _, id := range ids {
			args = append(args, map[string]any{"id": id})
		}
		for _, a := range args {
			res, err := sessao.CallTool(context.Background(), &mcp.CallToolParams{Name: f.Name, Arguments: a})
			if err != nil || res.IsError {
				continue
			}
			corpo, _ := json.Marshal(res)
			semValores58(t, "mcp "+f.Name, corpo)
		}
	}

	// o PDF do pedido leva os preços: não sai nem é enviado por quem não os vê
	expect(t, x.admin.do("GET", "/v1/compras-produtos/"+s.compra+"/pedido-pdf", nil), 403)
	expect(t, x.admin.do("POST", "/v1/compras-produtos/"+s.compra+"/enviar", map[string]any{}), 403)

	// sem a regra em vigor tudo volta exatamente como era (nada muda para quem vê o custo)
	s.verCusto(t)
	depois := s.ler(t)
	for rota, corpo := range antes {
		if depois[rota] != corpo {
			t.Errorf("%s mudou para quem vê o custo:\nantes:  %s\ndepois: %s", rota, corpo, depois[rota])
		}
	}
	expect(t, x.admin.do("GET", "/v1/compras-produtos/"+s.compra+"/pedido-pdf", nil), 200)

	// a página do link de resposta mostra os preços do fornecedor: o endereço não sai para quem não os vê
	linkRota := "/v1/cotacoes/" + s.cotacao + "/fornecedores/" + s.forn + "/link"
	r = x.admin.do("GET", linkRota, nil)
	expect(t, r, 200)
	if !strings.Contains(string(r.Body), "/cotacao/") {
		t.Fatalf("quem vê o custo recebe o link da cotação: %s", r.Body)
	}
	s.ocultarCusto(t)
	for _, c := range []struct {
		metodo, rota string
		corpo        any
	}{{"GET", linkRota, nil}, {"POST", "/v1/cotacoes/" + s.cotacao + "/enviar", map[string]any{}}} {
		r = x.admin.do(c.metodo, c.rota, c.corpo)
		expect(t, r, 200)
		if strings.Contains(string(r.Body), "/cotacao/") {
			t.Errorf("%s %s entrega o link com os preços: %s", c.metodo, c.rota, r.Body)
		}
	}
}

type compra58Gravada struct {
	Total, Frete, Desconto, TotalItens string
	Itens                              []struct {
		ItemID     string `json:"item_id"`
		Quantidade string
		CustoUnit  string `json:"custo_unit"`
		Desconto   string
		Subtotal   string
	}
	Parcelas []struct{ Vencimento, Valor string }
}

func (s cenario58) ficha(t *testing.T, id string) compra58Gravada {
	t.Helper()
	r := s.x.admin.do("GET", "/v1/compras-produtos/"+id, nil)
	expect(t, r, 200)
	var f compra58Gravada
	r.JSON(&f)
	return f
}

// telaSemCusto é o corpo que a tela manda ao salvar quando não recebeu os valores: campos vazios.
func (s cenario58) telaSemCusto(venc []string, itens ...map[string]any) map[string]any {
	parcelas := []map[string]any{}
	for _, v := range venc {
		parcelas = append(parcelas, map[string]any{"vencimento": v, "valor": ""})
	}
	return map[string]any{"fornecedor_id": s.forn, "data_emissao": diaRelogio(0), "situacao_id": s.emAberto, "frete": "", "impostos": "", "desconto": "", "itens": itens, "parcelas": parcelas}
}

func linhaSemCusto(item, qtd string) map[string]any {
	return map[string]any{"item_id": item, "quantidade": qtd, "custo_unit": "", "desconto": ""}
}

func somaParcelas58(t *testing.T, f compra58Gravada) {
	t.Helper()
	soma := decimal.Zero
	for _, p := range f.Parcelas {
		soma = soma.Add(decimal.RequireFromString(p.Valor))
	}
	if !soma.Equal(decimal.RequireFromString(f.Total)) {
		t.Fatalf("as parcelas somam %s, o total é %s: %+v", soma, f.Total, f.Parcelas)
	}
}

func TestCustoOcultoComprasGravacao(t *testing.T) {
	s := montar58(t, "Custo Oculto Gravacao")
	x := s.x
	corpo := s.compra58()
	corpo["itens"] = []map[string]any{{"item_id": s.item, "quantidade": "7", "custo_unit": "83,77", "desconto": "3,00"}}
	v1, v2 := "2027-01-10", "2027-02-10"
	corpo["parcelas"] = []map[string]any{{"vencimento": v1, "valor": "474,62"}, {"vencimento": v2, "valor": "200,00"}}
	corpo["situacao_id"] = s.emAberto
	id := s.criar(t, corpo)
	antes := s.ficha(t, id)
	mesmoNumero(t, "total do cenário", antes.Total, "674.62")

	gravar := func(c map[string]any) {
		t.Helper()
		s.ocultarCusto(t)
		r := x.admin.do("PUT", "/v1/compras-produtos/"+id, c)
		expect(t, r, 200)
		semValores58(t, "resposta de gravar", r.Body)
		s.verCusto(t)
	}

	// salvar sem mudar nada: tudo fica como estava
	gravar(s.telaSemCusto([]string{v1, v2}, linhaSemCusto(s.item, "7")))
	if depois := s.ficha(t, id); depois.Total != antes.Total || depois.Frete != antes.Frete || depois.Itens[0].CustoUnit != antes.Itens[0].CustoUnit ||
		depois.Itens[0].Desconto != antes.Itens[0].Desconto || depois.Parcelas[0].Valor != antes.Parcelas[0].Valor || depois.Parcelas[1].Valor != antes.Parcelas[1].Valor {
		t.Fatalf("salvar sem ver o custo mudou a compra:\nantes  %+v\ndepois %+v", antes, depois)
	}

	// mudar a quantidade: o custo, o desconto e o frete ficam; o total e as parcelas acompanham
	gravar(s.telaSemCusto([]string{v1, v2}, linhaSemCusto(s.item, "8")))
	f := s.ficha(t, id)
	mesmoNumero(t, "custo depois da quantidade", f.Itens[0].CustoUnit, "83.77")
	mesmoNumero(t, "frete depois da quantidade", f.Frete, "91.23")
	mesmoNumero(t, "total depois da quantidade", f.Total, "758.39")
	somaParcelas58(t, f)

	// produto novo na compra, sem custo: entra com o custo do cadastro, nunca com zero
	r := x.admin.do("POST", "/v1/produtos", produto(s.b, "Açúcar 1 kg", map[string]any{"custo": "4,19"}))
	expect(t, r, 201)
	outro := r.M()["id"].(string)
	var cadastro map[string]any
	x.admin.do("GET", "/v1/produtos/"+outro, nil).JSON(&cadastro)
	gravar(s.telaSemCusto([]string{v1, v2}, linhaSemCusto(s.item, "8"), linhaSemCusto(outro, "3")))
	f = s.ficha(t, id)
	mesmoNumero(t, "custo da linha antiga", f.Itens[0].CustoUnit, "83.77")
	mesmoNumero(t, "custo da linha nova", f.Itens[1].CustoUnit, cadastro["custo"].(string))
	somaParcelas58(t, f)

	// compra nova feita por quem não vê o custo
	s.ocultarCusto(t)
	r = x.admin.do("POST", "/v1/compras-produtos", map[string]any{"fornecedor_id": s.forn, "data_emissao": diaRelogio(0),
		"itens": []map[string]any{linhaSemCusto(outro, "3")}})
	expect(t, r, 201)
	semValores58(t, "resposta de criar", r.Body)
	nova := r.M()["id"].(string)

	// receber não mexe em valor
	expect(t, x.admin.do("POST", "/v1/compras-produtos/"+id+"/recebimentos", map[string]any{"restante": true}), 201)
	s.verCusto(t)
	mesmoNumero(t, "custo da compra nova", s.ficha(t, nova).Itens[0].CustoUnit, cadastro["custo"].(string))
	if depois := s.ficha(t, id); depois.Total != f.Total || depois.Itens[0].CustoUnit != f.Itens[0].CustoUnit {
		t.Fatalf("o recebimento mudou valores: %+v", depois)
	}
}

// A nota importada traz preço, frete e parcelas: quem não vê o custo não os recebe, e a compra é gravada com os da nota.
func TestCustoOcultoComprasXML(t *testing.T) {
	s := montar58(t, "Custo Oculto XML")
	x := s.x
	expect(t, x.admin.do("PUT", "/v1/fiscal/config", configBody(nil)), 200)
	xml := []byte(strings.NewReplacer("10.0000000000", "83.7700000000", "<qCom>2.0000</qCom>", "<qCom>7.0000</qCom>", "20.00", "586.39").
		Replace(string(xmlNFeTeste("04221987000125", "Torrefação Serra", cnpjLoja, "Mercado", 5858, true))))
	s.ocultarCusto(t)
	r := x.admin.upload("/v1/compras/xml", "compra.xml", xml)
	expect(t, r, 200)
	semValores58(t, "ler XML", r.Body)
	var lido map[string]any
	r.JSON(&lido)
	// o que a tela manda de volta: a linha sem custo, com o número do item da nota, e o comprovante da leitura
	corpo := map[string]any{"fornecedor_id": s.forn, "data_emissao": diaRelogio(0), "nfe_numero": lido["nfe_numero"], "nfe_chave": lido["nfe_chave"],
		"comprovante_xml": lido["comprovante_xml"], "itens": []map[string]any{{"item_id": s.item, "quantidade": "7", "custo_unit": "", "n_item_xml": 1}}}
	r = x.admin.do("POST", "/v1/compras-produtos", corpo)
	expect(t, r, 201)
	semValores58(t, "gravar do XML", r.Body)
	id := r.M()["id"].(string)
	s.verCusto(t)
	f := s.ficha(t, id)
	mesmoNumero(t, "custo vindo da nota", f.Itens[0].CustoUnit, "83.77")
	mesmoNumero(t, "total vindo da nota", f.Total, "586.39")
}

// Aprovação e aviso: o valor da compra não aparece para quem não vê o custo, nem na recusa da alçada.
func TestCustoOcultoComprasAprovacao(t *testing.T) {
	s := montar58(t, "Custo Oculto Alcada")
	x, h := s.x, s.x.h
	var sits []map[string]any
	x.admin.do("GET", "/v1/situacoes-compra", nil).JSON(&sits)
	confirmada := sits[2]["id"].(string)
	aberta := s.compra58()
	aberta["situacao_id"] = s.emAberto
	id := s.criar(t, aberta)
	definirAlcada(t, x.admin, "compra", "100,00", true, nil)
	comprador, _ := x.pessoa(t, "Comprador", []string{"estoque.compras.ver", "estoque.compras.editar", "alcada.solicitar"})
	gerente, _ := x.pessoa(t, "Gerente", []string{"estoque.compras.ver", "alcada.ver", "alcada.aprovar"})
	s.ocultarCusto(t)

	r := comprador.do("PUT", "/v1/compras-produtos/"+id+"/situacao", map[string]any{"situacao_id": confirmada})
	expect(t, r, 409)
	semValores58(t, "recusa da alçada", r.Body)
	r = comprador.do("POST", "/v1/aprovacoes", map[string]any{"tipo": "compra", "alvo_id": id, "motivo": "Reposição"})
	expect(t, r, 201)
	semValores58(t, "pedido de aprovação", r.Body)
	entregaTudo(t, h)
	for _, c := range []*client{comprador, gerente, x.admin} {
		for _, rota := range []string{"/v1/aprovacoes", "/v1/notificacoes", "/v1/compras-produtos/" + id + "/eventos"} {
			if res := c.do("GET", rota, nil); res.Status == 200 {
				semValores58(t, rota, res.Body)
			}
		}
	}
	if n := notifs(t, gerente, ""); n.Total == 0 {
		t.Fatal("o gerente deveria receber o aviso, sem o valor")
	}
	// a tela diz que o valor existe e está oculto, em vez de só deixá-lo de fora
	var fila struct {
		Items []struct {
			Valor       string `json:"valor"`
			ValorOculto bool   `json:"valor_oculto"`
		}
	}
	gerente.do("GET", "/v1/aprovacoes", nil).JSON(&fila)
	if len(fila.Items) != 1 || fila.Items[0].Valor != "" || !fila.Items[0].ValorOculto {
		t.Fatalf("fila de quem não vê o custo: %+v", fila.Items)
	}
}

// sobras-60: quem não vê o custo não troca a linha da caixa do cadastro para a unidade, nem o contrário: o custo gravado voltaria na
// unidade errada e o total seria multiplicado (ou dividido) pelo fator.
func TestCustoOcultoCompraNaoTrocaCaixaPorUnidade(t *testing.T) {
	s := montar58(t, "Custo Caixa 60")
	x := s.x
	for _, c := range []struct {
		nome    string
		unidade any
	}{{"com unidade", s.b.un}, {"sem unidade", nil}} {
		t.Run(c.nome, func(t *testing.T) {
			s.verCusto(t)
			cadastro := func(fator string) map[string]any {
				p := produto(s.b, "Pano "+c.nome, map[string]any{"fator_compra": fator, "lojas": []map[string]any{{"loja_id": s.b.loja}}})
				if c.unidade == nil {
					delete(p, "unidade_id")
				}
				return p
			}
			r := x.admin.do("POST", "/v1/produtos", cadastro("12"))
			expect(t, r, 201)
			item := r.M()["id"].(string)
			linha := func(qtd, custo string, caixa bool) map[string]any {
				return map[string]any{"item_id": item, "quantidade": qtd, "custo_unit": custo, "em_embalagem": caixa}
			}
			corpo := func(l map[string]any, valorParcela string) map[string]any {
				return map[string]any{"fornecedor_id": s.forn, "data_emissao": diaRelogio(0), "itens": []map[string]any{l},
					"parcelas": []map[string]any{{"vencimento": diaRelogio(0), "valor": valorParcela}}}
			}
			criar := func(l map[string]any) string {
				r := x.admin.do("POST", "/v1/compras-produtos", corpo(l, "60,00"))
				expect(t, r, 201)
				return r.M()["id"].(string)
			}
			recusa := func(id string, l map[string]any) {
				t.Helper()
				s.ocultarCusto(t)
				r := x.admin.do("PUT", "/v1/compras-produtos/"+id, corpo(l, ""))
				expect(t, r, 422)
				if l["custo_unit"] == "" && !strings.Contains(string(r.Body), "alterar a embalagem") {
					t.Fatalf("a recusa não diz o motivo: %s", r.Body)
				}
				s.verCusto(t)
			}
			intacta := func(id, estoque string) {
				t.Helper()
				f := s.ficha(t, id)
				mesmoNumero(t, "total", f.Total, "60.00")
				mesmoNumero(t, "parcela", f.Parcelas[0].Valor, "60.00")
				mesmoNumero(t, "saldo", saldo(t, x.admin, s.b.loja, item), estoque)
			}

			// gravada na caixa (2 × 30,00); enviada em unidades, com o fator ainda no cadastro e depois sem ele
			emCaixa := criar(linha("2", "30,00", true))
			recusa(emCaixa, linha("2", "", false))
			recusa(emCaixa, linha("24", "", false))
			intacta(emCaixa, "24")
			// gravada em unidades (24 × 2,50); marcada como caixa
			emUnidade := criar(linha("24", "2,50", false))
			recusa(emUnidade, linha("2", "", true))
			recusa(emUnidade, linha("2", "30,00", true))
			intacta(emUnidade, "48")

			// sem o fator no cadastro a linha segue na caixa (fator-61); quem não vê o custo não a passa para unidades, quem vê passa: 24 × 2,50
			expect(t, x.admin.do("PUT", "/v1/produtos/"+item, cadastro("1")), 200)
			recusa(emCaixa, linha("24", "", false))
			intacta(emCaixa, "48")
			expect(t, x.admin.do("PUT", "/v1/compras-produtos/"+emCaixa, corpo(linha("24", "2,50", false), "60,00")), 200)
			intacta(emCaixa, "48")
		})
	}
}
