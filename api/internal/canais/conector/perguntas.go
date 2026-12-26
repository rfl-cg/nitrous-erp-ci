package conector

import (
	"context"
	"time"
)

// Perguntas e mensagens pós-venda (CV-09). É uma interface à parte, implementada só pelo canal que oferece o recurso (Mercado
// Livre agora; Shopee depois: chat). O service confere com TemPerguntas antes de chamar; um canal que não a implementa não
// aparece na caixa. Os avisos entram pelos tópicos neutros TopicoPerguntas e TopicoMensagens do pacote canais.

// Estados da pergunta, neutros para todos os canais.
const (
	PerguntaSemResposta = "sem_resposta"
	PerguntaRespondida  = "respondida"
	PerguntaEncerrada   = "encerrada" // o canal a fechou sem resposta (prazo, anúncio encerrado, moderação)
)

// Sentidos da mensagem pós-venda.
const (
	MensagemRecebida = "recebida" // do comprador para o vendedor
	MensagemEnviada  = "enviada"
)

// Pergunta é a pergunta de um comprador num anúncio, com a resposta se já houver.
type Pergunta struct {
	ExtID          string
	AnuncioExtID   string
	CompradorExtID string
	Comprador      string // apelido; vazio quando o canal não informa
	Texto          string
	Estado         string
	CriadaEm       time.Time
	Resposta       string
	RespondidaEm   time.Time // zero sem resposta
}

// Mensagem é uma mensagem pós-venda de um pacote (carrinho) do canal.
type Mensagem struct {
	ExtID          string
	PackID         string
	Sentido        string
	Texto          string
	Em             time.Time
	CompradorExtID string // id do comprador no canal (necessário para responder)
	Comprador      string // apelido; vazio quando o canal não informa
}

// RegrasTexto são as regras do canal para o texto que o vendedor envia. O service valida antes de chamar o canal e mostra o
// motivo em português; o canal continua sendo a palavra final.
type RegrasTexto struct {
	MaxResposta  int // caracteres de uma resposta a pergunta
	MaxMensagem  int // caracteres de uma mensagem pós-venda
	SemContatos  bool
	MensagemNota string // aviso para a tela sobre mensagens (ex.: só dentro do prazo do pedido)
}

// ConectorPerguntas é o contrato de perguntas e mensagens pós-venda.
type ConectorPerguntas interface {
	Regras() RegrasTexto
	// ObterPergunta busca uma pergunta pelo id no canal (o aviso só diz «mudou»).
	ObterPergunta(ctx context.Context, c Credencial, id string) (Pergunta, error)
	// ListarPerguntasSemResposta devolve as perguntas em aberto, paginadas (consulta de reserva, para o aviso perdido).
	ListarPerguntasSemResposta(ctx context.Context, c Credencial, cursor string) (Pagina[Pergunta], error)
	// ResponderPergunta publica a resposta no anúncio.
	ResponderPergunta(ctx context.Context, c Credencial, perguntaExtID, texto string) error
	// MensagensDoAviso resolve o recurso do aviso (id da mensagem) no pacote e devolve a conversa inteira do pacote.
	MensagensDoAviso(ctx context.Context, c Credencial, recurso string) (packID string, msgs []Mensagem, err error)
	// ObterMensagens devolve a conversa de um pacote.
	ObterMensagens(ctx context.Context, c Credencial, packID string) ([]Mensagem, error)
	// EnviarMensagem manda uma mensagem pós-venda ao comprador do pacote.
	EnviarMensagem(ctx context.Context, c Credencial, packID, compradorExtID, texto string) error
}
