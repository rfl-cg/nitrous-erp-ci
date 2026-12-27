package app_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/integracoes/mercadopago"
)

// MP-04: maquininha Point contra o Mercado Pago falso. Desligada por padrão; envio só por pessoa e idempotente; «paga» só com a
// consulta da ordem conferida; a venda entra na conciliação de cartões e a baixa sai de lá; isolamento e MCP.

func montarPoint(t *testing.T, nome string) mpEnv {
	t.Helper()
	e := montarMP(t, nome)
	e.f.PointAviso = e.h.srv.URL + "/v1/publico/integracoes/mp-point"
	return e
}

func (e mpEnv) ligarPoint(t *testing.T) {
	t.Helper()
	r := e.c.do("PUT", "/v1/financeiro/mercado-pago/point/config", map[string]any{"ativo": true})
	expect(t, r, 200)
	if r.M()["point_ativo"] != true {
		t.Fatalf("point_ativo: %s", r.Body)
	}
}

func (e mpEnv) cobrar(lanc, terminal, chave string) resp {
	return e.c.do("POST", "/v1/financeiro/mercado-pago/point/cobrancas", map[string]any{"lancamento_id": lanc, "terminal_id": terminal, "chave": chave})
}

func (e mpEnv) pointDe(t *testing.T, lanc string) map[string]any {
	t.Helper()
	r := e.c.do("GET", "/v1/financeiro/lancamentos/"+lanc+"/mercado-pago/point", nil)
	expect(t, r, 200)
	return r.M()
}

func (e mpEnv) situacaoPoint(t *testing.T, lanc string) string {
	t.Helper()
	return e.pointDe(t, lanc)["cobrancas"].([]any)[0].(map[string]any)["situacao"].(string)
}

func TestMPPointDesligadoPorPadrao(t *testing.T) {
	e := montarPoint(t, "MP Point Desligado")
	lanc := e.receber(t, nil)[0]
	if p := e.pointDe(t, lanc); p["ativo"] != false || len(p["cobrancas"].([]any)) != 0 {
		t.Fatalf("a maquininha nasce desligada: %v", p)
	}
	expect(t, e.cobrar(lanc, mercadopago.TerminalFalso, uuid.NewString()), 409)
	expect(t, e.c.do("GET", "/v1/financeiro/mercado-pago/point/terminais", nil), 409)
	if e.f.Contagem("criar_ordem")+e.f.Contagem("terminais") != 0 {
		t.Fatal("desligada, nada vai ao Mercado Pago")
	}
}

func TestMPPointEnvioIdempotenteEPagamento(t *testing.T) {
	e := montarPoint(t, "MP Point Pagamento")
	e.ligarPoint(t)
	lanc := e.receber(t, nil)[0]

	r := e.c.do("GET", "/v1/financeiro/mercado-pago/point/terminais", nil)
	expect(t, r, 200)
	var terminais []map[string]any
	r.JSON(&terminais)
	if len(terminais) != 2 {
		t.Fatalf("terminais: %s", r.Body)
	}
	expect(t, e.cobrar(lanc, mercadopago.TerminalFalsoAvulso, uuid.NewString()), 422) // fora do modo integrado
	expect(t, e.cobrar(lanc, "PAX_A910__NAOEXISTE", uuid.NewString()), 422)

	// resposta perdida: a ordem existe no Mercado Pago, o reenvio com a mesma chave não cria outra
	chave := uuid.NewString()
	e.f.PerderResposta = 1
	expect(t, e.cobrar(lanc, mercadopago.TerminalFalso, chave), 409)
	if s := e.situacaoPoint(t, lanc); s != "criando" {
		t.Fatalf("situação sem resposta: %s", s)
	}
	r = e.cobrar(lanc, mercadopago.TerminalFalso, chave)
	expect(t, r, 201)
	id := r.M()["id"].(string)
	if r.M()["situacao"] != "aberta" {
		t.Fatalf("aberta: %s", r.Body)
	}
	// repetir o clique devolve a mesma; outra intenção é recusada; o link concorrente também
	if r2 := e.cobrar(lanc, mercadopago.TerminalFalso, chave); r2.Status != 201 || r2.M()["id"] != id {
		t.Fatalf("repetição: %d %s", r2.Status, r2.Body)
	}
	expect(t, e.cobrar(lanc, mercadopago.TerminalFalso, uuid.NewString()), 409)
	expect(t, e.c.do("POST", "/v1/financeiro/mercado-pago/links", map[string]any{"lancamento_id": lanc}), 409)
	if n := contar(t, e.h, `SELECT count(*) FROM mp_point_cobrancas`); n != 1 {
		t.Fatalf("linhas: %d", n)
	}
	if e.f.Contagem("criar_ordem") != 2 {
		t.Fatalf("chamadas de criação: %d", e.f.Contagem("criar_ordem"))
	}

	// aviso com assinatura errada não muda nada
	ordem := ""
	if err := e.h.db.Sys.QueryRow(context.Background(), `SELECT order_id FROM mp_point_cobrancas`).Scan(&ordem); err != nil {
		t.Fatal(err)
	}
	if st := e.f.AvisarOrdem(e.f.PointAviso, ordem, id, "processed", "7000001", "errado"); st != 401 {
		t.Fatalf("assinatura errada: %d", st)
	}
	if st := e.f.AvisarOrdem(e.f.PointAviso, ordem, id, "processed", "7000001", ""); st != 200 {
		t.Fatalf("aviso: %d", st)
	}
	if s := e.situacaoPoint(t, lanc); s != "aberta" { // o corpo diz «processed», mas quem manda é a consulta
		t.Fatalf("o aviso não basta para marcar paga: %s", s)
	}

	_, st := e.f.Maquininha(mercadopago.AcaoOrdem{Referencia: id, Acao: "pagar", Taxa: "2.00"})
	if st != 200 {
		t.Fatalf("aviso do pagamento: %d", st)
	}
	p := e.pointDe(t, lanc)["cobrancas"].([]any)[0].(map[string]any)
	if p["situacao"] != "paga" || p["liberado_em"] == "" {
		t.Fatalf("paga e liberada: %v", p)
	}
	if n := baixasDe(e.lanc(t, lanc)); n != 0 {
		t.Fatalf("a baixa é da conciliação de cartões, não do aviso: %d", n)
	}
	e.f.AvisarOrdem(e.f.PointAviso, ordem, id, "processed", "7000001", "") // aviso repetido
	for tabela, quero := range map[string]int{"cartao_transacoes": 1, "cartao_parcelas": 1, "cartao_pagamentos": 1} {
		if n := contar(t, e.h, `SELECT count(*) FROM `+tabela); n != quero {
			t.Fatalf("%s: %d", tabela, n)
		}
	}
	if contar(t, e.h, `SELECT count(*) FROM cartao_parcelas WHERE lancamento_id = $1 AND taxa_mdr = 2 AND situacao = 'paga'`, lanc) != 1 {
		t.Fatal("a parcela deveria estar ligada à conta, com a taxa")
	}
	expect(t, e.cobrar(lanc, mercadopago.TerminalFalso, uuid.NewString()), 409) // já paga

	// o repasse do relatório de liberações casa e a baixa sai com a taxa como despesa (CON-01)
	expect(t, e.c.do("POST", "/v1/financeiro/mercado-pago/repasses", map[string]any{}), 200)
	r = e.c.do("POST", "/v1/financeiro/cartoes/adquirentes/mercadopago_point/repasses/conciliar", nil)
	expect(t, r, 200)
	if r.M()["conciliados"].(float64) != 1 {
		t.Fatalf("conciliação: %s", r.Body)
	}
	if n := baixasDe(e.lanc(t, lanc)); n != 1 {
		t.Fatalf("baixas depois da conciliação: %d", n)
	}
}

func TestMPPointDivergenciaRecusaExpiraEstorno(t *testing.T) {
	e := montarPoint(t, "MP Point Estados")
	e.ligarPoint(t)
	nova := func(lanc string) string {
		r := e.cobrar(lanc, mercadopago.TerminalFalso, uuid.NewString())
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	agir := func(id, acao, valor string) {
		if _, st := e.f.Maquininha(mercadopago.AcaoOrdem{Referencia: id, Acao: acao, Valor: valor}); st != 200 {
			t.Fatalf("%s: aviso %d", acao, st)
		}
	}
	lanc := e.receber(t, nil)[0]
	agir(nova(lanc), "recusar", "")
	if s := e.situacaoPoint(t, lanc); s != "falhou" {
		t.Fatal(s)
	}
	agir(nova(lanc), "expirar", "")
	if s := e.situacaoPoint(t, lanc); s != "expirada" {
		t.Fatal(s)
	}
	// cancelar pela tela
	id := nova(lanc)
	r := e.c.do("POST", "/v1/financeiro/mercado-pago/point/cobrancas/"+id+"/cancelar", nil)
	expect(t, r, 200)
	if r.M()["situacao"] != "cancelada" {
		t.Fatalf("cancelada: %s", r.Body)
	}
	// valor diferente: conferência, nada de venda nem baixa; descartar libera
	id = nova(lanc)
	agir(id, "pagar", "1.00")
	if s := e.situacaoPoint(t, lanc); s != "conferencia" {
		t.Fatal(s)
	}
	if contar(t, e.h, `SELECT count(*) FROM cartao_transacoes`) != 0 {
		t.Fatal("divergência não entra na conciliação")
	}
	expect(t, e.cobrar(lanc, mercadopago.TerminalFalso, uuid.NewString()), 409)
	expect(t, e.c.do("POST", "/v1/financeiro/mercado-pago/point/cobrancas/"+id+"/cancelar?conferi=true", nil), 200)
	// estorno antes da baixa: a venda é cancelada e a conta pode ser cobrada de novo
	id = nova(lanc)
	agir(id, "pagar", "")
	agir(id, "reembolsar", "")
	if s := e.situacaoPoint(t, lanc); s != "estornada" {
		t.Fatal(s)
	}
	if contar(t, e.h, `SELECT count(*) FROM cartao_parcelas WHERE lancamento_id = $1`, lanc) != 0 || contar(t, e.h, `SELECT count(*) FROM cartao_pagamentos`) != 0 {
		t.Fatal("o estorno deveria soltar a conta e apagar o repasse pendente")
	}
	nova(lanc)
}

func TestMPPointIsolamentoMCPEAgente(t *testing.T) {
	e := montarPoint(t, "MP Point Iso A")
	e.ligarPoint(t)
	lanc := e.receber(t, nil)[0]
	r := e.cobrar(lanc, mercadopago.TerminalFalso, uuid.NewString())
	expect(t, r, 201)
	id := r.M()["id"].(string)

	// chave de API não manda cobrança para a maquininha
	chave, _ := e.h.chaveMCP(t, e.c, "Agente", "mcp:read", "mcp:write")
	agente := &client{h: e.h, token: chave}
	if st := agente.do("POST", "/v1/financeiro/mercado-pago/point/cobrancas", map[string]any{"lancamento_id": lanc, "terminal_id": mercadopago.TerminalFalso, "chave": uuid.NewString()}).Status; st != 401 && st != 403 {
		t.Fatalf("chave de API: %d", st)
	}
	s := e.h.sessaoMCP(t, e.c, "mcp:read")
	res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: "listar_cobrancas_point", Arguments: map[string]any{"lancamento_id": lanc}})
	if err != nil || res.IsError {
		t.Fatalf("listar_cobrancas_point: %v %+v", err, res)
	}
	if b, _ := json.Marshal(res); !strings.Contains(string(b), id) || strings.Contains(string(b), "APP_USR") {
		t.Fatalf("resposta do MCP: %s", b)
	}
	res, err = s.CallTool(context.Background(), &mcp.CallToolParams{Name: "listar_cobrancas_point_pendentes", Arguments: map[string]any{}})
	if err != nil || res.IsError {
		t.Fatalf("listar_cobrancas_point_pendentes: %v %+v", err, res)
	}
	if b, _ := json.Marshal(res); !strings.Contains(string(b), id) || strings.Contains(string(b), "APP_USR") {
		t.Fatalf("pendentes pelo MCP: %s", b)
	}

	b, _ := e.h.empresa("MP Point Iso B")
	expect(t, b.do("GET", "/v1/financeiro/lancamentos/"+lanc+"/mercado-pago/point", nil), 404)
	expect(t, b.do("POST", "/v1/financeiro/mercado-pago/point/cobrancas/"+id+"/consultar", nil), 404)
	expect(t, b.do("POST", "/v1/financeiro/mercado-pago/point/cobrancas/"+id+"/cancelar", nil), 404)
	var tenantB uuid.UUID
	if err := e.h.db.Sys.QueryRow(context.Background(), `SELECT id FROM tenants WHERE nome = 'MP Point Iso B'`).Scan(&tenantB); err != nil {
		t.Fatal(err)
	}
	txEmpresa(t, e.h, tenantB, false, func(ctx context.Context, tx pgx.Tx) error {
		var outras int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM mp_point_cobrancas`).Scan(&outras); err != nil {
			return err
		}
		if outras != 0 {
			t.Fatalf("a empresa B enxerga %d cobrança(s) da A", outras)
		}
		return nil
	})
	if _, err := e.h.db.Sys.Exec(context.Background(), `INSERT INTO mp_point_cobrancas (id, tenant_id, loja_id, conexao_id, lancamento_id, chave, terminal_id, valor)
		SELECT gen_random_uuid(), $1, loja_id, conexao_id, lancamento_id, gen_random_uuid(), terminal_id, valor FROM mp_point_cobrancas`, tenantB); err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta deveria barrar: %v", err)
	}
	var n int
	if err := e.h.api.Sys.QueryRow(context.Background(), `SELECT count(*) FROM mp_point_cobrancas`).Scan(&n); err == nil {
		t.Fatal("o papel sys não lê a tabela")
	}
}
