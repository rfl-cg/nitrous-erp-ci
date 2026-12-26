package numeracao

import (
	"context"
	"fmt"

	"nitrous/api/internal/platform/apperr"
)

// OperacoesNumero são as consultas de uma numeração fiscal (NF-e/NFC-e e NFS-e), escritas por quem conhece as tabelas.
// Escolher só decide a ordem: trava, confere o número informado ou avança o contador até achar um livre.
type OperacoesNumero struct {
	// Travar serializa a numeração da loja (FOR UPDATE); roda sempre primeiro, com ou sem número informado.
	Travar func() error
	// Livre diz se o número ainda pode ser usado.
	Livre func(n int64) (bool, error)
	// Elevar sobe o contador até o número informado (nunca o diminui).
	Elevar func(n int64) error
	// Avancar soma 1 ao contador e devolve o novo valor.
	Avancar func() (int64, error)
}

// tentativasNumero é o máximo de números ocupados que Escolher pula antes de desistir.
const tentativasNumero = 1000

// Escolher devolve o número informado (se estiver livre) ou o próximo livre da série, e deixa o contador no valor escolhido.
// Informado nulo ou não positivo conta como «sem número». Número repetido volta como erro de campo «numero».
func Escolher(ctx context.Context, informado *int64, serie int, op OperacoesNumero) (int64, error) {
	if err := op.Travar(); err != nil {
		return 0, err
	}
	if informado != nil && *informado > 0 {
		ok, err := op.Livre(*informado)
		if err != nil {
			return 0, err
		}
		if !ok {
			return 0, apperr.Invalid(map[string]string{"numero": fmt.Sprintf("Já existe a nota nº %d na série %d desta loja.", *informado, serie)})
		}
		return *informado, op.Elevar(*informado)
	}
	for range tentativasNumero {
		num, err := op.Avancar()
		if err != nil {
			return 0, err
		}
		ok, err := op.Livre(num)
		if err != nil {
			return 0, err
		}
		if ok {
			return num, nil
		}
	}
	return 0, apperr.InvalidMsg("Não foi possível encontrar um número livre para a nota.")
}
