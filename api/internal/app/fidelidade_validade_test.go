package app_test

import (
	"fmt"
	"math/rand"
	"testing"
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

// Histórias aleatórias (sementes fixas) de dois cadastros: vendas com validades diferentes, resgates e devoluções, até saldo negativo.
func TestFidelidadeMesclagemPropriedadeDaValidade(t *testing.T) {
	for semente := range int64(6) {
		t.Run(fmt.Sprint(semente), func(t *testing.T) {
			m := novoMundoPontos(t, fmt.Sprintf("Fidelidade Propriedade %d", semente))
			r := rand.New(rand.NewSource(semente + 1))
			separado := [2]string{m.x.cliente, clienteNovoPontos(t, m.c, "Separado Dois")}
			junto := [2]string{clienteNovoPontos(t, m.c, "Junto Um"), clienteNovoPontos(t, m.c, "Junto Dois")}
			var vendas [2][][2]string // por cadastro: a venda no separado e a igual no que será mesclado
			for range 10 {
				i := r.Intn(2)
				switch op := r.Intn(5); {
				case op <= 1 || len(vendas[i]) == 0:
					qtd, meses := 5+r.Intn(8), 1+r.Intn(12)
					vendas[i] = append(vendas[i], [2]string{m.venda(separado[i], qtd, meses), m.venda(junto[i], qtd, meses)})
				case op <= 3:
					m.resgate(separado[i])
					m.resgate(junto[i])
				default:
					v, qtd := vendas[i][r.Intn(len(vendas[i]))], 1+r.Intn(5)
					m.devolver(v[0], qtd)
					m.devolver(v[1], qtd)
				}
			}
			mesclarClientes(t, m.c, junto[0], junto[1])
			m.conferirValidade(fmt.Sprint("semente ", semente), separado[0], separado[1], junto[0])
		})
	}
}
