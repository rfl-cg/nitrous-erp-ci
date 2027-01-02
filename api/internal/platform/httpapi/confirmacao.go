package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
)

// PERM-19 (permissoes-v2.md §14.2): a confirmação reforçada das ações perigosas, na porta HTTP. A ação da rota é a declarada (acesso.MetaAcao,
// ou acesso.MetaConfirmacao quando a confirmação é pedida sob outra ação);
// quem decide se ela pede prova é acesso.ConfirmarRota (modo do módulo, configuração da empresa, tipo de principal). Em compat (a empresa que
// nunca mexeu) a função sai na primeira linha, sem ler o corpo nem o banco.

// CabecalhoProva é o cabeçalho com a prova de uso único (`nsp_…`) que a tela repete depois de confirmar.
const CabecalhoProva = "X-Prova-Acesso"

// maxCorpoConfirmacao limita o corpo lido para vincular a prova aos argumentos (o limite do Huma para JSON é 1 MiB).
const maxCorpoConfirmacao = 2 << 20

// corpoContext devolve o corpo já lido (para o hash dos argumentos) ao handler que o lê depois.
type contextoBase = huma.Context

type corpoContext struct {
	contextoBase
	corpo io.Reader
}

func (c corpoContext) BodyReader() io.Reader { return c.corpo }

// problemaConfirmacao é o Problem Details (RFC 9457) do 403 «confirmacao-necessaria», com os membros de extensão que a tela usa.
type problemaConfirmacao struct {
	Type      string   `json:"type"`
	Title     string   `json:"title"`
	Status    int      `json:"status"`
	Detail    string   `json:"detail"`
	Desafio   string   `json:"desafio_id"`
	Acao      string   `json:"acao"`
	Metodos   []string `json:"metodos"`
	ValidadeS int      `json:"validade_s"`
}

// confirmacaoReforcada devolve o contexto a seguir e se a requisição pode seguir. Quando não pode, a resposta já foi escrita.
func confirmacaoReforcada(api huma.API, ctx huma.Context, op *huma.Operation, p authctx.Principal, pctx context.Context) (huma.Context, bool) {
	if len(p.AcessoModos) == 0 { // todas as empresas em compat: o caminho de toda requisição de hoje
		return ctx, true
	}
	expr, _ := op.Metadata[acesso.MetaAcao].(string)
	if c, ok := op.Metadata[acesso.MetaConfirmacao].(string); ok {
		expr = c
	}
	if expr == "" || expr == "*" {
		return ctx, true
	}
	var corpo []byte
	lido := false
	pedido := acesso.PedidoRota{Prova: strings.TrimSpace(ctx.Header(CabecalhoProva)), Leitura: op.Method == http.MethodGet || op.Method == http.MethodHead || op.Method == http.MethodOptions}
	if id, err := uuid.Parse(ctx.Param("id")); err == nil {
		pedido.RecursoID = id
	}
	pedido.ArgsHash = func() ([]byte, error) {
		lido = true
		if r := ctx.BodyReader(); r != nil {
			var err error
			if corpo, err = io.ReadAll(io.LimitReader(r, maxCorpoConfirmacao+1)); err != nil {
				return nil, err
			}
			if len(corpo) > maxCorpoConfirmacao {
				return nil, apperr.InvalidMsg("O corpo da requisição excede o tamanho permitido para esta ação.")
			}
		}
		u := ctx.URL()
		h := sha256.New()
		h.Write([]byte(op.Method + "\x00" + op.OperationID + "\x00" + u.Path + "\x00" + url.Values(u.Query()).Encode() + "\x00"))
		h.Write(corpo)
		return h.Sum(nil), nil
	}
	err := acesso.ConfirmarRota(pctx, p, expr, pedido)
	if err == nil {
		if lido {
			ctx = corpoContext{contextoBase: ctx, corpo: bytes.NewReader(corpo)}
		}
		return ctx, true
	}
	var pedir *acesso.ErroConfirmacao
	switch {
	case errors.As(err, &pedir):
		ctx.SetHeader("Content-Type", "application/problem+json")
		ctx.SetStatus(http.StatusForbidden)
		metodos := pedir.Metodos
		if metodos == nil {
			metodos = []string{}
		}
		_ = json.NewEncoder(ctx.BodyWriter()).Encode(problemaConfirmacao{Type: "/problemas/" + acesso.CodigoConfirmacaoNecessaria, Title: http.StatusText(http.StatusForbidden), Status: http.StatusForbidden,
			Detail: pedir.Msg, Desafio: pedir.Desafio.String(), Acao: string(pedir.Acao), Metodos: metodos, ValidadeS: pedir.ValidadeS})
	default:
		if e, ok := apperr.As(err); ok && e.Kind == apperr.KindForbidden {
			if m, ok := Err(pctx, err).(*huma.ErrorModel); ok {
				escreverProblema(ctx, m)
			} else {
				_ = huma.WriteErr(api, ctx, http.StatusForbidden, e.Msg)
			}
		} else if ok && e.Kind == apperr.KindInvalid {
			_ = huma.WriteErr(api, ctx, http.StatusUnprocessableEntity, e.Msg)
		} else {
			slog.ErrorContext(pctx, "confirmação reforçada", "err", err)
			_ = huma.WriteErr(api, ctx, http.StatusServiceUnavailable, "Serviço indisponível no momento. Tente novamente em instantes.")
		}
	}
	return ctx, false
}
