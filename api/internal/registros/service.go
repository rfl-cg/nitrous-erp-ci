// Package registros é a consulta única dos registros: a mesma consulta responde ao dono (todas as empresas) e a uma empresa (só a dela).
package registros

import (
	"time"

	"github.com/danielgtaylor/huma/v2"

	"nitrous/api/internal/platform/db"
)

type Service struct {
	db  *db.DB
	Now func() time.Time // relógio dos períodos padrão (os testes o adiantam)
}

func NewService(d *db.DB) *Service { return &Service{db: d, Now: time.Now} }

// Register expõe as rotas da própria empresa.
func (s *Service) Register(huma.API) {}
