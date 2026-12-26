package app_test

import "testing"

// Throwaway review probes (gestaoclick-63). Invented data only. Each asserts the DESIRED behaviour, so a failure is a finding.

func TestProbe63Telefone(t *testing.T) {
	k := novoCenarioGC(t, "Probe Fone")
	k.f.set("clientes", map[string]any{"id": "101", "tipo_pessoa": "PF", "nome": "Cliente Dois Fones", "ativo": "1", "telefone": "(75) 99999-0001 / (75) 99999-0002"})
	k.f.set("recebimentos?loja_id=10?liquidado=ab", map[string]any{"id": "1", "codigo": "R1", "descricao": "Venda", "valor_total": "100.00", "cliente_id": "101", "liquidado": "0", "data_vencimento": diaRelogio(5), "loja_id": "10"})
	k.conectar(t)
	x := k.rodarCom(t, []string{"clientes"}, nil)
	y := k.rodarCom(t, []string{"contas_receber"}, nil)
	rel := k.c.do("GET", "/v1/migracao-gestaoclick/api/execucoes/"+x["id"].(string)+"/relatorio", nil)
	rely := k.c.do("GET", "/v1/migracao-gestaoclick/api/execucoes/"+y["id"].(string)+"/relatorio", nil)
	if n := k.contar(t, `SELECT count(*) FROM pessoas WHERE tenant_id = $1 AND papel = 'cliente'`); n != 1 {
		t.Errorf("B1 client with two phones: %d imported; report: %s", n, rel.Body)
	}
	if n := k.contar(t, `SELECT count(*) FROM lancamentos WHERE tenant_id = $1`); n != 1 {
		t.Errorf("B1 open account of that client: %d entered; report: %s", n, rely.Body)
	}
}

func TestProbe63PrecoRDM(t *testing.T) {
	k := novoCenarioGC(t, "Probe Preco")
	k.f.catalogoDeDuasLojas()
	k.conectar(t)
	concluiu(t, k.rodarCom(t, []string{"produtos"}, nil))
	var item, tabela string
	if err := k.h.db.Sys.QueryRow(t.Context(), `SELECT id::text FROM itens WHERE tenant_id = $1 AND codigo = 'REF01'`, k.tenant).Scan(&item); err != nil {
		t.Fatal(err)
	}
	if err := k.h.db.Sys.QueryRow(t.Context(), `SELECT id::text FROM tabelas_preco WHERE tenant_id = $1 AND nome = 'ATACADO - RDM'`, k.tenant).Scan(&tabela); err != nil {
		t.Fatal(err)
	}
	preco := func(loja string) string {
		r := k.c.do("GET", "/v1/precos/resolver?item_id="+item+"&loja_id="+loja, nil)
		expect(t, r, 200)
		return string(r.Body)
	}
	t.Logf("BEFORE luxus=%s", preco(k.lojaA))
	antesB := preco(k.lojaB)
	if m := k.c.do("GET", "/v1/precos/resolver?item_id="+item+"&loja_id="+k.lojaB, nil).M()["valor"]; m != "32.00" && m != "32" {
		t.Errorf("B2 sale in RDM with nothing chosen: %s", antesB)
	}
	// candidate fix with the existing model: RDM table by rules + one general 0% rule
	expect(t, k.c.do("PUT", "/v1/tabelas-preco/"+tabela, map[string]any{"nome": "ATACADO - RDM", "lojas": []string{k.lojaB}, "forma_utilizacao": "regras", "ativo": true}), 200)
	expect(t, k.c.do("POST", "/v1/tabelas-preco/"+tabela+"/regras", map[string]any{"escopo": "geral", "tipo_ajuste": "percentual", "valor": "0"}), 201)
	t.Errorf("FIXCHECK (always printed) rdm=%s | luxus=%s", preco(k.lojaB), preco(k.lojaA))
	concluiu(t, k.rodarCom(t, []string{"produtos"}, nil))
	t.Errorf("FIXCHECK after rerun (always printed) rdm=%s", preco(k.lojaB))
}

func TestProbe63SemMapa(t *testing.T) {
	k := novoCenarioGC(t, "Probe Sem Mapa")
	k.f.catalogoDeDuasLojas()
	// without loja_id the real API returns only the default store
	k.f.set("produtos", k.f.dados["produtos?loja_id=10"]...)
	k.f.set("relatorios/estoque", k.f.dados["relatorios/estoque?loja_id=10"]...)
	expect(t, k.c.do("PUT", "/v1/migracao-gestaoclick/api/conexao", map[string]any{"access_token": gcToken, "secret_access_token": gcSegredo}), 200)
	expect(t, k.c.do("POST", "/v1/migracao-gestaoclick/api/conexao/testar", nil), 200)
	r := k.c.do("POST", "/v1/migracao-gestaoclick/api/execucoes", map[string]any{"recursos": []string{"produtos"}})
	if r.Status != 202 {
		return // refused: good
	}
	x := k.esperar(t, r.M()["id"].(string))
	t.Errorf("B3 products started with NO store mapped: status=%v progress=%v; items=%d with-unit-UN=%d tables=%d", x["status"], x["progresso"],
		k.contar(t, `SELECT count(*) FROM itens WHERE tenant_id = $1 AND pai_id IS NULL AND deleted_at IS NULL`),
		k.contar(t, `SELECT count(*) FROM itens i JOIN unidades u ON u.id = i.unidade_id WHERE i.tenant_id = $1 AND i.pai_id IS NULL AND u.sigla = 'UN'`),
		k.contar(t, `SELECT count(*) FROM tabelas_preco WHERE tenant_id = $1 AND nome LIKE '%RDM' OR tenant_id = $1 AND nome LIKE '%LUXUS'`))
}
