package agenda

import (
	"context"
	"slices"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/notificacoes"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/ordem"
	"nitrous/api/internal/platform/perms"
)

// AG-08: agenda da equipe. O item continua de UM dono (agenda_itens.dono_id); quem recebe uma tarefa («atribuido») ou é convidado de um
// compromisso («participante») fica em agenda_participantes, com a resposta pendente, aceito ou recusado. Regras:
//   - só o dono altera, exclui, atribui e convida; quem recebeu a tarefa pode concluí-la (e reabri-la); todos os participantes veem o item,
//     mesmo o privado do dono (foi compartilhado com eles) e respondem Aceitar ou Recusar;
//   - recusar tira o item da agenda de quem recusou; o dono vê a resposta de cada um;
//   - item com repetição: a resposta vale para a série inteira (não há resposta por ocorrência); concluir continua sendo por ocorrência;
//   - o aviso vai só ao sino (nada sai da empresa); quem recebe não ganha lembrete próprio do item.

// minhaPart é a participação de quem pede num item de outra pessoa.
type minhaPart struct{ papel, resposta string }

// minhasParticipacoes lê os itens (de outras pessoas) em que a pessoa participa, por id do item. Inclui os recusados: a consulta da agenda os
// esconde, mas o item aberto direto ainda sabe a resposta.
func minhasParticipacoes(ctx context.Context, tx pgx.Tx, user uuid.UUID) (map[string]minhaPart, error) {
	rows, err := tx.Query(ctx, `SELECT item_id::text, papel, resposta FROM agenda_participantes WHERE user_id = $1`, user)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]minhaPart{}
	for rows.Next() {
		var id string
		var p minhaPart
		if err := rows.Scan(&id, &p.papel, &p.resposta); err != nil {
			return nil, err
		}
		out[id] = p
	}
	return out, rows.Err()
}

// idsAceitos são os itens em que a pessoa participa e ainda não recusou (os que entram na agenda dela).
func idsAceitos(m map[string]minhaPart) []uuid.UUID {
	out := []uuid.UUID{}
	for id, p := range m {
		if p.resposta != RespRecusado {
			if u, err := uuid.Parse(id); err == nil {
				out = append(out, u)
			}
		}
	}
	return out
}

// anexarParticipantes preenche Participantes dos itens (o dono primeiro). O item «Ocupado» não mostra ninguém.
func anexarParticipantes(ctx context.Context, tx pgx.Tx, itens []AgendaItem) error {
	ids := []uuid.UUID{}
	for _, it := range itens {
		if !it.Ocupado && it.Camada == CamadaMeus {
			if u, err := uuid.Parse(it.ID); err == nil {
				ids = append(ids, u)
			}
		}
	}
	if len(ids) == 0 {
		return nil
	}
	rows, err := tx.Query(ctx, `SELECT p.item_id::text, p.user_id, u.nome, p.papel, p.resposta, p.respondido_em
		FROM agenda_participantes p JOIN users u ON u.id = p.user_id WHERE p.item_id = ANY($1) ORDER BY p.created_at, lower(u.nome)`, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	por := map[string][]AgendaParticipante{}
	for rows.Next() {
		var id string
		var p AgendaParticipante
		if err := rows.Scan(&id, &p.UserID, &p.Nome, &p.Papel, &p.Resposta, &p.RespondidoEm); err != nil {
			return err
		}
		por[id] = append(por[id], p)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for i := range itens {
		it := &itens[i]
		it.Participantes = []AgendaParticipante{}
		if it.Ocupado || it.Camada != CamadaMeus {
			continue
		}
		if outros := por[it.ID]; len(outros) > 0 && it.DonoID != nil {
			it.Participantes = append(it.Participantes, AgendaParticipante{UserID: *it.DonoID, Nome: it.DonoNome, Papel: PapelDono, Resposta: RespAceito})
			it.Participantes = append(it.Participantes, outros...)
		}
	}
	return nil
}

// gravarAviso manda o aviso de equipe ao sino pelo helper comum das notificações.
func gravarAviso(ctx context.Context, tx pgx.Tx, user uuid.UUID, tipo string, evento uuid.UUID, titulo, texto, link string, loja *uuid.UUID) error {
	_, err := notificacoes.GravarAvisoTx(ctx, tx, notificacoes.NovoAviso{UserID: user, EventoID: evento, Tipo: tipo, Titulo: titulo, Texto: texto, Link: link, LojaID: loja})
	return err
}

// nomeDe devolve o nome de quem aparece no aviso; sem usuário o nome fica vazio (como antes). Erro de banco volta ao chamador (ROB-51).
func nomeDe(ctx context.Context, tx pgx.Tx, user uuid.UUID) (string, error) {
	n, _, err := db.NomeDe(ctx, tx, "users", user)
	return n, err
}

// AtribuirOuConvidar troca quem participa de um item próprio (tarefa ou retorno: uma pessoa atribuída; compromisso: convidados).
func (s *Service) AtribuirOuConvidar(ctx context.Context, id uuid.UUID, in AgendaParticipantesInput) (AgendaItem, error) {
	if err := perms.Require(ctx, PermEditar); err != nil {
		return AgendaItem{}, err
	}
	if err := perms.Require(ctx, PermAtribuir); err != nil {
		return AgendaItem{}, err
	}
	_, dono, err := perms.Dono(ctx, msgSemDono)
	if err != nil {
		return AgendaItem{}, err
	}
	var out AgendaItem
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		atual, err := obter(ctx, tx, id, dono)
		if err != nil {
			return err
		}
		if atual.DonoID == nil || *atual.DonoID != dono {
			return apperr.Forbidden("Só quem criou o item pode atribuir ou convidar.")
		}
		if err := definirParticipantes(ctx, tx, atual, dono, in); err != nil {
			return err
		}
		out, err = obter(ctx, tx, id, dono)
		return err
	})
	return out, err
}

// definirParticipantes confere e grava os participantes do item: quem sai é removido, quem entra recebe o aviso no sino e fica pendente,
// quem já estava continua com a resposta que deu. A pessoa precisa ser da empresa, estar ativa e ter acesso à loja do item.
func definirParticipantes(ctx context.Context, tx pgx.Tx, item AgendaItem, dono uuid.UUID, in AgendaParticipantesInput) error {
	f := apperr.Fields{}
	desejado := map[uuid.UUID]string{}
	switch item.Tipo {
	case TipoTarefa, TipoRetorno:
		if len(in.Convidados) > 0 {
			f.Add("convidados", "Convide pessoas só para compromissos; tarefa e retorno se atribuem a uma pessoa.")
		}
		if in.AtribuirA != nil && *in.AtribuirA != dono {
			desejado[*in.AtribuirA] = PapelAtribuido
		}
	case TipoCompromisso:
		if in.AtribuirA != nil {
			f.Add("atribuir_a", "Atribua só tarefas e retornos; compromisso se convida.")
		}
		for _, u := range in.Convidados {
			if u != dono {
				desejado[u] = PapelParticipante
			}
		}
	default:
		if in.AtribuirA != nil || len(in.Convidados) > 0 {
			f.Add("convidados", "Lembrete não tem participantes.")
		}
	}
	if err := f.Err(); err != nil {
		return err
	}
	itemID := uuid.MustParse(item.ID)
	rows, err := tx.Query(ctx, `SELECT user_id, papel FROM agenda_participantes WHERE item_id = $1`, itemID)
	if err != nil {
		return err
	}
	atuais := map[uuid.UUID]string{}
	for rows.Next() {
		var u uuid.UUID
		var p string
		if err := rows.Scan(&u, &p); err != nil {
			rows.Close()
			return err
		}
		atuais[u] = p
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	var novos []uuid.UUID
	for u, papel := range desejado {
		if atuais[u] != papel {
			novos = append(novos, u)
		}
	}
	if len(novos) > 0 {
		if err := conferirPessoasDaEquipe(ctx, tx, novos, item.LojaID); err != nil {
			return err
		}
	}
	for _, u := range ordem.UUIDs(atuais) { // ordem fixa: o erro é sempre o da menor pessoa (ROB-79)
		if papel := atuais[u]; desejado[u] != papel {
			if _, err := tx.Exec(ctx, `DELETE FROM agenda_participantes WHERE item_id = $1 AND user_id = $2`, itemID, u); err != nil {
				return err
			}
		}
	}
	sort.Slice(novos, func(i, j int) bool { return novos[i].String() < novos[j].String() })
	autor, err := nomeDe(ctx, tx, dono)
	if err != nil {
		return err
	}
	// Quem saiu (tirado da lista ou trocado por outra pessoa) é avisado no sino.
	for _, u := range ordem.UUIDs(atuais) { // ordem fixa: os avisos saem sempre na mesma ordem (ROB-79)
		if _, fica := desejado[u]; !fica {
			if err := gravarAviso(ctx, tx, u, notificacoes.AgendaConvite, uuid.Must(uuid.NewV7()), autor+" removeu você de "+item.Titulo, "Você não participa mais deste item da agenda.", "/agenda", item.LojaID); err != nil {
				return err
			}
		}
	}
	for _, u := range novos {
		papel := desejado[u]
		var pid uuid.UUID
		if err := tx.QueryRow(ctx, `INSERT INTO agenda_participantes (tenant_id, item_id, user_id, papel, convidado_por) VALUES (app_tenant(), $1, $2, $3, $4) RETURNING id`, itemID, u, papel, dono).Scan(&pid); err != nil {
			return err
		}
		titulo := autor + " convidou você para um compromisso"
		if papel == PapelAtribuido {
			titulo = autor + " atribuiu uma tarefa a você"
		}
		_, texto := textoDoAviso(item.Titulo, item.Tipo, item.Inicio, item.DiaTodo, item.Local, time.Now())
		if err := gravarAviso(ctx, tx, u, notificacoes.AgendaConvite, pid, titulo, item.Titulo+" · "+texto, "/agenda?item="+item.ID, item.LojaID); err != nil {
			return err
		}
	}
	if len(novos) > 0 || len(atuais) > 0 {
		return audit.Log(ctx, tx, "agenda_item", itemID, "participantes", map[string]any{"titulo": item.Titulo, "participantes": len(desejado)})
	}
	return nil
}

// conferirParticipantesNaLoja recusa (422) mudar a loja de um item cujos participantes não têm acesso à loja nova.
func conferirParticipantesNaLoja(ctx context.Context, tx pgx.Tx, item uuid.UUID, loja *uuid.UUID) error {
	rows, err := tx.Query(ctx, `SELECT user_id FROM agenda_participantes WHERE item_id = $1`, item)
	if err != nil {
		return err
	}
	users, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil || len(users) == 0 {
		return err
	}
	return conferirPessoasDaEquipe(ctx, tx, users, loja)
}

// conferirPessoasDaEquipe garante que cada pessoa é da empresa (o RLS esconde as outras), está ativa e tem acesso à loja do item.
func conferirPessoasDaEquipe(ctx context.Context, tx pgx.Tx, users []uuid.UUID, loja *uuid.UUID) error {
	rows, err := tx.Query(ctx, `SELECT u.id, u.nome, u.ativo, $2::uuid IS NULL OR EXISTS (SELECT 1 FROM user_lojas ul WHERE ul.user_id = u.id AND ul.loja_id = $2)
		FROM users u WHERE u.id = ANY($1)`, users, loja)
	if err != nil {
		return err
	}
	defer rows.Close()
	achados := map[uuid.UUID]bool{}
	for rows.Next() {
		var u uuid.UUID
		var nome string
		var ativo, acesso bool
		if err := rows.Scan(&u, &nome, &ativo, &acesso); err != nil {
			return err
		}
		achados[u] = true
		if !ativo {
			return apperr.Invalid(map[string]string{"participantes": nome + " está desativada(o)."})
		}
		if !acesso {
			return apperr.Invalid(map[string]string{"participantes": nome + " não tem acesso à loja deste item."})
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, u := range users {
		if !achados[u] {
			return apperr.Invalid(map[string]string{"participantes": "Pessoa não encontrada na empresa."})
		}
	}
	return nil
}

// Responder registra o Aceitar ou Recusar de quem foi convidado ou recebeu a tarefa e avisa o dono no sino.
func (s *Service) Responder(ctx context.Context, id uuid.UUID, in AgendaRespostaInput) (AgendaItem, error) {
	if err := perms.Require(ctx, PermVer); err != nil {
		return AgendaItem{}, err
	}
	_, user, err := perms.Dono(ctx, msgSemDono)
	if err != nil {
		return AgendaItem{}, err
	}
	if in.Resposta != RespAceito && in.Resposta != RespRecusado {
		return AgendaItem{}, apperr.Invalid(map[string]string{"resposta": "Use «aceito» ou «recusado»."})
	}
	var out AgendaItem
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		atual, err := obter(ctx, tx, id, user)
		if err != nil {
			return err
		}
		if atual.MeuPapel == "" {
			return apperr.NotFound("Convite da agenda")
		}
		var pid uuid.UUID
		var anterior string
		if err := tx.QueryRow(ctx, `SELECT id, resposta FROM agenda_participantes WHERE item_id = $1 AND user_id = $2 FOR UPDATE`, id, user).Scan(&pid, &anterior); err != nil {
			return err
		}
		if anterior != in.Resposta {
			if _, err := tx.Exec(ctx, `UPDATE agenda_participantes SET resposta = $2, respondido_em = now() WHERE id = $1`, pid, in.Resposta); err != nil {
				return err
			}
			o := map[string]string{RespAceito + PapelAtribuido: "aceitou a tarefa", RespRecusado + PapelAtribuido: "recusou a tarefa",
				RespAceito + PapelParticipante: "aceitou o convite", RespRecusado + PapelParticipante: "recusou o convite"}[in.Resposta+atual.MeuPapel]
			// Um aviso só por (item, pessoa): quem muda de ideia troca o aviso anterior em vez de empilhar outro.
			if _, err := tx.Exec(ctx, `DELETE FROM notificacoes WHERE user_id = $1 AND evento_id = $2`, *atual.DonoID, pid); err != nil {
				return err
			}
			respondente, err := nomeDe(ctx, tx, user)
			if err != nil {
				return err
			}
			if err := gravarAviso(ctx, tx, *atual.DonoID, notificacoes.AgendaResposta, pid, respondente+" "+o, atual.Titulo, "/agenda?item="+atual.ID, atual.LojaID); err != nil {
				return err
			}
			if err := audit.Log(ctx, tx, "agenda_item", id, "resposta_"+in.Resposta, map[string]any{"titulo": atual.Titulo}); err != nil {
				return err
			}
		}
		out, err = obter(ctx, tx, id, user)
		return err
	})
	return out, err
}

// duracaoPadrao é o tamanho de um compromisso sem fim na conta da disponibilidade.
const duracaoPadrao = time.Hour

// Disponibilidade devolve as faixas ocupadas das pessoas num dia (compromissos próprios e aceitos ou pendentes, séries expandidas; o privado
// também ocupa, sem título). Sem «pessoas», vale a própria. Ver outra pessoa exige agenda.equipe.ver ou agenda.atribuir.
func (s *Service) Disponibilidade(ctx context.Context, pessoas []uuid.UUID, dia string) (AgendaDisponibilidade, error) {
	if err := perms.Require(ctx, PermVer); err != nil {
		return AgendaDisponibilidade{}, err
	}
	_, dono, err := perms.Dono(ctx, msgSemDono)
	if err != nil {
		return AgendaDisponibilidade{}, err
	}
	de, err := meiaNoite(dia)
	if err != nil {
		return AgendaDisponibilidade{}, apperr.Invalid(map[string]string{"dia": "Informe o dia como AAAA-MM-DD."})
	}
	if len(pessoas) == 0 {
		pessoas = []uuid.UUID{dono}
	}
	if len(pessoas) > 30 {
		return AgendaDisponibilidade{}, apperr.Invalid(map[string]string{"pessoas": "Até 30 pessoas por consulta."})
	}
	for _, p := range pessoas {
		if p != dono {
			if err := perms.Require(ctx, PermEquipeVer+"|"+PermAtribuir); err != nil { // quem convida precisa ver quando a pessoa está livre
				return AgendaDisponibilidade{}, err
			}
			break
		}
	}
	ate := de.AddDate(0, 0, 1)
	out := AgendaDisponibilidade{Dia: dia, Pessoas: []AgendaDisponibilidadePessoa{}}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		lojas, filtrar, err := perms.FiltroLojas(ctx, tx, "todas")
		if err != nil {
			return err
		}
		nomes := map[uuid.UUID]string{}
		rows, err := tx.Query(ctx, `SELECT id, nome FROM users WHERE id = ANY($1)`, pessoas)
		if err != nil {
			return err
		}
		for rows.Next() {
			var id uuid.UUID
			var n string
			if err := rows.Scan(&id, &n); err != nil {
				rows.Close()
				return err
			}
			nomes[id] = n
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		sql := `SELECT ` + colunasItem + fromItem + ` WHERE i.deleted_at IS NULL AND i.tipo = 'compromisso' AND i.inicio < $2 AND (coalesce(i.fim, i.inicio + interval '1 hour') > $3 OR i.rrule <> '')
			AND (i.dono_id = ANY($1) OR EXISTS (SELECT 1 FROM agenda_participantes ap WHERE ap.item_id = i.id AND ap.user_id = ANY($1) AND ap.resposta <> 'recusado'))`
		args := []any{pessoas, ate, de}
		if filtrar {
			sql += ` AND (i.dono_id = $4 OR i.loja_id IS NULL OR i.loja_id = ANY($5))`
			args = append(args, dono, lojas)
		}
		qr, err := tx.Query(ctx, sql, args...)
		if err != nil {
			return err
		}
		hoje, agora := br.Hoje(), time.Now()
		var itens []AgendaItem
		for qr.Next() {
			it, err := lerItem(qr, dono, hoje, agora, nil)
			if err != nil {
				qr.Close()
				return err
			}
			itens = append(itens, it)
		}
		qr.Close()
		if err := qr.Err(); err != nil {
			return err
		}
		if itens, err = expandirSeries(ctx, tx, itens, false, de, de, hoje, agora); err != nil {
			return err
		}
		ids := []uuid.UUID{}
		for _, it := range itens {
			ids = append(ids, uuid.MustParse(it.ID))
		}
		quemTem := map[string][]uuid.UUID{} // item -> pessoas pedidas que o ocupam sem serem o dono
		pr, err := tx.Query(ctx, `SELECT item_id::text, user_id FROM agenda_participantes WHERE item_id = ANY($1) AND user_id = ANY($2) AND resposta <> 'recusado'`, ids, pessoas)
		if err != nil {
			return err
		}
		for pr.Next() {
			var id string
			var u uuid.UUID
			if err := pr.Scan(&id, &u); err != nil {
				pr.Close()
				return err
			}
			quemTem[id] = append(quemTem[id], u)
		}
		pr.Close()
		if err := pr.Err(); err != nil {
			return err
		}
		faixas := map[uuid.UUID][]AgendaFaixa{}
		for _, it := range itens {
			ini, fim := it.Inicio, it.Inicio.Add(duracaoPadrao)
			if it.Fim != nil {
				fim = *it.Fim
			}
			if it.DiaTodo {
				ini, fim = de, ate
			}
			if ini.Before(de) {
				ini = de
			}
			if fim.After(ate) {
				fim = ate
			}
			if !fim.After(ini) {
				continue
			}
			ocupados := slices.Clone(quemTem[it.ID])
			if it.DonoID != nil && slices.Contains(pessoas, *it.DonoID) {
				ocupados = append(ocupados, *it.DonoID)
			}
			for _, u := range ocupados {
				faixas[u] = append(faixas[u], AgendaFaixa{Inicio: ini, Fim: fim, DiaTodo: it.DiaTodo})
			}
		}
		// CON-08: o que a pessoa marcou no Google Agenda também a deixa ocupada (só o horário)
		gr, err := tx.Query(ctx, `SELECT v.user_id, e.inicio, e.fim FROM google_agenda_eventos e JOIN google_vinculos v ON v.id = e.vinculo_id
			WHERE e.sentido = 'ocupado' AND v.trazer_ocupado AND v.user_id = ANY($1) AND e.inicio < $2 AND e.fim > $3`, pessoas, ate, de)
		if err != nil {
			return err
		}
		for gr.Next() {
			var u uuid.UUID
			var ini, fim time.Time
			if err := gr.Scan(&u, &ini, &fim); err != nil {
				gr.Close()
				return err
			}
			faixas[u] = append(faixas[u], AgendaFaixa{Inicio: maxTempo(ini, de), Fim: minTempo(fim, ate)})
		}
		gr.Close()
		if err := gr.Err(); err != nil {
			return err
		}
		for _, p := range pessoas {
			nome, ok := nomes[p]
			if !ok {
				return apperr.Invalid(map[string]string{"pessoas": "Pessoa não encontrada na empresa."})
			}
			fs := juntarFaixas(faixas[p])
			min := 0
			for _, f := range fs {
				min += int(f.Fim.Sub(f.Inicio) / time.Minute)
			}
			out.Pessoas = append(out.Pessoas, AgendaDisponibilidadePessoa{UserID: p, Nome: nome, Faixas: fs, OcupadoMin: min})
		}
		return nil
	})
	return out, err
}

// juntarFaixas ordena e funde as faixas que se tocam ou se sobrepõem.
func juntarFaixas(fs []AgendaFaixa) []AgendaFaixa {
	out := []AgendaFaixa{}
	sort.Slice(fs, func(i, j int) bool { return fs[i].Inicio.Before(fs[j].Inicio) })
	for _, f := range fs {
		if n := len(out); n > 0 && !f.Inicio.After(out[n-1].Fim) {
			if f.Fim.After(out[n-1].Fim) {
				out[n-1].Fim = f.Fim
			}
			out[n-1].DiaTodo = out[n-1].DiaTodo && f.DiaTodo
			continue
		}
		out = append(out, f)
	}
	return out
}

func maxTempo(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

func minTempo(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}
