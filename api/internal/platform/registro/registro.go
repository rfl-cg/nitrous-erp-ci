// Package registro é o formato único dos registros técnicos (REG-01): os campos, o que entra neles a partir do contexto e o
// código da operação, que nasce na tela e acompanha API, banco, fila de eventos e tarefas. A lista de campos está em
// docs/ARQUITETURA.md §4. O handler do slog fica em handler.go.
package registro

import (
	"context"
	"regexp"
	"strings"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/observ"
	"nitrous/api/internal/platform/reqid"
)

// Nomes dos campos do formato único. Data e gravidade são o «time» e o «level» do slog.
const (
	Tipo           = "tipo" // http, tarefa ou sistema
	Area           = "area" // primeiro trecho da rota, rótulo da tarefa ou consumidor do evento
	Acao           = "acao" // código estável: «GET /v1/vendas/{id}»
	Empresa        = "empresa"
	Loja           = "loja"
	Usuario        = "usuario"
	Agente         = "agente" // chave de API, OAuth ou contador
	Canal          = "canal"
	Aparelho       = "aparelho" // computador, celular ou tablet; nunca o navegador inteiro
	Objeto         = "objeto"
	Resultado      = "resultado" // ok, recusado ou erro
	DuracaoMS      = "duracao_ms"
	Operacao       = "operacao"
	OperacaoOrigem = "operacao_origem"
	Versao         = "versao"
	CodigoErro     = "codigo_erro"
)

type chave struct{}

// marcas é o que só o contexto sabe: o resto sai do principal e do id da requisição.
type marcas struct{ tipo, area, origem, aparelho string }

func de(ctx context.Context) marcas { m, _ := ctx.Value(chave{}).(marcas); return m }

func com(ctx context.Context, m marcas) context.Context { return context.WithValue(ctx, chave{}, m) }

// Requisicao marca o contexto de uma requisição HTTP: tipo, aparelho (só a classe do User-Agent) e o lugar onde a
// autenticação, mais adiante, anota quem é (o registro da linha «http» é feito por fora dela).
func Requisicao(ctx context.Context, userAgent string) context.Context {
	m := de(ctx)
	m.tipo, m.aparelho = "http", ClasseAparelho(userAgent)
	return com(observ.ComIdentidade(ctx), m)
}

// Tarefa abre a operação de uma rodada de fundo (area: o rótulo da rotina).
func Tarefa(ctx context.Context, area string) context.Context {
	return com(novaOperacao(ctx), marcas{tipo: "tarefa", area: area})
}

// NovaOperacao abre outra operação dentro da atual (ex.: uma empresa dentro da rodada), que vira a operação de origem.
func NovaOperacao(ctx context.Context) context.Context {
	m := de(ctx)
	m.origem = IDOperacao(ctx)
	return com(novaOperacao(ctx), m)
}

// Entrega abre a operação de um consumidor de evento; origem é o código de quem publicou o evento.
func Entrega(ctx context.Context, consumidor, origem string) context.Context {
	return com(novaOperacao(ctx), marcas{tipo: "tarefa", area: consumidor, origem: origem})
}

func novaOperacao(ctx context.Context) context.Context { return reqid.Com(ctx, uuid.NewString()) }

// IDOperacao é o código da operação do contexto ("" fora de requisição e de tarefa), pronto para ser gravado: o id que o
// navegador manda é texto de fora, então passa pela mesma máscara dos demais textos.
func IDOperacao(ctx context.Context) string { return texto(reqid.De(ctx)) }

// Origem é o código da operação que provocou a atual ("" se não houve).
func Origem(ctx context.Context) string { return de(ctx).origem }

var (
	reTablet     = regexp.MustCompile(`ipad|tablet|kindle|silk`)
	reCelular    = regexp.MustCompile(`mobi|android|iphone|ipod`)
	reComputador = regexp.MustCompile(`windows nt|macintosh|x11|cros`)
)

// ClasseAparelho reduz o User-Agent a computador, celular ou tablet ("" quando não é um navegador conhecido). É a única
// classificação: a abertura da proposta (vendas) usa a mesma.
func ClasseAparelho(userAgent string) string {
	ua := strings.ToLower(userAgent)
	switch {
	case reTablet.MatchString(ua), strings.Contains(ua, "android") && !strings.Contains(ua, "mobile"):
		return "tablet"
	case reCelular.MatchString(ua):
		return "celular"
	case reComputador.MatchString(ua):
		return "computador"
	}
	return ""
}
