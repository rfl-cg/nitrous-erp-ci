package fiscal

import "time"

// Virada de 2027 (V27-01): a EC 132/2023 (ADCT, art. 126, II) extingue o PIS e a Cofins a partir de 2027, e a LC 214/2025 (arts.
// 542 e 544, III) revoga as leis das duas contribuições em 1º/01/2027. O corte é a data de emissão do documento no fuso da loja (a
// que vai no dhEmi), nunca uma opção da loja: uma nota datada até 31/12/2026 continua exatamente como antes.

// PISCOFINSExtinto diz se o documento emitido em `emissao` (já no fuso da loja) sai sem PIS e Cofins. Data vazia = não.
func PISCOFINSExtinto(emissao time.Time) bool { return emissao.Year() >= 2027 }

// TirarPISCOFINSExtintos apaga o PIS e a Cofins da nota datada de 2027 em diante, itens e totais. Vale para a conversão do rascunho e
// para o documento que ganha a data depois de montado (contingência): um rascunho calculado em 2026 não leva as contribuições.
func TirarPISCOFINSExtintos(n *Nota) {
	if !PISCOFINSExtinto(n.Emissao) {
		return
	}
	for i := range n.Itens {
		n.Itens[i].PIS, n.Itens[i].COFINS = Contribuicao{}, Contribuicao{}
	}
	n.Totais.PIS, n.Totais.COFINS = "0.00", "0.00"
}
