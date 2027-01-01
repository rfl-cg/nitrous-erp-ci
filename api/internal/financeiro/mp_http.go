package financeiro

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/httpapi"
)

type avisoMPIn struct {
	Tenant     string `path:"tenant" format:"uuid"`
	Conexao    string `path:"conexao" format:"uuid"`
	Token      string `path:"token" maxLength:"100"`
	Assinatura string `header:"x-signature" maxLength:"300"`
	RequestID  string `header:"x-request-id" maxLength:"200"`
	DataID     string `query:"data.id" maxLength:"100"`
	ID         string `query:"id" maxLength:"100" doc:"Formato antigo (IPN): id do recurso"`
	Tipo       string `query:"type" maxLength:"60"`
	Topic      string `query:"topic" maxLength:"60" doc:"Formato antigo (IPN): tópico"`
	Body       json.RawMessage
}

// registrarMP publica as rotas do Mercado Pago (MP-01): link de pagamento nas contas a receber, repasses e o aviso público.
func (s *Service) registrarMP(api huma.API) {
	reg := func(id, method, path, summary string, status int) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: path, Summary: summary, Tags: []string{"Financeiro: Mercado Pago"}, Security: httpapi.Bearer, DefaultStatus: status}
	}
	huma.Register(api, reg("estado-mercado-pago", http.MethodGet, "/financeiro/mercado-pago", "Estado da conexão com o Mercado Pago e da conta dos repasses", 0),
		func(ctx context.Context, _ *httpapi.Empty) (*httpapi.Corpo[MPEstado], error) {
			r, err := s.EstadoMP(ctx)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("salvar-config-mercado-pago", http.MethodPut, "/financeiro/mercado-pago/config", "Escolher a conta bancária dos repasses do Mercado Pago", 0),
		func(ctx context.Context, in *httpapi.Corpo[MPConfigInput]) (*httpapi.Corpo[MPEstado], error) {
			r, err := s.SalvarConfigMP(ctx, in.Body)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("sincronizar-repasses-mercado-pago", http.MethodPost, "/financeiro/mercado-pago/repasses", "Importar o relatório de liberações do Mercado Pago para a conciliação", 0),
		func(ctx context.Context, in *httpapi.Corpo[MPRepassesInput]) (*httpapi.Corpo[MPRepasses], error) {
			r, err := s.SincronizarRepassesMP(ctx, in.Body)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("criar-link-mercado-pago", http.MethodPost, "/financeiro/mercado-pago/links", "Criar um link de pagamento (Pix e cartão, página do Mercado Pago) para o saldo de uma conta a receber", 201),
		func(ctx context.Context, in *httpapi.Corpo[MPLinkInput]) (*httpapi.Corpo[MPLink], error) {
			r, err := s.CriarLinkMP(ctx, in.Body)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("listar-links-mercado-pago-venda", http.MethodGet, "/vendas/{id}/mercado-pago", "Parcelas da venda com o link de pagamento do Mercado Pago de cada uma", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[MPVenda], error) {
			r, err := s.LinksMPDaVenda(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("criar-link-mercado-pago-venda", http.MethodPost, "/vendas/{id}/mercado-pago/links", "Criar o link de pagamento da parcela em aberto da venda (ou devolver o ativo)", 201),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body MPLinkVendaInput
		}) (*httpapi.Corpo[MPLink], error) {
			r, err := s.CriarLinkMPDaVenda(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("listar-links-mercado-pago", http.MethodGet, "/financeiro/lancamentos/{id}/mercado-pago", "Links de pagamento do Mercado Pago de uma conta a receber", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[[]MPLink], error) {
			r, err := s.ListarLinksMP(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("obter-link-mercado-pago", http.MethodGet, "/financeiro/mercado-pago/links/{id}", "Ver um link de pagamento do Mercado Pago", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[MPLink], error) {
			r, err := s.ObterLinkMP(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("consultar-link-mercado-pago", http.MethodPost, "/financeiro/mercado-pago/links/{id}/consultar", "Consultar o pagamento no Mercado Pago (baixa o recebimento se foi pago e o valor confere)", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[MPLink], error) {
			r, err := s.ConsultarLinkMP(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("cancelar-link-mercado-pago", http.MethodPost, "/financeiro/mercado-pago/links/{id}/cancelar", "Cancelar um link de pagamento ativo", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[MPLink], error) {
			r, err := s.CancelarLinkMP(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("enviar-link-mercado-pago", http.MethodPost, "/financeiro/mercado-pago/links/{id}/enviar-email", "Enviar o link de pagamento ao cliente por e-mail (modelo «Link de pagamento»)", 0),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body EnvioDocumentoInput
		}) (*httpapi.Corpo[EnvioDocumento], error) {
			r, err := s.EnviarLinkMP(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("listar-links-mercado-pago-pendentes", http.MethodGet, "/financeiro/mercado-pago/links/pendentes", "Links de pagamento com dinheiro recebido e sem baixa", 0),
		func(ctx context.Context, in *struct {
			Page    int `query:"page" default:"1" minimum:"1"`
			PerPage int `query:"per_page" default:"30" minimum:"1" maximum:"500"`
		}) (*httpapi.Corpo[httpapi.Page[MPLinkPendente]], error) {
			r, err := s.PendenciasLinkMP(ctx, in.Page, in.PerPage)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("resolver-pagamento-link-mercado-pago", http.MethodPost, "/financeiro/mercado-pago/links/{id}/resolver", "Marcar como resolvido o valor de um link que não gerará baixa", 0),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body MPResolverInput
		}) (*httpapi.Corpo[MPLink], error) {
			r, err := s.ResolverPagamentoLinkMP(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("configurar-point-mercado-pago", http.MethodPut, "/financeiro/mercado-pago/point/config", "Ativar ou desativar a maquininha Point", 0),
		func(ctx context.Context, in *httpapi.Corpo[MPPointConfigInput]) (*httpapi.Corpo[MPEstado], error) {
			r, err := s.ConfigurarPointMP(ctx, in.Body)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("listar-terminais-point", http.MethodGet, "/financeiro/mercado-pago/point/terminais", "Listar as maquininhas Point da conta", 0),
		func(ctx context.Context, _ *httpapi.Empty) (*httpapi.Corpo[[]MPPointTerminal], error) {
			r, err := s.TerminaisPointMP(ctx)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("integrar-terminal-point", http.MethodPost, "/financeiro/mercado-pago/point/terminais/integrar", "Configurar uma maquininha no modo integrado (PDV)", 0),
		func(ctx context.Context, in *httpapi.Corpo[MPPointModoInput]) (*httpapi.Corpo[[]MPPointTerminal], error) {
			r, err := s.IntegrarTerminalPointMP(ctx, in.Body)
			return httpapi.Ok(ctx, r, err)
		})
	ligarLoja := reg("ligar-terminal-point-loja", http.MethodPut, "/financeiro/mercado-pago/point/terminais/loja", "Vincular uma maquininha Point a uma loja (ou desvincular)", 0)
	ligarLoja.Metadata = acesso.Declarar(ligarLoja.Metadata, permMPConfigurar)
	huma.Register(api, ligarLoja,
		func(ctx context.Context, in *httpapi.Corpo[MPPointLojaInput]) (*httpapi.Corpo[[]MPPointTerminal], error) {
			r, err := s.LigarTerminalPointMP(ctx, in.Body)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("listar-cobrancas-point-pendentes", http.MethodGet, "/financeiro/mercado-pago/point/pendentes", "Cobranças na maquininha que aguardam ação", 0),
		func(ctx context.Context, _ *httpapi.Empty) (*httpapi.Corpo[[]MPPointPendente], error) {
			r, err := s.PendenciasPointMP(ctx)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("obter-point-do-lancamento", http.MethodGet, "/financeiro/lancamentos/{id}/mercado-pago/point", "Cobranças na maquininha de uma conta a receber", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[MPPointLancamento], error) {
			r, err := s.PointDoLancamento(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("cobrar-na-point", http.MethodPost, "/financeiro/mercado-pago/point/cobrancas", "Enviar o saldo de uma conta a receber para a maquininha (só por uma pessoa)", 201),
		func(ctx context.Context, in *httpapi.Corpo[MPPointCobrarInput]) (*httpapi.Corpo[MPPointCobranca], error) {
			r, err := s.CobrarNaPoint(ctx, in.Body)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("consultar-cobranca-point", http.MethodPost, "/financeiro/mercado-pago/point/cobrancas/{id}/consultar", "Consultar a cobrança da maquininha no Mercado Pago", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[MPPointCobranca], error) {
			r, err := s.ConsultarCobrancaPoint(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("cancelar-cobranca-point", http.MethodPost, "/financeiro/mercado-pago/point/cobrancas/{id}/cancelar", "Cancelar a cobrança na maquininha", 0),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Conferi bool `query:"conferi" doc:"Para uma cobrança em conferência: a pessoa confirma que conferiu na maquininha ou no aplicativo do Mercado Pago"`
		}) (*httpapi.Corpo[MPPointCobranca], error) {
			r, err := s.CancelarCobrancaPoint(ctx, uuid.MustParse(in.ID), in.Conferi)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, huma.Operation{OperationID: "aviso-point-mercado-pago", Method: http.MethodPost, Path: "/publico/integracoes/mp-point",
		Summary: "Receber o aviso de ordem da maquininha Point", Tags: []string{"Financeiro: Mercado Pago"}, DefaultStatus: http.StatusOK, MaxBodyBytes: tamanhoMaxAviso, SkipValidateBody: true, Errors: []int{401, 404, 413, 422, 500, 503}},
		func(ctx context.Context, in *struct {
			Assinatura string `header:"x-signature" maxLength:"300"`
			RequestID  string `header:"x-request-id" maxLength:"200"`
			DataID     string `query:"data.id" maxLength:"100"`
			Tipo       string `query:"type" maxLength:"60"`
			Body       json.RawMessage
		}) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.ReceberAvisoPoint(ctx, MPAviso{Assinatura: in.Assinatura, RequestID: in.RequestID, DataID: in.DataID, Tipo: in.Tipo, Corpo: in.Body}))
		})
	// Público: o Mercado Pago chama com o segredo no endereço e o x-signature. O service confere os dois, consulta o pagamento no
	// Mercado Pago e só então baixa. Responde 200 também para tópicos que não usamos.
	huma.Register(api, huma.Operation{OperationID: "aviso-mercado-pago", Method: http.MethodPost, Path: "/publico/integracoes/mp/{tenant}/{conexao}/{token}",
		Summary: "Receber o aviso de pagamento do Mercado Pago", Tags: []string{"Financeiro: Mercado Pago"}, DefaultStatus: http.StatusOK, MaxBodyBytes: tamanhoMaxAviso, SkipValidateBody: true, Errors: []int{401, 404, 413, 422, 500}},
		func(ctx context.Context, in *avisoMPIn) (*struct{}, error) {
			dataID, tipo := in.DataID, in.Tipo
			if dataID == "" {
				dataID = in.ID
			}
			if tipo == "" {
				tipo = in.Topic
			}
			return nil, httpapi.Err(ctx, s.ReceberAvisoMP(ctx, uuid.MustParse(in.Tenant), uuid.MustParse(in.Conexao), in.Token,
				MPAviso{Assinatura: in.Assinatura, RequestID: in.RequestID, DataID: dataID, Tipo: tipo, Corpo: in.Body}))
		})
}
