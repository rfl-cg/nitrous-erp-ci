package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// CV-08: publicar anúncio no Mercado Livre a partir do produto, de ponta a ponta contra o Mercado Livre falso.

type cenarioPub struct {
	*cenarioML
	conta uuid.UUID
	b     base
}

func novoCenarioPub(t *testing.T, nome string) *cenarioPub {
	t.Helper()
	h := setup(t)
	x := novoCenarioML(t, h, nome)
	conta := x.conectar(t, "1001")
	limparJobs(t, h)
	return &cenarioPub{cenarioML: x, conta: conta, b: carregarBase(t, x.c)}
}

// produto cria um produto com saldo, custo, preço e fotos e devolve o id.
func (x *cenarioPub) produto(t *testing.T, nome, codigo, saldo, custo, preco string, fotos int, extra map[string]any) string {
	t.Helper()
	e := map[string]any{"codigo": codigo, "custo": custo, "despesas_acessorias": "0", "descricao": "Descrição do " + nome,
		"lojas":  []map[string]any{{"loja_id": x.b.loja, "atual": saldo}},
		"precos": []map[string]any{{"tabela_id": x.b.tabela, "valor": preco}}}
	for k, v := range extra {
		e[k] = v
	}
	r := x.c.do("POST", "/v1/produtos", produto(x.b, nome, e))
	expect(t, r, 201)
	id := r.M()["id"].(string)
	for i := range fotos {
		expect(t, x.c.upload("/v1/produtos/"+id+"/fotos", "foto"+string(rune('a'+i))+".png", fotoPNG(t, 600+i, 600)), 201)
	}
	return id
}

func (x *cenarioPub) pedido(item string, extra map[string]any) map[string]any {
	p := map[string]any{"conta_id": x.conta.String(), "item_id": item, "categoria_id": "MLB23332", "titulo": "Tênis de Corrida Pro", "tipo_anuncio": "gold_special",
		"descricao": "Tênis leve.", "atributos": []map[string]any{{"id": "BRAND", "valor": "Marca Exemplo"}, {"id": "GENDER", "valor_id": "339665"}}}
	for k, v := range extra {
		p[k] = v
	}
	return p
}

func (x *cenarioPub) publicacao(t *testing.T, id string) map[string]any {
	t.Helper()
	r := x.c.do("GET", "/v1/canais/publicacoes/"+id, nil)
	expect(t, r, 200)
	return r.M()
}

func TestCanaisPublicarFluxoCompleto(t *testing.T) {
	x := novoCenarioPub(t, "Canais Publicar Fluxo")
	item := x.produto(t, "Tênis Pro", "TEN-PRO", "10", "50", "150", 2, map[string]any{"codigo_barras": "7896000000019"})

	// categoria sugerida pelo título
	var cats []map[string]any
	r0 := x.c.do("GET", "/v1/canais/publicacao/categorias?conta_id="+x.conta.String()+"&titulo=T%C3%AAnis+de+corrida", nil)
	expect(t, r0, 200)
	r0.JSON(&cats)
	if len(cats) < 1 || cats[0]["id"] != "MLB23332" || cats[0]["nome"] != "Tênis" || len(cats[0]["caminho"].([]any)) != 3 {
		t.Fatalf("categorias: %v", cats)
	}
	// o formulário: atributos (obrigatórios primeiro, sem os escondidos nem o SKU), tarifas, fotos e valores pelas regras da conta
	r := x.c.do("GET", "/v1/canais/publicacao/opcoes?conta_id="+x.conta.String()+"&item_id="+item+"&categoria_id=MLB23332", nil)
	expect(t, r, 200)
	op := r.M()
	atrs := op["atributos"].([]any)
	if op["preco_sugerido"] != "150.00" || op["quantidade"].(float64) != 10 || op["titulo_sugerido"] != "Tênis Pro" || op["titulo_max"].(float64) != 60 || len(op["fotos"].([]any)) != 2 ||
		op["categoria"].(map[string]any)["folha"] != true || len(atrs) != 5 || atrs[0].(map[string]any)["id"] != "BRAND" || atrs[0].(map[string]any)["obrigatorio"] != true || atrs[1].(map[string]any)["id"] != "GENDER" {
		t.Fatalf("opções: %s", r.Body)
	}
	for _, a := range atrs {
		m := a.(map[string]any)
		if m["id"] == "SELLER_SKU" || m["id"] == "ITEM_CONDITION" {
			t.Fatalf("atributo escondido apareceu: %v", m)
		}
		if m["id"] == "GTIN" && m["sugestao"] != "7896000000019" {
			t.Fatalf("o GTIN deveria sugerir o código de barras: %v", m)
		}
	}
	tipos := op["tipos_anuncio"].([]any)
	if len(tipos) != 2 || tipos[0].(map[string]any)["id"] != "gold_special" || tipos[0].(map[string]any)["tarifa"] != "17.25" || tipos[1].(map[string]any)["tarifa"] != "24.75" {
		t.Fatalf("tarifas (11,5%% e 16,5%% de 150): %v", tipos)
	}
	if len(op["envios"].([]any)) != 3 || len(op["condicoes"].([]any)) != 2 {
		t.Fatalf("envios e condições: %v %v", op["envios"], op["condicoes"])
	}

	// prévia: falta o que a categoria exige (e o erro vem pelo campo)
	r = x.c.do("POST", "/v1/canais/anuncios/publicar/previa", x.pedido(item, map[string]any{"atributos": []map[string]any{{"id": "COLOR", "valor": "Preto"}}}))
	expect(t, r, 200)
	pv := r.M()
	campos, _ := pv["campos"].(map[string]any)
	if pv["valido"] != false || campos["atributos.BRAND"] == nil || campos["atributos.GENDER"] == nil {
		t.Fatalf("prévia sem atributos obrigatórios: %s", r.Body)
	}
	r = x.c.do("POST", "/v1/canais/anuncios/publicar/previa", x.pedido(item, nil))
	expect(t, r, 200)
	pv = r.M()
	if pv["valido"] != true || pv["preco"] != "150.00" || pv["quantidade"].(float64) != 10 || pv["tarifa"] != "17.25" || pv["sobra"] != "82.75" || pv["fotos"].(float64) != 2 || pv["tipo_anuncio_nome"] != "Clássico" || pv["categoria"] != "Calçados, Roupas e Bolsas › Calçados › Tênis" {
		t.Fatalf("prévia: %s", r.Body)
	}
	if len(x.mundo.Publicados()) != 0 {
		t.Fatal("a prévia não envia nada ao canal")
	}

	// publicar: fica pendente; repetir com a mesma chave não cria outra
	corpo := x.pedido(item, map[string]any{"chave": "form-1"})
	r = x.c.do("POST", "/v1/canais/anuncios/publicar", corpo)
	expect(t, r, 202)
	pub := r.M()
	if pub["estado"] != "pendente" || pub["canal"] != "ml" {
		t.Fatalf("publicação: %s", r.Body)
	}
	if r2 := x.c.do("POST", "/v1/canais/anuncios/publicar", corpo); r2.Status != 202 || r2.M()["id"] != pub["id"] {
		t.Fatalf("a mesma chave devolve a mesma publicação: %s", r2.Body)
	}
	if contaSQL(t, x.h, `SELECT count(*) FROM mkt_publicacoes WHERE tenant_id = $1`, x.tenant) != 1 || contaSQL(t, x.h, `SELECT count(*) FROM mkt_jobs WHERE conta_id = $1 AND tipo = 'publicar' AND estado = 'pendente'`, x.conta) != 1 {
		t.Fatal("uma publicação e um job")
	}
	rodadasCanais(t, x.h, 3)
	got := x.publicacao(t, pub["id"].(string))
	if got["estado"] != "publicada" || !strings.HasPrefix(got["ext_id"].(string), "MLB") || !strings.Contains(got["permalink"].(string), got["ext_id"].(string)) || got["anuncio_id"] == nil {
		t.Fatalf("publicada: %v", got)
	}
	// o que o canal recebeu: preço e quantidade das regras, SKU do produto, fotos enviadas, atributos
	posts := x.mundo.Publicados()
	if len(posts) != 1 || x.mundo.FotosEnviadas() != 2 {
		t.Fatalf("um anúncio e duas fotos: %d %d", len(posts), x.mundo.FotosEnviadas())
	}
	p := posts[0]
	if p["price"].(float64) != 150 || p["available_quantity"].(float64) != 10 || !strings.HasPrefix(p["seller_custom_field"].(string), "NTX-"+got["id"].(string)) || skuDoPost(p) != "TEN-PRO" || p["listing_type_id"] != "gold_special" || p["condition"] != "new" || p["title"] != "Tênis de Corrida Pro" ||
		len(p["pictures"].([]any)) != 2 || p["shipping"].(map[string]any)["mode"] != "me2" || p["description"].(map[string]any)["plain_text"] != "Tênis leve." {
		t.Fatalf("corpo do POST: %v", p)
	}
	// o anúncio entrou no espelho já ligado ao produto, com o estoque enviado, e é um anúncio comum dali em diante
	a := x.c.do("GET", "/v1/canais/anuncios/"+got["anuncio_id"].(string), nil)
	expect(t, a, 200)
	am := a.M()
	if am["item_id"] != item || am["vinculo"] != "ok" || am["vinculo_origem"] != "manual" || am["qtd_enviada"].(float64) != 10 || am["preco_canal"] != "150.00" || am["ext_id"] != got["ext_id"] {
		t.Fatalf("anúncio espelhado: %s", a.Body)
	}
	if contaSQL(t, x.h, `SELECT count(*) FROM mkt_jobs WHERE conta_id = $1 AND tipo = 'estoque' AND estado = 'falhou'`, x.conta) != 0 {
		t.Fatal("nada falhou")
	}
	// reenviar estoque usa a sincronização de sempre
	x.mundo.AdicionarAnuncio(anuncioFake(got["ext_id"].(string), "TEN-PRO", "150", 77))
	expect(t, x.c.do("POST", "/v1/canais/anuncios/"+got["anuncio_id"].(string)+"/reenviar", map[string]any{"estoque": true}), 202)
	rodadasCanais(t, x.h, 2)
	if an, _ := x.mundo.Anuncio(got["ext_id"].(string)); an.Qtd != 10 {
		t.Fatalf("o reenvio do estoque do anúncio publicado: %d", an.Qtd)
	}
	var lista []map[string]any
	x.c.do("GET", "/v1/canais/publicacoes?item_id="+item, nil).JSON(&lista)
	if len(lista) != 1 || lista[0]["estado"] != "publicada" {
		t.Fatalf("lista: %v", lista)
	}
	if contaSQL(t, x.h, `SELECT count(*) FROM audit_log WHERE entidade = 'canal_publicacao' AND tenant_id = $1`, x.tenant) < 2 {
		t.Fatal("criação e publicação ficam na auditoria")
	}
}

func TestCanaisPublicarValidacaoLocal(t *testing.T) {
	x := novoCenarioPub(t, "Canais Publicar Regras")
	ok := x.produto(t, "Produto Ok", "OK-1", "5", "10", "50", 1, nil)
	semFoto := x.produto(t, "Sem foto", "SF-1", "5", "10", "50", 0, nil)
	semSaldo := x.produto(t, "Sem saldo", "SS-1", "0", "10", "50", 1, nil)
	semPreco := x.produto(t, "Sem preço", "SP-1", "5", "10", "0", 1, nil)
	grade := x.c.do("POST", "/v1/produtos", produto(x.b, "Com grade", map[string]any{"codigo": "GR-1", "possui_variacoes": true, "precos": []map[string]any{{"tabela_id": x.b.tabela, "valor": "50"}},
		"variacoes": []map[string]any{{"variacao": "P", "estoque": []map[string]any{{"loja_id": x.b.loja, "atual": "3"}}}}}))
	expect(t, grade, 201)
	publicar := func(item string, extra map[string]any) resp {
		return x.c.do("POST", "/v1/canais/anuncios/publicar", x.pedido(item, extra))
	}
	campo := func(r resp, nome string) string {
		t.Helper()
		expect(t, r, 422)
		var e struct {
			Errors []struct{ Location, Message string } `json:"errors"`
		}
		r.JSON(&e)
		for _, f := range e.Errors {
			if f.Location == "body."+nome {
				return f.Message
			}
		}
		t.Fatalf("faltou o erro de %q: %s", nome, r.Body)
		return ""
	}
	if m := campo(publicar(semFoto, nil), "fotos"); !strings.Contains(m, "pelo menos uma foto") {
		t.Fatal(m)
	}
	if m := campo(publicar(semSaldo, nil), "quantidade"); !strings.Contains(m, "saldo") {
		t.Fatal(m)
	}
	if m := campo(publicar(semPreco, nil), "preco"); !strings.Contains(m, "preço") {
		t.Fatal(m)
	}
	campo(publicar(ok, map[string]any{"titulo": strings.Repeat("a", 61)}), "titulo")
	campo(publicar(ok, map[string]any{"titulo": ""}), "titulo")
	campo(publicar(ok, map[string]any{"categoria_id": ""}), "categoria")
	if m := campo(publicar(ok, map[string]any{"categoria_id": "MLB1430"}), "categoria"); !strings.Contains(m, "subcategorias") {
		t.Fatal(m)
	}
	campo(publicar(ok, map[string]any{"atributos": []map[string]any{{"id": "BRAND", "valor": "X"}}}), "atributos.GENDER")
	campo(publicar(ok, map[string]any{"atributos": []map[string]any{{"id": "BRAND", "valor": "X"}, {"id": "GENDER", "valor_id": "999"}}}), "atributos.GENDER")
	campo(publicar(ok, map[string]any{"atributos": []map[string]any{{"id": "BRAND", "valor": "X"}, {"id": "GENDER", "valor_id": "339665"}, {"id": "PACKAGE_WEIGHT", "valor": "abc", "unidade": "g"}}}), "atributos.PACKAGE_WEIGHT")
	campo(publicar(ok, map[string]any{"atributos": []map[string]any{{"id": "BRAND", "valor": "X"}, {"id": "GENDER", "valor_id": "339665"}, {"id": "NAOEXISTE", "valor": "x"}}}), "atributos.NAOEXISTE")
	campo(publicar(ok, map[string]any{"tipo_anuncio": "free"}), "tipo_anuncio")
	campo(publicar(ok, map[string]any{"frete": map[string]any{"modo": "nao_existe"}}), "frete")
	campo(publicar(ok, map[string]any{"condicao": "refurbished"}), "condicao")
	campo(publicar(ok, map[string]any{"preco": "-5"}), "preco")
	expect(t, publicar(uuid.NewString(), nil), 422)
	if m := campo(publicar(grade.M()["id"].(string), nil), "item_id"); !strings.Contains(m, "variações") {
		t.Fatal(m)
	}
	// margem mínima da conta: o preço da regra que daria prejuízo não é publicado
	expect(t, x.c.do("PUT", "/v1/canais/contas/"+x.conta.String()+"/config", map[string]any{"preco": map[string]any{"margem_minima_pct": "90"}, "estoque": map[string]any{"regra": "compartilhado"}}), 200)
	if m := campo(publicar(ok, nil), "preco"); !strings.Contains(m, "margem mínima") {
		t.Fatal(m)
	}
	// com preço manual a mesma margem vale (e passa se o preço é bom)
	expect(t, publicar(ok, map[string]any{"preco": "200,00"}), 202)
	if len(x.mundo.Publicados()) != 0 || contaSQL(t, x.h, `SELECT count(*) FROM mkt_publicacoes`) != 1 {
		t.Fatal("nada foi ao canal e só a última publicação existe")
	}
}

func TestCanaisPublicarRecusaDoCanalVoltaPorCampo(t *testing.T) {
	x := novoCenarioPub(t, "Canais Publicar Recusa")
	item := x.produto(t, "Tênis", "TEN-2", "4", "10", "100", 1, nil)
	corpo := x.pedido(item, map[string]any{"chave": "k1", "atributos": []map[string]any{{"id": "BRAND", "valor": "invalido"}, {"id": "GENDER", "valor_id": "339665"}}})
	r := x.c.do("POST", "/v1/canais/anuncios/publicar", corpo)
	expect(t, r, 202)
	id := r.M()["id"].(string)
	rodadasCanais(t, x.h, 3)
	got := x.publicacao(t, id)
	campos, _ := got["campos"].(map[string]any)
	if got["estado"] != "falhou" || campos["atributos.BRAND"] == nil || !strings.Contains(got["erro"].(string), "recusou") {
		t.Fatalf("recusa do canal: %v", got)
	}
	if len(x.mundo.Publicados()) != 0 || contaSQL(t, x.h, `SELECT count(*) FROM mkt_anuncios WHERE conta_id = $1`, x.conta) != 0 {
		t.Fatal("recusado: nada criado")
	}
	if contaSQL(t, x.h, `SELECT count(*) FROM mkt_jobs WHERE conta_id = $1 AND tipo = 'publicar' AND estado = 'pendente'`, x.conta) != 0 {
		t.Fatal("erro de campo não repete sozinho")
	}
	if contaSQL(t, x.h, `SELECT count(*) FROM mkt_publicacoes WHERE id::text = $1 AND postado_em IS NOT NULL`, id) != 0 {
		t.Fatal("o canal recusou (nada foi criado): o marco de envio volta a vazio, para a próxima tentativa não procurar anúncio que não existe")
	}
	// corrigido o campo, a mesma chave refaz a mesma publicação
	corpo["atributos"] = []map[string]any{{"id": "BRAND", "valor": "Marca Boa"}, {"id": "GENDER", "valor_id": "339665"}}
	r = x.c.do("POST", "/v1/canais/anuncios/publicar", corpo)
	expect(t, r, 202)
	if r.M()["id"] != id || r.M()["estado"] != "pendente" || r.M()["campos"] != nil {
		t.Fatalf("refazer: %s", r.Body)
	}
	rodadasCanais(t, x.h, 3)
	if got := x.publicacao(t, id); got["estado"] != "publicada" {
		t.Fatalf("depois de corrigir: %v", got)
	}
	if len(x.mundo.Publicados()) != 1 || contaSQL(t, x.h, `SELECT count(*) FROM mkt_publicacoes`) != 1 {
		t.Fatal("um anúncio só")
	}
}

// A resposta do canal se perde (ele criou o anúncio e a chamada deu erro): a nova tentativa acha o anúncio pelo SKU e NÃO cria outro.
func TestCanaisPublicarRespostaPerdidaNaoDuplica(t *testing.T) {
	x := novoCenarioPub(t, "Canais Publicar Duplicado")
	item := x.produto(t, "Tênis", "TEN-3", "6", "10", "100", 1, nil)
	x.mundo.PerderRespostaDosProximosPosts(1)
	r := x.c.do("POST", "/v1/canais/anuncios/publicar", x.pedido(item, nil))
	expect(t, r, 202)
	id := r.M()["id"].(string)
	rodadasCanais(t, x.h, 1)
	got := x.publicacao(t, id)
	if got["estado"] != "pendente" || contaSQL(t, x.h, `SELECT count(*) FROM mkt_publicacoes WHERE id::text = $1 AND postado_em IS NOT NULL`, id) != 1 {
		t.Fatalf("depois da resposta perdida a publicação espera nova tentativa, com a hora da tentativa guardada: %v", got)
	}
	rodadasCanais(t, x.h, 4)
	got = x.publicacao(t, id)
	if got["estado"] != "publicada" {
		t.Fatalf("a nova tentativa deveria adotar o anúncio: %v", got)
	}
	if n := len(x.mundo.Publicados()); n != 1 {
		t.Fatalf("o canal criou %d anúncios; deveria ser 1", n)
	}
	if contaSQL(t, x.h, `SELECT count(*) FROM mkt_anuncios WHERE conta_id = $1 AND item_id IS NOT NULL`, x.conta) != 1 {
		t.Fatal("um anúncio no espelho, ligado ao produto")
	}
	if x.mundo.FotosEnviadas() != 1 {
		t.Fatalf("a foto não sobe de novo na nova tentativa: %d", x.mundo.FotosEnviadas())
	}

	// o canal fora do ar antes de criar: tenta de novo e cria uma vez só
	item2 := x.produto(t, "Tênis 2", "TEN-4", "6", "10", "100", 1, nil)
	x.mundo.FalharProximosPosts(2)
	r = x.c.do("POST", "/v1/canais/anuncios/publicar", x.pedido(item2, map[string]any{"titulo": "Tênis de Corrida Dois"}))
	expect(t, r, 202)
	rodadasCanais(t, x.h, 8)
	if got := x.publicacao(t, r.M()["id"].(string)); got["estado"] != "publicada" || len(x.mundo.Publicados()) != 2 {
		t.Fatalf("depois de 2 falhas: %v %d", got, len(x.mundo.Publicados()))
	}
}

func TestCanaisPublicarContaSemAcesso(t *testing.T) {
	x := novoCenarioPub(t, "Canais Publicar Conta")
	item := x.produto(t, "Tênis", "TEN-5", "6", "10", "100", 1, nil)
	expect(t, x.c.do("POST", "/v1/canais/contas/"+x.conta.String()+"/desconectar", nil), 204)
	if r := x.c.do("POST", "/v1/canais/anuncios/publicar", x.pedido(item, nil)); r.Status != 409 || !strings.Contains(string(r.Body), "desconectada") {
		t.Fatalf("conta desconectada: %d %s", r.Status, r.Body)
	}
	if r := x.c.do("GET", "/v1/canais/publicacao/categorias?conta_id="+uuid.NewString()+"&titulo=abc", nil); r.Status != 404 {
		t.Fatalf("conta inexistente: %d", r.Status)
	}
}

func TestCanaisPublicarIsolamentoEntreEmpresas(t *testing.T) {
	x := novoCenarioPub(t, "Canais Publicar Iso A")
	item := x.produto(t, "Tênis", "TEN-6", "6", "10", "100", 1, nil)
	r := x.c.do("POST", "/v1/canais/anuncios/publicar", x.pedido(item, nil))
	expect(t, r, 202)
	id := r.M()["id"].(string)
	b := novoCenarioML(t, x.h, "Canais Publicar Iso B")
	contaB := b.conectar(t, "2002")
	expect(t, b.c.do("GET", "/v1/canais/publicacoes/"+id, nil), 404)
	var lista []map[string]any
	b.c.do("GET", "/v1/canais/publicacoes", nil).JSON(&lista)
	if len(lista) != 0 {
		t.Fatalf("B viu publicação da A: %v", lista)
	}
	// a B não publica produto nem usa conta da A
	pedB := map[string]any{"conta_id": contaB.String(), "item_id": item, "categoria_id": "MLB23332", "titulo": "Tênis", "tipo_anuncio": "gold_special"}
	expect(t, b.c.do("POST", "/v1/canais/anuncios/publicar", pedB), 422)
	pedB["conta_id"], pedB["item_id"] = x.conta.String(), uuid.NewString()
	expect(t, b.c.do("POST", "/v1/canais/anuncios/publicar", pedB), 404)
	expect(t, b.c.do("GET", "/v1/canais/publicacao/opcoes?conta_id="+x.conta.String()+"&item_id="+item, nil), 404)
}

func TestCanaisPublicarMCP(t *testing.T) {
	x := novoCenarioPub(t, "Canais Publicar MCP")
	item := x.produto(t, "Tênis", "TEN-7", "6", "10", "100", 1, nil)
	leit := x.c.do("POST", "/v1/chaves-api", map[string]any{"nome": "Leitura publicar", "escopos": []string{"mcp:read"}})
	expect(t, leit, 201)
	escr := x.c.do("POST", "/v1/chaves-api", map[string]any{"nome": "Escrita publicar", "escopos": []string{"mcp:read", "mcp:write"}})
	expect(t, escr, 201)
	ctx := context.Background()
	sl, err := mcpSession(t, x.h, leit.M()["chave"].(string))
	if err != nil {
		t.Fatal(err)
	}
	defer sl.Close()
	sw, err := mcpSession(t, x.h, escr.M()["chave"].(string))
	if err != nil {
		t.Fatal(err)
	}
	defer sw.Close()
	chama := func(s *mcp.ClientSession, nome string, args map[string]any) (*mcp.CallToolResult, string) {
		t.Helper()
		res, err := s.CallTool(ctx, &mcp.CallToolParams{Name: nome, Arguments: args})
		if err != nil || res == nil {
			t.Fatalf("%s: %v", nome, err)
		}
		txt := ""
		if len(res.Content) > 0 {
			txt = textoMCP(res)
		}
		return res, txt
	}
	conta := x.conta.String()
	if res, txt := chama(sl, "sugerir_categoria_anuncio", map[string]any{"conta_id": conta, "titulo": "Caneca de porcelana"}); res.IsError || !strings.Contains(txt, "MLB1403") {
		t.Fatalf("sugerir: %s", txt)
	}
	if res, txt := chama(sl, "opcoes_publicar_anuncio", map[string]any{"conta_id": conta, "item_id": item, "categoria_id": "MLB23332"}); res.IsError || !strings.Contains(txt, "gold_special") || !strings.Contains(txt, `"obrigatorio":true`) {
		t.Fatalf("opções: %s", txt)
	}
	args := map[string]any{"conta_id": conta, "item_id": item, "categoria_id": "MLB23332", "titulo": "Tênis Pro MCP", "tipo_anuncio": "gold_special",
		"atributos": []map[string]any{{"id": "BRAND", "valor": "Marca"}, {"id": "GENDER", "valor_id": "339666"}}, "chave": "mcp-1"}
	if res, txt := chama(sl, "previa_publicar_anuncio", args); res.IsError || !strings.Contains(txt, `"valido":true`) {
		t.Fatalf("prévia pela chave de leitura: %s", txt)
	}
	if res, _ := chama(sl, "publicar_anuncio_canal", args); !res.IsError {
		t.Fatal("a chave só de leitura não publica")
	}
	// SEG-38: criar anúncio público sempre espera uma pessoa, mesmo com a classe em «liberar»: a chamada vira pedido e nada é publicado
	// antes da aprovação. (Antes de SEG-38 a chamada executava direto e o `"estado":"pendente"` abaixo era o da publicação, não o do pedido.)
	regrasMCP(t, x.c, true, map[string]string{"sistema": "liberar"})
	res, _ := chama(sw, "publicar_anuncio_canal", args)
	pedido := pendenteDe(t, res)
	var antes []map[string]any
	x.c.do("GET", "/v1/canais/publicacoes", nil).JSON(&antes)
	if len(antes) != 0 {
		t.Fatalf("publicação criada antes da aprovação: %v", antes)
	}
	if txt := aprovarPedidoMCP(t, x.c, pedido); !strings.Contains(txt, `"estado":"pendente"`) {
		t.Fatalf("publicar: %s", txt)
	}
	// campo inválido: o pedido nasce, e ao aprovar a ferramenta recusa com o nome do campo (a validação roda na execução)
	ruim := map[string]any{}
	for k, v := range args {
		ruim[k] = v
	}
	ruim["chave"], ruim["atributos"] = "mcp-2", []map[string]any{}
	resRuim, _ := chama(sw, "publicar_anuncio_canal", ruim)
	pedidoRuim := pendenteDe(t, resRuim)
	if r := x.c.do("POST", "/v1/aprovacoes-mcp/"+pedidoRuim+"/aprovar", map[string]any{}); r.Status != 200 || r.M()["estado"] != "falhou" || !strings.Contains(r.M()["erro_execucao"].(string), "atributos.BRAND") {
		t.Fatalf("publicar sem atributos: %s", r.Body)
	}
	rodadasCanais(t, x.h, 3)
	var lista []map[string]any
	x.c.do("GET", "/v1/canais/publicacoes", nil).JSON(&lista)
	if len(lista) != 1 || lista[0]["estado"] != "publicada" {
		t.Fatalf("publicada: %v", lista)
	}
	if res, txt := chama(sl, "situacao_publicacao_canal", map[string]any{"publicacao_id": lista[0]["id"]}); res.IsError || !strings.Contains(txt, `"estado":"publicada"`) {
		t.Fatalf("situação: %s", txt)
	}
}

func TestCanaisPublicarPermissoes(t *testing.T) {
	x := novoCenarioPub(t, "Canais Publicar Perm")
	item := x.produto(t, "Tênis", "TEN-8", "6", "10", "100", 1, nil)
	sem, _ := usuarioNoGrupo(t, x.h, x.c, "Sem nada publicar", []string{})
	ver, _ := usuarioNoGrupo(t, x.h, x.c, "Ver anúncios publicar", []string{"canais.ver", "canais.anuncios.ver"})
	pub, _ := usuarioNoGrupo(t, x.h, x.c, "Publicar anúncios", []string{"canais.ver", "canais.anuncios.publicar"})
	corpo := x.pedido(item, nil)
	cat := "/v1/canais/publicacao/categorias?conta_id=" + x.conta.String() + "&titulo=T%C3%AAnis"
	opc := "/v1/canais/publicacao/opcoes?conta_id=" + x.conta.String() + "&item_id=" + item + "&categoria_id=MLB23332"
	for nome, rq := range map[string]resp{
		"categorias":   sem.do("GET", cat, nil),
		"opcoes":       sem.do("GET", opc, nil),
		"previa":       sem.do("POST", "/v1/canais/anuncios/publicar/previa", corpo),
		"publicar":     sem.do("POST", "/v1/canais/anuncios/publicar", corpo),
		"publicar-ver": ver.do("POST", "/v1/canais/anuncios/publicar", corpo),
		"lista":        sem.do("GET", "/v1/canais/publicacoes", nil),
	} {
		if rq.Status != 403 {
			t.Fatalf("%s deveria dar 403: %d %s", nome, rq.Status, rq.Body)
		}
	}
	// quem só vê os anúncios consulta e confere a prévia, mas não publica
	expect(t, ver.do("GET", cat, nil), 200)
	expect(t, ver.do("GET", opc, nil), 200)
	expect(t, ver.do("POST", "/v1/canais/anuncios/publicar/previa", corpo), 200)
	expect(t, ver.do("GET", "/v1/canais/publicacoes", nil), 200)
	r := pub.do("POST", "/v1/canais/anuncios/publicar", corpo)
	expect(t, r, 202)
	expect(t, ver.do("GET", "/v1/canais/publicacoes/"+r.M()["id"].(string), nil), 200)
	// loja sem acesso: a conta de outra loja não aparece nem publica
	lj := x.c.do("POST", "/v1/lojas", map[string]any{"nome": "Filial Publicar"})
	expect(t, lj, 201)
	x.h.db.Sys.Exec(context.Background(), `UPDATE mkt_contas SET loja_id = $2 WHERE id = $1`, x.conta, lj.M()["id"])
	expect(t, pub.do("POST", "/v1/canais/anuncios/publicar/previa", corpo), 403)
	expect(t, pub.do("GET", "/v1/canais/publicacoes/"+r.M()["id"].(string), nil), 403)
	var lista []map[string]any
	pub.do("GET", "/v1/canais/publicacoes", nil).JSON(&lista)
	if len(lista) != 0 {
		t.Fatalf("sem acesso à loja da conta, sem publicações: %v", lista)
	}
}

func skuDoPost(p map[string]any) string {
	for _, a := range p["attributes"].([]any) {
		if m := a.(map[string]any); m["id"] == "SELLER_SKU" {
			s, _ := m["value_name"].(string)
			return s
		}
	}
	return ""
}

// Duas publicações do mesmo produto e título, cada uma com a resposta perdida: cada uma adota o PRÓPRIO anúncio (pela marca), nunca o
// da outra; e um anúncio feito à mão com o mesmo SKU e título não é adotado quando a criação não chegou a acontecer.
func TestCanaisPublicarMarcaNaoAdotaAnuncioAlheio(t *testing.T) {
	x := novoCenarioPub(t, "Canais Publicar Marca")
	item := x.produto(t, "Tênis", "TEN-M", "9", "10", "100", 1, nil)
	x.mundo.PerderRespostaDosProximosPosts(1)
	r := x.c.do("POST", "/v1/canais/anuncios/publicar", x.pedido(item, nil))
	expect(t, r, 202)
	a := r.M()["id"].(string)
	rodadasCanais(t, x.h, 1)
	x.mundo.PerderRespostaDosProximosPosts(1)
	r = x.c.do("POST", "/v1/canais/anuncios/publicar", x.pedido(item, map[string]any{"tipo_anuncio": "gold_pro"}))
	expect(t, r, 202)
	b := r.M()["id"].(string)
	if a == b {
		t.Fatal("tipo de anúncio diferente é outra publicação (a chave derivada leva o tipo)")
	}
	rodadasCanais(t, x.h, 8)
	ga, gb := x.publicacao(t, a), x.publicacao(t, b)
	if ga["estado"] != "publicada" || gb["estado"] != "publicada" || ga["ext_id"] == gb["ext_id"] {
		t.Fatalf("cada publicação adota o seu anúncio: %v %v", ga, gb)
	}
	if n := len(x.mundo.Publicados()); n != 2 {
		t.Fatalf("o canal criou %d anúncios; deveriam ser 2", n)
	}

	// anúncio feito à mão (mesmo SKU e título) e uma criação que não chegou a acontecer: nada é adotado, cria-se o anúncio novo
	item2 := x.produto(t, "Tênis 2", "TEN-N", "9", "10", "100", 1, nil)
	feito := anuncioFake("MLB-MAO", "TEN-N", "100", 4)
	feito.Titulo = "Tênis de Corrida Pro"
	x.mundo.AdicionarAnuncio(feito)
	x.mundo.FalharProximosPosts(1)
	r = x.c.do("POST", "/v1/canais/anuncios/publicar", x.pedido(item2, nil))
	expect(t, r, 202)
	c := r.M()["id"].(string)
	rodadasCanais(t, x.h, 8)
	gc := x.publicacao(t, c)
	if gc["estado"] != "publicada" || gc["ext_id"] == "MLB-MAO" || len(x.mundo.Publicados()) != 3 {
		t.Fatalf("o anúncio manual não pode ser adotado: %v", gc)
	}
}

// Enviar duas vezes ao mesmo tempo devolve a mesma publicação, sem erro 500; a mesma chave com outro pedido é conflito.
func TestCanaisPublicarEnvioDuploConcorrente(t *testing.T) {
	x := novoCenarioPub(t, "Canais Publicar Concorrente")
	item := x.produto(t, "Tênis", "TEN-C", "9", "10", "100", 1, nil)
	const n = 8
	ids := make(chan string, n)
	status := make(chan int, n)
	for range n {
		go func() {
			r := x.c.do("POST", "/v1/canais/anuncios/publicar", x.pedido(item, nil))
			status <- r.Status
			id, _ := r.M()["id"].(string)
			ids <- id
		}()
	}
	var primeiro string
	for range n {
		if st := <-status; st != 202 {
			t.Fatalf("envio concorrente devolveu %d", st)
		}
		id := <-ids
		if primeiro == "" {
			primeiro = id
		}
		if id != primeiro {
			t.Fatalf("publicações diferentes para o mesmo pedido: %s %s", id, primeiro)
		}
	}
	if contaSQL(t, x.h, `SELECT count(*) FROM mkt_publicacoes`) != 1 {
		t.Fatal("uma publicação só")
	}
	rodadasCanais(t, x.h, 3)
	if len(x.mundo.Publicados()) != 1 {
		t.Fatalf("um anúncio só: %d", len(x.mundo.Publicados()))
	}

	// chave escolhida repetida com outro tipo de anúncio: 409, não devolve a publicação antiga em silêncio
	item2 := x.produto(t, "Tênis 2", "TEN-D", "9", "10", "100", 1, nil)
	expect(t, x.c.do("POST", "/v1/canais/anuncios/publicar", x.pedido(item2, map[string]any{"chave": "k-fixa"})), 202)
	if r := x.c.do("POST", "/v1/canais/anuncios/publicar", x.pedido(item2, map[string]any{"chave": "k-fixa", "tipo_anuncio": "gold_pro"})); r.Status != 409 {
		t.Fatalf("mesma chave, outro tipo: %d %s", r.Status, r.Body)
	}
	if r := x.c.do("POST", "/v1/canais/anuncios/publicar", x.pedido(item2, map[string]any{"chave": "k-fixa"})); r.Status != 202 {
		t.Fatalf("mesma chave, mesmo pedido: %d %s", r.Status, r.Body)
	}
}

// Uma execução que ainda está falando com o canal (publicação «enviando» há poucos segundos) segura outra do mesmo job.
func TestCanaisPublicarExecucaoEmAndamentoNaoDuplica(t *testing.T) {
	x := novoCenarioPub(t, "Canais Publicar Andamento")
	item := x.produto(t, "Tênis", "TEN-E", "9", "10", "100", 1, nil)
	r := x.c.do("POST", "/v1/canais/anuncios/publicar", x.pedido(item, nil))
	expect(t, r, 202)
	id := r.M()["id"].(string)
	if _, err := x.h.db.Sys.Exec(context.Background(), `UPDATE mkt_publicacoes SET estado = 'enviando', updated_at = now() WHERE id::text = $1`, id); err != nil {
		t.Fatal(err)
	}
	rodadasCanais(t, x.h, 3)
	if got := x.publicacao(t, id); got["estado"] != "enviando" || len(x.mundo.Publicados()) != 0 || x.mundo.FotosEnviadas() != 0 {
		t.Fatalf("outra execução está enviando: nada deve ir ao canal: %v", got)
	}
	// a execução anterior morreu (a marca de tempo ficou velha): a publicação segue
	if _, err := x.h.db.Sys.Exec(context.Background(), `UPDATE mkt_publicacoes SET updated_at = now() - interval '5 minutes' WHERE id::text = $1`, id); err != nil {
		t.Fatal(err)
	}
	if _, err := x.h.db.Sys.Exec(context.Background(), `UPDATE mkt_jobs SET proxima_em = now() WHERE tipo = 'publicar'`); err != nil {
		t.Fatal(err)
	}
	rodadasCanais(t, x.h, 3)
	if got := x.publicacao(t, id); got["estado"] != "publicada" || len(x.mundo.Publicados()) != 1 {
		t.Fatalf("depois de a execução velha vencer: %v", got)
	}
}
