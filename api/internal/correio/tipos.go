// Package correio é o e-mail da empresa (CD-35): o que chega em contato@, suporte@ e financeiro@ é entregue por um Worker do
// Cloudflare (deploy/cloudflare-correio-worker) a POST /v1/entrada/correio e fica guardado no Nitrous, com cópia no Gmail.
// Tabelas da plataforma (só o nitrous_sys). Quem lê e age sobre elas é o console do dono; nada aqui é visível a uma empresa.
//
// Texto de e-mail é dado de terceiro: só se guarda e se mostra como texto puro, nunca como HTML, e nunca vira ordem, tarefa
// ou pergunta à IA.
package correio

import (
	"time"

	"github.com/google/uuid"
)

// Estados de uma conversa.
const (
	Nova       = "nova" // há mensagem ainda não lida
	Aberta     = "aberta"
	Arquivada  = "arquivada"
	Descartada = "descartada"
)

// CaixaOutros guarda o que chega a um endereço que não está na lista.
const CaixaOutros = "outros"

// Sentidos de uma mensagem.
const (
	SentidoEntrada = "entrada"
	SentidoSaida   = "saida"
)

// Leitura de uma mensagem recebida.
const (
	LeituraCompleta     = "completa"
	LeituraParcial      = "parcial"       // passou de um limite (partes, anexos ou texto): o resto está no conteúdo bruto
	LeituraIlegivel     = "ilegivel"      // «Não foi possível ler»: fica o conteúdo bruto
	LeituraGrandeDemais = "grande_demais" // só remetente, assunto e tamanho: a mensagem está na cópia do Gmail
	LeituraSemEspaco    = "sem_espaco"    // o armazenamento do e-mail está cheio: só os cabeçalhos
)

type CorreioConversa struct {
	ID               uuid.UUID  `json:"id"`
	Caixa            string     `json:"caixa" doc:"Parte local do endereço (contato, suporte, financeiro…) ou «outros»"`
	Participante     string     `json:"participante" doc:"Endereço completo de quem escreveu"`
	ParticipanteNome string     `json:"participante_nome"`
	Assunto          string     `json:"assunto"`
	Estado           string     `json:"estado" enum:"nova,aberta,arquivada,descartada"`
	EmpresaID        *uuid.UUID `json:"empresa_id,omitempty"`
	ChamadoID        *uuid.UUID `json:"chamado_id,omitempty"`
	Mensagens        int        `json:"mensagens"`
	Anexos           int        `json:"anexos"`
	UltimaMensagemEm time.Time  `json:"ultima_mensagem_em"`
}

type CorreioPagina struct {
	Items   []CorreioConversa `json:"items"`
	Total   int               `json:"total"`
	Page    int               `json:"page"`
	PerPage int               `json:"per_page"`
}

type CorreioAnexo struct {
	ID      uuid.UUID `json:"id"`
	Nome    string    `json:"nome"`
	Tipo    string    `json:"tipo" doc:"Reconhecido pelo conteúdo, não pelo nome"`
	Aviso   string    `json:"aviso" enum:",executavel,macro,pagina,compactado" doc:"Por que abrir com cuidado; não há antivírus"`
	Tamanho int64     `json:"tamanho"`
}

type CorreioMensagem struct {
	ID          uuid.UUID      `json:"id"`
	Sentido     string         `json:"sentido" enum:"entrada,saida"`
	MessageID   string         `json:"message_id"`
	InReplyTo   string         `json:"in_reply_to"`
	Referencias []string       `json:"referencias"`
	De          string         `json:"de"`
	DeNome      string         `json:"de_nome"`
	Para        string         `json:"para"`
	Cc          string         `json:"cc"`
	ReplyTo     string         `json:"reply_to"`
	Assunto     string         `json:"assunto"`
	Texto       string         `json:"texto" doc:"Só texto puro; HTML do remetente é convertido, nunca exibido"`
	Leitura     string         `json:"leitura" enum:"completa,parcial,ilegivel,grande_demais,sem_espaco"`
	DMARC       string         `json:"dmarc" doc:"«pass» é o único valor que confirma o remetente"`
	SPF         string         `json:"spf"`
	DKIM        string         `json:"dkim"`
	Tamanho     int64          `json:"tamanho"`
	EstadoEnvio string         `json:"estado_envio"`
	RecebidaEm  time.Time      `json:"recebida_em"`
	Anexos      []CorreioAnexo `json:"anexos"`
}

type CorreioConversaDetalhe struct {
	Conversa CorreioConversa   `json:"conversa"`
	Itens    []CorreioMensagem `json:"itens" doc:"Da mais antiga para a mais nova"`
}

type CorreioEndereco struct {
	ID       uuid.UUID `json:"id"`
	Local    string    `json:"local"`
	Nome     string    `json:"nome"`
	Endereco string    `json:"endereco" doc:"O endereço completo"`
	Ativo    bool      `json:"ativo"`
}

type CorreioBloqueio struct {
	ID             uuid.UUID  `json:"id"`
	Remetente      string     `json:"remetente" doc:"Endereço completo ou «@domínio»"`
	Motivo         string     `json:"motivo"`
	Recusadas      int64      `json:"recusadas"`
	UltimaRecusaEm *time.Time `json:"ultima_recusa_em,omitempty"`
}

// Filtro é o filtro da lista de conversas. Caixa e Estado vazios: todas, menos as descartadas.
type Filtro struct {
	Q        string
	Caixa    string
	Estado   string
	Enviadas bool // só conversas com mensagem nossa (caixa «Enviados»)
	// SemArquivadas tira as arquivadas quando o Estado é vazio (as três caixas e «Outros endereços»).
	SemArquivadas bool
	Page          int
	PerPage       int
}
