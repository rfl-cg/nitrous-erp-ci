package db

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
)

// Fakes de pgx.Tx: o savepoint de ComSavepoint conta o que recebeu, sem banco.
type txFalso struct {
	pgx.Tx
	sp       *spFalso
	errBegin error
}

func (t *txFalso) Begin(context.Context) (pgx.Tx, error) {
	if t.errBegin != nil {
		return nil, t.errBegin
	}
	return t.sp, nil
}

type spFalso struct {
	pgx.Tx
	commits, rollbacks     int
	errCommit, errRollback error
}

func (s *spFalso) Commit(context.Context) error   { s.commits++; return s.errCommit }
func (s *spFalso) Rollback(context.Context) error { s.rollbacks++; return s.errRollback }

func novoFalso() (*txFalso, *spFalso) {
	sp := &spFalso{}
	return &txFalso{sp: sp}, sp
}

func TestComSavepointSemErroFazCommit(t *testing.T) {
	tx, sp := novoFalso()
	var recebido pgx.Tx
	err := ComSavepoint(context.Background(), tx, func(s pgx.Tx) error { recebido = s; return nil })
	if err != nil || sp.commits != 1 || sp.rollbacks != 0 || recebido != pgx.Tx(sp) {
		t.Fatalf("err=%v commits=%d rollbacks=%d recebido=%v", err, sp.commits, sp.rollbacks, recebido)
	}
}

// O erro de fn volta como veio (mesmo valor, e reconhecível por apperr.As), e só o savepoint é desfeito.
func TestComSavepointErroDeFnDevolveOMesmoErro(t *testing.T) {
	tx, sp := novoFalso()
	quero := apperr.InvalidMsg("linha 3 inválida")
	err := ComSavepoint(context.Background(), tx, func(pgx.Tx) error { return quero })
	if err != error(quero) {
		t.Fatalf("o erro de fn deveria voltar sem embrulho: %v", err)
	}
	if ae, ok := apperr.As(err); !ok || ae != quero {
		t.Errorf("apperr.As não reconhece o erro: %v", err)
	}
	if FalhaDoSavepoint(err) {
		t.Error("erro de fn não é falha do savepoint")
	}
	if sp.commits != 0 || sp.rollbacks != 1 {
		t.Errorf("commits=%d rollbacks=%d, queria 0 e 1", sp.commits, sp.rollbacks)
	}
}

// Rollback que falha: devolve os dois erros (nada é calado), e o de fn continua reconhecível.
func TestComSavepointRollbackQueFalhaDevolveOsDois(t *testing.T) {
	tx, sp := novoFalso()
	sp.errRollback = errors.New("conexão caiu")
	deFn := apperr.InvalidMsg("linha inválida")
	err := ComSavepoint(context.Background(), tx, func(pgx.Tx) error { return deFn })
	if !errors.Is(err, sp.errRollback) || !errors.Is(err, deFn) {
		t.Fatalf("faltou um dos dois erros: %v", err)
	}
	if ae, ok := apperr.As(err); !ok || ae != deFn {
		t.Errorf("o erro de fn deveria continuar reconhecível: %v", err)
	}
	if !FalhaDoSavepoint(err) {
		t.Error("rollback que falha é falha do savepoint: o laço não pode tratar como erro da linha")
	}
	var es *ErroSavepoint
	if !errors.As(err, &es) || es.Etapa != "desfazer" {
		t.Errorf("etapa = %+v", es)
	}
}

func TestComSavepointFalhaAoAbrirNaoRodaFn(t *testing.T) {
	tx, sp := novoFalso()
	tx.errBegin = errors.New("sem conexão")
	rodou := false
	err := ComSavepoint(context.Background(), tx, func(pgx.Tx) error { rodou = true; return nil })
	if rodou || !errors.Is(err, tx.errBegin) || !FalhaDoSavepoint(err) || sp.commits+sp.rollbacks != 0 {
		t.Fatalf("rodou=%t err=%v", rodou, err)
	}
	if err.Error() != "sem conexão" {
		t.Errorf("a mensagem deve ser a do erro de baixo, veio %q", err.Error())
	}
}

func TestComSavepointFalhaAoLiberarEFalhaDoSavepoint(t *testing.T) {
	tx, sp := novoFalso()
	sp.errCommit = errors.New("release falhou")
	err := ComSavepoint(context.Background(), tx, func(pgx.Tx) error { return nil })
	if !errors.Is(err, sp.errCommit) || !FalhaDoSavepoint(err) || sp.rollbacks != 0 {
		t.Fatalf("err=%v rollbacks=%d", err, sp.rollbacks)
	}
}

// Pânico em fn: desfaz o savepoint e o pânico segue, com o mesmo valor (sem recover, a pilha original fica).
func TestComSavepointPanicoDesfazESegue(t *testing.T) {
	tx, sp := novoFalso()
	defer func() {
		r := recover()
		if r != "boom" {
			t.Fatalf("o pânico deveria seguir com o mesmo valor, veio %v", r)
		}
		if sp.rollbacks != 1 || sp.commits != 0 {
			t.Errorf("commits=%d rollbacks=%d, queria 0 e 1", sp.commits, sp.rollbacks)
		}
	}()
	_ = ComSavepoint(context.Background(), tx, func(pgx.Tx) error { panic("boom") })
	t.Fatal("o pânico não seguiu")
}

func TestComSavepointPanicoComRollbackQueFalhaAindaSegue(t *testing.T) {
	tx, sp := novoFalso()
	sp.errRollback = errors.New("conexão caiu")
	defer func() {
		if r := recover(); r != "boom" {
			t.Fatalf("o erro do rollback não pode esconder o pânico, veio %v", r)
		}
	}()
	_ = ComSavepoint(context.Background(), tx, func(pgx.Tx) error { panic("boom") })
}

func TestFalhaDoSavepointNaoAcusaErroComum(t *testing.T) {
	for _, err := range []error{nil, errors.New("x"), apperr.InvalidMsg("y"), errors.Join(errors.New("a"), errors.New("b"))} {
		if FalhaDoSavepoint(err) {
			t.Errorf("FalhaDoSavepoint(%v) = true", err)
		}
	}
}
