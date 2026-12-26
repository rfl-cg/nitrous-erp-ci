package aprovacao

// lgpd-59: a impressão da aprovação inclui documento e nome de quem recebe (app_partes_documento). Anonimizar o cadastro muda os dois sem
// que o documento tenha mudado: o que valia continua valendo, com a impressão refeita na mesma transação.

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type parteDaPessoa struct{ Chave, Impressao string }

// partesDaPessoa são as impressões que levam o documento e o nome da pessoa (app_partes_da_pessoa).
func partesDaPessoa(ctx context.Context, tx pgx.Tx, pessoa uuid.UUID) ([]parteDaPessoa, error) {
	rows, err := tx.Query(ctx, `SELECT chave, impressao FROM app_partes_da_pessoa($1)`, pessoa)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[parteDaPessoa])
}

type base struct {
	Tipo   string
	Alvo   uuid.UUID
	Hash   []byte
	Partes map[string]string // o documento como estava quando a base foi conferida
}

// pedidosIntocados são os pedidos de aprovação de venda da pessoa cujo pedido ninguém mexeu desde que foram pedidos (ou desde a
// anonimização anterior). Os pedidos (de venda) ficam travados até o fim: uma edição no meio não pode herdar a aprovação.
func pedidosIntocados(ctx context.Context, tx pgx.Tx, pessoa uuid.UUID) ([]uuid.UUID, error) {
	const abertos = `a.tipo = 'venda' AND a.estado IN ('pendente', 'aprovada') AND a.consumida_em IS NULL`
	if _, err := tx.Exec(ctx, `SELECT 1 FROM pedidos p WHERE p.cliente_id = $1 AND EXISTS (SELECT 1 FROM aprovacoes a WHERE a.alvo_id = p.id AND `+abertos+`)
		ORDER BY p.id FOR UPDATE OF p`, pessoa); err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `SELECT a.id FROM aprovacoes a JOIN pedidos p ON p.id = a.alvo_id
		WHERE p.cliente_id = $1 AND `+abertos+` AND (p.updated_at <= a.solicitada_em OR p.updated_at = a.versao_preservada)`, pessoa)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}

// PreservarNaAnonimizacao guarda, antes de o cadastro mudar, as impressões que levam a pessoa e os pedidos de aprovação de venda ainda
// intocados. A função devolvida, chamada depois da última gravação nos documentos, refaz as impressões nos pedidos e nas alterações
// guardadas e marca a versão que a anonimização deixou (PERM-09, CobrirLimite).
func PreservarNaAnonimizacao(ctx context.Context, tx pgx.Tx, pessoa uuid.UUID) (func() error, error) {
	intocados, err := pedidosIntocados(ctx, tx, pessoa)
	if err != nil {
		return nil, err
	}
	antes, err := partesDaPessoa(ctx, tx, pessoa)
	if err != nil {
		return nil, err
	}
	// alteração ainda não salva: vale enquanto o documento for o de antes (hash_base), que agora muda junto com o cadastro. A conferência e
	// as partes saem da mesma leitura: a base nova é calculada delas, e não do documento de depois, que outra gravação pode ter mudado.
	rows, err := tx.Query(ctx, `SELECT tipo, alvo_id, hash_base, app_partes_documento(tipo, alvo_id)
		FROM (SELECT tipo, alvo_id, hash_base FROM aprovacoes WHERE hash_base IS NOT NULL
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
		if _, err := tx.Exec(ctx, `UPDATE aprovacoes a SET versao_preservada = p.updated_at FROM pedidos p
			WHERE p.id = a.alvo_id AND a.id = ANY($1)`, intocados); err != nil {
			return err
		}
		depois, err := partesDaPessoa(ctx, tx, pessoa)
		if err != nil {
			return err
		}
		novas := map[string]string{}
		for _, d := range depois {
			novas[d.Chave] = d.Impressao
		}
		for _, a := range antes {
			nova, ok := novas[a.Chave]
			if !ok || nova == a.Impressao {
				continue
			}
			for _, t := range []struct{ tabela, hash string }{{"aprovacoes", "hash_alvo"}, {"aprovacao_propostas", "hash"}} {
				// x:ok sql: tabela e coluna são os dois literais acima; os valores vão em $1 a $3
				if _, err := tx.Exec(ctx, `UPDATE `+t.tabela+` SET partes = jsonb_set(partes, ARRAY[$1], to_jsonb($3::text)),
						`+t.hash+` = CASE WHEN `+t.hash+` = '\x0357'::bytea || sha256(convert_to(partes::text, 'UTF8'))
							THEN '\x0357'::bytea || sha256(convert_to(jsonb_set(partes, ARRAY[$1], to_jsonb($3::text))::text, 'UTF8')) ELSE `+t.hash+` END
					WHERE partes->>$1 = $2`, a.Chave, a.Impressao, nova); err != nil {
					return err
				}
			}
			for _, b := range bases {
				if b.Partes[a.Chave] == a.Impressao {
					b.Partes[a.Chave] = nova
				}
			}
		}
		for _, b := range bases {
			for _, tabela := range []string{"aprovacoes", "aprovacao_propostas"} {
				// x:ok sql: a tabela é um dos dois literais acima; os valores vão em $1 a $4
				if _, err := tx.Exec(ctx, `UPDATE `+tabela+` SET hash_base = '\x0357'::bytea || sha256(convert_to($4::jsonb::text, 'UTF8'))
					WHERE tipo = $1 AND alvo_id = $2 AND hash_base = $3 AND octet_length(hash_base) = 34`, b.Tipo, b.Alvo, b.Hash, b.Partes); err != nil {
					return err
				}
			}
		}
		return nil
	}, nil
}
