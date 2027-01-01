package plataforma

import (
	"github.com/danielgtaylor/huma/v2"

	"nitrous/api/internal/registros"
)

// ComRegistros liga a consulta única dos registros ao console.
func (s *Service) ComRegistros(r *registros.Service) *Service { s.registros = r; return s }

// registrarRegistros expõe as rotas da central de registros (usar opDono).
func (s *Service) registrarRegistros(huma.API) {}
