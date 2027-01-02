package app_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/db/dbtest"
)

// TROCA-78, revisão: o que «Desfazer a importação» tem de recusar quando há dúvida, e a ordem entre operações concorrentes (travas e
// sinais do banco, sem pausas).

const rotaDesfazimentos = "/v1/migracao-gestaoclick/api/desfazimentos/"

func (k *cenarioGC) sql(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := k.h.db.Sys.Exec(context.Background(), sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

func (k *cenarioGC) texto(t *testing.T, sql string, args ...any) string {
	t.Helper()
	var s string
	if err := k.h.db.Sys.QueryRow(context.Background(), sql, args...).Scan(&s); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return s
}

// segurar abre uma transação que grava e não confirma: quem precisar das mesmas linhas espera o Commit.
func (k *cenarioGC) segurar(t *testing.T, sql string, args ...any) pgx.Tx {
	t.Helper()
	ctx := context.Background()
	tx, err := k.h.db.Sys.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tx.Rollback(ctx) })
	if _, err := tx.Exec(ctx, sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return tx
}

// esperarTrava espera o banco mostrar «quantas» consultas paradas em trava cujo texto contém o trecho.
func (k *cenarioGC) esperarTrava(t *testing.T, trecho string, quantas int) {
	t.Helper()
	dbtest.Esperar(t, func() bool {
		var n int
		if err := k.h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock' AND query ILIKE '%' || $1 || '%'`, trecho).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n >= quantas
	}, 60*time.Second, func() string { return "ninguém parou na trava de " + trecho })
}

func (k *cenarioGC) pedirDesfazer(t *testing.T, c *client, recurso, loja string) resp {
	t.Helper()
	nome := k.texto(t, `SELECT nome FROM lojas WHERE id = $1`, loja)
	return c.do("POST", rotaDesfazer, map[string]any{"recurso": recurso, "loja_id": loja, "confirmacao": nome, "motivo": "Importar novamente"})
}

func (k *cenarioGC) terminou(t *testing.T, id string) map[string]any {
	t.Helper()
	var m map[string]any
	dbtest.Esperar(t, func() bool {
		r := k.c.do("GET", rotaDesfazimentos+id, nil)
		expect(t, r, 200)
		m = r.M()
		return m["status"] != "pendente" && m["status"] != "executando"
	}, 60*time.Second, func() string { return "o desfazer não terminou" })
	return m
}

// mantidos é o motivo de cada registro que a prévia diz que fica, por id.
func (k *cenarioGC) mantidos(t *testing.T, recurso, loja string) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, b := range k.previaDesfazer(t, k.c, recurso, loja)["bloqueados"].([]any) {
		m := b.(map[string]any)
		out[m["id"].(string)] = m["motivo"].(string)
	}
	return out
}

func mantem(t *testing.T, m map[string]string, id, trecho string) {
	t.Helper()
	if !strings.Contains(m[id], trecho) {
		t.Fatalf("motivo de %s: %q, esperava %q", id, m[id], trecho)
	}
}

// comContas importa contas a receber em aberto na loja A e devolve o lançamento de cada código.
func comContas(t *testing.T, nome string, codigos ...string) (*cenarioGC, map[string]string) {
	t.Helper()
	k := novoCenarioGC(t, nome)
	var contas []map[string]any
	for _, c := range codigos {
		contas = append(contas, map[string]any{"id": c, "codigo": "R" + c, "descricao": "Venda a prazo " + c, "valor_total": "50.00", "cliente_id": "101", "liquidado": "0", "data_vencimento": diaRelogio(-10), "loja_id": "10"})
	}
	k.f.set("recebimentos?loja_id=10?liquidado=ab", contas...)
	k.f.set("recebimentos?loja_id=20?liquidado=ab")
	k.conectar(t)
	concluiu(t, k.rodarCom(t, []string{"categorias", "clientes", "fornecedores", "contas_receber"}, map[string]any{}))
	ids := map[string]string{}
	for _, c := range codigos {
		ids[c] = k.texto(t, `SELECT nitrous_id::text FROM migracao_gc_ids WHERE tenant_id = $1 AND recurso = 'contas_receber' AND split_part(externo_id, '@', 1) = $2`, k.tenant, c)
	}
	return k, ids
}

func comEstoque(t *testing.T, nome string) *cenarioGC {
	t.Helper()
	k := novoCenarioGC(t, nome)
	k.conectar(t)
	concluiu(t, k.rodarCom(t, []string{"categorias", "produtos", "estoque"}, map[string]any{}))
	return k
}

const (
	sqlContaViva      = `SELECT (deleted_at IS NULL)::text FROM lancamentos WHERE id = $1`
	sqlMovimentoExtra = `INSERT INTO estoque_movimentos SELECT (jsonb_populate_record(NULL::estoque_movimentos,
		to_jsonb(m) || jsonb_build_object('id', gen_random_uuid(), 'tipo', 'entrada', 'quantidade', 5, 'origem', $3::text, 'origem_id', gen_random_uuid(), 'created_at', clock_timestamp()))).*
		FROM estoque_movimentos m WHERE m.item_id = $1 AND m.loja_id = $2 AND m.origem = 'migracao' LIMIT 1`
	sqlSomaSaldo = `UPDATE item_lojas SET atual = atual + 5 WHERE item_id = $1 AND loja_id = $2`
)

// B1: uma operação por empresa, garantida pelo banco, no início e na retomada.
func TestMigracaoGCUmaOperacaoPorVez(t *testing.T) {
	k := comEstoque(t, "GC Uma Operacao")
	nova := `INSERT INTO migracao_gc_execucoes (tenant_id, tipo, status, recursos, resultado) VALUES ($1, $2, $3, '{contas_pagar}', $4::jsonb)`
	dados := `{"loja_id":"` + k.lojaA + `","loja":"x","motivo":"x"}`

	k.sql(t, nova, k.tenant, "migracao", "executando", `{}`)
	if _, err := k.h.db.Sys.Exec(context.Background(), nova, k.tenant, "desfazer", "pendente", dados); err == nil {
		t.Fatal("o banco aceitou desfazer junto com uma importação ativa")
	}
	k.sql(t, `DELETE FROM migracao_gc_execucoes WHERE tenant_id = $1 AND status = 'executando'`, k.tenant)

	// dois inícios de verdade, parados no mesmo ponto (depois de olharem a fila e antes de gravarem)
	k.sql(t, nova, k.tenant, "previa", "concluida", `{}`)
	tx := k.segurar(t, `SELECT 1 FROM migracao_gc_execucoes WHERE tenant_id = $1 AND tipo = 'previa' FOR UPDATE`, k.tenant)
	desfaz, importa := make(chan resp, 1), make(chan resp, 1)
	nomeLoja := k.texto(t, `SELECT nome FROM lojas WHERE id = $1`, k.lojaA)
	go func() {
		desfaz <- k.c.do("POST", rotaDesfazer, map[string]any{"recurso": "estoque", "loja_id": k.lojaA, "confirmacao": nomeLoja, "motivo": "x"})
	}()
	go func() {
		importa <- k.c.do("POST", "/v1/migracao-gestaoclick/api/execucoes", map[string]any{"recursos": []string{"categorias"}, "opcoes": map[string]any{}})
	}()
	k.esperarTrava(t, "migracao_gc_execucoes", 2)
	if err := tx.Commit(context.Background()); err != nil {
		t.Fatal(err)
	}
	d, i := <-desfaz, <-importa
	if !(d.Status == 202 && i.Status == 409 || d.Status == 409 && i.Status == 202) {
		t.Fatalf("só um dos dois podia começar: desfazer %d, importar %d", d.Status, i.Status)
	}
	dbtest.Esperar(t, func() bool {
		return k.contar(t, `SELECT count(*) FROM migracao_gc_execucoes WHERE tenant_id = $1 AND status IN ('pendente','executando')`) == 0
	}, 60*time.Second, func() string { return "a operação que começou não terminou" })

	// retomar uma importação interrompida com um desfazer na fila
	interrompida := k.texto(t, nova+` RETURNING id::text`, k.tenant, "migracao", "interrompida", `{}`)
	k.sql(t, nova, k.tenant, "desfazer", "pendente", dados)
	expect(t, k.c.do("POST", "/v1/migracao-gestaoclick/api/execucoes/"+interrompida+"/retomar", map[string]any{}), 409)
	// e desfazer o que uma importação interrompida ainda vai trazer
	k.sql(t, `DELETE FROM migracao_gc_execucoes WHERE tenant_id = $1 AND status = 'pendente'`, k.tenant)
	expect(t, k.pedirDesfazer(t, k.c, "contas_pagar", k.lojaA), 409)
}

// B2: a conta mudada enquanto a operação roda fica.
func TestMigracaoGCDesfazerContaAlteradaDuranteAOperacao(t *testing.T) {
	k, ids := comContas(t, "GC Corrida Conta", "9001", "9002")
	tx := k.segurar(t, `UPDATE lancamentos SET valor = valor + 1 WHERE id = $1`, ids["9001"])
	r := k.pedirDesfazer(t, k.c, "contas_receber", k.lojaA)
	expect(t, r, 202)
	k.esperarTrava(t, "lancamentos", 1)
	if err := tx.Commit(context.Background()); err != nil {
		t.Fatal(err)
	}
	pr := progressoDe(k.terminou(t, r.M()["id"].(string)), "contas_receber")
	if k.texto(t, sqlContaViva, ids["9001"]) != "true" || k.texto(t, sqlContaViva, ids["9002"]) != "false" || pr["criados"].(float64) != 1 || pr["ignorados"].(float64) != 1 {
		t.Fatalf("a conta alterada devia ficar: %v", pr)
	}
}

// B2: anexo gravado enquanto a conta é excluída espera e é recusado, em vez de ficar solto.
func TestMigracaoGCAnexoEsperaOContaExcluida(t *testing.T) {
	k, ids := comContas(t, "GC Corrida Anexo", "9001")
	tx := k.segurar(t, `UPDATE lancamentos SET deleted_at = now() WHERE id = $1`, ids["9001"])
	fim := make(chan error, 1)
	go func() {
		_, err := k.h.db.Sys.Exec(context.Background(), `INSERT INTO anexos (id, tenant_id, entidade, entidade_id, nome, mime, tamanho, storage_key)
			VALUES (gen_random_uuid(), $1, 'lancamento', $2, 'recibo.pdf', 'application/pdf', 1, 'x')`, k.tenant, ids["9001"])
		fim <- err
	}()
	var err error
	terminouAntes := false
	dbtest.Esperar(t, func() bool {
		select {
		case err = <-fim:
			terminouAntes = true
			return true
		default:
			return k.contar(t, `SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock' AND query ILIKE '%INSERT INTO anexos%' AND $1::text <> ''`) > 0
		}
	}, 60*time.Second, func() string { return "o anexo não esperou nem terminou" })
	if terminouAntes {
		t.Fatalf("o anexo não esperou a exclusão da conta: %v", err)
	}
	if err := tx.Commit(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := <-fim; err == nil {
		t.Fatal("o anexo ficou ligado a uma conta excluída")
	}
}

// B3: o produto que se mexeu enquanto a operação roda fica, com o saldo inteiro.
func TestMigracaoGCDesfazerEstoqueMovimentadoDuranteAOperacao(t *testing.T) {
	k := comEstoque(t, "GC Corrida Estoque")
	camiseta := k.itemID(t, "Camiseta Básica", "")
	tx := k.segurar(t, sqlSomaSaldo, camiseta, k.lojaA)
	if _, err := tx.Exec(context.Background(), sqlMovimentoExtra, camiseta, k.lojaA, "ajuste"); err != nil {
		t.Fatal(err)
	}
	r := k.pedirDesfazer(t, k.c, "estoque", k.lojaA)
	expect(t, r, 202)
	k.esperarTrava(t, "item_lojas", 1)
	if err := tx.Commit(context.Background()); err != nil {
		t.Fatal(err)
	}
	pr := progressoDe(k.terminou(t, r.M()["id"].(string)), "estoque")
	if s := k.saldo(t, k.lojaA, "Camiseta Básica", ""); s != "15" || pr["criados"].(float64) != 1 || pr["ignorados"].(float64) != 1 {
		t.Fatalf("o produto movimentado devia ficar: saldo %s, %v", s, pr)
	}
}

// B4: contagem fechada sem diferença e contagem aberta mantêm o produto.
func TestMigracaoGCDesfazerProdutoContado(t *testing.T) {
	k := comEstoque(t, "GC Desfaz Contado")
	camiseta, blusao := k.itemID(t, "Camiseta Básica", ""), k.itemID(t, "Blusão Moletom", "Creme")
	x := cenarioContagem{h: k.h, c: k.c}
	fechada := x.abrir(t, "Prateleira 1")
	expect(t, x.ler(t, k.c, fechada, camiseta, "10", nil), 201)
	expect(t, k.c.do("POST", "/v1/contagens/"+fechada+"/fechar", map[string]any{}), 200)
	aberta := x.abrir(t, "Prateleira 2")
	expect(t, x.ler(t, k.c, aberta, blusao, "3", nil), 201)

	m := k.mantidos(t, "estoque", k.lojaA)
	mantem(t, m, camiseta, "Contado")
	mantem(t, m, blusao, "Contado")
	r := k.pedirDesfazer(t, k.c, "estoque", k.lojaA)
	expect(t, r, 202)
	k.terminou(t, r.M()["id"].(string))
	expect(t, k.c.do("POST", "/v1/contagens/"+aberta+"/fechar", map[string]any{}), 200)
	if a, b := k.saldo(t, k.lojaA, "Camiseta Básica", ""), k.saldo(t, k.lojaA, "Blusão Moletom", "Creme"); a != "10" || b != "3" {
		t.Fatalf("saldos das contagens: camiseta %s, blusão %s", a, b)
	}
}

// N2, N3, N4 e as recusas do estoque.
func TestMigracaoGCDesfazerEstoqueRecusas(t *testing.T) {
	k := comEstoque(t, "GC Desfaz Recusas")
	camiseta := k.itemID(t, "Camiseta Básica", "")
	prova := func(trecho, muda, volta string, args ...any) {
		t.Helper()
		k.sql(t, muda, args...)
		mantem(t, k.mantidos(t, "estoque", k.lojaA), camiseta, trecho)
		k.sql(t, volta, camiseta)
		if m := k.mantidos(t, "estoque", k.lojaA); m[camiseta] != "" {
			t.Fatalf("depois de voltar (%s): %q", trecho, m[camiseta])
		}
	}
	prova("deixou de ter estoque", `UPDATE itens SET possui_variacoes = true WHERE id = $1`, `UPDATE itens SET possui_variacoes = false WHERE id = $1`, camiseta)
	prova("lote", `UPDATE itens SET controla_lote = true WHERE id = $1`, `UPDATE itens SET controla_lote = false WHERE id = $1`, camiseta)
	prova("Custo reavaliado", `INSERT INTO custo_historico (id, tenant_id, loja_id, item_id, custo_depois, origem, motivo) VALUES (gen_random_uuid(), $1, $2, $3, 33, 'reavaliacao', 'Acordo com o fornecedor')`,
		`DELETE FROM custo_historico WHERE item_id = $1 AND origem = 'reavaliacao'`, k.tenant, k.lojaA, camiseta)
	prova("Saldo da loja diferente", `UPDATE item_lojas SET atual = 8 WHERE item_id = $1 AND loja_id = $2`, `UPDATE item_lojas SET atual = 10 WHERE item_id = $1`, camiseta, k.lojaA)
	prova("Período de estoque fechado", `INSERT INTO periodo_bloqueios (tenant_id, area, bloqueado_ate) VALUES ($1, 'estoque', '2099-01-01')`,
		`DELETE FROM periodo_bloqueios WHERE area = 'estoque' AND $1::uuid IS NOT NULL`, k.tenant)

	// o custo que vem da origem volta a valer na nova importação
	custo := `SELECT custo_medio::float8::text FROM item_lojas WHERE item_id = $1 AND loja_id = $2`
	if k.texto(t, custo, camiseta, k.lojaA) == "22" {
		t.Fatal("o cenário precisa de outro custo antes")
	}
	k.desfazer(t, "estoque", k.lojaA)
	k.f.set("relatorios/estoque?loja_id=10", map[string]any{"produto_id": "320", "nome": "Camiseta Básica", "variacao": nil, "estoque": 12, "valor_custo": 22})
	concluiu(t, k.rodarCom(t, []string{"estoque"}, map[string]any{}))
	if c := k.texto(t, custo, camiseta, k.lojaA); c != "22" {
		t.Fatalf("custo depois de importar de novo: %s", c)
	}

	// saldo lançado por planilha depois de um desfazer não é da importação pela API
	k.desfazer(t, "estoque", k.lojaA)
	k.sql(t, sqlMovimentoExtra, camiseta, k.lojaA, "migracao")
	k.sql(t, sqlSomaSaldo, camiseta, k.lojaA)
	if p := k.previaDesfazer(t, k.c, "estoque", k.lojaA); p["total"].(float64) != 0 {
		t.Fatalf("saldo de planilha: %v", p)
	}
}

// N5 e N6: cada ligação, sozinha e sem tocar a conta, mantém a conta.
func TestMigracaoGCDesfazerContasRecusas(t *testing.T) {
	k, id := comContas(t, "GC Desfaz Ligadas", "9001", "9002", "9003", "9004", "9005", "9006", "9007")
	k.sql(t, `INSERT INTO cheques (tenant_id, loja_id, cliente_id, lancamento_id, numero, banco, emitente, valor, bom_para)
		SELECT tenant_id, loja_id, pessoa_id, id, '1', '001', 'Emitente', 50, current_date FROM lancamentos WHERE id = $1`, id["9001"])
	k.sql(t, `INSERT INTO anexos (id, tenant_id, entidade, entidade_id, nome, mime, tamanho, storage_key) VALUES (gen_random_uuid(), $1, 'lancamento', $2, 'a.pdf', 'application/pdf', 1, 'x')`, k.tenant, id["9002"])
	k.sql(t, `INSERT INTO anotacoes (id, tenant_id, entidade, entidade_id, texto) VALUES (gen_random_uuid(), $1, 'lancamento', $2, 'Cobrar')`, k.tenant, id["9003"])
	k.sql(t, `INSERT INTO agenda_itens (tenant_id, tipo, titulo, inicio, dono_id, origem_tipo, origem_id)
		SELECT $1, 'tarefa', 'Cobrar', now(), criado_por, 'lancamento', $2 FROM migracao_gc_execucoes WHERE tenant_id = $1 AND tipo = 'migracao' LIMIT 1`, k.tenant, id["9004"])
	k.sql(t, `INSERT INTO aprovacoes (id, tenant_id, loja_id, tipo, alvo_id, valor) VALUES (gen_random_uuid(), $1, $2, 'pagamento', $3, 50)`, k.tenant, k.lojaA, id["9005"])
	k.sql(t, `UPDATE lancamentos SET cancelado_em = now() WHERE id = $1`, id["9006"])

	m := k.mantidos(t, "contas_receber", k.lojaA)
	for codigo, trecho := range map[string]string{"9001": "cheque", "9002": "anexo", "9003": "anotação", "9004": "agenda", "9005": "aprovação", "9006": "Cancelada"} {
		mantem(t, m, id[codigo], trecho)
	}
	if m[id["9007"]] != "" {
		t.Fatalf("a conta intocada pode ser desfeita: %q", m[id["9007"]])
	}
	k.sql(t, `INSERT INTO periodo_bloqueios (tenant_id, area, bloqueado_ate) VALUES ($1, 'financeiro', '2099-01-01')`, k.tenant)
	mantem(t, k.mantidos(t, "contas_receber", k.lojaA), id["9007"], "período")
}

// N1 e permissões: a prévia pede «ver» e respeita o escopo; desfazer pede «excluir» (contas) e «zerar» (estoque).
func TestMigracaoGCDesfazerPermissoes(t *testing.T) {
	k, _ := comContas(t, "GC Desfaz Permissoes", "9001")
	previa := rotaDesfazer + "/previa?recurso=contas_receber&loja_id=" + k.lojaA
	semVer := usuarioComLojas(t, k.h, k.c, "GC Sem Ver", []string{"migracao.executar", "financeiro.receber.criar", "financeiro.receber.excluir"}, []string{k.lojaA})
	expect(t, semVer.do("GET", previa, nil), 403)
	semExcluir := usuarioComLojas(t, k.h, k.c, "GC Sem Excluir", []string{"migracao.executar", "financeiro.receber.criar", "financeiro.receber.ver"}, []string{k.lojaA})
	expect(t, semExcluir.do("GET", previa, nil), 200)
	expect(t, k.pedirDesfazer(t, semExcluir, "contas_receber", k.lojaA), 403)
	semZerar := usuarioComLojas(t, k.h, k.c, "GC Sem Zerar", []string{"migracao.executar", "estoque.ajustes.criar"}, []string{k.lojaA})
	expect(t, k.pedirDesfazer(t, semZerar, "estoque", k.lojaA), 403)

	// fora do escopo de registros: a conta é contada como mantida, sem número, valor ou descrição
	uid := k.texto(t, `SELECT id::text FROM users WHERE tenant_id = $1 AND nome = 'Usuário GC Sem Excluir'`, k.tenant)
	k.sql(t, `INSERT INTO escopos_registro (tenant_id, sujeito_tipo, sujeito_id, dominio, operacao, nivel, papel_regra) VALUES ($1, 'usuario', $2, 'receber', '*', 'nada', 'concede')`, k.tenant, uid)
	k.sql(t, `UPDATE acesso_config SET modo = '{"financeiro":"ativo"}'::jsonb WHERE tenant_id = $1`, k.tenant)
	r := semExcluir.do("GET", previa, nil)
	expect(t, r, 200)
	p := r.M()
	if p["desfazer"].(float64) != 0 || p["nao_desfazer"].(float64) != 1 || len(p["bloqueados"].([]any)) != 0 || strings.Contains(string(r.Body), "Venda a prazo") {
		t.Fatalf("fora do escopo: %s", r.Body)
	}
}

// N6: retomar, cancelar e a retomada recusada depois de uma importação nova.
func TestMigracaoGCDesfazerRetomarECancelar(t *testing.T) {
	k, ids := comContas(t, "GC Desfaz Retomar", "9001", "9002")
	parada := func() string {
		return k.texto(t, `INSERT INTO migracao_gc_execucoes (tenant_id, tipo, status, recursos, resultado, created_at)
			VALUES ($1, 'desfazer', 'interrompida', '{contas_receber}', jsonb_build_object('loja_id', $2::text, 'loja', 'Matriz', 'motivo', 'x'), now() - interval '1 hour') RETURNING id::text`, k.tenant, k.lojaA)
	}
	velha := parada()
	expect(t, k.c.do("POST", rotaDesfazimentos+velha+"/retomar", map[string]any{}), 409) // a importação do cenário veio depois
	k.sql(t, `UPDATE migracao_gc_execucoes SET created_at = now() - interval '2 hours' WHERE tenant_id = $1 AND tipo = 'migracao'`, k.tenant)

	tx := k.segurar(t, `SELECT 1 FROM lancamentos WHERE id = $1 FOR UPDATE`, ids["9001"])
	expect(t, k.c.do("POST", rotaDesfazimentos+velha+"/retomar", map[string]any{}), 202)
	k.esperarTrava(t, "lancamentos", 1)
	expect(t, k.c.do("POST", rotaDesfazimentos+velha+"/cancelar", map[string]any{}), 200)
	if err := tx.Commit(context.Background()); err != nil {
		t.Fatal(err)
	}
	if m := k.terminou(t, velha); m["status"] != "cancelada" {
		t.Fatalf("cancelamento: %v", m)
	}
	if k.texto(t, sqlContaViva, ids["9001"]) != "false" {
		t.Fatal("o bloco em andamento termina antes de cancelar")
	}
}

// N6: a conferência das contas conta na loja em que a conta está, não só na de origem.
func TestMigracaoGCConferenciaContaMudadaDeLoja(t *testing.T) {
	k, ids := comContas(t, "GC Conta Outra Loja", "9001")
	k.sql(t, `UPDATE lancamentos SET loja_id = $2 WHERE id = $1`, ids["9001"], k.lojaB)
	if l := linhaConf(k.conferirAgora(t), "contas_receber_aberto_qtd:10"); l == nil || l["estado"] == "ok" {
		t.Fatalf("a conta mudada de loja devia aparecer: %v", l)
	}
}
