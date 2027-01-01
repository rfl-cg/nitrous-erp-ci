package plataforma

// Fase 2 do console (CD-08 a CD-14): negócio. Todas as leituras entre empresas passam por funções SECURITY DEFINER app_console_*
// (migration 0370), com colunas fixas e só contagens ou estados. O nitrous_sys não lê nenhuma tabela de empresa nova por conta própria.

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

const janelaAuditoriaLeitura = 15 * time.Minute

// auditarLeitura registra que o dono abriu uma tela com dados por empresa (integrações, uso, segurança, custos, suporte). Uma linha por
// sessão e tela a cada 15 minutos: a tela se atualiza sozinha e não pode inundar o registro.
func (s *Service) auditarLeitura(ctx context.Context, d Dono, tela string) {
	s.auditarLeituraDe(ctx, d, tela, uuid.Nil, nil)
}

// auditarLeituraDe é a leitura com o detalhe do que foi aberto: uma empresa ou os dados do pedido.
func (s *Service) auditarLeituraDe(ctx context.Context, d Dono, tela string, empresa uuid.UUID, dados map[string]any) {
	chave := fmt.Sprintf("%s|%s|%s|%v", d.Familia, tela, empresa, dados)
	s.mu.Lock()
	if s.leituras == nil {
		s.leituras = map[string]time.Time{}
	}
	if t, ok := s.leituras[chave]; ok && s.Now().Sub(t) < janelaAuditoriaLeitura {
		s.mu.Unlock()
		return
	}
	s.leituras[chave] = s.Now()
	s.mu.Unlock()
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		return s.auditarTx(ctx, tx, d, Acao{Nome: "console.ler", AlvoTipo: "tela", AlvoNome: tela, EmpresaID: empresa, Dados: dadosLeitura(dados)})
	})
	if err != nil {
		slog.ErrorContext(ctx, "console: auditoria da leitura", "tela", tela, "err", err)
	}
}

// dadosLeitura evita gravar «null» quando não há detalhe.
func dadosLeitura(m map[string]any) any {
	if m == nil {
		return nil
	}
	return m
}

// nomesEmpresas devolve id → nome, situação e plano de todas as empresas, pela função de F1 (não lê a tabela tenants).
type infoEmpresa struct {
	Nome, Situacao, Plano string
	Criada                time.Time
}

func (s *Service) infoEmpresas(ctx context.Context, tx pgx.Tx) (map[uuid.UUID]infoEmpresa, error) {
	rows, err := tx.Query(ctx, `SELECT id, nome, situacao, plano, created_at FROM app_console_tenants()`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	m := map[uuid.UUID]infoEmpresa{}
	for rows.Next() {
		var id uuid.UUID
		var e infoEmpresa
		if err := rows.Scan(&id, &e.Nome, &e.Situacao, &e.Plano, &e.Criada); err != nil {
			return nil, err
		}
		m[id] = e
	}
	return m, rows.Err()
}

func (e infoEmpresa) viva() bool { return e.Situacao == "teste" || e.Situacao == "ativa" }

func trim(s string) string { return strings.TrimSpace(s) }

func arred1(v float64) float64 { return float64(int64(v*10+0.5)) / 10 }
