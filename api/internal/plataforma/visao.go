package plataforma

import (
	"context"
	"log/slog"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/texto"
	"slices"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"
)

// ---------- Visão geral (CD-01) ----------

type Alerta struct {
	Nivel   string `json:"nivel" enum:"critico,atencao,info"`
	Area    string `json:"area" enum:"vps,banco,erros,fiscal,ia,empresas,dominio,chaves,obrigacoes"`
	Titulo  string `json:"titulo"`
	Detalhe string `json:"detalhe"`
	// Chave é o modelo antigo do título, só para os títulos com contagem: assim a chave gravada em plataforma_alertas
	// não muda com o singular/plural do texto e ninguém recebe o alerta de novo (UX-71). Vazia, vale o Titulo.
	Chave string `json:"-"`
	// codigo é o código do problema no Sentry (sentry.go): a chave fica exata e o e-mail sai uma vez só.
	codigo string
	// regrediu: o Sentry diz que o problema tinha sido resolvido e voltou (avisa de novo mesmo sem termos visto a resolução).
	regrediu bool
}

type Saude struct {
	Nome   string `json:"nome"`
	Estado string `json:"estado" enum:"ok,atencao,critico,indisponivel"`
}

type PontoDia struct {
	Dia string `json:"dia"`
	N   int    `json:"n"`
}

type VisaoGeral struct {
	GeradoEm time.Time `json:"gerado_em"`
	Semaforo string    `json:"semaforo" enum:"verde,amarelo,vermelho"`
	Titulo   string    `json:"titulo"`
	Resumo   string    `json:"resumo"`
	Saude    []Saude   `json:"saude"`
	Empresas struct {
		Ativas    int `json:"ativas"`
		EmTeste   int `json:"em_teste"`
		Suspensas int `json:"suspensas"`
		Total     int `json:"total"`
	} `json:"empresas"`
	Cadastros struct {
		Hoje   int        `json:"hoje"`
		Dias7  int        `json:"dias_7"`
		Dias30 int        `json:"dias_30"`
		Serie  []PontoDia `json:"serie_30_dias"`
	} `json:"cadastros"`
	UsuariosAtivosHoje int `json:"usuarios_ativos_hoje"`
	Notas              struct {
		Hoje         int `json:"hoje"`
		Rejeitadas   int `json:"rejeitadas"`
		Contingencia int `json:"em_contingencia"`
	} `json:"notas"`
	Vendas struct {
		Hoje     int `json:"hoje"`
		Empresas int `json:"empresas"`
	} `json:"vendas"`
	Erros struct {
		Configurado bool `json:"configurado"`
		Abertos     int  `json:"abertos"`
	} `json:"erros"`
	IA struct {
		CustoHojeUSD   float64 `json:"custo_hoje_usd"`
		EmpresasNoTeto int     `json:"empresas_no_teto"`
	} `json:"ia"`
	Alertas []Alerta `json:"alertas"`

	// Só para a rotina de alertas (CD-18); não saem na resposta.
	sentryLido     bool         // todos os projetos do Sentry responderam
	sentryCompleto bool         // e vieram por inteiro (veja SentryEstado.completo)
	vencimentos    []Vencimento // para as regras de envio das datas (reenvio.go)
	problemas      []Alerta     // um por problema do Sentry: viram e-mail, não item da visão geral nem do resumo do dia
}

func (s *Service) VisaoGeral(ctx context.Context) (VisaoGeral, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return VisaoGeral{}, err
	}
	v, err := s.visaoGeral(ctx)
	if d.Papel != PapelDono { // CD-44: os prazos são da «Agenda de obrigações», que é só do dono
		v.Alertas = slices.DeleteFunc(v.Alertas, func(a Alerta) bool { return a.Area == areaChaves || a.Area == areaObrigacoes })
		v.resumirAlertas()
	}
	return v, err
}

func (s *Service) visaoGeral(ctx context.Context) (VisaoGeral, error) {
	v := VisaoGeral{GeradoEm: s.Now(), Saude: []Saude{}, Alertas: []Alerta{}}
	v.Cadastros.Serie = []PontoDia{}
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT
			count(*) FILTER (WHERE situacao = 'ativa')::int, count(*) FILTER (WHERE situacao = 'teste')::int, count(*) FILTER (WHERE situacao = 'suspensa')::int, count(*)::int,
			count(*) FILTER (WHERE created_at >= `+hojeSP+`)::int,
			count(*) FILTER (WHERE created_at >= now() - interval '7 days')::int,
			count(*) FILTER (WHERE created_at >= now() - interval '30 days')::int
			FROM app_console_tenants()`).Scan(&v.Empresas.Ativas, &v.Empresas.EmTeste, &v.Empresas.Suspensas, &v.Empresas.Total, &v.Cadastros.Hoje, &v.Cadastros.Dias7, &v.Cadastros.Dias30); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT to_char((created_at AT TIME ZONE 'America/Sao_Paulo')::date, 'YYYY-MM-DD'), count(*)::int FROM app_console_tenants()
			WHERE created_at >= now() - interval '31 days' GROUP BY 1`)
		if err != nil {
			return err
		}
		porDia := map[string]int{}
		for rows.Next() {
			var d string
			var n int
			if err := rows.Scan(&d, &n); err != nil {
				rows.Close()
				return err
			}
			porDia[d] = n
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		ref := v.GeradoEm.In(br.Local())
		for i := 29; i >= 0; i-- {
			k := ref.AddDate(0, 0, -i).Format("2006-01-02")
			v.Cadastros.Serie = append(v.Cadastros.Serie, PontoDia{Dia: k, N: porDia[k]})
		}
		if err := tx.QueryRow(ctx, `SELECT count(*)::int FROM users WHERE ultimo_login >= `+hojeSP).Scan(&v.UsuariosAtivosHoje); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `SELECT count(*)::int, count(DISTINCT tenant_id)::int FROM app_console_pedidos() WHERE etapa = 'venda' AND deleted_at IS NULL AND created_at >= `+hojeSP).Scan(&v.Vendas.Hoje, &v.Vendas.Empresas)
	})
	if err != nil {
		return v, err
	}
	estados := map[string]string{"API": "ok", "Banco": "ok"}
	var todos []Alerta
	if f, err := s.fiscal(ctx); err == nil {
		v.Notas.Hoje, v.Notas.Rejeitadas, v.Notas.Contingencia = f.NotasHoje, f.RejeitadasHoje, f.Contingencia
		todos = append(todos, f.Alertas...)
		estados["Fiscal"] = estadoDe(f.Alertas)
	} else {
		slog.ErrorContext(ctx, "console: visão geral, fiscal", "err", err)
		estados["Fiscal"] = "indisponivel"
	}
	if m, err := s.iaMensagens(ctx); err == nil {
		v.IA.CustoHojeUSD, v.IA.EmpresasNoTeto = m.CustoHojeUSD, len(m.NoTeto)
		todos = append(todos, m.Alertas...)
		estados["WhatsApp"] = "indisponivel"
		if m.WhatsApp.Configurado {
			estados["WhatsApp"] = "ok"
			if !m.WhatsApp.Conectado {
				estados["WhatsApp"] = "atencao"
			}
		}
	} else {
		slog.ErrorContext(ctx, "console: visão geral, IA", "err", err)
	}
	if vp, err := s.vps(ctx); err == nil {
		todos = append(todos, vp.Alertas...)
		v.vencimentos = vp.Vencimentos
		estados["VPS"] = estadoDe(vp.Alertas)
		if !vp.Agora.Disponivel && !vp.ConteineresDisponivel {
			estados["VPS"] = "indisponivel"
		}
	} else {
		slog.ErrorContext(ctx, "console: visão geral, VPS", "err", err)
		estados["VPS"] = "indisponivel"
	}
	todos = append(todos, s.alertasDominio()...)
	if b, err := s.banco(ctx); err == nil {
		todos = append(todos, b.Alertas...)
		estados["Backup"] = estadoDe(b.Alertas)
	} else {
		slog.ErrorContext(ctx, "console: visão geral, banco", "err", err)
		estados["Banco"] = "critico"
		estados["Backup"] = "indisponivel"
	}
	e, err := s.erros(ctx)
	if err == nil {
		v.Erros.Configurado = e.Sentry.Configurado
		v.Erros.Abertos = e.Sentry.total
		v.sentryLido, v.sentryCompleto = e.Sentry.Disponivel, e.Sentry.completo
		v.problemas = e.Sentry.porProblema
		todos = append(todos, e.alertas()...)
		if estadoDe(e.alertas()) == "critico" {
			estados["API"] = "critico"
		}
	}
	for _, n := range []string{"API", "Banco", "VPS", "Backup", "Fiscal", "WhatsApp"} {
		if est, ok := estados[n]; ok {
			v.Saude = append(v.Saude, Saude{Nome: n, Estado: est})
		}
	}
	todos = append(todos, s.alertasDePrazos(ctx)...)
	peso := map[string]int{"critico": 0, "atencao": 1, "info": 2}
	sort.SliceStable(todos, func(i, j int) bool { return peso[todos[i].Nivel] < peso[todos[j].Nivel] })
	v.Alertas = append(v.Alertas, todos...)
	v.resumirAlertas()
	return v, nil
}

// resumirAlertas monta o semáforo, o título e o resumo a partir dos alertas da resposta: quem recebe menos alertas não lê o
// título dos que ficaram de fora.
func (v *VisaoGeral) resumirAlertas() {
	var crit, aten int
	for _, a := range v.Alertas {
		switch a.Nivel {
		case "critico":
			crit++
		case "atencao":
			aten++
		}
	}
	switch {
	case crit > 0:
		v.Semaforo, v.Titulo = "vermelho", "Atenção imediata: "+texto.Plural(crit, "ponto crítico", "pontos críticos")
	case aten > 0:
		v.Semaforo, v.Titulo = "amarelo", "Atenção: "+texto.Plural(aten, "ponto pede", "pontos pedem")+" sua vista"
	default:
		v.Semaforo, v.Titulo = "verde", "Todos os serviços em funcionamento"
	}
	if len(v.Alertas) > 0 {
		v.Resumo = v.Alertas[0].Titulo + "."
		if len(v.Alertas) > 1 {
			v.Resumo += " " + v.Alertas[1].Titulo + "."
		}
	} else {
		v.Resumo = "Nenhum alerta pendente."
	}
}

func estadoDe(a []Alerta) string {
	est := "ok"
	for _, x := range a {
		if x.Nivel == "critico" {
			return "critico"
		}
		if x.Nivel == "atencao" {
			est = "atencao"
		}
	}
	return est
}
