// Package httpapi monta a API HTTP (Huma): OpenAPI 3.1, autenticação, erros RFC 9457 e tipos comuns.
package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humachi"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/acessolog"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/limite"
	"nitrous/api/internal/platform/observ"
)

// Verifier valida um access token e devolve o principal.
type Verifier func(ctx context.Context, token string) (authctx.Principal, error)

// Bearer é o esquema de segurança usado nas operações autenticadas.
var Bearer = []map[string][]string{{"bearer": {}}}

// ObservadorRejeicoes recebe cada 401 de quem não se autenticou (sem token ou com token inválido). Só conta e volta: nada de banco aqui.
type ObservadorRejeicoes func(ctx context.Context, status int)

// MetaAcessoRevogado403 faz a operação devolver 403 para uma sessão válida cujo acesso foi revogado.
const MetaAcessoRevogado403 = "acesso-revogado-403"

// GuardaSessao confere, depois do login, se a sessão ainda pode operar (ex.: a loja atual continua ativa).
// Só roda nas operações que gravam (POST, PUT, PATCH, DELETE).
type GuardaSessao func(ctx context.Context) error

func New(r chi.Router, verify Verifier, guardas ...GuardaSessao) huma.API {
	return NewComVerificadores(r, verify, nil, guardas...)
}

// NewComVerificadores permite escolher a autenticação por operação sem alterar as outras rotas.
func NewComVerificadores(r chi.Router, verify Verifier, operacoes map[string]Verifier, guardas ...GuardaSessao) huma.API {
	return NewComRejeicoes(r, verify, operacoes, nil, guardas...)
}

// NewComRejeicoes é o NewComVerificadores com o observador dos 401 sem autenticação (S-09), próprio desta API.
func NewComRejeicoes(r chi.Router, verify Verifier, operacoes map[string]Verifier, observa ObservadorRejeicoes, guardas ...GuardaSessao) huma.API {
	huma.DefaultArrayNullable = false // listas nunca são null no contrato (a API devolve [] quando vazio)
	cfg := huma.DefaultConfig("Nitrous ERP API", "0.1.0")
	cfg.Info.Description = "API do Nitrous ERP. Toda rota autenticada usa `Authorization: Bearer <access_token>`. Erros seguem RFC 9457."
	cfg.Servers = []*huma.Server{{URL: "/v1"}}
	cfg.CreateHooks = nil // sem o campo "$schema" nas respostas
	cfg.Transformers = append(cfg.Transformers, ocultarSegredos, moldarCampos)
	declararRequestID(&cfg)
	cfg.OpenAPIPath = "/openapi"
	cfg.DocsPath = "/docs"
	cfg.Components.SecuritySchemes = map[string]*huma.SecurityScheme{
		"bearer": {Type: "http", Scheme: "bearer", BearerFormat: "JWT"},
	}
	api := humachi.New(r, cfg)
	api.UseMiddleware(authMiddleware(api, verify, operacoes, observa, guardas))
	api.UseMiddleware(recusaIDZerado(api))
	return api
}

// moldarCampos (PERM-17) aplica as restrições de campo da pessoa (mascarar, ocultar) ao corpo da resposta. Sem restrição não faz nada.
func moldarCampos(ctx huma.Context, _ string, v any) (any, error) {
	v = acesso.Moldar(ctx.Context(), v)
	if authctx.Atual(ctx.Context()).Suporte == nil {
		return v, nil
	}
	if _, erro := v.(*huma.ErrorModel); erro || ctx.Operation() == nil {
		return v, nil
	}
	return LimparParaSuporte(ctx.Operation().OperationID, v) // CD-17
}

// campoSecreto casa o local (body.senha, body.csc...) de campos que nunca podem voltar numa resposta de erro.
var campoSecreto = regexp.MustCompile(`(?i)(senha|password|secret|segredo|token|csc|arquivo|codigo_gerente|certificad|pfx|pem|private)`)

// Huma ecoa valores inválidos e, em falhas de desserialização ou de campo obrigatório, o corpo inteiro.
// Sanitiza também esses erros, que acontecem antes de chegar ao service: em qualquer rota, o corpo inteiro
// e os campos de segredo (senha, token, CSC, certificado) saem da resposta. As rotas fiscais de segredo
// (enviar-certificado, salvar-config-fiscal) nunca ecoam valor algum.
func ocultarSegredos(ctx huma.Context, status string, v any) (any, error) {
	e, ok := v.(*huma.ErrorModel)
	if !ok {
		return v, nil
	}
	op := ctx.Operation()
	fiscal := op != nil && (op.OperationID == "enviar-certificado" || op.OperationID == "salvar-config-fiscal" || op.OperationID == "salvar-conexao-banco-api")
	for _, d := range e.Errors {
		if d.Value == nil {
			continue
		}
		corpoInteiro := d.Location == "" || d.Location == "body"
		secreto := campoSecreto.MatchString(d.Location)
		// O erro de propriedade desconhecida pode apontar para um campo específico
		// e carregar o objeto inteiro em Value, inclusive os campos de senha vizinhos.
		_, objeto := d.Value.(map[string]any)
		_, lista := d.Value.([]any)
		if fiscal || corpoInteiro || secreto || objeto || lista {
			d.Value = nil
			if corpoInteiro || secreto {
				d.Message = "Valor inválido. Confira os dados informados."
			}
		}
	}
	return comRequestID(ctx.Context(), e), nil
}

// BearerDoCabecalho extrai o token de um cabeçalho «Authorization: Bearer <token>». O esquema não diferencia
// maiúsculas (RFC 7235 §2.1); o token vem aparado e `ok` é false se o esquema não é Bearer ou o token está vazio.
// Só lê o cabeçalho: quem chama confere o segredo (token.Igual) e escolhe a resposta de erro. Um token com espaços no
// meio («Bearer a b») é devolvido inteiro, para o verificador recusá-lo.
func BearerDoCabecalho(h string) (token string, ok bool) {
	esquema, resto, _ := strings.Cut(h, " ")
	if !strings.EqualFold(esquema, "Bearer") {
		return "", false
	}
	token = strings.TrimSpace(resto)
	return token, token != ""
}

func authMiddleware(api huma.API, verify Verifier, operacoes map[string]Verifier, observa ObservadorRejeicoes, guardas []GuardaSessao) func(huma.Context, func(huma.Context)) {
	return func(ctx huma.Context, next func(huma.Context)) {
		op := ctx.Operation()
		if op == nil || len(op.Security) == 0 {
			next(ctx)
			return
		}
		h := ctx.Header("Authorization")
		token, ok := BearerDoCabecalho(h)
		if !ok {
			if observa != nil {
				observa(ctx.Context(), http.StatusUnauthorized)
			}
			_ = huma.WriteErr(api, ctx, http.StatusUnauthorized, "Faça login para continuar.")
			return
		}
		verificar := verify
		if especifico := operacoes[op.OperationID]; especifico != nil {
			verificar = especifico
		}
		p, err := verificar(ctx.Context(), token)
		if err != nil {
			if e, ok := apperr.As(err); ok && e.Code == "contexto_negado" {
				escreverProblema(ctx, Err(ctx.Context(), err).(*huma.ErrorModel))
				return
			}
			if e, ok := apperr.As(err); ok && (e.Code == "ip_negado" || (e.Kind == apperr.KindForbidden && op.Metadata[MetaAcessoRevogado403] == true)) {
				_ = huma.WriteErr(api, ctx, http.StatusForbidden, e.Msg)
				return
			}
			// Falha do banco (ou contexto cancelado) não é sessão inválida: o cliente não deve ser deslogado.
			if apperr.EhInfra(err) {
				if ClienteDesistiu(ctx.Context(), err) {
					return // o cliente fechou a conexão: nada a responder nem a alertar
				}
				slog.ErrorContext(ctx.Context(), "falha ao verificar a sessão", "err", err)
				ctx.SetHeader("Retry-After", strconv.Itoa(limite.Segundos(RetryIndisponivel)))
				_ = huma.WriteErr(api, ctx, http.StatusServiceUnavailable, "Serviço indisponível no momento. Tente novamente em instantes.")
				return
			}
			if e, _ := apperr.As(err); observa != nil && (e == nil || e.Code != apperr.CodigoSessaoLegitima) {
				observa(ctx.Context(), http.StatusUnauthorized)
			}
			_ = huma.WriteErr(api, ctx, http.StatusUnauthorized, apperr.MsgSessaoExpirada)
			return
		}
		if p.Suporte != nil { // CD-17: acesso de suporte é só leitura, negado por padrão, e cada consulta fica registrada
			if !SuportePermite(op.Method, op.OperationID) {
				msg := MsgSuporteLeitura
				if op.Method != http.MethodGet && op.Method != http.MethodHead {
					msg = MsgSuporteEscrita
				}
				escreverProblema(ctx, Err(ctx.Context(), apperr.ForbiddenCode(CodigoSuporte, msg)).(*huma.ErrorModel))
				return
			}
			if u := ctx.URL(); consultaRecusada(u.RawQuery) {
				escreverProblema(ctx, Err(ctx.Context(), apperr.ForbiddenCode(CodigoSuporte, MsgSuporteBusca)).(*huma.ErrorModel))
				return
			}
			if err := registrarLeituraDeSuporte(ctx.Context(), p.Suporte, op.OperationID, ctx.URL().Path); err != nil {
				slog.ErrorContext(ctx.Context(), "falha ao registrar consulta do suporte", "err", err)
				_ = huma.WriteErr(api, ctx, http.StatusServiceUnavailable, "Não foi possível registrar o acesso de suporte. Tente novamente.")
				return
			}
		}
		// SESSAO-CAMPO-2: o Modo vendedor diz de quem são os dados que manda; com o token de outra pessoa nada é feito. Sem o cabeçalho
		// (ERP, telefones com a versão anterior, integrações) segue como sempre.
		if dono := ctx.Header("X-Nitrous-Dono"); dono != "" && dono != p.UserID.String() {
			_ = huma.WriteErr(api, ctx, http.StatusUnauthorized, "Esta operação é de outro usuário. Entre novamente.")
			return
		}
		if lojaMudou(ctx, op, p.LojaID) { // TROCA-LOJA-63
			return
		}
		if p.SoCampo && op.Metadata[acesso.MetaApp] != "campo" && !p.EmailNaoConfirmado {
			escreverProblema(ctx, Err(ctx.Context(), apperr.ForbiddenCode("contexto_negado", "Esta sessão permite apenas o Modo vendedor.")).(*huma.ErrorModel))
			return
		}
		if p.EmailNaoConfirmado && op.Metadata[MetaConfirmacaoEmail] != true {
			escreverProblema(ctx, Err(ctx.Context(), apperr.EmailNaoConfirmado()).(*huma.ErrorModel))
			return
		}
		if p.AparelhoRestrito && op.Method != http.MethodGet && op.Method != http.MethodHead && op.Metadata[MetaAparelhoRestrito] != true {
			escreverProblema(ctx, Err(ctx.Context(), apperr.ForbiddenCode("aparelho-restrito", MsgAparelhoRestrito)).(*huma.ErrorModel))
			return
		}
		if p.Tipo == "contador" {
			if op.Metadata[MetaContador] != true || (op.Method != http.MethodGet && op.Method != http.MethodHead && op.Metadata[MetaContadorAcao] != true) {
				_ = huma.WriteErr(api, ctx, http.StatusForbidden, "O acesso do contador permite apenas o portal da Contabilidade.")
				return
			}
		} else if op.Metadata[MetaContador] == true {
			_ = huma.WriteErr(api, ctx, http.StatusForbidden, "Esta área é do portal do contador.")
			return
		}
		if p.Tipo != "contador" {
			p.Canal = "api"
		}
		if p.Suporte != nil { // CD-17: o registro de pedidos identifica o suporte, não o administrador
			quem := p
			quem.UserID = p.Suporte.Ator
			observ.IdentificarHTTP(ctx.Context(), quem)
		} else {
			observ.IdentificarHTTP(ctx.Context(), p)
		}
		pctx := acesso.ComRota(authctx.With(ctx.Context(), p), op.OperationID)
		if p.EmergenciaID != uuid.Nil { // PERM-26: em emergência nenhuma requisição passa sem rastro (síncrono, com emergencia = true)
			if err := acessolog.RequisicaoEmergencia(pctx, op.OperationID, op.Path); err != nil {
				slog.ErrorContext(pctx, "falha ao registrar requisição de emergência", "err", err)
				_ = huma.WriteErr(api, ctx, http.StatusServiceUnavailable, "Não foi possível registrar a operação de emergência. Tente novamente.")
				return
			}
		}
		if m := op.Method; m != http.MethodGet && m != http.MethodHead && op.Metadata[MetaSemGuarda] != true {
			gctx := pctx
			if op.Metadata[MetaSemGuardaLoja] == true {
				gctx = context.WithValue(gctx, chavePulaGuardaLoja{}, true)
			}
			// as rotas do console (/plataforma/) não dependem do plano da empresa em que o dono está logado
			if op.Metadata[MetaSemGuardaPlano] == true || strings.HasPrefix(op.Path, "/plataforma/") {
				gctx = context.WithValue(gctx, chavePulaGuardaPlano{}, true)
			}
			for _, g := range guardas {
				if err := g(gctx); err != nil {
					status, msg := http.StatusInternalServerError, "Ocorreu um erro interno. Tente novamente em instantes."
					if e, ok := apperr.As(err); ok && e.Kind == apperr.KindConflict {
						status, msg = http.StatusConflict, e.Msg
						if e.Code != "" { // o tipo do problema (ex.: plano-somente-leitura) deixa a tela reconhecer o caso
							escreverProblema(ctx, &huma.ErrorModel{Status: status, Title: http.StatusText(status), Detail: msg, Type: "/problemas/" + e.Code})
							return
						}
					} else if !ok {
						slog.ErrorContext(gctx, "guarda de sessão", "err", err)
					}
					_ = huma.WriteErr(api, ctx, status, msg)
					return
				}
			}
		}
		final, ok := confirmacaoReforcada(api, huma.WithContext(ctx, pctx), op, p, pctx)
		if !ok {
			return
		}
		next(final)
	}
}

// escreverProblema responde com um Problem Details (RFC 9457) já montado.
func escreverProblema(ctx huma.Context, e *huma.ErrorModel) {
	ctx.SetHeader("Content-Type", "application/problem+json")
	ctx.SetStatus(e.Status)
	_ = json.NewEncoder(ctx.BodyWriter()).Encode(e)
}

// Err converte erros de domínio em respostas HTTP (Problem Details).
func Err(ctx context.Context, err error) error {
	if err == nil {
		return nil
	}
	if e, ok := apperr.As(err); ok {
		// ROB-40: a causa de baixo vai para o log e o Sentry, e a resposta continua a mesma (regra 11); o MCP registra pela mesma função
		observ.CausaDoErro(ctx, "http", e)
		acessolog.Recusa(ctx, e) // PERM-27: a recusa (403) entra na trilha de acesso, em segundo plano
		switch e.Kind {
		case apperr.KindInvalid:
			details := make([]error, 0, len(e.Fields))
			for f, m := range e.Fields {
				details = append(details, &huma.ErrorDetail{Location: "body." + f, Message: m})
			}
			erro := huma.Error422UnprocessableEntity(e.Msg, details...)
			if m, ok := erro.(*huma.ErrorModel); ok && e.Code != "" { // ROB-64: a tela decide pelo código da regra, não pela frase
				m.Type = "/problemas/" + e.Code
			}
			return erro
		case apperr.KindNotFound:
			return huma.Error404NotFound(e.Msg)
		case apperr.KindConflict:
			if e.Code != "" {
				return &huma.ErrorModel{Status: http.StatusConflict, Title: http.StatusText(http.StatusConflict), Detail: e.Msg, Type: "/problemas/" + e.Code}
			}
			return huma.Error409Conflict(e.Msg)
		case apperr.KindForbidden:
			if e.Code == "email-nao-confirmado" || e.Code == "duas-etapas-necessaria" || e.Code == "acesso_proprio" || e.Code == "limite_acima_do_seu" || e.Code == "campo_acima_do_seu" || e.Code == acesso.CodigoConfirmacaoHumana || e.Code == "aparelho-bloqueado" || e.Code == "limite-de-sessoes" || e.Code == "aparelho-restrito" || e.Code == CodigoSuporte || e.Code == "contexto_negado" || e.Code == "servico-nao-contratado" { // PERM-22, PERM-08, PERM-17, PERM-20, PERM-37 e SAAS-03: a tela e os clientes decidem pelo código
				return &huma.ErrorModel{Status: http.StatusForbidden, Title: http.StatusText(http.StatusForbidden), Detail: e.Msg, Type: "/problemas/" + e.Code}
			}
			return huma.Error403Forbidden(e.Msg)
		case apperr.KindUnauthorized:
			return huma.Error401Unauthorized(e.Msg)
		case apperr.KindTooManyRequests:
			erro := huma.Error429TooManyRequests(e.Msg)
			if m, ok := erro.(*huma.ErrorModel); ok && e.Code != "" { // ROB-64: o excesso de tentativas do código de gerente leva o código da regra
				m.Type = "/problemas/" + e.Code
			}
			return huma.ErrorWithHeaders(erro, http.Header{"Retry-After": {strconv.Itoa(limite.Segundos(e.Retry))}})
		case apperr.KindUnavailable:
			if e.Previsto {
				MarcarPrevisto(ctx)
			}
			return huma.ErrorWithHeaders(huma.Error503ServiceUnavailable(e.Msg), http.Header{"Retry-After": {strconv.Itoa(limite.Segundos(e.Retry))}})
		}
	}
	if ClienteDesistiu(ctx, err) {
		// o cliente fechou a conexão no meio da requisição: não é falha do servidor (sem 500 e sem alerta no Sentry)
		slog.InfoContext(ctx, "requisição cancelada pelo cliente", "err", err)
		return &huma.ErrorModel{Status: StatusClienteDesistiu, Title: "Client Closed Request", Detail: "A requisição foi cancelada antes de terminar."}
	}
	// o texto do erro do banco traz o valor da linha («Key (email)=(x@y)»): no log vai mascarado, como no Sentry (SEG-11)
	slog.ErrorContext(ctx, "erro interno", "err", observ.Mascarar(err.Error()))
	observ.FalhaHTTP(ctx, err)
	return huma.Error500InternalServerError("Ocorreu um erro interno. Tente novamente em instantes.")
}

// IndisponivelSeInfra troca a falha de infraestrutura (banco fora, conexão cortada) por apperr.Indisponivel (503 com
// Retry-After = retry), com log e alerta. Erro de domínio (401, 403, 404...) passa como está; contexto cancelado também, porque o
// cliente desistiu e Err já trata isso. Serve a quem resolve um token ou uma pessoa no banco e não pode dizer «não achei» quando o
// banco é que caiu (ROB-02, ROB-04).
func IndisponivelSeInfra(ctx context.Context, operacao string, err error, retry time.Duration) error {
	if err == nil || errors.Is(err, context.Canceled) || !apperr.EhInfra(err) {
		return err
	}
	if e, ok := apperr.As(err); ok && e.Kind == apperr.KindUnavailable {
		return err // já foi registrado e enviado ao Sentry por quem o criou; mantém o Retry-After original
	}
	slog.ErrorContext(ctx, "banco indisponível", "acao", operacao, "err", err)
	observ.Falha(ctx, operacao, err)
	return apperr.Indisponivel("Serviço indisponível no momento. Tente novamente em instantes.", retry)
}

// RetryIndisponivel é o Retry-After padrão das respostas 503 por falha de infraestrutura.
const RetryIndisponivel = 5 * time.Second

// StatusClienteDesistiu é o 499 do nginx: o cliente fechou a conexão antes da resposta.
const StatusClienteDesistiu = 499

// ClienteDesistiu diz se o erro veio do cancelamento da própria requisição (cliente desconectou),
// e não de um prazo interno ou de outra falha.
func ClienteDesistiu(ctx context.Context, err error) bool {
	return errors.Is(err, context.Canceled) && errors.Is(ctx.Err(), context.Canceled)
}

// ---- Tipos comuns de listas ----

type ListParams struct {
	Q       string `query:"q" doc:"Busca livre"`
	Page    int    `query:"page" default:"1" minimum:"1"`
	PerPage int    `query:"per_page" minimum:"1" maximum:"500"`
	Sort    string `query:"sort" doc:"Campo de ordenação"`
	Order   string `query:"order" enum:"asc,desc" default:"asc"`
}

type Page[T any] struct {
	Items   []T `json:"items"`
	Total   int `json:"total"`
	Page    int `json:"page"`
	PerPage int `json:"per_page"`
}

type PageOutput[T any] struct{ Body Page[T] }

type IDPath struct {
	ID string `path:"id" format:"uuid"`
}

// TokenLink é o token dos links públicos de pedido e DANFE (sem login). Fora do tamanho, o Huma responde 422 antes do service.
// O portal, o pacote fiscal e a cotação não põem limite aqui (decisão em portal/http.go: a resposta é o mesmo 404 para qualquer token).
type TokenLink struct {
	Token string `path:"token" minLength:"8" maxLength:"64"`
}

type Empty struct{}

// Disposicao monta o Content-Disposition ("attachment" ou "inline") com o nome do arquivo escapado: o nome ASCII entre aspas
// perde aspas, barras e controles (nada de parâmetro injetado) e o filename* (RFC 6266/5987) leva o nome real em UTF-8.
func Disposicao(tipo, nome string) string {
	nome = strings.NewReplacer("\r", "", "\n", "").Replace(nome)
	var ascii strings.Builder
	for _, r := range nome {
		if r < 0x20 || r > 0x7e || r == '"' || r == '\\' || r == '/' || r == '%' {
			ascii.WriteByte('_')
			continue
		}
		ascii.WriteRune(r)
	}
	return tipo + `; filename="` + ascii.String() + `"; filename*=UTF-8''` + strings.ReplaceAll(url.QueryEscape(nome), "+", "%20")
}

type FileOutput struct {
	ContentType        string `header:"Content-Type"`
	ContentDisposition string `header:"Content-Disposition"`
	Body               []byte
}

// MetaSemGuarda isenta a operação de todas as guardas de sessão.
const MetaSemGuarda = "sem-guarda-sessao"

// MetaSemGuardaLoja isenta a operação só da guarda da loja atual inativada (GuardaLoja); as outras guardas seguem valendo.
// É para o que não grava na loja e que a pessoa precisa fazer justamente nessa situação (SEG-10).
const MetaSemGuardaLoja = "sem-guarda-loja"

type chavePulaGuardaLoja struct{}

// GuardaLoja marca g como a guarda da loja atual: ela não roda nas operações com MetaSemGuardaLoja.
func GuardaLoja(g GuardaSessao) GuardaSessao {
	return func(ctx context.Context) error {
		if v, _ := ctx.Value(chavePulaGuardaLoja{}).(bool); v {
			return nil
		}
		return g(ctx)
	}
}

// MetaSemGuardaPlano isenta a operação só da guarda do plano (teste vencido = só leitura, EMP-04; GuardaPlano). É para o que só lê,
// exporta ou não grava dado da empresa (marcar aviso como lido, conversar com o assistente, cujas ferramentas de escrita seguem na
// guarda, consultar a SEFAZ) e para a segurança da própria conta (senha, duas etapas, trocar de empresa, revogar acesso).
const MetaSemGuardaPlano = "sem-guarda-plano"

type chavePulaGuardaPlano struct{}

// SemGuardaPlano devolve op marcada com MetaSemGuardaPlano. É para o que continua valendo com o teste vencido mesmo não sendo GET:
// a segurança da própria conta (senha, duas etapas, celular), revogar acessos, trocar de empresa e exportar ou consultar por POST.
func SemGuardaPlano(op huma.Operation) huma.Operation {
	op.Metadata = maps.Clone(op.Metadata)
	if op.Metadata == nil {
		op.Metadata = map[string]any{}
	}
	op.Metadata[MetaSemGuardaPlano] = true
	return op
}

// GuardaPlano marca g como a guarda do plano: ela não roda nas operações com MetaSemGuardaPlano nem nas do console.
func GuardaPlano(g GuardaSessao) GuardaSessao {
	return func(ctx context.Context) error {
		if v, _ := ctx.Value(chavePulaGuardaPlano{}).(bool); v {
			return nil
		}
		return g(ctx)
	}
}

const MetaConfirmacaoEmail = "permite-confirmacao-email"

// MetaAparelhoRestrito libera, para a sessão de aparelho ainda não confiável (PERM-20), uma operação que não é GET.
const MetaAparelhoRestrito = "aparelho-restrito-ok"

// MsgAparelhoRestrito é a recusa de uma mudança feita de um aparelho ainda não confiável.
const MsgAparelhoRestrito = "Este aparelho ainda não é confiável: nele é possível apenas consultar. Solicite a um administrador que o marque como confiável."

// MetaContador marca as operações do portal do contador (/contador/...). Principal do tipo "contador" só chega a elas, e elas só
// aceitam esse principal; nas demais rotas o contador recebe 403 mesmo que a permissão exista (defesa em profundidade, CT-01).
const MetaContador = "contador"

// MetaContadorAcao libera, para o contador, uma operação que não é GET (gerar arquivo, fechar período, abrir sessão da empresa).
const MetaContadorAcao = "contador-acao"

type chaveLeitura struct{}

// MarcarLeitura anota no contexto que a requisição só lê (GET ou HEAD), para quem precisa saber disso já na autenticação (SAAS-03).
func MarcarLeitura(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet || r.Method == http.MethodHead {
			r = r.WithContext(context.WithValue(r.Context(), chaveLeitura{}, true))
		}
		next.ServeHTTP(w, r)
	})
}

// EhLeitura diz se a requisição do contexto foi marcada por MarcarLeitura.
func EhLeitura(ctx context.Context) bool {
	v, _ := ctx.Value(chaveLeitura{}).(bool)
	return v
}
