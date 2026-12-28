package sefaz

import (
	"fmt"
	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/token"
	"strconv"
)

// cnpjNFe diz se s tem as 14 posições do CNPJ: 12 de raiz e ordem (números ou letras maiúsculas, no CNPJ
// alfanumérico) mais 2 dígitos verificadores numéricos.
func cnpjNFe(s string) bool {
	if len(s) != 14 || !br.DigitosExatos(s[12:], 2) {
		return false
	}
	for _, c := range s[:12] {
		if (c < '0' || c > '9') && (c < 'A' || c > 'Z') {
			return false
		}
	}
	return true
}

// DigitoVerificador calcula o DV da chave de acesso.
func DigitoVerificador(base string) (int, error) { return fiscal.DigitoVerificador(base) }

// ValidarChave confere o formato e o DV da chave de acesso.
func ValidarChave(k string) error { return fiscal.ValidarChave(k) }

// GerarChave devolve chave e cNF. Persista ambos e o XML antes da transmissão.
func GerarChave(n fiscal.Nota) (string, string, error) {
	if err := fiscal.ValidarContingencia(n); err != nil {
		return "", "", err
	}
	uf := br.CodigoUF(n.UF)
	if uf == "" {
		return "", "", fmt.Errorf("UF inválida")
	}
	if !cnpjNFe(n.Emitente.CNPJ) || n.Emissao.IsZero() || (n.Modelo != 55 && n.Modelo != 65) || n.Serie < 0 || n.Serie > 999 || n.Numero < 1 || n.Numero > 999999999 || (n.TipoEmissao != 1 && n.TipoEmissao != 6 && n.TipoEmissao != 7 && n.TipoEmissao != 9) {
		return "", "", fmt.Errorf("dados inválidos para a chave de acesso")
	}
	cn := n.CodigoNumerico
	if cn == "" {
		cn = token.Codigo(8, "0123456789")
	}
	if !br.DigitosExatos(cn, 8) {
		return "", "", fmt.Errorf("cNF deve conter oito dígitos")
	}
	base := fmt.Sprintf("%s%s%s%02d%03d%09d%d%s", uf, n.Emissao.Format("0601"), n.Emitente.CNPJ, n.Modelo, n.Serie, n.Numero, n.TipoEmissao, cn)
	dv, _ := DigitoVerificador(base)
	return base + strconv.Itoa(dv), cn, nil
}
