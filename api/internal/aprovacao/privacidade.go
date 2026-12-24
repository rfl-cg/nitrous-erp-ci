package aprovacao

// lgpd-59: a impressão da aprovação inclui documento e nome de quem recebe (app_partes_documento). Anonimizar o cadastro muda os dois sem
// que o documento tenha mudado: o que valia continua valendo, com a impressão refeita na mesma transação.

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// sqlPartesDaPessoa é a impressão de cada parte que leva o documento e o nome da pessoa, como app_partes_documento as monta: fornecedor,
// cliente da devolução de adiantamento (a mesma forma) e favorecido da conta (que leva também o funcionário).
const sqlPartesDaPessoa = `SELECT x.chave, md5(x.v::text) FROM pessoas p
	CROSS JOIN LATERAL (SELECT coalesce(nullif(p.razao_social, ''), p.nome) AS nome) n
	CROSS JOIN LATERAL (
		SELECT 'fornecedor' AS chave, NULL::uuid AS f, jsonb_build_array(p.id, p.documento, n.nome) AS v
		UNION ALL SELECT 'cliente', NULL, jsonb_build_array(p.id, p.documento, n.nome)
		UNION ALL SELECT 'favorecido', g.f, jsonb_build_array(p.id, g.f, p.documento, n.nome)
			FROM (SELECT NULL::uuid AS f UNION SELECT funcionario_id FROM lancamentos WHERE pessoa_id = p.id) g
	) x
	WHERE p.id = $1 ORDER BY x.chave, x.f`

type parteDaPessoa struct{ Chave, Impressao string }

func partesDaPessoa(ctx context.Context, tx pgx.Tx, pessoa uuid.UUID) ([]parteDaPessoa, error) {
	rows, err := tx.Query(ctx, sqlPartesDaPessoa, pessoa)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[parteDaPessoa])
}

type base struct {
	Tipo string
	Alvo uuid.UUID
	Hash []byte
}

// PreservarNaAnonimizacao guarda, antes de o cadastro mudar, as impressões que levam a pessoa. A função devolvida, chamada depois, as
// refaz nos pedidos e nas alterações guardadas.
func PreservarNaAnonimizacao(ctx context.Context, tx pgx.Tx, pessoa uuid.UUID) (func() error, error) {
	antes, err := partesDaPessoa(ctx, tx, pessoa)
	if err != nil {
		return nil, err
	}
	// alteração ainda não salva: vale enquanto o documento for o de antes (hash_base), que agora muda junto com o cadastro
	rows, err := tx.Query(ctx, `SELECT tipo, alvo_id, hash_base FROM (SELECT tipo, alvo_id, hash_base FROM aprovacoes WHERE hash_base IS NOT NULL
			UNION SELECT tipo, alvo_id, hash_base FROM aprovacao_propostas) x
		WHERE app_pessoa_documento(tipo, alvo_id) = $1 AND app_hash_confere(hash_base, tipo, alvo_id)`, pessoa)
	if err != nil {
		return nil, err
	}
	bases, err := pgx.CollectRows(rows, pgx.RowToStructByPos[base])
	if err != nil {
		return nil, err
	}
	return func() error {
		depois, err := partesDaPessoa(ctx, tx, pessoa)
		if err != nil {
			return err
		}
		for i, a := range antes {
			if i >= len(depois) || depois[i].Impressao == a.Impressao {
				continue
			}
			for _, t := range []struct{ tabela, hash string }{{"aprovacoes", "hash_alvo"}, {"aprovacao_propostas", "hash"}} {
				// x:ok sql: tabela e coluna são os dois literais acima; os valores vão em $1 a $3
				if _, err := tx.Exec(ctx, `UPDATE `+t.tabela+` SET partes = jsonb_set(partes, ARRAY[$1], to_jsonb($3::text)),
						`+t.hash+` = CASE WHEN `+t.hash+` = '\x0357'::bytea || sha256(convert_to(partes::text, 'UTF8'))
							THEN '\x0357'::bytea || sha256(convert_to(jsonb_set(partes, ARRAY[$1], to_jsonb($3::text))::text, 'UTF8')) ELSE `+t.hash+` END
					WHERE partes->>$1 = $2`, a.Chave, a.Impressao, depois[i].Impressao); err != nil {
					return err
				}
			}
		}
		for _, b := range bases {
			for _, tabela := range []string{"aprovacoes", "aprovacao_propostas"} {
				// x:ok sql: a tabela é um dos dois literais acima; os valores vão em $1 a $3
				if _, err := tx.Exec(ctx, `UPDATE `+tabela+` SET hash_base = app_hash_documento(tipo, alvo_id) WHERE tipo = $1 AND alvo_id = $2 AND hash_base = $3`,
					b.Tipo, b.Alvo, b.Hash); err != nil {
					return err
				}
			}
		}
		return nil
	}, nil
}
