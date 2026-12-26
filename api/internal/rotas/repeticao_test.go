package rotas

import (
	"context"
	"errors"
	"math"
	"reflect"
	"strconv"
	"testing"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
)

// ROB-130: repetir_semanas é conferido no service, que o MCP chama sem passar pela tag, antes de abrir a transação (o Service
// daqui não tem banco: se a conferência sumir, o teste quebra ao chegar nele).
func TestCriarRotaRecusaRepeticaoForaDoTeto(t *testing.T) {
	ctx := authctx.With(context.Background(), authctx.Principal{Perms: []string{PermEditar}})
	for _, semanas := range []int{-1, maxRepetirSemanas + 1, 1 << 40, math.MaxInt} {
		_, err := (&Service{}).CriarRota(ctx, RotaVisitaInput{Data: "2026-03-10", Paradas: []ParadaInput{{ClienteID: uuid.New()}}, RepetirSemanas: semanas})
		var p *apperr.Error
		if !errors.As(err, &p) || len(p.Fields) != 1 || p.Fields["repetir_semanas"] != "Repita a rota por 0 a 12 semanas." {
			t.Errorf("%d semanas: %v", semanas, err)
		}
	}
	for _, semanas := range []int{0, 1, maxRepetirSemanas} {
		f := apperr.Fields{}
		if validarRepeticao(f, semanas); len(f) != 0 {
			t.Errorf("%d semanas deveria passar: %v", semanas, f)
		}
	}
}

func TestTagDeRepetirSemanasIgualAoTeto(t *testing.T) {
	campo, _ := reflect.TypeOf(RotaVisitaInput{}).FieldByName("RepetirSemanas")
	if got := campo.Tag.Get("maximum"); got != strconv.Itoa(maxRepetirSemanas) {
		t.Errorf("maximum:%q na tag; o teto é %d", got, maxRepetirSemanas)
	}
}
