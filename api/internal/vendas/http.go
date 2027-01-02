package vendas

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/edicao"
	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/idempotencia"
	"nitrous/api/internal/platform/perms"
)

type idsIn struct {
	Body struct {
		IDs []uuid.UUID `json:"ids" minItems:"1" maxItems:"500"`
	}
}

type PedidosAfetados struct {
	PedidosAfetados int `json:"afetados"`
}

type ordemSituacaoPedidoInput struct {
	IDs []uuid.UUID `json:"ids" minItems:"1" maxItems:"200"`
	edicao.PrecondicaoColecao
}

// criarPedidoHTTP: o momento da confirmação vai no cabeçalho, e não no corpo, para um servidor de versão anterior só ignorá-lo.
type criarPedidoHTTP struct {
	Body         PedidoInput
	ConfirmadoEm string `header:"X-Confirmado-Em" doc:"App de campo: data da confirmação do pedido pelo vendedor (RFC 3339). Sem conexão, o pedido é enviado depois; a data é usada na visita do dia da confirmação. Aplica-se apenas com offline_id"`
}

func (s *Service) Register(api huma.API) {
	s.registrarRecompra(api)
	sec := httpapi.Bearer
	reg := func(tag, id, method, path, summary string, status int) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: path, Summary: summary, Tags: []string{"Vendas: " + tag}, Security: sec, DefaultStatus: status}
	}

	s.registrarCampo(api)
	s.registrarCampoPedido(api)
	s.registrarModelos(api)
	s.registrarAssinaturaPresencial(api)
	s.registrarRevisoes(api)
	s.registrarEnvioAssinatura(api)
	s.registrarImportacao(api)
	s.registrarVisto(api, sec)

	// Orçamentos e vendas: o mesmo service, com a etapa fixa no caminho.
	for _, etapa := range []string{Orcamento, Venda} {
		etapa := etapa
		base := map[string]string{Orcamento: "/orcamentos", Venda: "/vendas"}[etapa]
		plural := base[1:]
		tag := map[string]string{Orcamento: "Orçamentos", Venda: "Vendas"}[etapa]
		huma.Register(api, reg(tag, "listar-"+plural, http.MethodGet, base, "Listar "+plural+" (com o resumo por situação)", 0),
			func(ctx context.Context, in *FiltroPedidos) (*httpapi.Corpo[PaginaPedidos], error) {
				resultado, err := s.Listar(ctx, etapa, *in)
				return httpapi.Ok(ctx, resultado, err)
			})
		huma.Register(api, idempotencia.Marcar(reg(tag, "criar-"+etapa, http.MethodPost, base, "Criar "+nomeEtapa(etapa), 201)),
			func(ctx context.Context, in *criarPedidoHTTP) (*httpapi.Corpo[Pedido], error) {
				// um valor ilegível não derruba o pedido: ele só deixa de ajudar a achar a visita
				if t, err := time.Parse(time.RFC3339, in.ConfirmadoEm); err == nil {
					in.Body.Confirmado = t
				}
				resultado, err := s.Criar(ctx, etapa, in.Body)
				return httpapi.Ok(ctx, resultado, err)
			})
		huma.Register(api, reg(tag, "obter-"+etapa, http.MethodGet, base+"/{id}", "Ver "+nomeEtapa(etapa), 0),
			func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[Pedido], error) {
				resultado, err := s.Obter(ctx, etapa, uuid.MustParse(in.ID))
				return httpapi.Ok(ctx, resultado, err)
			})
		huma.Register(api, reg(tag, "previa-"+etapa, http.MethodGet, base+"/{id}/previa", "Prévia rápida para a lista (itens, pagamento, notas e entrega)", 0),
			func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[PreviaPedido], error) {
				resultado, err := s.Previa(ctx, etapa, uuid.MustParse(in.ID))
				return httpapi.Ok(ctx, resultado, err)
			})
		huma.Register(api, reg(tag, "atualizar-"+etapa, http.MethodPut, base+"/{id}", "Atualizar "+nomeEtapa(etapa)+" (substitui todos os dados)", 0),
			func(ctx context.Context, in *struct {
				httpapi.IDPath
				Body PedidoEdicao
			}) (*httpapi.Corpo[Pedido], error) {
				resultado, err := s.Atualizar(ctx, etapa, uuid.MustParse(in.ID), in.Body)
				return httpapi.Ok(ctx, resultado, err)
			})
		huma.Register(api, reg(tag, "trocar-situacao-"+etapa, http.MethodPut, base+"/{id}/situacao", "Alterar a situação (dispara as automações da situação)", 0),
			func(ctx context.Context, in *struct {
				httpapi.IDPath
				Body struct {
					edicao.Precondicao
					SituacaoID    uuid.UUID `json:"situacao_id"`
					CodigoGerente string    `json:"codigo_gerente,omitempty" required:"false" writeOnly:"true" doc:"Libera, apenas nesta alteração, a venda que excede o limite de crédito do cliente (OE-06)"`
				}
			}) (*httpapi.Corpo[Pedido], error) {
				resultado, err := s.TrocarSituacaoComCodigo(ctx, etapa, uuid.MustParse(in.ID), in.Body.SituacaoID, in.Body.CodigoGerente, in.Body.Versao)
				return httpapi.Ok(ctx, resultado, err)
			})
		huma.Register(api, reg(tag, "copiar-"+etapa, http.MethodPost, base+"/{id}/copia", "Gerar cópia", 201),
			func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[Pedido], error) {
				resultado, err := s.Copiar(ctx, etapa, uuid.MustParse(in.ID))
				return httpapi.Ok(ctx, resultado, err)
			})
		huma.Register(api, reg(tag, "excluir-"+plural, http.MethodPost, base+"/excluir", "Excluir (a venda originada de orçamento retorna a orçamento)", 0),
			func(ctx context.Context, in *idsIn) (*httpapi.Corpo[PedidosAfetados], error) {
				n, err := s.Excluir(ctx, etapa, in.Body.IDs)
				return httpapi.Ok(ctx, PedidosAfetados{n}, err)
			})
		huma.Register(api, reg(tag, "agrupar-"+plural, http.MethodPost, base+"/agrupar", "Agrupar documentos do mesmo cliente em um", 201),
			func(ctx context.Context, in *idsIn) (*httpapi.Corpo[Pedido], error) {
				resultado, err := s.Agrupar(ctx, etapa, in.Body.IDs)
				return httpapi.Ok(ctx, resultado, err)
			})
		huma.Register(api, idempotencia.Marcar(reg(tag, "enviar-"+plural, http.MethodPost, base+"/enviar", "Enviar ao cliente por e-mail (ou registrar o envio por WhatsApp)", 0)),
			func(ctx context.Context, in *struct {
				Body struct {
					IDs []uuid.UUID `json:"ids" minItems:"1" maxItems:"200"`
					EnviarInput
				}
			}) (*httpapi.Corpo[EnvioResultado], error) {
				resultado, err := s.Enviar(ctx, etapa, in.Body.IDs, in.Body.EnviarInput)
				return httpapi.Ok(ctx, resultado, err)
			})
		huma.Register(api, reg(tag, "enviar-whatsapp-"+etapa, http.MethodPost, base+"/{id}/enviar-whatsapp", "Enviar o PDF ao cliente por WhatsApp (pela fila de mensagens)", 201),
			func(ctx context.Context, in *struct {
				httpapi.IDPath
				Body EnviarWhatsAppInput
			}) (*httpapi.Corpo[EnvioWhatsAppResultado], error) {
				resultado, err := s.EnviarWhatsApp(ctx, etapa, uuid.MustParse(in.ID), in.Body)
				return httpapi.Ok(ctx, resultado, err)
			})
		huma.Register(api, reg(tag, "envios-"+etapa, http.MethodGet, base+"/{id}/envios", "Histórico de mensagens enviadas", 0),
			func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[[]EnvioPedido], error) {
				resultado, err := s.Envios(ctx, etapa, uuid.MustParse(in.ID))
				return httpapi.Ok(ctx, resultado, err)
			})
		huma.Register(api, reg(tag, "eventos-"+etapa, http.MethodGet, base+"/{id}/eventos", "Histórico (tudo o que aconteceu)", 0),
			func(ctx context.Context, in *httpapi.IDPath) (*httpapi.ListaOut[[]audit.Evento], error) {
				return httpapi.ComTeto(ctx, func(ctx context.Context) ([]audit.Evento, error) { return s.Eventos(ctx, etapa, uuid.MustParse(in.ID)) })
			})
		huma.Register(api, reg(tag, "anotacoes-"+etapa, http.MethodGet, base+"/{id}/anotacoes", "Anotações da equipe", 0),
			func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[[]AnotacaoPedido], error) {
				resultado, err := s.Anotacoes(ctx, etapa, uuid.MustParse(in.ID))
				return httpapi.Ok(ctx, resultado, err)
			})
		huma.Register(api, reg(tag, "anotar-"+etapa, http.MethodPost, base+"/{id}/anotacoes", "Adicionar anotação", 201),
			func(ctx context.Context, in *struct {
				httpapi.IDPath
				Body AnotacaoPedidoInput
			}) (*httpapi.Corpo[AnotacaoPedido], error) {
				resultado, err := s.Anotar(ctx, etapa, uuid.MustParse(in.ID), in.Body)
				return httpapi.Ok(ctx, resultado, err)
			})
		huma.Register(api, reg(tag, "imprimir-"+etapa, http.MethodGet, base+"/{id}/impressao", "Dados para imprimir (A4 e cupom)", 0),
			func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[PedidoPublico], error) {
				resultado, err := s.Impressao(ctx, etapa, uuid.MustParse(in.ID))
				return httpapi.Ok(ctx, resultado, err)
			})
	}
	huma.Register(api, reg("Orçamentos", "gerar-venda", http.MethodPost, "/orcamentos/{id}/gerar-venda", "Gerar venda: converte o orçamento (mesmo documento, recebe o número de venda)", 0),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body struct {
				SituacaoID    *uuid.UUID `json:"situacao_id,omitempty" required:"false" doc:"Vazio: sugerida pela situação do orçamento ou a padrão"`
				CodigoGerente string     `json:"codigo_gerente,omitempty" required:"false" doc:"Libera a venda com preço abaixo do custo quando a empresa bloqueia (OE-03)"`
			}
		}) (*httpapi.Corpo[Pedido], error) {
			resultado, err := s.GerarVendaComCodigo(ctx, uuid.MustParse(in.ID), in.Body.SituacaoID, in.Body.CodigoGerente)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("Vendas", "item-para-venda", http.MethodGet, "/vendas/item/{id}", "Preços por tabela, saldo e variações de um item para a linha", 0),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			LojaID string `query:"loja_id" doc:"Loja do documento. Padrão: loja atual"`
		}) (*httpapi.Corpo[ItemParaVendaInfo], error) {
			loja, err := perms.ParseLojaFiltro(in.LojaID)
			if err != nil {
				return nil, err
			}
			resultado, err := s.ItemParaVenda(ctx, uuid.MustParse(in.ID), loja)
			return httpapi.Ok(ctx, resultado, err)
		})

	huma.Register(api, reg("Comissões", "relatorio-comissoes", http.MethodGet, "/vendas/comissoes", "Relatório de comissões por vendedor e período (integral ou ao receber)", 0),
		func(ctx context.Context, in *FiltroComissoes) (*httpapi.Corpo[RelatorioComissoes], error) {
			resultado, err := s.Comissoes(ctx, *in)
			return httpapi.Ok(ctx, resultado, err)
		})

	s.registrarFechamentoComissoes(api, reg)

	// Link público (sem login): proposta ou cobrança
	huma.Register(api, huma.Operation{OperationID: "pedido-publico", Method: http.MethodGet, Path: "/publico/pedidos/{token}", Summary: "Documento pelo link enviado ao cliente", Tags: []string{"Vendas: link público"}},
		func(ctx context.Context, in *struct {
			httpapi.TokenLink
		}) (*httpapi.Corpo[PedidoPublico], error) {
			resultado, err := s.PedidoPorToken(ctx, in.Token)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, huma.Operation{OperationID: "assinar-pedido", Method: http.MethodPost, Path: "/publico/pedidos/{token}/assinar", Summary: "Aceitar e assinar o documento pelo link (sem login). Uma assinatura por pedido", Tags: []string{"Vendas: link público"}, MaxBodyBytes: 4096},
		func(ctx context.Context, in *AssinarReq) (*httpapi.Corpo[AssinaturaDoc], error) {
			resultado, err := s.AssinarPedido(ctx, in.Token, in.Body, in.meta())
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, huma.Operation{OperationID: "escolher-opcionais-pedido", Method: http.MethodPut, Path: "/publico/pedidos/{token}/opcionais", Summary: "ORC-03: o cliente marca ou desmarca os itens opcionais do orçamento pelo link (sem login); devolve o documento com o total recalculado", Tags: []string{"Vendas: link público"}, MaxBodyBytes: 4096},
		func(ctx context.Context, in *EscolherOpcionaisReq) (*httpapi.Corpo[PedidoPublico], error) {
			resultado, err := s.EscolherOpcionais(ctx, in.Token, in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})

	// Opções auxiliares
	ax := "Opções auxiliares"
	huma.Register(api, reg(ax, "listar-situacoes-pedido", http.MethodGet, "/situacoes-pedido", "Situações de orçamento e de venda", 0),
		func(ctx context.Context, in *struct {
			Etapa string `query:"etapa" enum:"orcamento,venda,"`
		}) (*httpapi.Corpo[[]SituacaoPedido], error) {
			resultado, err := s.ListarSituacoes(ctx, in.Etapa)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(ax, "criar-situacao-pedido", http.MethodPost, "/situacoes-pedido/{etapa}", "Criar situação", 201),
		func(ctx context.Context, in *struct {
			Etapa string `path:"etapa" enum:"orcamento,venda"`
			Body  SituacaoPedidoInput
		}) (*httpapi.Corpo[SituacaoPedido], error) {
			resultado, err := s.SalvarSituacao(ctx, in.Etapa, uuid.Nil, in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(ax, "ordenar-situacoes-pedido", http.MethodPut, "/situacoes-pedido/{etapa}/ordem", "Reordenar situações", 0),
		func(ctx context.Context, in *struct {
			Etapa string `path:"etapa" enum:"orcamento,venda"`
			Body  ordemSituacaoPedidoInput
		}) (*httpapi.Corpo[[]SituacaoPedido], error) {
			resultado, err := s.OrdenarSituacoes(ctx, in.Etapa, in.Body.IDs, in.Body.PrecondicaoColecao)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(ax, "atualizar-situacao-pedido", http.MethodPut, "/situacoes-pedido/{etapa}/{id}", "Atualizar situação", 0),
		func(ctx context.Context, in *struct {
			Etapa string `path:"etapa" enum:"orcamento,venda"`
			httpapi.IDPath
			Body SituacaoPedidoInput
		}) (*httpapi.Corpo[SituacaoPedido], error) {
			resultado, err := s.SalvarSituacao(ctx, in.Etapa, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(ax, "excluir-situacao-pedido", http.MethodDelete, "/situacoes-pedido/{etapa}/{id}", "Excluir situação", 204),
		func(ctx context.Context, in *struct {
			Etapa string `path:"etapa" enum:"orcamento,venda"`
			httpapi.IDPath
		}) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.ExcluirSituacao(ctx, uuid.MustParse(in.ID)))
		})

	huma.Register(api, reg(ax, "listar-canais-venda", http.MethodGet, "/canais-venda", "Canais de venda", 0),
		func(ctx context.Context, _ *httpapi.Empty) (*httpapi.Corpo[[]CanalVenda], error) {
			resultado, err := s.ListarCanais(ctx)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(ax, "criar-canal-venda", http.MethodPost, "/canais-venda", "Criar canal de venda", 201),
		func(ctx context.Context, in *httpapi.Corpo[CanalVendaInput]) (*httpapi.Corpo[CanalVenda], error) {
			resultado, err := s.SalvarCanal(ctx, uuid.Nil, in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(ax, "atualizar-canal-venda", http.MethodPut, "/canais-venda/{id}", "Atualizar canal de venda", 0),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body CanalVendaInput
		}) (*httpapi.Corpo[CanalVenda], error) {
			resultado, err := s.SalvarCanal(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(ax, "excluir-canal-venda", http.MethodDelete, "/canais-venda/{id}", "Excluir canal de venda", 204),
		func(ctx context.Context, in *httpapi.IDPath) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.ExcluirCanal(ctx, uuid.MustParse(in.ID)))
		})

	huma.Register(api, reg(ax, "listar-motivos-perda", http.MethodGet, "/motivos-perda", "Motivos de perda de orçamento", 0),
		func(ctx context.Context, _ *httpapi.Empty) (*httpapi.Corpo[[]MotivoPerda], error) {
			resultado, err := s.ListarMotivosPerda(ctx)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(ax, "criar-motivo-perda", http.MethodPost, "/motivos-perda", "Criar motivo de perda", 201),
		func(ctx context.Context, in *httpapi.Corpo[MotivoPerdaInput]) (*httpapi.Corpo[MotivoPerda], error) {
			resultado, err := s.SalvarMotivoPerda(ctx, uuid.Nil, in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(ax, "atualizar-motivo-perda", http.MethodPut, "/motivos-perda/{id}", "Atualizar motivo de perda", 0),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body MotivoPerdaInput
		}) (*httpapi.Corpo[MotivoPerda], error) {
			resultado, err := s.SalvarMotivoPerda(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(ax, "excluir-motivo-perda", http.MethodDelete, "/motivos-perda/{id}", "Excluir motivo de perda", 204),
		func(ctx context.Context, in *httpapi.IDPath) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.ExcluirMotivoPerda(ctx, uuid.MustParse(in.ID)))
		})
	huma.Register(api, reg("Orçamentos", "motivo-perda-orcamento", http.MethodPut, "/orcamentos/{id}/motivo-perda", "Registrar (ou remover) o motivo de perda do orçamento", 0),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body MotivoPerdaDocInput
		}) (*httpapi.Corpo[Pedido], error) {
			resultado, err := s.RegistrarMotivoPerda(ctx, uuid.MustParse(in.ID), in.Body.MotivoID, in.Body.Versao)
			return httpapi.Ok(ctx, resultado, err)
		})
	mt := "Metas"
	huma.Register(api, reg(mt, "listar-metas-venda", http.MethodGet, "/metas-venda", "Metas de venda do mês (por loja e por vendedor)", 0),
		func(ctx context.Context, in *FiltroMetas) (*httpapi.Corpo[[]MetaVenda], error) {
			resultado, err := s.ListarMetas(ctx, *in)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(mt, "criar-meta-venda", http.MethodPost, "/metas-venda", "Criar meta de venda", 201),
		func(ctx context.Context, in *httpapi.Corpo[MetaVendaInput]) (*httpapi.Corpo[MetaVenda], error) {
			resultado, err := s.SalvarMeta(ctx, uuid.Nil, in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(mt, "copiar-metas-venda", http.MethodPost, "/metas-venda/copiar", "Copiar as metas de um mês para outro", 0),
		func(ctx context.Context, in *httpapi.Corpo[MetasCopiar]) (*httpapi.Corpo[MetasCopiadas], error) {
			resultado, err := s.CopiarMetas(ctx, in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(mt, "atualizar-meta-venda", http.MethodPut, "/metas-venda/{id}", "Atualizar meta de venda", 0),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body MetaVendaInput
		}) (*httpapi.Corpo[MetaVenda], error) {
			resultado, err := s.SalvarMeta(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(mt, "excluir-meta-venda", http.MethodDelete, "/metas-venda/{id}", "Excluir meta de venda", 204),
		func(ctx context.Context, in *httpapi.IDPath) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.ExcluirMeta(ctx, uuid.MustParse(in.ID)))
		})

	huma.Register(api, reg(ax, "listar-formas-pagamento", http.MethodGet, "/formas-pagamento", "Formas de pagamento", 0),
		func(ctx context.Context, _ *httpapi.Empty) (*httpapi.Corpo[[]FormaPagamento], error) {
			resultado, err := s.ListarFormas(ctx)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(ax, "criar-forma-pagamento", http.MethodPost, "/formas-pagamento", "Criar forma de pagamento", 201),
		func(ctx context.Context, in *httpapi.Corpo[FormaPagamentoInput]) (*httpapi.Corpo[FormaPagamento], error) {
			resultado, err := s.SalvarForma(ctx, uuid.Nil, in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(ax, "atualizar-forma-pagamento", http.MethodPut, "/formas-pagamento/{id}", "Atualizar forma de pagamento", 0),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body FormaPagamentoInput
		}) (*httpapi.Corpo[FormaPagamento], error) {
			resultado, err := s.SalvarForma(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(ax, "excluir-forma-pagamento", http.MethodDelete, "/formas-pagamento/{id}", "Excluir forma de pagamento", 204),
		func(ctx context.Context, in *httpapi.IDPath) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.ExcluirForma(ctx, uuid.MustParse(in.ID)))
		})

	huma.Register(api, reg(ax, "listar-mensagens-venda", http.MethodGet, "/mensagens-venda", "Mensagens de orçamentos e vendas", 0),
		func(ctx context.Context, in *struct {
			Modelo string `query:"modelo" enum:"orcamento,venda,"`
		}) (*httpapi.Corpo[[]MensagemVenda], error) {
			resultado, err := s.ListarMensagens(ctx, in.Modelo)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(ax, "criar-mensagem-venda", http.MethodPost, "/mensagens-venda", "Criar mensagem", 201),
		func(ctx context.Context, in *httpapi.Corpo[MensagemVendaInput]) (*httpapi.Corpo[MensagemVenda], error) {
			resultado, err := s.SalvarMensagem(ctx, uuid.Nil, in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(ax, "atualizar-mensagem-venda", http.MethodPut, "/mensagens-venda/{id}", "Atualizar mensagem", 0),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body MensagemVendaInput
		}) (*httpapi.Corpo[MensagemVenda], error) {
			resultado, err := s.SalvarMensagem(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(ax, "excluir-mensagem-venda", http.MethodDelete, "/mensagens-venda/{id}", "Excluir mensagem", 204),
		func(ctx context.Context, in *httpapi.IDPath) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.ExcluirMensagem(ctx, uuid.MustParse(in.ID)))
		})
	huma.Register(api, reg(ax, "texto-whatsapp", http.MethodGet, "/mensagens-venda/whatsapp", "Texto fixo do WhatsApp", 0),
		func(ctx context.Context, _ *httpapi.Empty) (*httpapi.Corpo[struct {
			Texto string `json:"texto"`
		}], error) {
			return httpapi.Ok(ctx, struct {
				Texto string `json:"texto"`
			}{TextoWhatsApp()}, nil)
		})

	huma.Register(api, reg("Orçamentos", "listar-orcamentos-para-retomar", http.MethodGet, "/orcamentos/retomar", "Meus orçamentos sem resposta ou perto da validade (ORC-02)", 0),
		func(ctx context.Context, _ *httpapi.Empty) (*httpapi.Corpo[ListaRetomar], error) {
			resultado, err := s.ListarParaRetomar(ctx)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(ax, "obter-config-vendas", http.MethodGet, "/vendas-config", "Configurações de orçamentos e vendas", 0),
		func(ctx context.Context, _ *httpapi.Empty) (*httpapi.Corpo[ConfigVendas], error) {
			resultado, err := s.ObterConfig(ctx)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(ax, "salvar-config-vendas", http.MethodPut, "/vendas-config", "Salvar configurações de orçamentos e vendas", 0),
		func(ctx context.Context, in *struct {
			Body struct {
				ConfigVendasEntrada
				edicao.Precondicao
			}
		}) (*httpapi.Corpo[ConfigVendas], error) {
			resultado, err := s.SalvarConfig(ctx, in.Body.ConfigVendasEntrada, in.Body.Versao)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(ax, "obter-numeracao-vendas", http.MethodGet, "/vendas-numeracao", "Último número de orçamentos e vendas (loja atual)", 0),
		func(ctx context.Context, _ *httpapi.Empty) (*httpapi.Corpo[NumeracaoVendas], error) {
			resultado, err := s.ObterNumeracao(ctx)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(ax, "salvar-numeracao-vendas", http.MethodPut, "/vendas-numeracao", "Definir o último número (loja atual)", 0),
		func(ctx context.Context, in *httpapi.Corpo[NumeracaoVendas]) (*httpapi.Corpo[NumeracaoVendas], error) {
			resultado, err := s.SalvarNumeracao(ctx, in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})

	// Trocas, devoluções e vale-compras
	dv := "Devoluções"
	huma.Register(api, reg(dv, "buscar-venda-devolucao", http.MethodGet, "/devolucoes/venda", "Localizar a venda a devolver e as quantidades ainda disponíveis para devolução", 0),
		func(ctx context.Context, in *FiltroBuscaVenda) (*httpapi.Corpo[VendaParaDevolucao], error) {
			resultado, err := s.BuscarVenda(ctx, *in)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(dv, "consultar-garantia", http.MethodGet, "/garantias", "Garantia dos itens vendidos, por cliente ou número da venda", 0),
		func(ctx context.Context, in *FiltroGarantia) (*httpapi.Corpo[PaginaGarantia], error) {
			resultado, err := s.ConsultarGarantia(ctx, *in)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(dv, "listar-devolucoes", http.MethodGet, "/devolucoes", "Listar trocas e devoluções", 0),
		func(ctx context.Context, in *FiltroDevolucoes) (*httpapi.Corpo[PaginaDevolucoes], error) {
			resultado, err := s.ListarDevolucoes(ctx, *in)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, idempotencia.Marcar(reg(dv, "registrar-devolucao", http.MethodPost, "/devolucoes", "Registrar troca ou devolução (devolve o estoque e o valor, em dinheiro ou em vale-compra)", 201)),
		func(ctx context.Context, in *httpapi.Corpo[DevolucaoInput]) (*httpapi.Corpo[Devolucao], error) {
			resultado, err := s.RegistrarDevolucao(ctx, in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(dv, "obter-devolucao", http.MethodGet, "/devolucoes/{id}", "Ver devolução", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[Devolucao], error) {
			resultado, err := s.ObterDevolucao(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(dv, "venda-da-troca", http.MethodPost, "/devolucoes/{id}/venda-nova", "Abrir a venda nova (rascunho) do cliente da troca, com o vale-compra já aplicado; repetir devolve o mesmo rascunho", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[Pedido], error) {
			resultado, err := s.VendaDaTroca(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(dv, "devolucoes-da-venda", http.MethodGet, "/vendas/{id}/devolucoes", "Devoluções de uma venda", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[[]DevolucaoResumo], error) {
			resultado, err := s.DevolucoesDoPedido(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, resultado, err)
		})
	vc := "Vale-compras"
	huma.Register(api, reg(vc, "listar-vales", http.MethodGet, "/vales-compra", "Listar vale-compras", 0),
		func(ctx context.Context, in *FiltroVales) (*httpapi.Corpo[PaginaVales], error) {
			resultado, err := s.ListarVales(ctx, *in)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(vc, "criar-vale", http.MethodPost, "/vales-compra", "Emitir vale-compra avulso (para um cliente ou para qualquer pessoa)", 201),
		func(ctx context.Context, in *httpapi.Corpo[ValeCompraInput]) (*httpapi.Corpo[ValeCompra], error) {
			resultado, err := s.CriarVale(ctx, in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(vc, "consultar-vale", http.MethodGet, "/vales-compra/codigo/{codigo}", "Consultar vale-compra pelo código (saldo e histórico)", 0),
		func(ctx context.Context, in *struct {
			Codigo string `path:"codigo" minLength:"1" maxLength:"40"`
		}) (*httpapi.Corpo[ValeCompra], error) {
			resultado, err := s.ConsultarVale(ctx, in.Codigo)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(vc, "obter-vale", http.MethodGet, "/vales-compra/{id}", "Ver vale-compra", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[ValeCompra], error) {
			resultado, err := s.ObterVale(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(vc, "comprovante-vale", http.MethodGet, "/vales-compra/{id}/comprovante", "Comprovante do vale-compra para imprimir (código, valor, cliente, validade e QR Code)", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[ComprovanteVale], error) {
			resultado, err := s.ComprovanteVale(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(vc, "prorrogar-vale", http.MethodPost, "/vales-compra/{id}/prorrogar", "Prorrogar a validade do vale-compra (data depois de hoje; o vale vencido volta a pagar vendas com o mesmo saldo)", 0),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body ProrrogarValeInput
		}) (*httpapi.Corpo[ValeCompra], error) {
			resultado, err := s.ProrrogarVale(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(vc, "cancelar-vale", http.MethodPost, "/vales-compra/{id}/cancelar", "Cancelar vale-compra (zera o saldo; o histórico é mantido)", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[ValeCompra], error) {
			resultado, err := s.CancelarVale(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, resultado, err)
		})
}
