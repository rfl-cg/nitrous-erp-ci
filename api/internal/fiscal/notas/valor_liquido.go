package notas

import (
	"context"
	"os"
	"strconv"
	"time"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/fiscal/ibscbs"
	"nitrous/api/internal/platform/num"
)

// A NT 2026.008 permite a omissão. O Aviso SVRS 3008 adiou a produção para 14/12.
func (s *Service) preencherValorLiquido(ctx context.Context, n *fiscal.Nota, itens []NotaItem, cfg FiscalConfig) {
	ligado := cfg.ValorLiquido != nil && *cfg.ValorLiquido
	if override := os.Getenv("NITROUS_FISCAL_VALOR_LIQUIDO"); override != "" {
		ligado, _ = strconv.ParseBool(override)
	}
	if !ligado || n.Emitente.CRT != 3 || (cfg.IBSCBSRegime != nil && *cfg.IBSCBSRegime != 0) ||
		n.Finalidade != 1 || n.TipoOperacao != 1 || n.Destino == 3 {
		return
	}
	inicio := time.Date(2026, 12, 14, 0, 0, 0, 0, n.Emissao.Location())
	if n.Ambiente == fiscal.Homologacao {
		inicio = time.Date(2026, 10, 26, 0, 0, 0, 0, n.Emissao.Location())
	}
	if n.Emissao.Before(inicio) || len(n.Itens) == 0 {
		return
	}
	var ref *ibscbs.Referencia
	data := n.Emissao.Format("2006-01-02")
	if cfg.ContribuinteIS != nil && *cfg.ContribuinteIS && n.Emissao.Year() >= 2027 {
		var err error
		ref, err = s.referenciaRTC(ctx)
		if err != nil {
			return // Sem a referência, não é possível garantir a elegibilidade.
		}
	}
	type valorItem struct{ unitario, produto string }
	valores := make([]valorItem, len(n.Itens))
	soma := decimal.Zero
	for i := range n.Itens {
		fi := n.Itens[i]
		param := itens[i].Impostos.Parametros
		if param == nil || fi.ICMS.CST != "00" || !num.DecOuZero(fi.ICMS.AliquotaFCP).IsZero() || fi.DIFAL != nil || fi.IS != nil ||
			(ref != nil && ref.ImpostoSeletivoAplicavel(fi.NCM, data)) {
			return
		}
		pis, cofins := decimal.Zero, decimal.Zero
		if n.Emissao.Year() == 2026 {
			pisOK, cofinsOK := false, false
			pis, pisOK = aliquotaContribuicaoLiquido(fi.PIS)
			cofins, cofinsOK = aliquotaContribuicaoLiquido(fi.COFINS)
			if !pisOK || !cofinsOK {
				return
			}
		}
		unitario := unitarioSemTributos(num.DecOuZero(fi.ValorUnitario), num.DecOuZero(fi.ICMS.Aliquota), pis.Add(cofins), param.ICMSForaBasePISCOFINS)
		produto := r2(unitario.Mul(num.DecOuZero(fi.Quantidade)))
		valores[i] = valorItem{unitario.String(), num.S2(produto)}
		soma = soma.Add(produto)
	}
	for i, v := range valores {
		n.Itens[i].ValorUnitarioLiquido, n.Itens[i].ValorTotalLiquido = v.unitario, v.produto
	}
	n.Totais.ProdutosLiquidos = num.S2(soma)
}

func aliquotaContribuicaoLiquido(c fiscal.Contribuicao) (decimal.Decimal, bool) {
	switch c.CST {
	case "01", "02":
		return num.DecOuZero(c.Aliquota), true
	case "06", "07", "08", "09":
		return decimal.Zero, true
	default:
		return decimal.Zero, false
	}
}

// Método provisório por alíquotas para ICMS próprio integral. O líquido acompanha
// o preço de tabela, então desconto, frete, seguro e outras despesas ficam fora.
func unitarioSemTributos(bruto, icms, pisCofins decimal.Decimal, icmsForaDaBase bool) decimal.Decimal {
	semICMS := decimal.NewFromInt(1).Sub(icms.Shift(-2))
	baseContribuicoes := bruto
	if icmsForaDaBase {
		baseContribuicoes = bruto.Mul(semICMS)
	}
	return bruto.Mul(semICMS).Sub(baseContribuicoes.Mul(pisCofins.Shift(-2))).Round(10)
}
