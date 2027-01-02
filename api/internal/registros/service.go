// Package registros é a consulta única dos registros: a mesma consulta responde ao dono (todas as empresas) e a uma empresa (só a dela).
package registros

import (
	"time"

	"nitrous/api/internal/platform/db"
)

type Service struct {
	db         *db.DB
	Now        func() time.Time // relógio dos períodos padrão (os testes o adiantam)
	Prazo      time.Duration    // teto de tempo de cada fonte
	PrazoTotal time.Duration    // teto do pedido inteiro
	// Historicos são as funções de histórico dos módulos, por tipo de objeto do audit_log (ligadas em app).
	Historicos map[string]Historico
}

func NewService(d *db.DB) *Service {
	return &Service{db: d, Now: time.Now, Prazo: 5 * time.Second, PrazoTotal: 10 * time.Second}
}
