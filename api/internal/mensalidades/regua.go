package mensalidades

import "nitrous/api/internal/platform/apperr"

func (r ReguaCobranca) validar() error {
	f := apperr.Fields{}
	if r.AvisoAntesDias < 1 || r.AvisoAntesDias > 30 {
		f.Add("aviso_antes_dias", "Informe de 1 a 30 dias.")
	}
	if r.AvisoDepoisDias < 1 || r.AvisoDepoisDias > 60 {
		f.Add("aviso_depois_dias", "Informe de 1 a 60 dias.")
	}
	if r.RestringirDias < 5 || r.RestringirDias > 90 {
		f.Add("restringir_dias", "Informe de 5 a 90 dias.")
	}
	if r.RestringirDias <= r.AvisoDepoisDias {
		f.Add("restringir_dias", "O prazo para restringir o acesso deve ser maior que o do aviso de atraso.")
	}
	return f.Err()
}

// Passos da régua guardados em plataforma_faturas.avisos (cada um sai uma vez).
const (
	passoRenovacao  = "renovacao"
	passoAntes      = "antes"
	passoVencimento = "vencimento"
	passoDepois     = "depois"
)
