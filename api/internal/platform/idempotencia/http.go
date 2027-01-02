package idempotencia

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/token"
)

const metaChave = "idempotente"

// Marcar liga o Idempotency-Key numa operação (POST de criação) e o documenta no OpenAPI. É a única coisa que cada
// rota faz: o Middleware, registrado uma vez na API, cuida do resto.
func Marcar(op huma.Operation) huma.Operation {
	if op.Metadata == nil {
		op.Metadata = map[string]any{}
	}
	op.Metadata[metaChave] = true
	op.Metadata[httpapi.MetaAcessoRevogado403] = true
	op.Parameters = append(op.Parameters, &huma.Param{
		Name: Cabecalho, In: "header", Required: false,
		Description: "Chave de idempotência (até 64 caracteres). Repetir a chamada com a mesma chave e o mesmo corpo devolve a resposta original, sem criar novamente " +
			"(armazenada por 24 h). Mesma chave com corpo diferente: 422. JSON com membros repetidos no mesmo objeto: 422. Mesma chave ainda em andamento: 409.",
		Schema: &huma.Schema{Type: "string", MaxLength: num.Ptr(MaxChave)},
	})
	return op
}

// Middleware aplica a idempotência às operações marcadas com Marcar. Registre depois do middleware de autenticação
// (o principal precisa estar no contexto): api.UseMiddleware(idempotencia.Middleware(api)).
func Middleware(api huma.API) func(huma.Context, func(huma.Context)) {
	return func(ctx huma.Context, next func(huma.Context)) {
		op := ctx.Operation()
		chave := strings.TrimSpace(ctx.Header(Cabecalho))
		if op == nil || chave == "" || op.Metadata[metaChave] != true {
			next(ctx)
			return
		}
		// Chave ou corpo inválidos viram erro em Criar, depois da conferência de permissão do service
		// (403 vence 422). Só falhas de leitura e de tamanho respondem aqui.
		invalida := ValidarChave(chave)
		// O Huma aplica seu prazo depois do middleware. Limite a leitura feita aqui também.
		if op.BodyReadTimeout > 0 {
			_ = ctx.SetReadDeadline(time.Now().Add(op.BodyReadTimeout))
		}
		// O Huma só põe o limite padrão (1 MB) em rota que declara corpo. Sem isto, um corpo qualquer («null», «{}»)
		// enviado a uma ação sem corpo, como «gerar agora», seria recusado por tamanho só por levar a chave.
		limite := op.MaxBodyBytes
		if limite <= 0 {
			limite = 1 << 20
		}
		// leitura-direta: corpo da requisição (não de resposta de fora); o prazo estourado vira 408 e o tamanho 413, cada um com o seu status
		lido, err := io.ReadAll(io.LimitReader(ctx.BodyReader(), limite+1))
		if err != nil {
			status := http.StatusBadRequest
			if errors.Is(err, os.ErrDeadlineExceeded) {
				status = http.StatusRequestTimeout
			}
			_ = huma.WriteErr(api, ctx, status, "Não foi possível ler o corpo da requisição.")
			return
		}
		if int64(len(lido)) > limite {
			_ = huma.WriteErr(api, ctx, http.StatusRequestEntityTooLarge, "O corpo da requisição excede o limite.")
			return
		}
		hash, err := HashJSON(lido)
		if invalida == nil {
			invalida = err
		}
		// Rota com parâmetro no caminho (baixa de um lançamento, devolução de uma compra): o mesmo corpo em outro id é outro pedido.
		if strings.Contains(op.Path, "{") {
			hash = token.HashHex(hash + "|" + ctx.URL().Path)
		}
		req := pedido{rota: op.OperationID, chave: chave, hash: hash, invalido: invalida, daTela: ctx.Header(httpapi.CabecalhoLoja) != "", repetida: func() {
			ctx.SetHeader("Idempotent-Replayed", "true")
		}}
		next(&corpoCtx{baseCtx: huma.WithContext(ctx, context.WithValue(ctx.Context(), pedidoKey{}, req)), corpo: bytes.NewReader(lido)})
	}
}

type baseCtx = huma.Context

type corpoCtx struct {
	baseCtx
	corpo io.Reader
}

func (c *corpoCtx) BodyReader() io.Reader { return c.corpo }
