package itens

// TAG-01: tags do produto (marcadores livres, várias por produto, cor opcional) para filtrar listas e relatórios.
//
// As regras (nome único sem caixa, vínculo, limite, filtro) são do motor comum `platform/tags` (o mesmo das etiquetas de
// cliente); aqui ficam só a permissão e a conferência do produto. A tag vive no produto pai: a variação herda nos filtros.
// Não confundir com `modelos_etiqueta` (etiqueta de impressão): na tela e na API o nome é «Tags».

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/tags"
)

// Quem escolhe o público do marketing precisa listar as tags (condição «compraram produtos com a tag»).
const (
	verTagsItem    = "itens.produtos.ver|marketing.promocoes.ver|marketing.promocoes.editar"
	editarTagsItem = "itens.produtos.editar"
)

type TagItem struct {
	ID   uuid.UUID `json:"id"`
	Nome string    `json:"nome"`
	Cor  string    `json:"cor" doc:"#rrggbb ou vazio"`
}

type TagItemInput struct {
	Nome string  `json:"nome" minLength:"1" maxLength:"80" doc:"Nome da tag (até 80 caracteres)"`
	Cor  *string `json:"cor,omitempty" pattern:"^(#[0-9a-fA-F]{6})?$" doc:"#rrggbb; vazio remove a cor; omitido mantém a cor atual"`
}

type VinculosTagItem struct {
	Tags []uuid.UUID `json:"tags" maxItems:"100" doc:"Ids (uuid) das tags do produto; lista vazia remove todas"`
}

type TagsEmMassaItens struct {
	IDs       []uuid.UUID `json:"ids" minItems:"1" maxItems:"500" doc:"Produtos (as variações herdam as tags do produto)"`
	Adicionar []uuid.UUID `json:"adicionar,omitempty" maxItems:"100"`
	Retirar   []uuid.UUID `json:"retirar,omitempty" maxItems:"100"`
}

func paraTagsItem(l []tags.Etiqueta) []TagItem {
	out := make([]TagItem, len(l))
	for i, e := range l {
		out[i] = TagItem{ID: e.ID, Nome: e.Nome, Cor: e.Cor}
	}
	return out
}

// confereProdutosTag exige produtos (não variações) da empresa; RLS esconde os de outra. Repetidos contam uma vez.
func confereProdutosTag(ctx context.Context, tx pgx.Tx, ids []uuid.UUID) error {
	todos, err := db.ExistemTodos(ctx, tx, produtosRaiz, ids)
	if err != nil {
		return err
	}
	if !todos {
		return apperr.NotFound("Produto")
	}
	return nil
}

func (s *Service) Tags(ctx context.Context, f httpapi.ListParams) (out httpapi.Page[TagItem], err error) {
	if err = perms.Require(ctx, verTagsItem); err != nil {
		return
	}
	out.Page, out.PerPage = max(1, f.Page), f.PerPage
	if out.PerPage <= 0 {
		out.PerPage = 50
	}
	out.PerPage = min(out.PerPage, 500)
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		l, total, err := tags.Item.Listar(ctx, tx, f.Q, f.Order == "desc", out.Page, out.PerPage)
		out.Items, out.Total = paraTagsItem(l), total
		return err
	})
	return
}

func (s *Service) SalvarTag(ctx context.Context, id uuid.UUID, in TagItemInput) (out TagItem, err error) {
	if err = perms.Require(ctx, editarTagsItem); err != nil {
		return
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		e, err := tags.Item.Salvar(ctx, tx, id, in.Nome, in.Cor)
		out = TagItem{ID: e.ID, Nome: e.Nome, Cor: e.Cor}
		return err
	})
	return
}

func (s *Service) ExcluirTag(ctx context.Context, id uuid.UUID) error {
	if err := perms.Require(ctx, editarTagsItem); err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error { return tags.Item.Excluir(ctx, tx, id) })
}

func (s *Service) TagsDoItem(ctx context.Context, id uuid.UUID) (out []TagItem, err error) {
	if err = perms.Require(ctx, "itens.produtos.ver"); err != nil {
		return
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		// a variação mostra as tags do produto pai
		if err := tx.QueryRow(ctx, `SELECT coalesce(pai_id,id) FROM itens WHERE id=$1 AND tipo='produto' AND deleted_at IS NULL`, id).Scan(&id); err != nil {
			return apperr.NotFound("Produto")
		}
		l, err := tags.Item.DoAlvo(ctx, tx, id)
		out = paraTagsItem(l)
		return err
	})
	return
}

func (s *Service) VincularTags(ctx context.Context, id uuid.UUID, in VinculosTagItem) (out []TagItem, err error) {
	if err = perms.Require(ctx, editarTagsItem); err != nil {
		return
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := confereProdutosTag(ctx, tx, []uuid.UUID{id}); err != nil {
			return err
		}
		l, err := tags.Item.Vincular(ctx, tx, id, in.Tags)
		out = paraTagsItem(l)
		return err
	})
	return
}

// TagsEmMassa acrescenta e/ou tira tags de vários produtos de uma vez e devolve quantos produtos foram tocados.
func (s *Service) TagsEmMassa(ctx context.Context, in TagsEmMassaItens) (int, error) {
	if err := perms.Require(ctx, editarTagsItem); err != nil {
		return 0, err
	}
	if len(in.Adicionar) == 0 && len(in.Retirar) == 0 {
		return 0, apperr.Invalid(map[string]string{"adicionar": "Escolha ao menos uma tag para acrescentar ou retirar."})
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := confereProdutosTag(ctx, tx, in.IDs); err != nil {
			return err
		}
		if len(in.Retirar) > 0 {
			if err := tags.Item.Existem(ctx, tx, in.Retirar); err != nil {
				return err
			}
			if err := tags.Item.Retirar(ctx, tx, in.IDs, in.Retirar); err != nil {
				return err
			}
		}
		if len(in.Adicionar) > 0 {
			return tags.Item.Acrescentar(ctx, tx, in.IDs, in.Adicionar)
		}
		return nil
	})
	return len(in.IDs), err
}
