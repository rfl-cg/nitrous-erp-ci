package acesso

import (
	"time"

	"nitrous/api/internal/platform/br"
)

// JanelaPilotoDias é a janela do piloto de permissões (PERM-34, permissoes-v2.md §25.4): sete dias seguidos em sombra sem divergência inexplicada.
const JanelaPilotoDias = 7

// DiaPiloto resume um dia civil (America/Sao_Paulo) de uma empresa em sombra.
type DiaPiloto struct {
	Dia          time.Time // meia-noite do dia civil, br.Fuso
	Divergencias int       // linhas de acesso_divergencias do dia (amostra: no máximo uma por ação e motivo por minuto)
	Inexplicadas int       // divergências do dia que ninguém marcou como conhecidas
}

// ResultadoJanela é a conta dos sete dias.
type ResultadoJanela struct {
	DiasLimpos     int        `json:"dias_limpos" doc:"Dias seguidos, até ontem, em sombra e sem divergência inexplicada"`
	Necessarios    int        `json:"necessarios"`
	Atingida       bool       `json:"atingida" doc:"Verdadeiro com sete dias limpos seguidos: só então a empresa pode ser proposta para «ativo» (a decisão é do Rafael)"`
	JanelaDesde    *time.Time `json:"janela_desde,omitempty" doc:"Primeiro dia da sequência limpa atual"`
	ReiniciadaEm   *time.Time `json:"reiniciada_em,omitempty" doc:"Dia que reiniciou a contagem: a última divergência inexplicada ou a última correção relevante"`
	MotivoReinicio string     `json:"motivo_reinicio,omitempty" enum:"divergencia_inexplicada,correcao_registrada,sombra_recente"`
}

// CalcularJanela conta os dias limpos seguidos que terminam em ontem. Hoje não entra (o dia ainda está aberto). Um dia reinicia a contagem
// quando teve divergência inexplicada, quando a empresa não estava em sombra o dia inteiro, ou quando uma correção relevante foi registrada
// nele (a correção vale a partir do dia seguinte: o dia da correção já não conta). Dias sem linha em «dias» valem como sem divergência,
// desde que a sombra tenha começado antes (sombraDesde).
func CalcularJanela(dias []DiaPiloto, correcoes []time.Time, sombraDesde *time.Time, hoje time.Time) ResultadoJanela {
	r := ResultadoJanela{Necessarios: JanelaPilotoDias}
	if sombraDesde == nil {
		r.MotivoReinicio = "sombra_recente"
		return r
	}
	hoje = br.DiaEmBrasilia(hoje)
	porDia := map[time.Time]DiaPiloto{}
	for _, d := range dias {
		porDia[br.DiaCivil(d.Dia)] = d
	}
	marcaCorrecao := map[time.Time]bool{}
	for _, c := range correcoes {
		marcaCorrecao[br.DiaEmBrasilia(c)] = true
	}
	inicioSombra := br.DiaEmBrasilia(*sombraDesde).AddDate(0, 0, 1) // o dia em que ligou foi parcial
	for dia := hoje.AddDate(0, 0, -1); r.DiasLimpos < JanelaPilotoDias; dia = dia.AddDate(0, 0, -1) {
		motivo := ""
		switch {
		case dia.Before(inicioSombra):
			motivo = "sombra_recente"
		case marcaCorrecao[dia]:
			motivo = "correcao_registrada"
		case porDia[dia].Inexplicadas > 0:
			motivo = "divergencia_inexplicada"
		}
		if motivo != "" {
			d := dia
			r.ReiniciadaEm, r.MotivoReinicio = &d, motivo
			break
		}
		d := dia
		r.JanelaDesde = &d
		r.DiasLimpos++
	}
	r.Atingida = r.DiasLimpos >= JanelaPilotoDias
	if r.Atingida {
		r.ReiniciadaEm, r.MotivoReinicio = nil, ""
	}
	return r
}
