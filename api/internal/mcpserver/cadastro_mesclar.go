package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/num"
)

type DuplicadosCadastroIn struct {
	Papel  string `json:"papel" jsonschema:"cliente, fornecedor ou transportadora"`
	Limite int    `json:"limite,omitempty" jsonschema:"máximo de grupos (padrão 100, máximo 500)"`
}

type MesclarCadastrosIn struct {
	Papel     string            `json:"papel" jsonschema:"cliente, fornecedor ou transportadora"`
	DestinoID string            `json:"destino_id" jsonschema:"id do cadastro mantido"`
	OrigemID  string            `json:"origem_id" jsonschema:"id do cadastro absorvido: torna-se inativo e marcado como mesclado (não é excluído)"`
	Escolhas  map[string]string `json:"escolhas,omitempty" jsonschema:"campo para «origem» ou «destino»; sem escolha, prevalece o valor do destino e o do absorvido apenas preenche campos vazios. Campos: nome, razao_social, documento, rg, data_nascimento, ie, im, suframa, orgao_publico, responsavel, email, telefone, celular, fax, site, vendedor_id, limite_credito, aviso_venda, condicao_pagamento_id, observacoes"`
}

// addCadastroMescla: CAD-01. Achar cadastros repetidos (leitura) e mesclar dois (grava, sem desfazer, sempre com aprovação humana).
func addCadastroMescla(b *builder, d Deps) {
	b.em(acesso.IACadastros)
	def(b, &mcp.Tool{Name: "listar_duplicados_cadastro", Description: "Lista grupos de cadastros possivelmente duplicados (mesmo CPF/CNPJ, mesmo telefone ou nome parecido), para clientes, fornecedores ou transportadoras. Somente leitura: use ver_<papel> para comparar e mesclar_cadastros para mesclar.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, in DuplicadosCadastroIn) (cadastros.ListaDuplicados, error) {
			papel, err := papelDe(in.Papel)
			if err != nil {
				return cadastros.ListaDuplicados{}, err
			}
			return d.Cadastros.Duplicados(ctx, papel, in.Limite)
		})
	def(b, &mcp.Tool{Name: "mesclar_cadastros", Description: "Mescla o cadastro «origem» no «destino» (mantido): transfere pedidos, financeiro, notas, entregas e demais vínculos, junta contatos, endereços e etiquetas, e mantém o consentimento mais restritivo. A origem torna-se inativa (não é excluída) e a ação NÃO pode ser desfeita. Sempre exige aprovação de uma pessoa. Requer a permissão cadastros.mesclar e escopo mcp:write.", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(true)}},
		func(ctx context.Context, in MesclarCadastrosIn) (cadastros.MesclaResultado, error) {
			papel, err := papelDe(in.Papel)
			if err != nil {
				return cadastros.MesclaResultado{}, err
			}
			dest, err := uid(in.DestinoID, "destino_id")
			if err != nil {
				return cadastros.MesclaResultado{}, err
			}
			orig, err := uid(in.OrigemID, "origem_id")
			if err != nil {
				return cadastros.MesclaResultado{}, err
			}
			return d.Cadastros.Mesclar(ctx, papel, cadastros.MesclaEntrada{DestinoID: dest, OrigemID: orig, Escolhas: in.Escolhas})
		})
}
