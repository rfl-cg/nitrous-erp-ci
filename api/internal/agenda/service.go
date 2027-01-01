package agenda

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/edicao"
	"nitrous/api/internal/platform/mail"
	"nitrous/api/internal/platform/mensageria"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
)

// msgSemDono é o 403 de quem não tem pessoa por trás (perms.Dono).
const msgSemDono = "A agenda é de quem está logado."

// Service é o serviço da Agenda. Os provedores das camadas do sistema se registram aqui (veja provedores.go).
type Service struct {
	db   *db.DB
	mail mail.Sender

	mensagens *mensageria.Service // AG-13: nil = sem WhatsApp

	mu         sync.RWMutex
	provedores []Provedor

	appURL  string
	relogio func() time.Time // nil: time.Now; os testes fixam a hora do resumo diário (AG-10)

	ical icalConfig // AGE-01: feed iCal por link secreto (veja ical_service.go)
}

// New cria o serviço com os provedores de F1 (vendas, financeiro, aniversários, entregas, visitas e estoque).
func New(d *db.DB, m mail.Sender) *Service {
	s := &Service{db: d, mail: m}
	s.Registrar(provedorVendas{}, provedorFinanceiro{}, provedorAniversarios{}, provedorEntregas{}, provedorVisitas{}, provedorEstoque{}, provedorRetomadas{}, provedorEntregasCompra{}, provedorCheques{}, provedorFiscal{}, provedorMarketing{}, provedorObrigacoes{}, provedorCadencias{}, provedorGoogleAgenda(), provedorOutlook())
	return s
}

// Registrar acrescenta provedores de camada (um por módulo). Um provedor com a mesma chave substitui o anterior.
func (s *Service) Registrar(ps ...Provedor) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, p := range ps {
		i := slices.IndexFunc(s.provedores, func(x Provedor) bool { return x.Camada().Chave == p.Camada().Chave })
		if i >= 0 {
			s.provedores[i] = p
		} else {
			s.provedores = append(s.provedores, p)
		}
	}
}

func (s *Service) lista() []Provedor {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return slices.Clone(s.provedores)
}

// agora é o relógio do serviço (o resumo diário usa a hora de Brasília).
func (s *Service) agora() time.Time {
	if s.relogio != nil {
		return s.relogio()
	}
	return time.Now()
}

// ComAppURL guarda o endereço do app (o resumo diário põe o link da Agenda).
func (s *Service) ComAppURL(url string) *Service { s.appURL = strings.TrimRight(url, "/"); return s }

// ComRelogio troca o relógio do resumo diário (só para teste).
func (s *Service) ComRelogio(f func() time.Time) *Service { s.relogio = f; return s }

func diaDe(t time.Time) string { return t.In(br.Fuso).Format(time.DateOnly) }

func meiaNoite(dia string) (time.Time, error) {
	if t, ok := br.DataISOEm(dia, br.Fuso); ok {
		return t, nil
	}
	return time.Time{}, errDiaInvalido
}

// errDiaInvalido é o erro de meiaNoite: quem chama só confere se houve erro e diz a própria mensagem.
var errDiaInvalido = errors.New("dia fora do formato AAAA-MM-DD")

// normaliza o início e o fim de um item: em «dia todo» vale a meia-noite de Brasília do dia, e o fim some.
func normaliza(inicio time.Time, fim *time.Time, diaTodo bool) (time.Time, *time.Time) {
	if diaTodo {
		d, _ := meiaNoite(diaDe(inicio))
		return d, nil
	}
	return inicio, fim
}

// Tetos de um item: os mesmos das tags da API (tipos.go) e dos CHECKs do banco (migrations 0250 e 1290).
const (
	maxTitulo    = 160
	maxDescricao = 2000
	maxLocal     = 160
	maxResultado = 500
	maxRepetir   = 200
	maxLembretes = 6
	maxAntesMin  = 20160
)

func valida(in *AgendaItemInput) error {
	f := apperr.Fields{}
	in.Titulo = strings.TrimSpace(in.Titulo)
	if in.Titulo == "" {
		f.Add("titulo", "Informe o título.")
	}
	// Os tetos dos CHECKs do banco e das tags da API: o MCP e os jobs só passam por aqui (ROB-142).
	texto.Cabe(f, "titulo", in.Titulo, maxTitulo, "O título")
	texto.Cabe(f, "descricao", strings.TrimSpace(in.Descricao), maxDescricao, "A descrição")
	texto.Cabe(f, "local", strings.TrimSpace(in.Local), maxLocal, "O local")
	switch in.Tipo {
	case TipoCompromisso, TipoTarefa, TipoLembrete, TipoRetorno:
	default:
		f.Add("tipo", "Tipo inválido (compromisso, tarefa, lembrete ou retorno).")
	}
	if in.Tipo == TipoRetorno && in.PessoaID == nil {
		f.Add("pessoa_id", "Escolha o cliente do retorno.")
	}
	if in.Inicio.IsZero() {
		f.Add("inicio", "Informe quando.")
	}
	if in.Fim != nil && in.Fim.Before(in.Inicio) {
		f.Add("fim", "O fim não pode ser anterior ao início.")
	}
	if in.Visibilidade == "" {
		in.Visibilidade = "equipe"
	}
	if (in.OrigemTipo == "") != (in.OrigemID == nil) {
		f.Add("origem_id", "Informe o tipo e o id da origem juntos.")
	}
	texto.CabeLista(f, "lembretes", len(in.Lembretes), maxLembretes, "A lista de lembretes")
	for _, l := range in.Lembretes {
		if l.Canal != "sino" && l.Canal != "email" {
			f.Add("lembretes", "Canal de lembrete inválido (sino ou e-mail).")
		} else if l.AntesMin < 0 || l.AntesMin > maxAntesMin {
			f.Add("lembretes", "A antecedência do lembrete vai de 0 a 20160 minutos (14 dias).")
		}
	}
	if texto.Cabe(f, "repetir", in.Repetir, maxRepetir, "A repetição") && in.Repetir != "" {
		r, err := ParseRegra(in.Repetir)
		if err != nil {
			f.Add("repetir", "Repetição inválida.")
		} else {
			in.Repetir = r.semEncolher(in.Inicio).String()
		}
	}
	return f.Err()
}

// conferir garante que a loja, o cliente e a origem informados são da empresa (e a loja é uma a que a pessoa tem acesso).
func conferir(ctx context.Context, tx pgx.Tx, loja, pessoa *uuid.UUID, origemTipo string, origem *uuid.UUID) error {
	if loja != nil {
		if err := perms.RequireLoja(ctx, tx, *loja); err != nil {
			return err
		}
		var ok bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM lojas WHERE id = $1)`, *loja).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return apperr.Invalid(map[string]string{"loja_id": "Loja não encontrada."})
		}
	}
	if pessoa != nil {
		var ok bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pessoas WHERE id = $1 AND deleted_at IS NULL)`, *pessoa).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return apperr.Invalid(map[string]string{"pessoa_id": "Cliente não encontrado."})
		}
	}
	if origem != nil {
		if reg, ok := origensRegistro[origemTipo]; ok {
			return conferirRegistro(ctx, tx, reg, *origem)
		}
		tabela := map[string]string{"pedido": "pedidos", "pessoa": "pessoas", "visita": "visitas"}[origemTipo]
		if tabela == "" {
			return apperr.Invalid(map[string]string{"origem_tipo": "Origem inválida."})
		}
		var ok bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM `+tabela+` WHERE id = $1)`, *origem).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return apperr.Invalid(map[string]string{"origem_id": "Registro de origem não encontrado."})
		}
	}
	return nil
}

// GravarItemTx grava um item próprio de `dono` numa transação já aberta: confere loja, cliente e origem, normaliza o «dia todo»,
// aplica os lembretes padrão das preferências (quando `in.Lembretes` é nulo) e registra a auditoria. É o mesmo caminho de Criar;
// outros módulos que geram tarefas para uma pessoa (ex.: a lista de espera do estoque) usam esta função em vez de gravar na tabela.
func GravarItemTx(ctx context.Context, tx pgx.Tx, dono uuid.UUID, in AgendaItemInput) (uuid.UUID, error) {
	if err := valida(&in); err != nil {
		return uuid.Nil, err
	}
	inicio, fim := normaliza(in.Inicio, in.Fim, in.DiaTodo)
	if err := conferir(ctx, tx, in.LojaID, in.PessoaID, in.OrigemTipo, in.OrigemID); err != nil {
		return uuid.Nil, err
	}
	var id uuid.UUID
	if err := tx.QueryRow(ctx, `INSERT INTO agenda_itens (tenant_id, loja_id, tipo, titulo, descricao, local, inicio, fim, dia_todo, dono_id, visibilidade, pessoa_id, origem_tipo, origem_id, rrule)
		VALUES (app_tenant(), $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14) RETURNING id`,
		in.LojaID, in.Tipo, in.Titulo, strings.TrimSpace(in.Descricao), strings.TrimSpace(in.Local), inicio, fim, in.DiaTodo, dono, in.Visibilidade, in.PessoaID, in.OrigemTipo, in.OrigemID, in.Repetir).Scan(&id); err != nil {
		return uuid.Nil, err
	}
	lembretes := in.Lembretes
	if in.Lembretes == nil {
		var err error
		if lembretes, err = lembretesPadrao(ctx, tx, dono); err != nil {
			return uuid.Nil, err
		}
	}
	if err := regravarLembretesItem(ctx, tx, id, dono, inicio, in.DiaTodo, in.Repetir, lembretes); err != nil {
		return uuid.Nil, err
	}
	return id, audit.Log(ctx, tx, "agenda_item", id, "criado", map[string]any{"tipo": in.Tipo, "titulo": in.Titulo})
}

// Criar grava um item próprio (a pessoa logada é a dona).
func (s *Service) Criar(ctx context.Context, in AgendaItemInput) (AgendaItem, error) {
	if err := perms.Require(ctx, PermEditar); err != nil {
		return AgendaItem{}, err
	}
	_, dono, err := perms.Dono(ctx, msgSemDono)
	if err != nil {
		return AgendaItem{}, err
	}
	if err := valida(&in); err != nil {
		return AgendaItem{}, err
	}
	if in.AtribuirA != nil || len(in.Convidados) > 0 {
		if err := perms.Require(ctx, PermAtribuir); err != nil {
			return AgendaItem{}, err
		}
	}
	var out AgendaItem
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		id, err := GravarItemTx(ctx, tx, dono, in)
		if err != nil {
			return err
		}
		if in.AtribuirA != nil || len(in.Convidados) > 0 {
			novo, err := obter(ctx, tx, id, dono)
			if err != nil {
				return err
			}
			if err := definirParticipantes(ctx, tx, novo, dono, AgendaParticipantesInput{AtribuirA: in.AtribuirA, Convidados: in.Convidados}); err != nil {
				return err
			}
		}
		out, err = obter(ctx, tx, id, dono)
		return err
	})
	return out, err
}

// Obter devolve um item próprio ou, com agenda.equipe.ver, de outra pessoa (o privado volta como «Ocupado»).
func (s *Service) Obter(ctx context.Context, id uuid.UUID) (AgendaItem, error) {
	if err := perms.Require(ctx, PermVer); err != nil {
		return AgendaItem{}, err
	}
	_, dono, err := perms.Dono(ctx, msgSemDono)
	if err != nil {
		return AgendaItem{}, err
	}
	var out AgendaItem
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		out, err = obter(ctx, tx, id, dono)
		if err != nil {
			return err
		}
		if out.DonoID != nil && *out.DonoID != dono && out.MeuPapel == "" {
			pred, err := acesso.Escopo(ctx, tx, acesso.DomAgenda, acesso.OpVer)
			if err != nil {
				return err
			}
			if !pred.PermiteUsuario(*out.DonoID) {
				return apperr.NotFound("Item da agenda")
			}
			// Como na listagem: o item de outra pessoa numa loja a que quem pede não tem acesso não aparece.
			if out.LojaID != nil && perms.RequireLoja(ctx, tx, *out.LojaID) != nil {
				return apperr.NotFound("Item da agenda")
			}
		}
		return nil
	})
	return out, err
}

const colunasItem = `i.id, i.tipo, i.titulo, i.descricao, i.local, i.inicio, i.fim, i.dia_todo, i.concluido_em, i.resultado, i.dono_id, coalesce(u.nome, ''),
	i.visibilidade, i.loja_id, i.pessoa_id, coalesce(nullif(p.nome, ''), nullif(p.razao_social, ''), ''), i.origem_tipo, i.origem_id, i.rrule`

const fromItem = ` FROM agenda_itens i JOIN users u ON u.id = i.dono_id LEFT JOIN pessoas p ON p.id = i.pessoa_id`

// lerItem lê uma linha de colunasItem. part são as participações de quem pede (nil: nenhuma): quem participa de um item de outra pessoa o
// vê inteiro, mesmo o privado, e o tarefa atribuída pode concluir.
func lerItem(r pgx.Row, quem uuid.UUID, hoje string, agora time.Time, part map[string]minhaPart) (AgendaItem, error) {
	var it AgendaItem
	var dono uuid.UUID
	if err := r.Scan(&it.ID, &it.Tipo, &it.Titulo, &it.Descricao, &it.Local, &it.Inicio, &it.Fim, &it.DiaTodo, &it.ConcluidoEm, &it.Resultado, &dono, &it.DonoNome,
		&it.Visibilidade, &it.LojaID, &it.PessoaID, &it.PessoaNome, &it.OrigemTipo, &it.OrigemID, &it.Repetir); err != nil {
		return it, err
	}
	it.Camada = CamadaMeus
	it.Repetir = regraGravada(it.Repetir, it.Inicio)
	it.DonoID = &dono
	it.Concluido = it.ConcluidoEm != nil
	it.Dia = diaDe(it.Inicio)
	it.Quantidade = 1
	it.Lembretes = []AgendaLembrete{}
	calculaAtraso(&it, hoje, agora)
	it.Link = "/agenda?item=" + it.ID
	if dono != quem {
		it.SomenteLeitura = true
		mp, participa := part[it.ID]
		if participa {
			it.MeuPapel, it.MinhaResposta = mp.papel, mp.resposta
			it.PodeConcluir = mp.papel == PapelAtribuido && mp.resposta != RespRecusado && (it.Tipo == TipoTarefa || it.Tipo == TipoRetorno)
		}
		if it.Visibilidade == "privado" && !(participa && mp.resposta != RespRecusado) {
			it.Ocupado = true
			it.Titulo, it.Descricao, it.Local, it.Resultado, it.PessoaNome = "Ocupado", "", "", "", ""
			it.PessoaID, it.OrigemID, it.OrigemTipo, it.LojaID = nil, nil, "", nil
			it.Link = ""
		}
	}
	return it, nil
}

// calculaAtraso marca a tarefa ou o retorno em aberto cujo dia (ou cuja hora) já passou.
func calculaAtraso(it *AgendaItem, hoje string, agora time.Time) {
	it.Atrasado = false
	if it.Concluido || (it.Tipo != TipoTarefa && it.Tipo != TipoRetorno) {
		return
	}
	if it.DiaTodo {
		it.Atrasado = it.Dia < hoje
		return
	}
	fim := it.Inicio
	if it.Fim != nil {
		fim = *it.Fim
	}
	it.Atrasado = fim.Before(agora)
}

func obter(ctx context.Context, tx pgx.Tx, id, quem uuid.UUID) (AgendaItem, error) {
	part, err := minhasParticipacoes(ctx, tx, quem)
	if err != nil {
		return AgendaItem{}, err
	}
	it, err := lerItem(tx.QueryRow(ctx, `SELECT `+colunasItem+fromItem+` WHERE i.id = $1 AND i.deleted_at IS NULL`, id), quem, br.Hoje(), time.Now(), part)
	if err == pgx.ErrNoRows {
		return it, apperr.NotFound("Item da agenda")
	}
	if err != nil {
		return it, err
	}
	um := []AgendaItem{it}
	if err := anexarParticipantes(ctx, tx, um); err != nil {
		return it, err
	}
	if err := ligarOrigens(ctx, tx, um); err != nil {
		return it, err
	}
	it = um[0]
	if !it.SomenteLeitura {
		ls, err := lembretesDe(ctx, tx, []uuid.UUID{uuid.MustParse(it.ID)}, quem)
		if err != nil {
			return it, err
		}
		it.Lembretes = ls[it.ID]
		if it.Lembretes == nil {
			it.Lembretes = []AgendaLembrete{}
		}
	}
	return it, nil
}

// lembretesDe devolve os lembretes (sem a soneca) de cada item, da pessoa.
func lembretesDe(ctx context.Context, tx pgx.Tx, ids []uuid.UUID, user uuid.UUID) (map[string][]AgendaLembrete, error) {
	out := map[string][]AgendaLembrete{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := tx.Query(ctx, `SELECT DISTINCT item_id::text, antes_min, canal FROM agenda_lembretes WHERE item_id = ANY($1) AND user_id = $2 AND NOT soneca ORDER BY antes_min, canal`, ids, user)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var l AgendaLembrete
		if err := rows.Scan(&id, &l.AntesMin, &l.Canal); err != nil {
			return nil, err
		}
		out[id] = append(out[id], l)
	}
	return out, rows.Err()
}

// Alterar muda os campos informados de um item próprio (arrastar para reagendar manda inicio e fim).
func (s *Service) Alterar(ctx context.Context, id uuid.UUID, in AgendaItemAlteracao) (AgendaItem, error) {
	if err := perms.Require(ctx, PermEditar); err != nil {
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
			return apperr.Forbidden("Só quem criou o item pode alterá-lo.")
		}
		if in.LojaID != nil && (atual.LojaID == nil || *atual.LojaID != *in.LojaID) {
			// Quem participa precisa ter acesso à loja nova (AG-08).
			if err := conferirParticipantesNaLoja(ctx, tx, id, in.LojaID); err != nil {
				return err
			}
		}
		if atual.Repetir != "" || (in.Repetir != nil && *in.Repetir != "") {
			// Item com repetição (ou que passa a repetir): escopo «só esta / esta e as próximas / todas» em serie.go.
			novo, err := s.alterarRecorrente(ctx, tx, atual, dono, in)
			if err != nil {
				return err
			}
			out = novo
			return nil
		}
		e, reagendou := mesclaAlteracao(atual, in)
		if err := valida(&e); err != nil {
			return err
		}
		inicio, fim := normaliza(e.Inicio, e.Fim, e.DiaTodo)
		if err := conferir(ctx, tx, in.LojaID, in.PessoaID, "", nil); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE agenda_itens SET titulo = $2, descricao = $3, local = $4, inicio = $5, fim = $6, dia_todo = $7, loja_id = $8, visibilidade = $9, pessoa_id = $10, updated_at = now() WHERE id = $1`,
			id, e.Titulo, strings.TrimSpace(e.Descricao), strings.TrimSpace(e.Local), inicio, fim, e.DiaTodo, e.LojaID, e.Visibilidade, e.PessoaID); err != nil {
			return err
		}
		if (reagendou || in.Lembretes != nil) && !atual.Concluido {
			ls := atual.Lembretes
			if in.Lembretes != nil {
				ls = *in.Lembretes
			}
			if err := regravarLembretes(ctx, tx, id, dono, inicio, e.DiaTodo, ls); err != nil {
				return err
			}
		}
		if err := audit.Log(ctx, tx, "agenda_item", id, "alterado", map[string]any{"titulo": e.Titulo, "reagendado": reagendou}); err != nil {
			return err
		}
		out, err = obter(ctx, tx, id, dono)
		return err
	})
	return out, err
}

// mesclaAlteracao aplica sobre o item atual só o que veio preenchido; reagendou diz se o horário mudou.
func mesclaAlteracao(atual AgendaItem, in AgendaItemAlteracao) (e AgendaItemInput, reagendou bool) {
	e = AgendaItemInput{Tipo: atual.Tipo, Titulo: atual.Titulo, Descricao: atual.Descricao, Local: atual.Local, Inicio: atual.Inicio, Fim: atual.Fim,
		DiaTodo: atual.DiaTodo, LojaID: atual.LojaID, Visibilidade: atual.Visibilidade, PessoaID: atual.PessoaID, OrigemTipo: atual.OrigemTipo, OrigemID: atual.OrigemID}
	if in.Titulo != nil {
		e.Titulo = *in.Titulo
	}
	if in.Descricao != nil {
		e.Descricao = *in.Descricao
	}
	if in.Local != nil {
		e.Local = *in.Local
	}
	if in.Inicio != nil {
		// Reagendar mantém a duração quando só o início veio.
		if in.Fim == nil && !in.SemFim && e.Fim != nil {
			d := e.Fim.Sub(e.Inicio)
			f := in.Inicio.Add(d)
			e.Fim = &f
		}
		e.Inicio, reagendou = *in.Inicio, true
	}
	if in.Fim != nil {
		e.Fim, reagendou = in.Fim, true
	}
	if in.SemFim {
		e.Fim, reagendou = nil, true
	}
	if in.DiaTodo != nil {
		e.DiaTodo, reagendou = *in.DiaTodo, true
	}
	if in.LojaID != nil {
		e.LojaID = in.LojaID
	}
	if in.Visibilidade != nil {
		e.Visibilidade = *in.Visibilidade
	}
	if in.PessoaID != nil {
		e.PessoaID = in.PessoaID
	}
	return e, reagendou
}

// Excluir apaga (de forma lógica) um item próprio e os lembretes que ainda não saíram.
func (s *Service) Excluir(ctx context.Context, id uuid.UUID, conferir ...edicao.Conferencia) error {
	return s.ExcluirOcorrencia(ctx, id, "", "", conferir...)
}

// ExcluirOcorrencia exclui um item; num item com repetição, escopo (so_esta, esta_e_proximas ou todas, o padrão) e o dia da ocorrência (AAAA-MM-DD).
func (s *Service) ExcluirOcorrencia(ctx context.Context, id uuid.UUID, escopo, ocorrencia string, conferir ...edicao.Conferencia) error {
	if err := perms.Require(perms.SemPlano(ctx), PermEditar); err != nil {
		return err
	}
	_, dono, err := perms.Dono(ctx, msgSemDono)
	if err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		atual, err := obter(ctx, tx, id, dono)
		if err != nil {
			return err
		}
		if atual.DonoID == nil || *atual.DonoID != dono {
			return apperr.Forbidden("Só quem criou o item pode excluí-lo.")
		}
		if err := edicao.ConferirTudo(ctx, tx, conferir); err != nil {
			return err
		}
		if atual.Repetir != "" {
			if feito, err := excluirNaSerie(ctx, tx, atual, escopo, ocorrencia); err != nil || feito {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE agenda_itens SET deleted_at = now(), updated_at = now() WHERE id = $1`, id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM agenda_lembretes WHERE item_id = $1 AND disparado_em IS NULL`, id); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "agenda_item", id, "excluido", map[string]any{"titulo": atual.Titulo})
	})
}

// Concluir marca uma tarefa ou um retorno como feito (repetir não muda a hora). Os lembretes pendentes saem.
func (s *Service) Concluir(ctx context.Context, id uuid.UUID, in AgendaConcluirInput) (AgendaItem, error) {
	return s.mudaConclusao(ctx, id, true, strings.TrimSpace(in.Resultado), in.Ocorrencia)
}

// Reabrir desfaz a conclusão.
func (s *Service) Reabrir(ctx context.Context, id uuid.UUID) (AgendaItem, error) {
	return s.ReabrirOcorrencia(ctx, id, "")
}

// ReabrirOcorrencia desfaz a conclusão; num item com repetição, a da ocorrência do dia informado.
func (s *Service) ReabrirOcorrencia(ctx context.Context, id uuid.UUID, ocorrencia string) (AgendaItem, error) {
	return s.mudaConclusao(ctx, id, false, "", ocorrencia)
}

func (s *Service) mudaConclusao(ctx context.Context, id uuid.UUID, concluir bool, resultado, ocorrencia string) (AgendaItem, error) {
	if err := perms.Require(perms.SemPlano(ctx), PermEditar); err != nil {
		return AgendaItem{}, err
	}
	_, dono, err := perms.Dono(ctx, msgSemDono)
	if err != nil {
		return AgendaItem{}, err
	}
	f := apperr.Fields{}
	texto.Cabe(f, "resultado", resultado, maxResultado, "O resultado")
	if err := f.Err(); err != nil {
		return AgendaItem{}, err
	}
	var out AgendaItem
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		atual, err := obter(ctx, tx, id, dono)
		if err != nil {
			return err
		}
		ehDono := atual.DonoID != nil && *atual.DonoID == dono
		if !ehDono && !atual.PodeConcluir {
			return apperr.Forbidden("Só quem criou o item, ou quem recebeu a tarefa, pode concluí-lo.")
		}
		if atual.Tipo != TipoTarefa && atual.Tipo != TipoRetorno {
			return apperr.Conflict("Só tarefa e retorno têm conclusão.")
		}
		if atual.Repetir != "" {
			// Numa série repetida, concluir vale só para a ocorrência.
			out, err = concluirOcorrencia(ctx, tx, atual, dono, concluir, resultado, ocorrencia)
			return err
		}
		if concluir {
			if !atual.Concluido {
				if _, err := tx.Exec(ctx, `UPDATE agenda_itens SET concluido_em = now(), concluido_por = $2, resultado = $3, updated_at = now() WHERE id = $1`, id, dono, resultado); err != nil {
					return err
				}
				if _, err := tx.Exec(ctx, `DELETE FROM agenda_lembretes WHERE item_id = $1 AND disparado_em IS NULL`, id); err != nil {
					return err
				}
			}
		} else if atual.Concluido {
			if _, err := tx.Exec(ctx, `UPDATE agenda_itens SET concluido_em = NULL, concluido_por = NULL, resultado = '', updated_at = now() WHERE id = $1`, id); err != nil {
				return err
			}
			if ehDono {
				if err := regravarLembretes(ctx, tx, id, dono, atual.Inicio, atual.DiaTodo, atual.Lembretes); err != nil {
					return err
				}
			}
		}
		acao := map[bool]string{true: "concluido", false: "reaberto"}[concluir]
		if err := audit.Log(ctx, tx, "agenda_item", id, acao, map[string]any{"titulo": atual.Titulo}); err != nil {
			return err
		}
		out, err = obter(ctx, tx, id, dono)
		return err
	})
	return out, err
}

// Soneca adia o aviso de um item: avisa de novo no sino daqui a alguns minutos.
func (s *Service) Soneca(ctx context.Context, id uuid.UUID, in AgendaSonecaInput) (AgendaItem, error) {
	if err := perms.Require(ctx, PermEditar); err != nil {
		return AgendaItem{}, err
	}
	_, dono, err := perms.Dono(ctx, msgSemDono)
	if err != nil {
		return AgendaItem{}, err
	}
	if in.Minutos < 1 || in.Minutos > 1440 {
		return AgendaItem{}, apperr.Invalid(map[string]string{"minutos": "Informe de 1 a 1440 minutos."})
	}
	var out AgendaItem
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		atual, err := obter(ctx, tx, id, dono)
		if err != nil {
			return err
		}
		if atual.DonoID == nil || *atual.DonoID != dono {
			return apperr.Forbidden("Só quem criou o item pode adiar o aviso.")
		}
		if atual.Concluido {
			return apperr.Conflict("O item já está concluído.")
		}
		// Uma soneca por item: a nova substitui a que ainda não saiu.
		if _, err := tx.Exec(ctx, `DELETE FROM agenda_lembretes WHERE item_id = $1 AND user_id = $2 AND soneca AND disparado_em IS NULL`, id, dono); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO agenda_lembretes (tenant_id, item_id, user_id, antes_min, canal, soneca, disparar_em) VALUES (app_tenant(), $1, $2, 0, 'sino', true, now() + make_interval(mins => $3))`, id, dono, in.Minutos); err != nil {
			return err
		}
		if out, err = obter(ctx, tx, id, dono); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "agenda_item", id, "aviso_adiado", map[string]any{"minutos": in.Minutos})
	})
	return out, err
}

// ---------- Lembretes ----------

func lembretesPadrao(ctx context.Context, tx pgx.Tx, user uuid.UUID) ([]AgendaLembrete, error) {
	var min *int
	var email bool
	err := tx.QueryRow(ctx, `SELECT lembrete_min, lembrete_email FROM agenda_preferencias WHERE user_id = $1`, user).Scan(&min, &email)
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	if err != nil || min == nil {
		return nil, err
	}
	out := []AgendaLembrete{{AntesMin: *min, Canal: "sino"}}
	if email {
		out = append(out, AgendaLembrete{AntesMin: *min, Canal: "email"})
	}
	return out, nil
}

// horaDoAviso é a referência do lembrete: o início do item; num item de «dia todo», as 08:00 do dia.
func horaDoAviso(inicio time.Time, diaTodo bool) time.Time {
	if diaTodo {
		d, _ := meiaNoite(diaDe(inicio))
		return d.Add(8 * time.Hour)
	}
	return inicio
}

// regravarLembretes troca os lembretes (sem a soneca) do item pelos informados. Lembrete de hora que já passou não é criado; o de
// um item que ainda não começou, mas cuja antecedência já passou, sai no próximo minuto.
func regravarLembretes(ctx context.Context, tx pgx.Tx, item, user uuid.UUID, inicio time.Time, diaTodo bool, ls []AgendaLembrete) error {
	if _, err := tx.Exec(ctx, `DELETE FROM agenda_lembretes WHERE item_id = $1 AND NOT soneca`, item); err != nil {
		return err
	}
	ref := horaDoAviso(inicio, diaTodo)
	agora := time.Now()
	if ref.Before(agora) {
		return nil
	}
	return inserirLembretes(ctx, tx, item, user, ref, ls, nil)
}

// inserirLembretes grava os lembretes de uma hora de referência (sem apagar os anteriores). ocorrencia só vale na série repetida.
func inserirLembretes(ctx context.Context, tx pgx.Tx, item, user uuid.UUID, ref time.Time, ls []AgendaLembrete, ocorrencia *time.Time) error {
	agora := time.Now()
	vistos := map[AgendaLembrete]bool{}
	for _, l := range ls {
		if vistos[l] {
			continue
		}
		vistos[l] = true
		quando := ref.Add(-time.Duration(l.AntesMin) * time.Minute)
		if quando.Before(agora) {
			quando = agora
		}
		if _, err := tx.Exec(ctx, `INSERT INTO agenda_lembretes (tenant_id, item_id, user_id, antes_min, canal, disparar_em, ocorrencia) VALUES (app_tenant(), $1, $2, $3, $4, $5, $6)`, item, user, l.AntesMin, l.Canal, quando, ocorrencia); err != nil {
			return err
		}
	}
	return nil
}

// ---------- Preferências e pessoas ----------

// Preferencias devolve as escolhas da pessoa (o padrão quando ela nunca salvou).
func (s *Service) Preferencias(ctx context.Context) (AgendaPreferencias, error) {
	if err := perms.Require(ctx, PermVer); err != nil {
		return AgendaPreferencias{}, err
	}
	_, dono, err := perms.Dono(ctx, msgSemDono)
	if err != nil {
		return AgendaPreferencias{}, err
	}
	hora := resumoHoraPadrao
	whats := false
	out := AgendaPreferencias{CamadasOcultas: []string{}, VisaoPadrao: "semana", ResumoHora: &hora, LembreteWhatsApp: &whats}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `SELECT camadas_ocultas, visao_padrao, lembrete_min, lembrete_email, resumo_email, resumo_hora, lembrete_whatsapp FROM agenda_preferencias WHERE user_id = $1`, dono).
			Scan(&out.CamadasOcultas, &out.VisaoPadrao, &out.LembreteMin, &out.LembreteEmail, &out.ResumoEmail, &hora, &whats)
		if err == pgx.ErrNoRows {
			return nil
		}
		return err
	})
	if out.CamadasOcultas == nil {
		out.CamadasOcultas = []string{}
	}
	if err != nil {
		return out, err
	}
	// o aviso é acessório: a falha na consulta do WhatsApp não derruba as preferências
	if impedimento, err := s.impedimentoWhatsApp(ctx, dono); err != nil {
		slog.WarnContext(ctx, "agenda: aviso do WhatsApp indisponível", "err", err)
	} else {
		out.WhatsAppImpedimento = impedimento
	}
	return out, nil
}

// SalvarPreferencias grava as escolhas da pessoa.
func (s *Service) SalvarPreferencias(ctx context.Context, in AgendaPreferencias) (AgendaPreferencias, error) {
	if err := perms.Require(ctx, PermVer); err != nil {
		return AgendaPreferencias{}, err
	}
	if p, ok := authctx.From(ctx); ok && p.Tipo != "usuario" {
		return AgendaPreferencias{}, apperr.Forbidden("As preferências da agenda são da sessão da pessoa.")
	}
	_, dono, err := perms.Dono(ctx, msgSemDono)
	if err != nil {
		return AgendaPreferencias{}, err
	}
	f := apperr.Fields{}
	// SEG-37: o teto vale também no MCP, que não lê a tag maxItems
	if !texto.CabeLista(f, "camadas_ocultas", len(in.CamadasOcultas), texto.MaxOpcoes, "A lista de camadas") {
		return AgendaPreferencias{}, f.Err()
	}
	conhecidas := []string{CamadaVendas, CamadaFinanceiro, CamadaAniversarios, CamadaEntregas, CamadaVisitas, CamadaEstoque, CamadaRetomadas, CamadaCompras, CamadaCheques, CamadaFiscal, CamadaMarketing, CamadaObrigacoes, CamadaCadencias, CamadaGoogle, CamadaOutlook}
	for _, c := range in.CamadasOcultas {
		if !slices.Contains(conhecidas, c) {
			f.Add("camadas_ocultas", "Camada desconhecida: "+c)
		}
	}
	if !slices.Contains([]string{"dia", "semana", "mes", "lista"}, in.VisaoPadrao) {
		f.Add("visao_padrao", "Visão inválida.")
	}
	if in.LembreteMin != nil && (*in.LembreteMin < 0 || *in.LembreteMin > 20160) {
		f.Add("lembrete_min", "Antecedência inválida.")
	}
	if in.ResumoHora != nil && (*in.ResumoHora < 0 || *in.ResumoHora > 23) {
		f.Add("resumo_hora", "Use uma hora de 0 a 23.")
	}
	if err := f.Err(); err != nil {
		return AgendaPreferencias{}, err
	}
	if in.CamadasOcultas == nil {
		in.CamadasOcultas = []string{}
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		// Sem hora na entrada, vale a atual (ou 8). Ligar o resumo ou mudar a hora depois que a hora de hoje já passou começa só amanhã:
		// resumo_ultimo_dia recebe hoje; sem mudança, o dia já tratado fica como está.
		agora := s.agora().In(br.Fuso)
		hoje, hora := agora.Format(time.DateOnly), int16(agora.Hour())
		_, err := tx.Exec(ctx, `INSERT INTO agenda_preferencias (tenant_id, user_id, camadas_ocultas, visao_padrao, lembrete_min, lembrete_email, resumo_email, resumo_hora, resumo_ultimo_dia, lembrete_whatsapp)
			VALUES (app_tenant(), $1, $2, $3, $4, $5, $6, coalesce($7::smallint, 8), CASE WHEN $6 AND $9::smallint >= coalesce($7::smallint, 8) THEN $8::date END, coalesce($10::boolean, false))
			ON CONFLICT (user_id) DO UPDATE SET camadas_ocultas = EXCLUDED.camadas_ocultas, visao_padrao = EXCLUDED.visao_padrao, lembrete_min = EXCLUDED.lembrete_min, lembrete_email = EXCLUDED.lembrete_email,
				resumo_email = EXCLUDED.resumo_email, resumo_hora = coalesce($7::smallint, agenda_preferencias.resumo_hora),
				resumo_ultimo_dia = CASE WHEN EXCLUDED.resumo_email = agenda_preferencias.resumo_email AND coalesce($7::smallint, agenda_preferencias.resumo_hora) = agenda_preferencias.resumo_hora THEN agenda_preferencias.resumo_ultimo_dia
					WHEN EXCLUDED.resumo_email AND $9::smallint >= coalesce($7::smallint, agenda_preferencias.resumo_hora) THEN $8::date END,
				lembrete_whatsapp = coalesce($10::boolean, agenda_preferencias.lembrete_whatsapp),
				updated_at = now()`,
			dono, in.CamadasOcultas, in.VisaoPadrao, in.LembreteMin, in.LembreteEmail, in.ResumoEmail, in.ResumoHora, hoje, hora, in.LembreteWhatsApp)
		if err != nil {
			return err
		}
		return audit.Log(ctx, tx, "agenda_preferencias", dono, "alteradas", nil)
	})
	if err != nil {
		return AgendaPreferencias{}, err
	}
	return s.Preferencias(ctx)
}

// Pessoas lista quem tem agenda para escolher no escopo «Equipe» (com agenda.equipe.ver) ou para atribuir e convidar (agenda.atribuir).
func (s *Service) Pessoas(ctx context.Context) ([]AgendaPessoa, error) {
	if err := perms.Require(ctx, PermEquipeVer+"|"+PermAtribuir); err != nil {
		return nil, err
	}
	out := []AgendaPessoa{}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id, nome FROM users WHERE ativo ORDER BY lower(nome)`)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (AgendaPessoa, error) {
			var p AgendaPessoa
			err := r.Scan(&p.ID, &p.Nome)
			return p, err
		})
		return err
	})
	return out, err
}
