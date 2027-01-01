// Package cupons cuida dos cupons do Nitrous (assinatura da plataforma). Não tem relação com os cupons das lojas (itens/cupons.go).
package cupons

import (
	"time"

	"github.com/danielgtaylor/huma/v2"

	"nitrous/api/internal/iam"
	"nitrous/api/internal/platform/db"
)

// Service implementa iam.Cupom. Enquanto os métodos não forem escritos, vale o iam.SemCupom embutido: nenhum código é aceito.
type Service struct {
	iam.SemCupom
	db  *db.DB
	Now func() time.Time // relógio da validade (os testes o fixam)
}

var _ iam.Cupom = (*Service)(nil)

func NewService(d *db.DB) *Service { return &Service{db: d, Now: time.Now} }

// Register expõe as rotas públicas dos cupons.
func (s *Service) Register(huma.API) {}
