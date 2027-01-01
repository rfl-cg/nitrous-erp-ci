package estoque

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/httpapi"
)

type ContagemItensInput struct {
	ItemIDs []uuid.UUID `json:"item_ids" minItems:"1" maxItems:"200" doc:"Produtos da contagem"`
}

type ContagemItemInput struct {
	ItemID uuid.UUID `json:"item_id"`
}

// registrarContagens: LX-08. Quem conta usa só /abertas, /produto, /leituras e /minhas (sem saldo); o resto é da gerência.
func (s *Service) registrarContagens(api huma.API) {
	sec := httpapi.Bearer
	reg := func(id, method, path, summary string, status int) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: path, Summary: summary, Tags: []string{"Estoque: Contagens"}, Security: sec, DefaultStatus: status}
	}
	huma.Register(api, reg("listar-contagens", http.MethodGet, "/contagens", "Contagens de estoque da loja (gerência)", 0),
		func(ctx context.Context, in *FiltroContagens) (*httpapi.Corpo[Pagina[ContagemResumo]], error) {
			r, err := s.ListarContagens(ctx, *in)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("abrir-contagem", http.MethodPost, "/contagens", "Abrir uma contagem de estoque (sessão da loja e da área)", 201),
		func(ctx context.Context, in *struct{ Body ContagemInput }) (*httpapi.Corpo[ContagemDetalhe], error) {
			r, err := s.AbrirContagem(ctx, in.Body)
			return httpapi.Ok(ctx, r, err)
		})
	// EST-01: contagem cíclica. Rotas literais convivem com /contagens/{id} (chi prioriza o literal).
	huma.Register(api, reg("ver-config-contagem-ciclica", http.MethodGet, "/contagens/ciclica/config", "Configuração da contagem cíclica da loja (desativada por padrão)", 0),
		func(ctx context.Context, in *struct {
			LojaID string `query:"loja_id" doc:"Padrão: loja atual"`
		}) (*httpapi.Corpo[CiclicaConfig], error) {
			r, err := s.ObterCiclicaConfig(ctx, in.LojaID)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("salvar-config-contagem-ciclica", http.MethodPut, "/contagens/ciclica/config", "Ativar e ajustar a contagem cíclica da loja", 0),
		func(ctx context.Context, in *struct{ Body CiclicaConfigInput }) (*httpapi.Corpo[CiclicaConfig], error) {
			r, err := s.SalvarCiclicaConfig(ctx, in.Body)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("sugestao-contagem-ciclica", http.MethodGet, "/contagens/ciclica", "Rodada de contagem sugerida para a semana: Curva ABC por frequência, divergência anterior e saldo negativo (só leitura)", 0),
		func(ctx context.Context, in *struct {
			LojaID string `query:"loja_id" doc:"Padrão: loja atual"`
		}) (*httpapi.Corpo[CiclicaSugestao], error) {
			r, err := s.SugestaoCiclica(ctx, in.LojaID)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("cobertura-contagem-ciclica", http.MethodGet, "/contagens/ciclica/cobertura", "Cobertura de contagem: % dos produtos de cada classe contados dentro da frequência (EST-06)", 0),
		func(ctx context.Context, in *struct {
			LojaID string `query:"loja_id" doc:"Padrão: loja atual"`
		}) (*httpapi.Corpo[CiclicaCobertura], error) {
			r, err := s.CoberturaCiclica(ctx, in.LojaID)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("atrasados-contagem-ciclica", http.MethodGet, "/contagens/ciclica/atrasados", "Produtos fora da frequência da contagem cíclica, por classe (EST-06c)", 0),
		func(ctx context.Context, in *FiltroCiclicaAtrasados) (*httpapi.Corpo[Pagina[CiclicaAtrasado]], error) {
			r, err := s.AtrasadosCiclica(ctx, *in)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("aceitar-contagem-ciclica", http.MethodPost, "/contagens/ciclica", "Aceitar a rodada sugerida e abrir a contagem com esses produtos", 201),
		func(ctx context.Context, in *struct{ Body CiclicaAceiteInput }) (*httpapi.Corpo[ContagemDetalhe], error) {
			r, err := s.AceitarCiclica(ctx, in.Body)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("contagens-abertas", http.MethodGet, "/contagens/abertas", "Contagens abertas da loja, para quem vai contar (sem saldo)", 0),
		func(ctx context.Context, in *struct {
			LojaID string `query:"loja_id" doc:"Padrão: loja atual"`
		}) (*httpapi.Corpo[[]ContagemAberta], error) {
			r, err := s.ContagensAbertas(ctx, in.LojaID)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("ver-contagem", http.MethodGet, "/contagens/{id}", "Contagem com a proposta de ajuste: saldo no momento da leitura, vendas no intervalo e diferença (gerência)", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[ContagemDetalhe], error) {
			r, err := s.ObterContagem(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("produto-para-contar", http.MethodGet, "/contagens/{id}/produto", "Localiza o produto pelo código lido ou pelo nome (nunca traz saldo)", 0),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Codigo string `query:"codigo" doc:"Código de barras ou código do produto"`
			Q      string `query:"q" doc:"Nome (quando o código não existe)"`
		}) (*httpapi.Corpo[[]ContagemProduto], error) {
			r, err := s.ProdutosParaContar(ctx, uuid.MustParse(in.ID), in.Codigo, in.Q)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("registrar-leitura-contagem", http.MethodPost, "/contagens/{id}/leituras", "Registrar a quantidade contada de um produto (idempotente pela chave; nunca devolve saldo)", 201),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body ContagemLeituraInput
		}) (*httpapi.Corpo[ContagemLeitura], error) {
			r, err := s.RegistrarLeitura(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("minhas-leituras-contagem", http.MethodGet, "/contagens/{id}/minhas", "O que esta pessoa já contou e os produtos para recontar (sem saldo)", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[ContagemMinhas], error) {
			r, err := s.MinhasLeituras(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("recontar-contagem", http.MethodPost, "/contagens/{id}/recontagem", "Pedir que produtos sejam contados novamente", 0),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body ContagemItensInput
		}) (*httpapi.Corpo[ContagemDetalhe], error) {
			r, err := s.PedirRecontagem(ctx, uuid.MustParse(in.ID), in.Body.ItemIDs)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("aprovar-diferenca-contagem", http.MethodPost, "/contagens/{id}/aprovar", "Aprovar a diferença grande de um produto (somente usuário conectado com estoque.contagens.aprovar)", 0),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body ContagemItemInput
		}) (*httpapi.Corpo[ContagemDetalhe], error) {
			r, err := s.AprovarDiferenca(ctx, uuid.MustParse(in.ID), in.Body.ItemID)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("fechar-contagem", http.MethodPost, "/contagens/{id}/fechar", "Fechar a contagem e lançar os ajustes no estoque", 0),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body FecharContagemInput
		}) (*httpapi.Corpo[ContagemDetalhe], error) {
			r, err := s.FecharContagem(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("desfazer-contagem", http.MethodPost, "/contagens/{id}/desfazer", "Desfazer uma contagem fechada há menos de 24 h (estorna os ajustes)", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[ContagemDetalhe], error) {
			r, err := s.DesfazerContagem(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("cancelar-contagem", http.MethodPost, "/contagens/{id}/cancelar", "Cancelar uma contagem aberta (nada é lançado)", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[ContagemDetalhe], error) {
			r, err := s.CancelarContagem(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, r, err)
		})
}

// registrarEspera: EST-08, lista de espera do produto.
func (s *Service) registrarEspera(api huma.API) {
	reg := func(id, method, path, summary string, status int) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: path, Summary: summary, Tags: []string{"Estoque: Lista de espera"}, Security: httpapi.Bearer, DefaultStatus: status}
	}
	huma.Register(api, reg("listar-lista-espera", http.MethodGet, "/lista-espera", "Lista de espera dos produtos (filtros: produto, cliente, vendedor, loja e status)", 0),
		func(ctx context.Context, in *FiltroEspera) (*httpapi.Corpo[Pagina[EsperaItem]], error) {
			r, err := s.ListarEspera(ctx, *in)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("anotar-lista-espera", http.MethodPost, "/lista-espera", "Anotar um cliente na lista de espera de um produto, para avisá-lo quando houver estoque", 201),
		func(ctx context.Context, in *struct{ Body EsperaInput }) (*httpapi.Corpo[EsperaItem], error) {
			r, err := s.AnotarEspera(ctx, in.Body)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("avisei-lista-espera", http.MethodPost, "/lista-espera/{id}/avisei", "Marcar o cliente como avisado (o produto já foi recebido)", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[EsperaItem], error) {
			r, err := s.MudarEspera(ctx, uuid.MustParse(in.ID), "avisei")
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("cancelar-lista-espera", http.MethodPost, "/lista-espera/{id}/cancelar", "Cancelar a anotação da lista de espera", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[EsperaItem], error) {
			r, err := s.MudarEspera(ctx, uuid.MustParse(in.ID), "cancelar")
			return httpapi.Ok(ctx, r, err)
		})
}
