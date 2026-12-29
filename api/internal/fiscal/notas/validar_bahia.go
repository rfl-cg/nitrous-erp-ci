package notas

import (
	"strings"

	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/num"
)

// RICMS-BA, arts. 107-A, parágrafo único, e 107-D, § 2º, I e II. A identificação é opcional abaixo de R$ 500,00 (inciso III: só se o consumidor pedir).
func avisosNFCeBA(n NotaFiscal, uf string) []string {
	if n.Modelo != NFCe || uf != "BA" {
		return nil
	}
	var avisos []string
	dest := n.Destinatario
	if dest != nil && dest.OrgaoPublico {
		avisos = append(avisos, "Na Bahia, use NF-e para destinatário da administração pública (RICMS-BA, art. 107-A, parágrafo único).")
	}
	semDocumento := dest == nil || (!br.ValidCPF(dest.Documento) && !br.ValidCNPJ(dest.Documento))
	if limite := regrasDaUF(uf).NFCeDocumentoAPartirDe; limite != "" && semDocumento && num.DecOuZero(n.Totais.Total).GreaterThanOrEqual(num.DecOuZero(limite)) {
		avisos = append(avisos, "Na Bahia, informe o CPF ou CNPJ do destinatário na NFC-e de R$ 500,00 ou mais (RICMS-BA, art. 107-D, § 2º, II).")
	}
	semEndereco := dest == nil || strings.TrimSpace(dest.Logradouro) == "" || strings.TrimSpace(dest.Numero) == "" || (len(br.Digits(dest.CEP)) != 8 && strings.TrimSpace(dest.Cidade) == "")
	if n.Presenca == 4 && (semDocumento || semEndereco) && regrasDaUF(uf).NFCeDocumentoAPartirDe != "" {
		avisos = append(avisos, "Na Bahia, informe o CPF ou CNPJ e o endereço do destinatário na NFC-e com entrega em domicílio (RICMS-BA, art. 107-D, § 2º, I).")
	}
	if n.TipoOperacao != 1 {
		return avisos
	}
	for _, item := range n.Itens {
		if len(item.NCM) != 8 {
			continue
		}
		posicao := item.NCM[:4]
		reboque := item.NCM[:6] >= "871610" && item.NCM[:6] <= "871640"
		if (posicao >= "8701" && posicao <= "8705") || posicao == "8711" || reboque {
			return append(avisos, "Na Bahia, use NF-e para saída de veículo (RICMS-BA, art. 107-A, parágrafo único).")
		}
	}
	return avisos
}
