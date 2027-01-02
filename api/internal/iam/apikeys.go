package iam

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/limite"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/rede"
	"nitrous/api/internal/platform/texto"
	"nitrous/api/internal/platform/token"
	"nitrous/api/internal/seguranca"
)

// Chaves de API autenticam agentes de IA no MCP. Formato: nk_<prefixo>_<segredo>.
// Só o hash do segredo fica no banco; a chave completa aparece uma única vez, na criação.

type ChaveAPI struct {
	ID        uuid.UUID  `json:"id"`
	Nome      string     `json:"nome"`
	Prefixo   string     `json:"prefixo"`
	Escopos   []string   `json:"escopos"`
	LojaID    uuid.UUID  `json:"loja_id"`
	UltimoUso *time.Time `json:"ultimo_uso,omitempty"`
	Revogada  bool       `json:"revogada"`
	CriadaEm  time.Time  `json:"criada_em"`
	IPs       []string   `json:"ips,omitempty" required:"false" doc:"IPs ou faixas CIDR de onde a chave pode ser usada (PERM-30); vazio: qualquer IP"`
	Chave     string     `json:"chave,omitempty" doc:"Só é devolvida na criação"`
}

type ChaveInput struct {
	Nome    string   `json:"nome" minLength:"2" maxLength:"80"`
	Escopos []string `json:"escopos" maxItems:"50" minItems:"1" doc:"mcp:read e/ou mcp:write; ou apenas automacao (Zapier, Make, n8n)"`
	IPs     []string `json:"ips,omitempty" required:"false" maxItems:"100" doc:"IPs ou faixas CIDR de onde a chave pode ser usada; vazio: qualquer IP. A chave não segue o horário nem a rede da pessoa que a criou (servidor de integração), só esta lista"`
}

func (s *Service) CriarChave(ctx context.Context, in ChaveInput) (ChaveAPI, error) {
	if p := authctx.Atual(ctx); p.EmailNaoConfirmado {
		return ChaveAPI{}, apperr.EmailNaoConfirmado()
	}
	if err := perms.Require(ctx, "config.chaves_api"); err != nil {
		return ChaveAPI{}, err
	}
	if slices.Contains(in.Escopos, "automacao") && len(in.Escopos) > 1 {
		return ChaveAPI{}, apperr.Invalid(map[string]string{"escopos": "A chave de automação não pode ser combinada com os escopos do MCP: crie outra chave."})
	}
	if f := (apperr.Fields{}); !texto.CabeLista(f, "escopos", len(in.Escopos), texto.MaxEscopos, "A lista de escopos") {
		return ChaveAPI{}, f.Err()
	}
	for _, e := range in.Escopos {
		if _, ok := perms.Escopos[e]; !ok {
			return ChaveAPI{}, apperr.Invalid(map[string]string{"escopos": "Escopo desconhecido: " + e})
		}
	}
	ips := []string{}
	for _, r := range in.IPs {
		if r = strings.TrimSpace(r); r != "" {
			ips = append(ips, r)
		}
	}
	if len(ips) > 100 {
		return ChaveAPI{}, apperr.Invalid(map[string]string{"ips": "Use no máximo 100 IPs ou faixas."})
	}
	if _, invalidos := acesso.ParseRedes(ips); len(invalidos) > 0 {
		return ChaveAPI{}, apperr.Invalid(map[string]string{"ips": "IP ou faixa inválida: " + strings.Join(invalidos, ", ")})
	}
	p := authctx.Atual(ctx)
	prefixo := strings.ToLower(randToken(6))
	prefixo = strings.NewReplacer("-", "x", "_", "y").Replace(prefixo)
	segredo := randToken(32)
	k := ChaveAPI{ID: uuid.Must(uuid.NewV7()), Nome: strings.TrimSpace(in.Nome), Prefixo: prefixo, Escopos: in.Escopos, LojaID: p.LojaID, IPs: ips,
		CriadaEm: s.Now(), Chave: "nk_" + prefixo + "_" + segredo}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if !slices.Contains(in.Escopos, "automacao") && (s.emVigorContexto(ctx) || acesso.ModoEm(p.AcessoModos, "ia") != acesso.ModoCompat) {
			if _, err := s.acessoAtual(ctx, tx, p.UserID, p.LojaID, acesso.CanalMCP); err != nil {
				return err
			}
		}
		_, err := tx.Exec(ctx, `INSERT INTO api_keys (id, tenant_id, nome, prefixo, hash, escopos, loja_id, created_by, ips) VALUES ($1, app_tenant(), $2, $3, $4, $5, $6, $7, $8)`,
			k.ID, k.Nome, prefixo, sha(segredo), in.Escopos, p.LojaID, p.UserID, ips)
		if err != nil {
			return err
		}
		alcance := "A chave dá a um agente de IA o mesmo acesso da pessoa nesses escopos."
		if slices.Contains(in.Escopos, "automacao") { // CON-06
			alcance = "A chave permite que o Zapier, o Make ou o n8n assinem eventos e recebam os dados."
		}
		if err := audit.Log(ctx, tx, "chave", k.ID, "criada", map[string]any{"escopos": in.Escopos, "ips": len(ips), "loja_id": p.LojaID}); err != nil {
			return err
		}
		_, err = seguranca.Registrar(ctx, tx, seguranca.Alerta{Tipo: seguranca.ChaveAPICriada, Chave: "chave:" + k.ID.String(), IP: authctx.IP(ctx),
			Titulo: "Chave de API criada: " + k.Nome, Texto: fmt.Sprintf("%s criou a chave «%s» com acesso %s. %s", p.Nome, k.Nome, strings.Join(in.Escopos, " e "), alcance),
			Detalhe: map[string]any{"chave": k.Nome, "escopos": in.Escopos, "ips": len(ips)}})
		return err
	})
	return k, err
}

func (s *Service) ListarChaves(ctx context.Context) ([]ChaveAPI, error) {
	if err := perms.Require(ctx, "config.chaves_api"); err != nil {
		return nil, err
	}
	var out []ChaveAPI
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		lojas, restrito, err := perms.Restrito(ctx, tx)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT id, nome, prefixo, escopos, loja_id, last_used_at, revoked_at IS NOT NULL, created_at, ips FROM api_keys WHERE (NOT $1::boolean OR loja_id = ANY($2)) ORDER BY created_at DESC`, restrito, lojas)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (ChaveAPI, error) {
			var k ChaveAPI
			err := r.Scan(&k.ID, &k.Nome, &k.Prefixo, &k.Escopos, &k.LojaID, &k.UltimoUso, &k.Revogada, &k.CriadaEm, &k.IPs)
			return k, err
		})
		return err
	})
	return out, err
}

func (s *Service) RevogarChave(ctx context.Context, id uuid.UUID) error {
	if err := perms.Require(ctx, "config.chaves_api"); err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		var loja uuid.UUID
		var revogada bool
		if err := tx.QueryRow(ctx, `SELECT loja_id, revoked_at IS NOT NULL FROM api_keys WHERE id = $1 FOR UPDATE`, id).Scan(&loja, &revogada); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return apperr.NotFound("Chave")
			}
			return err
		}
		if err := perms.RequireLoja(ctx, tx, loja); err != nil {
			return err
		}
		if revogada {
			return apperr.NotFound("Chave")
		}
		if _, err := tx.Exec(ctx, `UPDATE api_keys SET revoked_at = now() WHERE id = $1`, id); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "chave", id, "revogada", map[string]any{"loja_id": loja})
	})
}

// permissoesDoEscopoDe é a interseção entre os escopos concedidos (chave de API ou OAuth) e as permissões atuais de
// quem os concedeu: um agente nunca pode mais que a pessoa por trás dele. Leva as negações das camadas novas (PERM-22): a chave e o OAuth nunca passam do que a pessoa
// tem de fato (P6), nem do que um grupo de restrição ou um ajuste «desliga» tirou dela.
func permissoesDoEscopoDe(user authctx.Principal, escopos []string) []string {
	var out []string
	for _, e := range escopos {
		for _, perm := range perms.Escopos[e] {
			if user.Can(perm) && !slices.Contains(out, perm) {
				out = append(out, perm)
			}
		}
	}
	return out
}

// VerificarChave autentica uma chave de API e devolve o principal com as permissões dos escopos
// limitadas às permissões ATUAIS de quem criou a chave. Criador desativado, excluído, fora do horário
// de acesso ou sem acesso à loja da chave: a chave é recusada.
func (s *Service) VerificarChave(ctx context.Context, chave string) (authctx.Principal, error) {
	parts := strings.SplitN(chave, "_", 3)
	if len(parts) != 3 || parts[0] != "nk" {
		return authctx.Principal{}, apperr.Unauthorized("Chave de API inválida.")
	}
	var p authctx.Principal
	var nome string
	// PERM-30b: qual lista recusou o IP. A da chave é conferida primeiro; a outra recusa possível é a da pessoa que criou a chave.
	motivo := "lista de IPs da pessoa que criou a chave"
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		var hash string
		var escopos, ipsChave []string
		var criador *uuid.UUID
		err := tx.QueryRow(ctx, `SELECT id, tenant_id, loja_id, nome, hash, escopos, created_by, ips FROM api_keys WHERE prefixo = $1 AND revoked_at IS NULL`, parts[1]).
			Scan(&p.APIKeyID, &p.TenantID, &p.LojaID, &nome, &hash, &escopos, &criador, &ipsChave)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err // falha do banco não é chave inválida (ROB-02)
		}
		// defesa em profundidade: o outro lado é sha(...) e nunca é vazio; o vazio aqui recusa antes da comparação.
		if err != nil || hash == "" || !token.Igual(hash, sha(parts[2])) || criador == nil {
			return apperr.Unauthorized("Chave de API inválida.")
		}
		// PERM-30: a chave só vale dos IPs dela (a lista vazia não restringe). Só quem tem o segredo chega aqui, então o motivo é dito.
		if !IPPermitido(ipsChave, authctx.IP(ctx)) {
			motivo = "lista de IPs da chave"
			return apperr.ForbiddenCode("ip_negado", "Acesso negado: o IP de origem não está na lista permitida desta chave de API.")
		}
		// A chave é servidor de integração (roda 24 h): com as sessões em «ativo», o horário e a rede da pessoa que a criou não a cortam.
		ctx = authctx.ComoChave(ctx)
		canal := acesso.CanalMCP
		if slices.Contains(escopos, "automacao") {
			canal = "automacao"
		}
		u, err := s.acessoAtual(ctx, tx, *criador, p.LojaID, canal)
		if e, ok := apperr.As(err); ok && (e.Code == "contexto_negado" || e.Code == "ip_negado" || e.Code == "email-nao-confirmado") {
			// A chave já foi conferida: devolve o motivo específico da recusa.
			return err
		}
		if apperr.EhInfra(err) {
			return err // falha do banco não é chave inválida (ROB-02)
		}
		if err != nil || u.tenantID != p.TenantID {
			return apperr.Unauthorized("Chave de API inválida.")
		}
		p.Nome, p.Tipo, p.Canal = "Chave de API: "+nome, "chave_api", "mcp"
		aplicarEscopo(&p, u, escopos)
		p.Automacao = slices.Contains(escopos, "automacao")
		// LojasDe = criador da chave: Principal.DonoID() e as regras de venda do funcionário dependem disso (SEG-20)
		p.LojasDe, p.TodasLojas = *criador, authctx.Principal{Perms: u.perms}.Can("*")
		p.PoliticaVersao, p.AcessoVersao, p.AcessoModos, p.AcessoRedeRLS = u.politicaVersao, u.acessoVersao, u.acessoModos, u.acessoRede
		p.Campos = u.campos
		p.PerfilIA = u.perfilIA
		p = acesso.Anexar(p)
		_, err = tx.Exec(ctx, `UPDATE api_keys SET last_used_at = now() WHERE id = $1`, p.APIKeyID)
		return err
	})
	if e, ok := apperr.As(err); ok && e.Code == "ip_negado" && p.APIKeyID != uuid.Nil {
		s.anotarIPNegado(ctx, p, nome, motivo)
	}
	return p, s.indisponivelSeInfra(ctx, "iam.verificar_chave", err)
}

// anotarIPNegado grava chave.ip_negado (PERM-30b) numa transação própria (a da verificação foi desfeita pela recusa), no máximo uma vez por
// chave e rede por hora: quem tem a chave vazada não enche a trilha. Fica só a rede mascarada, nunca o segredo nem o IP inteiro. A contagem é
// em memória (a produção roda uma instância só). Falhar aqui não muda a resposta: a recusa já vale.
func (s *Service) anotarIPNegado(ctx context.Context, p authctx.Principal, nome, motivo string) {
	rede := rede.MascararIP(authctx.IP(ctx))
	chave := p.APIKeyID.String() + "|" + rede
	if _, ok := s.ipNegado.Permitir(chave); !ok {
		return
	}
	p.Nome, p.Tipo = "Chave de API: "+nome, "chave_api"
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		return audit.LogSysDados(authctx.WithIP(ctx, ""), tx, p, "chave", p.APIKeyID, "ip_negado", map[string]any{"rede": rede, "motivo": motivo})
	})
	if err != nil {
		s.ipNegado.Zerar(chave)
		slog.WarnContext(ctx, "iam: não gravei a recusa de IP da chave", "erro", err.Error())
	}
}

// indisponivelSeInfra troca a falha de infraestrutura (banco fora, conexão cortada) por apperr.Indisponivel (503 com
// Retry-After), com log e alerta. Erro de domínio (401, 403...) passa como está; contexto cancelado também, porque o
// cliente desistiu e o httpapi já trata isso. Sem isso o agente MCP recebia «chave inválida» e apagava a chave (ROB-02).
func (s *Service) indisponivelSeInfra(ctx context.Context, operacao string, err error) error {
	return httpapi.IndisponivelSeInfra(ctx, operacao, err, httpapi.RetryIndisponivel)
}

// config.grupos não entra no escopo de leitura. A única operação delegada é a simulação, sem alterar grupos.
func aplicarEscopo(p *authctx.Principal, u usuarioSessao, escopos []string) {
	criador := authctx.Principal{Perms: u.perms, PermsNega: u.permsNega}
	p.Perms = permissoesDoEscopoDe(criador, escopos)
	p.PermsNega = u.permsNega // as negações do criador valem para a chave e o OAuth (ex.: «.imprimir», que não é chave de escopo)
	p.ContextoNega = u.contextoNega
	p.PodeSimularAcesso = slices.Contains(escopos, "mcp:read") && criador.Can(acaoAdministrarGrupo)
}

// limiteIPNegado é a janela da auditoria chave.ip_negado; o teto de chaves evita que muitas redes cresçam a memória sem fim.
func limiteIPNegado() *limite.Limitador {
	l := limite.NovoLimitador(1, time.Hour)
	l.Teto = 20_000
	return l
}
