package ibscbs

import (
	"fmt"

	"github.com/shopspring/decimal"
)

// Base de cálculo unificada (BaseCalculoUnificadaService e ElementoBaseCalculo da Receita).

// Natureza da operação para a base unificada.
type Natureza string

const (
	NaturezaBem     Natureza = "bem"
	NaturezaServico Natureza = "servico"
)

type elemento struct {
	tag                string
	subtrai            bool
	rg, is, sn         bool
	natureza           Natureza // vazio = ambas
	de, ate            int      // anos de vigência (inclusive)
	modelo55, modelo65 bool
}

// Catálogo de elementos (ElementoBaseCalculo): quais campos compõem cada base, em que anos e em que documentos.
var elementos = []elemento{
	{"vProd", false, true, true, true, "", 2026, 2033, true, true},
	{"vFrete", false, true, true, true, "", 2026, 2033, true, true},
	{"vSeg", false, true, true, true, "", 2026, 2033, true, true},
	{"vOutro", false, true, true, true, "", 2026, 2033, true, true},
	{"vII", false, true, true, false, NaturezaBem, 2026, 2033, true, false},
	{"vIS", false, true, false, true, "", 2027, 2033, true, true},
	{"vDesc", true, true, true, true, "", 2026, 2033, true, true},
	{"vPIS", true, true, true, false, "", 2026, 2026, true, true},
	{"vCOFINS", true, true, true, false, "", 2026, 2026, true, true},
	{"vICMS", true, true, true, false, NaturezaBem, 2026, 2032, true, true},
	{"vICMSUFDest", true, true, true, false, NaturezaBem, 2026, 2032, true, false},
	{"vFCP", true, true, true, false, NaturezaBem, 2026, 2032, true, true},
	{"vFCPUFDest", true, true, true, false, NaturezaBem, 2026, 2032, true, false},
	{"vICMSMono", true, true, true, false, NaturezaBem, 2026, 2032, true, true},
	{"vISSQN", true, true, true, false, NaturezaServico, 2026, 2032, true, true},
}

// ComponentesBase são os valores (por tag da NF-e) que entram na base unificada de um item.
type ComponentesBase map[string]decimal.Decimal

// BaseUnificada é o resultado: base do regime geral (IBS/CBS), do Imposto Seletivo e do Simples Nacional, exatas (sem arredondar),
// e os avisos dos campos ignorados naquele ano/natureza/modelo. Quem publica arredonda uma vez.
type BaseUnificada struct {
	RG, IS, SN decimal.Decimal
	Avisos     []string
}

// CalcularBaseUnificada porta BaseCalculoUnificadaService.calcular. modelo: 55 ou 65.
func CalcularBaseUnificada(c ComponentesBase, ano int, nat Natureza, modelo int) (BaseUnificada, error) {
	if modelo != 55 && modelo != 65 {
		return BaseUnificada{}, fmt.Errorf("tipo de documento deve ser 55 (NF-e) ou 65 (NFC-e)")
	}
	var out BaseUnificada
	for _, e := range elementos {
		v, tem := c[e.tag]
		compoe := ano >= e.de && ano <= e.ate && (e.natureza == "" || (nat != "" && e.natureza == nat)) && ((modelo == 55 && e.modelo55) || (modelo == 65 && e.modelo65))
		if !compoe {
			if tem && !v.IsZero() {
				switch {
				case ano < e.de || ano > e.ate:
					out.Avisos = append(out.Avisos, fmt.Sprintf("Campo %s não compõe as bases para o ano %d (vigência %d–%d) e foi ignorado no cálculo", e.tag, ano, e.de, e.ate))
				case e.natureza != "" && e.natureza != nat:
					out.Avisos = append(out.Avisos, fmt.Sprintf("Campo %s não compõe as bases para a natureza %s (aplicável apenas a %s) e foi ignorado no cálculo", e.tag, nat, e.natureza))
				default:
					out.Avisos = append(out.Avisos, fmt.Sprintf("Campo %s não compõe as bases para o documento modelo %d e foi ignorado no cálculo", e.tag, modelo))
				}
			}
			continue
		}
		if !tem || v.IsZero() {
			continue
		}
		if e.subtrai {
			v = v.Neg()
		}
		if e.rg {
			out.RG = out.RG.Add(v)
		}
		if e.is {
			out.IS = out.IS.Add(v)
		}
		if e.sn {
			out.SN = out.SN.Add(v)
		}
	}
	return out, nil
}

// ---------- NFS-e ----------

// TipoAjusteNFSe: tpAjusteBC dos documentos de ajuste (TipoAjusteNfse da Receita).
type AjusteNFSe struct {
	Tipo  string
	Valor decimal.Decimal // vAjusteAplic
}

// EntradaBaseNFSe: o que compõe a base do IBS/CBS de uma NFS-e (sem locação de imóveis nem profissional parceiro, que ainda
// não são emitidos pelo Nitrous).
type EntradaBaseNFSe struct {
	Ano                   int
	VServ, VDescIncond    decimal.Decimal
	VISSQN, VPIS, VCOFINS decimal.Decimal
	AjustesIBSCBS         decimal.Decimal // soma dos documentos de ajuste que repercutem no IBS/CBS (vCalcAjusteBCIBSCBS)
}

// CalcularBaseNFSe porta calcularBaseRG de BaseCalculoUnificadaNfseService:
// vServ − vDescIncond − ajustes − vISSQN (até 2032) − vPIS e vCOFINS (até 2026). Erro se os ajustes igualam ou passam o serviço.
func CalcularBaseNFSe(e EntradaBaseNFSe) (decimal.Decimal, error) {
	if e.AjustesIBSCBS.IsPositive() && e.AjustesIBSCBS.GreaterThanOrEqual(e.VServ) {
		return decimal.Zero, fmt.Errorf("E1534: soma dos ajustes (%s) excede ou iguala o valor do serviço (%s)", FormatarMoeda(e.AjustesIBSCBS), FormatarMoeda(e.VServ))
	}
	b := e.VServ.Sub(e.VDescIncond).Sub(e.AjustesIBSCBS)
	if e.Ano < 2033 {
		b = b.Sub(e.VISSQN)
	}
	if e.Ano < 2027 {
		b = b.Sub(e.VPIS).Sub(e.VCOFINS)
	}
	b = ArredondarValor(b)
	if b.IsNegative() {
		return decimal.Zero, fmt.Errorf("BASE-NEGATIVA: base de cálculo RG negativa: %s", FormatarMoeda(b))
	}
	return b, nil
}
