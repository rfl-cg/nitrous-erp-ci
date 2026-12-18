package pacote

import (
	"archive/zip"
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Historico é o que MontarHistorico juntou.
type Historico struct {
	QtdXML     int // XML de notas (emitidas e recebidas)
	QtdEventos int // XML de eventos e inutilizações
}

// MontarHistorico grava, num ZIP que o chamador já abriu, os XML fiscais de produção da empresa inteira: todas as lojas e todos os
// períodos, com os mesmos filtros e a mesma montagem do pacote do contador (NF-e, NFC-e, NFS-e emitidas e seus eventos, inutilizações e
// NF-e recebidas). Os arquivos ficam em «prefixo» (ex.: «notas/») e a função devolve o índice em CSV (o resumo do pacote, com o caminho
// de cada XML). O limite de tamanho é do chamador, que é dono do ZIP. Usado pela exportação de todos os dados da empresa (EXP-01).
func MontarHistorico(ctx context.Context, run func(func(pgx.Tx) error) error, zw *zip.Writer, prefixo string, avancar func(int)) (Historico, []byte, error) {
	var lojas []LojaPacote
	var ids []uuid.UUID
	if err := run(func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id, nome, coalesce(cnpj,'') FROM lojas ORDER BY nome`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var l LojaPacote
			if err := rows.Scan(&l.ID, &l.Nome, &l.CNPJ); err != nil {
				return err
			}
			lojas = append(lojas, l)
			ids = append(ids, l.ID)
		}
		return rows.Err()
	}); err != nil {
		return Historico{}, nil, err
	}
	m := novaMontagemZip(zw, &limitado{}, lojas, avancar)
	m.todos, m.prefixo = true, prefixo
	if err := m.montar(ctx, run, time.Date(2000, 1, 1, 0, 0, 0, 0, brt), ids, Tudo()); err != nil {
		return Historico{}, nil, err
	}
	b, err := m.csv()
	return Historico{QtdXML: m.qtdXML, QtdEventos: m.qtdEv}, b, err
}
