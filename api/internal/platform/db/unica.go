package db

import (
	"errors"
	"slices"

	"github.com/jackc/pgx/v5/pgconn"

	"nitrous/api/internal/platform/apperr"
)

// codigoViolacaoUnica é o SQLSTATE do Postgres para violação de unicidade. É o único lugar do código que o escreve:
// o teste de arquitetura reprova o literal fora deste pacote.
const codigoViolacaoUnica = "23505"

// ViolouUnica diz se err (mesmo embrulhado com %w) é uma violação de unicidade do Postgres. Sem restricao, vale
// qualquer índice ou constraint única; com restricao, só se o nome bater com uma delas.
func ViolouUnica(err error, restricao ...string) bool {
	if !Violou(err, codigoViolacaoUnica) {
		return false
	}
	if len(restricao) == 0 {
		return true
	}
	var pg *pgconn.PgError
	errors.As(err, &pg)
	for _, r := range restricao {
		if pg.ConstraintName == r {
			return true
		}
	}
	return false
}

// UnicaEmCampo troca a violação de unicidade (ViolouUnica(err, restricao...)) por um erro de validação do campo,
// com a mensagem msg. Sem restricao vale qualquer índice único; com restricao, só os de nome igual. Qualquer outro
// erro (inclusive nil e outra restrição) volta como veio. Quando a tela não tem um campo para marcar, o irmão que
// devolve conflito 409 é UnicaEmConflito.
func UnicaEmCampo(err error, campo, msg string, restricao ...string) error {
	if ViolouUnica(err, restricao...) {
		return apperr.Invalid(map[string]string{campo: msg})
	}
	return err
}

// UnicaEmConflito é o irmão de UnicaEmCampo para a tela que não tem um campo para marcar: troca a violação de
// unicidade (ViolouUnica(err, restricao...)) por um conflito 409 (apperr.Conflict) com a mensagem msg. Sem restricao
// vale qualquer índice único; com restricao, só os de nome igual. Qualquer outro erro (inclusive nil e outra
// restrição) volta como veio.
func UnicaEmConflito(err error, msg string, restricao ...string) error {
	if ViolouUnica(err, restricao...) {
		return apperr.Conflict(msg)
	}
	return err
}

// ConflitoEmCampo troca o conflito (apperr.KindConflict) e a violação de unicidade por um erro de validação do campo,
// com a mensagem msg. Qualquer outro erro volta como veio. Os códigos de conflito em exceto seguem como conflito
// (ex.: período fechado, versão desatualizada: têm resposta 409 própria).
func ConflitoEmCampo(err error, campo, msg string, exceto ...string) error {
	if e, ok := apperr.As(err); ok && e.Kind == apperr.KindConflict && !slices.Contains(exceto, e.Code) {
		return apperr.Invalid(map[string]string{campo: msg})
	}
	return UnicaEmCampo(err, campo, msg)
}
