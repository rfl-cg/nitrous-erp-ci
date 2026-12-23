package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

// Reproduções da revisão da S-04 (não vão para o branch da tarefa).
func TestRevisaoS04Furos(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "Rev S04 Furos")

	// orçamento na B com um anexo
	r := x.adminB.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Cliente da B"})
	expect(t, r, 201)
	cli := r.M()["id"].(string)
	r = x.adminB.do("POST", "/v1/servicos", map[string]any{"nome": "Serviço B", "custo": "10", "valor_venda": "50,00", "lojas": []map[string]any{{"loja_id": x.lojaB}}})
	expect(t, r, 201)
	srv := r.M()["id"].(string)
	r = x.adminB.do("POST", "/v1/orcamentos", map[string]any{"cliente_id": cli, "data": "2026-11-08", "itens": []map[string]any{{"item_id": srv, "quantidade": "1"}}})
	expect(t, r, 201)
	orc := r.M()["id"].(string)
	r = x.adminB.upload("/v1/anexos?entidade=pedido&entidade_id="+orc, "contrato-b.txt", []byte("segredo da loja B"))
	expect(t, r, 201)
	anexo := r.M()["id"].(string)

	ehProblema403(t, x.soA.do("GET", "/v1/orcamentos/"+orc, nil), "controle: ver orçamento da B")
	if r := x.soA.do("GET", "/v1/anexos?entidade=pedido&entidade_id="+orc, nil); r.Status != 403 {
		t.Errorf("FURO anexos: listar anexos do orçamento da B -> %d %s", r.Status, r.Body)
	}
	if r := x.soA.do("GET", "/v1/anexos/"+anexo, nil); r.Status != 403 {
		t.Errorf("FURO anexos: baixar anexo do orçamento da B -> %d %.80s", r.Status, r.Body)
	}
	if r := x.soA.upload("/v1/anexos?entidade=pedido&entidade_id="+orc, "intruso.txt", []byte("x")); r.Status != 403 {
		t.Errorf("FURO anexos: enviar anexo ao orçamento da B -> %d %s", r.Status, r.Body)
	}

	// NF-e em rascunho na B
	xf := montarFiscal(t, x.admin)
	nfe := novaNFe(t, x.admin, xf, nil)
	nid := nfe["id"].(string)
	if err := h.db.SysTx(context.Background(), func(tx pgx.Tx) error {
		_, err := tx.Exec(context.Background(), `UPDATE notas_fiscais SET loja_id = $2 WHERE id = $1`, nid, x.lojaB)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	ehProblema403(t, x.soA.do("GET", "/v1/fiscal/nfe/"+nid, nil), "controle: ver NF-e da B")
	// XML: grava um XML como se fosse autorizado
	if err := h.db.SysTx(context.Background(), func(tx pgx.Tx) error {
		_, err := tx.Exec(context.Background(), `UPDATE notas_fiscais SET xml = '<nfeProc>CPF-DO-CLIENTE-DA-B</nfeProc>' WHERE id = $1`, nid)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if r := x.soA.do("GET", "/v1/fiscal/nfe/"+nid+"/xml", nil); r.Status != 403 {
		t.Errorf("FURO fiscal: baixar XML da NF-e da B -> %d %.80s", r.Status, r.Body)
	}
	if err := h.db.SysTx(context.Background(), func(tx pgx.Tx) error {
		_, err := tx.Exec(context.Background(), `UPDATE notas_fiscais SET xml = NULL WHERE id = $1`, nid)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if r := x.soA.do("POST", "/v1/fiscal/nfe/excluir", map[string]any{"ids": []string{nid}}); r.Status != 403 {
		t.Errorf("FURO fiscal: excluir rascunho da NF-e da B -> %d %s", r.Status, r.Body)
	}
	if r := x.adminB.do("GET", "/v1/fiscal/nfe/"+nid, nil); r.Status != 200 {
		t.Errorf("FURO fiscal: a NF-e da B sumiu depois da exclusão por quem só tem a A -> %d", r.Status)
	}

	// cotação na B
	fb := fornecedor(t, x.adminB, "04221987000125", "Espumil")
	r = x.adminB.do("POST", "/v1/cotacoes", map[string]any{"data": "2026-11-05",
		"fornecedores": []map[string]any{{"fornecedor_id": fb, "email": "vendas@espumil.test"}},
		"itens":        []map[string]any{{"item_id": xf.arroz, "quantidade": "4"}}})
	if r.Status == 201 {
		cot := r.M()["id"].(string)
		ehProblema403(t, x.soA.do("GET", "/v1/cotacoes/"+cot, nil), "controle: ver cotação da B")
		if r := x.soA.do("POST", "/v1/cotacoes/excluir", map[string]any{"ids": []string{cot}}); r.Status != 403 || strings.Contains(string(r.Body), `"afetados":1`) {
			t.Errorf("FURO estoque: excluir cotação da B -> %d %s", r.Status, r.Body)
		}
		if r := x.adminB.do("GET", "/v1/cotacoes/"+cot, nil); r.Status != 200 {
			t.Errorf("FURO estoque: a cotação da B sumiu -> %d", r.Status)
		}
	} else {
		t.Logf("cotação não criada: %d %s", r.Status, r.Body)
	}

	// transferência entre contas na B
	var din string
	for _, f := range lista(t, x.adminB, "/v1/financeiro/formas-pagamento") {
		if f["tipo"] == "dinheiro" {
			din = f["id"].(string)
		}
	}
	r = x.admin.do("POST", "/v1/financeiro/contas-bancarias", map[string]any{"nome": "Caixa B1", "saldo_inicial": "777,00", "loja_ids": []string{x.lojaB}})
	expect(t, r, 201)
	c1 := r.M()["id"].(string)
	r = x.admin.do("POST", "/v1/financeiro/contas-bancarias", map[string]any{"nome": "Caixa B2", "loja_ids": []string{x.lojaB}})
	expect(t, r, 201)
	c2 := r.M()["id"].(string)
	r = x.adminB.do("POST", "/v1/financeiro/transferencias", map[string]any{"conta_origem_id": c1, "conta_destino_id": c2, "valor": "50,00", "forma_pagamento_id": din})
	expect(t, r, 201)
	tid := r.M()["id"].(string)
	if r := x.soA.do("DELETE", "/v1/financeiro/transferencias/"+tid, nil); r.Status != 403 {
		t.Errorf("FURO financeiro: desfazer transferência entre contas da B -> %d %s", r.Status, r.Body)
	}

	// resumo financeiro mostra as contas (e o saldo) só da B
	r = x.soA.do("GET", "/v1/financeiro/resumo", nil)
	if strings.Contains(string(r.Body), "Caixa B1") {
		t.Errorf("FURO financeiro: o resumo de quem só tem a A mostra a conta só da B: %.400s", r.Body)
	}
	var contas map[string]any
	x.soA.do("GET", "/v1/financeiro/contas-bancarias", nil).JSON(&contas)
	if strings.Contains(stringify(contas), "Caixa B1") {
		t.Errorf("controle: a lista de contas mostrou a conta só da B")
	}
}

func stringify(v any) string {
	var b strings.Builder
	var walk func(any)
	walk = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			for _, y := range x {
				walk(y)
			}
		case []any:
			for _, y := range x {
				walk(y)
			}
		case string:
			b.WriteString(x + "|")
		}
	}
	walk(v)
	return b.String()
}

// Salvar o produto sem a loja B no corpo apaga a linha de item_lojas da B (com o saldo), sem movimento.
func TestRevisaoS04ItemLojas(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "Rev S04 Item")
	b := carregarBase(t, x.admin)
	body := produto(b, "Feijão S04", nil)
	body["lojas"] = []map[string]any{{"loja_id": x.lojaA, "atual": "5"}, {"loja_id": x.lojaB, "atual": "40"}}
	r := x.admin.do("POST", "/v1/produtos", body)
	expect(t, r, 201)
	prod := r.M()["id"].(string)
	saldoB := func() any {
		var it map[string]any
		x.admin.do("GET", "/v1/produtos/"+prod, nil).JSON(&it)
		for _, l := range it["lojas"].([]any) {
			if lj := l.(map[string]any); lj["loja_id"] == x.lojaB {
				return lj["atual"]
			}
		}
		return "SEM LINHA DA LOJA B"
	}
	antes := saldoB()
	t.Logf("saldo da B antes: %v", antes)
	body["lojas"] = []map[string]any{{"loja_id": x.lojaA}}
	r = x.soA.do("PUT", "/v1/produtos/"+prod, body)
	t.Logf("PUT de quem só tem a A, sem a B no corpo: %d %.200s", r.Status, r.Body)
	if s := saldoB(); s != antes || s == "SEM LINHA DA LOJA B" {
		t.Errorf("FURO itens: o saldo da loja B mudou para %v depois do PUT de quem só tem a A", s)
	}
	var movs map[string]any
	x.admin.do("GET", "/v1/produtos/"+prod+"/movimentacoes?loja_id="+x.lojaB, nil).JSON(&movs)
	t.Logf("movimentações da B: %.300v", movs)
}
