package vendas

import (
	"context"
	"testing"

	"nitrous/api/internal/platform/apperr"
)

// ROB-64: a gravação devolve o código da regra que pediu o código de gerente; abaixo do custo prevalece e, sem anotação, o erro
// é o de sempre (sem código).
func TestExigenciaGerenteCodigoDoErro(t *testing.T) {
	campos := func() apperr.Fields { return apperr.Fields{"desconto": "Desconto de 20% acima do seu limite."} }
	erro := func(anotar ...string) *apperr.Error {
		ctx, x := comExigencia(context.Background())
		for _, c := range anotar {
			anotarExigencia(ctx, c)
		}
		e, ok := apperr.As(x.erro(campos()))
		if !ok {
			t.Fatal("esperava um apperr.Error")
		}
		return e
	}
	if e := erro(); e.Code != "" || e.Kind != apperr.KindInvalid || e.Fields["desconto"] == "" {
		t.Fatalf("sem anotação: %+v", e)
	}
	if e := erro(apperr.CodigoGerenteExigido); e.Code != "codigo-gerente-exigido" || e.Msg != "Alguns campos precisam de correção." {
		t.Fatalf("exigência: %+v", e)
	}
	if e := erro(apperr.CodigoAbaixoCusto, apperr.CodigoGerenteExigido); e.Code != "abaixo-custo" {
		t.Fatalf("abaixo do custo prevalece: %+v", e)
	}
	if e := erro(apperr.CodigoGerenteExigido, apperr.CodigoAbaixoCusto); e.Code != "abaixo-custo" {
		t.Fatalf("abaixo do custo prevalece também quando vem depois: %+v", e)
	}
	ctx, x := comExigencia(context.Background())
	anotarExigencia(ctx, apperr.CodigoAbaixoCusto)
	if err := x.erro(apperr.Fields{}); err != nil { // sem campos com erro, nada a devolver
		t.Fatalf("sem campos: %v", err)
	}
	anotarExigencia(context.Background(), apperr.CodigoAbaixoCusto) // fora da gravação: sem efeito, sem pânico
}
