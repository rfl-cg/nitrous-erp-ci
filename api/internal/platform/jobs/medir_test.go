package jobs

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"
)

// REG-06A: a rodada registra início, fim, duração e falha; a rotina frequente e rápida não vira ruído.
func TestMedirRegistraInicioFimEFalha(t *testing.T) {
	var saida bytes.Buffer
	antes := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&saida, nil)))
	t.Cleanup(func() { slog.SetDefault(antes) })
	ctx := context.Background()
	roda := func(r Rotina, err error) string {
		saida.Reset()
		medir(ctx, ctx, r, func(context.Context) error { return err })
		return saida.String()
	}

	if s := roda(Rotina{Rotulo: "frequente", Intervalo: time.Second}, nil); s != "" {
		t.Errorf("rotina frequente e rápida não é registrada: %s", s)
	}
	s := roda(Rotina{Rotulo: "diária", Intervalo: 24 * time.Hour}, nil)
	for _, quer := range []string{"tarefa: fim", "acao=diária", "duracao_ms=", "resultado=ok"} {
		if !strings.Contains(s, quer) {
			t.Errorf("falta %q em %s", quer, s)
		}
	}
	s = roda(Rotina{Rotulo: "frequente", Intervalo: time.Second}, errors.New("quebrou"))
	if !strings.Contains(s, "tarefa: falha") || !strings.Contains(s, "err=quebrou") || !strings.Contains(s, "resultado=erro") || strings.Count(s, "\n") != 1 {
		t.Errorf("falha: %s", s)
	}
	if s = roda(Rotina{Rotulo: "própria", Intervalo: time.Hour, ErroJaRegistrado: true}, errors.New("quebrou")); s != "" {
		t.Errorf("erro já registrado pela rodada não se repete: %s", s)
	}
}

// A quantidade de empresas sai na própria linha do fim, no nível dela: a rotina frequente não ganha linha a mais.
func TestMedirLevaAContagemDaRodada(t *testing.T) {
	var saida bytes.Buffer
	antes := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&saida, nil)))
	t.Cleanup(func() { slog.SetDefault(antes) })
	ctx := context.Background()
	roda := func(intervalo time.Duration) string {
		saida.Reset()
		medir(ctx, ctx, Rotina{Rotulo: "empresas", Intervalo: intervalo}, func(c context.Context) error {
			somado := c.Value(chaveContagem{}).(*contagem)
			somado.empresas, somado.falhas = somado.empresas+3, somado.falhas+1
			return nil
		})
		return saida.String()
	}
	if s := roda(time.Minute); s != "" {
		t.Errorf("rotina frequente e rápida não é registrada: %s", s)
	}
	if s := roda(time.Hour); !strings.Contains(s, "quantidade=3") || !strings.Contains(s, "falhas=1") || strings.Count(s, "\n") != 1 {
		t.Errorf("contagem: %s", s)
	}
}

// CON-70F: o laço próprio (fila de mensagens) acompanha a rodada como as demais: a falha é registrada e devolvida, e o pânico
// não derruba o processo.
func TestAcompanhadaRegistraFalhaEContemPanico(t *testing.T) {
	var saida bytes.Buffer
	antes := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&saida, nil)))
	t.Cleanup(func() { slog.SetDefault(antes) })
	r := Rotina{Rotulo: "laço próprio", Intervalo: time.Hour}

	quebrou := errors.New("quebrou")
	if err := Acompanhada(context.Background(), r, func(context.Context) error { return quebrou }); !errors.Is(err, quebrou) {
		t.Fatalf("o erro volta a quem chamou: %v", err)
	}
	if s := saida.String(); !strings.Contains(s, "tarefa: falha") || !strings.Contains(s, "laço próprio") {
		t.Errorf("falha não registrada: %s", s)
	}
	saida.Reset()
	if err := Acompanhada(context.Background(), r, func(context.Context) error { panic("estourou") }); err == nil {
		t.Fatal("pânico vira erro")
	}
	if s := saida.String(); !strings.Contains(s, "tarefa: falha") {
		t.Errorf("pânico não registrado: %s", s)
	}
}
