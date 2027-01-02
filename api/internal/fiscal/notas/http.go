package notas

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/idempotencia"
	"nitrous/api/internal/platform/perms"
)

type FiscalLojaQuery struct {
	LojaID string `query:"loja_id" doc:"Padrão: loja atual"`
}

func (q FiscalLojaQuery) id() (uuid.UUID, error) { return perms.ParseLojaFiltro(q.LojaID) }

type idsIn struct {
	Body struct {
		IDs []uuid.UUID `json:"ids" minItems:"1" maxItems:"500"`
	}
}

type NotasAfetadas struct {
	Afetadas int `json:"afetadas"`
}

type ArquivosXMLIn struct {
	RawBody huma.MultipartFormFiles[struct {
		Arquivos []huma.FormFile `form:"arquivos" required:"true" doc:"Até 50 arquivos .xml de até 5 MB"`
	}]
}

func lerArquivos(in ArquivosXMLIn) ([]ArquivoXML, error) {
	var out []ArquivoXML
	for _, f := range in.RawBody.Data().Arquivos {
		b, err := httpapi.LerUpload(f, MaxTamanhoXML)
		if err != nil {
			return nil, err
		}
		out = append(out, ArquivoXML{Nome: f.Filename, Conteudo: b})
	}
	return out, nil
}

func (s *Service) Register(api huma.API) {
	s.registrarEmpresa(api)
	s.registrarHomologacao(api)
	s.registrarMDFe(api)
	huma.Register(api, huma.Operation{OperationID: "consultar-cadastro-sefaz", Method: http.MethodPost, Path: "/clientes/consulta-cadastro-sefaz", Summary: "Consultar cadastro do cliente na SEFAZ", Tags: []string{"Cadastros: Clientes"}, Security: httpapi.Bearer, Metadata: map[string]any{httpapi.MetaSemGuardaPlano: true}}, func(ctx context.Context, in *httpapi.Corpo[ConsultaCadastroFiscalInput]) (*httpapi.Corpo[ConsultaCadastroFiscal], error) {
		resultado, err := s.ConsultarCadastroSEFAZ(ctx, in.Body)
		return httpapi.Ok(ctx, resultado, err)
	})
	sec := httpapi.Bearer
	reg := func(tag, id, method, path, summary string, status int) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: path, Summary: summary, Tags: []string{"Fiscal: " + tag}, Security: sec, DefaultStatus: status}
	}

	// Configurações e certificado
	for _, m := range []struct {
		modelo                int
		tag, id, base, resumo string
	}{
		{NFCe, "NFC-e", "listar-contingencias", "nfce", "NFC-e em contingência pendentes na loja atual"},
		{NFe, "NF-e", "listar-contingencias-nfe", "nfe", "NF-e que exigem ação na loja atual: tentativa normal sem conclusão ou autorizada junto com a do servidor reserva"},
	} {
		huma.Register(api, reg(m.tag, m.id, http.MethodGet, "/fiscal/"+m.base+"/contingencias", m.resumo, 0), func(ctx context.Context, in *FiltroContingencias) (*httpapi.Corpo[FilaContingencia], error) {
			resultado, err := s.Contingencias(ctx, m.modelo, *in)
			return httpapi.Ok(ctx, resultado, err)
		})
	}
	huma.Register(api, reg("Configurações", "obter-config-fiscal", http.MethodGet, "/fiscal/config", "Dados fiscais, numeração, ambiente e CSC da loja (o CSC nunca é devolvido)", 0),
		func(ctx context.Context, in *FiscalLojaQuery) (*httpapi.Corpo[FiscalConfig], error) {
			loja, err := in.id()
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			resultado, err := s.ObterConfig(ctx, loja)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("Configurações", "salvar-config-fiscal", http.MethodPut, "/fiscal/config", "Salvar os dados e as configurações fiscais da loja", 0),
		func(ctx context.Context, in *struct {
			FiscalLojaQuery
			Body FiscalConfigInput
		}) (*httpapi.Corpo[FiscalConfig], error) {
			loja, err := in.id()
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			resultado, err := s.SalvarConfig(ctx, loja, in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("Configurações", "obter-recursos-nfe", http.MethodGet, "/fiscal/recursos-nfe", "Chaves da empresa para veículo e retenções na NF-e e para as «Regras por NCM»", 0),
		func(ctx context.Context, _ *struct{}) (*httpapi.Corpo[RecursosNFe], error) {
			resultado, err := s.RecursosNFe(ctx)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("Configurações", "salvar-recursos-nfe", http.MethodPut, "/fiscal/recursos-nfe", "Ativar ou desativar esses recursos (somente o administrador, pelo navegador)", 0),
		func(ctx context.Context, in *httpapi.Corpo[RecursosNFeEntrada]) (*httpapi.Corpo[RecursosNFe], error) {
			resultado, err := s.SalvarRecursosNFe(ctx, in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("Configurações", "salvar-numeracao-producao", http.MethodPut, "/fiscal/numeracao-producao", "Gravar a série e o próximo número de Produção da NF-e e da NFC-e, sem trocar o ambiente", 0),
		func(ctx context.Context, in *struct {
			FiscalLojaQuery
			Body NumeracaoProducaoInput
		}) (*httpapi.Corpo[FiscalConfig], error) {
			loja, err := in.id()
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			resultado, err := s.SalvarNumeracaoProducao(ctx, loja, in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("Certificado digital", "enviar-certificado", http.MethodPut, "/fiscal/certificado", "Enviar o certificado A1 da loja (armazenado cifrado; arquivo e senha nunca são devolvidos)", 0),
		func(ctx context.Context, in *struct {
			FiscalLojaQuery
			Body CertificadoInput
		}) (*httpapi.Corpo[CertificadoFiscal], error) {
			loja, err := in.id()
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			resultado, err := s.EnviarCertificado(ctx, loja, in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("Certificado digital", "remover-certificado", http.MethodDelete, "/fiscal/certificado", "Remover o certificado da loja (não há backup)", 204),
		func(ctx context.Context, in *struct {
			FiscalLojaQuery
			httpapi.VersaoQuery
		}) (*httpapi.VersaoHeader, error) {
			loja, err := in.id()
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			atualizado, err := s.RemoverCertificado(ctx, loja, in.VersaoEsperada())
			out := httpapi.HeaderVersao(atualizado)
			return &out, httpapi.Err(ctx, err)
		})

	// Grupos de tributação
	huma.Register(api, reg("Tributações", "listar-tributacoes", http.MethodGet, "/fiscal/tributacoes", "Listar grupos de tributação", 0),
		func(ctx context.Context, in *httpapi.ListParams) (*httpapi.Corpo[httpapi.Page[GrupoTributacao]], error) {
			resultado, err := s.ListarGrupos(ctx, *in)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("Tributações", "criar-tributacao", http.MethodPost, "/fiscal/tributacoes", "Criar grupo de tributação", 201),
		func(ctx context.Context, in *httpapi.Corpo[GrupoTributacaoInput]) (*httpapi.Corpo[GrupoTributacao], error) {
			resultado, err := s.SalvarGrupo(ctx, uuid.Nil, in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("Tributações", "obter-tributacao", http.MethodGet, "/fiscal/tributacoes/{id}", "Ver grupo de tributação", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[GrupoTributacao], error) {
			resultado, err := s.ObterGrupo(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("Tributações", "atualizar-tributacao", http.MethodPut, "/fiscal/tributacoes/{id}", "Atualizar grupo de tributação", 0),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body GrupoTributacaoInput
		}) (*httpapi.Corpo[GrupoTributacao], error) {
			resultado, err := s.SalvarGrupo(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("Tributações", "excluir-tributacao", http.MethodDelete, "/fiscal/tributacoes/{id}", "Excluir grupo de tributação (não pode estar em uso)", 204),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Empty, error) {
			return &httpapi.Empty{}, httpapi.Err(ctx, s.ExcluirGrupo(ctx, uuid.MustParse(in.ID)))
		})

	// Textos de e-mail das notas (nota-55)
	huma.Register(api, reg("Configurações", "listar-modelos-email-fiscal", http.MethodGet, "/fiscal/modelos-email", "Textos de e-mail da NF-e/NFC-e e da NFS-e", 0),
		func(ctx context.Context, _ *struct{}) (*httpapi.Corpo[[]ModeloEmailNota], error) {
			resultado, err := s.ListarModelosEmail(ctx)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("Configurações", "salvar-modelo-email-fiscal", http.MethodPut, "/fiscal/modelos-email/{modelo}", "Editar o texto de e-mail da NF-e/NFC-e (nfe) ou da NFS-e (nfse)", 0),
		func(ctx context.Context, in *struct {
			Modelo string `path:"modelo"`
			Body   ModeloEmailNotaInput
		}) (*httpapi.Corpo[ModeloEmailNota], error) {
			resultado, err := s.SalvarModeloEmail(ctx, in.Modelo, in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})

	// Regras por NCM (nota-55)
	huma.Register(api, reg("Tributações", "listar-regras-ncm", http.MethodGet, "/fiscal/regras-ncm", "Listar as regras fiscais por NCM", 0),
		func(ctx context.Context, in *httpapi.ListParams) (*httpapi.Corpo[httpapi.Page[RegraNCM]], error) {
			resultado, err := s.ListarRegrasNCM(ctx, *in)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("Tributações", "criar-regra-ncm", http.MethodPost, "/fiscal/regras-ncm", "Criar regra fiscal por NCM", 201),
		func(ctx context.Context, in *httpapi.Corpo[RegraNCMInput]) (*httpapi.Corpo[RegraNCM], error) {
			resultado, err := s.SalvarRegraNCM(ctx, uuid.Nil, in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("Tributações", "obter-regra-ncm", http.MethodGet, "/fiscal/regras-ncm/{id}", "Ver regra fiscal por NCM", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[RegraNCM], error) {
			resultado, err := s.ObterRegraNCM(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("Tributações", "atualizar-regra-ncm", http.MethodPut, "/fiscal/regras-ncm/{id}", "Atualizar regra fiscal por NCM", 0),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body RegraNCMInput
		}) (*httpapi.Corpo[RegraNCM], error) {
			resultado, err := s.SalvarRegraNCM(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("Tributações", "excluir-regra-ncm", http.MethodDelete, "/fiscal/regras-ncm/{id}", "Excluir regra fiscal por NCM", 204),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Empty, error) {
			return &httpapi.Empty{}, httpapi.Err(ctx, s.ExcluirRegraNCM(ctx, uuid.MustParse(in.ID)))
		})

	// Intermediadores (CV-02)
	huma.Register(api, reg("Intermediadores", "listar-intermediadores", http.MethodGet, "/fiscal/intermediadores", "Listar intermediadores da transação (marketplace, plataforma de delivery)", 0),
		func(ctx context.Context, in *httpapi.ListParams) (*httpapi.Corpo[httpapi.Page[Intermediador]], error) {
			resultado, err := s.ListarIntermediadores(ctx, *in)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("Intermediadores", "criar-intermediador", http.MethodPost, "/fiscal/intermediadores", "Criar intermediador", 201),
		func(ctx context.Context, in *httpapi.Corpo[IntermediadorInput]) (*httpapi.Corpo[Intermediador], error) {
			resultado, err := s.SalvarIntermediador(ctx, uuid.Nil, in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("Intermediadores", "obter-intermediador", http.MethodGet, "/fiscal/intermediadores/{id}", "Ver intermediador", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[Intermediador], error) {
			resultado, err := s.ObterIntermediador(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("Intermediadores", "atualizar-intermediador", http.MethodPut, "/fiscal/intermediadores/{id}", "Atualizar intermediador", 0),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body IntermediadorInput
		}) (*httpapi.Corpo[Intermediador], error) {
			resultado, err := s.SalvarIntermediador(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("Intermediadores", "excluir-intermediador", http.MethodDelete, "/fiscal/intermediadores/{id}", "Excluir intermediador (não pode estar em nota)", 204),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Empty, error) {
			return &httpapi.Empty{}, httpapi.Err(ctx, s.ExcluirIntermediador(ctx, uuid.MustParse(in.ID)))
		})

	// Transações de pagamento para o vínculo YC (X-36)
	huma.Register(api, reg("Transações de pagamento", "listar-transacoes-pagamento", http.MethodGet, "/fiscal/transacoes-pagamento", "Listar transações de pagamento iniciadas antes da nota (vínculo YC da NF-e e da NFC-e)", 0),
		func(ctx context.Context, in *FiltroTransacoesPagamento) (*httpapi.Corpo[httpapi.Page[TransacaoPagamento]], error) {
			resultado, err := s.ListarTransacoesPagamento(ctx, *in)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("Transações de pagamento", "criar-transacao-pagamento", http.MethodPost, "/fiscal/transacoes-pagamento", "Registrar transação de pagamento (Pix, boleto, TED) para vincular à nota", 201),
		func(ctx context.Context, in *httpapi.Corpo[TransacaoPagamentoInput]) (*httpapi.Corpo[TransacaoPagamento], error) {
			resultado, err := s.CriarTransacaoPagamento(ctx, in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("Transações de pagamento", "listar-pix-inter-pagos", http.MethodGet, "/fiscal/transacoes-pagamento/pix-inter", "Cobranças Pix do Banco Inter já pagas e ainda sem transação, para escolher no cadastro (preenche txid, meio, valor e base do PSP)", 0),
		func(ctx context.Context, in *FiscalLojaQuery) (*httpapi.Corpo[PixInterPagos], error) {
			loja, err := in.id()
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			resultado, err := s.ListarPixInterPagos(ctx, loja)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("Transações de pagamento", "prontidao-vinculo-pagamento", http.MethodGet, "/fiscal/vinculo-pagamento/prontidao", "«Pronto para 14/12»: esquemas embutidos, chave da loja e cadastro de transações do vínculo de pagamento (não ativa nenhum recurso)", 0),
		func(ctx context.Context, in *FiscalLojaQuery) (*httpapi.Corpo[ProntidaoVinculoPagamento], error) {
			loja, err := in.id()
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			resultado, err := s.ProntidaoVinculoPagamento(ctx, loja)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("Transações de pagamento", "excluir-transacao-pagamento", http.MethodDelete, "/fiscal/transacoes-pagamento/{id}", "Excluir transação de pagamento (não pode estar em nota)", 204),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Empty, error) {
			return &httpapi.Empty{}, httpapi.Err(ctx, s.ExcluirTransacaoPagamento(ctx, uuid.MustParse(in.ID)))
		})

	// Naturezas de operação
	huma.Register(api, reg("Naturezas de operação", "listar-naturezas", http.MethodGet, "/fiscal/naturezas", "Listar naturezas de operação", 0),
		func(ctx context.Context, in *FiltroNaturezas) (*httpapi.Corpo[httpapi.Page[NaturezaOperacao]], error) {
			resultado, err := s.ListarNaturezas(ctx, *in)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("Naturezas de operação", "criar-natureza", http.MethodPost, "/fiscal/naturezas", "Criar natureza de operação", 201),
		func(ctx context.Context, in *httpapi.Corpo[NaturezaOperacaoInput]) (*httpapi.Corpo[NaturezaOperacao], error) {
			resultado, err := s.SalvarNatureza(ctx, uuid.Nil, in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("Naturezas de operação", "obter-natureza", http.MethodGet, "/fiscal/naturezas/{id}", "Ver natureza de operação", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[NaturezaOperacao], error) {
			resultado, err := s.ObterNatureza(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("Naturezas de operação", "atualizar-natureza", http.MethodPut, "/fiscal/naturezas/{id}", "Atualizar natureza de operação", 0),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body NaturezaOperacaoInput
		}) (*httpapi.Corpo[NaturezaOperacao], error) {
			resultado, err := s.SalvarNatureza(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("Naturezas de operação", "excluir-natureza", http.MethodDelete, "/fiscal/naturezas/{id}", "Excluir natureza de operação (não pode estar em uso)", 204),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Empty, error) {
			return &httpapi.Empty{}, httpapi.Err(ctx, s.ExcluirNatureza(ctx, uuid.MustParse(in.ID)))
		})

	huma.Register(api, reg("IBS e CBS", "explicar-ibscbs", http.MethodPost, "/fiscal/ibscbs/explicar", "Explicar o cálculo do IBS e da CBS de um item (memória de cálculo e fundamentação), sem gravar nada", 0),
		func(ctx context.Context, in *httpapi.Corpo[ExplicarIBSCBSInput]) (*httpapi.Corpo[ExplicacaoIBSCBS], error) {
			resultado, err := s.ExplicarIBSCBS(ctx, in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})

	huma.Register(api, reg("Rejeições da SEFAZ", "explicar-rejeicao-sefaz", http.MethodGet, "/fiscal/rejeicoes/{cstat}", "Explicar um código de rejeição da SEFAZ (NF-e e NFC-e): causa, como corrigir e se vale tentar novamente", 0),
		func(ctx context.Context, in *struct {
			CStat int `path:"cstat" minimum:"0" maximum:"999" doc:"Código de retorno (cStat) da SEFAZ"`
		}) (*httpapi.Corpo[ResultadoRejeicaoSefaz], error) {
			resultado, err := s.ExplicarRejeicao(ctx, in.CStat)
			return httpapi.Ok(ctx, resultado, err)
		})

	// NF-e (55) e NFC-e (65): o mesmo service, com o modelo fixo no caminho.
	for _, modelo := range []int{NFe, NFCe} {
		modelo := modelo
		base := map[int]string{NFe: "/fiscal/nfe", NFCe: "/fiscal/nfce"}[modelo]
		sufixo := map[int]string{NFe: "nfe", NFCe: "nfce"}[modelo]
		tag := nomeModelo(modelo)
		huma.Register(api, reg(tag, "listar-"+sufixo, http.MethodGet, base, "Listar "+tag, 0),
			func(ctx context.Context, in *FiltroNotas) (*httpapi.Corpo[PaginaNotasFiscais], error) {
				resultado, err := s.Listar(ctx, modelo, *in)
				return httpapi.Ok(ctx, resultado, err)
			})
		huma.Register(api, idempotencia.Marcar(reg(tag, "criar-"+sufixo, http.MethodPost, base, "Criar "+tag+" em rascunho (calcula os impostos; não transmite)", 201)),
			func(ctx context.Context, in *httpapi.Corpo[NotaInput]) (*httpapi.Corpo[NotaFiscal], error) {
				resultado, err := s.Criar(ctx, modelo, in.Body)
				return httpapi.Ok(ctx, resultado, err)
			})
		huma.Register(api, reg(tag, "calcular-"+sufixo, http.MethodPost, base+"/calcular", "Calcular impostos e totais sem gravar", 0),
			func(ctx context.Context, in *httpapi.Corpo[NotaInput]) (*httpapi.Corpo[NotaFiscal], error) {
				resultado, err := s.Calcular(ctx, modelo, in.Body)
				return httpapi.Ok(ctx, resultado, err)
			})
		huma.Register(api, reg(tag, "excluir-"+sufixo, http.MethodPost, base+"/excluir", "Excluir rascunhos (notas emitidas não são excluídas)", 0),
			func(ctx context.Context, in *idsIn) (*httpapi.Corpo[NotasAfetadas], error) {
				n, err := s.Excluir(ctx, modelo, in.Body.IDs)
				return httpapi.Ok(ctx, NotasAfetadas{n}, err)
			})
		huma.Register(api, reg(tag, "obter-"+sufixo, http.MethodGet, base+"/{id}", "Ver "+tag, 0),
			func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[NotaFiscal], error) {
				resultado, err := s.Obter(ctx, modelo, uuid.MustParse(in.ID))
				return httpapi.Ok(ctx, resultado, err)
			})
		huma.Register(api, reg(tag, "atualizar-"+sufixo, http.MethodPut, base+"/{id}", "Atualizar o rascunho (substitui todos os dados)", 0),
			func(ctx context.Context, in *struct {
				httpapi.IDPath
				Body NotaInput
			}) (*httpapi.Corpo[NotaFiscal], error) {
				resultado, err := s.Atualizar(ctx, modelo, uuid.MustParse(in.ID), in.Body)
				return httpapi.Ok(ctx, resultado, err)
			})
		huma.Register(api, reg(tag, "duplicar-"+sufixo, http.MethodPost, base+"/{id}/duplicar", "Duplicar: cria um rascunho novo a partir da nota", 201),
			func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[NotaFiscal], error) {
				resultado, err := s.Duplicar(ctx, modelo, uuid.MustParse(in.ID))
				return httpapi.Ok(ctx, resultado, err)
			})
		huma.Register(api, reg(tag, "financeiro-"+sufixo, http.MethodGet, base+"/{id}/financeiro", "Situação da nota no Financeiro: contas geradas (ou as da venda de origem) e se é possível gerá-las", 0),
			func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[NotaFinanceiro], error) {
				resultado, err := s.FinanceiroDaNota(ctx, modelo, uuid.MustParse(in.ID))
				return httpapi.Ok(ctx, resultado, err)
			})
		huma.Register(api, reg(tag, "gerar-financeiro-"+sufixo, http.MethodPost, base+"/{id}/financeiro", "Gerar financeiro: lança as contas da nota avulsa pelos pagamentos (a receber na saída, a pagar na entrada); a repetição ajusta apenas o que foi alterado", 0),
			func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[NotaFinanceiro], error) {
				resultado, err := s.GerarFinanceiro(ctx, modelo, uuid.MustParse(in.ID))
				return httpapi.Ok(ctx, resultado, err)
			})
		huma.Register(api, reg(tag, "eventos-"+sufixo, http.MethodGet, base+"/{id}/eventos", "Histórico da nota", 0),
			func(ctx context.Context, in *httpapi.IDPath) (*httpapi.ListaOut[[]audit.Evento], error) {
				return httpapi.ComTeto(ctx, func(ctx context.Context) ([]audit.Evento, error) {
					return s.Eventos(ctx, modelo, uuid.MustParse(in.ID))
				})
			})
		huma.Register(api, reg(tag, "xml-"+sufixo, http.MethodGet, base+"/{id}/xml", "Baixar o XML (notas emitidas ou importadas)", 0),
			func(ctx context.Context, in *httpapi.IDPath) (*httpapi.FileOutput, error) {
				b, nome, err := s.XML(ctx, modelo, uuid.MustParse(in.ID))
				if err != nil {
					return nil, httpapi.Err(ctx, err)
				}
				return &httpapi.FileOutput{ContentType: "application/xml", ContentDisposition: httpapi.Disposicao("attachment", nome), Body: b}, nil
			})
		huma.Register(api, reg(tag, "de-venda-"+sufixo, http.MethodPost, base+"/de-venda", "Gerar o rascunho a partir de uma venda", 201),
			func(ctx context.Context, in *httpapi.Corpo[struct {
				PedidoID uuid.UUID `json:"pedido_id"`
			}]) (*httpapi.Corpo[NotaFiscal], error) {
				resultado, err := s.GerarDeVenda(ctx, modelo, in.Body.PedidoID)
				return httpapi.Ok(ctx, resultado, err)
			})
		o := reg(tag, "importar-xml-"+sufixo, http.MethodPost, base+"/importar-xml", "Importar XMLs de notas emitidas em outro sistema (até 50 arquivos de 5 MB)", 0)
		o.MaxBodyBytes = 64 << 20
		huma.Register(api, o, func(ctx context.Context, in *struct {
			ArquivosXMLIn
			Notas           bool `query:"notas" default:"true"`
			Clientes        bool `query:"clientes" default:"true"`
			Produtos        bool `query:"produtos" default:"true"`
			Fornecedores    bool `query:"fornecedores" default:"true"`
			Transportadoras bool `query:"transportadoras" default:"true"`
		}) (*httpapi.Corpo[ImportacaoResultado], error) {
			arqs, err := lerArquivos(in.ArquivosXMLIn)
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			resultado, err := s.ImportarXML(ctx, arqs, ImportacaoOpcoes{Notas: in.Notas, Clientes: in.Clientes, Produtos: in.Produtos, Fornecedores: in.Fornecedores, Transportadoras: in.Transportadoras})
			return httpapi.Ok(ctx, resultado, err)
		})
		_ = sufixo
	}
	huma.Register(api, reg("NF-e", "de-transferencia-nfe", http.MethodPost, "/fiscal/nfe/de-transferencia", "Gerar o rascunho da NF-e de uma transferência entre lojas", 201),
		func(ctx context.Context, in *httpapi.Corpo[struct {
			TransferenciaID uuid.UUID `json:"transferencia_id"`
		}]) (*httpapi.Corpo[NotaFiscal], error) {
			resultado, err := s.GerarDeTransferencia(ctx, in.Body.TransferenciaID)
			return httpapi.Ok(ctx, resultado, err)
		})

	huma.Register(api, reg("NF-e", "de-devolucao-nfe", http.MethodPost, "/fiscal/nfe/de-devolucao", "Gerar o rascunho da NF-e de uma devolução registrada", 0),
		func(ctx context.Context, in *httpapi.Corpo[GerarNFeDevolucaoInput]) (*httpapi.Corpo[NotaFiscal], error) {
			resultado, err := s.GerarDeDevolucao(ctx, in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})

	// Notas de compras
	huma.Register(api, reg("Notas de compras", "listar-notas-compras", http.MethodGet, "/fiscal/notas-compras", "Listar notas de compras (XML de fornecedores)", 0),
		func(ctx context.Context, in *FiltroNotasCompras) (*httpapi.Corpo[PaginaNotasCompras], error) {
			resultado, err := s.ListarNotasCompras(ctx, *in)
			return httpapi.Ok(ctx, resultado, err)
		})
	oc := reg("Notas de compras", "importar-notas-compras", http.MethodPost, "/fiscal/notas-compras/importar-xml", "Importar XMLs de NF-e de fornecedores (até 50 arquivos de 5 MB)", 0)
	oc.MaxBodyBytes = 64 << 20
	huma.Register(api, oc, func(ctx context.Context, in *ArquivosXMLIn) (*httpapi.Corpo[ImportacaoResultado], error) {
		arqs, err := lerArquivos(*in)
		if err != nil {
			return nil, httpapi.Err(ctx, err)
		}
		resultado, err := s.ImportarNotasCompras(ctx, arqs)
		return httpapi.Ok(ctx, resultado, err)
	})
	s.registrarEntradaXML(api, sec)
	huma.Register(api, reg("Notas de compras", "obter-nota-compra", http.MethodGet, "/fiscal/notas-compras/{id}", "Ver nota de compra", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[NotaCompra], error) {
			resultado, err := s.ObterNotaCompra(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("Notas de compras", "xml-nota-compra", http.MethodGet, "/fiscal/notas-compras/{id}/xml", "Baixar o XML da nota de compra", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.FileOutput, error) {
			b, nome, err := s.XMLNotaCompra(ctx, uuid.MustParse(in.ID))
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			return &httpapi.FileOutput{ContentType: "application/xml", ContentDisposition: httpapi.Disposicao("attachment", nome), Body: b}, nil
		})
	danfeCompra := httpapi.OperacaoArquivo(reg("Notas de compras", "danfe-pdf-nota-compra", http.MethodGet, "/fiscal/notas-compras/{id}/danfe/pdf", "Imprimir o DANFE do fornecedor, gerado a partir do XML", 0), MIMEPDF, "Arquivo PDF do DANFE")
	// o service exige as duas: a tabela derivada só guardaria a primeira, e a tela de acesso diria menos do que o servidor pede
	danfeCompra.Metadata = acesso.Declarar(danfeCompra.Metadata, "fiscal.compras.ver&fiscal.notas.ver")
	huma.Register(api, danfeCompra,
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.ArquivoOut, error) {
			resultado, err := s.DanfeCompraPDF(ctx, uuid.MustParse(in.ID))
			return respostaDanfePDF(ctx, resultado, err)
		})
	huma.Register(api, reg("Notas de compras", "consultar-compras-sefaz", http.MethodPost, "/fiscal/notas-compras/consultar-sefaz", "Consultar notas emitidas contra o CNPJ da loja", 0), func(ctx context.Context, in *struct{}) (*httpapi.Corpo[ResultadoDistribuicao], error) {
		resultado, err := s.ConsultarComprasSEFAZ(ctx)
		return httpapi.Ok(ctx, resultado, err)
	})
	huma.Register(api, reg("Notas de compras", "consulta-automatica-compras", http.MethodGet, "/fiscal/notas-compras/consulta-automatica", "Situação da consulta automática das notas de compras da loja atual", 0), func(ctx context.Context, in *struct{}) (*httpapi.Corpo[ConsultaAutomatica], error) {
		resultado, err := s.ConsultaAutomaticaCompras(ctx)
		return httpapi.Ok(ctx, resultado, err)
	})
	huma.Register(api, reg("Notas de compras", "rodar-consulta-automatica-compras", http.MethodPost, "/fiscal/notas-compras/consulta-automatica/rodar", "Executar agora a consulta automática da loja atual (somente com o emissor simulado, para testes)", 0), func(ctx context.Context, in *struct{}) (*httpapi.Corpo[ConsultaAutomatica], error) {
		resultado, err := s.RodarConsultaAutomatica(ctx)
		return httpapi.Ok(ctx, resultado, err)
	})
	huma.Register(api, reg("Notas de compras", "manifestar-nota-compra", http.MethodPost, "/fiscal/notas-compras/{id}/manifestar", "Registrar a manifestação do destinatário (o envio à SEFAZ entra com a emissão)", 0),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body ManifestacaoInput
		}) (*httpapi.Corpo[NotaCompra], error) {
			resultado, err := s.Manifestar(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("Notas de compras", "excluir-nota-compra", http.MethodDelete, "/fiscal/notas-compras/{id}", "Descartar a nota de compra da lista", 204),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Empty, error) {
			return &httpapi.Empty{}, httpapi.Err(ctx, s.ExcluirNotaCompra(ctx, uuid.MustParse(in.ID)))
		})

	s.registrarEmissao(api)
	s.registrarLoteVendas(api)
}
