package plataforma

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/mensalidades"
	"nitrous/api/internal/platform/httpapi"
)

// EmpresaCaminho é o «{empresa}» das rotas da cobrança (exportado: o Huma ignora struct embutida não exportada).
type EmpresaCaminho struct {
	Empresa string `path:"empresa" format:"uuid"`
}

type assinaturaSaida struct{ Body AssinaturaDetalhe }

// registrarAssinaturas: CD-32 e CD-10. Sem ferramenta MCP, como o resto do console.
func (s *Service) registrarAssinaturas(api huma.API) {
	op := opDono
	huma.Register(api, op("plataforma-assinaturas", http.MethodGet, "/assinaturas", "CD-32: mensalidades das empresas"),
		func(ctx context.Context, in *struct {
			httpapi.ListParams
			Filtro string `query:"filtro" enum:"atraso,a_vencer," required:"false"`
		}) (*httpapi.PageOutput[MensalidadeLinha], error) {
			p, err := s.Assinaturas(ctx, in.Filtro, in.Q, in.Page, in.PerPage)
			return &httpapi.PageOutput[MensalidadeLinha]{Body: p}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("plataforma-assinatura", http.MethodGet, "/assinaturas/{empresa}", "CD-32: ficha da assinatura com as faturas"),
		func(ctx context.Context, in *EmpresaCaminho) (*assinaturaSaida, error) {
			a, err := s.Assinatura(ctx, uuid.MustParse(in.Empresa))
			return &assinaturaSaida{a}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("plataforma-receita", http.MethodGet, "/receita", "CD-10: receita recorrente, recebido, atraso, cancelamentos e previsão"),
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body ReceitaPlataforma }, error) {
			r, err := s.Receita(ctx)
			return &struct{ Body ReceitaPlataforma }{r}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("plataforma-cobranca-estado", http.MethodGet, "/cobranca/estado", "CD-32: situação do provedor de pagamento e régua"),
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body EstadoDaCobranca }, error) {
			e, err := s.EstadoCobranca(ctx)
			return &struct{ Body EstadoDaCobranca }{e}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("plataforma-cobranca-regua", http.MethodPut, "/cobranca/regua", "CD-32: dias da régua (com motivo e código do aplicativo)"),
		func(ctx context.Context, in *struct{ Body ReguaEntrada }) (*struct{ Body EstadoDaCobranca }, error) {
			e, err := s.SalvarRegua(ctx, in.Body)
			return &struct{ Body EstadoDaCobranca }{e}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("plataforma-fatura-avulsa", http.MethodPost, "/faturas", "CD-32: nova cobrança avulsa (com motivo e código do aplicativo)", http.StatusCreated),
		func(ctx context.Context, in *struct{ Body NovaCobrancaEntrada }) (*struct {
			Body mensalidades.FaturaMensalidade
		}, error) {
			f, err := s.NovaCobranca(ctx, in.Body)
			return &struct {
				Body mensalidades.FaturaMensalidade
			}{f}, httpapi.Err(ctx, err)
		})
	for _, a := range []struct{ acao, resumo string }{
		{"reenviar", "CD-32: reenviar o aviso da fatura («Cobrar agora» e segunda via)"},
		{"cancelar", "CD-32: cancelar a fatura não paga"},
	} {
		huma.Register(api, op("plataforma-fatura-"+a.acao, http.MethodPost, "/faturas/{id}/"+a.acao, a.resumo),
			func(ctx context.Context, in *struct {
				httpapi.IDPath
				Body ProvaDono
			}) (*struct {
				Body mensalidades.FaturaMensalidade
			}, error) {
				r, err := s.AcaoFatura(ctx, uuid.MustParse(in.ID), a.acao, in.Body, "")
				return &struct {
					Body mensalidades.FaturaMensalidade
				}{r.Fatura}, httpapi.Err(ctx, err)
			})
	}
	huma.Register(api, op("plataforma-fatura-estornar", http.MethodPost, "/faturas/{id}/estornar", "CD-32: estorno total ou parcial (com motivo e código do aplicativo)"),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body struct {
				mensalidades.EntradaEstornoMensalidade
				ProvaDono
			}
		}) (*struct {
			Body mensalidades.EstornoMensalidade
		}, error) {
			r, err := s.AcaoFatura(ctx, uuid.MustParse(in.ID), "estornar", in.Body.ProvaDono, in.Body.Valor)
			return &struct {
				Body mensalidades.EstornoMensalidade
			}{r}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("plataforma-assinatura-desconto", http.MethodPost, "/assinaturas/{empresa}/desconto", "CD-32: desconto nas próximas faturas"),
		func(ctx context.Context, in *struct {
			EmpresaCaminho
			Body DescontoEntrada
		}) (*assinaturaSaida, error) {
			a, err := s.DarDesconto(ctx, uuid.MustParse(in.Empresa), in.Body)
			return &assinaturaSaida{a}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("plataforma-assinatura-cortesia", http.MethodPost, "/assinaturas/{empresa}/cortesia", "CD-32: cortesia pela liberação manual de serviços"),
		func(ctx context.Context, in *struct {
			EmpresaCaminho
			Body CortesiaEntrada
		}) (*assinaturaSaida, error) {
			a, err := s.Cortesia(ctx, uuid.MustParse(in.Empresa), in.Body)
			return &assinaturaSaida{a}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("plataforma-assinatura-plano", http.MethodPost, "/assinaturas/{empresa}/plano", "CD-32: troca de plano pela ação de empresas"),
		func(ctx context.Context, in *struct {
			EmpresaCaminho
			Body TrocaPlanoEntrada
		}) (*assinaturaSaida, error) {
			a, err := s.TrocarPlano(ctx, uuid.MustParse(in.Empresa), in.Body)
			return &assinaturaSaida{a}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("plataforma-assinatura-conferir", http.MethodPost, "/assinaturas/{empresa}/conferir", "CD-32: conferir as faturas no provedor"),
		func(ctx context.Context, in *struct {
			EmpresaCaminho
			Body ProvaDono
		}) (*struct {
			Body mensalidades.ConferenciaCobranca
		}, error) {
			c, err := s.ConferirCobranca(ctx, uuid.MustParse(in.Empresa), in.Body)
			return &struct {
				Body mensalidades.ConferenciaCobranca
			}{c}, httpapi.Err(ctx, err)
		})
}
