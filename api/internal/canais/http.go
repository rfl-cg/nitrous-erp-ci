package canais

import (
	"cmp"
	"context"
	"net/http"
	"net/url"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/canais/conector"
	"nitrous/api/internal/platform/httpapi"
)

type idPath struct {
	ID uuid.UUID `path:"id"`
}

type ctxCabecalhos struct{}
type ctxConsulta struct{}

// capturarConsulta guarda a consulta bruta da requisição no contexto: o retorno de alguns canais (Shopify) vem assinado e a
// assinatura cobre todos os parâmetros, inclusive os que o service não conhece.
func capturarConsulta(ctx huma.Context, next func(huma.Context)) {
	next(huma.WithValue(ctx, ctxConsulta{}, ctx.URL().RawQuery))
}

// capturarCabecalhos guarda os cabeçalhos da requisição no contexto: o conector confere a assinatura do aviso por eles.
func capturarCabecalhos(ctx huma.Context, next func(huma.Context)) {
	h := http.Header{}
	ctx.EachHeader(func(nome, valor string) { h.Add(nome, valor) })
	h.Set(conector.CabecalhoConsulta, ctx.URL().RawQuery) // sobrescreve o que o remetente tenha mandado (conector.CabecalhoConsulta)
	next(huma.WithValue(ctx, ctxCabecalhos{}, h))
}

type atividadeIn struct {
	ContaID uuid.UUID `query:"conta_id" doc:"Só a atividade desta conta"`
	Nivel   string    `query:"nivel" enum:"info,aviso,erro" doc:"Só este nível"`
	Page    int       `query:"page" default:"1" minimum:"1"`
	PerPage int       `query:"per_page" default:"25" minimum:"1" maximum:"200"`
}

type retornoIn struct {
	Canal string `path:"canal"`
	Code  string `query:"code" maxLength:"2000"`
	State string `query:"state" maxLength:"600"`
	Erro  string `query:"error" maxLength:"200"`
	// Parâmetros extras do retorno de alguns canais (Shopee devolve shop_id ou main_account_id junto do code).
	ShopID        string `query:"shop_id" maxLength:"40"`
	MainAccountID string `query:"main_account_id" maxLength:"40"`
	// Retorno da Shopify: loja, assinatura e carimbo do retorno (a assinatura cobre TODOS os parâmetros: o conector recebe a
	// consulta inteira em extras["consulta_bruta"]).
	Loja    string `query:"shop" maxLength:"120"`
	Hmac    string `query:"hmac" maxLength:"100"`
	Carimbo string `query:"timestamp" maxLength:"20"`
	// Retorno da Tray: o endereço da API e o id da loja que a Tray devolve junto do code (sem assinatura: o conector confere os dois
	// com a loja informada na conexão).
	APIAddress string `query:"api_address" maxLength:"200"`
	LojaTray   string `query:"store" maxLength:"40"`
	// A Amazon devolve o código em spapi_oauth_code (no lugar de «code») e o vendedor em selling_partner_id.
	SPAPICode        string `query:"spapi_oauth_code" maxLength:"2000"`
	SellingPartnerID string `query:"selling_partner_id" maxLength:"40"`
	Nonce            string `cookie:"nitrous_canais_nonce"`
}

type iniciarOut struct {
	Body      IniciarConexaoOut
	SetCookie http.Cookie `header:"Set-Cookie"`
}

type retornoOut struct {
	Status       int
	Location     string      `header:"Location"`
	CacheControl string      `header:"Cache-Control"`
	SetCookie    http.Cookie `header:"Set-Cookie"`
}

// Register expõe os canais de venda na API. As rotas autenticadas exigem canais.ver, canais.configurar ou
// canais.sincronizar; o retorno do OAuth e o receptor de avisos são públicos (a segurança está no state cifrado de uso único
// e na verificação do canal, respectivamente).
func (s *Service) Register(api huma.API) {
	tag := []string{"Canais de venda"}
	huma.Register(api, huma.Operation{OperationID: "listar-contas-canais", Method: http.MethodGet, Path: "/canais/contas", Summary: "Listar as contas de canais de venda conectadas",
		Description: "Estado, última sincronização e tarefas pendentes ou com falha. Não inclui credenciais. Requer canais.ver.", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body []ContaCanal }, error) {
			out, err := s.ListarContas(ctx)
			return &struct{ Body []ContaCanal }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "listar-canais-disponiveis", Method: http.MethodGet, Path: "/canais/disponiveis", Summary: "Listar os canais de venda ativados neste servidor",
		Description: "Canais que têm conector ativo (aplicativo configurado). Requer canais.ver.", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body []CanalDisponivel }, error) {
			out, err := s.CanaisDisponiveis(ctx)
			return &struct{ Body []CanalDisponivel }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "obter-conta-canal", Method: http.MethodGet, Path: "/canais/contas/{id}", Summary: "Ver uma conta de canal de venda", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *idPath) (*struct{ Body ContaCanal }, error) {
			out, err := s.ObterConta(ctx, in.ID)
			return &struct{ Body ContaCanal }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "iniciar-conexao-canal", Method: http.MethodPost, Path: "/canais/contas/iniciar", Summary: "Começar a conectar uma conta de canal de venda",
		Description: "Devolve o endereço do canal onde o vendedor autoriza o Nitrous. Só vendedor pessoa jurídica; uma conta atende uma loja. Requer canais.configurar.", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *struct{ Body IniciarConexaoIn }) (*iniciarOut, error) {
			out, err := s.IniciarConexao(ctx, in.Body)
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			return &iniciarOut{Body: out, SetCookie: httpapi.CookieNonceOAuth(NomeCookieNonce, "/v1/canais/retorno", out.Nonce, s.cfg.RetornoBase)}, nil
		})
	huma.Register(api, huma.Operation{OperationID: "retorno-oauth-canal", Method: http.MethodGet, Path: "/canais/retorno/{canal}", Summary: "Retorno da autorização do canal (público)",
		Description: "O canal devolve o navegador do vendedor aqui. O «state» cifrado e de uso único associa o retorno à conexão iniciada. Redireciona para o app com o resultado.", Tags: tag,
		DefaultStatus: http.StatusSeeOther, Errors: []int{}, Middlewares: huma.Middlewares{capturarConsulta}},
		func(ctx context.Context, in *retornoIn) (*retornoOut, error) {
			bruta, _ := ctx.Value(ctxConsulta{}).(string)
			ok, msg := s.RetornoComExtras(ctx, in.Canal, cmp.Or(in.Code, in.SPAPICode), in.State, in.Nonce, in.Erro, map[string]string{"shop_id": in.ShopID, "main_account_id": in.MainAccountID,
				"shop": in.Loja, "hmac": in.Hmac, "timestamp": in.Carimbo, "consulta_bruta": bruta, "api_address": in.APIAddress, "store": in.LojaTray,
				"selling_partner_id": in.SellingPartnerID})
			resultado := "erro"
			if ok {
				resultado = "ok"
			}
			base := strings.TrimRight(s.cfg.AppURL, "/") + "/canais"
			apagar := httpapi.ApagarCookieNonceOAuth(NomeCookieNonce, "/v1/canais/retorno", s.cfg.RetornoBase)
			return &retornoOut{Status: http.StatusSeeOther, CacheControl: "no-store", SetCookie: apagar,
				Location: base + "?" + url.Values{"conexao": {resultado}, "mensagem": {msg}}.Encode()}, nil
		})
	huma.Register(api, huma.Operation{OperationID: "desconectar-conta-canal", Method: http.MethodPost, Path: "/canais/contas/{id}/desconectar", Summary: "Desconectar uma conta de canal de venda",
		Description: "Exclui as credenciais e interrompe as tarefas da conta; pedidos e vínculos ficam como histórico. Requer canais.configurar.", Tags: tag, Security: httpapi.Bearer, DefaultStatus: http.StatusNoContent},
		func(ctx context.Context, in *idPath) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.Desconectar(ctx, in.ID))
		})
	huma.Register(api, huma.Operation{OperationID: "sincronizar-conta-canal", Method: http.MethodPost, Path: "/canais/contas/{id}/sincronizar", Summary: "Sincronizar uma conta agora",
		Description: "Enfileira a consulta de pedidos e anúncios sem esperar o intervalo. Requer canais.sincronizar.", Tags: tag, Security: httpapi.Bearer, DefaultStatus: http.StatusAccepted},
		func(ctx context.Context, in *idPath) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.SincronizarAgora(ctx, in.ID))
		})
	huma.Register(api, huma.Operation{OperationID: "atividade-canais", Method: http.MethodGet, Path: "/canais/atividade", Summary: "Atividade dos canais de venda",
		Description: "Sincronizações, falhas e reconexões, da mais nova para a mais antiga. Requer canais.ver.", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *atividadeIn) (*struct{ Body PaginaAtividadeCanal }, error) {
			out, err := s.ListarAtividade(ctx, FiltroAtividade{ContaID: in.ContaID, Nivel: in.Nivel, Page: in.Page, PerPage: in.PerPage})
			return &struct{ Body PaginaAtividadeCanal }{out}, httpapi.Err(ctx, err)
		})

	s.registrarAnuncios(api)
	s.registrarPublicar(api)
	s.registrarPedidos(api)
	s.registrarEtiquetas(api)
	s.registrarPerguntas(api)
	s.registrarRepasses(api)
	s.registrarPrivacidade(api)

	huma.Register(api, huma.Operation{OperationID: "receber-aviso-canal", Method: http.MethodPost, Path: "/canais/avisos/{canal}", Summary: "Receber avisos de um canal de venda (público)",
		Description: "Endereço de notificações cadastrado no canal. O corpo nunca é confiado: o aviso apenas informa que houve alteração e o sistema consulta o dado no canal com o token da conta. Responde 200 também para vendedor desconhecido. A Tray não assina os avisos (formulário): a prova de origem é a chave «chave» na consulta da URL cadastrada.",
		Tags:        tag, DefaultStatus: http.StatusOK, MaxBodyBytes: TamanhoMaximoAviso, SkipValidateBody: true, Errors: []int{401, 404, 413, 422, 429},
		RequestBody: &huma.RequestBody{Required: true, Content: map[string]*huma.MediaType{"application/json": {Schema: &huma.Schema{Type: "object"}},
			"application/x-www-form-urlencoded": {Schema: &huma.Schema{Type: "object"}}}}, // a Tray manda formulário
		Middlewares: huma.Middlewares{capturarCabecalhos}},
		func(ctx context.Context, in *struct {
			Canal   string `path:"canal"`
			RawBody []byte
		}) (*struct{}, error) {
			cab, _ := ctx.Value(ctxCabecalhos{}).(http.Header)
			_, err := s.ReceberAviso(ctx, in.Canal, in.RawBody, cab)
			return nil, httpapi.Err(ctx, err)
		})
}
