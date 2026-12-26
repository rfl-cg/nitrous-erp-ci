package app_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/eventos"
	"nitrous/api/internal/platform/pontos"
)

// FID-03: a mesclagem não muda a validade de nenhum ponto. Cada cenário roda em dois «mundos» na mesma empresa: um par de cadastros que
// nunca é mesclado e um par igual que é. Em toda data futura o saldo do mesclado tem de ser a soma dos dois saldos separados.

type mundoPontos struct {
	t *testing.T
	h *harness
	c *client
	x cenarioVenda
}

func novoMundoPontos(t *testing.T, nome string) mundoPontos {
	t.Helper()
	h := setup(t)
	preparaTempo(t, h)
	c, _ := h.empresa(nome)
	return mundoPontos{t: t, h: h, c: c, x: montarVendas(t, c)}
}

// venda de qtd unidades (15,60 cada; 1 ponto por real) com pontos que valem meses meses.
func (m mundoPontos) venda(cliente string, qtd, meses int) string {
	m.t.Helper()
	ligarFidelidade(m.t, m.c, m.x.b.loja, map[string]any{"validade_meses": meses})
	return vendaPontos(m.t, m.c, m.x, fmt.Sprint(qtd), map[string]any{"cliente_id": cliente})["id"].(string)
}

func (m mundoPontos) resgate(cliente string) {
	m.t.Helper()
	r := m.c.do("POST", "/v1/clientes/"+cliente+"/fidelidade/resgatar", map[string]any{"loja_id": m.x.b.loja, "pontos": 100})
	if r.Status != 201 && r.Status != 409 {
		m.t.Fatalf("resgate: %d %s", r.Status, r.Body)
	}
}

func (m mundoPontos) devolver(venda string, qtd int) {
	m.t.Helper()
	r := m.c.do("POST", "/v1/devolucoes", map[string]any{"pedido_id": venda, "tipo": "devolucao", "destino": "vale", "itens": []map[string]any{{"ordem": 1, "quantidade": fmt.Sprint(qtd)}}})
	if r.Status >= 500 {
		m.t.Fatalf("devolução: %d %s", r.Status, r.Body)
	}
}

// compara o mesclado com a soma dos dois separados hoje e depois de cada passagem mensal da rotina de expiração.
func (m mundoPontos) conferirValidade(rotulo, a, b, fica string) {
	m.t.Helper()
	for mes := 0; mes <= 13; mes++ {
		if mes > 0 {
			novaRodada(m.t, m.h)
			rodaTempo(m.t, m.h, relogioFixo(m.t).AddDate(0, mes, 2))
		}
		separados, junto := saldoPontos(m.t, m.c, a)+saldoPontos(m.t, m.c, b), saldoPontos(m.t, m.c, fica)
		if separados != junto {
			m.t.Fatalf("%s, mês %d: separados %d, mesclado %d", rotulo, mes, separados, junto)
		}
	}
}

// O exemplo da revisão: quem fica ganhou pontos que valem mais e já gastou; os do absorvido vencem antes e têm de vencer mesmo assim.
func TestFidelidadeMesclagemNaoMudaAValidade(t *testing.T) {
	m := novoMundoPontos(t, "Fidelidade Validade Mescla")
	fica, absorvido := clienteNovoPontos(t, m.c, "Fica"), m.x.cliente
	m.venda(fica, 8, 6) // 124 pontos por 6 meses
	m.resgate(fica)     // gasta 100
	m.venda(absorvido, 8, 1)
	mesclarClientes(t, m.c, fica, absorvido)
	if n := saldoPontos(t, m.c, fica); n != 148 {
		t.Fatalf("saldo: %d", n)
	}
	rodaTempo(t, m.h, relogioFixo(t).AddDate(0, 1, 2))
	if n := saldoPontos(t, m.c, fica); n != 24 {
		t.Fatalf("os 124 do absorvido vencem em 1 mês: %d", n)
	}
}

// Devolução depois da mesclagem (e de uma corrente delas) tira do lote daquela venda, como sem mesclar.
func TestFidelidadeMesclagemDevolucaoNoLoteDaVenda(t *testing.T) {
	m := novoMundoPontos(t, "Fidelidade Lote Mescla")
	a, b := m.x.cliente, clienteNovoPontos(t, m.c, "Separado B")
	ma, mb, mc := clienteNovoPontos(t, m.c, "Mesclado A"), clienteNovoPontos(t, m.c, "Mesclado B"), clienteNovoPontos(t, m.c, "Mesclado C")
	m.venda(a, 8, 1)
	m.venda(ma, 8, 1)
	longa, mlonga := m.venda(a, 8, 11), m.venda(ma, 8, 11)
	mesclarClientes(t, m.c, mb, ma)
	mesclarClientes(t, m.c, mc, mb)
	m.devolver(longa, 8)
	m.devolver(mlonga, 8)
	m.conferirValidade("devolução da venda longa", a, b, mc)
}

// O cenário da revisão: devolver, depois da mesclagem, uma venda cujos pontos já tinham sido gastos mexe só nos lotes do mesmo cadastro
// de origem; os do outro vencem na data deles.
func TestFidelidadeMesclagemDevolucaoDePontosGastos(t *testing.T) {
	m := novoMundoPontos(t, "Fidelidade Gasto Mescla")
	x, y := m.x.cliente, clienteNovoPontos(t, m.c, "Ipsilon")
	mx, my := clienteNovoPontos(t, m.c, "Mesclado X"), clienteNovoPontos(t, m.c, "Mesclado Y")
	marco, mmarco := m.venda(x, 7, 3), m.venda(mx, 7, 3)
	m.venda(x, 7, 12)
	m.venda(mx, 7, 12)
	m.resgate(x)
	m.resgate(mx)
	m.venda(y, 7, 6)
	m.venda(my, 7, 6)
	mesclarClientes(t, m.c, my, mx)
	m.devolver(marco, 7)
	m.devolver(mmarco, 7)
	m.conferirValidade("devolução de pontos gastos", x, y, my)
}

// FID-02: a chave do aviso já mandado não muda com a conta nova (lote todo devolvido continua contando para a data, como antes).
func TestFidelidadeAvisoNaoRepeteDepoisDaAtualizacao(t *testing.T) {
	h := setup(t)
	preparaTempo(t, h)
	c, _ := h.empresa("Loja Fidelidade Chave")
	x := montarVendas(t, c)
	m := mundoPontos{t: t, h: h, c: c, x: x}
	devolvida := m.venda(x.cliente, 7, 1)
	m.venda(x.cliente, 7, 2)
	m.devolver(devolvida, 7)
	h.sysExec(t, `UPDATE pessoas SET promo_email_consentimento = true WHERE id = $1`, x.cliente)
	var tenant uuid.UUID
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT id FROM tenants WHERE nome = 'Loja Fidelidade Chave'`).Scan(&tenant); err != nil {
		t.Fatal(err)
	}
	// a marca que o aviso deixou antes da atualização: cliente e data do primeiro lote, mesmo devolvido
	h.sysExec(t, `INSERT INTO evento_marcas (tenant_id, chave, expira_em) SELECT $1, 'fidelidade.vencendo:' || $2 || ':' || min(expira_em), current_date + 90
		FROM fidelidade_movimentos WHERE cliente_id = $2::uuid`, tenant, x.cliente)
	ligarFidelidade(t, c, x.b.loja, map[string]any{"avisar_dias": 90})
	rodaTempo(t, h, relogioFixo(t))
	if n := len(eventosDe(t, h, tenant, eventos.FidelidadePontosVencendo)); n != 0 {
		t.Fatalf("aviso repetido: %d", n)
	}
}

// Pontos usados antes da mesclagem, um ganho curto depois dela que já venceu e então a devolução: o que passa não pode ser cobrado do
// lote vencido (o consumo dele passaria para o lote do outro cadastro).
func TestFidelidadeMesclagemDevolucaoNaoCobraLoteVencido(t *testing.T) {
	h := setup(t)
	preparaTempo(t, h)
	c, _ := h.empresa("Fidelidade Vencido")
	x := montarVendas(t, c)
	m := mundoPontos{t: t, h: h, c: c, x: x}
	a, b := clienteNovoPontos(t, c, "Vencido A"), clienteNovoPontos(t, c, "Vencido B")
	devolvida := m.venda(a, 7, 6) // 109
	m.venda(a, 7, 6)
	m.resgate(a)
	m.venda(b, 7, 3)
	mesclarClientes(t, c, b, a)
	m.venda(b, 7, 1)
	passar := func(mes int) {
		novaRodada(t, h)
		rodaTempo(t, h, relogioFixo(t).AddDate(0, mes, 2))
	}
	passar(2)
	defer pontos.ComRelogio(func() time.Time { return relogioFixo(t).AddDate(0, 2, 2) })()
	m.devolver(devolvida, 7)
	antes := saldoPontos(t, c, b) // 118: os 109 de B e os 9 que sobraram do resgate
	passar(3)                     // os pontos de B vencem aqui, como em separado
	depoisDeB := saldoPontos(t, c, b)
	passar(7)
	if antes != 118 || depoisDeB != 9 || saldoPontos(t, c, b) != 0 {
		t.Fatalf("mês 3 devia vencer 109 (os de B) e o mês 6 os 9 restantes: saldo %d, %d, %d", antes, depoisDeB, saldoPontos(t, c, b))
	}
}
