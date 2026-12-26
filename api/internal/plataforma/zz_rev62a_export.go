package plataforma

import "nitrous/api/internal/platform/db"

// DBRev só existe para o teste de revisão.
func (s *Service) DBRev() *db.DB { return s.db }

// EnvRev só existe para o teste de revisão.
func (s *Service) EnvRev(e string) { s.env = e }
