package plataforma

// CD-31: disponibilidade por mês, medida de dentro do servidor. A coleta de um minuto grava que a API estava no ar e o banco aceitou a
// gravação; minuto sem registro conta como indisponível, salvo um minuto isolado, que é atraso da rotina (ela espera um minuto depois de
// cada rodada e, de tempos em tempos, pula um minuto do relógio). Manutenção programada (incidente do tipo «manutencao») sai da conta.
// A verificação de fora do servidor não está configurada: queda de rede ou do provedor não aparece aqui.

import (
	"context"
	"math"
	"time"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/br"
)

const (
	mesesDeDisponibilidade = 12
	retencaoDisponivel     = 400 // dias
)

type DisponibilidadeMensal struct {
	Mes        string  `json:"mes" doc:"AAAA-MM"`
	Percentual float64 `json:"percentual"`
	// MinutosFora e MinutosManutencao são do período medido no mês.
	MinutosFora       int       `json:"minutos_fora"`
	MinutosManutencao int       `json:"minutos_manutencao"`
	MedidoDesde       time.Time `json:"medido_desde"`
	Parcial           bool      `json:"parcial" doc:"Mês em andamento ou medição iniciada no meio do mês"`
}

// periodoManutencao é um intervalo de manutenção programada.
type periodoManutencao struct{ de, ate time.Time }

func janelasDeManutencao(d documentoStatus, agora time.Time) []periodoManutencao {
	out := []periodoManutencao{}
	for _, i := range d.Incidentes {
		if i.Tipo != statusManutencao || i.Inicio.After(agora) {
			continue
		}
		fim := agora
		if i.Fim != nil && i.Fim.Before(agora) {
			fim = *i.Fim
		}
		out = append(out, periodoManutencao{i.Inicio, fim})
	}
	return out
}

func emManutencao(js []periodoManutencao, t time.Time) bool {
	for _, j := range js {
		if !t.Before(j.de) && t.Before(j.ate) {
			return true
		}
	}
	return false
}

// minutosEmManutencao conta os minutos de [de, ate) cobertos pelas janelas, sem contar duas vezes onde elas se cruzam.
func minutosEmManutencao(js []periodoManutencao, de, ate time.Time) int {
	n := 0
	for t := de; t.Before(ate); t = t.Add(time.Minute) {
		if emManutencao(js, t) {
			n++
		}
	}
	return n
}

// registrarDisponibilidade marca o minuto (uma vez: repetir o mesmo minuto não soma) e o minuto isolado que a rotina pulou.
func (s *Service) registrarDisponibilidade(ctx context.Context, tx pgx.Tx, minuto time.Time) error {
	doc, err := lerDocumentoStatus(ctx, tx, false)
	if err != nil {
		return err
	}
	var ultimo *time.Time
	if err := tx.QueryRow(ctx, `SELECT max(ultimo_minuto) FROM plataforma_disponibilidade`).Scan(&ultimo); err != nil {
		return err
	}
	if ultimo != nil && minuto.Sub(*ultimo) == 2*time.Minute {
		if err := marcarMinuto(ctx, tx, doc, minuto.Add(-time.Minute)); err != nil {
			return err
		}
	}
	if err := marcarMinuto(ctx, tx, doc, minuto); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `DELETE FROM plataforma_disponibilidade WHERE dia < $1::date - $2::int`, diaDoConsole(minuto), retencaoDisponivel)
	return err
}

func marcarMinuto(ctx context.Context, tx pgx.Tx, doc documentoStatus, minuto time.Time) error {
	ok, manut := 1, 0
	if emManutencao(janelasDeManutencao(doc, minuto.Add(time.Minute)), minuto) {
		ok, manut = 0, 1
	}
	_, err := tx.Exec(ctx, `INSERT INTO plataforma_disponibilidade AS d (dia, primeiro_minuto, ultimo_minuto, minutos_ok, minutos_manutencao)
		VALUES ($1, $2, $2, $3, $4) ON CONFLICT (dia) DO UPDATE
		SET ultimo_minuto = $2, minutos_ok = d.minutos_ok + $3, minutos_manutencao = d.minutos_manutencao + $4 WHERE d.ultimo_minuto < $2`,
		diaDoConsole(minuto), minuto, ok, manut)
	return err
}

type diaMedido struct {
	primeiro, ultimo time.Time
	ok               int
}

// calcularDisponibilidade soma os dias por mês. Pura: o relógio entra por agora. Do mais novo para o mais antigo.
func calcularDisponibilidade(dias []diaMedido, js []periodoManutencao, agora time.Time) []DisponibilidadeMensal {
	out := []DisponibilidadeMensal{}
	if len(dias) == 0 {
		return out
	}
	// o minuto corrente ainda não terminou
	fim := agora.Truncate(time.Minute)
	// o minuto corrente já medido entra nos dois lados da conta: sem isso, ele encobriria um minuto fora
	for _, d := range dias {
		if medido := d.ultimo.Add(time.Minute); medido.After(fim) {
			fim = medido
		}
	}
	inicio := dias[0].primeiro
	ok := map[string]int{}
	for _, d := range dias {
		ok[d.primeiro.In(br.Local()).Format("2006-01")] += d.ok
	}
	primeiro := inicio.In(br.Local())
	for m := time.Date(primeiro.Year(), primeiro.Month(), 1, 0, 0, 0, 0, br.Local()); m.Before(fim); m = m.AddDate(0, 1, 0) {
		de, ate := m, m.AddDate(0, 1, 0)
		parcial := false
		if inicio.After(de) {
			de, parcial = inicio, true
		}
		if fim.Before(ate) {
			ate, parcial = fim, true
		}
		total := int(ate.Sub(de) / time.Minute)
		manut := minutosEmManutencao(js, de, ate)
		cobrado := total - manut
		if cobrado <= 0 {
			continue
		}
		mes := m.Format("2006-01")
		fora := max(cobrado-ok[mes], 0)
		out = append(out, DisponibilidadeMensal{Mes: mes, Percentual: math.Floor(float64(cobrado-fora)/float64(cobrado)*10000) / 100,
			MinutosFora: fora, MinutosManutencao: manut, MedidoDesde: de, Parcial: parcial})
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	if len(out) > mesesDeDisponibilidade {
		out = out[:mesesDeDisponibilidade]
	}
	return out
}

func (s *Service) disponibilidadeMensal(ctx context.Context, tx pgx.Tx, doc documentoStatus) ([]DisponibilidadeMensal, error) {
	rows, err := tx.Query(ctx, `SELECT primeiro_minuto, ultimo_minuto, minutos_ok FROM plataforma_disponibilidade ORDER BY dia`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	dias := []diaMedido{}
	for rows.Next() {
		var d diaMedido
		if err := rows.Scan(&d.primeiro, &d.ultimo, &d.ok); err != nil {
			return nil, err
		}
		dias = append(dias, d)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	agora := s.Now()
	return calcularDisponibilidade(dias, janelasDeManutencao(doc, agora), agora), nil
}
