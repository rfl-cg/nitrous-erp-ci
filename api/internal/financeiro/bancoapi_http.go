package financeiro

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/httpapi"
)

type avisoBancoIn struct {
	Banco   string `path:"banco" maxLength:"3"`
	Tenant  string `path:"tenant" format:"uuid"`
	Conexao string `path:"conexao" format:"uuid"`
	Token   string `path:"token" maxLength:"100"`
	Body    json.RawMessage
}

// registrarBancosAPI publica as rotas da integração bancária por API (F-20).
func (s *Service) registrarBancosAPI(api huma.API) {
	sec := httpapi.Bearer
	reg := func(id, method, path, summary string, status int) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: path, Summary: summary, Tags: []string{"Financeiro: Bancos por API"}, Security: sec, DefaultStatus: status}
	}
	huma.Register(api, reg("obter-conexao-banco-api", http.MethodGet, "/financeiro/contas-bancarias/{id}/api", "Ver a conexão da conta com o banco (sem nenhuma credencial)", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[BancoAPIConexao], error) {
			r, err := s.ObterConexaoBancoAPI(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("salvar-conexao-banco-api", http.MethodPut, "/financeiro/contas-bancarias/{id}/api", "Conectar a conta ao banco pela API (credenciais e certificado ficam cifrados e nunca voltam)", 0),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body BancoAPIConexaoInput
		}) (*httpapi.Corpo[BancoAPIConexao], error) {
			r, err := s.SalvarConexaoBancoAPI(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("remover-conexao-banco-api", http.MethodDelete, "/financeiro/contas-bancarias/{id}/api", "Desconectar a conta do banco e excluir as credenciais armazenadas", 204),
		func(ctx context.Context, in *httpapi.IDPath) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.RemoverConexaoBancoAPI(ctx, uuid.MustParse(in.ID)))
		})
	huma.Register(api, reg("testar-conexao-banco-api", http.MethodPost, "/financeiro/contas-bancarias/{id}/api/testar", "Testar a conexão (autentica no banco; não altera nada)", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[BancoAPIConexao], error) {
			r, err := s.TestarConexaoBancoAPI(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("registrar-webhook-banco-api", http.MethodPost, "/financeiro/contas-bancarias/{id}/api/webhook", "Registrar no banco o endereço que avisa os pagamentos", 0),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body BancoAPIWebhookInput
		}) (*httpapi.Corpo[BancoAPIConexao], error) {
			r, err := s.RegistrarWebhookBancoAPI(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("eventos-banco-api", http.MethodGet, "/financeiro/contas-bancarias/{id}/api/eventos", "Últimos avisos do banco que exigem atenção", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[[]BancoAPIEvento], error) {
			r, err := s.EventosBancoAPI(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("sincronizar-extrato-banco-api", http.MethodPost, "/financeiro/contas-bancarias/{id}/api/extrato", "Buscar o extrato no banco e importar para a conciliação", 0),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body BancoAPIExtratoInput
		}) (*httpapi.Corpo[ExtratoImportado], error) {
			r, err := s.SincronizarExtratoAPI(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("consultar-boleto-banco-api", http.MethodPost, "/financeiro/boletos/{id}/consultar-banco", "Consultar a situação do boleto no banco (baixa o pagamento, se houver)", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[BoletoResumo], error) {
			r, err := s.ConsultarBoletoAPI(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("conferir-emissao-boleto-banco-api", http.MethodPost, "/financeiro/boletos/{id}/conferir-emissao", "Informar se uma emissão sem resposta foi registrada no banco (bancos sem busca por referência)", 0),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body BancoAPIConferirInput
		}) (*httpapi.Corpo[BoletoResumo], error) {
			r, err := s.ConferirEmissaoBoletoAPI(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("pdf-boleto-banco-api", http.MethodGet, "/financeiro/boletos/{id}/pdf-banco", "Baixar o boleto em PDF direto do banco", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.FileOutput, error) {
			b, err := s.BaixarBoletoPDF(ctx, uuid.MustParse(in.ID))
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			return &httpapi.FileOutput{ContentType: "application/pdf", ContentDisposition: httpapi.Disposicao("attachment", "boleto.pdf"), Body: b}, nil
		})
	huma.Register(api, reg("emitir-pix-banco-api", http.MethodPost, "/financeiro/pix-api", "Criar uma cobrança Pix dinâmica (QR) para o saldo de uma conta a receber", 201),
		func(ctx context.Context, in *httpapi.Corpo[BancoAPIPixInput]) (*httpapi.Corpo[BancoAPIPix], error) {
			r, err := s.EmitirPixAPI(ctx, in.Body)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("listar-pix-banco-api", http.MethodGet, "/financeiro/lancamentos/{id}/pix-api", "Cobranças Pix dinâmicas de uma conta a receber", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[[]BancoAPIPix], error) {
			r, err := s.ListarPixAPI(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("consultar-pix-banco-api", http.MethodPost, "/financeiro/pix-api/{id}/consultar", "Consultar o Pix no banco (baixa o recebimento se foi pago e o valor confere)", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[BancoAPIPix], error) {
			r, err := s.ConsultarPixAPI(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, r, err)
		})

	// Público: o banco chama com o segredo no endereço. Sem sessão; o service confere o segredo, consulta o banco e só então baixa.
	aviso := func(ctx context.Context, in *avisoBancoIn) (*struct{}, error) {
		return nil, httpapi.Err(ctx, s.ReceberAvisoBancoAPI(ctx, in.Banco, uuid.MustParse(in.Tenant), uuid.MustParse(in.Conexao), in.Token, in.Body))
	}
	// O Pix do Inter (padrão do Bacen) acrescenta «/pix» ao endereço cadastrado: as duas rotas levam ao mesmo tratamento.
	for _, r := range []struct{ id, caminho string }{
		{"aviso-banco-api", "/publico/bancos/{banco}/{tenant}/{conexao}/{token}"},
		{"aviso-banco-api-pix", "/publico/bancos/{banco}/{tenant}/{conexao}/{token}/pix"},
	} {
		huma.Register(api, huma.Operation{OperationID: r.id, Method: http.MethodPost, Path: r.caminho,
			Summary: "Receber o aviso de pagamento do banco", Tags: []string{"Financeiro: Bancos por API"}, MaxBodyBytes: tamanhoMaxAviso, SkipValidateBody: true, Errors: []int{404, 413, 422, 500}}, aviso)
	}
}
