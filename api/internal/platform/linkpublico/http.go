package linkpublico

import (
	"context"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/httpapi"
)

type linkFornecedorPath struct {
	ID           string `path:"id" format:"uuid"`
	FornecedorID string `path:"fornecedor_id" format:"uuid"`
}

// Register põe na API o link de cada documento registrado (ver, gerar e cancelar) e os prazos.
func (s *Servico) Register(api huma.API) {
	tag := []string{"Validade de links"}
	op := func(id, method, path, summary string) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: path, Summary: summary, Tags: tag, Security: httpapi.Bearer}
	}
	huma.Register(api, op("ler-validade-links", http.MethodGet, "/configuracoes/links-publicos", "Ver a validade dos links públicos, por tipo"),
		func(ctx context.Context, _ *httpapi.Empty) (*httpapi.Corpo[ValidadeLinks], error) {
			resultado, err := s.Validades(ctx)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, op("salvar-validade-links", http.MethodPut, "/configuracoes/links-publicos", "Alterar a validade dos links públicos (vale para os próximos envios)"),
		func(ctx context.Context, in *httpapi.Corpo[ValidadeLinks]) (*httpapi.Corpo[ValidadeLinks], error) {
			resultado, err := s.SalvarValidades(ctx, in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	for _, a := range s.alvos {
		nome, caminho := a.Nome, a.Caminho+"/link"
		sufixo := strings.ReplaceAll(nome, "_", "-")
		rotulo := a.Rotulo
		if strings.Contains(caminho, "{fornecedor_id}") {
			registrarLink(api, op, sufixo, caminho, rotulo, a.SemGerar, s, nome, func(in *linkFornecedorPath) (uuid.UUID, uuid.UUID) {
				return uuid.MustParse(in.ID), uuid.MustParse(in.FornecedorID)
			})
			continue
		}
		registrarLink(api, op, sufixo, caminho, rotulo, a.SemGerar, s, nome, func(in *httpapi.IDPath) (uuid.UUID, uuid.UUID) {
			return uuid.MustParse(in.ID), uuid.Nil
		})
	}
}

func registrarLink[I any](api huma.API, op func(id, method, path, summary string) huma.Operation, sufixo, caminho, rotulo string,
	semGerar bool, s *Servico, nome string, ids func(*I) (uuid.UUID, uuid.UUID)) {
	rota := func(acao, method, summary string, f func(context.Context, string, uuid.UUID, uuid.UUID) (LinkPublico, error)) {
		huma.Register(api, op(acao+"-link-"+sufixo, method, caminho, summary), func(ctx context.Context, in *I) (*httpapi.Corpo[LinkPublico], error) {
			id, sub := ids(in)
			resultado, err := f(ctx, nome, id, sub)
			return httpapi.Ok(ctx, resultado, err)
		})
	}
	rota("ver", http.MethodGet, "Ver o link público ("+rotulo+") e até quando vale", s.Ver)
	rota("cancelar", http.MethodDelete, "Cancelar o link público ("+rotulo+"): deixa de funcionar imediatamente", s.Cancelar)
	if !semGerar {
		rota("gerar", http.MethodPost, "Gerar um link público novo ("+rotulo+"); o anterior deixa de abrir", s.Gerar)
	}
}
