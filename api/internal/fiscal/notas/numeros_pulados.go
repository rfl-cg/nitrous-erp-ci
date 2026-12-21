package notas

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/perms"
)

// Com o fim da inutilização na Bahia (Ajuste SINIEF 38/2026 e 40/2026, de 11/11/2026), a numeração pulada deixa de ser informada à
// SEFAZ. O controle passa a ser nosso: este relatório lista, por série, as faixas de número que não têm nota nem inutilização.

// FaixaPulada é uma sequência de números sem nota.
type FaixaPulada struct {
	Inicial    int64 `json:"inicial"`
	Final      int64 `json:"final"`
	Quantidade int64 `json:"quantidade"`
}

// NumerosPuladosSerie é o resultado de uma série.
type NumerosPuladosSerie struct {
	Serie          int           `json:"serie"`
	Ambiente       int           `json:"ambiente" enum:"1,2"`
	Ultimo         int64         `json:"ultimo" doc:"Último número reservado da série"`
	Pulados        []FaixaPulada `json:"pulados"`
	TotalPulados   int64         `json:"total_pulados"`
	Truncado       bool          `json:"truncado" doc:"A lista foi cortada: há mais faixas do que o limite"`
	InutilizacaoOK bool          `json:"inutilizacao_disponivel" doc:"Falso quando a UF da loja já não aceita inutilizar: o relatório é o controle da numeração"`
}

type NumerosPulados struct {
	Modelo int                   `json:"modelo" enum:"55,65"`
	UF     string                `json:"uf"`
	Series []NumerosPuladosSerie `json:"series"`
}

const maxFaixasPuladas = 200

// NumerosPulados lista as faixas de número sem nota de uma série (serie < 0: todas as séries com contador no ambiente da loja).
func (s *Service) NumerosPulados(ctx context.Context, modelo int, loja uuid.UUID, serie int) (NumerosPulados, error) {
	out := NumerosPulados{Modelo: modelo, Series: []NumerosPuladosSerie{}}
	if err := modeloValido(modelo); err != nil {
		return out, err
	}
	if err := perms.Require(ctx, "fiscal.notas.ver"); err != nil {
		return out, err
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		if loja, err = perms.LojaAlvo(ctx, tx, loja); err != nil {
			return err
		}
		cfg, err := lerConfig(ctx, tx, loja, false)
		if err != nil {
			return err
		}
		out.UF = cfg.UF
		ambiente := cfg.NFe.Ambiente
		if modelo == NFCe {
			ambiente = cfg.NFCe.Ambiente
		}
		series := []int{serie}
		if serie < 0 {
			series = nil
			rows, err := tx.Query(ctx, `SELECT serie FROM fiscal_numeracoes WHERE loja_id=$1 AND modelo=$2 AND ambiente=$3 AND ultimo > 0 ORDER BY serie`, loja, modelo, ambiente)
			if err != nil {
				return err
			}
			for rows.Next() {
				var x int
				if err := rows.Scan(&x); err != nil {
					rows.Close()
					return err
				}
				series = append(series, x)
			}
			rows.Close()
			if err := rows.Err(); err != nil {
				return err
			}
		}
		disponivel := !inutilizacaoEncerrada(cfg.UF, time.Now().In(br.Fuso))
		for _, sr := range series {
			item, err := puladosDaSerie(ctx, tx, loja, modelo, sr, ambiente)
			if err != nil {
				return err
			}
			item.InutilizacaoOK = disponivel
			out.Series = append(out.Series, item)
		}
		return nil
	})
	return out, err
}

func puladosDaSerie(ctx context.Context, tx pgx.Tx, loja uuid.UUID, modelo, serie, ambiente int) (NumerosPuladosSerie, error) {
	item := NumerosPuladosSerie{Serie: serie, Ambiente: ambiente, Pulados: []FaixaPulada{}}
	ultimo, err := ultimoDe(ctx, tx, loja, modelo, serie, ambiente)
	if err != nil {
		return item, err
	}
	item.Ultimo = ultimo
	if ultimo < 1 {
		return item, nil
	}
	// Gaps-and-islands sobre os números que existem (sem generate_series): cada nota vira uma ilha [n, n], cada inutilização homologada
	// (histórico anterior ao fim da inutilização) uma ilha [ini, fim], e um marcador em ultimo+1 fecha a última lacuna. Ordenadas, a lacuna antes
	// de cada ilha é o que fica entre o maior fim já visto e o início dela. Rascunho excluído (deleted_at) não conta como existente: o número
	// não foi usado, então aparece como pulado, igual ao que a numeração faz ao reservar o número seguinte.
	rows, err := tx.Query(ctx, `WITH ilhas AS (
			SELECT numero AS ini, numero AS fim FROM notas_fiscais WHERE loja_id=$1 AND modelo=$2 AND serie=$3 AND ambiente=$5 AND deleted_at IS NULL
			UNION ALL
			SELECT numero_inicial, numero_final FROM fiscal_inutilizacoes WHERE loja_id=$1 AND modelo=$2 AND serie=$3 AND ambiente=$5 AND status='homologada'
			UNION ALL
			SELECT $4::bigint + 1, $4::bigint + 1
		), ordenadas AS (
			SELECT ini, fim, coalesce(max(fim) OVER (ORDER BY ini, fim ROWS BETWEEN UNBOUNDED PRECEDING AND 1 PRECEDING), 0) AS ate_aqui FROM ilhas
		)
		SELECT ate_aqui + 1, ini - 1 FROM ordenadas WHERE ini > ate_aqui + 1 ORDER BY ate_aqui`,
		loja, modelo, serie, ultimo, ambiente)
	if err != nil {
		return item, err
	}
	defer rows.Close()
	for rows.Next() {
		var f FaixaPulada
		if err := rows.Scan(&f.Inicial, &f.Final); err != nil {
			return item, err
		}
		f.Quantidade = f.Final - f.Inicial + 1
		item.TotalPulados += f.Quantidade
		if len(item.Pulados) >= maxFaixasPuladas {
			item.Truncado = true
			continue
		}
		item.Pulados = append(item.Pulados, f)
	}
	if err := rows.Err(); err != nil {
		return item, err
	}
	return item, nil
}
