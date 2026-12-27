package rotas

import (
	"time"

	"github.com/google/uuid"
)

// CRM-G04: cadências de contato. Sequências de passos (ligar no D+0, WhatsApp no D+2, visita no D+7, pós-venda no D+15) aplicadas a um
// cliente, a uma prospecção ou a uma oportunidade. Mesmas permissões do CRM de campo: rotas.visitar (o vendedor, só as próprias
// inscrições), rotas.ver (lê tudo) e rotas.editar (monta os modelos e mexe nas inscrições de outro vendedor).

// Tipos de passo.
const (
	PassoLigar    = "ligar"
	PassoMensagem = "mensagem"
	PassoVisita   = "visita"
	PassoTarefa   = "tarefa"
)

// Por que uma inscrição parou.
const (
	ParadaPedido    = "pedido"
	ParadaResposta  = "resposta"
	ParadaGanha     = "oportunidade_ganha"
	ParadaPerdida   = "oportunidade_perdida"
	ParadaEncerrada = "encerrada"
	ParadaManual    = "manual"
)

type PassoCadencia struct {
	Ordem      int    `json:"ordem"`
	DiasDepois int    `json:"dias_depois" doc:"Dias depois do início da inscrição (0 = no próprio dia, 2 = D+2…)"`
	Tipo       string `json:"tipo" enum:"ligar,mensagem,visita,tarefa"`
	Titulo     string `json:"titulo"`
	Texto      string `json:"texto" doc:"No passo «mensagem», o texto que o vendedor confirma (aceita {nome}); nos outros, a orientação do passo"`
}

type PassoCadenciaInput struct {
	DiasDepois int    `json:"dias_depois" minimum:"0" maximum:"365"`
	Tipo       string `json:"tipo" enum:"ligar,mensagem,visita,tarefa"`
	Titulo     string `json:"titulo" minLength:"1" maxLength:"120"`
	Texto      string `json:"texto,omitempty" required:"false" maxLength:"1500"`
}

type Cadencia struct {
	ID               uuid.UUID       `json:"id"`
	Nome             string          `json:"nome"`
	Descricao        string          `json:"descricao"`
	Alvo             string          `json:"alvo" enum:"todos,cliente,prospeccao,oportunidade" doc:"A quem a cadência se aplica; «todos» aplica-se a qualquer um"`
	Ativa            bool            `json:"ativa"`
	Passos           []PassoCadencia `json:"passos"`
	InscricoesAtivas int             `json:"inscricoes_ativas"`
	CriadaEm         time.Time       `json:"criada_em"`
}

type CadenciaInput struct {
	Nome      string               `json:"nome" minLength:"1" maxLength:"80"`
	Descricao string               `json:"descricao,omitempty" required:"false" maxLength:"300"`
	Alvo      string               `json:"alvo,omitempty" required:"false" enum:"todos,cliente,prospeccao,oportunidade," doc:"Vazio: todos"`
	Ativa     *bool                `json:"ativa,omitempty" required:"false" doc:"Vazio: ativa. Desativada não aceita inscrições novas; as ativas seguem até o fim"`
	Passos    []PassoCadenciaInput `json:"passos" minItems:"1" maxItems:"30" doc:"Na ordem; os dias nunca diminuem de um passo para o seguinte"`
}

type FiltroCadencias struct {
	Q       string `query:"q" doc:"Nome da cadência"`
	Ativa   string `query:"ativa" enum:"sim,nao," doc:"Vazio: todas"`
	Page    int    `query:"page" default:"1" minimum:"1"`
	PerPage int    `query:"per_page" default:"50" minimum:"1" maximum:"200"`
}

type PaginaCadencias struct {
	Items   []Cadencia `json:"items"`
	Total   int        `json:"total"`
	Page    int        `json:"page"`
	PerPage int        `json:"per_page"`
}

// PassoPendente é o passo que falta fazer numa inscrição.
type PassoPendente struct {
	Ordem      int    `json:"ordem"`
	Total      int    `json:"total" doc:"Quantos passos a cadência tem"`
	DiasDepois int    `json:"dias_depois"`
	Tipo       string `json:"tipo" enum:"ligar,mensagem,visita,tarefa"`
	Titulo     string `json:"titulo"`
	Texto      string `json:"texto"`
	Dia        string `json:"dia" doc:"Dia (AAAA-MM-DD) previsto para a etapa"`
	Atrasado   bool   `json:"atrasado" doc:"O dia do passo já passou"`
}

// EnvioProposto é a mensagem que o passo de WhatsApp propõe ao vendedor. Nada sai sem a confirmação dele e sem consentimento do contato.
type EnvioProposto struct {
	Oferecido bool   `json:"oferecido" doc:"Há consentimento do contato e o canal de WhatsApp está ativado: o vendedor pode confirmar o envio"`
	Motivo    string `json:"motivo" doc:"Quando não é oferecido: o motivo (sem consentimento, sem telefone, canal desativado)"`
	Texto     string `json:"texto" doc:"O texto proposto, com o nome já preenchido"`
}

type InscricaoCadencia struct {
	ID             uuid.UUID      `json:"id"`
	CadenciaID     uuid.UUID      `json:"cadencia_id"`
	Cadencia       string         `json:"cadencia"`
	Alvo           string         `json:"alvo" enum:"cliente,prospeccao,oportunidade"`
	ClienteID      *uuid.UUID     `json:"cliente_id"`
	ProspeccaoID   *uuid.UUID     `json:"prospeccao_id"`
	OportunidadeID *uuid.UUID     `json:"oportunidade_id"`
	Contato        string         `json:"contato" doc:"Nome do cliente ou da prospecção; na oportunidade, «cliente · título»"`
	VendedorID     uuid.UUID      `json:"vendedor_id"`
	Vendedor       string         `json:"vendedor"`
	IniciadaEm     string         `json:"iniciada_em"`
	Situacao       string         `json:"situacao" enum:"ativa,concluida,parada"`
	MotivoParada   string         `json:"motivo_parada" enum:"pedido,resposta,oportunidade_ganha,oportunidade_perdida,encerrada,manual," doc:"Apenas na inscrição parada"`
	Feitos         int            `json:"feitos"`
	Pulados        int            `json:"pulados"`
	Passo          *PassoPendente `json:"passo" doc:"Etapa pendente; vazio quando a inscrição não está ativa"`
	Envio          *EnvioProposto `json:"envio" doc:"Apenas quando a etapa pendente é uma mensagem"`
	CriadaEm       time.Time      `json:"criada_em"`
}

type InscreverInput struct {
	CadenciaID     uuid.UUID  `json:"cadencia_id"`
	ClienteID      *uuid.UUID `json:"cliente_id,omitempty" required:"false" doc:"Cliente da carteira. Informe apenas um: cliente, prospecção ou oportunidade"`
	ProspeccaoID   *uuid.UUID `json:"prospeccao_id,omitempty" required:"false"`
	OportunidadeID *uuid.UUID `json:"oportunidade_id,omitempty" required:"false" doc:"A cadência para quando a oportunidade for ganha ou perdida"`
	VendedorID     *uuid.UUID `json:"vendedor_id,omitempty" required:"false" doc:"Vazio: o próprio vendedor (ou o dono do cliente, da prospecção ou da oportunidade). Outro vendedor exige rotas.editar"`
	Inicio         string     `json:"inicio,omitempty" required:"false" pattern:"^(\\d{4}-\\d{2}-\\d{2})?$" doc:"O D+0, AAAA-MM-DD. Vazio: hoje"`
}

type FiltroInscricoes struct {
	Situacao       string `query:"situacao" enum:"ativa,concluida,parada,todas," doc:"Padrão: ativa"`
	CadenciaID     string `query:"cadencia_id"`
	ClienteID      string `query:"cliente_id"`
	ProspeccaoID   string `query:"prospeccao_id"`
	OportunidadeID string `query:"oportunidade_id"`
	VendedorID     string `query:"vendedor_id" doc:"Vazio: todas (gestor) ou as do próprio vendedor"`
	Page           int    `query:"page" default:"1" minimum:"1"`
	PerPage        int    `query:"per_page" default:"50" minimum:"1" maximum:"200"`
}

type PaginaInscricoes struct {
	Items   []InscricaoCadencia `json:"items"`
	Total   int                 `json:"total"`
	Page    int                 `json:"page"`
	PerPage int                 `json:"per_page"`
}

type PararInscricaoInput struct {
	Nota string `json:"nota,omitempty" required:"false" maxLength:"300" doc:"Motivo da parada (registrado no histórico de auditoria)"`
}

type EnviarPassoInput struct {
	Texto string `json:"texto,omitempty" required:"false" maxLength:"1500" doc:"Texto ajustado pelo vendedor. Vazio: o texto proposto"`
}

// CadenciasRodada é o que uma rodada da rotina fez.
type CadenciasRodada struct {
	Paradas int `json:"paradas" doc:"Inscrições que pararam (pedido, resposta, oportunidade ganha ou perdida…)"`
	Puladas int `json:"puladas" doc:"Passos que ficaram mais de 3 dias atrasados e foram pulados"`
}
