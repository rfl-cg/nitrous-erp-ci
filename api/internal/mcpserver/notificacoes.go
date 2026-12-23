package mcpserver

import (
	"context"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/notificacoes"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/num"
)

type ListarNotificacoesIn struct {
	Categoria   string `json:"categoria,omitempty" jsonschema:"fiscal, estoque, financeiro, compras, vendas ou sistema (vazio = todas)"`
	Importancia string `json:"importancia,omitempty" jsonschema:"critica, atencao ou info"`
	LojaID      string `json:"loja_id,omitempty" jsonschema:"id (uuid) da loja (vazio = todas as lojas a que a chave tem acesso)"`
	Lida        string `json:"lida,omitempty" jsonschema:"nao = só as não lidas; sim = só as lidas"`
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
	Avisos []notificacoes.NotificacaoPreferenciaIn `json:"avisos" maxItems:"500" jsonschema:"tipos de aviso a mudar: aviso (chave), sino (sempre true: o sino não é alterado por aqui) e email (só nunca; na_hora e resumo só na tela de preferências)"`
}

type PreferenciasNotificacaoOut struct {
	Avisos []notificacoes.NotificacaoPreferencia `json:"avisos"`
}

// addNotificacoes (W-02): agentes leem os avisos do sino da pessoa dona da chave, só dos tipos que as permissões da chave
// liberam. Marcar como lido é só da sessão da pessoa, na tela.
func addNotificacoes(b *builder, d Deps) {
	b.em(acesso.IASistema)
	def(b, &mcp.Tool{Name: "listar_notificacoes", Description: "Lista os avisos do sino do ERP da pessoa dona da chave (não lidos primeiro, guardados por 90 dias): nota rejeitada, estoque abaixo do mínimo, conta vencida, certificado vencendo, aprovação pedida e outros. Só os tipos que a chave pode ver e só as lojas a que a pessoa tem acesso. Marcar como lido é feito na tela.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, in ListarNotificacoesIn) (notificacoes.NotificacaoPagina, error) {
			return d.Notificacoes.Listar(ctx, notificacoes.NotificacaoFiltro{Categoria: in.Categoria, Importancia: in.Importancia, LojaID: in.LojaID, Lida: in.Lida,
				Busca: in.Busca, De: in.De, Ate: in.Ate, Page: in.Pagina})
		})
	def(b, &mcp.Tool{Name: "contar_notificacoes_nao_lidas", Description: "Diz quantos avisos não lidos a pessoa dona da chave tem no sino (até 100).", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, _ struct{}) (NotificacoesNaoLidasOut, error) {
			n, err := d.Notificacoes.NaoLidas(ctx)
			return NotificacoesNaoLidasOut{n}, err
		})
	def(b, &mcp.Tool{Name: "pessoas_para_mencionar", Description: "Lista quem pode ser citado com @ nas anotações de uma venda, orçamento ou conta: só quem consegue abrir o registro, menos a própria pessoa. Os ids vão em mencoes de anotar_pedido e anotar_lancamento; quem é citado recebe um aviso no sino.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, in PessoasMencaoIn) (PessoasMencaoOut, error) {
			id, err := uuid.Parse(in.ID)
			if err != nil {
				return PessoasMencaoOut{}, apperr.Invalid(map[string]string{"id": "Informe um id válido."})
			}
			out, err := d.Notificacoes.PessoasMencionaveis(ctx, in.Entidade, id)
			return PessoasMencaoOut{out}, err
		})
	def(b, &mcp.Tool{Name: "ler_preferencias_notificacao", Description: "Lê as preferências de aviso da pessoa dona da chave: por tipo de aviso que a permissão libera, se vai ao sino e se vai por e-mail (nunca, na_hora ou resumo diário às 08:00). O e-mail só vai para o endereço confirmado da conta; o padrão é nunca.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, _ struct{}) (PreferenciasNotificacaoOut, error) {
			out, err := d.Notificacoes.Preferencias(ctx)
			return PreferenciasNotificacaoOut{out}, err
		})
	def(b, &mcp.Tool{Name: "salvar_preferencias_notificacao", Description: "Desliga a entrega por e-mail (email = nunca) de avisos da pessoa dona da chave. Não liga o e-mail (na_hora e resumo só na tela de preferências) nem mexe no sino (mande sino = true). Só tipos que a permissão libera.", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false), IdempotentHint: true}},
		func(ctx context.Context, in SalvarPreferenciasNotificacaoIn) (PreferenciasNotificacaoOut, error) {
			out, err := d.Notificacoes.DesligarEmailPorChave(ctx, in.Avisos)
			return PreferenciasNotificacaoOut{out}, err
		})
}
