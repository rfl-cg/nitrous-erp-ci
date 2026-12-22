package app_test

import (
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/integracoes/mercadopago"
)

// MP-04, segunda revisão: a conta a receber com cobrança viva (maquininha ou link) não some nem é recriada; pagamento de conta que
// já sumiu aparece para uma pessoa; conexão que cai não prende a cobrança; a rotina olha primeiro as sem desfecho.

func recusado(t *testing.T, r resp, trecho string) {
	t.Helper()
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), trecho) {
		t.Fatalf("esperava «%s»: %s", trecho, r.Body)
	}
}

func (e mpEnv) vivas(t *testing.T, venda string) []string {
	t.Helper()
	var ids []string
	rows, err := e.h.db.Sys.Query(t.Context(), `SELECT id::text FROM lancamentos WHERE origem_id = $1 AND deleted_at IS NULL ORDER BY parcela`, venda)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	return ids
}

func TestMPPointVendaComCobrancaNaoERecriada(t *testing.T) {
	e := montarPoint(t, "MP Point Venda")
	e.ligarPoint(t)
	x := montarVendas(t, e.c)
	corpo := func(venc string) map[string]any {
		return map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "itens": []map[string]any{{"item_id": x.servico, "quantidade": "1"}},
			"parcelas": []map[string]any{{"vencimento": venc, "valor": "250,00", "forma_id": e.forma}}}
	}
	r := e.c.do("POST", "/v1/vendas", corpo(diaRelogio(10)))
	expect(t, r, 201)
	venda := r.M()["id"].(string)
	lanc := e.vivas(t, venda)[0]
	id := e.cobrarOk(t, lanc)
	// venda com financeiro lançado é travada (editar não mexe no pagamento): quem tira a conta é a mudança de situação
	reabrirECancelar := func() {
		t.Helper()
		for _, sit := range []string{"Em aberto", "Cancelada"} {
			recusado(t, e.c.do("PUT", "/v1/vendas/"+venda+"/situacao", map[string]any{"situacao_id": x.sitVen[sit]}), "maquininha")
		}
		expect(t, e.c.do("PUT", "/v1/vendas/"+venda, corpo(diaRelogio(20))), 200)
		if v := e.vivas(t, venda); len(v) != 1 || v[0] != lanc {
			t.Fatalf("a conta foi recriada: %v", v)
		}
	}
	reabrirECancelar()
	e.agir(t, id, "pagar", "")
	if s := e.situacaoPoint(t, lanc); s != "paga" {
		t.Fatal(s)
	}
	reabrirECancelar()
}

func TestMPPointContaComCobrancaNaoSaiNemMuda(t *testing.T) {
	e, lanc := prepararPoint(t, "MP Point Segura")
	id := e.cobrarOk(t, lanc)
	base := "/v1/financeiro/contas-a-receber"
	recusado(t, e.c.do("POST", base+"/excluir", map[string]any{"ids": []string{lanc}}), "maquininha")
	recusado(t, e.c.do("POST", base+"/"+lanc+"/cancelar", nil), "maquininha")
	recusado(t, e.c.do("PUT", base+"/"+lanc, e.b.receber(map[string]any{"pessoa_id": e.cliente, "vencimento": diaRelogio(10), "valor": "400,00"})), "maquininha")
	e.agir(t, id, "expirar", "")
	// link aberto também segura; cancelado, libera
	link := e.criarLink(t, lanc)
	recusado(t, e.c.do("POST", base+"/excluir", map[string]any{"ids": []string{lanc}}), "link de pagamento")
	expect(t, e.c.do("POST", "/v1/financeiro/mercado-pago/links/"+link["id"].(string)+"/cancelar", nil), 200)
	expect(t, e.c.do("POST", base+"/excluir", map[string]any{"ids": []string{lanc}}), 200)
}

func TestMPPointPagamentoDeContaExcluida(t *testing.T) {
	e, lanc := prepararPoint(t, "MP Point Orfa")
	id := e.cobrarOk(t, lanc)
	// dado antigo (ou outro caminho): a conta sumiu com a cobrança no aparelho
	e.sql(t, `UPDATE lancamentos SET deleted_at = now() WHERE id = $1`, lanc)
	if st := e.agir(t, id, "pagar", ""); st != 200 {
		t.Fatalf("o aviso tem de ser aceito: %d", st)
	}
	if s, _ := e.linha(t, id); s != "conferencia" {
		t.Fatal(s)
	}
	r := e.c.do("GET", "/v1/financeiro/mercado-pago/point/pendentes", nil)
	expect(t, r, 200)
	if b := string(r.Body); !strings.Contains(b, id) || !strings.Contains(b, `"conta_excluida":true`) {
		t.Fatalf("pendentes: %s", b)
	}
	expect(t, e.conferido(id), 200)

	// o mesmo com o link de pagamento
	outra := e.receber(t, nil)[0]
	link := e.criarLink(t, outra)
	e.sql(t, `UPDATE lancamentos SET deleted_at = now() WHERE id = $1`, outra)
	e.f.PagarPorReferencia(link["id"].(string), decimal.Zero, true)
	var sit string
	if err := e.h.db.Sys.QueryRow(t.Context(), `SELECT situacao FROM mp_cobrancas WHERE id = $1`, link["id"]).Scan(&sit); err != nil {
		t.Fatal(err)
	}
	if sit != "conferencia" {
		t.Fatalf("link de conta excluída: %s", sit)
	}
}

func TestMPPointConexaoQueCai(t *testing.T) {
	e, lanc := prepararPoint(t, "MP Point Queda")
	id := e.cobrarOk(t, lanc)
	recusado(t, e.c.do("POST", "/v1/integracoes/conexoes/"+e.conn+"/desconectar", nil), "maquininha")
	// a conexão morre do lado do provedor
	e.sql(t, `UPDATE integracoes_conexoes SET estado = 'reconectar' WHERE id = $1`, e.conn)
	e.rodada(t)
	if s, _ := e.linha(t, id); s != "conferencia" {
		t.Fatal(s)
	}
	expect(t, e.conferido(id), 200)
	expect(t, e.c.do("POST", "/v1/integracoes/conexoes/"+e.conn+"/desconectar", nil), 204)
}

func TestMPPointOrdemQueSumiu(t *testing.T) {
	e, lanc := prepararPoint(t, "MP Point Sumiu")
	id := e.cobrarOk(t, lanc)
	e.f.Maquininha(mercadopago.AcaoOrdem{Referencia: id, Acao: "sumir", Entregar: new(bool)})
	e.sql(t, `UPDATE mp_point_cobrancas SET created_at = now() - interval '2 hours'`)
	e.rodada(t)
	if s, _ := e.linha(t, id); s != "conferencia" {
		t.Fatal(s)
	}
	expect(t, e.conferido(id), 200)
}

func TestMPPointRotinaOlhaAsSemDesfechoPrimeiro(t *testing.T) {
	e, lanc := prepararPoint(t, "MP Point Fila")
	id := e.cobrarOk(t, lanc)
	e.f.Maquininha(mercadopago.AcaoOrdem{Referencia: id, Acao: "pagar", Entregar: new(bool)}) // o aviso se perdeu
	// muitas vendas já liberadas, mais antigas na fila que a aberta
	for i := range 45 {
		outra := e.receber(t, nil)[0]
		e.sql(t, `INSERT INTO mp_point_cobrancas (id, tenant_id, loja_id, conexao_id, lancamento_id, chave, terminal_id, valor, situacao, order_id, liberado_em, updated_at)
			SELECT gen_random_uuid(), tenant_id, loja_id, conexao_id, $2, gen_random_uuid(), terminal_id, valor, 'paga', $3, current_date, now() - interval '3 days'
			FROM mp_point_cobrancas WHERE id = $1`, id, outra, "ORDVELHA"+strconv.Itoa(i))
	}
	e.rodada(t)
	if s, _ := e.linha(t, id); s != "paga" {
		t.Fatalf("a aberta ficou atrás das liberadas: %s", s)
	}
}

func TestMPPointLinkPagoSemBaixaRecusaMaquininha(t *testing.T) {
	e, lanc := prepararPoint(t, "MP Point Link Pago")
	link := e.criarLink(t, lanc)
	e.f.PagarPorReferencia(link["id"].(string), decimal.RequireFromString("450.00"), true) // vai para conferência, sem baixa
	recusado(t, e.cobrar(lanc, mercadopago.TerminalFalso, uuid.NewString()), "link de pagamento")
}

func TestMPPointOutrasCobrancasEBaixaManual(t *testing.T) {
	e, lanc := prepararPoint(t, "MP Point Outras")
	e.cobrarOk(t, lanc)
	r := e.c.do("POST", "/v1/financeiro/boletos", map[string]any{"lancamento_ids": []string{lanc}})
	expect(t, r, 201)
	if b := string(r.Body); !strings.Contains(b, "maquininha") || contar(t, e.h, `SELECT count(*) FROM boletos`) != 0 {
		t.Fatalf("boleto: %s", b)
	}
	recusado(t, e.c.do("POST", "/v1/financeiro/pix", map[string]any{"lancamento_id": lanc}), "maquininha")
	base := "/v1/financeiro/contas-a-receber"
	recusado(t, e.c.do("POST", base+"/"+lanc+"/baixas", map[string]any{}), "cobranca-na-maquininha")
	recusado(t, e.c.do("POST", base+"/baixar-lote", map[string]any{"ids": []string{lanc}}), "cobranca-na-maquininha")
	if baixasDe(e.lanc(t, lanc)) != 0 {
		t.Fatal("baixou sem confirmação")
	}
	expect(t, e.c.do("POST", base+"/"+lanc+"/baixas", map[string]any{"confirmar_cobranca_na_maquininha": true}), 200)
}

func TestMPPointRecusaDeTerminalAlheioNaoDesconecta(t *testing.T) {
	e, lanc := prepararPoint(t, "MP Point 403")
	e.f.SimularCriacao("sem_permissao")
	expect(t, e.cobrar(lanc, mercadopago.TerminalFalso, uuid.NewString()), 409)
	if n := contar(t, e.h, `SELECT count(*) FROM integracoes_conexoes WHERE estado = 'conectada'`); n != 1 {
		t.Fatal("um 403 da maquininha derrubou a conexão")
	}
}

func TestMPPointAvisoSemReferenciaAntesDaOrdemGravada(t *testing.T) {
	e, lanc := prepararPoint(t, "MP Point SemRef")
	e.f.SimularCriacao("perdida")
	expect(t, e.cobrar(lanc, mercadopago.TerminalFalso, uuid.NewString()), 409)
	// o aviso chega sem external_reference para uma ordem que o Nitrous ainda não conhece: o Mercado Pago tem de repetir
	if st := e.f.AvisarOrdem(e.f.PointAviso, "ORDDESCONHECIDA", "", "processed", "7000001", ""); st != 503 {
		t.Fatalf("aviso sem referência: %d", st)
	}
}
