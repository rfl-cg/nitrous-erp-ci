// Package mensalidades é o motor de cobrança das mensalidades do Nitrous (SAAS-06): assinatura, faturas, régua, aviso do provedor,
// conciliação e a restrição a somente consulta. É da PLATAFORMA; a régua das lojas contra os clientes delas é o pacote cobranca e nada
// daqui vai para lá. Regras R1 a R25 em PENDENCIAS.md.
//
// A empresa é sempre a da sessão (nunca um id recebido). As ações do console recebem um Ato: quem chama (internal/plataforma) já
// conferiu o dono e o código do aplicativo, e o service grava a auditoria na mesma transação da mudança.
//
// Contrato A0: as assinaturas abaixo são o que «Meu plano», o console e a nota da mensalidade usam; o corpo ainda é vazio.
package mensalidades

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/integracoes/asaas"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/mail"
)

// Modos de NITROUS_COBRANCA (vazio = desligada).
const (
	ModoSandbox  = "sandbox"
	ModoProducao = "producao"
)

// Config é o que o motor precisa do ambiente. Segredos não ficam em registro, resposta ou erro.
type Config struct {
	Modo         string
	TokenWebhook string
	AdminEmails  []string // empresas do dono não pagam (R3)
	Simulada     bool     // Asaas falso
	AppURL       string
	// Faltam são os nomes das variáveis ausentes para ligar (a faixa de estado do console).
	Faltam []string
}

// Ato é uma ação do dono no console sobre o dinheiro.
type Ato struct {
	Quem   uuid.UUID
	Motivo string
	// Auditar grava a auditoria do console na transação (papel sys) em que a mudança é gravada.
	Auditar func(ctx context.Context, tx pgx.Tx) error
}

type Service struct {
	db    *db.DB
	cfg   Config
	asaas *asaas.Cliente // nil com a cobrança desligada
	mail  mail.Sender
	notas *Notas
	Now   func() time.Time
	// AoMudarAcesso é chamada quando uma empresa entra ou sai da somente consulta (invalida o cache da guarda).
	AoMudarAcesso func()
}

func New(d *db.DB, cfg Config, cli *asaas.Cliente, m mail.Sender) *Service {
	return &Service{db: d, cfg: cfg, asaas: cli, mail: m, Now: time.Now}
}

// ComNotas liga a nota da mensalidade (72D) à rotina.
func (s *Service) ComNotas(n *Notas) *Service { s.notas = n; return s }

// Ligada é falso com NITROUS_COBRANCA vazio ou sem o cliente: sem webhook, sem rotina, sem contratar (R1).
func (s *Service) Ligada() bool { return s != nil && s.cfg.Modo != "" && s.asaas != nil }

// errPendente marca o que o contrato A0 ainda não implementa.
var errPendente = apperr.IndisponivelPrevisto("A cobrança ainda não está disponível.", 0)

// Iniciar roda a régua, o envio, a conciliação e a nota; desligada, não programa nada. O canal fecha quando termina.
func (s *Service) Iniciar(context.Context) <-chan struct{} {
	pronto := make(chan struct{})
	close(pronto)
	return pronto
}
