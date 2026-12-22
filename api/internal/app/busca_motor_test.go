package app_test

import (
	"context"
	"net/url"
	"strings"
	"testing"
)

// BUSCA-01: o motor de busca (erro de digitação, sem acento, relevância, dígitos) por entidade e a garantia de que
// tudo o que a busca antiga achava continua achado.

type paginaBusca struct {
	Items []map[string]any `json:"items"`
	Total int              `json:"total"`
}

func buscaGet(t *testing.T, c *client, path, q string) []map[string]any {
	t.Helper()
	sep := "?"
	if strings.Contains(path, "?") {
		sep = "&"
	}
	r := c.do("GET", path+sep+"q="+url.QueryEscape(q), nil)
	expect(t, r, 200)
	var p paginaBusca
	if strings.HasPrefix(strings.TrimSpace(string(r.Body)), "[") { // os seletores devolvem a lista direto
		r.JSON(&p.Items)
		return p.Items
	}
	r.JSON(&p)
	return p.Items
}

func buscaNomes(itens []map[string]any, campo string) []string {
	var out []string
	for _, i := range itens {
		out = append(out, i[campo].(string))
	}
	return out
}

func buscaContem(lista []string, nome string) bool {
	for _, n := range lista {
		if n == nome {
			return true
		}
	}
	return false
}

func TestBuscaPessoas(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Busca Pessoas")
	for _, p := range []map[string]any{
		{"tipo_pessoa": "PF", "nome": "João da Silva", "documento": "529.982.247-25", "celular": "(75) 99104-7788"},
		{"tipo_pessoa": "PF", "nome": "Ana Paula Ribeiro", "documento": "123.456.789-09", "celular": "(75) 99104-9960"},
		{"tipo_pessoa": "PF", "nome": "Mariana Costa"},
		{"tipo_pessoa": "PF", "nome": "Adriana Souza"},
		{"tipo_pessoa": "PJ", "nome": "Guaramix Distribuidora", "razao_social": "Guaramix Comercio Ltda", "documento": "04.221.987/0001-25"},
	} {
		expect(t, c.do("POST", "/v1/clientes", p), 201)
	}

	// sem acento e sem caixa: "joao", "JOÃO" e "João" acham o mesmo
	for _, q := range []string{"joao", "JOÃO", "João", "joão silva"} {
		if got := buscaNomes(buscaGet(t, c, "/v1/clientes", q), "nome"); len(got) != 1 || got[0] != "João da Silva" {
			t.Fatalf("q=%q: %v", q, got)
		}
	}
	// erro de digitação: só entra quando a busca exata acha pouco
	for q, quer := range map[string]string{"jao": "João da Silva", "guaramx": "Guaramix Distribuidora", "guaramyx": "Guaramix Distribuidora", "ribeyro": "Ana Paula Ribeiro"} {
		if got := buscaNomes(buscaGet(t, c, "/v1/clientes", q), "nome"); !buscaContem(got, quer) {
			t.Fatalf("q=%q deveria achar %q: %v", q, quer, got)
		}
	}
	// palavra com dígitos não é tolerada (CPF, telefone e código casam por trecho)
	if got := buscaGet(t, c, "/v1/clientes", "5299822472"); len(got) != 1 {
		t.Fatalf("dígitos do CPF: %v", got)
	}
	if got := buscaGet(t, c, "/v1/clientes", "5299822473"); len(got) != 0 {
		t.Fatalf("dígitos errados não podem achar ninguém: %v", got)
	}
	// os últimos 4 dígitos do CPF, do CNPJ e do celular acham a pessoa
	for q, quer := range map[string]string{"4725": "João da Silva", "8909": "Ana Paula Ribeiro", "9960": "Ana Paula Ribeiro", "0125": "Guaramix Distribuidora", "7788": "João da Silva"} {
		if got := buscaNomes(buscaGet(t, c, "/v1/clientes", q), "nome"); len(got) != 1 || got[0] != quer {
			t.Fatalf("últimos dígitos %q: %v", q, got)
		}
	}
	// relevância: sem ordenação pedida, o nome que começa com o texto vem antes do que só contém
	got := buscaNomes(buscaGet(t, c, "/v1/clientes", "ana"), "nome")
	if len(got) != 3 || got[0] != "Ana Paula Ribeiro" {
		t.Fatalf("relevância (prefixo antes do trecho): %v", got)
	}
	// com ordenação pedida, vale a ordenação (nome crescente: Adriana antes)
	got = buscaNomes(buscaGet(t, c, "/v1/clientes?sort=nome", "ana"), "nome")
	if len(got) != 3 || got[0] != "Adriana Souza" {
		t.Fatalf("ordenação explícita: %v", got)
	}
	// filtro de cidade sem acento
	expect(t, c.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Carla Lima",
		"enderecos": []map[string]any{{"cep": "44001-000", "logradouro": "Rua A", "numero": "1", "bairro": "São José", "cidade": "São Paulo", "uf": "SP"}}}), 201)
	r := c.do("GET", "/v1/clientes?cidade=sao%20paulo&bairro=sao%20jose", nil)
	expect(t, r, 200)
	var p paginaBusca
	r.JSON(&p)
	if len(p.Items) != 1 || p.Items[0]["nome"] != "Carla Lima" {
		t.Fatalf("cidade/bairro sem acento: %s", r.Body)
	}
}

func TestBuscaItens(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Busca Itens")
	b := carregarBase(t, c)
	for _, nome := range []string{"Parafuso Sextavado M8", "Arruela para parafuso", "Porca M8", "Água com gás"} {
		extra := map[string]any{}
		if nome == "Porca M8" {
			extra["codigo_barras"] = "7896000000019"
		}
		expect(t, c.do("POST", "/v1/produtos", produto(b, nome, extra)), 201)
	}
	// erro de digitação
	if got := buscaNomes(buscaGet(t, c, "/v1/produtos", "parafuzo"), "nome"); !buscaContem(got, "Parafuso Sextavado M8") {
		t.Fatalf("parafuzo: %v", got)
	}
	if got := buscaNomes(buscaGet(t, c, "/v1/itens/sugestoes", "parafuzo"), "nome"); !buscaContem(got, "Parafuso Sextavado M8") {
		t.Fatalf("sugestoes parafuzo: %v", got)
	}
	// sem acento
	if got := buscaNomes(buscaGet(t, c, "/v1/produtos", "agua"), "nome"); len(got) != 1 {
		t.Fatalf("agua: %v", got)
	}
	// relevância: o nome que começa com "parafuso" vem antes de "Arruela para parafuso" (que viria antes pela ordem do nome)
	for _, caminho := range []string{"/v1/produtos", "/v1/itens/sugestoes"} {
		got := buscaNomes(buscaGet(t, c, caminho, "parafuso"), "nome")
		if len(got) != 2 || got[0] != "Parafuso Sextavado M8" {
			t.Fatalf("%s relevância: %v", caminho, got)
		}
	}
	// ordenação explícita vale
	if got := buscaNomes(buscaGet(t, c, "/v1/produtos?sort=nome", "parafuso"), "nome"); len(got) != 2 || got[0] != "Arruela para parafuso" {
		t.Fatalf("ordenação explícita: %v", got)
	}
	// código de barras exato primeiro
	if got := buscaNomes(buscaGet(t, c, "/v1/itens/sugestoes", "7896000000019"), "nome"); len(got) < 1 || got[0] != "Porca M8" {
		t.Fatalf("código de barras: %v", got)
	}
}

func TestBuscaListasDeDocumentosECadastros(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Busca Docs")
	x := montarVendas(t, c) // cliente "Mercado Serra"
	r := c.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Guaramix Lanches"})
	expect(t, r, 201)
	outro := r.M()["id"].(string)
	for _, cli := range []string{x.cliente, outro} {
		expect(t, c.do("POST", "/v1/orcamentos", map[string]any{"cliente_id": cli, "data": "2026-11-08", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}}}), 201)
	}
	if got := buscaNomes(buscaGet(t, c, "/v1/orcamentos", "guaramx"), "cliente_nome"); len(got) != 1 || got[0] != "Guaramix Lanches" {
		t.Fatalf("orçamentos, erro de digitação: %v", got)
	}
	if got := buscaGet(t, c, "/v1/orcamentos", "mercado serra"); len(got) != 1 {
		t.Fatalf("orçamentos, busca exata: %v", got)
	}

	// financeiro: sem acento e erro de digitação
	b := montarFin(t, c)
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar", b.pagar(map[string]any{"descricao": "Manutenção do ônibus"})), 201)
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar", b.pagar(map[string]any{"descricao": "Aluguel"})), 201)
	for _, q := range []string{"manutencao", "MANUTENÇÃO", "manutensao", "onibus"} {
		if got := buscaNomes(buscaGet(t, c, "/v1/financeiro/contas-a-pagar", q), "descricao"); len(got) != 1 || got[0] != "Manutenção do ônibus" {
			t.Fatalf("financeiro q=%q: %v", q, got)
		}
	}
	if got := buscaGet(t, c, "/v1/financeiro/contas-a-pagar?descricao=manutencao", ""); len(got) != 1 {
		t.Fatalf("filtro de descrição sem acento: %v", got)
	}

	// funcionários e tipos auxiliares
	var me map[string]any
	c.do("GET", "/v1/auth/me", nil).JSON(&me)
	loja := me["loja_atual"].(map[string]any)["id"].(string)
	expect(t, c.do("POST", "/v1/funcionarios", map[string]any{"nome": "Conceição Almeida", "email": "conceicao@nitrous.test", "lojas": []string{loja}, "acesso": map[string]any{"permitir": false}}), 201)
	for _, q := range []string{"conceicao", "conceisao", "CONCEIÇÃO"} {
		if got := buscaNomes(buscaGet(t, c, "/v1/funcionarios", q), "nome"); len(got) != 1 {
			t.Fatalf("funcionários q=%q: %v", q, got)
		}
	}
	expect(t, c.do("POST", "/v1/tipos-contato", map[string]any{"nome": "Responsável financeiro"}), 201)
	var tipos []map[string]any
	c.do("GET", "/v1/tipos-contato?q=responsavel", nil).JSON(&tipos)
	if len(tipos) != 1 {
		t.Fatalf("tipos de contato sem acento: %v", tipos)
	}
	expect(t, c.do("POST", "/v1/grupos-produtos", map[string]any{"nome": "Bebidas geladas"}), 201)
	tipos = nil
	c.do("GET", "/v1/grupos-produtos?q=bebidas%20geladas", nil).JSON(&tipos)
	if len(tipos) != 1 {
		t.Fatalf("grupos: %v", tipos)
	}
	tipos = nil
	c.do("GET", "/v1/grupos-produtos?q=bebidas%20geldas", nil).JSON(&tipos)
	if len(tipos) != 1 {
		t.Fatalf("grupos, erro de digitação: %v", tipos)
	}
}

// Regressão: tudo o que a busca antiga (cada palavra como trecho de `busca`, todas obrigatórias) achava continua sendo achado.
func TestBuscaNaoPerdeResultadoAntigo(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Busca Regressao")
	b := carregarBase(t, c)
	for i, nome := range []string{"Arroz Tio João", "Arroz Branco 5kg", "Feijão Carioca", "Açúcar Cristal", "Açaí Polpa", "Água Mineral", "Maria José", "José Maria", "Ana", "Mariana"} {
		expect(t, c.do("POST", "/v1/produtos", produto(b, nome, nil)), 201)
		expect(t, c.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": nome + " Cliente", "email": "p" + string(rune('a'+i)) + "@nitrous.test"}), 201)
	}
	ctx := context.Background()
	for _, tabela := range []string{"pessoas", "itens"} {
		extra := " AND papel = 'cliente'"
		if tabela == "itens" {
			extra = " AND pai_id IS NULL"
		}
		for _, q := range []string{"arroz", "ar", "jo", "maria", "jose maria", "ana", "a", "cliente", "cristal", "mineral", "ac", "feijao carioca", "zzz"} {
			var cond []string
			var args []any
			for i, w := range strings.Fields(q) {
				cond = append(cond, "busca LIKE $"+string(rune('1'+i)))
				args = append(args, "%"+w+"%")
			}
			rows, err := h.db.Sys.Query(ctx, "SELECT id::text FROM "+tabela+" WHERE deleted_at IS NULL"+extra+" AND "+strings.Join(cond, " AND "), args...)
			if err != nil {
				t.Fatal(err)
			}
			antigos := map[string]bool{}
			for rows.Next() {
				var id string
				_ = rows.Scan(&id)
				antigos[id] = true
			}
			rows.Close()
			caminho := "/v1/clientes"
			if tabela == "itens" {
				caminho = "/v1/produtos"
			}
			got := map[string]bool{}
			for _, it := range buscaGet(t, c, caminho+"?per_page=100", q) {
				got[it["id"].(string)] = true
			}
			for id := range antigos {
				if !got[id] {
					t.Fatalf("%s q=%q: o resultado antigo %s sumiu", tabela, q, id)
				}
			}
		}
	}
}

// Superconjunto: acentos que app_norm tira e br.Normalize não (ë ì ï ò ù û) não podem esconder o registro.
func TestBuscaAcentosRarosEmColunasAppNorm(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Busca Acentos Raros")
	for _, n := range []string{"Pò", "Zoë", "Pequeno Lùcio"} {
		expect(t, c.do("POST", "/v1/grupos-produtos", map[string]any{"nome": n}), 201)
	}
	for q, quer := range map[string]string{"pò": "Pò", "po": "Pò", "zoë": "Zoë", "zoe": "Zoë", "ZOË": "Zoë", "lucio": "Pequeno Lùcio", "lùcio": "Pequeno Lùcio"} {
		if got := buscaNomes(buscaGet(t, c, "/v1/grupos-produtos", q), "nome"); !buscaContem(got, quer) {
			t.Fatalf("q=%q deveria achar %q: %v", q, quer, got)
		}
	}
}
