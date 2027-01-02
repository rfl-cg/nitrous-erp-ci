package agenda

import (
	"context"
	"log/slog"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/jobs"
	"nitrous/api/internal/platform/perms"
)

// InfoCamada descreve uma camada do sistema.
type InfoCamada struct {
	Chave     string
	Nome      string
	Permissao string // alternativas separadas por «|», como perms.Require
}

// Filtro é o que cada provedor recebe: o intervalo (datas de Brasília, inclusive), as lojas a que a pessoa tem acesso, quem pede
// e, no escopo «Equipe», as pessoas escolhidas. O provedor devolve só projeções; nunca grava.
type Filtro struct {
	De, Ate      string
	Lojas        []uuid.UUID
	FiltrarLojas bool
	UserID       uuid.UUID
	Equipe       bool
	Pessoas      []uuid.UUID // usuários escolhidos no escopo «Equipe» (vazio: todos)
}

// Provedor é a camada de um módulo: lê as tabelas dele (uma consulta por intervalo) e devolve itens somente de leitura.
// Roda dentro de um savepoint: o erro de um provedor não derruba a agenda, a camada só vem como indisponível.
type Provedor interface {
	Camada() InfoCamada
	Itens(ctx context.Context, tx pgx.Tx, f Filtro) ([]AgendaItem, error)
}

// provedorCondicional é a camada que só entra na agenda de quem a usa (a do Google Agenda): sem uso, ela nem aparece na lista de camadas.
type provedorCondicional interface {
	Ativo(ctx context.Context, tx pgx.Tx, f Filtro) (bool, error)
}

func podeCamada(ctx context.Context, p Provedor) bool {
	return acesso.PodeAcao(ctx, p.Camada().Permissao)
}

// Visao é a agenda de um intervalo: os itens próprios e as camadas do sistema que a pessoa pode ver e deixou ligadas.
func (s *Service) Visao(ctx context.Context, f AgendaFiltro) (AgendaVisao, error) {
	if err := perms.Require(ctx, PermVer); err != nil {
		return AgendaVisao{}, err
	}
	p, dono, err := perms.Dono(ctx, msgSemDono)
	if err != nil {
		return AgendaVisao{}, err
	}
	de, ate, err := intervalo(f.De, f.Ate)
	if err != nil {
		return AgendaVisao{}, err
	}
	if f.Escopo == "" {
		f.Escopo = EscopoMinhas
	}
	switch f.Escopo {
	case EscopoMinhas:
	case EscopoEquipe:
		if err := perms.Require(ctx, PermEquipeVer); err != nil {
			return AgendaVisao{}, err
		}
	default:
		return AgendaVisao{}, apperr.Invalid(map[string]string{"escopo": "Use «minhas» ou «equipe»."})
	}
	out := AgendaVisao{De: f.De, Ate: f.Ate, Escopo: f.Escopo, Itens: []AgendaItem{}, Camadas: []AgendaCamada{}}
	hoje, agora := br.Hoje(), time.Now()
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		lojas, filtrar, err := perms.FiltroLojas(ctx, tx, lojaDoFiltro(f.LojaID))
		if err != nil {
			return err
		}
		if f.Escopo == EscopoEquipe {
			// PERM-06: a empresa que liga o escopo «agenda» limita a visão de equipe à pessoa e à equipe dela (sem escopo, vale o de sempre)
			pred, err := acesso.Escopo(ctx, tx, acesso.DomAgenda, acesso.OpVer)
			if err != nil {
				return err
			}
			f.Pessoas = pessoasNoEscopo(f.Pessoas, pred, dono)
		}
		ocultas, err := camadasOcultas(ctx, tx, dono)
		if err != nil {
			return err
		}
		quer := func(chave string) bool {
			if len(f.Camadas) > 0 {
				return slices.Contains(f.Camadas, chave)
			}
			return !slices.Contains(ocultas, chave)
		}
		// Itens próprios.
		meus := AgendaCamada{Chave: CamadaMeus, Nome: "Meus itens", Permissao: PermVer, Estado: "ok"}
		if !quer(CamadaMeus) {
			meus.Estado = "desligada"
		} else {
			itens, err := s.proprios(ctx, tx, dono, f, de, ate, lojas, filtrar, hoje, agora)
			if err != nil {
				return err
			}
			meus.Quantidade = len(itens)
			out.Itens = append(out.Itens, itens...)
		}
		out.Camadas = append(out.Camadas, meus)
		if f.Abertos {
			return nil // «Tarefas» e «Retornos»: só os itens próprios em aberto
		}
		// Camadas do sistema.
		filtro := Filtro{De: f.De, Ate: f.Ate, Lojas: lojas, FiltrarLojas: filtrar, UserID: dono, Equipe: f.Escopo == EscopoEquipe, Pessoas: f.Pessoas}
		for _, pv := range s.lista() {
			if pc, ok := pv.(provedorCondicional); ok {
				if usa, err := pc.Ativo(ctx, tx, filtro); err != nil {
					return err
				} else if !usa {
					continue
				}
			}
			info := pv.Camada()
			c := AgendaCamada{Chave: info.Chave, Nome: info.Nome, Permissao: info.Permissao, Estado: "ok"}
			switch {
			case !podeCamada(authctx.With(ctx, p), pv):
				c.Estado = "trancada"
			case !quer(info.Chave):
				c.Estado = "desligada"
			default:
				itens, err := rodaProvedor(ctx, tx, pv, filtro)
				if err != nil {
					slog.WarnContext(ctx, "agenda: camada indisponível", "camada", info.Chave, "err", err)
					c.Estado = "indisponivel"
				} else {
					for i := range itens {
						itens[i].Camada = info.Chave
						itens[i].SomenteLeitura = true
						itens[i].Visibilidade = "equipe"
						if itens[i].Quantidade == 0 {
							itens[i].Quantidade = 1
						}
						if itens[i].Lembretes == nil {
							itens[i].Lembretes = []AgendaLembrete{}
						}
					}
					c.Quantidade = len(itens)
					out.Itens = append(out.Itens, itens...)
				}
			}
			out.Camadas = append(out.Camadas, c)
		}
		return nil
	})
	if err != nil {
		return AgendaVisao{}, err
	}
	sort.SliceStable(out.Itens, func(i, j int) bool {
		a, b := out.Itens[i], out.Itens[j]
		if !a.Inicio.Equal(b.Inicio) {
			return a.Inicio.Before(b.Inicio)
		}
		if (a.Camada == CamadaMeus) != (b.Camada == CamadaMeus) {
			return a.Camada == CamadaMeus
		}
		return a.Titulo < b.Titulo
	})
	return out, nil
}

// rodaProvedor executa o provedor num savepoint, para que um erro de SQL não aborte a transação da agenda.
func rodaProvedor(ctx context.Context, tx pgx.Tx, pv Provedor, f Filtro) (itens []AgendaItem, err error) {
	defer jobs.Proteger(ctx, "agenda: pânico no provedor", func(any) {
		itens, err = nil, apperr.InvalidMsg("falha no provedor") // db.ComSavepoint já desfez o savepoint antes do pânico seguir
	})
	err = db.ComSavepoint(ctx, tx, func(sp pgx.Tx) error {
		var e error
		itens, e = pv.Itens(ctx, sp, f)
		return e
	})
	if err != nil {
		return nil, err
	}
	return itens, nil
}

func lojaDoFiltro(s string) string {
	if s == "" {
		return "todas"
	}
	return s
}

// intervalo valida as datas (inclusive) e o tamanho do intervalo.
func intervalo(de, ate string) (time.Time, time.Time, error) {
	d, err1 := meiaNoite(de)
	a, err2 := meiaNoite(ate)
	if err1 != nil || err2 != nil {
		return d, a, apperr.Invalid(map[string]string{"de": "Informe «de» e «ate» como AAAA-MM-DD."})
	}
	if a.Before(d) {
		return d, a, apperr.Invalid(map[string]string{"ate": "«ate» não pode ser antes de «de»."})
	}
	if a.Sub(d) > maxDias*24*time.Hour {
		return d, a, apperr.Invalid(map[string]string{"ate": "O intervalo máximo da agenda é de 93 dias."})
	}
	return d, a, nil
}

func camadasOcultas(ctx context.Context, tx pgx.Tx, user uuid.UUID) ([]string, error) {
	var o []string
	err := tx.QueryRow(ctx, `SELECT camadas_ocultas FROM agenda_preferencias WHERE user_id = $1`, user).Scan(&o)
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	return o, err
}

// proprios lê os itens da tabela agenda_itens do intervalo (ou, com Abertos, as tarefas e os retornos em aberto até o fim dele).
func (s *Service) proprios(ctx context.Context, tx pgx.Tx, dono uuid.UUID, f AgendaFiltro, de, ate time.Time, lojas []uuid.UUID, filtrar bool, hoje string, agora time.Time) ([]AgendaItem, error) {
	part, err := minhasParticipacoes(ctx, tx, dono)
	if err != nil {
		return nil, err
	}
	cd := db.NovasCondicoes()
	add := cd.Param
	onde := []string{"i.deleted_at IS NULL"}
	fim := ate.AddDate(0, 0, 1)
	if f.OrigemID != uuid.Nil {
		onde = append(onde, "i.origem_tipo = "+add(f.OrigemTipo), "i.origem_id = "+add(f.OrigemID))
	} else if f.Abertos {
		onde = append(onde, "i.concluido_em IS NULL", "i.tipo IN ('tarefa', 'retorno')", "i.inicio < "+add(fim))
	} else {
		// A série repetida é expandida abaixo; a que começa depois do intervalo também vem se uma ocorrência foi movida para dentro dele (ROB-149).
		onde = append(onde, "((i.inicio < "+add(fim)+" AND (coalesce(i.fim, i.inicio) >= "+add(de)+" OR i.rrule <> '')) OR (i.rrule <> '' AND EXISTS ("+
			"SELECT 1 FROM agenda_excecoes x WHERE x.item_id = i.id AND x.acao = '"+acaoAlterada+"' AND x.inicio >= "+add(de)+" AND x.inicio < "+add(fim)+")))")
	}
	if len(f.Tipos) > 0 {
		onde = append(onde, "i.tipo = ANY("+add(f.Tipos)+")")
	}
	if f.Escopo == EscopoEquipe {
		if len(f.Pessoas) > 0 {
			ps := add(f.Pessoas)
			onde = append(onde, "(i.dono_id = ANY("+ps+") OR EXISTS (SELECT 1 FROM agenda_participantes ap WHERE ap.item_id = i.id AND ap.user_id = ANY("+ps+") AND ap.resposta <> 'recusado'))")
		}
		if filtrar {
			onde = append(onde, "(i.dono_id = "+add(dono)+" OR i.loja_id IS NULL OR i.loja_id = ANY("+add(lojas)+"))")
		}
	} else {
		meu := "i.dono_id = " + add(dono)
		if ids := idsAceitos(part); len(ids) > 0 {
			meu = "(" + meu + " OR i.id = ANY(" + add(ids) + "))" // tarefa atribuída e compromisso aceito ou pendente de outra pessoa
		}
		onde = append(onde, meu)
		if filtrar {
			onde = append(onde, "(i.loja_id IS NULL OR i.loja_id = ANY("+add(lojas)+"))")
		}
	}
	rows, err := tx.Query(ctx, `SELECT `+colunasItem+fromItem+` WHERE `+strings.Join(onde, " AND ")+` ORDER BY i.inicio, i.created_at LIMIT 1001`, cd.Args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AgendaItem{}
	for rows.Next() {
		it, err := lerItem(rows, dono, hoje, agora, part)
		if err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	out = db.TetoLista(ctx, "agenda", out, 1000)
	if err := ligarOrigens(ctx, tx, out); err != nil {
		return nil, err
	}
	if f.OrigemID == uuid.Nil { // «Tarefas desta conta» mostra a série como um item só, de qualquer data
		if out, err = expandirSeries(ctx, tx, out, f.Abertos, de, ate, hoje, agora); err != nil {
			return nil, err
		}
	}
	if err := anexarParticipantes(ctx, tx, out); err != nil {
		return nil, err
	}
	ids := []uuid.UUID{}
	for _, it := range out {
		if !it.SomenteLeitura {
			ids = append(ids, uuid.MustParse(it.ID))
		}
	}
	ls, err := lembretesDe(ctx, tx, ids, dono)
	if err != nil {
		return nil, err
	}
	for i := range out {
		if l, ok := ls[out[i].ID]; ok {
			out[i].Lembretes = l
		}
	}
	return out, nil
}

// Hoje resume o dia para o Painel e o Modo vendedor: o que falta hoje e os contadores de tarefas e retornos em aberto.
func (s *Service) Hoje(ctx context.Context) (AgendaHoje, error) {
	if err := perms.Require(ctx, PermVer); err != nil {
		return AgendaHoje{}, err
	}
	hoje := br.Hoje()
	v, err := s.Visao(ctx, AgendaFiltro{De: hoje, Ate: hoje, Escopo: EscopoMinhas})
	if err != nil {
		return AgendaHoje{}, err
	}
	out := AgendaHoje{Data: hoje, Proximos: []AgendaItem{}, Camadas: v.Camadas}
	agora := time.Now()
	for _, it := range v.Itens {
		if it.Concluido {
			continue
		}
		out.ItensHoje++
		// O que ainda não passou: com hora, a partir de agora; o dia todo e os agrupados do sistema ficam até o fim do dia.
		if it.DiaTodo || it.Camada != CamadaMeus || it.Inicio.After(agora.Add(-time.Hour)) {
			if len(out.Proximos) < 8 {
				out.Proximos = append(out.Proximos, it)
			}
		}
	}
	abertos, err := s.Visao(ctx, AgendaFiltro{De: hoje, Ate: hoje, Escopo: EscopoMinhas, Abertos: true, Camadas: []string{CamadaMeus}})
	if err != nil {
		return AgendaHoje{}, err
	}
	for _, it := range abertos.Itens {
		switch it.Tipo {
		case TipoTarefa:
			out.TarefasAbertas++
		case TipoRetorno:
			out.RetornosAbertos++
		}
		if it.Atrasado {
			out.Atrasados++
		}
	}
	return out, nil
}

// pessoasNoEscopo cruza as pessoas escolhidas na visão de equipe com o escopo da agenda: sem corte, as escolhidas (vazio: todas); com corte,
// só as que o escopo alcança, e vazio vira «a pessoa e quem ela alcança».
func pessoasNoEscopo(pedidas []uuid.UUID, pred acesso.Predicado, dono uuid.UUID) []uuid.UUID {
	if !pred.Restrito() {
		return pedidas
	}
	if len(pedidas) == 0 {
		return slices.Clone(pred.Usuarios())
	}
	var dentro []uuid.UUID
	for _, u := range pedidas {
		if pred.PermiteUsuario(u) {
			dentro = append(dentro, u)
		}
	}
	if len(dentro) == 0 {
		return []uuid.UUID{dono}
	}
	return dentro
}
