package agenda

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/limite"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/token"
)

// Feed iCal da Agenda (AGE-01): a pessoa gera um link secreto, somente leitura, e o calendário do celular o assina. O feed traz só os
// itens DELA (camada «Meus» e as visitas dela), 7 dias para trás e 90 para a frente. O token só aparece na criação; o banco guarda o
// SHA-256 (migration 1220). Não há ferramenta MCP: o token é um segredo e não passa por agente.

const (
	icalDiasAtras  = 7
	icalDiasFrente = 90
	// A consulta da Agenda aceita até 93 dias por vez (maxDias), então o feed pede em duas faixas e junta.
	icalPrimeiraFaixa  = 80
	icalMaxPorHora     = 60 // consultas por link e por hora; o calendário do aparelho consulta de hora em hora
	icalNomeCalendario = "Nitrous · Minha agenda"
)

var reTokenIcal = regexp.MustCompile(`^[0-9a-f]{64}$`)

// AcessoFn monta o principal de uma pessoa (permissões do grupo dela e loja), como se ela tivesse entrado; o feed roda sem sessão.
type AcessoFn func(ctx context.Context, tenant, uid uuid.UUID) (authctx.Principal, error)

type icalConfig struct {
	publicURL string
	acesso    AcessoFn
	lim       *limite.Limitador
}

// ComIcal liga o feed: publicURL é o endereço público da API (monta o link) e acesso resolve a pessoa dona do link.
func (s *Service) ComIcal(publicURL string, acesso AcessoFn) *Service {
	s.ical.publicURL = strings.TrimRight(publicURL, "/")
	s.ical.acesso = acesso
	s.LimitarIcal(icalMaxPorHora, time.Hour)
	return s
}

// LimitarIcal troca o limite de consultas por link (o padrão são 60 por hora; os testes usam um menor).
func (s *Service) LimitarIcal(max int, janela time.Duration) {
	s.ical.lim = limite.NovoLimitador(max, janela)
	s.ical.lim.Teto = 10000 // quem inventa tokens sem parar não faz a memória crescer sem fim
}

// IcalEstado é o estado do link da pessoa.
type IcalEstado struct {
	Ativo          bool       `json:"ativo"`
	CriadoEm       *time.Time `json:"criado_em"`
	UltimoAcessoEm *time.Time `json:"ultimo_acesso_em"`
}

// IcalLink é o link recém-criado. O token só aparece aqui: depois dele só resta gerar outro.
type IcalLink struct {
	URL       string    `json:"url" doc:"Endereço do feed (.ics), com o token secreto"`
	URLWebcal string    `json:"url_webcal" doc:"O mesmo endereço com webcal://, que abre direto no calendário do celular"`
	CriadoEm  time.Time `json:"criado_em"`
}

func hashIcal(tok string) string { return token.HashHex(tok) }

func (s *Service) donoDoLink(ctx context.Context) (authctx.Principal, error) {
	if err := perms.Require(ctx, PermVer); err != nil {
		return authctx.Principal{}, err
	}
	p, err := perms.Principal(ctx)
	if err != nil {
		return p, err
	}
	if p.Tipo != "usuario" || p.UserID == uuid.Nil {
		return p, apperr.Forbidden("O link da agenda é de quem está logado, não de uma chave de API.")
	}
	return p, nil
}

// IcalEstado diz se a pessoa tem um link ativo (nunca devolve o token). Só lê: como o resto da leitura da agenda (perms.Dono), vale
// também para a chave de API e o OAuth, que veem o estado do link da pessoa que os criou (MCP-39); gerar e revogar seguem só da sessão.
func (s *Service) IcalEstado(ctx context.Context) (IcalEstado, error) {
	if err := perms.Require(ctx, PermVer); err != nil {
		return IcalEstado{}, err
	}
	_, dono, err := perms.Dono(ctx, "O link da agenda é de quem está logado.")
	if err != nil {
		return IcalEstado{}, err
	}
	var out IcalEstado
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `SELECT criado_em, ultimo_acesso_em FROM agenda_ical_tokens WHERE user_id = $1 AND revogado_em IS NULL`, dono).Scan(&out.CriadoEm, &out.UltimoAcessoEm)
		if err == pgx.ErrNoRows {
			return nil
		}
		out.Ativo = err == nil
		return err
	})
	return out, err
}

// IcalGerar cria um link novo e revoga o anterior (o calendário que assinava o antigo para de receber).
func (s *Service) IcalGerar(ctx context.Context) (IcalLink, error) {
	p, err := s.donoDoLink(ctx)
	if err != nil {
		return IcalLink{}, err
	}
	tok := token.Hex(32)
	var out IcalLink
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE agenda_ical_tokens SET revogado_em = now() WHERE user_id = $1 AND revogado_em IS NULL`, p.UserID); err != nil {
			return err
		}
		var id uuid.UUID
		if err := tx.QueryRow(ctx, `INSERT INTO agenda_ical_tokens (user_id, token_hash) VALUES ($1, $2) RETURNING id, criado_em`, p.UserID, hashIcal(tok)).Scan(&id, &out.CriadoEm); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "agenda_ical", id, "gerado", map[string]any{})
	})
	if err != nil {
		return IcalLink{}, err
	}
	out.URL = s.ical.publicURL + "/v1/agenda/ical/" + tok + ".ics"
	out.URLWebcal = out.URL
	for _, esq := range []string{"https://", "http://"} {
		if strings.HasPrefix(out.URL, esq) {
			out.URLWebcal = "webcal://" + strings.TrimPrefix(out.URL, esq)
			break
		}
	}
	return out, nil
}

// IcalRevogar corta o acesso na hora. Não apaga nada da agenda.
func (s *Service) IcalRevogar(ctx context.Context) error {
	p, err := s.donoDoLink(ctx)
	if err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		var id uuid.UUID
		err := tx.QueryRow(ctx, `UPDATE agenda_ical_tokens SET revogado_em = now() WHERE user_id = $1 AND revogado_em IS NULL RETURNING id`, p.UserID).Scan(&id)
		if err == pgx.ErrNoRows {
			return nil
		}
		if err != nil {
			return err
		}
		return audit.Log(ctx, tx, "agenda_ical", id, "revogado", map[string]any{})
	})
}

// Feed devolve o .ics do link «<token>.ics», sem sessão. Token errado, revogado, de pessoa sem acesso ou inexistente dão o mesmo 404.
func (s *Service) Feed(ctx context.Context, arquivo string) ([]byte, error) {
	naoAchou := apperr.NotFound("Agenda")
	token, ok := strings.CutSuffix(arquivo, ".ics")
	if !ok || !reTokenIcal.MatchString(token) || s.ical.acesso == nil {
		return nil, naoAchou
	}
	h := hashIcal(token)
	if retry, ok := s.ical.lim.Permitir(h); !ok {
		return nil, apperr.TooManyRequests("Muitas consultas a este link. Tente novamente em instantes.", retry)
	}
	var tenant, uid uuid.UUID
	if err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT tenant_id, user_id FROM app_agenda_ical($1)`, h).Scan(&tenant, &uid)
	}); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, naoAchou
		}
		return nil, s.icalIndisponivel(ctx, "agenda.ical_token", err, naoAchou) // banco fora não é «calendário inexistente» (ROB-04)
	}
	p, err := s.ical.acesso(ctx, tenant, uid)
	if err != nil || p.TenantID != tenant || p.UserID != uid {
		return nil, s.icalIndisponivel(ctx, "agenda.ical_acesso", err, naoAchou)
	}
	p.Canal = "ical"
	ctx = authctx.With(ctx, p)
	agora := time.Now()
	hoje := br.DiaEmBrasilia(agora)
	dia := func(n int) string { return hoje.AddDate(0, 0, n).Format(time.DateOnly) }
	// Os mesmos itens que a tela mostra em «Minha agenda»: a camada «Meus» e as visitas dela, sem depender do que ela desligou na tela.
	camadas := []string{CamadaMeus, CamadaVisitas}
	itens := []AgendaItem{}
	for _, faixa := range [][2]int{{-icalDiasAtras, icalPrimeiraFaixa}, {icalPrimeiraFaixa + 1, icalDiasFrente}} {
		v, err := s.Visao(ctx, AgendaFiltro{De: dia(faixa[0]), Ate: dia(faixa[1]), Escopo: EscopoMinhas, Camadas: camadas})
		if err != nil {
			return nil, s.icalIndisponivel(ctx, "agenda.ical_visao", err, naoAchou) // sem agenda.ver (grupo mudou) o feed deixa de existir, sem dizer por quê
		}
		itens = append(itens, v.Itens...)
	}
	return gerarIcal(icalNomeCalendario, agora, eventosDoFeed(itens)), nil
}

// icalRetry é o Retry-After do 503 do feed: o calendário volta a buscar sozinho, e um minuto basta para o banco voltar.
const icalRetry = 60 * time.Second

// icalIndisponivel devolve o 503 do feed quando a causa é falha do banco; qualquer outro erro (sem acesso, sem permissão, link de
// outra pessoa) segue como o 404 de sempre, para o link não revelar nada. Um 404 faria o calendário apagar a assinatura.
func (s *Service) icalIndisponivel(ctx context.Context, operacao string, err, naoAchou error) error {
	if out := httpapi.IndisponivelSeInfra(ctx, operacao, err, icalRetry); apperr.EhInfra(out) {
		return out
	}
	return naoAchou
}
