package plataforma

// CD-10: receita do Nitrous. Recorrente = assinaturas ativas, anual dividida por 12, sem avulsas nem isentas, com o desconto vigente;
// inadimplência = faturas vencidas em aberto; cancelamento = assinaturas que terminaram no mês sobre as ativas no início dele; previsão =
// a recorrente de hoje menos os cancelamentos agendados (estimativa). Sem assinatura, nada é inventado: a resposta vem sem números.

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/mensalidades"
	"nitrous/api/internal/platform/br"
)

const (
	mesesDaSerie    = 8
	mesesDaPrevisao = 3
)

// ReceitaMes é a receita recorrente de um mês, separada entre quem já pagava e quem entrou no mês.
type ReceitaMes struct {
	Mes        string `json:"mes" doc:"AAAA-MM"`
	Existentes string `json:"existentes"`
	Novos      string `json:"novos"`
}

// PrevisaoMes é a estimativa de um mês à frente.
type PrevisaoMes struct {
	Mes   string `json:"mes" doc:"AAAA-MM"`
	Valor string `json:"valor"`
}

// ReceitaPlataforma são os números da tela. Campos vazios: não há dado (nunca um zero inventado).
type ReceitaPlataforma struct {
	Mes               string        `json:"mes" doc:"AAAA-MM do mês corrente"`
	TemDados          bool          `json:"tem_dados" doc:"Falso: nenhuma assinatura foi criada ainda"`
	Recorrente        string        `json:"recorrente,omitempty"`
	RecorrenteAntes   string        `json:"recorrente_mes_anterior,omitempty"`
	Pagantes          int           `json:"pagantes" doc:"Assinaturas ativas e não isentas"`
	ValorMedio        string        `json:"valor_medio,omitempty"`
	RecebidoMes       string        `json:"recebido_mes,omitempty"`
	MensalidadesPagas int           `json:"mensalidades_pagas"`
	Mensalidades      int           `json:"mensalidades" doc:"Mensalidades do mês, sem canceladas nem isentas"`
	EmAtraso          string        `json:"em_atraso,omitempty"`
	EmpresasEmAtraso  int           `json:"empresas_em_atraso"`
	Cancelamentos     int           `json:"cancelamentos"`
	CancelamentoPct   *float64      `json:"cancelamento_pct,omitempty" doc:"Sobre as ativas no início do mês; ausente sem base"`
	Serie             []ReceitaMes  `json:"serie"`
	Previsao          []PrevisaoMes `json:"previsao" doc:"Estimativa: só desconta os cancelamentos já agendados"`
}

// assinanteReceita é o que a conta precisa de cada assinatura.
type assinanteReceita struct {
	Empresa      uuid.UUID
	Ciclo        string
	Estado       string
	Cobranca     string
	CancelaNoFim bool
	PagoAte      *time.Time
	CanceladaEm  *time.Time
	Contratada   time.Time
}

// fim é o último dia da assinatura cancelada: o período pago, ou o dia do cancelamento.
func (a assinanteReceita) fim() time.Time {
	dia := br.DiaEmBrasilia(a.Contratada)
	if a.CanceladaEm != nil {
		dia = br.DiaEmBrasilia(*a.CanceladaEm)
	}
	if a.PagoAte != nil && a.PagoAte.After(dia) {
		return *a.PagoAte
	}
	return dia
}

// paga: conta como assinatura ativa e cobrada (isenta não é receita).
func (a assinanteReceita) paga() bool {
	return a.Estado == mensalidades.AssinaturaAtiva && a.Cobranca != "nenhuma"
}

func inicioDoMes(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC)
}

func mensalizadoReceita(v decimal.Decimal, ciclo string) decimal.Decimal {
	if ciclo == mensalidades.CicloAnual {
		return v.Div(decimal.NewFromInt(12))
	}
	return v
}

func dinheiroTexto(v decimal.Decimal) string { return v.Round(2).StringFixed(2) }

// Receita calcula os números da tela.
func (s *Service) Receita(ctx context.Context) (ReceitaPlataforma, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return ReceitaPlataforma{}, err
	}
	hoje := s.hojeBrasilia()
	mes := inicioDoMes(hoje)
	o := ReceitaPlataforma{Mes: mes.Format("2006-01"), Serie: []ReceitaMes{}, Previsao: []PrevisaoMes{}}
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error { return s.calcularReceita(ctx, tx, hoje, mes, &o) })
	if err != nil {
		return ReceitaPlataforma{}, err
	}
	s.auditarLeitura(ctx, d, "receita")
	return o, nil
}

func (s *Service) calcularReceita(ctx context.Context, tx pgx.Tx, hoje, mes time.Time, o *ReceitaPlataforma) error {
	rows, err := tx.Query(ctx, `SELECT a.empresa_id, a.ciclo, a.estado, coalesce(c.cobranca_status, ''), a.cancela_no_fim, a.pago_ate, a.cancelada_em, a.contratada_em
		FROM plataforma_assinaturas a LEFT JOIN app_console_tenants_cobranca() c ON c.id = a.empresa_id ORDER BY a.empresa_id`)
	if err != nil {
		return err
	}
	assinantes, err := pgx.CollectRows(rows, pgx.RowToStructByPos[assinanteReceita])
	if err != nil {
		return err
	}
	if len(assinantes) == 0 {
		return nil
	}
	o.TemDados = true

	// recorrente de hoje: cada assinatura paga pelo preço da competência, com cupom e desconto vigentes
	valores := map[uuid.UUID]decimal.Decimal{}
	total := decimal.Zero
	for _, a := range assinantes {
		if !a.paga() {
			continue
		}
		v, err := s.mensalidades.Competencia(ctx, tx, a.Empresa, hoje.Format(br.LayoutData))
		if err != nil {
			return err
		}
		valor, err := decimal.NewFromString(v.Valor)
		if err != nil {
			return err
		}
		valores[a.Empresa] = mensalizadoReceita(valor, a.Ciclo)
		total = total.Add(valores[a.Empresa])
		o.Pagantes++
	}
	if o.Pagantes > 0 {
		o.Recorrente = dinheiroTexto(total)
		o.ValorMedio = dinheiroTexto(total.Div(decimal.NewFromInt(int64(o.Pagantes))))
	}

	// recebido, mensalidades do mês e atraso
	var recebido, atraso *decimal.Decimal
	fimDoMes := mes.AddDate(0, 1, -1)
	if err := tx.QueryRow(ctx, `SELECT
			(SELECT sum(valor - estornado) FROM plataforma_faturas WHERE estado IN ('paga', 'estornada')
				AND (pago_em AT TIME ZONE 'America/Sao_Paulo')::date BETWEEN $1 AND $2),
			(SELECT count(*)::int FROM plataforma_faturas WHERE tipo = 'mensalidade' AND estado = 'paga' AND competencia BETWEEN $1 AND $2),
			(SELECT count(*)::int FROM plataforma_faturas WHERE tipo = 'mensalidade' AND estado NOT IN ('cancelada', 'isenta') AND competencia BETWEEN $1 AND $2),
			(SELECT sum(valor) FROM plataforma_faturas WHERE estado IN ('a_enviar', 'aberta', 'vencida') AND vencimento < $3),
			(SELECT count(DISTINCT empresa_id)::int FROM plataforma_faturas WHERE estado IN ('a_enviar', 'aberta', 'vencida') AND vencimento < $3)`,
		mes, fimDoMes, hoje).Scan(&recebido, &o.MensalidadesPagas, &o.Mensalidades, &atraso, &o.EmpresasEmAtraso); err != nil {
		return err
	}
	if recebido != nil {
		o.RecebidoMes = dinheiroTexto(*recebido)
	}
	if atraso != nil {
		o.EmAtraso = dinheiroTexto(*atraso)
	}

	// cancelamentos do mês sobre a base do início dele (só quem chegou a pagar)
	base := 0
	for _, a := range assinantes {
		if a.PagoAte == nil || !br.DiaEmBrasilia(a.Contratada).Before(mes) {
			continue
		}
		acabou := a.Estado == mensalidades.AssinaturaCancelada
		if acabou && a.fim().Before(mes) {
			continue
		}
		base++
		if acabou && !a.fim().After(hoje) {
			o.Cancelamentos++
		}
	}
	if base > 0 {
		pct := arred1(float64(o.Cancelamentos) * 100 / float64(base))
		o.CancelamentoPct = &pct
	}

	if err := s.serieReceita(ctx, tx, mes, valores, o); err != nil {
		return err
	}

	if o.Pagantes > 0 {
		for i := 1; i <= mesesDaPrevisao; i++ {
			inicio := mes.AddDate(0, i, 0)
			v := total
			for _, a := range assinantes {
				if a.paga() && a.CancelaNoFim && a.PagoAte != nil && a.PagoAte.Before(inicio) {
					v = v.Sub(valores[a.Empresa])
				}
			}
			o.Previsao = append(o.Previsao, PrevisaoMes{Mes: inicio.Format("2006-01"), Valor: dinheiroTexto(v)})
		}
	}
	return nil
}

// serieReceita monta os últimos meses pelas mensalidades que cobrem cada um; o mês corrente é o das assinaturas de hoje.
func (s *Service) serieReceita(ctx context.Context, tx pgx.Tx, mes time.Time, hoje map[uuid.UUID]decimal.Decimal, o *ReceitaPlataforma) error {
	rows, err := tx.Query(ctx, `SELECT empresa_id, competencia, coalesce(periodo_fim, competencia), valor
		FROM plataforma_faturas WHERE tipo = 'mensalidade' AND estado IN ('a_enviar', 'aberta', 'vencida', 'paga') ORDER BY competencia, id`)
	if err != nil {
		return err
	}
	type cobrada struct {
		Empresa  uuid.UUID
		Ini, Fim time.Time
		Valor    decimal.Decimal
	}
	l, err := pgx.CollectRows(rows, pgx.RowToStructByPos[cobrada])
	if err != nil {
		return err
	}
	primeira := map[uuid.UUID]time.Time{}
	for _, f := range l {
		if _, ok := primeira[f.Empresa]; !ok {
			primeira[f.Empresa] = inicioDoMes(f.Ini)
		}
	}
	if len(primeira) == 0 && len(hoje) == 0 {
		return nil
	}
	for i := mesesDaSerie - 1; i >= 0; i-- {
		m := mes.AddDate(0, -i, 0)
		fim := m.AddDate(0, 1, -1)
		doMes := hoje
		if i > 0 {
			doMes = map[uuid.UUID]decimal.Decimal{}
			for _, f := range l { // ordenadas: a última que cobre o mês fica
				if f.Ini.After(fim) || f.Fim.Before(m) {
					continue
				}
				v := f.Valor
				if f.Fim.Sub(f.Ini) > 45*24*time.Hour {
					v = v.Div(decimal.NewFromInt(12))
				}
				doMes[f.Empresa] = v
			}
		}
		antigos, novos := decimal.Zero, decimal.Zero
		for empresa, v := range doMes {
			if p, ok := primeira[empresa]; ok && p.Before(m) {
				antigos = antigos.Add(v)
			} else {
				novos = novos.Add(v)
			}
		}
		o.Serie = append(o.Serie, ReceitaMes{Mes: m.Format("2006-01"), Existentes: dinheiroTexto(antigos), Novos: dinheiroTexto(novos)})
		if i == 1 && len(doMes) > 0 {
			o.RecorrenteAntes = dinheiroTexto(antigos.Add(novos))
		}
	}
	return nil
}
