package calendario

import (
	"sort"
	"time"

	"nitrous/api/internal/platform/br"
)

func ajusta(d time.Time, regra, uf string) time.Time {
	if regra == Antecipa {
		return br.DiaUtilAnteriorOuIgual(d, uf)
	}
	return br.DiaUtilNoDia(d.Year(), d.Month(), d.Day(), uf, d.Location())
}

// Calcular devolve as obrigações do regime com vencimento (já ajustado) entre `de` e `ate` (AAAA-MM-DD, inclusive), por data.
// `uf` é a UF da loja (feriados nacionais e estaduais de br.Feriado) e `lucro` o regime de lucro dela (LucroPresumido, LucroReal ou
// vazio: não informado). Regime desconhecido não tem obrigações.
func Calcular(regime, lucro, uf, de, ate string) []Ocorrencia {
	return calcular(Tabela, regime, lucro, uf, de, ate)
}

func calcular(regras []Regra, regime, lucro, uf, de, ate string) []Ocorrencia {
	ini, ok1 := br.DataISO(de)
	fim, ok2 := br.DataISO(ate)
	if !ok1 || !ok2 || fim.Before(ini) || regime == "" {
		return nil
	}
	var out []Ocorrencia
	// O ajuste move a data poucos dias; um mês de folga de cada lado cobre o intervalo.
	for m := br.InicioMesEm(ini, time.UTC).AddDate(0, -1, 0); !m.After(fim.AddDate(0, 1, 0)); m = m.AddDate(0, 1, 0) {
		for _, r := range regras {
			if !r.vale(regime) || !r.vaiNoMes(m.Month(), lucro) {
				continue
			}
			nominal, data := r.vencimento(m.Year(), m.Month(), uf)
			if data.Before(ini) || data.After(fim) {
				continue
			}
			comp := m.AddDate(0, -1, 0)
			if r.UltimaCompetencia != "" && comp.Format("2006-01") > r.UltimaCompetencia {
				continue
			}
			out = append(out, Ocorrencia{
				Regra: r.ID, Titulo: r.Titulo, Detalhe: r.detalhe(lucro), Regime: regime, Competencia: comp.Format("2006-01"),
				Nominal: nominal.Format(time.DateOnly), Data: data.Format(time.DateOnly), Ajustada: !nominal.Equal(data), Rota: r.Rota, Fonte: r.Fonte,
			})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Data < out[j].Data })
	return out
}

func ordenar(o []Obrigacao) {
	sort.SliceStable(o, func(i, j int) bool {
		if o[i].Data != o[j].Data {
			return o[i].Data < o[j].Data
		}
		return o[i].Loja < o[j].Loja
	})
}
