package fiscal

import (
	"fmt"
	"slices"

	"github.com/shopspring/decimal"
)

// ValidarTributacaoModelo aplica as restrições obrigatórias do MOC 7, Anexo I:
// N12-30/34 e N12a-20/40. ST retida (60/500) difere da ST cobrada nesta venda.
// A aceitação de 90/900 sem ST continua sujeita à regra facultativa da UF.
func ValidarTributacaoModelo(n Nota) error {
	if n.Modelo != 65 {
		return nil
	}
	for i, it := range n.Itens {
		v := it.ICMS
		if v.CST != "" && !slices.Contains([]string{"00", "20", "40", "41", "60", "90"}, v.CST) {
			return fmt.Errorf("item %d: CST %s não permitido na NFC-e (MOC N12-30, rejeição 766)", i+1, v.CST)
		}
		if v.CSOSN != "" && !slices.Contains([]string{"102", "103", "300", "400", "500", "900"}, v.CSOSN) {
			return fmt.Errorf("item %d: CSOSN %s não permitido na NFC-e (MOC N12a-20, rejeição 383)", i+1, v.CSOSN)
		}
		st := v.ModalidadeBCST != ""
		for _, campo := range []string{v.BaseST, v.AliquotaST, v.ValorST, v.MVA, v.ReducaoST} {
			d, err := decimal.NewFromString(campo)
			st = st || (campo != "" && (err != nil || !d.IsZero()))
		}
		if st && (v.CST == "90" || v.CSOSN == "900") {
			codigo := "381"
			if v.CSOSN == "900" {
				codigo = "385"
			}
			return fmt.Errorf("item %d: NFC-e não permite ICMS-ST nos grupos 90/900 (MOC, rejeição %s)", i+1, codigo)
		}
	}
	return nil
}
