package pontos

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// FID-03: os pontos acompanham o cadastro que fica na mesclagem, sem que nenhum ponto ganhe ou perca validade. O livro continua só de
// inclusão: nada é movido nem apagado. Nos dois cadastros, o que cada um já tinha consumido é baixado nos lotes de onde saiu de fato
// (primeiro a vencer, primeiro a sair) e deixa de consumir; os lotes do absorvido são copiados para o que fica, com a mesma validade
// (ganho_id da cópia aponta o original); a dívida dos dois passa a pesar só nos ganhos seguintes.

const (
	// MotivoMesclagem: cópia de lote, baixa do usado no lote e o acerto sem lote.
	MotivoMesclagem = "mesclagem"
	// MotivoDivida: a dívida trazida por mesclagem (e a marca de que os pontos do cadastro foram acertados, mesmo com zero).
	MotivoDivida = "mesclagem_divida"
)

// Atual devolve o cadastro que ficou com os pontos do cliente: segue as mesclagens que transferiram pontos (as anteriores à FID-03 não
// transferiram e não são seguidas: os estornos delas continuam caindo no extrato do absorvido). Chame depois de travar o cliente.
func Atual(ctx context.Context, tx pgx.Tx, cliente uuid.UUID) (uuid.UUID, error) {
	id := cliente
	for range 20 { // corrente de mesclagens (A em B, B em C); o limite só protege contra um ciclo impossível
		var destino uuid.UUID
		err := tx.QueryRow(ctx, `SELECT m.destino_id FROM cadastro_mesclagens m WHERE m.origem_id = $1
			AND EXISTS (SELECT 1 FROM fidelidade_movimentos f WHERE f.cliente_id = m.origem_id AND f.motivo = $2)`, id, MotivoDivida).Scan(&destino)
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

// copiaDoLote segue as cópias de um lote pelas mesclagens e devolve a que está no cadastro dono; nil se não há (o lote não tinha mais
// nada quando o cadastro foi mesclado).
func copiaDoLote(ctx context.Context, tx pgx.Tx, lote, dono uuid.UUID) (*uuid.UUID, error) {
	id := lote
	for range 20 {
		var copia, cliente uuid.UUID
		err := tx.QueryRow(ctx, `SELECT id, cliente_id FROM fidelidade_movimentos WHERE ganho_id = $1 AND tipo = 'ganho' AND motivo = $2`, id, MotivoMesclagem).Scan(&copia, &cliente)
		if err == pgx.ErrNoRows {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		if cliente == dono {
			return &copia, nil
		}
		id = copia
	}
	return nil, nil
}

type lote struct {
	id, loja uuid.UUID
	expira   *time.Time
	resta    int // o que o lote ainda tinha
	usado    int // quanto disso já tinha sido consumido
	novo     bool
}

// conta é o retrato dos pontos de um cadastro antes da mesclagem.
type conta struct {
	lotes     []lote // na ordem de consumo
	saldo     int
	consumido int // o que o acerto precisa anular: consumo mais o negativo dos lotes acertados
	divida    int // dívida trazida de mesclagem anterior
}

func lerConta(ctx context.Context, tx pgx.Tx, cliente uuid.UUID) (c conta, err error) {
	if c.saldo, err = Saldo(ctx, tx, cliente); err != nil {
		return c, err
	}
	var excesso int
	err = tx.QueryRow(ctx, `SELECT `+SQLConsumido("$1::uuid")+`::int, `+SQLDivida("$1::uuid")+`::int,
		(SELECT coalesce(sum(greatest(-l.rest, 0)) FILTER (WHERE l.acerto), 0)::int FROM (`+SQLLotes("$1::uuid")+`) l)`, cliente).Scan(&c.consumido, &c.divida, &excesso)
	if err != nil {
		return c, err
	}
	c.consumido += excesso
	rows, err := tx.Query(ctx, `SELECT l.id, l.loja_id, l.expira_em, greatest(l.rest, 0), l.novo FROM (`+SQLLotes("$1::uuid")+`) l
		ORDER BY l.expira_em NULLS LAST, l.created_at, l.id`, cliente)
	if err != nil {
		return c, err
	}
	c.lotes, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (l lote, err error) {
		return l, r.Scan(&l.id, &l.loja, &l.expira, &l.resta, &l.novo)
	})
	if err != nil {
		return c, err
	}
	// a dívida antiga sai dos lotes novos; o consumo, de todos, sempre do que vence primeiro
	gastar := func(quanto int, soNovos bool) {
		for i := range c.lotes {
			l := &c.lotes[i]
			if soNovos && !l.novo {
				continue
			}
			u := min(max(quanto, 0), l.resta-l.usado)
			l.usado += u
			quanto -= u
		}
	}
	gastar(c.divida, true)
	gastar(c.consumido, false)
	return c, nil
}

// lancarSinal lança pontos com sinal (ganho se positivo, estorno senão), sem lote nem validade.
func lancarSinal(ctx context.Context, tx pgx.Tx, l Lancamento, pontos int) error {
	l.Tipo, l.Pontos = "estorno", pontos
	if pontos > 0 {
		l.Tipo = "ganho"
	}
	_, err := Lancar(ctx, tx, l)
	return err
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
	o, err := lerConta(ctx, tx, origem)
	if err != nil {
		return 0, err
	}
	d, err := lerConta(ctx, tx, destino)
	if err != nil {
		return 0, err
	}
	sai := Lancamento{LojaID: loja, ClienteID: origem, Observacao: fmt.Sprintf("Pontos levados para o cadastro #%d na mesclagem", codDestino), Ator: ator}
	entra := Lancamento{LojaID: loja, ClienteID: destino, Observacao: fmt.Sprintf("Pontos vindos do cadastro #%d na mesclagem", codOrigem), Ator: ator}
	baixar := func(base Lancamento, l lote, quanto int) error {
		base.LojaID, base.Tipo, base.Motivo, base.Pontos, base.GanhoID = l.loja, "estorno", MotivoMesclagem, -quanto, &l.id
		_, err := Lancar(ctx, tx, base)
		return err
	}
	// acertar anula o consumo que foi baixado nos lotes
	acertar := func(base Lancamento, quanto int) error {
		if quanto == 0 {
			return nil
		}
		base.Motivo = MotivoMesclagem
		return lancarSinal(ctx, tx, base, quanto)
	}

	// quem fica: baixa o já usado nos próprios lotes, para não consumir os que chegam
	usadoD := 0
	for _, l := range d.lotes {
		if l.usado > 0 {
			if err := baixar(entra, l, l.usado); err != nil {
				return 0, err
			}
			usadoD += l.usado
		}
	}
	if err := acertar(entra, d.consumido); err != nil {
		return 0, err
	}
	// o absorvido: zera os lotes (e o consumo) e copia o que restava
	movido, somaO := 0, 0
	for _, l := range o.lotes {
		if l.resta == 0 {
			continue
		}
		if err := baixar(sai, l, l.resta); err != nil {
			return 0, err
		}
		somaO += l.resta
		if m := l.resta - l.usado; m > 0 {
			c := entra
			c.LojaID, c.Tipo, c.Motivo, c.Pontos, c.ExpiraEm, c.GanhoID = l.loja, "ganho", MotivoMesclagem, m, l.expira, &l.id
			if _, err := Lancar(ctx, tx, c); err != nil {
				return 0, err
			}
			movido += m
		}
	}
	if err := acertar(sai, o.consumido); err != nil {
		return 0, err
	}
	// a diferença entre o saldo e os lotes é a dívida. A linha do absorvido zera o saldo dele; a de quem fica, gravada por último (depois
	// das cópias, que assim ficam fora do alcance da dívida), leva o saldo à soma dos dois. As duas entram mesmo com zero: são a marca de
	// que os pontos foram acertados (Atual).
	sai.Motivo, entra.Motivo = MotivoDivida, MotivoDivida
	if err := lancarSinal(ctx, tx, sai, -(o.saldo - somaO + o.consumido)); err != nil {
		return 0, err
	}
	if err := lancarSinal(ctx, tx, entra, o.saldo+usadoD-d.consumido-movido); err != nil {
		return 0, err
	}
	return o.saldo, nil
}
