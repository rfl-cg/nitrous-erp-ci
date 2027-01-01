package notificacoes

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/jobs"
	"nitrous/api/internal/platform/mail"
	"nitrous/api/internal/platform/observ"
	"nitrous/api/internal/platform/ordem"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/storage"
)

// NOT-04: entrega dos avisos do sino por e-mail, por pessoa. Três escolhas por tipo de aviso: nunca (padrão), na hora e resumo diário.
// Só vai para o endereço confirmado da conta. «Na hora»: GravarAvisoTx marca o aviso (email_pendente) na transação do fato e o job
// abaixo o envia logo depois do commit (caixa de saída: o SMTP nunca roda dentro da transação). Resumo: um e-mail por pessoa e dia,
// às 08:00 de Brasília, com os não lidos do dia anterior; usuario_notificacao_envios é a chave que impede o reenvio após reinício.
const (
	EmailNunca  = "nunca"
	EmailNaHora = "na_hora"
	EmailResumo = "resumo"

	horaDoResumo   = 8
	intervaloEmail = time.Minute
	atrasoEmail    = 45 * time.Second
	lotePendentes  = 200
	// validadePendente: aviso «na hora» que não saiu em um dia (SMTP fora do ar) deixa de ser enviado; o sino continua com ele.
	validadePendente = 24 * time.Hour
	// maxTentativas: erro permanente do SMTP não é repetido para sempre. O aviso «na hora» desiste na 5ª falha (uma por minuto);
	// o resumo tenta até 3 vezes no dia, com 2 horas entre elas.
	maxTentativas   = 5
	maxTentativasRe = 3
	esperaResumo    = 2 * time.Hour
	// diasGuardaEnvios: o registro dos resumos enviados (usuario_notificacao_envios) é apagado depois de 90 dias.
	diasGuardaEnvios = 90
)

// ModoEmailValido diz se é uma das escolhas de entrega por e-mail (modo da preferência de aviso, não endereço: o endereço é
// validado por texto.EmailValido).
func ModoEmailValido(v string) bool { return v == EmailNunca || v == EmailNaHora || v == EmailResumo }

// ComEmail liga o envio por e-mail dos avisos: o remetente (o Roteador resolve o SMTP próprio da empresa ou o da plataforma), o endereço
// do app para os links e o armazenamento da logomarca.
func (s *Service) ComEmail(m mail.Sender, appURL string, st storage.Storage) *Service {
	s.mail, s.appURL, s.st = m, strings.TrimRight(appURL, "/"), st
	return s
}

// Iniciar liga o job do e-mail: um tick por minuto, que envia os avisos «na hora» pendentes e, depois das 08:00, os resumos do dia.
func (s *Service) Iniciar(ctx context.Context) <-chan struct{} {
	return jobs.Periodica(ctx, jobs.Rotina{Rotulo: "notificacoes: e-mail", Monitor: observ.MonitorIntervalo("notificacoes-email", intervaloEmail, 3, 10), AtrasoInicial: atrasoEmail, Intervalo: intervaloEmail}, func(ctx context.Context) error {
		return s.RodarEmail(ctx, time.Now())
	})
}

// RodarEmail faz uma rodada em todas as empresas que têm algo por enviar. O papel nitrous_sys só descobre quais são (migration 1350);
// o resto é lido sob RLS, no contexto de cada empresa. O erro de uma não para as outras.
func (s *Service) RodarEmail(ctx context.Context, agora time.Time) error {
	if s.mail == nil {
		return nil
	}
	if err := s.expurgarEnvios(ctx); err != nil {
		slog.ErrorContext(ctx, "notificacoes: expurgo dos envios", "err", err)
	}
	q := `SELECT tenant_id FROM notificacoes WHERE email_pendente`
	if agora.In(br.Fuso).Hour() >= horaDoResumo { // antes das 08:00 nenhum resumo sai: não acorda as empresas à toa
		q += ` UNION SELECT tenant_id FROM notificacao_preferencias WHERE email = 'resumo'`
	}
	rows, err := s.db.Sys.Query(ctx, q)
	if err != nil {
		return err
	}
	empresas, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return err
	}
	var primeiro error
	for _, id := range empresas {
		c := authctx.With(ctx, authctx.Principal{TenantID: id, Nome: "Avisos por e-mail", Tipo: "sistema", Canal: "agendador"})
		if err := s.rodarEmpresaEmail(c, agora); err != nil {
			slog.ErrorContext(c, "notificacoes: e-mail da empresa", "tenant", id, "err", err)
			if primeiro == nil {
				primeiro = err
			}
		}
	}
	return primeiro
}

// expurgarEnvios apaga, entre empresas, os registros de resumo com mais de 90 dias (nitrous_sys: lê só a data).
func (s *Service) expurgarEnvios(ctx context.Context) error {
	return s.db.SysTx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `DELETE FROM usuario_notificacao_envios WHERE dia < current_date - $1::int`, diasGuardaEnvios)
		return err
	})
}

func (s *Service) rodarEmpresaEmail(ctx context.Context, agora time.Time) error {
	envio, err := mail.Preparar(ctx, s.mail)
	if err != nil {
		return err
	}
	if envio == nil || !envio.Ativo() {
		// Sem por onde enviar: os avisos «na hora» pendentes não têm mais o que esperar; sem isto a empresa voltaria a cada minuto.
		return s.db.Tx(ctx, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `UPDATE notificacoes SET email_pendente = false WHERE email_pendente`)
			return err
		})
	}
	err = s.enviarNaHora(ctx, envio)
	if e := s.enviarResumos(ctx, envio, agora); err == nil {
		err = e
	}
	return err
}

type destinoEmail struct {
	user  uuid.UUID
	email string
}

// escopoPessoa monta o escopo do sino de uma pessoa fora de uma requisição dela, com o acesso de hoje (perms.ComoPessoa: permissões com as
// camadas e lojas): o mesmo filtro (escopo) do sino e do resumo, e agora também do «na hora». Devolve o contexto com a pessoa, a condição e
// os argumentos (n.user_id = $1, n.aviso = ANY($2) e, se restrita, a loja em $3). Quem não existe mais ou foi desativado não tem escopo.
func escopoPessoa(ctx context.Context, tx pgx.Tx, user uuid.UUID) (context.Context, []string, []any, error) {
	cp, ok, err := perms.ComoPessoa(ctx, tx, user)
	if err != nil {
		return ctx, nil, nil, err
	}
	if !ok {
		return ctx, []string{"false"}, nil, nil
	}
	onde, args, err := escopo(cp, tx, authctx.Atual(cp), user)
	return cp, onde, args, err
}

// montar é o molde das duas mensagens (na hora e resumo): aviso com descadastro, rodapé e, com uma loja só, a logomarca dela.
func (s *Service) montar(ctx context.Context, tx pgx.Tx, para, assunto, corpo string, loja *uuid.UUID) mail.Msg {
	msg := mail.Msg{Aviso: true, Para: para, Assunto: assunto, Corpo: corpo + s.rodape()}
	if loja != nil && s.st != nil {
		msg = cadastros.EmailComLogo(ctx, tx, s.st, *loja, msg)
	}
	return msg
}

// enviarNaHora envia os avisos marcados como pendentes, só os que a pessoa ainda pode ver na hora do envio (permissão e loja, o mesmo
// escopo do sino e do resumo). A reserva (email_pendente = false) é confirmada antes do SMTP; falha real devolve a marca, até
// maxTentativas vezes.
func (s *Service) enviarNaHora(ctx context.Context, envio mail.Sender) error {
	type pendente struct {
		id  uuid.UUID
		msg mail.Msg
	}
	var enviar []pendente
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		type linha struct {
			id                  uuid.UUID
			user                uuid.UUID
			titulo, texto, link string
			loja                *uuid.UUID
			email               string
			deveEnviar          bool
		}
		rows, err := tx.Query(ctx, `SELECT n.id, n.user_id, n.titulo, n.texto, n.link, n.loja_id, u.email,
				(u.ativo AND u.email_confirmado AND u.email_pendente IS NULL AND n.ocorrida_em > now() - make_interval(secs => $1))
			FROM notificacoes n JOIN users u ON u.id = n.user_id
			WHERE n.email_pendente ORDER BY n.ocorrida_em LIMIT $2 FOR UPDATE OF n SKIP LOCKED`, validadePendente.Seconds(), lotePendentes)
		if err != nil {
			return err
		}
		linhas, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (linha, error) {
			var l linha
			err := r.Scan(&l.id, &l.user, &l.titulo, &l.texto, &l.link, &l.loja, &l.email, &l.deveEnviar)
			return l, err
		})
		if err != nil || len(linhas) == 0 {
			return err
		}
		// Confere o escopo de cada pessoa agora: a permissão ou o acesso à loja podem ter mudado desde o aviso.
		porPessoa := map[uuid.UUID][]uuid.UUID{}
		for _, l := range linhas {
			if l.deveEnviar {
				porPessoa[l.user] = append(porPessoa[l.user], l.id)
			}
		}
		pode := map[uuid.UUID]bool{}
		// Ordem fixa por id da pessoa (ROB-80): o escopo é conferido e o erro sai sempre da mesma pessoa. A ordem dos e-mails não muda: vem de `linhas` (ocorrida_em).
		for _, user := range ordem.UUIDs(porPessoa) {
			ids := porPessoa[user]
			cp, onde, args, err := escopoPessoa(ctx, tx, user)
			if err != nil {
				return err
			}
			cd := db.NovasCondicoes().ComArgs(args...)
			rs, err := tx.Query(cp, `SELECT n.id FROM notificacoes n WHERE `+strings.Join(onde, " AND ")+` AND n.id = ANY(`+cd.Param(ids)+`)`, cd.Args...)
			if err != nil {
				return err
			}
			vistos, err := pgx.CollectRows(rs, pgx.RowTo[uuid.UUID])
			if err != nil {
				return err
			}
			for _, id := range vistos {
				pode[id] = true
			}
		}
		ids := make([]uuid.UUID, 0, len(linhas))
		enviados := make([]uuid.UUID, 0, len(linhas))
		for _, l := range linhas {
			ids = append(ids, l.id)
			if !l.deveEnviar || !pode[l.id] {
				continue
			}
			enviados = append(enviados, l.id)
			enviar = append(enviar, pendente{l.id, s.montar(ctx, tx, l.email, "Nitrous — "+l.titulo, s.corpoNaHora(l.titulo, l.texto, l.link), l.loja)})
		}
		if _, err := tx.Exec(ctx, `UPDATE notificacoes SET email_pendente = false WHERE id = ANY($1)`, ids); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE notificacoes SET email_enviado_em = now() WHERE id = ANY($1)`, enviados)
		return err
	})
	if err != nil {
		return err
	}
	var primeiro error
	for _, p := range enviar {
		err := mail.EnviarAviso(ctx, envio, p.msg)
		if err == nil {
			continue
		}
		if primeiro == nil {
			primeiro = err
		}
		limpeza, cancelar := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		if e := s.db.Tx(limpeza, func(tx pgx.Tx) error {
			_, e := tx.Exec(limpeza, `UPDATE notificacoes SET email_tentativas = email_tentativas + 1, email_pendente = (email_tentativas + 1 < $2), email_enviado_em = NULL WHERE id = $1`, p.id, maxTentativas)
			return e
		}); e != nil {
			primeiro = fmt.Errorf("envio: %w; devolver a marca: %v", err, e)
		}
		cancelar()
	}
	return primeiro
}

// enviarResumos envia, depois das 08:00 de Brasília, o resumo do dia anterior de cada pessoa que escolheu «resumo» em algum tipo.
func (s *Service) enviarResumos(ctx context.Context, envio mail.Sender, agora time.Time) error {
	local := agora.In(br.Fuso)
	if local.Hour() < horaDoResumo {
		return nil
	}
	hoje := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, br.Fuso)
	var pessoas []destinoEmail
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT DISTINCT u.id, u.email FROM notificacao_preferencias p JOIN users u ON u.id = p.user_id
			WHERE p.email = 'resumo' AND u.ativo AND u.email_confirmado AND u.email_pendente IS NULL
			AND NOT EXISTS (SELECT 1 FROM usuario_notificacao_envios e WHERE e.user_id = u.id AND e.tipo = 'resumo' AND e.dia = $1::date
				AND NOT (e.pendente AND e.tentativas < $2 AND e.proxima_em <= now()))`, hoje.Format(time.DateOnly), maxTentativasRe)
		if err != nil {
			return err
		}
		pessoas, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (destinoEmail, error) {
			var d destinoEmail
			return d, r.Scan(&d.user, &d.email)
		})
		return err
	}); err != nil {
		return err
	}
	var primeiro error
	for _, p := range pessoas {
		if err := s.resumoDaPessoa(ctx, envio, p, hoje); err != nil {
			slog.ErrorContext(ctx, "notificacoes: resumo", "destinatario", p.user, "err", err)
			if primeiro == nil {
				primeiro = err
			}
		}
	}
	return primeiro
}

func (s *Service) resumoDaPessoa(ctx context.Context, envio mail.Sender, p destinoEmail, hoje time.Time) error {
	dia := hoje.Format(time.DateOnly)
	var msg mail.Msg
	var enviar bool
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		// A reserva vem primeiro: duas instâncias (ou um reinício) nunca mandam o resumo do mesmo dia duas vezes. Uma falha anterior
		// reabre a reserva só depois de esperaResumo e até maxTentativasRe vezes.
		tag, err := tx.Exec(ctx, `INSERT INTO usuario_notificacao_envios (tenant_id, user_id, tipo, dia) VALUES (app_tenant(), $1, 'resumo', $2::date)
			ON CONFLICT (user_id, tipo, dia) DO UPDATE SET pendente = false
			WHERE usuario_notificacao_envios.pendente AND usuario_notificacao_envios.tentativas < $3 AND usuario_notificacao_envios.proxima_em <= now()`, p.user, dia, maxTentativasRe)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		// Mesmo escopo do sino da pessoa: tipos que a permissão libera e lojas a que ela tem acesso.
		cp, onde, args, err := escopoPessoa(ctx, tx, p.user)
		if err != nil {
			return err
		}
		cd := db.NovasCondicoes().ComArgs(args...)
		pDe, pAte, pUser := cd.Param(hoje.AddDate(0, 0, -1)), cd.Param(hoje), cd.Param(p.user)
		// x:ok sql: %s recebem os $n de db.Condicoes.Param; onde com fragmentos literais e $n
		rows, err := tx.Query(cp, fmt.Sprintf(`SELECT n.titulo, n.texto, n.link, n.loja_id FROM notificacoes n
			JOIN notificacao_preferencias f ON f.user_id = %s AND f.aviso = n.aviso AND f.email = 'resumo'
			WHERE %s AND n.lida_em IS NULL AND n.ocorrida_em >= %s AND n.ocorrida_em < %s ORDER BY n.ocorrida_em, n.id`, pUser, strings.Join(onde, " AND "), pDe, pAte), cd.Args...)
		if err != nil {
			return err
		}
		type item struct {
			titulo, texto, link string
			loja                *uuid.UUID
		}
		itens, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (item, error) {
			var i item
			return i, r.Scan(&i.titulo, &i.texto, &i.link, &i.loja)
		})
		if err != nil || len(itens) == 0 {
			return err // sem aviso: a reserva fica, e o dia não é consultado de novo
		}
		linhas := make([]string, len(itens))
		var loja *uuid.UUID
		varias := false
		for i, it := range itens {
			linhas[i] = "• " + it.titulo
			if it.texto != "" {
				linhas[i] += " — " + it.texto
			}
			if it.link != "" && s.appURL != "" {
				linhas[i] += "\n  " + s.appURL + it.link
			}
			switch {
			case it.loja == nil:
			case loja == nil:
				loja = it.loja
			case *loja != *it.loja:
				varias = true
			}
		}
		if varias {
			loja = nil
		}
		if _, err := tx.Exec(ctx, `UPDATE usuario_notificacao_envios SET avisos = $3 WHERE user_id = $1 AND tipo = 'resumo' AND dia = $2::date`, p.user, dia, len(itens)); err != nil {
			return err
		}
		msg = s.montar(ctx, tx, p.email, fmt.Sprintf("Nitrous — resumo dos seus avisos (%d)", len(itens)), s.corpoResumo(len(itens), linhas), loja)
		enviar = true
		return nil
	})
	if err != nil || !enviar {
		return err
	}
	err = mail.EnviarAviso(ctx, envio, msg)
	if err == nil {
		return nil
	}
	limpeza, cancelar := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancelar()
	if e := s.db.Tx(limpeza, func(tx pgx.Tx) error {
		_, e := tx.Exec(limpeza, `UPDATE usuario_notificacao_envios SET pendente = true, tentativas = tentativas + 1, proxima_em = now() + make_interval(secs => $3)
			WHERE user_id = $1 AND tipo = 'resumo' AND dia = $2::date`, p.user, dia, esperaResumo.Seconds())
		return e
	}); e != nil {
		return fmt.Errorf("envio: %w; reabrir a reserva: %v", err, e)
	}
	return err
}

// rodape explica por que a mensagem chegou e leva à tela onde a pessoa muda a escolha (o descadastro por aviso). O SMTP da plataforma
// ainda acrescenta o descadastro do endereço (Msg.Aviso), o mesmo do marketing.
func (s *Service) rodape() string {
	r := "\n\nVocê recebe este e-mail porque escolheu a entrega por e-mail dos seus avisos no Nitrous."
	if s.appURL != "" {
		r += " Para alterar ou cancelar o recebimento de cada aviso: " + s.appURL + "/notificacoes/preferencias"
	}
	return r
}

func (s *Service) corpoNaHora(titulo, texto, link string) string {
	c := titulo
	if texto != "" {
		c += "\n\n" + texto
	}
	if link != "" && s.appURL != "" {
		c += "\n\nAbrir no Nitrous: " + s.appURL + link
	}
	return c
}

func (s *Service) corpoResumo(n int, linhas []string) string {
	t := "avisos não lidos"
	if n == 1 {
		t = "aviso não lido"
	}
	return fmt.Sprintf("Você tem %d %s de ontem:", n, t) + "\n\n" + strings.Join(linhas, "\n")
}
