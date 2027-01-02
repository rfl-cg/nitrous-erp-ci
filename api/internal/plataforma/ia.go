package plataforma

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"nitrous/api/internal/iagasto"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/rede"
	"nitrous/api/internal/platform/texto"
)

// ---------- IA e mensagens (CD-07) ----------

type IAEmpresa struct {
	EmpresaID uuid.UUID `json:"empresa_id"`
	Empresa   string    `json:"empresa"`
	CustoUSD  float64   `json:"custo_usd"`
	TetoUSD   float64   `json:"teto_usd"`
	Chamadas  int       `json:"chamadas"`
	NoTeto    bool      `json:"no_teto"`
}

type IADia struct {
	Dia      string  `json:"dia"`
	CustoUSD float64 `json:"custo_usd"`
}

type SaldoDeepSeek struct {
	Configurado   bool    `json:"configurado"`
	Disponivel    bool    `json:"disponivel"`
	Moeda         string  `json:"moeda,omitempty"`
	Saldo         float64 `json:"saldo,omitempty"`
	DiasRestantes *int    `json:"dias_restantes,omitempty" doc:"No ritmo médio dos últimos 7 dias; apenas quando a moeda é USD"`
}

type BrevoEstado struct {
	EnviadosHoje int        `json:"enviados_hoje"`
	Promocao     int        `json:"promocao"`
	Sistema      int        `json:"sistema"`
	Cota         int        `json:"cota_diaria"`
	Restante     int        `json:"restante"`
	Dias         []BrevoDia `json:"ultimos_7_dias"`
}

type BrevoDia struct {
	Dia      string `json:"dia"`
	Enviados int    `json:"enviados"`
}

type WhatsAppResumo struct {
	Configurado  bool   `json:"configurado" doc:"Há um provedor de WhatsApp registrado (WA-01)"`
	Conectado    bool   `json:"conectado"`
	Detalhe      string `json:"detalhe"`
	EnviadasHoje int    `json:"enviadas_hoje"`
	FalhasHoje   int    `json:"falhas_hoje"`
	Pendentes    int    `json:"pendentes"`
}

// TelegramResumo é a saúde do Telegram na Central: o bot da plataforma, os vínculos e os bots próprios das empresas (CON-11).
type TelegramResumo struct {
	Configurado        bool   `json:"configurado" doc:"Há bot da plataforma configurado neste ambiente"`
	Conectado          bool   `json:"conectado"`
	Bot                string `json:"bot"`
	WebhookOK          bool   `json:"webhook_ok"`
	Detalhe            string `json:"detalhe"`
	VinculosEquipe     int    `json:"vinculos_equipe"`
	VinculosClientes   int    `json:"vinculos_clientes"`
	EmpresasComVinculo int    `json:"empresas_com_vinculo"`
	BotsProprios       int    `json:"bots_proprios"`
	BotsComErro        int    `json:"bots_com_erro"`
	EnviadasHoje       int    `json:"enviadas_hoje"`
	FalhasHoje         int    `json:"falhas_hoje"`
	Pendentes          int    `json:"pendentes"`
}

type IAMensagens struct {
	CustoHojeUSD  float64        `json:"custo_hoje_usd"`
	Media7DiasUSD float64        `json:"media_7_dias_usd"`
	Empresas      []IAEmpresa    `json:"por_empresa" doc:"Hoje, as 12 de maior custo"`
	NoTeto        []IAEmpresa    `json:"no_teto"`
	PorDia        []IADia        `json:"por_dia" doc:"14 dias"`
	DeepSeek      SaldoDeepSeek  `json:"deepseek"`
	Email         BrevoEstado    `json:"email"`
	WhatsApp      WhatsAppResumo `json:"whatsapp"`
	Telegram      TelegramResumo `json:"telegram"`
	TetoPadraoUSD float64        `json:"teto_padrao_usd"`
	Alertas       []Alerta       `json:"alertas"`
}

func usd(micro int64) float64 { return float64(micro) / 1e6 }

func (s *Service) IAMensagens(ctx context.Context) (IAMensagens, error) {
	if _, err := s.Dono(ctx); err != nil {
		return IAMensagens{}, err
	}
	return s.iaMensagens(ctx)
}

func (s *Service) iaMensagens(ctx context.Context) (IAMensagens, error) {
	out := IAMensagens{Empresas: []IAEmpresa{}, NoTeto: []IAEmpresa{}, PorDia: []IADia{}, TetoPadraoUSD: 1, Alertas: []Alerta{}}
	out.Email.Dias = []BrevoDia{}
	out.Email.Cota = s.cfg.BrevoCota
	hoje := br.DataEm(s.Now())
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		// custo de hoje por empresa (ia_gastos.dia já é o dia de São Paulo); o teto vem de ia_config (padrão US$ 1)
		// o teto que vale é o menor entre o da empresa e o do sistema (CD-41); LEAST ignora o lado vazio
		rows, err := tx.Query(ctx, `SELECT g.tenant_id, t.nome, sum(g.custo_microusd)::bigint, count(*)::int, coalesce(c.teto_diario_microusd, 1000000), l.teto_diario_microusd,
				coalesce(sum(g.custo_microusd) FILTER (WHERE g.origem <> ALL($2)), 0)::bigint
			FROM app_console_ia_gastos() g JOIN app_console_tenants() t ON t.id = g.tenant_id LEFT JOIN app_console_ia_config() c ON c.tenant_id = g.tenant_id
			LEFT JOIN plataforma_ia_limites l ON l.empresa_id = g.tenant_id
			WHERE g.dia = $1::date AND g.estado = 'liquidado' GROUP BY g.tenant_id, t.nome, c.teto_diario_microusd, l.teto_diario_microusd ORDER BY 3 DESC`, hoje, iagasto.ForaDaCota)
		if err != nil {
			return err
		}
		var total int64
		for rows.Next() {
			var e IAEmpresa
			var custo, teto, daCota int64
			var sistema *int64
			if err := rows.Scan(&e.EmpresaID, &e.Empresa, &custo, &e.Chamadas, &teto, &sistema, &daCota); err != nil {
				rows.Close()
				return err
			}
			total += custo
			// o teto da empresa só conta o que é da cota dela; o do sistema, todo o gasto. Vale o menor na tela.
			noSistema := sistema != nil && custo >= *sistema
			e.NoTeto = noSistema || teto > 0 && daCota >= teto
			if sistema != nil && *sistema < teto {
				teto = *sistema
			}
			e.CustoUSD, e.TetoUSD = usd(custo), usd(teto)
			if e.NoTeto {
				out.NoTeto = append(out.NoTeto, e)
			}
			if len(out.Empresas) < 12 {
				out.Empresas = append(out.Empresas, e)
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		out.CustoHojeUSD = usd(total)

		dd, err := tx.Query(ctx, `SELECT to_char(dia, 'YYYY-MM-DD'), sum(custo_microusd)::bigint FROM app_console_ia_gastos()
			WHERE estado = 'liquidado' AND dia >= $1::date - 13 GROUP BY dia ORDER BY dia`, hoje)
		if err != nil {
			return err
		}
		mapa := map[string]int64{}
		for dd.Next() {
			var d string
			var c int64
			if err := dd.Scan(&d, &c); err != nil {
				dd.Close()
				return err
			}
			mapa[d] = c
		}
		dd.Close()
		if err := dd.Err(); err != nil {
			return err
		}
		ref := s.Now().In(br.Local())
		var soma7 int64
		for i := 13; i >= 0; i-- {
			k := ref.AddDate(0, 0, -i).Format("2006-01-02")
			out.PorDia = append(out.PorDia, IADia{Dia: k, CustoUSD: usd(mapa[k])})
			if i >= 1 && i <= 7 {
				soma7 += mapa[k]
			}
		}
		out.Media7DiasUSD = usd(soma7) / 7

		// e-mails: a cota diária da Brevo que o ERP já conta (promoção e sistema)
		bd, err := tx.Query(ctx, `SELECT to_char(dia, 'YYYY-MM-DD'), enviados_promocao, enviados_sistema FROM mk_cota_diaria WHERE dia >= $1::date - 6 ORDER BY dia`, hoje)
		if err != nil {
			return err
		}
		porDia := map[string]int{}
		for bd.Next() {
			var d string
			var p, si int
			if err := bd.Scan(&d, &p, &si); err != nil {
				bd.Close()
				return err
			}
			porDia[d] = p + si
			if d == hoje {
				out.Email.Promocao, out.Email.Sistema = p, si
			}
		}
		bd.Close()
		if err := bd.Err(); err != nil {
			return err
		}
		for i := 6; i >= 0; i-- {
			k := ref.AddDate(0, 0, -i).Format("2006-01-02")
			out.Email.Dias = append(out.Email.Dias, BrevoDia{Dia: k, Enviados: porDia[k]})
		}
		out.Email.EnviadosHoje = out.Email.Promocao + out.Email.Sistema
		if out.Email.Cota > 0 {
			out.Email.Restante = out.Email.Cota - out.Email.EnviadosHoje
			if out.Email.Restante < 0 {
				out.Email.Restante = 0
			}
		}

		// WhatsApp: a fila de mensagens de todas as empresas, só contagem por estado
		return tx.QueryRow(ctx, `SELECT
			count(*) FILTER (WHERE estado IN ('enviada', 'entregue', 'lida') AND atualizado_em >= `+hojeSP+`)::int,
			count(*) FILTER (WHERE estado = 'morta' AND atualizado_em >= `+hojeSP+`)::int,
			count(*) FILTER (WHERE estado IN ('pendente', 'em_andamento'))::int
			FROM app_console_msg_outbox() WHERE canal_tipo = 'whatsapp'`).Scan(&out.WhatsApp.EnviadasHoje, &out.WhatsApp.FalhasHoje, &out.WhatsApp.Pendentes)
	})
	if err != nil {
		return out, err
	}
	out.WhatsApp.Detalhe = "Não configurado: a integração com o WhatsApp (Evolution) ainda não está ativada."
	if s.WhatsApp != nil {
		out.WhatsApp.Configurado = true
		if st, err := s.WhatsApp.Status(ctx); err == nil {
			out.WhatsApp.Conectado, out.WhatsApp.Detalhe = st.Conectado, st.Detalhe
		} else {
			out.WhatsApp.Detalhe = "Sem resposta do provedor de WhatsApp."
		}
	}
	s.telegram(ctx, &out.Telegram)
	out.DeepSeek = s.saldoDeepSeek(ctx, out.Media7DiasUSD)
	out.Alertas = out.alertas()
	return out, nil
}

// telegram preenche o resumo do Telegram: só contagens (sem chat, sem nome) e a saúde do bot da plataforma.
func (s *Service) telegram(ctx context.Context, t *TelegramResumo) {
	t.Detalhe = "Não configurado: falta o token do bot da plataforma."
	_ = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		if _, err := db.Opcional(tx.QueryRow(ctx, `SELECT count(*) FILTER (WHERE tipo = 'equipe')::int, count(*) FILTER (WHERE tipo = 'cliente')::int, count(DISTINCT tenant_id)::int FROM app_console_telegram()`),
			&t.VinculosEquipe, &t.VinculosClientes, &t.EmpresasComVinculo); err != nil {
			return err
		}
		if _, err := db.Opcional(tx.QueryRow(ctx, `SELECT count(*)::int, count(*) FILTER (WHERE erro <> '')::int FROM app_console_telegram_bots()`), &t.BotsProprios, &t.BotsComErro); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `SELECT
			count(*) FILTER (WHERE estado IN ('enviada', 'entregue', 'lida') AND atualizado_em >= `+hojeSP+`)::int,
			count(*) FILTER (WHERE estado = 'morta' AND atualizado_em >= `+hojeSP+`)::int,
			count(*) FILTER (WHERE estado IN ('pendente', 'em_andamento'))::int
			FROM app_console_msg_outbox() WHERE canal_tipo = 'telegram'`).Scan(&t.EnviadasHoje, &t.FalhasHoje, &t.Pendentes)
	})
	if s.Telegram != nil {
		if st, err := s.Telegram.Status(ctx); err == nil {
			t.Configurado, t.Conectado, t.Bot, t.WebhookOK, t.Detalhe = st.Configurado, st.Conectado, st.Bot, st.WebhookOK, st.Detalhe
		} else {
			t.Detalhe = "Sem resposta do Telegram."
		}
	}
}

func (m IAMensagens) alertas() []Alerta {
	var a []Alerta
	if len(m.NoTeto) > 0 {
		detalhe := "O assistente delas é interrompido até amanhã."
		if len(m.NoTeto) == 1 {
			detalhe = "O assistente dela é interrompido até amanhã."
		}
		a = append(a, Alerta{Nivel: "info", Area: "ia", Titulo: texto.Plural(len(m.NoTeto), "empresa", "empresas") + " no teto de IA hoje", Chave: fmt.Sprintf("%d empresa(s) no teto de IA hoje", len(m.NoTeto)), Detalhe: detalhe})
	}
	if m.Email.Cota > 0 && m.Email.EnviadosHoje*100/m.Email.Cota >= 80 {
		a = append(a, Alerta{Nivel: "atencao", Area: "ia", Titulo: "Cota diária de e-mails da Brevo acima de 80%", Detalhe: fmt.Sprintf("%d de %d hoje.", m.Email.EnviadosHoje, m.Email.Cota)})
	}
	if m.WhatsApp.Configurado && !m.WhatsApp.Conectado {
		a = append(a, Alerta{Nivel: "atencao", Area: "ia", Titulo: "WhatsApp desconectado", Detalhe: "O envio de códigos passa a ser feito por e-mail."})
	}
	if m.Telegram.Configurado && (!m.Telegram.Conectado || !m.Telegram.WebhookOK) {
		a = append(a, Alerta{Nivel: "atencao", Area: "ia", Titulo: "Telegram com problema", Detalhe: m.Telegram.Detalhe})
	}
	if m.Telegram.BotsComErro > 0 {
		a = append(a, Alerta{Nivel: "info", Area: "ia", Titulo: fmt.Sprintf("%d bot(s) próprio(s) do Telegram com erro", m.Telegram.BotsComErro), Detalhe: "A empresa vê o motivo em Configurações › Canais de mensagem."})
	}
	if m.DeepSeek.DiasRestantes != nil && *m.DeepSeek.DiasRestantes <= 5 {
		a = append(a, Alerta{Nivel: "atencao", Area: "ia", Titulo: "Saldo da DeepSeek acaba em poucos dias", Detalhe: "cerca de " + texto.Plural(*m.DeepSeek.DiasRestantes, "dia", "dias") + " no ritmo atual."})
	}
	return a
}

type respSaldo struct {
	Disponivel bool `json:"is_available"`
	Infos      []struct {
		Moeda string `json:"currency"`
		Total string `json:"total_balance"`
	} `json:"balance_infos"`
}

// saldoDeepSeek consulta o saldo da conta (cache de 5 minutos). Sem chave, ou sem resposta, o console mostra «indisponível».
func (s *Service) saldoDeepSeek(ctx context.Context, mediaDia float64) SaldoDeepSeek {
	st := SaldoDeepSeek{}
	chave := s.deepseekKey
	if chave == "" {
		return st
	}
	st.Configurado = true
	s.mu.Lock()
	c := s.saldoCache
	s.mu.Unlock()
	if !c.em.IsZero() && s.Now().Sub(c.em) < validadeSentry {
		st = c.v
	} else {
		base := strings.TrimRight(s.deepseekURL, "/")
		if base == "" {
			base = "https://api.deepseek.com"
		}
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, base+"/user/balance", nil)
		req.Header.Set("Authorization", "Bearer "+chave)
		st = SaldoDeepSeek{Configurado: true}
		if res, err := s.httpCli.Do(req); err != nil {
			slog.WarnContext(ctx, "console: saldo da DeepSeek", "err", err)
		} else {
			func() {
				defer res.Body.Close()
				if res.StatusCode != 200 {
					return
				}
				var r respSaldo
				if rede.LerJSON(res.Body, 1<<16, &r) != nil || len(r.Infos) == 0 {
					return
				}
				st.Disponivel, st.Moeda = true, r.Infos[0].Moeda
				fmt.Sscanf(r.Infos[0].Total, "%f", &st.Saldo)
			}()
		}
		s.mu.Lock()
		s.saldoCache = cacheSaldo{em: s.Now(), v: st}
		s.mu.Unlock()
	}
	if st.Disponivel && st.Moeda == "USD" && mediaDia > 0 {
		d := int(st.Saldo / mediaDia)
		st.DiasRestantes = &d
	}
	return st
}

type cacheSaldo struct {
	em time.Time
	v  SaldoDeepSeek
}
