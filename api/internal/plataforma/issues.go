package plataforma

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/melhoria"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/github"
	"nitrous/api/internal/platform/texto"
	"nitrous/api/internal/platform/token"
)

// AbridorDeIssue é o que as outras telas do console usam para pedir uma issue no GitHub. A origem e a chave identificam o motivo
// (ex.: «sentry» e o código do problema): o mesmo par abre uma issue só.
type AbridorDeIssue interface {
	AbrirIssue(ctx context.Context, origem, chave, titulo, corpo string, etiquetas []string) (numero int, err error)
}

var _ AbridorDeIssue = (*Service)(nil)

// ErrIssuesNaoConfigurado: falta o token do GitHub para as issues.
var ErrIssuesNaoConfigurado = apperr.Conflict("A abertura de issues não está configurada. Falta a variável NITROUS_GITHUB_ISSUES_TOKEN no servidor.")

var (
	errIssueEmAndamento = apperr.Conflict("A abertura desta issue ainda não foi confirmada. Tente novamente em alguns minutos.")
	errIssueFalhou      = apperr.Conflict("Não foi possível abrir a issue no GitHub. Tente novamente em instantes.")
	errIssueLimite      = apperr.Conflict("O GitHub limitou temporariamente a abertura de issues. Tente novamente mais tarde.")
	errTetoIssues       = errors.New("teto de issues automáticas por hora")
)

const (
	// esperaReserva: enquanto uma reserva sem número é mais nova que isto, outra tentativa não entra. O cliente do GitHub desiste em 20 s.
	esperaReserva  = 2 * time.Minute
	maxTituloIssue = 120
	maxCorpoIssue  = 4000
)

// issuesEstado é o que o service guarda para as issues (um campo só em Service).
type issuesEstado struct {
	console *melhoria.Console // o cache e o cliente do GitHub da tela «Melhorias»; nil = sem GitHub
	regraEm time.Time         // última rodada da regra do Sentry (protegido por s.mu)
}

// ComIssues liga a lista e a abertura de issues ao mesmo cache da tela «Melhorias».
func (s *Service) ComIssues(c *melhoria.Console) *Service { s.gh.console = c; return s }

// AbrirIssue abre uma issue para o motivo (origem + chave), uma vez só: repetir devolve o número da que já existe. O título e o texto
// saem sem dados pessoais nem menções. Quem chama já conferiu o dono (ou é uma rotina do servidor).
//
// Limite conhecido: se o GitHub criar a issue e a resposta se perder, a próxima tentativa a encontra pela linha de marca no texto, desde
// que ela esteja entre as issues que o console lê (as 300 mais novas, com pull requests na conta).
func (s *Service) AbrirIssue(ctx context.Context, origem, chave, titulo, corpo string, etiquetas []string) (int, error) {
	return s.abrirIssue(ctx, pedidoDeIssue{origem: origem, chave: chave, titulo: titulo, corpo: corpo, etiquetas: etiquetas})
}

type pedidoDeIssue struct {
	origem, chave, titulo, corpo string
	etiquetas                    []string
	link                         string                  // endereço do próprio servidor de origem: entra depois da limpeza, que mascararia os números dele
	tetoHora                     int                     // > 0: abertura automática, com no máximo tantas por hora
	aoSalvar                     func(pgx.Tx, int) error // na mesma transação que guarda o número (auditoria)
	achada                       *bool                   // vira true quando a issue já existia no GitHub, de uma tentativa anterior
}

// marcaDaIssue é a linha que identifica o motivo dentro do texto. A do Sentry é a mesma de scripts/sentry-issues.sh: um não repete o outro.
func marcaDaIssue(origem, chave string) string {
	if origem == "sentry" {
		return "sentry-id: " + texto.UmaLinha(chave)
	}
	return "nitrous-ref: " + token.HashHex(origem + "\x00" + chave)[:20]
}

func (s *Service) abrirIssue(ctx context.Context, p pedidoDeIssue) (int, error) {
	if !s.gh.console.Configurado() {
		return 0, ErrIssuesNaoConfigurado
	}
	numero, err := s.reservarIssue(ctx, p)
	if err != nil || numero > 0 {
		return numero, err
	}
	// daqui em diante a reserva é desta chamada: quem desistir (ou o GitHub falhar) devolve a vez
	ctx = context.WithoutCancel(ctx)
	marca := marcaDaIssue(p.origem, p.chave)
	semDuvida := true // nada foi criado: a reserva pode voltar na hora
	numero, err = s.gh.console.ProcurarLinha(ctx, marca)
	if err == nil && numero > 0 && p.achada != nil {
		*p.achada = true
	}
	if err == nil && numero == 0 {
		titulo := texto.Reticencias(strings.TrimSpace(melhoria.Sanitizar(texto.UmaLinha(p.titulo))), maxTituloIssue)
		corpo := texto.Reticencias(melhoria.Sanitizar(strings.TrimSpace(p.corpo)), maxCorpoIssue)
		if p.link != "" {
			corpo += "\n" + p.link
		}
		numero, err = s.gh.console.CriarIssue(ctx, titulo, corpo+"\n\n"+marca, p.etiquetas)
		var limite *github.ErroLimite
		semDuvida = errors.Is(err, github.ErrCriacaoRecusada) || errors.As(err, &limite)
	}
	if err != nil {
		slog.WarnContext(ctx, "console: abrir issue", "origem", p.origem, "erro", err.Error())
		// sem certeza (rede, tempo esgotado, 5xx), o GitHub ainda pode estar criando: a reserva segue pelo prazo dela
		if semDuvida {
			if e := s.db.SysTx(ctx, func(tx pgx.Tx) error {
				_, e := tx.Exec(ctx, `UPDATE plataforma_issues_vinculos SET reservado_em = 'epoch' WHERE origem = $1 AND chave = $2 AND numero IS NULL`, p.origem, p.chave)
				return e
			}); e != nil {
				slog.WarnContext(ctx, "console: liberar a reserva da issue", "err", e)
			}
		}
		var limite *github.ErroLimite
		if errors.As(err, &limite) {
			return 0, errIssueLimite
		}
		return 0, errIssueFalhou
	}
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE plataforma_issues_vinculos SET numero = $3 WHERE origem = $1 AND chave = $2`, p.origem, p.chave, numero); err != nil {
			return err
		}
		if p.aoSalvar != nil {
			return p.aoSalvar(tx, numero)
		}
		return nil
	})
	return numero, err
}

// reservarIssue devolve o número quando o motivo já tem issue; 0 e sem erro quando a reserva passou a ser desta chamada.
func (s *Service) reservarIssue(ctx context.Context, p pedidoDeIssue) (numero int, err error) {
	agora := s.Now()
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		if p.tetoHora > 0 {
			// uma réplica de cada vez confere o teto
			if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('plataforma_issues_automaticas'))`); err != nil {
				return err
			}
			// a própria reserva fica fora da conta; a que já tem número nem passa pelo teto
			var feita bool
			var naHora int
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM plataforma_issues_vinculos WHERE origem = $1 AND chave = $2 AND numero IS NOT NULL),
				(SELECT count(*) FROM plataforma_issues_vinculos WHERE automatica AND criado_em > $3 AND (origem, chave) <> ($1, $2))`,
				p.origem, p.chave, agora.Add(-time.Hour)).Scan(&feita, &naHora); err != nil {
				return err
			}
			if !feita && naHora >= p.tetoHora {
				return errTetoIssues
			}
		}
		tag, err := tx.Exec(ctx, `INSERT INTO plataforma_issues_vinculos (origem, chave, automatica, criado_em, reservado_em) VALUES ($1, $2, $3, $4, $4)
			ON CONFLICT (origem, chave) DO NOTHING`, p.origem, p.chave, p.tetoHora > 0, agora)
		if err != nil || tag.RowsAffected() == 1 {
			return err
		}
		var n *int
		var reservado time.Time
		if err := tx.QueryRow(ctx, `SELECT numero, reservado_em FROM plataforma_issues_vinculos WHERE origem = $1 AND chave = $2 FOR UPDATE`, p.origem, p.chave).Scan(&n, &reservado); err != nil {
			return err
		}
		if n != nil {
			numero = *n
			return nil
		}
		if agora.Sub(reservado) < esperaReserva {
			return errIssueEmAndamento
		}
		_, err = tx.Exec(ctx, `UPDATE plataforma_issues_vinculos SET reservado_em = $3,
			criado_em = CASE WHEN automatica THEN $3 ELSE criado_em END WHERE origem = $1 AND chave = $2`, p.origem, p.chave, agora) // nova tentativa conta no teto da hora
		return err
	})
	return numero, err
}
