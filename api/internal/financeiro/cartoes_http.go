package financeiro

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/adquirentes"
	"nitrous/api/internal/platform/httpapi"
)

type AdquirentePath struct {
	Adquirente string `path:"adquirente" maxLength:"20" doc:"Adquirente (stone, cielo, rede, pagseguro)"`
}

type AdquirenteLojaQuery struct {
	LojaID string `query:"loja_id" doc:"Padrão: loja atual. 'todas' = todas as lojas"`
}

type cartaoArquivoIn struct {
	AdquirentePath
	RawBody huma.MultipartFormFiles[struct {
		Arquivo huma.FormFile `form:"arquivo" required:"true" doc:"Arquivo de conciliação da adquirente (XML, também em .gz), de até 64 MB"`
		LojaID  string        `form:"loja_id" required:"false" format:"uuid" doc:"Padrão: loja atual"`
	}]
}

// registrarCartoes publica as rotas da conciliação de cartões (CON-01).
func (s *Service) registrarCartoes(api huma.API) {
	const tag = "Financeiro: conciliação de cartões"
	reg := func(id, method, path, summary string, status int) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: path, Summary: summary, Tags: []string{tag}, Security: httpapi.Bearer, DefaultStatus: status}
	}
	huma.Register(api, reg("resumo-cartoes", http.MethodGet, "/financeiro/cartoes/adquirentes/{adquirente}/resumo", "Números da conciliação de cartões (a receber, pagas sem baixa, taxas divergentes, repasses pendentes)", 0),
		func(ctx context.Context, in *struct {
			AdquirentePath
			AdquirenteLojaQuery
		}) (*httpapi.Corpo[ResumoAdquirente], error) {
			r, err := s.ResumoCartoes(ctx, in.Adquirente, in.LojaID)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("config-cartoes", http.MethodGet, "/financeiro/cartoes/adquirentes/{adquirente}/config", "Configuração da adquirente na loja (conta do banco, conta da taxa, tolerâncias, taxas esperadas)", 0),
		func(ctx context.Context, in *struct {
			AdquirentePath
			LojaID string `query:"loja_id" format:"uuid"`
		}) (*httpapi.Corpo[ConfigAdquirente], error) {
			var loja *uuid.UUID
			if id, err := uuid.Parse(in.LojaID); err == nil {
				loja = &id
			}
			r, err := s.ObterConfigCartao(ctx, in.Adquirente, loja)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("salvar-config-cartoes", http.MethodPut, "/financeiro/cartoes/adquirentes/{adquirente}/config", "Salvar a configuração da adquirente (as taxas esperadas aplicam-se também às parcelas importadas)", 0),
		func(ctx context.Context, in *struct {
			AdquirentePath
			Body ConfigAdquirenteInput
		}) (*httpapi.Corpo[ConfigAdquirente], error) {
			r, err := s.SalvarConfigCartao(ctx, in.Adquirente, in.Body)
			return httpapi.Ok(ctx, r, err)
		})
	upload := reg("importar-arquivo-cartoes", http.MethodPost, "/financeiro/cartoes/adquirentes/{adquirente}/arquivo", "Importar o arquivo de conciliação da adquirente (o mesmo arquivo não é importado duas vezes)", 201)
	upload.MaxBodyBytes = adquirentes.MaxBytes + 1<<20
	huma.Register(api, upload, func(ctx context.Context, in *cartaoArquivoIn) (*httpapi.Corpo[ImportacaoAdquirente], error) {
		d := in.RawBody.Data()
		b, err := httpapi.LerUpload(d.Arquivo, adquirentes.MaxBytes)
		if err != nil {
			return nil, httpapi.Err(ctx, err)
		}
		var loja *uuid.UUID
		if id, err := uuid.Parse(d.LojaID); err == nil {
			loja = &id
		}
		r, err := s.ImportarArquivoCartao(ctx, in.Adquirente, d.Arquivo.Filename, b, loja)
		return httpapi.Ok(ctx, r, err)
	})
	huma.Register(api, reg("sincronizar-cartoes", http.MethodPost, "/financeiro/cartoes/adquirentes/{adquirente}/sincronizar", "Buscar na API da adquirente os arquivos que faltam (exige a conexão na Central de integrações)", 0),
		func(ctx context.Context, in *struct {
			AdquirentePath
			Body SincronizarAdquirenteInput
		}) (*httpapi.Corpo[SincronizacaoAdquirente], error) {
			r, err := s.SincronizarCartao(ctx, in.Adquirente, in.Body)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("reprocessar-cartoes", http.MethodPost, "/financeiro/cartoes/adquirentes/{adquirente}/reprocessar", "Vincular novamente as parcelas sem vínculo às contas a receber e conferir as taxas", 0),
		func(ctx context.Context, in *struct {
			AdquirentePath
			LojaID string `query:"loja_id" format:"uuid"`
		}) (*httpapi.Corpo[ImportacaoAdquirente], error) {
			var loja *uuid.UUID
			if id, err := uuid.Parse(in.LojaID); err == nil {
				loja = &id
			}
			r, err := s.ReprocessarCartoes(ctx, in.Adquirente, loja)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("listar-parcelas-cartoes", http.MethodGet, "/financeiro/cartoes/parcelas", "Recebíveis de cartão: parcelas da adquirente com bruto, taxa, líquido, datas e a conta a receber vinculada", 0),
		func(ctx context.Context, in *FiltroParcelasAdquirente) (*httpapi.Corpo[PaginaParcelasAdquirente], error) {
			r, err := s.ListarParcelasCartao(ctx, *in)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("candidatos-parcela-cartoes", http.MethodGet, "/financeiro/cartoes/parcelas/{id}/candidatos", "Contas a receber de cartão em aberto que podem ser desta parcela", 0),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Q string `query:"q" doc:"Descrição ou nº da conta a receber"`
		}) (*httpapi.Corpo[[]ContaCandidataAdquirente], error) {
			r, err := s.CandidatosContaCartao(ctx, uuid.MustParse(in.ID), in.Q)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("vincular-parcela-cartoes", http.MethodPost, "/financeiro/cartoes/parcelas/{id}/vincular", "Vincular a parcela a uma conta a receber manualmente", 0),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body VincularParcelaAdquirenteInput
		}) (*httpapi.Corpo[ParcelaAdquirente], error) {
			r, err := s.VincularParcelaCartao(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("desvincular-parcela-cartoes", http.MethodPost, "/financeiro/cartoes/parcelas/{id}/desvincular", "Desvincular a parcela da conta a receber (antes de a conciliação registrar a baixa)", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[ParcelaAdquirente], error) {
			r, err := s.DesvincularParcelaCartao(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("revisar-parcela-cartoes", http.MethodPost, "/financeiro/cartoes/parcelas/{id}/revisada", "Marcar como revisada a parcela que mudou depois do pagamento", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[ParcelaAdquirente], error) {
			r, err := s.RevisarParcelaCartao(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("listar-repasses-cartoes", http.MethodGet, "/financeiro/cartoes/repasses", "Repasses (depósitos) da adquirente e as pendências para conciliar cada um com o extrato", 0),
		func(ctx context.Context, in *FiltroRepassesAdquirente) (*httpapi.Corpo[PaginaRepassesAdquirente], error) {
			r, err := s.ListarRepassesCartao(ctx, *in)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("linhas-repasse-cartoes", http.MethodGet, "/financeiro/cartoes/repasses/{id}/linhas", "Linhas pendentes do extrato do banco que podem ser este repasse", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[[]LinhaRepasseAdquirente], error) {
			r, err := s.LinhasDoRepasseCartao(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("conciliar-repasse-cartoes", http.MethodPost, "/financeiro/cartoes/repasses/{id}/conciliar", "Conciliar o repasse com a linha do extrato: baixa as contas a receber com a taxa como despesa", 0),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body ConciliarRepasseAdquirenteInput
		}) (*httpapi.Corpo[RepasseAdquirente], error) {
			r, err := s.ConciliarRepasseCartao(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("conciliar-repasses-lote-cartoes", http.MethodPost, "/financeiro/cartoes/adquirentes/{adquirente}/repasses/conciliar", "Conciliar em lote todos os repasses que têm uma linha única no extrato e conferem", 0),
		func(ctx context.Context, in *struct {
			AdquirentePath
			LojaID string `query:"loja_id" format:"uuid"`
		}) (*httpapi.Corpo[LoteRepassesAdquirente], error) {
			var loja *uuid.UUID
			if id, err := uuid.Parse(in.LojaID); err == nil {
				loja = &id
			}
			r, err := s.ConciliarRepassesCartao(ctx, in.Adquirente, loja)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("listar-arquivos-cartoes", http.MethodGet, "/financeiro/cartoes/adquirentes/{adquirente}/arquivos", "Arquivos já importados (os 30 mais recentes)", 0),
		func(ctx context.Context, in *struct {
			AdquirentePath
			AdquirenteLojaQuery
		}) (*httpapi.Corpo[[]ArquivoAdquirente], error) {
			r, err := s.ListarArquivosCartao(ctx, in.Adquirente, in.LojaID)
			return httpapi.Ok(ctx, r, err)
		})
}
