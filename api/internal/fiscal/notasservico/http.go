package notasservico

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/aprovacao"
	"nitrous/api/internal/fiscal/notas"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/idempotencia"
	"nitrous/api/internal/platform/linkpublico"
	"nitrous/api/internal/platform/perms"
)

type NFSeLojaQuery struct {
	LojaID string `query:"loja_id" doc:"Padrão: loja atual"`
}

func (q NFSeLojaQuery) id() (uuid.UUID, error) { return perms.ParseLojaFiltro(q.LojaID) }

type NotasServicoAfetadas struct {
	Afetadas int `json:"afetadas"`
}

func (s *Service) Register(api huma.API) {
	sec := httpapi.Bearer
	reg := func(tag, id, method, path, summary string, status int) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: path, Summary: summary, Tags: []string{"Fiscal: " + tag}, Security: sec, DefaultStatus: status}
	}

	s.registrarImportacao(api)
	s.registrarRecebidas(api)

	// Configuração da loja
	huma.Register(api, reg("Configurações NFS-e", "obter-config-nfse", http.MethodGet, "/fiscal/nfse/config", "Configuração da NFS-e da loja (padrão nacional, ambiente, série, regime e pendências)", 0),
		func(ctx context.Context, in *NFSeLojaQuery) (*httpapi.Corpo[ConfigNFSe], error) {
			loja, err := in.id()
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			resultado, err := s.ObterConfig(ctx, loja)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("Configurações NFS-e", "salvar-config-nfse", http.MethodPut, "/fiscal/nfse/config", "Salvar a configuração da NFS-e da loja", 0),
		func(ctx context.Context, in *struct {
			NFSeLojaQuery
			Body ConfigNFSeDados
		}) (*httpapi.Corpo[ConfigNFSe], error) {
			loja, err := in.id()
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			resultado, err := s.SalvarConfig(ctx, loja, in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})

	huma.Register(api, reg("Configurações NFS-e", "definir-substituicao-nfse", http.MethodPut, "/fiscal/nfse/substituicao", "Ativar ou desativar a substituição de NFS-e na loja (somente o administrador, pelo navegador)", 0),
		func(ctx context.Context, in *struct {
			NFSeLojaQuery
			Body struct {
				Ligada bool `json:"ligada"`
			}
		}) (*httpapi.Corpo[ConfigNFSe], error) {
			loja, err := in.id()
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			resultado, err := s.DefinirSubstituicao(ctx, loja, in.Body.Ligada)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("Configurações NFS-e", "definir-obra-nfse", http.MethodPut, "/fiscal/nfse/obra", "Ativar ou desativar os dados de obra (construção civil) na loja (somente o administrador, pelo navegador)", 0),
		func(ctx context.Context, in *struct {
			NFSeLojaQuery
			Body struct {
				Ligada bool `json:"ligada"`
			}
		}) (*httpapi.Corpo[ConfigNFSe], error) {
			loja, err := in.id()
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			resultado, err := s.DefinirObra(ctx, loja, in.Body.Ligada)
			return httpapi.Ok(ctx, resultado, err)
		})

	huma.Register(api, reg("Configurações NFS-e", "definir-ibscbs-producao-nfse", http.MethodPut, "/fiscal/nfse/ibscbs-producao", "Ativar ou desativar o envio do IBS/CBS da NFS-e em produção na loja (somente o administrador, pelo navegador)", 0),
		func(ctx context.Context, in *struct {
			NFSeLojaQuery
			Body struct {
				Ligada bool `json:"ligada"`
			}
		}) (*httpapi.Corpo[ConfigNFSe], error) {
			loja, err := in.id()
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			resultado, err := s.DefinirIBSCBSProducao(ctx, loja, in.Body.Ligada)
			return httpapi.Ok(ctx, resultado, err)
		})

	huma.Register(api, reg("Configurações NFS-e", "definir-ibscbs-homologacao-nfse", http.MethodPut, "/fiscal/nfse/ibscbs-homologacao", "Ativar ou desativar o IBS/CBS apenas nas NFS-e de homologação da loja, para teste (somente o administrador, pelo navegador)", 0),
		func(ctx context.Context, in *struct {
			NFSeLojaQuery
			Body struct {
				Ligada bool `json:"ligada"`
			}
		}) (*httpapi.Corpo[ConfigNFSe], error) {
			loja, err := in.id()
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			resultado, err := s.DefinirIBSCBSHomologacao(ctx, loja, in.Body.Ligada)
			return httpapi.Ok(ctx, resultado, err)
		})

	huma.Register(api, reg("Configurações NFS-e", "definir-leiaute-102-nfse", http.MethodPut, "/fiscal/nfse/leiaute-102", "Ativar ou desativar o leiaute 1.02 da NFS-e na loja, um ambiente por vez (somente o administrador, pelo navegador)", 0),
		func(ctx context.Context, in *struct {
			NFSeLojaQuery
			Body struct {
				Producao bool `json:"producao" doc:"Verdadeiro: notas de produção; falso: de homologação"`
				Ligada   bool `json:"ligada"`
			}
		}) (*httpapi.Corpo[ConfigNFSe], error) {
			loja, err := in.id()
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			resultado, err := s.DefinirLeiaute102(ctx, loja, in.Body.Producao, in.Body.Ligada)
			return httpapi.Ok(ctx, resultado, err)
		})

	// Escolha do cIndOp/cClassTrib do IBS/CBS (X-12b)
	huma.Register(api, reg("Atividades de serviço", "listar-opcoes-ibscbs-nfse", http.MethodGet, "/fiscal/nfse/ibscbs/opcoes", "Combinações válidas de cIndOp e cClassTrib do IBS/CBS para um NBS", 0),
		func(ctx context.Context, in *struct {
			NBS  string `query:"nbs" doc:"NBS de 9 números"`
			Data string `query:"data" doc:"Data de referência AAAA-MM-DD (padrão: hoje); as combinações mudam com a vigência"`
		}) (*httpapi.Corpo[OpcoesIBSCBS], error) {
			resultado, err := s.OpcoesIBSCBS(ctx, in.NBS, in.Data)
			return httpapi.Ok(ctx, resultado, err)
		})

	// Atividades de serviço
	huma.Register(api, reg("Atividades de serviço", "listar-atividades-servico", http.MethodGet, "/fiscal/nfse/atividades", "Listar atividades de serviço", 0),
		func(ctx context.Context, in *httpapi.ListParams) (*httpapi.Corpo[httpapi.Page[AtividadeServico]], error) {
			resultado, err := s.ListarAtividades(ctx, *in)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("Atividades de serviço", "criar-atividade-servico", http.MethodPost, "/fiscal/nfse/atividades", "Criar atividade de serviço", 201),
		func(ctx context.Context, in *httpapi.Corpo[AtividadeServicoInput]) (*httpapi.Corpo[AtividadeServico], error) {
			resultado, err := s.SalvarAtividade(ctx, uuid.Nil, in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("Atividades de serviço", "obter-atividade-servico", http.MethodGet, "/fiscal/nfse/atividades/{id}", "Ver atividade de serviço", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[AtividadeServico], error) {
			resultado, err := s.ObterAtividade(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("Atividades de serviço", "atualizar-atividade-servico", http.MethodPut, "/fiscal/nfse/atividades/{id}", "Atualizar atividade de serviço", 0),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body AtividadeServicoInput
		}) (*httpapi.Corpo[AtividadeServico], error) {
			resultado, err := s.SalvarAtividade(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("Atividades de serviço", "excluir-atividade-servico", http.MethodDelete, "/fiscal/nfse/atividades/{id}", "Excluir atividade de serviço (se estiver em uso, desative)", 204),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Empty, error) {
			return &httpapi.Empty{}, httpapi.Err(ctx, s.ExcluirAtividade(ctx, uuid.MustParse(in.ID)))
		})

	// Notas de serviço
	const tag = "NFS-e"
	huma.Register(api, reg(tag, "listar-nfse", http.MethodGet, "/fiscal/nfse", "Listar notas de serviço", 0),
		func(ctx context.Context, in *FiltroNotasServico) (*httpapi.Corpo[PaginaNotasServico], error) {
			resultado, err := s.Listar(ctx, *in)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, idempotencia.Marcar(reg(tag, "criar-nfse", http.MethodPost, "/fiscal/nfse", "Criar a nota de serviço em rascunho (calcula os totais; não transmite)", 201)),
		func(ctx context.Context, in *httpapi.Corpo[NotaServicoInput]) (*httpapi.Corpo[NotaServico], error) {
			resultado, err := s.Criar(ctx, in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(tag, "calcular-nfse", http.MethodPost, "/fiscal/nfse/calcular", "Calcular totais e conferir pendências sem gravar", 0),
		func(ctx context.Context, in *httpapi.Corpo[NotaServicoInput]) (*httpapi.Corpo[NotaServico], error) {
			resultado, err := s.Calcular(ctx, in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(tag, "excluir-nfse", http.MethodPost, "/fiscal/nfse/excluir", "Excluir rascunhos e notas reprovadas (notas enviadas não são excluídas)", 0),
		func(ctx context.Context, in *struct {
			Body struct {
				IDs []uuid.UUID `json:"ids" minItems:"1" maxItems:"500"`
			}
		}) (*httpapi.Corpo[NotasServicoAfetadas], error) {
			n, err := s.Excluir(ctx, in.Body.IDs)
			return httpapi.Ok(ctx, NotasServicoAfetadas{n}, err)
		})
	huma.Register(api, reg(tag, "de-venda-nfse", http.MethodPost, "/fiscal/nfse/de-venda", "Gerar o rascunho da NFS-e a partir dos serviços de uma venda", 201),
		func(ctx context.Context, in *httpapi.Corpo[struct {
			PedidoID uuid.UUID `json:"pedido_id"`
		}]) (*httpapi.Corpo[NotaServico], error) {
			resultado, err := s.GerarDeVenda(ctx, in.Body.PedidoID)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(tag, "nota-do-recebimento", http.MethodGet, "/financeiro/contas-a-receber/{id}/nota-servico", "Ver a nota de serviço de uma conta a receber (ou a origem da qual seria gerada)", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[NotaDoRecebimento], error) {
			resultado, err := s.NotaDoRecebimento(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(tag, "emitir-nfse-de-recebimento", http.MethodPost, "/financeiro/contas-a-receber/{id}/nota-servico", "Emitir nota de serviço a partir de uma conta a receber: cria o rascunho da NFS-e (ou devolve o que já existe)", 200),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[NotaDoRecebimento], error) {
			resultado, err := s.EmitirDeRecebimento(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(tag, "obter-nfse", http.MethodGet, "/fiscal/nfse/{id}", "Ver nota de serviço", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[NotaServico], error) {
			resultado, err := s.Obter(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(tag, "atualizar-nfse", http.MethodPut, "/fiscal/nfse/{id}", "Atualizar o rascunho ou a nota reprovada (substitui todos os dados)", 0),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body NotaServicoInput
		}) (*httpapi.Corpo[NotaServico], error) {
			resultado, err := s.Atualizar(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(tag, "duplicar-nfse", http.MethodPost, "/fiscal/nfse/{id}/duplicar", "Duplicar: cria um rascunho novo a partir da nota", 201),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[NotaServico], error) {
			resultado, err := s.Duplicar(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(tag, "eventos-nfse", http.MethodGet, "/fiscal/nfse/{id}/eventos", "Histórico da nota", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.ListaOut[[]audit.Evento], error) {
			return httpapi.ComTeto(ctx, func(ctx context.Context) ([]audit.Evento, error) { return s.Eventos(ctx, uuid.MustParse(in.ID)) })
		})
	huma.Register(api, reg(tag, "emitir-nfse", http.MethodPost, "/fiscal/nfse/{id}/emitir", "Emitir a NFS-e pela Sefin Nacional (a resposta traz a situação final: aprovada, reprovada ou enviando, se o resultado for incerto)", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[NotaServico], error) {
			resultado, err := s.Emitir(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(tag, "consultar-nfse", http.MethodPost, "/fiscal/nfse/{id}/consultar", "Consultar a situação da nota na Sefin Nacional", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[NotaServico], error) {
			resultado, err := s.Consultar(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(tag, "cancelar-nfse", http.MethodPost, "/fiscal/nfse/{id}/cancelar", "Cancelar a NFS-e aprovada", 0),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body CancelamentoServicoInput
		}) (*httpapi.Corpo[NotaServico], error) {
			resultado, err := s.Cancelar(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(tag, "substituir-nfse", http.MethodPost, "/fiscal/nfse/{id}/substituir", "Substituir a NFS-e aprovada: cria o rascunho da nota substituta (nada é transmitido até emitir)", 201),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body SubstituicaoInput
		}) (*httpapi.Corpo[NotaServico], error) {
			resultado, err := s.Substituir(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	const pdfLote, zipLote = notas.MIMEPDF, "application/zip"
	huma.Register(api, httpapi.SemGuardaPlano(httpapi.OperacaoArquivo(reg(tag, "imprimir-nfse-em-lote", http.MethodPost, "/fiscal/nfse/danfse/pdf", "Imprimir o DANFSe das notas selecionadas em um único PDF (até 50)", 0), pdfLote, "Arquivo PDF")),
		func(ctx context.Context, in *struct {
			Body struct {
				IDs []uuid.UUID `json:"ids" minItems:"1" maxItems:"50"`
			}
		}) (*httpapi.ArquivoOut, error) {
			b, nome, err := s.DANFSeLote(ctx, in.Body.IDs)
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			return httpapi.Arquivo(pdfLote, nome, b), nil
		})
	huma.Register(api, httpapi.SemGuardaPlano(httpapi.OperacaoArquivo(reg(tag, "exportar-xmls-nfse", http.MethodPost, "/fiscal/nfse/xmls", "Exportar os XMLs das notas selecionadas (ZIP, até 500)", 0), zipLote, "Arquivo ZIP dos XMLs")),
		func(ctx context.Context, in *struct {
			Motivo string `header:"X-Motivo-Exportacao" maxLength:"3605"`
			Body   struct {
				IDs []uuid.UUID `json:"ids" minItems:"1" maxItems:"500"`
			}
		}) (*httpapi.ArquivoOut, error) {
			b, nome, err := s.ExportarXMLs(ctx, in.Body.IDs, aprovacao.PedidoSaida{Motivo: in.Motivo})
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			return httpapi.Arquivo(zipLote, nome, b), nil
		})
	huma.Register(api, httpapi.SemGuardaPlano(reg(tag, "pedir-exportacao-xmls-nfse", http.MethodPost, "/fiscal/nfse/xmls/aprovacao", "Solicitar autorização para exportar os XMLs", 204)),
		func(ctx context.Context, in *struct {
			Body struct {
				Motivo  string `json:"motivo" minLength:"1" maxLength:"300"`
				Receita struct {
					IDs []uuid.UUID `json:"ids" minItems:"1" maxItems:"500"`
				} `json:"receita"`
			}
		}) (*struct{}, error) {
			_, _, err := s.ExportarXMLs(ctx, in.Body.Receita.IDs, aprovacao.PedidoSaida{Motivo: in.Body.Motivo, Pedir: true})
			return nil, httpapi.Err(ctx, err)
		})
	huma.Register(api, reg(tag, "xml-nfse", http.MethodGet, "/fiscal/nfse/{id}/xml", "Baixar o XML da NFS-e (ou da DPS enviada)", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.FileOutput, error) {
			b, nome, err := s.XML(ctx, uuid.MustParse(in.ID))
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			return &httpapi.FileOutput{ContentType: "application/xml", ContentDisposition: httpapi.Disposicao("attachment", nome), Body: b}, nil
		})
	huma.Register(api, reg(tag, "danfse-nfse", http.MethodGet, "/fiscal/nfse/{id}/danfse", "DANFSe em HTML, pronto para imprimir", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.FileOutput, error) {
			b, nome, err := s.DANFSe(ctx, uuid.MustParse(in.ID))
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			return &httpapi.FileOutput{ContentType: "text/html; charset=utf-8", ContentDisposition: httpapi.Disposicao("inline", nome), Body: b}, nil
		})
	huma.Register(api, reg(tag, "email-nfse", http.MethodPost, "/fiscal/nfse/{id}/email", "Enviar a NFS-e aprovada ao tomador por e-mail, com o PDF do DANFSe e o XML (fica registrado nos envios da nota)", 0),
		func(ctx context.Context, in *emailNFSeIn) (*httpapi.Corpo[notas.EnvioNota], error) {
			resultado, err := s.EnviarEmail(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(tag, "envios-nfse", http.MethodGet, "/fiscal/nfse/{id}/envios", "Envios (e-mail) da NFS-e", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[[]notas.EnvioNota], error) {
			resultado, err := s.Envios(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(tag, "enviar-link-nfse", http.MethodPost, "/fiscal/nfse/{id}/link/envio", "Preparar o envio por WhatsApp: devolve o link público do DANFSe, renova a validade e registra no histórico (não envia mensagem)", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[linkpublico.LinkPublico], error) {
			resultado, err := s.EnviarLink(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, resultado, err)
		})
	// Link público do DANFSe (sem login): o token resolve a empresa.
	huma.Register(api, httpapi.OperacaoArquivo(huma.Operation{OperationID: "danfse-pdf-publico", Method: http.MethodGet, Path: "/publico/nfse/{token}/danfse", Summary: "DANFSe em PDF pelo link público da NFS-e", Tags: []string{"Fiscal: link público"}}, notas.MIMEPDF, "Arquivo PDF do DANFSe"),
		func(ctx context.Context, in *httpapi.TokenLink) (*httpapi.ArquivoOut, error) {
			b, nome, err := s.DANFSePorToken(ctx, in.Token)
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			out := httpapi.Arquivo(notas.MIMEPDF, nome, b)
			out.ContentDisposition = httpapi.Disposicao("inline", nome)
			out.NoSniff, out.Robots, out.ReferrerPolicy = "nosniff", "noindex", "no-referrer"
			return out, nil
		})
}

type emailNFSeIn struct {
	httpapi.IDPath
	Body notas.EnvioEmailInput
}
