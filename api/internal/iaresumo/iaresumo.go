// Package iaresumo é o resumo diário inteligente (IA-03): todo dia, no horário da empresa, cada pessoa autorizada recebe no sino e, se ligado, por
// e-mail um resumo do que pede atenção (contas, estoque, notas, vendas fora do padrão, clientes parados). Os NÚMEROS vêm de consultas do sistema
// feitas com as permissões e as lojas de cada pessoa; a IA só escreve as frases, passa pelo teto diário (iagasto, com a reserva do resumo) e, se
// falhar, estourar o teto ou for reprovada na validação, o resumo sai com frases fixas. O job acha as empresas por uma função SECURITY DEFINER e
// trabalha uma empresa por vez, sob RLS; cada pessoa recebe no máximo um resumo por dia (UNIQUE), mesmo com reinício ou várias instâncias.
package iaresumo

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/ai"
	"nitrous/api/internal/assistente"
	"nitrous/api/internal/iagasto"
	"nitrous/api/internal/notificacoes"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/jobs"
	"nitrous/api/internal/platform/mail"
	"nitrous/api/internal/platform/observ"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
)

const (
	PermUsar     = "ia.usar"
	PermConfig   = "config.ia"
	avisoSino    = "resumo_diario" // tipo de aviso no sino (catálogo do pacote notificacoes)
	tentativas   = 3
	maxPrevias   = 5
	leaseRodada  = 10 * time.Minute
	esperaFalha  = 15 * time.Minute
	intervaloJob = time.Minute
)

type Service struct {
	db     *db.DB
	reg    *ai.Registry
	ledger *iagasto.Ledger
	mail   mail.Sender
	appURL string
}

func New(d *db.DB, reg *ai.Registry, ledger *iagasto.Ledger, m mail.Sender, appURL string) *Service {
	return &Service{db: d, reg: reg, ledger: ledger, mail: m, appURL: appURL}
}

// provedor devolve a DeepSeek embrulhada no teto (origem «resumo», que tem reserva própria), ou nil sem chave.
func (s *Service) provedor() ai.Provider {
	if s.reg == nil {
		return nil
	}
	p, ok := s.reg.IA()
	if !ok {
		return nil
	}
	return assistente.ProvedorComTeto(p, s.ledger, iagasto.OrigemResumo)
}

// ---------- tipos da API ----------

type IAResumoConfig struct {
	Ativo         bool        `json:"ativo"`
	Hora          string      `json:"hora" pattern:"^([01][0-9]|2[0-3]):[0-5][0-9]$" doc:"HH:MM, no horário de Brasília"`
	DiasSemana    []int       `json:"dias_semana" maxItems:"500" doc:"1 = segunda … 7 = domingo"`
	Tipos         []string    `json:"tipos" maxItems:"500" doc:"Conteúdo do resumo (cada usuário vê apenas o que a sua permissão libera)"`
	Sino          bool        `json:"sino"`
	Email         bool        `json:"email"`
	Destinatarios []uuid.UUID `json:"destinatarios" maxItems:"200" doc:"Usuários que recebem por e-mail (apenas usuários da empresa)"`
}

type IAResumoUsuario struct {
	ID          uuid.UUID `json:"id"`
	Nome        string    `json:"nome"`
	Email       string    `json:"email"`
	PodeReceber bool      `json:"pode_receber" doc:"Tem a permissão ia.usar"`
}

type IAResumoConfigResposta struct {
	IAResumoConfig
	TiposDisponiveis []IAResumoTipo    `json:"tipos_disponiveis"`
	Usuarios         []IAResumoUsuario `json:"usuarios"`
}

type IAResumo struct {
	ID       uuid.UUID      `json:"id"`
	Dia      string         `json:"dia"`
	Previa   bool           `json:"previa"`
	ComIA    bool           `json:"com_ia" doc:"As frases foram escritas pela IA; senão são frases fixas"`
	Gerado   time.Time      `json:"gerado_em"`
	Saudacao string         `json:"saudacao"`
	Intro    string         `json:"intro"`
	Itens    []IAResumoItem `json:"itens"`
	Rodape   string         `json:"rodape"`
}

type conteudo struct {
	Saudacao string         `json:"saudacao"`
	Intro    string         `json:"intro"`
	Itens    []IAResumoItem `json:"itens"`
}

func tiposPadrao() []string {
	out := make([]string, len(catalogo))
	for i, t := range catalogo {
		out[i] = t.Chave
	}
	return out
}

func rodape(comIA bool) string {
	if comIA {
		return "Números calculados pelo sistema; a IA apenas redige o texto. Você vê apenas o que o seu grupo de acesso permite."
	}
	return "Números calculados pelo sistema. Você vê apenas o que o seu grupo de acesso permite."
}

// ---------- configuração ----------

func lerConfig(ctx context.Context, tx pgx.Tx) (IAResumoConfig, error) {
	c := IAResumoConfig{Hora: "07:30", DiasSemana: []int{1, 2, 3, 4, 5}, Tipos: tiposPadrao(), Sino: true, Email: true, Destinatarios: []uuid.UUID{}}
	var dias []int16
	err := tx.QueryRow(ctx, `SELECT ativo, to_char(hora, 'HH24:MI'), dias_semana, tipos, canal_sino, canal_email FROM ia_resumo_config`).
		Scan(&c.Ativo, &c.Hora, &dias, &c.Tipos, &c.Sino, &c.Email)
	if err != nil && err != pgx.ErrNoRows {
		return c, err
	}
	if err == nil {
		//texto:ok fatia de dias da semana ([]int, ROB-33b: não é texto)
		c.DiasSemana = c.DiasSemana[:0]
		for _, d := range dias {
			c.DiasSemana = append(c.DiasSemana, int(d))
		}
	}
	rows, err := tx.Query(ctx, `SELECT user_id FROM ia_resumo_destinatarios ORDER BY user_id`)
	if err != nil {
		return c, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return c, err
	}
	if ids != nil {
		c.Destinatarios = ids
	}
	return c, nil
}

func (s *Service) LerConfig(ctx context.Context) (IAResumoConfigResposta, error) {
	var out IAResumoConfigResposta
	if err := exigir(ctx, PermConfig); err != nil {
		return out, err
	}
	out.TiposDisponiveis = slices.Clone(catalogo)
	out.Usuarios = []IAResumoUsuario{}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		if out.IAResumoConfig, err = lerConfig(ctx, tx); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT id, nome, email FROM users WHERE ativo ORDER BY lower(nome), id`)
		if err != nil {
			return err
		}
		usuarios, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (u IAResumoUsuario, err error) {
			return u, r.Scan(&u.ID, &u.Nome, &u.Email)
		})
		if err != nil {
			return err
		}
		ids := make([]uuid.UUID, len(usuarios))
		for i, u := range usuarios {
			ids[i] = u.ID
		}
		podem, err := quemUsa(ctx, tx, ids)
		if err != nil {
			return err
		}
		for _, u := range usuarios {
			u.PodeReceber = podem[u.ID]
			out.Usuarios = append(out.Usuarios, u)
		}
		return nil
	})
	return out, err
}

// quemUsa diz, das pessoas ativas pedidas, quais o acesso de hoje (camadas e negações) deixa usar o Assistente, numa consulta só para
// todas. Quem não é usuário ativo da empresa não entra no mapa.
func quemUsa(ctx context.Context, tx pgx.Tx, ids []uuid.UUID) (map[uuid.UUID]bool, error) {
	ps, err := acesso.PrincipaisDasPessoas(ctx, tx, authctx.Atual(ctx).TenantID, ids)
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]bool, len(ps))
	for _, p := range ps {
		out[p.UserID] = p.Can(PermUsar)
	}
	return out, nil
}

func (s *Service) SalvarConfig(ctx context.Context, in IAResumoConfig) (IAResumoConfigResposta, error) {
	if err := exigir(ctx, PermConfig); err != nil {
		return IAResumoConfigResposta{}, err
	}
	if f := (apperr.Fields{}); !texto.CabeLista(f, "dias_semana", len(in.DiasSemana), texto.MaxOpcoes, "A lista de dias") ||
		!texto.CabeLista(f, "tipos", len(in.Tipos), texto.MaxOpcoes, "A lista de tipos") ||
		!texto.CabeLista(f, "destinatarios", len(in.Destinatarios), texto.MaxDestinatarios, "A lista de destinatários") {
		return IAResumoConfigResposta{}, f.Err()
	}
	if len(in.DiasSemana) == 0 && in.Ativo {
		return IAResumoConfigResposta{}, apperr.InvalidMsg("Escolha ao menos um dia da semana.")
	}
	dias := make([]int16, 0, len(in.DiasSemana))
	for _, d := range in.DiasSemana {
		if d < 1 || d > 7 {
			return IAResumoConfigResposta{}, apperr.InvalidMsg("Os dias vão de 1 (segunda) a 7 (domingo).")
		}
		if !slices.Contains(dias, int16(d)) {
			dias = append(dias, int16(d))
		}
	}
	for _, t := range in.Tipos {
		if _, ok := tipoInfo(t); !ok {
			return IAResumoConfigResposta{}, apperr.InvalidMsg("Tipo de resumo desconhecido: " + t + ".")
		}
	}
	tipos := slices.Compact(slices.Sorted(slices.Values(in.Tipos)))
	if in.Ativo && len(tipos) == 0 {
		return IAResumoConfigResposta{}, apperr.InvalidMsg("Escolha ao menos um assunto para o resumo.")
	}
	if in.Ativo && !in.Sino && !in.Email {
		return IAResumoConfigResposta{}, apperr.InvalidMsg("Ative o sino ou o e-mail.")
	}
	dest := slices.Compact(slices.SortedFunc(slices.Values(in.Destinatarios), func(a, b uuid.UUID) int { return slices.Compare(a[:], b[:]) }))
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if len(dest) > 0 {
			ok, err := quemUsa(ctx, tx, dest)
			if err != nil {
				return err
			}
			for _, id := range dest {
				if _, existe := ok[id]; !existe {
					return apperr.InvalidMsg("Destinatário que não é usuário ativo da empresa.")
				}
				if !ok[id] {
					return apperr.InvalidMsg("Só recebe o resumo quem tem a permissão de usar o Assistente de IA.")
				}
			}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO ia_resumo_config (tenant_id, ativo, hora, dias_semana, tipos, canal_sino, canal_email)
			VALUES (app_tenant(), $1, $2::time, $3, $4, $5, $6)
			ON CONFLICT (tenant_id) DO UPDATE SET ativo = EXCLUDED.ativo, hora = EXCLUDED.hora, dias_semana = EXCLUDED.dias_semana, tipos = EXCLUDED.tipos,
			  canal_sino = EXCLUDED.canal_sino, canal_email = EXCLUDED.canal_email, atualizado_em = now(),
			  -- mudou o horário ou ligou novamente: a rodada de hoje pode acontecer (se ainda couber na janela)
			  ultimo_dia = CASE WHEN ia_resumo_config.hora <> EXCLUDED.hora OR NOT ia_resumo_config.ativo THEN NULL ELSE ia_resumo_config.ultimo_dia END,
			  tentativas = 0, proxima_em = NULL`, in.Ativo, in.Hora, dias, tipos, in.Sino, in.Email); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM ia_resumo_destinatarios`); err != nil {
			return err
		}
		for _, id := range dest {
			if _, err := tx.Exec(ctx, `INSERT INTO ia_resumo_destinatarios (tenant_id, user_id) VALUES (app_tenant(), $1)`, id); err != nil {
				return err
			}
		}
		p := authctx.Atual(ctx)
		return audit.Log(ctx, tx, "ia_resumo_config", p.TenantID, "atualizar", map[string]any{"ativo": in.Ativo, "hora": in.Hora, "tipos": tipos, "sino": in.Sino, "email": in.Email, "destinatarios": len(dest)})
	})
	if err != nil {
		return IAResumoConfigResposta{}, err
	}
	return s.LerConfig(ctx)
}

func exigir(ctx context.Context, perm string) error {
	p, err := perms.Principal(ctx)
	if err != nil {
		return err
	}
	if !pode(p, perm) {
		return apperr.SemPermissao()
	}
	return nil
}

// ---------- job ----------

// Iniciar liga o agendador: a cada minuto pergunta ao banco quais empresas estão na hora. Várias réplicas podem rodar: cada empresa é
// reservada por uma concessão curta na própria configuração (veja reservar), então só uma instância trabalha nela.
func (s *Service) Iniciar(ctx context.Context) <-chan struct{} {
	return jobs.Periodica(ctx, jobs.Rotina{Rotulo: "resumo diário", Monitor: observ.MonitorIntervalo("resumo-diario", intervaloJob, 5, 10), AtrasoInicial: intervaloJob, Intervalo: intervaloJob}, func(c context.Context) error {
		return s.Rodar(c, time.Now())
	})
}

// Rodar processa as empresas cujo horário chegou. O papel nitrous_sys só enxerga os ids (função SECURITY DEFINER); o resto roda sob RLS.
func (s *Service) Rodar(ctx context.Context, agora time.Time) error {
	return jobs.PorEmpresa(ctx, s.db.Sys, `SELECT tenant_id FROM app_ia_resumos_pendentes($1)`, agora, "resumo diário", "Resumo diário",
		func(c context.Context) error { return s.RodarEmpresa(c, agora, false) })
}

type destinatario struct {
	id       uuid.UUID
	nome     string
	email    string
	ctx      context.Context // o acesso de hoje da pessoa (perms.ComoPessoa): camadas, campos e lojas
	email_ok bool            // está na lista de e-mail
}

// reservar faz a concessão atômica da rodada: só uma instância a obtém, e uma queda no meio libera sozinha depois de 10 minutos.
func (s *Service) reservar(ctx context.Context, agora time.Time, dia string, forcar bool) (cfg IAResumoConfig, ok bool, err error) {
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		r, err := tx.Exec(ctx, `UPDATE ia_resumo_config SET proxima_em = $1
			WHERE ($4 OR ativo) AND ($4 OR ultimo_dia IS DISTINCT FROM $2::date) AND (proxima_em IS NULL OR proxima_em <= $3)`, agora.Add(leaseRodada), dia, agora, forcar)
		if err != nil || r.RowsAffected() == 0 {
			return err
		}
		ok = true
		cfg, err = lerConfig(ctx, tx)
		return err
	})
	return
}

// RodarEmpresa gera e entrega o resumo do dia de uma empresa. Idempotente: quem já tem o resumo do dia não recebe outro. forcar ignora o dia
// e a janela (só o endpoint de teste usa).
func (s *Service) RodarEmpresa(ctx context.Context, agora time.Time, forcar bool) error {
	dia := br.DataEm(agora)
	cfg, ok, err := s.reservar(ctx, agora, dia, forcar)
	if err != nil || !ok {
		return err
	}
	erro := s.gerarEntregar(ctx, agora, dia, cfg)
	// uma linha por rodada da empresa, sem o texto do resumo
	acao := "gerado"
	if erro != nil {
		acao = "falhou"
	}
	s.registrarResumo(ctx, acao, map[string]any{"dia": dia})
	return s.encerrar(ctx, agora, dia, erro)
}

func (s *Service) encerrar(ctx context.Context, agora time.Time, dia string, erro error) error {
	fim, cancelar := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
	defer cancelar()
	e := s.db.Tx(fim, func(tx pgx.Tx) error {
		if erro == nil {
			_, err := tx.Exec(fim, `UPDATE ia_resumo_config SET ultimo_dia = $1::date, tentativas = 0, proxima_em = NULL`, dia)
			return err
		}
		// falhou: tenta de novo em 15 minutos, até 3 vezes; depois espera o dia seguinte
		// Ao desistir do dia, zera as tentativas para o dia seguinte começar com as 3 de novo.
		_, err := tx.Exec(fim, `UPDATE ia_resumo_config SET tentativas = CASE WHEN tentativas + 1 >= $3 THEN 0 ELSE tentativas + 1 END,
			proxima_em = CASE WHEN tentativas + 1 >= $3 THEN NULL ELSE $2::timestamptz END,
			ultimo_dia = CASE WHEN tentativas + 1 >= $3 THEN $1::date ELSE ultimo_dia END`, dia, agora.Add(esperaFalha), tentativas)
		return err
	})
	if erro != nil {
		return erro
	}
	return e
}

func (s *Service) gerarEntregar(ctx context.Context, agora time.Time, dia string, cfg IAResumoConfig) error {
	var todos []destinatario
	feitos := map[uuid.UUID]bool{}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT u.id, u.nome, u.email, d.user_id IS NOT NULL
			FROM users u LEFT JOIN ia_resumo_destinatarios d ON d.user_id = u.id WHERE u.ativo ORDER BY u.id`)
		if err != nil {
			return err
		}
		for rows.Next() {
			var d destinatario
			if err := rows.Scan(&d.id, &d.nome, &d.email, &d.email_ok); err != nil {
				rows.Close()
				return err
			}
			if cfg.Sino || (cfg.Email && d.email_ok) {
				todos = append(todos, d)
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		comAcesso := todos[:0]
		for _, d := range todos {
			c, ok, err := perms.ComoPessoa(ctx, tx, d.id)
			if err != nil {
				return err
			}
			if ok && authctx.Atual(c).Can(PermUsar) {
				d.ctx = c
				comAcesso = append(comAcesso, d)
			}
		}
		todos = comAcesso
		fr, err := tx.Query(ctx, `SELECT usuario_id FROM ia_resumos WHERE dia = $1::date AND NOT previa`, dia)
		if err != nil {
			return err
		}
		ids, err := pgx.CollectRows(fr, pgx.RowTo[uuid.UUID])
		for _, id := range ids {
			feitos[id] = true
		}
		return err
	})
	if err != nil {
		return err
	}
	var primeiro error
	falha := func(e error) {
		slog.ErrorContext(ctx, "resumo diário", "err", e)
		if primeiro == nil {
			primeiro = e
		}
	}
	type pronto struct {
		d     destinatario
		itens []IAResumoItem
		entr  string
		chave string
	}
	var fila []pronto
	for _, d := range todos {
		if feitos[d.id] {
			continue
		}
		var itens []IAResumoItem
		if err := s.db.Tx(d.ctx, func(tx pgx.Tx) error {
			var e error
			itens, e = coletar(d.ctx, tx, cfg.Tipos, dia)
			return e
		}); err != nil {
			falha(fmt.Errorf("coletar para %s: %w", d.id, err))
			continue
		}
		entr, _ := montarEntrada(itens, dia)
		fila = append(fila, pronto{d, itens, entr, chaveVisao(entr)})
	}
	textos := map[string]Texto{}
	comIA := map[string]bool{}
	for _, p := range fila {
		if _, ok := textos[p.chave]; ok {
			continue
		}
		t, ia, err := s.textoDaVisao(ctx, dia, p.chave, p.itens)
		if err != nil {
			falha(err)
			continue
		}
		textos[p.chave], comIA[p.chave] = t, ia
	}
	for _, p := range fila {
		t, ok := textos[p.chave]
		if !ok {
			continue
		}
		c := conteudo{Saudacao: saudacao(p.d.nome, agora), Intro: t.Intro, Itens: montar(p.itens, t, dia)}
		if err := s.gravar(ctx, p.d, cfg, dia, c, comIA[p.chave], false); err != nil {
			falha(err)
		}
	}
	if err := s.enviarPendentes(ctx, dia, uuid.Nil); err != nil {
		falha(err)
	}
	return primeiro
}

// textoDaVisao devolve o texto já guardado para estes dados ou o redige agora (uma chamada de IA por conjunto de dados igual).
func (s *Service) textoDaVisao(ctx context.Context, dia, chave string, itens []IAResumoItem) (Texto, bool, error) {
	var t Texto
	var ia bool
	achou := false
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var raw []byte
		err := tx.QueryRow(ctx, `SELECT texto, com_ia FROM ia_resumo_textos WHERE dia = $1::date AND chave = $2`, dia, chave).Scan(&raw, &ia)
		if err == pgx.ErrNoRows {
			return nil
		}
		if err != nil {
			return err
		}
		achou = json.Unmarshal(raw, &t) == nil
		return nil
	})
	if err != nil || achou {
		return t, ia, err
	}
	t, ia = s.redigir(ctx, itens, dia)
	raw, _ := json.Marshal(t)
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO ia_resumo_textos (tenant_id, dia, chave, texto, com_ia) VALUES (app_tenant(), $1::date, $2, $3, $4) ON CONFLICT DO NOTHING`, dia, chave, raw, ia)
		return err
	})
	return t, ia, err
}

// gravar guarda o resumo da pessoa e o aviso do sino na mesma transação. O UNIQUE do dia garante «uma vez por dia por pessoa»: se outra
// instância chegou antes, nada é gravado nem avisado.
func (s *Service) gravar(ctx context.Context, d destinatario, cfg IAResumoConfig, dia string, c conteudo, comIA, previa bool) error {
	raw, _ := json.Marshal(c)
	id := uuid.Must(uuid.NewV7())
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		quer := len(c.Itens) > 0 // dia sem assunto não gera aviso nem e-mail (a linha só marca o dia como feito)
		email := quer && cfg.Email && (d.email_ok || previa)
		var sql string
		if previa {
			sql = `INSERT INTO ia_resumos (id, tenant_id, dia, usuario_id, previa, conteudo, com_ia, email_pedido) VALUES ($1, app_tenant(), $2::date, $3, true, $4, $5, $6)`
		} else {
			sql = `INSERT INTO ia_resumos (id, tenant_id, dia, usuario_id, previa, conteudo, com_ia, email_pedido) VALUES ($1, app_tenant(), $2::date, $3, false, $4, $5, $6)
				ON CONFLICT (tenant_id, dia, usuario_id) WHERE NOT previa DO NOTHING`
		}
		r, err := tx.Exec(ctx, sql, id, dia, d.id, raw, comIA, email)
		if err != nil || r.RowsAffected() == 0 {
			return err
		}
		if !quer || !(cfg.Sino || previa) {
			return nil
		}
		importancia := "info"
		for _, it := range c.Itens {
			if it.Gravidade == "alta" {
				importancia = "atencao"
				break
			}
		}
		data, _ := br.DataISO(dia)
		_, err = notificacoes.GravarAvisoTx(ctx, tx, notificacoes.NovoAviso{UserID: d.id, EventoID: id, Tipo: avisoSino, Importancia: importancia,
			Titulo: "Resumo do dia · " + data.Format("02/01"), Texto: limpa(c.Intro, 400), Link: "/", SemPermissao: true})
		return err
	})
}

// ---------- e-mail ----------

// enviarPendentes entrega os e-mails já pedidos e ainda não enviados do dia. A reserva por linha evita envio duplo entre instâncias;
// uma falha libera a linha para outra tentativa (até 3) e é devolvida para a rodada tentar de novo em 15 minutos.
func (s *Service) enviarPendentes(ctx context.Context, dia string, so uuid.UUID) error {
	envio, err := mail.Preparar(ctx, s.mail)
	if err != nil {
		return err
	}
	if envio == nil || !envio.Ativo() {
		return nil
	}
	type linha struct {
		id    uuid.UUID
		email string
		nome  string
		c     conteudo
		comIA bool
		user  uuid.UUID
	}
	var linhas []linha
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `UPDATE ia_resumos r SET email_reservado_em = now(), email_tentativas = email_tentativas + 1
			FROM users u WHERE u.id = r.usuario_id AND r.dia = $1::date AND r.email_pedido AND r.enviado_email_em IS NULL AND r.email_tentativas < $2 AND ($3::uuid = '00000000-0000-0000-0000-000000000000' OR r.usuario_id = $3)
			  AND (r.email_reservado_em IS NULL OR r.email_reservado_em < now() - interval '10 minutes') AND u.ativo
			RETURNING r.id, u.email, u.nome, r.conteudo, r.com_ia, u.id`, dia, tentativas, so)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var l linha
			var raw []byte
			if err := rows.Scan(&l.id, &l.email, &l.nome, &raw, &l.comIA, &l.user); err != nil {
				return err
			}
			_ = json.Unmarshal(raw, &l.c)
			linhas = append(linhas, l)
		}
		return rows.Err()
	})
	if err != nil {
		return err
	}
	var primeiro error
	bg := context.WithoutCancel(ctx) // soltar a reserva e marcar o envio sobrevivem ao cancelamento: sem a marca o resumo sairia de novo
	for _, l := range linhas {
		msg := s.montarEmail(l.email, l.nome, dia, l.c, l.comIA)
		e := envio.Enviar(ctx, msg)
		if e != nil && !errors.Is(e, mail.ErrEnderecoSuprimido) {
			slog.ErrorContext(ctx, "resumo diário: e-mail", "resumo", l.id, "err", e)
			if primeiro == nil {
				primeiro = e
			}
			_ = s.db.Tx(bg, func(tx pgx.Tx) error {
				_, err := tx.Exec(bg, `UPDATE ia_resumos SET email_reservado_em = NULL WHERE id = $1`, l.id)
				return err
			})
			continue
		}
		if err := s.db.Tx(bg, func(tx pgx.Tx) error {
			_, err := tx.Exec(bg, `UPDATE ia_resumos SET enviado_email_em = now() WHERE id = $1`, l.id)
			return err
		}); err != nil && primeiro == nil {
			primeiro = err
		}
	}
	return primeiro
}

// ---------- prévia e leitura ----------

// Previa gera agora um resumo só para quem pediu (no sino e, se o e-mail estiver ligado, no e-mail dele). Usa o teto de IA, não conta como o
// resumo do dia e tem limite de 5 por dia.
func (s *Service) Previa(ctx context.Context) (IAResumo, error) {
	p, err := perms.Principal(ctx)
	if err != nil {
		return IAResumo{}, err
	}
	if p.Tipo != "usuario" || p.UserID == uuid.Nil {
		return IAResumo{}, apperr.Forbidden("A prévia do resumo está disponível apenas para usuários conectados pela tela.")
	}
	if err := exigir(ctx, PermUsar); err != nil {
		return IAResumo{}, err
	}
	if err := acesso.ExigirModuloIA(ctx, acesso.IARelatorios); err != nil {
		return IAResumo{}, err
	}
	agora := time.Now()
	dia := br.DataEm(agora)
	var cfg IAResumoConfig
	var d destinatario
	var itens []IAResumoItem
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		if cfg, err = lerConfig(ctx, tx); err != nil {
			return err
		}
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*)::int FROM ia_resumos WHERE usuario_id = $1 AND dia = $2::date AND previa`, p.UserID, dia).Scan(&n); err != nil {
			return err
		}
		if n >= maxPrevias {
			return apperr.Conflict("Você já solicitou 5 prévias hoje. Tente novamente amanhã.")
		}
		if err := tx.QueryRow(ctx, `SELECT u.id, u.nome, u.email FROM users u WHERE u.id = $1`, p.UserID).Scan(&d.id, &d.nome, &d.email); err != nil {
			return err
		}
		itens, err = coletar(ctx, tx, cfg.Tipos, dia)
		return err
	})
	if err != nil {
		return IAResumo{}, err
	}
	entr, _ := montarEntrada(itens, dia)
	t, ia, err := s.textoDaVisao(ctx, dia, chaveVisao(entr), itens)
	if err != nil {
		return IAResumo{}, err
	}
	c := conteudo{Saudacao: saudacao(d.nome, agora), Intro: t.Intro, Itens: montar(itens, t, dia)}
	if len(itens) == 0 {
		c.Intro = "Nada pede atenção hoje: nenhum assunto do resumo requer a sua ação."
	}
	d.email_ok = true
	if err := s.gravar(ctx, d, cfg, dia, c, ia, true); err != nil {
		return IAResumo{}, err
	}
	s.registrarResumo(ctx, "previa_gerada", map[string]any{"dia": dia, "com_ia": ia})
	// o e-mail da prévia é só para quem pediu
	if err := s.enviarPendentes(ctx, dia, p.UserID); err != nil {
		slog.ErrorContext(ctx, "resumo diário: prévia", "err", err)
	}
	return s.Ultimo(ctx)
}

// Ultimo devolve o resumo mais recente da pessoa (até 3 dias), já refiltrado pela permissão de hoje.
func (s *Service) Ultimo(ctx context.Context) (IAResumo, error) {
	var out IAResumo
	p, err := perms.Principal(ctx)
	if err != nil {
		return out, err
	}
	if err := exigir(ctx, PermUsar+"|ia.ver"); err != nil {
		return out, err
	}
	dono := p.LojasDe
	if dono == uuid.Nil {
		dono = p.UserID
	}
	if dono == uuid.Nil {
		return out, apperr.Forbidden("O resumo pertence ao usuário conectado.")
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		var raw []byte
		err := tx.QueryRow(ctx, `SELECT id, dia::text, previa, conteudo, com_ia, gerado_em FROM ia_resumos
			WHERE usuario_id = $1 AND gerado_em > now() - interval '3 days' ORDER BY gerado_em DESC, id DESC LIMIT 1`, dono).Scan(&out.ID, &out.Dia, &out.Previa, &raw, &out.ComIA, &out.Gerado)
		if err != nil {
			return err
		}
		var c conteudo
		if err := json.Unmarshal(raw, &c); err != nil {
			return err
		}
		out.Saudacao, out.Intro, out.Itens = c.Saudacao, c.Intro, []IAResumoItem{}
		for _, it := range c.Itens {
			if t, ok := tipoInfo(it.Tipo); ok && pode(p, t.Permissao) {
				out.Itens = append(out.Itens, it)
			}
		}
		out.Rodape = rodape(out.ComIA)
		return nil
	})
	if err == pgx.ErrNoRows {
		return out, apperr.NotFound("Resumo")
	}
	return out, err
}

// registrarResumo deixa no histórico que o resumo foi gerado. Vai à parte: o resumo já está gravado, e a falha do registro não o
// desfaz nem o manda de novo (TxRegistrando avisa a falha).
func (s *Service) registrarResumo(ctx context.Context, acao string, dados map[string]any) {
	_ = s.db.TxRegistrando(ctx, "resumo diário: registrar", func(tx pgx.Tx) error {
		return audit.Log(ctx, tx, "ia_resumo", uuid.Must(uuid.NewV7()), acao, dados)
	})
}
