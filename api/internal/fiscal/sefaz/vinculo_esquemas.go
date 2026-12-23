package sefaz

import (
	"fmt"
	"sort"
	"strings"

	"nitrous/api/internal/platform/token"
)

// PacoteVinculoPagamento é o pacote de esquemas que o vínculo de pagamento (grupo YC e eventos 110300/110001) exige: o PL 010h v1.03
// do Portal Nacional da NF-e (NT 2026.006 v1.00 e NT 2026.005 v1.00). Os SHA-256 abaixo são os de `schemas/ORIGEM.md`; um teste
// confere as duas listas entre si.
const PacoteVinculoPagamento = "PL 010h v1.03"

// esquemasVinculoPL010h são os arquivos que carregam o YC e os eventos, com o SHA-256 dos bytes originais do pacote.
var esquemasVinculoPL010h = map[string]string{
	"nfe_v4.00.xsd":                 "adce3646c13ceb54922ec3142fc1dc45bd4fb839ac35ad583e86c733c07d27df",
	"leiauteNFe_v4.00.xsd":          "f1bedcdf38e8f6536be2f1a3fb8fb5c27a23364f62a8f7dab0ff884635a000e6",
	"tiposBasico_v4.00.xsd":         "772619c85723e598840667ca66e7298a250442df47eeb94b397d2a333ce62047",
	"DFeTiposBasicos_v1.00.xsd":     "22cc19e1bb09808ec475d0ad830303699cbf167d630e57023f7d7f1e7c2cb1cc",
	"tiposBasico_v1.03.xsd":         "88bae738184e4af32286a4825392adf7da458dc1fa763e2feca3b90708aa7fff",
	"e110300_v1.00.xsd":             "3def9bd3e19dfb3e78688afc540c049dc77f6fb11ae2603d85b6e759a7908fa6",
	"e110001_v1.00.xsd":             "3a46fcc6db6c673ae7bbf9767df5fa99d1f4e5b7fbec6bb9575ae358c95b1616",
	"envEvento_v1.00.xsd":           "e4d61ba81582b5f1f9a2a4b135d33f4c1ec1c8f9138a2343a9abfffa02bb2777",
	"xmldsig-core-schema_v1.01.xsd": "f56744a5f51c03f027de13f39f869307091781a9ef1d91b1ebe14719ce28e1ac",
}

// ConferirEsquemasVinculo confere que os XSD embutidos no binário são, byte a byte, os do PL 010h v1.03 e que o leiaute da NF-e
// declara o grupo gPgtoVinc. Devolve a lista de divergências (vazia = confere). Só lê o que está embutido: nenhuma chamada externa.
func ConferirEsquemasVinculo() []string {
	var falhas []string
	nomes := make([]string, 0, len(esquemasVinculoPL010h))
	for n := range esquemasVinculoPL010h {
		nomes = append(nomes, n)
	}
	sort.Strings(nomes)
	for _, nome := range nomes {
		b, err := esquemasEmbutidos.ReadFile("schemas/" + nome)
		if err != nil {
			falhas = append(falhas, fmt.Sprintf("%s ausente do pacote embutido", nome))
			continue
		}
		if token.HashHexDe(b) != esquemasVinculoPL010h[nome] {
			falhas = append(falhas, fmt.Sprintf("%s não confere com o %s", nome, PacoteVinculoPagamento))
		}
		if nome == "leiauteNFe_v4.00.xsd" && !strings.Contains(string(b), "gPgtoVinc") {
			falhas = append(falhas, "leiauteNFe_v4.00.xsd não declara o grupo gPgtoVinc")
		}
	}
	return falhas
}
