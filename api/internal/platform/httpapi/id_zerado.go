package httpapi

import (
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/apperr"
)

// recusaIDZerado (ROB-144): num PUT ou PATCH, id zerado no caminho é 404. Nos services, uuid.Nil quer dizer «cadastrar»: sem isto,
// «alterar» criava um registro novo. Vale para todo parâmetro de caminho (o {id} do IDPath e os de sub-recurso, como {alt_id},
// {emb_id} e {regra_id}). Id de verdade, as leituras, as exclusões e o uuid.Nil que os POST passam ao service não mudam.
func recusaIDZerado(api huma.API) func(huma.Context, func(huma.Context)) {
	return func(ctx huma.Context, next func(huma.Context)) {
		if op := ctx.Operation(); op != nil && (op.Method == http.MethodPut || op.Method == http.MethodPatch) {
			for _, p := range op.Parameters {
				if p.In != "path" {
					continue
				}
				if id, err := uuid.Parse(ctx.Param(p.Name)); err == nil && id == uuid.Nil {
					_ = huma.WriteErr(api, ctx, http.StatusNotFound, apperr.NotFound("Registro").Error())
					return
				}
			}
		}
		next(ctx)
	}
}
