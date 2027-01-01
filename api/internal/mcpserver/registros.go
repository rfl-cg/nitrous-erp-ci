package mcpserver

import (
	"context"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/registros"
)

// ListarRegistrosIn são os filtros da central de registros da empresa.
type ListarRegistrosIn struct {
	De        string `json:"de,omitempty" jsonschema:"AAAA-MM-DD (Brasília) ou instante RFC 3339; padrão: 24 horas antes do fim"`
	Ate       string `json:"ate,omitempty" jsonschema:"AAAA-MM-DD (inclui o dia) ou instante RFC 3339; padrão: agora"`
	Area      string `json:"area,omitempty" jsonschema:"vendas, cadastros, estoque, compras, financeiro, fiscal, integracoes, mensagens, ia, seguranca, tarefas ou outros"`
	Tipo      string `json:"tipo,omitempty" jsonschema:"alteracoes, acessos, integracoes ou tecnicos; vazio: todos"`
	Gravidade string `json:"gravidade,omitempty" jsonschema:"erro, aviso ou info; vazio: todas"`
	Codigo    string `json:"codigo,omitempty" jsonschema:"código da operação, identificador do objeto ou código da ação"`
	Q         string `json:"q,omitempty" jsonschema:"procura só em códigos e nomes de ação"`
	Cursor    string `json:"cursor,omitempty" jsonschema:"o campo proximo da resposta anterior"`
	Page      int    `json:"pagina,omitempty" jsonschema:"página (começa em 1)"`
	PerPage   int    `json:"por_pagina,omitempty" jsonschema:"até 100; padrão 50"`
}

// ObterRegistroIn aponta um registro da lista.
type ObterRegistroIn struct {
	Fonte string `json:"fonte" jsonschema:"o campo fonte do registro listado: alteracoes, acessos, integracoes, banco ou notas"`
	ID    string `json:"id" jsonschema:"o campo id do registro listado"`
}

// addRegistros (REG-03): o agente só lê, pelo mesmo service da API.
func addRegistros(b *builder, d Deps) {
	b.em(acesso.IASistema)
	def(b, &mcp.Tool{Name: "listar_registros", Description: "Lista os registros da empresa (alterações, acessos e integrações), mais recentes primeiro, com gravidade, área, ação, usuário e código da operação. Nunca traz o valor de antes e de depois nem o conteúdo de mensagens. Período máximo de 31 dias; padrão de 24 horas. Somente leitura. Exige a permissão de segurança da pessoa.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, in ListarRegistrosIn) (registros.PaginaRegistros, error) {
			return d.Registros.Listar(ctx, registros.FiltroRegistros{De: in.De, Ate: in.Ate, Area: in.Area, Tipo: in.Tipo, Gravidade: in.Gravidade,
				Codigo: in.Codigo, Q: in.Q, Cursor: in.Cursor, Page: in.Page, PerPage: in.PerPage})
		})
	def(b, &mcp.Tool{Name: "obter_registro", Description: "Um registro da empresa e, nas alterações, o valor de antes e de depois que o histórico do próprio cadastro mostra à pessoa (mesma permissão, loja e campos restritos). Somente leitura. Exige a permissão de consultar a central de registros.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, in ObterRegistroIn) (registros.DetalheRegistro, error) {
			id, err := uuid.Parse(in.ID)
			if err != nil {
				return registros.DetalheRegistro{}, apperr.NotFound("registro")
			}
			return d.Registros.Obter(ctx, in.Fonte, id)
		})
}
