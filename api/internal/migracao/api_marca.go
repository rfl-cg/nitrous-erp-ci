package migracao

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Rodar de novo não passa por cima do que foi mexido no Nitrous (gestaoclick-63). Cada escrita da migração guarda em
// migracao_gc_ids.marca o instante em que o registro ficou; se ele mudou depois (na tela, no preço, por outra importação) ou foi
// excluído, a próxima execução o deixa como está e avisa, a menos que a pessoa marque «sobrescrever».

// editaveis são os recursos cujo registro a pessoa altera no Nitrous e a migração atualizaria.
var editaveis = map[string]bool{"clientes": true, "fornecedores": true, "transportadoras": true, "produtos": true, "servicos": true}

const msgEditado = "Alterado ou excluído no Nitrous depois da última migração: mantido sem alteração. Para substituí-lo pela versão do GestãoClick, marque «Sobrescrever registros alterados no Nitrous» e execute novamente."

// sqlEstado é quando a pessoa ou o item mudou pela última vez (no item: ele, as variações e os preços) e se foi excluído.
const sqlEstado = `SELECT coalesce(p.updated_at, greatest(i.updated_at,
		(SELECT max(f.updated_at) FROM itens f WHERE f.pai_id = i.id),
		(SELECT max(v.updated_at) FROM item_precos v JOIN itens c ON c.id = v.item_id WHERE c.id = i.id OR c.pai_id = i.id))) AS em,
	coalesce(p.deleted_at, i.deleted_at) IS NOT NULL AS excluido
	FROM (SELECT $1::uuid AS id) x LEFT JOIN pessoas p ON p.id = x.id LEFT JOIN itens i ON i.id = x.id`

// editado diz se o registro já migrado foi alterado ou excluído no Nitrous depois da última escrita da migração.
func (r *rodada) editado(ctx context.Context, tx pgx.Tx, id uuid.UUID) (bool, error) {
	var marca *time.Time
	if err := tx.QueryRow(ctx, `SELECT max(marca) FROM migracao_gc_ids WHERE nitrous_id = $1`, id).Scan(&marca); err != nil || marca == nil {
		return false, err
	}
	var em *time.Time
	var excluido bool
	if err := tx.QueryRow(ctx, sqlEstado, id).Scan(&em, &excluido); err != nil {
		return false, err
	}
	return excluido || em == nil || em.After(*marca), nil
}

// preservar diz se o registro editado fica como está nesta execução.
func (r *rodada) preservar(ctx context.Context, tx pgx.Tx, id uuid.UUID) (bool, error) {
	if r.opcoes.SobrescreverEditados {
		return false, nil
	}
	return r.editado(ctx, tx, id)
}

// marcar guarda o estado em que a migração deixou o registro.
func (r *rodada) marcar(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
	_, err := tx.Exec(ctx, `UPDATE migracao_gc_ids SET marca = (SELECT e.em FROM (`+sqlEstado+`) e) WHERE nitrous_id = $1`, id)
	return err
}
