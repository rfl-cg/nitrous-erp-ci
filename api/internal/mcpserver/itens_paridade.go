package mcpserver

import (
	"context"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/itens"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/edicao"
	"nitrous/api/internal/platform/httpapi"
)

// MCP-56: Itens (produtos, serviços, compras de produtos, tags e reajuste de preços) passa à paridade por operação. As ferramentas daqui chamam o
// mesmo itens.Service das rotas HTTP: permissões, loja, versão e o custo escondido de quem não tem relatorios.custos.ver (ocultarCustos) são os dele.
// Uma ferramenta serve a produto e a serviço (campo tipo), como ver_ e criar_ já fazem. Excluir um item e desfazer um reajuste só passam pela fila de
// aprovação (soPelaAprovacao, como o Pix da cobrança). Ficam fora do agente, com o motivo em mcpparidade/dominios_test.go, a importação de planilha,
// o envio de foto (arquivo binário) e as exportações em xlsx/csv.

type ItemTipoIDIn struct {
	Tipo string `json:"tipo" jsonschema:"produto ou servico"`
	ID   string `json:"id" jsonschema:"id (uuid) do produto ou do serviço (buscar_produtos ou buscar_servicos)"`
}

type ResumoItensIn struct {
	Tipo   string `json:"tipo" jsonschema:"produto ou servico"`
	LojaID string `json:"loja_id,omitempty" jsonschema:"id (uuid) da loja; vazio: todas as lojas a que a chave tem acesso"`
}

type ItemParaOperacaoIn struct {
	Tipo     string `json:"tipo" jsonschema:"produto ou servico; ajuste e transferencia aplicam-se apenas a produto"`
	ID       string `json:"id" jsonschema:"id (uuid) do produto ou do serviço"`
	Operacao string `json:"operacao" jsonschema:"compra, ajuste ou transferencia"`
}

type SugerirItensIn struct {
	Busca  string `json:"busca" jsonschema:"nome, código interno ou código de barras (produtos com variações e serviços)"`
	Limite int    `json:"limite,omitempty" jsonschema:"quantas sugestões (1 a 50; padrão 15)"`
	Modo   string `json:"modo,omitempty" jsonschema:"qualquer (basta uma palavra; padrão) ou todas (exige todas as palavras, em qualquer ordem)"`
	Uso    string `json:"uso,omitempty" jsonschema:"onde a busca será usada: compra ou venda (vazio: qualquer). O código de embalagem de outro uso localiza o produto, mas sem a embalagem"`
	IDs    string `json:"ids,omitempty" jsonschema:"confere só estes itens (ids separados por vírgula, até 50): voltam os que continuam ativos e selecionáveis; o limite não se aplica"`
}

type GerarCodigoItemIn struct {
	Tipo string `json:"tipo,omitempty" jsonschema:"interno (código do produto; padrão) ou barras (EAN-13 de uso interno)"`
}

type CodigoGeradoOut struct {
	Codigo string `json:"codigo" jsonschema:"o código novo, livre na empresa"`
}

type ItensParaEtiquetaIn struct {
	BuscarItensIn
	TabelaID string `json:"tabela_id,omitempty" jsonschema:"id (uuid) da tabela de preço do valor impresso (vazio: a padrão)"`
}

type ReajustesIn struct {
	Pagina int `json:"pagina,omitempty" jsonschema:"página (1 = primeira; 25 por página)"`
}

type ReajusteIDIn struct {
	ID string `json:"id" jsonschema:"id (uuid) do reajuste (listar_reajustes_preco)"`
}

type AcaoEmMassaServicosIn struct {
	IDs     []string `json:"ids" maxItems:"1000" jsonschema:"ids (uuid) dos serviços, de 1 a 200 por chamada"`
	Acao    string   `json:"acao" jsonschema:"ativar, inativar, trocar_grupo ou excluir (excluir é classificado como risco alto na fila de aprovação); ajustar aplica-se apenas a produtos"`
	GrupoID string   `json:"grupo_id,omitempty" jsonschema:"trocar_grupo: id do grupo; vazio remove o grupo"`
}

type TagsEmMassaProdutosIn struct {
	IDs       []uuid.UUID `json:"ids" minItems:"1" maxItems:"500" jsonschema:"ids (uuid) dos produtos, de 1 a 500 (as variações herdam as tags do produto)"`
	Adicionar []uuid.UUID `json:"adicionar,omitempty" maxItems:"100" jsonschema:"ids (uuid) das tags a acrescentar (listar_tags_item)"`
	Retirar   []uuid.UUID `json:"retirar,omitempty" maxItems:"100" jsonschema:"ids (uuid) das tags a retirar"`
}

type ExcluirTagItemIn struct {
	ID string `json:"id" jsonschema:"id (uuid) da tag de produto (listar_tags_item)"`
}

type AjustarPrecosEmMassaIn struct {
	TabelaID   string      `json:"tabela_id" jsonschema:"id (uuid) da tabela de preço a ajustar (listar_tabelas_preco)"`
	Base       string      `json:"base" jsonschema:"valor_atual (aplica o percentual sobre o preço de hoje) ou custo (define a margem sobre o custo)"`
	Percentual string      `json:"percentual" jsonschema:"ex.: 10 (aumenta 10%), -5 (reduz 5%) ou a margem desejada quando base=custo"`
	GrupoID    string      `json:"grupo_id,omitempty" jsonschema:"apenas os itens deste grupo (id uuid)"`
	IDs        []uuid.UUID `json:"ids,omitempty" maxItems:"1000" jsonschema:"apenas estes itens (ids uuid, até 1000); vazio: todos os do filtro"`
	Arredondar bool        `json:"arredondar,omitempty" jsonschema:"termina em ,90"`
}

type OrdenarFotosItemIn struct {
	edicao.Precondicao
	Tipo string      `json:"tipo" jsonschema:"produto ou servico"`
	ID   string      `json:"id" jsonschema:"id (uuid) do produto ou do serviço"`
	IDs  []uuid.UUID `json:"ids" maxItems:"1000" jsonschema:"ids (uuid) das fotos na ordem nova (a primeira é a principal); os ids vêm do campo fotos de ver_produto ou ver_servico"`
}

// tipoDeItem lê o campo «tipo» das ferramentas que servem a produto e a serviço.
func tipoDeItem(s string) (itens.Tipo, error) {
	switch t := itens.Tipo(s); t {
	case itens.Produto, itens.Servico:
		return t, nil
	}
	return "", apperr.InvalidMsg("tipo inválido: use produto ou servico")
}

// idDoItem lê o par «tipo e id» das ferramentas que agem sobre um item.
func idDoItem(tipo, id string) (itens.Tipo, uuid.UUID, error) {
	t, err := tipoDeItem(tipo)
	if err != nil {
		return "", uuid.Nil, err
	}
	u, err := uid(id, "id")
	return t, u, err
}

func addItensParidade(b *builder, d Deps) {
	b.em(acesso.IAItens)
	ro := &mcp.ToolAnnotations{ReadOnlyHint: true}
	s := d.Itens

	// Leituras de produtos e serviços
	def(b, &mcp.Tool{Name: "eventos_item", Description: "Histórico de alterações de um produto ou serviço (criação, edições, preço, estoque, exclusão), do mais novo ao mais antigo. Exige ver produtos ou serviços, conforme o tipo.", Annotations: ro},
		func(ctx context.Context, in ItemTipoIDIn) (ItensComAvisoOut[audit.Evento], error) {
			t, id, err := idDoItem(in.Tipo, in.ID)
			if err != nil {
				return ItensComAvisoOut[audit.Evento]{}, err
			}
			l, aviso, err := comAviso(ctx, func(ctx context.Context) ([]audit.Evento, error) { return s.Eventos(ctx, t, id) })
			return ItensComAvisoOut[audit.Evento]{Itens: l, AvisoTeto: aviso}, err
		})
	def(b, &mcp.Tool{Name: "resumo_itens", Description: "Totais da lista de produtos ou de serviços por situação de estoque (total, abaixo do mínimo, zerado, negativo, acima do máximo, inativos, com e sem estoque), na loja informada ou em todas as lojas da chave. Exige ver produtos ou serviços, conforme o tipo.", Annotations: ro},
		func(ctx context.Context, in ResumoItensIn) (itens.ResumoEstoque, error) {
			t, err := tipoDeItem(in.Tipo)
			if err != nil {
				return itens.ResumoEstoque{}, err
			}
			if _, err := uidOpcional(in.LojaID, "loja_id"); err != nil {
				return itens.ResumoEstoque{}, err
			}
			return s.Resumo(ctx, t, in.LojaID)
		})
	def(b, &mcp.Tool{Name: "obter_item_para_operacao_estoque", Description: "Dados de um produto (ou serviço, na compra) para preencher uma compra, um ajuste ou uma transferência de estoque: unidade, fator de compra, controle de lote e saldo por loja; o custo só é retornado para quem pode ver custos. Exige a permissão de criar a operação (compra, ajuste ou transferência).", Annotations: ro},
		func(ctx context.Context, in ItemParaOperacaoIn) (itens.ItemOperacao, error) {
			t, id, err := idDoItem(in.Tipo, in.ID)
			if err != nil {
				return itens.ItemOperacao{}, err
			}
			return s.ObterParaOperacao(ctx, t, id, in.Operacao)
		})
	def(b, &mcp.Tool{Name: "sugerir_itens", Description: "Sugestões de produtos (com as variações) e serviços pelo nome, código ou código de barras, no mesmo caminho do campo de busca das telas de venda e de compra. Para a ficha completa use ver_produto ou ver_servico. Exige ver produtos ou serviços.", Annotations: ro},
		func(ctx context.Context, in SugerirItensIn) (ItensOut[itens.Sugestao], error) {
			modo := in.Modo
			if modo != "" && modo != "qualquer" && modo != "todas" {
				return ItensOut[itens.Sugestao]{}, apperr.InvalidMsg("modo inválido: use qualquer ou todas")
			}
			if in.Uso != "" && in.Uso != "compra" && in.Uso != "venda" {
				return ItensOut[itens.Sugestao]{}, apperr.InvalidMsg("uso inválido: use compra ou venda")
			}
			l, err := s.Sugerir(ctx, in.Busca, in.Limite, modo, in.Uso, in.IDs)
			return ItensOut[itens.Sugestao]{Itens: l}, err
		})
	def(b, &mcp.Tool{Name: "listar_produtos_para_compra", Description: "Lista produtos para preencher uma compra: nome, código, unidade, fator de compra e saldo, com os mesmos filtros de buscar_produtos. O custo só é retornado para quem pode ver custos. Exige criar ou editar compras.", Annotations: ro},
		func(ctx context.Context, in BuscarItensIn) (BuscarItensOut, error) {
			if in.Pagina <= 0 {
				in.Pagina = 1
			}
			if err := in.recusarValorDeVenda(); err != nil {
				return BuscarItensOut{}, err
			}
			l, total, err := s.ListarProdutosParaCompra(ctx, in.filtro())
			return BuscarItensOut{Total: total, Pagina: in.Pagina, Itens: l}, err
		})
	def(b, &mcp.Tool{Name: "listar_itens_para_etiqueta", Description: "Lista os produtos para gerar etiquetas, com as variações em linhas separadas, o código de barras (vazio: SEM GTIN) e o valor da tabela de preço escolhida. Usa os mesmos filtros de buscar_produtos. Exige ver produtos.", Annotations: ro},
		func(ctx context.Context, in ItensParaEtiquetaIn) (httpapi.Page[itens.EtiquetaItem], error) {
			if in.Pagina <= 0 {
				in.Pagina = 1
			}
			if err := in.recusarValorDeVenda(); err != nil {
				return httpapi.Page[itens.EtiquetaItem]{}, err
			}
			l, total, err := s.ItensParaEtiqueta(ctx, in.filtro(), in.TabelaID)
			return httpapi.Page[itens.EtiquetaItem]{Items: l, Total: total, Page: in.Pagina, PerPage: len(l)}, err
		})

	// Reajuste de preços: histórico e desfazer
	def(b, &mcp.Tool{Name: "listar_reajustes_preco", Description: "Histórico dos reajustes de preços em massa já aplicados: descrição, regra, tabela, responsável e data, quantidade de produtos alterados e ignorados e se já foi desfeito. Exige editar produtos.", Annotations: ro},
		func(ctx context.Context, in ReajustesIn) (httpapi.Page[itens.ReajusteResumo], error) {
			if in.Pagina <= 0 {
				in.Pagina = 1
			}
			const porPagina = 25
			l, total, err := s.ListarReajustes(ctx, in.Pagina, porPagina)
			return httpapi.Page[itens.ReajusteResumo]{Items: l, Total: total, Page: in.Pagina, PerPage: porPagina}, err
		})
	def(b, &mcp.Tool{Name: "ver_reajuste_preco", Description: "Mostra um reajuste de preços aplicado: a regra, as alterações em cada produto (preço e custo anteriores e novos; o custo só é retornado para quem pode ver custos), os ignorados e se ainda é possível desfazer. Exige editar produtos.", Annotations: ro},
		func(ctx context.Context, in ReajusteIDIn) (itens.ReajusteDetalhe, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return itens.ReajusteDetalhe{}, err
			}
			return s.ObterReajuste(ctx, id)
		})

	// Escritas
	def(b, &mcp.Tool{Name: "gerar_codigo_item", Annotations: escrita, Description: "Gera o próximo código livre de um produto: interno (prefixo 20) ou de barras (EAN-13 de uso interno, prefixo 21). Gasta um número da sequência da empresa, mesmo que o código não seja usado, e devolve o código. Exige criar ou editar produtos ou serviços. Requer escopo mcp:write; exige aprovação humana quando o agente usa a chave de API."},
		func(ctx context.Context, in GerarCodigoItemIn) (CodigoGeradoOut, error) {
			tipo := in.Tipo
			if tipo == "" {
				tipo = "interno"
			}
			if tipo != "interno" && tipo != "barras" {
				return CodigoGeradoOut{}, apperr.InvalidMsg("tipo inválido: use interno ou barras")
			}
			c, err := s.GerarCodigo(ctx, tipo)
			return CodigoGeradoOut{Codigo: c}, err
		})
	def(b, &mcp.Tool{Name: "ordenar_fotos_item", Annotations: escrita, Description: "Define a ordem das fotos de um produto ou serviço (a primeira passa a ser a principal). Os ids vêm do campo fotos de ver_produto ou ver_servico. Devolve as fotos na nova ordem. Não envia foto: o arquivo é enviado pela tela. Exige editar produtos ou serviços, conforme o tipo; exige aprovação humana quando o agente usa a chave de API (mcp:write)."},
		func(ctx context.Context, in OrdenarFotosItemIn) (ItensOut[itens.Foto], error) {
			t, id, err := idDoItem(in.Tipo, in.ID)
			if err != nil {
				return ItensOut[itens.Foto]{}, err
			}
			f, _, err := s.OrdenarFotos(ctx, t, id, in.IDs, in.Versao)
			return ItensOut[itens.Foto]{Itens: f}, err
		})
	def(b, &mcp.Tool{Name: "acao_em_massa_servicos", Annotations: destrutiva, Description: "Ação em massa em até 200 serviços, pelo mesmo caminho da lista de serviços: ativar, inativar, trocar_grupo ou excluir. O ajuste de campos fiscais não se aplica a serviço. Devolve solicitados, afetados e a lista de ids recusados. Requer escopo mcp:write; por padrão o pedido aguarda a aprovação de uma pessoa (veja consultar_pedido_aprovacao); excluir é classificado como risco alto."},
		func(ctx context.Context, in AcaoEmMassaServicosIn) (ResultadoEmMassa, error) {
			entrada, err := in.validar()
			if err != nil {
				return ResultadoEmMassa{}, err
			}
			feitos, err := s.EmMassaIDs(ctx, itens.Servico, entrada)
			if err != nil {
				return ResultadoEmMassa{}, err
			}
			return resultadoEmMassa(entrada.IDs, feitos), nil
		})
	def(b, &mcp.Tool{Name: "marcar_tags_em_massa_produtos", Annotations: escrita, Description: "Acrescenta ou retira tags de vários produtos de uma vez (de 1 a 500), sem alterar as demais tags de cada um. Devolve quantos produtos foram afetados. Para substituir todas as tags de um produto, use marcar_tags_item. Exige editar produtos; exige aprovação humana quando o agente usa a chave de API (mcp:write)."},
		func(ctx context.Context, in TagsEmMassaProdutosIn) (AfetadosOut, error) {
			n, err := s.TagsEmMassa(ctx, itens.TagsEmMassaItens{IDs: in.IDs, Adicionar: in.Adicionar, Retirar: in.Retirar})
			return AfetadosOut{Afetados: n}, err
		})
	def(b, &mcp.Tool{Name: "excluir_tag_item", Annotations: destrutiva, Description: "Exclui uma tag de produto: ela é removida de todos os produtos que a usam (os produtos são mantidos). Não é possível desfazer; recriar a tag não restaura os vínculos. Devolve o id excluído. Exige editar produtos; exige aprovação humana quando o agente usa a chave de API (mcp:write)."},
		func(ctx context.Context, in ExcluirTagItemIn) (ExcluidoOut, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return ExcluidoOut{}, err
			}
			return ExcluidoOut{Excluido: true, ID: in.ID}, s.ExcluirTag(ctx, id)
		})
	def(b, &mcp.Tool{Name: "ajustar_precos_em_massa", Annotations: escrita, Description: "Ajusta de uma vez o valor de venda de uma tabela de preço: um percentual sobre o preço atual ou uma margem sobre o custo, para os itens de um grupo, para uma lista de itens ou para todos, com arredondamento opcional em ,90. Devolve a quantidade de itens alterados. Para ver a prévia e poder desfazer use prever_reajuste_precos, aplicar_reajuste_precos e desfazer_reajuste_preco. Exige editar produtos; sempre aguarda a aprovação de uma pessoa na fila de aprovações."},
		func(ctx context.Context, in AjustarPrecosEmMassaIn) (AfetadosOut, error) {
			tabela, err := uid(in.TabelaID, "tabela_id")
			if err != nil {
				return AfetadosOut{}, err
			}
			grupo, err := uidPonteiro(in.GrupoID, "grupo_id")
			if err != nil {
				return AfetadosOut{}, err
			}
			n, err := s.AjustarPrecos(ctx, itens.AjustePrecos{TabelaID: tabela, Base: in.Base, Percentual: in.Percentual, GrupoID: grupo, IDs: in.IDs, Arredondar: in.Arredondar})
			return AfetadosOut{Afetados: n}, err
		})
	conferirAntesDoPedido(b, "ajustar_precos_em_massa", func(ctx context.Context, in AjustarPrecosEmMassaIn) error {
		return itens.RecusarAjusteSobreCusto(acesso.MoldarParaIA(ctx), itens.AjustePrecos{Base: in.Base})
	})

	// Apagar um item e desfazer um reajuste mexem em muitos dados e não voltam: só rodam depois da aprovação de uma pessoa, mesmo com a classe liberada.
	if b.aprov != nil {
		for _, tipo := range []itens.Tipo{itens.Produto, itens.Servico} {
			tipo := tipo
			nome, plural := map[itens.Tipo]string{itens.Produto: "produto", itens.Servico: "serviço"}[tipo], map[itens.Tipo]string{itens.Produto: "produtos", itens.Servico: "serviços"}[tipo]
			def(b, &mcp.Tool{Name: "excluir_" + string(tipo), Annotations: destrutiva, Description: "Exclui um " + nome + " (e as variações e as embalagens dele): ele deixa de aparecer nas listas e nas buscas. Recusa o item que faz parte de um kit (remova-o da composição antes) e não é possível desfazer pelo agente. Devolve o id excluído. Exige excluir " + plural + "; o agente apenas solicita e a exclusão ocorre quando um usuário aprova o pedido na fila de aprovações, mesmo com a classe liberada."},
				func(ctx context.Context, in IDIn) (ExcluidoOut, error) {
					if err := soPelaAprovacao(ctx); err != nil {
						return ExcluidoOut{}, err
					}
					id, err := uid(in.ID, "id")
					if err != nil {
						return ExcluidoOut{}, err
					}
					return ExcluidoOut{Excluido: true, ID: in.ID}, s.Excluir(ctx, tipo, id)
				})
		}
		def(b, &mcp.Tool{Name: "desfazer_reajuste_preco", Annotations: destrutiva, Description: "Desfaz um reajuste de preços já aplicado: restaura os valores anteriores apenas dos produtos não editados depois, uma única vez. Devolve a quantidade de produtos restaurados e os ignorados, com o motivo. Exige editar produtos; o agente apenas solicita e a reversão ocorre quando um usuário aprova o pedido na fila de aprovações, mesmo com a classe liberada."},
			func(ctx context.Context, in ReajusteIDIn) (itens.ResultadoDesfazer, error) {
				if err := soPelaAprovacao(ctx); err != nil {
					return itens.ResultadoDesfazer{}, err
				}
				id, err := uid(in.ID, "id")
				if err != nil {
					return itens.ResultadoDesfazer{}, err
				}
				return s.DesfazerReajuste(ctx, id)
			})
	}
}

// validar converte a entrada em massa de serviços na dos produtos (mesmos campos de id, ação e grupo) e confere tudo de uma vez: é o mesmo caminho de
// acao_em_massa_produtos, sem os campos de ajuste (que só valem para produto).
func (in AcaoEmMassaServicosIn) validar() (itens.AcaoEmMassaItens, error) {
	if in.Acao == "ajustar" {
		return itens.AcaoEmMassaItens{}, apperr.InvalidMsg("O ajuste em massa vale só para produtos.")
	}
	return AcaoEmMassaProdutosIn{IDs: in.IDs, Acao: in.Acao, GrupoID: in.GrupoID}.validar()
}
