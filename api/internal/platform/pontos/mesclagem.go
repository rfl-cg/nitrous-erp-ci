package pontos

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// FID-03: os pontos acompanham o cadastro que fica na mesclagem. O livro continua só de inclusão: nada é movido nem apagado. O cadastro
// absorvido recebe linhas que zeram o saldo e o que fica recebe os lotes (com a mesma validade) e a eventual dívida.

// MotivoMesclagem é o motivo das linhas de transferência entre cadastros mesclados.
const MotivoMesclagem = "mesclagem"

// SQLConsumo é a condição (sobre a linha do livro de alias a) do que consome os lotes mais antigos primeiro: resgate, expiração à parte,
// e o estorno sem lote (dívida transferida na mesclagem e estorno de venda que mudou de cadastro).
func SQLConsumo(a string) string {
	return "(" + a + ".tipo = 'resgate' OR (" + a + ".tipo = 'estorno' AND " + a + ".ganho_id IS NULL))"
}

// Atual devolve o cadastro que ficou com os pontos do cliente: segue as mesclagens que transferiram pontos (as anteriores à FID-03 não
// transferiram e não são seguidas: os estornos delas continuam caindo no extrato do absorvido). Chame depois de travar o cliente.
func Atual(ctx context.Context, tx pgx.Tx, cliente uuid.UUID) (uuid.UUID, error) {
	id := cliente
	for range 20 { // corrente de mesclagens (A em B, B em C); o limite só protege contra um ciclo impossível
		var destino uuid.UUID
		err := tx.QueryRow(ctx, `SELECT m.destino_id FROM cadastro_mesclagens m WHERE m.origem_id = $1
			AND EXISTS (SELECT 1 FROM fidelidade_movimentos f WHERE f.cliente_id = m.origem_id AND f.motivo = $2)`, id, MotivoMesclagem).Scan(&destino)
		if err == pgx.ErrNoRows {
			return id, nil
		}
		if err != nil {
			return id, err
		}
		id = destino
	}
	return id, nil
}

// travarAtual trava o cliente e, se os pontos dele já foram para outro cadastro, trava também esse e o devolve.
func travarAtual(ctx context.Context, tx pgx.Tx, cliente uuid.UUID) (uuid.UUID, error) {
	if err := Travar(ctx, tx, cliente); err != nil {
		return cliente, err
	}
	atual, err := Atual(ctx, tx, cliente)
	if err != nil || atual == cliente {
		return cliente, err
	}
	return atual, Travar(ctx, tx, atual)
}

type lote struct {
	id, loja uuid.UUID
	expira   *time.Time
	resta    int
}

// Transferir leva o saldo e os lotes do cadastro absorvido para o que fica, na transação da mesclagem. Sem nenhuma linha no livro do
// absorvido, não faz nada. Devolve o saldo transferido (pode ser negativo: a dívida também acompanha o cliente).
func Transferir(ctx context.Context, tx pgx.Tx, origem, destino uuid.UUID, codOrigem, codDestino int64, ator string) (int, error) {
	if err := Livro.TravarVarios(ctx, tx, []uuid.UUID{origem, destino}); err != nil {
		return 0, err
	}
	var loja uuid.UUID
	err := tx.QueryRow(ctx, `SELECT loja_id FROM fidelidade_movimentos WHERE cliente_id = $1 ORDER BY created_at DESC, id DESC LIMIT 1`, origem).Scan(&loja)
	if err == pgx.ErrNoRows {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	saldo, err := Saldo(ctx, tx, origem)
	if err != nil {
		return 0, err
	}
	var consumido int
	if err := tx.QueryRow(ctx, `SELECT coalesce(-sum(r.pontos), 0)::int FROM fidelidade_movimentos r WHERE r.cliente_id = $1
		AND (`+SQLConsumo("r")+` OR r.tipo = 'expiracao')`, origem).Scan(&consumido); err != nil {
		return 0, err
	}
	rows, err := tx.Query(ctx, `SELECT m.id, m.loja_id, m.expira_em,
			greatest(m.pontos + coalesce((SELECT sum(e.pontos) FROM fidelidade_movimentos e WHERE e.ganho_id = m.id), 0), 0)::int
		FROM fidelidade_movimentos m WHERE m.cliente_id = $1 AND m.tipo = 'ganho' ORDER BY m.expira_em NULLS LAST, m.created_at, m.id`, origem)
	if err != nil {
		return 0, err
	}
	lotes, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (l lote, err error) {
		return l, r.Scan(&l.id, &l.loja, &l.expira, &l.resta)
	})
	if err != nil {
		return 0, err
	}
	sai := Lancamento{ClienteID: origem, Motivo: MotivoMesclagem, Observacao: codigoObs("Pontos levados para o cadastro", codDestino), Ator: ator}
	entra := Lancamento{ClienteID: destino, Motivo: MotivoMesclagem, Observacao: codigoObs("Pontos vindos do cadastro", codOrigem), Ator: ator}
	movido := 0
	for _, l := range lotes {
		usa := min(consumido, l.resta) // primeiro a entrar, primeiro a sair
		consumido -= usa
		resta := l.resta - usa
		if resta <= 0 {
			continue
		}
		s, e := sai, entra
		s.LojaID, s.Tipo, s.Pontos, s.GanhoID = l.loja, "estorno", -resta, &l.id
		e.LojaID, e.Tipo, e.Pontos, e.ExpiraEm = l.loja, "ganho", resta, l.expira
		if _, err := Lancar(ctx, tx, s); err != nil {
			return 0, err
		}
		if _, err := Lancar(ctx, tx, e); err != nil {
			return 0, err
		}
		movido += resta
	}
	// o que o saldo não explica pelos lotes (dívida de estorno de pontos já gastos) também muda de cadastro
	sai.LojaID, entra.LojaID = loja, loja
	switch dif := saldo - movido; {
	case dif < 0:
		sai.Tipo, sai.Pontos = "ganho", -dif
		entra.Tipo, entra.Pontos = "estorno", dif
	case dif > 0:
		sai.Tipo, sai.Pontos = "estorno", -dif
		entra.Tipo, entra.Pontos = "ganho", dif
	default:
		// sem diferença: uma linha de zero marca que os pontos deste cadastro agora são do outro (Atual segue a marca) e que o que
		// fica também tem livro, para a marca continuar numa mesclagem seguinte
		sai.Tipo, entra.Tipo = "estorno", "estorno"
	}
	if _, err := Lancar(ctx, tx, sai); err != nil {
		return 0, err
	}
	if _, err := Lancar(ctx, tx, entra); err != nil {
		return 0, err
	}
	return saldo, nil
}

func codigoObs(texto string, cod int64) string { return fmt.Sprintf("%s #%d na mesclagem", texto, cod) }
