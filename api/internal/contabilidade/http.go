package contabilidade

import (
	"context"
	"net/http"
	"strconv"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/fiscal/pacote"
	"nitrous/api/internal/platform/httpapi"
)

type corpo[T any] = struct{ Body T }

func fluxo(nome, tipo string, b []byte) *huma.StreamResponse {
	return &huma.StreamResponse{Body: func(ctx huma.Context) {
		ctx.SetHeader("Content-Type", tipo)
		ctx.SetHeader("Content-Disposition", httpapi.Disposicao("attachment", nome))
		ctx.SetHeader("Cache-Control", "private, no-store")
		ctx.SetHeader("X-Content-Type-Options", "nosniff")
		ctx.SetHeader("Content-Length", strconv.Itoa(len(b)))
		_, _ = ctx.BodyWriter().Write(b)
	}}
}

type competenciaQuery struct {
	Competencia string `query:"competencia" pattern:"^(\\d{4}-\\d{2})?$" doc:"AAAA-MM; vazio: mês anterior"`
}

// Register publica as rotas da empresa (/contabilidade/...) e as do portal do contador (/contador/...).
func (s *Service) Register(api huma.API) {
	emp := []string{"Contabilidade"}
	reg := func(id, m, path, resumo string) huma.Operation {
		return huma.Operation{OperationID: id, Method: m, Path: path, Summary: resumo, Tags: emp, Security: httpapi.Bearer}
	}
	huma.Register(api, reg("obter-vinculo-contabil", http.MethodGet, "/contabilidade/vinculo", "Ver o contador conectado, o convite e os escopos"),
		func(ctx context.Context, _ *httpapi.Empty) (*corpo[ContabVinculoOut], error) {
			o, err := s.ObterVinculo(ctx)
			return &corpo[ContabVinculoOut]{o}, httpapi.Err(ctx, err)
		})
	op := reg("convidar-contador", http.MethodPost, "/contabilidade/convites", "Convidar o contador (e-mail com link de aceite)")
	op.DefaultStatus = 201
	huma.Register(api, op, func(ctx context.Context, in *corpo[ContabConviteInput]) (*corpo[ContabVinculo], error) {
		v, err := s.Convidar(ctx, in.Body)
		return &corpo[ContabVinculo]{v}, httpapi.Err(ctx, err)
	})
	huma.Register(api, reg("reenviar-convite-contador", http.MethodPost, "/contabilidade/convites/reenviar", "Reenviar o convite (o link anterior perde a validade)"),
		func(ctx context.Context, _ *httpapi.Empty) (*corpo[ContabVinculo], error) {
			v, err := s.ReenviarConvite(ctx)
			return &corpo[ContabVinculo]{v}, httpapi.Err(ctx, err)
		})
	huma.Register(api, reg("atualizar-escopos-contador", http.MethodPatch, "/contabilidade/vinculo/escopos", "Ativar e desativar as permissões do contador"),
		func(ctx context.Context, in *corpo[ContabEscoposInput]) (*corpo[ContabVinculo], error) {
			v, err := s.AtualizarEscopos(ctx, in.Body)
			return &corpo[ContabVinculo]{v}, httpapi.Err(ctx, err)
		})
	// revogar acesso continua com o teste da empresa vencido (EMP-04), como as demais revogações
	huma.Register(api, httpapi.SemGuardaPlano(reg("revogar-contador", http.MethodPost, "/contabilidade/vinculo/revogar", "Revogar o acesso do contador (vale na próxima requisição dele)")),
		func(ctx context.Context, _ *httpapi.Empty) (*corpo[ContabVinculo], error) {
			v, err := s.Revogar(ctx)
			return &corpo[ContabVinculo]{v}, httpapi.Err(ctx, err)
		})
	huma.Register(api, reg("atividade-contador", http.MethodGet, "/contabilidade/atividade", "O que o contador fez na empresa (auditoria)"),
		func(ctx context.Context, _ *httpapi.Empty) (*corpo[[]ContabAtividade], error) {
			a, err := s.ContabAtividade(ctx)
			return &corpo[[]ContabAtividade]{a}, httpapi.Err(ctx, err)
		})
	huma.Register(api, reg("reabrir-periodo-empresa", http.MethodPost, "/contabilidade/periodos/reabrir", "Reabrir um mês fechado, com motivo (o contador é avisado)"),
		func(ctx context.Context, in *corpo[ContabReabrirInput]) (*corpo[ContabFecharOut], error) {
			o, err := s.ReabrirPeriodoEmpresa(ctx, in.Body)
			return &corpo[ContabFecharOut]{o}, httpapi.Err(ctx, err)
		})

	huma.Register(api, reg("checklist-contabil-empresa", http.MethodGet, "/contabilidade/checklist", "Checklist do mês para o fechamento (pendências a resolver)"),
		func(ctx context.Context, in *competenciaQuery) (*corpo[ContabChecklist], error) {
			c, err := s.Checklist(ctx, in.Competencia)
			return &corpo[ContabChecklist]{c}, httpapi.Err(ctx, err)
		})
	huma.Register(api, reg("listar-pendencias-contabeis", http.MethodGet, "/contabilidade/pendencias", "Pendências com o contador"),
		func(ctx context.Context, in *PendenciasQuery) (*corpo[[]ContabPendencia], error) {
			l, err := s.ListarPendencias(ctx, *in)
			return &corpo[[]ContabPendencia]{l}, httpapi.Err(ctx, err)
		})
	opP := reg("criar-pendencia-contabil-empresa", http.MethodPost, "/contabilidade/pendencias", "Abrir uma pendência para o contador")
	opP.DefaultStatus = 201
	huma.Register(api, opP, func(ctx context.Context, in *corpo[ContabPendenciaInput]) (*corpo[ContabPendencia], error) {
		p, err := s.CriarPendencia(ctx, in.Body)
		return &corpo[ContabPendencia]{p}, httpapi.Err(ctx, err)
	})
	huma.Register(api, reg("responder-pendencia-contabil-empresa", http.MethodPost, "/contabilidade/pendencias/{id}/mensagens", "Responder uma pendência"),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body ContabMsgInput
		}) (*corpo[ContabPendencia], error) {
			p, err := s.ResponderPendencia(ctx, uuid.MustParse(in.ID), in.Body)
			return &corpo[ContabPendencia]{p}, httpapi.Err(ctx, err)
		})
	huma.Register(api, reg("resolver-pendencia-contabil-empresa", http.MethodPost, "/contabilidade/pendencias/{id}/resolver", "Dar baixa numa pendência"),
		func(ctx context.Context, in *httpapi.IDPath) (*corpo[ContabPendencia], error) {
			p, err := s.ResolverPendencia(ctx, uuid.MustParse(in.ID))
			return &corpo[ContabPendencia]{p}, httpapi.Err(ctx, err)
		})

	// ---- Portal do contador: públicas (a credencial é a senha, a 2FA ou o token do convite) ----
	pub := []string{"Contador: acesso"}
	pr := func(id, path, resumo string) huma.Operation {
		return huma.Operation{OperationID: id, Method: http.MethodPost, Path: path, Summary: resumo, Tags: pub}
	}
	huma.Register(api, pr("contador-login", "/contador/login", "Entrar com e-mail e senha (devolve o desafio da verificação em duas etapas)"),
		func(ctx context.Context, in *corpo[ContadorLoginInput]) (*corpo[ContadorDesafio], error) {
			d, err := s.Login(ctx, in.Body)
			return &corpo[ContadorDesafio]{d}, httpapi.Err(ctx, err)
		})
	huma.Register(api, pr("contador-2fa-configurar", "/contador/2fa/configurar", "Iniciar a ativação da verificação em duas etapas (obrigatória)"),
		func(ctx context.Context, in *corpo[struct {
			ContadorDesafio string `json:"desafio"`
		}]) (*corpo[ContadorConfig2FA], error) {
			c, err := s.ConfigurarDuasEtapas(ctx, in.Body.ContadorDesafio)
			return &corpo[ContadorConfig2FA]{c}, httpapi.Err(ctx, err)
		})
	huma.Register(api, pr("contador-2fa-verificar", "/contador/2fa/verificar", "Confirmar o código: abre a sessão do contador (e, na primeira vez, ativa a 2FA)"),
		func(ctx context.Context, in *corpo[Contador2FAInput]) (*corpo[ContadorSessao], error) {
			ss, err := s.VerificarDuasEtapas(ctx, in.Body)
			return &corpo[ContadorSessao]{ss}, httpapi.Err(ctx, err)
		})
	huma.Register(api, pr("contador-ver-convite", "/contador/convites/ver", "Ver o convite que chegou por e-mail"),
		func(ctx context.Context, in *corpo[struct {
			Token string `json:"token" minLength:"10"`
		}]) (*corpo[ContadorConviteInfo], error) {
			c, err := s.Convite(ctx, in.Body.Token)
			return &corpo[ContadorConviteInfo]{c}, httpapi.Err(ctx, err)
		})
	huma.Register(api, pr("contador-aceitar-convite", "/contador/convites/aceitar", "Aceitar o convite (conta nova ou existente); segue para a 2FA"),
		func(ctx context.Context, in *corpo[ContadorAceitarInput]) (*corpo[ContadorDesafio], error) {
			d, err := s.Aceitar(ctx, in.Body)
			return &corpo[ContadorDesafio]{d}, httpapi.Err(ctx, err)
		})

	// ---- Portal do contador: autenticadas (token nct_) ----
	por := []string{"Contador: portal"}
	cr := func(id, m, path, resumo string) huma.Operation {
		meta := map[string]any{httpapi.MetaContador: true, httpapi.MetaAcessoRevogado403: true}
		if m != http.MethodGet {
			meta[httpapi.MetaContadorAcao] = true
		}
		switch id { // POST que só lê ou sai: segue valendo com o teste da empresa vencido (EMP-04)
		case "contador-sair", "contador-abrir-empresa", "contador-exportar", "contador-sped-checar":
			meta[httpapi.MetaSemGuardaPlano] = true
		}
		return huma.Operation{OperationID: id, Method: m, Path: path, Summary: resumo, Tags: por, Security: httpapi.Bearer, Metadata: meta}
	}
	huma.Register(api, func() huma.Operation {
		o := cr("contador-sair", http.MethodPost, "/contador/sair", "Sair (encerra todas as sessões do contador)")
		o.DefaultStatus = 204
		return o
	}(),
		func(ctx context.Context, _ *httpapi.Empty) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.Sair(ctx))
		})
	huma.Register(api, cr("contador-carteira", http.MethodGet, "/contador/carteira", "Carteira: as empresas conectadas e o andamento do mês"),
		func(ctx context.Context, in *competenciaQuery) (*corpo[ContadorCarteira], error) {
			c, err := s.ContadorCarteira(ctx, in.Competencia)
			return &corpo[ContadorCarteira]{c}, httpapi.Err(ctx, err)
		})
	huma.Register(api, cr("contador-abrir-empresa", http.MethodPost, "/contador/empresas/{tenant_id}/sessao", "Abrir uma empresa da carteira (token curto da empresa)"),
		func(ctx context.Context, in *struct {
			TenantID string `path:"tenant_id" format:"uuid"`
		}) (*corpo[ContadorSessaoEmpresa], error) {
			o, err := s.AbrirEmpresa(ctx, uuid.MustParse(in.TenantID))
			return &corpo[ContadorSessaoEmpresa]{o}, httpapi.Err(ctx, err)
		})
	huma.Register(api, cr("contador-resumo", http.MethodGet, "/contador/resumo", "Resumo da empresa aberta na competência"),
		func(ctx context.Context, in *competenciaQuery) (*corpo[ContadorResumoEmpresa], error) {
			o, err := s.Resumo(ctx, in.Competencia)
			return &corpo[ContadorResumoEmpresa]{o}, httpapi.Err(ctx, err)
		})

	// Pacote de XML (YT-05): o mesmo service, só que pelo portal.
	huma.Register(api, cr("contador-pacote-contagem", http.MethodGet, "/contador/pacotes/contagem", "Contar o que entra no pacote de XML do mês"),
		func(ctx context.Context, in *struct {
			Mes string `query:"mes" pattern:"^\\d{4}-\\d{2}$"`
		}) (*corpo[pacote.Contagem], error) {
			c, err := s.ContarPacote(ctx, in.Mes)
			return &corpo[pacote.Contagem]{c}, httpapi.Err(ctx, err)
		})
	huma.Register(api, cr("contador-pacotes", http.MethodGet, "/contador/pacotes", "Histórico dos pacotes de XML"),
		func(ctx context.Context, _ *httpapi.Empty) (*corpo[[]pacote.Pacote], error) {
			l, err := s.ListarPacotes(ctx)
			return &corpo[[]pacote.Pacote]{l}, httpapi.Err(ctx, err)
		})
	huma.Register(api, cr("contador-gerar-pacote", http.MethodPost, "/contador/pacotes", "Gerar o pacote de XML do mês (segundo plano)"),
		func(ctx context.Context, in *corpo[struct {
			Mes string `json:"mes" pattern:"^\\d{4}-\\d{2}$"`
		}]) (*corpo[pacote.Pacote], error) {
			p, err := s.GerarPacote(ctx, in.Body.Mes)
			return &corpo[pacote.Pacote]{p}, httpapi.Err(ctx, err)
		})
	huma.Register(api, cr("contador-ver-pacote", http.MethodGet, "/contador/pacotes/{id}", "Ver um pacote (progresso)"),
		func(ctx context.Context, in *httpapi.IDPath) (*corpo[pacote.Pacote], error) {
			p, err := s.VerPacote(ctx, uuid.MustParse(in.ID))
			return &corpo[pacote.Pacote]{p}, httpapi.Err(ctx, err)
		})
	huma.Register(api, httpapi.OperacaoArquivo(cr("contador-baixar-pacote", http.MethodGet, "/contador/pacotes/{id}/arquivo", "Baixar o ZIP do pacote"), "application/zip", "Arquivo"),
		func(ctx context.Context, in *httpapi.IDPath) (*huma.StreamResponse, error) {
			a, err := s.BaixarPacote(ctx, uuid.MustParse(in.ID))
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			return &huma.StreamResponse{Body: func(h huma.Context) {
				defer a.Corpo.Close()
				h.SetHeader("Content-Type", "application/zip")
				h.SetHeader("Content-Disposition", httpapi.Disposicao("attachment", a.Nome))
				h.SetHeader("Cache-Control", "private, no-store")
				h.SetHeader("X-Content-Type-Options", "nosniff")
				buf := make([]byte, 64*1024)
				for {
					n, err := a.Corpo.Read(buf)
					if n > 0 {
						_, _ = h.BodyWriter().Write(buf[:n])
					}
					if err != nil {
						return
					}
				}
			}}, nil
		})

	// Arquivos: exportação contábil e SPED.
	huma.Register(api, cr("contador-arquivos", http.MethodGet, "/contador/arquivos", "Arquivos gerados na competência"),
		func(ctx context.Context, in *competenciaQuery) (*corpo[[]ContabGeracao], error) {
			l, err := s.ListarGeracoes(ctx, in.Competencia)
			return &corpo[[]ContabGeracao]{l}, httpapi.Err(ctx, err)
		})
	huma.Register(api, cr("contador-exportar", http.MethodPost, "/contador/exportacoes", "Gerar a exportação contábil genérica (CSV) do mês"),
		func(ctx context.Context, in *corpo[ContabExportacaoInput]) (*corpo[ContabGeracao], error) {
			g, err := s.ExportarGenerico(ctx, in.Body)
			return &corpo[ContabGeracao]{g}, httpapi.Err(ctx, err)
		})
	huma.Register(api, cr("contador-exportar-layout", http.MethodPost, "/contador/exportacoes/layout", "Gerar a exportação nos layouts do Domínio ou da Alterdata (ou o mapeamento do plano de contas)"),
		func(ctx context.Context, in *corpo[ContabLayoutInput]) (*corpo[ContabGeracao], error) {
			g, err := s.GerarLayout(ctx, in.Body)
			return &corpo[ContabGeracao]{g}, httpapi.Err(ctx, err)
		})
	huma.Register(api, cr("contador-config-layout", http.MethodGet, "/contador/exportacoes/config", "Códigos do contador para os layouts: histórico padrão, filial, centros de custo e código reduzido das contas"),
		func(ctx context.Context, _ *httpapi.Empty) (*corpo[ContabLayoutConfigOut], error) {
			o, err := s.ConfigLayout(ctx)
			return &corpo[ContabLayoutConfigOut]{o}, httpapi.Err(ctx, err)
		})
	huma.Register(api, cr("contador-salvar-config-layout", http.MethodPut, "/contador/exportacoes/config", "Gravar os códigos do contador para os layouts"),
		func(ctx context.Context, in *corpo[ContabLayoutConfig]) (*corpo[ContabLayoutConfigOut], error) {
			o, err := s.SalvarConfigLayout(ctx, in.Body)
			return &corpo[ContabLayoutConfigOut]{o}, httpapi.Err(ctx, err)
		})
	huma.Register(api, cr("contador-sped-checar", http.MethodPost, "/contador/sped/checar", "Checar o SPED EFD ICMS/IPI sem gerar arquivo"),
		func(ctx context.Context, in *corpo[ContabParamsSPED]) (*corpo[ContabGeracao], error) {
			g, err := s.ChecarSPED(ctx, in.Body)
			return &corpo[ContabGeracao]{g}, httpapi.Err(ctx, err)
		})
	huma.Register(api, cr("contador-sped-gerar", http.MethodPost, "/contador/sped/icms-ipi", "Gerar o SPED EFD ICMS/IPI (o contador valida no PVA e transmite; o Nitrous não transmite)"),
		func(ctx context.Context, in *corpo[ContabParamsSPED]) (*corpo[ContabGeracao], error) {
			g, err := s.GerarSPED(ctx, in.Body)
			return &corpo[ContabGeracao]{g}, httpapi.Err(ctx, err)
		})
	huma.Register(api, cr("contador-contrib-checar", http.MethodPost, "/contador/sped/contribuicoes/checar", "Checar a EFD Contribuições (PIS/Cofins) sem gerar arquivo"),
		func(ctx context.Context, in *corpo[ContabParamsContrib]) (*corpo[ContabGeracao], error) {
			g, err := s.ChecarContribuicoes(ctx, in.Body)
			return &corpo[ContabGeracao]{g}, httpapi.Err(ctx, err)
		})
	huma.Register(api, cr("contador-contrib-gerar", http.MethodPost, "/contador/sped/contribuicoes", "Gerar a EFD Contribuições (o contador valida no PVA e transmite; o Nitrous não transmite)"),
		func(ctx context.Context, in *corpo[ContabParamsContrib]) (*corpo[ContabGeracao], error) {
			g, err := s.GerarContribuicoes(ctx, in.Body)
			return &corpo[ContabGeracao]{g}, httpapi.Err(ctx, err)
		})
	huma.Register(api, cr("contador-contrib-regras", http.MethodGet, "/contador/sped/contribuicoes/regras", "Categorias salvas para o crédito do bloco F"),
		func(ctx context.Context, _ *httpapi.Empty) (*corpo[[]ContabRegraF100], error) {
			l, err := s.RegrasContribuicoes(ctx)
			return &corpo[[]ContabRegraF100]{l}, httpapi.Err(ctx, err)
		})
	huma.Register(api, cr("contador-contrib-categorias", http.MethodGet, "/contador/sped/contribuicoes/categorias", "Categorias de pagamento do plano de contas (bloco F)"),
		func(ctx context.Context, _ *httpapi.Empty) (*corpo[[]ContabCategoria], error) {
			l, err := s.CategoriasContribuicoes(ctx)
			return &corpo[[]ContabCategoria]{l}, httpapi.Err(ctx, err)
		})
	huma.Register(api, cr("contador-sped-validado", http.MethodPatch, "/contador/arquivos/{id}/validacao", "Registrar que o SPED foi validado no PVA"),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body ContabValidacaoInput
		}) (*corpo[ContabGeracao], error) {
			g, err := s.MarcarValidado(ctx, uuid.MustParse(in.ID), in.Body)
			return &corpo[ContabGeracao]{g}, httpapi.Err(ctx, err)
		})
	huma.Register(api, httpapi.OperacaoArquivo(cr("contador-baixar-arquivo", http.MethodGet, "/contador/arquivos/{id}/arquivo", "Baixar um arquivo gerado"), "application/octet-stream", "Arquivo"),
		func(ctx context.Context, in *httpapi.IDPath) (*huma.StreamResponse, error) {
			a, err := s.BaixarGeracao(ctx, uuid.MustParse(in.ID))
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			return fluxo(a.Nome, a.Tipo, a.Conteudo), nil
		})

	// CT-06: de-para do plano de contas.
	huma.Register(api, cr("contador-depara", http.MethodGet, "/contador/depara", "De-para do plano de contas da empresa para o do contador"),
		func(ctx context.Context, _ *httpapi.Empty) (*corpo[ContabDePara], error) {
			d, err := s.DePara(ctx)
			return &corpo[ContabDePara]{d}, httpapi.Err(ctx, err)
		})
	huma.Register(api, cr("contador-depara-salvar", http.MethodPut, "/contador/depara", "Gravar o de-para (código vazio remove)"),
		func(ctx context.Context, in *corpo[ContabDeParaInput]) (*corpo[ContabDePara], error) {
			d, err := s.SalvarDePara(ctx, in.Body)
			return &corpo[ContabDePara]{d}, httpapi.Err(ctx, err)
		})
	huma.Register(api, cr("contador-depara-importar", http.MethodPost, "/contador/depara/importar", "Importar CSV do de-para ou o plano do escritório (sugere por nome)"),
		func(ctx context.Context, in *corpo[ContabImportarInput]) (*corpo[ContabImportacao], error) {
			o, err := s.ImportarDePara(ctx, in.Body)
			return &corpo[ContabImportacao]{o}, httpapi.Err(ctx, err)
		})
	huma.Register(api, httpapi.OperacaoArquivo(cr("contador-depara-csv", http.MethodGet, "/contador/depara/csv", "Baixar o de-para em CSV"), "text/csv", "Arquivo"),
		func(ctx context.Context, _ *httpapi.Empty) (*huma.StreamResponse, error) {
			a, err := s.CSVDePara(ctx)
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			return fluxo(a.Nome, a.Tipo, a.Conteudo), nil
		})

	// CT-08: relatórios de conferência.
	huma.Register(api, cr("contador-conferencia-icms", http.MethodGet, "/contador/conferencia/icms", "Apuração do ICMS do mês e conferência com os documentos"),
		func(ctx context.Context, in *ConferenciaQuery) (*corpo[ContabConfICMS], error) {
			o, err := s.ConferenciaICMS(ctx, *in)
			return &corpo[ContabConfICMS]{o}, httpapi.Err(ctx, err)
		})
	huma.Register(api, cr("contador-conferencia-contrib", http.MethodGet, "/contador/conferencia/contrib", "Apuração de PIS e Cofins do mês"),
		func(ctx context.Context, in *competenciaQuery) (*corpo[ContabConfContrib], error) {
			o, err := s.ConferenciaContribuicoes(ctx, in.Competencia)
			return &corpo[ContabConfContrib]{o}, httpapi.Err(ctx, err)
		})
	huma.Register(api, cr("contador-conferencia-cfop", http.MethodGet, "/contador/conferencia/cfop", "Entradas e saídas por CFOP e CST"),
		func(ctx context.Context, in *ConferenciaQuery) (*corpo[ContabConfCFOP], error) {
			o, err := s.ConferenciaCFOP(ctx, *in)
			return &corpo[ContabConfCFOP]{o}, httpapi.Err(ctx, err)
		})
	huma.Register(api, cr("contador-conferencia-divergencias", http.MethodGet, "/contador/conferencia/divergencias", "Divergências de cadastro e de notas antes do SPED"),
		func(ctx context.Context, in *ConferenciaQuery) (*corpo[ContabConfDivergencias], error) {
			o, err := s.ConferenciaDivergencias(ctx, *in)
			return &corpo[ContabConfDivergencias]{o}, httpapi.Err(ctx, err)
		})

	huma.Register(api, httpapi.OperacaoArquivo(cr("contador-conferencia-cfop-csv", http.MethodGet, "/contador/conferencia/cfop/csv", "Baixar a conferência por CFOP e CST (CSV)"), "text/csv", "Arquivo"),
		func(ctx context.Context, in *ConferenciaQuery) (*huma.StreamResponse, error) {
			a, err := s.CSVConferenciaCFOP(ctx, *in)
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			return fluxo(a.Nome, a.Tipo, a.Conteudo), nil
		})
	// Fiscal › Divergências: a mesma conferência vista pela empresa (fiscal.notas.ver), todas as lojas.
	fis := func(id, path, resumo string) huma.Operation {
		return huma.Operation{OperationID: id, Method: http.MethodGet, Path: path, Summary: resumo, Tags: []string{"Fiscal"}, Security: httpapi.Bearer}
	}
	huma.Register(api, fis("divergencias-fiscais", "/fiscal/divergencias", "Divergências do cadastro fiscal e das notas do mês (as mesmas do SPED)"),
		func(ctx context.Context, in *DivergenciasQuery) (*corpo[ContabConfDivergencias], error) {
			o, err := s.DivergenciasEmpresa(ctx, *in)
			return &corpo[ContabConfDivergencias]{o}, httpapi.Err(ctx, err)
		})
	huma.Register(api, httpapi.OperacaoArquivo(fis("divergencias-fiscais-csv", "/fiscal/divergencias/csv", "Baixar as divergências do cadastro fiscal (CSV)"), "text/csv", "Arquivo"),
		func(ctx context.Context, in *DivergenciasQuery) (*huma.StreamResponse, error) {
			a, err := s.CSVDivergencias(ctx, *in)
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			return fluxo(a.Nome, a.Tipo, a.Conteudo), nil
		})

	// CT-09: checklist do fechamento e pendências com a empresa.
	huma.Register(api, cr("contador-checklist", http.MethodGet, "/contador/checklist", "Checklist do fechamento do mês"),
		func(ctx context.Context, in *competenciaQuery) (*corpo[ContabChecklist], error) {
			c, err := s.Checklist(ctx, in.Competencia)
			return &corpo[ContabChecklist]{c}, httpapi.Err(ctx, err)
		})
	huma.Register(api, cr("contador-pendencias", http.MethodGet, "/contador/pendencias", "Pendências com a empresa"),
		func(ctx context.Context, in *PendenciasQuery) (*corpo[[]ContabPendencia], error) {
			l, err := s.ListarPendencias(ctx, *in)
			return &corpo[[]ContabPendencia]{l}, httpapi.Err(ctx, err)
		})
	huma.Register(api, cr("contador-criar-pendencia", http.MethodPost, "/contador/pendencias", "Abrir uma pendência para a empresa"),
		func(ctx context.Context, in *corpo[ContabPendenciaInput]) (*corpo[ContabPendencia], error) {
			p, err := s.CriarPendencia(ctx, in.Body)
			return &corpo[ContabPendencia]{p}, httpapi.Err(ctx, err)
		})
	huma.Register(api, cr("contador-responder-pendencia", http.MethodPost, "/contador/pendencias/{id}/mensagens", "Responder uma pendência"),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body ContabMsgInput
		}) (*corpo[ContabPendencia], error) {
			p, err := s.ResponderPendencia(ctx, uuid.MustParse(in.ID), in.Body)
			return &corpo[ContabPendencia]{p}, httpapi.Err(ctx, err)
		})
	huma.Register(api, func() huma.Operation {
		o := cr("contador-anexar-pendencia", http.MethodPost, "/contador/pendencias/{id}/anexos", "Anexar um arquivo a uma pendência (até 5 MB)")
		o.DefaultStatus = 201
		return o
	}(), func(ctx context.Context, in *struct {
		httpapi.IDPath
		cadastros.UploadIn
	}) (*corpo[ContabAnexo], error) {
		arq := in.RawBody.Data().Arquivo
		b, err := httpapi.LerUpload(arq, cadastros.MaxAnexo)
		if err != nil {
			return nil, httpapi.Err(ctx, err)
		}
		a, err := s.AnexarNaPendencia(ctx, uuid.MustParse(in.ID), arq.Filename, b)
		return &corpo[ContabAnexo]{a}, httpapi.Err(ctx, err)
	})
	huma.Register(api, httpapi.OperacaoArquivo(cr("contador-baixar-anexo-pendencia", http.MethodGet, "/contador/pendencias/{id}/anexos/{anexo}", "Baixar um anexo da pendência"), "application/octet-stream", "Arquivo"),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Anexo string `path:"anexo" format:"uuid"`
		}) (*httpapi.ArquivoOut, error) {
			a, b, err := s.BaixarAnexoDaPendencia(ctx, uuid.MustParse(in.ID), uuid.MustParse(in.Anexo))
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			out := httpapi.ArquivoSeguro(b, a.Nome, a.Mime) // a mesma regra do download da empresa
			out.CacheControl = httpapi.CacheNunca
			return out, nil
		})
	huma.Register(api, cr("contador-resolver-pendencia", http.MethodPost, "/contador/pendencias/{id}/resolver", "Dar baixa numa pendência"),
		func(ctx context.Context, in *httpapi.IDPath) (*corpo[ContabPendencia], error) {
			p, err := s.ResolverPendencia(ctx, uuid.MustParse(in.ID))
			return &corpo[ContabPendencia]{p}, httpapi.Err(ctx, err)
		})

	// Período.
	huma.Register(api, cr("contador-fechar-periodo", http.MethodPost, "/contador/periodos/fechar", "Fechar o mês (vendas, compras, financeiro e estoque)"),
		func(ctx context.Context, in *corpo[ContabFecharInput]) (*corpo[ContabFecharOut], error) {
			o, err := s.FecharPeriodo(ctx, in.Body)
			return &corpo[ContabFecharOut]{o}, httpapi.Err(ctx, err)
		})
	huma.Register(api, cr("contador-reabrir-periodo", http.MethodPost, "/contador/periodos/reabrir", "Reabrir o último mês fechado, com motivo (a empresa é avisada)"),
		func(ctx context.Context, in *corpo[ContabReabrirInput]) (*corpo[ContabFecharOut], error) {
			o, err := s.ReabrirPeriodo(ctx, in.Body)
			return &corpo[ContabFecharOut]{o}, httpapi.Err(ctx, err)
		})
}
