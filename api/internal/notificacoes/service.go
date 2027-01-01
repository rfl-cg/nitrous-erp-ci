package notificacoes

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/limite"
	"nitrous/api/internal/platform/mail"
	"nitrous/api/internal/platform/mensageria"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/storage"
	"nitrous/api/internal/platform/webpush"
)

// msgSemDono é o 403 de quem não tem pessoa por trás (perms.Dono).
const msgSemDono = "Os avisos pertencem ao usuário conectado."

// Service é do usuário logado: cada pessoa lê, conta e marca como lidos só os próprios avisos. O handler HTTP e as
// ferramentas do MCP chamam estes mesmos métodos. Chave de API e OAuth (MCP) leem os avisos da pessoa dona da chave,
// só os tipos que as permissões da própria chave liberam; marcar como lido é só da sessão da pessoa.
type Service struct {
	db        *db.DB
	mail      mail.Sender // NOT-04: remetente dos avisos por e-mail (nil = sem e-mail)
	appURL    string
	st        storage.Storage
	apos      func(ctx context.Context, avisos []AvisoGerado) error // espelho dos avisos (Telegram); veja AposAvisar
	push      webpush.Enviador                                      // LX-12: nil = push desligado (sem chaves VAPID)
	mensagens *mensageria.Service                                   // PERM-13b: nil = sem aviso por WhatsApp
	// limPush: quantas vezes por hora uma pessoa pode cadastrar ou ajustar aparelhos de push
	limPush *limite.Limitador
}

func NewService(d *db.DB) *Service {
	return &Service{db: d, limPush: limite.NovoLimitador(30, time.Hour)}
}

// ComPush liga o Web Push (LX-12). Sem enviador, ou com enviador sem chave, o sino funciona e nada sai por push.
func (s *Service) ComPush(e webpush.Enviador) *Service {
	s.push = e
	return s
}

// Dono devolve o principal e a pessoa dona dos avisos (para os pacotes que também falam com a pessoa logada: comunicados).
func Dono(ctx context.Context) (authctx.Principal, uuid.UUID, error) {
	return perms.Dono(ctx, msgSemDono)
}

// SessaoDaPessoa recusa chave de API e OAuth: ler e confirmar é da sessão da pessoa.
func SessaoDaPessoa(ctx context.Context) error { return sessaoDaPessoa(ctx) }

// Notificacao é um aviso.
type Notificacao struct {
	ID          uuid.UUID  `json:"id"`
	Aviso       string     `json:"aviso" doc:"Tipo de aviso (consulte as preferências)"`
	Categoria   string     `json:"categoria" enum:"fiscal,estoque,financeiro,compras,vendas,sistema,agenda,comunicados"`
	Importancia string     `json:"importancia" enum:"critica,atencao,info"`
	Titulo      string     `json:"titulo"`
	Texto       string     `json:"texto"`
	Link        string     `json:"link" doc:"Caminho da tela do fato, dentro do app"`
	LojaID      *uuid.UUID `json:"loja_id,omitempty"`
	LojaNome    string     `json:"loja_nome,omitempty"`
	OcorridaEm  time.Time  `json:"ocorrida_em"`
	Lida        bool       `json:"lida"`
	LidaEm      *time.Time `json:"lida_em,omitempty"`
}

// NotificacaoFiltro da lista.
type NotificacaoFiltro struct {
	Categoria   string
	Importancia string
	LojaID      string // id de loja; vazio = todas as lojas a que a pessoa tem acesso
	Lida        string // «sim», «nao» ou vazio (todas)
	Busca       string
	De, Ate     string // datas (AAAA-MM-DD), pelo dia de Brasília
	Ordem       string // «recentes» ou «nao_lidas_primeiro» (padrão)
	Page        int
	PerPage     int
}

type NotificacaoPagina struct {
	Items    []Notificacao `json:"items"`
	Total    int           `json:"total"`
	Page     int           `json:"page"`
	PerPage  int           `json:"per_page"`
	NaoLidas int           `json:"nao_lidas" doc:"Quantas não lidas a pessoa tem no total (até 100), sem contar o filtro"`
}

// escopo monta o que todo acesso aos avisos repete: da pessoa, dos tipos que ela pode ver e das lojas a que tem acesso.
func escopo(ctx context.Context, tx pgx.Tx, p authctx.Principal, dono uuid.UUID) (onde []string, args []any, err error) {
	args = []any{dono, visiveis(p)}
	onde = []string{"n.user_id = $1", "n.aviso = ANY($2)"}
	lojas, restrito, err := perms.Restrito(ctx, tx)
	if err != nil {
		return nil, nil, err
	}
	if restrito {
		args = append(args, lojas)
		onde = append(onde, "(n.loja_id IS NULL OR n.loja_id = ANY($3))")
	}
	return onde, args, nil
}

// Listar devolve os avisos da pessoa (os guardados por 90 dias).
func (s *Service) Listar(ctx context.Context, f NotificacaoFiltro) (NotificacaoPagina, error) {
	p, dono, err := perms.Dono(ctx, msgSemDono)
	if err != nil {
		return NotificacaoPagina{}, err
	}
	jan := db.NovaJanela(f.Page, f.PerPage, 25, 200)
	f.Page, f.PerPage = jan.Page, jan.Per
	out := NotificacaoPagina{Items: []Notificacao{}, Page: f.Page, PerPage: f.PerPage}
	campos := apperr.Fields{}
	loja, temLoja := db.IDFiltro(campos, "loja_id", f.LojaID, db.TodasAsLojas)
	db.OpcaoFiltro(campos, "lida", f.Lida, "sim", "nao")
	de, ate := num.Data(campos, "de", f.De, false), num.Data(campos, "ate", f.Ate, false)
	if err := campos.Err(); err != nil {
		return NotificacaoPagina{}, err
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		onde, args, err := escopo(ctx, tx, p, dono)
		if err != nil {
			return err
		}
		if out.NaoLidas, err = naoLidas(ctx, tx, onde, args); err != nil {
			return err
		}
		c := &db.Condicoes{Onde: onde, Args: args} // as condições do escopo já escritas, com os argumentos delas
		if f.Categoria != "" {
			c.Add("n.categoria = ?", f.Categoria)
		}
		if f.Importancia != "" {
			c.Add("n.importancia = ?", f.Importancia)
		}
		if temLoja {
			if err := perms.RequireLoja(ctx, tx, loja); err != nil {
				return err
			}
			c.Add("n.loja_id = ?", loja)
		}
		switch f.Lida {
		case "sim":
			c.Raw("n.lida_em IS NOT NULL")
		case "nao":
			c.Raw("n.lida_em IS NULL")
		}
		if b := strings.TrimSpace(f.Busca); b != "" {
			c.Add("(n.titulo ILIKE ? OR n.texto ILIKE ?)", db.Contem(b))
		}
		c.Dias("n.ocorrida_em", de, ate)
		cond := strings.Join(c.Onde, " AND ")
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM notificacoes n WHERE `+cond, c.Args...).Scan(&out.Total); err != nil {
			return err
		}
		ordem := "n.ocorrida_em DESC, n.id DESC"
		if f.Ordem != "recentes" {
			ordem = "(n.lida_em IS NULL) DESC, " + ordem
		}
		limite, argsJ := jan.SQLParam(c.Proximo())
		c.Args = append(c.Args, argsJ...)
		rows, err := tx.Query(ctx, `SELECT n.id, n.aviso, n.categoria, n.importancia, n.titulo, n.texto, n.link, n.loja_id, coalesce(l.nome, ''), n.ocorrida_em, n.lida_em
			FROM notificacoes n LEFT JOIN lojas l ON l.id = n.loja_id WHERE `+cond+` ORDER BY `+ordem+limite, c.Args...)
		if err != nil {
			return err
		}
		out.Items, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (Notificacao, error) {
			var n Notificacao
			err := r.Scan(&n.ID, &n.Aviso, &n.Categoria, &n.Importancia, &n.Titulo, &n.Texto, &n.Link, &n.LojaID, &n.LojaNome, &n.OcorridaEm, &n.LidaEm)
			n.Lida = n.LidaEm != nil
			return n, err
		})
		return err
	})
	return out, err
}

func naoLidas(ctx context.Context, tx pgx.Tx, onde []string, args []any) (int, error) {
	var n int
	err := tx.QueryRow(ctx, `SELECT count(*) FROM (SELECT 1 FROM notificacoes n WHERE `+strings.Join(onde, " AND ")+` AND n.lida_em IS NULL LIMIT `+strconv.Itoa(maxCritMais)+`) x`, args...).Scan(&n)
	return n, err
}

// NaoLidas é o número do selo do sino (até 100; a tela mostra 99+). Consulta leve, feita a cada 60 s e ao voltar para a aba.
func (s *Service) NaoLidas(ctx context.Context) (int, error) {
	p, dono, err := perms.Dono(ctx, msgSemDono)
	if err != nil {
		return 0, err
	}
	var n int
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		onde, args, err := escopo(ctx, tx, p, dono)
		if err != nil {
			return err
		}
		n, err = naoLidas(ctx, tx, onde, args)
		return err
	})
	return n, err
}

// sessaoDaPessoa: marcar como lido é da sessão da pessoa (nunca de chave de API nem OAuth).
func sessaoDaPessoa(ctx context.Context) error {
	if p, ok := authctx.From(ctx); ok && p.Tipo != "usuario" {
		return apperr.Forbidden("Marcar avisos como lidos é permitido apenas na sessão do usuário.")
	}
	return nil
}

// MarcarLida marca um aviso como lido (idempotente: marcar de novo não muda a hora).
func (s *Service) MarcarLida(ctx context.Context, id uuid.UUID) error {
	if err := sessaoDaPessoa(ctx); err != nil {
		return err
	}
	p, dono, err := perms.Dono(ctx, msgSemDono)
	if err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		onde, args, err := escopo(ctx, tx, p, dono)
		if err != nil {
			return err
		}
		cd := db.NovasCondicoes().ComArgs(args...)
		var achou bool
		err = tx.QueryRow(ctx, `WITH alvo AS (SELECT n.id FROM notificacoes n WHERE `+strings.Join(onde, " AND ")+` AND n.id = `+cd.Param(id)+`),
			marcada AS (UPDATE notificacoes SET lida_em = now() WHERE id IN (SELECT id FROM alvo) AND lida_em IS NULL)
			SELECT EXISTS (SELECT 1 FROM alvo)`, cd.Args...).Scan(&achou)
		if err == nil && !achou {
			return apperr.NotFound("Aviso")
		}
		return err
	})
}

// MarcarTodas marca como lidos os avisos não lidos da pessoa (todos, ou só os ids informados). Devolve quantos marcou.
func (s *Service) MarcarTodas(ctx context.Context, ids []uuid.UUID) (int, error) {
	if err := sessaoDaPessoa(ctx); err != nil {
		return 0, err
	}
	p, dono, err := perms.Dono(ctx, msgSemDono)
	if err != nil {
		return 0, err
	}
	var n int
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		onde, args, err := escopo(ctx, tx, p, dono)
		if err != nil {
			return err
		}
		if len(ids) > 0 {
			cd := db.NovasCondicoes().ComArgs(args...)
			onde = append(onde, "n.id = ANY("+cd.Param(ids)+")")
			args = cd.Args
		}
		tag, err := tx.Exec(ctx, `UPDATE notificacoes n SET lida_em = now() WHERE `+strings.Join(onde, " AND ")+` AND n.lida_em IS NULL`, args...)
		n = int(tag.RowsAffected())
		return err
	})
	return n, err
}

// ---------- Preferências ----------

// NotificacaoPreferencia é a escolha da pessoa para um tipo de aviso.
type NotificacaoPreferencia struct {
	TipoAviso
	Sino               bool   `json:"sino" doc:"Receber este aviso no sino. Os críticos ficam sempre ativados"`
	Email              string `json:"email" enum:"nunca,na_hora,resumo" doc:"Entrega por e-mail para o endereço confirmado da conta: nunca (padrão), na_hora ou resumo (um e-mail por dia, às 08:00, com os não lidos do dia anterior)"`
	WhatsApp           bool   `json:"whatsapp" doc:"Também no WhatsApp do próprio celular confirmado (padrão: desativado)"`
	WhatsAppDisponivel bool   `json:"whatsapp_disponivel" doc:"Este aviso oferece o envio por WhatsApp"`
	WhatsAppSemCanal   bool   `json:"whatsapp_sem_canal" doc:"A empresa não tem o canal de WhatsApp ativado: a escolha fica salva, mas nada é enviado por ele"`
}

// NotificacaoPreferenciaIn é a escolha a gravar.
type NotificacaoPreferenciaIn struct {
	Aviso    string `json:"aviso" doc:"Chave do tipo de aviso (consulte ler_preferencias_notificacao)"`
	Sino     bool   `json:"sino" doc:"Receber este aviso no sino. Os críticos ficam sempre ativados"`
	Email    string `json:"email,omitempty" required:"false" enum:"nunca,na_hora,resumo," doc:"Entrega por e-mail. Valores: nunca, na_hora ou resumo (um e-mail por dia, às 08:00). Vazio: mantém a escolha atual (padrão nunca)"`
	WhatsApp *bool  `json:"whatsapp,omitempty" required:"false" doc:"Apenas para aviso com whatsapp_disponivel; omitido mantém a escolha atual (padrão: desativado)"`
}

// Preferencias devolve os tipos de aviso que a permissão da pessoa libera, com a escolha dela (padrão: ligado).
func (s *Service) Preferencias(ctx context.Context) ([]NotificacaoPreferencia, error) {
	p, dono, err := perms.Dono(ctx, msgSemDono)
	if err != nil {
		return nil, err
	}
	out := []NotificacaoPreferencia{}
	canal := false
	if s.mensagens != nil {
		if canal, err = s.mensagens.CanalAtivo(ctx, mensageria.CanalWhatsApp); err != nil {
			return nil, err
		}
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT aviso, sino, email, whatsapp FROM notificacao_preferencias WHERE user_id = $1`, dono)
		if err != nil {
			return err
		}
		type escolha struct {
			sino  bool
			email string
			zap   bool
		}
		escolhas := map[string]escolha{}
		for rows.Next() {
			var a string
			var e escolha
			if err := rows.Scan(&a, &e.sino, &e.email, &e.zap); err != nil {
				return err
			}
			escolhas[a] = e
		}
		if err := rows.Err(); err != nil {
			return err
		}
		for _, a := range avisos {
			if !pode(p, a.Permissao) {
				continue
			}
			e, ok := escolhas[a.Chave]
			email := EmailNunca
			if ok {
				email = e.email
			}
			out = append(out, NotificacaoPreferencia{TipoAviso: a, Sino: a.Critico || (!ok && sinoPadrao(a.Chave)) || (ok && e.sino), Email: email,
				WhatsApp: e.zap, WhatsAppDisponivel: s.mensagens != nil && avisoTemWhatsApp(a.Chave), WhatsAppSemCanal: !canal && avisoTemWhatsApp(a.Chave)})
		}
		return nil
	})
	return out, err
}

// SalvarPreferencias grava as escolhas (só tipos que a permissão libera; os críticos não se desligam).
func (s *Service) SalvarPreferencias(ctx context.Context, in []NotificacaoPreferenciaIn) ([]NotificacaoPreferencia, error) {
	if err := sessaoDaPessoa(ctx); err != nil {
		return nil, err
	}
	p, dono, err := perms.Dono(ctx, msgSemDono)
	if err != nil {
		return nil, err
	}
	for _, e := range in {
		a, ok := aviso(e.Aviso)
		switch {
		case !ok:
			return nil, apperr.InvalidMsg("Tipo de aviso desconhecido: " + e.Aviso)
		case !pode(p, a.Permissao):
			return nil, apperr.Forbidden("Você não tem permissão para o aviso «" + a.Nome + "».")
		case e.Email != "" && !ModoEmailValido(e.Email):
			return nil, apperr.InvalidMsg("Entrega por e-mail desconhecida: " + e.Email)
		case e.WhatsApp != nil && *e.WhatsApp && !avisoTemWhatsApp(a.Chave):
			return nil, apperr.InvalidMsg("«" + a.Nome + "» não tem envio por WhatsApp.")
		case a.Critico && !e.Sino:
			return nil, apperr.InvalidMsg("«" + a.Nome + "» é um aviso crítico: o sino não pode ser desativado.")
		}
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		for _, e := range in {
			if _, err := tx.Exec(ctx, `INSERT INTO notificacao_preferencias (tenant_id, user_id, aviso, sino, email, whatsapp) VALUES (app_tenant(), $1, $2, $3, coalesce(nullif($4, ''), 'nunca'), coalesce($5::boolean, false))
				ON CONFLICT (user_id, aviso) DO UPDATE SET sino = EXCLUDED.sino, email = coalesce(nullif($4, ''), notificacao_preferencias.email), whatsapp = coalesce($5::boolean, notificacao_preferencias.whatsapp)`, dono, e.Aviso, e.Sino, e.Email, e.WhatsApp); err != nil {
				return err
			}
		}
		return audit.Log(ctx, tx, "notificacao_preferencias", dono, "alteradas", map[string]any{"quantidade": len(in)})
	})
	if err != nil {
		return nil, err
	}
	return s.Preferencias(ctx)
}

// RestaurarPreferencias volta tudo ao padrão (os avisos no sino, menos os de padraoDesligado; nenhum por e-mail).
func (s *Service) RestaurarPreferencias(ctx context.Context) ([]NotificacaoPreferencia, error) {
	if err := sessaoDaPessoa(ctx); err != nil {
		return nil, err
	}
	_, dono, err := perms.Dono(ctx, msgSemDono)
	if err != nil {
		return nil, err
	}
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `DELETE FROM notificacao_preferencias WHERE user_id = $1`, dono)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		return audit.Log(ctx, tx, "notificacao_preferencias", dono, "restauradas", nil)
	}); err != nil {
		return nil, err
	}
	return s.Preferencias(ctx)
}

// DesligarEmailPorChave é o que a ferramenta MCP salvar_preferencias_notificacao faz (NOT-04): a chave de API ou o OAuth da pessoa, com
// escopo de escrita (o MCP confere), só pode DESLIGAR o e-mail dos avisos dela (nunca) e jamais mexe no sino. Ligar o e-mail (na_hora ou
// resumo) é só da sessão da pessoa, na tela de preferências: nenhum agente faz chegar e-mail novo na caixa de alguém.
func (s *Service) DesligarEmailPorChave(ctx context.Context, in []NotificacaoPreferenciaIn) ([]NotificacaoPreferencia, error) {
	p, dono, err := perms.Dono(ctx, msgSemDono)
	if err != nil {
		return nil, err
	}
	// Lista de permitidos: só a chave de API e o OAuth do MCP (a sessão da pessoa usa a tela; contador e qualquer tipo novo ficam de fora).
	if p.Tipo != "chave_api" && p.Tipo != "oauth" {
		return nil, apperr.Forbidden("Esta ferramenta é da chave de API ou da conexão MCP; na tela, use as preferências de notificações.")
	}
	for _, e := range in {
		a, ok := aviso(e.Aviso)
		switch {
		case !ok:
			return nil, apperr.InvalidMsg("Tipo de aviso desconhecido: " + e.Aviso)
		case !pode(p, a.Permissao):
			return nil, apperr.Forbidden("Você não tem permissão para o aviso «" + a.Nome + "».")
		case !e.Sino && sinoPadrao(a.Chave): // o aviso que vem desligado devolve «false» sem a pessoa ter mexido
			return nil, apperr.Forbidden("O sino só pode ser alterado na tela de preferências de notificações, não pela chave de API.")
		case e.Email != "" && e.Email != EmailNunca:
			return nil, apperr.Forbidden("A ativação do e-mail dos avisos (na_hora ou resumo) é feita apenas na tela de preferências de notificações; a chave de API só pode desativá-lo (nunca).")
		}
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		var desligados int64
		for _, e := range in {
			// a chave devolve o que leu: «true» de um WhatsApp que a pessoa já ligou passa (nada muda); ligar, não
			if e.WhatsApp != nil && *e.WhatsApp {
				var ligado bool
				if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM notificacao_preferencias WHERE user_id = $1 AND aviso = $2 AND whatsapp)`, dono, e.Aviso).Scan(&ligado); err != nil {
					return err
				}
				if !ligado {
					return apperr.Forbidden("A ativação do aviso por WhatsApp é feita apenas na tela de preferências de notificações.")
				}
			}
			if e.Email != EmailNunca {
				continue
			}
			// Sem linha de preferência o e-mail já é «nunca»; o sino não é tocado.
			tag, err := tx.Exec(ctx, `UPDATE notificacao_preferencias SET email = 'nunca' WHERE user_id = $1 AND aviso = $2 AND email <> 'nunca'`, dono, e.Aviso)
			if err != nil {
				return err
			}
			desligados += tag.RowsAffected()
		}
		if desligados == 0 {
			return nil
		}
		return audit.Log(ctx, tx, "notificacao_preferencias", dono, "email_desligado", nil)
	})
	if err != nil {
		return nil, err
	}
	return s.Preferencias(ctx)
}
