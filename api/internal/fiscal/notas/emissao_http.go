package notas

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/perms"
)

type cancelarIn struct {
	httpapi.IDPath
	Body struct {
		Justificativa string `json:"justificativa" maxLength:"255" doc:"Motivo do cancelamento, de 15 a 255 caracteres"`
	}
}

type cancelarSubstituicaoIn struct {
	httpapi.IDPath
	Body CancelamentoSubstituicaoInput
}

type cartaIn struct {
	httpapi.IDPath
	Body struct {
		Texto string `json:"texto" maxLength:"1000" doc:"Correção, de 15 a 1000 caracteres"`
	}
}

// X-37: vínculo de pagamento depois da autorização (eventos 110300 e 110001).
type vincularPagamentoIn struct {
	httpapi.IDPath
	Body struct {
		TransacaoID uuid.UUID `json:"transacao_id" doc:"Transação de pagamento (de /fiscal/transacoes-pagamento) a vincular à nota já autorizada"`
	}
}

type vinculoPagamentoPath struct {
	httpapi.IDPath
	VinculoID string `path:"vinculo_id" format:"uuid" doc:"Id do vínculo (evento 110300) na lista da nota"`
}

type conciliarIn struct {
	httpapi.IDPath
	Body ConciliacaoInput
}

type emailIn struct {
	httpapi.IDPath
	Body EnvioEmailInput
}

func respostaDanfePDF(ctx context.Context, arq ArquivoDanfe, err error) (*httpapi.ArquivoOut, error) {
	if err != nil {
		return nil, httpapi.Err(ctx, err)
	}
	return httpapi.Arquivo(MIMEPDF, arq.Nome, arq.Dados), nil
}

type numerosPuladosIn struct {
	LojaID string `query:"loja_id" doc:"Padrão: loja atual"`
	Serie  int    `query:"serie" default:"-1" minimum:"-1" maximum:"999" doc:"Série; -1 (padrão) lista todas as séries da loja no ambiente atual"`
}

type regularizarIn struct {
	httpapi.IDPath
	Body struct {
		Motivo string `json:"motivo" minLength:"15" maxLength:"255" doc:"Motivo do erro na nota original (incluído nas informações complementares)"`
	}
}

type lojaQuery struct {
	LojaID string `query:"loja_id" doc:"Padrão: loja atual"`
}

func (q lojaQuery) id() (uuid.UUID, error) { return perms.ParseLojaFiltro(q.LojaID) }

// registrarEmissao liga a emissão, os eventos, o DANFE e os envios às rotas de NF-e e de NFC-e.
func (s *Service) registrarEmissao(api huma.API) {
	sec := httpapi.Bearer
	reg := func(tag, id, method, path, summary string) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: path, Summary: summary, Tags: []string{"Fiscal: " + tag}, Security: sec}
	}
	huma.Register(api, reg("NFC-e", "cancelar-nfce-por-substituicao", http.MethodPost, "/fiscal/nfce/{id}/cancelar-por-substituicao", "Cancelar a NFC-e original mediante outra NFC-e autorizada em contingência offline (evento 110112)"),
		func(ctx context.Context, in *cancelarSubstituicaoIn) (*httpapi.Corpo[NotaFiscal], error) {
			resultado, err := s.CancelarPorSubstituicao(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	s.registrarSVC(api, reg)
	for _, modelo := range []int{NFe, NFCe} {
		modelo := modelo
		base := map[int]string{NFe: "/fiscal/nfe", NFCe: "/fiscal/nfce"}[modelo]
		sufixo := map[int]string{NFe: "nfe", NFCe: "nfce"}[modelo]
		tag := nomeModelo(modelo)
		huma.Register(api, reg(tag, "emitir-"+sufixo, http.MethodPost, base+"/{id}/emitir", "Emitir: assina e envia à SEFAZ (a resposta fiscal — autorizada, rejeitada ou denegada — volta na própria nota)"),
			func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[NotaFiscal], error) {
				resultado, err := s.Emitir(ctx, modelo, uuid.MustParse(in.ID))
				return httpapi.Ok(ctx, resultado, err)
			})
		huma.Register(api, reg(tag, "conferir-"+sufixo, http.MethodGet, base+"/{id}/conferir", "Conferir antes de emitir: regras locais sobre a nota (campo, correção, cStat e fonte de cada problema); somente leitura"),
			func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[ConferenciaEmissao], error) {
				resultado, err := s.ConferirAntesDeEmitir(ctx, modelo, uuid.MustParse(in.ID))
				return httpapi.Ok(ctx, resultado, err)
			})
		huma.Register(api, reg(tag, "emitir-lote-"+sufixo, http.MethodPost, base+"/emitir-lote", "Emitir selecionadas: uma por vez, na ordem do número; mostra o resultado de cada uma"),
			func(ctx context.Context, in *idsIn) (*httpapi.Corpo[[]ResultadoEmissao], error) {
				resultado, err := s.EmitirLote(ctx, modelo, in.Body.IDs)
				return httpapi.Ok(ctx, resultado, err)
			})
		huma.Register(api, reg(tag, "consultar-"+sufixo, http.MethodPost, base+"/{id}/consultar", "Consultar a situação da nota na SEFAZ pela chave de acesso (atualiza a nota se a SEFAZ confirmar algo que faltava)"),
			func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[ConsultaNota], error) {
				resultado, err := s.Consultar(ctx, modelo, uuid.MustParse(in.ID))
				return httpapi.Ok(ctx, resultado, err)
			})
		huma.Register(api, reg(tag, "conciliar-"+sufixo, http.MethodPost, base+"/{id}/conciliar", "Conciliar a nota que a SEFAZ já tem com outra chave: adotar o XML autorizado dela (baixado da SEFAZ e conferido; só por sessão de pessoa) ou desistir desta nota (volta a rejeitada, com outro número)"),
			func(ctx context.Context, in *conciliarIn) (*httpapi.Corpo[ResultadoConciliacao], error) {
				resultado, err := s.Conciliar(ctx, modelo, uuid.MustParse(in.ID), in.Body)
				return httpapi.Ok(ctx, resultado, err)
			})
		huma.Register(api, reg(tag, "cancelar-"+sufixo, http.MethodPost, base+"/{id}/cancelar", "Cancelar a nota autorizada (evento enviado à SEFAZ; justificativa de 15 a 255 caracteres, dentro do prazo)"),
			func(ctx context.Context, in *cancelarIn) (*httpapi.Corpo[NotaFiscal], error) {
				resultado, err := s.Cancelar(ctx, modelo, uuid.MustParse(in.ID), in.Body.Justificativa)
				return httpapi.Ok(ctx, resultado, err)
			})
		huma.Register(api, reg(tag, "vinculos-pagamento-"+sufixo, http.MethodGet, base+"/{id}/vinculos-pagamento", "Eventos de vínculo de pagamento (110300) da nota autorizada, com o cancelamento (110001) de cada um"),
			func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[[]VinculoPagamentoEvento], error) {
				resultado, err := s.VinculosPagamento(ctx, modelo, uuid.MustParse(in.ID))
				return httpapi.Ok(ctx, resultado, err)
			})
		huma.Register(api, reg(tag, "vincular-pagamento-"+sufixo, http.MethodPost, base+"/{id}/vinculos-pagamento", "Vincular uma transação de pagamento à nota já autorizada (evento 110300, NT 2026.006); exige «vincular_pagamento» ativado na loja"),
			func(ctx context.Context, in *vincularPagamentoIn) (*httpapi.Corpo[VinculoPagamentoEvento], error) {
				resultado, err := s.VincularPagamento(ctx, modelo, uuid.MustParse(in.ID), in.Body.TransacaoID)
				return httpapi.Ok(ctx, resultado, err)
			})
		huma.Register(api, reg(tag, "cancelar-vinculo-pagamento-"+sufixo, http.MethodPost, base+"/{id}/vinculos-pagamento/{vinculo_id}/cancelar", "Cancelar um vínculo de pagamento registrado (evento 110001), sem alterar os demais"),
			func(ctx context.Context, in *vinculoPagamentoPath) (*httpapi.Corpo[VinculoPagamentoEvento], error) {
				resultado, err := s.CancelarVinculoPagamento(ctx, modelo, uuid.MustParse(in.ID), uuid.MustParse(in.VinculoID))
				return httpapi.Ok(ctx, resultado, err)
			})
		huma.Register(api, reg(tag, "conferir-vinculo-pagamento-"+sufixo, http.MethodPost, base+"/{id}/vinculos-pagamento/{vinculo_id}/conferir", "Conferir com a SEFAZ um evento de vínculo sem resposta confirmada: consulta a nota e registra ou libera o evento"),
			func(ctx context.Context, in *vinculoPagamentoPath) (*httpapi.Corpo[VinculoPagamentoEvento], error) {
				resultado, err := s.ConferirVinculoPagamento(ctx, modelo, uuid.MustParse(in.ID), uuid.MustParse(in.VinculoID))
				return httpapi.Ok(ctx, resultado, err)
			})
		huma.Register(api, reg(tag, "inutilizar-"+sufixo, http.MethodPost, base+"/inutilizar", "Inutilizar uma faixa de numeração da série (informa à SEFAZ números que não serão usados)"),
			func(ctx context.Context, in *httpapi.Corpo[InutilizacaoInput]) (*httpapi.Corpo[InutilizacaoNumeracao], error) {
				resultado, err := s.Inutilizar(ctx, modelo, in.Body)
				return httpapi.Ok(ctx, resultado, err)
			})
		huma.Register(api, reg(tag, "inutilizacoes-"+sufixo, http.MethodGet, base+"/inutilizacoes", "Numerações inutilizadas da loja"),
			func(ctx context.Context, in *lojaQuery) (*httpapi.Corpo[[]InutilizacaoNumeracao], error) {
				loja, err := in.id()
				if err != nil {
					return nil, httpapi.Err(ctx, err)
				}
				resultado, err := s.Inutilizacoes(ctx, modelo, loja)
				return httpapi.Ok(ctx, resultado, err)
			})
		huma.Register(api, reg(tag, "regularizar-"+sufixo, http.MethodPost, base+"/{id}/regularizar", "Gerar o rascunho da nota de regularização do estoque (nota autorizada fora do prazo de cancelamento; Bahia: até 60 dias, RICMS-BA art. 92, § 1º)"),
			func(ctx context.Context, in *regularizarIn) (*httpapi.Corpo[NotaFiscal], error) {
				resultado, err := s.Regularizar(ctx, modelo, uuid.MustParse(in.ID), in.Body.Motivo)
				return httpapi.Ok(ctx, resultado, err)
			})
		huma.Register(api, reg(tag, "numeros-pulados-"+sufixo, http.MethodGet, base+"/numeros-pulados", "Relatório de números pulados por série: faixas sem nota nem inutilização (controle da numeração onde a inutilização acabou)"),
			func(ctx context.Context, in *numerosPuladosIn) (*httpapi.Corpo[NumerosPulados], error) {
				loja, err := lojaQuery{LojaID: in.LojaID}.id()
				if err != nil {
					return nil, httpapi.Err(ctx, err)
				}
				resultado, err := s.NumerosPulados(ctx, modelo, loja, in.Serie)
				return httpapi.Ok(ctx, resultado, err)
			})
		huma.Register(api, reg(tag, "danfe-"+sufixo, http.MethodGet, base+"/{id}/danfe", "Dados do DANFE para imprimir (A4 na NF-e, cupom de 80 mm com QR Code na NFC-e)"),
			func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[Danfe], error) {
				resultado, err := s.Danfe(ctx, modelo, uuid.MustParse(in.ID))
				return httpapi.Ok(ctx, resultado, err)
			})
		huma.Register(api, httpapi.OperacaoArquivo(reg(tag, "danfe-pdf-"+sufixo, http.MethodGet, base+"/{id}/danfe/pdf", "Baixar o DANFE em PDF"), MIMEPDF, "Arquivo PDF do DANFE"),
			func(ctx context.Context, in *httpapi.IDPath) (*httpapi.ArquivoOut, error) {
				resultado, err := s.DanfePDF(ctx, modelo, uuid.MustParse(in.ID))
				return respostaDanfePDF(ctx, resultado, err)
			})
		const zip = "application/zip"
		huma.Register(api, httpapi.SemGuardaPlano(httpapi.OperacaoArquivo(reg(tag, "exportar-danfes-"+sufixo, http.MethodPost, base+"/danfes/pdf", "Exportar PDF das notas selecionadas"), zip, "Arquivo ZIP dos DANFEs")),
			func(ctx context.Context, in *struct {
				Body struct {
					IDs []uuid.UUID `json:"ids" minItems:"1" maxItems:"50"`
				}
			}) (*httpapi.ArquivoOut, error) {
				b, err := s.DanfesZIP(ctx, modelo, in.Body.IDs)
				if err != nil {
					return nil, httpapi.Err(ctx, err)
				}
				return httpapi.Arquivo(zip, "danfes-"+sufixo+".zip", b), nil
			})
		huma.Register(api, reg(tag, "email-"+sufixo, http.MethodPost, base+"/{id}/email", "Enviar o link do DANFE e anexos PDF e XML por e-mail (fica registrado nos envios da nota)"),
			func(ctx context.Context, in *emailIn) (*httpapi.Corpo[EnvioNota], error) {
				resultado, err := s.EnviarEmail(ctx, modelo, uuid.MustParse(in.ID), in.Body)
				return httpapi.Ok(ctx, resultado, err)
			})
		huma.Register(api, reg(tag, "envios-"+sufixo, http.MethodGet, base+"/{id}/envios", "Envios (e-mail) da nota"),
			func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[[]EnvioNota], error) {
				resultado, err := s.Envios(ctx, modelo, uuid.MustParse(in.ID))
				return httpapi.Ok(ctx, resultado, err)
			})
	}
	huma.Register(api, reg("NF-e", "carta-correcao-nfe", http.MethodPost, "/fiscal/nfe/{id}/carta-correcao", "Enviar carta de correção (CC-e) da NF-e autorizada; de 15 a 1000 caracteres, até 20 por nota"),
		func(ctx context.Context, in *cartaIn) (*httpapi.Corpo[EventoNota], error) {
			resultado, err := s.CartaCorrecao(ctx, uuid.MustParse(in.ID), in.Body.Texto)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("NF-e", "diagnosticar-locais-nfe", http.MethodPost, "/fiscal/nfe/{id}/diagnostico-locais", "Conferir no cadastro de contribuintes (CCC) o CNPJ e a IE dos locais de retirada e de entrega da NF-e (NT 2026.007); não altera a nota"),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[DiagnosticoLocais], error) {
			resultado, err := s.DiagnosticarLocais(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("NF-e", "cartas-nota-nfe", http.MethodGet, "/fiscal/nfe/{id}/cartas", "Cartas de correção da NF-e"),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.ListaOut[[]EventoNota], error) {
			return httpapi.ComTeto(ctx, func(ctx context.Context) ([]EventoNota, error) { return s.Cartas(ctx, uuid.MustParse(in.ID), uuid.Nil) })
		})
	huma.Register(api, reg("NF-e", "cartas-nfe", http.MethodGet, "/fiscal/nfe-cartas", "Todas as cartas de correção da loja"),
		func(ctx context.Context, in *lojaQuery) (*httpapi.ListaOut[[]EventoNota], error) {
			loja, err := in.id()
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			return httpapi.ComTeto(ctx, func(ctx context.Context) ([]EventoNota, error) { return s.Cartas(ctx, uuid.Nil, loja) })
		})

	// Link público do DANFE (sem login): o token da nota resolve a empresa.
	huma.Register(api, huma.Operation{OperationID: "danfe-publico", Method: http.MethodGet, Path: "/publico/notas/{token}/danfe", Summary: "DANFE pelo link público da nota", Tags: []string{"Fiscal: link público"}},
		func(ctx context.Context, in *httpapi.TokenLink) (*httpapi.Corpo[Danfe], error) {
			resultado, err := s.DanfePorToken(ctx, in.Token)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, httpapi.OperacaoArquivo(huma.Operation{OperationID: "danfe-pdf-publico", Method: http.MethodGet, Path: "/publico/notas/{token}/danfe/pdf", Summary: "Baixar o PDF pelo link público da nota", Tags: []string{"Fiscal: link público"}}, MIMEPDF, "Arquivo PDF do DANFE"),
		func(ctx context.Context, in *httpapi.TokenLink) (*httpapi.ArquivoOut, error) {
			resultado, err := s.DanfePDFPorToken(ctx, in.Token)
			return respostaDanfePDF(ctx, resultado, err)
		})
}

type emissaoSVCIn struct {
	httpapi.IDPath
	Body EmissaoSVCInput
}

type contingenciaSVCIn struct {
	Body ConfigContingenciaSVC
}

// registrarSVC liga a NF-e pelo servidor de contingência (NT 2013.007).
func (s *Service) registrarSVC(api huma.API, reg func(tag, id, method, path, summary string) huma.Operation) {
	huma.Register(api, reg("NF-e", "obter-contingencia-svc", http.MethodGet, "/fiscal/nfe/contingencia-svc", "Chave da empresa para emitir NF-e pelo servidor reserva (SVC)"),
		func(ctx context.Context, _ *struct{}) (*httpapi.Corpo[ConfigContingenciaSVC], error) {
			resultado, err := s.ContingenciaSVC(ctx)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("NF-e", "salvar-contingencia-svc", http.MethodPut, "/fiscal/nfe/contingencia-svc", "Ativar ou desativar a emissão pelo servidor reserva (só administrador, pelo navegador)"),
		func(ctx context.Context, in *contingenciaSVCIn) (*httpapi.Corpo[ConfigContingenciaSVC], error) {
			resultado, err := s.SalvarContingenciaSVC(ctx, in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("NF-e", "disponibilidade-nfe-svc", http.MethodPost, "/fiscal/nfe/{id}/disponibilidade-svc", "Consultar se esta NF-e pode sair pelo servidor reserva: só quando a SEFAZ da UF não responde e a SVC está ativa (não altera a nota)"),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[DisponibilidadeSVC], error) {
			resultado, err := s.DisponibilidadeSVC(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("NF-e", "emitir-nfe-svc", http.MethodPost, "/fiscal/nfe/{id}/emitir-svc", "Emitir pelo servidor reserva (SVC-AN ou SVC-RS), com justificativa e confirmação"),
		func(ctx context.Context, in *emissaoSVCIn) (*httpapi.Corpo[NotaFiscal], error) {
			resultado, err := s.EmitirSVC(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
}
