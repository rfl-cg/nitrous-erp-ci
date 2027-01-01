package iam

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"nitrous/api/internal/planos"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/edicao"
	"nitrous/api/internal/platform/perms"
)

// LojaGestao acrescenta somente dados públicos do endereço; segredos fiscais nunca saem daqui.
type LojaGestao struct {
	AtualizadoEm time.Time `json:"atualizado_em"`
	Loja
	CEP         string `json:"cep"`
	Logradouro  string `json:"logradouro"`
	Numero      string `json:"numero"`
	Complemento string `json:"complemento"`
	Bairro      string `json:"bairro"`
	Cidade      string `json:"cidade"`
	UF          string `json:"uf"`
}

func (s *Service) LojasGestao(ctx context.Context) ([]LojaGestao, error) {
	if err := perms.Require(ctx, "config.lojas"); err != nil {
		return nil, err
	}
	out := []LojaGestao{}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		ids, restrito, err := perms.Restrito(ctx, tx)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT l.id,l.nome,coalesce(l.cnpj,''),l.ativo,l.updated_at,coalesce(f.cep,''),coalesce(f.logradouro,''),coalesce(f.numero,''),coalesce(f.complemento,''),coalesce(f.bairro,''),coalesce(f.cidade,''),coalesce(f.uf,''),`+sqlOrdemDaLoja+` FROM lojas l LEFT JOIN fiscal_lojas f ON f.loja_id=l.id WHERE (NOT $1 OR l.id=ANY($2::uuid[])) ORDER BY l.nome`, restrito, ids)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var l LojaGestao
			if err := rows.Scan(&l.ID, &l.Nome, &l.CNPJ, &l.Ativo, &l.AtualizadoEm, &l.CEP, &l.Logradouro, &l.Numero, &l.Complemento, &l.Bairro, &l.Cidade, &l.UF, &l.Ordem); err != nil {
				return err
			}
			out = append(out, l)
		}
		return rows.Err()
	})
	return out, err
}

// LojaEdicao: CNPJ e Ativo ausentes mantêm o valor atual (CNPJ vazio apaga).
type LojaEdicao struct {
	edicao.Precondicao
	Nome  string  `json:"nome" minLength:"2" maxLength:"120" jsonschema:"nome da loja (de 2 a 120 caracteres)"`
	CNPJ  *string `json:"cnpj,omitempty" required:"false" jsonschema:"CNPJ da loja; omitido mantém o atual"`
	Ativo *bool   `json:"ativo,omitempty" required:"false" jsonschema:"false inativa a loja; omitido mantém o atual"`
}

// nomeDaLoja apara e confere o nome: a mesma regra na criação e na edição. Fica no service porque o pedido aprovado do MCP não passa
// pelas tags do HTTP, e só espaços passavam pelo minLength dos dois canais.
func nomeDaLoja(s string) (string, error) {
	nome := strings.TrimSpace(s)
	if n := len([]rune(nome)); n < 2 || n > 120 {
		return "", apperr.Invalid(map[string]string{"nome": "Informe um nome entre 2 e 120 caracteres."})
	}
	if apperr.TemControle(nome) {
		return "", apperr.Invalid(map[string]string{"nome": apperr.MsgControle})
	}
	return nome, nil
}

func (s *Service) AtualizarLoja(ctx context.Context, id uuid.UUID, in LojaEdicao) (Loja, error) {
	if err := perms.Require(ctx, "config.lojas"); err != nil {
		return Loja{}, err
	}
	nome, err := nomeDaLoja(in.Nome)
	if err != nil {
		return Loja{}, err
	}
	var cnpj string
	if in.CNPJ != nil {
		cnpj = br.DocCNPJ(*in.CNPJ)
		if cnpj != "" && !br.ValidCNPJ(*in.CNPJ) {
			return Loja{}, apperr.Invalid(map[string]string{"cnpj": "CNPJ inválido."})
		}
	}
	p := authctx.Atual(ctx)
	var l Loja
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		var versao time.Time
		// Serializa as inativações da empresa: duas requisições não podem remover as últimas lojas juntas.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended(app_tenant()::text, 902))`); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT id,nome,coalesce(cnpj,''),ativo,updated_at FROM lojas WHERE id=$1 FOR NO KEY UPDATE`, id).Scan(&l.ID, &l.Nome, &l.CNPJ, &l.Ativo, &versao); err == pgx.ErrNoRows {
			return apperr.NotFound("Loja não encontrada.")
		} else if err != nil {
			return err
		}
		if err := perms.RequireLoja(ctx, tx, id); err != nil {
			return err
		}
		if err := edicao.Conferir(in.Versao, versao); err != nil {
			return err
		}
		if in.CNPJ == nil {
			cnpj = l.CNPJ
		}
		if cnpj != l.CNPJ {
			var fiscal bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM fiscal_lojas WHERE loja_id=$1) OR EXISTS(SELECT 1 FROM fiscal_certificados WHERE loja_id=$1)`, id).Scan(&fiscal); err != nil {
				return err
			}
			if fiscal {
				return apperr.Conflict("Altere o CNPJ nas configurações fiscais da loja, conferindo o certificado digital.")
			}
		}
		ativo := l.Ativo
		if in.Ativo != nil {
			ativo = *in.Ativo
		}
		if l.Ativo && !ativo {
			if id == p.LojaID {
				return apperr.Conflict("Troque de loja antes de inativar esta loja.")
			}
			var n int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM lojas WHERE ativo`).Scan(&n); err != nil {
				return err
			}
			if n <= 1 {
				return apperr.Conflict("Não é possível inativar a última loja ativa.")
			}
			var semAcesso bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM users u JOIN user_lojas ul ON ul.user_id=u.id WHERE u.ativo AND ul.loja_id=$1 AND NOT EXISTS(SELECT 1 FROM user_lojas outras JOIN lojas l ON l.id=outras.loja_id WHERE outras.user_id=u.id AND l.ativo AND l.id<>$1))`, id).Scan(&semAcesso); err != nil {
				return err
			}
			if semAcesso {
				return apperr.Conflict("Há usuários com acesso somente a esta loja. Conceda acesso a outra loja ativa antes de inativar.")
			}
		}
		if ativo && !l.Ativo { // reativar uma loja também respeita o limite do plano (EMP-04)
			if err := planos.ChecarLimite(ctx, tx, planos.Lojas); err != nil {
				return err
			}
		}
		// o histórico leva os campos que mudaram e o antes e depois do nome e da situação; o CNPJ, só o nome do campo (REG-06A)
		mudancas := audit.Mudancas("loja", map[string]any{"nome": l.Nome, "ativo": l.Ativo}, map[string]any{"nome": nome, "ativo": ativo})
		acao, campos := "atualizada", []string{}
		for campo, mudou := range map[string]bool{"nome": l.Nome != nome, "cnpj": l.CNPJ != cnpj, "ativo": l.Ativo != ativo} {
			if mudou {
				campos = append(campos, campo)
			}
		}
		slices.Sort(campos)
		if l.Ativo != ativo {
			acao = map[bool]string{true: "reativada", false: "inativada"}[ativo]
		}
		l.Nome = nome
		l.CNPJ = cnpj
		l.Ativo = ativo
		if _, err := tx.Exec(ctx, `UPDATE lojas SET nome=$2,cnpj=NULLIF($3,''),ativo=$4 WHERE id=$1`, id, nome, cnpj, ativo); err != nil {
			return err
		}
		if len(campos) == 0 {
			return nil
		}
		return audit.Log(ctx, tx, "loja", id, acao, map[string]any{"campos": campos, "mudancas": mudancas})
	})
	return l, err
}

// ChecarLojaAtual recusa (409) a requisição de uma sessão cuja loja atual foi inativada depois de o token ser
// emitido (o token vale até 15 min): nada se grava numa loja inativa. A sessão se recupera trocando de loja.
func (s *Service) ChecarLojaAtual(ctx context.Context) error {
	p, ok := authctx.From(ctx)
	if !ok || p.LojaID == uuid.Nil || p.TenantID == uuid.Nil {
		return nil
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		var ativo bool
		err := tx.QueryRow(ctx, `SELECT ativo FROM lojas WHERE id=$1`, p.LojaID).Scan(&ativo)
		if err == pgx.ErrNoRows || (err == nil && !ativo) {
			return apperr.Conflict("Sua loja atual foi inativada; troque de loja.")
		}
		return err
	})
}
