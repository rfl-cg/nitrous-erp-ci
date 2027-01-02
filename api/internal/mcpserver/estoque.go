package mcpserver

import (
	"cmp"
	"context"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/estoque"
	"nitrous/api/internal/itens"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/idempotencia"
	"nitrous/api/internal/platform/num"
)

type MovimentacoesIn struct {
	ProdutoID string `json:"produto_id" jsonschema:"id (uuid) do produto (veja buscar_produtos)"`
	LojaID    string `json:"loja_id,omitempty" jsonschema:"filtra uma loja"`
	De        string `json:"de,omitempty" jsonschema:"data inicial AAAA-MM-DD"`
	Ate       string `json:"ate,omitempty" jsonschema:"data final AAAA-MM-DD"`
}

type ListarMovimentacoesIn struct {
	LojaID       string `json:"loja_id,omitempty" jsonschema:"filtra uma loja ou 'todas'"`
	Tipo         string `json:"tipo,omitempty" jsonschema:"entrada ou saida"`
	Origem       string `json:"origem,omitempty" jsonschema:"ajuste, compra, venda, transferencia, contagem, perda, zerar, devolucao, devolucao_compra, estorno_venda, estorno_compra, estorno_contagem, saldo_inicial, cadastro ou estorno_migracao"`
	ItemID       string `json:"item_id,omitempty" jsonschema:"filtra um produto (uuid)"`
	GrupoID      string `json:"grupo_id,omitempty" jsonschema:"filtra uma categoria (grupo de produtos)"`
	FornecedorID string `json:"fornecedor_id,omitempty" jsonschema:"filtra produtos de um fornecedor"`
	Busca        string `json:"busca,omitempty" jsonschema:"nome, código, código de barras, número do documento ou responsável"`
	De           string `json:"de,omitempty" jsonschema:"data inicial AAAA-MM-DD"`
	Ate          string `json:"ate,omitempty" jsonschema:"data final AAAA-MM-DD"`
	Pagina       int    `json:"pagina,omitempty" jsonschema:"página (começa em 1)"`
	PorPagina    int    `json:"por_pagina,omitempty" jsonschema:"itens por página, 25 por padrão, até 500"`
}

type ListarCustosIn struct {
	Busca       string `json:"busca,omitempty" jsonschema:"nome, código ou código de barras"`
	GrupoID     string `json:"grupo_id,omitempty" jsonschema:"Categoria (grupo de produtos)"`
	SoDiferenca bool   `json:"so_diferenca,omitempty" jsonschema:"apenas produtos com custo diferente entre as lojas"`
	Pagina      int    `json:"pagina,omitempty" jsonschema:"página (começa em 1)"`
}

type VerCustoIn struct {
	ProdutoID string `json:"produto_id" jsonschema:"id (uuid) do produto (veja buscar_produtos)"`
	LojaID    string `json:"loja_id,omitempty" jsonschema:"loja da curva e do histórico (padrão: a da chave)"`
	Pagina    int    `json:"pagina,omitempty" jsonschema:"página (começa em 1)"`
}

type DesempenhoFornecedorIn struct {
	FornecedorID string `json:"fornecedor_id" jsonschema:"id do fornecedor"`
	Meses        int    `json:"meses,omitempty" jsonschema:"janela: 6 ou 12 meses (padrão 12)"`
}

type ListarComprasIn struct {
	Tipo             string `json:"tipo,omitempty" jsonschema:"produto (padrão) ou servico"`
	Busca            string `json:"busca,omitempty" jsonschema:"fornecedor, número ou NF-e"`
	FornecedorID     string `json:"fornecedor_id,omitempty" jsonschema:"id (uuid) do fornecedor; apenas as compras deste fornecedor"`
	TransportadoraID string `json:"transportadora_id,omitempty" jsonschema:"id (uuid) da transportadora; apenas as compras transportadas por ela"`
	SituacaoID       string `json:"situacao_id,omitempty" jsonschema:"id (uuid) da situação; vazio: todas"`
	De               string `json:"de,omitempty" jsonschema:"emissão a partir de (AAAA-MM-DD)"`
	Ate              string `json:"ate,omitempty" jsonschema:"emissão até (AAAA-MM-DD)"`
	Pagina           int    `json:"pagina,omitempty" jsonschema:"página (começa em 1)"`
}

// LotesIn filtra o estoque por lote (OE-26).
type LotesIn struct {
	LojaID    string `json:"loja_id,omitempty" jsonschema:"padrão: a loja do agente"`
	ItemID    string `json:"item_id,omitempty" jsonschema:"apenas os lotes deste produto"`
	Busca     string `json:"busca,omitempty" jsonschema:"produto (nome ou código) ou código do lote"`
	Situacao  string `json:"situacao,omitempty" jsonschema:"vencido, vence_logo, ok ou sem_validade (vazio: todas)"`
	PrazoDias *int   `json:"prazo_dias,omitempty" jsonschema:"apenas os vencidos e os que vencem em até essa quantidade de dias (use 30 ou 60 para a lista «a vencer»); omitido = todos"`
	Pagina    int    `json:"pagina,omitempty" jsonschema:"página (começa em 1)"`
}

// SugestaoLotesIn pede a sugestão de saída por lote (OE-26).
type SugestaoLotesIn struct {
	ItemID     string `json:"item_id" jsonschema:"produto"`
	LojaID     string `json:"loja_id,omitempty" jsonschema:"padrão: a loja do agente"`
	Quantidade string `json:"quantidade,omitempty" jsonschema:"quantidade a sair; vazio: apenas listar os lotes"`
	Uso        string `json:"uso,omitempty" jsonschema:"venda (padrão: lote vencido bloqueado conforme o produto) ou saida (ajuste, perda)"`
}

type CompraIn struct {
	Tipo           string              `json:"tipo,omitempty" jsonschema:"produto (padrão) ou servico"`
	Compra         estoque.CompraInput `json:"compra" jsonschema:"dados da compra de produtos: fornecedor, itens e situação"`
	IdempotencyKey string              `json:"idempotency_key,omitempty" jsonschema:"chave de idempotência (até 64 caracteres): repetir a chamada devolve a mesma compra"`
}

// maxXMLMCP é o teto do XML de NF-e que o MCP aceita (texto no corpo da chamada), em bytes.
const maxXMLMCP = 3 << 20

// ConferirXMLIn pede a conferência em três vias de uma NF-e de entrada com o pedido de compra (COM-03).
type ConferirXMLIn struct {
	XML      string `json:"xml" jsonschema:"conteúdo do XML da NF-e de entrada (texto), conforme enviado pelo fornecedor"`
	PedidoID string `json:"pedido_id,omitempty" jsonschema:"id (uuid) do pedido de compra a conferir; vazio: o pedido aberto do fornecedor com maior correspondência (consulte candidatos na resposta)"`
}

type DevolucaoCompraIn struct {
	CompraID string `json:"compra_id" jsonschema:"id (uuid) da compra de produtos"`
	estoque.DevolucaoCompraInput
	IdempotencyKey string `json:"idempotency_key,omitempty" jsonschema:"chave de idempotência (até 64 caracteres): repetir a chamada com a mesma chave e o mesmo conteúdo devolve a mesma resposta, sem gravar novamente"`
}

type AjusteIn struct {
	estoque.AjusteInput
	IdempotencyKey string `json:"idempotency_key,omitempty" jsonschema:"chave de idempotência (até 64 caracteres): repetir a chamada com a mesma chave e o mesmo conteúdo devolve a mesma resposta, sem gravar novamente"`
}

type TransferenciaEstoqueIn struct {
	estoque.TransferenciaInput
	IdempotencyKey string `json:"idempotency_key,omitempty" jsonschema:"chave de idempotência (até 64 caracteres): repetir a chamada com a mesma chave e o mesmo conteúdo devolve a mesma resposta, sem gravar novamente"`
}

type ReposicaoIn struct {
	LojaID        string `json:"loja_id,omitempty" jsonschema:"loja (padrão: a da chave)"`
	FornecedorID  string `json:"fornecedor_id,omitempty" jsonschema:"apenas os produtos deste fornecedor"`
	DiasMedia     int    `json:"dias_media,omitempty" minimum:"0" maximum:"365" jsonschema:"janela da média de saída em dias (padrão 30)"`
	DiasSeguranca *int   `json:"dias_seguranca,omitempty" minimum:"0" maximum:"365" jsonschema:"folga de dias além do prazo de entrega (padrão 3)"`
	PrazoPadrao   int    `json:"prazo_padrao,omitempty" minimum:"0" maximum:"365" jsonschema:"prazo de entrega quando o fornecedor não tem o seu (padrão 7)"`
}

type RecebimentoCompraIn struct {
	CompraID string `json:"compra_id" jsonschema:"id (uuid) da compra de produtos"`
	estoque.RecebimentoInput
}

// RegistrarRecebimentoCompraIn é a entrada de quem grava: a conferência, que só lê, não tem chave.
type RegistrarRecebimentoCompraIn struct {
	RecebimentoCompraIn
	IdempotencyKey string `json:"idempotency_key,omitempty" jsonschema:"chave de idempotência (até 64 caracteres): repetir a chamada com a mesma chave e o mesmo conteúdo devolve a mesma resposta, sem gravar novamente"`
}

type EstornoRecebimentoIn struct {
	CompraID      string `json:"compra_id" jsonschema:"id (uuid) da compra"`
	RecebimentoID string `json:"recebimento_id" jsonschema:"id (uuid) do recebimento (listar_recebimentos_compra)"`
}

type ComprasAtrasadasIn struct {
	LojaID       string `json:"loja_id,omitempty" jsonschema:"id (uuid) da loja; vazio: as lojas acessíveis pela chave"`
	FornecedorID string `json:"fornecedor_id,omitempty" jsonschema:"id (uuid) do fornecedor; apenas as compras dele"`
	Pagina       int    `json:"pagina,omitempty" jsonschema:"página (1 = primeira)"`
}

type PrevisaoCompraIn struct {
	CompraID   string `json:"compra_id" jsonschema:"id (uuid) da compra de produtos"`
	PrevistaEm string `json:"prevista_em,omitempty" jsonschema:"data prevista de entrega (AAAA-MM-DD); vazio remove a previsão"`
	Confirmado bool   `json:"confirmado,omitempty" jsonschema:"o fornecedor confirmou a data (registrada com quem e quando)"`
	Observacao string `json:"observacao,omitempty" jsonschema:"observação livre da previsão"`
}

type AChegarIn struct {
	LojaID       string `json:"loja_id,omitempty" jsonschema:"Padrão: loja atual"`
	FornecedorID string `json:"fornecedor_id,omitempty" jsonschema:"id (uuid) do fornecedor; apenas as compras deste fornecedor"`
	ItemID       string `json:"item_id,omitempty" jsonschema:"Compras que têm este produto ou serviço"`
	Pagina       int    `json:"pagina,omitempty" jsonschema:"página (começa em 1)"`
}

type ListarCotacoesIn struct {
	FornecedorID string `json:"fornecedor_id,omitempty" jsonschema:"id (uuid) do fornecedor; apenas as cotações deste fornecedor"`
	Respondido   string `json:"respondido,omitempty" jsonschema:"sim ou nao"`
	De           string `json:"de,omitempty" jsonschema:"AAAA-MM-DD, primeiro dia"`
	Ate          string `json:"ate,omitempty" jsonschema:"AAAA-MM-DD, último dia"`
	Pagina       int    `json:"pagina,omitempty" jsonschema:"página (começa em 1)"`
}

// EnviarPedidoCompraIn é a entrada da ferramenta enviar_pedido_compra (COM-01).
type EnviarPedidoCompraIn struct {
	CompraID     string   `json:"compra_id" jsonschema:"id (uuid) da compra (listar_compras)"`
	Tipo         string   `json:"tipo,omitempty" jsonschema:"produto (padrão) ou servico"`
	Canais       []string `json:"canais,omitempty" maxItems:"2" jsonschema:"email e/ou whatsapp (padrão: email)"`
	Email        string   `json:"email,omitempty" jsonschema:"vazio: e-mail do cadastro do fornecedor"`
	Celular      string   `json:"celular,omitempty" jsonschema:"apenas para whatsapp; vazio: celular do cadastro"`
	ComLink      *bool    `json:"com_link,omitempty" jsonschema:"incluir o link de confirmação (padrão: sim)"`
	PrazoEntrega string   `json:"prazo_entrega,omitempty" jsonschema:"AAAA-MM-DD"`
	Mensagem     string   `json:"mensagem,omitempty" jsonschema:"recado ao fornecedor (até 1000 caracteres)"`
	Reenviar     bool     `json:"reenviar,omitempty" jsonschema:"enviar novamente mesmo sem alteração (o link anterior deixa de ser válido)"`
}

// ListarEnviosPedidoCompraIn é a entrada da ferramenta listar_envios_pedido_compra (COM-01).
type ListarEnviosPedidoCompraIn struct {
	CompraID string `json:"compra_id" jsonschema:"id (uuid) da compra (listar_compras)"`
	Tipo     string `json:"tipo,omitempty" jsonschema:"produto (padrão) ou servico"`
}

type OpcoesEstoqueOut struct {
	Situacoes    []estoque.SituacaoCompra `json:"situacoes"`
	CentrosCusto []estoque.CentroCusto    `json:"centros_custo"`
}

func tipoCompra(t string) string {
	if t == "servico" {
		return t
	}
	return "produto"
}

func addEstoque(b *builder, d Deps) {
	b.em(acesso.IAEstoque)
	ro := &mcp.ToolAnnotations{ReadOnlyHint: true}
	addContagens(b, d)       // LX-08
	addEspera(b, d)          // EST-08
	addEstoqueParidade(b, d) // MCP-53
	def(b, &mcp.Tool{Name: "ler_xml_compra", Description: "Lê o XML de NF-e do fornecedor, verifica a assinatura e devolve a prévia da compra sem gravar. Limite: 3 MiB. Requer escopo mcp:write (permissão de importar compras).", Annotations: ro},
		func(ctx context.Context, in struct {
			XML string `json:"xml" jsonschema:"XML da NF-e do fornecedor, texto completo"`
		}) (estoque.CompraXML, error) {
			if len(in.XML) > maxXMLMCP {
				return estoque.CompraXML{}, apperr.InvalidMsg("O XML excede 3 MiB no MCP.")
			}
			return d.Estoque.LerXML(ctx, []byte(in.XML))
		})

	escrita := &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}
	def(b, &mcp.Tool{Name: "cadastrar_produto_da_nfe", Description: "YT-01: cria um produto novo a partir de um item da NF-e do fornecedor que não tem cadastro (nome, NCM, CEST, unidade, EAN, custo) e vincula o código do fornecedor. Depois, use o id devolvido como item_id da linha na criação da compra. Requer escopo mcp:write (permissão de criar produto).", Annotations: escrita},
		func(ctx context.Context, in itens.ItemNFeInput) (itens.Item, error) {
			return d.Itens.CadastrarDaNFe(ctx, in)
		})
	def(b, &mcp.Tool{Name: "servico_uso_consumo", Description: "YT-01: devolve o serviço genérico «Uso e consumo» (cria na primeira vez). Use o id como item_id de uma linha da compra com uso_consumo=true e o nome original em detalhes para ignorar um item da NF-e: ele entra só no financeiro, sem estoque e sem produto novo. Requer escopo mcp:write.", Annotations: escrita},
		func(ctx context.Context, in struct{}) (itens.Item, error) {
			return d.Itens.ServicoUsoConsumo(ctx)
		})
	def(b, &mcp.Tool{Name: "servico_ativo_imobilizado", Description: "CT-10: devolve o serviço genérico «Ativo imobilizado» (cria na primeira vez). Use o id como item_id de uma linha da compra com ativo_imobilizado=true e o nome do bem em detalhes: ele entra só no financeiro, sem estoque, e a EFD não toma crédito direto de ICMS nem de PIS/Cofins. Requer escopo mcp:write.", Annotations: escrita},
		func(ctx context.Context, in struct{}) (itens.Item, error) {
			return d.Itens.ServicoAtivoImobilizado(ctx)
		})
	def(b, &mcp.Tool{Name: "listar_movimentacoes_estoque", Description: "Lista as entradas e saídas de estoque no período, da mais recente à mais antiga, com produto, loja, origem, documento, responsável, quantidade e saldo após cada movimento.", Annotations: ro},
		func(ctx context.Context, in ListarMovimentacoesIn) (estoque.Pagina[estoque.MovimentoEstoqueItem], error) {
			return d.Estoque.ListarMovimentacoes(ctx, estoque.FiltroMovimentacoes{
				Periodo:      estoque.Periodo{De: in.De, Ate: in.Ate},
				LojaID:       in.LojaID,
				Tipo:         in.Tipo,
				Origem:       in.Origem,
				ItemID:       in.ItemID,
				GrupoID:      in.GrupoID,
				FornecedorID: in.FornecedorID,
				Q:            in.Busca,
				Page:         in.Pagina,
				PerPage:      cmp.Or(in.PorPagina, 25),
			})
		})
	def(b, &mcp.Tool{Name: "ver_movimentacoes_produto", Description: "Entradas e saídas de estoque de um produto no período, por loja, com saldo após cada movimento e o resumo de entradas e saídas.", Annotations: ro},
		func(ctx context.Context, in MovimentacoesIn) (estoque.Movimentacoes, error) {
			id, err := uid(in.ProdutoID, "produto_id")
			if err != nil {
				return estoque.Movimentacoes{}, err
			}
			return d.Estoque.MovimentacoesItem(ctx, id, in.LojaID, estoque.Periodo{De: in.De, Ate: in.Ate})
		})
	def(b, &mcp.Tool{Name: "consultar_desempenho_fornecedor", Description: "FOR-02: ficha de desempenho do fornecedor nos últimos 6 ou 12 meses: prazo prometido × recebido, entrega completa e divergências da conferência cega, variação do custo (só com relatorios.custos.ver), devoluções e a nota de 0 a 10 (prazo 40%, entrega 30%, preço 20%, devolução 10%). Fornecedor sem compra avaliável é retornado como «sem_dados», sem nota.", Annotations: ro},
		func(ctx context.Context, in DesempenhoFornecedorIn) (estoque.DesempenhoFornecedor, error) {
			id, err := uid(in.FornecedorID, "fornecedor_id")
			if err != nil {
				return estoque.DesempenhoFornecedor{}, err
			}
			return d.Estoque.DesempenhoFornecedor(ctx, id, estoque.FiltroDesempenho{Meses: in.Meses})
		})
	def(b, &mcp.Tool{Name: "listar_custos_por_loja", Description: "Custo médio de cada produto em cada loja que a chave vê (custo, saldo e valor por loja, diferença entre lojas e o valor do estoque de cada loja). Apenas com a permissão de custos (relatorios.custos.ver). 25 por página.", Annotations: ro},
		func(ctx context.Context, in ListarCustosIn) (estoque.CustosLista, error) {
			return d.Estoque.ListarCustos(ctx, estoque.FiltroCustos{Q: in.Busca, GrupoID: in.GrupoID, SoDiferenca: in.SoDiferenca, Page: in.Pagina, PerPage: 25})
		})
	def(b, &mcp.Tool{Name: "ver_custo_produto", Description: "Custo de um produto em cada loja, a curva dos últimos 90 dias e o histórico de mudanças de custo (compra, transferência, devolução, reavaliação) da loja escolhida. Apenas com relatorios.custos.ver.", Annotations: ro},
		func(ctx context.Context, in VerCustoIn) (estoque.CustoFicha, error) {
			id, err := uid(in.ProdutoID, "produto_id")
			if err != nil {
				return estoque.CustoFicha{}, err
			}
			return d.Estoque.ObterCustoProduto(ctx, id, estoque.FiltroCustoFicha{LojaID: in.LojaID, Page: in.Pagina})
		})
	def(b, &mcp.Tool{Name: "reavaliar_custo_produto", Description: "Reavalia manualmente o custo médio de um produto numa loja: informe produto_id, loja_id, custo (zero ou mais) e motivo (obrigatório; fica no histórico). Aplica-se a partir de agora; as vendas já feitas mantêm o custo. Requer escopo mcp:write e a permissão estoque.custo.reavaliar; o custo anterior só é retornado para quem tem relatorios.custos.ver (chaves de API não têm).", Annotations: escrita},
		func(ctx context.Context, in estoque.ReavaliarCustoInput) (estoque.CustoReavaliado, error) {
			return d.Estoque.ReavaliarCusto(ctx, in)
		})
	def(b, &mcp.Tool{Name: "reavaliar_custos_lote", Description: "Reavalia o custo médio de vários produtos de uma vez (até 200), cada um pelo mesmo caminho de reavaliar_custo_produto: itens com item_id, loja_id e custo, e um motivo só (obrigatório). Tudo ou nada. Use depois de gerar_relatorio id=custo-que-subiu ou custo-defasado. Requer escopo mcp:write e a permissão estoque.custo.reavaliar.", Annotations: escrita},
		func(ctx context.Context, in estoque.ReavaliarCustosLoteInput) (estoque.CustosReavaliadosLote, error) {
			return d.Estoque.ReavaliarCustosLote(ctx, in)
		})
	def(b, &mcp.Tool{Name: "fazer_ajuste_estoque", Description: "Faz um ajuste de estoque na loja da chave: tipo entrada (soma) ou saida (retira), com os produtos e quantidades. Requer escopo mcp:write.", Annotations: escrita},
		func(ctx context.Context, in AjusteIn) (estoque.Ajuste, error) {
			ctx, err := idempotencia.ComChave(ctx, "mcp:fazer-ajuste-estoque", in.IdempotencyKey, in.AjusteInput)
			if err != nil {
				return estoque.Ajuste{}, err
			}
			return d.Estoque.CriarAjuste(ctx, in.AjusteInput)
		})
	// custo-escrita-59: o custo que o agente não vê é recusado antes de virar pedido.
	conferirAntesDoPedido(b, "fazer_ajuste_estoque", func(ctx context.Context, in AjusteIn) error {
		return estoque.RecusarCustoAjuste(acesso.MoldarParaIA(ctx), in.Itens)
	})
	conferirAntesDoPedido(b, "reavaliar_custo_produto", func(ctx context.Context, _ estoque.ReavaliarCustoInput) error {
		return estoque.RecusarReavaliacao(acesso.MoldarParaIA(ctx))
	})
	conferirAntesDoPedido(b, "reavaliar_custos_lote", func(ctx context.Context, _ estoque.ReavaliarCustosLoteInput) error {
		return estoque.RecusarReavaliacao(acesso.MoldarParaIA(ctx))
	})
	def(b, &mcp.Tool{Name: "transferir_estoque", Description: "Transfere produtos de uma loja para outra (saída na origem e entrada no destino). Pegue os ids das lojas em opcoes_de_itens. Requer escopo mcp:write.", Annotations: escrita},
		func(ctx context.Context, in TransferenciaEstoqueIn) (estoque.Transferencia, error) {
			ctx, err := idempotencia.ComChave(ctx, "mcp:transferir-estoque", in.IdempotencyKey, in.TransferenciaInput)
			if err != nil {
				return estoque.Transferencia{}, err
			}
			return d.Estoque.CriarTransferencia(ctx, in.TransferenciaInput)
		})
	def(b, &mcp.Tool{Name: "receber_transferencia", Description: "Recebe na loja de destino uma transferência «em trânsito» (empresa com transferência em dois passos): informe o id e, apenas para as linhas recebidas com diferença, ordem, qtd_recebida e motivo; as demais são consideradas recebidas como enviadas. resolucao_falta: perda (padrão) ou devolver_origem. Requer escopo mcp:write e aprovação humana.", Annotations: escrita},
		func(ctx context.Context, in ReceberTransferenciaIn) (estoque.Transferencia, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return estoque.Transferencia{}, err
			}
			return d.Estoque.ReceberTransferencia(ctx, id, estoque.ReceberTransferenciaInput{Itens: in.Itens, ResolucaoFalta: in.ResolucaoFalta})
		})
	def(b, &mcp.Tool{Name: "listar_transferencias_a_caminho", Description: "EST-09: mercadoria a caminho (transferências em trânsito, empresa com transferência em dois passos), somada por produto e loja de origem, com os números das transferências. Corresponde ao campo «a caminho» da grade de saldo do produto: é somado ao saldo da origem, nunca ao do destino. Sem item_id, retorna todos os produtos.", Annotations: ro},
		func(ctx context.Context, in ACaminhoIn) ([]estoque.ACaminho, error) {
			return d.Estoque.ListarACaminho(ctx, estoque.FiltroACaminho{ItemID: in.ItemID})
		})
	def(b, &mcp.Tool{Name: "listar_compras", Description: "Lista compras da loja (produtos ou serviços) com fornecedor, situação, valor e NF-e. Padrão: todo o período, 25 por página.", Annotations: ro},
		func(ctx context.Context, in ListarComprasIn) (estoque.Pagina[estoque.CompraResumo], error) {
			return d.Estoque.ListarCompras(ctx, tipoCompra(in.Tipo), estoque.FiltroCompras{Q: in.Busca, FornecedorID: in.FornecedorID, TransportadoraID: in.TransportadoraID, SituacaoID: in.SituacaoID,
				Periodo: estoque.Periodo{De: in.De, Ate: in.Ate}, Page: in.Pagina, PerPage: 0})
		})
	def(b, &mcp.Tool{Name: "conferir_xml_com_pedido", Description: "Confere o XML de uma NF-e de entrada com o pedido de compra aberto do fornecedor (e com o que já foi recebido): devolve, linha a linha, quantidade, preço, item ausente ou excedente e o total. A divergência apenas informa, nunca bloqueia a importação, e a quantidade dentro da tolerância de recebimento não conta. Não salva nada.", Annotations: ro},
		func(ctx context.Context, in ConferirXMLIn) (estoque.ConferenciaNota, error) {
			if len(in.XML) > maxXMLMCP {
				return estoque.ConferenciaNota{}, apperr.InvalidMsg("O XML excede 3 MiB no MCP.")
			}
			pedido, err := estoque.PedidoIDOpcional(in.PedidoID)
			if err != nil {
				return estoque.ConferenciaNota{}, err
			}
			c, err := d.Estoque.ConferirXML(ctx, []byte(in.XML), pedido)
			if err != nil {
				return estoque.ConferenciaNota{}, err
			}
			return *c, nil
		})
	def(b, &mcp.Tool{Name: "ver_compra", Description: "Mostra uma compra completa (de produtos ou de serviços): itens, totais, parcelas e situação. Sem tipo mostra a compra de qualquer tipo; com tipo=produto ou tipo=servico apenas a deste tipo, como as rotas /compras-produtos/{id} e /compras-servicos/{id}. Em loja com conferência cega (YT-10), compra que ainda aguarda mercadoria é retornada sem as quantidades das linhas (quantidades_ocultas=true), a não ser para quem tem estoque.auxiliares.editar.", Annotations: ro},
		func(ctx context.Context, in VerCompraIn) (estoque.Compra, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return estoque.Compra{}, err
			}
			tipo, err := tipoCompraFiltro(in.Tipo)
			if err != nil {
				return estoque.Compra{}, err
			}
			return d.Estoque.ObterCompra(ctx, tipo, id)
		})
	def(b, &mcp.Tool{Name: "lancar_compra", Description: "Lança uma compra de fornecedor. Sem situacao_id usa a situação padrão (que pode registrar a entrada no estoque). Consulte as situações em opcoes_de_estoque. Com idempotency_key, repetir a chamada devolve a mesma compra. Requer escopo mcp:write.", Annotations: escrita},
		func(ctx context.Context, in CompraIn) (estoque.Compra, error) {
			ctx, err := idempotencia.ComChave(ctx, "mcp:lancar-compra-"+tipoCompra(in.Tipo), in.IdempotencyKey, in.Compra)
			if err != nil {
				return estoque.Compra{}, err
			}
			return d.Estoque.CriarCompra(ctx, tipoCompra(in.Tipo), in.Compra)
		})
	def(b, &mcp.Tool{Name: "consultar_devolucao_compra", Description: "Mostra o que ainda é possível devolver ao fornecedor de uma compra de produtos (comprado, já devolvido e disponível por linha) e se ela pode ser devolvida. O id é o da compra (ver_compra).", Annotations: ro},
		func(ctx context.Context, in IDIn) (estoque.CompraParaDevolucao, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return estoque.CompraParaDevolucao{}, err
			}
			return d.Estoque.DevolucaoDaCompra(ctx, id)
		})
	def(b, &mcp.Tool{Name: "registrar_devolucao_compra", Description: "Devolve ao fornecedor itens de uma compra de produtos já lançada ou com recebimento parcial (somente o que já foi recebido): dá saída no estoque pelo custo da compra e abate as contas a pagar em aberto; o que já foi pago gera uma conta a receber do fornecedor. Informe compra_id, itens (ordem = nº da linha da compra, quantidade na unidade da compra) e observacao. A quantidade máxima é a comprada menos a já devolvida. A nota de devolução ainda não é emitida. Requer escopo mcp:write.", Annotations: escrita},
		func(ctx context.Context, in DevolucaoCompraIn) (estoque.DevolucaoCompra, error) {
			id, err := uid(in.CompraID, "compra_id")
			if err != nil {
				return estoque.DevolucaoCompra{}, err
			}
			ctx, err = idempotencia.ComChave(ctx, "mcp:registrar-devolucao-compra-"+in.CompraID, in.IdempotencyKey, in.DevolucaoCompraInput)
			if err != nil {
				return estoque.DevolucaoCompra{}, err
			}
			return d.Estoque.RegistrarDevolucaoCompra(ctx, id, in.DevolucaoCompraInput)
		})
	def(b, &mcp.Tool{Name: "listar_lotes", Description: "Estoque por lote e validade (OE-26): lote, produto, validade, dias para vencer, situação (vencido, vence_logo, ok, sem_validade), saldo na loja e, com permissão de custos, o valor em estoque. Mais o resumo (vencidos, vencem em 30 e 60 dias, valor em risco). Use prazo_dias=60 para a lista «a vencer». Só aparecem produtos que controlam lote.", Annotations: ro},
		func(ctx context.Context, in LotesIn) (estoque.ListaLotes, error) {
			prazo := -1
			if in.PrazoDias != nil {
				prazo = *in.PrazoDias
			}
			return d.Estoque.ListarLotes(ctx, estoque.FiltroLotes{LojaID: in.LojaID, ItemID: in.ItemID, Q: in.Busca, Situacao: in.Situacao, PrazoDias: prazo, Page: in.Pagina})
		})
	def(b, &mcp.Tool{Name: "sugerir_lotes", Description: "Lotes usados na saída de um produto (OE-26): lista os lotes com saldo na loja, na ordem do produto (FEFO: vence primeiro; ou FIFO), e, para a quantidade solicitada, mostra a quantidade retirada de cada um. Lote vencido não é vendido quando o produto bloqueia. Passe os lotes escolhidos em lotes (lote_id, quantidade) ao lançar a venda.", Annotations: ro},
		func(ctx context.Context, in SugestaoLotesIn) (estoque.SugestaoLotes, error) {
			return d.Estoque.SugerirLotes(ctx, estoque.FiltroSugestaoLotes{ItemID: in.ItemID, LojaID: in.LojaID, Quantidade: in.Quantidade, Uso: in.Uso})
		})
	def(b, &mcp.Tool{Name: "sugestao_reposicao", Description: "Sugestão de compra (reposição) da loja: produtos abaixo do mínimo ou que, pela média de saída (vendas dos últimos dias) × prazo do fornecedor + folga, não são suficientes até a próxima entrega. Já considera o que está a receber de compras abertas. Agrupa por fornecedor (o da última compra) com quantidade sugerida (múltipla da embalagem), custo estimado e total. Para gerar as compras em rascunho use gerar_compras_reposicao.", Annotations: ro},
		func(ctx context.Context, in ReposicaoIn) (estoque.Reposicao, error) {
			seg := estoque.ReposDiasSegurancaPadrao
			if in.DiasSeguranca != nil {
				seg = *in.DiasSeguranca
			}
			return d.Estoque.SugestaoReposicao(ctx, estoque.FiltroReposicao{LojaID: in.LojaID, FornecedorID: in.FornecedorID, DiasMedia: in.DiasMedia, DiasSeguranca: seg, PrazoPadrao: in.PrazoPadrao})
		})
	def(b, &mcp.Tool{Name: "gerar_compras_reposicao", Description: "Gera compras em rascunho (situação que não lança estoque nem financeiro), uma por fornecedor, conforme sugestao_reposicao. Sem itens, gera para todos os produtos sugeridos que têm fornecedor; com itens (item_id, fornecedor_id e quantidade opcionais) gera apenas esses. Requer escopo mcp:write.", Annotations: escrita},
		func(ctx context.Context, in estoque.GerarComprasReposicaoInput) (estoque.ComprasDaReposicao, error) {
			return d.Estoque.GerarComprasReposicao(ctx, in)
		})
	def(b, &mcp.Tool{Name: "listar_a_chegar", Description: "Quantidades pendentes de recebimento das compras abertas da loja, por linha: pedido, recebido e pendente (na unidade da compra e em unidades de estoque). Em loja com conferência cega (YT-10) essas quantidades são retornadas vazias.", Annotations: ro},
		func(ctx context.Context, in AChegarIn) (estoque.Pagina[estoque.LinhaAChegar], error) {
			return d.Estoque.AChegar(ctx, estoque.FiltroAChegar{LojaID: in.LojaID, FornecedorID: in.FornecedorID, ItemID: in.ItemID, Page: in.Pagina})
		})
	def(b, &mcp.Tool{Name: "listar_compras_atrasadas", Description: "Compras de produtos com a previsão de entrega vencida e mercadoria ainda a receber (COM-04), com os dias de atraso e se o fornecedor confirmou a data. Apenas as lojas a que há acesso.", Annotations: ro},
		func(ctx context.Context, in ComprasAtrasadasIn) (estoque.Pagina[estoque.CompraResumo], error) {
			return d.Estoque.ListarCompras(ctx, "produto", estoque.FiltroCompras{LojaID: in.LojaID, FornecedorID: in.FornecedorID, Atrasadas: true, Page: in.Pagina})
		})
	def(b, &mcp.Tool{Name: "registrar_previsao_compra", Description: "Registra a previsão de entrega de uma compra de produtos e, se pedido, que o fornecedor confirmou a data (grava quem e quando; nada é enviado ao fornecedor). prevista_em vazio remove a previsão. Requer escopo mcp:write.", Annotations: escrita},
		func(ctx context.Context, in PrevisaoCompraIn) (estoque.PrevisaoCompra, error) {
			id, err := uid(in.CompraID, "compra_id")
			if err != nil {
				return estoque.PrevisaoCompra{}, err
			}
			return d.Estoque.RegistrarPrevisaoCompra(ctx, id, estoque.PrevisaoCompraInput{PrevistaEm: in.PrevistaEm, Confirmado: in.Confirmado, Observacao: in.Observacao})
		})
	def(b, &mcp.Tool{Name: "consultar_recebimento_compra", Description: "Mostra, por linha de uma compra de produtos, o que foi pedido, o que já foi recebido e o que está pendente, e se a compra pode receber mercadoria em partes. O id é o da compra (ver_compra).", Annotations: ro},
		func(ctx context.Context, in IDIn) (estoque.CompraParaRecebimento, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return estoque.CompraParaRecebimento{}, err
			}
			return d.Estoque.RecebimentoDaCompra(ctx, id)
		})
	def(b, &mcp.Tool{Name: "listar_recebimentos_compra", Description: "Histórico de recebimentos de mercadoria de uma compra (do mais novo ao mais antigo, com os estornados).", Annotations: ro},
		func(ctx context.Context, in IDIn) ([]estoque.Recebimento, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return nil, err
			}
			return d.Estoque.RecebimentosDaCompra(ctx, id)
		})
	def(b, &mcp.Tool{Name: "registrar_recebimento_compra", Description: "Registra o recebimento de parte (ou do restante) de uma compra de produtos em situação que não lança estoque: dá entrada no estoque somente do que foi recebido, ao custo da compra, e deixa o saldo pendente. Informe compra_id e itens (ordem = nº da linha, quantidade na unidade da compra), ou restante=true para receber tudo o que falta. Não excede o pedido, salvo a tolerância de recebimento da empresa (consultar_recebimento_compra mostra o máximo de cada linha). O financeiro não muda. Em loja com conferência cega (YT-10), restante não é aceito: informe a contagem de cada linha (zero se não chegou; avaria opcional por linha). Com idempotency_key, repetir a chamada devolve o mesmo recebimento, sem nova entrada. Requer escopo mcp:write.", Annotations: escrita},
		func(ctx context.Context, in RegistrarRecebimentoCompraIn) (estoque.Recebimento, error) {
			id, err := uid(in.CompraID, "compra_id")
			if err != nil {
				return estoque.Recebimento{}, err
			}
			ctx, err = idempotencia.ComChave(ctx, "mcp:registrar-recebimento-compra-"+in.CompraID, in.IdempotencyKey, in.RecebimentoInput)
			if err != nil {
				return estoque.Recebimento{}, err
			}
			return d.Estoque.RegistrarRecebimento(ctx, id, in.RecebimentoInput)
		})
	def(b, &mcp.Tool{Name: "conferir_recebimento_compra", Description: "Conferência cega (YT-10): compara a contagem informada com o que era esperado na compra, sem salvar nada. Informe compra_id e itens (ordem, quantidade contada, avaria opcional). Devolve falta, sobra e avaria por linha e se é possível lançar. Nas lojas com conferência cega, consultar_recebimento_compra não retorna as quantidades do pedido e toda linha que ainda aguarda mercadoria precisa ser contada (zero é aceito).", Annotations: ro},
		func(ctx context.Context, in RecebimentoCompraIn) (estoque.ConferenciaRecebimento, error) {
			id, err := uid(in.CompraID, "compra_id")
			if err != nil {
				return estoque.ConferenciaRecebimento{}, err
			}
			return d.Estoque.ConferirRecebimento(ctx, id, in.RecebimentoInput)
		})
	def(b, &mcp.Tool{Name: "estornar_recebimento_compra", Description: "Estorna um recebimento de compra: o estoque sai pelo mesmo custo e as linhas voltam a ficar pendentes. Não é permitido se o que foi recebido já tiver sido devolvido ao fornecedor. Requer escopo mcp:write.", Annotations: destrutiva},
		func(ctx context.Context, in EstornoRecebimentoIn) (estoque.Recebimento, error) {
			cid, err := uid(in.CompraID, "compra_id")
			if err != nil {
				return estoque.Recebimento{}, err
			}
			rid, err := uid(in.RecebimentoID, "recebimento_id")
			if err != nil {
				return estoque.Recebimento{}, err
			}
			return d.Estoque.EstornarRecebimento(ctx, cid, rid)
		})
	def(b, &mcp.Tool{Name: "enviar_pedido_compra", Description: "COM-01: envia o pedido de compra ao fornecedor (PDF por e-mail, link público de confirmação opcional; WhatsApp apenas com a chave geral ativada e contato com consentimento). O mesmo pedido para o mesmo destino não é enviado duas vezes (use reenviar para forçar). Compra acima da alçada só é enviada se aprovada. Devolve os envios e os avisos (fornecedor sem e-mail, canal desativado). Requer escopo mcp:write.", Annotations: escrita},
		func(ctx context.Context, in EnviarPedidoCompraIn) (estoque.ResultadoEnvioPedido, error) {
			id, err := uid(in.CompraID, "compra_id")
			if err != nil {
				return estoque.ResultadoEnvioPedido{}, err
			}
			return d.Estoque.EnviarPedidoCompra(ctx, tipoCompra(in.Tipo), id, estoque.EnviarPedidoInput{Canais: in.Canais, Email: in.Email, Celular: in.Celular,
				ComLink: in.ComLink, PrazoEntrega: in.PrazoEntrega, Mensagem: in.Mensagem, Reenviar: in.Reenviar})
		})
	def(b, &mcp.Tool{Name: "listar_envios_pedido_compra", Description: "COM-01: histórico dos envios do pedido de compra ao fornecedor (canal, destino, estado, quando o fornecedor abriu o link e a confirmação com a previsão de entrega). Para enviar use enviar_pedido_compra.", Annotations: ro},
		func(ctx context.Context, in ListarEnviosPedidoCompraIn) ([]estoque.CompraEnvio, error) {
			id, err := uid(in.CompraID, "compra_id")
			if err != nil {
				return nil, err
			}
			return d.Estoque.EnviosDoPedido(ctx, tipoCompra(in.Tipo), id)
		})
	def(b, &mcp.Tool{Name: "listar_cotacoes", Description: "Lista cotações de compra com fornecedores, respostas recebidas e situação.", Annotations: ro},
		func(ctx context.Context, in ListarCotacoesIn) (estoque.Pagina[estoque.CotacaoResumo], error) {
			return d.Estoque.ListarCotacoes(ctx, estoque.FiltroCotacoes{FornecedorID: in.FornecedorID, Respondido: in.Respondido, Periodo: estoque.Periodo{De: in.De, Ate: in.Ate}, Page: in.Pagina, PerPage: 0})
		})
	def(b, &mcp.Tool{Name: "ver_cotacao", Description: "Mostra a cotação com o comparativo: preço de cada fornecedor por item, frete, total e o melhor preço de cada item.", Annotations: ro},
		func(ctx context.Context, in IDIn) (estoque.Cotacao, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return estoque.Cotacao{}, err
			}
			return d.Estoque.ObterCotacao(ctx, id)
		})
	def(b, &mcp.Tool{Name: "criar_cotacao", Description: "Cria uma cotação (rascunho) com fornecedores e itens. Não envia nada ao fornecedor: o envio do link por e-mail é enviar_cotacao (aguarda a aprovação de uma pessoa). Requer escopo mcp:write.", Annotations: escrita},
		func(ctx context.Context, in estoque.CotacaoInput) (estoque.Cotacao, error) {
			return d.Estoque.SalvarCotacao(ctx, uuid.Nil, in)
		})
	def(b, &mcp.Tool{Name: "opcoes_de_estoque", Description: "Lista as situações de compra (e o que cada uma lança) e os centros de custo.", Annotations: ro},
		func(ctx context.Context, _ struct{}) (OpcoesEstoqueOut, error) {
			var out OpcoesEstoqueOut
			var err error
			if out.Situacoes, err = d.Estoque.ListarSituacoes(ctx); err != nil {
				return out, err
			}
			out.CentrosCusto, err = d.Estoque.ListarCentrosCusto(ctx)
			return out, err
		})
}

// ACaminhoIn é a entrada de listar_transferencias_a_caminho (EST-09).
type ACaminhoIn struct {
	ItemID string `json:"item_id,omitempty" jsonschema:"id (uuid) de um produto; vazio: todos"`
}

// ReceberTransferenciaIn é a entrada de receber_transferencia (EST-02).
type ReceberTransferenciaIn struct {
	ID             string                     `json:"id" jsonschema:"id (uuid) da transferência em trânsito"`
	Itens          []estoque.ReceberItemInput `json:"itens,omitempty" maxItems:"1000" jsonschema:"apenas as linhas recebidas com diferença: ordem, qtd_recebida e motivo"`
	ResolucaoFalta string                     `json:"resolucao_falta,omitempty" jsonschema:"perda (padrão) ou devolver_origem"`
}
