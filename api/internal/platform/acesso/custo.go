package acesso

// custo-58: o que sai do serializador com etiqueta «sensivel» já vem sem o valor; aqui ficam os dois caminhos que ele não alcança —
// o documento pronto (PDF, XML) e a quantia escrita numa mensagem.

import (
	"context"
	"errors"
	"regexp"
	"time"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/apperr"
)

// ExigirCusto recusa o documento que leva preços de custo a quem tem o campo «custo» oculto.
func ExigirCusto(ctx context.Context) error {
	if !Restrito(ctx, ClasseCusto) {
		return nil
	}
	return apperr.Forbidden("Este documento mostra preços de custo, que estão ocultos para você.")
}

// SemCusto diz, das pessoas dadas, quem tem o campo «custo» oculto: para o que sai sem a pessoa logada (aviso do sino, link de
// aprovação). Sem o módulo «ativo», ninguém.
func SemCusto(ctx context.Context, q consultaUma, tenant uuid.UUID, pessoas []uuid.UUID) (map[uuid.UUID]bool, error) {
	var modos map[string]string
	if err := q.QueryRow(ctx, `SELECT coalesce((SELECT modo FROM acesso_config), '{}')`).Scan(&modos); err != nil {
		return nil, err
	}
	out := map[uuid.UUID]bool{}
	if ModoEm(modos, ModuloDaClasse(ClasseCusto)) != ModoAtivo {
		return out, nil
	}
	for _, p := range pessoas {
		regras, _, err := LerRegrasCampo(ctx, q, tenant, p, time.Now())
		if err != nil {
			return nil, err
		}
		if ResolverCampos(regras)[ClasseCusto] == CampoOcultar {
			out[p] = true
		}
	}
	return out, nil
}

var reQuantia = regexp.MustCompile(`R\$\s*-?\d[\d.]*,\d{2}`)

// TextoSemQuantias troca as quantias de um texto por «R$ —».
func TextoSemQuantias(s string) string { return reQuantia.ReplaceAllLiteralString(s, "R$ —") }

// SemQuantias tira as quantias da mensagem de erro de quem não vê o custo: «A compra é de R$ 677,62» devolveria o que a tela esconde.
func SemQuantias(ctx context.Context, err error) error {
	if err == nil || !Restrito(ctx, ClasseCusto) {
		return err
	}
	var e *apperr.Error
	if errors.As(err, &e) {
		e.Msg = TextoSemQuantias(e.Msg)
		for k, v := range e.Fields {
			e.Fields[k] = TextoSemQuantias(v)
		}
	}
	return err
}
