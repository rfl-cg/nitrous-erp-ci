// Package apperr define os erros de domínio. Os services devolvem esses erros e cada canal
// (HTTP ou MCP) traduz para o seu formato.
package apperr

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
)

type Kind int

const (
	KindInvalid Kind = iota + 1
	KindNotFound
	KindConflict
	KindForbidden
	KindUnauthorized
	KindTooManyRequests
	KindUnavailable
)

type Error struct {
	Code   string // identificador opcional da regra de domínio
	Kind   Kind
	Msg    string
	Fields map[string]string // campo -> mensagem
	Retry  time.Duration     // em KindTooManyRequests e KindUnavailable: quanto esperar para tentar de novo
	// Previsto: indisponibilidade de propósito (CD-19), ver IndisponivelPrevisto.
	Previsto bool
	// Causa é a falha por trás do erro (ROB-40): não entra no Error() nem na resposta ao usuário, só no log e no Sentry.
	Causa error
}

// CodigoSessaoLegitima marca o 401 de uma credencial que já foi válida (token vencido, sessão revogada): quem a trouxe é um
// usuário de verdade, não alguém tentando adivinhar acesso. O sensor de varredura (S-09) não conta esses.
const CodigoSessaoLegitima = "sessao_legitima"

// CodigoCupomEsgotado marca o 422 de um cupom que já gastou todos os usos (itens.ConsumirCupom). Quem reage a «o cupom esgotou?»
// (reativar uma venda cancelada) lê o código, não a frase da mensagem (ROB-54).
const CodigoCupomEsgotado = "cupom_esgotado"

// Códigos das regras de venda que o formulário reconhece pelo código, não pela frase (ROB-64): a tela decide se mostra o campo
// «Código de gerente» e a qual passo volta lendo `problem.type` (`/problemas/<código>`). Trocar a frase no Go não muda o que a tela faz.
const (
	// CodigoLimiteCredito: a venda passa do limite de crédito do cliente (ou da rede); o código de gerente libera.
	CodigoLimiteCredito = "limite-credito"
	// CodigoAbaixoCusto: o preço de um item está abaixo do custo e a empresa bloqueia; o código de gerente libera.
	CodigoAbaixoCusto = "abaixo-custo"
	// CodigoGerenteExigido: a regra pede o código de gerente (desconto acima da alçada, regra do vendedor, cliente bloqueado) ou
	// o código informado não vale.
	CodigoGerenteExigido = "codigo-gerente-exigido"
	// CodigoCobrancaNaMaquininha: baixa manual de conta que a maquininha está cobrando; a tela confirma e repete (MP-04).
	CodigoCobrancaNaMaquininha = "cobranca-na-maquininha"
	// CodigoPagamentoLinkSemBaixa: a conta está presa por dinheiro de link sem baixa; o aviso leva à lista de pendentes.
	CodigoPagamentoLinkSemBaixa = "pagamento-link-sem-baixa"
	// CodigoBoletoPixEmAberto: maquininha ou link para conta com boleto ou Pix do banco em aberto; só uma pessoa confirma.
	CodigoBoletoPixEmAberto = "boleto-pix-em-aberto"
	// CodigoLinkPagamentoAtivo: o inverso, boleto ou Pix do banco para conta com link de pagamento ativo; só uma pessoa confirma.
	CodigoLinkPagamentoAtivo = "link-pagamento-ativo"
)

func (e *Error) Error() string {
	if len(e.Fields) == 0 {
		return e.Msg
	}
	return fmt.Sprintf("%s: %v", e.Msg, e.Fields)
}

// Unwrap expõe a causa a errors.Is e errors.As.
func (e *Error) Unwrap() error { return e.Causa }

func Invalid(fields map[string]string) error {
	return &Error{Kind: KindInvalid, Msg: "Alguns campos precisam de correção.", Fields: fields}
}
func InvalidMsg(msg string) error { return &Error{Kind: KindInvalid, Msg: msg} }

// InvalidCausa é o InvalidMsg que guarda a causa (ROB-40): o usuário vê só msg, e o canal HTTP registra a causa e avisa o Sentry.
// Serve à entrada que o servidor não conseguiu ler (arquivo temporário do multipart, por exemplo), que não é culpa do usuário mas
// continua sendo respondida como entrada inválida.
func InvalidCausa(msg string, causa error) error {
	return &Error{Kind: KindInvalid, Msg: msg, Causa: causa}
}

// InvalidCode é o Invalid com o código da regra de domínio (veja CodigoCupomEsgotado): a mensagem e os campos são os mesmos.
func InvalidCode(code string, fields map[string]string) error {
	return &Error{Code: code, Kind: KindInvalid, Msg: "Alguns campos precisam de correção.", Fields: fields}
}
func NotFound(what string) error    { return &Error{Kind: KindNotFound, Msg: what + " não encontrado."} }
func Conflict(msg string) error     { return &Error{Kind: KindConflict, Msg: msg} }
func Forbidden(msg string) error    { return &Error{Kind: KindForbidden, Msg: msg} }
func Unauthorized(msg string) error { return &Error{Kind: KindUnauthorized, Msg: msg} }

// ConflictCausa é o Conflict que guarda a causa (ROB-69): o usuário vê só msg, e o canal HTTP registra a causa (log e aviso ao Sentry).
// Serve ao conflito que nasce de uma falha de baixo (a senha SMTP que não abre, a configuração quebrada), para quem investiga ver o motivo
// sem que o texto do erro, o status ou o tipo da resposta mudem.
// msg deve ser frase fixa (sem ids nem valores): sem Code, ela vira a chave de agrupamento do aviso no Sentry.
func ConflictCausa(msg string, causa error) error {
	return &Error{Kind: KindConflict, Msg: msg, Causa: causa}
}

// ConflictCode é o Conflict com o código da regra de domínio (veja CodigoLimiteCredito): a mensagem é a mesma.
func ConflictCode(code, msg string) error { return &Error{Code: code, Kind: KindConflict, Msg: msg} }

// ForbiddenCode é o Forbidden com o código da regra de domínio (veja CodigoGerenteExigido): a mensagem é a mesma (DUP-160).
func ForbiddenCode(code, msg string) error { return &Error{Code: code, Kind: KindForbidden, Msg: msg} }

// UnauthorizedCode é o Unauthorized com o código da regra de domínio (veja CodigoSessaoLegitima): a mensagem é a mesma (DUP-160).
func UnauthorizedCode(code, msg string) error {
	return &Error{Code: code, Kind: KindUnauthorized, Msg: msg}
}

// TooManyRequests recusa por excesso de tentativas; retry diz quando liberar (vira Retry-After no HTTP).
func TooManyRequests(msg string, retry time.Duration) error {
	return &Error{Kind: KindTooManyRequests, Msg: msg, Retry: retry}
}

// TooManyRequestsCode é o TooManyRequests com o código da regra de domínio (veja CodigoGerenteExigido): a tela reconhece a recusa
// pelo código, não pela frase (DUP-160).
func TooManyRequestsCode(code, msg string, retry time.Duration) error {
	return &Error{Code: code, Kind: KindTooManyRequests, Msg: msg, Retry: retry}
}

// Indisponivel recusa por falha de infraestrutura (banco fora do ar, por exemplo): o pedido pode estar certo e o cliente
// deve tentar de novo depois de retry (vira 503 com Retry-After no HTTP). Não use para «não achou» nem «não bateu».
func Indisponivel(msg string, retry time.Duration) error {
	return &Error{Kind: KindUnavailable, Msg: msg, Retry: retry}
}

// IndisponivelPrevisto é o Indisponivel de propósito (recurso sem configuração, por exemplo): responde 503, mas não conta como
// falha do sistema na página de status (CD-19). Falha de banco ou de infraestrutura usa Indisponivel.
func IndisponivelPrevisto(msg string, retry time.Duration) error {
	return &Error{Kind: KindUnavailable, Msg: msg, Retry: retry, Previsto: true}
}

// IndisponivelCausa é o Indisponivel que guarda a causa (ROB-40): quem recebe vê só msg e os canais (HTTP e MCP) registram a causa
// no log. O aviso ao Sentry é de quem cria o erro, com observ.Falha (MCP-32). Serve à falha de infraestrutura que o service precisa
// devolver sem perder o erro de baixo (ROB-67).
func IndisponivelCausa(msg string, retry time.Duration, causa error) error {
	return &Error{Kind: KindUnavailable, Msg: msg, Retry: retry, Causa: causa}
}

// EhInfra diz se o erro é falha de infraestrutura (banco fora, conexão cortada): não é erro de domínio, ou é o
// KindUnavailable. Quem autentica usa para separar «não bateu» (401) de «não deu para conferir» (503).
func EhInfra(err error) bool {
	if err == nil {
		return false
	}
	e, ok := As(err)
	return !ok || e.Kind == KindUnavailable
}

func As(err error) (*Error, bool) {
	var e *Error
	ok := errors.As(err, &e)
	return e, ok
}

// Fields acumula erros de validação.
type Fields map[string]string

func (f Fields) Add(field, msg string) {
	if _, ok := f[field]; !ok {
		f[field] = msg
	}
}
func (f Fields) Err() error {
	if len(f) == 0 {
		return nil
	}
	return Invalid(f)
}

func EmailNaoConfirmado() error {
	return &Error{Kind: KindForbidden, Code: "email-nao-confirmado", Msg: "Confirme seu e-mail para continuar."}
}

// ehControle: C0, DEL, C1, separadores de linha e parágrafo (U+2028/2029) e formatação invisível (Cf: sobrescrita de direção, espaço de
// largura zero, BOM). ZWJ, ZWNJ, LRM e RLM ficam de fora: compõem emojis e nomes em escritas que precisam deles (árabe, hebraico, persa).
func ehControle(r rune) bool {
	if r == 0x200C || r == 0x200D || r == 0x200E || r == 0x200F {
		return false
	}
	return unicode.IsControl(r) || r == 0x2028 || r == 0x2029 || unicode.Is(unicode.Cf, r)
}

// MsgControle é a mensagem de validação de quem digita quebra de linha ou caractere de controle num campo de uma linha só.
const MsgControle = "Não use quebra de linha nem caracteres de controle."

// TemControle diz se s tem caractere de controle (CR, LF, tab e demais C0, DEL, C1). PEN01-F03: campos de uma linha só
// (nomes) não podem carregá-los, porque viram linhas soltas em e-mails de texto.
func TemControle(s string) bool {
	for _, r := range s {
		if ehControle(r) {
			return true
		}
	}
	return false
}

// TemQuebra diz se s tem caractere de controle C0, DEL ou C1 (CR, LF, tab...), sem a formatação invisível de TemControle.
// Serve a segredos guardados (senha e usuário de SMTP): não aparecem na tela, então soft hyphen, BOM ou espaço de largura
// zero podem fazer parte de uma senha que funciona; quebra de linha não (injeção no protocolo).
func TemQuebra(s string) bool {
	return strings.ContainsFunc(s, unicode.IsControl)
}

// SemControle registra erro se algum dos valores (campo, valor, campo, valor...) tiver caractere de controle.
func (f Fields) SemControle(pares ...string) {
	for i := 0; i+1 < len(pares); i += 2 {
		if TemControle(pares[i+1]) {
			f.Add(pares[i], MsgControle)
		}
	}
}

// LimpaControle troca os caracteres de controle por espaço (defesa ao montar assunto e saudação de e-mail).
func LimpaControle(s string) string {
	return strings.Map(func(r rune) rune {
		if ehControle(r) {
			return ' '
		}
		return r
	}, s)
}

const (
	MsgSemPermissao        = "Você não tem permissão para esta ação."
	MsgSessaoExpirada      = "Sua sessão expirou. Entre novamente."
	MsgVerificacaoExpirada = "A verificação expirou. Entre novamente."
)

func SemAcessoLoja() error { return Forbidden("Você não tem acesso a esta loja.") }
func SemPermissao() error  { return Forbidden(MsgSemPermissao) }
