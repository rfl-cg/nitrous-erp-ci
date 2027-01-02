package plataforma

// CD-31: disponibilidade por mês, medida de dentro do servidor. A coleta de um minuto grava que a API estava no ar e o banco aceitou a
// gravação; minuto sem registro conta como indisponível, salvo um minuto isolado, que é atraso da rotina (ela espera um minuto depois de
// cada rodada e, de tempos em tempos, pula um minuto do relógio). Grava-se só o que foi medido: a manutenção programada (incidente do
// tipo «manutencao») apenas explica, na hora da leitura, os minutos sem medição, e excluí-la não inventa indisponibilidade.
// A verificação de fora do servidor não está configurada: queda de rede ou do provedor não aparece aqui.

import (
	"context"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/br"
)

const (
	mesesDeDisponibilidade = 12
	retencaoDisponivel     = 400 // dias
	// tetoSemAviso: até quando uma manutenção sem fim anunciado na faixa explica a falta de medição.
	tetoSemAviso  = 12 * time.Hour
	minutosPorDia = 1500 // largura da coluna medidos: folga para um dia de 25 h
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
		// manutenção esquecida aberta, ou estendida além do anunciado, volta a contar como indisponibilidade
		teto := i.Inicio.Add(tetoSemAviso)
		if i.AvisoAte != nil {
			teto = *i.AvisoAte
		}
		if teto.Before(fim) {
			fim = teto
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

// posicaoNoDia é o dia de Brasília do minuto e a posição dele na coluna medidos.
func posicaoNoDia(t time.Time) (string, int) {
	l := t.In(br.Local())
	meiaNoite := time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, br.Local())
	return l.Format(time.DateOnly), int(l.Sub(meiaNoite) / time.Minute)
}

// registrarDisponibilidade marca o minuto (repetir não soma) e o minuto isolado que a rotina pulou.
func (s *Service) registrarDisponibilidade(ctx context.Context, tx pgx.Tx, minuto time.Time) error {
	var ultimo *time.Time
	if err := tx.QueryRow(ctx, `SELECT max(ultimo_minuto) FROM plataforma_disponibilidade`).Scan(&ultimo); err != nil {
		return err
	}
	if ultimo != nil && minuto.Sub(*ultimo) == 2*time.Minute {
		if err := marcarMinuto(ctx, tx, minuto.Add(-time.Minute)); err != nil {
			return err
		}
	}
	if err := marcarMinuto(ctx, tx, minuto); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `DELETE FROM plataforma_disponibilidade WHERE dia < $1::date - $2::int`, diaDoConsole(minuto), retencaoDisponivel)
	return err
}

func marcarMinuto(ctx context.Context, tx pgx.Tx, minuto time.Time) error {
	dia, i := posicaoNoDia(minuto)
	_, err := tx.Exec(ctx, `INSERT INTO plataforma_disponibilidade AS d (dia, ultimo_minuto, medidos)
		VALUES ($1, $2, set_bit(repeat('0', $4)::bit(1500), $3, 1)) ON CONFLICT (dia) DO UPDATE
		SET ultimo_minuto = greatest(d.ultimo_minuto, $2), medidos = set_bit(d.medidos, $3, 1)`, dia, minuto, i, minutosPorDia)
	return err
}

// diaMedido é um dia de Brasília (à meia-noite) e um caractere por minuto: '1' = medido.
type diaMedido struct {
	dia     time.Time
	medidos string
}

// calcularDisponibilidade conta por mês os minutos sem medição fora das manutenções. Pura: o relógio entra por agora. Do mais novo
// para o mais antigo. Os dias chegam em ordem.
func calcularDisponibilidade(dias []diaMedido, js []periodoManutencao, agora time.Time) []DisponibilidadeMensal {
	out := []DisponibilidadeMensal{}
	// o minuto corrente ainda não terminou
	fim := agora.Truncate(time.Minute)
	var inicio time.Time
	porDia := map[string]string{}
	for _, d := range dias {
		primeiro, ultimo := strings.IndexByte(d.medidos, '1'), strings.LastIndexByte(d.medidos, '1')
		if primeiro < 0 {
			continue
		}
		porDia[d.dia.Format(time.DateOnly)] = d.medidos
		if inicio.IsZero() {
			inicio = d.dia.Add(time.Duration(primeiro) * time.Minute)
		}
		// o minuto corrente já medido entra nos dois lados da conta: sem isso, ele encobriria um minuto fora
		if medido := d.dia.Add(time.Duration(ultimo+1) * time.Minute); medido.After(fim) {
			fim = medido
		}
	}
	if inicio.IsZero() {
		return out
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
		doMes := []periodoManutencao{}
		for _, j := range js {
			if j.de.Before(ate) && j.ate.After(de) {
				doMes = append(doMes, j)
			}
		}
		total, manut, fora := 0, 0, 0
		for t := de; t.Before(ate); t = t.Add(time.Minute) {
			total++
			if emManutencao(doMes, t) {
				manut++
				continue
			}
			dia, i := posicaoNoDia(t)
			if v := porDia[dia]; i >= len(v) || v[i] != '1' {
				fora++
			}
		}
		cobrado := total - manut
		if cobrado <= 0 {
			continue
		}
		out = append(out, DisponibilidadeMensal{Mes: m.Format("2006-01"), Percentual: math.Floor(float64(cobrado-fora)/float64(cobrado)*10000) / 100,
			MinutosFora: fora, MinutosManutencao: manut, MedidoDesde: de, Parcial: parcial})
	}
	slices.Reverse(out)
	if len(out) > mesesDeDisponibilidade {
		out = out[:mesesDeDisponibilidade]
	}
	return out
}

func (s *Service) disponibilidadeMensal(ctx context.Context, tx pgx.Tx, doc documentoStatus) ([]DisponibilidadeMensal, error) {
	rows, err := tx.Query(ctx, `SELECT dia::text, medidos::text FROM plataforma_disponibilidade ORDER BY dia`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	dias := []diaMedido{}
	for rows.Next() {
		var dia string
		var d diaMedido
		if err := rows.Scan(&dia, &d.medidos); err != nil {
			return nil, err
		}
		var valida bool
		if d.dia, valida = br.DataISOEm(dia, br.Local()); !valida {
			return nil, fmt.Errorf("disponibilidade: dia inválido %q", dia)
		}
		dias = append(dias, d)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	agora := s.Now()
	return calcularDisponibilidade(dias, janelasDeManutencao(doc, agora), agora), nil
}
