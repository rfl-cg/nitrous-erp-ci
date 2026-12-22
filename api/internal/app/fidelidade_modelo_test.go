package app_test

import (
	"context"
	"fmt"
	"math"
	"math/rand"
	"slices"
	"strings"
	"testing"
	"time"

	"nitrous/api/internal/platform/pontos"
)

// FID-03: prova por modelo. O modelo abaixo é a regra de negócio escrita de novo, em Go puro (nenhuma consulta nem função de produção):
// cada cadastro tem os seus lotes; um lote tem quantidade (o ganho menos o que foi estornado) e a parte já baixada nele. O consumo de um
// cadastro sai do que vence primeiro. Na mesclagem, o já consumido de cada lado fica baixado nos lotes de onde saiu, os lotes mudam de
// dono e a dívida só pesa nos ganhos seguintes. Estorno que passa do que sobrou num lote baixado vai para os lotes do mesmo cadastro
// de origem (e os ganhos depois da mesclagem); sem eles, vira dívida.

// sementesModelo é quantas histórias a suíte roda (cerca de meio minuto). A prova ampla (400) foi rodada uma vez no espelho.
const sementesModelo = 400

// sementesLoteVencido são histórias fixas, além das primeiras, em que o excedente de uma devolução tem um lote já vencido à frente (a 374
// divergia enquanto ele era cobrado).
var sementesLoteVencido = []int{374}

type loteModelo struct {
	origem  int // cadastro que ganhou os pontos
	meses   int // vence hoje + meses
	seq     int // ordem de criação
	qtd     int
	baixado int
	fixo    bool // acertado numa mesclagem: passar do que sobrou não some
}

func (l *loteModelo) sobra() int { return max(l.qtd-l.baixado, 0) }

type cadModelo struct {
	lotes     []*loteModelo
	consumo   int // resgates, expirações e estornos sem lote ainda não baixados
	divida    int
	dividaSeq int
	saldo     int
	expirado  int
	para      int // cadastro que ficou; -1 = não mesclado
	seqMescla int
}

type vendaModelo struct {
	id                string
	cad               int // cadastro da venda no sistema (a mesclagem religa)
	unidades, devolv  int
	pontos, estornado int
	cancelada         bool
	lote              *loteModelo
}

type modelo struct {
	cads []*cadModelo
	seq  int
	mes  int // meses passados pela rotina de expiração: o lote que vence até aqui está vencido
}

func novoModelo(n int) *modelo {
	m := &modelo{}
	for range n {
		m.cads = append(m.cads, &cadModelo{para: -1})
	}
	return m
}

func (m *modelo) atual(i int) int {
	for m.cads[i].para >= 0 {
		i = m.cads[i].para
	}
	return i
}

func ordenados(lotes []*loteModelo) []*loteModelo {
	out := slices.Clone(lotes)
	slices.SortFunc(out, func(a, b *loteModelo) int {
		if a.meses != b.meses {
			return a.meses - b.meses
		}
		return a.seq - b.seq
	})
	return out
}

// venceAte é o que expira se a rotina rodar depois de `meses` meses.
func (c *cadModelo) venceAte(meses int) int {
	velhos, novos, excesso := 0, 0, 0
	for _, l := range c.lotes {
		if l.fixo {
			excesso += max(-(l.qtd - l.baixado), 0)
		}
		if l.meses > meses {
			continue
		}
		if l.seq > c.dividaSeq && c.dividaSeq > 0 {
			novos += l.sobra()
		} else {
			velhos += l.sobra()
		}
	}
	return max(velhos+max(novos-max(c.divida, 0), 0)-c.consumo-excesso, 0)
}

func (m *modelo) ganhar(cad, meses, pontos int) *loteModelo {
	m.seq++
	l := &loteModelo{origem: cad, meses: meses, seq: m.seq, qtd: pontos}
	m.cads[cad].lotes = append(m.cads[cad].lotes, l)
	m.cads[cad].saldo += pontos
	return l
}

func (m *modelo) resgatar(cad int) bool {
	c := m.cads[cad]
	if c.saldo < 100 {
		return false
	}
	c.consumo += 100
	c.saldo -= 100
	return true
}

func (m *modelo) expirar(meses int) {
	m.mes = meses
	for _, c := range m.cads {
		if n := c.venceAte(meses); n > 0 && c.para < 0 {
			c.consumo += n
			c.saldo -= n
			c.expirado += n
		}
	}
}

// baixar tira `quanto` dos lotes aceitos, o que vence primeiro antes; devolve o que não coube.
func baixar(c *cadModelo, quanto int, aceita func(*loteModelo) bool) int {
	for _, l := range ordenados(c.lotes) {
		if quanto <= 0 {
			break
		}
		if !aceita(l) {
			continue
		}
		u := min(quanto, l.sobra())
		if u > 0 {
			l.baixado += u
			l.fixo = true
			quanto -= u
		}
	}
	return max(quanto, 0)
}

// daOrigem: o lote é do cadastro de origem ou um ganho feito depois de ele ser mesclado, no cadastro que ficou.
func (m *modelo) daOrigem(origem int) func(*loteModelo) bool {
	return func(l *loteModelo) bool {
		for i := origem; ; i = m.cads[i].para {
			if l.origem == i && (i == origem || l.seq > m.cads[m.anterior(origem, i)].seqMescla) {
				return true
			}
			if m.cads[i].para < 0 {
				return false
			}
		}
	}
}

// anterior é o cadastro da corrente de origem que foi mesclado em i.
func (m *modelo) anterior(origem, i int) int {
	a := origem
	for m.cads[a].para >= 0 && m.cads[a].para != i {
		a = m.cads[a].para
	}
	return a
}

// estornar tira pontos da venda: do lote dela; o que passar do que sobrava num lote acertado vai para os lotes da mesma origem.
func (m *modelo) estornar(v *vendaModelo, pontos int) {
	l := v.lote
	if l.meses <= m.mes { // os pontos do lote já venceram: devolver ou cancelar não tira nada
		return
	}
	cad := m.atual(l.origem)
	c := m.cads[cad]
	c.saldo -= pontos
	l.qtd -= pontos
	passou := l.baixado - l.qtd
	if !l.fixo || passou <= 0 {
		return
	}
	l.baixado = l.qtd
	// primeiro a dívida antiga é baixada nos ganhos que ela já comia
	antes := c.divida
	mudou := false
	if c.divida > 0 {
		c.divida = baixar(c, c.divida, func(x *loteModelo) bool { return x.seq > c.dividaSeq })
		mudou = c.divida != antes
	}
	daOrigem := m.daOrigem(l.origem)
	resto := baixar(c, passou, func(x *loteModelo) bool { return x.meses > m.mes && daOrigem(x) })
	if resto > 0 {
		c.divida = max(c.divida, 0) + resto
		mudou = true
	}
	if mudou {
		m.seq++
		c.dividaSeq = m.seq
	}
}

func (m *modelo) acertar(c *cadModelo) {
	excesso := 0
	for _, l := range c.lotes {
		if l.fixo {
			excesso += max(l.baixado-l.qtd, 0)
		}
	}
	if c.divida > 0 {
		baixar(c, c.divida, func(x *loteModelo) bool { return x.seq > c.dividaSeq })
	}
	baixar(c, c.consumo+excesso, func(*loteModelo) bool { return true })
	c.consumo = 0
	soma := 0
	for _, l := range c.lotes {
		soma += l.sobra()
	}
	c.divida = soma - c.saldo
}

func (m *modelo) mesclar(origem, destino int) {
	o, d := m.cads[origem], m.cads[destino]
	m.seq++
	o.para, o.seqMescla = destino, m.seq
	if len(o.lotes) == 0 && o.saldo == 0 {
		return // sem nada no livro, a mesclagem não toca nos pontos
	}
	m.acertar(o)
	m.acertar(d)
	for _, l := range o.lotes {
		if l.qtd-l.baixado < 0 { // o que já tinha passado foi contado no consumo
			l.baixado = l.qtd
		}
		l.fixo = true
		d.lotes = append(d.lotes, l)
	}
	for _, l := range d.lotes {
		if l.fixo && l.qtd < l.baixado {
			l.baixado = l.qtd
		}
	}
	d.divida += o.divida
	d.saldo += o.saldo
	m.seq++
	d.dividaSeq = m.seq
	o.lotes, o.saldo, o.divida, o.consumo = nil, 0, 0, 0
}

// TestFidelidadeModeloDaValidade roda histórias aleatórias (sementes fixas) de três cadastros, com operações antes e depois de duas
// mesclagens em corrente, e compara o saldo e o total expirado de cada cadastro com o modelo depois de cada passo.
func TestFidelidadeModeloDaValidade(t *testing.T) {
	h := setup(t)
	preparaTempo(t, h)
	var mundo mundoPontos
	falhas := 0
	sementes := slices.Clone(sementesLoteVencido)
	for i := range sementesModelo {
		sementes = append(sementes, i)
	}
	for i, semente := range sementes {
		if i%100 == 0 { // empresa (e sessão) novas: a corrida longa passa da validade do acesso
			c, _ := h.empresa(fmt.Sprintf("Fidelidade Modelo %d", i))
			mundo = mundoPontos{t: t, h: h, c: c, x: montarVendas(t, c)}
		}
		if falhou := rodarHistoria(mundo, int64(semente)); falhou != "" {
			t.Error(falhou)
			if falhas++; falhas == 5 {
				t.Fatal("parando nas 5 primeiras histórias que divergem")
			}
		}
	}
}

// validade é o mês em que o ganho de agora vence: metade curta (como uma loja de validade menor), para haver ganho que vence antes de
// uma devolução ou cancelamento de venda mais antiga.
func validade(r *rand.Rand, mes int) int {
	if r.Intn(2) == 0 {
		return mes + 1
	}
	return mes + 3 + r.Intn(8)
}

func rodarHistoria(w mundoPontos, semente int64) (falha string) {
	t := w.t
	t.Helper()
	r := rand.New(rand.NewSource(semente + 1))
	ids := []string{clienteNovoPontos(t, w.c, fmt.Sprintf("M%d A", semente)), clienteNovoPontos(t, w.c, fmt.Sprintf("M%d B", semente)), clienteNovoPontos(t, w.c, fmt.Sprintf("M%d C", semente))}
	md := novoModelo(3)
	var vendas []*vendaModelo
	var historia []string
	mes := 0
	// o «agora» dos lançamentos acompanha a rotina de expiração
	defer pontos.ComRelogio(func() time.Time { return relogioFixo(t).AddDate(0, mes, min(mes, 1)*2) })()
	anota := func(f string, a ...any) { historia = append(historia, fmt.Sprintf(f, a...)) }
	defer func() {
		if t.Failed() { // um passo que parou o teste também mostra a história
			t.Logf("semente %d:\n%s", semente, strings.Join(historia, "\n"))
		}
	}()
	conferir := func() bool {
		for i, cad := range md.cads {
			var saldo, expirado int
			if err := w.h.db.Sys.QueryRow(context.Background(), `SELECT coalesce(sum(pontos), 0), coalesce(-sum(pontos) FILTER (WHERE tipo = 'expiracao'), 0)
				FROM fidelidade_movimentos WHERE cliente_id = $1`, ids[i]).Scan(&saldo, &expirado); err != nil {
				t.Fatal(err)
			}
			if saldo != cad.saldo || expirado != cad.expirado {
				falha = fmt.Sprintf("semente %d: cadastro %d: saldo %d (modelo %d), expirado %d (modelo %d)\n%s", semente, i, saldo, cad.saldo, expirado, cad.expirado, strings.Join(historia, "\n"))
				return false
			}
		}
		return true
	}
	passarMes := func() bool {
		mes++
		anota("expiração no mês %d", mes)
		md.expirar(mes)
		novaRodada(t, w.h)
		rodaTempo(t, w.h, relogioFixo(t).AddDate(0, mes, 2))
		return conferir()
	}
	mesclagens := [][2]int{{0, 1}, {1, 2}}
	passos := 30
	quando := []int{4 + r.Intn(10), 15 + r.Intn(10)} // em que passo cada mesclagem acontece
	for passo := range passos {
		for i, q := range quando {
			if q == passo {
				o, d := mesclagens[i][0], mesclagens[i][1]
				anota("mescla %d em %d", o, d)
				md.mesclar(o, d)
				mesclarClientes(t, w.c, ids[d], ids[o])
				for _, v := range vendas {
					if v.cad == o {
						v.cad = d
					}
				}
				if !conferir() {
					return falha
				}
			}
		}
		cad := md.atual(r.Intn(3))
		var alvo *vendaModelo
		if len(vendas) > 0 {
			alvo = vendas[r.Intn(len(vendas))]
		}
		switch op := r.Intn(14); { // 11 a 13: passa um mês
		case op <= 3 || alvo == nil:
			unidades, meses := 3+r.Intn(10), validade(r, mes)
			pontos := int(math.Floor(15.6 * float64(unidades)))
			id := w.venda(ids[cad], unidades, meses)
			v := &vendaModelo{id: id, cad: cad, unidades: unidades, pontos: pontos, lote: md.ganhar(cad, meses, pontos)}
			vendas = append(vendas, v)
			anota("venda %d: cad %d, %d pontos, vence no mês %d", len(vendas)-1, cad, pontos, meses)
		case op <= 5:
			anota("resgate cad %d: %v", cad, md.resgatar(cad))
			w.resgate(ids[cad])
		case op <= 7:
			resta := alvo.unidades - alvo.devolv
			if alvo.cancelada || resta == 0 {
				continue
			}
			qtd := 1 + r.Intn(resta)
			if r.Intn(2) == 0 {
				qtd = resta
			}
			alvo.devolv += qtd
			quer := alvo.pontos
			if alvo.devolv < alvo.unidades {
				quer = int(math.Round(float64(alvo.pontos) * float64(alvo.devolv) / float64(alvo.unidades)))
			}
			anota("devolve %d un. da venda %d: estorna %d", qtd, slices.Index(vendas, alvo), quer-alvo.estornado)
			if d := quer - alvo.estornado; d > 0 {
				alvo.estornado = quer
				md.estornar(alvo, d)
			}
			w.devolver(alvo.id, qtd)
		case op == 8:
			if alvo.cancelada || alvo.devolv > 0 {
				continue
			}
			alvo.cancelada = true
			anota("cancela a venda %d", slices.Index(vendas, alvo))
			md.estornar(alvo, alvo.pontos)
			expect(t, w.c.do("PUT", "/v1/vendas/"+alvo.id+"/situacao", map[string]any{"situacao_id": w.x.sitVen["Cancelada"]}), 200)
		case op <= 10: // a venda que rende pontos tem os itens travados: editar é reabrir, mudar e concretizar (ciclo novo de pontos)
			if alvo.cancelada || alvo.devolv > 0 {
				continue
			}
			unidades, meses := 2+r.Intn(12), validade(r, mes)
			pontos := int(math.Floor(15.6 * float64(unidades)))
			anota("edita a venda %d para %d pontos, vence no mês %d", slices.Index(vendas, alvo), pontos, meses)
			md.estornar(alvo, alvo.pontos)
			alvo.pontos, alvo.unidades, alvo.lote = pontos, unidades, md.ganhar(md.atual(alvo.cad), meses, pontos)
			situacao := func(nome string) {
				expect(t, w.c.do("PUT", "/v1/vendas/"+alvo.id+"/situacao", map[string]any{"situacao_id": w.x.sitVen[nome]}), 200)
			}
			situacao("Em aberto")
			expect(t, w.c.do("PUT", "/v1/vendas/"+alvo.id, map[string]any{"cliente_id": ids[alvo.cad], "data": diaRelogio(0), "itens": []map[string]any{{"item_id": w.x.arroz, "quantidade": fmt.Sprint(unidades)}}}), 200)
			ligarFidelidade(t, w.c, w.x.b.loja, map[string]any{"validade_meses": meses})
			situacao("Concretizada")
		default:
			if !passarMes() {
				return falha
			}
			continue
		}
		if !conferir() {
			return falha
		}
	}
	for mes < 20 {
		if !passarMes() {
			return falha
		}
	}
	return ""
}
