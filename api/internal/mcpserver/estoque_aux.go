package mcpserver

import (
	"cmp"
	"context"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/estoque"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/edicao"
)

type SalvarSituacaoCompraIn struct {
	edicao.Precondicao
	ID               string      `json:"id,omitempty" jsonschema:"id (uuid) da situação a editar; vazio: criar uma nova. Na edição, o campo não enviado mantém o valor atual"`
	Nome             string      `json:"nome" jsonschema:"nome da situação (até 40 caracteres)"`
	Cor              string      `json:"cor" jsonschema:"cinza, azul, verde, amarelo, laranja, vermelho ou roxo"`
	Padrao           *bool       `json:"padrao,omitempty" jsonschema:"torna esta a situação sugerida em toda compra nova (na criação, o padrão é não)"`
	ExibirListagem   *bool       `json:"exibir_listagem,omitempty" jsonschema:"se falso, as compras nesta situação não aparecem na lista (na criação, o padrão é aparecer)"`
	Lancamento       string      `json:"lancamento" jsonschema:"o que a situação lança: nao, estoque_financeiro, estoque ou financeiro"`
	PermiteEdicao    *bool       `json:"permite_edicao,omitempty" jsonschema:"se falso, a compra fica bloqueada nesta situação (na criação, o padrão é editável)"`
	GruposBloqueados []uuid.UUID `json:"grupos_bloqueados,omitempty" maxItems:"1000" jsonschema:"ids dos grupos de usuários que não podem alterar a situação de uma compra que esteja nela; lista vazia libera todos"`
}

// entradaSituacaoCompra é o que o service grava; atual nil = situação nova (valem os padrões dele).
func entradaSituacaoCompra(in SalvarSituacaoCompraIn, atual *estoque.SituacaoCompra) estoque.SituacaoCompraInput {
	var out estoque.SituacaoCompraInput
	if atual != nil {
		a := *atual
		out = estoque.SituacaoCompraInput{Padrao: a.Padrao, ExibirListagem: &a.ExibirListagem, PermiteEdicao: &a.PermiteEdicao,
			GruposBloqueados: a.GruposBloqueados}
		out.Versao = &a.AtualizadoEm
	}
	out.Versao = cmp.Or(in.Versao, out.Versao)
	out.Nome, out.Cor, out.Lancamento = in.Nome, in.Cor, in.Lancamento
	out.ExibirListagem = cmp.Or(in.ExibirListagem, out.ExibirListagem)
	out.PermiteEdicao = cmp.Or(in.PermiteEdicao, out.PermiteEdicao)
	veio(&out.Padrao, in.Padrao)
	if in.GruposBloqueados != nil {
		out.GruposBloqueados = in.GruposBloqueados
	}
	return out
}

type SalvarCentroCustoIn struct {
	edicao.Precondicao
	ID    string `json:"id,omitempty" jsonschema:"id (uuid) do centro de custo a editar; vazio: criar um novo"`
	Nome  string `json:"nome" jsonschema:"nome do centro de custo (até 60 caracteres)"`
	Ativo *bool  `json:"ativo,omitempty" jsonschema:"se pode ser selecionado em compras e lançamentos; vazio: ativo"`
}

type SalvarModeloEmailCompraIn struct {
	edicao.Precondicao
	Modelo  string `json:"modelo" jsonschema:"cotacao ou compra" mcpenum:"cotacao,compra"`
	Assunto string `json:"assunto" jsonschema:"assunto do e-mail (até 200 caracteres)"`
	Corpo   string `json:"corpo" jsonschema:"texto do e-mail; variáveis: [codigo], [data], [valor_total], [fornecedor], [empresa], [link], [prazo]"`
}

type SalvarConfigEstoqueIn struct {
	edicao.Precondicao
	Config estoque.ConfigEstoqueEntrada `json:"config" jsonschema:"as configurações de estoque completas (conforme retornado por obter_config_estoque); a gravação substitui tudo, menos transferencia_transito: se omitido, mantém o valor atual"`
}

type SalvarNumeracaoEstoqueIn struct {
	edicao.Precondicao
	Cotacoes       int64 `json:"cotacoes" minimum:"0" jsonschema:"último número de cotação usado na loja (o próximo é este mais um)"`
	Compras        int64 `json:"compras" minimum:"0" jsonschema:"último número de compra usado na loja"`
	Ajustes        int64 `json:"ajustes" minimum:"0" jsonschema:"último número de ajuste de estoque usado na loja"`
	Transferencias int64 `json:"transferencias" minimum:"0" jsonschema:"último número de transferência usado na loja"`
}

type AtualizarCompraIn struct {
	Tipo   string              `json:"tipo,omitempty" jsonschema:"produto (padrão) ou servico"`
	ID     string              `json:"id" jsonschema:"id (uuid) da compra (listar_compras)"`
	Compra estoque.CompraInput `json:"compra" jsonschema:"a compra inteira: substitui todos os dados. Em compra.versao, envie o atualizado_em lido em ver_compra para recusar alteração sobre uma compra já modificada"`
}

type TrocarSituacaoCompraIn struct {
	edicao.Precondicao
	ID            string `json:"id" jsonschema:"id (uuid) da compra (listar_compras)"`
	SituacaoID    string `json:"situacao_id" jsonschema:"id (uuid) da nova situação (listar_situacoes_compra); lança ou estorna estoque e financeiro conforme a situação"`
	CodigoGerente string `json:"codigo_gerente,omitempty" jsonschema:"código de gerente: libera o que excede o teto de compras no mês ou de pagamentos no dia (a chave de API não aceita)"`
}

type ExcluirComprasIn struct {
	IDs []uuid.UUID `json:"ids" maxItems:"1000" jsonschema:"ids (uuid) das compras a excluir (listar_compras); o estoque lançado é estornado"`
}

// addEstoqueAux: opções auxiliares do Estoque (situações de compra, centros de custo, modelos de e-mail, configurações e numeração)
// e as operações das compras (de produtos e de serviços) que faltavam (MCP-03). O mesmo estoque.Service das rotas HTTP: permissões,
// fechamento do período, alçada de aprovação e conferência de versão são as dele.
func addEstoqueAux(b *builder, d Deps) {
	b.em(acesso.IAEstoque)
	ro := &mcp.ToolAnnotations{ReadOnlyHint: true}
	def(b, &mcp.Tool{Name: "listar_situacoes_compra", Description: "Lista as situações de compra (e o que cada uma lança: estoque, financeiro, os dois ou nada), na ordem da tela, com a cor, a padrão, os grupos bloqueados e quantas compras usam cada uma.", Annotations: ro},
		func(ctx context.Context, _ struct{}) (ItensOut[estoque.SituacaoCompra], error) {
			l, err := d.Estoque.ListarSituacoes(ctx)
			return ItensOut[estoque.SituacaoCompra]{Itens: l}, err
		})
	def(b, &mcp.Tool{Name: "salvar_situacao_compra", Description: "Cria (sem id) ou edita uma situação de compra: nome, cor, padrão, o que lança (nao, estoque_financeiro, estoque, financeiro), se aparece na lista e se bloqueia a edição. Na edição, o campo não enviado mantém o valor atual; envie versao (atualizado_em) para recusar alteração sobre um registro que mudou. Requer escopo mcp:write.", Annotations: escrita},
		func(ctx context.Context, in SalvarSituacaoCompraIn) (estoque.SituacaoCompra, error) {
			id, err := uidDeRegistroOpcional(in.ID, "id")
			if err != nil {
				return estoque.SituacaoCompra{}, err
			}
			atual, err := gravada(id, func() ([]estoque.SituacaoCompra, error) { return d.Estoque.ListarSituacoes(ctx) },
				func(s estoque.SituacaoCompra) bool { return s.ID == id })
			if err != nil {
				return estoque.SituacaoCompra{}, err
			}
			return d.Estoque.SalvarSituacao(ctx, id, entradaSituacaoCompra(in, atual))
		})
	def(b, &mcp.Tool{Name: "excluir_situacao_compra", Description: "Exclui uma situação de compra (recusa a padrão e as que têm compras). Sem conferência de versão. Requer escopo mcp:write.", Annotations: destrutiva},
		func(ctx context.Context, in IDIn) (ExcluidoOut, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return ExcluidoOut{}, err
			}
			if err := d.Estoque.ExcluirSituacao(ctx, id); err != nil {
				return ExcluidoOut{}, err
			}
			return ExcluidoOut{Excluido: true, ID: in.ID}, nil
		})
	def(b, &mcp.Tool{Name: "ordenar_situacoes_compra", Description: "Define a ordem das situações de compra: envie os ids de todas, na nova ordem. Requer escopo mcp:write.", Annotations: escrita},
		func(ctx context.Context, in OrdemColecaoIn) (ItensOut[estoque.SituacaoCompra], error) {
			l, err := d.Estoque.OrdenarSituacoes(ctx, in.IDs, in.Precondicao())
			return ItensOut[estoque.SituacaoCompra]{Itens: l}, err
		})

	def(b, &mcp.Tool{Name: "listar_centros_custo", Description: "Lista os centros de custo da empresa (usados em compras e lançamentos), com ativo e atualizado_em.", Annotations: ro},
		func(ctx context.Context, _ struct{}) (ItensOut[estoque.CentroCusto], error) {
			l, err := d.Estoque.ListarCentrosCusto(ctx)
			return ItensOut[estoque.CentroCusto]{Itens: l}, err
		})
	def(b, &mcp.Tool{Name: "salvar_centro_custo", Description: "Cria (sem id) ou edita um centro de custo: nome e ativo. Na edição, envie versao (atualizado_em) para recusar alteração sobre um registro que mudou. Requer escopo mcp:write.", Annotations: escrita},
		func(ctx context.Context, in SalvarCentroCustoIn) (estoque.CentroCusto, error) {
			id, err := uidDeRegistroOpcional(in.ID, "id")
			if err != nil {
				return estoque.CentroCusto{}, err
			}
			return d.Estoque.SalvarCentroCusto(ctx, id, estoque.CentroCustoInput{Precondicao: in.Precondicao, Nome: in.Nome, Ativo: in.Ativo})
		})
	def(b, &mcp.Tool{Name: "excluir_centro_custo", Description: "Exclui um centro de custo (recusa se há compras ou lançamentos nele). Sem conferência de versão. Requer escopo mcp:write.", Annotations: destrutiva},
		func(ctx context.Context, in IDIn) (ExcluidoOut, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return ExcluidoOut{}, err
			}
			if err := d.Estoque.ExcluirCentroCusto(ctx, id); err != nil {
				return ExcluidoOut{}, err
			}
			return ExcluidoOut{Excluido: true, ID: in.ID}, nil
		})

	def(b, &mcp.Tool{Name: "listar_modelos_email_compra", Description: "Lista os modelos de e-mail de cotação e de compra (assunto e corpo, com as variáveis disponíveis).", Annotations: ro},
		func(ctx context.Context, _ struct{}) (ItensOut[estoque.ModeloEmail], error) {
			l, err := d.Estoque.ListarModelosEmail(ctx)
			return ItensOut[estoque.ModeloEmail]{Itens: l}, err
		})
	def(b, &mcp.Tool{Name: "salvar_modelo_email_compra", Description: "Edita o modelo de e-mail de cotacao ou de compra (assunto e corpo). Envie versao (atualizado_em) para recusar alteração sobre um modelo que mudou. Requer escopo mcp:write.", Annotations: escrita},
		func(ctx context.Context, in SalvarModeloEmailCompraIn) (estoque.ModeloEmail, error) {
			return d.Estoque.SalvarModeloEmail(ctx, in.Modelo, estoque.ModeloEmailInput{Precondicao: in.Precondicao, Assunto: in.Assunto, Corpo: in.Corpo})
		})

	def(b, &mcp.Tool{Name: "obter_config_estoque", Description: "Configurações de estoque da empresa: como a compra atualiza o custo, estoque negativo, controle de lote, localização, conferência cega por loja, rateio de frete, leitura do XML e colunas dos documentos.", Annotations: ro},
		func(ctx context.Context, _ struct{}) (estoque.Config, error) {
			return d.Estoque.ObterConfig(ctx)
		})
	def(b, &mcp.Tool{Name: "salvar_config_estoque", Description: "Salva as configurações de estoque (substitui tudo: parta do retorno de obter_config_estoque). Envie versao (atualizado_em) para recusar alteração sobre uma configuração já modificada. Requer escopo mcp:write.", Annotations: escrita},
		func(ctx context.Context, in SalvarConfigEstoqueIn) (estoque.Config, error) {
			return d.Estoque.SalvarConfig(ctx, in.Config, in.Versao)
		})
	def(b, &mcp.Tool{Name: "obter_numeracao_estoque", Description: "Último número usado de cotações, compras, ajustes e transferências na loja da chave.", Annotations: ro},
		func(ctx context.Context, _ struct{}) (estoque.Numeracao, error) {
			return d.Estoque.ObterNumeracao(ctx)
		})
	def(b, &mcp.Tool{Name: "salvar_numeracao_estoque", Description: "Define o último número usado de cotações, compras, ajustes e transferências na loja da chave (o próximo é este mais um; não pode andar para trás de um número já usado). Envie versao (atualizado_em) para recusar alteração sobre uma numeração que mudou. Requer escopo mcp:write.", Annotations: escrita},
		func(ctx context.Context, in SalvarNumeracaoEstoqueIn) (estoque.Numeracao, error) {
			return d.Estoque.SalvarNumeracao(ctx, estoque.Numeracao{Precondicao: in.Precondicao, Cotacoes: in.Cotacoes, Compras: in.Compras, Ajustes: in.Ajustes, Transferencias: in.Transferencias})
		})

	// Compras (de produtos e de serviços): o que lancar_compra, ver_compra e listar_compras ainda não faziam.
	def(b, &mcp.Tool{Name: "atualizar_compra", Description: "Atualiza uma compra (de produtos ou de serviços; tipo) substituindo todos os dados, como a tela: o estoque e o financeiro acompanham a situação, e o fechamento do período e a alçada de aprovação se aplicam como na tela. Para alterar apenas a situação, use trocar_situacao_compra. Requer escopo mcp:write.", Annotations: escrita},
		func(ctx context.Context, in AtualizarCompraIn) (estoque.Compra, error) {
			id, err := uidDeRegistro(in.ID)
			if err != nil {
				return estoque.Compra{}, err
			}
			return d.Estoque.AtualizarCompra(ctx, tipoCompra(in.Tipo), id, in.Compra)
		})
	conferirAntesDoPedido(b, "atualizar_compra", func(ctx context.Context, in AtualizarCompraIn) error {
		id, err := uidDeRegistro(in.ID)
		if err != nil {
			return nil // a ferramenta responde o erro de sempre
		}
		return d.Estoque.ConferirDescarte(acesso.MoldarParaIA(ctx), id, in.Compra)
	})
	def(b, &mcp.Tool{Name: "trocar_situacao_compra", Description: "Altera a situação de uma compra (aprovar, receber, cancelar…): lança ou estorna o estoque e o financeiro conforme a situação, com as mesmas regras da tela (fechamento do período, alçada de aprovação, grupos bloqueados). Envie versao (atualizado_em) para recusar alteração sobre uma compra já modificada. Requer escopo mcp:write.", Annotations: escrita},
		func(ctx context.Context, in TrocarSituacaoCompraIn) (estoque.Compra, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return estoque.Compra{}, err
			}
			sid, err := uid(in.SituacaoID, "situacao_id")
			if err != nil {
				return estoque.Compra{}, err
			}
			return d.Estoque.TrocarSituacao(ctx, id, sid, in.Versao, in.CodigoGerente)
		})
	def(b, &mcp.Tool{Name: "excluir_compras", Description: "Exclui compras (de produtos ou de serviços), estornando o estoque lançado. Informe de 1 a 100 ids; a operação falha inteira se algum id não existir ou for de outra empresa (nada é excluído). Recusa compra em período fechado. Sem conferência de versão. Requer escopo mcp:write.", Annotations: destrutiva},
		func(ctx context.Context, in ExcluirComprasIn) (AfetadosOut, error) {
			if len(in.IDs) == 0 || len(in.IDs) > 100 {
				return AfetadosOut{}, apperr.InvalidMsg("ids: informe de 1 a 100 compras")
			}
			n, err := d.Estoque.ExcluirCompras(ctx, in.IDs)
			return AfetadosOut{Afetados: n}, err
		})
	def(b, &mcp.Tool{Name: "eventos_compra", Description: "Histórico de uma compra (criação, edições, alterações de situação), do mais recente ao mais antigo.", Annotations: ro},
		func(ctx context.Context, in IDIn) (ItensComAvisoOut[audit.Evento], error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return ItensComAvisoOut[audit.Evento]{}, err
			}
			l, aviso, err := comAviso(ctx, func(ctx context.Context) ([]audit.Evento, error) { return d.Estoque.EventosCompra(ctx, id) })
			return ItensComAvisoOut[audit.Evento]{Itens: l, AvisoTeto: aviso}, err
		})
}
