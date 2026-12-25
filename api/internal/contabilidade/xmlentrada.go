package contabilidade

import (
	"nitrous/api/internal/fiscal/nfexml"
	"nitrous/api/internal/platform/texto"
)

// umGrupo lê o primeiro subgrupo de um tributo (ICMS00, ICMSSN102, PISAliq, IPITrib...): o nome varia com a situação.
func umGrupo(g nfexml.GrupoImposto) (r struct {
	Orig, CST, VBC, Aliq, Valor, VBCST, AliqST, VST, PRed, VFCPST string
	CSOSN                                                         bool
}) {
	if len(g.Grupos) > 0 {
		x := g.Grupos[0]
		r.Orig = x.Orig
		r.CST = x.CST
		if r.CST == "" && x.CSOSN != "" {
			r.CST, r.CSOSN = x.CSOSN, true
		}
		r.VBC = x.VBC
		r.Aliq = texto.PrimeiroSemAparar(x.PICMS, x.PPIS, x.PCOFINS, x.PIPI)
		r.Valor = texto.PrimeiroSemAparar(x.VICMS, x.VPIS, x.VCOFINS, x.VIPI)
		r.VBCST, r.AliqST, r.VST, r.PRed, r.VFCPST = x.VBCST, x.PICMSST, x.VICMSST, x.PRedBC, x.VFCPST
	}
	return r
}

// lerNFe lê o XML recebido (nfeProc > NFe ou NFe) sem exigir nada dele: a conferência do contador é leniente.
func lerNFe(xmlTexto string) (*nfexml.NFe, error) {
	l, err := nfexml.Ler([]byte(xmlTexto))
	if err != nil {
		return nil, err
	}
	return &l.NFe, nil
}
