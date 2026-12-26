package app_test

import (
	"context"
	"math/rand/v2"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/busca"
)

// motor-63: som parecido no motor de busca, e as listas que passaram do ILIKE ao motor.

// A forma falada é calculada no Go (palavra digitada) e no banco (texto guardado): têm que ser a mesma função.
func TestSomIgualNoBancoENoGo(t *testing.T) {
	h := setup(t)
	textos := []string{"", " ", "Ypê", "Coca-Cola 2L", "Shampoo Anticaspa", "Açúcar", "Walter W. Junior", "Wwww", "Phelipe  Thiago", "Chocolate chhh nhnh lhlh",
		"Queijo quiche QQQUEEE", "cccck ce ci ca", "ssssç zzzs", "OOOOH hooo", "Caminhão nº 1000 mm (100%) _x_", "a\tb\r\nc", `'; DROP TABLE itens; --`, `a\b"c?d`,
		"ÁÀÂÃÄÉÈÊËÍÌÎÏÓÒÔÕÖÚÙÛÜÇÑáàâãäéèêëíìîïóòôõöúùûüçñ", "MEI 123.456.789-09", "Sítio São João d’Água"}
	alfabeto := []rune(`aabcdeeghiiklmnnoopqrrsstuuvwxyzçãéíóúêàñüPHKWYQC    '’-_./\%$#@!?"|,;:()[]{}+*&<>=^~019`)
	sorte := rand.New(rand.NewPCG(63, 1))
	for range 4000 {
		r := make([]rune, sorte.IntN(24))
		for i := range r {
			r[i] = alfabeto[sorte.IntN(len(alfabeto))]
		}
		textos = append(textos, string(r))
	}
	rows, err := h.db.Sys.Query(context.Background(), `SELECT app_som(x.t) FROM unnest($1::text[]) WITH ORDINALITY x(t, n) ORDER BY x.n`, textos)
	if err != nil {
		t.Fatal(err)
	}
	banco, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	erros := 0
	for i, s := range textos {
		if got := busca.Som(s); got != banco[i] {
			t.Errorf("Som(%q): Go %q, banco %q", s, got, banco[i])
			if erros++; erros == 10 {
				t.Fatal("parando nas 10 primeiras")
			}
		}
	}
}

// Os pares que têm que casar pelo som e os que não podem (a condição é a mesma que as listas usam).
func TestSomParesQueCasamENaoCasam(t *testing.T) {
	h := setup(t)
	soa := func(texto, consulta string) bool {
		termos := busca.Termos(consulta)
		if len(termos) != 1 {
			t.Fatalf("consulta de uma palavra: %q", consulta)
		}
		cond, args := busca.Falada("app_som($1)", termos[0], []any{texto})
		if cond == "" {
			return false
		}
		var ok bool
		if err := h.db.Sys.QueryRow(context.Background(), "SELECT "+cond, args...).Scan(&ok); err != nil {
			t.Fatal(err)
		}
		return ok
	}
	for _, p := range [][2]string{
		{"Ypê Amaciante", "ipe"}, {"Ypê", "hipe"}, {"Refrigerante Coca-Cola 2L", "cocacola"}, {"Coca Cola", "coka"}, {"Shampoo Anticaspa", "xampu"},
		{"Açúcar Cristal", "assucar"}, {"Açúcar Cristal", "asucar"}, {"Açaí", "assai"}, {"Kibe Congelado", "quibe"}, {"Walita", "valita"}, {"Wesley", "uesley"},
		{"Phelipe", "felipe"}, {"Thiago", "tiago"}, {"Luiz", "luis"}, {"Hellen", "elen"}, {"Macarrão", "macarao"}, {"Yakult", "iakult"},
		{"Cerveja", "serveja"}, {"Chocolate", "chocolatte"}, {"Queijo", "keijo"}, {"Rhodes", "rodes"},
	} {
		if !soa(p[0], p[1]) {
			t.Errorf("%q deveria soar como %q", p[1], p[0])
		}
	}
	for _, p := range [][2]string{
		{"Chave Inglesa", "cave"}, {"Banho", "bano"}, {"Filha", "fila"}, {"Galho", "galo"}, {"Ralho", "ralo"}, {"Galinha", "galina"}, {"Bola", "cola"},
		{"Gel", "gil"}, {"Chuva", "cuva"}, {"Prato", "pato"}, {"Mala", "mola"}, {"Tomate", "tomada"},
		{"Tripé", "ipe"},     // só no começo da palavra
		{"Ipiranga", "ipe"},  // começo diferente
		{"Pneu 1000", "100"}, // número não tem som
		{"Coca Cola", "50%"}, // curinga não tem som
		{"Obá", "ob"},        // curta demais
		{"Sol e Mar", "solemio"},
	} {
		if soa(p[0], p[1]) {
			t.Errorf("%q não pode soar como %q", p[1], p[0])
		}
	}
}

func TestBuscaSomNasListas(t *testing.T) {
	h := setup(t)
	c, email := h.empresa("Busca Som")
	b := carregarBase(t, c)
	ids := map[string]string{}
	for _, nome := range []string{"Ipê Roxo Madeira", "Pipeta de Vidro", "Tinta Ypê", "Shampoo Anticaspa", "Refrigerante Coca-Cola 2L", "Açúcar Cristal 1kg",
		"Kibe Congelado", "Pano 100% Algodão", "Chave Inglesa"} {
		r := c.do("POST", "/v1/produtos", produto(b, nome, nil))
		expect(t, r, 201)
		ids[nome] = r.M()["id"].(string)
	}
	nomes := func(rota, q string) []string {
		t.Helper()
		return buscaNomes(buscaGet(t, c, rota, q), "nome")
	}

	// o som fica sempre abaixo de quem tem o texto: começo, trecho e só depois quem soa parecido
	if got := nomes("/v1/produtos", "ipe"); len(got) < 3 || !slices.Equal(got[:3], []string{"Ipê Roxo Madeira", "Pipeta de Vidro", "Tinta Ypê"}) {
		t.Fatalf("relevância com som: %v", got)
	}
	for q, quer := range map[string]string{"hipe": "Tinta Ypê", "cocacola": "Refrigerante Coca-Cola 2L", "xampu": "Shampoo Anticaspa",
		"assucar": "Açúcar Cristal 1kg", "quibe congelado": "Kibe Congelado", "refrigerante koka": "Refrigerante Coca-Cola 2L"} {
		if got := nomes("/v1/produtos", q); !buscaContem(got, quer) {
			t.Errorf("produtos q=%q deveria achar %q: %v", q, quer, got)
		}
		if got := nomes("/v1/itens/sugestoes", q); !buscaContem(got, quer) {
			t.Errorf("sugestões q=%q deveria achar %q: %v", q, quer, got)
		}
	}
	if got := nomes("/v1/produtos", "cave"); buscaContem(got, "Pipeta de Vidro") {
		t.Errorf("ruído: %v", got)
	}

	// curingas são literais, e texto esquisito não quebra nem devolve a lista inteira
	for q, quer := range map[string]int{"%": 1, "100%": 1, "_": 0, "'; DROP TABLE itens; --": 0, strings.Repeat("a", 200): 0, `\`: 0} {
		if got := nomes("/v1/produtos", q); len(got) != quer {
			t.Errorf("q=%q: quer %d, veio %v", q, quer, got)
		}
		expect(t, c.do("GET", "/v1/itens/sugestoes?q="+url.QueryEscape(q), nil), 200)
	}
	if got := nomes("/v1/produtos", "a"); len(got) == 0 {
		t.Error("uma letra continua buscando por trecho")
	}

	// cadastro de cliente: o som entra mesmo quando o texto já achou bastante, depois dele
	for _, n := range []string{"Felipe Alves", "Felipe Braga", "Felipe Costa", "Felipe Dias", "Felipe Elias", "Phelipe Souza", "Thiago Prado"} {
		expect(t, c.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": n}), 201)
	}
	if got := nomes("/v1/clientes", "felipe"); len(got) != 6 || got[5] != "Phelipe Souza" {
		t.Errorf("clientes q=felipe: %v", got)
	}
	if got := nomes("/v1/clientes", "tiago"); !buscaContem(got, "Thiago Prado") {
		t.Errorf("clientes q=tiago: %v", got)
	}

	// o gatilho acompanha a troca de nome
	tenant := tenantDe(t, h, email)
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE itens SET nome = 'Tinta Suvinil', busca = 'tinta suvinil' WHERE id = $1 AND tenant_id = $2`, ids["Tinta Ypê"], tenant); err != nil {
		t.Fatal(err)
	}
	if got := nomes("/v1/produtos", "hipe"); buscaContem(got, "Tinta Suvinil") {
		t.Errorf("o som ficou com o nome antigo: %v", got)
	}
}

func TestIsolamentoBuscaSom(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	a, emailA := h.empresa("Som A")
	bc, emailB := h.empresa("Som B")
	ba := carregarBase(t, a)
	r := a.do("POST", "/v1/produtos", produto(ba, "Amaciante Ypê", nil))
	expect(t, r, 201)
	itemA := r.M()["id"].(string)
	r = a.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Phelipe da Empresa A"})
	expect(t, r, 201)
	tenantA, tenantB := tenantDe(t, h, emailA), tenantDe(t, h, emailB)

	for rota, q := range map[string]string{"/v1/produtos": "hipe", "/v1/clientes": "felipe"} {
		if got := buscaGet(t, a, rota, q); len(got) != 1 {
			t.Fatalf("A não achou o próprio em %s: %v", rota, got)
		}
		if got := buscaGet(t, bc, rota, q); len(got) != 0 {
			t.Fatalf("B achou o da A em %s: %v", rota, got)
		}
	}
	for _, tabela := range []string{"itens_som", "pessoas_som"} {
		txEmpresa(t, h, tenantB, false, func(ctx context.Context, tx pgx.Tx) error {
			var outras int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM `+tabela+` WHERE tenant_id <> app_tenant()`).Scan(&outras); err != nil {
				return err
			}
			if outras != 0 {
				t.Fatalf("a empresa B enxerga %d linha(s) de %s de outra", outras, tabela)
			}
			return nil
		})
		var n int
		if err := h.db.App.QueryRow(ctx, `SELECT count(*) FROM `+tabela).Scan(&n); err != nil || n != 0 {
			t.Fatalf("RLS: sem empresa viu %d linhas de %s (%v)", n, tabela, err)
		}
		if err := h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM `+tabela+` WHERE tenant_id = $1`, tenantA).Scan(&n); err != nil || n == 0 {
			t.Fatalf("%s da A não foi preenchida: %d (%v)", tabela, n, err)
		}
	}
	// FK composta: nem direto no banco uma linha da B aponta para o item da A
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO itens_som (tenant_id, item_id, som) VALUES ($1, $2, 'x')`, tenantB, itemA); err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("esperava a recusa da FK composta: %v", err)
	}
}

// As listas que comparavam texto cru com ILIKE: a consulta com palavras soltas roda em todas (a rodada tolerante inclusive).
func TestBuscaListasQuePassaramAoMotor(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Busca Listas")
	for _, rota := range []string{
		"/v1/canais/anuncios?busca=", "/v1/canais/pedidos?busca=", "/v1/canais/pedidos/etiquetas?busca=", "/v1/canais/mensagens?busca=",
		"/v1/canais/perguntas?busca=", "/v1/canais/repasses?busca=", "/v1/canais/repasses/resumo?busca=", "/v1/financeiro/boletos/elegiveis?q=",
		"/v1/fiscal/intermediadores?q=", "/v1/fiscal/mdfe?q=", "/v1/aprovacoes-mcp?q=", "/v1/precos-concorrentes/itens?busca=",
		"/v1/precos-concorrentes/sem-ligacao?busca=",
	} {
		for _, q := range []string{"ze mercado", "xampu 12%_", "%", "'; --", strings.Repeat("a", 100)} {
			if r := c.do("GET", rota+url.QueryEscape(q), nil); r.Status != 200 {
				t.Errorf("GET %s%q: %d %s", rota, q, r.Status, r.Body)
			}
		}
	}

	// intermediadores: sem acento, palavras em qualquer ordem, erro de digitação e o pedaço do CNPJ
	expect(t, c.do("POST", "/v1/fiscal/intermediadores", map[string]any{"nome": "Mercado Livre São Paulo", "cnpj": cnpjIntermediador, "id_cad_int_tran": "VEND-77", "canal": "mercado_livre"}), 201)
	for _, q := range []string{"sao mercado", "mercdo", "VEND-77", cnpjIntermediador[:8]} {
		if got := buscaGet(t, c, "/v1/fiscal/intermediadores", q); len(got) != 1 {
			t.Errorf("intermediadores q=%q: %v", q, got)
		}
	}
	if got := buscaGet(t, c, "/v1/fiscal/intermediadores", "shopee"); len(got) != 0 {
		t.Errorf("intermediadores q=shopee: %v", got)
	}

	// boletos elegíveis: sem acento, palavras em qualquer ordem e erro de digitação (som só onde a forma falada é guardada)
	fin := montarFin(t, c)
	expect(t, c.do("PUT", "/v1/financeiro/formas-pagamento/"+fin.boleto, map[string]any{"nome": "Boleto Teste", "tipo": "boleto", "conta_bancaria_id": fin.conta, "emite_boleto": true}), 200)
	r := c.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Phelipe Araújo"})
	expect(t, r, 201)
	novoLanc(t, c, "receber", fin.receber(map[string]any{"descricao": "Mensalidade de março", "pessoa_id": r.M()["id"]}))
	for _, q := range []string{"araujo phelipe", "mensalidade marco", "mensalidde"} {
		if got := buscaGet(t, c, "/v1/financeiro/boletos/elegiveis", q); len(got) != 1 {
			t.Errorf("elegíveis q=%q: %v", q, got)
		}
	}
}
