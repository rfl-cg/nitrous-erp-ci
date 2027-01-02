package notificacoes

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/perms"
)

// Menções (@) das anotações de venda, orçamento e conta: uma regra só decide quem aparece para ser citado e quem é avisado, que é
// quem consegue abrir o registro (permissão, loja e escopo do registro, os mesmos da tela). Vendas e Financeiro chamam
// AvisarMencoesTx na transação que grava a anotação.

// Mencao é a chave do aviso de quem foi citado.
const Mencao = "mencao"

// Entidades das anotações (a coluna anotacoes.entidade).
const (
	EntidadePedido     = "pedido"
	EntidadeLancamento = "lancamento"
)

// permMencao é a permissão do aviso e da rota: ver ao menos um dos registros anotáveis. A do registro em si é conferida depois.
const permMencao = "vendas.vendas.ver|vendas.orcamentos.ver|financeiro.pagar.ver|financeiro.receber.ver"

// PessoaMencionavel é quem pode ser citado numa anotação do registro.
type PessoaMencionavel struct {
	ID   uuid.UUID `json:"id"`
	Nome string    `json:"nome"`
}

// registroMencao é o que a regra precisa saber do registro anotado.
type registroMencao struct {
	id           uuid.UUID
	loja         uuid.UUID
	perm         string
	dominio      acesso.Dominio // vazio: o registro não tem escopo por dono (conta a pagar)
	rotulo, nome string         // «Documento» (do 404) e «Venda nº 12» (do aviso)
	link         string
}

func lerRegistroMencao(ctx context.Context, tx pgx.Tx, entidade string, id uuid.UUID) (registroMencao, error) {
	r := registroMencao{id: id}
	switch entidade {
	case EntidadePedido:
		var etapa string
		var numero int64
		err := tx.QueryRow(ctx, `SELECT etapa, loja_id, coalesce(CASE WHEN etapa = 'venda' THEN numero_venda ELSE numero_orcamento END, 0)
			FROM pedidos WHERE id = $1 AND deleted_at IS NULL`, id).Scan(&etapa, &r.loja, &numero)
		if errors.Is(err, pgx.ErrNoRows) {
			return r, apperr.NotFound("Documento")
		}
		if err != nil {
			return r, err
		}
		r.rotulo, r.perm, r.dominio = "Documento", "vendas.orcamentos.ver", acesso.DominioDaEtapa(etapa)
		r.nome, r.link = fmt.Sprintf("Orçamento nº %d", numero), "/orcamentos/"+id.String()
		if etapa == "venda" {
			r.perm = "vendas.vendas.ver"
			r.nome, r.link = fmt.Sprintf("Venda nº %d", numero), "/vendas/"+id.String()
		}
	case EntidadeLancamento:
		var tipo, descricao string
		err := tx.QueryRow(ctx, `SELECT tipo, loja_id, descricao FROM lancamentos WHERE id = $1 AND deleted_at IS NULL`, id).Scan(&tipo, &r.loja, &descricao)
		if errors.Is(err, pgx.ErrNoRows) {
			return r, apperr.NotFound("Lançamento")
		}
		if err != nil {
			return r, err
		}
		r.rotulo, r.perm = "Lançamento", "financeiro."+tipo+".ver"
		r.nome, r.link = fmt.Sprintf("Conta a %s «%s»", tipo, descricao), "/financeiro/contas-a-"+tipo+"/"+id.String()
		r.dominio = acesso.DominioDoLancamento(tipo)
	default:
		return r, apperr.Invalid(map[string]string{"entidade": "Use «pedido» ou «lancamento»."})
	}
	return r, nil
}

// abre confere a loja e o escopo do registro para o principal do contexto (a permissão é conferida antes).
func (r registroMencao) abre(ctx context.Context, tx pgx.Tx) error {
	if err := perms.RequireLoja(ctx, tx, r.loja); err != nil {
		return err
	}
	if r.dominio == "" {
		return nil
	}
	return acesso.ExigirRegistro(ctx, tx, r.dominio, acesso.OpVer, r.id, r.rotulo)
}

// quemAbre devolve, dos usuários pedidos e na mesma ordem, os que conseguem abrir o registro: ativos, com a permissão, na loja e no
// escopo dele. Cadastro e lojas saem numa consulta cada, para qualquer número de pessoas; o escopo, quando a empresa o liga, é
// conferido pessoa a pessoa.
func (r registroMencao) quemAbre(ctx context.Context, tx pgx.Tx, uids []uuid.UUID) ([]PessoaMencionavel, error) {
	ps, err := acesso.PrincipaisDasPessoas(ctx, tx, authctx.Atual(ctx).TenantID, uids)
	if err != nil {
		return nil, err
	}
	ps = slices.DeleteFunc(ps, func(p authctx.Principal) bool { return !acesso.TemPerm(p, r.perm) })
	if ps, err = perms.ComAcessoALoja(ctx, tx, r.loja, ps); err != nil {
		return nil, err
	}
	out := []PessoaMencionavel{}
	for _, p := range ps {
		if r.dominio != "" {
			if err := acesso.ExigirRegistro(authctx.With(ctx, p), tx, r.dominio, acesso.OpVer, r.id, r.rotulo); err != nil {
				if e, ok := apperr.As(err); ok && (e.Kind == apperr.KindForbidden || e.Kind == apperr.KindNotFound) {
					continue
				}
				return nil, err
			}
		}
		out = append(out, PessoaMencionavel{ID: p.UserID, Nome: p.Nome})
	}
	return out, nil
}

// PessoasMencionaveis lista quem pode ser citado nas anotações do registro (menos quem pede).
func (s *Service) PessoasMencionaveis(ctx context.Context, entidade string, id uuid.UUID) ([]PessoaMencionavel, error) {
	out := []PessoaMencionavel{}
	if err := perms.Require(ctx, permMencao); err != nil {
		return out, err
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		r, err := lerRegistroMencao(ctx, tx, entidade, id)
		if err != nil {
			return err
		}
		if err := perms.Require(ctx, r.perm); err != nil {
			return err
		}
		if err := r.abre(ctx, tx); err != nil {
			return err
		}
		eu := authctx.Atual(ctx)
		// sem teto de nomes: um corte deixaria gente de fora sem avisar; quem não tem a permissão já sai na primeira consulta
		ids, err := acesso.CandidatosComPermissao(ctx, tx, eu.TenantID, r.perm)
		if err != nil {
			return err
		}
		out, err = r.quemAbre(ctx, tx, slices.DeleteFunc(ids, func(u uuid.UUID) bool { return u == eu.Beneficiado() }))
		return err
	})
	return out, err
}

// AvisarMencoesTx grava, na transação da anotação, o aviso de cada citado que consegue abrir o registro. Citado sem acesso (ou id que
// não é de um usuário da empresa) não recebe nada e não é erro: a anotação é gravada como antes. A anotação é o fato (EventoID).
func AvisarMencoesTx(ctx context.Context, tx pgx.Tx, entidade string, registro, anotacao uuid.UUID, texto string, citados []uuid.UUID) error {
	if len(citados) == 0 {
		return nil
	}
	r, err := lerRegistroMencao(ctx, tx, entidade, registro)
	if err != nil {
		return err
	}
	autor := authctx.Atual(ctx)
	titulo := "Você foi citado numa anotação"
	if nome := strings.TrimSpace(autor.Nome); nome != "" {
		titulo = nome + " citou você"
	}
	vistos := map[uuid.UUID]bool{autor.Beneficiado(): true}
	var novos []uuid.UUID
	for _, u := range citados {
		if !vistos[u] {
			vistos[u] = true
			novos = append(novos, u)
		}
	}
	abrem, err := r.quemAbre(ctx, tx, novos)
	if err != nil {
		return err
	}
	for _, p := range abrem {
		// SemPermissao: a permissão exata do registro já foi conferida acima, com as camadas da pessoa.
		if _, err := GravarAvisoTx(ctx, tx, NovoAviso{UserID: p.ID, EventoID: anotacao, Tipo: Mencao, Titulo: titulo,
			Texto: r.nome + ": " + texto, Link: r.link, LojaID: &r.loja, SemPermissao: true}); err != nil {
			return err
		}
	}
	return nil
}
