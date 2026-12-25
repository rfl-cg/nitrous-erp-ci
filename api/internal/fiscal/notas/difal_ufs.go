package notas

import (
	"slices"
	"strings"
)

// TabelaDIFALVersao identifica a edição da tabela abaixo. Ao mudar qualquer
// alíquota, aumente a versão e registre a fonte em docs/modulos/07-fiscal-motor.md.
const TabelaDIFALVersao = "2026.11c"

// MetodoBaseDIFAL é a metodologia da base de cálculo do DIFAL.
type MetodoBaseDIFAL string

const (
	// BaseUnica: vBCUFDest = vBC da operação (que já traz o ICMS interestadual dentro);
	// DIFAL = vBC × (interna − interestadual). Regra geral da LC 190/2022 e do Convênio ICMS 236/2021.
	BaseUnica MetodoBaseDIFAL = "unica"
	// BaseDupla: o ICMS do destino é "por dentro" na alíquota interna:
	// vBCUFDest = vBC × (1 − interestadual) ÷ (1 − interna); DIFAL = vBCUFDest × interna − vBC × interestadual.
	BaseDupla MetodoBaseDIFAL = "dupla"
)

// UFDIFAL são os dados genéricos de uma UF de destino. Exceções por produto
// (cesta básica, bebidas, energia, supérfluos) ficam fora: o grupo de tributação
// sobrepõe a alíquota interna e o FCP.
type UFDIFAL struct {
	Interna string          // alíquota interna modal, sem FCP
	FCP     string          // FCP/FECOEP geral da UF ("" = não há geral); só vale se o grupo ligar fcp_destino_tabela
	Base    MetodoBaseDIFAL // metodologia padrão da UF
}

// Fontes (decisão X-57, Rafael, 30/11/2026):
//   - Alíquotas internas modais de 2026: https://www.barbieriadvogados.com/tabela-icms-2026/ (que cita a
//     lei de cada UF). Exceções por produto (cesta básica, bebidas, energia, supérfluos) ficam no grupo de
//     tributação (icms.aliquota_destino).
//   - FCP/FECOEP: só o RJ tem alíquota geral (2%, Lei RJ 6.558/2013); nas demais UFs o adicional é por produto
//     e fica em icms.aliquota_fcp do grupo (ou no produto, via grupo de tributação).
//   - Base única é o padrão nacional: Convênio ICMS 236/2021, cláusula segunda, §1º, e LC 87/96, art. 13, X e §7º
//     (redação da LC 190/2022). O Pará segue em base dupla (Lei PA 8.315/2015, arts. 6º e 7º), por isso
//     PA traz Base: BaseDupla; o grupo ainda pode sobrepor (icms.base_difal).
var tabelaDIFALUFs = map[string]UFDIFAL{
	"AC": {Interna: "19"}, "AL": {Interna: "20.5"}, "AM": {Interna: "20"}, "AP": {Interna: "18"},
	"BA": {Interna: "20.5"}, "CE": {Interna: "20"}, "DF": {Interna: "20"}, "ES": {Interna: "17"},
	"GO": {Interna: "19"}, "MA": {Interna: "23"}, "MG": {Interna: "18"}, "MS": {Interna: "17"},
	"MT": {Interna: "17"}, "PA": {Interna: "19", Base: BaseDupla}, "PB": {Interna: "20"}, "PE": {Interna: "20.5"},
	"PI": {Interna: "22.5"}, "PR": {Interna: "19.5"}, "RJ": {Interna: "20", FCP: "2"}, "RN": {Interna: "20"},
	"RO": {Interna: "19.5"}, "RR": {Interna: "20"}, "RS": {Interna: "17"}, "SC": {Interna: "17"},
	"SE": {Interna: "19"}, "SP": {Interna: "18"}, "TO": {Interna: "20"},
}

// DadosDIFALUF devolve a linha da tabela da UF, já com a metodologia preenchida.
func DadosDIFALUF(uf string) (UFDIFAL, bool) {
	d, ok := tabelaDIFALUFs[strings.ToUpper(strings.TrimSpace(uf))]
	if d.Base == "" {
		d.Base = BaseUnica
	}
	return d, ok
}

var (
	ufsSulSudesteOrigem7 = []string{"PR", "SC", "RS", "SP", "RJ", "MG"}
	ufsDestino7          = []string{"AC", "AM", "AP", "PA", "RO", "RR", "TO", "AL", "BA", "CE", "MA", "PB", "PE", "PI", "RN", "SE", "DF", "GO", "MT", "MS", "ES"}
)

// AliquotaInterestadualPadrao é a alíquota interestadual das Resoluções do Senado
// 22/1989 e 13/2012: 4% para mercadoria importada (origens 1, 2, 3 e 8), 7% de
// Sul/Sudeste (exceto ES) para Norte, Nordeste, Centro-Oeste e ES, 12% nos demais casos.
func AliquotaInterestadualPadrao(ufOrigem, ufDestino string, origem int) string {
	ufOrigem, ufDestino = strings.ToUpper(strings.TrimSpace(ufOrigem)), strings.ToUpper(strings.TrimSpace(ufDestino))
	switch {
	case slices.Contains([]int{1, 2, 3, 8}, origem):
		return "4"
	case slices.Contains(ufsSulSudesteOrigem7, ufOrigem) && slices.Contains(ufsDestino7, ufDestino):
		return "7"
	}
	return "12"
}
