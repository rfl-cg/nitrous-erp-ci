package plataforma

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"nitrous/api/internal/platform/httpapi"
)

// registrarLotes expõe as rotas de lotes e publicações (só leitura).
func (s *Service) registrarLotes(api huma.API) {
	huma.Register(api, opDono("plataforma-lotes", http.MethodGet, "/lotes", "CD-23: quadro dos lotes em construção, revisão, teste e publicação"),
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body LotesPainel }, error) {
			p, err := s.Lotes(ctx)
			return &struct{ Body LotesPainel }{p}, httpapi.Err(ctx, err)
		})
	huma.Register(api, opDono("plataforma-publicacoes", http.MethodGet, "/publicacoes", "CD-23: histórico das versões publicadas"),
		func(ctx context.Context, in *struct {
			Pagina int `query:"pagina" default:"1" minimum:"1"`
			PorPag int `query:"por_pagina" default:"10" minimum:"1" maximum:"100"`
		}) (*struct{ Body PaginaPublicacoes }, error) {
			p, err := s.Publicacoes(ctx, in.Pagina, in.PorPag)
			return &struct{ Body PaginaPublicacoes }{p}, httpapi.Err(ctx, err)
		})
}
