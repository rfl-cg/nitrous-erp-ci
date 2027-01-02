package plataforma

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/httpapi"
)

// opDono descreve uma rota do console: /plataforma, com login e fora do MCP.
func opDono(id, metodo, path, resumo string, status ...int) huma.Operation {
	o := huma.Operation{OperationID: id, Method: metodo, Path: "/plataforma" + path, Summary: resumo, Tags: []string{"Plataforma (dono)"}, Security: httpapi.Bearer}
	if len(status) > 0 {
		o.DefaultStatus = status[0]
	}
	return comOperacaoDoConsole(o) // CD-44: o portão confere o papel da equipe pela rota
}

// Register expõe as rotas do console em /v1/plataforma/*. Todas exigem login; quem não é dono da plataforma (nem da equipe, na rota que o
// papel dela alcança) recebe 404 (ver Service.Dono).
func (s *Service) Register(api huma.API) {
	op := opDono
	s.registrarGitHub(api)
	s.registrarIssues(api)
	s.registrarLotes(api)
	s.registrarAtualizacoes(api)
	s.registrarErrosExtra(api)
	s.registrarIAConsumo(api)
	s.registrarRegistros(api)
	s.registrarAlertas(api)
	s.registrarSaude(api)
	s.registrarVendasSaas(api)
	s.registrarCupons(api)
	s.registrarIdeias(api)
	s.registrarCadastroOpcoes(api)
	s.registrarPlanos(api)
	s.registrarWhatsAppNumeros(api)
	s.registrarProtecao(api)
	s.registrarEquipe(api)
	s.registrarTermos(api)
	s.registrarAssinaturas(api)
	huma.Register(api, op("plataforma-eu", http.MethodGet, "/eu", "Identificação no console (404 para quem não é dono)"),
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body Eu }, error) {
			e, err := s.Eu(ctx)
			return &struct{ Body Eu }{e}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("plataforma-visao-geral", http.MethodGet, "/visao-geral", "CD-01: visão geral da plataforma"),
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body VisaoGeral }, error) {
			v, err := s.VisaoGeral(ctx)
			return &struct{ Body VisaoGeral }{v}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("plataforma-empresas", http.MethodGet, "/empresas", "CD-02: empresas da plataforma"),
		func(ctx context.Context, in *struct {
			Q        string `query:"q" doc:"Razão social, CNPJ ou cidade"`
			Situacao string `query:"situacao" enum:"teste,ativa,suspensa,cancelada," required:"false"`
			Plano    string `query:"plano" required:"false" doc:"Código do plano"`
			Ordem    string `query:"ordem" enum:"criada_em,nome,ultimo_acesso," required:"false"`
			Desc     bool   `query:"desc"`
			Pagina   int    `query:"pagina" default:"1" minimum:"1"`
			PorPag   int    `query:"por_pagina" default:"25" minimum:"1" maximum:"200"`
		}) (*struct{ Body EmpresasPagina }, error) {
			p, err := s.Empresas(ctx, FiltroEmpresas{Q: in.Q, Situacao: in.Situacao, Plano: in.Plano, Ordem: in.Ordem, Desc: in.Desc, Pagina: in.Pagina, PorPag: in.PorPag})
			return &struct{ Body EmpresasPagina }{p}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("plataforma-empresa-criar", http.MethodPost, "/empresas", "EMP-03: criar empresa (razão social, CNPJ, dados fiscais mínimos, primeira loja, plano, dias de teste e administrador convidado por e-mail; com motivo; vai para a auditoria)", http.StatusCreated),
		func(ctx context.Context, in *struct{ Body NovaEmpresaEntrada }) (*struct{ Body EmpresaDetalhe }, error) {
			d, err := s.CriarEmpresa(ctx, in.Body)
			return &struct{ Body EmpresaDetalhe }{d}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("plataforma-empresa", http.MethodGet, "/empresas/{id}", "CD-02: ficha da empresa com linha do tempo"),
		func(ctx context.Context, in *httpapi.IDPath) (*struct{ Body EmpresaDetalhe }, error) {
			d, err := s.Empresa(ctx, uuid.MustParse(in.ID))
			return &struct{ Body EmpresaDetalhe }{d}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("plataforma-notas", http.MethodGet, "/empresas/{id}/notas", "CD-14: notas internas da empresa (só o dono)"),
		func(ctx context.Context, in *httpapi.IDPath) (*struct{ Body []NotaEmpresa }, error) {
			n, err := s.NotasDaEmpresa(ctx, uuid.MustParse(in.ID))
			return &struct{ Body []NotaEmpresa }{n}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("plataforma-notas-criar", http.MethodPost, "/empresas/{id}/notas", "CD-14: registrar nota sobre a empresa (com motivo; vai para a auditoria)", http.StatusCreated),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body NotaEntrada
		}) (*struct{ Body NotaEmpresa }, error) {
			n, err := s.CriarNota(ctx, uuid.MustParse(in.ID), in.Body)
			return &struct{ Body NotaEmpresa }{n}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("plataforma-notas-apagar", http.MethodPost, "/empresas/{id}/notas/{nota_id}/apagar", "CD-14: excluir uma nota (com motivo; vai para a auditoria)", http.StatusNoContent),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			NotaID string `path:"nota_id" format:"uuid"`
			Body   ApagarNotaEntrada
		}) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.ApagarNota(ctx, uuid.MustParse(in.ID), uuid.MustParse(in.NotaID), in.Body))
		})
	huma.Register(api, op("plataforma-empresa-acao", http.MethodPost, "/empresas/{id}/acoes", "CD-02: estender teste, mudar plano, suspender, reativar ou reenviar convite (com motivo; vai para a auditoria)"),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body AcaoEmpresaEntrada
		}) (*struct{ Body EmpresaDetalhe }, error) {
			d, err := s.AplicarAcao(ctx, uuid.MustParse(in.ID), in.Body)
			return &struct{ Body EmpresaDetalhe }{d}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("plataforma-suporte-acesso", http.MethodGet, "/empresas/{id}/suporte", "CD-17: se o acesso de suporte está ativado e permitido na empresa, e os últimos acessos"),
		func(ctx context.Context, in *httpapi.IDPath) (*struct{ Body SuporteDaEmpresa }, error) {
			v, err := s.SuporteEmpresa(ctx, uuid.MustParse(in.ID))
			return &struct{ Body SuporteDaEmpresa }{v}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("plataforma-suporte-entrar", http.MethodPost, "/empresas/{id}/suporte", "CD-17: entrar como suporte, somente leitura, por 30 minutos (com motivo; vai para a auditoria do console e da empresa)", http.StatusCreated),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body EntrarSuporteEntrada
		}) (*struct{ Body SuporteAberto }, error) {
			v, err := s.EntrarComoSuporte(ctx, uuid.MustParse(in.ID), in.Body)
			return &struct{ Body SuporteAberto }{v}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("plataforma-planos", http.MethodGet, "/planos", "EMP-04: catálogo de planos e dias de teste"),
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body CatalogoPlanos }, error) {
			c, err := s.Planos(ctx)
			return &struct{ Body CatalogoPlanos }{c}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("plataforma-plano-salvar", http.MethodPut, "/planos/{codigo}", "EMP-04: criar ou alterar um plano do catálogo (com motivo; vai para a auditoria)"),
		func(ctx context.Context, in *struct {
			Codigo string `path:"codigo"`
			Body   PlanoEntrada
		}) (*struct{ Body CatalogoPlanos }, error) {
			c, err := s.SalvarPlano(ctx, in.Codigo, in.Body)
			return &struct{ Body CatalogoPlanos }{c}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("plataforma-teste-dias", http.MethodPut, "/teste-dias", "EMP-04: dias de teste de uma empresa nova (com motivo; vai para a auditoria)"),
		func(ctx context.Context, in *struct{ Body TesteDiasEntrada }) (*struct{ Body CatalogoPlanos }, error) {
			c, err := s.SalvarTesteDias(ctx, in.Body)
			return &struct{ Body CatalogoPlanos }{c}, httpapi.Err(ctx, err)
		})
	s.registrarVPS(api)
	huma.Register(api, op("plataforma-vencimentos", http.MethodPut, "/vencimentos", "CD-03: informar as datas de vencimento da VPS e do domínio"),
		func(ctx context.Context, in *struct{ Body VencimentosEntrada }) (*struct{ Body []Vencimento }, error) {
			v, err := s.SalvarVencimentos(ctx, in.Body)
			return &struct{ Body []Vencimento }{v}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("plataforma-banco", http.MethodGet, "/banco", "CD-04: banco de dados e backups"),
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body Banco }, error) {
			b, err := s.Banco(ctx)
			return &struct{ Body Banco }{b}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("plataforma-erros", http.MethodGet, "/erros", "CD-05: erros e desempenho da API"),
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body Erros }, error) {
			e, err := s.Erros(ctx)
			return &struct{ Body Erros }{e}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("plataforma-fiscal", http.MethodGet, "/fiscal", "CD-06: fiscal da plataforma"),
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body Fiscal }, error) {
			f, err := s.Fiscal(ctx)
			return &struct{ Body Fiscal }{f}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("plataforma-ia-mensagens", http.MethodGet, "/ia-mensagens", "CD-07: IA e mensagens"),
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body IAMensagens }, error) {
			m, err := s.IAMensagens(ctx)
			return &struct{ Body IAMensagens }{m}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("plataforma-whatsapp-operacao", http.MethodGet, "/whatsapp-operacao", "WA-03: consumo e estado do WhatsApp da plataforma"),
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body WhatsAppOperacao }, error) {
			w, err := s.WhatsAppOperacao(ctx)
			return &struct{ Body WhatsAppOperacao }{w}, httpapi.Err(ctx, err)
		})
	s.registrarBancoRotina(api)
	s.registrarDominio(api)
	huma.Register(api, op("plataforma-sino", http.MethodGet, "/sino", "WA-03: o sino do console (avisos de operação para o dono)"),
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body SinoConsole }, error) {
			a, err := s.Sino(ctx)
			return &struct{ Body SinoConsole }{a}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("plataforma-sino-lidos", http.MethodPost, "/sino/lidos", "WA-03: marcar todos os avisos do sino como lidos"),
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body SinoConsole }, error) {
			a, err := s.MarcarSinoLido(ctx)
			return &struct{ Body SinoConsole }{a}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("plataforma-auditoria", http.MethodGet, "/auditoria", "CD-00: registro de auditoria do console"),
		func(ctx context.Context, in *struct {
			Pagina int `query:"pagina" default:"1" minimum:"1"`
			PorPag int `query:"por_pagina" default:"50" minimum:"1" maximum:"200"`
		}) (*struct{ Body AuditoriaPagina }, error) {
			a, err := s.Auditoria(ctx, in.Pagina, in.PorPag)
			return &struct{ Body AuditoriaPagina }{a}, httpapi.Err(ctx, err)
		})

	// ---------- CD-19: página pública de status ----------
	// sem Security e fora do grupo do console: qualquer visitante, com o limite por IP das rotas /v1/publico
	huma.Register(api, huma.Operation{OperationID: "status-publico", Method: http.MethodGet, Path: "/publico/status", Summary: "CD-19: status público da plataforma (404 enquanto não publicado)", Tags: []string{"Plataforma"}},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body StatusPublico }, error) {
			v, err := s.StatusPublico(ctx)
			return &struct{ Body StatusPublico }{v}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("plataforma-status", http.MethodGet, "/status", "CD-19: página de status (publicação, componentes e incidentes)"),
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body StatusConsole }, error) {
			v, err := s.Status(ctx)
			return &struct{ Body StatusConsole }{v}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("plataforma-status-publicar", http.MethodPut, "/status/publicacao", "CD-19: publicar ou retirar a página de status (com motivo; vai para a auditoria)"),
		func(ctx context.Context, in *struct{ Body PublicarStatusEntrada }) (*struct{ Body StatusConsole }, error) {
			v, err := s.PublicarStatus(ctx, in.Body)
			return &struct{ Body StatusConsole }{v}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("plataforma-status-incidente-criar", http.MethodPost, "/status/incidentes", "CD-19: registrar incidente ou manutenção (texto público; com motivo)", http.StatusCreated),
		func(ctx context.Context, in *struct{ Body IncidenteEntrada }) (*struct{ Body StatusConsole }, error) {
			v, err := s.CriarIncidente(ctx, in.Body)
			return &struct{ Body StatusConsole }{v}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("plataforma-status-incidente-atualizar", http.MethodPost, "/status/incidentes/{id}/atualizacoes", "CD-19: atualizar ou encerrar um incidente (texto público; com motivo)"),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body AtualizarIncidenteEntrada
		}) (*struct{ Body StatusConsole }, error) {
			v, err := s.AtualizarIncidente(ctx, uuid.MustParse(in.ID), in.Body)
			return &struct{ Body StatusConsole }{v}, httpapi.Err(ctx, err)
		})
	s.registrarAvisoManutencao(api)
	huma.Register(api, op("plataforma-status-incidente-apagar", http.MethodPost, "/status/incidentes/{id}/apagar", "CD-19: excluir um incidente lançado por engano (com motivo; vai para a auditoria)"),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body ApagarIncidenteEntrada
		}) (*struct{ Body StatusConsole }, error) {
			v, err := s.ApagarIncidente(ctx, uuid.MustParse(in.ID), in.Body)
			return &struct{ Body StatusConsole }{v}, httpapi.Err(ctx, err)
		})

	// ---------- Fase 2: negócio (CD-08 a CD-14) ----------
	huma.Register(api, op("plataforma-funil", http.MethodGet, "/funil", "CD-08: funil de cadastro"),
		func(ctx context.Context, in *struct {
			Dias int `query:"dias" default:"30" enum:"7,30,90"`
		}) (*struct{ Body FunilCadastro }, error) {
			f, err := s.Funil(ctx, in.Dias)
			return &struct{ Body FunilCadastro }{f}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("plataforma-uso", http.MethodGet, "/uso", "CD-09: uso do produto, usuários ativos e empresas em risco"),
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body UsoProduto }, error) {
			u, err := s.Uso(ctx)
			return &struct{ Body UsoProduto }{u}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("plataforma-custos", http.MethodGet, "/custos", "CD-11: custos da plataforma e custo estimado por empresa"),
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body CustosPlataforma }, error) {
			c, err := s.Custos(ctx)
			return &struct{ Body CustosPlataforma }{c}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("plataforma-custos-salvar", http.MethodPut, "/custos", "CD-11: informar os custos mensais e os preços dos planos (com motivo; vai para a auditoria)"),
		func(ctx context.Context, in *struct{ Body CustosEntrada }) (*struct{ Body CustosPlataforma }, error) {
			c, err := s.SalvarCustos(ctx, in.Body)
			return &struct{ Body CustosPlataforma }{c}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("plataforma-seguranca", http.MethodGet, "/seguranca", "CD-12: segurança da plataforma"),
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body SegurancaPlataforma }, error) {
			v, err := s.Seguranca(ctx)
			return &struct{ Body SegurancaPlataforma }{v}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("plataforma-integracoes", http.MethodGet, "/integracoes", "CD-13: integrações por empresa"),
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body IntegracoesPlataforma }, error) {
			v, err := s.Integracoes(ctx)
			return &struct{ Body IntegracoesPlataforma }{v}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("plataforma-suporte", http.MethodGet, "/suporte", "CD-14: fila de suporte («Reportar problema»)"),
		func(ctx context.Context, in *struct {
			Estado string `query:"estado" enum:"aberto,respondido,resolvido," required:"false"`
		}) (*struct{ Body FilaSuporte }, error) {
			f, err := s.FilaSuporte(ctx, in.Estado)
			return &struct{ Body FilaSuporte }{f}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("plataforma-suporte-chamado", http.MethodGet, "/suporte/{id}", "CD-14: conversa de um chamado"),
		func(ctx context.Context, in *httpapi.IDPath) (*struct{ Body ChamadoDetalhe }, error) {
			c, err := s.Chamado(ctx, uuid.MustParse(in.ID))
			return &struct{ Body ChamadoDetalhe }{c}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("plataforma-suporte-responder", http.MethodPost, "/suporte/{id}/respostas", "CD-14: responder um chamado (a resposta também vai por e-mail a quem reportou)"),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body RespostaSuporteEntrada
		}) (*struct{ Body ChamadoDetalhe }, error) {
			c, err := s.ResponderChamado(ctx, uuid.MustParse(in.ID), in.Body)
			return &struct{ Body ChamadoDetalhe }{c}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("plataforma-suporte-resolver", http.MethodPost, "/suporte/{id}/resolucao", "CD-14: resolver ou reabrir um chamado"),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body ResolverChamadoEntrada
		}) (*struct{ Body ChamadoDetalhe }, error) {
			c, err := s.ResolverChamado(ctx, uuid.MustParse(in.ID), in.Body)
			return &struct{ Body ChamadoDetalhe }{c}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("plataforma-avisos", http.MethodGet, "/avisos", "CD-14: avisos para as empresas (faixa no ERP)"),
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body []AvisoConsole }, error) {
			a, err := s.ListarAvisos(ctx)
			return &struct{ Body []AvisoConsole }{a}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("plataforma-avisos-criar", http.MethodPost, "/avisos", "CD-14: publicar um aviso para todas ou algumas empresas (com motivo)", http.StatusCreated),
		func(ctx context.Context, in *struct{ Body AvisoEntrada }) (*struct{ Body AvisoConsole }, error) {
			a, err := s.CriarAviso(ctx, in.Body)
			return &struct{ Body AvisoConsole }{a}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("plataforma-avisos-encerrar", http.MethodPost, "/avisos/{id}/encerrar", "CD-14: retirar um aviso do ar (com motivo)", http.StatusNoContent),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body EncerrarAvisoEntrada
		}) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.EncerrarAviso(ctx, uuid.MustParse(in.ID), in.Body))
		})

	// ---------- Fase 3: operação (CD-15, CD-16, CD-18, CD-20) ----------
	huma.Register(api, op("plataforma-filas", http.MethodGet, "/filas", "CD-15: filas e tarefas"),
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body FilasPlataforma }, error) {
			f, err := s.Filas(ctx)
			return &struct{ Body FilasPlataforma }{f}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("plataforma-filas-reprocessar", http.MethodPost, "/filas/reprocessar", "CD-15: devolver à fila os itens com erro (com motivo; vai para a auditoria)"),
		func(ctx context.Context, in *struct{ Body ReprocessarEntrada }) (*struct{ Body ReprocessarSaida }, error) {
			r, err := s.Reprocessar(ctx, in.Body)
			return &struct{ Body ReprocessarSaida }{r}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("plataforma-recursos", http.MethodGet, "/recursos", "CD-16: recursos em teste liberados por empresa"),
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body []RecursoPlataforma }, error) {
			r, err := s.Recursos(ctx)
			return &struct{ Body []RecursoPlataforma }{r}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("plataforma-recursos-salvar", http.MethodPut, "/recursos/{chave}", "CD-16: criar um recurso ou ativar, limitar e desativar (com motivo; vai para a auditoria)"),
		func(ctx context.Context, in *struct {
			Chave string `path:"chave" pattern:"^[a-z0-9-]{3,40}$"`
			Body  RecursoEntrada
		}) (*struct{ Body RecursoPlataforma }, error) {
			r, err := s.SalvarRecurso(ctx, in.Chave, in.Body)
			return &struct{ Body RecursoPlataforma }{r}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("plataforma-resumo", http.MethodGet, "/resumo", "CD-18: configuração do resumo diário e alertas enviados"),
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body ResumoEstado }, error) {
			r, err := s.Resumo(ctx)
			return &struct{ Body ResumoEstado }{r}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("plataforma-resumo-salvar", http.MethodPut, "/resumo", "CD-18: ativar ou desativar o resumo diário e os alertas (com motivo; vai para a auditoria)"),
		func(ctx context.Context, in *struct{ Body ResumoEntrada }) (*struct{ Body ResumoEstado }, error) {
			r, err := s.SalvarResumo(ctx, in.Body)
			return &struct{ Body ResumoEstado }{r}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("plataforma-resumo-enviar", http.MethodPost, "/resumo/envio", "CD-18: enviar o resumo agora, apenas para você (com motivo)"),
		func(ctx context.Context, in *struct{ Body EnviarResumoEntrada }) (*struct{ Body EnviarResumoSaida }, error) {
			r, err := s.EnviarResumoAgora(ctx, in.Body)
			return &struct{ Body EnviarResumoSaida }{r}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("plataforma-lgpd", http.MethodGet, "/lgpd", "CD-20: pedidos de LGPD e contas canceladas além da retenção"),
		func(ctx context.Context, in *struct {
			Dias int `query:"dias" default:"180" minimum:"30" maximum:"1825" doc:"Retenção das contas canceladas, em dias"`
		}) (*struct{ Body LGPDPlataforma }, error) {
			l, err := s.LGPD(ctx, in.Dias)
			return &struct{ Body LGPDPlataforma }{l}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("plataforma-lgpd-registrar", http.MethodPost, "/lgpd/pedidos", "CD-20: registrar um pedido de exportação ou exclusão de dados (com motivo)", http.StatusCreated),
		func(ctx context.Context, in *struct{ Body PedidoLGPDEntrada }) (*struct{ Body PedidoLGPD }, error) {
			p, err := s.RegistrarPedidoLGPD(ctx, in.Body)
			return &struct{ Body PedidoLGPD }{p}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("plataforma-lgpd-andamento", http.MethodPost, "/lgpd/pedidos/{id}/andamento", "CD-20: andamento de um pedido de LGPD (com motivo)"),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body AndamentoLGPDEntrada
		}) (*struct{ Body PedidoLGPD }, error) {
			p, err := s.AndamentoPedidoLGPD(ctx, uuid.MustParse(in.ID), in.Body)
			return &struct{ Body PedidoLGPD }{p}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("plataforma-lgpd-acessos", http.MethodGet, "/lgpd/acessos", "CD-20: quem acessou o quê de cada empresa pelo console"),
		func(ctx context.Context, in *struct {
			EmpresaID string `query:"empresa_id" format:"uuid" required:"false"`
			Dias      int    `query:"dias" default:"90" minimum:"1" maximum:"3650"`
			Pagina    int    `query:"pagina" default:"1" minimum:"1"`
			PorPag    int    `query:"por_pagina" default:"50" minimum:"1" maximum:"200"`
		}) (*struct{ Body AcessosConsole }, error) {
			var emp uuid.UUID
			if in.EmpresaID != "" {
				emp = uuid.MustParse(in.EmpresaID)
			}
			a, err := s.Acessos(ctx, emp, in.Dias, in.Pagina, in.PorPag)
			return &struct{ Body AcessosConsole }{a}, httpapi.Err(ctx, err)
		})
}

// RegisterEmpresa expõe o que a EMPRESA usa da fase 2: a faixa de avisos da plataforma e o canal de suporte («Reportar problema»).
// Rotas do ERP comum (/v1/avisos-plataforma e /v1/suporte/chamados): qualquer pessoa logada, sempre dentro da própria empresa (RLS).
func (s *Service) RegisterEmpresa(api huma.API) {
	s.registrarSuporte(api)
	huma.Register(api, huma.Operation{OperationID: "listar-avisos-plataforma", Method: http.MethodGet, Path: "/avisos-plataforma", Summary: "Avisos da plataforma em vigor para a empresa (faixa no ERP)", Tags: []string{"Suporte"}, Security: httpapi.Bearer},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body []AvisoERP }, error) {
			a, err := s.AvisosDaEmpresa(ctx)
			return &struct{ Body []AvisoERP }{a}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "listar-recursos-plataforma", Method: http.MethodGet, Path: "/recursos-plataforma", Summary: "Recursos em teste liberados para a empresa", Tags: []string{"Suporte"}, Security: httpapi.Bearer},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body RecursosEmpresa }, error) {
			r, err := s.RecursosDaEmpresa(ctx)
			return &struct{ Body RecursosEmpresa }{r}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "abrir-chamado-suporte", Method: http.MethodPost, Path: "/suporte/chamados", Summary: "Reportar um problema à plataforma", Tags: []string{"Suporte"}, Security: httpapi.Bearer, DefaultStatus: http.StatusCreated},
		func(ctx context.Context, in *struct{ Body EntradaChamado }) (*struct{ Body ChamadoEmpresa }, error) {
			c, err := s.AbrirChamado(ctx, in.Body)
			return &struct{ Body ChamadoEmpresa }{c}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "listar-chamados-suporte", Method: http.MethodGet, Path: "/suporte/chamados", Summary: "Meus relatos e as respostas da plataforma", Tags: []string{"Suporte"}, Security: httpapi.Bearer},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body []ChamadoEmpresa }, error) {
			c, err := s.MeusChamados(ctx)
			return &struct{ Body []ChamadoEmpresa }{c}, httpapi.Err(ctx, err)
		})
}

// registrarSuporte são as rotas do acesso de suporte (CD-17) no host do ERP.
func (s *Service) registrarSuporte(api huma.API) {
	huma.Register(api, huma.Operation{OperationID: "entrar-acesso-suporte", Method: http.MethodPost, Path: "/auth/suporte/entrar", Summary: "Converter o código do acesso de suporte em token (uso único)", Tags: []string{"Suporte"}},
		func(ctx context.Context, in *struct {
			Body struct {
				Codigo string `json:"codigo" minLength:"20" maxLength:"100"`
			}
		}) (*struct{ Body SuporteEntrou }, error) {
			v, err := s.TrocarCodigo(ctx, in.Body.Codigo)
			return &struct{ Body SuporteEntrou }{v}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: httpapi.OperacaoEncerrarSuporte, Method: http.MethodPost, Path: "/auth/suporte/encerrar", Summary: "Encerrar o acesso de suporte", Tags: []string{"Suporte"}, Security: httpapi.Bearer, DefaultStatus: http.StatusNoContent, Metadata: map[string]any{httpapi.MetaSemGuarda: true}},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.SairDoSuporte(ctx))
		})
	huma.Register(api, huma.Operation{OperationID: "obter-config-suporte", Method: http.MethodGet, Path: "/configuracoes/suporte", Summary: "Acesso de suporte da empresa: permissão e histórico", Tags: []string{"Suporte"}, Security: httpapi.Bearer},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body ConfigSuporte }, error) {
			v, err := s.ConfigSuporte(ctx)
			return &struct{ Body ConfigSuporte }{v}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "salvar-config-suporte", Method: http.MethodPut, Path: "/configuracoes/suporte", Summary: "Permitir ou bloquear o acesso de suporte", Tags: []string{"Suporte"}, Security: httpapi.Bearer},
		func(ctx context.Context, in *struct{ Body ConfigSuporteEntrada }) (*struct{ Body ConfigSuporte }, error) {
			v, err := s.SalvarConfigSuporte(ctx, in.Body)
			return &struct{ Body ConfigSuporte }{v}, httpapi.Err(ctx, err)
		})
}
