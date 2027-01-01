package pontos

import (
	"bytes"
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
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

// travarAtual trava o cliente e, se os pontos dele já foram para outro cadastro, trava também esse e o devolve. Confere a corrente de
// novo depois de cada trava: uma mesclagem pode terminar enquanto se espera por ela.
func travarAtual(ctx context.Context, tx pgx.Tx, cliente uuid.UUID) (uuid.UUID, error) {
	travado := cliente
	if err := Travar(ctx, tx, travado); err != nil {
		return cliente, err
	}
	for range 5 {
		atual, err := Atual(ctx, tx, cliente)
		if err != nil || atual == travado {
			return travado, err
		}
		if err := Travar(ctx, tx, atual); err != nil {
			return cliente, err
		}
		travado = atual
	}
	return cliente, apperr.Conflict("O cadastro do cliente está sendo mesclado. Tente novamente em instantes.")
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
	// raiz é o ganho original (a própria linha ou, numa cópia, o de onde ela veio) e o cadastro que o ganhou
	raiz, origem uuid.UUID
}

// lerLotes devolve os lotes do cadastro na ordem de consumo: o que vence primeiro e, na mesma data, o ganho mais antigo.
func lerLotes(ctx context.Context, tx pgx.Tx, cliente uuid.UUID) ([]lote, error) {
	rows, err := tx.Query(ctx, `SELECT l.id, l.loja_id, l.expira_em, greatest(l.rest, 0), l.novo, r.id, r.cliente_id
		FROM (`+SQLLotes("$1::uuid")+`) l
		CROSS JOIN LATERAL (
			WITH RECURSIVE c AS (
				SELECT x.id, x.ganho_id, x.motivo, x.cliente_id FROM fidelidade_movimentos x WHERE x.id = l.id
				UNION ALL
				SELECT p.id, p.ganho_id, p.motivo, p.cliente_id FROM c JOIN fidelidade_movimentos p ON p.id = c.ganho_id WHERE c.motivo = 'mesclagem'
			)
			SELECT c.id, c.cliente_id FROM c WHERE c.motivo <> 'mesclagem'
		) r
		ORDER BY l.expira_em NULLS LAST, r.id`, cliente)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (l lote, err error) {
		return l, r.Scan(&l.id, &l.loja, &l.expira, &l.resta, &l.novo, &l.raiz, &l.origem)
	})
}

// gastar baixa `quanto` dos lotes aceitos, na ordem deles, e devolve o que não coube.
func gastar(lotes []lote, quanto int, aceita func(lote) bool) int {
	for i := range lotes {
		l := &lotes[i]
		if quanto <= 0 {
			break
		}
		if !aceita(*l) {
			continue
		}
		u := min(quanto, l.resta-l.usado)
		l.usado += u
		quanto -= u
	}
	return max(quanto, 0)
}

func soNovos(l lote) bool { return l.novo }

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
	if c.lotes, err = lerLotes(ctx, tx, cliente); err != nil {
		return c, err
	}
	// a dívida antiga sai dos lotes novos; o consumo, de todos, sempre do que vence primeiro
	gastar(c.lotes, c.divida, soNovos)
	gastar(c.lotes, c.consumido, func(lote) bool { return true })
	return c, nil
}

// baixarNoLote grava que `quanto` do lote já foi usado (a linha base leva cliente, observação e autor).
func baixarNoLote(ctx context.Context, tx pgx.Tx, base Lancamento, l lote, quanto int) error {
	base.LojaID, base.Tipo, base.Motivo, base.Pontos, base.GanhoID = l.loja, "estorno", MotivoMesclagem, -quanto, &l.id
	_, err := Lancar(ctx, tx, base)
	return err
}

// daOrigem diz quais lotes são do cadastro de origem: os que ele ganhou e os ganhos, depois de cada mesclagem, por quem ficou com os
// pontos dele. Os que o outro cadastro já tinha ficam de fora.
func daOrigem(ctx context.Context, tx pgx.Tx, origem uuid.UUID) (func(lote) bool, error) {
	depoisDe := map[uuid.UUID]uuid.UUID{origem: uuid.Nil}
	id := origem
	for range 20 {
		var destino, marca uuid.UUID
		err := tx.QueryRow(ctx, `SELECT m.destino_id, f.id FROM cadastro_mesclagens m JOIN fidelidade_movimentos f ON f.cliente_id = m.origem_id AND f.motivo = $2
			WHERE m.origem_id = $1 ORDER BY f.id DESC LIMIT 1`, id, MotivoDivida).Scan(&destino, &marca)
		if err == pgx.ErrNoRows {
			break
		}
		if err != nil {
			return nil, err
		}
		depoisDe[destino], id = marca, destino
	}
	return func(l lote) bool {
		marca, ok := depoisDe[l.origem]
		return ok && bytes.Compare(l.raiz[:], marca[:]) > 0
	}, nil
}

// redistribuir trata o estorno que passou do que sobrava no lote (os pontos já tinham sido baixados numa mesclagem): o que passou é
// baixado nos lotes do mesmo cadastro de origem, nunca nos que o outro já tinha; o que não couber vira dívida, paga pelos ganhos
// seguintes. O saldo não muda: o estorno em si já foi lançado.
func redistribuir(ctx context.Context, tx pgx.Tx, dono, origem uuid.UUID, passou int, base Lancamento) error {
	var divida int
	if err := tx.QueryRow(ctx, `SELECT `+SQLDivida("$1::uuid")+`::int`, dono).Scan(&divida); err != nil {
		return err
	}
	lotes, err := lerLotes(ctx, tx, dono)
	if err != nil {
		return err
	}
	aceita, err := daOrigem(ctx, tx, origem)
	if err != nil {
		return err
	}
	linha := Lancamento{LojaID: base.LojaID, ClienteID: dono, Observacao: base.Observacao + ": pontos já usados", Ator: base.Ator}
	baixar := func() error {
		for _, l := range lotes {
			if l.usado > 0 {
				if err := baixarNoLote(ctx, tx, linha, l, l.usado); err != nil {
					return err
				}
			}
		}
		for i := range lotes {
			lotes[i].resta, lotes[i].usado = lotes[i].resta-lotes[i].usado, 0
		}
		return nil
	}
	// primeiro a dívida antiga é baixada nos ganhos que ela já comia (a linha de dívida nova mudaria quais são eles)
	pago := divida - gastar(lotes, divida, soNovos)
	if err := baixar(); err != nil {
		return err
	}
	// lote já vencido fica de fora: o que ele tinha saiu pela expiração, e cobrá-lo passaria esse consumo para o lote seguinte, que pode ser
	// do outro cadastro
	dia := hoje()
	resto := gastar(lotes, passou, func(l lote) bool { return aceita(l) && (l.expira == nil || !l.expira.Before(dia)) })
	if err := baixar(); err != nil {
		return err
	}
	acerto := linha
	acerto.Motivo = MotivoMesclagem
	if err := lancarSinal(ctx, tx, acerto, passou); err != nil {
		return err
	}
	linha.Motivo = MotivoDivida
	if pago > 0 {
		if err := lancarSinal(ctx, tx, linha, pago); err != nil {
			return err
		}
	}
	if resto > 0 {
		return lancarSinal(ctx, tx, linha, -resto)
	}
	return nil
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
	sai := Lancamento{LojaID: loja, ClienteID: origem, Observacao: fmt.Sprintf("Pontos transferidos para o cadastro #%d na mesclagem", codDestino), Ator: ator}
	entra := Lancamento{LojaID: loja, ClienteID: destino, Observacao: fmt.Sprintf("Pontos recebidos do cadastro #%d na mesclagem", codOrigem), Ator: ator}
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
			if err := baixarNoLote(ctx, tx, entra, l, l.usado); err != nil {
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
		if err := baixarNoLote(ctx, tx, sai, l, l.resta); err != nil {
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
