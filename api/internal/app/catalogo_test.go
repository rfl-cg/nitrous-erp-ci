package app_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

// CAT-01: catálogo público (PDF e link com QR).

type cenarioCatalogo struct {
	cenarioPreco
	semSaldo string
	foto     string // id do anexo da foto do arroz
}

func montarCatalogo(t *testing.T, c *client) cenarioCatalogo {
	t.Helper()
	x := cenarioCatalogo{cenarioPreco: montarPrecos(t, c)}
	r := c.do("POST", "/v1/produtos", produto(x.b, "Farinha esgotada", map[string]any{
		"lojas": []map[string]any{{"loja_id": x.b.loja, "minimo": "5", "maximo": "100", "atual": "0"}}}))
	expect(t, r, 201)
	x.semSaldo = r.M()["id"].(string)
	r = c.upload("/v1/produtos/"+x.arroz+"/fotos", "arroz.png", fotoPNG(t, 400, 300))
	expect(t, r, 201)
	x.foto = r.M()["id"].(string)
	return x
}

func (x cenarioCatalogo) criar(t *testing.T, c *client, corpo map[string]any) map[string]any {
	t.Helper()
	r := c.do("POST", "/v1/catalogos", corpo)
	expect(t, r, 201)
	return r.M()
}

func itemDo(cat map[string]any, nome string) map[string]any {
	for _, i := range cat["itens"].([]any) {
		if m := i.(map[string]any); m["nome"] == nome {
			return m
		}
	}
	return nil
}

func TestCatalogoPublicoPrecoSaldoESigilo(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Catalogo Publico")
	x := montarCatalogo(t, c)
	anon := h.anon()
	pub := func(token string) (resp, map[string]any) {
		r := anon.do("GET", "/v1/publico/catalogo/"+token, nil)
		return r, r.M()
	}

	// tabela Atacado, só com saldo, com contato
	k := x.criar(t, c, map[string]any{"nome": "Atacado de dezembro", "validade_dias": 3, "com_contato": true,
		"filtros": map[string]any{"tabela_id": x.atacado, "so_com_saldo": true}})
	token := k["token"].(string)
	if !strings.HasSuffix(k["url"].(string), "/catalogo/"+token) || !strings.HasPrefix(k["qr_svg"].(string), "<svg") || k["status"] != "ativo" {
		t.Fatalf("criação: %v", k)
	}
	r, cat := pub(token)
	expect(t, r, 200)
	if cat["tabela"] != "Atacado" || cat["nome"] != "Atacado de dezembro" || cat["contato"] == nil {
		t.Fatalf("cabeçalho: %v", cat)
	}
	arroz := itemDo(cat, "Arroz 5 kg")
	if arroz == nil || arroz["preco"] != "13.20" || arroz["disponivel"] != true || arroz["foto_id"] != x.foto || arroz["unidade"] == "" {
		t.Fatalf("arroz na tabela Atacado (custo 12 + 10%%): %v", arroz)
	}
	if itemDo(cat, "Farinha esgotada") != nil {
		t.Fatal("«só com saldo» não pode listar o produto zerado")
	}

	// nunca custo nem saldo exato: só as chaves combinadas
	permitidas := map[string]bool{"codigo": true, "nome": true, "unidade": true, "grupo": true, "preco": true, "disponivel": true, "foto_id": true}
	for _, i := range cat["itens"].([]any) {
		for chave := range i.(map[string]any) {
			if !permitidas[chave] {
				t.Fatalf("campo inesperado no item do catálogo público: %s", chave)
			}
		}
	}
	for _, proibido := range []string{"custo", "estoque", "atual", "minimo", "maximo", "margem", "lucro", "saldo"} {
		if strings.Contains(strings.ToLower(string(r.Body)), `"`+proibido) {
			t.Fatalf("o JSON público não pode ter %q: %s", proibido, r.Body)
		}
	}
	if r.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("o catálogo público não pode ficar em cache: %q", r.Header.Get("Cache-Control"))
	}

	// sem tabela e sem filtro de saldo: preço padrão e o zerado aparece como indisponível
	k2 := x.criar(t, c, map[string]any{"filtros": map[string]any{}})
	_, cat = pub(k2["token"].(string))
	if a := itemDo(cat, "Arroz 5 kg"); a == nil || a["preco"] != "15.60" || a["disponivel"] != true {
		t.Fatalf("arroz na tabela padrão: %v", a)
	}
	if f := itemDo(cat, "Farinha esgotada"); f == nil || f["disponivel"] != false {
		t.Fatalf("produto zerado deveria aparecer como indisponível: %v", f)
	}
	if cat["contato"] != nil {
		t.Fatalf("sem «com meu contato» não há contato: %v", cat["contato"])
	}

	// regra de preço (OE-24) entra no catálogo da tabela
	// (o catálogo de um link fica 60 s em cache: um link novo, da mesma tabela, enxerga a regra criada agora)
	x.regra(t, c, map[string]any{"escopo": "geral", "valor": "12,00"})
	kRegra := x.criar(t, c, map[string]any{"nome": "Atacado com regra", "filtros": map[string]any{"tabela_id": x.atacado, "so_com_saldo": true}})
	_, cat = pub(kRegra["token"].(string))
	if a := itemDo(cat, "Arroz 5 kg"); a == nil || a["preco"] != "12.00" {
		t.Fatalf("regra geral da tabela: %v", a)
	}
	// a tabela Atacado é de uso «por regras»: um link novo, sem tabela, também enxerga a regra geral (como o pedido)
	k2b := x.criar(t, c, map[string]any{"filtros": map[string]any{}})
	_, cat = pub(k2b["token"].(string))
	if a := itemDo(cat, "Arroz 5 kg"); a == nil || a["preco"] != "12.00" {
		t.Fatalf("sem tabela, com regra «por regras»: %v", a)
	}

	// grupo
	k3 := x.criar(t, c, map[string]any{"filtros": map[string]any{"grupo_id": x.grupo}})
	_, cat = pub(k3["token"].(string))
	if len(cat["itens"].([]any)) != 1 || itemDo(cat, "Feijão 1 kg") == nil {
		t.Fatalf("filtro de grupo: %v", cat["itens"])
	}

	// foto (JPEG) e PDF do link; token errado não lê nada
	rf := anon.do("GET", "/v1/publico/catalogo/"+token+"/foto/"+x.foto+"?w=96", nil)
	expect(t, rf, 200)
	if rf.Header.Get("Cache-Control") != "private, no-cache" || rf.Header.Get("ETag") == "" || rf.Header.Get("X-Robots-Tag") != "noindex, nofollow" || rf.Header.Get("Referrer-Policy") != "no-referrer" {
		t.Fatalf("cabeçalhos da foto: %v", rf.Header)
	}
	if r.Header.Get("X-Robots-Tag") != "noindex, nofollow" || r.Header.Get("Referrer-Policy") != "no-referrer" {
		t.Fatalf("cabeçalhos do catálogo: %v", r.Header)
	}
	// só a PRIMEIRA foto de um produto do catálogo é servida
	r2 := c.upload("/v1/produtos/"+x.arroz+"/fotos", "arroz2.png", fotoPNG(t, 200, 200))
	expect(t, r2, 201)
	expect(t, anon.do("GET", "/v1/publico/catalogo/"+token+"/foto/"+r2.M()["id"].(string), nil), 404)
	// foto de produto fora dos filtros (o zerado, com «só com saldo»; o arroz, num catálogo só do grupo do feijão) não sai
	rz := c.upload("/v1/produtos/"+x.semSaldo+"/fotos", "farinha.png", fotoPNG(t, 200, 200))
	expect(t, rz, 201)
	expect(t, anon.do("GET", "/v1/publico/catalogo/"+token+"/foto/"+rz.M()["id"].(string), nil), 404)
	kg := x.criar(t, c, map[string]any{"filtros": map[string]any{"grupo_id": x.grupo}})
	expect(t, anon.do("GET", "/v1/publico/catalogo/"+kg["token"].(string)+"/foto/"+x.foto, nil), 404)
	kt := x.criar(t, c, map[string]any{"filtros": map[string]any{}})
	expect(t, anon.do("GET", "/v1/publico/catalogo/"+kt["token"].(string)+"/foto/"+rz.M()["id"].(string), nil), 200)
	if rf.Header.Get("Content-Type") != "image/jpeg" || len(rf.Body) < 100 {
		t.Fatalf("foto: %s %d bytes", rf.Header.Get("Content-Type"), len(rf.Body))
	}
	expect(t, anon.do("GET", "/v1/publico/catalogo/"+token+"abc/foto/"+x.foto, nil), 404)
	rp := anon.do("GET", "/v1/publico/catalogo/"+token+"/pdf", nil)
	expect(t, rp, 200)
	if !strings.HasPrefix(string(rp.Body), "%PDF") || rp.Header.Get("Content-Type") != "application/pdf" {
		t.Fatalf("pdf do link: %q", rp.Body[:min(len(rp.Body), 20)])
	}
	rp = c.do("GET", "/v1/catalogos/pdf?tabela_id="+x.atacado+"&so_com_saldo=true&com_contato=true", nil)
	expect(t, rp, 200)
	if !strings.HasPrefix(string(rp.Body), "%PDF") {
		t.Fatalf("pdf da tela: %q", rp.Body[:min(len(rp.Body), 20)])
	}
	expect(t, anon.do("GET", "/v1/catalogos/pdf", nil), 401)
	expect(t, anon.do("POST", "/v1/catalogos", map[string]any{"filtros": map[string]any{}}), 401)
	expect(t, anon.do("GET", "/v1/publico/catalogo/naoexiste-token-1234", nil), 404)
	expect(t, anon.do("GET", "/v1/publico/catalogo/curto", nil), 422)

	// gerar e revogar exigem editar produtos; o PDF logado e a lista pedem só ver
	vendedor, lojaVendedor := usuarioNoGrupo(t, h, c, "Vendedor catálogo", []string{"itens.produtos.ver"})
	expect(t, vendedor.do("POST", "/v1/catalogos", map[string]any{"filtros": map[string]any{}}), 403)
	expect(t, vendedor.do("POST", "/v1/catalogos/"+k["id"].(string)+"/revogar", nil), 403)
	expect(t, vendedor.do("GET", "/v1/catalogos", nil), 200)
	// quem só enxerga algumas lojas escolhe a loja do catálogo (L5): o saldo não soma lojas de outros
	expect(t, vendedor.do("GET", "/v1/catalogos/pdf", nil), 422)
	expect(t, vendedor.do("GET", "/v1/catalogos/pdf?loja_id="+lojaVendedor, nil), 200)

	// validações
	expect(t, c.do("POST", "/v1/catalogos", map[string]any{"filtros": map[string]any{"tabela_id": "00000000-0000-0000-0000-000000000001"}}), 422)
	expect(t, c.do("POST", "/v1/catalogos", map[string]any{"filtros": map[string]any{}, "validade_dias": 400}), 422)
}

func TestCatalogoPublicoRevogadoEExpirado(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Catalogo Revoga")
	x := montarCatalogo(t, c)
	anon := h.anon()
	revoga := x.criar(t, c, map[string]any{"filtros": map[string]any{}})
	expira := x.criar(t, c, map[string]any{"filtros": map[string]any{}, "validade_dias": 1})
	for _, k := range []map[string]any{revoga, expira} {
		expect(t, anon.do("GET", "/v1/publico/catalogo/"+k["token"].(string), nil), 200)
	}

	// revogar: tudo do link passa a 404, inclusive foto e PDF; revogar de novo é inofensivo
	tr := revoga["token"].(string)
	rr := c.do("POST", "/v1/catalogos/"+revoga["id"].(string)+"/revogar", nil)
	expect(t, rr, 200)
	if rr.M()["status"] != "revogado" || rr.M()["revogado_em"] == nil {
		t.Fatalf("revogado: %v", rr.M())
	}
	expect(t, c.do("POST", "/v1/catalogos/"+revoga["id"].(string)+"/revogar", nil), 200)
	for _, caminho := range []string{"", "/pdf", "/foto/" + x.foto} {
		expect(t, anon.do("GET", "/v1/publico/catalogo/"+tr+caminho, nil), 404)
	}

	// expirar: o link morre sozinho
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE catalogos_publicos SET valido_ate = now() - interval '1 minute' WHERE id = $1`, expira["id"]); err != nil {
		t.Fatal(err)
	}
	te := expira["token"].(string)
	for _, caminho := range []string{"", "/pdf", "/foto/" + x.foto} {
		expect(t, anon.do("GET", "/v1/publico/catalogo/"+te+caminho, nil), 404)
	}

	// a lista mostra o estado; só o hash do token fica guardado
	var lista []map[string]any
	c.do("GET", "/v1/catalogos", nil).JSON(&lista)
	estados := map[string]string{}
	for _, l := range lista {
		estados[l["id"].(string)] = l["status"].(string)
		if _, tem := l["token"]; tem {
			t.Fatalf("a lista não pode devolver o token: %v", l)
		}
	}
	if estados[revoga["id"].(string)] != "revogado" || estados[expira["id"].(string)] != "expirado" {
		t.Fatalf("estados: %v", estados)
	}
	var guardado string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT token_hash FROM catalogos_publicos WHERE id = $1`, revoga["id"]).Scan(&guardado); err != nil || guardado == tr || len(guardado) != 64 {
		t.Fatalf("o token não pode ficar em claro: %q %v", guardado, err)
	}
}

func TestIsolamentoCatalogos(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Catalogo Isola A")
	b, _ := h.empresa("Catalogo Isola B")
	x := montarCatalogo(t, a)
	k := x.criar(t, a, map[string]any{"filtros": map[string]any{"tabela_id": x.atacado}})

	var lista []map[string]any
	b.do("GET", "/v1/catalogos", nil).JSON(&lista)
	if len(lista) != 0 {
		t.Fatalf("a empresa B não vê links da A: %v", lista)
	}
	expect(t, b.do("POST", "/v1/catalogos/"+k["id"].(string)+"/revogar", nil), 404)
	expect(t, b.do("POST", "/v1/catalogos", map[string]any{"filtros": map[string]any{"tabela_id": x.atacado}}), 422)
	// o link da A mostra só os dados da A, mesmo aberto por quem tem login na B
	r := b.do("GET", "/v1/publico/catalogo/"+k["token"].(string), nil)
	expect(t, r, 200)
	if itemDo(r.M(), "Arroz 5 kg") == nil || r.M()["empresa"] != "Catalogo Isola A" {
		t.Fatalf("o link resolve a empresa dona: %v", r.M()["empresa"])
	}

	ctx := context.Background()
	var n int
	if err := h.db.App.QueryRow(ctx, `SELECT count(*) FROM catalogos_publicos`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("RLS: %d linhas sem tenant (%v)", n, err)
	}
	// o nitrous_sys não lê a tabela: só a função devolve (empresa, id)
	if _, err := h.api.Sys.Exec(ctx, `SELECT count(*) FROM catalogos_publicos`); err == nil {
		t.Fatal("nitrous_sys não deveria ler catalogos_publicos")
	}
	// FK composta: o autor do link é da mesma empresa
	var tenantB, userA string
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM tenants WHERE nome = 'Catalogo Isola B'`).Scan(&tenantB)
	h.db.Sys.QueryRow(ctx, `SELECT u.id::text FROM users u JOIN tenants t ON t.id = u.tenant_id WHERE t.nome = 'Catalogo Isola A' LIMIT 1`).Scan(&userA)
	_, err := h.db.Sys.Exec(ctx, `INSERT INTO catalogos_publicos (tenant_id, token_hash, valido_ate, criado_por) VALUES ($1, repeat('a', 64), now() + interval '1 day', $2)`, tenantB, userA)
	if err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta do autor deveria barrar: %v", err)
	}
}

func TestMCPGerarCatalogo(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Catalogo MCP")
	x := montarCatalogo(t, c)
	regrasMCP(t, c, true, map[string]string{"sistema": "pedir"})
	ag, _ := novoAgente(t, h, c, "Agente catálogo")

	res := ag.chama("gerar_catalogo", map[string]any{"tabela_id": x.atacado, "so_com_saldo": true, "validade_dias": 2, "com_contato": true})
	id := pendenteDe(t, res)
	var lista []map[string]any
	c.do("GET", "/v1/catalogos", nil).JSON(&lista)
	if len(lista) != 0 {
		t.Fatalf("o agente não pode gerar o link antes da aprovação: %v", lista)
	}
	expect(t, c.do("POST", "/v1/aprovacoes-mcp/"+id+"/aprovar", map[string]any{}), 200)
	c.do("GET", "/v1/catalogos", nil).JSON(&lista)
	if len(lista) != 1 || lista[0]["status"] != "ativo" || lista[0]["com_contato"] != true {
		t.Fatalf("depois de aprovar: %v", lista)
	}
	var det map[string]any
	c.do("GET", "/v1/aprovacoes-mcp/"+id, nil).JSON(&det)
	var out struct{ URL string }
	raw, _ := json.Marshal(det["resultado"])
	if err := json.Unmarshal(raw, &out); err != nil || !strings.Contains(out.URL, "/catalogo/") {
		t.Fatalf("o resultado deveria trazer o link: %s", raw)
	}
	tok := out.URL[strings.LastIndex(out.URL, "/")+1:]
	expect(t, h.anon().do("GET", "/v1/publico/catalogo/"+tok, nil), 200)
	// com a aprovação obrigatória, o id inválido só aparece ao executar: o pedido vira «falhou» e nenhum link novo nasce
	ruim := pendenteDe(t, ag.chama("gerar_catalogo", map[string]any{"tabela_id": "xxx"}))
	if r := c.do("POST", "/v1/aprovacoes-mcp/"+ruim+"/aprovar", map[string]any{}); r.Status != 200 || r.M()["estado"] != "falhou" || r.M()["erro_execucao"] == "" {
		t.Fatalf("id inválido deveria falhar ao executar: %d %v", r.Status, r.M())
	}
	c.do("GET", "/v1/catalogos", nil).JSON(&lista)
	if len(lista) != 1 {
		t.Fatalf("o pedido que falhou não pode criar link: %v", lista)
	}
}
