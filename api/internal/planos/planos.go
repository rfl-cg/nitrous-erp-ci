// Package planos é o lado da EMPRESA do plano e do período de teste (EMP-04): qual é o plano dela, quanto falta do teste e o limite de
// usuários e lojas. O catálogo de planos é da plataforma e o dono o edita pelo console (internal/plataforma); a empresa só lê o próprio
// plano, pela função app_plano_empresa().
//
// Regras:
//   - durante o teste (situacao = «teste») a empresa usa tudo, sem os limites do plano;
//   - teste vencido = acesso só para leitura (a guarda de sessão recusa a gravação; nada é apagado);
//   - com a empresa «ativa», o limite do plano vale na criação de usuários e lojas (ChecarLimite, um só lugar para todos os serviços).
package planos

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
)

// Recursos que o plano limita.
const (
	Usuarios = "usuarios"
	Lojas    = "lojas"
)

// AvisoDias: a partir de quantos dias antes do fim do teste a tela mostra o aviso.
const AvisoDias = 7

// PlanoEmpresa é o plano da empresa e a situação do teste, como a tela e as regras os enxergam.
type PlanoEmpresa struct {
	Situacao             string     `json:"situacao" enum:"teste,ativa,suspensa,cancelada"`
	Plano                string     `json:"plano"`
	PlanoNome            string     `json:"plano_nome"`
	TesteAte             *time.Time `json:"teste_ate,omitempty"`
	DiasRestantes        *int       `json:"dias_restantes,omitempty" doc:"Apenas no teste: dias até o fim (0 = termina hoje; negativo = já encerrado)"`
	TesteVencido         bool       `json:"teste_vencido" doc:"Teste encerrado: a empresa apenas consulta, não salva (nada é excluído)"`
	SomenteLeitura       bool       `json:"somente_leitura"`
	MotivoSomenteLeitura string     `json:"motivo_somente_leitura,omitempty" enum:"teste,atraso,cancelamento" doc:"Por que o acesso está só para consulta"`
	AvisarTeste          bool       `json:"avisar_teste" doc:"Verdadeiro nos últimos dias do teste e depois dele: a tela mostra o aviso"`
	MaxUsuarios          *int       `json:"max_usuarios,omitempty" doc:"Vazio: sem limite. Não se aplica durante o teste"`
	MaxLojas             *int       `json:"max_lojas,omitempty" doc:"Vazio: sem limite. Não se aplica durante o teste"`
	Usuarios             int        `json:"usuarios"`
	Lojas                int        `json:"lojas"`
	Modulos              []string   `json:"modulos" doc:"Vazio: todos os módulos"`
	CobrancaStatus       string     `json:"cobranca_status" enum:"nenhuma,pendente,em_dia,atrasada" doc:"Gancho da cobrança (P-03); ainda sem uso"`
}

type Service struct {
	db  *db.DB
	Now func() time.Time
	// CobrancaLigada (SAAS-06) diz se a restrição pela mensalidade vale; nil = não.
	CobrancaLigada func() bool
}

func NewService(d *db.DB) *Service { return &Service{db: d, Now: time.Now} }

// limites lê o plano da empresa (sem a parte que depende da hora).
func limites(ctx context.Context, tx pgx.Tx) (PlanoEmpresa, error) {
	var e PlanoEmpresa
	err := tx.QueryRow(ctx, `SELECT situacao, plano, plano_nome, teste_ate, max_usuarios, max_lojas, modulos, cobranca_status FROM app_plano_empresa()`).
		Scan(&e.Situacao, &e.Plano, &e.PlanoNome, &e.TesteAte, &e.MaxUsuarios, &e.MaxLojas, &e.Modulos, &e.CobrancaStatus)
	if e.Modulos == nil {
		e.Modulos = []string{}
	}
	return e, err
}

// uso conta o que o plano limita: usuários ativos ou lojas ativas da empresa da sessão.
func uso(ctx context.Context, tx pgx.Tx, recurso string) (int, error) {
	tabela := "lojas"
	if recurso == Usuarios {
		tabela = "users"
	}
	var n int
	err := tx.QueryRow(ctx, `SELECT count(*)::int FROM `+tabela+` WHERE ativo`).Scan(&n)
	return n, err
}

// Ler devolve o plano da empresa e, no teste, quanto falta (agora vem do relógio do chamador).
func Ler(ctx context.Context, tx pgx.Tx, agora time.Time) (PlanoEmpresa, error) {
	e, err := limites(ctx, tx)
	if err != nil {
		return e, err
	}
	if e.Situacao == "teste" && e.TesteAte != nil {
		dias := diasAte(*e.TesteAte, agora)
		e.DiasRestantes = &dias
		e.TesteVencido = agora.After(*e.TesteAte)
		e.AvisarTeste = dias <= AvisoDias
	}
	e.SomenteLeitura = e.TesteVencido
	if e.TesteVencido {
		e.MotivoSomenteLeitura = "teste"
	}
	return e, nil
}

// diasAte conta os dias do calendário de Brasília entre hoje e o fim do teste.
func diasAte(fim, agora time.Time) int {
	return int(br.DiaEmBrasilia(fim).Sub(br.DiaEmBrasilia(agora)).Hours() / 24)
}

// Estado devolve o plano da empresa da sessão com o uso atual (GET /conta/plano).
func (s *Service) Estado(ctx context.Context) (PlanoEmpresa, error) {
	var e PlanoEmpresa
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		if e, err = Ler(ctx, tx, s.Now()); err != nil {
			return err
		}
		if err = s.restricaoDeCobranca(ctx, tx, &e); err != nil {
			return err
		}
		if e.Usuarios, err = uso(ctx, tx, Usuarios); err != nil {
			return err
		}
		e.Lojas, err = uso(ctx, tx, Lojas)
		return err
	})
	return e, err
}

// ChecarLimite é a única checagem do limite do plano: os serviços que criam usuário ou loja a chamam, dentro da própria transação,
// antes do INSERT. Recusa (409, «plano-limite») quando a empresa já está no limite do plano. No teste não há limite.
func ChecarLimite(ctx context.Context, tx pgx.Tx, recurso string) error {
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended(app_tenant()::text, 775))`); err != nil { // dois cadastros juntos não furam o limite
		return err
	}
	e, err := limites(ctx, tx)
	if err != nil {
		return err
	}
	if e.Situacao == "teste" {
		return nil
	}
	var max *int
	var nome string
	switch recurso {
	case Usuarios:
		max, nome = e.MaxUsuarios, "usuários"
	case Lojas:
		max, nome = e.MaxLojas, "lojas"
	default:
		return nil
	}
	n, err := uso(ctx, tx, recurso)
	if err != nil {
		return err
	}
	if max != nil && n >= *max {
		return apperr.ConflictCode("plano-limite", "O plano "+e.PlanoNome+" permite até "+strconv.Itoa(*max)+" "+nome+". Fale com o suporte para alterar o plano.")
	}
	return nil
}

// restricaoDeCobranca mostra a somente consulta por mensalidade em atraso ou assinatura cancelada (SAAS-06); vale sobre a do teste.
func (s *Service) restricaoDeCobranca(ctx context.Context, tx pgx.Tx, e *PlanoEmpresa) error {
	if s.CobrancaLigada == nil || !s.CobrancaLigada() {
		return nil
	}
	var motivo *string
	err := tx.QueryRow(ctx, `SELECT restricao_motivo FROM app_mensalidade_assinatura()`).Scan(&motivo)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if motivo != nil {
		e.SomenteLeitura, e.MotivoSomenteLeitura = true, *motivo
	}
	return nil
}
