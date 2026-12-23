package agenda

import (
	"context"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/br"
)

// CON-08 / CRM-G14: as camadas «Google Agenda» e «Outlook» mostram, como «Ocupado», o que a pessoa marcou no calendário dela. Uma só
// implementação para os dois provedores (a coluna google_vinculos.provedor separa quem é de quem).
//
// Google: o que a pessoa marcou no Google dela. Só o horário: o Google devolve apenas os
// intervalos de livre/ocupado, sem título, convidados nem descrição, e nada disso é guardado. Os blocos vêm de google_agenda_eventos
// (sentido «ocupado»), que a rotina de internal/google atualiza; esta camada só lê (uma consulta por intervalo). A camada só aparece para
// quem ligou o Google e escolheu trazer o que está ocupado.
type provedorGoogle struct {
	camada, nome, provedor, subtitulo string
}

// provedorOutlook é a mesma camada para quem ligou o Outlook (Microsoft Graph).
func provedorOutlook() provedorGoogle {
	return provedorGoogle{CamadaOutlook, "Outlook", "microsoft", "No Outlook"}
}

func provedorGoogleAgenda() provedorGoogle {
	return provedorGoogle{CamadaGoogle, "Google Agenda", "google", "No Google Agenda"}
}

func (p provedorGoogle) Camada() InfoCamada {
	return InfoCamada{p.camada, p.nome, PermVer}
}

// quemGoogle são as pessoas cujos blocos valem: as escolhidas na Equipe (vazio = todas) ou a própria.
func quemGoogle(f Filtro) []uuid.UUID {
	if f.Equipe {
		return f.Pessoas
	}
	return []uuid.UUID{f.UserID}
}

// Ativo: a camada só entra na agenda de quem usa o Google (nas outras, nada muda na tela).
func (p provedorGoogle) Ativo(ctx context.Context, tx pgx.Tx, f Filtro) (bool, error) {
	quem := quemGoogle(f)
	var sim bool
	err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM google_vinculos WHERE trazer_ocupado AND estado = 'ativo' AND provedor = $2 AND (cardinality($1::uuid[]) = 0 OR user_id = ANY($1)))`, quem, p.provedor).Scan(&sim)
	return sim, err
}

func (p provedorGoogle) Itens(ctx context.Context, tx pgx.Tx, f Filtro) ([]AgendaItem, error) {
	c := &consulta{}
	c.Raw("e.sentido = 'ocupado'")
	c.Raw("v.provedor = " + c.Param(p.provedor))
	c.intervalo("(e.inicio AT TIME ZONE 'America/Sao_Paulo')::date", f)
	if quem := quemGoogle(f); len(quem) > 0 {
		c.Raw("v.user_id = ANY(" + c.Param(quem) + ")")
	}
	rows, err := tx.Query(ctx, `SELECT e.id, e.inicio, e.fim, v.user_id, u.nome FROM google_agenda_eventos e
		JOIN google_vinculos v ON v.id = e.vinculo_id JOIN users u ON u.id = v.user_id
		WHERE `+c.where()+` ORDER BY e.inicio, e.id LIMIT `+strconv.Itoa(maxPorProvedor), c.Args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AgendaItem
	for rows.Next() {
		var id, dono uuid.UUID
		var ini, fim time.Time
		var nome string
		if err := rows.Scan(&id, &ini, &fim, &dono, &nome); err != nil {
			return nil, err
		}
		it := AgendaItem{ID: "google:" + id.String(), Tipo: "google_ocupado", Titulo: "Ocupado", Subtitulo: p.subtitulo, Ocupado: true, Inicio: ini, Fim: &fim,
			Dia: br.DataEm(ini), DonoID: &dono, DonoNome: nome}
		out = append(out, it)
	}
	return out, rows.Err()
}
