package marketing

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/tags"
)

const verEtiquetas = verCliente + "|marketing.promocoes.ver|marketing.promocoes.editar"

type EtiquetaCliente struct {
	ID   uuid.UUID `json:"id"`
	Nome string    `json:"nome"`
}

type NomeEtiquetaCliente struct {
	Nome string `json:"nome" minLength:"1" maxLength:"80" jsonschema:"nome da etiqueta"`
}

type VinculosEtiquetaCliente struct {
	Etiquetas []uuid.UUID `json:"etiquetas" maxItems:"100" jsonschema:"ids (uuid) das etiquetas a vincular"`
}

// As regras de etiqueta (nome único sem caixa, vínculo, limite) moram no motor `tags.Cliente`, o mesmo das tags de produto (TAG-01).
func paraEtiquetasCliente(l []tags.Etiqueta) []EtiquetaCliente {
	out := make([]EtiquetaCliente, len(l))
	for i, e := range l {
		out[i] = EtiquetaCliente{ID: e.ID, Nome: e.Nome}
	}
	return out
}

func (s *Service) Etiquetas(ctx context.Context, f httpapi.ListParams) (out httpapi.Page[EtiquetaCliente], err error) {
	if err = perms.Require(ctx, verEtiquetas); err != nil {
		return
	}
	j := paginaJanela(f)
	out.Page, out.PerPage = j.Page, j.Per
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		l, total, err := tags.Cliente.Listar(ctx, tx, f.Q, f.Order == "desc", out.Page, out.PerPage)
		out.Items, out.Total = paraEtiquetasCliente(l), total
		return err
	})
	return
}

func (s *Service) SalvarEtiqueta(ctx context.Context, id uuid.UUID, in NomeEtiquetaCliente) (out EtiquetaCliente, err error) {
	if err = perms.Require(ctx, editarCliente); err != nil {
		return
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		e, err := tags.Cliente.Salvar(ctx, tx, id, in.Nome, nil)
		out = EtiquetaCliente{ID: e.ID, Nome: e.Nome}
		return err
	})
	return
}

func (s *Service) ExcluirEtiqueta(ctx context.Context, id uuid.UUID) error {
	if err := perms.Require(ctx, editarCliente); err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error { return tags.Cliente.Excluir(ctx, tx, id) })
}

func (s *Service) EtiquetasDoCliente(ctx context.Context, id uuid.UUID) (out []EtiquetaCliente, err error) {
	if err = perms.Require(ctx, verCliente); err != nil {
		return
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := confereCliente(ctx, tx, id, false); err != nil {
			return err
		}
		l, err := tags.Cliente.DoAlvo(ctx, tx, id)
		out = paraEtiquetasCliente(l)
		return err
	})
	return
}

func (s *Service) VincularEtiquetas(ctx context.Context, id uuid.UUID, in VinculosEtiquetaCliente) (out []EtiquetaCliente, err error) {
	if err = perms.Require(ctx, editarCliente); err != nil {
		return
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := confereCliente(ctx, tx, id, true); err != nil {
			return err
		}
		l, err := tags.Cliente.Vincular(ctx, tx, id, in.Etiquetas)
		out = paraEtiquetasCliente(l)
		return err
	})
	return
}

// paginaJanela é a janela das listas de marketing: padrão 50; acima de 500 vira 500 (não o padrão).
func paginaJanela(f httpapi.ListParams) db.Janela {
	return db.NovaJanela(f.Page, min(f.PerPage, 500), 50, 0)
}
