package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/equipes"
	"nitrous/api/internal/platform/acesso"
)

type ListarEquipesIn struct {
	GeridaPor string `json:"gerida_por,omitempty" jsonschema:"id (uuid) de um usuário: devolve apenas as equipes que ele gerencia, direta ou por uma equipe de cima. Omitido = todas as equipes"`
}

type ObterEquipeIn struct {
	ID string `json:"id" jsonschema:"id (uuid) da equipe, de listar_equipes"`
}

// addEquipes (PERM-04): agentes só leem a árvore de equipes. Criar, mover, excluir e pôr gente nas equipes decide quem alcança quem
// no escopo «equipe» das permissões (permissoes-v2 §21): é da tela, nunca de um agente.
func addEquipes(b *builder, d Deps) {
	b.em(acesso.IASistema)
	ro := &mcp.ToolAnnotations{ReadOnlyHint: true}
	def(b, &mcp.Tool{Name: "listar_equipes", Description: "Lista as equipes da empresa (árvore plana: id, nome, loja, equipe de cima, ativa, quantos membros e os supervisores). Com gerida_por, apenas as que o usuário gerencia, direta ou por uma equipe de cima. Somente leitura. Exige config.equipes.ver (o escopo mcp:read a leva) ou config.equipes.", Annotations: ro},
		func(ctx context.Context, in ListarEquipesIn) ([]equipes.Equipe, error) {
			gerida, err := uidPonteiro(in.GeridaPor, "gerida_por")
			if err != nil {
				return nil, err
			}
			return d.Equipes.Listar(ctx, gerida)
		})
	def(b, &mcp.Tool{Name: "obter_equipe", Description: "Mostra uma equipe com os integrantes (membros e supervisores, com a vigência de cada um). Somente leitura. Exige config.equipes.ver (o escopo mcp:read a leva) ou config.equipes.", Annotations: ro},
		func(ctx context.Context, in ObterEquipeIn) (equipes.EquipeDetalhe, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return equipes.EquipeDetalhe{}, err
			}
			return d.Equipes.Obter(ctx, id)
		})
}
