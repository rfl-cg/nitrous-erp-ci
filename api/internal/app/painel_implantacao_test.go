package app_test

import (
	"context"
	"sync"
	"testing"
	"time"
)

// YT-09: checklist de implantação. Cada passo marca sozinho pelos dados que já existem; só aparecem os passos que o
// grupo da pessoa pode fazer; uma empresa nunca enxerga o andamento de outra.

type passoImpl struct {
	ID    string `json:"id"`
	Feito bool   `json:"feito"`
	Rota  string `json:"rota"`
}
type implantacaoRes struct {
	Passos   []passoImpl `json:"passos"`
	Feitos   int         `json:"feitos"`
	Total    int         `json:"total"`
	Completo bool        `json:"completo"`
}

func implantacao(t *testing.T, c *client) implantacaoRes {
	t.Helper()
	r := c.do("GET", "/v1/painel/implantacao", nil)
	expect(t, r, 200)
	var out implantacaoRes
	r.JSON(&out)
	return out
}

func feitosImpl(r implantacaoRes) map[string]bool {
	m := map[string]bool{}
	for _, p := range r.Passos {
		m[p.ID] = p.Feito
	}
	return m
}

func confereImpl(t *testing.T, r implantacaoRes, etapa string, esperados ...string) {
	t.Helper()
	quer := map[string]bool{}
	for _, id := range esperados {
		quer[id] = true
	}
	for _, p := range r.Passos {
		if p.Feito != quer[p.ID] {
			t.Errorf("%s: passo %s feito=%v, esperava %v", etapa, p.ID, p.Feito, quer[p.ID])
		}
	}
	if r.Feitos != len(esperados) || r.Completo != (len(esperados) == r.Total && r.Total > 0) {
		t.Errorf("%s: feitos=%d completo=%v total=%d, esperava %d feitos", etapa, r.Feitos, r.Completo, r.Total, len(esperados))
	}
}

// retroagir faz o cadastro de fábrica parecer o de uma empresa antiga (linhas com mais de uma hora, editadas por migration):
// isso nunca marca o passo; só o serviço e o botão «Marcar como revisado» marcam.
// O gatilho de versão fica desligado só nesta transação, para a data de edição não andar junto.
func retroagir(t *testing.T, h *harness, empresa string) {
	t.Helper()
	for _, tabela := range []string{"plano_contas", "formas_pagamento"} {
		semGatilhos(t, h, `UPDATE `+tabela+` SET created_at = created_at - interval '2 hours', updated_at = updated_at - interval '2 hours'
			WHERE tenant_id = (SELECT id FROM tenants WHERE nome = $1)`, empresa)
	}
}

// semGatilhos executa o SQL de preparo (superusuário) com os gatilhos desligados só nesta transação: o gatilho de versão
// (app_avanca_versao_edicao) trocaria o updated_at retroagido pelo instante de agora.
func semGatilhos(t *testing.T, h *harness, q string, args ...any) {
	t.Helper()
	ctx := context.Background()
	tx, err := h.db.Sys.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	if _, err := tx.Exec(ctx, `SET LOCAL session_replication_role = replica`); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, q, args...); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestImplantacaoCadaPassoMarcaPelosDados(t *testing.T) {
	h := setup(t)
	const nome = "Implantacao Passos"
	c, _ := h.empresa(nome)
	ctx := context.Background()
	expect(t, h.anon().do("GET", "/v1/painel/implantacao", nil), 401)

	r := implantacao(t, c)
	if r.Total != 8 || len(r.Passos) != 8 || r.Passos[0].ID != "empresa" || r.Passos[7].ID != "venda" {
		t.Fatalf("o administrador vê os 8 passos na ordem da implantação: %+v", r)
	}
	for _, p := range r.Passos {
		if p.Rota == "" {
			t.Errorf("passo %s sem rota", p.ID)
		}
	}
	confereImpl(t, r, "empresa nova") // plano de contas e formas já vêm prontos: não contam como feitos

	// o que já vem pronto não conta, nem depois de a empresa ter mais de um minuto
	retroagir(t, h, nome)
	confereImpl(t, implantacao(t, c), "só o cadastro de fábrica")

	// dados da empresa e loja com CNPJ
	me := c.do("GET", "/v1/auth/me", nil).M()
	loja := me["loja_atual"].(map[string]any)["id"].(string)
	path := "/v1/lojas/" + loja + "/empresa"
	v := c.do("GET", path, nil).M()
	v["cnpj"], v["razao_social"], v["fantasia"], v["ie"], v["cep"], v["crt"] = cnpjLoja, "Implantacao LTDA", "Implantacao", "ISENTO", "44001000", 3
	for k, x := range map[string]string{"email": "empresa@nitrous.test", "telefone": "7532220000", "logradouro": "Rua de teste", "numero": "10", "bairro": "Centro", "cidade": "Feira de Santana", "uf": "BA"} {
		v[k] = x
	}
	v["inscricoes_st"] = []map[string]any{}
	expect(t, c.do("PUT", path, v), 200)
	confereImpl(t, implantacao(t, c), "empresa e loja", "empresa", "lojas")

	// certificado: vencido não conta; dentro da validade conta
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO fiscal_certificados (tenant_id, loja_id, titular, valido_de, valido_ate, impressao, pfx_cifrado, senha_cifrada)
		SELECT tenant_id, id, 'Implantacao LTDA', now() - interval '2 years', now() - interval '1 day', 'abc', '\x00', '\x00' FROM lojas WHERE id = $1`, loja); err != nil {
		t.Fatal(err)
	}
	confereImpl(t, implantacao(t, c), "certificado vencido", "empresa", "lojas")
	if _, err := h.db.Sys.Exec(ctx, `UPDATE fiscal_certificados SET valido_ate = $2 WHERE loja_id = $1`, loja, time.Now().AddDate(1, 0, 0)); err != nil {
		t.Fatal(err)
	}
	confereImpl(t, implantacao(t, c), "certificado válido", "empresa", "lojas", "certificado")

	// plano de contas: editar uma conta de fábrica (sistema) não prova revisão
	var plano []map[string]any
	c.do("GET", "/v1/financeiro/plano-contas", nil).JSON(&plano)
	var sistema, mae, comum map[string]any
	for _, p := range plano {
		switch p["codigo"] {
		case "1.2.1":
			sistema = p
		case "1.1":
			mae = p
		case "1.1.1":
			comum = p
		}
	}
	expect(t, c.do("PUT", "/v1/financeiro/plano-contas/"+sistema["id"].(string), map[string]any{"nome": "Comissão dos vendedores", "versao": sistema["atualizado_em"]}), 200)
	confereImpl(t, implantacao(t, c), "conta de fábrica editada", "empresa", "lojas", "certificado")
	// um SQL de migration não conta: só o serviço (e o botão) marcam
	if _, err := h.db.Sys.Exec(ctx, `UPDATE plano_contas SET nome = 'Aluguel do prédio' WHERE id = $1`, comum["id"]); err != nil {
		t.Fatal(err)
	}
	confereImpl(t, implantacao(t, c), "edição fora do serviço", "empresa", "lojas", "certificado")
	// criar uma conta pelo serviço marca
	expect(t, c.do("POST", "/v1/financeiro/plano-contas", map[string]any{"nome": "Conta nova", "conta_mae_id": mae["id"]}), 201)
	confereImpl(t, implantacao(t, c), "plano criado", "empresa", "lojas", "certificado", "plano_contas")

	// produto e cliente (montarVendas cadastra os dois)
	x := montarVendas(t, c)
	confereImpl(t, implantacao(t, c), "produto e cliente", "empresa", "lojas", "certificado", "plano_contas", "produtos", "clientes")

	// formas de pagamento: uma forma nova
	expect(t, c.do("POST", "/v1/financeiro/formas-pagamento", map[string]any{"nome": "Pix da loja", "tipo": "pix"}), 201)
	confereImpl(t, implantacao(t, c), "forma criada", "empresa", "lojas", "certificado", "plano_contas", "formas_pagamento", "produtos", "clientes")

	// primeira venda
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO pedidos(id,tenant_id,loja_id,etapa,numero_venda,situacao_venda_id,data_venda,total,total_produtos,token)
		SELECT gen_random_uuid(),tenant_id,id,'venda',1,$2,'2026-11-08',10,10,gen_random_uuid()::text FROM lojas WHERE id=$1`, loja, x.sitVen["Concretizada"]); err != nil {
		t.Fatal(err)
	}
	r = implantacao(t, c)
	confereImpl(t, r, "tudo feito", "empresa", "lojas", "certificado", "plano_contas", "formas_pagamento", "produtos", "clientes", "venda")

	// o mesmo cálculo serve ao widget do Painel (e, por ele, ao MCP consultar_painel)
	var dados map[string]struct {
		Status string         `json:"status"`
		Dados  map[string]any `json:"dados"`
	}
	rr := c.do("POST", "/v1/painel/dados", map[string]any{"widgets": []any{widget("impl", "implantacao")}})
	expect(t, rr, 200)
	rr.JSON(&dados)
	if dados["impl"].Status != "ok" || dados["impl"].Dados["completo"] != true || dados["impl"].Dados["feitos"] != float64(8) {
		t.Fatalf("widget implantacao: %s", rr.Body)
	}

	// excluir o produto desfaz o passo (a venda e o resto ficam)
	if _, err := h.db.Sys.Exec(ctx, `UPDATE itens SET deleted_at = now() WHERE tenant_id = (SELECT id FROM tenants WHERE nome = $1) AND tipo = 'produto'`, nome); err != nil {
		t.Fatal(err)
	}
	if f := feitosImpl(implantacao(t, c)); f["produtos"] || !f["venda"] {
		t.Errorf("produto excluído não conta: %v", f)
	}
}

func TestImplantacaoPermissoesIsolamentoECatalogo(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "Implantacao Permissoes")

	// o grupo só vê os passos que pode fazer
	u := usuarioComLojas(t, h, x.admin, "Implantacao Vendedor", []string{"cadastros.clientes.criar", "vendas.vendas.criar"}, []string{x.lojaA})
	r := implantacao(t, u)
	ids := []string{}
	for _, p := range r.Passos {
		ids = append(ids, p.ID)
	}
	if len(ids) != 2 || ids[0] != "clientes" || ids[1] != "venda" || r.Total != 2 {
		t.Fatalf("passos do vendedor: %v", ids)
	}
	// «Marcar como revisado»: só quem faz o passo; só os passos que já vêm prontos
	expect(t, u.do("POST", "/v1/painel/implantacao/plano_contas/revisar", nil), 403)
	f0 := usuarioComLojas(t, h, x.admin, "Implantacao Revisor", []string{"financeiro.auxiliares.editar"}, []string{x.lojaA})
	rev := f0.do("POST", "/v1/painel/implantacao/formas_pagamento/revisar", nil)
	expect(t, rev, 200)
	var revR implantacaoRes
	rev.JSON(&revR)
	if f := feitosImpl(revR); !f["formas_pagamento"] || f["plano_contas"] {
		t.Fatalf("revisar marca só o passo pedido: %v", f)
	}
	expect(t, f0.do("POST", "/v1/painel/implantacao/produtos/revisar", nil), 422)
	// o passo conferido é registrado uma vez; conferir de novo não muda nada e não registra (CON-70A)
	emp := h.tenantDe(t, "Implantacao Permissoes")
	conferidos := func() int {
		n, _ := registrosDe(t, h, emp, "implantacao", "passo_conferido", "api")
		return n
	}
	if n := conferidos(); n != 1 {
		t.Fatalf("passo conferido: %d registro(s)", n)
	}
	expect(t, f0.do("POST", "/v1/painel/implantacao/formas_pagamento/revisar", nil), 200)
	if n := conferidos(); n != 1 {
		t.Fatalf("conferir de novo não registra: %d", n)
	}
	// duas conferências ao mesmo tempo do mesmo passo registram uma vez
	var duas sync.WaitGroup
	for range 2 {
		duas.Add(1)
		go func() {
			defer duas.Done()
			if r := f0.do("POST", "/v1/painel/implantacao/plano_contas/revisar", nil); r.Status != 200 {
				t.Errorf("conferir ao mesmo tempo: %d %s", r.Status, r.Body)
			}
		}()
	}
	duas.Wait()
	if n := conferidos(); n != 2 {
		t.Fatalf("passo conferido ao mesmo tempo: %d registro(s), esperava 2", n)
	}
	// o grupo financeiro vê os dois passos do financeiro (e só eles)
	f := usuarioComLojas(t, h, x.admin, "Implantacao Financeiro", []string{"financeiro.auxiliares.editar"}, []string{x.lojaA})
	if r := implantacao(t, f); r.Total != 2 || r.Passos[0].ID != "plano_contas" || r.Passos[1].ID != "formas_pagamento" {
		t.Fatalf("passos do financeiro: %+v", r)
	}
	// sem nenhuma permissão de implantação: nada a fazer, e o checklist não vira «completo»
	n := usuarioComLojas(t, h, x.admin, "Implantacao Leitor", []string{"relatorios.vendas.ver"}, []string{x.lojaA})
	if r := implantacao(t, n); r.Total != 0 || r.Completo || len(r.Passos) != 0 {
		t.Fatalf("leitor sem passos: %+v", r)
	}

	// o widget está no catálogo para todos, sem permissão específica
	var cat struct {
		Widgets []struct {
			Tipo     string `json:"tipo"`
			Formato  string `json:"formato"`
			Liberado bool   `json:"liberado"`
		} `json:"widgets"`
	}
	n.do("GET", "/v1/painel/catalogo", nil).JSON(&cat)
	achou := false
	for _, w := range cat.Widgets {
		if w.Tipo == "implantacao" {
			achou = true
			if !w.Liberado || w.Formato != "implantacao" {
				t.Errorf("widget implantacao: %+v", w)
			}
		}
	}
	if !achou {
		t.Error("o widget implantacao deveria estar no catálogo")
	}
	rr := n.do("POST", "/v1/painel/dados", map[string]any{"widgets": []any{widget("impl", "implantacao")}})
	expect(t, rr, 200)

	// isolamento: o andamento de outra empresa não aparece
	y := montarPainel(t, h, "Implantacao Outra")
	if got := feitosImpl(implantacao(t, y.admin)); !got["clientes"] || !got["venda"] || !got["produtos"] {
		t.Fatalf("a outra empresa tem cliente, produto e venda: %v", got)
	}
	novo, _ := h.empresa("Implantacao Vazia")
	confereImpl(t, implantacao(t, novo), "empresa vazia ao lado de outra com dados")
}
