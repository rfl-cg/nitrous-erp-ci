package app_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/db/dbtest"
)

func TestFiscalNumeroImportadoNaoPodeSerReutilizado(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Fiscal Numeração")
	x := montarFiscal(t, c)
	r := c.uploadXMLs("/v1/fiscal/nfe/importar-xml?notas=true", []arquivoXML{{"nota.xml", xmlNFeTeste(cnpjLoja, "Loja", "11444777000161", "Cliente", 1, true)}})
	expect(t, r, 200)
	if r.M()["importadas"] != float64(1) {
		t.Fatalf("importação: %s", r.Body)
	}
	body := notaBody(x, "Venda de mercadoria", map[string]any{"pessoa_id": x.cliente}, "1", "10")
	body["numero"] = 1
	expect(t, c.do("POST", "/v1/fiscal/nfe", body), 422)
	delete(body, "numero")
	r = c.do("POST", "/v1/fiscal/nfe", body)
	expect(t, r, 201)
	if r.M()["numero"] != float64(2) {
		t.Fatalf("reutilizou número importado: %s", r.Body)
	}
	// A garantia também existe no banco, sem passar pelo service.
	_, err := h.db.Sys.Exec(context.Background(), `UPDATE notas_fiscais SET numero=1 WHERE id=$1`, r.M()["id"])
	if err == nil || !strings.Contains(err.Error(), "23505") {
		t.Fatalf("unicidade ausente: %v", err)
	}
}

func TestFiscalPrecisaoAntesDoCalculo(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Fiscal Precisão")
	x := montarFiscal(t, c)
	body := notaBody(x, "Venda de mercadoria", map[string]any{"pessoa_id": x.cliente}, "1.000049", "123.1234567")
	items := body["itens"].([]map[string]any)
	items[0]["frete"], items[0]["desconto"] = "0.005", "0.004"
	body["itens"] = []map[string]any{items[0], items[0]}
	r := c.do("POST", "/v1/fiscal/nfe", body)
	expect(t, r, 201)
	n := r.M()
	var produtos, frete, desc decimal.Decimal
	for _, raw := range n["itens"].([]any) {
		it := raw.(map[string]any)
		q, vu := decimal.RequireFromString(it["quantidade"].(string)), decimal.RequireFromString(it["valor_unit"].(string))
		sub := decimal.RequireFromString(it["subtotal"].(string))
		if !q.Mul(vu).Round(2).Equal(sub) {
			t.Fatalf("subtotal difere dos operandos persistidos: %v", it)
		}
		produtos = produtos.Add(sub)
		frete = frete.Add(decimal.RequireFromString(it["frete"].(string)))
		desc = desc.Add(decimal.RequireFromString(it["desconto"].(string)))
	}
	tot := n["totais"].(map[string]any)
	if tot["frete"] != frete.StringFixed(2) || tot["desconto"] != desc.StringFixed(2) || tot["total"] != produtos.Add(frete).Sub(desc).StringFixed(2) {
		t.Fatalf("totais não somam os itens persistidos: %v", tot)
	}
	items[0]["quantidade"] = "0.00001"
	body["itens"] = items
	expect(t, c.do("POST", "/v1/fiscal/nfe", body), 422)
	items[0]["quantidade"], items[0]["valor_unit"] = "10000000000", "1"
	expect(t, c.do("POST", "/v1/fiscal/nfe", body), 422)
	items[0]["quantidade"], items[0]["valor_unit"] = "9999999999", "1000"
	expect(t, c.do("POST", "/v1/fiscal/nfe", body), 422)
}

func TestFiscalGrupoECFOPPersistemAoReabrir(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Fiscal Reabrir")
	x := montarFiscal(t, c)
	body := notaBody(x, "Venda de mercadoria", map[string]any{"pessoa_id": x.cliente}, "1", "10")
	item := body["itens"].([]map[string]any)[0]
	gid := x.grupo["Venda balcão"]
	item["grupo_id"], item["cfop"] = gid, "5103"
	r := c.do("POST", "/v1/fiscal/nfe", body)
	expect(t, r, 201)
	id := r.M()["id"].(string)
	_, err := h.db.Sys.Exec(context.Background(), `UPDATE fiscal_grupos SET nome='Grupo renomeado' WHERE id=$1`, gid)
	if err != nil {
		t.Fatal(err)
	}
	r = c.do("GET", "/v1/fiscal/nfe/"+id, nil)
	expect(t, r, 200)
	it := r.M()["itens"].([]any)[0].(map[string]any)
	if it["grupo_id"] != gid || it["cfop"] != "5103" {
		t.Fatalf("reabrir perdeu substituições: %v", it)
	}
	// Repete o ciclo que o formulário usa para salvar o rascunho carregado.
	item["grupo_id"], item["cfop"] = it["grupo_id"], it["cfop"]
	r = c.do("PUT", "/v1/fiscal/nfe/"+id, body)
	expect(t, r, 200)
	if r.M()["itens"].([]any)[0].(map[string]any)["grupo_id"] != gid {
		t.Fatal("perdeu grupo ao salvar")
	}
}

func TestFiscalPersisteParametrosTributarios(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Fiscal Parâmetros")
	x := montarFiscal(t, c)
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"crt": 3})), 200)
	rg := map[string]any{"ufs": []string{}, "icms": map[string]any{"situacao": "20", "origem": 0, "aliquota": "18", "reducao": "33.3333", "aliquota_fcp": "2"}, "ipi": map[string]any{"situacao": "50", "aliquota": "5", "enquadramento": "999"}, "pis": map[string]any{"situacao": "01", "aliquota": "1.65"}, "cofins": map[string]any{"situacao": "01", "aliquota": "7.6"}, "ibscbs": map[string]any{"situacao": "000", "cbs": map[string]any{"aliquota": "0.9", "reducao": "10"}, "ibs_estadual": map[string]any{}, "ibs_municipal": map[string]any{}}}
	r := c.do("POST", "/v1/fiscal/tributacoes", map[string]any{"nome": "Snapshot", "regras": []any{rg}})
	expect(t, r, 201)
	gid := r.M()["id"].(string)
	body := notaBody(x, "Venda de mercadoria", map[string]any{"pessoa_id": x.cliente}, "1", "100")
	body["itens"].([]map[string]any)[0]["grupo_id"] = gid
	r = c.do("POST", "/v1/fiscal/nfe", body)
	expect(t, r, 201)
	id := r.M()["id"].(string)
	_, err := h.db.Sys.Exec(context.Background(), `UPDATE fiscal_grupos SET regras='[]' WHERE id=$1`, gid)
	if err != nil {
		t.Fatal(err)
	}
	r = c.do("GET", "/v1/fiscal/nfe/"+id, nil)
	expect(t, r, 200)
	imp := r.M()["itens"].([]any)[0].(map[string]any)["impostos"].(map[string]any)
	params, ok := imp["parametros"].(map[string]any)
	if !ok {
		t.Fatalf("faltam parâmetros persistidos: %v", imp)
	}
	regra := params["regra"].(map[string]any)
	if params["crt"] != float64(3) || regra["icms"].(map[string]any)["reducao"] != "33.3333" || regra["icms"].(map[string]any)["aliquota_fcp"] != "2" || regra["ibscbs"].(map[string]any)["cbs"].(map[string]any)["reducao"] != "10" {
		t.Fatalf("parâmetros não preservados: %v", params)
	}
	for _, flag := range []string{"partilha_interestadual", "descontar_desonerado"} {
		rg["icms"].(map[string]any)[flag] = true
		expect(t, c.do("PUT", "/v1/fiscal/tributacoes/"+gid, map[string]any{"nome": "Snapshot", "regras": []any{rg}}), 200)
		r = c.do("POST", "/v1/fiscal/nfe", body)
		expect(t, r, 201)
		idBloqueada := r.M()["id"].(string)
		// Alterar o cadastro não remove o impedimento da nota já calculada.
		rg["icms"].(map[string]any)[flag] = false
		expect(t, c.do("PUT", "/v1/fiscal/tributacoes/"+gid, map[string]any{"nome": "Snapshot", "regras": []any{rg}}), 200)
		r = c.do("GET", "/v1/fiscal/nfe/"+idBloqueada, nil)
		expect(t, r, 200)
		if r.M()["emitivel"] != false || len(r.M()["bloqueios_emissao"].([]any)) == 0 {
			t.Fatalf("%s perdeu bloqueio persistido: %s", flag, r.Body)
		}
	}
}

func TestFiscalOrigensConcorrentesSaoUnicas(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Fiscal Concorrência")
	x := montarFiscal(t, c)
	r := c.do("POST", "/v1/vendas", map[string]any{"cliente_id": x.cliente, "data": "2026-11-09", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1", "valor_unit": "20"}}})
	expect(t, r, 201)
	venda := r.M()["id"].(string)
	r = c.do("POST", "/v1/lojas", map[string]any{"nome": "Destino"})
	expect(t, r, 201)
	filial := r.M()["id"].(string)
	expect(t, c.do("PUT", "/v1/fiscal/config?loja_id="+filial, configBody(map[string]any{"cnpj": "11444777000161"})), 200)
	r = c.do("POST", "/v1/transferencias", map[string]any{"loja_origem_id": x.b.loja, "loja_destino_id": filial, "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}}})
	expect(t, r, 201)
	transf := r.M()["id"].(string)
	// como na subida da API (cmd/nitrous/main.go): a referência do IBS/CBS é carregada com o pool vazio, e não dentro da transação da
	// primeira nota, que com o pool de 4 conexões todo preso no bloqueio nunca conseguiria a conexão extra da carga
	if err := h.app.Fiscal.AquecerReferenciaRTC(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ nome, path, campo, id string }{
		{"venda", "/v1/fiscal/nfe/de-venda", "pedido_id", venda},
		{"transferencia", "/v1/fiscal/nfe/de-transferencia", "transferencia_id", transf},
	} {
		t.Run(tc.nome, func(t *testing.T) {
			ctx := context.Background()
			tx, err := h.db.Sys.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback(ctx)
			if _, err = tx.Exec(ctx, `SELECT 1 FROM fiscal_lojas WHERE loja_id=$1 FOR UPDATE`, x.b.loja); err != nil {
				t.Fatal(err)
			}
			const n = 4 // o pool do pgx na CI tem 4 conexões (máx(4, nº de CPUs)); mais que isso nunca chega junto ao bloqueio
			res := make(chan resp, n)
			for range n {
				go func() { res <- c.do("POST", tc.path, map[string]any{tc.campo: tc.id}) }()
			}
			// Prende o contador até todas as requisições estarem dentro das transações.
			var bloqueadas int
			dbtest.Esperar(t, func() bool {
				if err := h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity WHERE datname=current_database() AND usename='nitrous_app' AND wait_event_type='Lock'`).Scan(&bloqueadas); err != nil {
					t.Fatal(err)
				}
				return bloqueadas == n
			}, 10*time.Second, func() string {
				// mostra onde cada conexão da API está (um fluxo que segura uma conexão e pede outra esgota o pool de 4)
				rows, _ := h.db.Sys.Query(ctx, `SELECT state || '/' || coalesce(wait_event_type,'') || '/' || coalesce(wait_event,'') || ' ' || left(query, 90) FROM pg_stat_activity WHERE datname=current_database() AND usename='nitrous_app'`)
				estados, _ := pgx.CollectRows(rows, pgx.RowTo[string])
				return fmt.Sprintf("só %d requisições chegaram ao bloqueio; conexões da API: %q", bloqueadas, estados)
			}, 20*time.Millisecond)
			if err = tx.Commit(ctx); err != nil {
				t.Fatal(err)
			}
			criadas := 0
			for range n {
				r := <-res
				if r.Status == 201 {
					criadas++
				} else if r.Status != 409 {
					t.Errorf("status %d: %s", r.Status, r.Body)
				}
			}
			if criadas != 1 {
				t.Fatalf("%d notas para a mesma origem", criadas)
			}
			var total int
			if err = h.db.Sys.QueryRow(ctx, fmt.Sprintf(`SELECT count(*) FROM notas_fiscais WHERE %s=$1 AND deleted_at IS NULL`, tc.campo), tc.id).Scan(&total); err != nil {
				t.Fatal(err)
			}
			if total != 1 {
				t.Fatalf("%d notas persistidas", total)
			}
			// A restrição protege também inserções fora do service.
			_, err = h.db.Sys.Exec(ctx, fmt.Sprintf(`INSERT INTO notas_fiscais (id,tenant_id,loja_id,modelo,serie,numero,token,emissao,%s) SELECT gen_random_uuid(),tenant_id,loja_id,modelo,serie,numero+100,'duplicada-'||id,emissao,%s FROM notas_fiscais WHERE %s=$1 LIMIT 1`, tc.campo, tc.campo, tc.campo), tc.id)
			if err == nil || !strings.Contains(err.Error(), "23505") {
				t.Fatalf("unicidade da origem ausente: %v", err)
			}
		})
	}
}
