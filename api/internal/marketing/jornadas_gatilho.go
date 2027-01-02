package marketing

import (
	"time"

	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/vendas"
)

// CRM-G13: o que é «hoje» e o que cai no gatilho de cada jornada. Tudo vale no dia de Brasília (America/Sao_Paulo), nunca no de UTC:
// às 22h do dia 10 em Brasília já é dia 11 em UTC, e o aniversário de quem nasceu no dia 10 não pode pular nem repetir.

const (
	gatilhoAniversario = "aniversario"
	gatilhoPosVenda    = "pos_venda"
	gatilhoReativacao  = "reativacao"

	// toleranciaGatilho é quantos dias para trás a rotina ainda dispara um gatilho que ela perdeu (servidor parado, e-mail sem consentimento
	// que foi dado no dia seguinte). Passou disso, o gatilho morreu: a jornada não manda «feliz aniversário» com uma semana de atraso.
	toleranciaGatilho = 3
)

// janelaGatilho é o recorte de datas que uma rodada olha, já no dia de Brasília.
type janelaGatilho struct {
	Hoje, Ini string // AAAA-MM-DD; Ini é o primeiro dia em que um gatilho ainda vale
	Mes, Dia  int    // o dia de hoje, para o aniversário
	// Bissexto é verdadeiro em 28/02 de ano que não é bissexto: quem nasceu em 29/02 faz aniversário neste dia (decisão do CRM-G13:
	// 28/02, e não 01/03, porque o mês do aniversário continua o mesmo, e o filtro «aniversário do mês» do MK também deixa o cliente em fevereiro).
	Bissexto bool
}

// janelaDe calcula a janela de uma rodada. Gatilhos anteriores à ativação da jornada não valem: ligar a jornada não manda nada sobre o passado
// (para falar com a base antiga, use uma promoção com o público «inativos»).
func janelaDe(agora time.Time, ativadaEm *time.Time) janelaGatilho {
	hoje := br.DiaEmBrasilia(agora)
	ini := hoje.AddDate(0, 0, -toleranciaGatilho)
	if ativadaEm != nil {
		if dia := br.DiaEmBrasilia(*ativadaEm); dia.After(ini) {
			ini = dia
		}
	}
	anoBissexto := hoje.Year()%4 == 0 && (hoje.Year()%100 != 0 || hoje.Year()%400 == 0)
	return janelaGatilho{
		Hoje: hoje.Format(br.LayoutData), Ini: ini.Format(br.LayoutData),
		Mes: int(hoje.Month()), Dia: hoje.Day(),
		Bissexto: hoje.Month() == time.February && hoje.Day() == 28 && !anoBissexto,
	}
}

// ano é a ocorrência do aniversário: o ano de hoje (um e-mail por aniversário). A do pós-venda é o pedido («pedido:<id>») e a da reativação é
// a data da última compra («ultima:<data>»), então o cliente só entra de novo depois de comprar e voltar a sumir. As duas vêm do SQL.
func (j janelaGatilho) ano() string { return j.Hoje[:4] }

type regraJornada struct {
	ID           string
	Gatilho      string
	Dias         int
	SilencioDias int
}

// consultaGatilho devolve a consulta dos candidatos de uma jornada (o mesmo formato do público do MK, mais a ocorrência) e os argumentos.
// Já tira quem recebeu este passo para esta ocorrência e quem está no silêncio (qualquer jornada da empresa) — o consentimento e o bloqueio
// vêm no próprio candidato e são julgados por Service.elegiveis, como numa promoção.
func consultaGatilho(r regraJornada, w janelaGatilho, agora time.Time) (string, []any) {
	cd := db.NovasCondicoes()
	arg := cd.Param
	dia := func(d string) string { return arg(d) + "::text::date" }
	var gatilho string
	switch r.Gatilho {
	case gatilhoAniversario:
		gatilho = `SELECT c.id AS cliente_id, ` + arg(w.ano()) + `::text AS ocorrencia FROM pessoas c WHERE c.data_nascimento IS NOT NULL AND (
			(extract(month FROM c.data_nascimento)=` + arg(w.Mes) + `::int AND extract(day FROM c.data_nascimento)=` + arg(w.Dia) + `::int)
			OR (` + arg(w.Bissexto) + `::boolean AND extract(month FROM c.data_nascimento)=2 AND extract(day FROM c.data_nascimento)=29))`
	case gatilhoPosVenda:
		gatilho = `SELECT p.cliente_id, 'pedido:'||p.id::text AS ocorrencia FROM pedidos p
			JOIN situacoes_pedido s ON s.id=p.situacao_venda_id
			WHERE ` + vendas.CondicaoVendaContaMetaSQL + ` AND p.cliente_id IS NOT NULL AND p.data_venda IS NOT NULL
			AND (p.data_venda + ` + arg(r.Dias) + `::int) BETWEEN ` + dia(w.Ini) + ` AND ` + dia(w.Hoje)
	default: // reativação: a última compra completou N dias sem comprar dentro da janela
		gatilho = `SELECT u.cliente_id, 'ultima:'||u.ultima::text AS ocorrencia FROM (
			SELECT p.cliente_id, max(p.data_venda) AS ultima FROM pedidos p
			JOIN situacoes_pedido s ON s.id=p.situacao_venda_id
			WHERE ` + vendas.CondicaoVendaContaMetaSQL + ` AND p.cliente_id IS NOT NULL AND p.data_venda IS NOT NULL AND p.data_venda <= ` + dia(w.Hoje) + `
			GROUP BY p.cliente_id) u
			WHERE (u.ultima + ` + arg(r.Dias) + `::int) BETWEEN ` + dia(w.Ini) + ` AND ` + dia(w.Hoje)
	}
	jornada, silencio, instante := arg(r.ID), arg(r.SilencioDias), arg(agora)
	q := `SELECT base.id,base.nome,base.email,base.consentiu,base.bloqueado,g.ocorrencia
		FROM (` + selecaoCandidatosSQL + `) base JOIN (` + gatilho + `) g ON g.cliente_id=base.id
		WHERE NOT EXISTS (SELECT 1 FROM mk_jornada_disparos d WHERE d.jornada_id=` + jornada + `::uuid AND d.cliente_id=base.id AND d.ocorrencia=g.ocorrencia)
		AND (` + silencio + `::int=0 OR NOT EXISTS (SELECT 1 FROM mk_jornada_disparos d WHERE d.cliente_id=base.id
			AND d.disparado_em > ` + instante + `::timestamptz - make_interval(days=>` + silencio + `::int)))
		ORDER BY lower(base.nome),base.id,g.ocorrencia`
	return q, cd.Args
}
