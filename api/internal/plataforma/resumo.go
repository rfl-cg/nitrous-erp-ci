package plataforma

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"nitrous/api/internal/platform/br"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/mail"
	"nitrous/api/internal/platform/texto"
)

// ---------- Resumo diário e alertas (CD-18) ----------
// Todo dia, na hora escolhida (horário de Brasília), o console manda ao dono um resumo por e-mail: cadastros, vendas, notas, erros, custo de IA,
// o que vence e as filas com erro. Os alertas (crítico e atenção) saem na hora, no máximo uma vez por janela (6 h crítico, 24 h atenção) e de
// novo quando voltam depois de resolvidos. O WhatsApp fica para quando a integração do atendente (WA-01) existir: aqui só há e-mail.

type ConfigResumo struct {
	Ativo   bool `json:"ativo" doc:"Mandar o resumo diário por e-mail"`
	Hora    int  `json:"hora" minimum:"0" maximum:"23" doc:"Hora do envio, no horário de Brasília"`
	Alertas bool `json:"alertas" doc:"Mandar alertas na hora (VPS, disco, backup, certificados, WhatsApp, filas)"`
}

type AlertaEnviado struct {
	Nivel       string     `json:"nivel"`
	Area        string     `json:"area"`
	Titulo      string     `json:"titulo"`
	PrimeiroEm  time.Time  `json:"primeiro_em"`
	UltimoEnvio time.Time  `json:"ultimo_envio"`
	Envios      int        `json:"envios"`
	ResolvidoEm *time.Time `json:"resolvido_em,omitempty"`
}

type ResumoEstado struct {
	Config        ConfigResumo    `json:"config"`
	UltimoEnvioEm *time.Time      `json:"ultimo_envio_em,omitempty"`
	Destinatarios []string        `json:"destinatarios" doc:"Os donos da plataforma (NITROUS_ADMIN_PRODUTO_EMAILS)"`
	EmailAtivo    bool            `json:"email_ativo"`
	WhatsApp      string          `json:"whatsapp" doc:"Situação do canal de WhatsApp para o resumo"`
	Alertas       []AlertaEnviado `json:"alertas_recentes"`
}

type ResumoEntrada struct {
	Config ConfigResumo `json:"config"`
	Motivo string       `json:"motivo" minLength:"10" maxLength:"300"`
}

type EnviarResumoEntrada struct {
	Motivo string `json:"motivo" minLength:"10" maxLength:"300"`
}

type EnviarResumoSaida struct {
	Enviado bool   `json:"enviado"`
	Para    string `json:"para"`
	Aviso   string `json:"aviso,omitempty"`
}

func (s *Service) configResumo(ctx context.Context, tx pgx.Tx) (ConfigResumo, *time.Time, error) {
	cfgs, err := s.configs(ctx, tx)
	if err != nil {
		return ConfigResumo{}, nil, err
	}
	c := ConfigResumo{Hora: 8, Alertas: true}
	if v := cfgs["resumo"]; v != "" {
		_ = json.Unmarshal([]byte(v), &c)
	}
	if c.Hora < 0 || c.Hora > 23 {
		c.Hora = 8
	}
	var ult *time.Time
	if t, e := time.Parse(time.RFC3339, cfgs["resumo_ultimo"]); e == nil {
		ult = &t
	}
	return c, ult, nil
}

func (s *Service) emailAtivo() bool { return s.mail != nil && s.mail.Ativo() }

func (s *Service) Resumo(ctx context.Context) (ResumoEstado, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return ResumoEstado{}, err
	}
	out := ResumoEstado{Destinatarios: append([]string{}, s.donos...), EmailAtivo: s.emailAtivo(), Alertas: []AlertaEnviado{},
		WhatsApp: "Aguardando a integração do atendente (WA-01): por enquanto só e-mail."}
	if s.WhatsApp != nil {
		out.WhatsApp = "Conectado à Evolution, mas o envio do resumo por WhatsApp ainda não foi ligado: por enquanto só e-mail."
	}
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		c, ult, err := s.configResumo(ctx, tx)
		if err != nil {
			return err
		}
		out.Config, out.UltimoEnvioEm = c, ult
		rows, err := tx.Query(ctx, `SELECT nivel, area, titulo, primeiro_em, ultimo_envio, envios, resolvido_em FROM plataforma_alertas ORDER BY ultimo_envio DESC LIMIT 20`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var a AlertaEnviado
			if err := rows.Scan(&a.Nivel, &a.Area, &a.Titulo, &a.PrimeiroEm, &a.UltimoEnvio, &a.Envios, &a.ResolvidoEm); err != nil {
				return err
			}
			out.Alertas = append(out.Alertas, a)
		}
		return rows.Err()
	})
	if err != nil {
		return out, err
	}
	s.auditarLeitura(ctx, d, "resumo")
	return out, nil
}

func (s *Service) SalvarResumo(ctx context.Context, in ResumoEntrada) (ResumoEstado, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return ResumoEstado{}, err
	}
	motivo, err := motivoObrigatorio(in.Motivo)
	if err != nil {
		return ResumoEstado{}, err
	}
	if in.Config.Hora < 0 || in.Config.Hora > 23 {
		return ResumoEstado{}, apperr.Invalid(map[string]string{"hora": "Escolha uma hora de 0 a 23."})
	}
	b, _ := json.Marshal(in.Config)
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		antes, _, err := s.configResumo(ctx, tx)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO plataforma_config (chave, valor) VALUES ('resumo', $1) ON CONFLICT (chave) DO UPDATE SET valor = EXCLUDED.valor, atualizado_em = now()`, string(b)); err != nil {
			return err
		}
		return s.auditarTx(ctx, tx, d, Acao{Nome: "config.resumo", AlvoTipo: "config", AlvoNome: "resumo", Motivo: motivo, Dados: map[string]any{"antes": antes, "depois": in.Config}})
	})
	if err != nil {
		return ResumoEstado{}, err
	}
	return s.Resumo(ctx)
}

// EnviarResumoAgora manda o resumo só para quem pediu (para conferir o texto e o canal), sem mexer no controle do envio diário.
func (s *Service) EnviarResumoAgora(ctx context.Context, in EnviarResumoEntrada) (EnviarResumoSaida, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return EnviarResumoSaida{}, err
	}
	motivo, err := motivoObrigatorio(in.Motivo)
	if err != nil {
		return EnviarResumoSaida{}, err
	}
	out := EnviarResumoSaida{Para: d.Email}
	if !s.emailAtivo() {
		out.Aviso = "O envio de e-mail não está configurado neste ambiente."
	} else {
		assunto, corpo, err := s.montarResumo(ctx)
		if err != nil {
			return out, err
		}
		if err := s.enviar(ctx, d.Email, assunto, corpo); err != nil {
			return out, apperr.Conflict("Não foi possível enviar o e-mail agora. Tente de novo em instantes.")
		}
		out.Enviado = true
	}
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		return s.auditarTx(ctx, tx, d, Acao{Nome: "resumo.enviar", AlvoTipo: "config", AlvoNome: "resumo", Motivo: motivo, Dados: map[string]any{"enviado": out.Enviado}})
	})
	return out, err
}

func (s *Service) enviar(ctx context.Context, para, assunto, corpo string) error {
	c, cancela := context.WithTimeout(ctx, 30*time.Second)
	defer cancela()
	return s.mail.Enviar(c, mail.Msg{Para: para, Assunto: assunto, Corpo: corpo})
}

func (s *Service) montarResumo(ctx context.Context) (assunto, corpo string, err error) {
	v, err := s.visaoGeral(ctx)
	if err != nil {
		return "", "", err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Resumo do Nitrous em %s\n\n%s\n%s\n\n", br.DataBRDe(s.Now().In(br.Local())), v.Titulo, v.Resumo)
	fmt.Fprintf(&b, "Empresas: %d ativas, %d em teste, %d suspensas\n", v.Empresas.Ativas, v.Empresas.EmTeste, v.Empresas.Suspensas)
	fmt.Fprintf(&b, "Cadastros: %d hoje, %d em 7 dias, %d em 30 dias\n", v.Cadastros.Hoje, v.Cadastros.Dias7, v.Cadastros.Dias30)
	fmt.Fprintf(&b, "Usuários que entraram hoje: %d\n", v.UsuariosAtivosHoje)
	fmt.Fprintf(&b, "Vendas hoje: %d em %s\n", v.Vendas.Hoje, texto.Plural(v.Vendas.Empresas, "empresa", "empresas"))
	fmt.Fprintf(&b, "Notas hoje: %d (rejeitadas: %d, em contingência: %d)\n", v.Notas.Hoje, v.Notas.Rejeitadas, v.Notas.Contingencia)
	if v.Erros.Configurado {
		fmt.Fprintf(&b, "Erros abertos no Sentry: %d\n", v.Erros.Abertos)
	}
	fmt.Fprintf(&b, "Custo de IA hoje: US$ %.2f (empresas no teto: %d)\n", v.IA.CustoHojeUSD, v.IA.EmpresasNoTeto)
	b.WriteString("Receita do SaaS: aguardando a cobrança das assinaturas (P-03).\n")
	if f, e := s.filas(ctx); e == nil {
		fmt.Fprintf(&b, "Filas: %d esperando, %d com erro\n", f.Pendentes, f.ComErro)
		v.Alertas = append(v.Alertas, f.Alertas...)
	}
	if vp, e := s.vps(ctx); e == nil {
		if venc := linhasVencimento(vp.Vencimentos); len(venc) > 0 {
			b.WriteString("\nVence nos próximos 30 dias:\n- " + strings.Join(venc, "\n- ") + "\n")
		}
	}
	if len(v.Alertas) > 0 {
		b.WriteString("\nAlertas pendentes:\n")
		for _, a := range v.Alertas {
			fmt.Fprintf(&b, "- [%s] %s\n", a.Nivel, a.Titulo)
		}
	}
	b.WriteString("\nAbra o console para ver os detalhes. Este e-mail traz só números do dia, nunca dados dos clientes das empresas.\n")
	return "Resumo diário do Nitrous · " + v.Titulo, b.String(), nil
}

// linhasVencimento são os itens de «Vence nos próximos 30 dias» do e-mail diário; o que já passou sai «vencido», nunca «em -1 dia».
func linhasVencimento(vs []Vencimento) []string {
	var out []string
	for _, x := range vs {
		switch {
		case x.Dias == nil || *x.Dias > 30:
		case *x.Dias < 0:
			out = append(out, x.Titulo+" vencido")
		default:
			out = append(out, x.Titulo+" em "+texto.Plural(*x.Dias, "dia", "dias"))
		}
	}
	return out
}

// ---------- A rotina (chamada pelo relógio do console, uma vez por minuto) ----------

const (
	janelaAlertaCritico = 6 * time.Hour
	janelaAlertaAtencao = 24 * time.Hour
	passoAlertas        = 5 * time.Minute
)

// Avisar roda a rotina: o resumo do dia (se já passou da hora e ainda não saiu hoje) e os alertas novos (no máximo a cada 5 minutos).
// Sem e-mail configurado não faz nada e não marca nada como enviado.
func (s *Service) Avisar(ctx context.Context) error {
	if !s.emailAtivo() || len(s.donos) == 0 {
		return nil
	}
	s.mu.Lock()
	if s.avisando {
		s.mu.Unlock()
		return nil
	}
	s.avisando = true
	s.mu.Unlock()
	defer func() { s.mu.Lock(); s.avisando = false; s.mu.Unlock() }()

	var cfg ConfigResumo
	var ult *time.Time
	if err := s.db.SysTx(ctx, func(tx pgx.Tx) (e error) { cfg, ult, e = s.configResumo(ctx, tx); return }); err != nil {
		return err
	}
	agora := s.Now()
	if cfg.Ativo {
		local := agora.In(br.Local())
		hoje := local.Format("2006-01-02")
		if local.Hour() >= cfg.Hora && (ult == nil || ult.In(br.Local()).Format("2006-01-02") != hoje) {
			assunto, corpo, err := s.montarResumo(ctx)
			if err != nil {
				return err
			}
			// grava antes de enviar: se o e-mail falhar, não repete o dia inteiro a cada minuto (o dono pede um novo por «Enviar agora»)
			if err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
				_, e := tx.Exec(ctx, `INSERT INTO plataforma_config (chave, valor) VALUES ('resumo_ultimo', $1) ON CONFLICT (chave) DO UPDATE SET valor = EXCLUDED.valor, atualizado_em = now()`, agora.UTC().Format(time.RFC3339))
				return e
			}); err != nil {
				return err
			}
			for _, para := range s.donos {
				if err := s.enviar(ctx, para, assunto, corpo); err != nil {
					slog.Error("console: resumo diário", "err", err)
				}
			}
		}
	}
	if !cfg.Alertas {
		return nil
	}
	s.mu.Lock()
	if !s.alertasEm.IsZero() && agora.Sub(s.alertasEm) < passoAlertas {
		s.mu.Unlock()
		return nil
	}
	s.alertasEm = agora
	s.mu.Unlock()
	return s.enviarAlertas(ctx)
}

// chaveAlerta identifica o alerta pela área e pelo título sem os números: a contagem muda de uma rodada para a outra
// («3 item(ns) com erro» → «4 item(ns)...») e não pode virar um alerta novo nem reenviar o e-mail. A contagem fica só no texto.
var digitosAlerta = regexp.MustCompile(`\d+`)

func chaveAlerta(a Alerta) string {
	return a.Area + "|" + digitosAlerta.ReplaceAllString(cmp.Or(a.Chave, a.Titulo), "#")
}

func (s *Service) enviarAlertas(ctx context.Context) error {
	v, err := s.visaoGeral(ctx)
	if err != nil {
		return err
	}
	todos := v.Alertas
	if f, e := s.filas(ctx); e == nil {
		todos = append(todos, f.Alertas...)
	}
	agora := s.Now()
	var novos []Alerta
	atuais := map[string]bool{}
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT chave, ultimo_envio, resolvido_em FROM plataforma_alertas`)
		if err != nil {
			return err
		}
		type reg struct {
			ult time.Time
			res bool
		}
		vistos := map[string]reg{}
		for rows.Next() {
			var k string
			var r reg
			var res *time.Time
			if err := rows.Scan(&k, &r.ult, &res); err != nil {
				rows.Close()
				return err
			}
			r.res = res != nil
			vistos[k] = r
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for _, a := range todos {
			if a.Nivel != "critico" && a.Nivel != "atencao" {
				continue
			}
			k := chaveAlerta(a)
			if atuais[k] {
				continue
			}
			atuais[k] = true
			janela := janelaAlertaAtencao
			if a.Nivel == "critico" {
				janela = janelaAlertaCritico
			}
			if r, ok := vistos[k]; ok && !r.res && agora.Sub(r.ult) < janela {
				continue
			}
			novos = append(novos, a)
		}
		// o que já não aparece foi resolvido: se voltar, avisa de novo na hora
		for _, k := range slices.Sorted(maps.Keys(vistos)) { // ordem fixa: os UPDATEs saem sempre na mesma ordem (ROB-80)
			if !atuais[k] && !vistos[k].res {
				if _, err := tx.Exec(ctx, `UPDATE plataforma_alertas SET resolvido_em = now() WHERE chave = $1`, k); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil || len(novos) == 0 {
		return err
	}
	var b strings.Builder
	b.WriteString("O console do Nitrous detectou:\n\n")
	for _, a := range novos {
		fmt.Fprintf(&b, "[%s] %s\n    %s\n\n", strings.ToUpper(a.Nivel), a.Titulo, a.Detalhe)
	}
	b.WriteString("Abra o console para ver os detalhes. Cada alerta se repete só depois de 6 horas (crítico) ou 24 horas (atenção), a menos que seja resolvido e volte.\n")
	assunto := "Alerta do Nitrous: " + novos[0].Titulo
	if novos[0].Nivel == "critico" {
		assunto = "[CRÍTICO] " + novos[0].Titulo
	}
	enviado := false
	for _, para := range s.donos {
		if err := s.enviar(ctx, para, assunto, b.String()); err != nil {
			slog.Error("console: alerta por e-mail", "err", err)
			continue
		}
		enviado = true
	}
	if !enviado {
		return nil
	}
	return s.db.SysTx(ctx, func(tx pgx.Tx) error {
		for _, a := range novos {
			if _, err := tx.Exec(ctx, `INSERT INTO plataforma_alertas (chave, nivel, area, titulo, primeiro_em, ultimo_envio) VALUES ($1,$2,$3,$4,now(),now())
				ON CONFLICT (chave) DO UPDATE SET nivel = EXCLUDED.nivel, titulo = EXCLUDED.titulo, ultimo_envio = now(), envios = plataforma_alertas.envios + 1,
				primeiro_em = CASE WHEN plataforma_alertas.resolvido_em IS NOT NULL THEN now() ELSE plataforma_alertas.primeiro_em END, resolvido_em = NULL`,
				chaveAlerta(a), a.Nivel, a.Area, a.Titulo); err != nil {
				return err
			}
		}
		return nil
	})
}

// ResetarPassoAlertas deixa a rotina conferir os alertas já na próxima chamada de Avisar (os testes não esperam 5 minutos).
func (s *Service) ResetarPassoAlertas() {
	s.mu.Lock()
	s.alertasEm = time.Time{}
	s.mu.Unlock()
}
