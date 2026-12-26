package app_test

import (
	"context"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/numeracao"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/migrations"
)

// ROB-136: CNPJ alfanumérico na numeração por CNPJ, no relatório financeiro e na busca do console. Os CNPJs A e B abaixo
// têm os mesmos dígitos e letras diferentes.
const (
	cnpjLetrasA = "12.ABC.345/01DE-35"
	cnpjLetrasB = "12XYZ34501WV35"
)

func cnpjDaLojaDeTeste(t *testing.T, h *harness, loja uuid.UUID, cnpj string) {
	t.Helper()
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE lojas SET cnpj = $2 WHERE id = $1`, loja, cnpj); err != nil {
		t.Fatal(err)
	}
}

func TestNumeracaoCnpjComLetrasTemSequenciaPropria(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "Numeracao Letras")
	const emp = "Numeracao Letras"
	a, b := uuid.MustParse(x.lojaA), uuid.MustParse(x.lojaB)
	r := x.admin.do("POST", "/v1/lojas", map[string]any{"nome": "Filial C"})
	expect(t, r, 201)
	c := uuid.MustParse(r.M()["id"].(string))
	cnpjDaLojaDeTeste(t, h, a, cnpjLetrasA)
	cnpjDaLojaDeTeste(t, h, b, cnpjLetrasB)
	cnpjDaLojaDeTeste(t, h, c, "12abc34501de35") // o mesmo CNPJ da A, sem máscara e em minúsculas
	expect(t, x.admin.do("PUT", "/v1/config/numeracoes/modo", map[string]any{"modo": "cnpj"}), 200)

	got := []int64{reservar(t, h, emp, a, numeracao.Venda), reservar(t, h, emp, b, numeracao.Venda), reservar(t, h, emp, c, numeracao.Venda)}
	if got[0] != 1 || got[1] != 1 || got[2] != 2 {
		t.Fatalf("A e C dividem, B fica na dela: %v", got)
	}
	if v := contadorDe(t, h, emp, "venda:cnpj:12ABC34501DE35"); v != 2 {
		t.Fatalf("chave com letras: %d", v)
	}
	// trocar só as letras é trocar de CNPJ: B (numerada) não entra no grupo de outras lojas
	err := validarCNPJ(t, h, emp, b, cnpjLetrasA)
	if ae, ok := apperr.As(err); !ok || ae.Fields["cnpj"] == "" {
		t.Fatalf("entrar no grupo da A deveria ser recusado: %v", err)
	}
	// sozinha na origem e no destino, leva o contador para a chave nova
	if err := validarCNPJ(t, h, emp, b, "12QQQ34501QQ35"); err != nil {
		t.Fatalf("loja sozinha: %v", err)
	}
	if v := contadorDe(t, h, emp, "venda:cnpj:12QQQ34501QQ35"); v != 1 {
		t.Fatalf("contador levado: %d", v)
	}
}

// A migration 1471 copia o contador da chave só de dígitos para a chave com letras: o próximo número não repete, contador nenhum
// recua, CNPJ numérico não é tocado, uma empresa não recebe o contador da outra e rodar de novo não muda nada.
func TestNumeracaoMigracaoCnpjComLetrasNaoRepete(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	x := novoCenarioLojas(t, h, "Numeracao Mig Letras")
	y := novoCenarioLojas(t, h, "Numeracao Mig Numeros")
	const emp, outra = "Numeracao Mig Letras", "Numeracao Mig Numeros"
	a, b := uuid.MustParse(x.lojaA), uuid.MustParse(x.lojaB)
	cnpjDaLojaDeTeste(t, h, a, cnpjLetrasA)
	cnpjDaLojaDeTeste(t, h, b, cnpjLetrasB)
	for _, c := range []*client{x.admin, y.admin} {
		expect(t, c.do("PUT", "/v1/config/numeracoes/modo", map[string]any{"modo": "cnpj"}), 200)
	}
	semear := func(loja, chave string, valor int) {
		if _, err := h.db.Sys.Exec(ctx, `INSERT INTO contadores (tenant_id, entidade, valor) SELECT tenant_id, $2::text, $3::bigint FROM lojas WHERE id = $1`, loja, chave, valor); err != nil {
			t.Fatal(err)
		}
	}
	// como o sistema gravava antes: só os dígitos (as duas lojas de letras dividiam a chave)
	semear(x.lojaA, "venda:cnpj:123450135", 7)
	semear(x.lojaA, "compra:cnpj:123450135", 3)
	semear(x.lojaA, "compra:cnpj:12ABC34501DE35", 10) // a chave nova já adiantada não recua
	semear(y.lojaB, "venda:cnpj:11222333000181", 5)
	semear(y.lojaB, "venda:cnpj:123450135", 99) // sem loja de letras nesta empresa: fica como está

	sql, err := migrations.FS.ReadFile("1471_numeracao_cnpj_letras.sql")
	if err != nil {
		t.Fatal(err)
	}
	carga, _, ok := strings.Cut(string(sql), "-- +goose Down")
	if !ok {
		t.Fatal("seção Down não encontrada")
	}
	foto := func() (s string) {
		if err := h.db.Sys.QueryRow(ctx, `SELECT string_agg(t.nome || ' ' || c.entidade || '=' || c.valor, E'\n' ORDER BY t.nome, c.entidade)
			FROM contadores c JOIN tenants t ON t.id = c.tenant_id WHERE t.nome IN ($1, $2) AND c.entidade LIKE '%:cnpj:%'`, emp, outra).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	var numericoAntes, numericoDepois string
	const linhaNumerica = `SELECT c::text FROM contadores c JOIN tenants t ON t.id = c.tenant_id WHERE t.nome = $1 AND c.entidade = 'venda:cnpj:11222333000181'`
	if err := h.db.Sys.QueryRow(ctx, linhaNumerica, outra).Scan(&numericoAntes); err != nil {
		t.Fatal(err)
	}
	esperado := strings.Join([]string{
		emp + " compra:cnpj:123450135=3",
		emp + " compra:cnpj:12ABC34501DE35=10",
		emp + " compra:cnpj:12XYZ34501WV35=3",
		emp + " venda:cnpj:123450135=7",
		emp + " venda:cnpj:12ABC34501DE35=7",
		emp + " venda:cnpj:12XYZ34501WV35=7",
		outra + " venda:cnpj:11222333000181=5",
		outra + " venda:cnpj:123450135=99",
	}, "\n")
	for vez := 1; vez <= 2; vez++ {
		if _, err := h.db.Sys.Exec(ctx, carga); err != nil {
			t.Fatalf("migration (vez %d): %v", vez, err)
		}
		// a ordem das linhas depende do collation do banco: compara os conjuntos
		mesmasLinhas(t, foto(), esperado)
	}
	if err := h.db.Sys.QueryRow(ctx, linhaNumerica, outra).Scan(&numericoDepois); err != nil || numericoDepois != numericoAntes {
		t.Fatalf("CNPJ numérico foi tocado: %q → %q (%v)", numericoAntes, numericoDepois, err)
	}
	if va, vb := reservar(t, h, emp, a, numeracao.Venda), reservar(t, h, emp, b, numeracao.Venda); va != 8 || vb != 8 {
		t.Fatalf("próximo número depois da migration: %d %d", va, vb)
	}
	var n int
	err = numTx(t, h, outra, uuid.MustParse(y.lojaB), func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT count(*) FROM contadores WHERE entidade ~ ':cnpj:.*[A-Z]'`).Scan(&n)
	})
	if err != nil || n != 0 {
		t.Fatalf("a outra empresa enxerga %d contadores com letras (%v)", n, err)
	}
}

func mesmasLinhas(t *testing.T, got, want string) {
	t.Helper()
	g, w := strings.Split(got, "\n"), strings.Split(want, "\n")
	slices.Sort(g)
	slices.Sort(w)
	if !slices.Equal(g, w) {
		t.Fatalf("contadores:\n%s\nesperado:\n%s", strings.Join(g, "\n"), strings.Join(w, "\n"))
	}
}

func TestRelatorioFinanceiroColunaCnpjComLetras(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Rel Cnpj Letras")
	b := montarFin(t, c)
	conta := func(descricao string, cliente map[string]any) {
		r := c.do("POST", "/v1/clientes", cliente)
		expect(t, r, 201)
		expect(t, c.do("POST", "/v1/financeiro/contas-a-receber", b.receber(map[string]any{"descricao": descricao, "pessoa_id": r.M()["id"]})), 201)
	}
	conta("Com letras", map[string]any{"tipo_pessoa": "PJ", "nome": "Empresa Letras", "documento": cnpjLetrasA})
	conta("Estrangeiro", map[string]any{"tipo_pessoa": "EX", "nome": "John Smith", "documento": "PASSPORT123456X"})
	// estrangeiro com 11 números continua onde sempre apareceu, na coluna CPF, mesmo com letras no documento
	conta("Estrangeiro 11", map[string]any{"tipo_pessoa": "EX", "nome": "Jane Doe", "documento": "AB 123.456.789-01"})

	linhas := gerarRel(t, c, "/v1/relatorios/contas-a-receber?de=2000-01-01&ate=2100-01-01").mapas()
	if len(linhas) != 3 {
		t.Fatalf("linhas: %+v", linhas)
	}
	for _, l := range linhas {
		var cpf, cnpj string
		switch l["descricao"] {
		case "Com letras":
			cnpj = br.Doc(cnpjLetrasA)
		case "Estrangeiro 11":
			cpf = "AB12345678901"
		}
		if br.Doc(l["cpf"]) != cpf || br.Doc(l["cnpj"]) != cnpj {
			t.Fatalf("colunas CPF e CNPJ: %+v", l)
		}
	}
}

func TestPlataformaBuscaEmpresaPorCnpjComLetras(t *testing.T) {
	h := setupConsole(t)
	dono := donoComDuasEtapas(t, h)
	for nome, cnpj := range map[string]string{"Alfa Letras Console": cnpjLetrasA, "Beta Letras Console": cnpjLetrasB} {
		h.empresa(nome)
		if _, err := h.db.Sys.Exec(context.Background(), `UPDATE lojas SET cnpj = $2 WHERE tenant_id = (SELECT id FROM tenants WHERE nome = $1)`, nome, cnpj); err != nil {
			t.Fatal(err)
		}
	}
	for q, achadas := range map[string]int{
		url.QueryEscape(cnpjLetrasA): 1,
		"12abc345":                   1,
		cnpjLetrasB:                  1,
		"34501":                      2, // só números continuam achando pelo trecho
	} {
		var f struct{ Total int }
		r := dono.do("GET", "/v1/plataforma/empresas?q="+q, nil)
		expect(t, r, 200)
		r.JSON(&f)
		if f.Total != achadas {
			t.Fatalf("busca %q: %d, esperado %d", q, f.Total, achadas)
		}
	}
}
