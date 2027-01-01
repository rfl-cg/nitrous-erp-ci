package plataforma

// CD-29: o que o console mostra além do CD-04: índices sem uso, consultas bloqueadas e o crescimento de cada empresa (uma medição
// por dia, feita pelo próprio servidor). Nada disto traz texto de consulta nem dado de empresa além do nome e do tamanho.

import (
	"context"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/br"
)

const (
	// janelaCrescimento: o crescimento compara hoje com a medição mais antiga dos últimos 30 dias.
	janelaCrescimento = 30
	// retencaoTamanhos: as medições diárias são guardadas por 13 meses.
	retencaoTamanhos = 400
)

type IndiceSemUso struct {
	Indice string `json:"indice"`
	Tabela string `json:"tabela"`
	Bytes  int64  `json:"bytes"`
}

type ConsultaBloqueada struct {
	Processo     int    `json:"processo"`
	Operacao     string `json:"operacao" doc:"Só o comando (SELECT, UPDATE...): o texto da consulta não sai do banco"`
	Segundos     int    `json:"segundos"`
	BloqueadaPor int    `json:"bloqueada_por" doc:"Quantas conexões seguram o bloqueio"`
}

type CrescimentoEmpresa struct {
	ID    uuid.UUID `json:"id"`
	Nome  string    `json:"nome"`
	Bytes int64     `json:"bytes"`
	// Variacao e Desde faltam enquanto não há medição anterior à de hoje.
	Variacao *int64  `json:"variacao_bytes,omitempty"`
	Desde    *string `json:"desde,omitempty" doc:"Dia (AAAA-MM-DD) da medição usada na comparação"`
}

// diaDoConsole é o dia de Brasília de t, com o mesmo formato das colunas date.
func diaDoConsole(t time.Time) string { return t.In(br.Local()).Format(time.DateOnly) }

// FotografarTamanhos grava o tamanho de cada empresa uma vez por dia e apaga o que passou da retenção. Chamada de hora em hora.
func (s *Service) FotografarTamanhos(ctx context.Context) error {
	hoje := diaDoConsole(s.Now())
	var feita bool
	if err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM plataforma_empresa_tamanho WHERE dia = $1)`, hoje).Scan(&feita)
	}); err != nil || feita {
		return err
	}
	tam := s.tamanhos(ctx)
	if len(tam) == 0 {
		return nil
	}
	ids, bytes := make([]uuid.UUID, 0, len(tam)), make([]int64, 0, len(tam))
	for id, b := range tam {
		ids, bytes = append(ids, id), append(bytes, b)
	}
	return s.db.SysTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO plataforma_empresa_tamanho (dia, empresa_id, bytes)
			SELECT $1, e, b FROM unnest($2::uuid[], $3::bigint[]) AS t(e, b) ON CONFLICT DO NOTHING`, hoje, ids, bytes); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `DELETE FROM plataforma_empresa_tamanho WHERE dia < $1::date - $2::int`, hoje, retencaoTamanhos)
		return err
	})
}

// diagnosticoBanco completa a resposta da tela (não entra na rotina de alertas, que só precisa dos backups e das conexões).
func (s *Service) diagnosticoBanco(ctx context.Context, out *Banco) error {
	out.IndicesSemUso, out.Bloqueadas, out.Crescimento = []IndiceSemUso{}, []ConsultaBloqueada{}, []CrescimentoEmpresa{}
	hoje := s.Now()
	return s.db.SysTx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT indice, tabela, bytes, desde FROM app_console_indices_sem_uso(10)`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var i IndiceSemUso
			var desde *time.Time
			if err := rows.Scan(&i.Indice, &i.Tabela, &i.Bytes, &desde); err != nil {
				return err
			}
			out.EstatisticasDesde = desde
			out.IndicesSemUso = append(out.IndicesSemUso, i)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		rows.Close()
		bl, err := tx.Query(ctx, `SELECT processo, operacao, segundos, bloqueada_por FROM app_console_consultas_travadas(10)`)
		if err != nil {
			return err
		}
		if out.Bloqueadas, err = pgx.CollectRows(bl, pgx.RowToStructByPos[ConsultaBloqueada]); err != nil {
			return err
		}
		ids := make([]uuid.UUID, len(out.PorEmpresa))
		for i, e := range out.PorEmpresa {
			ids[i] = e.ID
		}
		antes, err := tx.Query(ctx, `SELECT DISTINCT ON (empresa_id) empresa_id, dia::text, bytes FROM plataforma_empresa_tamanho
			WHERE empresa_id = ANY($1) AND dia >= $2::date - $3::int AND dia < $2::date ORDER BY empresa_id, dia`, ids, diaDoConsole(hoje), janelaCrescimento)
		if err != nil {
			return err
		}
		defer antes.Close()
		type medida struct {
			dia   string
			bytes int64
		}
		base := map[uuid.UUID]medida{}
		for antes.Next() {
			var id uuid.UUID
			var m medida
			if err := antes.Scan(&id, &m.dia, &m.bytes); err != nil {
				return err
			}
			base[id] = m
		}
		for _, e := range out.PorEmpresa {
			c := CrescimentoEmpresa{ID: e.ID, Nome: e.Nome, Bytes: e.Bytes}
			if m, ok := base[e.ID]; ok {
				v, dia := e.Bytes-m.bytes, m.dia
				c.Variacao, c.Desde = &v, &dia
			}
			out.Crescimento = append(out.Crescimento, c)
		}
		slices.SortStableFunc(out.Crescimento, func(a, b CrescimentoEmpresa) int {
			var x, y int64
			if a.Variacao != nil {
				x = *a.Variacao
			}
			if b.Variacao != nil {
				y = *b.Variacao
			}
			return int(min(max(y-x, -1), 1))
		})
		return antes.Err()
	})
}
