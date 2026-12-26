package app_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// Re-revisão CF-04 (Opus): provas pelo service real.

// esperarFilaDe espera `quantidade` sessões presas, direta ou indiretamente, atrás da transação x (TEST-86: no lugar de dormir um tempo
// fixo e torcer para a requisição já ter chegado na trava).
func esperarFilaDe(t *testing.T, h *harness, x pgx.Tx, quantidade int) {
	t.Helper()
	var pid int
	if err := x.QueryRow(context.Background(), `SELECT pg_backend_pid()`).Scan(&pid); err != nil {
		t.Fatal(err)
	}
	esperarBloqueadosAte(t, h, pid, quantidade)
}

const msgDocRepetido = "Há mais de um cadastro com este CPF/CNPJ; resolva os repetidos antes de migrar."

func txTenant(t *testing.T, h *harness, tid string) pgx.Tx {
	t.Helper()
	ctx := context.Background()
	tx, err := h.db.App.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `SELECT set_config('app.tenant_id', $1, true)`, tid); err != nil {
		t.Fatal(err)
	}
	return tx
}

// Deadlock config × pessoa passando pelo PUT /configuracoes/gerais (service real). X segura a linha de P1 para
// pausar o service no UPDATE pessoas DEPOIS de ele ter tocado tenant_config; B edita P2 nesse intervalo.
// Sem o LOCK TABLE do service: service espera X em P1, B trava P2 e espera tenant_config (service) e, solto X,
// o service chega em P2 (B) => 40P01. Com o LOCK TABLE: B espera na tabela e não há ciclo.
func TestRerevCF04DeadlockPeloService(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Rerev CF04 Deadlock")
	r1 := c.do("POST", "/v1/clientes", clientePJ("11222333000181", "Primeiro"))
	expect(t, r1, 201)
	r2 := c.do("POST", "/v1/clientes", clientePJ("23033425000100", "Segundo"))
	expect(t, r2, 201)
	p1, p2 := r1.M()["id"].(string), r2.M()["id"].(string)
	ctx := context.Background()
	var tid string
	if err := h.db.Sys.QueryRow(ctx, `SELECT tenant_id::text FROM pessoas WHERE id = $1`, p1).Scan(&tid); err != nil {
		t.Fatal(err)
	}
	x := txTenant(t, h, tid)
	defer x.Rollback(ctx)
	if _, err := x.Exec(ctx, `SELECT 1 FROM pessoas WHERE id = $1 FOR UPDATE`, p1); err != nil {
		t.Fatal(err)
	}
	resA := make(chan resp, 1)
	go func() {
		resA <- c.do("PUT", "/v1/configuracoes/gerais", map[string]any{"registros_por_pagina": 20, "bloquear_documento_repetido": false})
	}()
	esperarFilaDe(t, h, x, 1) // o service chegou na linha de P1, presa por X
	b := txTenant(t, h, tid)
	defer b.Rollback(ctx)
	errB := make(chan error, 1)
	go func() {
		_, err := b.Exec(ctx, `UPDATE pessoas SET nome = nome, updated_at = now() WHERE id = $1`, p2)
		errB <- err
	}()
	esperarFilaDe(t, h, x, 2) // B também ficou na fila, atrás do service
	if err := x.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	var ra resp
	var eb error
	for i := 0; i < 2; i++ {
		select {
		case ra = <-resA:
		case eb = <-errB:
			if eb == nil {
				_ = b.Commit(ctx)
			}
		case <-time.After(20 * time.Second):
			t.Fatal("travou sem detectar deadlock")
		}
	}
	if eb != nil {
		t.Fatalf("edição do cliente falhou (deadlock?): %v", eb)
	}
	if ra.Status != 200 {
		t.Fatalf("salvar configuração falhou: %d %s", ra.Status, ra.Body)
	}
	var n int
	if err := h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM pessoas WHERE tenant_id = $1 AND documento_exclusivo`, tid).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("%d pessoa(s) ficaram com documento_exclusivo depois de permitir repetidos", n)
	}
}

// Corrida: dois saves de configuração com valores diferentes + edição de pessoa. O segundo save lê o valor
// atual sem trava (vê o antigo) e não pega o LOCK TABLE, mas depois do upsert o valor já mudou e ele atualiza
// as pessoas segurando tenant_config. Tenta algumas vezes e conta 40P01.
func TestRerevCF04CorridaDoisSaves(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Rerev CF04 Corrida")
	r1 := c.do("POST", "/v1/clientes", clientePJ("11222333000181", "Primeiro"))
	expect(t, r1, 201)
	p1 := r1.M()["id"].(string)
	ctx := context.Background()
	var tid string
	if err := h.db.Sys.QueryRow(ctx, `SELECT tenant_id::text FROM pessoas WHERE id = $1`, p1).Scan(&tid); err != nil {
		t.Fatal(err)
	}
	// muitas pessoas para alongar o UPDATE do segundo save; a última fica no fim do heap
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO pessoas SELECT (jsonb_populate_record(p, jsonb_build_object('id', gen_random_uuid(), 'documento', null, 'codigo', 100000 + g, 'nome', 'Corrida '||g))).* FROM pessoas p, generate_series(1,4000) g WHERE p.id = $1`, p1); err != nil {
		t.Fatal(err)
	}
	var ultima string
	if err := h.db.Sys.QueryRow(ctx, `SELECT id::text FROM pessoas WHERE tenant_id = $1 AND nome = 'Corrida 4000'`, tid).Scan(&ultima); err != nil {
		t.Fatal(err)
	}
	deadlocks := 0
	for i := 0; i < 6; i++ {
		valorT1 := true // T1 permite (muda de true para false); T2 manda true, achando que não muda
		if _, err := h.db.Sys.Exec(ctx, `UPDATE tenant_config SET bloquear_documento_repetido = true WHERE tenant_id = $1`, tid); err != nil {
			t.Fatal(err)
		}
		if _, err := h.db.Sys.Exec(ctx, `UPDATE pessoas SET documento_exclusivo = true WHERE tenant_id = $1 AND NOT documento_exclusivo`, tid); err != nil {
			t.Fatal(err)
		}
		x := txTenant(t, h, tid)
		if _, err := x.Exec(ctx, `SELECT 1 FROM pessoas WHERE id = $1 FOR UPDATE`, p1); err != nil {
			t.Fatal(err)
		}
		// T1 muda o bloqueio (pega LOCK TABLE, upsert, pausa no UPDATE pessoas em P1)
		res1 := make(chan resp, 1)
		go func() {
			res1 <- c.do("PUT", "/v1/configuracoes/gerais", map[string]any{"registros_por_pagina": 20, "bloquear_documento_repetido": !valorT1})
		}()
		esperarFilaDe(t, h, x, 1)
		// T2 "não muda" pelo valor lido (antigo) e espera T1 na linha de configuração
		res2 := make(chan resp, 1)
		go func() {
			res2 <- c.do("PUT", "/v1/configuracoes/gerais", map[string]any{"registros_por_pagina": 30, "bloquear_documento_repetido": valorT1})
		}()
		esperarFilaDe(t, h, x, 2)
		// C edita a última pessoa: espera o LOCK TABLE de T1
		cTx := txTenant(t, h, tid)
		errC := make(chan error, 1)
		go func() {
			_, err := cTx.Exec(ctx, `UPDATE pessoas SET nome = nome WHERE id = $1`, ultima)
			if err == nil {
				err = cTx.Commit(ctx)
			} else {
				_ = cTx.Rollback(ctx)
			}
			errC <- err
		}()
		esperarFilaDe(t, h, x, 3)
		_ = x.Commit(ctx)
		a, b, e := <-res1, <-res2, <-errC
		dl := strings.Contains(string(a.Body), "deadlock") || strings.Contains(string(b.Body), "deadlock") || (e != nil && strings.Contains(e.Error(), "40P01"))
		if dl || a.Status >= 500 || b.Status >= 500 || e != nil {
			deadlocks++
			t.Logf("rodada %d: T1 %d %s | T2 %d %s | C %v", i, a.Status, a.Body, b.Status, b.Body, e)
		}
		// volta ao estado coerente para a próxima rodada (sem repetidos, pode ligar/desligar)
		var cfg bool
		_ = h.db.Sys.QueryRow(ctx, `SELECT bloquear_documento_repetido FROM tenant_config WHERE tenant_id = $1`, tid).Scan(&cfg)
		var errados int
		_ = h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM pessoas WHERE tenant_id = $1 AND documento_exclusivo <> $2`, tid, cfg).Scan(&errados)
		if errados != 0 {
			t.Errorf("rodada %d: %d pessoa(s) com documento_exclusivo diferente da configuração (%v)", i, errados, cfg)
		}
	}
	if deadlocks > 0 {
		t.Fatalf("%d de 6 rodadas falharam na corrida de dois saves", deadlocks)
	}
}

// Mensagem certa nos dois caminhos da migração e planilha recusando repetido só com bloqueio ligado.
func TestRerevCF04Mensagens(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Rerev CF04 Msg")
	permitirRepetidos(t, c)
	expect(t, c.do("POST", "/v1/clientes", clientePJ("11222333000181", "Primeiro")), 201)
	expect(t, c.do("POST", "/v1/clientes", clientePJ("11222333000181", "Segundo")), 201)
	contas := "Nº Documento;Cliente;CPF/CNPJ;Data de Emissão;Data de Vencimento;Valor Total;Descrição\n" +
		"1001;Primeiro;11.222.333/0001-81;01/10/2026;15/11/2026;\"100,00\";Venda a prazo\n"
	pessoas := "Nome/Razão Social;CPF/CNPJ;E-mail;Telefone;Cidade;UF;Limite de Crédito\n" +
		"Terceiro Nome;11.222.333/0001-81;novo@nitrous.test;;Salvador;BA;\n"
	for _, caso := range []struct{ q, arq, csv string }{
		{"tipo=contas&tipo_conta=receber", "receber.csv", contas},
		{"tipo=pessoas&papel=cliente", "clientes.csv", pessoas},
	} {
		l := lancaMigracao(t, c, caso.q, caso.arq, latin1(caso.csv))
		p := previaMigracao(t, c, l["id"].(string), nil)
		b, _ := json.Marshal(p)
		if !strings.Contains(string(b), msgDocRepetido) {
			t.Errorf("%s: mensagem esperada ausente: %s", caso.q, b)
		}
		if strings.Contains(string(b), "nenhum CPF/CNPJ") {
			t.Errorf("%s: mensagem falsa de homônimo: %s", caso.q, b)
		}
	}

	// planilha com o mesmo documento duas vezes: aceita com bloqueio desligado, recusa com ele ligado
	c2, _ := h.empresa("Rerev CF04 Planilha")
	csv := "Nome;CPF/CNPJ;E-mail;Telefone;Cidade;UF\n" +
		"Matriz;23.033.425/0001-00;a@nitrous.test;;Salvador;BA\n" +
		"Filial;23.033.425/0001-00;b@nitrous.test;;Salvador;BA\n"
	for _, bloq := range []bool{true, false} {
		expect(t, c2.do("PUT", "/v1/configuracoes/gerais", map[string]any{"registros_por_pagina": 20, "bloquear_documento_repetido": bloq}), 200)
		r := c2.upload("/v1/clientes/importacoes", "clientes.csv", []byte(csv))
		expect(t, r, 201)
		imp := r.M()
		r = c2.do("PUT", "/v1/importacoes/"+imp["id"].(string)+"/mapeamento", map[string]any{"mapeamento": imp["mapeamento"]})
		expect(t, r, 200)
		var prev struct {
			Validas int `json:"validas"`
		}
		r.JSON(&prev)
		want := 2
		if bloq {
			want = 1
			if !strings.Contains(string(r.Body), "Documento repetido na planilha (linha 2).") {
				t.Errorf("bloqueio ligado: mensagem de repetido ausente: %s", r.Body)
			}
		}
		if prev.Validas != want {
			t.Errorf("bloqueio=%v: válidas %d, esperado %d: %s", bloq, prev.Validas, want, r.Body)
		}
	}
}
