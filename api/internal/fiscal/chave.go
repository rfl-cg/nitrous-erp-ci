package fiscal

import (
	"fmt"

	"nitrous/api/internal/platform/br"
)

// chaveBase diz se s tem a forma dos primeiros n caracteres da chave: números, menos o CNPJ do emitente
// (posições 7 a 20), que pode ter letras.
func chaveBase(s string, n int) bool {
	if len(s) < 20 || len(s) > n || !br.DigitosExatos(s[:6], 6) || !br.DigitosExatos(s[20:], len(s)-20) {
		return false
	}
	for _, c := range s[6:20] {
		if (c < '0' || c > '9') && (c < 'A' || c > 'Z') {
			return false
		}
	}
	return true
}

// DigitoVerificador calcula o módulo 11 sobre os primeiros 43 caracteres. Cada caractere vale o código ASCII
// menos 48 (o CNPJ alfanumérico entra com as letras, A = 17), com os mesmos pesos da chave numérica.
func DigitoVerificador(base string) (int, error) {
	if len(base) != 43 || !chaveBase(base, 43) {
		return 0, fmt.Errorf("chave deve conter 43 caracteres antes do DV")
	}
	soma, peso := 0, 2
	for i := 42; i >= 0; i-- {
		soma += int(base[i]-'0') * peso
		peso++
		if peso == 10 {
			peso = 2
		}
	}
	dv := 11 - soma%11
	if dv >= 10 {
		dv = 0
	}
	return dv, nil
}
func ValidarChave(k string) error {
	if len(k) != 44 || !chaveBase(k, 44) {
		return fmt.Errorf("chave de acesso deve conter 44 caracteres (números, e letras só no CNPJ do emitente)")
	}
	dv, _ := DigitoVerificador(k[:43])
	if int(k[43]-'0') != dv {
		return fmt.Errorf("dígito verificador da chave inválido")
	}
	return nil
}
