package mcpserver

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/edicao"
	"nitrous/api/internal/platform/idempotencia"
	"nitrous/api/internal/vendas"
)

// MCP-57: Vendas e orçamentos passa à paridade por operação. As ferramentas daqui chamam o mesmo vendas.Service das rotas HTTP: permissões, loja, versão e o
// custo escondido de quem não tem relatorios.custos.ver (paraSaida, podeVerCusto) são os dele. Uma ferramenta serve a orçamento e a venda (campo etapa), como
// ver_ e criar_ já fazem em pares. Tudo o que fala com o cliente (enviar_pedidos), apaga documento (excluir_pedidos, agrupar_vendas), emite ou cancela vale e
// mexe nas metas ou no fechamento de comissões só passa pela fila de aprovação (exigeAprovacao + soPelaAprovacao): o agente pede, uma pessoa aprova e o service
// roda com a permissão de quem aprovou. Ficam fora do agente, com o motivo em mcpparidade/dominios_test.go, a assinatura presencial (traço desenhado na tela
// diante do cliente), a imagem dela e a impressão (PDF).

type PedidoEtapaIn struct {
	Etapa string `json:"etapa" jsonschema:"orcamento ou venda"`
	ID    string `json:"id" jsonschema:"id (uuid) do orçamento ou da venda"`
}

type PedidosEtapaIDsIn struct {
	Etapa string   `json:"etapa" jsonschema:"orcamento ou venda"`
	IDs   []string `json:"ids" minItems:"1" maxItems:"1000" jsonschema:"ids (uuid) dos documentos, de 1 a 200 por chamada"`
}

type AgruparVendasIn struct {
	IDs []string `json:"ids" minItems:"2" maxItems:"1000" jsonschema:"ids (uuid) das vendas do mesmo cliente, de 2 a 200"`
}

type EnviarPedidosIn struct {
	Etapa          string   `json:"etapa" jsonschema:"orcamento ou venda"`
	IDs            []string `json:"ids" minItems:"1" maxItems:"1000" jsonschema:"ids (uuid) dos documentos a enviar, de 1 a 200 por chamada"`
	Canal          string   `json:"canal,omitempty" jsonschema:"email (padrão: o e-mail é efetivamente enviado) ou whatsapp (apenas registra o envio e devolve o texto pronto com o link)"`
	Para           string   `json:"para,omitempty" jsonschema:"e-mail ou telefone de destino; vazio: o do cadastro do cliente"`
	MensagemID     string   `json:"mensagem_id,omitempty" jsonschema:"id (uuid) da mensagem de venda (listar_mensagens_venda); vazio: a mensagem padrão"`
	IdempotencyKey string   `json:"idempotency_key,omitempty" jsonschema:"chave de idempotência (até 64 caracteres): repetir a chamada com a mesma chave e o mesmo conteúdo não envia novamente e devolve o que o primeiro envio fez"`
}

// EnviarAssinaturasIn é a entrada de enviar_pedidos_para_assinatura (ASS-01): as mesmas etapa, ids e canal do envio comum, sem destino nem mensagem.
type EnviarAssinaturasIn struct {
	Etapa string   `json:"etapa" jsonschema:"orcamento ou venda"`
	IDs   []string `json:"ids" minItems:"1" maxItems:"1000" jsonschema:"ids (uuid) dos documentos, de 1 a 200 por chamada"`
	Canal string   `json:"canal,omitempty" jsonschema:"email (padrão: o e-mail é efetivamente enviado) ou whatsapp (apenas registra o envio feito pelo link wa.me)"`
}

func (in EnviarAssinaturasIn) validar() (string, error) {
	return EnviarPedidosIn{Etapa: in.Etapa, IDs: in.IDs, Canal: in.Canal}.validar()
}

type AnotarPedidoIn struct {
	Etapa   string   `json:"etapa" jsonschema:"orcamento ou venda"`
	ID      string   `json:"id" jsonschema:"id (uuid) do orçamento ou da venda"`
	Texto   string   `json:"texto" minLength:"1" maxLength:"4000" jsonschema:"o comentário da equipe, de 1 a 4000 caracteres"`
	Mencoes []string `json:"mencoes,omitempty" maxItems:"200" jsonschema:"ids (uuid) dos usuários mencionados com @"`
}

type MotivoPerdaOrcamentoIn struct {
	edicao.Precondicao
	ID       string `json:"id" jsonschema:"id (uuid) do orçamento"`
	MotivoID string `json:"motivo_id,omitempty" jsonschema:"id (uuid) do motivo de perda (listar_motivos_perda); vazio remove o motivo"`
}

type RevisaoOrcamentoIn struct {
	OrcamentoID string `json:"orcamento_id" jsonschema:"id (uuid) do orçamento"`
	Numero      int    `json:"numero" jsonschema:"número da revisão (listar_revisoes_orcamento)"`
}

type RestaurarRevisaoOrcamentoIn struct {
	edicao.Precondicao
	OrcamentoID string `json:"orcamento_id" jsonschema:"id (uuid) do orçamento"`
	Numero      int    `json:"numero" jsonschema:"número da revisão a restaurar (listar_revisoes_orcamento)"`
}

type ItemParaVendaIn struct {
	ID     string `json:"id" jsonschema:"id (uuid) do produto ou serviço"`
	LojaID string `json:"loja_id,omitempty" jsonschema:"id (uuid) da loja; padrão: a loja da chave"`
}

type ListarDevolucoesIn struct {
	Busca        string `json:"busca,omitempty" jsonschema:"cliente, código da devolução ou número da venda"`
	LojaID       string `json:"loja_id,omitempty" jsonschema:"id (uuid) da loja; padrão: a loja da chave"`
	PedidoNumero int64  `json:"pedido_numero,omitempty" jsonschema:"número da venda"`
	Tipo         string `json:"tipo,omitempty" jsonschema:"devolucao ou troca; vazio: os dois"`
	ClienteID    string `json:"cliente_id,omitempty" jsonschema:"id (uuid) do cliente; apenas as devoluções das vendas dele"`
	De           string `json:"de,omitempty" jsonschema:"devolvido a partir de AAAA-MM-DD"`
	Ate          string `json:"ate,omitempty" jsonschema:"devolvido até AAAA-MM-DD"`
	ValorDe      string `json:"valor_de,omitempty" jsonschema:"valor devolvido mínimo, em reais"`
	ValorAte     string `json:"valor_ate,omitempty" jsonschema:"valor devolvido máximo, em reais"`
	Pagina       int    `json:"pagina,omitempty" jsonschema:"página (1 = primeira)"`
}

type ListarValesCompraIn struct {
	Busca     string `json:"busca,omitempty" jsonschema:"código do vale ou cliente"`
	ClienteID string `json:"cliente_id,omitempty" jsonschema:"id (uuid) do cliente"`
	Situacao  string `json:"situacao,omitempty" jsonschema:"ativo, usado ou cancelado; vazio: todos"`
	Pagina    int    `json:"pagina,omitempty" jsonschema:"página (1 = primeira)"`
}

type CriarValeCompraIn struct {
	ClienteID  string `json:"cliente_id,omitempty" jsonschema:"id (uuid) do cliente; vazio: válido para qualquer pessoa"`
	Valor      string `json:"valor" jsonschema:"valor do vale, em reais, maior que zero (ex.: 50,00)"`
	Observacao string `json:"observacao,omitempty" maxLength:"200" jsonschema:"observação do vale, até 200 caracteres"`
}

type ListarMetasVendaIn struct {
	Mes    string `json:"mes,omitempty" jsonschema:"AAAA-MM; padrão: o mês atual"`
	LojaID string `json:"loja_id,omitempty" jsonschema:"id (uuid) da loja; vazio: todas as lojas a que a chave tem acesso"`
}

type SalvarMetaVendaIn struct {
	edicao.Precondicao
	ID         string `json:"id,omitempty" jsonschema:"id (uuid) da meta a alterar (listar_metas_venda); vazio: criar uma nova"`
	Mes        string `json:"mes" jsonschema:"AAAA-MM"`
	LojaID     string `json:"loja_id" jsonschema:"id (uuid) da loja"`
	VendedorID string `json:"vendedor_id,omitempty" jsonschema:"id (uuid) do funcionário vendedor; vazio: meta da loja"`
	Valor      string `json:"valor" jsonschema:"em reais, maior que zero (ex.: 50000,00)"`
}

type ExcluirMetaVendaIn struct {
	ID string `json:"id" jsonschema:"id (uuid) da meta (listar_metas_venda)"`
}

type CopiarMetasVendaIn struct {
	De   string `json:"de" jsonschema:"mês de origem, AAAA-MM"`
	Para string `json:"para" jsonschema:"mês de destino, AAAA-MM; as metas já existentes nele não são alteradas"`
}

type ListarFechamentosComissoesIn struct {
	VendedorID string `json:"vendedor_id,omitempty" jsonschema:"id (uuid) do funcionário vendedor; quem não vê todos vê apenas os próprios"`
	Situacao   string `json:"situacao,omitempty" jsonschema:"ativos (padrão), desfeitos ou todos"`
}

type FechamentoComissaoIDIn struct {
	ID string `json:"id" jsonschema:"id (uuid) do fechamento (listar_fechamentos_comissoes)"`
}

// etapaDoPedido lê o campo «etapa» das ferramentas que servem a orçamento e a venda.
func etapaDoPedido(s string) (string, error) {
	switch s {
	case vendas.Orcamento, vendas.Venda:
		return s, nil
	}
	return "", apperr.InvalidMsg("etapa inválida: use orcamento ou venda")
}

// pedidoDe lê o par «etapa e id» das ferramentas que agem sobre um documento.
func pedidoDe(in PedidoEtapaIn) (string, uuid.UUID, error) {
	e, err := etapaDoPedido(in.Etapa)
	if err != nil {
		return "", uuid.Nil, err
	}
	u, err := uid(in.ID, "id")
	return e, u, err
}

// canalDoEnvio confere o canal de envio das ferramentas de enviar: vazio vale email, como na rota.
func canalDoEnvio(s string) error {
	if s != "" && s != "email" && s != "whatsapp" {
		return apperr.InvalidMsg("canal inválido: use email ou whatsapp")
	}
	return nil
}

func (in EnviarPedidosIn) validar() (string, error) {
	etapa, err := etapaDoPedido(in.Etapa)
	if err != nil {
		return "", err
	}
	if err := canalDoEnvio(in.Canal); err != nil {
		return "", err
	}
	if _, err := uidOpcional(in.MensagemID, "mensagem_id"); err != nil {
		return "", err
	}
	if _, err := idsDeEmMassa(in.IDs, 1); err != nil {
		return "", err
	}
	return etapa, nil
}

func (in PedidosEtapaIDsIn) validar() (string, error) {
	etapa, err := etapaDoPedido(in.Etapa)
	if err != nil {
		return "", err
	}
	_, err = idsDeEmMassa(in.IDs, 1)
	return etapa, err
}

func (in AnotarPedidoIn) validar() error {
	if _, _, err := pedidoDe(PedidoEtapaIn{Etapa: in.Etapa, ID: in.ID}); err != nil {
		return err
	}
	_, err := uuidsDe("mencoes", in.Mencoes)
	return err
}

func (in ListarValesCompraIn) validar() error {
	switch in.Situacao {
	case "", "ativo", "usado", "cancelado":
	default:
		return apperr.InvalidMsg("situacao inválida: use ativo, usado ou cancelado")
	}
	_, err := uidOpcional(in.ClienteID, "cliente_id")
	return err
}

func (in ListarFechamentosComissoesIn) validar() error {
	switch in.Situacao {
	case "", "ativos", "desfeitos", "todos":
	default:
		return apperr.InvalidMsg("situacao inválida: use ativos, desfeitos ou todos")
	}
	_, err := uidOpcional(in.VendedorID, "vendedor_id")
	return err
}

func (in SalvarMetaVendaIn) validar() (vendas.MetaVendaInput, error) {
	loja, err := uid(in.LojaID, "loja_id")
	if err != nil {
		return vendas.MetaVendaInput{}, err
	}
	vend, err := uidPonteiro(in.VendedorID, "vendedor_id")
	if err != nil {
		return vendas.MetaVendaInput{}, err
	}
	if _, err := uidOpcional(in.ID, "id"); err != nil {
		return vendas.MetaVendaInput{}, err
	}
	return vendas.MetaVendaInput{Precondicao: in.Precondicao, Mes: in.Mes, LojaID: loja, VendedorID: vend, Valor: in.Valor}, nil
}

func init() {
	// Tudo o que a ferramenta recusaria de qualquer jeito é recusado antes de abrir o pedido de aprovação (o mesmo molde de acoes_massa.go).
	validacaoExtra["excluir_pedidos"] = func(raw json.RawMessage) error {
		var in PedidosEtapaIDsIn
		if err := json.Unmarshal(raw, &in); err != nil {
			return err
		}
		_, err := in.validar()
		return err
	}
	validacaoExtra["enviar_pedidos"] = func(raw json.RawMessage) error {
		var in EnviarPedidosIn
		if err := json.Unmarshal(raw, &in); err != nil {
			return err
		}
		_, err := in.validar()
		return err
	}
	validacaoExtra["enviar_pedidos_para_assinatura"] = func(raw json.RawMessage) error {
		var in EnviarAssinaturasIn
		if err := json.Unmarshal(raw, &in); err != nil {
			return err
		}
		_, err := in.validar()
		return err
	}
	validacaoExtra["agrupar_vendas"] = func(raw json.RawMessage) error {
		var in AgruparVendasIn
		if err := json.Unmarshal(raw, &in); err != nil {
			return err
		}
		_, err := idsDeEmMassa(in.IDs, 2)
		return err
	}
	validacaoExtra["copiar_pedido"] = func(raw json.RawMessage) error {
		var in PedidoEtapaIn
		if err := json.Unmarshal(raw, &in); err != nil {
			return err
		}
		_, _, err := pedidoDe(in)
		return err
	}
	validacaoExtra["anotar_pedido"] = func(raw json.RawMessage) error {
		var in AnotarPedidoIn
		if err := json.Unmarshal(raw, &in); err != nil {
			return err
		}
		return in.validar()
	}
	validacaoExtra["atualizar_meta_venda"] = func(raw json.RawMessage) error {
		var in SalvarMetaVendaIn
		if err := json.Unmarshal(raw, &in); err != nil {
			return err
		}
		_, err := in.validar()
		return err
	}
	validacaoExtra["criar_meta_venda"] = func(raw json.RawMessage) error {
		var in SalvarMetaVendaIn
		if err := json.Unmarshal(raw, &in); err != nil {
			return err
		}
		if err := semIDAoCriarMeta(in); err != nil {
			return err
		}
		_, err := in.validar()
		return err
	}
}

// semIDAoCriarMeta recusa o id em criar_meta_venda: ele era ignorado e nascia uma meta nova quando o agente queria alterar uma.
func semIDAoCriarMeta(in SalvarMetaVendaIn) error {
	if in.ID != "" {
		return apperr.InvalidMsg("id não é usado na criação de meta: para alterar, use atualizar_meta_venda")
	}
	return nil
}

func addVendasParidade(b *builder, d Deps) {
	b.em(acesso.IAVendas)
	ro := &mcp.ToolAnnotations{ReadOnlyHint: true}
	s := d.Vendas

	// Leituras do documento: orçamento e venda pelo campo etapa
	def(b, &mcp.Tool{Name: "eventos_pedido", Description: "Histórico de um orçamento ou de uma venda (criação, edições, situação, envios, exclusão), do mais novo ao mais antigo. Exige ver orçamentos ou vendas, conforme a etapa.", Annotations: ro},
		func(ctx context.Context, in PedidoEtapaIn) (ItensComAvisoOut[audit.Evento], error) {
			etapa, id, err := pedidoDe(in)
			if err != nil {
				return ItensComAvisoOut[audit.Evento]{}, err
			}
			l, aviso, err := comAviso(ctx, func(ctx context.Context) ([]audit.Evento, error) { return s.Eventos(ctx, etapa, id) })
			return ItensComAvisoOut[audit.Evento]{Itens: l, AvisoTeto: aviso}, err
		})
	def(b, &mcp.Tool{Name: "listar_anotacoes_pedido", Description: "Anotações da equipe num orçamento ou numa venda, com o autor, a data e as menções. Exige ver orçamentos ou vendas, conforme a etapa.", Annotations: ro},
		func(ctx context.Context, in PedidoEtapaIn) (ItensOut[vendas.AnotacaoPedido], error) {
			etapa, id, err := pedidoDe(in)
			if err != nil {
				return ItensOut[vendas.AnotacaoPedido]{}, err
			}
			l, err := s.Anotacoes(ctx, etapa, id)
			return ItensOut[vendas.AnotacaoPedido]{Itens: l}, err
		})
	def(b, &mcp.Tool{Name: "listar_envios_pedido", Description: "Histórico das mensagens enviadas ao cliente sobre um orçamento ou uma venda (canal, destino, assunto, se foi enviada e o responsável). Apenas consulta: para enviar, use enviar_pedidos. Exige ver orçamentos ou vendas, conforme a etapa.", Annotations: ro},
		func(ctx context.Context, in PedidoEtapaIn) (ItensOut[vendas.EnvioPedido], error) {
			etapa, id, err := pedidoDe(in)
			if err != nil {
				return ItensOut[vendas.EnvioPedido]{}, err
			}
			l, err := s.Envios(ctx, etapa, id)
			return ItensOut[vendas.EnvioPedido]{Itens: l}, err
		})
	def(b, &mcp.Tool{Name: "item_para_venda", Description: "Dados de um produto ou serviço para preencher a linha de um orçamento ou de uma venda: preço em cada tabela da loja, saldo, reservado, variações, kit e aviso de venda do cadastro. O custo só é retornado para quem pode ver custos. Exige ver orçamentos ou vendas. Com loja_id, usa as tabelas e o saldo dessa loja.", Annotations: ro},
		func(ctx context.Context, in ItemParaVendaIn) (vendas.ItemParaVendaInfo, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return vendas.ItemParaVendaInfo{}, err
			}
			loja, err := uidOpcional(in.LojaID, "loja_id")
			if err != nil {
				return vendas.ItemParaVendaInfo{}, err
			}
			return s.ItemParaVenda(ctx, id, loja)
		})
	def(b, &mcp.Tool{Name: "ver_modelo_pedido", Description: "Mostra um modelo de orçamento ou de venda pelo id, com as linhas (quantidade e desconto, sem preço) e a situação de cada item. Para o pedido pronto com o preço de hoje use montar_pedido_de_modelo. Exige ver as opções auxiliares de vendas ou os modelos.", Annotations: ro},
		func(ctx context.Context, in ModeloPedidoIDIn) (vendas.ModeloPedido, error) {
			id, err := uid(in.ModeloID, "modelo_id")
			if err != nil {
				return vendas.ModeloPedido{}, err
			}
			return s.ObterModelo(ctx, id)
		})
	def(b, &mcp.Tool{Name: "ver_revisao_orcamento", Description: "Mostra uma revisão de um orçamento com o registro completo (itens, preços, descontos, parcelas, validade e observações). O número vem de listar_revisoes_orcamento. Exige ver orçamentos.", Annotations: ro},
		func(ctx context.Context, in RevisaoOrcamentoIn) (vendas.Revisao, error) {
			id, err := uid(in.OrcamentoID, "orcamento_id")
			if err != nil {
				return vendas.Revisao{}, err
			}
			return s.ObterRevisao(ctx, id, in.Numero)
		})

	// Devoluções, vale-compras, metas e fechamentos de comissões: leituras
	def(b, &mcp.Tool{Name: "listar_devolucoes", Description: "Lista as trocas e devoluções com cliente, venda, valor e destino (dinheiro ou vale), com filtros de loja, tipo, período e valor, e a soma. 25 por página. Exige ver devoluções.", Annotations: ro},
		func(ctx context.Context, in ListarDevolucoesIn) (vendas.PaginaDevolucoes, error) {
			if _, err := uidOpcional(in.LojaID, "loja_id"); err != nil {
				return vendas.PaginaDevolucoes{}, err
			}
			return s.ListarDevolucoes(ctx, vendas.FiltroDevolucoes{Q: in.Busca, LojaID: in.LojaID, PedidoNumero: in.PedidoNumero, ClienteID: in.ClienteID, Tipo: in.Tipo, De: in.De, Ate: in.Ate, ValorDe: in.ValorDe, ValorAte: in.ValorAte, Page: in.Pagina})
		})
	def(b, &mcp.Tool{Name: "ver_devolucao", Description: "Mostra uma troca ou devolução pelo id: a venda, os itens devolvidos, o valor, o destino (estorno ou vale) e o estoque devolvido. Exige ver devoluções.", Annotations: ro},
		func(ctx context.Context, in IDIn) (vendas.Devolucao, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return vendas.Devolucao{}, err
			}
			return s.ObterDevolucao(ctx, id)
		})
	def(b, &mcp.Tool{Name: "devolucoes_da_venda", Description: "Lista as trocas e devoluções já registradas de uma venda (código, data, tipo, valor e destino). Exige ver devoluções ou ver vendas.", Annotations: ro},
		func(ctx context.Context, in IDIn) (ItensOut[vendas.DevolucaoResumo], error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return ItensOut[vendas.DevolucaoResumo]{}, err
			}
			l, err := s.DevolucoesDoPedido(ctx, id)
			return ItensOut[vendas.DevolucaoResumo]{Itens: l}, err
		})
	def(b, &mcp.Tool{Name: "listar_vales_compra", Description: "Lista os vale-compras (código, cliente, valor, saldo e situação), com a soma dos saldos ativos. Para um vale pelo código use consultar_vale_compra. 25 por página. Exige ver vale-compras.", Annotations: ro},
		func(ctx context.Context, in ListarValesCompraIn) (vendas.PaginaVales, error) {
			if err := in.validar(); err != nil {
				return vendas.PaginaVales{}, err
			}
			return s.ListarVales(ctx, vendas.FiltroVales{Q: in.Busca, ClienteID: in.ClienteID, Situacao: in.Situacao, Page: in.Pagina})
		})
	def(b, &mcp.Tool{Name: "ver_vale_compra", Description: "Mostra um vale-compra pelo id: código, cliente, saldo, situação e o histórico de créditos e usos. Exige ver vale-compras.", Annotations: ro},
		func(ctx context.Context, in IDIn) (vendas.ValeCompra, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return vendas.ValeCompra{}, err
			}
			return s.ObterVale(ctx, id)
		})
	def(b, &mcp.Tool{Name: "listar_metas_venda", Description: "Lista as metas de venda cadastradas de um mês (por loja e por vendedor), com o id de cada uma para alterar ou excluir. Para o progresso em relação ao realizado, use consultar_metas. Quem não vê todos recebe apenas as próprias metas. Exige ver as metas.", Annotations: ro},
		func(ctx context.Context, in ListarMetasVendaIn) (ItensOut[vendas.MetaVenda], error) {
			if _, err := uidOpcional(in.LojaID, "loja_id"); err != nil {
				return ItensOut[vendas.MetaVenda]{}, err
			}
			l, err := s.ListarMetas(ctx, vendas.FiltroMetas{Mes: in.Mes, LojaID: in.LojaID})
			return ItensOut[vendas.MetaVenda]{Itens: l}, err
		})
	def(b, &mcp.Tool{Name: "listar_fechamentos_comissoes", Description: "Lista os fechamentos de comissões já feitos (período, vendedor, valor e a conta a pagar de cada um) e se já foram desfeitos. O vendedor sem permissão de ver todos vê apenas os próprios. Exige ver comissões.", Annotations: ro},
		func(ctx context.Context, in ListarFechamentosComissoesIn) (ItensOut[vendas.FechamentoComissao], error) {
			if err := in.validar(); err != nil {
				return ItensOut[vendas.FechamentoComissao]{}, err
			}
			l, err := s.ListarFechamentos(ctx, vendas.FiltroFechamentos{VendedorID: in.VendedorID, Situacao: in.Situacao})
			return ItensOut[vendas.FechamentoComissao]{Itens: l}, err
		})

	// Escritas pequenas: seguem a regra da classe
	def(b, &mcp.Tool{Name: "copiar_pedido", Annotations: escrita, Description: "Gera uma cópia de um orçamento ou de uma venda, na mesma etapa: mesmos itens e dados, data de hoje, situação padrão e número novo. Linha de caixa cujo fator mudou no cadastro usa o preço de hoje (aviso_preco_hoje). Devolve o documento novo. Exige criar orçamentos ou vendas, conforme a etapa; exige aprovação humana quando o agente usa a chave de API (mcp:write)."},
		func(ctx context.Context, in PedidoEtapaIn) (vendas.Pedido, error) {
			etapa, id, err := pedidoDe(in)
			if err != nil {
				return vendas.Pedido{}, err
			}
			return s.Copiar(ctx, etapa, id)
		})
	def(b, &mcp.Tool{Name: "anotar_pedido", Annotations: escrita, Description: "Acrescenta uma anotação da equipe (até 4000 caracteres, com menções opcionais) num orçamento ou numa venda e devolve a anotação. Não muda valores nem situação e não envia mensagem ao cliente. Exige ver orçamentos ou vendas, conforme a etapa; exige aprovação humana quando o agente usa a chave de API (mcp:write)."},
		func(ctx context.Context, in AnotarPedidoIn) (vendas.AnotacaoPedido, error) {
			if err := in.validar(); err != nil {
				return vendas.AnotacaoPedido{}, err
			}
			etapa, id, err := pedidoDe(PedidoEtapaIn{Etapa: in.Etapa, ID: in.ID})
			if err != nil {
				return vendas.AnotacaoPedido{}, err
			}
			mencoes, err := uuidsDe("mencoes", in.Mencoes)
			if err != nil {
				return vendas.AnotacaoPedido{}, err
			}
			return s.Anotar(ctx, etapa, id, vendas.AnotacaoPedidoInput{Texto: in.Texto, Mencoes: mencoes})
		})
	def(b, &mcp.Tool{Name: "registrar_motivo_perda_orcamento", Annotations: escrita, Description: "Registra (ou remove, com motivo_id vazio) o motivo de perda de um orçamento, para identificar por que o negócio não foi fechado. Não se aplica a orçamento já convertido em venda. Para proteger contra edições simultâneas, copie atualizado_em de ver_orcamento para versao. Devolve o orçamento. Exige editar orçamentos; exige aprovação humana quando o agente usa a chave de API (mcp:write)."},
		func(ctx context.Context, in MotivoPerdaOrcamentoIn) (vendas.Pedido, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return vendas.Pedido{}, err
			}
			motivo, err := uidPonteiro(in.MotivoID, "motivo_id")
			if err != nil {
				return vendas.Pedido{}, err
			}
			return s.RegistrarMotivoPerda(ctx, id, motivo, in.Versao)
		})
	def(b, &mcp.Tool{Name: "restaurar_revisao_orcamento", Annotations: escrita, Description: "Restaura uma revisão antiga no orçamento (restaura os itens, preços, descontos, parcelas e observações daquele momento) e salva o resultado como nova revisão. Apenas orçamento: venda concretizada recusa. Para proteger contra edições simultâneas, copie atualizado_em de ver_orcamento para versao. Devolve a nova revisão. Exige editar orçamentos; exige aprovação humana quando o agente usa a chave de API (mcp:write)."},
		func(ctx context.Context, in RestaurarRevisaoOrcamentoIn) (vendas.Revisao, error) {
			id, err := uid(in.OrcamentoID, "orcamento_id")
			if err != nil {
				return vendas.Revisao{}, err
			}
			return s.RestaurarRevisao(ctx, id, in.Numero, in.Versao)
		})

	// Excluir, agrupar (apaga os originais), mandar mensagem ao cliente, vale-compra, metas e fechamento de comissões: só pela aprovação de uma pessoa, mesmo com
	// a classe em «liberar» (exigeAprovacao no catálogo) e a ferramenta recusa fora do canal da aprovação (soPelaAprovacao).
	if b.aprov == nil {
		return
	}
	def(b, &mcp.Tool{Name: "excluir_pedidos", Annotations: destrutiva, Description: "Exclui de 1 a 200 orçamentos ou vendas (campo etapa): a venda originada de orçamento volta a ser o orçamento e o estoque é estornado; documentos já convertidos em venda ou em situação que não permite edição são recusados. Não é possível desfazer pelo agente. Devolve a quantidade afetada. Exige excluir orçamentos ou vendas; o agente apenas solicita e a exclusão ocorre quando um usuário aprova o pedido na fila de aprovações, mesmo com a classe liberada."},
		func(ctx context.Context, in PedidosEtapaIDsIn) (vendas.PedidosAfetados, error) {
			if err := soPelaAprovacao(ctx); err != nil {
				return vendas.PedidosAfetados{}, err
			}
			etapa, err := in.validar()
			if err != nil {
				return vendas.PedidosAfetados{}, err
			}
			ids, err := idsDeEmMassa(in.IDs, 1)
			if err != nil {
				return vendas.PedidosAfetados{}, err
			}
			n, err := s.Excluir(ctx, etapa, ids)
			return vendas.PedidosAfetados{PedidosAfetados: n}, err
		})
	def(b, &mcp.Tool{Name: "agrupar_vendas", Annotations: destrutiva, Description: "Junta de 2 a 200 vendas do mesmo cliente em uma nova venda (soma os itens); as vendas originais são excluídas. Devolve a nova venda. Exige criar e excluir vendas; o agente apenas solicita e o agrupamento ocorre quando um usuário aprova o pedido na fila de aprovações, mesmo com a classe liberada."},
		func(ctx context.Context, in AgruparVendasIn) (vendas.Pedido, error) {
			if err := soPelaAprovacao(ctx); err != nil {
				return vendas.Pedido{}, err
			}
			ids, err := idsDeEmMassa(in.IDs, 2)
			if err != nil {
				return vendas.Pedido{}, err
			}
			return s.Agrupar(ctx, vendas.Venda, ids)
		})
	conferirAntesDoPedido(b, "agrupar_vendas", func(ctx context.Context, in AgruparVendasIn) error { // MCP-71
		ids, err := idsDeEmMassa(in.IDs, 2)
		if err != nil {
			return err
		}
		return s.ConferirAgrupar(ctx, vendas.Venda, ids)
	})
	def(b, &mcp.Tool{Name: "enviar_pedidos", Annotations: destrutiva, Description: "Envia efetivamente ao cliente, de 1 a 200 orçamentos ou vendas (campo etapa), por e-mail (o link do documento vai na mensagem) ou, com canal whatsapp, apenas registra o envio e devolve o texto pronto com o link. Cada envio entra no histórico (listar_envios_pedido). Há envio de mensagem: o agente apenas solicita e o envio ocorre quando um usuário aprova o pedido na fila de aprovações, mesmo com a classe liberada. Devolve a quantidade enviada e as falhas. Exige editar orçamentos ou vendas, conforme a etapa, no pedido e no envio."},
		func(ctx context.Context, in EnviarPedidosIn) (vendas.EnvioResultado, error) {
			if err := soPelaAprovacao(ctx); err != nil {
				return vendas.EnvioResultado{}, err
			}
			etapa, err := in.validar()
			if err != nil {
				return vendas.EnvioResultado{}, err
			}
			ids, err := idsDeEmMassa(in.IDs, 1)
			if err != nil {
				return vendas.EnvioResultado{}, err
			}
			msg, err := uidPonteiro(in.MensagemID, "mensagem_id")
			if err != nil {
				return vendas.EnvioResultado{}, err
			}
			entrada := vendas.EnviarInput{CanalVenda: in.Canal, Para: in.Para, MensagemID: msg}
			ctx, err = idempotencia.ComChave(ctx, "mcp:enviar-pedidos-"+etapa, in.IdempotencyKey, map[string]any{"ids": ids, "envio": entrada})
			if err != nil {
				return vendas.EnvioResultado{}, err
			}
			return s.Enviar(ctx, etapa, ids, entrada)
		})
	def(b, &mcp.Tool{Name: "enviar_pedidos_para_assinatura", Annotations: destrutiva, Description: "Gerar e-Assinaturas em lote: envia efetivamente ao cliente de cada orçamento ou venda (de 1 a 200, campo etapa) o link de assinatura, por e-mail com o modelo da empresa. Apenas documentos cuja situação exige assinatura e que estão pendentes ou alterados depois do aceite são enviados; os demais são retornados em ignorados, com o motivo, sem envio. Cada documento recebe no máximo um envio por dia. Há envio de mensagem: o agente apenas solicita e o envio ocorre quando um usuário aprova o pedido na fila de aprovações, mesmo com a classe liberada. Exige editar orçamentos ou vendas, conforme a etapa, no pedido e no envio."},
		func(ctx context.Context, in EnviarAssinaturasIn) (vendas.AssinaturaLoteResultado, error) {
			if err := soPelaAprovacao(ctx); err != nil {
				return vendas.AssinaturaLoteResultado{}, err
			}
			etapa, err := in.validar()
			if err != nil {
				return vendas.AssinaturaLoteResultado{}, err
			}
			ids, err := idsDeEmMassa(in.IDs, 1)
			if err != nil {
				return vendas.AssinaturaLoteResultado{}, err
			}
			return s.EnviarParaAssinatura(ctx, etapa, ids, vendas.EnviarInput{CanalVenda: in.Canal})
		})
	def(b, &mcp.Tool{Name: "criar_vale_compra", Annotations: escrita, Description: "Emite um vale-compra avulso, para um cliente ou para qualquer pessoa (sem cliente), com o valor e uma observação; o vale gera um crédito que o cliente usa numa venda. Devolve o vale com o código. Exige emitir vale-compras; o agente apenas solicita e o vale é emitido quando um usuário aprova o pedido na fila de aprovações, mesmo com a classe liberada."},
		func(ctx context.Context, in CriarValeCompraIn) (vendas.ValeCompra, error) {
			if err := soPelaAprovacao(ctx); err != nil {
				return vendas.ValeCompra{}, err
			}
			cliente, err := uidPonteiro(in.ClienteID, "cliente_id")
			if err != nil {
				return vendas.ValeCompra{}, err
			}
			return s.CriarVale(ctx, vendas.ValeCompraInput{ClienteID: cliente, Valor: in.Valor, Observacao: in.Observacao})
		})
	def(b, &mcp.Tool{Name: "cancelar_vale_compra", Annotations: destrutiva, Description: "Cancela um vale-compra: zera o saldo e mantém o histórico; não é possível reativar. Devolve o vale. Exige cancelar vale-compras; o agente apenas solicita e o cancelamento ocorre quando um usuário aprova o pedido na fila de aprovações, mesmo com a classe liberada."},
		func(ctx context.Context, in IDIn) (vendas.ValeCompra, error) {
			if err := soPelaAprovacao(ctx); err != nil {
				return vendas.ValeCompra{}, err
			}
			id, err := uid(in.ID, "id")
			if err != nil {
				return vendas.ValeCompra{}, err
			}
			return s.CancelarVale(ctx, id)
		})
	def(b, &mcp.Tool{Name: "criar_meta_venda", Annotations: escrita, Description: "Cria a meta de venda de um mês para uma loja ou, com vendedor_id, para um vendedor (valor em reais, maior que zero). Devolve a meta. Exige editar as metas; o agente apenas solicita e a meta é criada quando um usuário aprova o pedido na fila de aprovações, mesmo com a classe liberada."},
		func(ctx context.Context, in SalvarMetaVendaIn) (vendas.MetaVenda, error) {
			if err := semIDAoCriarMeta(in); err != nil {
				return vendas.MetaVenda{}, err
			}
			if err := soPelaAprovacao(ctx); err != nil {
				return vendas.MetaVenda{}, err
			}
			meta, err := in.validar()
			if err != nil {
				return vendas.MetaVenda{}, err
			}
			return s.SalvarMeta(ctx, uuid.Nil, meta)
		})
	def(b, &mcp.Tool{Name: "atualizar_meta_venda", Annotations: escrita, Description: "Altera uma meta de venda (mês, loja, vendedor e valor): envie os dados completos e o id de listar_metas_venda; copie atualizado_em para versao para proteger contra edições simultâneas. Devolve a meta. Exige editar as metas; o agente apenas solicita e a alteração ocorre quando um usuário aprova o pedido na fila de aprovações, mesmo com a classe liberada."},
		func(ctx context.Context, in SalvarMetaVendaIn) (vendas.MetaVenda, error) {
			// ROB-144: o id zerado enviado é recusado antes da exigência de aprovação, para o agente ler o motivo certo na hora.
			id, errID := uidDeRegistro(in.ID)
			if in.ID != "" && errID != nil {
				return vendas.MetaVenda{}, errID
			}
			if err := soPelaAprovacao(ctx); err != nil {
				return vendas.MetaVenda{}, err
			}
			if errID != nil {
				return vendas.MetaVenda{}, errID
			}
			meta, err := in.validar()
			if err != nil {
				return vendas.MetaVenda{}, err
			}
			return s.SalvarMeta(ctx, id, meta)
		})
	def(b, &mcp.Tool{Name: "excluir_meta_venda", Annotations: destrutiva, Description: "Exclui uma meta de venda (o realizado das vendas não é alterado). Devolve o id excluído. Exige editar as metas; o agente apenas solicita e a exclusão ocorre quando um usuário aprova o pedido na fila de aprovações, mesmo com a classe liberada."},
		func(ctx context.Context, in ExcluirMetaVendaIn) (ExcluidoOut, error) {
			if err := soPelaAprovacao(ctx); err != nil {
				return ExcluidoOut{}, err
			}
			id, err := uid(in.ID, "id")
			if err != nil {
				return ExcluidoOut{}, err
			}
			return ExcluidoOut{Excluido: true, ID: in.ID}, s.ExcluirMeta(ctx, id)
		})
	def(b, &mcp.Tool{Name: "copiar_metas_venda", Annotations: escrita, Description: "Copia as metas de venda de um mês para outro (as já existentes no mês de destino não são alteradas). Devolve quantas foram copiadas. Exige editar as metas; o agente apenas solicita e a cópia ocorre quando um usuário aprova o pedido na fila de aprovações, mesmo com a classe liberada."},
		func(ctx context.Context, in CopiarMetasVendaIn) (vendas.MetasCopiadas, error) {
			if err := soPelaAprovacao(ctx); err != nil {
				return vendas.MetasCopiadas{}, err
			}
			return s.CopiarMetas(ctx, vendas.MetasCopiar{De: in.De, Para: in.Para})
		})
	def(b, &mcp.Tool{Name: "desfazer_fechamento_comissoes", Annotations: destrutiva, Description: "Desfaz um fechamento de comissões enquanto a conta a pagar dele não tiver baixa: cancela a conta a pagar e as vendas ficam disponíveis para um novo fechamento. Devolve o fechamento. Exige fechar comissões, ver as de todos os vendedores e editar contas a pagar; o agente apenas solicita e a reversão ocorre quando um usuário aprova o pedido na fila de aprovações, mesmo com a classe liberada."},
		func(ctx context.Context, in FechamentoComissaoIDIn) (vendas.FechamentoComissao, error) {
			if err := soPelaAprovacao(ctx); err != nil {
				return vendas.FechamentoComissao{}, err
			}
			id, err := uid(in.ID, "id")
			if err != nil {
				return vendas.FechamentoComissao{}, err
			}
			return s.DesfazerFechamento(ctx, id)
		})
}
