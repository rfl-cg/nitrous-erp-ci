package telegram

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/mensageria"
	"nitrous/api/internal/platform/perms"
	tokens "nitrous/api/internal/platform/token"
)

// Categorias do sino que a pessoa pode espelhar no Telegram (as mesmas do sino).
var Categorias = []string{"fiscal", "estoque", "financeiro", "compras", "vendas", "sistema", "agenda"}

// PreferenciaCategoria é a escolha da pessoa para uma categoria do sino.
type PreferenciaCategoria struct {
	Categoria string `json:"categoria" enum:"fiscal,estoque,financeiro,compras,vendas,sistema,agenda"`
	Ativo     bool   `json:"ativo"`
}

// EstadoPessoa é o que o Meu perfil mostra do Telegram da pessoa.
type EstadoPessoa struct {
	Disponivel  bool                   `json:"disponivel" doc:"A empresa ligou o Telegram e há um bot para conectar"`
	Bot         string                 `json:"bot" doc:"@usuário do bot, quando houver"`
	Conectado   bool                   `json:"conectado"`
	Usuario     string                 `json:"usuario" doc:"@usuário da pessoa no Telegram, se tiver"`
	ChatFinal   string                 `json:"chat_final" doc:"Final do chat, mascarado"`
	ConectadoEm *time.Time             `json:"conectado_em"`
	Modo        string                 `json:"modo" enum:"assistente,vender,"`
	Espelhar    bool                   `json:"espelhar" doc:"Espelhar os avisos do sino no Telegram. Desligado por padrão: o texto dos avisos passa pelos servidores do Telegram, então só liga quem escolhe, categoria por categoria"`
	Categorias  []PreferenciaCategoria `json:"categorias"`
}

// LinkConexao é o link de uso único para conectar o Telegram.
type LinkConexao struct {
	Link     string    `json:"link" doc:"t.me/<bot>?start=<código>: abra no celular ou no Telegram do computador"`
	Bot      string    `json:"bot"`
	ExpiraEm time.Time `json:"expira_em"`
}

// PreferenciasInput altera o espelho do sino.
type PreferenciasInput struct {
	Espelhar   bool                   `json:"espelhar"`
	Categorias []PreferenciaCategoria `json:"categorias,omitempty" required:"false" maxItems:"7"`
}

// modoDaEmpresa diz qual bot a empresa usa: o próprio (há linha em telegram_bots) ou o da plataforma.
func modoDaEmpresa(ctx context.Context, tx pgx.Tx) (string, error) {
	var n int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM telegram_bots`).Scan(&n); err != nil {
		return "", err
	}
	if n > 0 {
		return botProprio, nil
	}
	return botPlataforma, nil
}

func (s *Service) Estado(ctx context.Context) (EstadoPessoa, error) {
	p, err := pessoaLogada(ctx)
	if err != nil {
		return EstadoPessoa{}, err
	}
	out := EstadoPessoa{Categorias: []PreferenciaCategoria{}}
	rem, ligado := s.canalLigado(ctx, p.TenantID)
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		modo, err := modoDaEmpresa(ctx, tx)
		if err != nil {
			return err
		}
		out.Disponivel = ligado && (modo == botProprio || s.PlataformaConfigurada())
		if out.Disponivel {
			out.Bot = rem
		}
		var chat int64
		err = tx.QueryRow(ctx, `SELECT chat_id, username, vinculado_em, modo, espelhar FROM telegram_vinculos WHERE tipo = 'equipe' AND user_id = $1`, p.UserID).
			Scan(&chat, &out.Usuario, &out.ConectadoEm, &out.Modo, &out.Espelhar)
		switch {
		case err == pgx.ErrNoRows:
			out.Espelhar = false
		case err != nil:
			return err
		default:
			out.Conectado, out.ChatFinal = true, mascarar(chat)
		}
		escolhas := map[string]bool{}
		rows, err := tx.Query(ctx, `SELECT categoria, ativo FROM telegram_preferencias WHERE user_id = $1`, p.UserID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var c string
			var a bool
			if err := rows.Scan(&c, &a); err != nil {
				return err
			}
			escolhas[c] = a
		}
		if err := rows.Err(); err != nil {
			return err
		}
		for _, c := range Categorias {
			a, ok := escolhas[c]
			out.Categorias = append(out.Categorias, PreferenciaCategoria{Categoria: c, Ativo: ok && a}) // opt-in: sem escolha, desligada
		}
		return nil
	})
	return out, err
}

// Conectar gera o link de uso único (vale poucos minutos). O código nunca fica guardado: só o hash.
func (s *Service) Conectar(ctx context.Context) (LinkConexao, error) {
	p, err := pessoaLogada(ctx)
	if err != nil {
		return LinkConexao{}, err
	}
	rem, ligado := s.canalLigado(ctx, p.TenantID)
	if !ligado {
		return LinkConexao{}, apperr.Conflict("O Telegram está desligado nesta empresa. Peça a quem administra para ligar em Configurações › Canais de mensagem.")
	}
	var out LinkConexao
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		modo, err := modoDaEmpresa(ctx, tx)
		if err != nil {
			return err
		}
		if modo == botPlataforma && !s.PlataformaConfigurada() {
			return apperr.Conflict("O bot do Telegram ainda não está configurado neste ambiente.")
		}
		bot := strings.TrimPrefix(rem, "@")
		if bot == "" {
			if modo != botPlataforma {
				return apperr.Conflict("O bot da empresa ainda não foi verificado. Peça a quem administra para testar a conexão.")
			}
			u, err := s.botDaPlataforma(ctx)
			if err != nil {
				return err
			}
			bot = u.Username
		}
		codigo := tokens.URL(16)
		out = LinkConexao{Link: "https://t.me/" + bot + "?start=" + codigo, Bot: "@" + bot, ExpiraEm: s.Agora().Add(s.cfg.ValidadeCodigo)}
		if _, err := tx.Exec(ctx, `DELETE FROM telegram_codigos WHERE user_id = $1 AND (usado_em IS NOT NULL OR expira_em < now() OR tipo = 'equipe')`, p.UserID); err != nil {
			return err
		}
		id := uuid.Must(uuid.NewV7())
		if _, err := tx.Exec(ctx, `INSERT INTO telegram_codigos (id, tenant_id, hash, tipo, user_id, bot, criado_por_nome, expira_em) VALUES ($1, app_tenant(), $2, 'equipe', $3, $4, $5, $6)`,
			id, tokens.Hash(codigo), p.UserID, modo, p.Nome, out.ExpiraEm); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "telegram", id, "link_gerado", map[string]any{"tipo": "equipe"})
	})
	return out, err
}

// Desconectar apaga o vínculo da pessoa e avisa no chat.
func (s *Service) Desconectar(ctx context.Context) error {
	p, err := pessoaLogada(ctx)
	if err != nil {
		return err
	}
	var chat int64
	var bot string
	var achou bool
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		e := tx.QueryRow(ctx, `DELETE FROM telegram_vinculos WHERE tipo = 'equipe' AND user_id = $1 RETURNING chat_id, bot`, p.UserID).Scan(&chat, &bot)
		if e == pgx.ErrNoRows {
			return nil
		}
		if e != nil {
			return e
		}
		achou = true
		return audit.Log(ctx, tx, "telegram", p.UserID, "desconectado", map[string]any{"origem": "app"})
	})
	if err != nil || !achou {
		return err
	}
	if tok, ok := s.tokenDoBot(ctx, bot, p.TenantID); ok {
		s.dizer(context.WithoutCancel(ctx), tok, chat, "Telegram desconectado do Nitrous. Para voltar, gere um novo link em Minha conta.", nil)
	}
	return nil
}

// SalvarPreferencias liga ou desliga o espelho do sino e as categorias.
func (s *Service) SalvarPreferencias(ctx context.Context, in PreferenciasInput) (EstadoPessoa, error) {
	p, err := pessoaLogada(ctx)
	if err != nil {
		return EstadoPessoa{}, err
	}
	for _, c := range in.Categorias {
		if !categoriaValida(c.Categoria) {
			return EstadoPessoa{}, apperr.InvalidMsg("Categoria desconhecida: " + c.Categoria)
		}
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE telegram_vinculos SET espelhar = $2 WHERE tipo = 'equipe' AND user_id = $1`, p.UserID, in.Espelhar); err != nil {
			return err
		}
		for _, c := range in.Categorias {
			if _, err := tx.Exec(ctx, `INSERT INTO telegram_preferencias (tenant_id, user_id, categoria, ativo) VALUES (app_tenant(), $1, $2, $3)
				ON CONFLICT (user_id, categoria) DO UPDATE SET ativo = EXCLUDED.ativo`, p.UserID, c.Categoria, c.Ativo); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return EstadoPessoa{}, err
	}
	return s.Estado(ctx)
}

func categoriaValida(c string) bool {
	for _, x := range Categorias {
		if x == c {
			return true
		}
	}
	return false
}

// ---------- cliente (consentimento explícito) ----------

// ConviteCliente é o link que a equipe entrega ao cliente. O cliente só entra depois de ler o aviso e tocar em «Aceito» no próprio bot.
type ConviteCliente struct {
	Link     string    `json:"link"`
	Bot      string    `json:"bot"`
	ExpiraEm time.Time `json:"expira_em"`
}

// StatusCliente diz se o cliente tem o Telegram conectado e o consentimento vigente.
type StatusCliente struct {
	Conectado     bool `json:"conectado"`
	Consentimento bool `json:"consentimento" doc:"O cliente aceitou receber avisos pelo Telegram e não revogou"`
}

// ConviteDoCliente gera o link de convite de um cliente (vale 3 dias: o cliente abre quando puder).
func (s *Service) ConviteDoCliente(ctx context.Context, pessoa uuid.UUID) (ConviteCliente, error) {
	if err := perms.Require(ctx, "cadastros.clientes.editar"); err != nil {
		return ConviteCliente{}, err
	}
	p := authctx.Atual(ctx)
	rem, ligado := s.canalLigado(ctx, p.TenantID)
	if !ligado {
		return ConviteCliente{}, apperr.Conflict("O Telegram está desligado nesta empresa.")
	}
	var out ConviteCliente
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var existe bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pessoas WHERE id = $1)`, pessoa).Scan(&existe); err != nil || !existe {
			if err == nil {
				err = apperr.NotFound("Cliente")
			}
			return err
		}
		modo, err := modoDaEmpresa(ctx, tx)
		if err != nil {
			return err
		}
		if modo == botPlataforma && !s.PlataformaConfigurada() {
			return apperr.Conflict("O bot do Telegram ainda não está configurado neste ambiente.")
		}
		bot := strings.TrimPrefix(rem, "@")
		if bot == "" {
			return apperr.Conflict("O bot ainda não foi verificado. Teste a conexão em Configurações › Canais de mensagem.")
		}
		codigo := tokens.URL(16)
		out = ConviteCliente{Link: "https://t.me/" + bot + "?start=" + codigo, Bot: "@" + bot, ExpiraEm: s.Agora().Add(72 * time.Hour)}
		id := uuid.Must(uuid.NewV7())
		if _, err := tx.Exec(ctx, `INSERT INTO telegram_codigos (id, tenant_id, hash, tipo, pessoa_id, bot, criado_por_nome, expira_em) VALUES ($1, app_tenant(), $2, 'cliente', $3, $4, $5, $6)`,
			id, tokens.Hash(codigo), pessoa, modo, p.Nome, out.ExpiraEm); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "telegram", id, "convite_cliente", map[string]any{"pessoa_id": pessoa})
	})
	return out, err
}

// StatusDoCliente lê a situação do cliente.
func (s *Service) StatusDoCliente(ctx context.Context, pessoa uuid.UUID) (StatusCliente, error) {
	if err := perms.Require(ctx, "cadastros.clientes.ver"); err != nil {
		return StatusCliente{}, err
	}
	var out StatusCliente
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := acesso.ExigirCliente(ctx, tx, acesso.OpVer, pessoa); err != nil {
			return err
		}
		var chat int64
		err := tx.QueryRow(ctx, `SELECT chat_id FROM telegram_vinculos WHERE tipo = 'cliente' AND pessoa_id = $1 ORDER BY vinculado_em DESC LIMIT 1`, pessoa).Scan(&chat)
		if err == pgx.ErrNoRows {
			return nil
		}
		if err != nil {
			return err
		}
		out.Conectado = true
		out.Consentimento, err = mensageria.ConsentimentoVigente(ctx, tx, mensageria.CanalTelegram, strconv.FormatInt(chat, 10))
		return err
	})
	return out, err
}
