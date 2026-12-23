package aprovacao

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"nitrous/api/internal/platform/metricas"
)

var totais sync.Map
var tempos sync.Map

// MedirDecisao recebe apenas atos já confirmados no banco.
func MedirDecisao(origem, resultado, canal string, tempo time.Duration) {
	switch origem {
	case "compra", "pagamento", "venda":
	default:
		origem = "outra"
	}
	switch resultado {
	case "aprovada", "rejeitada", "expirada", "escalada", "invalidada", "cancelada":
	default:
		return
	}
	switch canal {
	case "api", "mcp", "agendador", "telegram", "whatsapp":
	default:
		canal = "outro"
	}
	v, _ := totais.LoadOrStore([2]string{origem, resultado}, new(atomic.Int64))
	v.(*atomic.Int64).Add(1)
	h, _ := tempos.LoadOrStore([2]string{origem, canal}, metricas.NovoHist(1, 5, 30, 60, 300, 1800, 3600, 86400))
	h.(*metricas.Hist).Observar(tempo.Nanoseconds())
}

func (s *Service) ColetarMetricas() {
	metricas.Registrar("aprovacoes", func(e *metricas.Escritor) {
		totais.Range(func(k, v any) bool {
			a := k.([2]string)
			e.Contador("nitrous_aprovacoes_total", "Decisões de aprovação", float64(v.(*atomic.Int64).Load()), "origem", a[0], "resultado", a[1])
			return true
		})
		tempos.Range(func(k, v any) bool {
			a := k.([2]string)
			v.(*metricas.Hist).Escrever(e, "nitrous_aprovacao_tempo_decisao_segundos", "Tempo da solicitação à decisão", "origem", a[0], "canal", a[1])
			return true
		})
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		var compra, pagamento, venda int
		if err := s.db.Sys.QueryRow(ctx, `SELECT count(*) FILTER (WHERE tipo='compra'),count(*) FILTER (WHERE tipo='pagamento'), count(*) FILTER (WHERE tipo='venda') FROM aprovacoes WHERE estado='pendente'`).Scan(&compra, &pagamento, &venda); err != nil {
			return
		}
		for _, p := range []struct {
			tipo string
			n    int
		}{{"compra", compra}, {"pagamento", pagamento}, {"venda", venda}} {
			e.Medidor("nitrous_aprovacoes_abertas", "Aprovações pendentes", float64(p.n), "origem", p.tipo)
		}
	})
}
