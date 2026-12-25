package perms

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
)

// todasAsLojas é a regra única de quem não tem restrição de loja: a de `Lojas` (o principal do contexto) e a de `ComAcessoALoja`.
func todasAsLojas(p authctx.Principal) bool {
	return p.TodasLojas || acesso.TemPerm(p, "*") || (p.Canal == "link" && p.LojasDe == uuid.Nil)
}

// Lojas devolve as lojas que o principal do contexto pode ler e alterar (as do cadastro do usuário em user_lojas;
// para a chave de API, as do criador). todas=true quando não há restrição: quem tem "*". Vale para API e MCP.
// Principal sem usuário por trás (ex.: link público) só alcança a própria loja.
func Lojas(ctx context.Context, tx pgx.Tx) (ids []uuid.UUID, todas bool, err error) {
	p, err := Principal(ctx)
	if err != nil {
		return nil, false, err
	}
	// Visitante de link público (cliente ou fornecedor): o token já limita o documento; não há usuário nem lojas.
	if p.Tipo == "contador" && !p.TodasLojas {
		// Contador: só as lojas do vínculo (a conta dele não tem user_lojas). Sem nenhuma, nada.
		return append([]uuid.UUID{}, p.LojasPermitidas...), false, nil
	}
	if todasAsLojas(p) {
		return nil, true, nil
	}
	if p.LojasDe == uuid.Nil {
		if p.LojaID != uuid.Nil {
			return []uuid.UUID{p.LojaID}, false, nil
		}
		return nil, false, nil
	}
	rows, err := tx.Query(ctx, `SELECT loja_id FROM user_lojas WHERE user_id = $1`, p.LojasDe)
	if err != nil {
		return nil, false, err
	}
	ids, err = pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	return ids, false, err
}

// RequireLoja recusa (403) uma loja a que o principal não tem acesso.
func RequireLoja(ctx context.Context, tx pgx.Tx, loja uuid.UUID) error {
	ids, todas, err := Lojas(ctx, tx)
	if err != nil {
		return err
	}
	if !todas && !slices.Contains(ids, loja) {
		return apperr.SemAcessoLoja()
	}
	return nil
}

// ComAcessoALoja devolve, dos principais de pessoas (acesso.PrincipaisDasPessoas), os que passariam no RequireLoja da loja, com uma
// consulta só. Quem não tem restrição é o mesmo de `Lojas` (`todasAsLojas`); os demais, as lojas do cadastro.
func ComAcessoALoja(ctx context.Context, tx pgx.Tx, loja uuid.UUID, ps []authctx.Principal) ([]authctx.Principal, error) {
	ids := make([]uuid.UUID, len(ps))
	for i, p := range ps {
		ids[i] = p.LojasDe
	}
	rows, err := tx.Query(ctx, `SELECT user_id FROM user_lojas WHERE loja_id = $1 AND user_id = ANY($2)`, loja, ids)
	if err != nil {
		return nil, err
	}
	daLoja := map[uuid.UUID]bool{}
	var id uuid.UUID
	if _, err := pgx.ForEachRow(rows, []any{&id}, func() error { daLoja[id] = true; return nil }); err != nil {
		return nil, err
	}
	return slices.DeleteFunc(ps, func(p authctx.Principal) bool {
		return !todasAsLojas(p) && !daLoja[p.LojasDe]
	}), nil
}

// RequireLojaOpcional é o RequireLoja de registro cuja loja é opcional: sem loja, o registro é da empresa toda e passa.
func RequireLojaOpcional(ctx context.Context, tx pgx.Tx, loja *uuid.UUID) error {
	if loja == nil {
		return nil
	}
	return RequireLoja(ctx, tx, *loja)
}

// TodasNaLista diz se cada uma de `lojas` está entre as permitidas (lista vazia: registro da empresa toda, vale).
func TodasNaLista(permitidas []uuid.UUID, todas bool, lojas []uuid.UUID) bool {
	return todas || !slices.ContainsFunc(lojas, func(l uuid.UUID) bool { return !slices.Contains(permitidas, l) })
}

// RequireLojas é o RequireLoja de registro que vale numa lista de lojas: alterar exige acesso a todas elas; lista vazia
// é a empresa toda e passa.
func RequireLojas(ctx context.Context, tx pgx.Tx, lojas []uuid.UUID) error {
	ids, todas, err := Lojas(ctx, tx)
	if err != nil {
		return err
	}
	if !TodasNaLista(ids, todas, lojas) {
		return apperr.SemAcessoLoja()
	}
	return nil
}

// LojaAlvo devolve a loja informada (conferido o acesso) ou, se vier vazia, a loja ativa do principal.
func LojaAlvo(ctx context.Context, tx pgx.Tx, informada uuid.UUID) (uuid.UUID, error) {
	if informada == uuid.Nil {
		p := authctx.Atual(ctx)
		return p.LojaID, nil
	}
	return informada, RequireLoja(ctx, tx, informada)
}

// ParseLojaFiltro lê o `loja_id` da consulta: vazio vale uuid.Nil ("sem filtro": a loja ativa); um id válido volta como
// está; qualquer outra coisa é 422 em `loja_id`. Um texto que não é id nunca pode virar "a loja ativa" em silêncio
// (quem digita errado veria os dados de outra loja com status 200). Não confere acesso: use LojaAlvo/RequireLoja.
func ParseLojaFiltro(s string) (uuid.UUID, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return uuid.Nil, nil
	}
	id, err := uuid.Parse(s)
	if err != nil {
		return uuid.Nil, apperr.Invalid(map[string]string{"loja_id": "Informe o id da loja."})
	}
	return id, nil
}

// LojaDoFiltro resolve o `loja_id` de um filtro de lista: um id informado (conferido o acesso) ou, se vier vazio, a loja
// ativa. Texto que não é um id é 422 (ParseLojaFiltro). O texto "todas" não passa aqui: FiltroLojas o trata antes.
func LojaDoFiltro(ctx context.Context, tx pgx.Tx, s string) (uuid.UUID, error) {
	id, err := ParseLojaFiltro(s)
	if err != nil {
		return uuid.Nil, err
	}
	return LojaAlvo(ctx, tx, id)
}

// FaltaAlgumaLoja diz se o principal fica sem acesso a alguma loja da empresa. Serve ao que é da empresa toda (os webhooks e
// o que sai deles): «restrito» também vale para quem não tem «*» mas foi liberado em todas as lojas, e aí não falta nenhuma.
func FaltaAlgumaLoja(ctx context.Context, tx pgx.Tx) (bool, error) {
	ids, restrito, err := Restrito(ctx, tx)
	if err != nil || !restrito {
		return false, err
	}
	var falta bool
	err = tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM lojas WHERE NOT (id = ANY($1)))`, ids).Scan(&falta)
	return falta, err
}

// Restrito devolve as lojas permitidas quando o principal é limitado a algumas (nil, false = sem restrição).
// Serve para as listas que mostram "todas as lojas": acrescente `loja_id = ANY($n)` quando restrito.
func Restrito(ctx context.Context, tx pgx.Tx) ([]uuid.UUID, bool, error) {
	ids, todas, err := Lojas(ctx, tx)
	if err != nil || todas {
		return nil, false, err
	}
	if ids == nil {
		ids = []uuid.UUID{}
	}
	return ids, true, nil
}

// FiltroLojas resolve o `loja_id` das listas que aceitam "todas": um id (conferido o acesso), vazio (a loja ativa)
// ou "todas". Devolve as lojas a filtrar; filtrar=false só quando "todas" e o usuário não tem restrição.
func FiltroLojas(ctx context.Context, tx pgx.Tx, s string) (ids []uuid.UUID, filtrar bool, err error) {
	if s == "todas" {
		return Restrito(ctx, tx)
	}
	loja, err := LojaDoFiltro(ctx, tx, s)
	if err != nil {
		return nil, false, err
	}
	return []uuid.UUID{loja}, true, nil
}

// LojasAtivasDoUsuario são as lojas ativas do cadastro da pessoa, na ordem em que o login as escolhe: a primeira é a padrão.
func LojasAtivasDoUsuario(ctx context.Context, tx pgx.Tx, uid uuid.UUID) ([]uuid.UUID, error) {
	rows, err := tx.Query(ctx, `SELECT l.id FROM user_lojas ul JOIN lojas l ON l.id = ul.loja_id WHERE ul.user_id = $1 AND l.ativo ORDER BY l.nome, l.id`, uid)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}

// LojaPadrao é o que «Loja atual» quer dizer para o principal do contexto quando não há sessão (trabalho em segundo plano), no
// formato do filtro `loja_id`: a loja do login; sem loja ativa no cadastro, quem tem acesso a tudo fica com a única loja ativa da
// empresa ou com "todas". Sem loja nenhuma, ok=false: nunca vira uma loja vazia, que deixaria a consulta sem linhas em silêncio.
func LojaPadrao(ctx context.Context, tx pgx.Tx) (filtro string, ok bool, err error) {
	p, err := Principal(ctx)
	if err != nil {
		return "", false, err
	}
	doCadastro, err := LojasAtivasDoUsuario(ctx, tx, p.LojasDe)
	if err != nil {
		return "", false, err
	}
	if len(doCadastro) > 0 {
		return doCadastro[0].String(), true, nil
	}
	if !todasAsLojas(p) {
		return "", false, nil
	}
	rows, err := tx.Query(ctx, `SELECT id FROM lojas WHERE ativo ORDER BY nome LIMIT 2`)
	if err != nil {
		return "", false, err
	}
	ativas, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	switch {
	case err != nil || len(ativas) == 0:
		return "", false, err
	case len(ativas) == 1:
		return ativas[0].String(), true, nil
	}
	return "todas", true, nil
}

// LojaEmUso diz se a loja é desta empresa, está ativa e o principal a alcança. O nome vem sempre que a loja é da empresa, para a
// mensagem de quem perdeu o acesso dizer qual era.
func LojaEmUso(ctx context.Context, tx pgx.Tx, id uuid.UUID) (nome string, ok bool, err error) {
	var ativo bool
	if err := tx.QueryRow(ctx, `SELECT nome, ativo FROM lojas WHERE id = $1`, id).Scan(&nome, &ativo); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", false, nil
		}
		return "", false, err
	}
	ids, todas, err := Lojas(ctx, tx)
	if err != nil {
		return nome, false, err
	}
	return nome, ativo && (todas || slices.Contains(ids, id)), nil
}
