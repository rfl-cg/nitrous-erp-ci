package vendas

// CRM-G12 (parte P): «cliente abriu a proposta». A página do link público (V-03, /p/$token) avisa, por um sinal (beacon) que só o
// navegador de uma pessoa dispara, que o orçamento foi aberto. O GET do documento NÃO conta: pré-visualizadores de e-mail e WhatsApp,
// antivírus e robôs de link fazem GET e não rodam o JavaScript da página. Além disso o sinal só sai depois de o visitante interagir
// (rolar, tocar, mexer o mouse) ou de a aba ficar visível por alguns segundos, e o servidor descarta navegadores de robô conhecidos
// e os pedidos com DNT/Sec-GPC (o visitante pediu para não ser rastreado) ou de um link com o rastreio desligado pelo vendedor.
//
// Regras: uma linha por SESSÃO (hash do identificador aleatório do navegador): reabrir na mesma sessão só atualiza «ultima_em»,
// então o contador é idempotente. Nunca se guarda o IP inteiro (só o prefixo /24 ou /48). Só orçamento conta (cobrança de venda não).
// O sino avisa uma vez, na primeira abertura do documento; a linha do tempo do cliente (CRM-G01) mostra cada sessão.

import (
	"context"
	"net"
	"net/netip"
	"regexp"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/eventos"
	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/token"
)

// maxSessoesPorPedido limita as linhas por documento: um link vazado e martelado não enche a tabela.
const maxSessoesPorPedido = 200

// reRobo reconhece navegadores de robô e verificadores de link (comparado em minúsculas).
var reRobo = regexp.MustCompile(`bot|crawl|spider|slurp|preview|scan|safelinks|proofpoint|mimecast|barracuda|symantec|trendmicro|headless|phantom|puppeteer|playwright|selenium|lighthouse|curl/|wget|python|java/|go-http-client|libwww|httpclient|facebookexternalhit|whatsapp|telegram|skypeuri|slack|discord|linkedin|microsoft office|pingdom|uptime|monitor|postman|insomnia`)

func ehRobo(userAgent string) bool {
	ua := strings.ToLower(strings.TrimSpace(userAgent))
	return len(ua) < 10 || reRobo.MatchString(ua)
}

// ipAproximado guarda só o prefixo da rede: /24 no IPv4 e /48 no IPv6 (o IP completo nunca é gravado).
func ipAproximado(remoto string) string {
	if h, _, err := net.SplitHostPort(remoto); err == nil {
		remoto = h
	}
	a, err := netip.ParseAddr(strings.TrimSpace(remoto))
	if err != nil {
		return ""
	}
	a = a.Unmap()
	bits := 48
	if a.Is4() {
		bits = 24
	}
	p, err := a.Prefix(bits)
	if err != nil {
		return ""
	}
	return p.String()
}

var reTablet = regexp.MustCompile(`ipad|tablet|kindle|silk`)
var reCelular = regexp.MustCompile(`mobi|android|iphone|ipod`)

func dispositivoDe(userAgent string) string {
	ua := strings.ToLower(userAgent)
	switch {
	case reTablet.MatchString(ua), strings.Contains(ua, "android") && !strings.Contains(ua, "mobile"):
		return "tablet"
	case reCelular.MatchString(ua):
		return "celular"
	}
	return "computador"
}

// AberturaReq é a entrada do sinal público; o Resolve guarda o IP de quem chamou.
type AberturaReq struct {
	httpapi.TokenLink
	UserAgent string `header:"User-Agent"`
	DNT       string `header:"DNT"`
	GPC       string `header:"Sec-GPC"`
	Body      struct {
		Sessao string `json:"sessao" minLength:"16" maxLength:"64" pattern:"^[A-Za-z0-9_-]+$" doc:"Identificador aleatório que o navegador gerou para esta visita (só o hash dele é gravado)"`
	}
	remoto string
}

func (r *AberturaReq) Resolve(ctx huma.Context) []error {
	r.remoto = ctx.RemoteAddr()
	return nil
}

func hashSessao(s string) string { return token.HashHex(s) }

// RegistrarAbertura grava a abertura do link do orçamento. Devolve se a sessão era nova. Tudo o que é descartado (robô, DNT, rastreio
// desligado, documento que não é orçamento) responde igual a uma abertura aceita: quem chama não descobre a regra.
func (s *Service) RegistrarAbertura(ctx context.Context, tok string, in *AberturaReq) (bool, error) {
	if ehRobo(in.UserAgent) || strings.TrimSpace(in.DNT) == "1" || strings.TrimSpace(in.GPC) == "1" {
		return false, nil
	}
	nova := false
	err := s.comoCliente(ctx, "pedidos", "Documento", tok, func(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
		var etapa, clienteNome string
		var naoRastrear bool
		var numero *int64
		var loja uuid.UUID
		var dono *uuid.UUID
		var total string
		err := tx.QueryRow(ctx, `SELECT p.etapa, p.link_nao_rastrear, p.numero_orcamento, p.loja_id, p.total::text, coalesce(c.nome, ''),
				coalesce((SELECT f.user_id FROM funcionarios f WHERE f.id = p.vendedor_id), p.created_by)
			FROM pedidos p LEFT JOIN pessoas c ON c.id = p.cliente_id
			WHERE p.id = $1 AND p.deleted_at IS NULL FOR UPDATE OF p`, id).Scan(&etapa, &naoRastrear, &numero, &loja, &total, &clienteNome, &dono)
		if err != nil {
			return err
		}
		if etapa != Orcamento || naoRastrear {
			return nil
		}
		var existentes int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM pedido_aberturas WHERE pedido_id = $1`, id).Scan(&existentes); err != nil {
			return err
		}
		sessao := hashSessao(in.Body.Sessao)
		if existentes >= maxSessoesPorPedido {
			// teto atingido: só a sessão já conhecida segue atualizando a última abertura
			_, err := tx.Exec(ctx, `UPDATE pedido_aberturas SET ultima_em = now() WHERE pedido_id = $1 AND sessao = $2`, id, sessao)
			return err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO pedido_aberturas (id, tenant_id, pedido_id, sessao, ip_aprox, dispositivo)
			VALUES ($1, app_tenant(), $2, $3, $4, $5)
			ON CONFLICT (pedido_id, sessao) DO UPDATE SET ultima_em = now()
			RETURNING (xmax = 0)`, uuid.Must(uuid.NewV7()), id, sessao, ipAproximado(in.remoto), dispositivoDe(in.UserAgent)).Scan(&nova); err != nil {
			return err
		}
		if nova && existentes == 0 {
			n := int64(0)
			if numero != nil {
				n = *numero
			}
			carga := map[string]any{"id": id, "etapa": etapa, "numero": n, "cliente_nome": clienteNome, "total": total, "usuario_id": dono}
			return eventos.PublicarNaLoja(ctx, tx, eventos.PropostaVista, id, &loja, carga)
		}
		return nil
	})
	return nova, err
}

// ---------- O que o vendedor vê ----------

type AberturaResumo struct {
	PrimeiraEm  time.Time `json:"primeira_em"`
	UltimaEm    time.Time `json:"ultima_em"`
	Dispositivo string    `json:"dispositivo" enum:"computador,celular,tablet," doc:"Tipo de aparelho (só o tipo)"`
	Rede        string    `json:"rede" doc:"Prefixo da rede do visitante (IP truncado: /24 ou /48); nunca o IP inteiro"`
}

type VistoLink struct {
	NaoRastrear bool             `json:"nao_rastrear" doc:"Rastreio do link desligado: nenhuma abertura é registrada"`
	Vezes       int              `json:"vezes" doc:"Sessões diferentes que abriram o link (reabrir na mesma sessão não conta)"`
	PrimeiraEm  *time.Time       `json:"primeira_em"`
	UltimaEm    *time.Time       `json:"ultima_em"`
	Aberturas   []AberturaResumo `json:"aberturas"`
}

type VistoEntrada struct {
	NaoRastrear bool `json:"nao_rastrear" doc:"true desliga o rastreio de aberturas deste link (as já registradas ficam)"`
}

// lerVisto lê o «visto em» do documento da etapa da rota: o orçamento (que nasceu como orçamento, mesmo já virado venda) ou a venda,
// como em Obter; um id de outra etapa dá 404, e a permissão de uma não abre a outra.
func lerVisto(ctx context.Context, tx pgx.Tx, etapa string, id uuid.UUID) (VistoLink, error) {
	out := VistoLink{Aberturas: []AberturaResumo{}}
	if err := tx.QueryRow(ctx, `SELECT link_nao_rastrear FROM pedidos WHERE id = $1 AND deleted_at IS NULL
		AND (($2 = 'venda' AND etapa = 'venda') OR ($2 = 'orcamento' AND numero_orcamento IS NOT NULL))`, id, etapa).Scan(&out.NaoRastrear); err != nil {
		if err == pgx.ErrNoRows {
			return out, apperr.NotFound("Documento")
		}
		return out, err
	}
	if err := acesso.ExigirRegistro(ctx, tx, dominioDaEtapa(etapa), acesso.OpVer, id, "Documento"); err != nil {
		return out, err
	}
	rows, err := tx.Query(ctx, `SELECT primeira_em, ultima_em, dispositivo, ip_aprox FROM pedido_aberturas WHERE pedido_id = $1 ORDER BY primeira_em DESC LIMIT 50`, id)
	if err != nil {
		return out, err
	}
	out.Aberturas, err = pgx.CollectRows(rows, pgx.RowToStructByPos[AberturaResumo])
	if err != nil {
		return out, err
	}
	err = tx.QueryRow(ctx, `SELECT count(*), min(primeira_em), max(ultima_em) FROM pedido_aberturas WHERE pedido_id = $1`, id).Scan(&out.Vezes, &out.PrimeiraEm, &out.UltimaEm)
	return out, err
}

// Visto devolve «visto em» do link de um orçamento (primeira e última abertura, quantas sessões).
func (s *Service) Visto(ctx context.Context, etapa string, id uuid.UUID) (VistoLink, error) {
	if err := perms.Require(ctx, perm(etapa, "ver")); err != nil {
		return VistoLink{}, err
	}
	var out VistoLink
	err := s.db.Tx(ctx, func(tx pgx.Tx) (err error) { out, err = lerVisto(ctx, tx, etapa, id); return })
	return out, err
}

// DefinirRastreio liga ou desliga o rastreio do link de um documento.
func (s *Service) DefinirRastreio(ctx context.Context, etapa string, id uuid.UUID, naoRastrear bool) (VistoLink, error) {
	if err := perms.Require(ctx, perm(etapa, "editar")); err != nil {
		return VistoLink{}, err
	}
	var out VistoLink
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := lerVisto(ctx, tx, etapa, id); err != nil { // 404 para o documento de outra etapa antes de gravar
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE pedidos SET link_nao_rastrear = $2 WHERE id = $1 AND deleted_at IS NULL AND link_nao_rastrear IS DISTINCT FROM $2`, id, naoRastrear)
		if err != nil {
			return err
		}
		if tag.RowsAffected() > 0 {
			if err := audit.Log(ctx, tx, "pedido", id, "link_rastreio", map[string]any{"nao_rastrear": naoRastrear}); err != nil {
				return err
			}
		}
		out, err = lerVisto(ctx, tx, etapa, id)
		return err
	})
	return out, err
}
