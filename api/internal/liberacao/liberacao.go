package liberacao

import (
	"context"
	"encoding/json"
	"slices"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
)

// Motivos de Pode. «fora_do_plano» e «atraso» são os dois únicos que significam «seria bloqueado».
const (
	MotivoBase         = "base"
	MotivoTeste        = "teste"
	MotivoLiberacao    = "liberacao"
	MotivoPlano        = "plano"
	MotivoCupom        = "cupom"
	MotivoForaDoPlano  = "fora_do_plano"
	MotivoAtraso       = "atraso"
	MotivoIndisponivel = "indisponivel"
)

const (
	validadeCache = 60 * time.Second
	tetoCache     = 10_000
	prazoLeitura  = 5 * time.Second
)

type liberada struct {
	Servico string     `json:"servico"`
	Origem  string     `json:"origem"`
	Ate     *time.Time `json:"ate"`
}

// estado é o que a liberação sabe de uma empresa (app_liberacao_empresa()).
type estado struct {
	situacao, cobranca string
	todos              bool
	modulos            []string
	liberacoes         []liberada
}

type guardado struct {
	estado estado
	ate    time.Time
}

// Service é o serviço único de liberação.
type Service struct {
	db      *db.DB
	console Console
	// Agora é o relógio (vencimento das liberações, dia da contagem e validade do cache).
	Agora func() time.Time
	// Cupom é o gancho dos cupons, ainda sem uso: nil = nenhum cupom libera.
	Cupom func(ctx context.Context, servico string) (bool, error)

	mu      sync.Mutex
	cache   map[uuid.UUID]guardado
	geracao uint64

	fila fila
}

// NewService monta o serviço; console é o dono da plataforma (autorização e auditoria das rotas do console).
func NewService(d *db.DB, console Console) *Service {
	return &Service{db: d, console: console, Agora: time.Now, cache: map[uuid.UUID]guardado{}}
}

// Invalidar esvazia o cache: toda gravação de plano, contrato ou liberação chama. Vale para este processo; os demais atualizam em 60 s.
func (s *Service) Invalidar() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.geracao++
	clear(s.cache)
}

// Pode diz se a empresa do contexto pode usar o serviço, e por quê. Serviço vazio ou desconhecido e qualquer falha = liberado.
func (s *Service) Pode(ctx context.Context, servico string) (bool, string) {
	if !conhecido(servico) {
		return true, MotivoBase
	}
	e, err := s.estado(ctx)
	if err != nil {
		return true, MotivoIndisponivel
	}
	return s.decidir(ctx, e, servico)
}

func conhecido(servico string) bool {
	for _, s := range porPermissao {
		if s == servico {
			return true
		}
	}
	return false
}

// decidir: teste, liberação manual, plano ou contrato, adicional, cupom. Cobrança em atraso suspende o que é pago (plano, adicional e
// cupom), mas não a liberação manual do dono.
func (s *Service) decidir(ctx context.Context, e estado, servico string) (bool, string) {
	if e.situacao == "teste" {
		return true, MotivoTeste
	}
	agora := s.Agora()
	vale := func(origem string) bool {
		return slices.ContainsFunc(e.liberacoes, func(l liberada) bool {
			return (l.Servico == Todos || l.Servico == servico) && l.Origem == origem && (l.Ate == nil || agora.Before(*l.Ate))
		})
	}
	if vale("manual") {
		return true, MotivoLiberacao
	}
	motivo := ""
	switch {
	case e.todos || slices.Contains(e.modulos, servico):
		motivo = MotivoPlano
	case vale("adicional"):
		motivo = MotivoLiberacao
	case vale("cupom"):
		motivo = MotivoCupom
	}
	if motivo == "" && s.Cupom != nil {
		ok, err := s.Cupom(ctx, servico)
		if err != nil {
			return true, MotivoIndisponivel
		}
		if ok {
			motivo = MotivoCupom
		}
	}
	switch {
	case motivo == "":
		return false, MotivoForaDoPlano
	case e.cobranca == "atrasada":
		return false, MotivoAtraso
	}
	return true, motivo
}

// estado lê a empresa do principal do contexto, com cache de 60 s.
func (s *Service) estado(ctx context.Context) (estado, error) {
	tenant := authctx.Atual(ctx).TenantID
	agora := s.Agora()
	s.mu.Lock()
	g, ok := s.cache[tenant]
	geracao := s.geracao
	s.mu.Unlock()
	if ok && agora.Before(g.ate) {
		return g.estado, nil
	}
	ctx, cancel := context.WithTimeout(ctx, prazoLeitura)
	defer cancel()
	var e estado
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var liberacoes []byte
		if err := tx.QueryRow(ctx, `SELECT situacao, cobranca_status, todos_servicos, modulos, liberacoes FROM app_liberacao_empresa()`).
			Scan(&e.situacao, &e.cobranca, &e.todos, &e.modulos, &liberacoes); err != nil {
			return err
		}
		return json.Unmarshal(liberacoes, &e.liberacoes)
	})
	if err != nil {
		return estado{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if geracao == s.geracao { // uma gravação durante a leitura não pode deixar o valor antigo no cache
		if len(s.cache) >= tetoCache {
			clear(s.cache)
		}
		s.cache[tenant] = guardado{estado: e, ate: agora.Add(validadeCache)}
	}
	return e, nil
}
