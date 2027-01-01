package entregas

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/idempotencia"
)

type ParadaPathEntrega struct {
	ID       string `path:"id" format:"uuid" doc:"Id da entrega (a carga)"`
	ParadaID string `path:"parada_id" format:"uuid"`
}

func (s *Service) Register(api huma.API) {
	tag := []string{"Vendas: Entregas"}
	reg := func(id, method, path, resumo string, status int) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: path, Summary: resumo, Tags: tag, Security: httpapi.Bearer, DefaultStatus: status}
	}
	huma.Register(api, reg("entregas-elegiveis", http.MethodGet, "/entregas/elegiveis", "Vendas faturadas ainda não entregues, para montar a carga", 0),
		func(ctx context.Context, in *FiltroElegiveis) (*httpapi.Corpo[PaginaElegiveisEntrega], error) {
			r, err := s.Elegiveis(ctx, *in)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("sugerir-cargas-do-dia", http.MethodGet, "/entregas/sugerir-cargas", "Sugerir as cargas do dia: as vendas elegíveis agrupadas por região, uma carga por veículo ativo", 0),
		func(ctx context.Context, in *FiltroSugerirCargas) (*httpapi.Corpo[CargasSugeridas], error) {
			r, err := s.SugerirCargas(ctx, *in)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, idempotencia.Marcar(reg("criar-cargas-do-dia", http.MethodPost, "/entregas/cargas-do-dia", "Criar de uma vez as cargas do dia já ajustadas (todas ou nenhuma)", 201)),
		func(ctx context.Context, in *httpapi.Corpo[CargasDoDiaInput]) (*httpapi.Corpo[CargasCriadas], error) {
			r, err := s.CriarCargasDoDia(ctx, in.Body)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("listar-veiculos-entrega", http.MethodGet, "/entregas/veiculos", "Veículos das entregas (placa, descrição e entregador padrão)", 0),
		func(ctx context.Context, _ *httpapi.Empty) (*httpapi.Corpo[ListaVeiculosEntrega], error) {
			r, err := s.ListarVeiculos(ctx)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("criar-veiculo-entrega", http.MethodPost, "/entregas/veiculos", "Cadastrar um veículo de entrega", 201),
		func(ctx context.Context, in *httpapi.Corpo[VeiculoEntregaInput]) (*httpapi.Corpo[VeiculoEntrega], error) {
			r, err := s.CriarVeiculo(ctx, in.Body)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("editar-veiculo-entrega", http.MethodPut, "/entregas/veiculos/{id}", "Editar um veículo de entrega", 0),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body VeiculoEntregaInput
		}) (*httpapi.Corpo[VeiculoEntrega], error) {
			r, err := s.EditarVeiculo(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("remover-veiculo-entrega", http.MethodDelete, "/entregas/veiculos/{id}", "Remover um veículo de entrega (as cargas antigas mantêm a placa)", http.StatusNoContent),
		func(ctx context.Context, in *httpapi.IDPath) (*struct{}, error) {
			if err := s.RemoverVeiculo(ctx, uuid.MustParse(in.ID)); err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			return &struct{}{}, nil
		})
	s.registrarAcompanhamento(api, reg)
	huma.Register(api, reg("obter-config-entregas", http.MethodGet, "/entregas/config", "Configuração das entregas: situação de «entregue» e o caixa de cada entregador", 0),
		func(ctx context.Context, _ *httpapi.Empty) (*httpapi.Corpo[ConfigEntregas], error) {
			r, err := s.ObterConfig(ctx)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("salvar-config-entregas", http.MethodPut, "/entregas/config", "Salvar a configuração das entregas", 0),
		func(ctx context.Context, in *httpapi.Corpo[ConfigEntregasInput]) (*httpapi.Corpo[ConfigEntregas], error) {
			r, err := s.SalvarConfig(ctx, in.Body)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("listar-entregas", http.MethodGet, "/entregas", "Listar as cargas de entrega", 0),
		func(ctx context.Context, in *FiltroCargasEntrega) (*httpapi.Corpo[PaginaCargasEntrega], error) {
			r, err := s.Listar(ctx, *in)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, idempotencia.Marcar(reg("criar-entrega", http.MethodPost, "/entregas", "Montar uma carga de entrega com vendas faturadas", 201)),
		func(ctx context.Context, in *httpapi.Corpo[CargaEntregaInput]) (*httpapi.Corpo[CargaEntrega], error) {
			r, err := s.Criar(ctx, in.Body)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("obter-entrega", http.MethodGet, "/entregas/{id}", "Ver a carga: paradas, separação e provas", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[CargaEntrega], error) {
			r, err := s.Obter(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("lista-separacao-entrega", http.MethodGet, "/entregas/{id}/lista-separacao", "Lista de separação da carga: itens de todas as vendas somados por produto e as paradas em ordem inversa da rota (a última é carregada primeiro). Somente leitura", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[ListaSeparacaoEntrega], error) {
			r, err := s.ListaSeparacao(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("separar-entrega", http.MethodPut, "/entregas/{id}/separacao", "Gravar a separação da carga (o que foi carregado no veículo). Não altera a venda; valores absolutos, repetir é seguro", 0),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body SeparacaoEntregaInput
		}) (*httpapi.Corpo[CargaEntrega], error) {
			r, err := s.Separar(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("reordenar-entrega", http.MethodPut, "/entregas/{id}/rota", "Mudar a ordem das paradas da rota", 0),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body RotaEntregaInput
		}) (*httpapi.Corpo[CargaEntrega], error) {
			r, err := s.Reordenar(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("otimizar-rota-entrega", http.MethodPost, "/entregas/{id}/otimizar", "Otimizar a rota da carga: melhor ordem a partir da loja, km, minutos e chegada prevista de cada parada. Repetir recalcula (reotimizar)", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[CargaEntrega], error) {
			r, err := s.Otimizar(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("sair-entrega", http.MethodPost, "/entregas/{id}/sair", "A carga saiu para entrega (repetir não tem efeito)", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[CargaEntrega], error) {
			r, err := s.Sair(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("cancelar-entrega", http.MethodPost, "/entregas/{id}/cancelar", "Cancelar uma carga sem entregas feitas", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[CargaEntrega], error) {
			r, err := s.Cancelar(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("chegou-parada-entrega", http.MethodPost, "/entregas/{id}/paradas/{parada_id}/chegou", "Registrar chegada à parada", 0),
		func(ctx context.Context, in *struct {
			ParadaPathEntrega
			Body PontoEntregaInput
		}) (*httpapi.Corpo[CargaEntrega], error) {
			r, err := s.Chegou(ctx, uuid.MustParse(in.ID), uuid.MustParse(in.ParadaID), in.Body)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, func() huma.Operation {
		o := reg("entregar-parada-entrega", http.MethodPost, "/entregas/{id}/paradas/{parada_id}/entregar", "Registrar entrega: prova de entrega, recebimento na porta (baixa no caixa do entregador) e situação da venda. Repetir não duplica", 0)
		o.MaxBodyBytes = 4 << 20
		return o
	}(),
		func(ctx context.Context, in *struct {
			ParadaPathEntrega
			Body EntregarParadaInput
		}) (*httpapi.Corpo[CargaEntrega], error) {
			r, err := s.Entregar(ctx, uuid.MustParse(in.ID), uuid.MustParse(in.ParadaID), in.Body)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, func() huma.Operation {
		o := reg("nao-entregue-parada-entrega", http.MethodPost, "/entregas/{id}/paradas/{parada_id}/nao-entregue", "Não entregue: o motivo e o próximo passo (tentar novamente hoje ou devolver)", 0)
		o.MaxBodyBytes = 4 << 20
		return o
	}(),
		func(ctx context.Context, in *struct {
			ParadaPathEntrega
			Body NaoEntregueEntregaInput
		}) (*httpapi.Corpo[CargaEntrega], error) {
			r, err := s.NaoEntregue(ctx, uuid.MustParse(in.ID), uuid.MustParse(in.ParadaID), in.Body)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("adiar-parada-entrega", http.MethodPost, "/entregas/{id}/paradas/{parada_id}/adiar", "Adiar a parada para o fim da rota", 0),
		func(ctx context.Context, in *struct {
			ParadaPathEntrega
			Body AdiarEntregaInput
		}) (*httpapi.Corpo[CargaEntrega], error) {
			r, err := s.Adiar(ctx, uuid.MustParse(in.ID), uuid.MustParse(in.ParadaID), in.Body)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("reprocessar-parada-entrega", http.MethodPost, "/entregas/{id}/paradas/{parada_id}/reprocessar", "Tentar novamente a alteração de situação da venda de uma parada entregue", 0),
		func(ctx context.Context, in *ParadaPathEntrega) (*httpapi.Corpo[CargaEntrega], error) {
			r, err := s.Reprocessar(ctx, uuid.MustParse(in.ID), uuid.MustParse(in.ParadaID))
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("desfazer-parada-entrega", http.MethodPost, "/entregas/{id}/paradas/{parada_id}/desfazer", "Desfazer a entrega (ou a falha): estorna o recebimento e devolve a situação da venda", 0),
		func(ctx context.Context, in *ParadaPathEntrega) (*httpapi.Corpo[CargaEntrega], error) {
			r, err := s.Desfazer(ctx, uuid.MustParse(in.ID), uuid.MustParse(in.ParadaID))
			return httpapi.Ok(ctx, r, err)
		})
	for _, qual := range []string{"foto", "assinatura"} {
		qual := qual
		huma.Register(api, reg("imagem-"+qual+"-parada-entrega", http.MethodGet, "/entregas/{id}/paradas/{parada_id}/"+qual, "Imagem da prova de entrega ("+qual+")", 0),
			func(ctx context.Context, in *ParadaPathEntrega) (*httpapi.ArquivoOut, error) {
				img, err := s.Imagem(ctx, uuid.MustParse(in.ID), uuid.MustParse(in.ParadaID), qual)
				if err != nil {
					return nil, httpapi.Err(ctx, err)
				}
				return httpapi.Imagem(img.Tipo, img.Dados, httpapi.CacheNunca), nil
			})
	}
}
