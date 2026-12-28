package app_test

import "nitrous/api/internal/financeiro"

func financeiroConfigSemCofre() financeiro.ConfigBancosAPI {
	return financeiro.ConfigBancosAPI{Simulado: true}
}
