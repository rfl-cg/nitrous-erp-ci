package mcpserver

import (
	"context"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/iam"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
)

type AtualizarLojaIn struct {
	ID     uuid.UUID       `json:"id" jsonschema:"id (uuid) da loja"`
	Campos *iam.LojaEdicao `json:"campos,omitempty" jsonschema:"objeto com versao: envie o atualizado_em lido no GET para evitar sobrescrever alterações de outra pessoa (409 se mudou). Sem o campo, mantém o comportamento anterior"`
	Nome   string          `json:"nome,omitempty" jsonschema:"nome da loja, quando não usa campos"`
	CNPJ   *string         `json:"cnpj,omitempty" jsonschema:"CNPJ da loja, quando não usa campos"`
	Ativo  *bool           `json:"ativo,omitempty" jsonschema:"false inativa a loja; true reativa (quando não usa campos)"`
}

type CriarLojaIn struct {
	Nome string `json:"nome" minLength:"2" maxLength:"120" jsonschema:"nome da loja (2 a 120 caracteres)"`
	CNPJ string `json:"cnpj,omitempty" jsonschema:"CNPJ da loja, com ou sem pontuação; vazio se a loja não tem CNPJ próprio"`
}

func addLojas(b *builder, d Deps) {
	b.em(acesso.IASistema)
	// MCP-49: a lista curta das lojas ativas que a chave enxerga (a mesma de GET /lojas); a lista de gestão traz também as inativas e o endereço.
	def(b, &mcp.Tool{Name: "listar_lojas", Description: "Lista as lojas ativas que a chave enxerga, com id, nome e CNPJ. Use para achar o id de uma loja; listar_lojas_gestao traz também as inativas e o endereço. Só leitura; sem parâmetros.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}}, func(ctx context.Context, _ struct{}) ([]iam.Loja, error) { return d.IAM.ListarLojas(ctx) })
	def(b, &mcp.Tool{Name: "listar_lojas_gestao", Description: "Lista lojas acessíveis, incluindo inativas e endereço.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}}, func(ctx context.Context, _ struct{}) ([]iam.LojaGestao, error) { return d.IAM.LojasGestao(ctx) })
	// MCP-49: o mesmo CriarLoja da rota POST /lojas, com a permissão config.lojas que o escopo mcp:write já levava; entra na fila de aprovação como atualizar_loja.
	def(b, &mcp.Tool{Name: "criar_loja", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}, Description: "Cria uma loja nova na empresa, com nome e CNPJ (opcional), A tabela de preço padrão passa a valer na loja. Quem aprova o pedido ganha acesso à loja nova; as demais pessoas recebem acesso pela tela de usuários. Exige config.lojas e sempre grava só depois da aprovação de uma pessoa."}, func(ctx context.Context, in CriarLojaIn) (iam.Loja, error) {
		return d.IAM.CriarLoja(ctx, iam.LojaInput{Nome: in.Nome, CNPJ: in.CNPJ})
	})
	def(b, &mcp.Tool{Name: "atualizar_loja", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}, Description: "Edita nome e CNPJ ou inativa/reativa uma loja. Envie campos com o nome e, para proteger contra edições simultâneas, copie atualizado_em de listar_lojas_gestao para campos.versao. Os campos na raiz continuam aceitos."}, func(ctx context.Context, in AtualizarLojaIn) (iam.Loja, error) {
		id, err := uidDeRegistro(in.ID)
		if err != nil {
			return iam.Loja{}, err
		}
		campos := iam.LojaEdicao{Nome: in.Nome, CNPJ: in.CNPJ, Ativo: in.Ativo}
		if in.Campos != nil {
			campos = *in.Campos
		}
		return d.IAM.AtualizarLoja(ctx, id, campos)
	})
	// MCP-49: o catálogo é o mesmo de GET /permissoes (estático, sem permissão própria); serve a quem usa sugerir_permissoes_grupo.
	def(b, &mcp.Tool{Name: "listar_permissoes", Description: "Lista o catálogo de permissões do sistema, por módulo, com a chave e o nome de cada uma. Só mostra o que existe, não quem tem cada permissão. Só leitura; sem parâmetros.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}}, func(_ context.Context, _ struct{}) ([]perms.ModuloPermissoes, error) {
		return perms.Catalogo, nil
	})
	def(b, &mcp.Tool{Name: "sugerir_permissoes_grupo", Description: "Sugere, com IA, as permissões de um grupo de acesso a partir da descrição do cargo. Só sugere: nada é salvo (quem aplica é uma pessoa, ao salvar o grupo). Só devolve permissões do catálogo que quem pede pode conceder.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}}, func(ctx context.Context, in iam.SugestaoPermissoesInput) (iam.SugestaoPermissoes, error) {
		return d.IAM.SugerirPermissoes(ctx, in)
	})
}

// addGrupoEconomico: leitura das empresas do grupo econômico da pessoa (EMP-02) e da gestão do grupo (MCP-36). Trocar de empresa,
// criar empresa, convidar, aceitar convite e revogar vínculo são da tela: mexem em identidade e acesso entre empresas.
func addGrupoEconomico(b *builder, d Deps) {
	b.em(acesso.IASistema)
	def(b, &mcp.Tool{Name: "gestao_grupo_economico", Description: "Mostra a gestão do grupo econômico da empresa atual: as empresas ativas da pessoa no grupo, quem do grupo tem acesso a esta empresa (vínculos, ativos ou revogados) e os convites ainda abertos. Somente leitura: convidar, aceitar, criar empresa e revogar acesso são feitos pela tela. Exige a sessão de uma pessoa administradora da empresa; chave de API é recusada.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}}, func(ctx context.Context, _ struct{}) (iam.VisaoGrupo, error) {
		return d.IAM.VisaoDoGrupo(ctx)
	})
	def(b, &mcp.Tool{Name: "listar_empresas_do_grupo", Description: "Lista as empresas do grupo econômico da pessoa logada (a empresa atual vem marcada). Só leitura: trocar de empresa abre outra sessão e é feito pela tela do Nitrous.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}}, func(ctx context.Context, _ struct{}) (iam.EmpresasGrupoOut, error) {
		return d.IAM.EmpresasDoGrupo(ctx)
	})
}

// addSessoes (SES-01): agentes só leem as sessões de quem os conectou; encerrar é da tela (o agente não derruba a própria pessoa).
func addSessoes(b *builder, d Deps) {
	b.em(acesso.IASistema)
	def(b, &mcp.Tool{Name: "listar_minhas_sessoes", Description: "Lista os aparelhos e as sessões abertas da pessoa logada (rótulo do aparelho, começo do IP, quando entrou e o último uso). Somente leitura.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, _ struct{}) (iam.SessoesAtivas, error) { return d.IAM.MinhasSessoes(ctx) })
}
