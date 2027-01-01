package mcpserver

import (
	"context"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/mensageria"
	"nitrous/api/internal/platform/num"
)

type FilaMensagensIn struct {
	Estado string `json:"estado,omitempty" jsonschema:"filtra por estado: pendente, em_andamento, enviada, entregue, lida, morta (falha definitiva) ou bloqueada (sem consentimento ou canal desativado)"`
	Canal  string `json:"canal,omitempty" jsonschema:"whatsapp ou telegram"`
	Pagina int    `json:"pagina,omitempty" jsonschema:"página (começa em 1; 25 por página)"`
}

// CanaisMensagemOut e ConsentimentosMensagemOut: o MCP exige objeto na saída estruturada, então as listas do HTTP saem em {itens: [...]}.
type CanaisMensagemOut struct {
	Itens []mensageria.CanalMensagem `json:"itens"`
}

type ConsentimentosMensagemIn struct {
	Canal   string `json:"canal" jsonschema:"whatsapp ou telegram"`
	Contato string `json:"contato" jsonschema:"telefone com DDD (WhatsApp) ou id do Telegram, com no mínimo 3 caracteres"`
}

type ConsentimentosMensagemOut struct {
	Itens []mensageria.ConsentimentoMensagem `json:"itens"`
}

// addMensageria: leituras dos canais de mensagem (MCP-36). Salvar o canal (credencial do provedor), devolver mensagem à fila (envio real)
// e registrar consentimento (é da pessoa, LGPD) ficam na tela: veja operacaoAceita em mcpparidade/dominios_test.go.
func addMensageria(b *builder, d Deps) {
	b.em(acesso.IASistema)
	ro := &mcp.ToolAnnotations{ReadOnlyHint: true}
	def(b, &mcp.Tool{Name: "listar_canais_mensagem", Description: "Lista os dois canais de mensagem da empresa (whatsapp e telegram): provedor escolhido, se está ativo, remetente, limite por minuto e os provedores disponíveis (vazio: em breve). Informa apenas se há credenciais armazenadas (tem_credenciais): o segredo nunca é retornado. Somente leitura: o canal é configurado pela tela. Exige a permissão config.canais.ver.", Annotations: ro},
		func(ctx context.Context, _ struct{}) (CanaisMensagemOut, error) {
			itens, err := d.Mensageria.Canais(ctx)
			return CanaisMensagemOut{Itens: itens}, err
		})
	def(b, &mcp.Tool{Name: "listar_consentimentos_mensagem", Description: "Histórico de consentimento (concedido ou revogado) de um contato num canal de mensagem, do mais recente para o mais antigo, até 200 registros: quem registrou, quando e a origem. Informa se a empresa pode enviar mensagens ao contato. Somente leitura: o consentimento é registrado ou revogado por um usuário, pela tela. Exige a permissão config.canais.ver.", Annotations: ro},
		func(ctx context.Context, in ConsentimentosMensagemIn) (ConsentimentosMensagemOut, error) {
			itens, err := d.Mensageria.ConsentimentosDe(ctx, in.Canal, in.Contato)
			return ConsentimentosMensagemOut{Itens: itens}, err
		})
	def(b, &mcp.Tool{Name: "listar_fila_mensagens", Description: "Fila de saída de WhatsApp/Telegram da empresa: estado de cada mensagem (pendente, enviada, entregue, lida, morta, bloqueada), tentativas e erro, mais a contagem por estado em «resumo». O destino é mascarado e o texto não é exibido. Exige a permissão config.canais.ver.", Annotations: ro},
		func(ctx context.Context, in FilaMensagensIn) (mensageria.PaginaFila, error) {
			return d.Mensageria.Fila(ctx, mensageria.Filtro{Estado: in.Estado, Canal: in.Canal, Page: in.Pagina, PerPage: 25})
		})
}

// ModelosOficiaisOut: o MCP exige objeto na saída estruturada.
type ModelosOficiaisOut struct {
	Itens []mensageria.ModeloOficial `json:"itens"`
}

type UsoWhatsAppOficialIn struct {
	De  string `json:"de,omitempty" jsonschema:"primeiro dia do período AAAA-MM-DD (padrão: dia 1 do mês atual)"`
	Ate string `json:"ate,omitempty" jsonschema:"último dia do período AAAA-MM-DD (padrão: hoje)"`
}

func addWhatsAppOficial(b *builder, d Deps) {
	b.em(acesso.IASistema)
	ro := &mcp.ToolAnnotations{ReadOnlyHint: true}
	def(b, &mcp.Tool{Name: "estado_whatsapp_oficial", Description: "Estado do WhatsApp oficial (API da Meta) da empresa: se o servidor o tem ativado, se a conta foi conectada na Central de integrações, se o canal de WhatsApp o usa e a janela de 24 h em que o texto livre é permitido (fora dela, apenas modelo aprovado). Nunca devolve token nem segredo. Exige a permissão config.canais.ver (ou permissão de envio).", Annotations: ro},
		func(ctx context.Context, _ struct{}) (mensageria.OficialInfo, error) {
			return d.Mensageria.InfoOficial(ctx)
		})
	def(b, &mcp.Tool{Name: "listar_modelos_whatsapp_oficial", Description: "Modelos de mensagem da conta do WhatsApp oficial da empresa, consultados na Meta: nome, idioma, situação (apenas APPROVED pode ser enviado), categoria de cobrança (utility, marketing, authentication), texto com {{1}}, {{2}}… e quantas variáveis. Somente leitura; o envio de modelo é pela tela, e a resposta ao cliente por responder_conversa (com aprovação). Exige a permissão config.canais.ver (ou permissão de envio).", Annotations: ro},
		func(ctx context.Context, _ struct{}) (ModelosOficiaisOut, error) {
			itens, err := d.Mensageria.ModelosOficiais(ctx)
			return ModelosOficiaisOut{Itens: itens}, err
		})
	def(b, &mcp.Tool{Name: "uso_whatsapp_oficial", Description: "Uso e gasto estimado do WhatsApp oficial (Meta) no período, agrupado por categoria de cobrança (service, utility, marketing, authentication): mensagens enviadas, entregues, lidas, bloqueadas, falhas e estimativa em microdólares de utility, marketing e authentication sobre as mensagens entregues (a Meta cobra na entrega) por tarifas de referência (a Meta pode alterá-las). Serviço: informa o consumo (entregues) de cada mês contra a franquia de 1.000 por número; o excedente é cobrado pela Meta e não está na estimativa. Sem datas, consulta o mês atual até hoje. Exige a permissão config.canais.ver.", Annotations: ro},
		func(ctx context.Context, in UsoWhatsAppOficialIn) (mensageria.UsoWhatsAppOficial, error) {
			return d.Mensageria.UsoOficial(ctx, in.De, in.Ate)
		})
}

type ListarConversasIn struct {
	Busca    string `json:"busca,omitempty" jsonschema:"nome ou telefone do contato"`
	NaoLidas bool   `json:"nao_lidas,omitempty" jsonschema:"apenas conversas com mensagens não lidas"`
	Precisa  bool   `json:"precisa_atendente,omitempty" jsonschema:"apenas as conversas que a IA transferiu para um atendente (ia_estado = precisa_atendente)"`
	Pagina   int    `json:"pagina,omitempty" jsonschema:"página (começa em 1; 30 por página)"`
}

type VerConversaIn struct {
	ID string `json:"id" jsonschema:"id (uuid) da conversa"`
}

type ApagarArquivosSemCadastroIn struct {
	AntesDe   string `json:"antes_de" jsonschema:"o antes_de da faixa de ver_arquivos_sem_cadastro"`
	ContadoEm string `json:"contado_em" jsonschema:"o contado_em de ver_arquivos_sem_cadastro"`
	Selo      string `json:"selo" jsonschema:"o selo da faixa (identifica o conjunto exato dos arquivos)"`
	Arquivos  int    `json:"arquivos" jsonschema:"quantidade de arquivos da faixa (exibida ao aprovador)"`
	Tamanho   string `json:"tamanho" jsonschema:"o tamanho da faixa em MB, conforme retornado (exibido ao aprovador)"`
}

type ResponderConversaIn struct {
	ID    string `json:"id" jsonschema:"id (uuid) da conversa"`
	Texto string `json:"texto" jsonschema:"mensagem ao contato (até 1.500 caracteres)"`
	Chave string `json:"chave,omitempty" jsonschema:"chave de idempotência: repetir com a mesma chave não duplica a resposta"`
}

func addConversas(b *builder, d Deps) {
	b.em(acesso.IASistema)
	def(b, &mcp.Tool{Name: "listar_conversas", Description: "Caixa de conversas de WhatsApp da empresa (mensagens que clientes enviaram e o que a empresa respondeu): contato, prévia, não lidas, se ainda é possível responder (janela de 24 h) e o responsável pelo atendimento (ia_estado: auto = a IA pode responder, precisa_atendente = aguardando um atendente, humano = um atendente assumiu). Exige a permissão conversas.ver.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, in ListarConversasIn) (mensageria.PaginaConversasContato, error) {
			return d.Mensageria.Conversas(ctx, mensageria.FiltroConversas{Busca: in.Busca, NaoLidas: in.NaoLidas, Precisa: in.Precisa, Page: in.Pagina, PerPage: 30})
		})
	def(b, &mcp.Tool{Name: "ver_conversa", Description: "Uma conversa de WhatsApp com as últimas 200 mensagens (entrada e saída, com o estado de cada envio). Não marca como lida. Exige a permissão conversas.ver.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, in VerConversaIn) (mensageria.ConversaContatoDetalhe, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return mensageria.ConversaContatoDetalhe{}, err
			}
			return d.Mensageria.Conversa(ctx, id)
		})
	def(b, &mcp.Tool{Name: "ver_arquivos_sem_cadastro", Description: "Espaço que os arquivos recebidos no WhatsApp de números sem cadastro ocupam, a proporção deles e o que é possível excluir por idade (arquivos, tamanho, corte antes_de e selo de cada faixa). Exige a permissão conversas.ver.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, _ struct{}) (mensageria.EspacoSemCadastro, error) {
			return d.Mensageria.EspacoDeSemCadastro(ctx)
		})
	def(b, &mcp.Tool{Name: "apagar_arquivos_sem_cadastro", Description: "Exclui definitivamente os arquivos antigos recebidos de números sem cadastro (o texto das conversas é mantido; números vinculados a algum cadastro não são incluídos). Copie antes_de, selo, arquivos e tamanho de uma faixa de ver_arquivos_sem_cadastro, e contado_em; apenas aquele conjunto é excluído. Requer escopo mcp:write, a permissão conversas.responder e aprovação.", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(true)}},
		func(ctx context.Context, in ApagarArquivosSemCadastroIn) (mensageria.ArquivosApagados, error) {
			if err := soPelaAprovacao(ctx); err != nil { // apagar arquivo não tem volta
				return mensageria.ArquivosApagados{}, err
			}
			antes, errA := time.Parse(time.RFC3339Nano, in.AntesDe)
			contado, errC := time.Parse(time.RFC3339Nano, in.ContadoEm)
			if errA != nil || errC != nil {
				return mensageria.ArquivosApagados{}, apperr.InvalidMsg("antes_de e contado_em precisam ser data e hora (RFC 3339).")
			}
			return d.Mensageria.ApagarArquivosSemCadastro(ctx, mensageria.ConfirmacaoApagarArquivos{AntesDe: antes, ContadoEm: contado, Selo: in.Selo, Arquivos: in.Arquivos, Tamanho: in.Tamanho})
		})
	def(b, &mcp.Tool{Name: "responder_conversa", Description: "Responde ao contato de uma conversa de WhatsApp, pela fila de saída (aplicam-se limites e tentativas). Apenas dentro de 24 h da última mensagem do contato e nunca a quem pediu para sair. Requer escopo mcp:write, a permissão conversas.responder e aprovação.", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}},
		func(ctx context.Context, in ResponderConversaIn) (mensageria.MensagemFila, error) {
			if err := soPelaAprovacao(ctx); err != nil { // sai mensagem de verdade a uma pessoa de fora (SEG-38)
				return mensageria.MensagemFila{}, err
			}
			id, err := uid(in.ID, "id")
			if err != nil {
				return mensageria.MensagemFila{}, err
			}
			return d.Mensageria.Responder(ctx, id, in.Texto, in.Chave)
		})
}
