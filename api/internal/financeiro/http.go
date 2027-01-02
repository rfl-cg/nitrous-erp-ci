package financeiro

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/edicao"
	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/idempotencia"
)

type idsIn struct {
	Body struct {
		IDs []uuid.UUID `json:"ids" minItems:"1" maxItems:"500"`
	}
}

type ordemFinSituacaoInput struct {
	IDs []uuid.UUID `json:"ids" minItems:"1" maxItems:"500"`
	edicao.PrecondicaoColecao
}

func (s *Service) Register(api huma.API) {
	sec := httpapi.Bearer
	reg := func(tag, id, method, path, summary string, status int) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: path, Summary: summary, Tags: []string{"Financeiro: " + tag}, Security: sec, DefaultStatus: status}
	}

	s.registrarCreditos(api, reg)

	// FIN-02: «Adicionar com IA». Só devolve um rascunho; quem grava é o formulário de sempre.
	huma.Register(api, reg("Adicionar com IA", "status-rascunho-ia", http.MethodGet, "/financeiro/rascunho-ia/status", "O botão «Adicionar com IA» está disponível? (chave do Assistente e permissão)", 0),
		func(ctx context.Context, _ *struct{}) (*httpapi.Corpo[RascunhoStatus], error) {
			resultado, err := s.StatusRascunhoIA(ctx)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("Adicionar com IA", "rascunho-ia", http.MethodPost, "/financeiro/rascunho-ia", "Frase → rascunho de conta a pagar, a receber ou fixa (não salva nada; a pessoa confirma no formulário)", 0),
		func(ctx context.Context, in *struct {
			Body struct {
				Tipo  string `json:"tipo" enum:"pagar,receber,fixa"`
				Texto string `json:"texto" minLength:"1" maxLength:"400" doc:"Ex.: «paguei 350 de luz da loja 2 ontem». CPF, CNPJ, telefone e e-mail são substituídos por marcadores antes do envio à IA."`
			}
		}) (*httpapi.Corpo[RascunhoLancamento], error) {
			resultado, err := s.InterpretarRascunho(ctx, in.Body.Tipo, in.Body.Texto)
			return httpapi.Ok(ctx, resultado, err)
		})

	// Contas a pagar e a receber: o mesmo service, com o tipo fixo no caminho.
	for _, tipo := range []string{Pagar, Receber} {
		tipo := tipo
		base := map[string]string{Pagar: "/financeiro/contas-a-pagar", Receber: "/financeiro/contas-a-receber"}[tipo]
		tag := map[string]string{Pagar: "Contas a pagar", Receber: "Contas a receber"}[tipo]
		n := map[string]string{Pagar: "pagar", Receber: "receber"}[tipo]
		huma.Register(api, reg(tag, "listar-contas-a-"+n, http.MethodGet, base, "Listar "+nomeTipo(tipo)+" (com os cartões de resumo)", 0),
			func(ctx context.Context, in *FiltroLancamentos) (*httpapi.Corpo[PaginaLancamentos], error) {
				resultado, err := s.Listar(ctx, tipo, *in)
				return httpapi.Ok(ctx, resultado, err)
			})
		huma.Register(api, idempotencia.Marcar(reg(tag, "criar-conta-a-"+n, http.MethodPost, base, "Adicionar "+nomeTipo(tipo)+" (única ou parcelada, com rateio)", 201)),
			func(ctx context.Context, in *httpapi.Corpo[LancamentoInput]) (*httpapi.Corpo[Lancamento], error) {
				resultado, err := s.Criar(ctx, tipo, in.Body)
				return httpapi.Ok(ctx, resultado, err)
			})
		huma.Register(api, reg(tag, "obter-conta-a-"+n, http.MethodGet, base+"/{id}", "Ver "+nomeTipo(tipo)+" (com baixas, rateio e parcelas)", 0),
			func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[Lancamento], error) {
				resultado, err := s.Obter(ctx, tipo, uuid.MustParse(in.ID))
				return httpapi.Ok(ctx, resultado, err)
			})
		huma.Register(api, reg(tag, "atualizar-conta-a-"+n, http.MethodPut, base+"/{id}", "Atualizar "+nomeTipo(tipo)+" (substitui os dados)", 0),
			func(ctx context.Context, in *struct {
				httpapi.IDPath
				Body LancamentoInput
			}) (*httpapi.Corpo[Lancamento], error) {
				resultado, err := s.Atualizar(ctx, tipo, uuid.MustParse(in.ID), in.Body)
				return httpapi.Ok(ctx, resultado, err)
			})
		huma.Register(api, reg(tag, "excluir-contas-a-"+n, http.MethodPost, base+"/excluir", "Excluir lançamentos (sem baixa ativa)", 0),
			func(ctx context.Context, in *idsIn) (*httpapi.Corpo[LancamentosAfetados], error) {
				c, err := s.Excluir(ctx, tipo, in.Body.IDs)
				return httpapi.Ok(ctx, LancamentosAfetados{c}, err)
			})
		huma.Register(api, idempotencia.Marcar(reg(tag, "baixar-lote-a-"+n, http.MethodPost, base+"/baixar-lote", "Registrar a baixa de vários lançamentos (quita o saldo integral de cada um)", 0)),
			func(ctx context.Context, in *httpapi.Corpo[LancamentoBaixaLoteInput]) (*httpapi.Corpo[LancamentoLoteResultado], error) {
				resultado, err := s.BaixarLote(ctx, tipo, in.Body)
				return httpapi.Ok(ctx, resultado, err)
			})
		huma.Register(api, idempotencia.Marcar(reg(tag, "baixar-conta-a-"+n, http.MethodPost, base+"/{id}/baixas", "Dar baixa (total ou parcial)", 0)),
			func(ctx context.Context, in *struct {
				httpapi.IDPath
				Body LancamentoBaixaInput
			}) (*httpapi.Corpo[Lancamento], error) {
				resultado, err := s.Baixar(ctx, tipo, uuid.MustParse(in.ID), in.Body)
				return httpapi.Ok(ctx, resultado, err)
			})
		huma.Register(api, reg(tag, "cancelar-confirmacao-a-"+n, http.MethodPost, base+"/{id}/cancelar-confirmacao", "Cancelar a confirmação: estorna a baixa e o lançamento volta a ficar em aberto", 0),
			func(ctx context.Context, in *struct {
				httpapi.IDPath
				Body struct {
					BaixaID *uuid.UUID `json:"baixa_id,omitempty" required:"false" doc:"Estorna só esta baixa. Vazio: todas as baixas ativas"`
				}
			}) (*httpapi.Corpo[Lancamento], error) {
				resultado, err := s.EstornarBaixas(ctx, tipo, uuid.MustParse(in.ID), in.Body.BaixaID)
				return httpapi.Ok(ctx, resultado, err)
			})
		huma.Register(api, reg(tag, "cancelar-conta-a-"+n, http.MethodPost, base+"/{id}/cancelar", "Cancelar o lançamento (é removido dos totais, sem exclusão)", 0),
			func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[Lancamento], error) {
				resultado, err := s.Cancelar(ctx, tipo, uuid.MustParse(in.ID))
				return httpapi.Ok(ctx, resultado, err)
			})
		huma.Register(api, reg(tag, "duplicar-conta-a-"+n, http.MethodPost, base+"/{id}/duplicar", "Duplicar o lançamento", 201),
			func(ctx context.Context, in *struct {
				httpapi.IDPath
				Body *LancamentoDuplicarInput
			}) (*httpapi.Corpo[Lancamento], error) {
				var d LancamentoDuplicarInput
				if in.Body != nil {
					d = *in.Body
				}
				resultado, err := s.Duplicar(ctx, tipo, uuid.MustParse(in.ID), d)
				return httpapi.Ok(ctx, resultado, err)
			})
		huma.Register(api, reg(tag, "ajustar-em-massa-contas-a-"+n, http.MethodPost, base+"/ajustar-em-massa", "Ajustar vários lançamentos de uma vez (categoria, centro de custo, vencimento, situação), com o resultado de cada um", 0),
			func(ctx context.Context, in *httpapi.Corpo[LancamentoAjusteLoteInput]) (*httpapi.Corpo[LancamentoAjusteResultado], error) {
				resultado, err := s.AjustarLote(ctx, tipo, in.Body)
				return httpapi.Ok(ctx, resultado, err)
			})
		huma.Register(api, reg(tag, "documento-conta-a-"+n, http.MethodGet, base+"/{id}/documento", "Dados do recibo (lançamento quitado) ou da fatura (só a receber) para imprimir", 0),
			func(ctx context.Context, in *struct {
				httpapi.IDPath
				Modelo string `query:"modelo" enum:"recibo,fatura" default:"recibo" doc:"recibo (lançamento quitado) ou fatura (só a receber)"`
			}) (*httpapi.Corpo[DocumentoLancamento], error) {
				resultado, err := s.Documento(ctx, tipo, uuid.MustParse(in.ID), in.Modelo)
				return httpapi.Ok(ctx, resultado, err)
			})
		for _, modelo := range []string{DocRecibo, DocFatura} {
			if modelo == DocFatura && tipo != Receber {
				continue // a fatura só existe nas contas a receber
			}
			huma.Register(api, reg(tag, "enviar-"+modelo+"-conta-a-"+n, http.MethodPost, base+"/{id}/"+modelo+"/email", "Enviar o "+modelo+" do lançamento por e-mail, em PDF (entra na aba Envios)", 0),
				func(ctx context.Context, in *struct {
					httpapi.IDPath
					Body EnvioDocumentoInput
				}) (*httpapi.Corpo[EnvioDocumento], error) {
					resultado, err := s.EnviarDocumento(ctx, tipo, uuid.MustParse(in.ID), modelo, in.Body)
					return httpapi.Ok(ctx, resultado, err)
				})
		}
		huma.Register(api, reg(tag, "eventos-conta-a-"+n, http.MethodGet, base+"/{id}/eventos", "Histórico (tudo o que aconteceu)", 0),
			func(ctx context.Context, in *httpapi.IDPath) (*httpapi.ListaOut[[]audit.Evento], error) {
				return httpapi.ComTeto(ctx, func(ctx context.Context) ([]audit.Evento, error) { return s.Eventos(ctx, tipo, uuid.MustParse(in.ID)) })
			})
		huma.Register(api, reg(tag, "envios-conta-a-"+n, http.MethodGet, base+"/{id}/envios", "Histórico de envios (e-mail) do lançamento: recibo, fatura, boleto e Pix, com o estado de cada um", 0),
			func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[[]EnvioLancamento], error) {
				resultado, err := s.Envios(ctx, tipo, uuid.MustParse(in.ID))
				return httpapi.Ok(ctx, resultado, err)
			})
		huma.Register(api, reg(tag, "anotacoes-conta-a-"+n, http.MethodGet, base+"/{id}/anotacoes", "Anotações da equipe", 0),
			func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[[]LancamentoAnotacao], error) {
				resultado, err := s.Anotacoes(ctx, tipo, uuid.MustParse(in.ID))
				return httpapi.Ok(ctx, resultado, err)
			})
		huma.Register(api, reg(tag, "anotar-conta-a-"+n, http.MethodPost, base+"/{id}/anotacoes", "Adicionar anotação", 201),
			func(ctx context.Context, in *struct {
				httpapi.IDPath
				Body LancamentoAnotacaoInput
			}) (*httpapi.Corpo[LancamentoAnotacao], error) {
				resultado, err := s.Anotar(ctx, tipo, uuid.MustParse(in.ID), in.Body)
				return httpapi.Ok(ctx, resultado, err)
			})
	}

	registrarImportacaoLancamentos(api, s, reg)
	// FIN-03: lê o código de barras / linha digitável do boleto para preencher a conta a pagar
	huma.Register(api, reg("Contas a pagar", "ler-codigo-de-barras", http.MethodPost, "/financeiro/contas-a-pagar/ler-codigo", "Ler o código de barras ou a linha digitável de um boleto (banco ou convênio): confere os dígitos e devolve vencimento, valor e banco", 0),
		func(ctx context.Context, in *httpapi.Corpo[CodigoBarrasInput]) (*httpapi.Corpo[CodigoBarrasLido], error) {
			resultado, err := s.LerCodigoBarras(ctx, in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})

	// Pix com QR estático (F-08)
	huma.Register(api, reg("Pix", "gerar-pix", http.MethodPost, "/financeiro/pix", "Gerar o Pix copia e cola (QR estático da chave Pix da empresa): saldo de uma conta a receber", 0),
		func(ctx context.Context, in *httpapi.Corpo[PixInput]) (*httpapi.Corpo[PixCobranca], error) {
			resultado, err := s.GerarPix(ctx, in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("Contas a receber", "enviar-pix-conta-a-receber", http.MethodPost, "/financeiro/contas-a-receber/{id}/enviar-pix", "Enviar o Pix copia e cola por e-mail (modelo de e-mail \"pix\")", 0),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body EnvioPixInput
		}) (*httpapi.Corpo[EnvioPix], error) {
			resultado, err := s.EnviarPix(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})

	// BOL-01: enviar o boleto por e-mail (PDF anexo, linha digitável e Pix no corpo), um a um ou em lote
	huma.Register(api, reg("Contas a receber", "enviar-boleto-conta-a-receber", http.MethodPost, "/financeiro/contas-a-receber/{id}/enviar-boleto", "Enviar o boleto da conta ao cliente por e-mail (PDF anexo, linha digitável e Pix copia e cola); reenvio exige reenviar=true", 0),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body EnvioBoletoInput
		}) (*httpapi.Corpo[EnvioBoleto], error) {
			resultado, err := s.EnviarBoleto(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("Contas a receber", "enviar-boletos-lote", http.MethodPost, "/financeiro/contas-a-receber/enviar-boleto-lote", "Enviar os boletos de várias contas por e-mail; devolve o resultado de cada uma", 0),
		func(ctx context.Context, in *httpapi.Corpo[EnvioBoletoLoteInput]) (*httpapi.Corpo[EnvioBoletoLote], error) {
			resultado, err := s.EnviarBoletosLote(ctx, in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})

	huma.Register(api, reg("Resumo", "resumo-financeiro", http.MethodGet, "/financeiro/resumo", "Resumo do período: a pagar, a receber, quitado e saldo das contas", 0),
		func(ctx context.Context, in *struct {
			De  string `query:"de" doc:"Vencimento inicial (AAAA-MM-DD). Padrão: início do mês"`
			Ate string `query:"ate" doc:"Vencimento final (AAAA-MM-DD). Padrão: fim do mês"`
		}) (*httpapi.Corpo[ResumoFinanceiro], error) {
			resultado, err := s.Resumo(ctx, in.De, in.Ate)
			return httpapi.Ok(ctx, resultado, err)
		})

	huma.Register(api, reg("Relatórios", "dre-gerencial", http.MethodGet, "/financeiro/dre", "DRE gerencial: uma coluna por mês, grupos e linhas das categorias da DRE e totalizadores", 0),
		func(ctx context.Context, in *FiltroDRE) (*httpapi.Corpo[DRE], error) {
			resultado, err := s.DRE(ctx, *in)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("Relatórios", "dre-lancamentos", http.MethodGet, "/financeiro/dre/lancamentos", "Lançamentos por trás de um valor da DRE (a soma é a da célula)", 0),
		func(ctx context.Context, in *FiltroDRELancamentos) (*httpapi.Corpo[DRELancamentos], error) {
			resultado, err := s.DRELancamentos(ctx, *in)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("Relatórios", "fluxo-de-caixa", http.MethodGet, "/financeiro/fluxo-de-caixa", "Fluxo de caixa do período (por vencimento), nas cinco abas: saldo, resumo, diário, estatísticas e demonstrativo", 0),
		func(ctx context.Context, in *FiltroFluxo) (*httpapi.Corpo[FluxoCaixa], error) {
			resultado, err := s.Fluxo(ctx, *in)
			return httpapi.Ok(ctx, resultado, err)
		})

	s.registrarCartao(api, reg)

	// Contas fixas (só a pagar)
	huma.Register(api, reg("Contas fixas", "listar-contas-fixas", http.MethodGet, "/financeiro/contas-fixas", "Listar contas fixas", 0),
		func(ctx context.Context, in *FiltroFixas) (*httpapi.Corpo[PaginaFixas], error) {
			resultado, err := s.ListarFixas(ctx, *in)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, idempotencia.Marcar(reg("Contas fixas", "criar-conta-fixa", http.MethodPost, "/financeiro/contas-fixas", "Adicionar conta fixa", 201)),
		func(ctx context.Context, in *httpapi.Corpo[ContaFixaInput]) (*httpapi.Corpo[ContaFixa], error) {
			resultado, err := s.CriarFixa(ctx, in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("Contas fixas", "gerar-contas-fixas", http.MethodPost, "/financeiro/contas-fixas/gerar", "Gerar as faturas das contas fixas que já chegaram na data de geração", 0),
		func(ctx context.Context, _ *httpapi.Empty) (*httpapi.Corpo[GeracaoFixas], error) {
			resultado, err := s.GerarFixas(ctx)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("Contas fixas", "obter-conta-fixa", http.MethodGet, "/financeiro/contas-fixas/{id}", "Ver conta fixa", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[ContaFixa], error) {
			resultado, err := s.ObterFixa(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("Contas fixas", "atualizar-conta-fixa", http.MethodPut, "/financeiro/contas-fixas/{id}", "Atualizar conta fixa", 0),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body ContaFixaInput
		}) (*httpapi.Corpo[ContaFixa], error) {
			resultado, err := s.AtualizarFixa(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("Contas fixas", "pausar-conta-fixa", http.MethodPost, "/financeiro/contas-fixas/{id}/pausar", "Pausar: para de gerar faturas", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[ContaFixa], error) {
			resultado, err := s.AlterarSituacaoFixa(ctx, uuid.MustParse(in.ID), true)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("Contas fixas", "reativar-conta-fixa", http.MethodPost, "/financeiro/contas-fixas/{id}/reativar", "Reativar uma conta fixa pausada", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[ContaFixa], error) {
			resultado, err := s.AlterarSituacaoFixa(ctx, uuid.MustParse(in.ID), false)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, idempotencia.Marcar(reg("Contas fixas", "gerar-fatura-conta-fixa", http.MethodPost, "/financeiro/contas-fixas/{id}/gerar-agora", "Gerar agora a próxima fatura", 0)),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[ContaFixa], error) {
			resultado, err := s.GerarAgora(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("Contas fixas", "excluir-conta-fixa", http.MethodDelete, "/financeiro/contas-fixas/{id}", "Excluir conta fixa (as faturas já geradas são mantidas)", 204),
		func(ctx context.Context, in *httpapi.IDPath) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.ExcluirFixa(ctx, uuid.MustParse(in.ID)))
		})

	// Transferências entre contas
	huma.Register(api, idempotencia.Marcar(reg("Transferências", "transferir-entre-contas", http.MethodPost, "/financeiro/transferencias", "Transferir entre contas: despesa na origem e receita no destino, já quitadas", 201)),
		func(ctx context.Context, in *httpapi.Corpo[TransferenciaContasInput]) (*httpapi.Corpo[TransferenciaContas], error) {
			resultado, err := s.Transferir(ctx, in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("Transferências", "listar-transferencias-contas", http.MethodGet, "/financeiro/transferencias", "Transferências entre contas (loja atual)", 0),
		func(ctx context.Context, in *struct {
			Page    int `query:"page" default:"1" minimum:"1"`
			PerPage int `query:"per_page" minimum:"1" maximum:"200"`
		}) (*httpapi.Corpo[PaginaTransferencias], error) {
			resultado, err := s.ListarTransferencias(ctx, in.Page, in.PerPage)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("Transferências", "excluir-transferencia-contas", http.MethodDelete, "/financeiro/transferencias/{id}", "Desfazer a transferência (estorna e exclui os dois lançamentos)", 204),
		func(ctx context.Context, in *httpapi.IDPath) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.ExcluirTransferencia(ctx, uuid.MustParse(in.ID)))
		})

	s.registrarAdiantamentos(api, reg) // FIN-10

	// Opções auxiliares
	const aux = "Opções auxiliares"
	huma.Register(api, reg(aux, "listar-plano-contas", http.MethodGet, "/financeiro/plano-contas", "Plano de contas (ordenado pela classificação)", 0),
		func(ctx context.Context, in *struct {
			Movimentacao string `query:"movimentacao" enum:"pagamento,recebimento," doc:"Só um ramo: pagamentos (1) ou recebimentos (2)"`
		}) (*httpapi.Corpo[[]FinPlanoConta], error) {
			resultado, err := s.ListarPlanoContas(ctx, in.Movimentacao)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(aux, "criar-conta-plano", http.MethodPost, "/financeiro/plano-contas", "Adicionar conta ao plano de contas (abaixo de uma conta mãe)", 201),
		func(ctx context.Context, in *httpapi.Corpo[FinPlanoContaInput]) (*httpapi.Corpo[FinPlanoConta], error) {
			resultado, err := s.SalvarPlanoConta(ctx, uuid.Nil, in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(aux, "atualizar-conta-plano", http.MethodPut, "/financeiro/plano-contas/{id}", "Renomear ou inativar conta do plano de contas", 0),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body FinPlanoContaInput
		}) (*httpapi.Corpo[FinPlanoConta], error) {
			resultado, err := s.SalvarPlanoConta(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(aux, "excluir-conta-plano", http.MethodDelete, "/financeiro/plano-contas/{id}", "Excluir conta do plano de contas (sem uso)", 204),
		func(ctx context.Context, in *httpapi.IDPath) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.ExcluirPlanoConta(ctx, uuid.MustParse(in.ID)))
		})

	huma.Register(api, reg(aux, "listar-categorias-dre", http.MethodGet, "/financeiro/categorias-dre", "Categorias da DRE gerencial (grupos e linhas, com as contas vinculadas)", 0),
		func(ctx context.Context, _ *httpapi.Empty) (*httpapi.Corpo[[]FinCategoriaDRE], error) {
			resultado, err := s.ListarCategoriasDRE(ctx)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(aux, "criar-categoria-dre", http.MethodPost, "/financeiro/categorias-dre", "Adicionar categoria da DRE", 201),
		func(ctx context.Context, in *httpapi.Corpo[FinCategoriaDREInput]) (*httpapi.Corpo[FinCategoriaDRE], error) {
			resultado, err := s.SalvarCategoriaDRE(ctx, uuid.Nil, in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(aux, "ordenar-categorias-dre", http.MethodPut, "/financeiro/categorias-dre/ordem", "Gravar a ordem das categorias (lista inteira)", 0),
		func(ctx context.Context, in *httpapi.Corpo[ordemFinSituacaoInput]) (*httpapi.Corpo[[]FinCategoriaDRE], error) {
			resultado, err := s.OrdenarCategoriasDRE(ctx, in.Body.IDs, in.Body.PrecondicaoColecao)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(aux, "atualizar-categoria-dre", http.MethodPut, "/financeiro/categorias-dre/{id}", "Atualizar categoria da DRE e as contas vinculadas a ela", 0),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body FinCategoriaDREInput
		}) (*httpapi.Corpo[FinCategoriaDRE], error) {
			resultado, err := s.SalvarCategoriaDRE(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(aux, "excluir-categoria-dre", http.MethodDelete, "/financeiro/categorias-dre/{id}", "Excluir categoria da DRE (que o sistema não use)", 204),
		func(ctx context.Context, in *httpapi.IDPath) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.ExcluirCategoriaDRE(ctx, uuid.MustParse(in.ID)))
		})

	huma.Register(api, reg(aux, "listar-contas-bancarias", http.MethodGet, "/financeiro/contas-bancarias", "Contas bancárias com saldo e cartões de resumo", 0),
		func(ctx context.Context, in *struct {
			LojaID string `query:"loja_id" doc:"Só as contas disponíveis nesta loja"`
		}) (*httpapi.Corpo[ContasBancarias], error) {
			resultado, err := s.ListarContasBancarias(ctx, in.LojaID)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(aux, "criar-conta-bancaria", http.MethodPost, "/financeiro/contas-bancarias", "Adicionar conta bancária", 201),
		func(ctx context.Context, in *httpapi.Corpo[ContaBancariaInput]) (*httpapi.Corpo[ContaBancaria], error) {
			resultado, err := s.SalvarContaBancaria(ctx, uuid.Nil, in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(aux, "obter-conta-bancaria", http.MethodGet, "/financeiro/contas-bancarias/{id}", "Ver conta bancária", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[ContaBancaria], error) {
			resultado, err := s.ObterContaBancaria(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(aux, "atualizar-conta-bancaria", http.MethodPut, "/financeiro/contas-bancarias/{id}", "Atualizar conta bancária", 0),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body ContaBancariaInput
		}) (*httpapi.Corpo[ContaBancaria], error) {
			resultado, err := s.SalvarContaBancaria(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(aux, "excluir-conta-bancaria", http.MethodDelete, "/financeiro/contas-bancarias/{id}", "Excluir conta bancária (sem movimento)", 204),
		func(ctx context.Context, in *httpapi.IDPath) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.ExcluirContaBancaria(ctx, uuid.MustParse(in.ID)))
		})

	huma.Register(api, reg(aux, "listar-situacoes-financeiro", http.MethodGet, "/financeiro/situacoes", "Situações do lançamento", 0),
		func(ctx context.Context, _ *httpapi.Empty) (*httpapi.Corpo[[]FinSituacao], error) {
			resultado, err := s.ListarSituacoes(ctx)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(aux, "criar-situacao-financeiro", http.MethodPost, "/financeiro/situacoes", "Adicionar situação do lançamento", 201),
		func(ctx context.Context, in *httpapi.Corpo[FinSituacaoInput]) (*httpapi.Corpo[FinSituacao], error) {
			resultado, err := s.SalvarSituacao(ctx, uuid.Nil, in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(aux, "ordenar-situacoes-financeiro", http.MethodPut, "/financeiro/situacoes/ordem", "Gravar a ordem das situações", 0),
		func(ctx context.Context, in *httpapi.Corpo[ordemFinSituacaoInput]) (*httpapi.Corpo[[]FinSituacao], error) {
			resultado, err := s.OrdenarSituacoes(ctx, in.Body.IDs, in.Body.PrecondicaoColecao)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(aux, "atualizar-situacao-financeiro", http.MethodPut, "/financeiro/situacoes/{id}", "Atualizar situação do lançamento", 0),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body FinSituacaoInput
		}) (*httpapi.Corpo[FinSituacao], error) {
			resultado, err := s.SalvarSituacao(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(aux, "excluir-situacao-financeiro", http.MethodDelete, "/financeiro/situacoes/{id}", "Excluir situação do lançamento", 204),
		func(ctx context.Context, in *httpapi.IDPath) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.ExcluirSituacao(ctx, uuid.MustParse(in.ID)))
		})

	huma.Register(api, reg(aux, "listar-formas-financeiro", http.MethodGet, "/financeiro/formas-pagamento", "Formas de pagamento completas (conta, parcelas, taxas, modalidade)", 0),
		func(ctx context.Context, _ *httpapi.Empty) (*httpapi.Corpo[[]FinFormaPagamento], error) {
			resultado, err := s.ListarFormas(ctx)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(aux, "criar-forma-financeiro", http.MethodPost, "/financeiro/formas-pagamento", "Adicionar forma de pagamento", 201),
		func(ctx context.Context, in *httpapi.Corpo[FinFormaPagamentoInput]) (*httpapi.Corpo[FinFormaPagamento], error) {
			resultado, err := s.SalvarForma(ctx, uuid.Nil, in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(aux, "atualizar-forma-financeiro", http.MethodPut, "/financeiro/formas-pagamento/{id}", "Atualizar forma de pagamento", 0),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body FinFormaPagamentoInput
		}) (*httpapi.Corpo[FinFormaPagamento], error) {
			resultado, err := s.SalvarForma(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(aux, "excluir-forma-financeiro", http.MethodDelete, "/financeiro/formas-pagamento/{id}", "Excluir forma de pagamento (sem uso)", 204),
		func(ctx context.Context, in *httpapi.IDPath) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.ExcluirForma(ctx, uuid.MustParse(in.ID)))
		})

	huma.Register(api, reg(aux, "listar-tabelas-rateio", http.MethodGet, "/financeiro/tabelas-rateio", "Tabelas de rateio", 0),
		func(ctx context.Context, _ *httpapi.Empty) (*httpapi.Corpo[[]TabelaRateio], error) {
			resultado, err := s.ListarTabelasRateio(ctx)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(aux, "criar-tabela-rateio", http.MethodPost, "/financeiro/tabelas-rateio", "Adicionar tabela de rateio (a soma deve totalizar 100%)", 201),
		func(ctx context.Context, in *httpapi.Corpo[TabelaRateioInput]) (*httpapi.Corpo[TabelaRateio], error) {
			resultado, err := s.SalvarTabelaRateio(ctx, uuid.Nil, in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(aux, "atualizar-tabela-rateio", http.MethodPut, "/financeiro/tabelas-rateio/{id}", "Atualizar tabela de rateio", 0),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body TabelaRateioInput
		}) (*httpapi.Corpo[TabelaRateio], error) {
			resultado, err := s.SalvarTabelaRateio(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(aux, "excluir-tabela-rateio", http.MethodDelete, "/financeiro/tabelas-rateio/{id}", "Excluir tabela de rateio", 204),
		func(ctx context.Context, in *httpapi.IDPath) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.ExcluirTabelaRateio(ctx, uuid.MustParse(in.ID)))
		})

	huma.Register(api, reg(aux, "listar-modelos-email-financeiro", http.MethodGet, "/financeiro/modelos-email", "Modelos de e-mail do Financeiro (boleto, link de pagamento e Pix)", 0),
		func(ctx context.Context, _ *httpapi.Empty) (*httpapi.Corpo[[]FinModeloEmail], error) {
			resultado, err := s.ListarModelosEmail(ctx)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(aux, "salvar-modelo-email-financeiro", http.MethodPut, "/financeiro/modelos-email/{modelo}", "Editar modelo de e-mail do Financeiro", 0),
		func(ctx context.Context, in *struct {
			Modelo string `path:"modelo" enum:"boleto,link_pagamento,pix"`
			Body   FinModeloEmailInput
		}) (*httpapi.Corpo[FinModeloEmail], error) {
			resultado, err := s.SalvarModeloEmail(ctx, in.Modelo, in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(aux, "obter-config-financeiro", http.MethodGet, "/financeiro/configuracoes", "Configurações financeiras", 0),
		func(ctx context.Context, _ *httpapi.Empty) (*httpapi.Corpo[ConfigFinanceiro], error) {
			resultado, err := s.ObterConfig(ctx)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(aux, "salvar-config-financeiro", http.MethodPut, "/financeiro/configuracoes", "Salvar configurações financeiras", 0),
		func(ctx context.Context, in *struct {
			Body struct {
				ConfigFinanceiro
				edicao.Precondicao
			}
		}) (*httpapi.Corpo[ConfigFinanceiro], error) {
			resultado, err := s.SalvarConfig(ctx, in.Body.ConfigFinanceiro, in.Body.Versao)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(aux, "obter-numeracao-financeiro", http.MethodGet, "/financeiro/numeracao", "Último número dos lançamentos (loja atual)", 0),
		func(ctx context.Context, _ *httpapi.Empty) (*httpapi.Corpo[FinNumeracao], error) {
			resultado, err := s.ObterNumeracao(ctx)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(aux, "salvar-numeracao-financeiro", http.MethodPut, "/financeiro/numeracao", "Definir o último número dos lançamentos (loja atual)", 0),
		func(ctx context.Context, in *httpapi.Corpo[FinNumeracao]) (*httpapi.Corpo[FinNumeracao], error) {
			resultado, err := s.SalvarNumeracao(ctx, in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})

	s.registrarConciliacao(api, reg)
	s.registrarBoletos(api)
	s.registrarExtratoPessoa(api)
	s.registrarBancosAPI(api)
	s.registrarMP(api)
	s.registrarCartoes(api)
	s.registrarOrcamento(api)
	s.registrarCheques(api)
}
