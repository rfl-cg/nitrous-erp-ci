package canais

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/httpapi"
)

type categoriasPubIn struct {
	ContaID uuid.UUID `query:"conta_id" doc:"Conta do canal"`
	Titulo  string    `query:"titulo" minLength:"3" maxLength:"200" doc:"Título do anúncio; o canal sugere a categoria por ele"`
}

type opcoesPubIn struct {
	ContaID     uuid.UUID `query:"conta_id"`
	ItemID      uuid.UUID `query:"item_id" doc:"Produto a publicar"`
	CategoriaID string    `query:"categoria_id" maxLength:"60" doc:"Categoria escolhida; em branco, retorna apenas os dados do produto"`
	Preco       string    `query:"preco" maxLength:"20" doc:"Preço para estimar a tarifa; vazio usa o da regra da conta"`
}

type publicacoesIn struct {
	ContaID uuid.UUID `query:"conta_id"`
	ItemID  uuid.UUID `query:"item_id"`
	Estado  string    `query:"estado" enum:"pendente,enviando,publicada,falhou"`
}

// registrarPublicar expõe a publicação de anúncios (CV-08).
func (s *Service) registrarPublicar(api huma.API) {
	tag := []string{"Canais de venda"}
	huma.Register(api, huma.Operation{OperationID: "sugerir-categorias-publicacao", Method: http.MethodGet, Path: "/canais/publicacao/categorias", Summary: "Sugerir a categoria de um anúncio pelo título",
		Description: "Pergunta ao canal as categorias mais prováveis para o título. Requer canais.anuncios.ver ou canais.anuncios.publicar.", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *categoriasPubIn) (*struct{ Body []CategoriaSugeridaCanal }, error) {
			out, err := s.SugerirCategorias(ctx, in.ContaID, in.Titulo)
			return &struct{ Body []CategoriaSugeridaCanal }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "opcoes-publicacao", Method: http.MethodGet, Path: "/canais/publicacao/opcoes", Summary: "Ver o que o formulário de publicação precisa",
		Description: "Dados do produto (fotos, descrição), preço e quantidade pelas regras da conta e, com a categoria, os atributos (obrigatórios primeiro), os tipos de anúncio com a tarifa estimada, as condições e os modos de envio. Requer canais.anuncios.ver ou canais.anuncios.publicar.",
		Tags:        tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *opcoesPubIn) (*struct{ Body OpcoesPublicacao }, error) {
			out, err := s.OpcoesPublicacao(ctx, OpcoesPublicacaoIn{ContaID: in.ContaID, ItemID: in.ItemID, CategoriaID: in.CategoriaID, Preco: in.Preco})
			return &struct{ Body OpcoesPublicacao }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "previa-publicacao", Method: http.MethodPost, Path: "/canais/anuncios/publicar/previa", Summary: "Conferir um anúncio antes de publicar",
		Description: "Valida o pedido (título, categoria, atributos obrigatórios, fotos, preço pela regra da conta, saldo) e mostra o que sairia, sem enviar nada. Os erros voltam por campo em «campos». Requer canais.anuncios.ver ou canais.anuncios.publicar.",
		Tags:        tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *struct{ Body PublicarAnuncioIn }) (*struct{ Body PreviaPublicacao }, error) {
			out, err := s.PrevisaoPublicacao(ctx, in.Body)
			return &struct{ Body PreviaPublicacao }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "publicar-anuncio-canal", Method: http.MethodPost, Path: "/canais/anuncios/publicar", Summary: "Publicar um produto como anúncio no canal",
		Description: "Valida e enfileira a publicação (responde 202 com a publicação «pendente»; acompanhe por «GET /canais/publicacoes/{id}»). O Nitrous envia as fotos do produto, cria o anúncio e o vincula ao produto; estoque e preço seguem as regras da conta. Repetir com a mesma «chave» não cria outro anúncio. Os erros de campo voltam em «errors» (RFC 9457), com os mesmos nomes de «campos» da prévia. Requer canais.anuncios.publicar.",
		Tags:        tag, Security: httpapi.Bearer, DefaultStatus: http.StatusAccepted},
		func(ctx context.Context, in *struct{ Body PublicarAnuncioIn }) (*struct{ Body Publicacao }, error) {
			out, err := s.PublicarAnuncio(ctx, in.Body)
			return &struct{ Body Publicacao }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "listar-publicacoes-canais", Method: http.MethodGet, Path: "/canais/publicacoes", Summary: "Listar as publicações de anúncios",
		Description: "As 50 mais novas, por conta, produto ou estado. Requer canais.anuncios.ver ou canais.anuncios.publicar.", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *publicacoesIn) (*struct{ Body []Publicacao }, error) {
			out, err := s.ListarPublicacoes(ctx, FiltroPublicacoes{ContaID: in.ContaID, ItemID: in.ItemID, Estado: in.Estado})
			return &struct{ Body []Publicacao }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "obter-publicacao-canal", Method: http.MethodGet, Path: "/canais/publicacoes/{id}", Summary: "Ver a situação de uma publicação",
		Description: "pendente, enviando, publicada (com o código e o endereço do anúncio) ou falhou (com o motivo e os campos a corrigir). Requer canais.anuncios.ver ou canais.anuncios.publicar.", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *idPath) (*struct{ Body Publicacao }, error) {
			out, err := s.ObterPublicacao(ctx, in.ID)
			return &struct{ Body Publicacao }{out}, httpapi.Err(ctx, err)
		})
}
