package mcpserver

import (
	"context"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/comunicados"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/num"
)

type PublicarComunicadoIn struct {
	Titulo           string   `json:"titulo" jsonschema:"título do comunicado (até 200 caracteres)"`
	Texto            string   `json:"texto" jsonschema:"texto do comunicado (até 5000 caracteres)"`
	ExigeConfirmacao bool     `json:"exige_confirmacao,omitempty" jsonschema:"true = cada pessoa precisa confirmar a leitura"`
	Publico          string   `json:"publico" jsonschema:"todos, lojas, grupos ou pessoas"`
	AlvoIDs          []string `json:"alvo_ids,omitempty" maxItems:"500" jsonschema:"ids das lojas, dos grupos de acesso ou das pessoas, conforme o público (vazio com todos)"`
}

type ListarComunicadosIn struct {
	Gestao       bool   `json:"gestao,omitempty" jsonschema:"true = os comunicados da empresa com os números de leitura (exige comunicados.ver_todos); padrão: os que a pessoa dona da chave recebeu"`
	Arquivados   bool   `json:"arquivados,omitempty" jsonschema:"na gestão, apenas os arquivados"`
	Pendentes    bool   `json:"pendentes,omitempty" jsonschema:"entre os recebidos, apenas os em destaque (sem leitura ou confirmação)"`
	ComunicadoID string `json:"comunicado_id,omitempty" jsonschema:"com gestao=true, devolve também os usuários que leram e confirmaram este comunicado, com a data"`
	Pagina       int    `json:"pagina,omitempty" jsonschema:"página (começa em 1)"`
}

type ListarComunicadosOut struct {
	Recebidos *comunicados.PaginaComunicados[comunicados.ComunicadoRecebido] `json:"recebidos,omitempty"`
	Gestao    *comunicados.PaginaComunicados[comunicados.Comunicado]         `json:"gestao,omitempty"`
	Leituras  []comunicados.LeituraComunicado                                `json:"leituras,omitempty"`
}

// addComunicados (LX-12): agentes publicam e consultam comunicados pelo mesmo service da tela. Ler e confirmar é da sessão da pessoa.
func addComunicados(b *builder, d Deps) {
	b.em(acesso.IASistema)
	def(b, &mcp.Tool{Name: "listar_comunicados", Description: "Lista os comunicados do escritório para a equipe: os recebidos pelo dono da chave (padrão) ou, com gestao=true, os da empresa, com a quantidade de leituras e confirmações (e, com comunicado_id, os usuários e as datas). Confirmar a leitura é feito na tela.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, in ListarComunicadosIn) (ListarComunicadosOut, error) {
			f := comunicados.FiltroComunicados{Pendentes: in.Pendentes, Arquivados: in.Arquivados, Page: in.Pagina}
			if !in.Gestao {
				r, err := d.Comunicados.Recebidos(ctx, f)
				return ListarComunicadosOut{Recebidos: &r}, err
			}
			g, err := d.Comunicados.Gestao(ctx, f)
			if err != nil {
				return ListarComunicadosOut{}, err
			}
			out := ListarComunicadosOut{Gestao: &g}
			if in.ComunicadoID != "" {
				id, err := uid(in.ComunicadoID, "comunicado_id")
				if err != nil {
					return out, err
				}
				if out.Leituras, err = d.Comunicados.Leituras(ctx, id); err != nil {
					return out, err
				}
			}
			return out, nil
		})
	def(b, &mcp.Tool{Name: "publicar_comunicado", Description: "Publica um comunicado para a equipe: aparece no sino de cada usuário do público (e no push de quem o ativou). Escolha o público (todos, lojas, grupos ou pessoas) e, opcionalmente, exija a confirmação de leitura. Exige comunicados.publicar. O responsável pela publicação fica registrado e a equipe é avisada imediatamente.", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}},
		func(ctx context.Context, in PublicarComunicadoIn) (comunicados.Comunicado, error) {
			ids := make([]uuid.UUID, 0, len(in.AlvoIDs))
			for _, s := range in.AlvoIDs {
				id, err := uid(s, "alvo_ids")
				if err != nil {
					return comunicados.Comunicado{}, err
				}
				ids = append(ids, id)
			}
			return d.Comunicados.Publicar(ctx, comunicados.ComunicadoIn{Titulo: in.Titulo, Texto: in.Texto, ExigeConfirmacao: in.ExigeConfirmacao, Publico: in.Publico, AlvoIDs: ids})
		})
}
