package iam

import (
	"context"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
	"nitrous/api/internal/seguranca"
)

// Acesso por pessoa (PERM-22, docs/modulos/permissoes-v2.md §5.2, §5.4 e §24): grupos adicionais com vigência, ajustes individuais
// tri-estado (herda, liga, desliga) e a visão efetiva com a origem de cada ação. Valem para a pessoa só nos módulos em modo «ativo»
// (acesso_config.modo); a tela mostra o modo e o que mudaria. Tudo exige config.grupos e passa pelas mesmas regras de poder dos grupos:
// ninguém dá o que não tem (PodeConceder), ninguém mexe no próprio acesso (invariante 4) e a empresa nunca fica sem quem administre
// os grupos (invariante 5, 409 politica_tranca_empresa).

const (
	codigoAcessoProprio  = "acesso_proprio"
	codigoTrancaEmpresa  = "politica_tranca_empresa"
	msgAcessoProprio     = "Você não pode alterar o seu próprio acesso. Peça a outra pessoa que administra os grupos."
	msgTrancaEmpresa     = "Essa mudança deixaria a empresa sem ninguém que administre os grupos de acesso. Mantenha pelo menos uma pessoa ativa com essa permissão."
	acaoAdministrarGrupo = "config.grupos"
)

// AcessoPessoaResumo é uma linha da lista de pessoas da aba «Pessoas».
type AcessoPessoaResumo struct {
	ID               uuid.UUID `json:"id"`
	Nome             string    `json:"nome"`
	Email            string    `json:"email"`
	Ativo            bool      `json:"ativo"`
	GrupoID          uuid.UUID `json:"grupo_id" doc:"Grupo principal"`
	Grupo            string    `json:"grupo"`
	GruposAdicionais int       `json:"grupos_adicionais"`
	Ajustes          int       `json:"ajustes"`
}

// AcessoGrupoAdicional é um grupo adicional da pessoa, com a vigência opcional.
type AcessoGrupoAdicional struct {
	GrupoID     uuid.UUID  `json:"grupo_id"`
	Nome        string     `json:"nome"`
	Tipo        string     `json:"tipo" enum:"papel,complemento,restricao"`
	ValidoDe    *time.Time `json:"valido_de"`
	ValidoAte   *time.Time `json:"valido_ate"`
	Motivo      *string    `json:"motivo"`
	ConcedidoEm time.Time  `json:"concedido_em"`
}

// AcessoGrupoAdicionalInput é um grupo adicional pedido para a pessoa.
type AcessoGrupoAdicionalInput struct {
	GrupoID   uuid.UUID  `json:"grupo_id"`
	ValidoDe  *time.Time `json:"valido_de,omitempty" required:"false"`
	ValidoAte *time.Time `json:"valido_ate,omitempty" required:"false"`
	Motivo    string     `json:"motivo,omitempty" required:"false" maxLength:"300"`
}

// AcessoGruposInput troca todos os grupos adicionais da pessoa pela lista (vazia = nenhum).
type AcessoGruposInput struct {
	Grupos []AcessoGrupoAdicionalInput `json:"grupos" maxItems:"500"`
}

// AcessoAjuste é um ajuste individual: liga ou desliga uma ação. «Herda» é a ação não estar na lista.
type AcessoAjuste struct {
	Acao   string `json:"acao" minLength:"3" maxLength:"120" doc:"Chave do catálogo, ex.: vendas.vendas.excluir (curinga não vale)"`
	Efeito string `json:"efeito" enum:"liga,desliga"`
	Motivo string `json:"motivo" minLength:"3" maxLength:"300" doc:"Obrigatório: aparece na visão efetiva e no histórico"`
}

// AcessoAjusteSalvo é o ajuste gravado, com quem o fez.
type AcessoAjusteSalvo struct {
	AcessoAjuste
	Por      string    `json:"por"`
	CriadoEm time.Time `json:"criado_em"`
}

// AcessoAjustesInput troca todos os ajustes individuais da pessoa pela lista (vazia = tudo herda).
type AcessoAjustesInput struct {
	Ajustes []AcessoAjuste `json:"ajustes" maxItems:"1000"`
}

// AcessoPessoa é o acesso de uma pessoa: o grupo principal, os adicionais e os ajustes.
type AcessoPessoa struct {
	ID      uuid.UUID              `json:"id"`
	Nome    string                 `json:"nome"`
	Email   string                 `json:"email"`
	Ativo   bool                   `json:"ativo"`
	Proprio bool                   `json:"proprio" doc:"É a própria pessoa que consulta: ninguém altera o próprio acesso"`
	GrupoID uuid.UUID              `json:"grupo_id"`
	Grupo   string                 `json:"grupo"`
	Modos   map[string]string      `json:"modos" doc:"Modo do motor por módulo na empresa (só os que não são compat)"`
	Grupos  []AcessoGrupoAdicional `json:"grupos"`
	Ajustes []AcessoAjusteSalvo    `json:"ajustes"`
}

// AcessoEfetivo é a visão efetiva de uma pessoa: cada ação com o que valia, o que as camadas dão e de onde vem.
type AcessoEfetivo struct {
	Modos  map[string]string           `json:"modos"`
	Linhas []acesso.AcessoLinhaEfetiva `json:"linhas"`
}

func (s *Service) exigirAdministrarAcesso(ctx context.Context) error {
	return perms.Require(ctx, acaoAdministrarGrupo)
}

// colunasPessoas são as ordenações aceitas em `sort`; sem `sort`, ativas primeiro e por nome.
var colunasPessoas = map[string]string{"nome": "u.nome", "email": "u.email", "grupo": "g.nome"}

// ListarAcessoPessoas lista as pessoas da empresa com o resumo do acesso (aba «Pessoas») e devolve o total que casa com a busca.
// Sem PerPage vem a lista inteira: os seletores de pessoa (limites, campos, simulador, emergência) precisam de todo mundo.
func (s *Service) ListarAcessoPessoas(ctx context.Context, p httpapi.ListParams) ([]AcessoPessoaResumo, int, error) {
	if err := s.exigirAdministrarAcesso(ctx); err != nil {
		return nil, 0, err
	}
	const de = ` FROM users u JOIN grupos_acesso g ON g.id = u.grupo_id
		WHERE ($1 = '' OR position(lower($1) in lower(u.nome || ' ' || u.email || ' ' || g.nome)) > 0)`
	q := strings.TrimSpace(p.Q)
	direcao := " ASC"
	if p.Order == "desc" {
		direcao = " DESC"
	}
	ordem := "u.ativo DESC, u.nome" + direcao
	if c, ok := colunasPessoas[p.Sort]; ok {
		ordem = c + direcao
	}
	limite, desloc := any(nil), 0 // LIMIT NULL = sem limite
	if p.PerPage > 0 {
		limite, desloc = p.PerPage, (max(p.Page, 1)-1)*p.PerPage
	}
	var out []AcessoPessoaResumo
	var total int
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, "SELECT count(*)::int"+de, q).Scan(&total); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT u.id, u.nome, u.email, u.ativo, g.id, g.nome,
			(SELECT count(*) FROM usuario_grupos ug WHERE ug.usuario_id = u.id)::int,
			(SELECT count(*) FROM usuario_ajustes a WHERE a.usuario_id = u.id)::int`+de+`
			ORDER BY `+ordem+`, u.id LIMIT $2 OFFSET $3`, q, limite, desloc)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, pgx.RowToStructByPos[AcessoPessoaResumo])
		return err
	})
	return out, total, err
}

// ObterAcessoPessoa devolve os grupos adicionais e os ajustes da pessoa.
func (s *Service) ObterAcessoPessoa(ctx context.Context, id uuid.UUID) (AcessoPessoa, error) {
	if err := s.exigirAdministrarAcesso(ctx); err != nil {
		return AcessoPessoa{}, err
	}
	var out AcessoPessoa
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		out, err = lerAcessoPessoa(ctx, tx, id)
		return err
	})
	return out, err
}

func lerAcessoPessoa(ctx context.Context, tx pgx.Tx, id uuid.UUID) (AcessoPessoa, error) {
	p := authctx.Atual(ctx)
	out := AcessoPessoa{ID: id, Proprio: id == p.UserID, Modos: map[string]string{}, Grupos: []AcessoGrupoAdicional{}, Ajustes: []AcessoAjusteSalvo{}}
	for k, v := range p.AcessoModos {
		if acesso.Modo(v) != acesso.ModoCompat {
			out.Modos[k] = v
		}
	}
	if err := tx.QueryRow(ctx, `SELECT u.nome, u.email, u.ativo, g.id, g.nome
		FROM users u JOIN grupos_acesso g ON g.id = u.grupo_id WHERE u.id = $1`, id).Scan(&out.Nome, &out.Email, &out.Ativo, &out.GrupoID, &out.Grupo); err != nil {
		if err == pgx.ErrNoRows {
			return out, apperr.NotFound("Pessoa")
		}
		return out, err
	}
	rows, err := tx.Query(ctx, `SELECT g.id, g.nome, g.tipo, ug.valido_de, ug.valido_ate, ug.motivo, ug.criado_em
		FROM usuario_grupos ug JOIN grupos_acesso g ON g.id = ug.grupo_id WHERE ug.usuario_id = $1 ORDER BY g.nome, g.id`, id)
	if err != nil {
		return out, err
	}
	if out.Grupos, err = pgx.CollectRows(rows, pgx.RowToStructByPos[AcessoGrupoAdicional]); err != nil {
		return out, err
	}
	rows, err = tx.Query(ctx, `SELECT a.acao, a.efeito, a.motivo, coalesce(u.nome, ''), a.criado_em
		FROM usuario_ajustes a LEFT JOIN users u ON u.id = a.por_id WHERE a.usuario_id = $1 ORDER BY a.acao`, id)
	if err != nil {
		return out, err
	}
	out.Ajustes, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (AcessoAjusteSalvo, error) {
		var a AcessoAjusteSalvo
		err := r.Scan(&a.Acao, &a.Efeito, &a.Motivo, &a.Por, &a.CriadoEm)
		return a, err
	})
	return out, err
}

// EfetivoPessoa calcula a visão efetiva da pessoa: o que valia só com o grupo principal, o que as camadas dão e a origem de cada ação.
func (s *Service) EfetivoPessoa(ctx context.Context, id uuid.UUID) (AcessoEfetivo, error) {
	if err := s.exigirAdministrarAcesso(ctx); err != nil {
		return AcessoEfetivo{}, err
	}
	out := AcessoEfetivo{Modos: authctx.Atual(ctx).AcessoModos}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var existe bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM users WHERE id = $1)`, id).Scan(&existe); err != nil {
			return err
		}
		if !existe {
			return apperr.NotFound("Pessoa")
		}
		cam, _, err := acesso.LerCamadas(ctx, tx, id, s.Now())
		if err != nil {
			return err
		}
		out.Linhas = acesso.CompilarCamadas(cam).Visao(out.Modos)
		return nil
	})
	return out, err
}

// guardaAcessoPessoa reúne as recusas comuns de mexer no acesso de alguém: sem config.grupos, o próprio acesso (invariante 4 do §5.6) e
// quem tem permissão que quem pede não tem (mesma regra de desativar ou trocar o grupo de uma pessoa).
func guardaAcessoPessoa(ctx context.Context, tx pgx.Tx, alvo uuid.UUID) error {
	if err := perms.Require(ctx, acaoAdministrarGrupo); err != nil {
		return err
	}
	if alvo == authctx.Atual(ctx).UserID {
		return apperr.ForbiddenCode(codigoAcessoProprio, msgAcessoProprio)
	}
	return ExigirPoderSobreUsuario(ctx, tx, alvo)
}

// SalvarGruposPessoa troca os grupos adicionais da pessoa. Regras de poder:
//   - acrescentar um grupo exige poder conceder as permissões dele (grupo de restrição só nega: não exige nada);
//   - tirar um grupo que negava algo (restrição ou negações) é afrouxar: exige ter as ações que ele negava;
//   - o grupo principal não vira adicional e a pessoa nunca fica sem administrador (409 politica_tranca_empresa).
func (s *Service) SalvarGruposPessoa(ctx context.Context, id uuid.UUID, in AcessoGruposInput) (AcessoPessoa, error) {
	var out AcessoPessoa
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := guardaAcessoPessoa(ctx, tx, id); err != nil {
			return err
		}
		if f := (apperr.Fields{}); !texto.CabeLista(f, "grupos", len(in.Grupos), texto.MaxOpcoes, "A lista de grupos") {
			return f.Err()
		}
		var principal uuid.UUID
		if err := tx.QueryRow(ctx, `SELECT grupo_id FROM users WHERE id = $1`, id).Scan(&principal); err != nil {
			if err == pgx.ErrNoRows {
				return apperr.NotFound("Pessoa")
			}
			return err
		}
		f := apperr.Fields{}
		ids := make([]uuid.UUID, 0, len(in.Grupos))
		for _, g := range in.Grupos {
			campo := "grupos"
			if g.GrupoID == principal {
				f[campo] = "O grupo principal da pessoa já vale: escolha só grupos adicionais."
			}
			if slices.Contains(ids, g.GrupoID) {
				f[campo] = "Cada grupo entra uma vez só."
			}
			if g.ValidoDe != nil && g.ValidoAte != nil && !g.ValidoDe.Before(*g.ValidoAte) {
				f[campo] = "A vigência termina antes de começar."
			}
			ids = append(ids, g.GrupoID)
		}
		if len(f) > 0 {
			return f.Err()
		}
		if err := db.ConferirIds(ctx, tx, f, "grupos", db.GruposAcesso, "Algum grupo escolhido não existe.", ids...); err != nil {
			return err
		}
		if len(f) > 0 {
			return f.Err()
		}
		novos, err := dadosGrupos(ctx, tx, ids)
		if err != nil {
			return err
		}
		atuais, err := gruposAdicionaisDe(ctx, tx, id)
		if err != nil {
			return err
		}
		for _, g := range in.Grupos {
			d := novos[g.GrupoID]
			if d.Tipo == string(acesso.TipoRestricao) {
				continue // só nega: restringir é sempre permitido a quem administra os grupos
			}
			if !slices.ContainsFunc(atuais, func(a dadosGrupo) bool { return a.ID == g.GrupoID }) && !perms.PodeConceder(ctx, d.Permissoes) {
				return apperr.Forbidden(msgSemPoder)
			}
		}
		for _, a := range atuais { // tirar o que negava é afrouxar
			if !slices.ContainsFunc(in.Grupos, func(g AcessoGrupoAdicionalInput) bool { return g.GrupoID == a.ID }) && len(a.Negadas) > 0 && !perms.PodeConceder(ctx, a.Negadas) {
				return apperr.Forbidden(msgSemPoder)
			}
		}
		p := authctx.Atual(ctx)
		if _, err := tx.Exec(ctx, `DELETE FROM usuario_grupos WHERE usuario_id = $1`, id); err != nil {
			return err
		}
		for _, g := range in.Grupos {
			if _, err := tx.Exec(ctx, `INSERT INTO usuario_grupos (tenant_id, usuario_id, grupo_id, valido_de, valido_ate, concedido_por, motivo)
				VALUES (app_tenant(), $1, $2, $3, $4, $5, NULLIF(btrim($6), ''))`, id, g.GrupoID, g.ValidoDe, g.ValidoAte, p.UserID, g.Motivo); err != nil {
				return err
			}
		}
		if err := s.exigirEmpresaDestrancada(ctx, tx); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "usuario_acesso", id, "grupos_alterados", map[string]any{"grupos": nomesGrupos(novos, ids)}); err != nil {
			return err
		}
		if err := alertarAcessoPessoa(ctx, tx, id, "grupos adicionais"); err != nil {
			return err
		}
		out, err = lerAcessoPessoa(ctx, tx, id)
		return err
	})
	return out, err
}

// SalvarAjustesPessoa troca os ajustes individuais da pessoa. Ligar uma ação exige tê-la (ninguém liga o que não tem); desligar é
// restringir e é sempre permitido a quem administra; tirar um «desliga» afrouxa e exige ter a ação. Ligar não desfaz a negação de um grupo
// de restrição nem o teto da empresa (§5.4): a visão efetiva mostra quando isso acontece.
func (s *Service) SalvarAjustesPessoa(ctx context.Context, id uuid.UUID, in AcessoAjustesInput) (AcessoPessoa, error) {
	var out AcessoPessoa
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := guardaAcessoPessoa(ctx, tx, id); err != nil {
			return err
		}
		var existe bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM users WHERE id = $1)`, id).Scan(&existe); err != nil {
			return err
		}
		if !existe {
			return apperr.NotFound("Pessoa")
		}
		f := apperr.Fields{}
		if !texto.CabeLista(f, "ajustes", len(in.Ajustes), texto.MaxPermissoes, "A lista de ajustes") {
			return f.Err()
		}
		vistas := map[string]bool{}
		for i := range in.Ajustes {
			a := &in.Ajustes[i]
			a.Acao = strings.TrimSpace(a.Acao)
			a.Motivo = strings.TrimSpace(a.Motivo)
			switch {
			case a.Acao == "*" || strings.HasSuffix(a.Acao, "*"):
				f["ajustes"] = "Ajuste vale para uma ação do catálogo, não para curinga."
			case a.Efeito != acesso.AjusteLiga && a.Efeito != acesso.AjusteDesliga:
				f["ajustes"] = "O efeito é «liga» ou «desliga»; «herda» é tirar o ajuste da lista."
			case utf8.RuneCountInString(a.Motivo) < 3 || utf8.RuneCountInString(a.Motivo) > 300:
				f["ajustes"] = "Informe o motivo de cada ajuste."
			case vistas[a.Acao]:
				f["ajustes"] = "Cada ação tem um ajuste só."
			default:
				if _, ok := acesso.Info(acesso.Acao(a.Acao)); !ok {
					f["ajustes"] = "Ação desconhecida: " + a.Acao + "."
				}
			}
			vistas[a.Acao] = true
		}
		if len(f) > 0 {
			return f.Err()
		}
		antes, err := ajustesDe(ctx, tx, id)
		if err != nil {
			return err
		}
		for _, a := range in.Ajustes {
			ant, tinha := antes[a.Acao]
			if a.Efeito == acesso.AjusteLiga && (!tinha || ant != acesso.AjusteLiga) && !perms.PodeConceder(ctx, []string{a.Acao}) {
				return apperr.Forbidden(msgSemPoder)
			}
		}
		for acao, efeito := range antes {
			if efeito != acesso.AjusteDesliga {
				continue
			}
			if !slices.ContainsFunc(in.Ajustes, func(a AcessoAjuste) bool { return a.Acao == acao && a.Efeito == acesso.AjusteDesliga }) && !perms.PodeConceder(ctx, []string{acao}) {
				return apperr.Forbidden(msgSemPoder)
			}
		}
		p := authctx.Atual(ctx)
		if _, err := tx.Exec(ctx, `DELETE FROM usuario_ajustes WHERE usuario_id = $1`, id); err != nil {
			return err
		}
		for _, a := range in.Ajustes {
			if _, err := tx.Exec(ctx, `INSERT INTO usuario_ajustes (tenant_id, usuario_id, acao, efeito, motivo, por_id) VALUES (app_tenant(), $1, $2, $3, btrim($4), $5)`,
				id, a.Acao, a.Efeito, a.Motivo, p.UserID); err != nil {
				return err
			}
		}
		if err := s.exigirEmpresaDestrancada(ctx, tx); err != nil {
			return err
		}
		var antigas, atuais []string
		for acao, efeito := range antes {
			if efeito == acesso.AjusteLiga {
				antigas = append(antigas, acao)
			}
		}
		slices.Sort(antigas)
		for _, a := range in.Ajustes {
			if a.Efeito == acesso.AjusteLiga {
				atuais = append(atuais, a.Acao)
			}
		}
		concedidas, retiradas := diffPerms(antigas, atuais)
		if err := audit.Log(ctx, tx, "usuario_acesso", id, "ajustes_alterados", map[string]any{"ajustes": len(in.Ajustes), "concedidas": append([]string{}, concedidas...), "retiradas": append([]string{}, retiradas...)}); err != nil {
			return err
		}
		if err := alertarAcessoPessoa(ctx, tx, id, "ajustes individuais"); err != nil {
			return err
		}
		out, err = lerAcessoPessoa(ctx, tx, id)
		return err
	})
	return out, err
}

type dadosGrupo struct {
	Contexto   acesso.ContextoGrupo
	ID         uuid.UUID
	Nome, Tipo string
	Permissoes []string
	Negadas    []string
}

func dadosGrupos(ctx context.Context, tx pgx.Tx, ids []uuid.UUID) (map[uuid.UUID]dadosGrupo, error) {
	out := map[uuid.UUID]dadosGrupo{}
	if len(ids) == 0 {
		return out, nil
	}
	// x:ok confere: os ids já passaram por db.ConferirIds; a RLS da empresa vale também aqui
	rows, err := tx.Query(ctx, `SELECT contexto,id, nome, tipo, permissoes, negadas FROM grupos_acesso WHERE id = ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	l, err := pgx.CollectRows(rows, pgx.RowToStructByPos[dadosGrupo])
	for _, g := range l {
		out[g.ID] = g
	}
	return out, err
}

func gruposAdicionaisDe(ctx context.Context, tx pgx.Tx, usuario uuid.UUID) ([]dadosGrupo, error) {
	rows, err := tx.Query(ctx, `SELECT g.contexto,g.id, g.nome, g.tipo, g.permissoes, g.negadas FROM usuario_grupos ug JOIN grupos_acesso g ON g.id = ug.grupo_id WHERE ug.usuario_id = $1`, usuario)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[dadosGrupo])
}

func ajustesDe(ctx context.Context, tx pgx.Tx, usuario uuid.UUID) (map[string]string, error) {
	rows, err := tx.Query(ctx, `SELECT acao, efeito FROM usuario_ajustes WHERE usuario_id = $1`, usuario)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var a, e string
		if err := rows.Scan(&a, &e); err != nil {
			return nil, err
		}
		out[a] = e
	}
	return out, rows.Err()
}

func nomesGrupos(m map[uuid.UUID]dadosGrupo, ids []uuid.UUID) []string {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		out = append(out, m[id].Nome)
	}
	return out
}

// alertarAcessoPessoa (S-09) avisa quem administra que o acesso de uma pessoa mudou. Só o nome da pessoa e o tipo da mudança entram.
func alertarAcessoPessoa(ctx context.Context, tx pgx.Tx, id uuid.UUID, o string) error {
	nome, _, err := db.NomeDe(ctx, tx, "users", id)
	if err != nil {
		return err
	}
	_, err = seguranca.Registrar(ctx, tx, seguranca.Alerta{Tipo: seguranca.PermissaoAlterada, Chave: "pessoa:" + id.String() + ":" + o, UserID: id,
		Titulo: "Acesso de " + nome + " alterado", Texto: "Os " + o + " de " + nome + " foram alterados.", Detalhe: map[string]any{"pessoa": nome, "mudanca": o}, IP: authctx.IP(ctx)})
	return err
}

// exigirEmpresaDestrancada é o anti-trancamento (invariante 5 do §5.6): depois da mudança, ao menos uma pessoa ativa precisa continuar com
// config.grupos pela regra que vale hoje (a das camadas novas no módulo «config» em modo ativo, a do grupo principal nos demais), sem
// negação sobre ele. Vale dentro da transação da mudança: o erro desfaz tudo.
func (s *Service) exigirEmpresaDestrancada(ctx context.Context, tx pgx.Tx) error {
	modos := authctx.Atual(ctx).AcessoModos
	rows, err := tx.Query(ctx, `SELECT u.id FROM users u
		WHERE u.ativo AND NOT EXISTS (SELECT 1 FROM funcionarios f WHERE f.user_id = u.id AND f.deleted_at IS NULL AND NOT f.ativo)
		AND EXISTS (SELECT 1 FROM grupos_acesso g WHERE (g.id = u.grupo_id OR g.id IN (SELECT ug.grupo_id FROM usuario_grupos ug WHERE ug.usuario_id = u.id))
			AND g.permissoes && ARRAY['*', 'config.*', 'config.grupos']::text[])
		ORDER BY u.created_at, u.id`)
	if err != nil {
		return err
	}
	candidatos, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return err
	}
	for _, c := range candidatos {
		cam, _, err := acesso.LerCamadas(ctx, tx, c, s.Now())
		if err != nil {
			return err
		}
		if acesso.CompilarCamadas(cam).EmVigor(acaoAdministrarGrupo, modos) {
			return nil
		}
	}
	return apperr.ConflictCode(codigoTrancaEmpresa, msgTrancaEmpresa)
}
