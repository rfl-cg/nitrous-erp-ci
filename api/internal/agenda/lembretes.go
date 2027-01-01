package agenda

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/notificacoes"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/jobs"
	"nitrous/api/internal/platform/mail"
	"nitrous/api/internal/platform/observ"
	"nitrous/api/internal/platform/ordem"
)

const (
	atrasoInicial = 20 * time.Second
	intervaloTick = time.Minute
	lotePorRodada = 200
	// descarteApos: lembrete que ficou parado (servidor fora do ar) por mais que isto depois do início do item não avisa mais, só sai da fila.
	descarteApos = 24 * time.Hour
)

// Iniciar liga o agendador de lembretes: um tick por minuto. O sistema (nitrous_sys) só descobre quais empresas têm lembrete vencido
// (migration 0250: GRANT de colunas, sem texto); a leitura e a gravação de cada empresa rodam depois, na transação dela, sob RLS.
func (s *Service) Iniciar(ctx context.Context) <-chan struct{} {
	return jobs.Periodica(ctx, jobs.Rotina{Rotulo: "agenda: lembretes", Monitor: observ.MonitorIntervalo("agenda-lembretes", intervaloTick, 3, 10), AtrasoInicial: atrasoInicial, Intervalo: intervaloTick}, func(ctx context.Context) error {
		return s.Rodar(ctx)
	})
}

// Rodar dispara os lembretes vencidos de todas as empresas. O erro de uma empresa não para as outras.
func (s *Service) Rodar(ctx context.Context) error {
	rows, err := s.db.Sys.Query(ctx, `SELECT DISTINCT tenant_id FROM agenda_lembretes WHERE disparado_em IS NULL AND disparar_em <= now()`)
	if err != nil {
		return err
	}
	empresas, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return err
	}
	var primeiro error
	// O resumo diário (AG-10) anda no mesmo tick; o erro dele não impede os lembretes.
	if err := s.rodarResumos(ctx); err != nil {
		slog.ErrorContext(ctx, "agenda: resumos", "err", err)
		primeiro = err
	}
	for _, id := range empresas {
		c := authctx.With(ctx, authctx.Principal{TenantID: id, Nome: "Lembretes da agenda", Tipo: "sistema", Canal: "agendador", TodasLojas: true})
		if err := s.RodarEmpresa(c); err != nil {
			slog.ErrorContext(c, "agenda: empresa", "tenant", id, "err", err)
			if primeiro == nil {
				primeiro = err
			}
		}
	}
	return primeiro
}

// RodarEmpresa dispara os lembretes vencidos de uma empresa (o contexto já traz a empresa). Cada lembrete sai uma vez: a linha é
// reservada (disparado_em) na mesma transação que grava o aviso do sino, com FOR UPDATE SKIP LOCKED, então duas instâncias ou duas
// rodadas seguidas não duplicam. O e-mail sai depois de gravar; se falhar, o erro vai ao log e o lembrete não é reenviado.
func (s *Service) RodarEmpresa(ctx context.Context) error {
	var emails []mail.Msg
	var zaps []avisoWhatsApp
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT l.id, l.item_id, l.user_id, l.canal, i.titulo, i.tipo, coalesce(l.ocorrencia, i.inicio), i.dia_todo, i.local, i.loja_id, u.email, i.rrule <> '' AND NOT l.soneca, l.antes_min,
			-- AG-13: número só quando a pessoa ligou o aviso por WhatsApp e confirmou o celular; a soneca fica só no sino
			CASE WHEN l.canal = 'sino' AND NOT l.soneca AND p.lembrete_whatsapp AND c.verificado_em IS NOT NULL THEN c.numero ELSE '' END
			FROM agenda_lembretes l
			JOIN agenda_itens i ON i.id = l.item_id
			JOIN users u ON u.id = l.user_id
			LEFT JOIN agenda_preferencias p ON p.user_id = l.user_id
			LEFT JOIN usuario_celular c ON c.user_id = l.user_id
			WHERE l.disparado_em IS NULL AND l.disparar_em <= now()
			ORDER BY l.disparar_em LIMIT $1 FOR UPDATE OF l SKIP LOCKED`, lotePorRodada)
		if err != nil {
			return err
		}
		type linha struct {
			id, item, user uuid.UUID
			canal, titulo  string
			tipo, local    string
			email          string
			inicio         time.Time
			diaTodo        bool
			loja           *uuid.UUID
			serie          bool // lembrete de série repetida (não a soneca): depois do aviso, agenda o da próxima ocorrência
			antes          int
			whatsapp       *string
		}
		var ls []linha
		for rows.Next() {
			var l linha
			if err := rows.Scan(&l.id, &l.item, &l.user, &l.canal, &l.titulo, &l.tipo, &l.inicio, &l.diaTodo, &l.local, &l.loja, &l.email, &l.serie, &l.antes, &l.whatsapp); err != nil {
				rows.Close()
				return err
			}
			ls = append(ls, l)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		agora := time.Now()
		avancar := map[uuid.UUID]bool{}
		for _, l := range ls {
			if l.serie {
				avancar[l.item] = true
			}
			// Item apagado ou concluído tem os lembretes removidos junto; a conferência abaixo é só proteção. Lembrete muito velho sai da fila sem avisar.
			var vivo bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM agenda_itens WHERE id = $1 AND deleted_at IS NULL AND concluido_em IS NULL) AND (SELECT ativo FROM users WHERE id = $2)`, l.item, l.user).Scan(&vivo); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE agenda_lembretes SET disparado_em = now() WHERE id = $1`, l.id); err != nil {
				return err
			}
			if !vivo || agora.Sub(horaDoAviso(l.inicio, l.diaTodo)) > descarteApos {
				continue
			}
			titulo, texto := textoDoAviso(l.titulo, l.tipo, l.inicio, l.diaTodo, l.local, agora)
			switch l.canal {
			case "sino":
				// A permissão agenda.ver não é conferida aqui (como sempre foi); o resto (pessoa ativa, sino ligado) é do helper.
				gravou, err := notificacoes.GravarAvisoTx(ctx, tx, notificacoes.NovoAviso{UserID: l.user, EventoID: l.id, Tipo: notificacoes.AgendaLembrete,
					Titulo: titulo, Texto: texto, Link: linkDoAviso(l.item, l.inicio, l.serie), LojaID: l.loja, SemPermissao: true})
				if err != nil {
					return err
				}
				// Fora do ERP só vai o que a pessoa vê no sino (o sino em si grava como sempre) e que ainda não passou da hora.
				prazo := prazoDoAviso(l.inicio, l.diaTodo, l.antes)
				sair := gravou && l.whatsapp != nil && *l.whatsapp != "" && agora.Before(prazo)
				if sair {
					if sair, err = notificacoes.PodeReceberTx(ctx, tx, l.user, notificacoes.AgendaLembrete, l.loja); err != nil {
						return err
					}
				}
				if sair {
					zaps = append(zaps, avisoWhatsApp{numero: *l.whatsapp, texto: titulo + "\n" + texto + "\n\nLembrete da Agenda do Nitrous.",
						chave: chaveWhatsApp(l.item, l.user, l.inicio, l.antes), item: l.item, user: l.user, expira: prazo})
				}
			case "email":
				emails = append(emails, mail.Msg{Aviso: true, Para: l.email, Assunto: "Nitrous — " + titulo,
					Corpo: texto + "\n\nVocê recebe este lembrete porque o solicitou na Agenda do Nitrous."})
			}
		}
		for _, item := range ordem.UUIDs(avancar) { // ordem fixa (ROB-79)
			if err := avancarSerie(ctx, tx, item); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	s.enviarWhatsApp(ctx, zaps)
	if len(emails) == 0 {
		return nil
	}
	return s.enviarEmails(ctx, emails, "lembrete")
}

var tipoNome = map[string]string{TipoCompromisso: "Compromisso", TipoTarefa: "Tarefa", TipoLembrete: "Lembrete", TipoRetorno: "Retorno"}

func textoDoAviso(titulo, tipo string, inicio time.Time, diaTodo bool, local string, agora time.Time) (string, string) {
	quando := inicio.In(br.Fuso).Format("02/01 às 15:04")
	if diaTodo {
		quando = inicio.In(br.Fuso).Format("02/01") + ", o dia todo"
	}
	t := titulo
	if !diaTodo {
		if m := int(inicio.Sub(agora).Round(time.Minute) / time.Minute); m > 0 && m < 1440 {
			t = fmt.Sprintf("%s (em %s)", titulo, minutos(m))
		}
	}
	texto := tipoNome[tipo] + " · " + quando
	if local != "" {
		texto += " · " + local
	}
	return t, texto
}

func minutos(m int) string {
	if m >= 60 {
		if m%60 == 0 {
			return fmt.Sprintf("%d h", m/60)
		}
		return fmt.Sprintf("%d h %d min", m/60, m%60)
	}
	return fmt.Sprintf("%d min", m)
}

// linkDoAviso abre o item no sino; o aviso de uma série repetida abre a ocorrência avisada.
func linkDoAviso(item uuid.UUID, inicio time.Time, serie bool) string {
	if serie {
		return "/agenda?item=" + item.String() + "&ocorrencia=" + br.DataEm(inicio)
	}
	return "/agenda?item=" + item.String()
}
