package app_test

// conversas-57 (L7, CRM-G09): os relatórios das visitas de campo (motivo de visita sem venda e produtividade), com período, vendedor,
// loja, escopo do vendedor comum, isolamento e MCP.

import (
	"context"
	"testing"
)

func TestCRMRelatoriosDeVisita(t *testing.T) {
	h := setup(t)
	f := novoCenarioFunil(t, h, "Campo Rel")
	ad := f.x.admin
	var tenant string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT tenant_id::text FROM funcionarios WHERE id = $1`, f.vendID).Scan(&tenant); err != nil {
		t.Fatal(err)
	}
	// dia fixo: o relatório é pedido com o período que o contém, sem depender de hoje
	visita := func(vendedor, loja, cliente, dia, resultado, motivo string, duracao int, curta bool, status string) {
		t.Helper()
		if _, err := h.db.Sys.Exec(context.Background(), `INSERT INTO visitas (id, tenant_id, loja_id, vendedor_id, pessoa_id, dia, checkin_em, raio_m, status, resultado, motivo_sem_pedido, duracao_s, curta)
			VALUES (gen_random_uuid(), $1, $2, $3, $4, $5::date, $5::date + time '12:00', 100, $6, $7, $8, nullif($9::int, 0), $10)`,
			tenant, loja, vendedor, cliente, dia, status, resultado, motivo, duracao, curta); err != nil {
			t.Fatal(err)
		}
	}
	a, b := f.x.lojaA, f.x.lojaB
	visita(f.vendID, a, f.clientes[0], "2026-03-02", "pedido", "", 600, false, "normal")
	visita(f.vendID, a, f.clientes[1], "2026-03-02", "sem_pedido", "Preço, Estoque cheio", 300, false, "normal")
	visita(f.vendID, a, f.clientes[2], "2026-03-03", "sem_pedido", "Preço", 60, true, "contestada")
	visita(f.vendID, a, f.clientes[0], "2026-03-03", "sem_checkout", "", 0, false, "normal")
	visita(f.vend2ID, b, f.clientes[1], "2026-03-04", "sem_pedido", "", 120, false, "normal")
	visita(f.vend2ID, b, f.clientes[2], "2026-04-01", "pedido", "", 120, false, "normal") // fora do período

	const periodo = "?de=2026-03-01&ate=2026-03-31"
	linhas, r := relMapas(t, ad, "/v1/relatorios/crm-visitas-sem-venda"+periodo)
	tabela := map[string]string{}
	for _, l := range linhas {
		tabela[l["motivo"]] = l["visitas"] + "/" + l["pct"] + "/" + l["clientes"]
	}
	if len(linhas) != 3 || tabela["Preço"] != "2/66.7/2" || tabela["Estoque cheio"] != "1/33.3/1" || tabela["Sem motivo informado"] != "1/33.3/1" || linhas[0]["motivo"] != "Preço" {
		t.Fatalf("motivos: %v", tabela)
	}
	if cartaoDe(t, r, "Visitas concluídas")["valor"] != "4" || cartaoDe(t, r, "Sem venda")["valor"] != "3" || cartaoDe(t, r, "% sem venda")["valor"] != "75.0%" {
		t.Fatalf("cartões: %v", r.Cartoes)
	}

	linhas, r = relMapas(t, ad, "/v1/relatorios/crm-produtividade-campo"+periodo+"&colunas=vendedor,visitas,clientes,dias,por_dia,com_pedido,pct_pedido,minutos,curtas,sem_checkout,contestadas")
	if len(linhas) != 2 {
		t.Fatalf("produtividade: %v", linhas)
	}
	v := linhas[0]
	if v["visitas"] != "4" || v["clientes"] != "3" || v["dias"] != "2" || v["por_dia"] != "2.0" || v["com_pedido"] != "1" || v["pct_pedido"] != "33.3" ||
		v["minutos"] != "5.3" || v["curtas"] != "1" || v["sem_checkout"] != "1" || v["contestadas"] != "1" {
		t.Fatalf("vendedor: %v", v)
	}
	if cartaoDe(t, r, "Visitas")["valor"] != "5" || cartaoDe(t, r, "Vendedores em campo")["valor"] != "2" || cartaoDe(t, r, "% com pedido")["valor"] != "25.0%" {
		t.Fatalf("cartões: %v", r.Cartoes)
	}

	// filtros de vendedor e de loja (a loja é a da visita)
	if l, _ := relMapas(t, ad, "/v1/relatorios/crm-produtividade-campo"+periodo+"&vendedor_id="+f.vend2ID); len(l) != 1 || l[0]["visitas"] != "1" {
		t.Fatalf("por vendedor: %v", l)
	}
	if l, _ := relMapas(t, ad, "/v1/relatorios/crm-visitas-sem-venda"+periodo+"&loja_id="+b); len(l) != 1 || l[0]["motivo"] != "Sem motivo informado" {
		t.Fatalf("por loja: %v", l)
	}
	// o vendedor comum vê só as próprias, mesmo pedindo as do colega
	if l, _ := relMapas(t, f.vend, "/v1/relatorios/crm-produtividade-campo"+periodo+"&vendedor_id="+f.vend2ID); len(l) != 1 || l[0]["visitas"] != "4" {
		t.Fatalf("escopo do vendedor: %v", l)
	}
	// o nível «Rotas e visitas» (modo ativo) corta quem, pelo legado, veria todos
	ger, gerID := funcionarioComAcesso(t, h, ad, "Gestor Campo Rel", []string{"relatorios.vendas.ver", "rotas.ver"}, []string{a, b})
	if l, _ := relMapas(t, ger, "/v1/relatorios/crm-produtividade-campo"+periodo); len(l) != 2 {
		t.Fatalf("gestor antes do nível: %v", l)
	}
	if _, err := h.db.Sys.Exec(context.Background(), `INSERT INTO escopos_registro (tenant_id, sujeito_tipo, sujeito_id, dominio, operacao, nivel, papel_regra)
		SELECT $1, 'usuario', user_id, 'visitas', '*', 'proprio', 'concede' FROM funcionarios WHERE id = $2`, tenant, gerID); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE acesso_config SET modo = '{"*":"ativo"}'::jsonb WHERE tenant_id = $1`, tenant); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"crm-produtividade-campo", "crm-visitas-sem-venda"} {
		if l, _ := relMapas(t, ger, "/v1/relatorios/"+rel+periodo); len(l) != 0 {
			t.Fatalf("%s ignora o nível de «Rotas e visitas»: %v", rel, l)
		}
	}
	// sem o acesso ao CRM de campo, 403
	sem, _ := funcionarioComAcesso(t, h, ad, "So Relatorio Campo", []string{"relatorios.vendas.ver"}, []string{a})
	expect(t, sem.do("GET", "/v1/relatorios/crm-produtividade-campo"+periodo, nil), 403)
	expect(t, sem.do("GET", "/v1/relatorios/crm-visitas-sem-venda"+periodo, nil), 403)
	// outra empresa não vê nada
	outra, _ := h.empresa("Campo Rel Outra")
	if l, _ := relMapas(t, outra, "/v1/relatorios/crm-visitas-sem-venda"+periodo); len(l) != 0 {
		t.Fatalf("vazou: %v", l)
	}
	if l, _ := relMapas(t, outra, "/v1/relatorios/crm-produtividade-campo"+periodo); len(l) != 0 {
		t.Fatalf("vazou: %v", l)
	}
}
