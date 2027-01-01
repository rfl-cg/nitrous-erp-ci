package plataforma

import (
	"context"
	"net/http"
	"strconv"

	"github.com/danielgtaylor/huma/v2"

	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/registros"
)

// ComRegistros liga a consulta única dos registros ao console.
func (s *Service) ComRegistros(r *registros.Service) *Service { s.registros = r; return s }

type registrosConsoleIn struct {
	registros.ListaIn
	Empresa string `query:"empresa" format:"uuid" doc:"Apenas os registros desta empresa"`
}

func (in registrosConsoleIn) filtro() registros.FiltroRegistros {
	f := in.Filtro()
	f.Empresa = in.Empresa
	return f
}

// RegistrosArquivo é o CSV exportado; o cabeçalho diz se houve corte.
type RegistrosArquivo struct {
	ContentType        string `header:"Content-Type"`
	ContentDisposition string `header:"Content-Disposition"`
	CacheControl       string `header:"Cache-Control"`
	Cortado            string `header:"X-Registros-Cortado" doc:"true quando o arquivo não traz todos os registros do filtro"`
	Linhas             string `header:"X-Registros-Linhas"`
	Body               []byte
}

// registrarRegistros expõe as rotas da central de registros.
func (s *Service) registrarRegistros(api huma.API) {
	huma.Register(api, opDono("plataforma-registros", http.MethodGet, "/registros", "REG-03: registros de todas as empresas"),
		func(ctx context.Context, in *registrosConsoleIn) (*struct{ Body registros.PaginaRegistros }, error) {
			out, err := s.Registros(ctx, in.filtro())
			return &struct{ Body registros.PaginaRegistros }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, opDono("plataforma-registros-resumo", http.MethodGet, "/registros/resumo", "REG-03: contagem por hora ou dia e erros por área"),
		func(ctx context.Context, in *registrosConsoleIn) (*struct{ Body registros.ResumoRegistros }, error) {
			out, err := s.RegistrosResumo(ctx, in.filtro())
			return &struct{ Body registros.ResumoRegistros }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, opDono("plataforma-registros-operacao", http.MethodGet, "/registros/operacao/{id}", "REG-03: caminho de uma operação"),
		func(ctx context.Context, in *struct {
			ID      string `path:"id" maxLength:"80"`
			Empresa string `query:"empresa" format:"uuid" doc:"Apenas os passos desta empresa"`
		}) (*struct{ Body registros.CaminhoOperacao }, error) {
			out, err := s.RegistrosOperacao(ctx, in.ID, in.Empresa)
			return &struct{ Body registros.CaminhoOperacao }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, httpapi.OperacaoArquivo(opDono("plataforma-registros-exportar", http.MethodGet, "/registros/exportar", "REG-03: exportar os registros (CSV)"), "text/csv", "Arquivo CSV"),
		func(ctx context.Context, in *registrosConsoleIn) (*RegistrosArquivo, error) {
			x, err := s.ExportarRegistros(ctx, in.filtro())
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			return &RegistrosArquivo{ContentType: "text/csv; charset=utf-8", ContentDisposition: httpapi.Disposicao("attachment", x.Nome),
				CacheControl: httpapi.CacheNunca, Cortado: strconv.FormatBool(x.Cortado), Linhas: strconv.Itoa(x.Linhas), Body: x.Dados}, nil
		})
}
