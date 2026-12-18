package contabilidade

import (
	"testing"

	"nitrous/api/internal/platform/apperr"
)

// DUP-262 (achado da revisão do QUAL-56): o CNPJ do escritório com rótulo ou texto em volta passava na conferência e era gravado
// com ele («CNPJ11222333000181»). Continua aceito o que era, e grava-se só o CNPJ.
func TestCNPJDoEscritorioGravaSoOCNPJ(t *testing.T) {
	aceitos := map[string]string{ // informado -> gravado
		"":                          "",
		"11222333000181":            "11222333000181",
		"11.222.333/0001-81":        "11222333000181",
		" 11.222.333/0001-81 ":      "11222333000181",
		"CNPJ 11.222.333/0001-81":   "11222333000181",
		"CNPJ: 11.222.333/0001-81":  "11222333000181",
		"cpf/cnpj 11222333000181":   "11222333000181",
		"12.ABC.345/01DE-35":        "12ABC34501DE35",
		"12abc34501de35":            "12ABC34501DE35",
		"CNPJ: 12.ABC.345/01DE-35 ": "12ABC34501DE35",
		// texto em volta que já era aceito continua aceito, agora gravado sem ele (regra 11)
		"11.222.333/0001-81 (matriz)": "11222333000181",
		"11.222.333/0001-81(matriz)":  "11222333000181",
		"(11.222.333/0001-81)":        "11222333000181",
		"CNPJ nº 11.222.333/0001-81":  "11222333000181",
		"Matriz: 11.222.333/0001-81;": "11222333000181",
	}
	for informado, gravado := range aceitos {
		f := apperr.Fields{}
		if got := cnpjDoEscritorio(f, informado); got != gravado || len(f) != 0 {
			t.Errorf("%q: gravaria %q (quer %q), erros %v", informado, got, gravado, f)
		}
	}
	recusados := []string{"   ", "CNPJ", "529.982.247-25", "11.222.333/0001-80", "11.222.333/0001-81 (filial 2)", "12.ABC.345/01DE-35 (matriz)"}
	for _, informado := range recusados {
		f := apperr.Fields{}
		cnpjDoEscritorio(f, informado)
		if f["cnpj_escritorio"] != "CNPJ inválido." {
			t.Errorf("%q: devia recusar, erros %v", informado, f)
		}
	}
}
