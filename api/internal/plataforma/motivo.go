package plataforma

import (
	"unicode/utf8"

	"nitrous/api/internal/platform/apperr"
)

// motivoMinimo e msgMotivo são a regra do motivo das ações do painel da plataforma (DUP-204): toda ação sensível do dono do
// Nitrous grava na auditoria por que foi feita, com pelo menos 10 caracteres depois de aparar os espaços das pontas.
const (
	motivoMinimo = 10
	msgMotivo    = "Informe o motivo, com pelo menos 10 caracteres."
)

// exigirMotivo apara o motivo e, se tiver menos de motivoMinimo caracteres (letras acentuadas contam como 1), acrescenta msgMotivo
// ao campo "motivo" de f. Devolve o motivo aparado, que é o que o chamador grava na auditoria.
func exigirMotivo(f apperr.Fields, motivo string) string {
	motivo = trim(motivo)
	if utf8.RuneCountInString(motivo) < motivoMinimo {
		f.Add("motivo", msgMotivo)
	}
	return motivo
}

// motivoObrigatorio é o exigirMotivo de quem não tem outros campos a validar: devolve o motivo aparado ou o erro 422 do campo.
func motivoObrigatorio(motivo string) (string, error) {
	f := apperr.Fields{}
	motivo = exigirMotivo(f, motivo)
	return motivo, f.Err()
}
