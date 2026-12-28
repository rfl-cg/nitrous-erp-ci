package app_test

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// PERM-16b: achados da quarta revisão (a venda salva cancelada e reativada, outra pessoa com limite próprio, o teto mensal já liberado e o
// percentual de quem concedeu) e a conferência da regra em centenas de sequências.

// situacaoCancelada cria a situação cancelada que ainda deixa editar o documento.
func (x cenarioCredito) situacaoCancelada(etapa string) string {
	x.t.Helper()
	r := x.k.dono.do("POST", "/v1/situacoes-pedido/"+etapa, map[string]any{"nome": "Cancelada editável", "cor": "vermelho", "permite_edicao": true, "cancela": true})
	expect(x.t, r, 201)
	return r.M()["id"].(string)
}

// colega cria um segundo vendedor no mesmo grupo, com o seu limite por item.
func (x cenarioCredito) colega(livreItem string) (*client, string) {
	x.t.Helper()
	grupo := ""
	if err := x.h.db.Sys.QueryRow(x.t.Context(), `SELECT grupo_id::text FROM users WHERE id = $1`, x.vendedorID).Scan(&grupo); err != nil {
		x.t.Fatal(err)
	}
	email := "caio@colega-" + x.vendedorID[24:] + ".nitrous.test"
	expect(x.t, x.k.dono.do("POST", "/v1/funcionarios", map[string]any{"nome": "Caio Colega", "email": email, "lojas": []string{x.k.loja},
		"acesso": map[string]any{"permitir": true, "grupo_id": grupo, "senha": "colega-12345"}}), 201)
	id := ""
	if err := x.h.db.Sys.QueryRow(x.t.Context(), `SELECT id::text FROM users WHERE email = $1`, email).Scan(&id); err != nil {
		x.t.Fatal(err)
	}
	teto := "20"
	if livreItem == "100" { // limite por item desligado
		teto = ""
	}
	expect(x.t, limites8(x.k.dono, "usuario", id, linha8("vendas.desconto_item_pct", "valor", livreItem, teto)), 200)
	return login(x.t, x.h, email, "colega-12345"), id
}

// Achado B1: a venda salva já cancelada não guarda um desconto que ninguém pagou nem liberou.
func TestCreditoRodada4SalvaCancelada(t *testing.T) {
	h := setup(t)
	x := montarCredito(t, h, "Credito Cancelada")
	x.ligar()
	expect(t, x.conceder(x.k.dono, "20", nil), 201)
	sit, cancelada := x.situacaoEditavel(), x.situacaoCancelada("venda")
	vc := x.vendedor
	situacao := func(id, s string) resp {
		return vc.do("PUT", "/v1/vendas/"+id+"/situacao", map[string]any{"situacao_id": s})
	}

	r := vc.do("POST", "/v1/vendas", x.venda(cancelada, []linhaRevisao{{5, 12, 0}}, nil))
	expect(t, r, 201)
	nova := r.M()["id"].(string)
	x.passo(situacao(nova, sit), 200, nova, 546, "criada cancelada e reativada")

	r = vc.do("POST", "/v1/vendas", x.venda(sit, []linhaRevisao{{5, 5, 0}}, nil))
	expect(t, r, 201)
	editada := r.M()["id"].(string)
	x.passo(vc.do("PUT", "/v1/vendas/"+editada, x.venda(cancelada, []linhaRevisao{{5, 12, 0}}, nil)), 200, editada, 0, "salva cancelada com mais desconto")
	x.passo(situacao(editada, sit), 200, editada, 546, "reativada")

	// sem saldo para reservar, reativar pede o código
	x.passo(situacao(editada, cancelada), 200, editada, 0, "cancela")
	expect(t, vc.do("POST", "/v1/vendas", x.venda(sit, []linhaRevisao{{5, 12, 0}}, nil)), 201)
	expect(t, vc.do("POST", "/v1/vendas", x.venda(sit, []linhaRevisao{{5, 8, 0}}, nil)), 201)
	expect(t, vc.do("POST", "/v1/vendas", x.venda(sit, []linhaRevisao{{5, 12, 0}}, nil)), 201) // com as duas reservadas acima, sobram R$ 1,28
	x.passo(situacao(editada, sit), 422, editada, 0, "reativada sem saldo")

	// o orçamento cancelado que vira venda ativa também reserva
	x.passo(situacao(nova, cancelada), 200, nova, 0, "cancela a primeira")
	o := x.doCampo("5", "12")
	orc := o.M()["id"].(string)
	expect(t, vc.do("PUT", "/v1/orcamentos/"+orc+"/situacao", map[string]any{"situacao_id": x.situacaoCancelada("orcamento")}), 200)
	x.passo(vc.do("POST", "/v1/orcamentos/"+orc+"/gerar-venda", map[string]any{"situacao_id": sit}), 200, orc, 546, "orçamento cancelado vira venda")
}

// Achado M1: outra pessoa só libera o que os limites dela cobrem, medidos no pedido como ficou.
func TestCreditoRodada4Colega(t *testing.T) {
	h := setup(t)
	x := montarCredito(t, h, "Credito Colega")
	x.ligar()
	outro := x.outroCliente()
	expect(t, x.conceder(x.k.dono, "20", map[string]any{"cliente_id": x.k.x.cliente}), 201)
	sit := x.situacaoEditavel()
	vc := x.vendedor
	colega, colegaID := x.colega("5")
	venda := func(qtd int, extra map[string]any) map[string]any {
		return x.venda(sit, []linhaRevisao{{qtd, 12, 0}}, extra)
	}
	r := vc.do("POST", "/v1/vendas", venda(5, nil))
	expect(t, r, 201)
	id := r.M()["id"].(string)
	x.passo(colega.do("PUT", "/v1/vendas/"+id, venda(50, nil)), 422, id, 546, "colega multiplica a quantidade")
	x.passo(colega.do("PUT", "/v1/vendas/"+id, venda(5, map[string]any{"cliente_id": outro})), 422, id, 546, "colega troca o cliente")
	x.passo(colega.do("PUT", "/v1/vendas/"+id, venda(5, map[string]any{"observacoes": "colega"})), 200, id, 546, "colega sem piorar")

	// com 8% livres ele libera de 5% a 8%; o resto continua do crédito do vendedor
	expect(t, limites8(x.k.dono, "usuario", colegaID, linha8("vendas.desconto_item_pct", "valor", "8", "20")), 200)
	x.passo(colega.do("PUT", "/v1/vendas/"+id, venda(10, nil)), 200, id, 624, "colega de 8% dobra a quantidade")
}

// Achado m1: no teto mensal, o que o gerente já liberou não esconde o que o crédito pode pagar depois.
func TestCreditoRodada4MensalDepoisDoCodigo(t *testing.T) {
	h := setup(t)
	x := montarCredito(t, h, "Credito Mensal Codigo")
	x.ligar()
	x.limites(linha8("vendas.desconto_item_pct", "valor", "100", ""), linha8("vendas.desconto_mensal_valor", "valor", "10", "1000"))
	expect(t, x.conceder(x.k.dono, "100", nil), 201)
	sit := x.situacaoEditavel()
	vc := x.vendedor
	venda := func(desconto string, extra map[string]any) map[string]any {
		m := x.venda(sit, []linhaRevisao{{10, 0, 0}}, map[string]any{"desconto": desconto, "desconto_tipo": "valor"})
		for k, v := range extra {
			m[k] = v
		}
		return m
	}
	r := vc.do("POST", "/v1/vendas", venda("60", map[string]any{"codigo_gerente": "7070"}))
	expect(t, r, 201)
	id := r.M()["id"].(string)
	x.passo(vc.do("PUT", "/v1/vendas/"+id, venda("80", nil)), 200, id, 2000, "aumento depois do código")
}

// Ajuste: a conversão não conta como paga a reserva de um percentual que quem concedeu já não dá.
func TestCreditoRodada4PercentualDoConcedente(t *testing.T) {
	h := setup(t)
	x := montarCredito(t, h, "Credito Percentual")
	x.ligar()
	sara, grupo, _ := x.supervisora()
	expect(t, x.conceder(sara, "20", map[string]any{"loja_id": x.k.loja}), 201)
	vc := x.vendedor
	chave := uuid.NewString()
	o := vc.doChave("POST", "/v1/orcamentos", chave, x.pedido("5", "8", map[string]any{"offline_id": chave}))
	expect(t, o, 201)
	id := o.M()["id"].(string)
	if x.usadoNo(id) != 234 {
		t.Fatalf("reserva: %d", x.usadoNo(id))
	}
	expect(t, limites8(x.k.dono, "grupo", grupo, linha8("alcada.aprovacao_valor_max", "valor", "20", ""), linha8("vendas.desconto_item_pct", "valor", "6", "20")), 200)
	x.passo(vc.do("POST", "/v1/orcamentos/"+id+"/gerar-venda", map[string]any{}), 422, id, 234, "conversão")
}

// A regra em sequências sorteadas. A conta esperada é do teste: quanto o pedido passa dos limites (em centavos) e quanto já foi liberado sem
// crédito, entre um mínimo (o que com certeza foi) e um máximo (o que pode ter sido). Depois de cada gravação aceita numa venda ativa, a reserva
// fica entre «passa − máximo liberado» e «passa − mínimo liberado»; cancelada, é zero; recusada, não muda.

type regraInv struct{ item, pedido, mes bool }

type linhaInv struct {
	copo     bool
	qtd, pct int
}

type docInv struct {
	linhas                  []linhaInv
	outro, venda, cancelada bool
}

// contaInv é um excesso ou um liberado: do pedido, do mês e de cada item.
type contaInv struct {
	pedido, mes int
	itens       []bool // na ordem do documento
	linha       map[bool]int
}

func (g regraInv) passa(d docInv, livreItem int) contaInv {
	e := contaInv{linha: map[bool]int{}}
	desc, bruto := 0, 0
	for _, l := range d.linhas {
		v := l.qtd * 1560 * l.pct / 100
		desc, bruto = desc+v, bruto+l.qtd*1560
		if g.item && l.pct > livreItem {
			if _, ok := e.linha[l.copo]; !ok {
				e.itens = append(e.itens, l.copo)
			}
			e.linha[l.copo] += v - l.qtd*1560*livreItem/100
		}
	}
	if g.pedido && desc*100 > bruto*5 {
		e.pedido = desc - bruto*5/100
	}
	if g.mes && d.venda && !d.cancelada { // o teto do mês é R$ 10 e só há este pedido no mês
		e.mes = max(0, desc-1000)
	}
	return e
}

func (e contaInv) falta(liberado contaInv) int {
	linhas := 0
	for _, i := range e.itens {
		linhas += max(0, e.linha[i]-liberado.linha[i])
	}
	return max(e.pedido-liberado.pedido, linhas, e.mes-liberado.mes, 0)
}

// liberar soma ao liberado o que o crédito não pagou (o crédito paga as linhas na ordem) e corta no que o pedido passa.
func (e contaInv) liberar(antes contaInv, pago int) contaInv {
	out := contaInv{pedido: min(e.pedido, max(antes.pedido, e.pedido-pago)), mes: min(e.mes, max(antes.mes, e.mes-pago)), linha: map[bool]int{}}
	for _, i := range e.itens {
		falta := max(0, e.linha[i]-antes.linha[i])
		paga := min(falta, pago)
		pago -= paga
		out.linha[i] = min(e.linha[i], antes.linha[i]+falta-paga)
	}
	return out
}

// ampliar é o máximo que pode ter sido liberado: tudo o que o pedido passa (só o desconto do pedido, no orçamento), menos o que os limites de
// quem gravou não cobrem.
func ampliar(antes, e, fica contaInv, venda bool) contaInv {
	out := contaInv{pedido: max(antes.pedido, e.pedido-fica.pedido), mes: antes.mes, linha: map[bool]int{}}
	for i, v := range antes.linha {
		out.linha[i] = v
	}
	if venda {
		out.mes = max(out.mes, e.mes)
		for _, i := range e.itens {
			out.linha[i] = max(out.linha[i], e.linha[i]-fica.linha[i])
		}
	}
	return out
}

const creditoInv = 3000

type mundoInv struct {
	cenarioCredito
	g                           regraInv
	colegaC, sara, aprovador    *client
	colegaID                    string
	grupoSara, outroCliente     string
	orcAtivo, orcCancelado      string
	venAtiva, venCancelada      string
	credito                     string
	soDoCliente                 bool
	revogado, vencido, suspenso bool
}

func (w *mundoInv) valido(d docInv) bool {
	return !w.revogado && !w.vencido && !w.suspenso && !(w.soDoCliente && d.outro)
}

func (w *mundoInv) corpo(d docInv, extra map[string]any) map[string]any {
	itens := []map[string]any{}
	for _, l := range d.linhas {
		item := w.k.x.arroz
		if l.copo {
			item = w.k.x.copo
		}
		itens = append(itens, linhaRevisao{l.qtd, l.pct, 0}.item(item))
	}
	m := w.pedido("1", "", map[string]any{"itens": itens})
	if d.outro {
		m["cliente_id"] = w.outroCliente
	}
	m["situacao_id"] = map[[2]bool]string{{false, false}: w.orcAtivo, {false, true}: w.orcCancelado, {true, false}: w.venAtiva, {true, true}: w.venCancelada}[[2]bool{d.venda, d.cancelada}]
	for k, v := range extra {
		m[k] = v
	}
	return m
}

func (w *mundoInv) conceder() {
	extra := map[string]any{"loja_id": w.k.loja}
	if w.soDoCliente {
		extra["cliente_id"] = w.k.x.cliente
	}
	r := w.cenarioCredito.conceder(w.sara, "30", extra)
	expect(w.t, r, 201)
	w.credito, w.revogado, w.vencido = r.M()["id"].(string), false, false
}

func (w *mundoInv) alcadaDaSara(maximo string) {
	expect(w.t, limites8(w.k.dono, "grupo", w.grupoSara, linha8("alcada.aprovacao_valor_max", "valor", maximo, "")), 200)
}

func montarInv(t *testing.T, h *harness, nome string, g regraInv) *mundoInv {
	w := &mundoInv{cenarioCredito: montarCredito(t, h, nome), g: g}
	w.ligar()
	linhas := []map[string]any{linha8("vendas.desconto_item_pct", "valor", "5", "20")}
	livreColega := "8"
	if !g.item {
		linhas, livreColega = []map[string]any{linha8("vendas.desconto_item_pct", "valor", "100", "")}, "100"
	}
	w.limites(linhas...)
	w.colegaC, w.colegaID = w.colega(livreColega)
	grupo := ""
	if err := h.db.Sys.QueryRow(t.Context(), `SELECT grupo_id::text FROM users WHERE id = $1`, w.vendedorID).Scan(&grupo); err != nil {
		t.Fatal(err)
	}
	doGrupo := []map[string]any{}
	if g.pedido {
		doGrupo = append(doGrupo, linha8("vendas.desconto_pedido_pct", "valor", "5", "30"))
	}
	if g.mes {
		doGrupo = append(doGrupo, linha8("vendas.desconto_mensal_valor", "valor", "10", "1000"))
	}
	if len(doGrupo) > 0 {
		expect(t, limites8(w.k.dono, "grupo", grupo, doGrupo...), 200)
	}
	r := w.k.dono.do("POST", "/v1/grupos-acesso", map[string]any{"nome": "Concede", "permissoes": []string{"alcada.ver", "alcada.aprovar", "vendas.vendas.ver"}})
	expect(t, r, 201)
	w.grupoSara = r.M()["id"].(string)
	email := "sara@inv-" + w.grupoSara[24:] + ".nitrous.test"
	expect(t, w.k.dono.do("POST", "/v1/funcionarios", map[string]any{"nome": "Sara Concede", "email": email, "lojas": []string{w.k.loja},
		"acesso": map[string]any{"permitir": true, "grupo_id": w.grupoSara, "senha": "supervisora-123"}}), 201)
	w.sara = login(t, h, email, "supervisora-123")
	w.alcadaDaSara("1000")
	w.aprovador, _ = usuarioNoGrupo(t, h, w.k.dono, "Aprovador Inv", []string{"alcada.aprovar", "alcada.ver"})
	w.outroCliente = w.cenarioCredito.outroCliente()
	w.orcAtivo = w.k.x.sitOrc["Em aberto"]
	w.orcCancelado = w.situacaoCancelada("orcamento")
	w.venAtiva, w.venCancelada = w.situacaoEditavel(), w.situacaoCancelada("venda")
	return w
}

const (
	quemVendedor = iota
	quemCodigo
	quemColega
	quemDono
)

var nomesInv = []string{"vendedor", "vendedor com código", "colega", "dono"}

// sequencia roda uma sequência e devolve o erro (com os passos) ou "".
func (w *mundoInv) sequencia(sorte *rand.Rand, passos int) string {
	t := w.t
	w.h.sysExec(t, `UPDATE creditos_preautorizados SET revogado_em = now() WHERE tenant_id = $1 AND revogado_em IS NULL`, w.tenant)
	w.h.sysExec(t, `DELETE FROM limite_consumo_eventos WHERE tenant_id = $1`, w.tenant)
	w.h.sysExec(t, `DELETE FROM limite_consumos WHERE tenant_id = $1`, w.tenant)
	if w.suspenso {
		w.alcadaDaSara("1000")
		w.suspenso = false
	}
	w.soDoCliente = sorte.IntN(3) == 0
	w.conceder()

	linha := func() linhaInv {
		return linhaInv{copo: sorte.IntN(2) == 0, qtd: 5 * (1 + sorte.IntN(3)), pct: []int{0, 5, 8, 12, 14, 20}[sorte.IntN(6)]}
	}
	var (
		id             string
		d              docInv
		reservado      int
		tocado         bool
		minimo, maximo = contaInv{linha: map[bool]int{}}, contaInv{linha: map[bool]int{}}
		historico      []string
	)
	erro := func(msg string, a ...any) string {
		return fmt.Sprintf(msg, a...) + "\n  " + strings.Join(historico, "\n  ")
	}

	for passo := range passos {
		quem := []int{quemVendedor, quemVendedor, quemVendedor, quemCodigo, quemColega, quemDono}[sorte.IntN(6)]
		if id == "" { // o pedido é do vendedor
			quem = []int{quemVendedor, quemVendedor, quemVendedor, quemCodigo}[sorte.IntN(4)]
		}
		c := map[int]*client{quemVendedor: w.vendedor, quemCodigo: w.vendedor, quemColega: w.colegaC, quemDono: w.k.dono}[quem]
		extra := map[string]any{}
		if quem == quemCodigo {
			extra["codigo_gerente"] = "7070"
		}
		n := docInv{linhas: slices.Clone(d.linhas), outro: d.outro, venda: d.venda, cancelada: d.cancelada}
		var r resp
		registrado := id != "" && contar8(t, w.h, `SELECT count(*)::int FROM credito_preautorizado_pedidos WHERE pedido_id = $1`, id) > 0
		op, aprovado, iguais, reativa := "", false, false, false
		sorteio := sorte.IntN(20)
		switch {
		case id == "": // criação
			n = docInv{linhas: []linhaInv{linha()}, venda: sorte.IntN(3) > 0, cancelada: sorte.IntN(4) == 0}
			if sorte.IntN(3) == 0 {
				n.linhas = append(n.linhas, linha())
			}
			caminho := "/v1/orcamentos"
			if n.venda {
				caminho = "/v1/vendas"
			}
			op = "cria"
			if !n.venda && !n.cancelada && quem == quemVendedor && sorte.IntN(2) == 0 {
				chave := uuid.NewString()
				corpo := w.corpo(n, extra)
				corpo["offline_id"] = chave
				op = "cria no campo"
				r = c.doChave("POST", caminho, chave, corpo)
			} else {
				r = c.do("POST", caminho, w.corpo(n, extra))
			}
		case sorteio == 0: // o crédito muda
			switch sorte.IntN(3) {
			case 0:
				if w.revogado {
					w.conceder()
					historico = append(historico, "crédito novo")
				} else {
					expect(t, w.k.dono.do("POST", "/v1/creditos-preautorizados/"+w.credito+"/revogar", nil), 200)
					w.revogado = true
					historico = append(historico, "crédito revogado")
				}
			case 1:
				dias := -2
				if w.vencido {
					dias = 2
				}
				w.vencido = !w.vencido
				w.h.sysExec(t, `UPDATE creditos_preautorizados SET validade = validade + $2::int WHERE id = $1`, w.credito, dias)
				historico = append(historico, fmt.Sprintf("crédito vencido=%v", w.vencido))
			default:
				w.suspenso = !w.suspenso
				maximoSara := "1000"
				if w.suspenso {
					maximoSara = "1"
				}
				w.alcadaDaSara(maximoSara)
				historico = append(historico, fmt.Sprintf("crédito suspenso=%v", w.suspenso))
			}
			if got := w.usadoNo(id); got != reservado {
				return erro("mudar o crédito mexeu na reserva: %d → %d", reservado, got)
			}
			continue
		case sorteio <= 4: // troca de situação: cancela ou reativa
			n.cancelada = !d.cancelada
			etapa := "orcamentos"
			if d.venda {
				etapa = "vendas"
			}
			op, reativa = "troca a situação", d.cancelada
			extra["situacao_id"] = w.corpo(n, nil)["situacao_id"]
			r = c.do("PUT", "/v1/"+etapa+"/"+id+"/situacao", extra)
		case sorteio <= 8 && !d.venda: // conversão, às vezes com a aprovação do pedido
			n.venda, n.cancelada = true, sorte.IntN(5) == 0
			op = "converte"
			if quem == quemVendedor && sorte.IntN(3) == 0 {
				if ap := w.vendedor.do("POST", "/v1/aprovacoes", map[string]any{"tipo": "venda", "alvo_id": id, "motivo": "Cliente antigo"}); ap.Status == 201 {
					expect(t, w.aprovador.do("POST", "/v1/aprovacoes/"+ap.M()["id"].(string)+"/aprovar", map[string]any{}), 200)
					op, aprovado = "converte aprovado", true
				}
			}
			extra["situacao_id"] = w.corpo(n, nil)["situacao_id"]
			r = c.do("POST", "/v1/orcamentos/"+id+"/gerar-venda", extra)
		default: // edição
			op = "salva"
			switch sorte.IntN(9) {
			case 0:
				if len(n.linhas) < 3 {
					n.linhas = append(n.linhas, linha())
				}
			case 1:
				if len(n.linhas) > 1 {
					n.linhas = slices.Delete(n.linhas, 0, 1)
				}
			case 2:
				n.linhas[sorte.IntN(len(n.linhas))].qtd = 5 * (1 + sorte.IntN(3))
			case 3:
				n.linhas[sorte.IntN(len(n.linhas))].pct = []int{0, 5, 8, 12, 14, 20}[sorte.IntN(6)]
			case 4:
				i := sorte.IntN(len(n.linhas))
				n.linhas[i].copo = !n.linhas[i].copo
			case 5:
				n.outro = !n.outro
			case 6:
				n.cancelada = !n.cancelada
			default:
				iguais = true
			}
			extra["observacoes"] = fmt.Sprintf("passo %d", passo)
			etapa := "orcamentos"
			if n.venda {
				etapa = "vendas"
			}
			reativa = d.cancelada && !n.cancelada
			r = c.do("PUT", "/v1/"+etapa+"/"+id, w.corpo(n, extra))
		}
		historico = append(historico, fmt.Sprintf("%d: %s %s %+v crédito(válido=%v, só do cliente=%v) → %d", passo, nomesInv[quem], op, n, w.valido(n), w.soDoCliente, r.Status))

		if r.Status >= 500 {
			return erro("erro do servidor: %s", r.Body)
		}
		if r.Status >= 300 {
			switch {
			case id == "":
				if quem == quemCodigo || quem == quemDono {
					return erro("recusou a criação com autoridade: %s", r.Body)
				}
				return "" // a sequência não começou
			case quem == quemCodigo || quem == quemDono && op != "troca a situação" && !reativa:
				return erro("recusou quem tem autoridade: %s", r.Body)
			case quem == quemVendedor && iguais && d.venda && !d.cancelada && w.valido(d) && w.g.passa(d, 5).falta(minimo) <= creditoInv:
				return erro("recusou salvar sem mudança com crédito: %s", r.Body)
			}
			if got := w.usadoNo(id); got != reservado {
				return erro("recusado e mexeu na reserva: %d → %d", reservado, got)
			}
			continue
		}
		if id == "" {
			id = r.M()["id"].(string)
		}
		d = n
		reservado = w.usadoNo(id)
		if total := contar8(t, w.h, `SELECT coalesce(sum(valor) * 100, 0)::int FROM credito_preautorizado_usos WHERE credito_id = $1 AND ativo`, w.credito); total > creditoInv {
			return erro("crédito usado além do valor: %d", total)
		}

		autoridade := quem == quemCodigo || quem == quemDono || aprovado
		ativo := d
		ativo.cancelada = false
		cheio := w.g.passa(ativo, 5) // o que passaria com o documento ativo
		// deles é o que os limites de quem gravou não cobrem (nada, para quem tem autoridade)
		deles := contaInv{linha: map[bool]int{}}
		if quem == quemColega && !autoridade {
			livre := 8
			if !w.g.item {
				livre = 100
			}
			deles = w.g.passa(ativo, livre)
			deles.mes = 0 // o teto do mês dele é conferido no consumo
		}
		// a regra de antes do crédito: pedido que nunca o usou, gravado sem crédito que valha (ou por um colega, que aí não tem crédito algum)
		// reativar pela situação um pedido sem registro de crédito também segue a regra de antes (a produção não confere o desconto ali)
		semRegistro := reativa && op == "troca a situação" && contar8(t, w.h, `SELECT count(*)::int FROM credito_preautorizado_pedidos WHERE pedido_id = $1`, id) == 0
		antigo := semRegistro || !tocado && (!w.valido(d) || quem == quemColega)
		if antigo || autoridade {
			deles = contaInv{linha: map[bool]int{}}
		}
		if d.cancelada {
			if reservado != 0 {
				return erro("cancelada segurando %d", reservado)
			}
			if quem == quemCodigo || aprovado { // cancelada, o liberado só cresce com código ou aprovação
				maximo = ampliar(maximo, cheio, deles, d.venda)
			}
			// o certamente liberado não passa do documento cancelado; sem registro de crédito, nada é certo depois do cancelamento
			if registrado {
				minimo = cheio.liberar(minimo, 1<<30)
			} else {
				minimo = contaInv{linha: map[bool]int{}}
			}
			continue
		}
		e := w.g.passa(d, 5)
		if d.venda {
			if reservado > e.falta(minimo) {
				return erro("reservou %d além do que falta (%d)", reservado, e.falta(minimo))
			}
			devido := e.falta(maximo)
			switch {
			case autoridade || antigo:
				devido = 0
			case quem == quemColega:
				devido = min(devido, deles.falta(contaInv{}))
			}
			if reservado < devido {
				return erro("venda ativa com %d sem pagar nem liberar (reserva %d, devia ao menos %d; passa %+v, liberado no máximo %+v)", devido-reservado, reservado, devido, e, maximo)
			}
			minimo, maximo = e.liberar(minimo, reservado), e.liberar(maximo, reservado)
			if antigo {
				maximo = ampliar(maximo, e, deles, true)
			}
		} else {
			if reservado > e.falta(minimo) {
				return erro("orçamento reservou %d além do que passa (%d)", reservado, e.falta(minimo))
			}
			if autoridade || quem == quemColega || antigo {
				maximo = ampliar(maximo, e, deles, false)
			}
		}
		tocado = tocado || reservado > 0
	}
	return ""
}

func TestCreditoRodada4Sequencias(t *testing.T) {
	h := setup(t)
	regras := []regraInv{{item: true}, {item: true, pedido: true}, {pedido: true}, {item: true, mes: true}, {mes: true}, {item: true, pedido: true, mes: true}}
	for i, g := range regras {
		t.Run(fmt.Sprintf("item=%v,pedido=%v,mes=%v", g.item, g.pedido, g.mes), func(t *testing.T) {
			w := montarInv(t, h, fmt.Sprintf("Credito Sequencias %d", i), g)
			falhas := 0
			for n := range 60 {
				w.t = t
				if erro := w.sequencia(rand.New(rand.NewPCG(uint64(i), uint64(n))), 10); erro != "" {
					t.Errorf("sequência %d: %s", n, erro)
					if falhas++; falhas == 4 {
						return
					}
				}
			}
		})
	}
}
