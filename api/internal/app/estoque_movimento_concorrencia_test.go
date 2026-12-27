package app_test

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/estoque/movimento"
)

// TEST-18: invariantes de estoque/movimento.Aplicar sob concorrência. Complementa TestLoteNuncaNegativo e TestEstoqueAjustesEMovimentacoes
// (cenário sequencial) com o que só aparece com várias transações ao mesmo tempo.

// disparar roda n chamadas ao mesmo tempo e devolve quantas vieram com cada status.
func disparar(n int, f func(i int) int) map[int]int {
	var wg sync.WaitGroup
	var mu sync.Mutex
	out := map[int]int{}
	largada := make(chan struct{})
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-largada
			s := f(i)
			mu.Lock()
			out[s]++
			mu.Unlock()
		}(i)
	}
	close(largada)
	wg.Wait()
	return out
}

func baixa(c *client, item, qtd string) int {
	return c.do("POST", "/v1/ajustes-estoque", map[string]any{"tipo": "saida", "itens": []map[string]any{{"item_id": item, "quantidade": qtd}}}).Status
}

// razaoFecha confere o que a regra «toda mudança de saldo passa por Aplicar» promete: o saldo da loja é a soma do razão, e o
// saldo_apos de cada movimento, na ordem em que foram gravados, é o acumulado até ele.
func razaoFecha(t *testing.T, h *harness, loja, item string) decimal.Decimal {
	t.Helper()
	ctx := context.Background()
	var atual decimal.Decimal
	if err := h.db.Sys.QueryRow(ctx, `SELECT atual FROM item_lojas WHERE loja_id = $1 AND item_id = $2`, loja, item).Scan(&atual); err != nil {
		t.Fatal(err)
	}
	var soma decimal.Decimal
	comTx(t, h, func(tx pgx.Tx) error {
		var err error
		soma, _, err = movimento.SomaRazao(ctx, tx, uuid.MustParse(loja), uuid.MustParse(item))
		return err
	})
	if !soma.Equal(atual) {
		t.Fatalf("o razão soma %s e o saldo da loja é %s", soma, atual)
	}
	// ORDER BY id é a ordem de commit: o id (UUIDv7, monotônico no processo) nasce depois do UPDATE de item_lojas, cuja trava de linha
	// vai até o commit; duas baixas do mesmo item e loja nunca se sobrepõem entre o UPDATE e o INSERT do movimento.
	rows, err := h.db.Sys.Query(ctx, `SELECT saldo_apos FROM estoque_movimentos m WHERE loja_id = $1 AND item_id = $2 ORDER BY id`, loja, item)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var ultimo decimal.Decimal
	for rows.Next() {
		if err := rows.Scan(&ultimo); err != nil {
			t.Fatal(err)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if !ultimo.Equal(atual) {
		t.Fatalf("o último saldo_apos é %s e o saldo da loja é %s", ultimo, atual)
	}
	return atual
}

// comTx roda fn numa transação do superusuário de teste (sem RLS) e a desfaz no fim: serve às funções do pacote que recebem pgx.Tx.
func comTx(t *testing.T, h *harness, fn func(pgx.Tx) error) error {
	t.Helper()
	ctx := context.Background()
	tx, err := h.db.Sys.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	return fn(tx)
}

// 20 baixas simultâneas de 1 unidade sobre um saldo de 8, com estoque negativo proibido: exatamente 8 passam, 12 são recusadas (409),
// o saldo termina em zero, nenhum saldo_apos fica negativo e o razão fecha com o saldo da loja.
func TestMovimentoSaldoNuncaNegativoSobConcorrencia(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado Corrida Saldo")
	b := carregarBase(t, c)
	r := c.do("POST", "/v1/produtos", produto(b, "Arroz concorrente", nil)) // saldo inicial 8
	expect(t, r, 201)
	item := r.M()["id"].(string)
	var cfg map[string]any
	c.do("GET", "/v1/estoque/configuracoes", nil).JSON(&cfg)
	cfg["estoque_negativo"] = false
	expect(t, c.do("PUT", "/v1/estoque/configuracoes", cfg), 200)

	st := disparar(20, func(int) int { return baixa(c, item, "1") })
	if st[201] != 8 || st[409] != 12 || len(st) != 2 {
		t.Fatalf("status das 20 baixas: %v (esperava 8x201 e 12x409)", st)
	}
	if s := saldo(t, c, b.loja, item); s != "0" {
		t.Fatalf("saldo final: %s", s)
	}
	if got := razaoFecha(t, h, b.loja, item); !got.IsZero() {
		t.Fatalf("razão: %s", got)
	}
	var negativos, movs int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FILTER (WHERE saldo_apos < 0), count(*) FROM estoque_movimentos WHERE item_id = $1`, item).Scan(&negativos, &movs); err != nil {
		t.Fatal(err)
	}
	if negativos != 0 || movs != 9 { // 1 do saldo inicial + 8 baixas; as recusadas não deixam rastro
		t.Fatalf("movimentos: %d negativos de %d", negativos, movs)
	}
}

// Com o padrão da empresa (negativo permitido) as 20 baixas passam e a soma fecha: o saldo é exatamente 8 - 20.
func TestMovimentoBaixasSimultaneasComNegativoPermitido(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado Corrida Negativo")
	b := carregarBase(t, c)
	r := c.do("POST", "/v1/produtos", produto(b, "Feijão concorrente", nil))
	expect(t, r, 201)
	item := r.M()["id"].(string)

	st := disparar(20, func(int) int { return baixa(c, item, "1") })
	if st[201] != 20 || len(st) != 1 {
		t.Fatalf("status: %v", st)
	}
	if s := saldo(t, c, b.loja, item); s != "-12" {
		t.Fatalf("saldo final: %s", s)
	}
	if got := razaoFecha(t, h, b.loja, item); !got.Equal(decimal.NewFromInt(-12)) {
		t.Fatalf("razão: %s", got)
	}
}

// Produto com lote: entradas e saídas misturadas, em paralelo. O saldo por lote sempre soma o saldo da loja, nenhum lote fica
// negativo e ConferirLotes aceita o resultado; um lote negativo (forçado direto no banco) é recusado com a mensagem certa.
func TestMovimentoLotesConferidosDepoisDeEntradasESaidasMisturadas(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado Corrida Lotes")
	b := carregarBase(t, c)
	item := produtoLote(t, c, b, "Leite concorrente", "0", nil)
	expect(t, entradaLote(c, item, "10", "L1", diaEm(30)), 201)
	expect(t, entradaLote(c, item, "10", "L2", diaEm(60)), 201)
	// L3 já existe antes do vaivém: o teste de invariantes não depende de quem cria o lote primeiro (a criação concorrente é
	// serializada pela trava de item_lojas, que Aplicar toma antes de ObterLote).
	expect(t, entradaLote(c, item, "2", "L3", diaEm(90)), 201)

	lotesFecham := func(etapa, saldoQuer string) {
		t.Helper()
		ctx := context.Background()
		var somaLotes, atual decimal.Decimal
		var negativos int
		if err := h.db.Sys.QueryRow(ctx, `SELECT coalesce(sum(ll.atual), 0), count(*) FILTER (WHERE ll.atual < 0) FROM item_lote_lojas ll JOIN item_lotes l ON l.id = ll.lote_id WHERE l.item_id = $1 AND ll.loja_id = $2`, item, b.loja).Scan(&somaLotes, &negativos); err != nil {
			t.Fatal(err)
		}
		if err := h.db.Sys.QueryRow(ctx, `SELECT atual FROM item_lojas WHERE item_id = $1 AND loja_id = $2`, item, b.loja).Scan(&atual); err != nil {
			t.Fatal(err)
		}
		if !somaLotes.Equal(atual) || negativos != 0 || atual.String() != saldoQuer {
			t.Fatalf("%s: lotes somam %s, loja %s (quer %s), %d lote(s) negativo(s): %s", etapa, somaLotes, atual, saldoQuer, negativos, saldosLote(t, c, b.loja, item))
		}
		if err := comTx(t, h, func(tx pgx.Tx) error { return movimento.ConferirLotes(ctx, tx) }); err != nil {
			t.Fatalf("%s: ConferirLotes recusou um estado válido: %v", etapa, err)
		}
		razaoFecha(t, h, b.loja, item)
	}
	lotesFecham("depois das entradas", "22")

	// 8 baixas de 3 sobre 22: 7 passam (21) e a última falta (sobra 1); o estoque do produto é o dos lotes
	st := disparar(8, func(int) int { return baixa(c, item, "3") })
	if st[201] != 7 || st[409] != 1 || len(st) != 2 {
		t.Fatalf("status das baixas em lote: %v", st)
	}
	lotesFecham("depois das baixas", "1")

	// 5 entradas de 2 (lote L3, já existente) e 5 baixas de 1 ao mesmo tempo: o resultado depende da ordem, mas os invariantes não
	var mu sync.Mutex
	baixasOk := 0
	st = disparar(10, func(i int) int {
		if i%2 == 0 {
			return entradaLote(c, item, "2", "L3", diaEm(90)).Status
		}
		s := baixa(c, item, "1")
		if s == 201 {
			mu.Lock()
			baixasOk++
			mu.Unlock()
		}
		return s
	})
	if st[201] < 5 || st[201]+st[409] != 10 {
		t.Fatalf("status do vaivém: %v", st)
	}
	lotesFecham("depois do vaivém", decimal.NewFromInt(int64(1+2*5-baixasOk)).String())

	// um lote negativo é recusado, com o código e o produto na mensagem. ConferirLotes roda antes do commit, na mesma transação
	// (o gatilho adiado item_lote_lojas_negativo só barra no commit): o lote negativo é forçado dentro da transação, que é desfeita.
	negativo := `UPDATE item_lote_lojas SET atual = -1 WHERE lote_id = (SELECT id FROM item_lotes WHERE item_id = $1 AND codigo = 'L3')`
	err := comTx(t, h, func(tx pgx.Tx) error {
		if _, err := tx.Exec(context.Background(), negativo, item); err != nil {
			t.Fatal(err)
		}
		return movimento.ConferirLotes(context.Background(), tx)
	})
	if err == nil || !strings.Contains(err.Error(), "L3") || !strings.Contains(err.Error(), "negativo") {
		t.Fatalf("ConferirLotes com lote negativo: %v", err)
	}
	// e, sem ConferirLotes, o gatilho do banco recusa o commit
	if _, err := h.db.Sys.Exec(context.Background(), negativo, item); err == nil || !strings.Contains(err.Error(), "23514") {
		t.Fatalf("o banco deveria recusar o lote negativo no commit: %v", err)
	}
	lotesFecham("depois das recusas", decimal.NewFromInt(int64(1+2*5-baixasOk)).String())
}
