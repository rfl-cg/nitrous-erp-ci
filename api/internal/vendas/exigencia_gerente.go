package vendas

import (
	"context"

	"nitrous/api/internal/platform/apperr"
)

// ROB-64: o formulário da venda decide mostrar o campo «Código de gerente» (e a que passo voltar) pelo `code` do erro, não pela
// frase. As regras que põem os erros por campo em `f` (desconto, regras do vendedor, abaixo do custo) anotam aqui o código da
// exigência; a gravação do pedido o devolve no mesmo erro 422 (`/problemas/<code>`), com os mesmos campos e as mesmas frases.

type chaveExigencia struct{}

// exigenciaGerente guarda o código da exigência que barrou a gravação. Abaixo do custo prevalece sobre a exigência genérica de
// código (a tela trata os dois do mesmo jeito; o código existe para quem lê a API).
type exigenciaGerente struct{ codigo string }

// comExigencia devolve o contexto que carrega a anotação da gravação em curso.
func comExigencia(ctx context.Context) (context.Context, *exigenciaGerente) {
	x := &exigenciaGerente{}
	return context.WithValue(ctx, chaveExigencia{}, x), x
}

// anotarExigencia registra que o erro por campo que está sendo montado pede (ou recusa) o código de gerente. Sem a anotação
// no contexto (quem chama fora da gravação), nada acontece.
func anotarExigencia(ctx context.Context, codigo string) {
	x, ok := ctx.Value(chaveExigencia{}).(*exigenciaGerente)
	if !ok || (x.codigo == apperr.CodigoAbaixoCusto && codigo != apperr.CodigoAbaixoCusto) {
		return
	}
	x.codigo = codigo
}

// erro é o f.Err() que leva o código da exigência anotada; sem anotação ou sem campos com erro, é o f.Err() de sempre.
func (x *exigenciaGerente) erro(f apperr.Fields) error {
	if len(f) == 0 || x.codigo == "" {
		return f.Err()
	}
	return apperr.InvalidCode(x.codigo, f)
}
