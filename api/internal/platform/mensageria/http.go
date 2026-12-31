package mensageria

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/httpapi"
)

// Register expõe os canais, o consentimento e a fila. As leituras (canais, consentimentos e fila) aceitam config.canais ou config.canais.ver; as gravações exigem config.canais.
func (s *Service) Register(api huma.API) {
	tag := []string{"Canais de mensagem"}
	huma.Register(api, huma.Operation{OperationID: "listar-canais-mensagem", Method: http.MethodGet, Path: "/canais-mensagem", Summary: "Listar os canais de mensagem (WhatsApp e Telegram)",
		Description: "Sempre os dois tipos. Sem provedor implementado o canal não pode ser ativado («em breve»). Requer config.canais ou config.canais.ver.", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body []CanalMensagem }, error) {
			out, err := s.Canais(ctx)
			return &struct{ Body []CanalMensagem }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "salvar-canal-mensagem", Method: http.MethodPut, Path: "/canais-mensagem/{tipo}", Summary: "Configurar o canal de um tipo",
		Description: "Cria ou altera o canal. As credenciais são apenas recebidas, nunca retornadas. Requer config.canais.", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *struct {
			Tipo string `path:"tipo" enum:"whatsapp,telegram"`
			Body CanalMensagemInput
			httpapi.VersaoQuery
		}) (*struct{ Body CanalMensagem }, error) {
			out, err := s.SalvarCanal(ctx, in.Tipo, in.Body, in.VersaoEsperada())
			return &struct{ Body CanalMensagem }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "listar-fila-mensagens", Method: http.MethodGet, Path: "/canais-mensagem/fila", Summary: "Fila de saída das mensagens",
		Description: "Da mais nova para a mais antiga, com o destino mascarado e sem o texto. «resumo» conta a fila por estado. Requer config.canais ou config.canais.ver.", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *struct {
			Estado  string `query:"estado" enum:"pendente,em_andamento,enviada,entregue,lida,morta,bloqueada,"`
			Canal   string `query:"canal" enum:"whatsapp,telegram,"`
			Page    int    `query:"page" default:"1" minimum:"1"`
			PerPage int    `query:"per_page" default:"25" minimum:"1" maximum:"200"`
		}) (*struct{ Body PaginaFila }, error) {
			out, err := s.Fila(ctx, Filtro{Estado: in.Estado, Canal: in.Canal, Page: in.Page, PerPage: in.PerPage})
			return &struct{ Body PaginaFila }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "reenviar-mensagem-fila", Method: http.MethodPost, Path: "/canais-mensagem/fila/{id}/reenviar", Summary: "Devolver à fila uma mensagem morta ou bloqueada",
		Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *struct {
			ID uuid.UUID `path:"id"`
		}) (*struct{ Body MensagemFila }, error) {
			out, err := s.Reenviar(ctx, in.ID)
			return &struct{ Body MensagemFila }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "listar-consentimentos-mensagem", Method: http.MethodGet, Path: "/canais-mensagem/consentimentos", Summary: "Histórico de consentimento de um contato",
		Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *struct {
			Canal   string `query:"canal" enum:"whatsapp,telegram"`
			Contato string `query:"contato" minLength:"3"`
		}) (*struct{ Body []ConsentimentoMensagem }, error) {
			out, err := s.ConsentimentosDe(ctx, in.Canal, in.Contato)
			return &struct{ Body []ConsentimentoMensagem }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "registrar-consentimento-mensagem", Method: http.MethodPost, Path: "/canais-mensagem/consentimentos", Summary: "Registrar consentimento ou revogação (opt-in e opt-out)",
		Description: "Acrescenta ao histórico (quem, quando, canal e origem). Mensagens a clientes só são enviadas a contatos com consentimento concedido.", Tags: tag, Security: httpapi.Bearer, DefaultStatus: http.StatusCreated},
		func(ctx context.Context, in *struct{ Body ConsentimentoMensagemInput }) (*struct{ Body ConsentimentoMensagem }, error) {
			out, err := s.RegistrarConsentimento(ctx, in.Body)
			return &struct{ Body ConsentimentoMensagem }{out}, httpapi.Err(ctx, err)
		})

	// ---------- CH: conexão do número, modelos, conversas ----------
	huma.Register(api, huma.Operation{OperationID: "estado-conexao-whatsapp", Method: http.MethodGet, Path: "/canais-mensagem/whatsapp/conexao", Summary: "Estado do número de WhatsApp da empresa",
		Description: "Consulta o provedor. Requer config.canais.", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body ConexaoWhatsApp }, error) {
			out, err := s.EstadoConexao(ctx)
			return &struct{ Body ConexaoWhatsApp }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "conectar-whatsapp", Method: http.MethodPost, Path: "/canais-mensagem/whatsapp/conectar", Summary: "Conectar o número da empresa (QR code)",
		Description: "Cria a instância da empresa no provedor, configura o recebimento das mensagens e devolve o QR code para parear o celular. Requer config.canais.", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body ConexaoWhatsApp }, error) {
			out, err := s.Conectar(ctx)
			return &struct{ Body ConexaoWhatsApp }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "desconectar-whatsapp", Method: http.MethodPost, Path: "/canais-mensagem/whatsapp/desconectar", Summary: "Desconectar o número da empresa",
		Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body ConexaoWhatsApp }, error) {
			out, err := s.Desconectar(ctx)
			return &struct{ Body ConexaoWhatsApp }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "listar-modelos-mensagem", Method: http.MethodGet, Path: "/canais-mensagem/modelos", Summary: "Modelos de texto das mensagens a clientes",
		Description: "Quatro modelos (pedido, orçamento, cobrança e situação); sem texto salvo vale o padrão. Requer config.canais.", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body []Modelo }, error) {
			out, err := s.Modelos(ctx)
			return &struct{ Body []Modelo }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "salvar-modelo-mensagem", Method: http.MethodPut, Path: "/canais-mensagem/modelos/{tipo}", Summary: "Salvar o texto de um modelo",
		Description: "Texto vazio volta ao padrão. Variável desconhecida é recusada. Requer config.canais.", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *struct {
			Tipo string `path:"tipo" enum:"pedido,orcamento,cobranca,situacao"`
			Body struct {
				Texto string `json:"texto" maxLength:"1500"`
			}
		}) (*struct{ Body Modelo }, error) {
			out, err := s.SalvarModelo(ctx, in.Tipo, in.Body.Texto)
			return &struct{ Body Modelo }{out}, httpapi.Err(ctx, err)
		})

	// ---------- WhatsApp oficial (Meta, Cloud API): estado, modelos aprovados e envio ----------
	huma.Register(api, huma.Operation{OperationID: "estado-whatsapp-oficial", Method: http.MethodGet, Path: "/canais-mensagem/whatsapp/oficial", Summary: "Estado do WhatsApp oficial (Meta) da empresa",
		Description: "Indica se o servidor tem o transporte ativado, se a empresa conectou a conta na Central de integrações, se o canal o usa e a janela de 24 h. O número e o endereço do webhook só são retornados a config.canais ou config.canais.ver. Nunca devolve credencial.", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body OficialInfo }, error) {
			out, err := s.InfoOficial(ctx)
			return &struct{ Body OficialInfo }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "listar-modelos-whatsapp-oficial", Method: http.MethodGet, Path: "/canais-mensagem/whatsapp/oficial/modelos", Summary: "Modelos de mensagem da conta do WhatsApp oficial",
		Description: "Consulta na Meta os modelos da conta da empresa (nome, idioma, situação, categoria de cobrança e variáveis). Apenas os aprovados podem ser enviados. Requer config.canais, config.canais.ver, conversas.responder, vendas.*.editar ou financeiro.boletos.editar.", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body []ModeloOficial }, error) {
			out, err := s.ModelosOficiais(ctx)
			return &struct{ Body []ModeloOficial }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "enviar-whatsapp-oficial", Method: http.MethodPost, Path: "/canais-mensagem/whatsapp/oficial/enviar", Summary: "Enviar uma mensagem pelo WhatsApp oficial",
		Description: "Texto livre (apenas se o cliente escreveu nas últimas 24 h; fora desse prazo a resposta é 409 com o motivo) ou modelo aprovado com as variáveis. É enviado pela fila de saída (limites, tentativas e consentimento). Requer conversas.responder.", Tags: tag, Security: httpapi.Bearer, DefaultStatus: http.StatusCreated},
		func(ctx context.Context, in *struct{ Body EnvioOficial }) (*struct{ Body MensagemFila }, error) {
			out, err := s.EnviarOficial(ctx, in.Body)
			return &struct{ Body MensagemFila }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "uso-whatsapp-oficial", Method: http.MethodGet, Path: "/canais-mensagem/whatsapp/oficial/uso", Summary: "Uso e gasto estimado do WhatsApp oficial por categoria da Meta",
		Description: "Conta as mensagens enviadas pelo WhatsApp oficial no período (fuso de Brasília) por categoria da Meta (service, utility, marketing, authentication) com estimativa em microdólares (utility, marketing e authentication) sobre as mensagens entregues e o consumo mensal (entregues) da franquia de 1.000 mensagens de serviço por número, cujo excedente a Meta cobra e não entra na estimativa. Sem datas, usa do dia 1 do mês até hoje. Requer config.canais ou config.canais.ver.", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *struct {
			De  string `query:"de" doc:"Data inicial (AAAA-MM-DD, padrão: dia 1 do mês atual)"`
			Ate string `query:"ate" doc:"Data final (AAAA-MM-DD, padrão: hoje)"`
		}) (*struct{ Body UsoWhatsAppOficial }, error) {
			out, err := s.UsoOficial(ctx, in.De, in.Ate)
			return &struct{ Body UsoWhatsAppOficial }{out}, httpapi.Err(ctx, err)
		})

	ctag := []string{"Conversas"}
	huma.Register(api, huma.Operation{OperationID: "listar-conversas", Method: http.MethodGet, Path: "/conversas", Summary: "Caixa de conversas dos canais de mensagem",
		Description: "Mais recentes primeiro. Requer conversas.ver.", Tags: ctag, Security: httpapi.Bearer},
		func(ctx context.Context, in *struct {
			Busca      string `query:"busca" maxLength:"80"`
			NaoLidas   bool   `query:"nao_lidas"`
			Arquivadas bool   `query:"arquivadas"`
			Precisa    bool   `query:"precisa_atendente" doc:"Apenas as conversas que aguardam um atendente (CH-IA)"`
			Page       int    `query:"page" default:"1" minimum:"1"`
			PerPage    int    `query:"per_page" default:"30" minimum:"1" maximum:"100"`
		}) (*struct{ Body PaginaConversasContato }, error) {
			out, err := s.Conversas(ctx, FiltroConversas{Busca: in.Busca, NaoLidas: in.NaoLidas, Arquivada: in.Arquivadas, Precisa: in.Precisa, Page: in.Page, PerPage: in.PerPage})
			return &struct{ Body PaginaConversasContato }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "ver-conversa", Method: http.MethodGet, Path: "/conversas/{id}", Summary: "Uma conversa com as últimas mensagens",
		Description: "Não marca como lida. Requer conversas.ver.", Tags: ctag, Security: httpapi.Bearer},
		func(ctx context.Context, in *struct {
			ID uuid.UUID `path:"id"`
		}) (*struct{ Body ConversaContatoDetalhe }, error) {
			out, err := s.Conversa(ctx, in.ID)
			return &struct{ Body ConversaContatoDetalhe }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "baixar-arquivo-conversa", Method: http.MethodGet, Path: "/conversas/{id}/mensagens/{msg}/arquivo", Summary: "Baixar o arquivo enviado pelo cliente",
		Description: "Foto, áudio ou documento de uma mensagem recebida. Apenas imagem e PDF abrem no navegador; os demais são baixados. Requer conversas.ver.", Tags: ctag, Security: httpapi.Bearer},
		func(ctx context.Context, in *struct {
			ID  uuid.UUID `path:"id"`
			Msg uuid.UUID `path:"msg"`
		}) (*httpapi.ArquivoOut, error) {
			nome, mime, dados, err := s.ArquivoDaConversa(ctx, in.ID, in.Msg)
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			out := httpapi.ArquivoSeguro(dados, nome, mime)
			out.CacheControl = "private, no-store"
			return out, nil
		})
	huma.Register(api, huma.Operation{OperationID: "apagar-arquivo-conversa", Method: http.MethodDelete, Path: "/conversas/{id}/mensagens/{msg}/arquivo", Summary: "Excluir o arquivo enviado pelo cliente",
		Description: "Remove o arquivo armazenado (a mensagem permanece na conversa) e registra na auditoria. Requer conversas.responder.", Tags: ctag, Security: httpapi.Bearer, DefaultStatus: http.StatusNoContent},
		func(ctx context.Context, in *struct {
			ID  uuid.UUID `path:"id"`
			Msg uuid.UUID `path:"msg"`
		}) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.RemoverArquivoDaConversa(ctx, in.ID, in.Msg))
		})
	huma.Register(api, huma.Operation{OperationID: "ver-arquivos-sem-cadastro", Method: http.MethodGet, Path: "/conversas/espaco-sem-cadastro", Summary: "Espaço dos arquivos de números sem cadastro",
		Description: "Espaço ocupado pelos números sem cadastro, sua proporção e o que é possível excluir por idade. Requer conversas.ver.", Tags: ctag, Security: httpapi.Bearer},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body EspacoSemCadastro }, error) {
			out, err := s.EspacoDeSemCadastro(ctx)
			return &struct{ Body EspacoSemCadastro }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "apagar-arquivos-sem-cadastro", Method: http.MethodPost, Path: "/conversas/espaco-sem-cadastro/apagar", Summary: "Excluir os arquivos antigos de números sem cadastro",
		Description: "Exclui de uma só vez os arquivos da faixa confirmada, de números sem cadastro (as mensagens são mantidas), e registra na auditoria. Se o conjunto foi alterado desde a contagem, responde 409 e nada é excluído. Requer conversas.responder.", Tags: ctag, Security: httpapi.Bearer},
		func(ctx context.Context, in *struct{ Body ConfirmacaoApagarArquivos }) (*struct{ Body ArquivosApagados }, error) {
			out, err := s.ApagarArquivosSemCadastro(ctx, in.Body)
			return &struct{ Body ArquivosApagados }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "marcar-conversa-lida", Method: http.MethodPost, Path: "/conversas/{id}/lida", Summary: "Marcar a conversa como lida (ou não lida)",
		Description: "Requer conversas.responder.", Tags: ctag, Security: httpapi.Bearer, DefaultStatus: http.StatusNoContent},
		func(ctx context.Context, in *struct {
			ID   uuid.UUID `path:"id"`
			Body struct {
				Lida bool `json:"lida" default:"true"`
			}
		}) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.MarcarLida(ctx, in.ID, in.Body.Lida))
		})
	huma.Register(api, huma.Operation{OperationID: "arquivar-conversa", Method: http.MethodPost, Path: "/conversas/{id}/arquivar", Summary: "Arquivar ou reabrir a conversa",
		Description: "Mensagem nova do contato reabre. Requer conversas.responder.", Tags: ctag, Security: httpapi.Bearer, DefaultStatus: http.StatusNoContent},
		func(ctx context.Context, in *struct {
			ID   uuid.UUID `path:"id"`
			Body struct {
				Arquivar bool `json:"arquivar" default:"true"`
			}
		}) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.Arquivar(ctx, in.ID, in.Body.Arquivar))
		})
	huma.Register(api, huma.Operation{OperationID: "responder-conversa", Method: http.MethodPost, Path: "/conversas/{id}/responder", Summary: "Responder ao contato",
		Description: "É enviado pela fila de saída (limites e tentativas). Apenas dentro de 24 h da última mensagem do contato e nunca para quem pediu para sair. Requer conversas.responder.", Tags: ctag, Security: httpapi.Bearer, DefaultStatus: http.StatusCreated},
		func(ctx context.Context, in *struct {
			ID   uuid.UUID `path:"id"`
			Body struct {
				Texto string `json:"texto" minLength:"1" maxLength:"1500"`
				Chave string `json:"chave,omitempty" required:"false" maxLength:"80" doc:"Opcional: repetir a chamada com a mesma chave não duplica a mensagem"`
			}
		}) (*struct{ Body MensagemFila }, error) {
			out, err := s.Responder(ctx, in.ID, in.Body.Texto, in.Body.Chave)
			return &struct{ Body MensagemFila }{out}, httpapi.Err(ctx, err)
		})
}

// RegisterTeste (só dev, test e CI) simula uma mensagem recebida do cliente, sem a Evolution.
func (s *Service) RegisterTeste(api huma.API) {
	huma.Register(api, huma.Operation{OperationID: "teste-mensageria-arquivo", Method: http.MethodPost, Path: "/teste/mensageria/arquivo", Summary: "Simular um arquivo recebido (apenas fora de produção)",
		Tags: []string{"Canais de mensagem"}, Security: httpapi.Bearer, DefaultStatus: http.StatusNoContent},
		func(ctx context.Context, in *struct {
			Body struct {
				Contato   string `json:"contato" minLength:"8" maxLength:"30"` // texto.MaxTelefone
				Categoria string `json:"categoria" enum:"imagem,audio,documento"`
				Nome      string `json:"nome,omitempty" required:"false" maxLength:"120"`
				Conteudo  []byte `json:"conteudo" doc:"Os bytes do arquivo, em base64"`
			}
		}) (*struct{}, error) {
			if err := s.exigir(ctx); err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			return nil, httpapi.Err(ctx, s.SimularArquivo(ctx, in.Body.Contato, in.Body.Categoria, in.Body.Nome, in.Body.Conteudo))
		})
	huma.Register(api, huma.Operation{OperationID: "teste-mensageria-entrada", Method: http.MethodPost, Path: "/teste/mensageria/entrada", Summary: "Simular uma mensagem recebida (apenas fora de produção)",
		Tags: []string{"Canais de mensagem"}, Security: httpapi.Bearer, DefaultStatus: http.StatusNoContent},
		func(ctx context.Context, in *struct {
			Body struct {
				Contato string `json:"contato" minLength:"8" maxLength:"30"` // texto.MaxTelefone
				Texto   string `json:"texto" minLength:"1" maxLength:"1500"`
			}
		}) (*struct{}, error) {
			if err := s.exigir(ctx); err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			return nil, httpapi.Err(ctx, s.SimularEntrada(ctx, in.Body.Contato, in.Body.Texto))
		})
}
