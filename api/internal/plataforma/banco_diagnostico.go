package plataforma

// CD-29: o que o console mostra além do CD-04: índices sem uso, consultas bloqueadas e o crescimento de cada empresa (uma medição
// por dia, feita pelo próprio servidor). Nada disto traz texto de consulta nem dado de empresa além do nome e do tamanho.

import (
	"cmp"
	"context"
	"errors"
	"math"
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
		out.Crescimento, err = crescimento(ctx, tx, out.tamanhos, diaDoConsole(hoje))
		return err
	})
}

// crescimento devolve as 8 empresas que mais cresceram, entre todas: uma pequena que cresce depressa aparece mesmo fora das maiores.
// Quem não tem medição anterior fica depois, da maior para a menor.
func crescimento(ctx context.Context, tx pgx.Tx, tamanhos map[uuid.UUID]int64, hoje string) ([]CrescimentoEmpresa, error) {
	rows, err := tx.Query(ctx, `SELECT DISTINCT ON (empresa_id) empresa_id, dia::text, bytes FROM plataforma_empresa_tamanho
		WHERE dia >= $1::date - $2::int AND dia < $1::date ORDER BY empresa_id, dia`, hoje, janelaCrescimento)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type medida struct {
		dia   string
		bytes int64
	}
	base := map[uuid.UUID]medida{}
	for rows.Next() {
		var id uuid.UUID
		var m medida
		if err := rows.Scan(&id, &m.dia, &m.bytes); err != nil {
			return nil, err
		}
		base[id] = m
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	todas := make([]CrescimentoEmpresa, 0, len(tamanhos))
	for id, b := range tamanhos {
		c := CrescimentoEmpresa{ID: id, Bytes: b}
		if m, ok := base[id]; ok {
			v, dia := b-m.bytes, m.dia
			c.Variacao, c.Desde = &v, &dia
		}
		todas = append(todas, c)
	}
	variacao := func(c CrescimentoEmpresa) int64 {
		if c.Variacao == nil {
			return math.MinInt64
		}
		return *c.Variacao
	}
	slices.SortFunc(todas, func(a, b CrescimentoEmpresa) int {
		return cmp.Or(cmp.Compare(variacao(b), variacao(a)), cmp.Compare(b.Bytes, a.Bytes), slices.Compare(a.ID[:], b.ID[:]))
	})
	out := []CrescimentoEmpresa{}
	for _, c := range todas {
		if len(out) == 8 {
			break
		}
		if err := tx.QueryRow(ctx, `SELECT nome FROM app_console_tenants() WHERE id = $1`, c.ID).Scan(&c.Nome); err != nil {
			if errors.Is(err, pgx.ErrNoRows) { // empresa apagada entre a medição e a leitura
				continue
			}
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}
