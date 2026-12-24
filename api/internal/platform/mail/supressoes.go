package mail

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"log/slog"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/config"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/rede"
	"nitrous/api/internal/platform/segredo"
	"nitrous/api/internal/platform/texto"
	"nitrous/api/internal/platform/token"
)

var ErrEnderecoSuprimido = errors.New("o endereço não aceita e-mails da plataforma")

// Supressoes controla entregas do remetente compartilhado da plataforma.
type Supressoes struct {
	db               *db.DB
	webhook          string
	chaveDescadastro *segredo.Assinador // SEG-18: subchave do segredo do app; a antiga vale sempre (LGPD: descadastro nunca para de funcionar)
	urlDescadastro   string
}

const caminhoDescadastro = "/publico/email/descadastro"

func NovaPlataforma(cfg config.Config, d *db.DB) (SMTP, *Supressoes) {
	s := &Supressoes{db: d, webhook: cfg.SMTPBrevoWebhookSecret}
	u, motivo := rede.ValidarURL(cfg.PublicURL, rede.Regras{SoHTTPS: true, ExigeHost: true, SemUsuario: true})
	if motivo == rede.URLOk && cfg.JWTSecret != "" {
		s.chaveDescadastro = segredo.NovoAssinador([]byte(cfg.JWTSecret), "nitrous-descadastro", []byte(cfg.JWTSecret))
		u.RawQuery, u.Fragment = "", ""
		s.urlDescadastro = u.JoinPath("/v1" + caminhoDescadastro).String()
	}
	return SMTP{
		Addr: cfg.SMTPAddr, De: cfg.SMTPFrom, Usuario: cfg.SMTPUser, Senha: cfg.SMTPPass,
		ReplyTo: cfg.SMTPReplyTo, DominioMensagem: cfg.SMTPMessageIDDomain, STARTTLS: cfg.SMTPStartTLS,
		Descadastro: s.link, consultarSupressao: s.bloquear,
	}, s
}

func hashEndereco(email string) [sha256.Size]byte {
	return sha256.Sum256([]byte(texto.NormalizarEmail(email)))
}

func (s *Supressoes) bloquear(ctx context.Context, email string, aviso bool) error {
	motivo, err := s.motivoSupressao(ctx, hashEndereco(email), aviso)
	if err != nil {
		slog.ErrorContext(ctx, "e-mail da plataforma: falha ao consultar supressões", "err", err)
		return errors.New("não foi possível consultar a lista de supressão do e-mail da plataforma")
	}
	if motivo != "" {
		slog.InfoContext(ctx, "e-mail da plataforma ignorado por supressão", "motivo", motivo)
		return ErrEnderecoSuprimido
	}
	return nil
}

func (s *Supressoes) webhookAutorizado(valor string) bool {
	return s.webhook != "" && token.Igual(valor, s.webhook)
}

func (s *Supressoes) registrarEventos(ctx context.Context, eventos []BrevoWebhookEvento) error {
	supressoes, err := supressoesDoLote(eventos)
	if err != nil {
		return err
	}
	return s.gravar(ctx, supressoes)
}

// supressoesDoLote lê o lote do webhook: evento malformado reprova o lote inteiro; evento que não suprime e endereço que
// nem texto.EnderecoEmail salva ficam de fora; «Fulano <a@b.com>» vira a@b.com.
func supressoesDoLote(eventos []BrevoWebhookEvento) ([]supressao, error) {
	supressoes := make([]supressao, 0, len(eventos))
	for _, evento := range eventos {
		if evento.Evento == "" || len(evento.Evento) > 64 || len(evento.Email) > 320 {
			return nil, apperr.Invalid(map[string]string{"event": "Evento de entrega inválido."})
		}
		switch evento.Evento {
		case "hard_bounce", "spam", "unsubscribed", "blocked", "invalid_email":
		default:
			continue
		}
		email, ok := texto.EnderecoEmail(evento.Email)
		if !ok {
			continue // endereço que nem a extração salva não recebe envio: não há o que suprimir, e o lote segue
		}
		supressoes = append(supressoes, supressao{hashEndereco(email), evento.Evento})
	}
	return supressoes, nil
}

func assinarDescadastro(chave, hash []byte) []byte {
	return segredo.HMAC(chave, []byte("nitrous:descadastro:"), hash)
}

func (s *Supressoes) assinar(hash []byte) []byte {
	return assinarDescadastro(s.chaveDescadastro.Chave(), hash)
}

func (s *Supressoes) link(email string) string {
	if s.urlDescadastro == "" {
		return ""
	}
	hash := hashEndereco(email)
	token := base64.RawURLEncoding.EncodeToString(append(hash[:], s.assinar(hash[:])...))
	return s.urlDescadastro + "?token=" + token
}

func (s *Supressoes) hashDescadastro(token string) ([sha256.Size]byte, error) {
	b, err := base64.RawURLEncoding.DecodeString(token)
	if s.urlDescadastro == "" || err != nil || len(b) != 2*sha256.Size ||
		!s.chaveDescadastro.ConfereSempreLegado(func(k []byte) []byte { return assinarDescadastro(k, b[:sha256.Size]) }, b[sha256.Size:]) {
		return [sha256.Size]byte{}, apperr.NotFound("Link de descadastro")
	}
	return [sha256.Size]byte(b[:sha256.Size]), nil
}

func (s *Supressoes) descadastrar(ctx context.Context, token string) error {
	hash, err := s.hashDescadastro(token)
	if err != nil {
		return err
	}
	return s.gravar(ctx, []supressao{{hash, "unsubscribed"}})
}
