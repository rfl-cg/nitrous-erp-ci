package canais

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/httpapi"
)

type perguntasIn struct {
	ContaID      uuid.UUID `query:"conta_id" doc:"Só as perguntas desta conta"`
	AnuncioID    uuid.UUID `query:"anuncio_id" doc:"Só as perguntas deste anúncio (id do anúncio no Nitrous)"`
	ExtAnuncioID string    `query:"ext_anuncio_id" maxLength:"100" doc:"Só as perguntas do anúncio com este código no canal"`
	Estado       string    `query:"estado" enum:"sem_resposta,respondida,encerrada" doc:"Estado da pergunta"`
	Busca        string    `query:"busca" maxLength:"100" doc:"Texto da pergunta ou da resposta, comprador, título ou código do anúncio, código da pergunta"`
	Ordem        string    `query:"ordem" enum:"antigas,recentes" doc:"Padrão: as sem resposta mais antigas primeiro"`
	Page         int       `query:"page" default:"1" minimum:"1"`
	PerPage      int       `query:"per_page" default:"25" minimum:"1" maximum:"200"`
}

type responderIn struct {
	ID   uuid.UUID `path:"id"`
	Body struct {
		Texto string `json:"texto" minLength:"1" maxLength:"2000" doc:"Resposta publicada no anúncio. Sem telefone, e-mail nem endereço de site: o canal bloqueia"`
	}
}

type conversasIn struct {
	ContaID uuid.UUID `query:"conta_id" doc:"Só as conversas desta conta"`
	Filtro  string    `query:"filtro" enum:"aguardando,nao_lidas,respondidas" doc:"aguardando: a última mensagem é do comprador"`
	Busca   string    `query:"busca" maxLength:"100" doc:"Texto da mensagem, comprador ou pacote"`
	Page    int       `query:"page" default:"1" minimum:"1"`
	PerPage int       `query:"per_page" default:"25" minimum:"1" maximum:"200"`
}

type conversaPath struct {
	ContaID uuid.UUID `path:"conta_id"`
	Pacote  string    `path:"pacote" maxLength:"100"`
}

type respRapidaPath struct {
	ID uuid.UUID `path:"id"`
}

// registrarPerguntas expõe a caixa de perguntas e mensagens pós-venda (CV-09), as respostas rápidas e o resumo do selo.
func (s *Service) registrarPerguntas(api huma.API) {
	tag := []string{"Canais de venda"}
	huma.Register(api, huma.Operation{OperationID: "listar-perguntas-canais", Method: http.MethodGet, Path: "/canais/perguntas", Summary: "Listar as perguntas dos compradores nos anúncios",
		Description: "Perguntas dos canais de venda conectados, com o anúncio, a resposta e a meta de 24 h. Filtros: estado (sem resposta, respondida, encerrada), conta, anúncio e busca. As sem resposta vêm da mais antiga para a mais nova. Requer canais.perguntas.ver.",
		Tags:        tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *perguntasIn) (*struct{ Body PaginaPerguntaCanal }, error) {
			out, err := s.ListarPerguntas(ctx, FiltroPerguntas{ContaID: in.ContaID, AnuncioID: in.AnuncioID, ExtAnuncioID: in.ExtAnuncioID, Estado: in.Estado, Busca: in.Busca, Ordem: in.Ordem, Page: in.Page, PerPage: in.PerPage})
			return &struct{ Body PaginaPerguntaCanal }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "resumo-perguntas-canais", Method: http.MethodGet, Path: "/canais/perguntas/resumo", Summary: "Resumo da caixa de perguntas e mensagens",
		Description: "Quantas perguntas esperam resposta (e quantas passaram da meta de 24 h) e quantas mensagens pós-venda não foram lidas. Alimenta o selo da aba. Requer canais.perguntas.ver.",
		Tags:        tag, Security: httpapi.Bearer},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body ResumoPerguntas }, error) {
			out, err := s.ResumoDePerguntas(ctx)
			return &struct{ Body ResumoPerguntas }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "obter-pergunta-canal", Method: http.MethodGet, Path: "/canais/perguntas/{id}", Summary: "Ver uma pergunta",
		Description: "A pergunta, a resposta e o anúncio. Requer canais.perguntas.ver.", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *idPath) (*struct{ Body PerguntaCanal }, error) {
			out, err := s.ObterPergunta(ctx, in.ID)
			return &struct{ Body PerguntaCanal }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "responder-pergunta-canal", Method: http.MethodPost, Path: "/canais/perguntas/{id}/responder", Summary: "Responder uma pergunta no anúncio",
		Description: "Publica a resposta no canal, em nome do vendedor. Confere o tamanho e a ausência de telefone, e-mail e endereço de site (o canal bloqueia). Responde 409 se já foi respondida ou se a conta exige reconexão. Requer canais.perguntas.responder.",
		Tags:        tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *responderIn) (*struct{ Body PerguntaCanal }, error) {
			out, err := s.ResponderPergunta(ctx, in.ID, in.Body.Texto)
			return &struct{ Body PerguntaCanal }{out}, httpapi.Err(ctx, err)
		})

	huma.Register(api, huma.Operation{OperationID: "listar-conversas-canais", Method: http.MethodGet, Path: "/canais/mensagens", Summary: "Listar as conversas pós-venda",
		Description: "Uma linha por pacote do canal, da mais recente para a mais antiga, com as mensagens não lidas e o pedido vinculado. Requer canais.perguntas.ver.", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *conversasIn) (*struct{ Body PaginaConversaCanal }, error) {
			out, err := s.ListarConversas(ctx, FiltroConversas{ContaID: in.ContaID, Filtro: in.Filtro, Busca: in.Busca, Page: in.Page, PerPage: in.PerPage})
			return &struct{ Body PaginaConversaCanal }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "obter-conversa-canal", Method: http.MethodGet, Path: "/canais/mensagens/{conta_id}/{pacote}", Summary: "Ver uma conversa pós-venda",
		Description: "As mensagens do pacote, da mais antiga para a mais nova. Não marca como lida (use «lida»). Requer canais.perguntas.ver.", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *conversaPath) (*struct{ Body ConversaDetalhe }, error) {
			out, err := s.ObterConversa(ctx, in.ContaID, in.Pacote)
			return &struct{ Body ConversaDetalhe }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "marcar-conversa-canal-lida", Method: http.MethodPost, Path: "/canais/mensagens/{conta_id}/{pacote}/lida", Summary: "Marcar as mensagens da conversa como lidas",
		Description: "Requer canais.perguntas.ver.", Tags: tag, Security: httpapi.Bearer, DefaultStatus: http.StatusNoContent},
		func(ctx context.Context, in *conversaPath) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.MarcarConversaLida(ctx, in.ContaID, in.Pacote))
		})
	huma.Register(api, huma.Operation{OperationID: "enviar-mensagem-canal", Method: http.MethodPost, Path: "/canais/mensagens/{conta_id}/{pacote}/enviar", Summary: "Enviar uma mensagem pós-venda ao comprador",
		Description: "Somente em conversa iniciada pelo comprador. Confere o tamanho e a ausência de telefone, e-mail e endereço de site. Requer canais.perguntas.responder.", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *struct {
			ContaID uuid.UUID `path:"conta_id"`
			Pacote  string    `path:"pacote" maxLength:"100"`
			Body    struct {
				Texto string `json:"texto" minLength:"1" maxLength:"2000" doc:"Mensagem ao comprador (o canal limita o tamanho; a conversa informa o máximo)"`
			}
		}) (*struct{ Body ConversaDetalhe }, error) {
			out, err := s.EnviarMensagem(ctx, in.ContaID, in.Pacote, in.Body.Texto)
			return &struct{ Body ConversaDetalhe }{out}, httpapi.Err(ctx, err)
		})

	huma.Register(api, huma.Operation{OperationID: "listar-respostas-rapidas-canais", Method: http.MethodGet, Path: "/canais/respostas-rapidas", Summary: "Listar as respostas rápidas",
		Description: "Modelos de resposta da empresa. Requer canais.perguntas.ver.", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body []RespostaRapida }, error) {
			out, err := s.ListarRespostasRapidas(ctx)
			return &struct{ Body []RespostaRapida }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "criar-resposta-rapida-canal", Method: http.MethodPost, Path: "/canais/respostas-rapidas", Summary: "Criar uma resposta rápida",
		Description: "Até 50 por empresa. O texto não pode ter telefone, e-mail nem endereço de site. Requer canais.perguntas.responder.", Tags: tag, Security: httpapi.Bearer, DefaultStatus: http.StatusCreated},
		func(ctx context.Context, in *struct{ Body RespostaRapidaIn }) (*struct{ Body RespostaRapida }, error) {
			out, err := s.CriarRespostaRapida(ctx, in.Body)
			return &struct{ Body RespostaRapida }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "editar-resposta-rapida-canal", Method: http.MethodPut, Path: "/canais/respostas-rapidas/{id}", Summary: "Editar uma resposta rápida",
		Description: "Requer canais.perguntas.responder.", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *struct {
			ID   uuid.UUID `path:"id"`
			Body RespostaRapidaIn
		}) (*struct{ Body RespostaRapida }, error) {
			out, err := s.EditarRespostaRapida(ctx, in.ID, in.Body)
			return &struct{ Body RespostaRapida }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "excluir-resposta-rapida-canal", Method: http.MethodDelete, Path: "/canais/respostas-rapidas/{id}", Summary: "Excluir uma resposta rápida",
		Description: "Requer canais.perguntas.responder.", Tags: tag, Security: httpapi.Bearer, DefaultStatus: http.StatusNoContent},
		func(ctx context.Context, in *respRapidaPath) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.ExcluirRespostaRapida(ctx, in.ID))
		})
}
