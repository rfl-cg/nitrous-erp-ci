package ibscbs

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/num"
)

// Simples Nacional (NT 2026.005, calculadora-rtc-simples-nacional). Vale a partir de 01/01/2027: em 2026 não há cálculo.
// O resultado é o evento de tributação do Simples, não o grupo gIBSCBS da nota.

type snRegime struct {
	ID                                     int
	Codigo                                 string
	CalculaTributos, GeraIBS               bool
	DestinoDevido, DestinoPendenteSuspenso string
	Vig
}

type snEnquadramento struct {
	Vocabulario                           string
	CRT, TpRegimeIBSCBS, OpSimpNac, RegAp *int
	RegimeID                              int
	Vig
}

type snTipoReceita struct {
	TpRBSN                                                      int
	Descricao                                                   string
	CompoeReceita, ISCompoeReceita, PendenteSuspenso, ExigeAliq bool
	Fator                                                       decimal.Decimal
	Vocabulario                                                 string
	Vig
}

type snTransicao struct {
	Fator decimal.Decimal
	Vig
}

type snRef struct {
	regimes      map[int]*snRegime
	enquadra     []snEnquadramento
	tiposReceita []snTipoReceita
	transicao    []snTransicao
}

func (r *Referencia) carregarSimples(ctx context.Context, q Consultador) error {
	r.sn.regimes = map[int]*snRegime{}
	passos := []struct {
		sql string
		f   func(pgx.Rows) error
	}{
		{`SELECT id, codigo, calcula_tributos, COALESCE(gera_ibs,false), COALESCE(destino_devido,''), COALESCE(destino_pendente_suspenso,''), ` + vg("inicio_vigencia", "fim_vigencia") + ` FROM rtc_sn_regime_apuracao`, func(rw pgx.Rows) error {
			x := &snRegime{}
			err := rw.Scan(&x.ID, &x.Codigo, &x.CalculaTributos, &x.GeraIBS, &x.DestinoDevido, &x.DestinoPendenteSuspenso, &x.Ini, &x.Fim)
			r.sn.regimes[x.ID] = x
			return err
		}},
		{`SELECT vocabulario_regime, crt, tpregimeibscbs, opsimpnac, regapibscbssn, regime_apuracao_id, ` + vg("inicio_vigencia", "fim_vigencia") + ` FROM rtc_sn_enquadramento`, func(rw pgx.Rows) error {
			var x snEnquadramento
			err := rw.Scan(&x.Vocabulario, &x.CRT, &x.TpRegimeIBSCBS, &x.OpSimpNac, &x.RegAp, &x.RegimeID, &x.Ini, &x.Fim)
			r.sn.enquadra = append(r.sn.enquadra, x)
			return err
		}},
		{`SELECT tp_rbsn, descricao, compoe_receita, is_compoe_receita, pendente_suspenso, exige_aliquota, fator_receita::text, COALESCE(vocabulario_regime,''), ` + vg("inicio_vigencia", "fim_vigencia") + ` FROM rtc_sn_tipo_receita_bruta`, func(rw pgx.Rows) error {
			var x snTipoReceita
			var f string
			err := rw.Scan(&x.TpRBSN, &x.Descricao, &x.CompoeReceita, &x.ISCompoeReceita, &x.PendenteSuspenso, &x.ExigeAliq, &f, &x.Vocabulario, &x.Ini, &x.Fim)
			x.Fator = num.DecOuZero(f)
			r.sn.tiposReceita = append(r.sn.tiposReceita, x)
			return err
		}},
		{`SELECT fator::text, ` + vg("inicio_vigencia", "fim_vigencia") + ` FROM rtc_sn_transicao_compra_gov`, func(rw pgx.Rows) error {
			var x snTransicao
			var f string
			err := rw.Scan(&f, &x.Ini, &x.Fim)
			x.Fator = num.DecOuZero(f)
			r.sn.transicao = append(r.sn.transicao, x)
			return err
		}},
	}
	for _, p := range passos {
		if err := varre(ctx, q, p.sql, p.f); err != nil {
			return err
		}
	}
	return nil
}

// RegimeSimples são os campos do documento que decidem o regime de apuração (família CRT da NF-e/NFC-e).
type RegimeSimples struct {
	CRT            int
	TpRegimeIBSCBS *int // tag da nota; nulo = sem a tag
}

// RegimeApuracao resolve o regime de apuração do Simples na data (CRT 1 = SN_PLENO, CRT 2 = SN_SUBLIMITE, ...). Nil = combinação
// fora do escopo (inclusive antes de 2027).
func (r *Referencia) RegimeApuracao(rs RegimeSimples, data string) *snRegime {
	for _, e := range r.sn.enquadra {
		if e.Vocabulario != "CRT" || !e.Vale(data) || e.CRT == nil || *e.CRT != rs.CRT {
			continue
		}
		if (e.TpRegimeIBSCBS == nil) != (rs.TpRegimeIBSCBS == nil) || (e.TpRegimeIBSCBS != nil && *e.TpRegimeIBSCBS != *rs.TpRegimeIBSCBS) {
			continue
		}
		if g := r.sn.regimes[e.RegimeID]; g != nil && g.Vale(data) {
			return g
		}
	}
	return nil
}

// ItemSimples é a entrada do cálculo do Simples de um item.
type ItemSimples struct {
	Numero         int
	Base           decimal.Decimal  // base de cálculo do item (sem o vIS)
	TpRBSN         int              // tipo de receita bruta (vem do cClassTrib: rtc_classificacao_tributaria.tprbsn)
	PIBSSN, PCBSSN *decimal.Decimal // alíquotas efetivas do Simples (PGDAS), pontos percentuais
	TpEnteGov      int              // 0 = não é compra governamental
}

type ResultadoSimples struct {
	Numero               int
	Calculado            bool
	Motivo               string
	VRBSNItem, VBC       decimal.Decimal
	TpRBSN               int
	PIBSSN, PCBSSN       decimal.Decimal
	VIBSSN, VIBSPendSusp decimal.Decimal
	VCBSSN, VCBSPendSusp decimal.Decimal
	GeraIBS              bool
	TotalItem            decimal.Decimal
	Memoria              string
}

func (r *Referencia) tipoReceita(tp int, data string) *snTipoReceita {
	for i := range r.sn.tiposReceita {
		x := &r.sn.tiposReceita[i]
		if x.TpRBSN == tp && x.Vocabulario == "" && x.Vale(data) {
			return x
		}
	}
	return nil
}

func (r *Referencia) fatorTransicao(data string) (decimal.Decimal, bool) {
	for _, x := range r.sn.transicao {
		if x.Vale(data) {
			return x.Fator, true
		}
	}
	return decimal.Zero, false
}

func repartir(g *snRegime, valor decimal.Decimal, pendSusp bool) (devido, pend decimal.Decimal) {
	destino := g.DestinoDevido
	if pendSusp {
		destino = g.DestinoPendenteSuspenso
	}
	switch destino {
	case "DEVIDO":
		return valor, decimal.Zero
	case "PENDENTE_SUSPENSO":
		return decimal.Zero, valor
	}
	return decimal.Zero, decimal.Zero
}

// CalcularSimples porta SimplesNacionalCalculoService.calcularItem: receita bruta do item, matriz de regime e efeito do
// tipo de receita bruta. Aritmética exata; cada valor publicado é arredondado uma vez (2 casas); o total soma os devidos.
func (r *Referencia) CalcularSimples(rs RegimeSimples, data string, it ItemSimples) (ResultadoSimples, error) {
	res := ResultadoSimples{Numero: it.Numero, TpRBSN: it.TpRBSN}
	g := r.RegimeApuracao(rs, data)
	if g == nil {
		return res, fmt.Errorf("VSN-019: combinação de regime (CRT %d) fora do escopo do cálculo do Simples Nacional em %s", rs.CRT, data)
	}
	tp := r.tipoReceita(it.TpRBSN, data)
	if tp == nil {
		return res, fmt.Errorf("VSN-026: tipo de receita bruta %d sem parametrização vigente em %s", it.TpRBSN, data)
	}
	if tp.CompoeReceita {
		res.VRBSNItem = ArredondarValor(it.Base)
	}
	if !g.CalculaTributos {
		res.Motivo = "Regime regular do IBS e da CBS: só a receita bruta, sem cálculo de tributos"
		return res, nil
	}
	pIBS, pCBS := decimal.Zero, decimal.Zero
	if it.PIBSSN != nil {
		pIBS = *it.PIBSSN
	}
	if it.PCBSSN != nil {
		pCBS = *it.PCBSSN
	}
	switch it.TpEnteGov {
	case 0:
	case 1: // União: pCBS' = pCBS + pIBS; pIBS' = 0
		pCBS, pIBS = pCBS.Add(pIBS), decimal.Zero
	case 2, 3, 4: // pIBS' = pIBS + f×pCBS; pCBS' = (1−f)×pCBS
		f, ok := r.fatorTransicao(data)
		if !ok {
			return res, fmt.Errorf("VSN-025: fator de transição de compra governamental não resolvido em %s", data)
		}
		pIBS, pCBS = pIBS.Add(f.Mul(pCBS)), umDec.Sub(f).Mul(pCBS)
	default:
		return res, fmt.Errorf("tpEnteGov %d inválido", it.TpEnteGov)
	}
	res.Calculado = true
	res.PIBSSN, res.PCBSSN = pIBS, pCBS
	res.GeraIBS = g.GeraIBS
	res.VBC = ArredondarValor(res.VRBSNItem.Mul(tp.Fator))
	valor := func(p decimal.Decimal) decimal.Decimal {
		if tp.Fator.IsZero() {
			return decimal.Zero
		}
		return ArredondarValor(res.VRBSNItem.Mul(tp.Fator).Mul(percentualParaFracao(p)))
	}
	vCBS := valor(pCBS)
	res.VCBSSN, res.VCBSPendSusp = repartir(g, vCBS, tp.PendenteSuspenso)
	res.TotalItem = res.VCBSSN
	if g.GeraIBS {
		vIBS := valor(pIBS)
		res.VIBSSN, res.VIBSPendSusp = repartir(g, vIBS, tp.PendenteSuspenso)
		res.TotalItem = res.TotalItem.Add(res.VIBSSN)
	}
	res.Memoria = fmt.Sprintf("Receita bruta do Simples Nacional de R$ %s (%s). A base de cálculo utilizada é de R$ %s, com alíquota efetiva de CBS %s%% e IBS %s%%. CBS devida R$ %s (pendente/suspensa R$ %s).",
		FormatarMoeda(res.VRBSNItem), tp.Descricao, FormatarMoeda(res.VBC), FormatarPercentual(pCBS), FormatarPercentual(pIBS), FormatarMoeda(res.VCBSSN), FormatarMoeda(res.VCBSPendSusp))
	return res, nil
}
