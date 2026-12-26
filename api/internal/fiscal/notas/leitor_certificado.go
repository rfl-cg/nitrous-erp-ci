package notas

import (
	"context"

	"nitrous/api/internal/fiscal/sefaz"
	"nitrous/api/internal/platform/limite"
)

const leiturasA1Simultaneas = 2

// Único leitor compartilhado pelo envio e por todas as releituras, em todos os services.
var leitorCertificado = leitorA1{limite.NovoSemaforo(leiturasA1Simultaneas), sefaz.CarregarA1}

type leitorA1 struct {
	vagas       limite.Semaforo
	decodificar func([]byte, string) (*sefaz.Certificado, error)
}

func (l leitorA1) carregar(ctx context.Context, pfx []byte, senha string) (*sefaz.Certificado, error) {
	libera, err := l.vagas.Adquirir(ctx)
	if err != nil {
		return nil, err
	}
	defer libera()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return l.decodificar(pfx, senha)
}
