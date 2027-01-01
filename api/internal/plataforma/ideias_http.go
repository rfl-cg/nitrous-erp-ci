package plataforma

import (
	"github.com/danielgtaylor/huma/v2"

	"nitrous/api/internal/platform/storage"
)

// ComArquivos liga o armazenamento de arquivos (anexos das ideias).
func (s *Service) ComArquivos(st storage.Storage) *Service { s.arquivos = st; return s }

// registrarIdeias expõe as rotas das ideias e novas funções (usar opDono).
func (s *Service) registrarIdeias(huma.API) {}
