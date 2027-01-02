package app_test

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/financeiro"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/busca"
)

// refContas é a busca das contas como era antes do MOTOR-63B: a condição do texto sobre as quatro colunas, repetida na própria
// consulta. Roda no papel da aplicação, com a empresa e o usuário da sessão (RLS), e devolve os ids na ordem da lista.
func refContas(t *testing.T, x escopoCenario, tipo, q, extra, ordem string) (ids []string, soma string) {
	t.Helper()
	txEmpresa(t, x.h, x.tenant, false, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT set_config('pg_trgm.word_similarity_threshold', $1, true)`, busca.LimiarBase); err != nil {
			return err
		}
		termos := busca.Termos(q)
		fuzzy, err := busca.Sonda(ctx, tx, "lancamentos", busca.SemAcento("descricao"), termos)
		if err != nil {
			return err
		}
		args := []any{tipo}
		var cs []string
		for _, col := range []string{"l.descricao", "p.razao_social", "p.nome", "fu.nome"} {
			var cond string
			if cond, args = busca.Todas(busca.SemAcento(col), termos, fuzzy, false, args); cond != "" {
				cs = append(cs, cond)
			}
		}
		args = append(args, busca.Contem(q))
		n := "$" + strconv.Itoa(len(args))
		cs = append(cs, "l.nfe ILIKE "+n, "l.numero::text = trim(both '%' from "+n+")")
		de := ` FROM lancamentos l JOIN situacoes_financeiro s ON s.id = l.situacao_id LEFT JOIN pessoas p ON p.id = l.pessoa_id
			LEFT JOIN funcionarios fu ON fu.id = l.funcionario_id
			WHERE l.deleted_at IS NULL AND l.tipo = $1 AND (` + strings.Join(cs, " OR ") + `)` + extra
		if err := tx.QueryRow(ctx, `SELECT coalesce(sum(l.valor + l.juros - l.desconto), 0)::numeric(14,2)::text`+de, args...).Scan(&soma); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT l.id::text`+de+` ORDER BY `+ordem, args...)
		if err != nil {
			return err
		}
		ids, err = pgx.CollectRows(rows, pgx.RowTo[string])
		return err
	})
	return ids, soma
}

type paginaContas struct {
	Items []struct {
		ID string `json:"id"`
	} `json:"items"`
	Total    int    `json:"total"`
	Soma     string `json:"soma"`
	UltimoEm string `json:"ultimo_em"`
	Resumo   struct {
		Total struct {
			Quantidade int `json:"quantidade"`
		} `json:"total"`
	} `json:"resumo"`
}

func lerContas(t *testing.T, c *client, path string) (paginaContas, []string) {
	t.Helper()
	r := c.do("GET", path, nil)
	expect(t, r, 200)
	var p paginaContas
	r.JSON(&p)
	ids := []string{}
	for _, i := range p.Items {
		ids = append(ids, i.ID)
	}
	return p, ids
}

// TestBuscaDasContasAchaOMesmoDeAntes (MOTOR-63B): com a comparação do texto feita uma vez só, as contas a receber e a pagar
// devolvem os mesmos lançamentos, na mesma ordem, com os mesmos totais, e o alcance de registro e a empresa continuam valendo.
func TestBuscaDasContasAchaOMesmoDeAntes(t *testing.T) {
	x := novoEscopoCenario(t, "Busca Contas")
	c := x.admin
	b := montarFin(t, c)
	joao := novoCliente(t, c, "João da Conceição Açaí", nil)
	jose := novoCliente(t, c, "José Aparecido", map[string]any{"razao_social": "Armazém São José LTDA"})
	forn := c.do("POST", "/v1/fornecedores", map[string]any{"tipo_pessoa": "PJ", "nome": "Distribuidora Ypê", "razao_social": "Ypê Química LTDA"})
	expect(t, forn, 201)
	var func_ string
	if err := x.h.db.Sys.QueryRow(context.Background(), `SELECT id::text FROM funcionarios WHERE id = $1`, x.fB).Scan(&func_); err != nil {
		t.Fatal(err)
	}
	for i, m := range []map[string]any{
		b.receber(map[string]any{"descricao": "Mensalidade de manutenção", "pessoa_id": joao, "vencimento": "2026-03-05"}),
		b.receber(map[string]any{"descricao": "Venda de açúcar", "pessoa_id": jose, "vencimento": "2026-12-20", "nfe": "NF 123456"}),
		b.receber(map[string]any{"descricao": "Serviço avulso 50%", "vencimento": "2099-01-01"}),
		b.receber(map[string]any{"descricao": "Acordo_antigo", "pessoa_id": joao, "vencimento": "2025-07-01"}),
		b.pagar(map[string]any{"descricao": "Compra de detergente", "pessoa_id": forn.M()["id"], "vencimento": "2026-10-10"}),
		b.pagar(map[string]any{"descricao": "Adiantamento", "funcionario_id": func_, "vencimento": "2026-10-11"}),
		b.pagar(map[string]any{"descricao": "Aluguel do galpão", "vencimento": "2026-11-11"}),
	} {
		lado := "contas-a-receber"
		if i >= 4 {
			lado = "contas-a-pagar"
		}
		expect(t, c.do("POST", "/v1/financeiro/"+lado, m), 201)
	}
	buscas := []string{"joao", "JOÃO conceicao", "conseicao", "acucar", "assucar", "sao jose", "armazem", "ype quimica", "detergnte",
		"aluguel", "venda", "123456", "50%", "_", "ltda", "zzescopo", "alfa", "esc b", "joao acucar", "zzzz", "1", "2"}
	const base = " AND l.cancelado_em IS NULL AND s.exibir_listagem"
	const ordem = "l.vencimento ASC NULLS LAST, l.numero ASC, l.parcela"
	variantes := []struct{ query, sql, ordem string }{
		{"", "", ordem},
		{"&de=2026-01-01&ate=2026-12-31", " AND l.vencimento BETWEEN '2026-01-01' AND '2026-12-31'", ordem},
		{"&order=desc", "", "l.vencimento DESC NULLS LAST, l.numero DESC, l.parcela"},
		{"&valor_de=100", " AND l.valor + l.juros - l.desconto >= 100", ordem},
	}
	achou := 0
	defer func(max int) { financeiro.MaxIDsDaBusca = max }(financeiro.MaxIDsDaBusca)
	// os dois caminhos: o filtro pelos ids achados e, quando o texto acha muita coisa, a própria condição em cada consulta
	for _, max := range []int{financeiro.MaxIDsDaBusca, 0} {
		financeiro.MaxIDsDaBusca = max
		for _, tipo := range []string{"receber", "pagar"} {
			rota := "/v1/financeiro/contas-a-" + tipo
			for _, q := range buscas {
				for _, v := range variantes {
					quer, soma := refContas(t, x, tipo, q, base+v.sql, v.ordem)
					p, tem := lerContas(t, c, rota+"?per_page=500&q="+url.QueryEscape(q)+v.query)
					nome := fmt.Sprintf("%s %q %s (max %d)", tipo, q, v.query, max)
					if !slices.Equal(tem, append([]string{}, quer...)) {
						t.Errorf("%s: achou %v, antes %v", nome, tem, quer)
					}
					if p.Total != len(quer) || p.Soma != soma || (v.query == "" && p.Resumo.Total.Quantidade != len(quer)) {
						t.Errorf("%s: total=%d soma=%s cartões=%d, antes total=%d soma=%s", nome, p.Total, p.Soma, p.Resumo.Total.Quantidade, len(quer), soma)
					}
					achou += len(quer)
				}
			}
		}
	}
	if achou == 0 {
		t.Fatal("as buscas não acharam nada: a comparação não provou coisa alguma")
	}

	conferirLacunasDaBusca(t, x, base, ordem)

	// alcance de registro: quem vê só o seu recebe o que o texto acha, dentro do que já via
	x.ligar(t, "ativo", x.uA, "proprio")
	_, alcance := lerContas(t, x.a, "/v1/financeiro/contas-a-receber?per_page=500")
	if len(alcance) == 0 {
		t.Fatal("o vendedor A não vê conta alguma")
	}
	for _, q := range []string{"zzescopo", "alfa", "beta", "joao", "ltda"} {
		_, todos := lerContas(t, c, "/v1/financeiro/contas-a-receber?per_page=500&q="+q)
		quer := []string{}
		for _, id := range todos {
			if slices.Contains(alcance, id) {
				quer = append(quer, id)
			}
		}
		p, tem := lerContas(t, x.a, "/v1/financeiro/contas-a-receber?per_page=500&q="+q)
		if !slices.Equal(tem, quer) || p.Total != len(quer) {
			t.Errorf("alcance %q: %v (total %d), esperado %v", q, tem, p.Total, quer)
		}
	}

	outra, _ := x.h.empresa("Busca Contas Outra")
	for _, q := range []string{"joao", "venda", "aluguel"} {
		if p, tem := lerContas(t, outra, "/v1/financeiro/contas-a-receber?q="+q); p.Total != 0 || len(tem) != 0 {
			t.Errorf("outra empresa, %q: %v", q, tem)
		}
	}
}

// conferirLacunasDaBusca (BUSCA-75B): situação calculada, situação cadastrada, loja, «último vencimento», segunda página e o número
// exato de achados em que a busca deixa de virar filtro por id.
func conferirLacunasDaBusca(t *testing.T, x escopoCenario, base, ordem string) {
	t.Helper()
	c := x.admin
	sys := func(sql string, args ...any) (v string) {
		t.Helper()
		if err := x.h.db.Sys.QueryRow(context.Background(), sql, args...).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	// o último vencimento ignora o período, a situação e os cancelados: só a loja, o valor e o texto
	ultimo := func(tipo, q, filtros string) string {
		ids, _ := refContas(t, x, tipo, q, filtros, ordem)
		return sys(`SELECT coalesce(max(vencimento)::text, '') FROM lancamentos WHERE id = ANY($1::uuid[])`, ids)
	}
	matriz := sys(`SELECT loja_id::text FROM lancamentos WHERE tenant_id = $1 LIMIT 1`, x.tenant)
	r := c.do("POST", "/v1/lojas", map[string]any{"nome": "Filial da Busca"})
	expect(t, r, 201)
	filial := r.M()["id"].(string)
	// uma conta de cada lado passa para a filial: sem o filtro a lista mostra só as da loja em uso
	for _, descricao := range []string{"Mensalidade de manutenção", "Aluguel do galpão"} {
		execSys(t, x.h, `UPDATE lancamentos SET loja_id = $1 WHERE tenant_id = $2 AND descricao = $3`, filial, x.tenant, descricao)
	}
	nMax := financeiro.MaxIDsDaBusca
	defer func() { financeiro.MaxIDsDaBusca = nMax }()
	achou := 0
	for _, tipo := range []string{"receber", "pagar"} {
		rota := "/v1/financeiro/contas-a-" + tipo
		situacao := sys(`SELECT situacao_id::text FROM lancamentos WHERE tenant_id = $1 AND tipo = $2 LIMIT 1`, x.tenant, tipo)
		for _, q := range []string{"joao", "conseicao", "aluguel", "manutencao", "50%", "ltda", "a"} {
			_, doTexto := lerContas(t, c, rota+"?per_page=500&loja_id=todas&q="+url.QueryEscape(q))
			// o corte exato: o mesmo número de achados (filtro por id), um a menos (a condição volta) e um a mais
			for _, max := range []int{len(doTexto), len(doTexto) - 1, len(doTexto) + 1} {
				financeiro.MaxIDsDaBusca = max
				for _, v := range []struct{ query, loja, situacao string }{
					{"&loja_id=todas", "", base},
					{"&loja_id=" + filial, " AND l.loja_id = '" + filial + "'", base},
					{"&loja_id=" + matriz, " AND l.loja_id = '" + matriz + "'", base},
					{"&loja_id=todas&status=a_vencer", "", " AND l.cancelado_em IS NULL AND NOT s.quitado AND l.vencimento > (now() AT TIME ZONE 'America/Sao_Paulo')::date"},
					{"&loja_id=todas&situacao_id=" + situacao, "", " AND l.cancelado_em IS NULL AND l.situacao_id = '" + situacao + "'"},
				} {
					quer, soma := refContas(t, x, tipo, q, v.loja+v.situacao, ordem)
					p, tem := lerContas(t, c, rota+"?per_page=500&q="+url.QueryEscape(q)+v.query)
					nome := fmt.Sprintf("%s %q %s (max %d)", tipo, q, v.query, max)
					if !slices.Equal(tem, append([]string{}, quer...)) || p.Total != len(quer) || p.Soma != soma {
						t.Errorf("%s: achou %v (total %d soma %s), antes %v (soma %s)", nome, tem, p.Total, p.Soma, quer, soma)
					}
					querUltimo := ultimo(tipo, q, v.loja)
					if len(p.UltimoEm) >= 10 {
						p.UltimoEm = p.UltimoEm[:10]
					}
					if p.UltimoEm != querUltimo {
						t.Errorf("%s: último vencimento %q, antes %q", nome, p.UltimoEm, querUltimo)
					}
					p2, tem2 := lerContas(t, c, rota+"?per_page=1&page=2&q="+url.QueryEscape(q)+v.query)
					pagina := quer[min(1, len(quer)):min(2, len(quer))]
					if !slices.Equal(tem2, append([]string{}, pagina...)) || p2.Total != len(quer) || p2.Soma != soma {
						t.Errorf("%s página 2: %v (total %d), antes %v", nome, tem2, p2.Total, pagina)
					}
					achou += len(quer)
				}
			}
		}
	}
	if achou == 0 {
		t.Fatal("as lacunas não acharam nada")
	}
}

// todasAsConsultas guarda todo comando enviado ao banco, inclusive os que não leem tabela.
type todasAsConsultas struct {
	mu  sync.Mutex
	sql []string
}

func (c *todasAsConsultas) TraceQueryStart(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryStartData) context.Context {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sql = append(c.sql, strings.ToLower(d.SQL))
	return ctx
}
func (c *todasAsConsultas) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

// TestListaFinanceiraDesligaOJITSemIrAMais (BUSCA-75B): a lista sem texto não faz um comando só para desligar o JIT.
func TestListaFinanceiraDesligaOJITSemIrAMais(t *testing.T) {
	cons := &todasAsConsultas{}
	h := setupTracer(t, 0, cons, nil)
	c, email := h.empresa("Lista Sem JIT")
	tenant := tenantDe(t, h, email)
	for _, rota := range []string{"/v1/financeiro/contas-a-receber", "/v1/financeiro/contas-a-pagar"} {
		cons.mu.Lock()
		cons.sql = nil
		cons.mu.Unlock()
		expect(t, c.do("GET", rota, nil), 200)
		cons.mu.Lock()
		vistas := slices.Clone(cons.sql)
		cons.mu.Unlock()
		if slices.ContainsFunc(vistas, func(s string) bool { return strings.HasPrefix(s, "set local jit") }) {
			t.Errorf("%s: um comando a mais só para o JIT", rota)
		}
		if !slices.ContainsFunc(vistas, func(s string) bool { return strings.Contains(s, "set_config('jit', 'off', true)") }) {
			t.Errorf("%s: a lista não desligou o JIT: %v", rota, vistas)
		}
	}
	// o ajuste vale dentro da transação e não vaza para a conexão
	ctx := authctx.With(context.Background(), authctx.Principal{TenantID: tenant})
	var dentro string
	if err := h.api.TxSemJIT(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, "SELECT current_setting('jit')").Scan(&dentro)
	}); err != nil {
		t.Fatal(err)
	}
	if dentro != "off" {
		t.Fatalf("jit dentro da transação: %q", dentro)
	}
	var depois string
	if err := h.api.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, "SELECT current_setting('jit')").Scan(&depois)
	}); err != nil {
		t.Fatal(err)
	}
	var padrao string
	if err := h.db.Sys.QueryRow(ctx, "SELECT current_setting('jit')").Scan(&padrao); err != nil {
		t.Fatal(err)
	}
	if depois != padrao {
		t.Fatalf("jit depois da transação: %q, esperado o padrão %q", depois, padrao)
	}
}

// TestBuscaDeProdutosIgualComESemJIT (MOTOR-63A): a lista de produtos passou a desligar o JIT. A mesma consulta da página, rodada
// como antes (com o JIT ligado e forçado), devolve os mesmos produtos na mesma ordem que a API.
func TestBuscaDeProdutosIgualComESemJIT(t *testing.T) {
	cont := &contadorConsultas{}
	h := setupTracer(t, 0, cont, nil)
	c, email := h.empresa("Busca Produtos JIT")
	tenant := tenantDe(t, h, email)
	b := carregarBase(t, c)
	for _, nome := range []string{"Queijo Prato", "Queijo Minas Frescal", "Requeijão Cremoso", "Amaciante Ypê", "Shampoo Neutro", "Cimento Tigre Azul"} {
		expect(t, c.do("POST", "/v1/produtos", produto(b, nome, nil)), 201)
	}
	achou := 0
	for _, q := range []string{"queijo", "queijo minas", "qeijo", "ipe", "xampu", "cimento azul", "zzzz"} {
		cont.take()
		r := c.do("GET", "/v1/produtos?q="+url.QueryEscape(q), nil)
		expect(t, r, 200)
		var p paginaContas
		r.JSON(&p)
		var pagina *pgx.TraceQueryStartData
		for _, x := range cont.take() {
			if strings.HasPrefix(x.SQL, "SELECT i.id, i.tipo") {
				pagina = &x
			}
		}
		if pagina == nil {
			t.Fatalf("%q: consulta da página não vista", q)
		}
		var antes []string
		txEmpresa(t, h, tenant, false, func(ctx context.Context, tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `SELECT set_config('pg_trgm.word_similarity_threshold', $1, true), set_config('jit', 'on', true), set_config('jit_above_cost', '0', true)`, busca.LimiarBase); err != nil {
				return err
			}
			rows, err := tx.Query(ctx, pagina.SQL, pagina.Args...)
			if err != nil {
				return err
			}
			antes, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (string, error) {
				v, err := r.Values()
				if err != nil {
					return "", err
				}
				return uuid.UUID(v[0].([16]byte)).String(), nil
			})
			return err
		})
		tem := []string{}
		for _, i := range p.Items {
			tem = append(tem, i.ID)
		}
		if !slices.Equal(tem, append([]string{}, antes...)) || p.Total != len(antes) {
			t.Errorf("%q: %v (total %d), com o JIT %v", q, tem, p.Total, antes)
		}
		achou += len(antes)
	}
	if achou == 0 {
		t.Fatal("as buscas não acharam nada")
	}
}
