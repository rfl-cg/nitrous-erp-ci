package mcpserver

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/edicao"
	"nitrous/api/internal/platform/idempotencia"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/vendas"
)

type ListarPedidosIn struct {
	Busca            string `json:"busca,omitempty" jsonschema:"cliente, CPF/CNPJ ou número"`
	ClienteID        string `json:"cliente_id,omitempty" jsonschema:"id (uuid) do cliente"`
	SituacaoID       string `json:"situacao_id,omitempty" jsonschema:"id (uuid) da situação"`
	ItemID           string `json:"item_id,omitempty" jsonschema:"documentos com este produto ou serviço"`
	TransportadoraID string `json:"transportadora_id,omitempty" jsonschema:"id (uuid) da transportadora; apenas os documentos transportados por ela"`
	De               string `json:"de,omitempty" jsonschema:"data inicial AAAA-MM-DD"`
	Ate              string `json:"ate,omitempty" jsonschema:"data final AAAA-MM-DD"`
	ValorDe          string `json:"valor_de,omitempty" jsonschema:"total a partir de (R$, ex.: 100,00)"`
	ValorAte         string `json:"valor_ate,omitempty" jsonschema:"total até (R$)"`
	PaginaPedidos    int    `json:"pagina,omitempty" jsonschema:"página (começa em 1)"`
	Colunas          string `json:"colunas,omitempty" jsonschema:"colunas extras separadas por vírgula: nfe, pagamento, separacao, origem, itens, margem (apenas com relatorios.custos.ver), atividade"`
	LojaID           string `json:"loja_id,omitempty" jsonschema:"padrão: a loja da chave; todas = todas as lojas a que ela tem acesso"`
}

type BuscarVendaDevolucaoIn struct {
	Por    string `json:"por,omitempty" jsonschema:"venda (padrão), nfe ou nfce"`
	Numero string `json:"numero" jsonschema:"número da venda; com nfe ou nfce, o número da nota (aceita número/série) ou a chave de 44 caracteres"`
	Serie  string `json:"serie,omitempty" jsonschema:"série da nota, quando o mesmo número existe em mais de uma série"`
	LojaID string `json:"loja_id,omitempty" jsonschema:"padrão: a loja da chave"`
}

type CatalogoCampoIn struct {
	Busca      string `json:"busca,omitempty" jsonschema:"nome, código ou código de barras; todas as palavras, em qualquer ordem"`
	LojaID     string `json:"loja_id,omitempty" jsonschema:"padrão: a loja da chave"`
	GrupoID    string `json:"grupo_id,omitempty" jsonschema:"Só itens deste grupo"`
	ComEstoque bool   `json:"com_estoque,omitempty" jsonschema:"apenas itens com saldo positivo na loja"`
	Desde      string `json:"desde,omitempty" jsonschema:"delta: apenas o que foi alterado depois deste instante (RFC 3339)"`
	IDs        string `json:"ids,omitempty" jsonschema:"apenas estes produtos (ids separados por vírgula)"`
	Pagina     int    `json:"pagina,omitempty" jsonschema:"página (começa em 1)"`
}

type GerarVendaIn struct {
	OrcamentoID   string `json:"orcamento_id" jsonschema:"id (uuid) do orçamento"`
	SituacaoID    string `json:"situacao_id,omitempty" jsonschema:"situação da venda; vazio: a sugerida pelo orçamento ou a padrão"`
	CodigoGerente string `json:"codigo_gerente,omitempty" jsonschema:"código de gerente: libera a venda abaixo do custo ou que excede o limite de crédito do cliente"`
}

type SituacaoPedidoIn struct {
	Campos        edicao.Precondicao `json:"campos,omitempty" jsonschema:"objeto com versao: envie o atualizado_em lido no GET para evitar sobrescrever alterações de outra pessoa (409 se mudou). Sem o campo, mantém o comportamento anterior"`
	Etapa         string             `json:"etapa" jsonschema:"orcamento ou venda"`
	ID            string             `json:"id" jsonschema:"id (uuid) do documento"`
	SituacaoID    string             `json:"situacao_id" jsonschema:"id (uuid) da nova situação"`
	CodigoGerente string             `json:"codigo_gerente,omitempty" jsonschema:"código de gerente: libera, apenas nesta alteração, a venda que excede o limite de crédito do cliente"`
}

type ComissoesIn struct {
	De         string `json:"de,omitempty" jsonschema:"primeiro dia AAAA-MM-DD (padrão: início do mês)"`
	Ate        string `json:"ate,omitempty" jsonschema:"último dia AAAA-MM-DD (padrão: fim do mês)"`
	VendedorID string `json:"vendedor_id,omitempty" jsonschema:"id (uuid) do funcionário vendedor (padrão: todos)"`
	TodasLojas bool   `json:"todas_as_lojas,omitempty" jsonschema:"true soma todas as lojas (padrão: a loja atual)"`
}

type ListarRevisoesOrcamentoIn struct {
	OrcamentoID string `json:"orcamento_id" jsonschema:"id do orçamento"`
}

type ListarRevisoesOrcamentoOut struct {
	Revisoes []vendas.RevisaoResumo `json:"revisoes" jsonschema:"da mais recente para a mais antiga"`
}

type CriarRevisaoOrcamentoIn struct {
	OrcamentoID string `json:"orcamento_id" jsonschema:"id do orçamento (venda concretizada não tem revisão)"`
	Motivo      string `json:"motivo,omitempty" jsonschema:"por que o orçamento foi revisado, até 300 caracteres (ex.: cliente pediu desconto)"`
}

type CompararRevisoesOrcamentoIn struct {
	OrcamentoID string `json:"orcamento_id" jsonschema:"id do orçamento"`
	De          int    `json:"de" jsonschema:"número da revisão de partida (de listar_revisoes_orcamento)"`
	Para        int    `json:"para,omitempty" jsonschema:"número da revisão de chegada; 0 ou vazio: o orçamento atual"`
}

type PreviaFechamentoComissoesIn struct {
	De         string `json:"de" jsonschema:"primeiro dia do período AAAA-MM-DD"`
	Ate        string `json:"ate" jsonschema:"último dia do período AAAA-MM-DD (até hoje)"`
	VendedorID string `json:"vendedor_id,omitempty" jsonschema:"id do funcionário vendedor (padrão: todos)"`
}

type FecharComissoesIn struct {
	De          string   `json:"de" jsonschema:"primeiro dia do período AAAA-MM-DD"`
	Ate         string   `json:"ate" jsonschema:"último dia do período AAAA-MM-DD (até hoje)"`
	VendedorIDs []string `json:"vendedor_ids,omitempty" maxItems:"1000" jsonschema:"ids dos funcionários vendedores a fechar (padrão: todos com saldo)"`
}

type ConsultarValeIn struct {
	Codigo string `json:"codigo" jsonschema:"código do vale-compra, como VC-7K2M9QXA"`
}

type ProrrogarValeIn struct {
	Codigo   string `json:"codigo" jsonschema:"código do vale-compra, como VC-7K2M9QXA"`
	Validade string `json:"validade" jsonschema:"nova validade AAAA-MM-DD, depois de hoje"`
}

type OpcoesVendasOut struct {
	SituacoesOrcamento []vendas.SituacaoPedido `json:"situacoes_orcamento"`
	SituacoesVenda     []vendas.SituacaoPedido `json:"situacoes_venda"`
	Canais             []vendas.CanalVenda     `json:"canais"`
	FormasPagamento    []vendas.FormaPagamento `json:"formas_pagamento"`
}

// GarantiaIn filtra a consulta de garantia (GAR-01).
type GarantiaIn struct {
	Busca  string `json:"busca,omitempty" jsonschema:"cliente: CPF/CNPJ, telefone ou nome"`
	Numero int64  `json:"numero,omitempty" jsonschema:"número da venda"`
	LojaID string `json:"loja_id,omitempty" jsonschema:"padrão: a loja do agente"`
	Pagina int    `json:"pagina,omitempty" jsonschema:"página (1 = primeira)"`
}

// uid lê o id (uuid) que a ferramenta recebeu como texto; malformado dá «campo inválido».
// Vale para todo o mcpserver: não escreva outra variante (DUP-97).
func uid(s, campo string) (uuid.UUID, error) {
	id, err := uuid.Parse(s)
	if err != nil {
		return id, apperr.InvalidMsg(campo + " inválido")
	}
	return id, nil
}

// uidDeRegistro é o uid do registro que uma ferramenta atualizar_* altera (ROB-144). O id zerado também é recusado: nos services ele
// quer dizer «cadastrar», e a pessoa que aprovasse «Alterar venda» veria nascer uma venda nova. Toda atualizar_* com id passa por aqui.
func uidDeRegistro[T string | uuid.UUID](v T) (uuid.UUID, error) {
	var id uuid.UUID
	switch x := any(v).(type) {
	case uuid.UUID:
		id = x
	case string:
		var err error
		if id, err = uid(x, "id"); err != nil {
			return uuid.Nil, err
		}
	}
	if id == uuid.Nil {
		return uuid.Nil, apperr.InvalidMsg("id inválido")
	}
	return id, nil
}

// uidDeRegistroOpcional é o id de uma ferramenta que cadastra sem ele e edita com ele (salvar_*, MCP-70): ausente ou vazio vira
// uuid.Nil (cadastrar); dado e zerado é recusado, para a aprovação de «Criar ou alterar» não cadastrar quando a pessoa pensa alterar.
// Nos campos uuid.UUID use o ponteiro: só ele separa o ausente do zerado.
func uidDeRegistroOpcional[T string | *uuid.UUID](v T, campo string) (uuid.UUID, error) {
	var id uuid.UUID
	switch x := any(v).(type) {
	case *uuid.UUID:
		if x == nil {
			return uuid.Nil, nil
		}
		id = *x
	case string:
		if x == "" {
			return uuid.Nil, nil
		}
		var err error
		if id, err = uid(x, campo); err != nil {
			return uuid.Nil, err
		}
	}
	if id == uuid.Nil {
		return uuid.Nil, apperr.InvalidMsg(campo + " inválido")
	}
	return id, nil
}

// campoDoID é o argumento que escolhe o registro numa ferramenta atualizar_* ou salvar_*: «id», salvo o declarado em gravacoes.
func campoDoID(ferramenta string) string {
	if !strings.HasPrefix(ferramenta, "atualizar_") && !strings.HasPrefix(ferramenta, "salvar_") {
		return ""
	}
	if g := gravacoes[ferramenta]; g.de != "" {
		return g.de
	}
	return "id"
}

// recusaIDAntesDaFila (ROB-144, MCP-70) leva a recusa do id zerado à validação do pedido: não nasce pedido de aprovação (a chamada
// segue para a ferramenta, ou é respondida pelo porteiro na escrita que só roda aprovada, com «id inválido»), e o pedido antigo com id
// zerado falha com a mesma frase.
// Sem o id (opcional) a ferramenta decide, como antes.
func recusaIDAntesDaFila(campo string, validar func(json.RawMessage) error) func(json.RawMessage) error {
	return func(raw json.RawMessage) error {
		var a map[string]any
		if json.Unmarshal(raw, &a) == nil {
			s, _ := a[campo].(string)
			if _, err := uidDeRegistroOpcional(s, campo); err != nil {
				return err
			}
		}
		return validar(raw)
	}
}

// recusaIDsAntesDoPedido (MCP-71) confere os argumentos que são ids de registro («id», «ids» e os «*_id»/«*_ids» descritos como
// uuid) das escritas que só rodam aprovadas: malformado, zerado em «id»/«ids» ou vazio no obrigatório não abre pedido que só
// falharia na hora de aprovar. O opcional vazio fica para a ferramenta.
func recusaIDsAntesDoPedido(entrada *jsonschema.Schema, validar func(json.RawMessage) error) func(json.RawMessage) error {
	var campos []string
	for nome, p := range entrada.Properties {
		proprio := nome == "id" || nome == "ids"
		referencia := (strings.HasSuffix(nome, "_id") || strings.HasSuffix(nome, "_ids")) && strings.Contains(p.Description, "uuid")
		if proprio || referencia {
			campos = append(campos, nome)
		}
	}
	slices.Sort(campos) // o mesmo campo responde sempre, com mais de um errado
	return func(raw json.RawMessage) error {
		if err := validar(raw); err != nil {
			return err
		}
		var a map[string]any
		if json.Unmarshal(raw, &a) != nil { //json:ok argumentos da chamada do agente: o ilegível já foi recusado pelo esquema
			return nil
		}
		for _, campo := range campos {
			valores, lista := a[campo].([]any)
			if !lista {
				s, ok := a[campo].(string)
				if !ok || (s == "" && !slices.Contains(entrada.Required, campo)) {
					continue
				}
				valores = []any{s}
			}
			for _, v := range valores {
				s, _ := v.(string)
				id, err := uid(s, campo)
				if err != nil {
					return err
				}
				if id == uuid.Nil && (campo == "id" || campo == "ids") {
					return apperr.InvalidMsg(campo + " inválido")
				}
			}
		}
		return nil
	}
}

// uidOpcional é o uid de um campo opcional: vazio vira uuid.Nil; malformado continua erro.
func uidOpcional(s, campo string) (uuid.UUID, error) {
	if s == "" {
		return uuid.Nil, nil
	}
	return uid(s, campo)
}

// uidPonteiro é o uid de um campo opcional que o service recebe como ponteiro: vazio vira nil.
func uidPonteiro(s, campo string) (*uuid.UUID, error) {
	if s == "" {
		return nil, nil
	}
	id, err := uid(s, campo)
	if err != nil {
		return nil, err
	}
	return &id, nil
}

type DevolucaoVendaIn struct {
	vendas.DevolucaoInput
	IdempotencyKey string `json:"idempotency_key,omitempty" jsonschema:"chave de idempotência (até 64 caracteres): repetir a chamada com a mesma chave e o mesmo conteúdo devolve a mesma resposta, sem gravar novamente"`
}

func addVendas(b *builder, d Deps) {
	b.em(acesso.IAVendas)
	ro := &mcp.ToolAnnotations{ReadOnlyHint: true}
	escrita := &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}
	filtro := func(in ListarPedidosIn) vendas.FiltroPedidos {
		return vendas.FiltroPedidos{LojaID: in.LojaID, Q: in.Busca, ClienteID: in.ClienteID, SituacaoID: in.SituacaoID, ItemID: in.ItemID, TransportadoraID: in.TransportadoraID, ValorDe: in.ValorDe, ValorAte: in.ValorAte, De: in.De, Ate: in.Ate, Page: in.PaginaPedidos, PerPage: 0, Colunas: in.Colunas}
	}
	def(b, &mcp.Tool{Name: "consultar_catalogo_campo", Description: "Catálogo para vender em campo: itens com grupo, foto, preço em cada tabela da loja, variações e saldo na loja, mais a contagem por grupo. A busca em q exige todas as palavras. com_estoque=true só traz itens com saldo; desde (data e hora RFC 3339 do sincronizado_em anterior) retorna apenas o que foi alterado, com a lista de removidos. Sem a visão completa (itens.produtos.editar), são exibidos apenas itens com saldo ou de grupo liberado para ficar sem estoque no campo. O custo só é retornado com relatorios.custos.ver. 100 por página.", Annotations: ro},
		func(ctx context.Context, in CatalogoCampoIn) (vendas.CatalogoCampo, error) {
			return d.Vendas.ObterCatalogoCampo(ctx, vendas.FiltroCampo{Q: in.Busca, LojaID: in.LojaID, GrupoID: in.GrupoID, ComEstoque: in.ComEstoque, Desde: in.Desde, IDs: in.IDs, Page: in.Pagina, PerPage: 100})
		})
	def(b, &mcp.Tool{Name: "buscar_venda_devolucao", Description: "Localiza a venda em devolução e mostra o que ainda é possível devolver (vendido, já devolvido e disponível por linha). Busca pelo número da venda (por=venda) ou pela NF-e/NFC-e autorizada (por=nfe ou nfce), com o número da nota (e a série, se o mesmo número existir em duas) ou a chave de 44 caracteres. Nota cancelada, denegada ou inutilizada não é aceita. Use o pedido_id para registrar_devolucao.", Annotations: ro},
		func(ctx context.Context, in BuscarVendaDevolucaoIn) (vendas.VendaParaDevolucao, error) {
			return d.Vendas.BuscarVenda(ctx, vendas.FiltroBuscaVenda{Por: in.Por, Numero: in.Numero, Serie: in.Serie, LojaID: in.LojaID})
		})
	def(b, &mcp.Tool{Name: "consultar_garantia", Description: "Garantia dos itens vendidos (GAR-01): por cliente (CPF/CNPJ, telefone ou nome em busca) ou pelo numero da venda, lista os itens comprados com o fim da garantia gravado na venda e a situacao (em_garantia, vencida ou sem_garantia). pode_devolver indica que a devolucao da venda ainda se justifica. Leitura. 25 por pagina.", Annotations: ro},
		func(ctx context.Context, in GarantiaIn) (vendas.PaginaGarantia, error) {
			return d.Vendas.ConsultarGarantia(ctx, vendas.FiltroGarantia{Q: in.Busca, Numero: in.Numero, LojaID: in.LojaID, Page: in.Pagina})
		})
	for _, etapa := range []string{vendas.Orcamento, vendas.Venda} {
		etapa := etapa
		nome := map[string]string{vendas.Orcamento: "orcamento", vendas.Venda: "venda"}[etapa]
		plural := nome + "s"
		def(b, &mcp.Tool{Name: "listar_" + plural, Description: "Lista " + plural + " da loja da chave (loja_id=todas: de todas as lojas a que ela tem acesso) com cliente, loja, data, situação e valor, mais o resumo por situação. 25 por página.", Annotations: ro},
			func(ctx context.Context, in ListarPedidosIn) (vendas.PaginaPedidos, error) {
				return d.Vendas.Listar(ctx, etapa, filtro(in))
			})
		def(b, &mcp.Tool{Name: "ver_" + nome, Description: "Mostra o " + nome + " completo: itens (com variação e tabela de preço), totais, parcelas, situação, link do cliente e a assinatura digital (assinatura.estado: nao_exigida, pendente, assinado ou alterado = documento mudou depois do aceite; com nome, data, IP e hash).", Annotations: ro},
			func(ctx context.Context, in IDIn) (vendas.Pedido, error) {
				id, err := uid(in.ID, "id")
				if err != nil {
					return vendas.Pedido{}, err
				}
				return d.Vendas.Obter(ctx, etapa, id)
			})
		def(b, &mcp.Tool{Name: "visto_" + nome, Description: "CRM-G12: quando o cliente abriu o link do " + nome + " (primeira e última abertura, quantidade de sessões diferentes e o tipo de aparelho). Conta apenas aberturas reais da página (robôs de e-mail e pré-visualizações não são contados) e nada é registrado se o rastreio do link estiver desativado (nao_rastrear). Sem IP.", Annotations: ro},
			func(ctx context.Context, in IDIn) (vendas.VistoLink, error) {
				id, err := uid(in.ID, "id")
				if err != nil {
					return vendas.VistoLink{}, err
				}
				v, err := d.Vendas.Visto(ctx, etapa, id)
				for i := range v.Aberturas {
					v.Aberturas[i].Rede = "" // o prefixo da rede não vai a um provedor de IA
				}
				return v, err
			})
		def(b, &mcp.Tool{Name: "criar_" + nome, Description: "Cria um " + nome + ". Itens: item_id (para produto com grade, o id da variação), quantidade e, opcionalmente, tabela_id e valor_unit (vazio: preço da tabela). Sem situacao_id usa a padrão. Veja opcoes_de_vendas. Item com opcional=true (só orçamento) aparece para o cliente, mas só soma no total quando ele o aceita no link (opcional_aceito=true). Pela chave de API vale o desconto máximo e as regras de venda do funcionário que criou a chave (sem código de gerente). Com idempotency_key (até 64 caracteres), repetir a chamada devolve o mesmo documento em vez de criar outro. Requer escopo mcp:write.", Annotations: escrita},
			func(ctx context.Context, in CriarPedidoIn) (vendas.Pedido, error) {
				ctx, err := idempotencia.ComChave(ctx, "mcp:criar-"+etapa, in.IdempotencyKey, in.PedidoInput)
				if err != nil {
					return vendas.Pedido{}, err
				}
				return d.Vendas.Criar(ctx, etapa, in.PedidoInput)
			})
		def(b, &mcp.Tool{Name: "atualizar_" + nome, Description: "Edita um " + nome + " existente. Envie os dados completos no campo campos (itens opcionais: mantenha opcional e opcional_aceito como vieram de ver_" + nome + "). Para proteger contra edições simultâneas, copie atualizado_em de ver_" + nome + " para campos.versao. Requer escopo mcp:write.", Annotations: escrita},
			func(ctx context.Context, in AtualizarPedidoIn) (vendas.Pedido, error) {
				id, err := uidDeRegistro(in.ID)
				if err != nil {
					return vendas.Pedido{}, err
				}
				return d.Vendas.Atualizar(ctx, etapa, id, in.Campos)
			})
	}
	def(b, &mcp.Tool{Name: "listar_revisoes_orcamento", Description: "Histórico de revisões de um orçamento (número, motivo, quem criou, total e quantidade de linhas), da mais recente para a mais antiga.", Annotations: ro},
		func(ctx context.Context, in ListarRevisoesOrcamentoIn) (ListarRevisoesOrcamentoOut, error) {
			id, err := uid(in.OrcamentoID, "orcamento_id")
			if err != nil {
				return ListarRevisoesOrcamentoOut{}, err
			}
			r, err := d.Vendas.ListarRevisoes(ctx, id)
			return ListarRevisoesOrcamentoOut{Revisoes: r}, err
		})
	def(b, &mcp.Tool{Name: "comparar_revisoes_orcamento", Description: "Compara duas revisões de um orçamento (ou uma revisão com o orçamento atual): linhas adicionadas, removidas e alteradas (quantidade, preço, desconto), campos alterados (validade, desconto, frete, parcelas, observações) e a diferença de total.", Annotations: ro},
		func(ctx context.Context, in CompararRevisoesOrcamentoIn) (vendas.Comparacao, error) {
			id, err := uid(in.OrcamentoID, "orcamento_id")
			if err != nil {
				return vendas.Comparacao{}, err
			}
			return d.Vendas.CompararRevisoes(ctx, id, in.De, in.Para)
		})
	def(b, &mcp.Tool{Name: "criar_revisao_orcamento", Description: "Nova revisão: registra o estado atual do orçamento (itens, preços, descontos, parcelas, validade, observações). O orçamento continua o mesmo documento, com o mesmo número e link. Apenas orçamento: venda concretizada é recusada. Requer escopo mcp:write.", Annotations: escrita},
		func(ctx context.Context, in CriarRevisaoOrcamentoIn) (vendas.Revisao, error) {
			id, err := uid(in.OrcamentoID, "orcamento_id")
			if err != nil {
				return vendas.Revisao{}, err
			}
			return d.Vendas.CriarRevisao(ctx, id, in.Motivo)
		})
	def(b, &mcp.Tool{Name: "gerar_venda", Description: "Converte um orçamento em venda (o mesmo documento ganha o número de venda; a baixa de estoque segue a situação). Requer escopo mcp:write.", Annotations: escrita},
		func(ctx context.Context, in GerarVendaIn) (vendas.Pedido, error) {
			id, err := uid(in.OrcamentoID, "orcamento_id")
			if err != nil {
				return vendas.Pedido{}, err
			}
			var sit *uuid.UUID
			if in.SituacaoID != "" {
				x, err := uid(in.SituacaoID, "situacao_id")
				if err != nil {
					return vendas.Pedido{}, err
				}
				sit = &x
			}
			return d.Vendas.GerarVendaComCodigo(ctx, id, sit, in.CodigoGerente)
		})
	def(b, &mcp.Tool{Name: "recompra_venda", Description: "Refaz o pedido: gera um ORÇAMENTO (rascunho, sem baixar estoque nem lançar financeiro) a partir de uma venda anterior, com os preços atuais, e devolve as alterações de preço, os itens fora de linha e as faltas no estoque da loja. Requer escopo mcp:write.", Annotations: escrita},
		func(ctx context.Context, in struct {
			VendaID string `json:"venda_id" jsonschema:"id da venda a refazer"`
		}) (vendas.RecompraResultado, error) {
			id, err := uid(in.VendaID, "venda_id")
			if err != nil {
				return vendas.RecompraResultado{}, err
			}
			return d.Vendas.Recompra(ctx, id)
		})
	def(b, &mcp.Tool{Name: "alterar_situacao_pedido", Description: "Altera a situação de um orçamento ou venda (na venda, pode baixar ou estornar o estoque e lançar ou estornar as contas a receber; bloqueia se alguma já foi recebida, e o limite de crédito do cliente barra ou avisa). Requer escopo mcp:write.", Annotations: escrita},
		func(ctx context.Context, in SituacaoPedidoIn) (vendas.Pedido, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return vendas.Pedido{}, err
			}
			sit, err := uid(in.SituacaoID, "situacao_id")
			if err != nil {
				return vendas.Pedido{}, err
			}
			if in.Etapa != vendas.Orcamento {
				in.Etapa = vendas.Venda
			}
			return d.Vendas.TrocarSituacaoComCodigo(ctx, in.Etapa, id, sit, in.CodigoGerente, in.Campos.Versao)
		})
	def(b, &mcp.Tool{Name: "listar_orcamentos_para_retomar", Description: "Orçamentos abertos do dono da chave que estão sem resposta há dias ou próximos da validade (a rotina é ativada em Vendas › Configurações de vendas › Configurações; desativada, a lista é retornada vazia). Somente leitura: nada é enviado ao cliente.", Annotations: ro},
		func(ctx context.Context, _ struct{}) (vendas.ListaRetomar, error) {
			return d.Vendas.ListarParaRetomar(ctx)
		})
	def(b, &mcp.Tool{Name: "enviar_pedido_whatsapp", Description: "Envia o PDF de um orçamento ou venda ao cliente por WhatsApp, pela fila de mensagens (consentimento do contato, horário de silêncio e limites valem). O agente apenas verifica o consentimento: nunca o concede (a confirmação é feita por um usuário, na tela). Sem consentimento, nada é enfileirado e o resultado é retornado com bloqueada = true. O envio real só ocorre quando a plataforma o ativa; em teste usa o provedor simulado. Requer escopo mcp:write e aprovação. No WhatsApp oficial (Meta), fora da janela de 24 h, o PDF só é enviado com modelo_oficial aprovado que tenha documento no cabeçalho (e modelo_variaveis na ordem de {{1}}, {{2}}…); não informe texto junto.", Annotations: escrita},
		func(ctx context.Context, in EnviarWhatsAppIn) (vendas.EnvioWhatsAppResultado, error) {
			if err := soPelaAprovacao(ctx); err != nil {
				return vendas.EnvioWhatsAppResultado{}, err
			}
			id, err := uid(in.ID, "id")
			if err != nil {
				return vendas.EnvioWhatsAppResultado{}, err
			}
			if in.Etapa != vendas.Orcamento {
				in.Etapa = vendas.Venda
			}
			return d.Vendas.EnviarWhatsApp(ctx, in.Etapa, id, vendas.EnviarWhatsAppInput{Para: in.Para, Texto: in.Texto, Chave: in.Chave, ModeloOficial: in.ModeloOficial, ModeloIdioma: in.ModeloIdioma, ModeloVariaveis: in.ModeloVariaveis})
		})
	def(b, &mcp.Tool{Name: "relatorio_comissoes", Description: "Comissões de vendedores por período: as vendas concretizadas de cada um, a base de cálculo, o percentual e a comissão, com total por vendedor e geral. Liberação integral (na venda) ou ao receber (proporcional às baixas do período). Quem não vê todos recebe apenas a própria comissão; a chave somente de leitura (mcp:read) segue essa regra com o funcionário do criador da chave: vê apenas a comissão dele (403 se o criador não está vinculado a um funcionário).", Annotations: ro},
		func(ctx context.Context, in ComissoesIn) (vendas.RelatorioComissoes, error) {
			fl := vendas.FiltroComissoes{De: in.De, Ate: in.Ate, VendedorID: in.VendedorID}
			if in.TodasLojas {
				fl.LojaID = "todas"
			}
			return d.Vendas.Comissoes(ctx, fl)
		})
	def(b, &mcp.Tool{Name: "previa_fechamento_comissoes", Description: "Prévia do fechamento de comissões de um período, sem salvar nada: por vendedor, a comissão das vendas ainda não fechadas, o estorno das devoluções (inclusive devoluções tardias, descontadas neste fechamento) e o valor da conta a pagar que seria gerada. Vendas já fechadas não entram novamente. Com chave de API, exibe apenas as suas comissões (as do funcionário que criou a chave); para ver as de todos, use uma sessão com a permissão de ver as comissões de todos.", Annotations: ro},
		func(ctx context.Context, in PreviaFechamentoComissoesIn) (vendas.PreviaFechamento, error) {
			return d.Vendas.PreviaFechamento(ctx, vendas.FiltroPreviaFechamento{De: in.De, Ate: in.Ate, VendedorID: in.VendedorID})
		})
	def(b, &mcp.Tool{Name: "fechar_comissoes", Description: "Fecha as comissões de um período: fixa os valores (vendas menos estorno de devoluções) e gera UMA conta a pagar por vendedor (categoria Comissões, favorecido o funcionário), marcando as vendas como comissionadas. Movimenta valores, por isso exige aprovação humana. Informe de e ate (até hoje) e, opcionalmente, vendedor_ids (vazio: todos com saldo). Use antes previa_fechamento_comissoes. A chave de API não fecha por conta própria (o escopo mcp:write não inclui a permissão de fechar comissões): o pedido fica pendente e só é executado se um usuário com a permissão de fechar comissões o aprovar, com as permissões dele; também é possível fechar pela tela.", Annotations: escrita},
		func(ctx context.Context, in FecharComissoesIn) (vendas.ResultadoFechamento, error) {
			ids := make([]uuid.UUID, 0, len(in.VendedorIDs))
			for _, v := range in.VendedorIDs {
				id, err := uid(v, "vendedor_ids")
				if err != nil {
					return vendas.ResultadoFechamento{}, err
				}
				ids = append(ids, id)
			}
			return d.Vendas.FecharComissoes(ctx, vendas.FecharComissoesInput{De: in.De, Ate: in.Ate, VendedorIDs: ids})
		})
	def(b, &mcp.Tool{Name: "opcoes_de_vendas", Description: "Situações de orçamento e de venda (e o que cada uma faz), canais de venda e formas de pagamento.", Annotations: ro},
		func(ctx context.Context, _ struct{}) (OpcoesVendasOut, error) {
			var out OpcoesVendasOut
			var err error
			if out.SituacoesOrcamento, err = d.Vendas.ListarSituacoes(ctx, vendas.Orcamento); err != nil {
				return out, err
			}
			if out.SituacoesVenda, err = d.Vendas.ListarSituacoes(ctx, vendas.Venda); err != nil {
				return out, err
			}
			if out.Canais, err = d.Vendas.ListarCanais(ctx); err != nil {
				return out, err
			}
			out.FormasPagamento, err = d.Vendas.ListarFormas(ctx)
			return out, err
		})
	def(b, &mcp.Tool{Name: "registrar_devolucao", Description: "Registra a troca ou devolução de itens de uma venda: devolve o estoque (se a venda baixou) e devolve o valor. Informe pedido_id (id da venda), tipo (devolucao ou troca), itens (ordem = nº da linha da venda, quantidade) e destino: estorno (dinheiro: gera uma saída no Financeiro) ou vale (gera vale-compra; na troca é sempre vale). A quantidade máxima é a vendida menos a já devolvida. Requer escopo mcp:write.", Annotations: escrita},
		func(ctx context.Context, in DevolucaoVendaIn) (vendas.Devolucao, error) {
			ctx, err := idempotencia.ComChave(ctx, "mcp:registrar-devolucao", in.IdempotencyKey, in.DevolucaoInput)
			if err != nil {
				return vendas.Devolucao{}, err
			}
			return d.Vendas.RegistrarDevolucao(ctx, in.DevolucaoInput)
		})
	def(b, &mcp.Tool{Name: "consultar_vale_compra", Description: "Consulta um vale-compra pelo código: saldo, cliente (vazio: qualquer pessoa), validade (vazio: não vence), situação (vencido = validade expirada com saldo; não é aceito em venda até ser prorrogado) e histórico de créditos e usos.", Annotations: ro},
		func(ctx context.Context, in ConsultarValeIn) (vendas.ValeCompra, error) {
			return d.Vendas.ConsultarVale(ctx, in.Codigo)
		})
	def(b, &mcp.Tool{Name: "documento_vale", Description: "Comprovante do vale-compra para entregar ao cliente: código, valor, saldo, cliente (vazio: avulso), validade (texto pronto: «Válido até DD/MM/AAAA» ou «Sem prazo de validade») e o QR Code (SVG) com o código. Somente leitura.", Annotations: ro},
		func(ctx context.Context, in ConsultarValeIn) (vendas.ComprovanteVale, error) {
			v, err := d.Vendas.ConsultarVale(ctx, in.Codigo)
			if err != nil {
				return vendas.ComprovanteVale{}, err
			}
			return d.Vendas.ComprovanteVale(ctx, v.ID)
		})
	def(b, &mcp.Tool{Name: "prorrogar_vale", Description: "Altera a validade de um vale-compra (pelo código) para uma data depois de hoje: o vale vencido volta a ser aceito em vendas com o mesmo saldo. A nova data precisa ser posterior à atual (prorrogar não reduz o prazo); vale sem validade não vence e não é prorrogado; cancelado ou já usado não é alterado. Registra a data anterior e a nova na auditoria. Exige vendas.vales.editar. Requer escopo mcp:write.", Annotations: escrita},
		func(ctx context.Context, in ProrrogarValeIn) (vendas.ValeCompra, error) {
			v, err := d.Vendas.ConsultarVale(ctx, in.Codigo)
			if err != nil {
				return v, err
			}
			return d.Vendas.ProrrogarVale(ctx, v.ID, vendas.ProrrogarValeInput{Validade: in.Validade})
		})
}

type AtualizarPedidoIn struct {
	ID     string              `json:"id" jsonschema:"id (uuid) do pedido"`
	Campos vendas.PedidoEdicao `json:"campos" jsonschema:"dados completos do pedido; consulte ver_ antes de editar"`
}

// CriarPedidoIn é o PedidoInput com a chave de idempotência (W-04).
type CriarPedidoIn struct {
	vendas.PedidoInput
	IdempotencyKey string `json:"idempotency_key,omitempty" jsonschema:"chave de idempotência (até 64 caracteres): repetir a chamada devolve o mesmo documento"`
}

type EnviarWhatsAppIn struct {
	ID              string   `json:"id" jsonschema:"id (uuid) do orçamento ou da venda"`
	Etapa           string   `json:"etapa,omitempty" jsonschema:"orcamento ou venda (padrão: venda)"`
	Para            string   `json:"para,omitempty" jsonschema:"telefone com DDD (padrão: o do cliente do documento)"`
	Texto           string   `json:"texto,omitempty" jsonschema:"texto da mensagem; vazio usa o modelo da empresa"`
	Chave           string   `json:"chave,omitempty" jsonschema:"chave de idempotência: repetir com a mesma chave não duplica o envio"`
	ModeloOficial   string   `json:"modelo_oficial,omitempty" jsonschema:"WhatsApp oficial (Meta): nome do modelo aprovado com documento (PDF) no cabeçalho (vale também fora da janela de 24 h)"`
	ModeloIdioma    string   `json:"modelo_idioma,omitempty" jsonschema:"idioma do modelo oficial (padrão pt_BR)"`
	ModeloVariaveis []string `json:"modelo_variaveis,omitempty" maxItems:"20" jsonschema:"variáveis {{1}}, {{2}}… do modelo oficial, na ordem"`
}
