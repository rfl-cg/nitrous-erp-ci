package aprovacao

import (
	"context"
	"errors"
	"testing"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/num"
)

// DefinirRegra valida antes de abrir a transação, então roda sem banco: o limite negativo com desconto positivo na venda
// (o segundo ramo, que só chega com o tipo venda) dá a mesma frase do limite zero fora da venda.
func TestDefinirRegraLimiteNegativo(t *testing.T) {
	ctx := authctx.With(context.Background(), authctx.Principal{Tipo: "usuario", Perms: []string{PermConfig}})
	casos := []struct {
		nome string
		in   AlcadaRegraInput
	}{
		{"venda, limite negativo e desconto positivo", AlcadaRegraInput{Tipo: "venda", Limite: "-5", LimiteDesconto: "10"}},
		{"compra, limite zero", AlcadaRegraInput{Tipo: "compra", Limite: "0"}},
		{"pagamento, limite negativo", AlcadaRegraInput{Tipo: "pagamento", Limite: "-1"}},
	}
	for _, c := range casos {
		_, err := (&Service{}).DefinirRegra(ctx, c.in)
		var pe *apperr.Error
		if !errors.As(err, &pe) || pe.Fields["limite"] != num.MsgValorPositivo {
			t.Errorf("%s: err = %v, queria a mensagem %q em limite", c.nome, err, num.MsgValorPositivo)
		}
	}
}
