package app_test

import (
	"context"
	"strings"
	"testing"
)

// GC-71: o que o ensaio com a conta real do GestãoClick mostrou. Os dados são inventados.

// O financeiro quitado vem inteiro com «Histórico a partir de» em branco, e o pago com vencimento futuro continua vindo com a
// data preenchida. O GestãoClick falso responde como o real: sem as duas datas, só o mês atual.
func TestMigracaoGCEnsaioFinanceiroQuitadoVemInteiro(t *testing.T) {
	k := novoCenarioGC(t, "GC Quitados")
	quitado := func(id, venc string) map[string]any {
		return map[string]any{"id": id, "codigo": "Q" + id, "descricao": "Conta paga", "valor_total": "10.00", "liquidado": "1",
			"data_vencimento": venc, "data_liquidacao": "2020-03-10", "loja_id": "10"}
	}
	for _, rec := range []string{"recebimentos", "pagamentos"} {
		k.f.set(rec+"?loja_id=10?liquidado=pg", quitado(rec+"1", "2020-03-10"), quitado(rec+"2", "2060-01-15"))
	}
	k.conectar(t)
	recursos := []string{"recebimentos_quitados", "pagamentos_quitados"}
	r := k.c.do("POST", "/v1/migracao-gestaoclick/api/previa", map[string]any{"recursos": recursos})
	expect(t, r, 200)
	var pv struct {
		Recursos []struct {
			Total int `json:"total"`
		} `json:"recursos"`
	}
	r.JSON(&pv)
	if len(pv.Recursos) != 2 || pv.Recursos[0].Total != 2 || pv.Recursos[1].Total != 2 {
		t.Fatalf("a prévia deveria contar tudo: %s", r.Body)
	}
	r = k.c.do("GET", "/v1/migracao-gestaoclick/api/contagens?recursos=recebimentos_quitados,pagamentos_quitados", nil)
	expect(t, r, 200)
	for _, x := range r.M()["totais"].([]any) {
		if x.(map[string]any)["total"].(float64) != 2 {
			t.Fatalf("contagem: %s", r.Body)
		}
	}
	x := k.rodar(t, recursos, "")
	concluiu(t, x)
	k.checar(t, `SELECT count(*) FROM migracao_gc_historico WHERE tenant_id = $1 AND tipo IN ('recebimento', 'pagamento')`, 4)

	// com a data inicial, o fim continua distante
	y := k.rodar(t, recursos, "2030-01-01")
	concluiu(t, y)
	if p := progressoDe(y, "pagamentos_quitados"); p["lidos"].(float64) != 1 || p["ignorados"].(float64) != 1 {
		t.Fatalf("com «Histórico a partir de»: %v", p)
	}
}

// Campo extra obrigatório nos lançamentos: a migração não tem como preencher, e a prévia diz qual campo tornar opcional.
func TestMigracaoGCEnsaioCampoExtraObrigatorio(t *testing.T) {
	k := novoCenarioGC(t, "GC Campo Extra")
	expect(t, k.c.do("POST", "/v1/campos-extras", map[string]any{"entidade": "lancamento", "nome": "Contrato", "tipo": "texto", "obrigatorio": true}), 201)
	k.conectar(t)
	r := k.c.do("POST", "/v1/migracao-gestaoclick/api/execucoes", map[string]any{"recursos": []string{"contas_receber"}})
	quer := "há campo extra obrigatório nos lançamentos (contas a receber): Contrato. Torne o campo opcional em Financeiro › Campos extras."
	if r.Status != 422 || !strings.Contains(string(r.Body), quer) {
		t.Fatalf("campo extra: %d %s", r.Status, r.Body)
	}
}

// Loja sem conta bancária: a prévia aponta a loja e o início é recusado, em vez de cada conta falhar na execução.
func TestMigracaoGCEnsaioLojaSemContaBancaria(t *testing.T) {
	k := novoCenarioGC(t, "GC Sem Conta")
	if _, err := k.h.db.Sys.Exec(context.Background(), `DELETE FROM conta_bancaria_lojas WHERE tenant_id = $1 AND loja_id = $2`, k.tenant, k.lojaB); err != nil {
		t.Fatal(err)
	}
	k.conectar(t)
	recursos := []string{"contas_receber", "contas_pagar"}
	type previa struct {
		Impedimentos []struct {
			LojaID   string `json:"loja_id"`
			Onde     string `json:"onde"`
			Mensagem string `json:"mensagem"`
		} `json:"impedimentos"`
	}
	gerar := func(opcoes map[string]any) (previa, string) {
		t.Helper()
		r := k.c.do("POST", "/v1/migracao-gestaoclick/api/previa", map[string]any{"recursos": recursos, "opcoes": opcoes})
		expect(t, r, 200)
		var p previa
		r.JSON(&p)
		return p, string(r.Body)
	}
	p, corpo := gerar(map[string]any{})
	if len(p.Impedimentos) != 1 || p.Impedimentos[0].LojaID != k.lojaB || p.Impedimentos[0].Onde != "contas" ||
		!strings.Contains(p.Impedimentos[0].Mensagem, "RDM") || !strings.Contains(p.Impedimentos[0].Mensagem, "Financeiro › Contas bancárias") {
		t.Fatalf("prévia: %s", corpo)
	}
	r := k.c.do("POST", "/v1/migracao-gestaoclick/api/execucoes", map[string]any{"recursos": recursos})
	if r.Status != 422 || !strings.Contains(string(r.Body), "Loja «RDM»: nenhuma conta bancária vinculada") {
		t.Fatalf("início sem conta: %d %s", r.Status, r.Body)
	}
	k.checar(t, `SELECT count(*) FROM migracao_gc_execucoes WHERE tenant_id = $1 AND tipo = 'migracao'`, 0)
	ag, _ := novoAgente(t, k.h, k.c, "Agente do ensaio")
	if _, motivo := aprovada(t, k.c, ag, "iniciar_migracao_gestaoclick_api", map[string]any{"recursos": recursos}); !strings.Contains(motivo, "RDM") {
		t.Fatalf("MCP sem conta: %q", motivo)
	}
	// conta inativa não serve; vinculada uma ativa, a prévia guardada já sai liberada, sem gerar outra
	if _, err := k.h.db.Sys.Exec(context.Background(), `INSERT INTO conta_bancaria_lojas (tenant_id, conta_id, loja_id)
		SELECT tenant_id, id, $2 FROM contas_bancarias WHERE tenant_id = $1`, k.tenant, k.lojaB); err != nil {
		t.Fatal(err)
	}
	ler := func() (p previa, corpo string) {
		t.Helper()
		r := k.c.do("GET", "/v1/migracao-gestaoclick/api/previa", nil)
		expect(t, r, 200)
		r.JSON(&p)
		return p, string(r.Body)
	}
	if p, corpo = ler(); len(p.Impedimentos) != 0 {
		t.Fatalf("a prévia guardada deveria acompanhar o cadastro: %s", corpo)
	}
	if _, err := k.h.db.Sys.Exec(context.Background(), `UPDATE contas_bancarias SET ativo = false WHERE tenant_id = $1`, k.tenant); err != nil {
		t.Fatal(err)
	}
	if p, corpo = ler(); len(p.Impedimentos) != 2 || p.Impedimentos[0].Onde != "contas" {
		t.Fatalf("conta inativa (as duas lojas): %s", corpo)
	}
	for _, sql := range []string{`UPDATE contas_bancarias SET ativo = true WHERE tenant_id = $1`,
		`DELETE FROM conta_bancaria_lojas WHERE tenant_id = $1 AND loja_id = '` + k.lojaB + `'`} {
		if _, err := k.h.db.Sys.Exec(context.Background(), sql, k.tenant); err != nil {
			t.Fatal(err)
		}
	}
	// o que não depende da conta continua saindo
	concluiu(t, k.rodar(t, []string{"clientes"}, ""))

	// conta escolhida que não atende a loja
	var conta string
	if err := k.h.db.Sys.QueryRow(context.Background(), `SELECT id::text FROM contas_bancarias WHERE tenant_id = $1 LIMIT 1`, k.tenant).Scan(&conta); err != nil {
		t.Fatal(err)
	}
	if p, corpo = gerar(map[string]any{"conta_bancaria_id": conta}); len(p.Impedimentos) != 1 || !strings.Contains(p.Impedimentos[0].Mensagem, "escolhida") {
		t.Fatalf("conta escolhida: %s", corpo)
	}

	// sem forma de pagamento e sem a conta do plano
	if _, err := k.h.db.Sys.Exec(context.Background(), `INSERT INTO conta_bancaria_lojas (tenant_id, conta_id, loja_id) VALUES ($1, $2, $3)`, k.tenant, conta, k.lojaB); err != nil {
		t.Fatal(err)
	}
	if p, corpo = gerar(map[string]any{}); len(p.Impedimentos) != 0 {
		t.Fatalf("com a conta vinculada: %s", corpo)
	}
	if _, err := k.h.db.Sys.Exec(context.Background(), `UPDATE plano_contas SET ativo = false WHERE tenant_id = $1 AND codigo = '1.2.2'`, k.tenant); err != nil {
		t.Fatal(err)
	}
	if p, corpo = gerar(map[string]any{}); len(p.Impedimentos) != 2 || p.Impedimentos[0].Onde != "plano" {
		t.Fatalf("sem a conta do plano (uma por loja): %s", corpo)
	}
	if _, err := k.h.db.Sys.Exec(context.Background(), `UPDATE formas_pagamento SET ativo = false WHERE tenant_id = $1`, k.tenant); err != nil {
		t.Fatal(err)
	}
	if p, corpo = gerar(map[string]any{}); len(p.Impedimentos) != 4 || p.Impedimentos[0].Onde != "formas" {
		t.Fatalf("sem forma de pagamento (por loja e lado): %s", corpo)
	}
}
