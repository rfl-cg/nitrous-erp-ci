package mcpserver

import (
	"context"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/estoque"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/num"
)

// VerCompraIn é a entrada de ver_compra: o id e, se quiser, o tipo (MCP-46).
type VerCompraIn struct {
	ID   string `json:"id" jsonschema:"id (uuid) da compra (listar_compras)"`
	Tipo string `json:"tipo,omitempty" jsonschema:"produto ou servico: localiza apenas a compra deste tipo (a de outro tipo responde «não encontrada», como as rotas /compras-produtos e /compras-servicos); vazio: qualquer"`
}

// AtualizarCotacaoIn é a entrada de atualizar_cotacao.
type AtualizarCotacaoIn struct {
	ID      string               `json:"id" jsonschema:"id (uuid) da cotação (listar_cotacoes)"`
	Cotacao estoque.CotacaoInput `json:"cotacao" jsonschema:"a cotação inteira: substitui todos os dados. Em cotacao.versao, envie o atualizado_em lido em ver_cotacao para recusar alteração sobre uma cotação que mudou"`
}

// ExcluirCotacoesIn é a entrada de excluir_cotacoes.
type ExcluirCotacoesIn struct {
	IDs []uuid.UUID `json:"ids" maxItems:"1000" jsonschema:"ids (uuid) das cotações a excluir (listar_cotacoes), de 1 a 100"`
}

// EnviarCotacaoIn é a entrada de enviar_cotacao.
type EnviarCotacaoIn struct {
	ID           string      `json:"id" jsonschema:"id (uuid) da cotação (listar_cotacoes)"`
	Fornecedores []uuid.UUID `json:"fornecedores,omitempty" maxItems:"1000" jsonschema:"ids (uuid) dos fornecedores da cotação que recebem o e-mail; vazio: todos"`
}

// GerarComprasDaCotacaoIn é a entrada de gerar_compras_da_cotacao.
type GerarComprasDaCotacaoIn struct {
	ID                string `json:"id" jsonschema:"id (uuid) da cotação (listar_cotacoes)"`
	Modo              string `json:"modo" jsonschema:"fornecedor (todos os itens com a resposta de um fornecedor) ou melhor_preco (cada item com o menor preço cotado)"`
	FornecedorID      string `json:"fornecedor_id,omitempty" jsonschema:"id (uuid) do fornecedor da cotação; obrigatório no modo fornecedor"`
	ConfirmarEmEspera bool   `json:"confirmar_fornecedor_em_espera,omitempty" jsonschema:"confirma gerar compra de fornecedor em espera (bloqueado é sempre recusado)"`
}

// addEstoqueCotacoes: as operações das cotações e das compras de produtos que as ferramentas de addEstoque ainda não faziam (MCP-46).
// O mesmo estoque.Service das rotas HTTP: as permissões, as lojas e a conferência de versão são as dele.
func addEstoqueCotacoes(b *builder, d Deps) {
	b.em(acesso.IAEstoque)
	ro := &mcp.ToolAnnotations{ReadOnlyHint: true}
	escrita := &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}
	def(b, &mcp.Tool{Name: "atualizar_cotacao", Description: "Atualiza uma cotação (fornecedores e itens) substituindo todos os dados, como a tela. Não envia nada ao fornecedor: para isso, use enviar_cotacao. Requer escopo mcp:write e a permissão estoque.cotacoes.editar.", Annotations: escrita},
		func(ctx context.Context, in AtualizarCotacaoIn) (estoque.Cotacao, error) {
			id, err := uidDeRegistro(in.ID)
			if err != nil {
				return estoque.Cotacao{}, err
			}
			return d.Estoque.SalvarCotacao(ctx, id, in.Cotacao)
		})
	def(b, &mcp.Tool{Name: "excluir_cotacoes", Description: "Exclui cotações (os links dos fornecedores deixam de funcionar). Informe de 1 a 100 ids; devolve quantas foram excluídas (id que não existe é ignorado) e recusa tudo se alguma for de loja a que a chave não tem acesso. Requer escopo mcp:write e a permissão estoque.cotacoes.excluir.", Annotations: destrutiva},
		func(ctx context.Context, in ExcluirCotacoesIn) (AfetadosOut, error) {
			if len(in.IDs) == 0 || len(in.IDs) > 100 {
				return AfetadosOut{}, apperr.InvalidMsg("ids: informe de 1 a 100 cotações")
			}
			n, err := d.Estoque.ExcluirCotacoes(ctx, in.IDs)
			return AfetadosOut{Afetados: n}, err
		})
	def(b, &mcp.Tool{Name: "enviar_cotacao", Description: "Envia efetivamente, por e-mail, o link de resposta da cotação aos fornecedores da cotação (todos, ou apenas os de fornecedores). Há envio de e-mail externo: a chamada sempre aguarda a aprovação de uma pessoa na fila de aprovações, mesmo com a classe liberada. Com o envio de e-mail desligado na empresa, devolve apenas os links (sem_email). Requer escopo mcp:write e a permissão estoque.cotacoes.editar.", Annotations: escrita},
		func(ctx context.Context, in EnviarCotacaoIn) (estoque.EnvioCotacao, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return estoque.EnvioCotacao{}, err
			}
			return d.Estoque.EnviarCotacao(ctx, id, in.Fornecedores)
		})
	def(b, &mcp.Tool{Name: "gerar_compras_da_cotacao", Description: "Gera compra(s) em rascunho (situação que não lança estoque nem financeiro) a partir das respostas da cotação. modo: fornecedor (tudo com a resposta de fornecedor_id) ou melhor_preco (cada item com quem cobrou menos: uma compra por fornecedor). Fornecedor em espera só com confirmar_fornecedor_em_espera=true; fornecedor bloqueado é sempre recusado. Para gerar de uma sugestão de reposição use gerar_compras_reposicao. Requer escopo mcp:write e a permissão estoque.compras.criar.", Annotations: escrita},
		func(ctx context.Context, in GerarComprasDaCotacaoIn) (estoque.ComprasGeradas, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return estoque.ComprasGeradas{}, err
			}
			forn, err := uidPonteiro(in.FornecedorID, "fornecedor_id")
			if err != nil {
				return estoque.ComprasGeradas{}, err
			}
			return d.Estoque.GerarCompras(ctx, id, estoque.GerarCompraInput{Modo: in.Modo, FornecedorID: forn, ConfirmarEmEspera: in.ConfirmarEmEspera})
		})
	def(b, &mcp.Tool{Name: "ver_previsao_compra", Description: "Previsão de entrega de uma compra de produtos: a data prevista, se o fornecedor confirmou (e quem registrou), a observação, a data sugerida quando ainda não há previsão (prazo da cotação ou do fornecedor) e se está atrasada (dias de atraso). Para registrar use registrar_previsao_compra.", Annotations: ro},
		func(ctx context.Context, in IDIn) (estoque.PrevisaoCompra, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return estoque.PrevisaoCompra{}, err
			}
			return d.Estoque.PrevisaoDaCompra(ctx, id)
		})
	def(b, &mcp.Tool{Name: "listar_devolucoes_compra", Description: "Devoluções ao fornecedor já registradas de uma compra de produtos (histórico). O id é o da compra (ver_compra); para ver o que ainda é possível devolver use consultar_devolucao_compra.", Annotations: ro},
		func(ctx context.Context, in IDIn) (ItensOut[estoque.DevolucaoCompra], error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return ItensOut[estoque.DevolucaoCompra]{}, err
			}
			l, err := d.Estoque.DevolucoesDaCompra(ctx, id)
			return ItensOut[estoque.DevolucaoCompra]{Itens: l}, err
		})
}

// tipoCompraFiltro lê o tipo opcional de ver_compra: vazio = qualquer; produto e servico filtram; outro valor é erro (o service ignoraria).
func tipoCompraFiltro(t string) (string, error) {
	switch t {
	case "", "produto", "servico":
		return t, nil
	}
	return "", apperr.InvalidMsg("tipo: use produto ou servico (se omitido, qualquer)")
}
