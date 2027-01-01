package plataforma

import (
	"github.com/danielgtaylor/huma/v2"

	"nitrous/api/internal/cupons"
)

// ComCupons liga os cupons do Nitrous ao console.
func (s *Service) ComCupons(c *cupons.Service) *Service { s.cupons = c; return s }

// registrarCupons expõe as rotas dos cupons (usar opDono).
func (s *Service) registrarCupons(huma.API) {}
