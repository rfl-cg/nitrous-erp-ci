package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/notificacoes"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/num"
)

type ListarNotificacoesIn struct {
	Categoria   string `json:"categoria,omitempty" jsonschema:"fiscal, estoque, financeiro, compras, vendas ou sistema (vazio: todas)"`
	Importancia string `json:"importancia,omitempty" jsonschema:"critica, atencao ou info"`
	LojaID      string `json:"loja_id,omitempty" jsonschema:"id (uuid) da loja (vazio: todas as lojas a que a chave tem acesso)"`
	Lida        string `json:"lida,omitempty" jsonschema:"nao = apenas as não lidas; sim = apenas as lidas"`
	Busca       string `json:"busca,omitempty" jsonschema:"procura no título e no texto"`
	De          string `json:"de,omitempty" jsonschema:"AAAA-MM-DD"`
	Ate         string `json:"ate,omitempty" jsonschema:"AAAA-MM-DD"`
	Pagina      int    `json:"pagina,omitempty" jsonschema:"página (começa em 1)"`
}

type NotificacoesNaoLidasOut struct {
	NaoLidas int `json:"nao_lidas" jsonschema:"até 100"`
}

type PessoasMencaoIn struct {
	Entidade string `json:"entidade" jsonschema:"pedido (venda ou orçamento) ou lancamento (conta a pagar ou a receber)"`
	ID       string `json:"id" jsonschema:"id (uuid) do registro anotado"`
}

type PessoasMencaoOut struct {
	Pessoas []notificacoes.PessoaMencionavel `json:"pessoas"`
}

type SalvarPreferenciasNotificacaoIn struct {
	Avisos []notificacoes.NotificacaoPreferenciaIn `json:"avisos" maxItems:"500" jsonschema:"tipos de aviso a alterar: aviso (chave), sino (sempre true: o sino não é alterado por esta ferramenta) e email (só nunca; na_hora e resumo só na tela de preferências)"`
}

type PreferenciasNotificacaoOut struct {
	Avisos []notificacoes.NotificacaoPreferencia `json:"avisos"`
}

// addNotificacoes (W-02): agentes leem os avisos do sino da pessoa dona da chave, só dos tipos que as permissões da chave
// liberam. Marcar como lido é só da sessão da pessoa, na tela.
func addNotificacoes(b *builder, d Deps) {
	b.em(acesso.IASistema)
	def(b, &mcp.Tool{Name: "listar_notificacoes", Description: "Lista os avisos do sino do ERP do dono da chave (não lidos primeiro, mantidos por 90 dias): nota rejeitada, estoque abaixo do mínimo, conta vencida, certificado vencendo, aprovação pedida e outros. Apenas os tipos que a chave pode ver e apenas as lojas a que o usuário tem acesso. Marcar como lido é feito na tela.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, in ListarNotificacoesIn) (notificacoes.NotificacaoPagina, error) {
			return d.Notificacoes.Listar(ctx, notificacoes.NotificacaoFiltro{Categoria: in.Categoria, Importancia: in.Importancia, LojaID: in.LojaID, Lida: in.Lida,
				Busca: in.Busca, De: in.De, Ate: in.Ate, Page: in.Pagina})
		})
	def(b, &mcp.Tool{Name: "contar_notificacoes_nao_lidas", Description: "Informa a quantidade de avisos não lidos do dono da chave no sino (até 100).", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, _ struct{}) (NotificacoesNaoLidasOut, error) {
			n, err := d.Notificacoes.NaoLidas(ctx)
			return NotificacoesNaoLidasOut{n}, err
		})
	def(b, &mcp.Tool{Name: "pessoas_para_mencionar", Description: "Lista quem pode ser citado com @ nas anotações de uma venda, orçamento ou conta: apenas quem pode abrir o registro, exceto o próprio usuário. Os ids são usados em mencoes de anotar_pedido e anotar_lancamento; o usuário citado recebe um aviso no sino.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, in PessoasMencaoIn) (PessoasMencaoOut, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return PessoasMencaoOut{}, err
			}
			out, err := d.Notificacoes.PessoasMencionaveis(ctx, in.Entidade, id)
			return PessoasMencaoOut{out}, err
		})
	def(b, &mcp.Tool{Name: "ler_preferencias_notificacao", Description: "Lê as preferências de aviso do dono da chave: por tipo de aviso que a permissão libera, se é exibido no sino e se é enviado por e-mail (nunca, na_hora ou resumo diário às 08:00). O e-mail é enviado apenas para o endereço confirmado da conta; o padrão é nunca.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, _ struct{}) (PreferenciasNotificacaoOut, error) {
			out, err := d.Notificacoes.Preferencias(ctx)
			return PreferenciasNotificacaoOut{out}, err
		})
	def(b, &mcp.Tool{Name: "salvar_preferencias_notificacao", Description: "Desativa a entrega por e-mail (email = nunca) de avisos do dono da chave. Não ativa o e-mail (na_hora e resumo apenas na tela de preferências) nem altera o sino (envie sino = true). Apenas tipos que a permissão libera.", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false), IdempotentHint: true}},
		func(ctx context.Context, in SalvarPreferenciasNotificacaoIn) (PreferenciasNotificacaoOut, error) {
			out, err := d.Notificacoes.DesligarEmailPorChave(ctx, in.Avisos)
			return PreferenciasNotificacaoOut{out}, err
		})
}
