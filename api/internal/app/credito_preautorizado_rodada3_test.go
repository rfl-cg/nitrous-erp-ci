package app_test

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
)

// PERM-16b: a reserva é sempre o que o pedido gravado passa dos limites do titular menos o que foi liberado sem crédito (achados da terceira
// revisão e a conferência dessa regra em sequências de edições).

// Achado R1: outra pessoa diminui a venda e a reserva do vendedor fica com o que a venda ainda passa do limite dele.
func TestCreditoRodada3OutraPessoaDiminui(t *testing.T) {
	h := setup(t)
	x := montarCredito(t, h, "Credito Outro")
	x.ligar()
	expect(t, x.conceder(x.k.dono, "20", nil), 201)
	sit := x.situacaoEditavel()
	vc := x.vendedor
	venda := func(qtd int, extra map[string]any) map[string]any {
		return x.venda(sit, []linhaRevisao{{qtd, 12, 0}}, extra)
	}
	r := vc.do("POST", "/v1/vendas", venda(5, nil))
	expect(t, r, 201)
	id := r.M()["id"].(string)
	x.passo(x.k.dono.do("PUT", "/v1/vendas/"+id, venda(2, nil)), 200, id, 218, "o dono diminui")
	x.passo(vc.do("PUT", "/v1/vendas/"+id, venda(2, map[string]any{"observacoes": "só a observação"})), 200, id, 218, "o vendedor salva de novo")
}

// Achado R3: a liberação de uma linha não passa para a que entra no lugar, com o limite por item só ou também com o do pedido.
func TestCreditoRodada3TrocaDeLinha(t *testing.T) {
	for _, caso := range []struct {
		nome            string
		doPedido        bool
		desconto, usado int
	}{{"só por item", false, 12, 546}, {"com o limite do pedido", true, 15, 780}} {
		t.Run(caso.nome, func(t *testing.T) {
			h := setup(t)
			x := montarCredito(t, h, "Credito Linha")
			x.ligar()
			if caso.doPedido {
				grupo := ""
				if err := h.db.Sys.QueryRow(t.Context(), `SELECT grupo_id::text FROM users WHERE id = $1`, x.vendedorID).Scan(&grupo); err != nil {
					t.Fatal(err)
				}
				expect(t, limites8(x.k.dono, "grupo", grupo, linha8("vendas.desconto_pedido_pct", "valor", "5", "30")), 200)
			}
			sit := x.situacaoEditavel()
			vc := x.vendedor
			r := vc.do("POST", "/v1/vendas", x.venda(sit, []linhaRevisao{{5, 12, 0}}, map[string]any{"codigo_gerente": "7070"}))
			expect(t, r, 201)
			id := r.M()["id"].(string)
			expect(t, x.conceder(x.k.dono, "20", nil), 201)
			troca := x.venda(sit, []linhaRevisao{{5, caso.desconto, 0}}, nil)
			troca["itens"].([]map[string]any)[0]["item_id"] = x.k.x.copo
			x.passo(vc.do("PUT", "/v1/vendas/"+id, troca), 200, id, caso.usado, "troca de linha")
		})
	}
}

// pedidoModelo é a conta esperada de um pedido de uma linha: R$ 15,60 na tabela, 5% livres por item e um crédito de R$ 20 só do cliente dele.
type pedidoModelo struct {
	venda, copo, outroCliente, valido bool
	qtd, pct, reservado, liberado     int // reservado e liberado em centavos
}

const saldoModelo = 2000

func (m pedidoModelo) excesso() int { return linhaRevisao{m.qtd, m.pct, 0}.excesso() }

// salvar diz o que a API responde a uma gravação de m para n e como o pedido fica.
func (m pedidoModelo) salvar(n pedidoModelo, dono, codigo bool) (pedidoModelo, int) {
	passa, antes, liberado := n.excesso(), m.excesso(), m.liberado
	trocou := n.copo != m.copo
	if trocou {
		antes, liberado = 0, 0
	}
	aqui := !n.outroCliente
	serve, gasto := m.valido && aqui, m.venda && aqui
	linhaSubiu := passa > 0 && (trocou || n.pct > m.pct)
	morto := m.reservado > 0 && !m.valido
	piorou := m.reservado > 0 && !aqui || n.pct > m.pct || (passa > antes || linhaSubiu) && (m.venda || !morto)
	falta := max(0, passa-liberado)
	// na venda, a linha nova ou com desconto maior precisa do crédito ou do código antes de gravar
	if m.venda && !dono && !codigo && linhaSubiu && !(serve && falta > 0 && falta <= saldoModelo) {
		return m, 422
	}
	obrigatorio := 0
	if m.venda {
		obrigatorio = falta
	}
	reserva := -1
	if !dono && !codigo {
		base := 0
		if serve || gasto && !piorou {
			base = m.reservado
		}
		for _, v := range []int{falta, obrigatorio} {
			if v <= base || serve && v <= saldoModelo {
				reserva = v
				break
			}
		}
		if reserva < 0 && piorou {
			return m, 422
		}
	}
	if reserva < 0 {
		fica := 0
		if aqui && !codigo || codigo && (serve || gasto) {
			fica = m.reservado
		}
		reserva = min(falta, fica)
	}
	if m.venda && (codigo || dono && piorou) {
		liberado = max(liberado, passa-reserva)
	}
	n.reservado, n.liberado = reserva, min(liberado, passa)
	return n, 200
}

// converter é o mesmo para o orçamento que vira venda.
func (m pedidoModelo) converter(dono, codigo bool) (pedidoModelo, int) {
	passa, serve := m.excesso(), m.valido && !m.outroCliente
	falta := max(0, passa-m.liberado)
	meu := 0
	if serve {
		meu = m.reservado
	}
	paga := serve && falta <= saldoModelo
	if !dono && !codigo && passa > 0 && !(falta > 0 && (meu >= falta || paga)) {
		return m, 422
	}
	reserva := min(falta, meu)
	if !dono && !codigo && paga {
		reserva = falta
	}
	m.venda, m.reservado, m.liberado = true, reserva, min(passa, max(m.liberado, passa-reserva))
	return m, 200
}

// Em qualquer sequência de edições (quantidade, desconto, item, cliente, outra pessoa, código, conversão, crédito suspenso) a reserva é o excesso
// do pedido gravado menos o liberado.
func TestCreditoRodada3Invariante(t *testing.T) {
	h := setup(t)
	for semente := range uint64(4) {
		t.Run(fmt.Sprint(semente), func(t *testing.T) {
			x := montarCredito(t, h, fmt.Sprintf("Credito Invariante %d", semente))
			x.ligar()
			outro := x.outroCliente()
			expect(t, x.conceder(x.k.dono, "20", map[string]any{"cliente_id": x.k.x.cliente}), 201)
			sit := x.situacaoEditavel()
			sorte := rand.New(rand.NewPCG(semente, 16))
			o := x.doCampo("5", "12")
			id := o.M()["id"].(string)
			m := pedidoModelo{valido: true, qtd: 5, pct: 12, reservado: 546}
			historico := []string{}
			corpo := func(n pedidoModelo, extra map[string]any) map[string]any {
				item := x.k.x.arroz
				if n.copo {
					item = x.k.x.copo
				}
				p := x.pedido("1", "", map[string]any{"itens": []map[string]any{linhaRevisao{n.qtd, n.pct, 0}.item(item)}})
				if n.outroCliente {
					p["cliente_id"] = outro
				}
				if n.venda {
					p["situacao_id"] = sit
				}
				for k, v := range extra {
					p[k] = v
				}
				return p
			}
			for passo := range 60 {
				dono, codigo := sorte.IntN(5) == 0, false
				c, quem := x.vendedor, "vendedor"
				if dono {
					c, quem = x.k.dono, "dono"
				} else {
					codigo = sorte.IntN(5) == 0
				}
				extra := map[string]any{"observacoes": fmt.Sprintf("passo %d", passo)}
				if codigo {
					extra["codigo_gerente"], quem = "7070", "vendedor com código"
				}
				var r resp
				var quer pedidoModelo
				status, o := 200, sorte.IntN(10)
				switch {
				case o == 0:
					quer = m
					quer.valido = !m.valido
					dias := 2
					if m.valido {
						dias = -2
					}
					h.sysExec(t, `UPDATE creditos_preautorizados SET validade = validade + $2::int WHERE tenant_id = $1`, x.tenant, dias)
					historico = append(historico, fmt.Sprintf("crédito válido=%v", quer.valido))
				case o == 1 && !m.venda:
					quer, status = m.converter(dono, codigo)
					pedido := map[string]any{"situacao_id": sit}
					if codigo {
						pedido["codigo_gerente"] = "7070"
					}
					r = c.do("POST", "/v1/orcamentos/"+id+"/gerar-venda", pedido)
					historico = append(historico, quem+" converte")
				default:
					n := m
					switch sorte.IntN(5) {
					case 0:
						n.qtd = 5 * (1 + sorte.IntN(5))
					case 1:
						n.pct = []int{0, 5, 8, 12, 14, 20}[sorte.IntN(6)]
					case 2:
						n.copo = !m.copo
					case 3:
						n.outroCliente = !m.outroCliente
					}
					quer, status = m.salvar(n, dono, codigo)
					caminho := "/v1/orcamentos/"
					if m.venda {
						caminho = "/v1/vendas/"
					}
					r = c.do("PUT", caminho+id, corpo(n, extra))
					historico = append(historico, fmt.Sprintf("%s salva %d×%d%% copo=%v outro=%v", quem, n.qtd, n.pct, n.copo, n.outroCliente))
				}
				if o != 0 && r.Status != status {
					t.Fatalf("passo %d: %d, esperava %d: %s\n%s", passo, r.Status, status, r.Body, strings.Join(historico, "\n"))
				}
				m = quer
				if got := x.usadoNo(id); got != m.reservado {
					t.Fatalf("passo %d: reservado %d, esperava %d (%+v)\n%s", passo, got, m.reservado, m, strings.Join(historico, "\n"))
				}
			}
		})
	}
}
