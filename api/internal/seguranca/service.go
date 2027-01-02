package seguranca

import (
	"context"
	"encoding/json"
	"fmt"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/rede"
	"nitrous/api/internal/platform/token"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/eventos"
	"nitrous/api/internal/platform/limite"
	"nitrous/api/internal/platform/mail"
	"nitrous/api/internal/platform/perms"
	pt "nitrous/api/internal/platform/texto"
)

// Permissões: quem recebe o alerta é quem administra os grupos de acesso; quem vê e configura a tela é quem tem a permissão
// própria (o grupo Administração, com «*», tem as duas).
const (
	PermAdmin = "config.grupos"
	PermVer   = "config.seguranca"
	// permTela é o que abre a tela e a lista: quem tem a permissão própria ou quem administra os grupos (os destinatários
	// dos alertas, que chegam com o link da tela).
	permTela = PermVer + "|" + PermAdmin
	// DiasGuarda é quanto tempo um alerta fica guardado (LGPD).
	DiasGuarda = 90
)

type Service struct {
	db     *db.DB
	mail   mail.Sender
	appURL string
	// emailsHora limita os e-mails de alerta por empresa e por hora (o sino não tem teto): um ataque com muitos alertas
	// não vira uma enxurrada na caixa de quem administra.
	emailsHora *limite.Limitador
	// provaApp confere o código do aplicativo autenticador (PERM-26); ligado pela montagem do app.
	provaApp ProvaApp
}

// EmailsPorHora é o teto de e-mails de alerta por empresa na hora.
const EmailsPorHora = 10

func New(d *db.DB, m mail.Sender, appURL string) *Service {
	e := limite.NovoLimitador(EmailsPorHora, time.Hour)
	e.Teto = TetoChaves
	return &Service{db: d, mail: m, appURL: strings.TrimRight(appURL, "/"), emailsHora: e}
}

// Alerta é o que quem detecta o fato informa. Nada aqui pode ser segredo: o texto vai para o banco, o sino e o e-mail.
type Alerta struct {
	Tipo    string
	Chave   string // o mesmo fato na mesma janela repete a chave (ex.: id do grupo, da conta ou hash da rede)
	Titulo  string // vazio: o nome do tipo
	Texto   string
	Detalhe map[string]any
	UserID  uuid.UUID // a conta envolvida, se houver
	// Envolvidos são as outras pessoas de quem o alerta fala. Se todos os destinatários escolhidos são envolvidos (UserID ou estes), os demais
	// administradores também recebem.
	Envolvidos []uuid.UUID
	// Tambem são pessoas que recebem o aviso além dos administradores (ex.: delegante e delegado, PERM-25). Só vale para tipo Fixo.
	Tambem []uuid.UUID
	IP     string // inteiro ou vazio; só a versão mascarada é guardada
	// Limitar submete o alerta ao teto por empresa dos alertas de rede (sensores): quem troca de IP a cada tentativa gera
	// uma chave nova a cada vez e, sem teto, inundaria o sino e o e-mail da empresa.
	Limitar bool
}

// Teto dos alertas de rede (chave «rede:…») por empresa e por hora; passando disso nasce um alerta-resumo por janela.
const (
	AlertasRedePorHora = 5
	chaveRede          = "rede:"
	chaveSuprimidos    = "suprimidos"
)

// Registrar grava o alerta na transação tx (já dentro da empresa), na mesma do fato, e publica o evento que o entrega.
// Devolve false quando o tipo está desligado ou o mesmo alerta já saiu na janela. A falha de gravar o alerta desfaz o fato:
// quem chama só usa Registrar onde o fato e o alerta andam juntos; os sensores usam Service.Alertar (em segundo plano).
func Registrar(ctx context.Context, tx pgx.Tx, a Alerta) (bool, error) {
	t, ok := tipoDe(a.Tipo)
	if !ok {
		return false, apperr.Invalid(map[string]string{"tipo": "tipo de alerta desconhecido"})
	}
	cfg, err := lerConfig(ctx, tx)
	if err != nil {
		return false, err
	}
	if !t.Fixo && slices.Contains(cfg.Desligados, a.Tipo) {
		return false, nil
	}
	quem, err := administradores(ctx, tx)
	if err != nil {
		return false, err
	}
	var dest []uuid.UUID
	for _, u := range quem {
		if t.Fixo || len(cfg.Destinatarios) == 0 || slices.Contains(cfg.Destinatarios, u.ID) {
			dest = append(dest, u.ID)
		}
	}
	// quem o alerta denuncia não pode ser o único a saber dele
	envolvido := func(u uuid.UUID) bool { return u == a.UserID || slices.Contains(a.Envolvidos, u) }
	if len(dest) > 0 && !slices.ContainsFunc(dest, func(u uuid.UUID) bool { return !envolvido(u) }) {
		for _, u := range quem {
			if !envolvido(u.ID) {
				dest = append(dest, u.ID)
			}
		}
	}
	if t.Fixo {
		for _, u := range a.Tambem {
			if u != uuid.Nil && !slices.Contains(dest, u) {
				dest = append(dest, u)
			}
		}
	}
	if dest == nil {
		dest = []uuid.UUID{}
	}
	if a.Titulo == "" {
		a.Titulo = t.Nome
	}
	if a.Detalhe == nil {
		a.Detalhe = map[string]any{}
	}
	detalhe, err := json.Marshal(a.Detalhe)
	if err != nil {
		return false, err
	}
	p := authctx.Atual(ctx)
	ator := p.Nome
	if p.Tipo == "sistema" {
		ator = ""
	}
	id := uuid.Must(uuid.NewV7())
	var user *uuid.UUID
	if a.UserID != uuid.Nil {
		user = &a.UserID
	}
	janela := time.Now().Unix() / int64(t.Janela.Seconds())
	if a.Limitar {
		if livre, err := cotaDeRede(ctx, tx, t, a, janela); err != nil || !livre {
			return false, err
		}
	}
	tag, err := tx.Exec(ctx, `INSERT INTO seguranca_alertas (id, tenant_id, tipo, severidade, titulo, texto, detalhe, ip_mascarado, user_id, ator_nome, chave, janela, destinatarios)
		VALUES ($1, app_tenant(), $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12) ON CONFLICT (tenant_id, tipo, chave, janela) DO NOTHING`,
		id, a.Tipo, t.Severidade, pt.Reticencias(a.Titulo, 200), pt.Reticencias(a.Texto, 600), detalhe, rede.MascararIP(a.IP), user, ator, a.Chave, janela, dest)
	if err != nil {
		return false, err
	}
	if tag.RowsAffected() == 0 {
		return false, nil
	}
	if err := audit.Log(ctx, tx, "seguranca_alerta", id, "registrado", map[string]any{"tipo": a.Tipo, "severidade": t.Severidade, "destinatarios": len(dest)}); err != nil {
		return false, err
	}
	if t.Fixo {
		cfg.Sino, cfg.Email = true, true
	}
	if len(dest) == 0 || (!cfg.Sino && !cfg.Email) {
		return true, nil
	}
	err = eventos.PublicarNaLoja(ctx, tx, eventos.SegurancaAlerta, id, nil, map[string]any{
		"tipo": a.Tipo, "severidade": t.Severidade, "titulo": pt.Reticencias(a.Titulo, 200), "texto": pt.Reticencias(a.Texto, 600), "ip": rede.MascararIP(a.IP),
		"destinatarios": dest, "sino": cfg.Sino, "email": cfg.Email,
	})
	return err == nil, err
}

// cotaDeRede confere, de forma atômica (trava por empresa até o fim da transação), se a empresa ainda pode receber um alerta
// de rede nesta hora. Passando do teto, o alerta é suprimido e um alerta-resumo («N alertas suprimidos») conta quantos
// ficaram de fora: criado na primeira supressão da janela e atualizado nas seguintes (só o primeiro vai ao sino e ao e-mail).
func cotaDeRede(ctx context.Context, tx pgx.Tx, t TipoAlertaSeguranca, a Alerta, janela int64) (bool, error) {
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('seguranca-cota:' || app_tenant()::text, 0))`); err != nil {
		return false, err
	}
	var ja bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM seguranca_alertas WHERE tipo = $1 AND chave = $2 AND janela = $3)`, a.Tipo, a.Chave, janela).Scan(&ja); err != nil {
		return false, err
	}
	if ja {
		return false, nil // o mesmo alerta já saiu na janela
	}
	var n int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM seguranca_alertas WHERE chave LIKE $1 AND ocorrido_em > now() - interval '1 hour'`, chaveRede+"%").Scan(&n); err != nil {
		return false, err
	}
	if n < AlertasRedePorHora {
		return true, nil
	}
	var id uuid.UUID
	var suprimidos int
	err := tx.QueryRow(ctx, `SELECT id, coalesce((detalhe->>'suprimidos')::int, 0) FROM seguranca_alertas WHERE tipo = $1 AND chave = $2 AND janela = $3`, a.Tipo, chaveSuprimidos, janela).Scan(&id, &suprimidos)
	if err != nil && err != pgx.ErrNoRows {
		return false, err
	}
	suprimidos++
	titulo := tituloSuprimidos(suprimidos)
	texto := fmt.Sprintf("Esta empresa já recebeu %d alertas de rede na última hora. Para evitar excesso de notificações, mais %s de %s %s neste alerta. Pode ser um ataque vindo de muitos endereços; veja a lista de alertas.", AlertasRedePorHora, pt.Plural(suprimidos, "alerta", "alertas"), strings.ToLower(t.Nome), pt.Forma(suprimidos, "foi agrupado", "foram agrupados"))
	if err == pgx.ErrNoRows {
		_, err = Registrar(ctx, tx, Alerta{Tipo: a.Tipo, Chave: chaveSuprimidos, Titulo: titulo, Texto: texto, Detalhe: map[string]any{"suprimidos": suprimidos}})
		return false, err
	}
	_, err = tx.Exec(ctx, `UPDATE seguranca_alertas SET titulo = $2, texto = $3, detalhe = jsonb_set(detalhe, '{suprimidos}', to_jsonb($4::int)) WHERE id = $1`, id, titulo, texto, suprimidos)
	return false, err
}

// tituloSuprimidos é o título do alerta-resumo dos alertas de rede que passaram do teto.
func tituloSuprimidos(n int) string {
	return pt.Plural(n, "alerta de rede suprimido", "alertas de rede suprimidos")
}

// Alertar é o Registrar dos sensores, fora de uma requisição da empresa: abre a transação da empresa como o sistema.
// Os callers de login e de rotas chamam isto em segundo plano, nunca no caminho da resposta.
func (s *Service) Alertar(ctx context.Context, tenant uuid.UUID, a Alerta) {
	ctx = authctx.With(ctx, authctx.Principal{TenantID: tenant, Nome: "Segurança", Tipo: "sistema", Canal: "agendador"})
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		_, err := Registrar(ctx, tx, a)
		return err
	}); err != nil {
		slogErro(ctx, "registrar o alerta", err)
	}
}

// ---------- Configuração da empresa ----------

type cfgLida struct {
	Desligados    []string
	Destinatarios []uuid.UUID
	Sino, Email   bool
}

func lerConfig(ctx context.Context, tx pgx.Tx) (cfgLida, error) {
	c := cfgLida{Desligados: []string{}, Sino: true, Email: true}
	var dest []uuid.UUID
	err := tx.QueryRow(ctx, `SELECT desligados, destinatarios, sino, email FROM seguranca_config`).Scan(&c.Desligados, &dest, &c.Sino, &c.Email)
	if err == pgx.ErrNoRows {
		return c, nil
	}
	c.Destinatarios = dest
	return c, err
}

// AdministradorSeguranca é quem pode receber alertas: usuário ativo cujo grupo administra os grupos de acesso.
type AdministradorSeguranca struct {
	ID    uuid.UUID `json:"id"`
	Nome  string    `json:"nome"`
	Email string    `json:"email" format:"email"`
}

func administradores(ctx context.Context, tx pgx.Tx) ([]AdministradorSeguranca, error) {
	rows, err := tx.Query(ctx, `SELECT u.id, u.nome, u.email, g.permissoes FROM users u JOIN grupos_acesso g ON g.id = u.grupo_id WHERE u.ativo ORDER BY lower(u.nome)`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AdministradorSeguranca{}
	for rows.Next() {
		var a AdministradorSeguranca
		var perm []string
		if err := rows.Scan(&a.ID, &a.Nome, &a.Email, &perm); err != nil {
			return nil, err
		}
		if (authctx.Principal{Perms: perm}).Can(PermAdmin) {
			out = append(out, a)
		}
	}
	return out, rows.Err()
}

// TipoConfigSeguranca é um tipo de alerta com a escolha da empresa.
type TipoConfigSeguranca struct {
	TipoAlertaSeguranca
	Ativo bool `json:"ativo"`
}

type ConfigSeguranca struct {
	Tipos           []TipoConfigSeguranca    `json:"tipos"`
	Sino            bool                     `json:"sino" doc:"Avisar no sino do ERP"`
	Email           bool                     `json:"email" doc:"Avisar por e-mail (o servidor da empresa ou, sem ele, o da plataforma)"`
	Destinatarios   []uuid.UUID              `json:"destinatarios" doc:"Quem recebe. Vazio: todos os administradores"`
	Administradores []AdministradorSeguranca `json:"administradores" doc:"Usuários que podem ser selecionados como destinatários"`
	DiasGuarda      int                      `json:"dias_guarda"`
}

type ConfigSegurancaIn struct {
	Desligados    []string    `json:"desligados" maxItems:"100" doc:"Chaves dos tipos de alerta desativados"`
	Sino          bool        `json:"sino"`
	Email         bool        `json:"email"`
	Destinatarios []uuid.UUID `json:"destinatarios" maxItems:"200" doc:"Vazio: todos os administradores"`
}

func (s *Service) LerConfig(ctx context.Context) (ConfigSeguranca, error) {
	if err := perms.Require(ctx, permTela); err != nil {
		return ConfigSeguranca{}, err
	}
	var out ConfigSeguranca
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		c, err := lerConfig(ctx, tx)
		if err != nil {
			return err
		}
		adm, err := administradores(ctx, tx)
		if err != nil {
			return err
		}
		out = ConfigSeguranca{Sino: c.Sino, Email: c.Email, Destinatarios: c.Destinatarios, Administradores: adm, DiasGuarda: DiasGuarda}
		if out.Destinatarios == nil {
			out.Destinatarios = []uuid.UUID{}
		}
		for _, t := range tipos {
			if t.Fixo {
				continue
			}
			out.Tipos = append(out.Tipos, TipoConfigSeguranca{t, !slices.Contains(c.Desligados, t.Chave)})
		}
		return nil
	})
	return out, err
}

func (s *Service) SalvarConfig(ctx context.Context, in ConfigSegurancaIn) (ConfigSeguranca, error) {
	if err := perms.Require(ctx, permTela); err != nil {
		return ConfigSeguranca{}, err
	}
	for _, d := range in.Desligados {
		t, ok := tipoDe(d)
		if !ok {
			return ConfigSeguranca{}, apperr.Invalid(map[string]string{"desligados": "Tipo de alerta desconhecido: " + d})
		}
		if t.Fixo {
			return ConfigSeguranca{}, apperr.Invalid(map[string]string{"desligados": "Este alerta não pode ser desativado: " + t.Nome})
		}
	}
	p := authctx.Atual(ctx)
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		adm, err := administradores(ctx, tx)
		if err != nil {
			return err
		}
		for _, d := range in.Destinatarios {
			if !slices.ContainsFunc(adm, func(a AdministradorSeguranca) bool { return a.ID == d }) {
				return apperr.Invalid(map[string]string{"destinatarios": "Selecione apenas usuários que administram os acessos da empresa."})
			}
		}
		var dest any
		if len(in.Destinatarios) > 0 {
			dest = in.Destinatarios
		}
		desl := in.Desligados
		if desl == nil {
			desl = []string{}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO seguranca_config (tenant_id, desligados, destinatarios, sino, email, updated_by) VALUES (app_tenant(), $1, $2, $3, $4, $5)
			ON CONFLICT (tenant_id) DO UPDATE SET desligados = $1, destinatarios = $2, sino = $3, email = $4, updated_at = now(), updated_by = $5`,
			desl, dest, in.Sino, in.Email, p.AtorID()); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "seguranca_config", p.TenantID, "alterada", map[string]any{"desligados": desl, "destinatarios": len(in.Destinatarios), "sino": in.Sino, "email": in.Email})
	})
	if err != nil {
		return ConfigSeguranca{}, err
	}
	return s.LerConfig(ctx)
}

// ---------- Lista ----------

type AlertaSeguranca struct {
	ID            uuid.UUID      `json:"id"`
	Tipo          string         `json:"tipo"`
	Severidade    string         `json:"severidade" enum:"alta,media,baixa"`
	Titulo        string         `json:"titulo"`
	Texto         string         `json:"texto"`
	IP            string         `json:"ip,omitempty" doc:"Mascarado: apenas a rede"`
	Ator          string         `json:"ator,omitempty" doc:"Responsável pela alteração, quando houver"`
	Detalhe       map[string]any `json:"detalhe" type:"object"`
	Destinatarios int            `json:"destinatarios" doc:"Quantas pessoas foram avisadas"`
	OcorridoEm    time.Time      `json:"ocorrido_em"`
}

type Filtro struct {
	Tipo       string
	Severidade string
	De, Ate    string // AAAA-MM-DD
	Page       int
	PerPage    int
}

type AlertasSegurancaPagina struct {
	Items   []AlertaSeguranca `json:"items"`
	Total   int               `json:"total"`
	Page    int               `json:"page"`
	PerPage int               `json:"per_page"`
}

func (s *Service) Listar(ctx context.Context, f Filtro) (AlertasSegurancaPagina, error) {
	if err := perms.Require(ctx, permTela); err != nil {
		return AlertasSegurancaPagina{}, err
	}
	jan := db.NovaJanela(f.Page, f.PerPage, 25, 200)
	f.Page, f.PerPage = jan.Page, jan.Per
	out := AlertasSegurancaPagina{Items: []AlertaSeguranca{}, Page: f.Page, PerPage: f.PerPage}
	c := db.NovasCondicoes()
	if f.Tipo != "" {
		c.Add("tipo = ?", f.Tipo)
	}
	if f.Severidade != "" {
		c.Add("severidade = ?", f.Severidade)
	}
	campos := apperr.Fields{}
	de, ate := num.Data(campos, "de", f.De, false), num.Data(campos, "ate", f.Ate, false)
	if err := campos.Err(); err != nil {
		return AlertasSegurancaPagina{}, err
	}
	c.Dias("ocorrido_em", de, ate) // dias civis de Brasília
	cond := ""
	if len(c.Onde) > 0 {
		cond = " WHERE " + strings.Join(c.Onde, " AND ")
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM seguranca_alertas`+cond, c.Args...).Scan(&out.Total); err != nil {
			return err
		}
		limite, argsJ := jan.SQLParam(c.Proximo())
		c.Args = append(c.Args, argsJ...)
		rows, err := tx.Query(ctx, `SELECT id, tipo, severidade, titulo, texto, ip_mascarado, ator_nome, detalhe, cardinality(destinatarios), ocorrido_em
			FROM seguranca_alertas`+cond+` ORDER BY ocorrido_em DESC, id DESC`+limite, c.Args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var a AlertaSeguranca
			var det []byte
			if err := rows.Scan(&a.ID, &a.Tipo, &a.Severidade, &a.Titulo, &a.Texto, &a.IP, &a.Ator, &det, &a.Destinatarios, &a.OcorridoEm); err != nil {
				return err
			}
			a.Detalhe = map[string]any{}
			db.DecodificarJSONOuVazio(ctx, det, &a.Detalhe, "seguranca_alertas.detalhe")
			out.Items = append(out.Items, a)
		}
		return rows.Err()
	})
	return out, err
}

func hash16(s string) string { return token.HashHex(s)[:16] }

// Resumo devolve um identificador curto e estável do texto, para compor a chave que evita alertas repetidos sem guardar o conteúdo.
func Resumo(s string) string { return hash16(s) }
