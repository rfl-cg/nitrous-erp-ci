package financeiro

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/financeiro/ofx"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/httpapi"
)

type ExtratoArquivoIn struct {
	RawBody huma.MultipartFormFiles[struct {
		ContaID string        `form:"conta_id" required:"true" format:"uuid" doc:"Conta bancária do extrato"`
		Arquivo huma.FormFile `form:"arquivo" required:"true" doc:"Arquivo .ofx de até 5 MB (SGML ou XML, UTF-8 ou Latin-1)"`
	}]
}

type ExtratoLinhaPath struct {
	ID      string `path:"id" format:"uuid"`
	LinhaID string `path:"linha_id" format:"uuid"`
}

func lerOFX(in ExtratoArquivoIn) (uuid.UUID, string, []byte, error) {
	d := in.RawBody.Data()
	conta, err := uuid.Parse(d.ContaID)
	if err != nil {
		d.Arquivo.Close()
		return uuid.Nil, "", nil, apperr.Invalid(map[string]string{"conta_id": "Escolha a conta bancária."})
	}
	b, err := httpapi.LerUpload(d.Arquivo, ofx.MaxBytes)
	if err != nil {
		return uuid.Nil, "", nil, err
	}
	return conta, d.Arquivo.Filename, b, nil
}

func (s *Service) registrarConciliacao(api huma.API, reg func(tag, id, method, path, summary string, status int) huma.Operation) {
	const tag = "Conciliação bancária"
	upload := func(o huma.Operation) huma.Operation {
		o.MaxBodyBytes = ofx.MaxBytes + 1<<20
		return o
	}
	huma.Register(api, upload(reg(tag, "previa-extrato-bancario", http.MethodPost, "/financeiro/extratos/previa", "Ler um arquivo OFX e mostrar o que seria importado (não salva nada)", 0)),
		func(ctx context.Context, in *ExtratoArquivoIn) (*httpapi.Corpo[ExtratoPrevia], error) {
			conta, nome, b, err := lerOFX(*in)
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			resultado, err := s.PrevisualizarExtrato(ctx, conta, nome, b)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, upload(reg(tag, "importar-extrato-bancario", http.MethodPost, "/financeiro/extratos", "Importar um extrato OFX: cada arquivo gera uma conciliação. Linhas já importadas (mesmo FITID) são ignoradas", 201)),
		func(ctx context.Context, in *ExtratoArquivoIn) (*httpapi.Corpo[ExtratoImportado], error) {
			conta, nome, b, err := lerOFX(*in)
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			resultado, err := s.ImportarExtrato(ctx, conta, nome, b)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(tag, "listar-extratos-bancarios", http.MethodGet, "/financeiro/extratos", "Listar os extratos importados (conciliações), com quantas linhas já foram conciliadas", 0),
		func(ctx context.Context, in *FiltroExtratos) (*httpapi.Corpo[PaginaExtratos], error) {
			resultado, err := s.ListarExtratos(ctx, *in)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(tag, "obter-extrato-bancario", http.MethodGet, "/financeiro/extratos/{id}", "Ver um extrato importado", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[ExtratoBancario], error) {
			resultado, err := s.ObterExtrato(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(tag, "excluir-extrato-bancario", http.MethodDelete, "/financeiro/extratos/{id}", "Excluir a importação (só sem linhas conciliadas)", 204),
		func(ctx context.Context, in *httpapi.IDPath) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.ExcluirExtrato(ctx, uuid.MustParse(in.ID)))
		})
	huma.Register(api, reg(tag, "listar-linhas-extrato", http.MethodGet, "/financeiro/extratos/{id}/linhas", "Linhas do extrato, com a melhor sugestão de correspondência nas pendentes (regras ativas da conta)", 0),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			FiltroExtratoLinhas
		}) (*httpapi.Corpo[PaginaExtratoLinhas], error) {
			resultado, err := s.ListarLinhasExtrato(ctx, uuid.MustParse(in.ID), in.FiltroExtratoLinhas)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(tag, "candidatos-linha-extrato", http.MethodGet, "/financeiro/extratos/{id}/linhas/{linha_id}/candidatos", "Outros lançamentos que podem corresponder à linha (do valor mais próximo ao mais distante)", 0),
		func(ctx context.Context, in *struct {
			ExtratoLinhaPath
			Q       string `query:"q" doc:"Descrição, nome ou nº do lançamento"`
			Agrupar bool   `query:"agrupar" doc:"true = só lançamentos em aberto, de qualquer valor (para dividir a linha em vários lançamentos)"`
		}) (*httpapi.Corpo[[]CandidatoConciliacao], error) {
			resultado, err := s.Candidatos(ctx, uuid.MustParse(in.ID), uuid.MustParse(in.LinhaID), in.Q, in.Agrupar)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(tag, "conciliar-linha-extrato", http.MethodPost, "/financeiro/extratos/{id}/linhas/{linha_id}/conciliar", "Conciliar: registra a baixa no lançamento (data e valor do banco) ou vincula a uma baixa existente", 0),
		func(ctx context.Context, in *struct {
			ExtratoLinhaPath
			Body ConciliarLinhaInput
		}) (*httpapi.Corpo[ExtratoLinhaBancaria], error) {
			resultado, err := s.ConciliarLinha(ctx, uuid.MustParse(in.ID), uuid.MustParse(in.LinhaID), in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(tag, "criar-lancamento-linha-extrato", http.MethodPost, "/financeiro/extratos/{id}/linhas/{linha_id}/criar-lancamento", "Criar o lançamento a partir da linha e registrar a baixa", 0),
		func(ctx context.Context, in *struct {
			ExtratoLinhaPath
			Body CriarLancamentoLinhaInput
		}) (*httpapi.Corpo[ExtratoLinhaBancaria], error) {
			resultado, err := s.CriarLancamentoDaLinha(ctx, uuid.MustParse(in.ID), uuid.MustParse(in.LinhaID), in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(tag, "ignorar-linha-extrato", http.MethodPost, "/financeiro/extratos/{id}/linhas/{linha_id}/ignorar", "Ignorar a linha (é removida da fila de pendentes)", 0),
		func(ctx context.Context, in *ExtratoLinhaPath) (*httpapi.Corpo[ExtratoLinhaBancaria], error) {
			resultado, err := s.IgnorarLinha(ctx, uuid.MustParse(in.ID), uuid.MustParse(in.LinhaID))
			return httpapi.Ok(ctx, resultado, err)
		})
	s.registrarConciliacaoLote(api, reg)
	huma.Register(api, reg(tag, "desfazer-linha-extrato", http.MethodPost, "/financeiro/extratos/{id}/linhas/{linha_id}/desfazer", "Desfazer: devolve a linha para pendente e estorna a baixa que a conciliação criou", 0),
		func(ctx context.Context, in *ExtratoLinhaPath) (*httpapi.Corpo[ExtratoLinhaBancaria], error) {
			resultado, err := s.DesfazerLinha(ctx, uuid.MustParse(in.ID), uuid.MustParse(in.LinhaID))
			return httpapi.Ok(ctx, resultado, err)
		})
}
