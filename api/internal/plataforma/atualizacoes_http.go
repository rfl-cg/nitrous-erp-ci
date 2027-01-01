package plataforma

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"nitrous/api/internal/platform/httpapi"
)

// registrarAtualizacoes expõe as rotas de atualizações disponíveis.
func (s *Service) registrarAtualizacoes(api huma.API) {
	huma.Register(api, opDono("plataforma-atualizacoes", http.MethodGet, "/atualizacoes", "CD-24: versões novas e falhas conhecidas do que o sistema utiliza"),
		func(ctx context.Context, in *struct {
			Filtro string `query:"filtro" enum:"seguranca,servidor,interface" doc:"Vazio = todas"`
			Pagina int    `query:"pagina" default:"1" minimum:"1"`
			PorPag int    `query:"por_pagina" default:"25" minimum:"1" maximum:"100"`
		}) (*struct{ Body AtualizacoesPagina }, error) {
			a, err := s.Atualizacoes(ctx, in.Filtro, in.Pagina, in.PorPag)
			return &struct{ Body AtualizacoesPagina }{a}, httpapi.Err(ctx, err)
		})
	huma.Register(api, opDono("plataforma-atualizacoes-pedir", http.MethodPost, "/atualizacoes/pedidos", "CD-24: abrir a issue do pedido de atualização de um componente (com motivo; vai para a auditoria)", http.StatusCreated),
		func(ctx context.Context, in *struct{ Body PedirAtualizacaoEntrada }) (*struct{ Body PedidoDeAtualizacao }, error) {
			p, err := s.PedirAtualizacao(ctx, in.Body)
			return &struct{ Body PedidoDeAtualizacao }{p}, httpapi.Err(ctx, err)
		})
}
