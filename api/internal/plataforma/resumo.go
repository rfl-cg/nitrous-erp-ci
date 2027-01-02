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
// o que vence e as filas com erro. Os alertas (crítico e atenção) saem na hora e, abertos, repetem cada vez mais espaçados (reenvio.go).
// O resumo e estes alertas saem só por e-mail; a notificação no telefone e o WhatsApp são dos alertas.go (CD-43).

type ConfigResumo struct {
	Ativo   bool `json:"ativo" doc:"Enviar o resumo diário por e-mail"`
	Hora    int  `json:"hora" minimum:"0" maximum:"23" doc:"Hora do envio, no horário de Brasília"`
	Alertas bool `json:"alertas" doc:"Enviar alertas imediatamente (erros, VPS, disco, backup, certificados, WhatsApp, filas)"`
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
		WhatsApp: "O resumo diário é enviado somente por e-mail."}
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
			return out, apperr.Conflict("Não foi possível enviar o e-mail agora. Tente novamente em instantes.")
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
	b.WriteString("Receita do SaaS: aguardando a cobrança das assinaturas.\n")
	if f, e := s.filas(ctx); e == nil {
		fmt.Fprintf(&b, "Filas: %d aguardando, %d com erro\n", f.Pendentes, f.ComErro)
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
	b.WriteString("\nAbra o console para ver os detalhes. Este e-mail contém apenas números do dia, nunca dados dos clientes das empresas.\n")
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
	// passoAlertas: com a leitura do Sentry sempre fresca na rodada, um erro novo chega ao e-mail em até uns 5 minutos.
	passoAlertas = 4 * time.Minute
	// problemasNoEmail: acima disso os problemas do Sentry viram uma contagem, para uma leva virar um e-mail só.
	problemasNoEmail = 5
)

// Avisar roda a rotina: o resumo do dia (se já passou da hora e ainda não saiu hoje) e os alertas novos (no máximo a cada 5 minutos).
// Sem e-mail configurado não faz nada e não marca nada como enviado.
func (s *Service) Avisar(ctx context.Context) error {
	// CD-47: a regra de issue para erro novo não depende de e-mail nem dos alertas
	defer func() { // depois dos e-mails: o GitHub lento não atrasa os avisos
		if err := s.abrirIssuesDoSentry(ctx); err != nil {
			slog.WarnContext(ctx, "console: issues do Sentry", "err", err)
		}
	}()
	// REG-07: os padrões fora do comum também não dependem de e-mail. Roda depois do e-mail, com a leitura do Sentry já feita.
	defer func() {
		if err := s.detectarAlertas(ctx); err != nil {
			slog.WarnContext(ctx, "console: alertas", "err", err)
		}
	}()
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
					slog.ErrorContext(ctx, "console: resumo diário", "err", err)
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
	if a.codigo != "" { // o código do Sentry tem número e é a identidade do problema: entra inteiro
		return "erros|sentry:" + a.codigo
	}
	return a.Area + "|" + digitosAlerta.ReplaceAllString(cmp.Or(a.Chave, a.Titulo), "#")
}

type alertaNovo struct {
	Alerta
	data     bool // é de uma data que o dono informa (muda o «como parar»)
	recomeca bool // episódio novo: a contagem de envios e o começo recomeçam
}

func (s *Service) enviarAlertas(ctx context.Context) error {
	s.expirarSentry()
	v, err := s.visaoGeral(ctx)
	if err != nil {
		return err
	}
	todos := append(slices.Clip(v.Alertas), v.problemas...)
	if f, e := s.filas(ctx); e == nil {
		todos = append(todos, f.Alertas...)
	}
	agora := s.Now()
	var novos []alertaNovo
	atuais := map[string]bool{}
	dominioEncerrado := s.alertaDoDominioEncerrado()
	_, registroPendente := s.registroAutomatico()
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT chave, nivel, primeiro_em, ultimo_envio, resolvido_em, regredido FROM plataforma_alertas`)
		if err != nil {
			return err
		}
		vistos := map[string]*registroAlerta{}
		for rows.Next() {
			var k string
			r := &registroAlerta{}
			var res *time.Time
			if err := rows.Scan(&k, &r.nivel, &r.primeiro, &r.ultimo, &res, &r.regredido); err != nil {
				rows.Close()
				return err
			}
			r.resolvido = res != nil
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
			r := vistos[k]
			n := alertaNovo{Alerta: a, recomeca: r == nil || r.resolvido || nivelPeso(a.Nivel) > nivelPeso(r.nivel)}
			var enviar bool
			if venc, ok := dataDoAlerta(a, v.vencimentos); ok {
				var fim bool
				enviar, fim = deveEnviarData(a, venc, vistos, k, agora)
				n.data = true
				if fim {
					n.Detalhe += ". Confirme a data no console: este é o último aviso."
				}
			} else {
				enviar = deveEnviar(a, r, agora)
			}
			if enviar {
				novos = append(novos, n)
			} else if r != nil && r.regredido && !a.regrediu && a.codigo != "" {
				// deixou de ser «regredido»: a próxima regressão volta a avisar
				if _, err := tx.Exec(ctx, `UPDATE plataforma_alertas SET regredido = false WHERE chave = $1`, k); err != nil {
					return err
				}
			}
		}
		// o que já não aparece foi resolvido: se voltar, avisa de novo na hora. Falta por falha ou por limite não é solução: um problema
		// do Sentry só conta como resolvido com a leitura inteira, e a leitura parada só com todos os projetos respondendo.
		for _, k := range slices.Sorted(maps.Keys(vistos)) { // ordem fixa: os UPDATEs saem sempre na mesma ordem (ROB-80)
			if atuais[k] || vistos[k].resolvido || (strings.HasPrefix(k, "erros|sentry:") && !v.sentryCompleto) || (k == "erros|sentry-leitura" && !v.sentryLido) ||
				(strings.HasPrefix(k, areaDoDominio+"|") && !dominioEncerrado(k)) || (registroPendente && strings.HasPrefix(k, "vps|Domínio venc")) {
				continue
			}
			if _, err := tx.Exec(ctx, `UPDATE plataforma_alertas SET resolvido_em = $2 WHERE chave = $1`, k, agora); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil || len(novos) == 0 {
		return err
	}
	assunto, corpo := s.textoAlertas(novos)
	enviado := false
	for _, para := range s.donos {
		if err := s.enviar(ctx, para, assunto, corpo); err != nil {
			slog.ErrorContext(ctx, "console: alerta por e-mail", "err", err)
			continue
		}
		enviado = true
	}
	if !enviado {
		return nil
	}
	return s.db.SysTx(ctx, func(tx pgx.Tx) error {
		for _, a := range novos {
			if _, err := tx.Exec(ctx, `INSERT INTO plataforma_alertas (chave, nivel, area, titulo, primeiro_em, ultimo_envio, regredido) VALUES ($1,$2,$3,$4,$5,$5,$7)
				ON CONFLICT (chave) DO UPDATE SET nivel = EXCLUDED.nivel, titulo = EXCLUDED.titulo, ultimo_envio = EXCLUDED.ultimo_envio,
				envios = CASE WHEN $6 THEN 1 ELSE plataforma_alertas.envios + 1 END,
				primeiro_em = CASE WHEN $6 THEN EXCLUDED.primeiro_em ELSE plataforma_alertas.primeiro_em END, resolvido_em = NULL, regredido = EXCLUDED.regredido`,
				chaveAlerta(a.Alerta), a.Nivel, a.Area, a.Titulo, agora, a.recomeca, a.regrediu); err != nil {
				return err
			}
		}
		return nil
	})
}

// textoAlertas monta o e-mail. Muitos problemas novos do Sentry de uma vez: os primeiros aparecem e o resto vira contagem.
func (s *Service) textoAlertas(novos []alertaNovo) (assunto, corpo string) {
	var b strings.Builder
	b.WriteString("O console do Nitrous detectou:\n\n")
	problemas := 0
	for _, a := range novos {
		if a.codigo != "" {
			if problemas++; problemas > problemasNoEmail {
				continue
			}
		}
		fmt.Fprintf(&b, "[%s] %s\n    %s\n    Para encerrar: %s\n\n", strings.ToUpper(a.Nivel), a.Titulo, a.Detalhe, s.comoParar(a.Alerta, a.data))
	}
	if resto := problemas - problemasNoEmail; resto > 0 {
		fmt.Fprintf(&b, "E mais %s no Sentry. Veja no console, em «Erros e desempenho», ou no próprio Sentry.\n\n", texto.Plural(resto, "problema novo", "problemas novos"))
	}
	b.WriteString("Avisos em aberto são reenviados em intervalos crescentes (1 dia, 3 dias e depois 7 dias; queda de serviço, a cada 6 horas no primeiro dia) " +
		"e imediatamente se piorar ou voltar após resolvido. Para desativar todos: console, «Alertas e resumo diário».\n")
	assunto = "Alerta do Nitrous: " + novos[0].Titulo
	switch {
	case novos[0].Nivel == "critico":
		assunto = "[CRÍTICO] " + novos[0].Titulo
	case problemas > problemasNoEmail:
		assunto = "Alerta do Nitrous: " + texto.Plural(problemas, "problema novo", "problemas novos") + " no Sentry"
	}
	return assunto, b.String()
}

// ResetarPassoAlertas deixa a rotina conferir os alertas já na próxima chamada de Avisar (os testes não esperam 5 minutos).
func (s *Service) ResetarPassoAlertas() {
	s.mu.Lock()
	s.alertasEm, s.detectadoEm = time.Time{}, time.Time{}
	s.mu.Unlock()
}

// EsquecerLeituraSentry descarta o que está em memória sobre o Sentry, como num reinício do servidor (testes).
func (s *Service) EsquecerLeituraSentry() {
	s.mu.Lock()
	s.sentry = nil
	s.mu.Unlock()
}
