package melhoria

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"nitrous/api/internal/platform/httpapi"
)

// Register expõe a tela «Melhorias» do console em /v1/plataforma/melhorias/*. Ficam sob /v1/plataforma, então só existem no host do
// console (soNoHostDoConsole) e só o dono passa: quem não é dono recebe 404, igual a uma rota que não existe.
func (c *Console) Register(api huma.API) {
	tag := []string{"Plataforma (dono)"}
	op := func(id, metodo, path, resumo string) huma.Operation {
		return huma.Operation{OperationID: id, Method: metodo, Path: "/plataforma/melhorias" + path, Summary: resumo, Tags: tag, Security: httpapi.Bearer}
	}
	huma.Register(api, op("plataforma-melhorias", http.MethodGet, "", "MEL-02: melhorias (issues do GitHub) com filtros por tipo, status e busca"),
		func(ctx context.Context, in *struct {
			Q      string `query:"q" doc:"Busca no título e no texto, ou o número da issue"`
			Tipo   string `query:"tipo" enum:"ideia,bug,sentry,outro," required:"false"`
			Status string `query:"status" enum:"nova,em_construcao,em_producao,fechada," required:"false"`
			Pagina int    `query:"pagina" default:"1" minimum:"1"`
			PorPag int    `query:"por_pagina" default:"25" minimum:"1" maximum:"100"`
		}) (*struct{ Body MelhoriaLista }, error) {
			l, err := c.Listar(ctx, Filtro{Q: in.Q, Tipo: in.Tipo, Status: in.Status, Pagina: in.Pagina, PorPag: in.PorPag})
			return &struct{ Body MelhoriaLista }{l}, httpapi.Err(ctx, err)
		})
	o := op("plataforma-melhoria-nova", http.MethodPost, "", "MEL-02: registrar uma ideia ou bug (gera uma issue no GitHub, com captura de tela opcional armazenada no servidor)")
	o.DefaultStatus = http.StatusCreated
	o.MaxBodyBytes = 5 << 20
	huma.Register(api, o, func(ctx context.Context, in *struct{ Body MelhoriaNova }) (*struct{ Body MelhoriaCriada }, error) {
		r, err := c.Criar(ctx, in.Body)
		return &struct{ Body MelhoriaCriada }{r}, httpapi.Err(ctx, err)
	})
	huma.Register(api, op("plataforma-melhoria", http.MethodGet, "/{numero}", "MEL-02: detalhe de uma melhoria, com texto e comentários (só leitura)"),
		func(ctx context.Context, in *struct {
			Numero int `path:"numero" minimum:"1"`
		}) (*struct{ Body MelhoriaDetalhe }, error) {
			d, err := c.Detalhe(ctx, in.Numero)
			return &struct{ Body MelhoriaDetalhe }{d}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("plataforma-melhoria-imagem", http.MethodGet, "/anexos/{nome}", "MEL-02: print ou áudio armazenado de uma melhoria ou ideia (somente o dono conectado)"),
		func(ctx context.Context, in *struct {
			Nome string `path:"nome" maxLength:"64"`
		}) (*struct {
			ContentType  string `header:"Content-Type"`
			XContentType string `header:"X-Content-Type-Options"`
			CacheControl string `header:"Cache-Control"`
			Disposition  string `header:"Content-Disposition"`
			Body         []byte
		}, error) {
			b, mime, err := c.Imagem(ctx, in.Nome)
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			return &struct {
				ContentType  string `header:"Content-Type"`
				XContentType string `header:"X-Content-Type-Options"`
				CacheControl string `header:"Cache-Control"`
				Disposition  string `header:"Content-Disposition"`
				Body         []byte
			}{mime, "nosniff", "private, max-age=3600", "inline", b}, nil
		})
}
