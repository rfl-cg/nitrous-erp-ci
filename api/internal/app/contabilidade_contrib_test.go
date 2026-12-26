package app_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// CT-05: EFD Contribuições (PIS/Cofins, Lucro Real não cumulativo) pelo portal do contador.
func TestContabilidadeEFDContribuicoes(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	c, _ := h.empresa("Contab Contrib")
	x := montarFiscal(t, c)
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"crt": 3})), 200)
	tenant := ctTenant(t, h, "Contab Contrib")
	ym := mesContribCT
	semearSPED(t, h, tenant, x.b.loja, ym, "10063021")
	// o fornecedor da compra destaca PIS/Cofins com CST 01 (tributada): a empresa credita com CST 50
	if _, err := h.db.Sys.Exec(ctx, `UPDATE notas_compras SET xml = replace(xml, '<CST>50</CST>', '<CST>01</CST>') WHERE tenant_id = $1`, tenant); err != nil {
		t.Fatal(err)
	}
	ct, _, _ := aceitarConvite(t, h, ctConvite(t, h, c, "Contador Contrib", emailContador("contrib"), nil), senhaContador, true)
	ce := abrirEmpresa(t, ct, tenant)

	// a checagem não guarda arquivo e traz a apuração: venda de 200 (PIS 3,30 / Cofins 15,20), crédito sobre 100 − ICMS 18 = 82
	corpo := map[string]any{"competencia": ym}
	r := ce.do("POST", "/v1/contador/sped/contribuicoes/checar", corpo)
	expect(t, r, 200)
	res := r.M()["resumo"].(map[string]any)
	if r.M()["gerado"] != false || res["pis_contribuicao"] != "3.30" || res["pis_credito"] != "1.35" || res["pis_recolher"] != "1.95" || res["cofins_contribuicao"] != "15.20" || res["cofins_credito"] != "6.23" || res["cofins_recolher"] != "8.97" {
		t.Fatalf("apuração: %s", r.Body)
	}
	var lista []map[string]any
	ce.do("GET", "/v1/contador/arquivos?competencia="+ym, nil).JSON(&lista)
	if len(lista) != 0 {
		t.Fatalf("checar não grava geração: %v", lista)
	}

	// despesa com crédito no bloco F: aluguel de R$ 100 (categoria escolhida pelo contador)
	var plano string
	if err := h.db.Sys.QueryRow(ctx, `SELECT id::text FROM plano_contas WHERE tenant_id = $1 AND movimentacao = 'pagamento' AND nivel = 3 ORDER BY codigo LIMIT 1`, tenant).Scan(&plano); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO lancamentos (id, tenant_id, loja_id, numero, tipo, descricao, competencia, vencimento, valor, plano_conta_id, forma_pagamento_id, conta_bancaria_id, situacao_id)
		SELECT gen_random_uuid(), $1, $2, 9001, 'pagar', 'Aluguel da loja', $3::date, $3::date, 100, $4, f.id, cb.id, s.id
		FROM formas_pagamento f, contas_bancarias cb, situacoes_financeiro s WHERE f.tenant_id = $1 AND cb.tenant_id = $1 AND s.tenant_id = $1 LIMIT 1`, tenant, x.b.loja, ym+"-10", plano); err != nil {
		t.Fatal(err)
	}
	var cats []map[string]any
	expect(t, ce.do("GET", "/v1/contador/sped/contribuicoes/categorias", nil), 200)
	ce.do("GET", "/v1/contador/sped/contribuicoes/categorias", nil).JSON(&cats)
	if len(cats) == 0 {
		t.Fatal("sem categorias de pagamento")
	}
	corpo = map[string]any{"competencia": ym, "conta_receita": "3.1.01", "conta_compras": "1.1.05", "conta_despesa": "4.1.01", "regras_f100": []map[string]any{{"plano_conta_id": plano, "nat_bc_cred": "05"}}}
	r = ce.do("POST", "/v1/contador/sped/contribuicoes", corpo)
	expect(t, r, 200)
	g := r.M()
	res = g["resumo"].(map[string]any)
	if g["gerado"] != true || g["versao_leiaute"] != "006" || g["tipo"] != "sped_contribuicoes" || g["sha256"] == "" {
		t.Fatalf("geração: %s", r.Body)
	}
	// crédito = 1,35 + 1,65 do aluguel; a recolher de PIS 0,30; Cofins 6,23 + 7,60 de crédito, a recolher 1,37
	if res["pis_credito"] != "3.00" || res["pis_recolher"] != "0.30" || res["cofins_credito"] != "13.83" || res["cofins_recolher"] != "1.37" || res["operacoes_f100"].(float64) != 1 {
		t.Fatalf("apuração com F100: %v", res)
	}
	arq := ce.do("GET", "/v1/contador/arquivos/"+g["id"].(string)+"/arquivo", nil)
	expect(t, arq, 200)
	txt := string(arq.Body)
	if !strings.HasPrefix(txt, "|0000|006|0||") || strings.Count(txt, "\r\n") != strings.Count(txt, "\n") {
		t.Fatalf("formato: %.80q", txt)
	}
	for _, quer := range []string{"|M205|08|691201|0,30|", "|M605|08|585601|1,37|", "|0110|1|1|1|", "|F100|0||", "|M105|01|50|82,00|"} {
		if !strings.Contains(txt, quer) {
			t.Errorf("faltou %q no arquivo:\n%s", quer, txt)
		}
	}
	linhas := strings.Split(strings.TrimSuffix(txt, "\r\n"), "\r\n")
	cont := map[string]int{}
	for _, l := range linhas {
		cont[strings.Split(l, "|")[1]]++
	}
	ultima := strings.Split(linhas[len(linhas)-1], "|")
	if ultima[1] != "9999" || ultima[2] != fmt.Sprint(len(linhas)) {
		t.Errorf("9999: %v para %d linhas", ultima, len(linhas))
	}
	for _, l := range linhas {
		f := strings.Split(l, "|")
		if f[1] == "9900" && f[3] != fmt.Sprint(cont[f[2]]) {
			t.Errorf("9900 de %s diz %s, existem %d", f[2], f[3], cont[f[2]])
		}
	}
	// venda, cancelada e compra no C100; C170 da venda e da compra; um F100
	if cont["C100"] != 3 || cont["C170"] != 2 || cont["F100"] != 1 || cont["0140"] != 1 || cont["0000"] != 1 || cont["M210"] != 1 {
		t.Errorf("registros: %v", cont)
	}
	// as categorias da escolha ficam guardadas: sem informar de novo, o F100 continua
	r = ce.do("POST", "/v1/contador/sped/contribuicoes/checar", map[string]any{"competencia": ym})
	expect(t, r, 200)
	if r.M()["resumo"].(map[string]any)["operacoes_f100"].(float64) != 1 {
		t.Errorf("regras do bloco F não ficaram guardadas: %s", r.Body)
	}
	// marcar como validado no PVA vale para esta geração
	expect(t, ce.do("PATCH", "/v1/contador/arquivos/"+g["id"].(string)+"/validacao", map[string]any{"validado": true, "recibo": "999"}), 200)

	// CST de receita fora do escopo bloqueia e não gera arquivo
	if _, err := h.db.Sys.Exec(ctx, `UPDATE nota_itens SET tributos = jsonb_set(jsonb_set(tributos, '{pis,situacao}', '"05"'), '{cofins,situacao}', '"05"') WHERE tenant_id = $1`, tenant); err != nil {
		t.Fatal(err)
	}
	r = ce.do("POST", "/v1/contador/sped/contribuicoes", map[string]any{"competencia": ym})
	expect(t, r, 200)
	if r.M()["gerado"] != false || !strings.Contains(string(r.Body), "receita_cst") {
		t.Fatalf("CST 05 deveria bloquear: %s", r.Body)
	}
	expect(t, ce.do("GET", "/v1/contador/arquivos/"+r.M()["id"].(string)+"/arquivo", nil), 409)

	// MCP: as ferramentas existem e chamam o mesmo service
	s, err := mcpSession(t, h, ce.token)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	res2, _ := s.CallTool(ctx, &mcp.CallToolParams{Name: "contador_checar_efd_contribuicoes", Arguments: map[string]any{"competencia": ym}})
	if res2.IsError || !strings.Contains(textoMCP(res2), "pis_contribuicao") {
		t.Fatalf("MCP: %v", res2.Content)
	}

	// isolamento: outra empresa não baixa o arquivo, não vê as regras e a tabela não vaza
	b, _ := h.empresa("Contab Contrib B")
	tenantB := ctTenant(t, h, "Contab Contrib B")
	ctB, _, _ := aceitarConvite(t, h, ctConvite(t, h, b, "Contador CB", emailContador("contribb"), nil), senhaContador, true)
	cb := abrirEmpresa(t, ctB, tenantB)
	expect(t, cb.do("GET", "/v1/contador/arquivos/"+g["id"].(string)+"/arquivo", nil), 404)
	var regrasB []map[string]any
	cb.do("GET", "/v1/contador/sped/contribuicoes/regras", nil).JSON(&regrasB)
	if len(regrasB) != 0 {
		t.Fatalf("a empresa B enxerga as regras da A: %v", regrasB)
	}
	// regra de B apontando uma categoria da A é recusada (a categoria nem existe para B)
	expect(t, cb.do("POST", "/v1/contador/sped/contribuicoes", map[string]any{"competencia": ym, "regras_f100": []map[string]any{{"plano_conta_id": plano, "nat_bc_cred": "05"}}}), 422)
	txEmpresa(t, h, uuid.MustParse(tenantB), false, func(ctx context.Context, tx pgx.Tx) error {
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM contab_contrib_regras`).Scan(&n); err != nil {
			return err
		}
		if n != 0 {
			t.Fatalf("RLS: a empresa B vê %d regra(s) da A", n)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO contab_contrib_regras (id, tenant_id, plano_conta_id, nat_bc_cred) VALUES (gen_random_uuid(), $1, $2, '05')`, tenantB, plano); err == nil || !strings.Contains(err.Error(), "tenant_fk") {
			t.Fatalf("FK composta deveria barrar categoria de outra empresa: %v", err)
		}
		return nil
	})
}
