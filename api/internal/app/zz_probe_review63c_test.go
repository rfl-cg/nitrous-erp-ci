package app_test

import "testing"

// sonda da revisão (re-check 2): linha em embalagem sem tabela escolhida na loja com preço próprio. Dados inventados.
func TestZZRev63cEmbalagemSemTabela(t *testing.T) {
	k := novoCenarioGC(t, "GC Sonda Embalagem")
	k.f.catalogoDeDuasLojas()
	k.conectar(t)
	concluiu(t, k.rodarCom(t, []string{"produtos"}, nil))
	lata := k.idDe(t, `SELECT id::text FROM itens WHERE tenant_id = $1 AND codigo = 'REF01' AND deleted_at IS NULL`)
	expect(t, k.c.do("POST", "/v1/produtos/"+lata+"/embalagens", emb("Fardo com 10", "FD", "10", "", map[string]any{"uso": "ambos"})), 201)
	id := embalagensDe(t, k.c, lata)[0]["id"].(string)
	cli := k.c.do("POST", "/v1/clientes", map[string]any{"nome": "Cliente Sonda", "tipo_pessoa": "PF"})
	expect(t, cli, 201)
	naRDM := k.naLoja(t, k.lojaB)
	for nome, extra := range map[string]map[string]any{"unidade": {}, "fardo": {"embalagem_id": id}} {
		linha := map[string]any{"item_id": lata, "quantidade": "1"}
		for c, v := range extra {
			linha[c] = v
		}
		r := naRDM.do("POST", "/v1/orcamentos", map[string]any{"cliente_id": cli.M()["id"], "data": diaRelogio(0), "condicao": "avista", "itens": []map[string]any{linha}})
		expect(t, r, 201)
		l := r.M()["itens"].([]any)[0].(map[string]any)
		t.Logf("SONDA %s: valor_unit=%v embalagem_valor=%v total=%v", nome, l["valor_unit"], l["embalagem_valor"], r.M()["total"])
		igualPreco(t, "preço unitário na RDM ("+nome+")", l["valor_unit"], "32.00")
	}
}
