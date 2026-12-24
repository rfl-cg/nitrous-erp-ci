package app_test

import (
	"context"
	"database/sql"
	"maps"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/pressly/goose/v3"

	"nitrous/api/internal/aprovacao"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db/dbtest"
	"nitrous/api/migrations"
)

// lgpd-59, segunda volta da revisão: as cópias que a primeira deixava passar.

// trechoNaTrilha conta as linhas da trilha da empresa (qualquer entidade) que ainda trazem o trecho.
func (h *harness) trechoNaTrilha(t *testing.T, empresa, trecho string) int {
	t.Helper()
	return h.sysInt(t, `SELECT count(*) FROM audit_log WHERE tenant_id = $1 AND dados::text ILIKE '%' || $2 || '%'`, h.tenantDe(t, empresa), trecho)
}

// registrosDeAprovacao são as linhas do módulo de aprovações na cópia dos dados do cliente.
func registrosDeAprovacao(t *testing.T, c *client, cliente string) (registros []map[string]any, corpo string) {
	t.Helper()
	r := c.do("POST", "/v1/clientes/"+cliente+"/privacidade/relatorio", map[string]any{"formato": "json"})
	expect(t, r, 200)
	var rel struct {
		Secoes []struct {
			Chave     string
			Registros []map[string]any
		}
	}
	r.JSON(&rel)
	for _, s := range rel.Secoes {
		if strings.HasPrefix(s.Chave, "aprovac") {
			registros = append(registros, s.Registros...)
		}
	}
	return registros, string(r.Body)
}

// A escalada cria um pedido novo a partir do antigo: ele tem de continuar ligado à pessoa.
func TestPrivacidadeAprovacoesEscalada(t *testing.T) {
	empresa := "Priv Aprov Escalada"
	k := montar57L(t, empresa, true)
	ctx := context.Background()
	tenant := k.h.tenantDe(t, empresa)
	var grupo string
	if err := k.h.db.Sys.QueryRow(ctx, `SELECT id::text FROM grupos_acesso WHERE nome = 'Aprovador 57' AND tenant_id = $1`, tenant).Scan(&grupo); err != nil {
		t.Fatal(err)
	}
	expect(t, k.c.do("PUT", "/v1/config/alcada", map[string]any{"tipo": "compra", "limite": "100,00", "ativo": true,
		"fluxo": map[string]any{"niveis": []map[string]any{{"quem": "permissao", "necessarios": 1}}, "escalar_apos_min": 30, "escalar_grupo": grupo}}), 200)
	compra := k.compra(t)
	r := k.c.do("POST", "/v1/aprovacoes", map[string]any{"tipo": "compra", "alvo_id": compra, "motivo": "A Espumil entrega amanhã"})
	expect(t, r, 201)
	antigo := r.M()["id"].(string)
	k.h.sysExec(t, `UPDATE aprovacoes SET escalar_em = now() - interval '1 minute' WHERE id = $1`, antigo)
	if _, err := k.h.app.Aprovacao.RodarPrazos(ctx); err != nil {
		t.Fatal(err)
	}
	var novo string
	if err := k.h.db.Sys.QueryRow(ctx, `SELECT id::text FROM aprovacoes WHERE escalada_de = $1 AND estado = 'pendente'`, antigo).Scan(&novo); err != nil {
		t.Fatal(err)
	}
	if k.h.sysInt(t, `SELECT count(*) FROM aprovacoes WHERE id = $1 AND pessoa_id = $2`, novo, k.al.forn) != 1 {
		t.Error("o pedido da escalada perdeu a pessoa")
	}
	k.anonimizar(t, empresa, "fornecedores", k.al.forn)
	if onde := k.h.copiasDoNome(t, empresa, "Espumil"); len(onde) != 0 {
		t.Fatalf("o nome do fornecedor continua em: %v", onde)
	}
	expect(t, k.decidir(novo), 200)
	expect(t, k.lancar(compra), 200)
}

// O motivo, em texto livre, também vai para o histórico do documento: o pagamento pedido sobre uma compra e a troca já salva.
func TestPrivacidadeAprovacoesMotivoNoHistorico(t *testing.T) {
	empresa := "Priv Aprov Motivo"
	k := montar57L(t, empresa, true)
	outro := fornecedor(t, k.c, "11444777000161", "Outro Fornecedor")

	lancada := k.compraLancada(t)
	troca := k.al.compra(k.al.confirm, "20")
	troca["fornecedor_id"] = outro
	recusaAlteracao(t, k.c.do("PUT", "/v1/compras-produtos/"+lancada, troca), "trocar", "fornecedor")
	r := k.c.do("POST", "/v1/aprovacoes", map[string]any{"tipo": "compra", "alvo_id": lancada, "alteracao": true, "motivo": "A Espumil não atende mais"})
	expect(t, r, 201)
	expect(t, k.decidir(r.M()["id"].(string)), 200)
	expect(t, k.c.do("PUT", "/v1/compras-produtos/"+lancada, troca), 200)

	definirAlcada(t, k.c, "pagamento", "100,00", true, nil)
	compra := k.compra(t)
	r = k.c.do("POST", "/v1/aprovacoes", map[string]any{"tipo": "pagamento", "alvo_id": compra, "motivo": "Pagar a Espumil hoje"})
	expect(t, r, 201)
	expect(t, k.ap.do("POST", "/v1/aprovacoes/"+r.M()["id"].(string)+"/rejeitar", map[string]any{"motivo": "Espumil ainda não entregou"}), 200)

	motivos := []string{"A Espumil não atende", "Pagar a Espumil", "Espumil ainda não entregou"}
	for _, m := range motivos {
		if k.h.trechoNaTrilha(t, empresa, m) == 0 {
			t.Fatalf("o cenário deveria ter «%s» na trilha", m)
		}
	}
	k.anonimizar(t, empresa, "fornecedores", k.al.forn)
	for _, m := range motivos {
		if n := k.h.trechoNaTrilha(t, empresa, m); n != 0 {
			t.Errorf("«%s» continua em %d linha(s) da trilha", m, n)
		}
	}
}

// O banco como era antes da 2250 (sem as colunas de pessoa) e a migração aplicada de novo sobre ele.
func TestPrivacidadeAprovacoesMigracao(t *testing.T) {
	empresa := "Priv Aprov Migracao"
	k := montar57L(t, empresa, false)
	ctx := context.Background()
	tenant := k.h.tenantDe(t, empresa)
	outro := fornecedor(t, k.c, "11444777000161", "Outro Fornecedor")
	antigo := fornecedor(t, k.c, "11222333000181", "Fornecedor Antigo")

	menos := k.al.compra(k.al.confirm, "15")
	troca := k.al.compra(k.al.confirm, "20")
	troca["fornecedor_id"] = outro
	// alterações guardadas, sem pedido
	guardada := k.compraLancada(t)
	recusaAlteracao(t, k.c.do("PUT", "/v1/compras-produtos/"+guardada, menos), "menos", "itens")
	trocaGuardada := k.compraLancada(t)
	recusaAlteracao(t, k.c.do("PUT", "/v1/compras-produtos/"+trocaGuardada, troca), "guardar", "fornecedor")
	// pedido de troca esperando
	trocaPedida := k.compraLancada(t)
	recusaAlteracao(t, k.c.do("PUT", "/v1/compras-produtos/"+trocaPedida, troca), "pedir", "fornecedor")
	pedTroca := k.pedidoDaAlteracao(t, "compra", trocaPedida, "fornecedor")
	// pedido comum, e um cujo documento troca de fornecedor depois
	pedNormal := solicitar(t, k.c, "compra", k.compra(t))
	mudada := k.compra(t)
	pedMudada := solicitar(t, k.c, "compra", mudada)
	// pedido de quem já tinha sido anonimizado por completo antes desta migração
	corpo := k.al.compra(k.al.emAberto, "20")
	corpo["fornecedor_id"] = antigo
	r := k.c.do("POST", "/v1/compras-produtos", corpo)
	expect(t, r, 201)
	r = k.c.do("POST", "/v1/aprovacoes", map[string]any{"tipo": "compra", "alvo_id": r.M()["id"], "motivo": "Pedido do Fornecedor Antigo"})
	expect(t, r, 201)
	expect(t, k.ap.do("POST", "/v1/aprovacoes/"+r.M()["id"].(string)+"/rejeitar", map[string]any{"motivo": "Fornecedor Antigo está caro"}), 200)

	banco, err := sql.Open("pgx", dbtest.Ambiente().Admin)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = banco.Close() })
	provedor, err := goose.NewProvider(goose.DialectPostgres, banco, migrations.FS)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = provedor.Up(context.Background()) })
	if _, err := provedor.ApplyVersion(ctx, 2250, false); err != nil {
		t.Fatal(err)
	}
	k.h.sysExec(t, `UPDATE compras SET fornecedor_id = $2 WHERE id = $1`, mudada, outro)
	k.h.sysExec(t, `UPDATE pessoas SET nome = '[anonimizado] #9', razao_social = NULL, documento = NULL, anonimizado_em = now() WHERE id = $1`, antigo)
	if _, err := provedor.ApplyVersion(ctx, 2250, true); err != nil {
		t.Fatal(err)
	}

	forn := k.al.forn
	liga := func(nome, q string, args ...any) {
		t.Helper()
		if n := k.h.sysInt(t, `SELECT count(*) FROM `+q, args...); n != 1 {
			t.Errorf("%s: esperava 1 linha, veio %d", nome, n)
		}
	}
	liga("alteração guardada", `aprovacao_propostas WHERE alvo_id = $1 AND pessoa_id = $2 AND pessoa_antes_id IS NULL`, guardada, forn)
	liga("troca guardada", `aprovacao_propostas WHERE alvo_id = $1 AND pessoa_antes_id = $2 AND pessoa_id = $3`, trocaGuardada, forn, outro)
	liga("pedido de troca", `aprovacoes WHERE id = $1 AND pessoa_antes_id = $2 AND pessoa_id = $3`, pedTroca, forn, outro)
	liga("pedido comum", `aprovacoes WHERE id = $1 AND pessoa_id = $2 AND pessoa_antes_id IS NULL`, pedNormal, forn)
	liga("documento que mudou de fornecedor", `aprovacoes WHERE id = $1 AND pessoa_id IS NULL AND pessoa_antes_id IS NULL`, pedMudada)
	if onde := k.h.copiasDoNome(t, empresa, "Fornecedor Antigo"); len(onde) != 0 {
		t.Errorf("quem já era anonimizado continua em: %v", onde)
	}

	// o outro fornecedor não leva o texto que é da Espumil
	k.anonimizar(t, empresa, "fornecedores", outro)
	if onde := k.h.copiasDoNome(t, empresa, "Outro Fornecedor"); len(onde) != 0 {
		t.Errorf("o nome de quem entraria na troca continua em: %v", onde)
	}
	liga("texto da Espumil depois de anonimizar o outro", `aprovacoes WHERE id = $1 AND alvo_descricao = 'Espumil'`, pedMudada)
	k.anonimizar(t, empresa, "fornecedores", forn)
	// só sobra o pedido que não se sabe de quem é (está dito na migração)
	const resta = `SELECT count(*) FROM aprovacoes WHERE tenant_id = $1 AND concat_ws(' ', alvo_descricao, mudancas::text, motivo_pedido, decisao_motivo) ILIKE '%Espumil%'`
	if n := k.h.sysInt(t, resta, tenant); n != 1 {
		t.Errorf("só o pedido do documento que mudou deveria sobrar, sobraram %d", n)
	}
	if n := k.h.sysInt(t, `SELECT count(*) FROM aprovacao_propostas WHERE tenant_id = $1 AND concat_ws(' ', descricao, mudancas::text) ILIKE '%Espumil%'`, tenant); n != 0 {
		t.Errorf("alterações guardadas com o nome: %d", n)
	}
}

// Linhas gravadas pela imagem antiga, depois da migração, não têm a pessoa: a anonimização as liga antes de limpar.
func TestPrivacidadeAprovacoesDaImagemAntiga(t *testing.T) {
	empresa := "Priv Aprov Antiga"
	k := montar57L(t, empresa, false)
	lancada := k.compraLancada(t)
	recusaAlteracao(t, k.c.do("PUT", "/v1/compras-produtos/"+lancada, k.al.compra(k.al.confirm, "15")), "menos", "itens")
	tenant := k.h.tenantDe(t, empresa)
	for _, tabela := range []string{"aprovacoes", "aprovacao_propostas"} {
		k.h.sysExec(t, `UPDATE `+tabela+` SET pessoa_id = NULL, pessoa_antes_id = NULL WHERE tenant_id = $1`, tenant)
	}
	k.anonimizar(t, empresa, "fornecedores", k.al.forn)
	if onde := k.h.copiasDoNome(t, empresa, "Espumil"); len(onde) != 0 {
		t.Fatalf("o nome do fornecedor continua em: %v", onde)
	}
}

// A cópia de quem entraria na troca não leva o motivo escrito sobre ela: ele pode citar quem sai.
func TestPrivacidadeAprovacoesCopiaDeQuemEntra(t *testing.T) {
	k := montar57L(t, "Priv Aprov Entra", false)
	x := montarVendas(t, k.c)
	expect(t, k.c.do("PUT", "/v1/config/alcada", map[string]any{"tipo": "venda", "limite": "70,00", "ativo": true}), 200)
	r := k.c.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PJ", "nome": "Padaria Vale", "documento": "11444777000161"})
	expect(t, r, 201)
	outro := r.M()["id"].(string)
	venda := func(cliente string) map[string]any {
		return map[string]any{"cliente_id": cliente, "data": "2026-11-08", "situacao_id": x.sitVen["Concretizada"],
			"itens":    []map[string]any{{"item_id": x.arroz, "quantidade": "2", "valor_unit": "39,00"}},
			"parcelas": []map[string]any{{"vencimento": "2026-11-08", "valor": "78,00", "forma_id": x.formaDinheiro}}}
	}
	aberta := venda(x.cliente)
	aberta["situacao_id"] = x.sitVen["Em aberto"]
	r = k.c.do("POST", "/v1/vendas", aberta)
	expect(t, r, 201)
	id := r.M()["id"].(string)
	k.aprovar(t, "venda", id)
	expect(t, k.c.do("PUT", "/v1/vendas/"+id+"/situacao", map[string]any{"situacao_id": x.sitVen["Concretizada"]}), 200)
	recusaAlteracao(t, k.c.do("PUT", "/v1/vendas/"+id, venda(outro)), "trocar o cliente", "cliente")
	r = k.c.do("POST", "/v1/aprovacoes", map[string]any{"tipo": "venda", "alvo_id": id, "alteracao": true, "motivo": "Mercado Serra pediu para trocar"})
	expect(t, r, 201)
	expect(t, k.ap.do("POST", "/v1/aprovacoes/"+r.M()["id"].(string)+"/rejeitar", map[string]any{"motivo": "Mercado Serra continua comprando"}), 200)

	registros, corpo := registrosDeAprovacao(t, k.c, outro)
	if len(registros) == 0 {
		t.Fatalf("a cópia de quem entraria deveria trazer o pedido: %s", corpo)
	}
	if strings.Contains(corpo, "Mercado Serra") {
		t.Fatalf("a cópia de quem entraria leva o nome de quem sairia: %s", corpo)
	}
}

// A liberação feita no balcão com o código do gerente é do cliente da venda: entra na cópia dele.
func TestPrivacidadeAprovacoesPresencial(t *testing.T) {
	h := setup(t)
	x := montar9(t, h, "Priv Aprov Balcao")
	x.limites(linha8("vendas.desconto_item_pct", "valor", "5", "20"))
	x.modo(`{"vendas":"ativo"}`)
	expect(t, x.vendedor.do("POST", "/v1/vendas", x.pedido("2", "10", map[string]any{"codigo_gerente": "7070"})), 201)
	cliente := x.k.x.cliente
	const balcao = `SELECT count(*) FROM aprovacoes WHERE tenant_id = $1 AND canal_decisao = 'presencial' AND pessoa_id = $2 AND coalesce(motivo_pedido, '') <> ''`
	if n := h.sysInt(t, balcao, x.tenant, cliente); n != 1 {
		t.Errorf("a liberação no balcão não ficou ligada ao cliente (%d)", n)
	}
	if registros, corpo := registrosDeAprovacao(t, x.k.dono, cliente); len(registros) != 1 {
		t.Errorf("a cópia do cliente deveria trazer a liberação: %s", corpo)
	}
	cenMescla{tenant: x.tenant.String()}.quitaContas(t, h, cliente)
	var cod int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT codigo FROM pessoas WHERE id = $1`, cliente).Scan(&cod); err != nil {
		t.Fatal(err)
	}
	expect(t, x.k.dono.do("POST", "/v1/clientes/"+cliente+"/privacidade/anonimizar", map[string]any{"confirmacao": "ANONIMIZAR " + itoa(cod)}), 200)
	// o motivo aqui são as regras liberadas, texto do sistema: fica na trilha
	if n := h.sysInt(t, balcao, x.tenant, cliente); n != 1 {
		t.Errorf("a anonimização apagou as regras da liberação (%d)", n)
	}
}

// Quem foi absorvido por uma mesclagem é o mesmo titular: anonimizar o que ficou limpa o cadastro e o histórico do absorvido.
func TestPrivacidadeAnonimizaOsAbsorvidos(t *testing.T) {
	h := setup(t)
	empresa := "Priv Absorvidos"
	c, _ := h.empresa(empresa)
	tenant := h.tenantDe(t, empresa)
	novo := func(nome, email string) string {
		r := c.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": nome, "email": email, "celular": "11987650000"})
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	fica, bia, duda, cida := novo("Ana Fica", "ana@nitrous.test"), novo("Bia Absorvida", "bia@nitrous.test"), novo("Duda Antes", "duda@nitrous.test"), novo("Cida Voltou", "cida@nitrous.test")
	mescla := func(destino, origem string) {
		expect(t, c.do("POST", "/v1/clientes/mesclar", map[string]any{"destino_id": destino, "origem_id": origem}), 200)
	}
	mescla(bia, duda)
	mescla(fica, bia)
	mescla(fica, cida)
	// reativado depois da mesclagem: voltou a ser um cadastro em uso
	h.sysExec(t, `UPDATE pessoas SET ativo = true WHERE id = $1`, cida)
	sobra := func(id, trecho string) int {
		return h.sysInt(t, `SELECT (SELECT count(*) FROM pessoas WHERE id = $2::uuid AND concat_ws(' ', nome, email, celular) ILIKE '%' || $3 || '%')
			+ (SELECT count(*) FROM audit_log WHERE tenant_id = $1 AND entidade = 'cliente' AND dados::text ILIKE '%' || $3 || '%')`, tenant, id, trecho)
	}
	for id, trecho := range map[string]string{bia: "bia@", duda: "duda@"} {
		if sobra(id, trecho) == 0 {
			t.Fatalf("o cenário deveria guardar %s", trecho)
		}
	}
	cenMescla{tenant: tenant}.quitaContas(t, h, fica)
	var cod int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT codigo FROM pessoas WHERE id = $1`, fica).Scan(&cod); err != nil {
		t.Fatal(err)
	}
	expect(t, c.do("POST", "/v1/clientes/"+fica+"/privacidade/anonimizar", map[string]any{"confirmacao": "ANONIMIZAR " + itoa(cod)}), 200)
	for id, trechos := range map[string][]string{bia: {"Bia Absorvida", "bia@"}, duda: {"Duda Antes", "duda@"}} {
		for _, trecho := range trechos {
			if n := sobra(id, trecho); n != 0 {
				t.Errorf("«%s» continua em %d lugar(es)", trecho, n)
			}
		}
	}
	if h.sysInt(t, `SELECT count(*) FROM pessoas WHERE id = $1 AND nome = 'Cida Voltou' AND email = 'cida@nitrous.test' AND anonimizado_em IS NULL`, cida) != 1 {
		t.Error("o cadastro reativado é outro registro em uso: não deveria mudar")
	}
}

// A alteração ainda não salva vale enquanto o documento é o de antes dela. A anonimização refaz essa base sem adotar o que outra
// gravação mudou no documento no meio do caminho.
func TestPrivacidadeAprovacoesBaseSemCorrida(t *testing.T) {
	empresa := "Priv Aprov Corrida"
	k := montar57L(t, empresa, false)
	tenant := k.h.tenantDe(t, empresa)
	menos := k.al.compra(k.al.confirm, "15")
	parada, mexida := k.compraLancada(t), k.compraLancada(t)
	for _, id := range []string{parada, mexida} {
		recusaAlteracao(t, k.c.do("PUT", "/v1/compras-produtos/"+id, menos), "menos", "itens")
	}
	ctx := authctx.With(context.Background(), authctx.Principal{Tipo: "usuario", TenantID: uuid.MustParse(tenant), UserID: uuid.New(), Nome: "Teste"})
	if err := k.h.db.Tx(ctx, func(tx pgx.Tx) error {
		refazer, err := aprovacao.PreservarNaAnonimizacao(ctx, tx, uuid.MustParse(k.al.forn))
		if err != nil {
			return err
		}
		k.h.sysExec(t, `UPDATE compras SET total = total + 10 WHERE id = $1`, mexida) // outra transação, já confirmada
		if _, err := tx.Exec(ctx, `UPDATE pessoas SET nome = '[anonimizado]', razao_social = NULL WHERE id = $1`, k.al.forn); err != nil {
			return err
		}
		return refazer()
	}); err != nil {
		t.Fatal(err)
	}
	vale := func(id string) int {
		return k.h.sysInt(t, `SELECT count(*) FROM aprovacao_propostas WHERE alvo_id = $1 AND app_hash_confere(hash_base, tipo, alvo_id)`, id)
	}
	if vale(parada) != 1 {
		t.Error("a alteração do documento que não mudou deveria continuar valendo")
	}
	if vale(mexida) != 0 {
		t.Error("a alteração passou a valer para um documento que ela não viu")
	}
}

// app_partes_da_pessoa repete a forma que app_partes_documento usa para quem recebe: se uma mudar sem a outra, as aprovações deixariam
// de valer na anonimização, sem aviso.
func TestPrivacidadeAprovacoesPartesDaPessoa(t *testing.T) {
	empresa := "Priv Aprov Partes"
	k := montar57L(t, empresa, false)
	ctx := context.Background()
	forn, fin := k.al.forn, k.al.fin
	conta := func() string {
		r := k.c.do("POST", "/v1/financeiro/contas-a-pagar", fin.pagar(map[string]any{"valor": "200,00", "pessoa_id": forn, "forma_pagamento_id": fin.din}))
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	semFunc, comFunc := conta(), conta()
	k.h.sysExec(t, `UPDATE lancamentos SET funcionario_id = (SELECT id FROM funcionarios WHERE tenant_id = $2 LIMIT 1) WHERE id = $1`, comFunc, k.h.tenantDe(t, empresa))
	r := k.c.do("POST", "/v1/clientes", clientePJ("11222333000181", "Cliente Credor"))
	expect(t, r, 201)
	cliente := r.M()["id"].(string)
	r = k.c.do("POST", "/v1/financeiro/creditos-cliente", map[string]any{"cliente_id": cliente, "valor": "200,00", "data": "2026-11-08",
		"conta_bancaria_id": fin.conta, "forma_pagamento_id": fin.din})
	expect(t, r, 201)

	docs := []struct{ tipo, alvo, pessoa string }{{"compra", k.compra(t), forn}, {"pagamento", semFunc, forn}, {"pagamento", comFunc, forn}, {"pagamento", r.M()["id"].(string), cliente}}
	partes := func(tipo, alvo string) map[string]string {
		var m map[string]string
		if err := k.h.db.Sys.QueryRow(ctx, `SELECT app_partes_documento($1, $2)`, tipo, alvo).Scan(&m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	daPessoa := func(pessoa string) map[string]bool {
		rows, err := k.h.db.Sys.Query(ctx, `SELECT chave || ':' || impressao FROM app_partes_da_pessoa($1)`, pessoa)
		if err != nil {
			t.Fatal(err)
		}
		todas, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]bool{}
		for _, p := range todas {
			out[p] = true
		}
		return out
	}
	antes := make([]map[string]string, len(docs))
	impressoes := map[string]bool{}
	for i, d := range docs {
		antes[i] = partes(d.tipo, d.alvo)
		maps.Copy(impressoes, daPessoa(d.pessoa))
	}
	k.h.sysExec(t, `UPDATE pessoas SET nome = 'Outro Nome', razao_social = NULL, documento = NULL WHERE id IN ($1, $2)`, forn, cliente)
	for i, d := range docs {
		novas := daPessoa(d.pessoa)
		mudou := 0
		for chave, v := range partes(d.tipo, d.alvo) {
			if v == antes[i][chave] {
				continue
			}
			mudou++
			if !impressoes[chave+":"+antes[i][chave]] || !novas[chave+":"+v] {
				t.Errorf("%s %d: a parte «%s» muda com o cadastro e app_partes_da_pessoa não a cobre", d.tipo, i, chave)
			}
		}
		if mudou == 0 {
			t.Errorf("%s %d: o cenário deveria mudar uma parte", d.tipo, i)
		}
	}
}
