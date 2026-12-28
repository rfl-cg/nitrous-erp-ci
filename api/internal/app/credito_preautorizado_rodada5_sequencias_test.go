package app_test

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
)

// PERM-16b: várias vendas, de várias pessoas, no mesmo mês e em meses diferentes. A conta esperada sai só do que o teste pediu por HTTP: o
// desconto além dos limites das vendas ativas não passa do crédito gasto mais o que um código de gerente, uma aprovação ou o dono liberou, por
// venda (pedido e item) e por pessoa e mês (teto mensal). O colega tem os mesmos limites do vendedor: sozinho ele não libera nada.

type vendaSim struct {
	id  string
	d   docInv
	lib contaInv // o que alguém com autoridade liberou (pedido e item)
	// libMes, balde e mes: o liberado no teto do mês, de quem é o consumo ("" sem lançamento) e em que mês ele está
	libMes, mes int
	balde       string
	reservado   int
}

type mundoSim struct {
	*mundoInv
	vendas    []*vendaSim
	mes       int
	historico []string
}

func descontoDe(d docInv) int {
	v := 0
	for _, l := range d.linhas {
		v += l.qtd * 1560 * l.pct / 100
	}
	return v
}

// passaVenda é o que o documento passa dos limites de item e de pedido (o teto do mês é conferido à parte, com todas as vendas).
func (w *mundoSim) passaVenda(d docInv) contaInv {
	d.venda, d.cancelada = true, false
	return regraInv{item: w.g.item, pedido: w.g.pedido}.passa(d, 5)
}

// teto confere o teto do mês de cada pessoa: o que as vendas ativas passam dos R$ 10 foi pago com crédito ou liberado.
func (w *mundoSim) teto(balde string, mes int, fora *vendaSim) int {
	soma, pago := 0, 0
	for _, v := range w.vendas {
		if v.d.venda && !v.d.cancelada && v.balde == balde && v.mes == mes {
			soma, pago = soma+descontoDe(v.d), pago+v.reservado
			if v != fora {
				pago += v.libMes
			}
		}
	}
	return soma - 1000 - pago
}

func (w *mundoSim) confere() string {
	for i, v := range w.vendas {
		if v.d.cancelada && v.reservado != 0 {
			return fmt.Sprintf("venda %d cancelada segurando %d", i, v.reservado)
		}
		if !v.d.venda || v.d.cancelada {
			continue
		}
		if e := w.passaVenda(v.d); e.falta(v.lib) > v.reservado {
			return fmt.Sprintf("venda %d passa %+v, reservou %d e só %+v foi liberado", i, e, v.reservado, v.lib)
		}
		if w.g.mes && (v.balde == "v" || v.balde == "c") {
			if sobra := w.teto(v.balde, v.mes, nil); sobra > 0 {
				return fmt.Sprintf("teto do mês %d de %q: %d sem crédito nem liberação", v.mes, v.balde, sobra)
			}
		}
	}
	maior := contar8(w.t, w.h, `SELECT coalesce(max(s), 0)::int FROM (SELECT sum(u.valor) * 100 s FROM credito_preautorizado_usos u
		WHERE u.tenant_id = $1 AND u.ativo GROUP BY u.credito_id) t`, w.tenant)
	if maior > creditoInv {
		return fmt.Sprintf("crédito usado além do valor: %d", maior)
	}
	return ""
}

// aceito atualiza a conta esperada depois de uma gravação que o servidor aceitou.
func (w *mundoSim) aceito(v *vendaSim, n docInv, quem int, aprovado, conversao bool) {
	v.d, v.reservado = n, w.usadoNo(v.id)
	quemLe := map[int]string{quemVendedor: "v", quemCodigo: "v", quemColega: "c", quemDono: "d"}[quem]
	desc := descontoDe(n)
	switch {
	case !n.venda:
	case conversao: // a conversão lança o consumo mesmo quando a venda já nasce cancelada
		if desc > 0 {
			v.balde, v.mes = quemLe, w.mes
		}
	case n.cancelada || desc == 0:
		v.balde = ""
	case v.balde == "":
		v.balde, v.mes = quemLe, w.mes
	}

	atual := w.passaVenda(n)
	// a liberação nunca fica maior do que o documento passa
	v.lib.pedido = min(v.lib.pedido, atual.pedido)
	for i := range v.lib.linha {
		v.lib.linha[i] = min(v.lib.linha[i], atual.linha[i])
	}
	v.libMes = min(v.libMes, desc)
	if quem != quemCodigo && quem != quemDono && !aprovado {
		return
	}
	if !n.venda {
		v.lib.pedido = max(v.lib.pedido, atual.pedido-v.reservado)
		return
	}
	v.lib = atual.liberar(v.lib, v.reservado)
	switch {
	case !w.g.mes:
	case n.cancelada:
		v.libMes = max(v.libMes, desc-v.reservado)
	default:
		v.libMes = max(v.libMes, min(desc-v.reservado, w.teto(v.balde, v.mes, v)))
	}
}

func (w *mundoSim) linha(sorte *rand.Rand) linhaInv {
	return linhaInv{copo: sorte.IntN(2) == 0, qtd: 5 * (1 + sorte.IntN(2)), pct: []int{0, 3, 5, 8, 12, 20}[sorte.IntN(6)]}
}

func (w *mundoSim) caminho(d docInv) string {
	if d.venda {
		return "/v1/vendas"
	}
	return "/v1/orcamentos"
}

func (w *mundoSim) cliente(quem int) *client {
	return map[int]*client{quemVendedor: w.vendedor, quemCodigo: w.vendedor, quemColega: w.colegaC, quemDono: w.k.dono}[quem]
}

func (w *mundoSim) anota(passo int, quem int, op string, d docInv, status int) {
	w.historico = append(w.historico, fmt.Sprintf("%d: %s %s %+v (mês %d) → %d", passo, nomesInv[quem], op, d, w.mes, status))
}

func (w *mundoSim) intocadas(exceto *vendaSim) string {
	for i, v := range w.vendas {
		if v != exceto {
			if got := w.usadoNo(v.id); got != v.reservado {
				return fmt.Sprintf("venda %d: a reserva mudou sem ela ser gravada: %d → %d", i, v.reservado, got)
			}
		}
	}
	return ""
}

func (w *mundoSim) cria(sorte *rand.Rand, passo int) string {
	quem := []int{quemVendedor, quemVendedor, quemVendedor, quemCodigo, quemColega}[sorte.IntN(5)]
	n := docInv{linhas: []linhaInv{w.linha(sorte)}, venda: sorte.IntN(4) > 0, cancelada: sorte.IntN(8) == 0}
	extra := map[string]any{}
	if quem == quemCodigo {
		extra["codigo_gerente"] = "7070"
	}
	r := w.cliente(quem).do("POST", w.caminho(n), w.corpo(n, extra))
	w.anota(passo, quem, "cria", n, r.Status)
	if r.Status >= 500 {
		return "erro do servidor: " + string(r.Body)
	}
	if r.Status != 201 {
		return w.intocadas(nil)
	}
	v := &vendaSim{id: r.M()["id"].(string), lib: contaInv{linha: map[bool]int{}}}
	w.vendas = append(w.vendas, v)
	w.aceito(v, n, quem, false, false)
	return w.intocadas(v)
}

// simultaneas grava duas vendas do vendedor ao mesmo tempo, sem código.
func (w *mundoSim) simultaneas(sorte *rand.Rand, passo int, a, b *vendaSim) string {
	alvos := []*vendaSim{a, b}
	docs := make([]docInv, 2)
	respostas := make([]resp, 2)
	feitos := make(chan struct{})
	for i, v := range alvos {
		n := v.d
		n.linhas = slices.Clone(v.d.linhas)
		n.linhas[sorte.IntN(len(n.linhas))].pct = []int{3, 5, 8, 12, 20}[sorte.IntN(5)]
		docs[i] = n
		corpo := w.corpo(n, map[string]any{"observacoes": fmt.Sprintf("passo %d/%d", passo, i)})
		go func() {
			respostas[i] = w.vendedor.do("PUT", w.caminho(n)+"/"+v.id, corpo)
			feitos <- struct{}{}
		}()
	}
	<-feitos
	<-feitos
	for i, v := range alvos {
		w.anota(passo, quemVendedor, "salva junto", docs[i], respostas[i].Status)
		if respostas[i].Status >= 500 {
			return "erro do servidor: " + string(respostas[i].Body)
		}
		if respostas[i].Status == 200 {
			w.aceito(v, docs[i], quemVendedor, false, false)
		}
	}
	return w.intocadas(nil)
}

func (w *mundoSim) mudaVenda(sorte *rand.Rand, passo int, v *vendaSim) string {
	quem := []int{quemVendedor, quemVendedor, quemVendedor, quemCodigo, quemColega, quemColega, quemDono}[sorte.IntN(7)]
	extra := map[string]any{}
	if quem == quemCodigo {
		extra["codigo_gerente"] = "7070"
	}
	n := v.d
	n.linhas = slices.Clone(v.d.linhas)
	var r resp
	op, aprovado, conversao := "salva", false, false
	sorteio := sorte.IntN(20)
	switch {
	case sorteio <= 5: // cancela ou reativa pela situação
		n.cancelada, op = !v.d.cancelada, "troca a situação"
		extra["situacao_id"] = w.corpo(n, nil)["situacao_id"]
		r = w.cliente(quem).do("PUT", w.caminho(v.d)+"/"+v.id+"/situacao", extra)
	case sorteio <= 8 && !v.d.venda:
		n.venda, n.cancelada, op, conversao = true, sorte.IntN(5) == 0, "converte", true
		if quem == quemVendedor && sorte.IntN(3) == 0 {
			if ap := w.vendedor.do("POST", "/v1/aprovacoes", map[string]any{"tipo": "venda", "alvo_id": v.id, "motivo": "Cliente antigo"}); ap.Status == 201 {
				expect(w.t, w.aprovador.do("POST", "/v1/aprovacoes/"+ap.M()["id"].(string)+"/aprovar", map[string]any{}), 200)
				op, aprovado = "converte aprovado", true
			}
		}
		extra["situacao_id"] = w.corpo(n, nil)["situacao_id"]
		r = w.cliente(quem).do("POST", "/v1/orcamentos/"+v.id+"/gerar-venda", extra)
	default:
		switch sorte.IntN(10) {
		case 0:
			if len(n.linhas) < 3 {
				n.linhas = append(n.linhas, w.linha(sorte))
			}
		case 1:
			if len(n.linhas) > 1 {
				n.linhas = slices.Delete(n.linhas, 0, 1)
			}
		case 2:
			n.linhas[sorte.IntN(len(n.linhas))].qtd = 5 * (1 + sorte.IntN(2))
		case 3, 4:
			n.linhas[sorte.IntN(len(n.linhas))].pct = []int{0, 3, 5, 8, 12, 20}[sorte.IntN(6)]
		case 5:
			n.cancelada = !n.cancelada
		case 6, 7: // salva cancelada com mais desconto
			n.cancelada = true
			n.linhas[sorte.IntN(len(n.linhas))].pct = []int{8, 12, 20}[sorte.IntN(3)]
		}
		extra["observacoes"] = fmt.Sprintf("passo %d", passo)
		r = w.cliente(quem).do("PUT", w.caminho(n)+"/"+v.id, w.corpo(n, extra))
	}
	w.anota(passo, quem, fmt.Sprintf("%s a venda %d", op, slices.Index(w.vendas, v)), n, r.Status)
	if r.Status >= 500 {
		return "erro do servidor: " + string(r.Body)
	}
	if r.Status >= 300 {
		return w.intocadas(nil)
	}
	w.aceito(v, n, quem, aprovado, conversao)
	return w.intocadas(v)
}

// sequencia roda uma sequência e devolve o erro (com os passos) ou "".
func (w *mundoSim) sequencia(sorte *rand.Rand, passos int) string {
	t := w.t
	w.h.sysExec(t, `UPDATE creditos_preautorizados SET revogado_em = now() WHERE tenant_id = $1 AND revogado_em IS NULL`, w.tenant)
	w.h.sysExec(t, `DELETE FROM limite_consumo_eventos WHERE tenant_id = $1`, w.tenant)
	w.h.sysExec(t, `DELETE FROM limite_consumos WHERE tenant_id = $1`, w.tenant)
	w.vendas, w.mes, w.historico, w.soDoCliente, w.suspenso = nil, 0, nil, false, false
	w.conceder()
	for passo := range passos {
		erro := ""
		var ativas []*vendaSim
		for _, v := range w.vendas {
			if v.d.venda && !v.d.cancelada {
				ativas = append(ativas, v)
			}
		}
		switch sorteio := sorte.IntN(20); {
		case len(w.vendas) == 0 || sorteio <= 2 && len(w.vendas) < 3:
			erro = w.cria(sorte, passo)
		case sorteio == 3: // o crédito muda
			if w.revogado {
				w.conceder()
				w.historico = append(w.historico, "crédito novo")
			} else {
				expect(t, w.k.dono.do("POST", "/v1/creditos-preautorizados/"+w.credito+"/revogar", nil), 200)
				w.revogado = true
				w.historico = append(w.historico, "crédito revogado")
			}
			erro = w.intocadas(nil)
		case sorteio == 4: // vira o mês: o consumo lançado passa para o mês anterior
			for _, tabela := range []string{"limite_consumos", "limite_consumo_eventos"} {
				w.h.sysExec(t, `UPDATE `+tabela+` SET periodo = (periodo - interval '1000 years')::date WHERE tenant_id = $1`, w.tenant)
				w.h.sysExec(t, `UPDATE `+tabela+` SET periodo = (periodo + interval '1000 years' - interval '1 month')::date WHERE tenant_id = $1`, w.tenant)
			}
			w.mes++
			w.historico = append(w.historico, "vira o mês")
		case sorteio <= 6 && len(ativas) > 1:
			erro = w.simultaneas(sorte, passo, ativas[0], ativas[1])
		default:
			erro = w.mudaVenda(sorte, passo, w.vendas[sorte.IntN(len(w.vendas))])
		}
		if erro == "" {
			erro = w.confere()
		}
		if erro != "" {
			return erro + "\n  " + strings.Join(w.historico, "\n  ")
		}
	}
	return ""
}

func TestCreditoRodada5Sequencias(t *testing.T) {
	h := setup(t)
	regras := []regraInv{{mes: true}, {item: true, mes: true}, {item: true, pedido: true, mes: true}, {item: true, pedido: true}}
	for i, g := range regras {
		t.Run(fmt.Sprintf("item=%v,pedido=%v,mes=%v", g.item, g.pedido, g.mes), func(t *testing.T) {
			w := &mundoSim{mundoInv: montarInv(t, h, fmt.Sprintf("Credito Varias %d", i), g)}
			if g.item {
				expect(t, limites8(w.k.dono, "usuario", w.colegaID, linha8("vendas.desconto_item_pct", "valor", "5", "20")), 200)
			}
			falhas := 0
			for n := range 40 {
				w.t = t
				if erro := w.sequencia(rand.New(rand.NewPCG(uint64(100+i), uint64(n))), 14); erro != "" {
					t.Errorf("sequência %d: %s", n, erro)
					if falhas++; falhas == 4 {
						return
					}
				}
			}
		})
	}
}
