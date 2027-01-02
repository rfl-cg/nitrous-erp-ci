package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/canais"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/num"
)

type ListarPerguntasCanaisIn struct {
	ContaID string `json:"conta_id,omitempty" jsonschema:"id (uuid) da conta; vazio: todas"`
	Estado  string `json:"estado,omitempty" jsonschema:"sem_resposta, respondida ou encerrada; vazio: todas (as sem resposta primeiro)"`
	Busca   string `json:"busca,omitempty" jsonschema:"texto da pergunta ou da resposta, comprador, título ou código do anúncio"`
	Pagina  int    `json:"pagina,omitempty" jsonschema:"página (começa em 1; 25 por página)"`
}

type PerguntaCanalIn struct {
	PerguntaID string `json:"pergunta_id" jsonschema:"id (uuid) da pergunta, conforme retornado em listar_perguntas_canais"`
}

type ResponderPerguntaCanalIn struct {
	PerguntaID string `json:"pergunta_id" jsonschema:"id (uuid) da pergunta"`
	Texto      string `json:"texto" jsonschema:"resposta publicada no anúncio; até o máximo do canal (2000 no Mercado Livre); sem telefone, e-mail nem endereço de site"`
}

type ListarConversasCanaisIn struct {
	ContaID string `json:"conta_id,omitempty" jsonschema:"id (uuid) da conta; vazio: todas"`
	Filtro  string `json:"filtro,omitempty" jsonschema:"aguardando (a última mensagem é do comprador), nao_lidas ou respondidas"`
	Busca   string `json:"busca,omitempty" jsonschema:"texto da mensagem, comprador ou pacote"`
	Pagina  int    `json:"pagina,omitempty" jsonschema:"página (começa em 1; 25 por página)"`
}

type ConversaCanalIn struct {
	ContaID string `json:"conta_id" jsonschema:"id (uuid) da conta"`
	Pacote  string `json:"pacote" jsonschema:"pacote do canal (ext_pack_id), conforme retornado em listar_conversas_canais"`
}

type EnviarMensagemCanalIn struct {
	ContaID string `json:"conta_id" jsonschema:"id (uuid) da conta"`
	Pacote  string `json:"pacote" jsonschema:"pacote do canal (ext_pack_id), conforme retornado em listar_conversas_canais"`
	Texto   string `json:"texto" jsonschema:"mensagem ao comprador; até o máximo do canal (350 no Mercado Livre); sem telefone, e-mail nem endereço de site"`
}

type ListarRespostasRapidasOut struct {
	Items []canais.RespostaRapida `json:"items"`
}

// addPerguntasCanais registra as ferramentas da caixa de perguntas e mensagens pós-venda (CV-09). Responder e enviar falam com um
// comprador de verdade: risco médio, com a política de aprovação do MCP.
func addPerguntasCanais(b *builder, d Deps) {
	b.em(acesso.IACanais)
	def(b, &mcp.Tool{Name: "listar_perguntas_canais", Description: "Lista as perguntas dos compradores nos anúncios dos canais de venda (Mercado Livre): anúncio, comprador, texto, estado (sem_resposta, respondida, encerrada), resposta e a meta de 24 h. As sem resposta vêm primeiro, da mais antiga. 25 por página. Exige canais.perguntas.ver.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, in ListarPerguntasCanaisIn) (canais.PaginaPerguntaCanal, error) {
			conta, err := uidOpcional(in.ContaID, "conta_id")
			if err != nil {
				return canais.PaginaPerguntaCanal{}, err
			}
			return d.Canais.ListarPerguntas(ctx, canais.FiltroPerguntas{ContaID: conta, Estado: in.Estado, Busca: in.Busca, Page: in.Pagina, PerPage: 25})
		})
	def(b, &mcp.Tool{Name: "ver_pergunta_canal", Description: "Mostra uma pergunta de comprador com o anúncio e a resposta. Exige canais.perguntas.ver.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, in PerguntaCanalIn) (canais.PerguntaCanal, error) {
			id, err := uid(in.PerguntaID, "pergunta_id")
			if err != nil {
				return canais.PerguntaCanal{}, err
			}
			return d.Canais.ObterPergunta(ctx, id)
		})
	def(b, &mcp.Tool{Name: "responder_pergunta_canal", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(true)}, Description: "Responde uma pergunta de comprador: a resposta é PUBLICADA no anúncio do canal, em nome do vendedor, e fica visível para todos. Verifica o tamanho e recusa telefone, e-mail e endereço de site (o canal bloqueia). Não é possível desfazer. Exige canais.perguntas.responder. Sempre exige aprovação de uma pessoa, mesmo com a classe em «liberar»."},
		func(ctx context.Context, in ResponderPerguntaCanalIn) (canais.PerguntaCanal, error) {
			id, err := uid(in.PerguntaID, "pergunta_id")
			if err != nil {
				return canais.PerguntaCanal{}, err
			}
			return d.Canais.ResponderPergunta(ctx, id, in.Texto)
		})
	def(b, &mcp.Tool{Name: "listar_conversas_canais", Description: "Lista as conversas pós-venda dos canais de venda (uma por pacote): comprador, última mensagem, não lidas e o pedido vinculado. 25 por página. Exige canais.perguntas.ver.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, in ListarConversasCanaisIn) (canais.PaginaConversaCanal, error) {
			conta, err := uidOpcional(in.ContaID, "conta_id")
			if err != nil {
				return canais.PaginaConversaCanal{}, err
			}
			return d.Canais.ListarConversas(ctx, canais.FiltroConversas{ContaID: conta, Filtro: in.Filtro, Busca: in.Busca, Page: in.Pagina, PerPage: 25})
		})
	def(b, &mcp.Tool{Name: "ver_conversa_canal", Description: "Mostra as mensagens de uma conversa pós-venda, da mais antiga para a mais nova. Exige canais.perguntas.ver.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, in ConversaCanalIn) (canais.ConversaDetalhe, error) {
			conta, err := uid(in.ContaID, "conta_id")
			if err != nil {
				return canais.ConversaDetalhe{}, err
			}
			return d.Canais.ObterConversa(ctx, conta, in.Pacote)
		})
	def(b, &mcp.Tool{Name: "enviar_mensagem_canal", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(true)}, Description: "Envia uma mensagem pós-venda ao comprador (apenas em conversa iniciada por ele). A mensagem chega ao comprador pelo canal e não é possível desfazer. Verifica o tamanho e recusa telefone, e-mail e endereço de site. Exige canais.perguntas.responder. Sempre exige aprovação de uma pessoa, mesmo com a classe em «liberar»."},
		func(ctx context.Context, in EnviarMensagemCanalIn) (canais.ConversaDetalhe, error) {
			conta, err := uid(in.ContaID, "conta_id")
			if err != nil {
				return canais.ConversaDetalhe{}, err
			}
			return d.Canais.EnviarMensagem(ctx, conta, in.Pacote, in.Texto)
		})
	def(b, &mcp.Tool{Name: "listar_respostas_rapidas_canais", Description: "Lista os modelos de resposta rápida da empresa para perguntas e mensagens dos canais. Exige canais.perguntas.ver.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, _ struct{}) (ListarRespostasRapidasOut, error) {
			l, err := d.Canais.ListarRespostasRapidas(ctx)
			return ListarRespostasRapidasOut{Items: l}, err
		})
}
