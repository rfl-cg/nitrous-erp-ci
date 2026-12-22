package br

import (
	"slices"
	"strings"
	"testing"
)

// Tabela oficial do IBGE (códigos das Unidades da Federação, a mesma do MOC da NF-e, cUF), escrita à mão aqui de propósito:
// o teste não pode derivar do código que confere.
var codigosIBGE = map[string]string{"RO": "11", "AC": "12", "AM": "13", "RR": "14", "PA": "15", "AP": "16", "TO": "17", "MA": "21", "PI": "22", "CE": "23", "RN": "24", "PB": "25", "PE": "26", "AL": "27", "SE": "28", "BA": "29", "MG": "31", "ES": "32", "RJ": "33", "SP": "35", "PR": "41", "SC": "42", "RS": "43", "MS": "50", "MT": "51", "GO": "52", "DF": "53"}

func TestUFs27EmOrdem(t *testing.T) {
	if len(UFs) != 27 || !slices.IsSorted(UFs) {
		t.Fatalf("UFs deve ter 27 siglas ordenadas: %v", UFs)
	}
	for _, uf := range UFs {
		if !UFValida(uf) {
			t.Errorf("%s deveria ser válida", uf)
		}
		if CodigoUF(uf) != codigosIBGE[uf] || CodigoUF(uf) == "" {
			t.Errorf("código de %s = %q, esperado %q", uf, CodigoUF(uf), codigosIBGE[uf])
		}
		if UFDeCodigo(CodigoUF(uf)) != uf {
			t.Errorf("UFDeCodigo(CodigoUF(%s)) != %s", uf, uf)
		}
	}
	for _, ruim := range []string{"", "EX", "ba", " BA", "XX", "B"} {
		if UFValida(ruim) || CodigoUF(ruim) != "" {
			t.Errorf("%q não é UF", ruim)
		}
	}
	if UFDeCodigo("") != "" || UFDeCodigo("99") != "" {
		t.Error("código desconhecido deve dar vazio")
	}
}

func TestUFDeNome(t *testing.T) {
	casos := map[string]string{"São Paulo": "SP", " sao paulo ": "SP", "BAHIA": "BA", "Pará": "PA", "Paraná": "PR", "Mato Grosso": "MT", "Mato Grosso do Sul": "MS", "Amapá": "AP", "Distrito Federal": "DF", "": "", "Atlântida": ""}
	for nome, want := range casos {
		if got := UFDeNome(nome); got != want {
			t.Errorf("UFDeNome(%q) = %q, esperado %q", nome, got, want)
		}
	}
	if len(ufPorNome) != 27 {
		t.Errorf("27 nomes esperados, vieram %d", len(ufPorNome))
	}
}

// Cópias das listas antigas (notas.ufsValidas+UFValida, fiscal.ufsNFe, sefaz.codigosUF, conector.ufs): a nova tabela dá o mesmo resultado.
func TestUFEquivalenteAsListasAntigas(t *testing.T) {
	antigaValidas := []string{"AC", "AL", "AM", "AP", "BA", "CE", "DF", "ES", "GO", "MA", "MG", "MS", "MT", "PA", "PB", "PE", "PI", "PR", "RJ", "RN", "RO", "RR", "RS", "SC", "SE", "SP", "TO", "EX"}
	antigaNFe := map[string]struct{}{"RO": {}, "AC": {}, "AM": {}, "RR": {}, "PA": {}, "AP": {}, "TO": {}, "MA": {}, "PI": {}, "CE": {}, "RN": {}, "PB": {}, "PE": {}, "AL": {}, "SE": {}, "BA": {}, "MG": {}, "ES": {}, "RJ": {}, "SP": {}, "PR": {}, "SC": {}, "RS": {}, "MS": {}, "MT": {}, "GO": {}, "DF": {}}
	antigaNomes := map[string]string{
		"acre": "AC", "alagoas": "AL", "amapa": "AP", "amazonas": "AM", "bahia": "BA", "ceara": "CE", "distrito federal": "DF", "espirito santo": "ES",
		"goias": "GO", "maranhao": "MA", "mato grosso": "MT", "mato grosso do sul": "MS", "minas gerais": "MG", "para": "PA", "paraiba": "PB", "parana": "PR",
		"pernambuco": "PE", "piaui": "PI", "rio de janeiro": "RJ", "rio grande do norte": "RN", "rio grande do sul": "RS", "rondonia": "RO", "roraima": "RR",
		"santa catarina": "SC", "sao paulo": "SP", "sergipe": "SE", "tocantins": "TO",
	}
	entradas := append(slices.Clone(UFs), "EX", "", "ba", "sp", "XX")
	for _, uf := range entradas {
		_, nfe := antigaNFe[uf]
		if UFValida(uf) != nfe {
			t.Errorf("UFValida(%q) difere da lista ufsNFe", uf)
		}
		// notas.UFValida aceitava EX; os chamadores o tratavam à parte (agora fora da lista).
		if (UFValida(uf) || uf == "EX") != slices.Contains(antigaValidas, uf) {
			t.Errorf("UFValida(%q) difere de ufsValidas", uf)
		}
		if (CodigoUF(uf) != "") != nfe || CodigoUF(uf) != codigosIBGE[uf] {
			t.Errorf("CodigoUF(%q) difere de codigosUF", uf)
		}
	}
	for nome, sigla := range antigaNomes {
		if UFDeNome(nome) != sigla || UFDeNome(strings.ToUpper(nome)) != sigla {
			t.Errorf("UFDeNome(%q) difere do mapa antigo", nome)
		}
	}
}
