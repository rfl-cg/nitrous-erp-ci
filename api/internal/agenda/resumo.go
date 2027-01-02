package agenda

import (
	"context"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/mail"
	"nitrous/api/internal/platform/perms"
)

// AG-10: «Sua agenda de hoje» por e-mail. Roda no mesmo agendador de 1 minuto dos lembretes (Service.Rodar), sem outro relógio nem outro
// envio de e-mail. O resumo é da própria pessoa, sai uma vez por dia (resumo_ultimo_dia é reservado antes de enviar) e dia vazio não envia.

const (
	resumoHoraPadrao = 8
	lotePorResumo    = 200
)

// rodarResumos descobre as empresas com resumo vencido (o papel nitrous_sys só enxerga tenant_id e as três colunas do resumo) e roda
// cada uma na transação dela. O erro de uma empresa não para as outras.
func (s *Service) rodarResumos(ctx context.Context) error {
	agora := s.agora().In(br.Fuso)
	rows, err := s.db.Sys.Query(ctx, `SELECT DISTINCT tenant_id FROM agenda_preferencias
		WHERE resumo_email AND resumo_hora <= $1 AND (resumo_ultimo_dia IS NULL OR resumo_ultimo_dia < $2::date)`, agora.Hour(), agora.Format(time.DateOnly))
	if err != nil {
		return err
	}
	empresas, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return err
	}
	var primeiro error
	for _, id := range empresas {
		c := authctx.With(ctx, authctx.Principal{TenantID: id, Nome: "Resumo da agenda", Tipo: "sistema", Canal: "agendador", TodasLojas: true})
		if err := s.RodarResumosEmpresa(c); err != nil {
			slog.ErrorContext(c, "agenda: resumo diário", "tenant", id, "err", err)
			if primeiro == nil {
				primeiro = err
			}
		}
	}
	return primeiro
}

type destinoResumo struct {
	user        uuid.UUID
	email, nome string
	ativo       bool
}

// RodarResumosEmpresa envia o resumo de hoje a quem o pediu e já passou da hora (o contexto já traz a empresa). O dia é reservado na
// mesma transação que escolhe a pessoa (FOR UPDATE SKIP LOCKED), então rodar de novo ou em duas instâncias não duplica; se o envio
// falhar, o erro vai ao log e o resumo daquele dia não é reenviado.
func (s *Service) RodarResumosEmpresa(ctx context.Context) error {
	agora := s.agora().In(br.Fuso)
	hoje := agora.Format(time.DateOnly)
	var destinos []destinoResumo
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT p.user_id, u.email, u.nome, u.ativo
			FROM agenda_preferencias p JOIN users u ON u.id = p.user_id
			WHERE p.resumo_email AND p.resumo_hora <= $1 AND (p.resumo_ultimo_dia IS NULL OR p.resumo_ultimo_dia < $2::date)
			ORDER BY p.user_id LIMIT $3 FOR UPDATE OF p SKIP LOCKED`, agora.Hour(), hoje, lotePorResumo)
		if err != nil {
			return err
		}
		for rows.Next() {
			var d destinoResumo
			if err := rows.Scan(&d.user, &d.email, &d.nome, &d.ativo); err != nil {
				rows.Close()
				return err
			}
			destinos = append(destinos, d)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		for _, d := range destinos {
			if _, err := tx.Exec(ctx, `UPDATE agenda_preferencias SET resumo_ultimo_dia = $2::date WHERE user_id = $1`, d.user, hoje); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil || len(destinos) == 0 {
		return err
	}
	var emails []mail.Msg
	for _, d := range destinos {
		if !d.ativo || d.email == "" {
			continue
		}
		// As mesmas permissões, camadas ligadas e lojas da tela: é a conta da própria Visao, não outra.
		var c context.Context
		ok := false
		if err := s.db.Tx(ctx, func(tx pgx.Tx) (e error) { c, ok, e = perms.ComoPessoa(ctx, tx, d.user); return }); err != nil {
			slog.ErrorContext(ctx, "agenda: acesso da pessoa no resumo diário", "user", d.user, "err", err)
			continue
		}
		if !ok {
			continue
		}
		v, err := s.Visao(c, AgendaFiltro{De: hoje, Ate: hoje, Escopo: EscopoMinhas})
		if err != nil {
			slog.ErrorContext(ctx, "agenda: resumo diário da pessoa", "user", d.user, "err", err)
			continue
		}
		assunto, corpo, vazio := montarResumo(agora, v.Itens, s.appURL)
		if vazio {
			continue
		}
		emails = append(emails, mail.Msg{Aviso: true, Para: d.email, Assunto: assunto, Corpo: corpo})
	}
	return s.enviarEmails(ctx, emails, "resumo diário")
}

// montarResumo escreve o e-mail do dia. Vazio: nada a mostrar (concluídos e «Ocupado» não contam).
func montarResumo(agora time.Time, itens []AgendaItem, appURL string) (assunto, corpo string, vazio bool) {
	grupos := []struct {
		titulo string
		linhas []string
	}{{"Compromissos", nil}, {"Tarefas", nil}, {"Retornos", nil}, {"Lembretes", nil}, {"Prazos do sistema", nil}}
	visiveis := make([]AgendaItem, 0, len(itens))
	for _, it := range itens {
		if !it.Concluido && !it.Ocupado {
			visiveis = append(visiveis, it)
		}
	}
	sort.SliceStable(visiveis, func(i, j int) bool {
		if visiveis[i].DiaTodo != visiveis[j].DiaTodo {
			return visiveis[i].DiaTodo
		}
		return visiveis[i].Inicio.Before(visiveis[j].Inicio)
	})
	for _, it := range visiveis {
		quando := "dia todo"
		if !it.DiaTodo {
			quando = it.Inicio.In(br.Fuso).Format("15:04")
		}
		linha := "- " + quando + " · " + it.Titulo
		if it.PessoaNome != "" {
			linha += " (" + it.PessoaNome + ")"
		} else if it.Subtitulo != "" {
			linha += " · " + it.Subtitulo
		}
		if it.Local != "" {
			linha += " · " + it.Local
		}
		if it.Camada == CamadaMeus && it.Atrasado {
			linha += " · atrasado"
		}
		i := 4
		if it.Camada == CamadaMeus {
			i = map[string]int{TipoCompromisso: 0, TipoTarefa: 1, TipoRetorno: 2, TipoLembrete: 3}[it.Tipo]
		}
		grupos[i].linhas = append(grupos[i].linhas, linha)
	}
	if len(visiveis) == 0 {
		return "", "", true
	}
	var b strings.Builder
	dia := agora.Format("02/01")
	fmt.Fprintf(&b, "Bom dia. Segue a sua agenda de hoje, %s.\n", dia)
	for _, g := range grupos {
		if len(g.linhas) > 0 {
			fmt.Fprintf(&b, "\n%s\n%s\n", g.titulo, strings.Join(g.linhas, "\n"))
		}
	}
	if appURL != "" {
		fmt.Fprintf(&b, "\nAbrir a agenda: %s/agenda\n", appURL)
	}
	b.WriteString("\nVocê recebe este resumo porque ativou o envio nas preferências da Agenda do Nitrous. Para interrompê-lo, desative a opção.")
	return "Nitrous — Sua agenda de hoje (" + dia + ")", b.String(), false
}

// enviarEmails manda as mensagens como aviso (mail.EnviarAviso: com descadastro; e-mail suprimido não é erro). A falha de um não para os outros.
func (s *Service) enviarEmails(ctx context.Context, emails []mail.Msg, rotulo string) error {
	if len(emails) == 0 {
		return nil
	}
	envio, err := mail.Preparar(ctx, s.mail)
	if err != nil || envio == nil || !envio.Ativo() {
		return err
	}
	for _, m := range emails {
		if err := mail.EnviarAviso(ctx, envio, m); err != nil {
			slog.ErrorContext(ctx, "agenda: e-mail do "+rotulo, "err", err)
		}
	}
	return nil
}
