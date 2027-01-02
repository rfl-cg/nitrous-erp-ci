package estoque

import (
	"context"
	"net/http"
	"nitrous/api/internal/aprovacao"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/edicao"
	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/idempotencia"
)

type idsIn struct {
	Body struct {
		IDs []uuid.UUID `json:"ids" minItems:"1" maxItems:"1000"`
	}
}

type afetadosOut struct {
	Body struct {
		Afetados int `json:"afetados"`
	}
}

func afetados(n int) *afetadosOut {
	o := &afetadosOut{}
	o.Body.Afetados = n
	return o
}

type ordemSituacaoCompraInput struct {
	IDs []uuid.UUID `json:"ids" minItems:"1" maxItems:"1000"`
	edicao.PrecondicaoColecao
}

func (s *Service) Register(api huma.API) {
	sec := httpapi.Bearer
	reg := func(tag, id, method, path, summary string, status int) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: path, Summary: summary, Tags: []string{"Estoque: " + tag}, Security: sec, DefaultStatus: status}
	}
	s.registrarContagens(api)
	s.registrarDesempenhoFornecedor(api)
	s.registrarEspera(api)
	s.registrarExportacoesHTTP(api, reg)

	// Movimentações
	huma.Register(api, reg("Movimentações", "listar-movimentacoes-estoque", http.MethodGet, "/movimentacoes-estoque", "Entradas e saídas de estoque no período, da mais recente à mais antiga", 0),
		func(ctx context.Context, in *FiltroMovimentacoes) (*httpapi.Corpo[Pagina[MovimentoEstoqueItem]], error) {
			resultado, err := s.ListarMovimentacoes(ctx, *in)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("Movimentações", "movimentacoes-produto", http.MethodGet, "/produtos/{id}/movimentacoes", "Entradas e saídas do produto no período, por loja", 0),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Periodo
			LojaID string `query:"loja_id"`
		}) (*httpapi.Corpo[Movimentacoes], error) {
			resultado, err := s.MovimentacoesItem(ctx, uuid.MustParse(in.ID), in.LojaID, in.Periodo)
			return httpapi.Ok(ctx, resultado, err)
		})

	// Lotes e validade (OE-26)
	huma.Register(api, reg("Lotes", "listar-lotes-estoque", http.MethodGet, "/lotes-estoque", "Estoque por lote e produtos perto do vencimento («A vencer»)", 0),
		func(ctx context.Context, in *FiltroLotes) (*httpapi.Corpo[ListaLotes], error) {
			resultado, err := s.ListarLotes(ctx, *in)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("Lotes", "sugerir-lotes-estoque", http.MethodGet, "/lotes-estoque/sugestao", "Lotes de um produto na loja e a sugestão de saída (FEFO ou FIFO)", 0),
		func(ctx context.Context, in *FiltroSugestaoLotes) (*httpapi.Corpo[SugestaoLotes], error) {
			resultado, err := s.SugerirLotes(ctx, *in)
			return httpapi.Ok(ctx, resultado, err)
		})
	// Rastreabilidade do lote (LOT-02): rotas estáticas antes do {id}
	huma.Register(api, reg("Lotes", "rastrear-lote-por-codigo", http.MethodGet, "/lotes-estoque/rastreio", "Rastrear um lote pelo produto e pelo código do lote (origem e destino)", 0),
		func(ctx context.Context, in *struct {
			ItemID string `query:"item_id" format:"uuid"`
			Codigo string `query:"codigo" minLength:"1"`
		}) (*httpapi.Corpo[RastroLote], error) {
			id, err := s.AcharLote(ctx, in.ItemID, in.Codigo)
			if err != nil {
				return httpapi.Ok(ctx, RastroLote{}, err)
			}
			resultado, err := s.RastrearLote(ctx, id)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("Lotes", "rastrear-lote-estoque", http.MethodGet, "/lotes-estoque/{id}/rastreio", "Rastrear um lote: compras e fornecedor, vendas, transferências, perdas e devoluções, saldo por loja e clientes afetados", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[RastroLote], error) {
			resultado, err := s.RastrearLote(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("Lotes", "exportar-rastreio-lote", http.MethodGet, "/lotes-estoque/{id}/rastreio/clientes", "Lista de clientes afetados do lote (csv, xlsx ou pdf); não envia nada", 0),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Formato string `query:"formato" enum:"csv,xlsx,pdf" default:"csv"`
			Motivo  string `header:"X-Motivo-Exportacao" maxLength:"3605"`
		}) (*httpapi.FileOutput, error) {
			b, nome, err := s.ExportarRastroClientes(ctx, uuid.MustParse(in.ID), in.Formato, aprovacao.PedidoSaida{Motivo: in.Motivo})
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			mime := map[string]string{"csv": "text/csv; charset=utf-8", "pdf": "application/pdf", "xlsx": "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"}[in.Formato]
			return &httpapi.FileOutput{ContentType: mime, ContentDisposition: httpapi.Disposicao("attachment", nome), Body: b}, nil
		})
	huma.Register(api, reg("Lotes", "pedir-exportacao-rastreio-lote", http.MethodPost, "/lotes-estoque/{id}/rastreio/clientes/aprovacao", "Solicitar autorização para exportar a lista de clientes do lote", http.StatusNoContent),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body struct {
				Motivo string `json:"motivo" minLength:"1" maxLength:"300"`
			}
		}) (*struct{}, error) {
			_, _, err := s.ExportarRastroClientes(ctx, uuid.MustParse(in.ID), "csv", aprovacao.PedidoSaida{Motivo: in.Body.Motivo, Pedir: true})
			return nil, httpapi.Err(ctx, err)
		})
	huma.Register(api, reg("Lotes", "atualizar-lote-estoque", http.MethodPut, "/lotes-estoque/{id}", "Corrigir fabricação e validade de um lote", 0),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body LoteDatasInput
		}) (*httpapi.Corpo[LoteDatas], error) {
			resultado, err := s.AtualizarLote(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})

	// Custo médio por loja (OE-21): só quem tem relatorios.custos.ver lê; reavaliar pede também estoque.custo.reavaliar
	huma.Register(api, reg("Custos", "listar-custos-estoque", http.MethodGet, "/custos-estoque", "Custo médio de cada produto em cada loja (OE-21)", 0),
		func(ctx context.Context, in *FiltroCustos) (*httpapi.Corpo[CustosLista], error) {
			resultado, err := s.ListarCustos(ctx, *in)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("Custos", "obter-custo-produto", http.MethodGet, "/custos-estoque/{id}", "Custo do produto em cada loja, curva de 90 dias e histórico de mudanças (OE-21)", 0),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			FiltroCustoFicha
		}) (*httpapi.Corpo[CustoFicha], error) {
			resultado, err := s.ObterCustoProduto(ctx, uuid.MustParse(in.ID), in.FiltroCustoFicha)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("Custos", "reavaliar-custo", http.MethodPost, "/custos-estoque/reavaliacoes", "Reavaliar manualmente o custo médio de um produto em uma loja, com motivo (OE-21)", 201),
		func(ctx context.Context, in *httpapi.Corpo[ReavaliarCustoInput]) (*httpapi.Corpo[CustoReavaliado], error) {
			resultado, err := s.ReavaliarCusto(ctx, in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})

	huma.Register(api, idempotencia.Marcar(reg("Custos", "reavaliar-custos-lote", http.MethodPost, "/custos-estoque/reavaliacoes/lote", "Reavaliar o custo médio de vários produtos de uma vez, com um único motivo (LX-14d)", 201)),
		func(ctx context.Context, in *httpapi.Corpo[ReavaliarCustosLoteInput]) (*httpapi.Corpo[CustosReavaliadosLote], error) {
			resultado, err := s.ReavaliarCustosLote(ctx, in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})

	// Ajustes
	huma.Register(api, reg("Ajustes", "listar-ajustes", http.MethodGet, "/ajustes-estoque", "Listar ajustes de estoque", 0),
		func(ctx context.Context, in *FiltroAjustes) (*httpapi.Corpo[Pagina[Ajuste]], error) {
			resultado, err := s.ListarAjustes(ctx, *in)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, idempotencia.Marcar(reg("Ajustes", "criar-ajuste", http.MethodPost, "/ajustes-estoque", "Fazer ajuste de estoque (entrada ou saída)", 201)),
		func(ctx context.Context, in *httpapi.Corpo[AjusteInput]) (*httpapi.Corpo[Ajuste], error) {
			resultado, err := s.CriarAjuste(ctx, in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, idempotencia.Marcar(reg("Ajustes", "criar-perda", http.MethodPost, "/ajustes-estoque/perdas", "Registrar perda ou descarte de estoque com motivo (saída)", 201)),
		func(ctx context.Context, in *httpapi.Corpo[PerdaInput]) (*httpapi.Corpo[Ajuste], error) {
			resultado, err := s.CriarPerda(ctx, in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("Ajustes", "listar-motivos-perda-estoque", http.MethodGet, "/motivos-perda-estoque", "Motivos de perda de estoque", 0),
		func(ctx context.Context, _ *httpapi.Empty) (*httpapi.Corpo[[]MotivoPerdaEstoque], error) {
			resultado, err := s.ListarMotivosPerda(ctx)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("Ajustes", "criar-motivo-perda-estoque", http.MethodPost, "/motivos-perda-estoque", "Criar motivo de perda de estoque", 201),
		func(ctx context.Context, in *httpapi.Corpo[MotivoPerdaEstoqueInput]) (*httpapi.Corpo[MotivoPerdaEstoque], error) {
			resultado, err := s.SalvarMotivoPerda(ctx, uuid.Nil, in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("Ajustes", "atualizar-motivo-perda-estoque", http.MethodPut, "/motivos-perda-estoque/{id}", "Atualizar motivo de perda de estoque", 0),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body MotivoPerdaEstoqueInput
		}) (*httpapi.Corpo[MotivoPerdaEstoque], error) {
			resultado, err := s.SalvarMotivoPerda(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("Ajustes", "excluir-motivo-perda-estoque", http.MethodDelete, "/motivos-perda-estoque/{id}", "Excluir motivo de perda de estoque", 204),
		func(ctx context.Context, in *httpapi.IDPath) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.ExcluirMotivoPerda(ctx, uuid.MustParse(in.ID)))
		})
	huma.Register(api, reg("Ajustes", "obter-ajuste", http.MethodGet, "/ajustes-estoque/{id}", "Ver ajuste", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[Ajuste], error) {
			resultado, err := s.ObterAjuste(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("Ajustes", "zerar-estoque", http.MethodPost, "/ajustes-estoque/zerar", "Zerar o estoque de todos os produtos da loja atual", 201),
		func(ctx context.Context, in *httpapi.Corpo[ZerarEstoqueInput]) (*httpapi.Corpo[Ajuste], error) {
			resultado, err := s.ZerarEstoque(ctx, in.Body.Observacoes)
			return httpapi.Ok(ctx, resultado, err)
		})

	// Transferências
	huma.Register(api, reg("Transferências", "listar-transferencias", http.MethodGet, "/transferencias", "Listar transferências", 0),
		func(ctx context.Context, in *FiltroTransferencias) (*httpapi.Corpo[Pagina[Transferencia]], error) {
			resultado, err := s.ListarTransferencias(ctx, *in)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, idempotencia.Marcar(reg("Transferências", "criar-transferencia", http.MethodPost, "/transferencias", "Transferir estoque entre lojas", 201)),
		func(ctx context.Context, in *httpapi.Corpo[TransferenciaInput]) (*httpapi.Corpo[Transferencia], error) {
			resultado, err := s.CriarTransferencia(ctx, in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("Transferências", "obter-transferencia", http.MethodGet, "/transferencias/{id}", "Ver transferência", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[Transferencia], error) {
			resultado, err := s.ObterTransferencia(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, resultado, err)
		})

	huma.Register(api, reg("Transferências", "receber-transferencia", http.MethodPost, "/transferencias/{id}/receber", "Receber transferência em trânsito (EST-02)", 200),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body ReceberTransferenciaInput
		}) (*httpapi.Corpo[Transferencia], error) {
			resultado, err := s.ReceberTransferencia(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("Transferências", "cancelar-transferencia", http.MethodPost, "/transferencias/{id}/cancelar", "Cancelar transferência em trânsito (EST-02)", 200),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[Transferencia], error) {
			resultado, err := s.CancelarTransferencia(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("Transferências", "listar-a-caminho", http.MethodGet, "/transferencias-a-caminho", "Mercadoria em trânsito, por produto e loja de origem", 0),
		func(ctx context.Context, in *FiltroACaminho) (*httpapi.Corpo[[]ACaminho], error) {
			resultado, err := s.ListarACaminho(ctx, *in)
			return httpapi.Ok(ctx, resultado, err)
		})

	// Compras de produtos e de serviços
	for _, tipo := range []string{"produto", "servico"} {
		tipo := tipo
		plural := map[string]string{"produto": "produtos", "servico": "servicos"}[tipo]
		base := "/compras-" + plural
		tag := "Compras de " + map[string]string{"produto": "produtos", "servico": "serviços"}[tipo]
		huma.Register(api, reg(tag, "listar-compras-"+plural, http.MethodGet, base, "Listar compras", 0),
			func(ctx context.Context, in *FiltroCompras) (*httpapi.Corpo[Pagina[CompraResumo]], error) {
				resultado, err := s.ListarCompras(ctx, tipo, *in)
				return httpapi.Ok(ctx, resultado, err)
			})
		criar := reg(tag, "criar-compra-"+plural, http.MethodPost, base, "Lançar compra (o estoque entra conforme a situação)", 201)
		if tipo == "produto" {
			criar.MaxBodyBytes = 12 << 20
		}
		huma.Register(api, idempotencia.Marcar(criar),
			func(ctx context.Context, in *httpapi.Corpo[CompraInput]) (*httpapi.Corpo[Compra], error) {
				resultado, err := s.CriarCompra(ctx, tipo, in.Body)
				return httpapi.Ok(ctx, resultado, err)
			})
		huma.Register(api, reg(tag, "obter-compra-"+plural, http.MethodGet, base+"/{id}", "Ver compra", 0),
			func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[Compra], error) {
				resultado, err := s.ObterCompra(ctx, tipo, uuid.MustParse(in.ID))
				return httpapi.Ok(ctx, resultado, err)
			})
		atualizar := reg(tag, "atualizar-compra-"+plural, http.MethodPut, base+"/{id}", "Atualizar compra (substitui todos os dados)", 0)
		if tipo == "produto" {
			atualizar.MaxBodyBytes = criar.MaxBodyBytes
		}
		huma.Register(api, atualizar,
			func(ctx context.Context, in *struct {
				httpapi.IDPath
				Body CompraInput
			}) (*httpapi.Corpo[Compra], error) {
				resultado, err := s.AtualizarCompra(ctx, tipo, uuid.MustParse(in.ID), in.Body)
				return httpapi.Ok(ctx, resultado, err)
			})
		// COM-01: pedido de compra ao fornecedor (PDF, e-mail/WhatsApp e link de confirmação)
		huma.Register(api, reg(tag, "pdf-pedido-compra-"+plural, http.MethodGet, base+"/{id}/pedido-pdf", "Baixar o PDF do pedido de compra (o mesmo que vai ao fornecedor)", 0),
			func(ctx context.Context, in *struct {
				httpapi.IDPath
				PrazoEntrega string `query:"prazo_entrega" required:"false" doc:"AAAA-MM-DD"`
			}) (*httpapi.FileOutput, error) {
				a, err := s.PedidoCompraPDF(ctx, tipo, uuid.MustParse(in.ID), in.PrazoEntrega)
				if err != nil {
					return nil, httpapi.Err(ctx, err)
				}
				return &httpapi.FileOutput{ContentType: "application/pdf", ContentDisposition: httpapi.Disposicao("attachment", a.Nome), Body: a.Dados}, nil
			})
		huma.Register(api, reg(tag, "listar-envios-pedido-"+plural, http.MethodGet, base+"/{id}/envios", "Envios do pedido ao fornecedor, com abertura e confirmação", 0),
			func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[[]CompraEnvio], error) {
				resultado, err := s.EnviosDoPedido(ctx, tipo, uuid.MustParse(in.ID))
				return httpapi.Ok(ctx, resultado, err)
			})
		huma.Register(api, reg(tag, "enviar-pedido-"+plural, http.MethodPost, base+"/{id}/enviar", "Enviar o pedido de compra ao fornecedor (PDF por e-mail, link de confirmação opcional)", 0),
			func(ctx context.Context, in *struct {
				httpapi.IDPath
				Body EnviarPedidoInput
			}) (*httpapi.Corpo[ResultadoEnvioPedido], error) {
				resultado, err := s.EnviarPedidoCompra(ctx, tipo, uuid.MustParse(in.ID), in.Body)
				return httpapi.Ok(ctx, resultado, err)
			})
		huma.Register(api, reg(tag, "trocar-situacao-"+plural, http.MethodPut, base+"/{id}/situacao", "Alterar a situação (lança ou estorna o estoque)", 0),
			func(ctx context.Context, in *struct {
				httpapi.IDPath
				Body struct {
					edicao.Precondicao
					SituacaoID    uuid.UUID `json:"situacao_id"`
					CodigoGerente string    `json:"codigo_gerente,omitempty" required:"false" writeOnly:"true" doc:"PERM-12: libera o que excede o teto mensal de compras ou do teto de pagamentos do dia"`
				}
			}) (*httpapi.Corpo[Compra], error) {
				resultado, err := s.TrocarSituacao(ctx, uuid.MustParse(in.ID), in.Body.SituacaoID, in.Body.Versao, in.Body.CodigoGerente)
				return httpapi.Ok(ctx, resultado, err)
			})
		huma.Register(api, reg(tag, "excluir-compras-"+plural, http.MethodPost, base+"/excluir", "Excluir compras (estorna o estoque lançado)", 0),
			func(ctx context.Context, in *idsIn) (*afetadosOut, error) {
				n, err := s.ExcluirCompras(ctx, in.Body.IDs)
				return afetados(n), httpapi.Err(ctx, err)
			})
		huma.Register(api, reg(tag, "eventos-compra-"+plural, http.MethodGet, base+"/{id}/eventos", "Histórico da compra", 0),
			func(ctx context.Context, in *httpapi.IDPath) (*httpapi.ListaOut[[]audit.Evento], error) {
				return httpapi.ComTeto(ctx, func(ctx context.Context) ([]audit.Evento, error) { return s.EventosCompra(ctx, uuid.MustParse(in.ID)) })
			})
	}
	// Devolução ao fornecedor (OE-20): só compras de produtos
	huma.Register(api, reg("Compras de produtos", "ver-devolucao-compra", http.MethodGet, "/compras-produtos/{id}/devolucao", "Ver os itens que ainda podem ser devolvidos ao fornecedor", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[CompraParaDevolucao], error) {
			resultado, err := s.DevolucaoDaCompra(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, idempotencia.Marcar(reg("Compras de produtos", "registrar-devolucao-compra", http.MethodPost, "/compras-produtos/{id}/devolucoes", "Devolver itens da compra ao fornecedor (sai do estoque e abate o contas a pagar ou gera crédito a receber)", 201)),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body DevolucaoCompraInput
		}) (*httpapi.Corpo[DevolucaoCompra], error) {
			resultado, err := s.RegistrarDevolucaoCompra(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("Compras de produtos", "listar-devolucoes-compra", http.MethodGet, "/compras-produtos/{id}/devolucoes", "Devoluções ao fornecedor da compra", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[[]DevolucaoCompra], error) {
			resultado, err := s.DevolucoesDaCompra(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, resultado, err)
		})
	// Previsão de entrega e compras atrasadas (COM-04): só compras de produtos
	huma.Register(api, reg("Compras de produtos", "contar-compras-atrasadas", http.MethodGet, "/compras-produtos/atrasadas/contagem", "Quantas compras da loja estão com a entrega atrasada", 0),
		func(ctx context.Context, in *struct {
			LojaID string `query:"loja_id" doc:"Padrão: loja atual"`
		}) (*httpapi.Corpo[ContagemAtrasadas], error) {
			resultado, err := s.ContarComprasAtrasadas(ctx, in.LojaID)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("Compras de produtos", "ver-previsao-compra", http.MethodGet, "/compras-produtos/{id}/previsao", "Previsão de entrega da compra (com a sugestão do prazo, quando ainda não há)", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[PrevisaoCompra], error) {
			resultado, err := s.PrevisaoDaCompra(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("Compras de produtos", "registrar-previsao-compra", http.MethodPut, "/compras-produtos/{id}/previsao", "Registrar a previsão de entrega e a confirmação do fornecedor (nada é enviado ao fornecedor)", 0),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body PrevisaoCompraInput
		}) (*httpapi.Corpo[PrevisaoCompra], error) {
			resultado, err := s.RegistrarPrevisaoCompra(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	// Recebimento parcial e «a chegar» (OE-13): só compras de produtos
	huma.Register(api, reg("Compras de produtos", "listar-a-chegar", http.MethodGet, "/compras-produtos/a-chegar", "Itens pendentes de recebimento nas compras abertas da loja", 0),
		func(ctx context.Context, in *FiltroAChegar) (*httpapi.Corpo[Pagina[LinhaAChegar]], error) {
			resultado, err := s.AChegar(ctx, *in)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("Compras de produtos", "ver-recebimento-compra", http.MethodGet, "/compras-produtos/{id}/recebimento", "Ver os itens recebidos e pendentes da compra", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[CompraParaRecebimento], error) {
			resultado, err := s.RecebimentoDaCompra(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, idempotencia.Marcar(reg("Compras de produtos", "registrar-recebimento-compra", http.MethodPost, "/compras-produtos/{id}/recebimentos", "Receber parte da compra (somente o recebido entra no estoque; o restante fica pendente)", 201)),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body RecebimentoInput
		}) (*httpapi.Corpo[Recebimento], error) {
			resultado, err := s.RegistrarRecebimento(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("Compras de produtos", "conferir-recebimento-compra", http.MethodPost, "/compras-produtos/{id}/recebimentos/conferir", "Conferir a contagem do recebimento (YT-10): mostra falta, sobra e avaria sem gravar nada", 0),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body RecebimentoInput
		}) (*httpapi.Corpo[ConferenciaRecebimento], error) {
			resultado, err := s.ConferirRecebimento(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("Compras de produtos", "listar-recebimentos-compra", http.MethodGet, "/compras-produtos/{id}/recebimentos", "Histórico de recebimentos da compra", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[[]Recebimento], error) {
			resultado, err := s.RecebimentosDaCompra(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("Compras de produtos", "estornar-recebimento-compra", http.MethodPost, "/compras-produtos/{id}/recebimentos/{recebimento_id}/estornar", "Estornar um recebimento (o estoque sai e a linha volta a ficar pendente)", 0),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			RecebimentoID string `path:"recebimento_id" format:"uuid"`
		}) (*httpapi.Corpo[Recebimento], error) {
			resultado, err := s.EstornarRecebimento(ctx, uuid.MustParse(in.ID), uuid.MustParse(in.RecebimentoID))
			return httpapi.Ok(ctx, resultado, err)
		})
	// Reposição (OE-12)
	huma.Register(api, reg("Reposição", "sugestao-reposicao", http.MethodGet, "/estoque/reposicao", "O que comprar: produtos abaixo do mínimo ou da previsão, agrupados por fornecedor", 0),
		func(ctx context.Context, in *FiltroReposicao) (*httpapi.Corpo[Reposicao], error) {
			resultado, err := s.SugestaoReposicao(ctx, *in)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("Reposição", "gerar-compras-reposicao", http.MethodPost, "/estoque/reposicao/compras", "Gerar compras em rascunho (uma por fornecedor) com a sugestão", 201),
		func(ctx context.Context, in *httpapi.Corpo[GerarComprasReposicaoInput]) (*httpapi.Corpo[ComprasDaReposicao], error) {
			resultado, err := s.GerarComprasReposicao(ctx, in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("Compras de produtos", "ler-xml-nfe", http.MethodPost, "/compras/xml", "Ler o XML da NF-e do fornecedor (devolve a compra pré-preenchida, não salva)", 0),
		func(ctx context.Context, in *struct {
			cadastros.UploadIn
			PedidoID string `query:"pedido_id" doc:"COM-03: pedido de compra a conferir com a nota (vazio: o pedido aberto do fornecedor com maior correspondência)"`
		}) (*httpapi.Corpo[CompraXML], error) {
			pedido, err := pedidoIDOpcional(in.PedidoID)
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			b, err := httpapi.LerUpload(in.RawBody.Data().Arquivo, MaxXMLCompra)
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			resultado, err := s.LerXMLComPedido(ctx, b, pedido)
			return httpapi.Ok(ctx, resultado, err)
		})

	// Cotações
	huma.Register(api, reg("Cotações", "listar-cotacoes", http.MethodGet, "/cotacoes", "Listar cotações", 0),
		func(ctx context.Context, in *FiltroCotacoes) (*httpapi.Corpo[Pagina[CotacaoResumo]], error) {
			resultado, err := s.ListarCotacoes(ctx, *in)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("Cotações", "criar-cotacao", http.MethodPost, "/cotacoes", "Criar cotação", 201),
		func(ctx context.Context, in *httpapi.Corpo[CotacaoInput]) (*httpapi.Corpo[Cotacao], error) {
			resultado, err := s.SalvarCotacao(ctx, uuid.Nil, in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("Cotações", "obter-cotacao", http.MethodGet, "/cotacoes/{id}", "Ver cotação com o comparativo das respostas", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[Cotacao], error) {
			resultado, err := s.ObterCotacao(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("Cotações", "atualizar-cotacao", http.MethodPut, "/cotacoes/{id}", "Atualizar cotação", 0),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body CotacaoInput
		}) (*httpapi.Corpo[Cotacao], error) {
			resultado, err := s.SalvarCotacao(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("Cotações", "excluir-cotacoes", http.MethodPost, "/cotacoes/excluir", "Excluir cotações", 0),
		func(ctx context.Context, in *idsIn) (*afetadosOut, error) {
			n, err := s.ExcluirCotacoes(ctx, in.Body.IDs)
			return afetados(n), httpapi.Err(ctx, err)
		})
	huma.Register(api, reg("Cotações", "enviar-cotacao", http.MethodPost, "/cotacoes/{id}/enviar", "Enviar o link de resposta por e-mail aos fornecedores", 0),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body struct {
				Fornecedores []uuid.UUID `json:"fornecedores,omitempty" maxItems:"1000" required:"false" doc:"Vazio: todos"`
			}
		}) (*httpapi.Corpo[EnvioCotacao], error) {
			resultado, err := s.EnviarCotacao(ctx, uuid.MustParse(in.ID), in.Body.Fornecedores)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("Cotações", "gerar-compras", http.MethodPost, "/cotacoes/{id}/gerar-compras", "Gerar compra(s) a partir das respostas", 201),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body GerarCompraInput
		}) (*httpapi.Corpo[ComprasGeradas], error) {
			resultado, err := s.GerarCompras(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	// página pública do fornecedor (sem login: o token do link identifica a empresa e o fornecedor)
	huma.Register(api, huma.Operation{OperationID: "cotacao-publica", Method: http.MethodGet, Path: "/publico/cotacoes/{token}", Summary: "Cotação vista pelo fornecedor", Tags: []string{"Estoque: Cotações"}},
		func(ctx context.Context, in *struct {
			Token string `path:"token"`
		}) (*httpapi.Corpo[CotacaoPublica], error) {
			resultado, err := s.CotacaoPorToken(ctx, in.Token)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, huma.Operation{OperationID: "responder-cotacao", Method: http.MethodPut, Path: "/publico/cotacoes/{token}", Summary: "Fornecedor responde os valores", Tags: []string{"Estoque: Cotações"}},
		func(ctx context.Context, in *struct {
			Token string `path:"token"`
			Body  RespostaInput
		}) (*httpapi.Corpo[CotacaoPublica], error) {
			resultado, err := s.ResponderCotacao(ctx, in.Token, in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})

	// página pública do pedido de compra (COM-01): o hash do token identifica a empresa e o envio; sem login
	huma.Register(api, huma.Operation{OperationID: "pedido-compra-publico", Method: http.MethodGet, Path: "/publico/pedidos-compra/{token}", Summary: "Pedido de compra visto pelo fornecedor", Tags: []string{"Estoque: Compras de produtos"}},
		func(ctx context.Context, in *struct {
			Token string `path:"token"`
		}) (*httpapi.Corpo[PedidoCompraPublico], error) {
			resultado, err := s.PedidoPorToken(ctx, in.Token)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, huma.Operation{OperationID: "pedido-compra-publico-pdf", Method: http.MethodGet, Path: "/publico/pedidos-compra/{token}/pdf", Summary: "PDF do pedido de compra para o fornecedor", Tags: []string{"Estoque: Compras de produtos"}},
		func(ctx context.Context, in *struct {
			Token string `path:"token"`
		}) (*httpapi.FileOutput, error) {
			a, err := s.PedidoPDFPorToken(ctx, in.Token)
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			return &httpapi.FileOutput{ContentType: "application/pdf", ContentDisposition: httpapi.Disposicao("inline", a.Nome), Body: a.Dados}, nil
		})
	huma.Register(api, huma.Operation{OperationID: "confirmar-pedido-compra", Method: http.MethodPost, Path: "/publico/pedidos-compra/{token}/confirmar", Summary: "Fornecedor confirma o pedido", Tags: []string{"Estoque: Compras de produtos"}},
		func(ctx context.Context, in *struct {
			Token string `path:"token"`
			Body  ConfirmarPedidoInput
		}) (*httpapi.Corpo[PedidoCompraPublico], error) {
			resultado, err := s.ConfirmarPedido(ctx, in.Token, in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})

	// Opções auxiliares
	huma.Register(api, reg("Opções auxiliares", "listar-situacoes-compra", http.MethodGet, "/situacoes-compra", "Listar situações de compras", 0),
		func(ctx context.Context, _ *httpapi.Empty) (*httpapi.Corpo[[]SituacaoCompra], error) {
			resultado, err := s.ListarSituacoes(ctx)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("Opções auxiliares", "criar-situacao-compra", http.MethodPost, "/situacoes-compra", "Criar situação de compra", 201),
		func(ctx context.Context, in *httpapi.Corpo[SituacaoCompraInput]) (*httpapi.Corpo[SituacaoCompra], error) {
			resultado, err := s.SalvarSituacao(ctx, uuid.Nil, in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("Opções auxiliares", "ordenar-situacoes-compra", http.MethodPut, "/situacoes-compra/ordem", "Reordenar situações", 0),
		func(ctx context.Context, in *httpapi.Corpo[ordemSituacaoCompraInput]) (*httpapi.Corpo[[]SituacaoCompra], error) {
			resultado, err := s.OrdenarSituacoes(ctx, in.Body.IDs, in.Body.PrecondicaoColecao)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("Opções auxiliares", "atualizar-situacao-compra", http.MethodPut, "/situacoes-compra/{id}", "Atualizar situação de compra", 0),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body SituacaoCompraInput
		}) (*httpapi.Corpo[SituacaoCompra], error) {
			resultado, err := s.SalvarSituacao(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("Opções auxiliares", "excluir-situacao-compra", http.MethodDelete, "/situacoes-compra/{id}", "Excluir situação de compra", 204),
		func(ctx context.Context, in *httpapi.IDPath) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.ExcluirSituacao(ctx, uuid.MustParse(in.ID)))
		})
	huma.Register(api, reg("Opções auxiliares", "listar-centros-custo", http.MethodGet, "/centros-custo", "Listar centros de custo", 0),
		func(ctx context.Context, _ *httpapi.Empty) (*httpapi.Corpo[[]CentroCusto], error) {
			resultado, err := s.ListarCentrosCusto(ctx)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("Opções auxiliares", "criar-centro-custo", http.MethodPost, "/centros-custo", "Criar centro de custo", 201),
		func(ctx context.Context, in *httpapi.Corpo[CentroCustoInput]) (*httpapi.Corpo[CentroCusto], error) {
			resultado, err := s.SalvarCentroCusto(ctx, uuid.Nil, in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("Opções auxiliares", "atualizar-centro-custo", http.MethodPut, "/centros-custo/{id}", "Atualizar centro de custo", 0),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body CentroCustoInput
		}) (*httpapi.Corpo[CentroCusto], error) {
			resultado, err := s.SalvarCentroCusto(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("Opções auxiliares", "excluir-centro-custo", http.MethodDelete, "/centros-custo/{id}", "Excluir centro de custo", 204),
		func(ctx context.Context, in *httpapi.IDPath) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.ExcluirCentroCusto(ctx, uuid.MustParse(in.ID)))
		})
	huma.Register(api, reg("Opções auxiliares", "listar-modelos-email", http.MethodGet, "/modelos-email", "Modelos de e-mail de cotação e compra", 0),
		func(ctx context.Context, _ *httpapi.Empty) (*httpapi.Corpo[[]ModeloEmail], error) {
			resultado, err := s.ListarModelosEmail(ctx)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("Opções auxiliares", "salvar-modelo-email", http.MethodPut, "/modelos-email/{modelo}", "Editar modelo de e-mail", 0),
		func(ctx context.Context, in *struct {
			Modelo string `path:"modelo" enum:"cotacao,compra"`
			Body   ModeloEmailInput
		}) (*httpapi.Corpo[ModeloEmail], error) {
			resultado, err := s.SalvarModeloEmail(ctx, in.Modelo, in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("Opções auxiliares", "obter-config-estoque", http.MethodGet, "/estoque/configuracoes", "Configurações de estoque", 0),
		func(ctx context.Context, _ *httpapi.Empty) (*httpapi.Corpo[Config], error) {
			resultado, err := s.ObterConfig(ctx)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("Opções auxiliares", "salvar-config-estoque", http.MethodPut, "/estoque/configuracoes", "Salvar configurações de estoque", 0),
		func(ctx context.Context, in *struct {
			Body struct {
				ConfigEstoqueEntrada
				edicao.Precondicao
			}
		}) (*httpapi.Corpo[Config], error) {
			resultado, err := s.SalvarConfig(ctx, in.Body.ConfigEstoqueEntrada, in.Body.Versao)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("Opções auxiliares", "obter-numeracao", http.MethodGet, "/estoque/numeracao", "Último número de cada registro (loja atual)", 0),
		func(ctx context.Context, _ *httpapi.Empty) (*httpapi.Corpo[Numeracao], error) {
			resultado, err := s.ObterNumeracao(ctx)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("Opções auxiliares", "salvar-numeracao", http.MethodPut, "/estoque/numeracao", "Definir o último número de cada registro (loja atual)", 0),
		func(ctx context.Context, in *httpapi.Corpo[Numeracao]) (*httpapi.Corpo[Numeracao], error) {
			resultado, err := s.SalvarNumeracao(ctx, in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
}
