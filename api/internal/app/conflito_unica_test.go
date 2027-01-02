package app_test

import (
	"context"
	"net/url"
	"testing"
	"time"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/db/dbtest"
)

// TEST-15: cada chamada de db.UnicaEmConflito tem um teste do FLUXO (rota HTTP): a duplicata devolve 409 com a mensagem exata
// da tela, e não o erro cru do banco (500). O teste do helper prova só a troca; aqui se prova que a restrição citada existe.

// exigirConflito confere o 409 do RFC 9457 (Problem Details do Huma) com a mensagem exata em `detail`.
func exigirConflito(t *testing.T, r resp, msg string) {
	t.Helper()
	expect(t, r, 409)
	m := r.M()
	if m["detail"] != msg || m["title"] != "Conflict" {
		t.Fatalf("conflito sem a mensagem esperada:\n quero %q\n veio  %s", msg, r.Body)
	}
}

// corridaDeUnica reproduz a corrida sem concorrência de verdade: uma transação do superusuário grava a linha concorrente e
// fica aberta; o pedido da pessoa não a enxerga (a conferência prévia passa), trava no índice único e, quando a outra
// transação confirma, o banco devolve a violação. `trecho` identifica o comando do pedido que fica esperando.
func corridaDeUnica(t *testing.T, h *harness, trecho, insercao string, args []any, chamar func() resp) resp {
	t.Helper()
	return corridaDeTrava(t, h, "o índice único", trecho, insercao, args, chamar)
}

// corridaDeTrava é a corrida de corridaDeUnica para qualquer trava (ITM-24: trava de linha): o comando do superusuário fica
// aberto, o pedido espera no comando com `trecho` (o teste falha se ele não esperar) e termina depois da confirmação.
func corridaDeTrava(t *testing.T, h *harness, oQue, trecho, insercao string, args []any, chamar func() resp) resp {
	t.Helper()
	return corridaDeTravas(t, h, oQue, trecho, insercao, args, chamar)[0]
}

// corridaDeTravas é a corridaDeTrava com vários pedidos: cada um só começa depois que o anterior ficou esperando (é a ordem da
// fila da trava), todos concorrem de fato e as respostas vêm na ordem dos pedidos.
func corridaDeTravas(t *testing.T, h *harness, oQue, trecho, insercao string, args []any, chamadas ...func() resp) []resp {
	t.Helper()
	ctx := context.Background()
	tx, err := h.db.Sys.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, insercao, args...); err != nil {
		t.Fatal(err)
	}
	saidas := make([]chan resp, len(chamadas))
	for i, chamar := range chamadas {
		saidas[i] = make(chan resp, 1)
		go func() { saidas[i] <- chamar() }()
		dbtest.Esperar(t, func() bool {
			var n int
			if err := h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND pid <> pg_backend_pid() AND wait_event_type = 'Lock' AND query LIKE $1`, "%"+trecho+"%").Scan(&n); err != nil {
				t.Fatal(err)
			}
			return n > i
		}, 15*time.Second, func() string { return "o pedido não ficou esperando " + oQue + ": " + trecho })
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	out := make([]resp, len(chamadas))
	for i := range saidas {
		select {
		case out[i] = <-saidas[i]:
		case <-time.After(15 * time.Second):
			t.Fatal("o pedido não terminou depois da confirmação da linha concorrente")
		}
	}
	return out
}

// painel/layouts.go:220 e :221
func TestConflitoUnicaPainelLayouts(t *testing.T) {
	h := setup(t)
	c, email := h.empresa("Conflito Painel")
	itens := []map[string]any{itemLayout("k1", "kpi_faturamento", "S")}
	expect(t, c.do("POST", "/v1/painel/layouts", map[string]any{"nome": "Meu dia", "itens": itens}), 201)
	exigirConflito(t, c.do("POST", "/v1/painel/layouts", map[string]any{"nome": "meu DIA", "itens": itens}), "Você já tem um layout com esse nome.")

	// o padrão que outra aba tomou no meio do pedido
	tenant, user := tenantDe(t, h, email), usuarioPorEmail(t, h, email)
	r := corridaDeUnica(t, h, "INSERT INTO painel_layouts", `INSERT INTO painel_layouts (id, tenant_id, user_id, nome, itens, padrao) VALUES (gen_random_uuid(), $1, $2, 'Outra aba', '[]', true)`,
		[]any{tenant, user}, func() resp {
			return c.do("POST", "/v1/painel/layouts", map[string]any{"nome": "Padrão daqui", "itens": itens, "padrao": true})
		})
	exigirConflito(t, r, "Outro layout acabou de ser definido como padrão. Tente novamente.")
}

// relatorios/personalizados.go:754 (criar) e :787 (renomear)
func TestConflitoUnicaRelatorioPersonalizadoNome(t *testing.T) {
	h := setup(t)
	c := montarPers(t, h, "Conflito Relatorio")
	def := defVendas(map[string]any{"colunas": []string{"cliente", "valor"}})
	a := c.x.admin.do("POST", "/v1/relatorios-personalizados", entradaPers("Vendas do mês", "eu", def))
	expect(t, a, 201)
	const msg = "Você já tem um relatório personalizado com este nome."
	exigirConflito(t, c.x.admin.do("POST", "/v1/relatorios-personalizados", entradaPers("vendas DO mês", "eu", def)), msg)
	b := c.x.admin.do("POST", "/v1/relatorios-personalizados", entradaPers("Outro relatório", "eu", def))
	expect(t, b, 201)
	exigirConflito(t, c.x.admin.do("PUT", "/v1/relatorios-personalizados/"+b.M()["id"].(string), entradaPers("VENDAS do mês", "eu", def)), msg)
}

// marketing/roi_campanhas.go:165
func TestConflitoUnicaCampanhaROIPromocaoJaVinculada(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Conflito ROI")
	hoje := diaRelogio(0)
	r := c.do("POST", "/v1/marketing/campanhas", map[string]any{"nome": "E-mail único", "combinar": "e", "condicoes": []any{}, "blocos": []any{}})
	expect(t, r, 200)
	promocao := r.M()["id"].(string)
	campanhaROI(t, c, "Primeira", hoje, promocao)
	r = c.do("POST", rotaCampanhasROI, map[string]any{
		"nome": "Segunda", "canal": "Instagram", "inicio": hoje, "fim": hoje, "ativo": true, "email_campanha_id": promocao,
		"custos": []map[string]string{{"data": hoje, "descricao": "Anúncio", "valor": "4.00"}},
	})
	exigirConflito(t, r, "A promoção por e-mail ou o lançamento financeiro já está vinculado a uma campanha.")
}

// migracao/api_job.go:259 (iniciar) e :299 (retomar): já há uma execução ativa na empresa (índice migracao_gc_execucoes_ativa)
func TestConflitoUnicaMigracaoGCEmAndamento(t *testing.T) {
	k := novoCenarioGC(t, "Conflito Migracao")
	k.conectar(t)
	ctx := context.Background()
	if _, err := k.h.db.Sys.Exec(ctx, `INSERT INTO migracao_gc_execucoes (tenant_id, status, recursos) VALUES ($1, 'executando', '{clientes}')`, k.tenant); err != nil {
		t.Fatal(err)
	}
	r := k.c.do("POST", "/v1/migracao-gestaoclick/api/execucoes", map[string]any{"recursos": []string{"clientes"}, "opcoes": map[string]any{"historico_desde": ""}})
	exigirConflito(t, r, "Já há uma migração do GestãoClick em andamento nesta empresa. Acompanhe-a ou cancele-a antes.")

	var parada string
	if err := k.h.db.Sys.QueryRow(ctx, `INSERT INTO migracao_gc_execucoes (tenant_id, status, recursos) VALUES ($1, 'interrompida', '{clientes}') RETURNING id::text`, k.tenant).Scan(&parada); err != nil {
		t.Fatal(err)
	}
	exigirConflito(t, k.c.do("POST", "/v1/migracao-gestaoclick/api/execucoes/"+parada+"/retomar", nil), "Já há outra migração do GestãoClick em andamento nesta empresa.")
}

// plataforma/suporte.go:118: o mesmo código de relato gravado por outra pessoa no meio do pedido (a conferência prévia já
// cobre o caso sem corrida e tem o próprio teste)
func TestConflitoUnicaSuporteCodigoDeRelato(t *testing.T) {
	h := setup(t)
	c, email := h.empresa("Conflito Suporte")
	tenant, user := tenantDe(t, h, email), usuarioPorEmail(t, h, email)
	r := corridaDeUnica(t, h, "INSERT INTO suporte_chamados", `INSERT INTO suporte_chamados (id, tenant_id, user_id, autor_nome, autor_email, origem_id, assunto) VALUES (gen_random_uuid(), $1, $2, 'Colega', 'colega@nitrous.test', 'corrida-origem', 'relato do colega')`,
		[]any{tenant, user}, func() resp {
			return c.do("POST", "/v1/suporte/chamados", map[string]any{"mensagem": "relato do administrador", "origem_id": "corrida-origem"})
		})
	exigirConflito(t, r, "Este código de relato já foi usado.")
}

// financeiro/cartoes.go:525: a mesma venda (NSU) gravada por outra importação no meio do pedido
func TestConflitoUnicaCartaoVendaJaImportada(t *testing.T) {
	e := montarCartoes(t, "Conflito Cartao")
	// a chave de uma venda do arquivo, lida de uma segunda empresa que o importa antes
	outra, _ := e.h.empresa("Conflito Cartao Outra")
	cap := lerFixtureStone(t, "captura.xml")
	expect(t, outra.upload("/v1/financeiro/cartoes/adquirentes/stone/arquivo", "stone.xml", cap), 201)
	ctx := context.Background()
	var chave string
	if err := e.h.db.Sys.QueryRow(ctx, `SELECT chave FROM cartao_transacoes ORDER BY chave LIMIT 1`).Scan(&chave); err != nil {
		t.Fatal(err)
	}
	tenant := tenantDe(t, e.h, e.email)
	var loja uuid.UUID
	if err := e.h.db.Sys.QueryRow(ctx, `SELECT id FROM lojas WHERE tenant_id = $1 LIMIT 1`, tenant).Scan(&loja); err != nil {
		t.Fatal(err)
	}
	r := corridaDeUnica(t, e.h, "INSERT INTO cartao_transacoes", `INSERT INTO cartao_transacoes (tenant_id, loja_id, adquirente, chave) VALUES ($1, $2, 'stone', $3)`,
		[]any{tenant, loja, chave}, func() resp {
			return e.c.upload("/v1/financeiro/cartoes/adquirentes/stone/arquivo", "stone.xml", cap)
		})
	exigirConflito(t, r, "A venda "+chave+" já foi importada em outra loja.")
}

// canais/service.go:503: a conta do canal já está ligada a outra empresa (o índice é global). O retorno do OAuth é um
// redirecionamento (303) para a tela, e a mensagem exata vai no parâmetro `mensagem`; um erro cru do banco viraria o texto genérico.
func TestConflitoUnicaCanalContaDeOutraEmpresa(t *testing.T) {
	h := setup(t)
	a := novoCenarioCanais(t, h, "Conflito Canal A")
	b := h.outraEmpresaCanais(t, "Conflito Canal B", a.mundo)
	a.conectar(t, "V-CONFLITO", "PJ")
	b.mundo.DefinirVendedor("V-CONFLITO", "PJ")
	r := b.iniciar(t, map[string]any{"canal": "fake", "loja_id": b.loja})
	expect(t, r, 200)
	u, _ := url.Parse(r.M()["url"].(string))
	loc, err := url.Parse(b.retorno(t, u.Query().Get("state"), "ok-codigo"))
	if err != nil {
		t.Fatal(err)
	}
	if loc.Query().Get("conexao") != "erro" || loc.Query().Get("mensagem") != "Esta conta do canal já está conectada a outra empresa. Desconecte-a na outra empresa antes de conectá-la nesta." {
		t.Fatalf("retorno sem a mensagem esperada: %s", loc)
	}
}
