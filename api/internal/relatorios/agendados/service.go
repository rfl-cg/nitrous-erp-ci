// Package agendados é o REL-01: relatórios (fixos, personalizados e o Painel) enviados por e-mail em dia e hora marcados. Reaproveita o
// que já existe: a mesma tabela dos relatórios (relatorios.Tabela, que alimenta a exportação), o motor de agendamento do resumo diário
// (função SECURITY DEFINER + concessão por linha), o envio de e-mail da empresa (platform/mail) e o isolamento por RLS. Cada rodada
// roda com as permissões de quem agendou: sem acesso, o agendamento pausa e a pessoa é avisada. Custo oculto continua oculto.
package agendados

import (
	"context"
	"encoding/json"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/painel"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/mail"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
	"nitrous/api/internal/relatorios"
)

const (
	intervaloJob  = time.Minute
	leaseRodada   = 10 * time.Minute // uma queda no meio libera sozinha depois disto
	janelaAtraso  = 6 * time.Hour    // servidor fora do ar além disto: pula o envio atrasado
	esperaFalha   = 15 * time.Minute
	maxTentativas = 3
	maxPorRodada  = 20
	maxAgendDono  = 30 // por pessoa
	maxHistorico  = 100
	maxAnexoBytes = 10 << 20
	tempoRodada   = 3 * time.Minute // limite de cada agendamento: gerar e enviar
	maxLinhas     = 20000           // teto de linhas do relatório agendado (a exportação manual aceita mais)
	maxDestino    = 20
)

type Service struct {
	db     *db.DB
	rel    *relatorios.Service
	painel *painel.Service
	mail   mail.Sender
	appURL string
	agora  func() time.Time
	// destinos extras além do e-mail (a planilha Google, CON-08).
	extras []Destino
}

func New(d *db.DB, rel *relatorios.Service, p *painel.Service, m mail.Sender, appURL string) *Service {
	return &Service{db: d, rel: rel, painel: p, mail: m, appURL: appURL, agora: time.Now}
}

// UsarRelogio troca o relógio do serviço (só os testes: o relógio falso decide o primeiro envio de um agendamento novo).
func (s *Service) UsarRelogio(f func() time.Time) { s.agora = f }

var reHora = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)

const colunasAg = `id, nome, origem, relatorio_id, personalizado_id, layout_id, filtros, periodo, colunas, sort, ordem, formato, frequencia,
	to_char(hora, 'HH24:MI'), dia_semana, dia_mes, destinatarios, enviar_contador, criado_por, criado_por_nome, ativo, pausado_motivo,
	proxima_em, ultima_em, ultimo_status, tentativas, created_at, updated_at, contador_email, lease_ate`

type linhaAg struct {
	RelAgendamento
	erroFiltros   error
	ids           []uuid.UUID
	contadorEmail string     // o e-mail do contador no dia em que foi agendado
	lease         *time.Time // a concessão de quem está rodando este agendamento
}

func lerAg(ctx context.Context) pgx.RowToFunc[linhaAg] {
	return func(r pgx.CollectableRow) (linhaAg, error) { return lerLinhaAg(ctx, r) }
}

func lerLinhaAg(ctx context.Context, r pgx.CollectableRow) (linhaAg, error) {
	var l linhaAg
	var filtros []byte
	var ds, dm *int16
	err := r.Scan(&l.ID, &l.Nome, &l.Origem, &l.RelatorioID, &l.PersonalizadoID, &l.LayoutID, &filtros, &l.Periodo, &l.Colunas, &l.Sort, &l.Ordem, &l.Formato,
		&l.Frequencia, &l.Hora, &ds, &dm, &l.ids, &l.EnviarContador, &l.CriadoPor, &l.CriadoPorNome, &l.Ativo, &l.PausadoMotivo,
		&l.ProximaEm, &l.UltimaEm, &l.UltimoStatus, &l.tentativas, &l.CreatedAt, &l.UpdatedAt, &l.contadorEmail, &l.lease)
	if err != nil {
		return l, err
	}
	l.Filtros = map[string]string{}
	if err := db.DecodificarJSON(filtros, &l.Filtros, "relatorio_agendamentos.filtros"); err != nil {
		l.erroFiltros = err
		slog.WarnContext(ctx, "relatórios agendados: filtros inválidos", "agendamento", l.ID, "erro", err)
		l.Filtros = map[string]string{}
	}
	if l.Colunas == nil {
		l.Colunas = []string{}
	}
	if ds != nil {
		v := int(*ds)
		l.DiaSemana = &v
	}
	if dm != nil {
		v := int(*dm)
		l.DiaMes = &v
	}
	l.Destinatarios = []RelAgendamentoPessoa{}
	return l, nil
}

// permAcesso: quem não tem acesso a nenhum relatório não agenda, não lista e não vê quem pode receber (as opções trazem nome e
// e-mail dos usuários). Cada origem ainda é conferida em validar; consultar, pausar e apagar o que é seu não pede isto, para
// quem perdeu o acesso conseguir desligar os próprios envios.
const permAcesso = "relatorios.cadastros.ver|relatorios.vendas.ver|relatorios.estoque.ver|relatorios.financeiro.ver|relatorios.fiscal.ver|relatorios.logs.ver|relatorios.personalizados.editar"

// PermAcesso é a mesma permissão para quem integra o agendamento a outros destinos (CON-08: planilha Google).
const PermAcesso = permAcesso

// dono é a pessoa que agenda: o usuário logado (ou o dono da chave de API).
func dono(ctx context.Context) (authctx.Principal, uuid.UUID, error) {
	p, err := perms.Principal(ctx)
	if err != nil {
		return p, uuid.Nil, err
	}
	id := p.UserID
	if id == uuid.Nil {
		id = p.LojasDe
	}
	if id == uuid.Nil {
		return p, id, apperr.Forbidden("Esta chave não está vinculada a um usuário.")
	}
	return p, id, nil
}

// sessao é a pessoa logada no navegador: agendar, mudar e enviar agora são só dela (chaves de API e OAuth só leem, pelo MCP).
func sessao(ctx context.Context) (authctx.Principal, uuid.UUID, error) {
	p, eu, err := dono(ctx)
	if err != nil {
		return p, eu, err
	}
	if p.Tipo != "usuario" || p.UserID == uuid.Nil {
		return p, eu, apperr.Forbidden("Somente um usuário conectado pode agendar ou alterar envios. Chaves de API e agentes têm apenas permissão de consulta.")
	}
	return p, eu, nil
}

// Pessoas preenche os destinatários (nome e e-mail) de uma lista de agendamentos.
func (s *Service) preencherPessoas(ctx context.Context, tx pgx.Tx, ls []linhaAg) ([]RelAgendamento, error) {
	var todos []uuid.UUID
	for _, l := range ls {
		todos = append(todos, l.ids...)
	}
	nomes := map[uuid.UUID]RelAgendamentoPessoa{}
	if len(todos) > 0 {
		rows, err := tx.Query(ctx, `SELECT id, nome, email FROM users WHERE id = ANY($1)`, todos)
		if err != nil {
			return nil, err
		}
		ps, err := pgx.CollectRows(rows, pgx.RowToStructByPos[RelAgendamentoPessoa])
		if err != nil {
			return nil, err
		}
		for _, p := range ps {
			nomes[p.ID] = p
		}
	}
	out := make([]RelAgendamento, 0, len(ls))
	for _, l := range ls {
		for _, id := range l.ids {
			if p, ok := nomes[id]; ok {
				l.Destinatarios = append(l.Destinatarios, p)
			}
		}
		out = append(out, l.RelAgendamento)
	}
	return out, nil
}

// Listar devolve os agendamentos de quem pergunta, os mais novos primeiro.
func (s *Service) Listar(ctx context.Context) (RelAgendamentoLista, error) {
	if err := perms.Require(ctx, permAcesso); err != nil {
		return RelAgendamentoLista{}, err
	}
	_, eu, err := dono(ctx)
	if err != nil {
		return RelAgendamentoLista{}, err
	}
	out := RelAgendamentoLista{Items: []RelAgendamento{}}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT `+colunasAg+` FROM relatorio_agendamentos WHERE criado_por = $1 ORDER BY created_at DESC, id`, eu)
		if err != nil {
			return err
		}
		ls, err := pgx.CollectRows(rows, lerAg(ctx))
		if err != nil {
			return err
		}
		out.Items, err = s.preencherPessoas(ctx, tx, ls)
		return err
	})
	if err == nil {
		err = s.semColunasOcultas(ctx, out.Items)
	}
	return out, err
}

func (s *Service) obter(ctx context.Context, tx pgx.Tx, id, eu uuid.UUID) (linhaAg, error) {
	rows, err := tx.Query(ctx, `SELECT `+colunasAg+` FROM relatorio_agendamentos WHERE id = $1 AND criado_por = $2`, id, eu)
	if err != nil {
		return linhaAg{}, err
	}
	l, err := pgx.CollectOneRow(rows, lerAg(ctx))
	if err == pgx.ErrNoRows {
		return l, apperr.NotFound("Agendamento")
	}
	return l, err
}

// Opcoes devolve quem pode receber (usuários ativos da empresa) e o e-mail do contador.
func (s *Service) Opcoes(ctx context.Context) (RelAgendamentoOpcoes, error) {
	if err := perms.Require(ctx, permAcesso); err != nil {
		return RelAgendamentoOpcoes{}, err
	}
	if _, _, err := dono(ctx); err != nil {
		return RelAgendamentoOpcoes{}, err
	}
	out := RelAgendamentoOpcoes{Usuarios: []RelAgendamentoPessoa{}}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id, nome, email FROM users WHERE ativo ORDER BY lower(nome), id`)
		if err != nil {
			return err
		}
		if out.Usuarios, err = pgx.CollectRows(rows, pgx.RowToStructByPos[RelAgendamentoPessoa]); err != nil {
			return err
		}
		out.ContadorEmail, err = emailContador(ctx, tx)
		return err
	})
	if out.Usuarios == nil {
		out.Usuarios = []RelAgendamentoPessoa{}
	}
	return out, err
}

// emailContador é o e-mail do contador guardado em Fiscal › Pacote do contador.
func emailContador(ctx context.Context, tx pgx.Tx) (string, error) {
	var e string
	err := tx.QueryRow(ctx, `SELECT coalesce((SELECT email FROM pacote_contador_config WHERE tenant_id = app_tenant()), '')`).Scan(&e)
	return strings.TrimSpace(e), err
}

// contadorGuardado é o e-mail do contador a gravar junto do agendamento (vazio quando o contador não recebe).
func contadorGuardado(ctx context.Context, tx pgx.Tx, enviar bool) (string, error) {
	if !enviar {
		return "", nil
	}
	return emailContador(ctx, tx)
}

// validar confere o formulário e que a pessoa enxerga a origem (relatório, personalizado ou layout). Devolve a entrada limpa.
func (s *Service) validar(ctx context.Context, tx pgx.Tx, eu uuid.UUID, e RelAgendamentoEntrada, anterior *linhaAg) (RelAgendamentoEntrada, error) {
	f := apperr.Fields{}
	ok := texto.CabeLista(f, "colunas", len(e.Colunas), texto.MaxColunas, "A lista de colunas")
	if ok = texto.CabeLista(f, "destinatarios", len(e.Destinatarios), texto.MaxDestinatarios, "A lista de destinatários") && ok; !ok {
		return e, f.Err()
	}
	e.Nome = strings.TrimSpace(e.Nome)
	if e.Nome == "" || len([]rune(e.Nome)) > 80 {
		f.Add("nome", "Informe um nome de até 80 caracteres.")
	}
	if !reHora.MatchString(e.Hora) {
		f.Add("hora", "Use o formato HH:MM.")
	}
	switch e.Frequencia {
	case "diario":
		e.DiaSemana, e.DiaMes = nil, nil
	case "semanal":
		e.DiaMes = nil
		if e.DiaSemana == nil || *e.DiaSemana < 1 || *e.DiaSemana > 7 {
			f.Add("dia_semana", "Escolha o dia da semana.")
		}
	case "mensal":
		e.DiaSemana = nil
		if e.DiaMes == nil || *e.DiaMes < 1 || *e.DiaMes > 31 {
			f.Add("dia_mes", "Escolha o dia do mês (1 a 31).")
		}
	default:
		f.Add("frequencia", "Escolha diário, semanal ou mensal.")
	}
	if !slices.Contains([]string{"pdf", "xlsx", "csv"}, e.Formato) {
		f.Add("formato", "Escolha PDF, XLSX ou CSV.")
	}
	if e.Ordem == "" {
		e.Ordem = "asc"
	}
	if e.Filtros == nil {
		e.Filtros = map[string]string{}
	}
	if e.Colunas == nil {
		e.Colunas = []string{}
	}
	switch e.Origem {
	case "relatorio":
		e.PersonalizadoID, e.LayoutID = nil, nil
		cat, err := s.rel.Catalogo(ctx)
		if err != nil {
			return e, err
		}
		i := slices.IndexFunc(cat, func(r relatorios.RelatorioInfo) bool { return r.ID == e.RelatorioID })
		if i < 0 {
			f.Add("relatorio_id", "Relatório não encontrado ou sem permissão.")
			break
		}
		info := cat[i]
		for k := range e.Filtros {
			if !slices.ContainsFunc(info.Filtros, func(x relatorios.RelatorioFiltro) bool { return x.ID == k }) {
				f.Add("filtros."+k, "Este relatório não tem esse filtro.")
			}
		}
		// a coluna já guardada que deixou de aparecer para quem edita continua no envio (que a tira do arquivo de quem não a vê);
		// coluna oculta nova não entra
		var ocultas []string
		if anterior != nil && anterior.Origem == e.Origem && anterior.RelatorioID == e.RelatorioID {
			if ocultas, err = s.rel.ColunasEscondidas(ctx, e.RelatorioID, anterior.Colunas); err != nil {
				return e, err
			}
			// a ordenação já guardada que o envio recusaria para quem edita sai ao salvar (a tela avisa): sem isso, só apagando e refazendo
			if e.Sort != "" && e.Sort == anterior.Sort {
				recusada, err := s.rel.OrdenacaoRecusada(ctx, e.RelatorioID, e.Sort)
				if err != nil {
					return e, err
				}
				if recusada {
					e.Sort = ""
				}
			}
		}
		for _, c := range e.Colunas {
			if !slices.Contains(ocultas, c) && !slices.ContainsFunc(info.Colunas, func(x relatorios.RelatorioColuna) bool { return x.ID == c }) {
				f.Add("colunas", "Coluna inexistente: "+c+".")
			}
		}
		if len(ocultas) > 0 {
			e.Colunas = manterOcultas(anterior.Colunas, e.Colunas, ocultas)
		}
		if e.Periodo != "" && !slices.ContainsFunc(info.Filtros, func(x relatorios.RelatorioFiltro) bool { return x.ID == "de" }) {
			f.Add("periodo", "Este relatório não tem período.")
		}
	case "personalizado":
		informada := e.Filtros["loja_id"]
		e.RelatorioID, e.LayoutID, e.Filtros, e.Colunas, e.Sort = "", nil, map[string]string{}, []string{}, ""
		if informada != "" {
			e.Filtros["loja_id"] = informada
		}
		if e.PersonalizadoID == nil {
			f.Add("personalizado_id", "Escolha o relatório personalizado.")
		} else if _, err := s.rel.ObterPersonalizado(ctx, *e.PersonalizadoID); err != nil {
			f.Add("personalizado_id", "Relatório personalizado não encontrado ou sem permissão.")
		}
		e.Periodo = ""
	case "painel":
		e.RelatorioID, e.PersonalizadoID, e.Filtros, e.Colunas, e.Sort = "", nil, map[string]string{}, []string{}, ""
		// sem layout escolhido vale o padrão de quem agendou, que precisa existir (os modelos do Painel não são salvos)
		var ok bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM painel_layouts WHERE user_id = $1 AND ($2::uuid IS NULL OR id = $2))`, eu, e.LayoutID).Scan(&ok); err != nil {
			return e, err
		}
		if !ok {
			f.Add("layout_id", "Salve um layout em «Meus layouts» do Painel para agendá-lo.")
		}
	default:
		f.Add("origem", "Escolha relatório, personalizado ou painel.")
	}
	if err := s.gravarLoja(ctx, tx, &e, anterior, f); err != nil {
		return e, err
	}
	// destinatários: só usuários ativos desta empresa (o RLS esconde as outras empresas)
	e.Destinatarios = num.Unicos(e.Destinatarios)
	if err := db.ConferirIds(ctx, tx, f, "destinatarios", db.Usuarios, "Há usuários que não existem ou estão desativados.", e.Destinatarios...); err != nil {
		return e, err
	}
	if len(e.Destinatarios) > maxDestino {
		f.Add("destinatarios", "No máximo 20 destinatários por envio.")
	}
	if len(e.Destinatarios) == 0 && !e.EnviarContador {
		f.Add("destinatarios", "Escolha ao menos um destinatário.")
	}
	if e.EnviarContador {
		if c, err := emailContador(ctx, tx); err != nil {
			return e, err
		} else if c == "" {
			f.Add("enviar_contador", "Cadastre o e-mail do contador em Fiscal › Pacote do contador.")
		}
	}
	return e, f.Err()
}

// manterOcultas devolve as colunas pedidas com as ocultas já guardadas de volta ao lugar. Pedido vazio (as colunas padrão) só as
// mantém quando não havia coluna visível para pedir.
func manterOcultas(antigas, pedidas, ocultas []string) []string {
	if len(pedidas) == 0 && len(ocultas) < len(antigas) {
		return pedidas
	}
	out := slices.DeleteFunc(slices.Clone(pedidas), func(c string) bool { return slices.Contains(ocultas, c) })
	for i, c := range antigas {
		if slices.Contains(ocultas, c) {
			out = slices.Insert(out, min(i, len(out)), c)
		}
	}
	return out
}

// semColunasOcultas tira da resposta as colunas guardadas que quem pergunta não vê (continuam gravadas). Fora de transação:
// as colunas da empresa são lidas em outra.
func (s *Service) semColunasOcultas(ctx context.Context, ls []RelAgendamento) error {
	for i := range ls {
		if ls[i].Origem != "relatorio" {
			continue
		}
		ocultas, err := s.rel.ColunasEscondidas(ctx, ls[i].RelatorioID, ls[i].Colunas)
		if err != nil {
			return err
		}
		if len(ocultas) > 0 {
			ls[i].Colunas = slices.DeleteFunc(slices.Clone(ls[i].Colunas), func(c string) bool { return slices.Contains(ocultas, c) })
		}
	}
	return nil
}

func regraDe(e RelAgendamentoEntrada) regra {
	r := regra{Frequencia: e.Frequencia, Hora: e.Hora}
	if e.DiaSemana != nil {
		r.DiaSemana = *e.DiaSemana
	}
	if e.DiaMes != nil {
		r.DiaMes = *e.DiaMes
	}
	return r
}

// Criar agenda o envio. Quem agenda precisa enxergar a origem; as rodadas rodam com as permissões dele.
func (s *Service) Criar(ctx context.Context, e RelAgendamentoEntrada) (RelAgendamento, error) {
	if err := perms.Require(ctx, permAcesso); err != nil {
		return RelAgendamento{}, err
	}
	p, eu, err := sessao(ctx)
	if err != nil {
		return RelAgendamento{}, err
	}
	id := uuid.Must(uuid.NewV7())
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM relatorio_agendamentos WHERE criado_por = $1`, eu).Scan(&n); err != nil {
			return err
		}
		if n >= maxAgendDono {
			return apperr.Conflict("Você atingiu o limite de agendamentos. Exclua um deles antes de criar outro.")
		}
		var err error
		if e, err = s.validar(ctx, tx, eu, e, nil); err != nil {
			return err
		}
		filtros, _ := json.Marshal(e.Filtros)
		prox := proximaExecucao(regraDe(e), s.agora())
		contador, err := contadorGuardado(ctx, tx, e.EnviarContador)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO relatorio_agendamentos (id, nome, origem, relatorio_id, personalizado_id, layout_id, filtros, periodo, colunas, sort, ordem,
			formato, frequencia, hora, dia_semana, dia_mes, destinatarios, enviar_contador, criado_por, criado_por_nome, proxima_em, contador_email)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14::time,$15,$16,$17,$18,$19,$20,$21,$22)`,
			id, e.Nome, e.Origem, e.RelatorioID, e.PersonalizadoID, e.LayoutID, filtros, e.Periodo, e.Colunas, e.Sort, e.Ordem,
			e.Formato, e.Frequencia, e.Hora, e.DiaSemana, e.DiaMes, e.Destinatarios, e.EnviarContador, eu, p.Nome, prox, contador); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "relatorio_agendamento", id, "criar", map[string]any{"nome": e.Nome, "origem": e.Origem, "frequencia": e.Frequencia, "formato": e.Formato})
	})
	if err != nil {
		return RelAgendamento{}, err
	}
	return s.Obter(ctx, id)
}

// Obter devolve um agendamento de quem pergunta.
func (s *Service) Obter(ctx context.Context, id uuid.UUID) (RelAgendamento, error) {
	_, eu, err := dono(ctx)
	if err != nil {
		return RelAgendamento{}, err
	}
	var ls []RelAgendamento
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		l, err := s.obter(ctx, tx, id, eu)
		if err != nil {
			return err
		}
		ls, err = s.preencherPessoas(ctx, tx, []linhaAg{l})
		return err
	})
	if err != nil {
		return RelAgendamento{}, err
	}
	if err := s.semColunasOcultas(ctx, ls); err != nil {
		return RelAgendamento{}, err
	}
	return ls[0], nil
}

// Atualizar troca a configuração. Salvar também retoma um agendamento pausado e recalcula o próximo envio.
func (s *Service) Atualizar(ctx context.Context, id uuid.UUID, e RelAgendamentoEntrada) (RelAgendamento, error) {
	if err := perms.Require(ctx, permAcesso); err != nil {
		return RelAgendamento{}, err
	}
	_, eu, err := sessao(ctx)
	if err != nil {
		return RelAgendamento{}, err
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		anterior, err := s.obter(ctx, tx, id, eu)
		if err != nil {
			return err
		}
		if e, err = s.validar(ctx, tx, eu, e, &anterior); err != nil {
			return err
		}
		filtros, _ := json.Marshal(e.Filtros)
		contador, err := contadorGuardado(ctx, tx, e.EnviarContador)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE relatorio_agendamentos SET nome=$2, origem=$3, relatorio_id=$4, personalizado_id=$5, layout_id=$6, filtros=$7, periodo=$8,
			colunas=$9, sort=$10, ordem=$11, formato=$12, frequencia=$13, hora=$14::time, dia_semana=$15, dia_mes=$16, destinatarios=$17, enviar_contador=$18,
			ativo=true, pausado_motivo='', proxima_em=$19, lease_ate=NULL, tentativas=0, contador_email=$20, updated_at=now() WHERE id=$1`,
			id, e.Nome, e.Origem, e.RelatorioID, e.PersonalizadoID, e.LayoutID, filtros, e.Periodo, e.Colunas, e.Sort, e.Ordem,
			e.Formato, e.Frequencia, e.Hora, e.DiaSemana, e.DiaMes, e.Destinatarios, e.EnviarContador, proximaExecucao(regraDe(e), s.agora()), contador); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "relatorio_agendamento", id, "atualizar", map[string]any{"nome": e.Nome, "frequencia": e.Frequencia, "formato": e.Formato})
	})
	if err != nil {
		return RelAgendamento{}, err
	}
	return s.Obter(ctx, id)
}

// Pausar liga ou desliga o agendamento sem apagá-lo. Ao retomar, vale o próximo horário (nada de enviar o que passou).
func (s *Service) Pausar(ctx context.Context, id uuid.UUID, ativo bool) (RelAgendamento, error) {
	_, eu, err := sessao(ctx)
	if err != nil {
		return RelAgendamento{}, err
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		l, err := s.obter(ctx, tx, id, eu)
		if err != nil {
			return err
		}
		if ativo {
			e := RelAgendamentoEntrada{Frequencia: l.Frequencia, Hora: l.Hora, DiaSemana: l.DiaSemana, DiaMes: l.DiaMes}
			_, err = tx.Exec(ctx, `UPDATE relatorio_agendamentos SET ativo = true, pausado_motivo = '', proxima_em = $2, lease_ate = NULL, tentativas = 0, updated_at = now() WHERE id = $1`,
				id, proximaExecucao(regraDe(e), s.agora()))
		} else {
			_, err = tx.Exec(ctx, `UPDATE relatorio_agendamentos SET ativo = false, pausado_motivo = 'Pausado por você.', proxima_em = NULL, lease_ate = NULL, updated_at = now() WHERE id = $1`, id)
		}
		if err != nil {
			return err
		}
		acao := "pausar"
		if ativo {
			acao = "retomar"
		}
		return audit.Log(ctx, tx, "relatorio_agendamento", id, acao, nil)
	})
	if err != nil {
		return RelAgendamento{}, err
	}
	return s.Obter(ctx, id)
}

// Excluir apaga o agendamento e o histórico.
func (s *Service) Excluir(ctx context.Context, id uuid.UUID) error {
	_, eu, err := sessao(ctx)
	if err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := s.obter(ctx, tx, id, eu); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM relatorio_agendamentos WHERE id = $1`, id); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "relatorio_agendamento", id, "excluir", nil)
	})
}

// Execucoes devolve o histórico de um agendamento, os mais recentes primeiro.
func (s *Service) Execucoes(ctx context.Context, id uuid.UUID) (RelExecucaoLista, error) {
	_, eu, err := dono(ctx)
	if err != nil {
		return RelExecucaoLista{}, err
	}
	out := RelExecucaoLista{Items: []RelExecucao{}}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := s.obter(ctx, tx, id, eu); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT id, agendamento_id, previsto_em, iniciado_em, concluido_em, status, erro, formato, arquivo, bytes, destinatarios, enviados, manual
			FROM relatorio_execucoes WHERE agendamento_id = $1 ORDER BY iniciado_em DESC, id DESC LIMIT $2`, id, maxHistorico)
		if err != nil {
			return err
		}
		out.Items, err = pgx.CollectRows(rows, pgx.RowToStructByPos[RelExecucao])
		if out.Items == nil {
			out.Items = []RelExecucao{}
		}
		return err
	})
	return out, err
}
