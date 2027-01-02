package correio

import (
	"time"

	"nitrous/api/internal/plataforma"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/entradaassinada"
	"nitrous/api/internal/platform/mail"
	"nitrous/api/internal/platform/storage"
)

const (
	// DominioPadrao vale quando NITROUS_CORREIO_DOMINIO não está definido.
	DominioPadrao = "nitrouserp.com"
	// TetoBytesPadrao é o teto do armazenamento do e-mail (o disco do servidor é dividido): ao atingir, guardam-se só os cabeçalhos.
	TetoBytesPadrao = int64(2) << 30
)

// Config é o que o correio precisa de fora. Sem Segredo a entrada está desligada (a rota responde 404).
type Config struct {
	Segredo   []byte
	Dominio   string
	TetoBytes int64
}

// Service é o correio da empresa.
type Service struct {
	db      *db.DB
	st      storage.Storage
	cfg     Config
	relogio func() time.Time
	porta   entradaassinada.Porta
	// console (73B): quem confere o dono e grava a auditoria, o envio pela plataforma e a chave NITROUS_CORREIO_ENVIO
	console *plataforma.Service
	mail    mail.Sender
	envio   bool
}

// New monta o serviço.
func New(d *db.DB, st storage.Storage, cfg Config) *Service {
	if cfg.Dominio == "" {
		cfg.Dominio = DominioPadrao
	}
	if cfg.TetoBytes <= 0 {
		cfg.TetoBytes = TetoBytesPadrao
	}
	s := &Service{db: d, st: st, cfg: cfg, relogio: time.Now}
	s.porta = novaPorta(s)
	return s
}

// Ativo diz se a entrada está ligada.
func (s *Service) Ativo() bool { return len(s.cfg.Segredo) > 0 }

// Agora troca o relógio (testes).
func (s *Service) Agora(f func() time.Time) { s.relogio = f }

// ComTeto troca o teto do armazenamento (testes).
func (s *Service) ComTeto(bytes int64) { s.cfg.TetoBytes = bytes }
