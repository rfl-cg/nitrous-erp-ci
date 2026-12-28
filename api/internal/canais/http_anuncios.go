package canais

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/httpapi"
)

type anunciosIn struct {
	ContaID uuid.UUID `query:"conta_id" doc:"Só os anúncios desta conta"`
	Filtro  string    `query:"filtro" enum:"vinculados,sem_vinculo,conflitos,preco_divergente,pausados" doc:"Visão da lista"`
	Estado  string    `query:"estado" doc:"Estado no canal (ativo, pausado, encerrado…)"`
	Busca   string    `query:"busca" maxLength:"100" doc:"Título, SKU ou código do anúncio"`
	Ordem   string    `query:"ordem" enum:"titulo,-titulo,preco,-preco,visto,-visto" doc:"Ordenação; «-» na frente é decrescente"`
	Page    int       `query:"page" default:"1" minimum:"1"`
	PerPage int       `query:"per_page" default:"25" minimum:"1" maximum:"200"`
}

type importarAnunciosIn struct {
	ContaID uuid.UUID `json:"conta_id" doc:"Conta da qual importar os anúncios"`
}

type reenviarAnuncioIn struct {
	Estoque bool `json:"estoque,omitempty" doc:"Reenviar o saldo"`
	Preco   bool `json:"preco,omitempty" doc:"Reenviar o preço pela regra do canal"`
}

type pausarAnuncioIn struct {
	Pausada bool `json:"pausada" doc:"true pausa o envio de estoque e de preço do anúncio; false retoma"`
}

type loteAnunciosIn struct {
	AnuncioIDs []uuid.UUID `json:"anuncio_ids" minItems:"1" maxItems:"200"`
	Acao       string      `json:"acao" enum:"estoque,preco,pausar,retomar" doc:"O que fazer com todos"`
}

type resincronizarOut struct {
	Anuncios int `json:"anuncios" doc:"Anúncios que entraram na fila de estoque e preço"`
}

// registrarAnuncios expõe o vínculo, as regras e o envio de estoque e preço dos anúncios (CV-04).
func (s *Service) registrarAnuncios(api huma.API) {
	tag := []string{"Canais de venda"}
	huma.Register(api, huma.Operation{OperationID: "listar-anuncios-canais", Method: http.MethodGet, Path: "/canais/anuncios", Summary: "Listar os anúncios dos canais de venda",
		Description: "Anúncios das contas conectadas, com o produto vinculado, o saldo, o que foi enviado ao canal e o estado do preço. Filtros: conta, visão (vinculados, sem vínculo, conflitos, preço divergente, pausados), estado e busca. Requer canais.anuncios.ver.",
		Tags:        tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *anunciosIn) (*struct{ Body PaginaAnuncioCanal }, error) {
			out, err := s.ListarAnuncios(ctx, FiltroAnuncios{ContaID: in.ContaID, Filtro: in.Filtro, Estado: in.Estado, Busca: in.Busca, Ordem: in.Ordem, Page: in.Page, PerPage: in.PerPage})
			return &struct{ Body PaginaAnuncioCanal }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "importar-anuncios-canais", Method: http.MethodPost, Path: "/canais/anuncios/importar", Summary: "Importar os anúncios de uma conta",
		Description: "Enfileira a importação: o Nitrous lista os anúncios no canal e vincula cada um ao produto pelo SKU (código ou código de barras). Requer canais.anuncios.editar.",
		Tags:        tag, Security: httpapi.Bearer, DefaultStatus: http.StatusAccepted},
		func(ctx context.Context, in *struct{ Body importarAnunciosIn }) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.ImportarAnuncios(ctx, in.Body.ContaID))
		})
	huma.Register(api, huma.Operation{OperationID: "lote-anuncios-canais", Method: http.MethodPost, Path: "/canais/anuncios/lote", Summary: "Reenviar estoque, preço, pausar ou retomar vários anúncios",
		Description: "Cada anúncio é independente: o que não der (sem vínculo, pausado, sem acesso) volta em «recusas». Requer canais.anuncios.editar.",
		Tags:        tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *struct{ Body loteAnunciosIn }) (*struct{ Body ResultadoLoteAnuncios }, error) {
			out, err := s.LoteAnuncios(ctx, AcaoLoteAnuncios{IDs: in.Body.AnuncioIDs, Acao: in.Body.Acao})
			return &struct{ Body ResultadoLoteAnuncios }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "obter-anuncio-canal", Method: http.MethodGet, Path: "/canais/anuncios/{id}", Summary: "Ver um anúncio de canal de venda, com as variações",
		Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *idPath) (*struct{ Body AnuncioCanal }, error) {
			out, err := s.ObterAnuncio(ctx, in.ID)
			return &struct{ Body AnuncioCanal }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "vincular-anuncio-canal", Method: http.MethodPut, Path: "/canais/anuncios/{id}/vinculo", Summary: "Vincular ou desvincular um anúncio de um produto",
		Description: "Sem variações: «item_id» vincula; vazio remove o vínculo. Com variações: uma entrada em «variacoes» por variação (produto ou variação do produto; «enviar»: false exclui a variação do envio). «automatico»: true restaura o vínculo pelo SKU. O vínculo manual não é refeito pela sincronização. Requer canais.anuncios.editar.",
		Tags:        tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *struct {
			ID   uuid.UUID `path:"id"`
			Body VincularAnuncioIn
		}) (*struct{ Body AnuncioCanal }, error) {
			out, err := s.VincularAnuncio(ctx, in.ID, in.Body)
			return &struct{ Body AnuncioCanal }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "regras-anuncio-canal", Method: http.MethodPut, Path: "/canais/anuncios/{id}/regras", Summary: "Definir as regras de um anúncio",
		Description: "Enviar estoque, enviar preço, preço fixo e quantidade fixa do anúncio. Não envia nada ao canal. Requer canais.anuncios.editar.", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *struct {
			ID   uuid.UUID `path:"id"`
			Body RegrasAnuncioIn
		}) (*struct{ Body AnuncioCanal }, error) {
			out, err := s.SalvarRegrasAnuncio(ctx, in.ID, in.Body)
			return &struct{ Body AnuncioCanal }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "pausar-anuncio-canal", Method: http.MethodPost, Path: "/canais/anuncios/{id}/pausar", Summary: "Pausar ou retomar a sincronização de um anúncio",
		Description: "Pausado, o anúncio não recebe estoque nem preço do Nitrous. Requer canais.anuncios.editar.", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *struct {
			ID   uuid.UUID `path:"id"`
			Body pausarAnuncioIn
		}) (*struct{ Body AnuncioCanal }, error) {
			out, err := s.PausarSincronizacao(ctx, in.ID, in.Body.Pausada)
			return &struct{ Body AnuncioCanal }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "reenviar-anuncio-canal", Method: http.MethodPost, Path: "/canais/anuncios/{id}/reenviar", Summary: "Reenviar o estoque e/ou o preço de um anúncio",
		Description: "Enfileira o envio sem aguardar alteração. O preço segue a regra do canal e a margem mínima pode recusá-lo (a falha aparece na atividade). Requer canais.anuncios.editar.",
		Tags:        tag, Security: httpapi.Bearer, DefaultStatus: http.StatusAccepted},
		func(ctx context.Context, in *struct {
			ID   uuid.UUID `path:"id"`
			Body reenviarAnuncioIn
		}) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.ReenviarAnuncio(ctx, in.ID, in.Body.Estoque, in.Body.Preco))
		})
	huma.Register(api, huma.Operation{OperationID: "ressincronizar-conta-canal", Method: http.MethodPost, Path: "/canais/contas/{id}/ressincronizar", Summary: "Ressincronizar uma conta por completo",
		Description: "Refaz a lista de anúncios no canal e reenvia estoque e preço de todos os anúncios vinculados e não pausados. Requer canais.anuncios.editar.", Tags: tag, Security: httpapi.Bearer, DefaultStatus: http.StatusAccepted},
		func(ctx context.Context, in *idPath) (*struct{ Body resincronizarOut }, error) {
			n, err := s.ResincronizarConta(ctx, in.ID)
			return &struct{ Body resincronizarOut }{resincronizarOut{Anuncios: n}}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "obter-config-conta-canal", Method: http.MethodGet, Path: "/canais/contas/{id}/config", Summary: "Ver as regras de preço e estoque de uma conta",
		Description: "Requer canais.ver.", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *idPath) (*struct{ Body ConfigContaCanal }, error) {
			out, err := s.ObterConfigConta(ctx, in.ID)
			return &struct{ Body ConfigContaCanal }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "salvar-config-conta-canal", Method: http.MethodPut, Path: "/canais/contas/{id}/config", Summary: "Definir as regras de preço e estoque de uma conta",
		Description: "Ajuste do canal, arredondamento ,90, margem mínima, tabela de origem, regra de estoque (compartilhado ou reservado) e reserva de segurança. Refaz o estado do preço dos anúncios; não envia nada. Requer canais.configurar.",
		Tags:        tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *struct {
			ID   uuid.UUID `path:"id"`
			Body ConfigContaCanal
		}) (*struct{ Body ConfigContaCanal }, error) {
			out, err := s.SalvarConfigConta(ctx, in.ID, in.Body)
			return &struct{ Body ConfigContaCanal }{out}, httpapi.Err(ctx, err)
		})
}
