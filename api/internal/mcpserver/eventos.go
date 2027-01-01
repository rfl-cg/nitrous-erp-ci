package mcpserver

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/eventos"
)

type ListarEventosIn struct {
	Tipo       string `json:"tipo,omitempty" jsonschema:"tipo completo (venda.criada) ou apenas o grupo (venda)"`
	Agregado   string `json:"agregado,omitempty" jsonschema:"ex.: pedido, nota_fiscal, lancamento"`
	AgregadoID string `json:"agregado_id,omitempty" jsonschema:"id (uuid) do registro (pedido, nota, lançamento…)"`
	Apos       int64  `json:"apos,omitempty" jsonschema:"apenas eventos com seq maior que este (leitura incremental)"`
	Pagina     int    `json:"pagina,omitempty" jsonschema:"página (começa em 1)"`
}

// O esquema de saída do MCP não aceita json.RawMessage (vira "array de bytes"): a carga sai como objeto.
type EventoMCP struct {
	ID         uuid.UUID      `json:"id"`
	Seq        int64          `json:"seq"`
	Tipo       string         `json:"tipo"`
	Versao     int            `json:"versao"`
	Agregado   string         `json:"agregado"`
	AgregadoID uuid.UUID      `json:"agregado_id"`
	LojaID     *uuid.UUID     `json:"loja_id,omitempty"`
	AtorTipo   string         `json:"ator_tipo,omitempty"`
	AtorNome   string         `json:"ator_nome,omitempty"`
	Canal      string         `json:"canal"`
	Carga      map[string]any `json:"carga"`
	OcorridoEm time.Time      `json:"ocorrido_em"`
}

type PaginaEventosMCP struct {
	Items   []EventoMCP `json:"items"`
	Total   int         `json:"total"`
	Page    int         `json:"page"`
	PerPage int         `json:"per_page"`
}

// CatalogoEventosOut: o MCP exige objeto na saída estruturada, então a lista do HTTP sai em {itens: [...]}.
type CatalogoEventosOut struct {
	Itens []eventos.TipoEvento `json:"itens"`
}

func addEventos(b *builder, d Deps) {
	b.em(acesso.IASistema)
	def(b, &mcp.Tool{Name: "catalogo_eventos", Description: "Lista todos os tipos de evento que o sistema publica (venda.criada, nota_fiscal.autorizada…), cada um com o agregado, a versão do formato, a descrição e os campos da carga. Use antes de listar_eventos para saber que tipos existem e filtrar pelo tipo certo. Somente leitura. Exige a permissão config.eventos.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, _ struct{}) (CatalogoEventosOut, error) {
			itens, err := d.Eventos.Tipos(ctx)
			return CatalogoEventosOut{Itens: itens}, err
		})
	def(b, &mcp.Tool{Name: "listar_eventos", Description: "Lista os eventos do sistema (venda criada, nota autorizada, pagamento baixado, estoque abaixo do mínimo…), do mais recente para o mais antigo, 25 por página. Cada evento traz tipo, agregado, ator e uma carga com os ids e dados principais. Use apos para ler apenas os novos.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, in ListarEventosIn) (PaginaEventosMCP, error) {
			f := eventos.Filtro{Tipo: in.Tipo, Agregado: in.Agregado, Apos: in.Apos, Page: in.Pagina, PerPage: 25}
			if in.AgregadoID != "" {
				id, err := uid(in.AgregadoID, "agregado_id")
				if err != nil {
					return PaginaEventosMCP{}, err
				}
				f.AgregadoID = id
			}
			p, err := d.Eventos.Listar(ctx, f)
			if err != nil {
				return PaginaEventosMCP{}, err
			}
			out := PaginaEventosMCP{Items: make([]EventoMCP, 0, len(p.Items)), Total: p.Total, Page: p.Page, PerPage: p.PerPage}
			for _, e := range p.Items {
				carga := map[string]any{}
				_ = json.Unmarshal(e.Carga, &carga)
				out.Items = append(out.Items, EventoMCP{ID: e.ID, Seq: e.Seq, Tipo: e.Tipo, Versao: e.Versao, Agregado: e.Agregado, AgregadoID: e.AgregadoID,
					LojaID: e.LojaID, AtorTipo: e.AtorTipo, AtorNome: e.AtorNome, Canal: e.Canal, Carga: carga, OcorridoEm: e.OcorridoEm})
			}
			return out, nil
		})
}
