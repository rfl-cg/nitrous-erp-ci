package mcpserver

import (
	"context"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/marketing"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/idempotencia"
	"nitrous/api/internal/platform/num"
)

type marketingID struct {
	ID uuid.UUID `json:"id" jsonschema:"id (uuid) do registro: cliente, etiqueta, promoção ou bloqueio, conforme a ferramenta"`
}

// CriarRascunhoPromocaoIn é a entrada de criar_rascunho_promocao, com a chave de repetição (GRAVA-77).
type CriarRascunhoPromocaoIn struct {
	marketing.SalvarCampanhaMarketing
	IdempotencyKey string `json:"idempotency_key,omitempty" jsonschema:"chave de idempotência (até 64 caracteres): repetir a chamada com a mesma chave e o mesmo conteúdo devolve a mesma resposta, sem gravar novamente"`
}

func registrarMarketing(b *builder, s *marketing.Service) {
	b.em(acesso.IAMarketing)
	def(b, &mcp.Tool{Name: "listar_campanhas_marketing", Description: "Lista as campanhas de marketing (o cadastro de campanhas do ROI, não as promoções por e-mail), com busca por nome ou canal e paginação. Exige marketing.campanhas.ver ou marketing.campanhas.editar.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, in struct {
			Busca  string `json:"busca,omitempty" jsonschema:"texto da busca"`
			Pagina int    `json:"pagina,omitempty" jsonschema:"página (começa em 1)"`
		}) (httpapi.Page[marketing.CampanhaROIResumo], error) {
			return s.CampanhasROI(ctx, marketing.FiltroCampanhasROI{ListParams: httpapi.ListParams{Q: in.Busca, Page: in.Pagina}}, false)
		})
	def(b, &mcp.Tool{Name: "consultar_roi", Description: "Retorno sobre investimento em campanhas, promoções de produto ou compras. Exige acesso aos custos e ao relatório correspondente.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, in struct {
			Tipo   string `json:"tipo" jsonschema:"campanhas, promocoes ou compras"`
			De     string `json:"de" jsonschema:"Início (AAAA-MM-DD)"`
			Ate    string `json:"ate" jsonschema:"Fim (AAAA-MM-DD)"`
			Busca  string `json:"busca,omitempty" jsonschema:"texto da busca"`
			Pagina int    `json:"pagina,omitempty" jsonschema:"página (começa em 1)"`
		}) (httpapi.Page[marketing.LinhaRelatorioROI], error) {
			return s.RelatorioROI(ctx, marketing.FiltroRelatorioROI{Tipo: in.Tipo, De: in.De, Ate: in.Ate, ListParams: httpapi.ListParams{Q: in.Busca, Page: in.Pagina}})
		})

	def(b, &mcp.Tool{Name: "relatorio_promocao", Description: "Mostra o desempenho de uma promoção por e-mail pelo id: funil de envio e a página de destinatários. Exige marketing.promocoes.ver, marketing.promocoes.editar ou marketing.promocoes.enviar.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, in struct {
			marketingID
			Pagina int `json:"pagina,omitempty" jsonschema:"página (começa em 1)"`
		}) (marketing.RelatorioCampanhaMarketing, error) {
			return s.RelatorioCampanha(ctx, in.ID, marketing.FiltrosRelatorioMarketing{ListParams: httpapi.ListParams{Page: in.Pagina}})
		})
	if b.aprov != nil {
		def(b, &mcp.Tool{Name: "enviar_promocao", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(true)}, Description: "Agenda uma promoção por e-mail para envio (a fila de envio) e devolve a promoção. O agente apenas solicita: o envio ocorre quando um usuário aprova o pedido. Exige marketing.promocoes.enviar."},
			func(ctx context.Context, in struct {
				marketingID
				marketing.AgendarCampanhaMarketing
			}) (marketing.CampanhaMarketing, error) {
				if err := soPelaAprovacao(ctx); err != nil {
					return marketing.CampanhaMarketing{}, err
				}
				return s.AgendarCampanha(ctx, in.ID, in.AgendarCampanhaMarketing)
			})
	}

	def(b, &mcp.Tool{Name: "listar_promocoes_email", Description: "Lista as promoções por e-mail (rascunho, agendada, enviada…), com busca e situação. As promoções que aplicam preço no pedido são `listar_promocoes`.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, in struct {
			Busca    string `json:"busca,omitempty" jsonschema:"texto da busca"`
			Pagina   int    `json:"pagina,omitempty" jsonschema:"página (começa em 1)"`
			Situacao string `json:"situacao,omitempty" jsonschema:"Situação da promoção. Valores: rascunho, agendada, enviando, pausada, enviada, cancelada"`
		}) (httpapi.Page[marketing.CampanhaMarketing], error) {
			return s.Campanhas(ctx, marketing.FiltrosCampanhaMarketing{ListParams: httpapi.ListParams{Q: in.Busca, Page: in.Pagina}, Situacao: in.Situacao})
		})
	def(b, &mcp.Tool{Name: "criar_rascunho_promocao", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}, Description: "Cria uma promoção por e-mail em rascunho, sem enviar nada, e devolve a promoção salva. Exige marketing.promocoes.editar; exige aprovação humana quando o agente usa a chave de API (mcp:write)."},
		func(ctx context.Context, in CriarRascunhoPromocaoIn) (marketing.CampanhaMarketing, error) {
			ctx, err := idempotencia.ComChave(ctx, "mcp:criar-rascunho-promocao", in.IdempotencyKey, in.SalvarCampanhaMarketing)
			if err != nil {
				return marketing.CampanhaMarketing{}, err
			}
			return s.SalvarCampanha(ctx, uuid.Nil, in.SalvarCampanhaMarketing)
		})

	def(b, &mcp.Tool{Name: "ver_consentimento_email", Description: "Mostra se o cliente aceita promoções por e-mail (consentimento ativo, origem, data e bloqueio) e o histórico de mudanças, pelo id do cliente. Exige cadastros.clientes.ver ou cadastros.clientes.editar.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, in marketingID) (marketing.ConsentimentoEmail, error) {
			return s.Consentimento(ctx, in.ID)
		})
	def(b, &mcp.Tool{Name: "registrar_consentimento_email", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}, Description: "Registra que o cliente deixou de aceitar promoções por e-mail (ativo=false, com a origem) e devolve o consentimento atualizado; o agente não pode registrar autorização (ativo=true). Exige cadastros.clientes.editar; exige aprovação humana quando o agente usa a chave de API (mcp:write)."},
		func(ctx context.Context, in struct {
			marketingID
			marketing.AlterarConsentimentoEmail
		}) (marketing.ConsentimentoEmail, error) {
			return s.AlterarConsentimento(ctx, in.ID, in.AlterarConsentimentoEmail)
		})
	def(b, &mcp.Tool{Name: "listar_bloqueios_promocoes", Description: "Lista os endereços bloqueados para promoções por e-mail da empresa, com busca e filtro por motivo, em páginas, e os totais por motivo. Exige marketing.bloqueios.ver ou marketing.bloqueios.editar.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, in struct {
			Busca  string `json:"busca,omitempty" jsonschema:"texto da busca"`
			Motivo string `json:"motivo,omitempty" jsonschema:"motivo do bloqueio"`
			Pagina int    `json:"pagina,omitempty" jsonschema:"página (começa em 1)"`
		}) (marketing.PaginaBloqueiosMarketing, error) {
			return s.Bloqueios(ctx, httpapi.ListParams{Q: in.Busca, Page: in.Pagina}, in.Motivo)
		})
	def(b, &mcp.Tool{Name: "bloquear_emails_promocoes", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}, Description: "Bloqueia endereços de e-mail para que não recebam promoções da empresa; não devolve dados. Exige marketing.bloqueios.editar; exige aprovação humana quando o agente usa a chave de API (mcp:write)."},
		func(ctx context.Context, in marketing.CriarBloqueiosMarketing) (struct{}, error) {
			return struct{}{}, s.Bloquear(ctx, in)
		})
	def(b, &mcp.Tool{Name: "liberar_bloqueio_promocoes", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}, Description: "Libera um endereço de e-mail do bloqueio de promoções (bloqueio manual ou por devolução), pelo id do bloqueio; não devolve dados. Exige marketing.bloqueios.editar; exige aprovação humana quando o agente usa a chave de API (mcp:write)."},
		func(ctx context.Context, in marketingID) (struct{}, error) {
			return struct{}{}, s.LiberarBloqueio(ctx, in.ID)
		})

	def(b, &mcp.Tool{Name: "listar_etiquetas_clientes", Description: "Lista as etiquetas de clientes da empresa, com busca por nome e paginação, para segmentar promoções. Exige permissão de ver clientes (cadastros.clientes.ver ou .editar) ou de ver promoções.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, in struct {
			Busca  string `json:"busca,omitempty" jsonschema:"texto da busca"`
			Pagina int    `json:"pagina,omitempty" jsonschema:"página (começa em 1)"`
		}) (httpapi.Page[marketing.EtiquetaCliente], error) {
			return s.Etiquetas(ctx, httpapi.ListParams{Q: in.Busca, Page: in.Pagina})
		})
	def(b, &mcp.Tool{Name: "salvar_etiqueta_cliente", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}, Description: "Cria uma etiqueta de clientes ou, com id, renomeia a que já existe, e devolve a etiqueta. Exige cadastros.clientes.editar; exige aprovação humana quando o agente usa a chave de API (mcp:write)."},
		func(ctx context.Context, in struct {
			ID *uuid.UUID `json:"id,omitempty" jsonschema:"id (uuid) da etiqueta; vazio: criar uma nova"`
			marketing.NomeEtiquetaCliente
		}) (marketing.EtiquetaCliente, error) {
			id, err := uidDeRegistroOpcional(in.ID, "id")
			if err != nil {
				return marketing.EtiquetaCliente{}, err
			}
			return s.SalvarEtiqueta(ctx, id, in.NomeEtiquetaCliente)
		})
	def(b, &mcp.Tool{Name: "excluir_etiqueta_cliente", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(true)}, Description: "Exclui uma etiqueta de clientes pelo id, com todos os vínculos dela; não devolve dados. Exige cadastros.clientes.editar; exige aprovação humana quando o agente usa a chave de API (mcp:write)."},
		func(ctx context.Context, in marketingID) (struct{}, error) {
			return struct{}{}, s.ExcluirEtiqueta(ctx, in.ID)
		})
	def(b, &mcp.Tool{Name: "ver_etiquetas_cliente", Description: "Lista as etiquetas vinculadas a um cliente, pelo id do cliente. Exige cadastros.clientes.ver ou cadastros.clientes.editar.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, in marketingID) ([]marketing.EtiquetaCliente, error) {
			return s.EtiquetasDoCliente(ctx, in.ID)
		})
	def(b, &mcp.Tool{Name: "vincular_etiquetas_cliente", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(true)}, Description: "Substitui todas as etiquetas de um cliente pela lista informada (lista vazia remove todas) e devolve as etiquetas do cliente. Exige cadastros.clientes.editar; exige aprovação humana quando o agente usa a chave de API (mcp:write)."},
		func(ctx context.Context, in struct {
			marketingID
			marketing.VinculosEtiquetaCliente
		}) ([]marketing.EtiquetaCliente, error) {
			return s.VincularEtiquetas(ctx, in.ID, in.VinculosEtiquetaCliente)
		})

	def(b, &mcp.Tool{Name: "contar_publico_promocao", Description: "Conta quantos clientes atendem às condições de um público de promoção (com e-mail, com consentimento, fora do bloqueio, duplicados) e devolve uma amostra paginada; não salva nada. Exige marketing.promocoes.ver ou marketing.promocoes.editar.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, in struct {
			marketing.CondicoesPublicoMarketing
			Pagina int `json:"pagina,omitempty" jsonschema:"página (começa em 1)"`
		}) (marketing.ContagemPublicoMarketing, error) {
			return s.ContarPublico(ctx, in.CondicoesPublicoMarketing, httpapi.ListParams{Page: in.Pagina})
		})
	def(b, &mcp.Tool{Name: "listar_publicos_promocao", Description: "Lista os públicos salvos (conjuntos nomeados de condições) para promoções por e-mail, com busca e paginação. Exige marketing.promocoes.ver ou marketing.promocoes.editar.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, in struct {
			Busca  string `json:"busca,omitempty" jsonschema:"texto da busca"`
			Pagina int    `json:"pagina,omitempty" jsonschema:"página (começa em 1)"`
		}) (httpapi.Page[marketing.PublicoSalvoMarketing], error) {
			return s.Publicos(ctx, httpapi.ListParams{Q: in.Busca, Page: in.Pagina})
		})
	def(b, &mcp.Tool{Name: "salvar_publico_promocao", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}, Description: "Salva um público de promoção (nome e condições combinadas por E ou OU) e devolve o público salvo. Exige marketing.promocoes.editar; exige aprovação humana quando o agente usa a chave de API (mcp:write)."},
		func(ctx context.Context, in marketing.SalvarPublicoMarketing) (marketing.PublicoSalvoMarketing, error) {
			return s.SalvarPublico(ctx, in)
		})

	def(b, &mcp.Tool{Name: "preparar_pedido_consentimento_whatsapp", Description: "Prepara um link de WhatsApp com a mensagem pronta para o operador solicitar ao cliente o consentimento de promoções por e-mail; não envia nada. Exige cadastros.clientes.editar.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, in marketingID) (marketing.PedidoConsentimentoWhatsApp, error) {
			return s.PedirConsentimentoWhatsApp(ctx, in.ID)
		})

	addMarketingParidade(b, s) // MCP-54
	addMarketingJornadas(b, s) // CRM-G13
}
