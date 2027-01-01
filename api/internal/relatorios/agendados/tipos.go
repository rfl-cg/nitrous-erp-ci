package agendados

import (
	"time"

	"github.com/google/uuid"
)

// Os nomes dos tipos viram schema do OpenAPI e precisam ser únicos no projeto: por isso o prefixo Rel.

// RelAgendamentoEntrada é o que a pessoa configura em «Agendar envio».
type RelAgendamentoEntrada struct {
	Nome            string            `json:"nome" minLength:"1" maxLength:"80" doc:"Nome do agendamento, que aparece no assunto do e-mail"`
	Origem          string            `json:"origem" enum:"relatorio,personalizado,painel" doc:"Relatório fixo, relatório personalizado ou o Painel"`
	RelatorioID     string            `json:"relatorio_id,omitempty" required:"false" doc:"Id do relatório fixo (origem relatorio)"`
	PersonalizadoID *uuid.UUID        `json:"personalizado_id,omitempty" required:"false" doc:"Relatório personalizado salvo (origem personalizado)"`
	LayoutID        *uuid.UUID        `json:"layout_id,omitempty" required:"false" doc:"Layout do Painel (origem painel); vazio: o padrão do responsável pelo agendamento"`
	Filtros         map[string]string `json:"filtros,omitempty" required:"false" doc:"Filtros salvos do relatório fixo. loja_id em branco, num relatório que usa a loja atual, salva a loja ativa do usuário (também no personalizado); um id ou «todas» são mantidos"`
	Periodo         string            `json:"periodo,omitempty" required:"false" enum:",ontem,ultimos_7,ultimos_30,mes_atual,mes_anterior,ano_atual" doc:"Período relativo, calculado a cada envio (substitui de e ate dos filtros)"`
	Colunas         []string          `json:"colunas,omitempty" maxItems:"100" required:"false" doc:"Ids das colunas; vazio: as padrão"`
	Sort            string            `json:"sort,omitempty" required:"false"`
	Ordem           string            `json:"ordem,omitempty" required:"false" enum:",asc,desc"`
	Formato         string            `json:"formato" enum:"pdf,xlsx,csv"`
	Frequencia      string            `json:"frequencia" enum:"diario,semanal,mensal"`
	Hora            string            `json:"hora" pattern:"^([01][0-9]|2[0-3]):[0-5][0-9]$" doc:"HH:MM, no horário de Brasília"`
	DiaSemana       *int              `json:"dia_semana,omitempty" required:"false" minimum:"1" maximum:"7" doc:"1 = segunda ... 7 = domingo (semanal)"`
	DiaMes          *int              `json:"dia_mes,omitempty" required:"false" minimum:"1" maximum:"31" doc:"Dia do mês (mensal); em mês curto vale o último dia"`
	Destinatarios   []uuid.UUID       `json:"destinatarios" maxItems:"200" doc:"Usuários da empresa que recebem"`
	EnviarContador  bool              `json:"enviar_contador" doc:"Também envia ao e-mail do contador cadastrado em Fiscal › Pacote do contador"`
}

type RelAgendamentoPessoa struct {
	ID    uuid.UUID `json:"id"`
	Nome  string    `json:"nome"`
	Email string    `json:"email"`
}

// RelAgendamento é um agendamento salvo, com o estado do último envio.
type RelAgendamento struct {
	ID              uuid.UUID              `json:"id"`
	Nome            string                 `json:"nome"`
	Origem          string                 `json:"origem" enum:"relatorio,personalizado,painel"`
	RelatorioID     string                 `json:"relatorio_id"`
	PersonalizadoID *uuid.UUID             `json:"personalizado_id" required:"false"`
	LayoutID        *uuid.UUID             `json:"layout_id" required:"false"`
	Filtros         map[string]string      `json:"filtros"`
	Periodo         string                 `json:"periodo"`
	Colunas         []string               `json:"colunas"`
	Sort            string                 `json:"sort"`
	Ordem           string                 `json:"ordem"`
	Formato         string                 `json:"formato" enum:"pdf,xlsx,csv"`
	Frequencia      string                 `json:"frequencia" enum:"diario,semanal,mensal"`
	Hora            string                 `json:"hora"`
	DiaSemana       *int                   `json:"dia_semana" required:"false"`
	DiaMes          *int                   `json:"dia_mes" required:"false"`
	Destinatarios   []RelAgendamentoPessoa `json:"destinatarios"`
	EnviarContador  bool                   `json:"enviar_contador"`
	CriadoPor       uuid.UUID              `json:"criado_por"`
	CriadoPorNome   string                 `json:"criado_por_nome"`
	Ativo           bool                   `json:"ativo" doc:"Falso = pausado (por um usuário ou porque o responsável perdeu o acesso)"`
	PausadoMotivo   string                 `json:"pausado_motivo"`
	ProximaEm       *time.Time             `json:"proxima_em" required:"false" doc:"Próximo envio; vazio quando pausado"`
	UltimaEm        *time.Time             `json:"ultima_em" required:"false"`
	UltimoStatus    string                 `json:"ultimo_status" enum:",ok,parcial,falha,pausado,perdido"`
	CreatedAt       time.Time              `json:"created_at"`
	UpdatedAt       time.Time              `json:"updated_at"`
	tentativas      int
}

// RelExecucao é uma linha do histórico: cada envio, com a falha à vista.
type RelExecucao struct {
	ID            uuid.UUID  `json:"id"`
	AgendamentoID uuid.UUID  `json:"agendamento_id"`
	PrevistoEm    *time.Time `json:"previsto_em" required:"false"`
	IniciadoEm    time.Time  `json:"iniciado_em"`
	ConcluidoEm   *time.Time `json:"concluido_em" required:"false"`
	Status        string     `json:"status" enum:"ok,parcial,falha,pausado,perdido"`
	Erro          string     `json:"erro"`
	Formato       string     `json:"formato"`
	Arquivo       string     `json:"arquivo"`
	Bytes         int        `json:"bytes"`
	Destinatarios int        `json:"destinatarios"`
	Enviados      int        `json:"enviados"`
	Manual        bool       `json:"manual" doc:"Solicitado por um usuário em «Enviar agora»"`
}

type RelAgendamentoLista struct {
	Items []RelAgendamento `json:"items"`
}

type RelExecucaoLista struct {
	Items []RelExecucao `json:"items"`
}

// RelAgendamentoOpcoes alimenta o formulário: quem pode receber e o e-mail do contador.
type RelAgendamentoOpcoes struct {
	Usuarios      []RelAgendamentoPessoa `json:"usuarios"`
	ContadorEmail string                 `json:"contador_email" doc:"Vazio: a empresa ainda não cadastrou o e-mail do contador"`
}
