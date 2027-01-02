package telegram

import (
	"context"
	"log/slog"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/mensageria"
	pt "nitrous/api/internal/platform/texto"
	tokens "nitrous/api/internal/platform/token"
)

const (
	msgNaoConectado = "Para conectar este Telegram ao Nitrous, abra Minha conta no Nitrous, toque em Conectar Telegram e utilize o link exibido."
	msgLinkInvalido = "Este link não é mais válido: ele é de uso único e vence em poucos minutos. Gere outro no Nitrous (Minha conta › Conectar Telegram)."
	msgDesligado    = "O Telegram está desativado pela sua empresa."
	msgAjudaEquipe  = "Nitrous no Telegram.\nEnvie um texto ou áudio para usar o Assistente.\n/vender: montar um orçamento por conversa\n/assistente: voltar ao Assistente\n/aprovacoes: solicitações aguardando a sua decisão\n/sair: desconectar este Telegram"
	msgClienteFixa  = "Este canal só envia avisos da empresa (boleto, orçamento e entrega). Para falar com a loja, use o telefone ou o WhatsApp dela. Envie /sair para não receber mais avisos."
)

// Tratar é o caminho de um update: confere se é conversa privada, limita, acha quem é o chat e despacha para vincular, sair, equipe,
// cliente ou botão. Chat desconhecido não recebe resposta (nem «não conheço você»), exceto no /start com um link.
func (s *Service) Tratar(ctx context.Context, o origem, u Update) {
	var chat int64
	var m *MensagemRecebida
	var cb *Callback
	chaveUpdate := o.bot + ":" + o.tenant.String() + ":" + strconv.FormatInt(u.UpdateID, 10)
	switch {
	case u.CallbackQuery != nil:
		cb = u.CallbackQuery
		if cb.Message == nil || cb.Message.Chat.Type != "private" || cb.Message.Chat.ID != cb.From.ID {
			return
		}
		chat = cb.From.ID
		chaveUpdate += ":cb:" + cb.ID
	case u.Message != nil:
		m = u.Message
		if m.Chat.Type != "private" || m.From == nil || m.From.IsBot || m.From.ID != m.Chat.ID {
			return // grupos, canais e bots: nada do ERP vai para lá
		}
		chat = m.Chat.ID
	default:
		return
	}
	if s.jaVisto(chaveUpdate) {
		return
	}
	if _, ok := s.limChat.Permitir(chatEmTexto(chat)); !ok {
		slog.WarnContext(ctx, "telegram: chat acima do limite", "chat", mascarar(chat))
		return
	}
	var tenantPtr *uuid.UUID
	if o.bot == botProprio {
		tenantPtr = &o.tenant
	}
	vs, err := s.vinculosDoChat(ctx, o.bot, chat, tenantPtr)
	if err != nil {
		slog.ErrorContext(ctx, "telegram: falha ao buscar o vínculo do chat", "chat", mascarar(chat), "erro", Mascarar(err.Error()))
		return
	}
	tokenPlat := ""
	if o.bot == botPlataforma {
		tokenPlat = s.cfg.TokenPlataforma
	}
	var equipe *vinculo
	var clientes []vinculo
	for i := range vs {
		if vs[i].Tipo == "equipe" && equipe == nil {
			equipe = &vs[i]
		} else if vs[i].Tipo == "cliente" {
			clientes = append(clientes, vs[i])
		}
	}
	// o token de resposta: bot da plataforma, ou o do cofre da empresa (que vem do webhook)
	token := tokenPlat
	if o.bot == botProprio {
		if t, ok := s.tokenDoBot(ctx, botProprio, o.tenant); ok {
			token = t
		}
	}
	if token == "" {
		return
	}

	if cb != nil {
		s.clicar(ctx, o, token, chat, cb, equipe)
		return
	}
	texto := strings.TrimSpace(m.Text)
	cmd, arg := comando(texto)
	switch cmd {
	case "/start":
		s.iniciar(ctx, o, token, chat, m, arg, equipe != nil)
		return
	case "/sair":
		s.sair(ctx, o, token, chat, tenantPtr)
		return
	}
	switch {
	case equipe != nil:
		s.equipe(ctx, o, token, chat, *equipe, m, texto, cmd, chaveUpdate)
	case len(clientes) > 0:
		s.dizer(ctx, token, chat, msgClienteFixa, nil)
	}
}

// comando separa «/cmd@bot arg» em («/cmd», «arg»); texto que não começa por «/» devolve cmd vazio.
func comando(t string) (string, string) {
	if !strings.HasPrefix(t, "/") {
		return "", t
	}
	c, arg, _ := strings.Cut(t, " ")
	if i := strings.IndexByte(c, '@'); i >= 0 {
		c = c[:i]
	}
	return strings.ToLower(c), strings.TrimSpace(arg)
}

// codigoDe lê o código de /start (só letras, números, «-» e «_»; o Telegram já limita a 64).
func codigoDe(arg string) string {
	if arg == "" || len(arg) > 64 {
		return ""
	}
	for _, r := range arg {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
			return ""
		}
	}
	return arg
}

type codigoRow struct {
	ID, Tenant uuid.UUID
	Tipo, Bot  string
	User       *uuid.UUID
	Pessoa     *uuid.UUID
}

func (s *Service) buscarCodigo(ctx context.Context, sql string, arg any) (codigoRow, bool) {
	var c codigoRow
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, sql, arg).Scan(&c.ID, &c.Tenant, &c.Tipo, &c.User, &c.Pessoa, &c.Bot)
	})
	return c, err == nil
}

// iniciar trata /start: com código, vincula a equipe ou pede o consentimento do cliente.
func (s *Service) iniciar(ctx context.Context, o origem, token string, chat int64, m *MensagemRecebida, arg string, jaEquipe bool) {
	cod := codigoDe(arg)
	if cod == "" {
		if jaEquipe {
			s.dizer(ctx, token, chat, "Você já está conectado ao Nitrous.\n"+msgAjudaEquipe, nil)
		} else {
			s.dizer(ctx, token, chat, msgNaoConectado, nil)
		}
		return
	}
	c, ok := s.buscarCodigo(ctx, `SELECT id, tenant_id, tipo, user_id, pessoa_id, bot FROM app_telegram_codigo($1)`, tokens.Hash(cod))
	if !ok || c.Bot != o.bot || (o.bot == botProprio && c.Tenant != o.tenant) {
		s.dizer(ctx, token, chat, msgLinkInvalido, nil)
		return
	}
	_, ligado := s.canalLigado(ctx, c.Tenant)
	if !ligado {
		s.dizer(ctx, token, chat, msgDesligado, nil)
		return
	}
	nomeEmpresa := s.nomeDaEmpresa(ctx, c.Tenant)
	if c.Tipo == "cliente" {
		texto := nomeEmpresa + " deseja enviar avisos por este canal: boleto, orçamento e entrega.\n\nArmazenamos apenas o identificador deste chat do Telegram, para a entrega dos avisos.\nPara deixar de receber, envie /sair.\n\nVocê aceita receber esses avisos?"
		s.dizer(ctx, token, chat, texto, [][]BotaoInline{{
			{Text: "Aceito", CallbackData: s.assin.Dados(BotaoConsent, OpAprovar, c.ID, chat)},
			{Text: "Não aceito", CallbackData: s.assin.Dados(BotaoConsent, OpRejeitar, c.ID, chat)},
		}})
		return
	}
	// equipe: a pessoa precisa ter acesso ativo agora
	if c.User == nil {
		s.dizer(ctx, token, chat, msgLinkInvalido, nil)
		return
	}
	if _, err := s.iam.AcessoDoAtendente(ctx, c.Tenant, *c.User); err != nil {
		s.dizer(ctx, token, chat, "O seu acesso ao Nitrous está inativo. Fale com quem administra a empresa.", nil)
		return
	}
	username := ""
	if m != nil && m.From != nil && m.From.Username != "" {
		username = "@" + m.From.Username
	}
	v, err := s.vincular(ctx, c.ID, chat, username)
	if err != nil {
		if db.Violou(err, db.PGChatOcupado) {
			s.dizer(ctx, token, chat, "Este Telegram já está conectado a outro usuário ou empresa. Envie /sair nele antes, ou solicite ao outro usuário que desconecte.", nil)
		} else {
			s.dizer(ctx, token, chat, msgLinkInvalido, nil)
		}
		return
	}
	nome := s.nomeDoUsuario(ctx, c.Tenant, *c.User)
	_ = s.db.TxRegistrando(ctxEmpresa(ctx, c.Tenant), "telegram.auditoria.conectado", func(tx pgx.Tx) error {
		return audit.Log(ctxEmpresa(ctx, c.Tenant), tx, "telegram", v, "conectado", map[string]any{"tipo": "equipe", "bot": o.bot, "chat": mascarar(chat)})
	})
	s.dizer(ctx, token, chat, "Conectado: "+pt.UmaLinha(nome)+" ("+pt.UmaLinha(nomeEmpresa)+").\n\nOs avisos do sino só serão enviados para este chat depois que você ativar, em Minha conta, as categorias desejadas (o texto deles trafega pelos servidores do Telegram).\n\n"+msgAjudaEquipe, nil)
}

// vincular consome o código e grava o vínculo (função SECURITY DEFINER; uma vez só).
func (s *Service) vincular(ctx context.Context, codigo uuid.UUID, chat int64, username string) (uuid.UUID, error) {
	var v uuid.UUID
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT vinculo_id FROM app_telegram_vincular($1, $2, $3)`, codigo, chat, username).Scan(&v)
	})
	return v, err
}

func (s *Service) nomeDaEmpresa(ctx context.Context, tenant uuid.UUID) string {
	var n string
	_ = s.db.TxRegistrando(ctxEmpresa(ctx, tenant), "telegram.nome_da_empresa", func(tx pgx.Tx) error {
		_, err := db.Opcional(tx.QueryRow(ctx, `SELECT nome FROM tenants WHERE id = app_tenant()`), &n)
		return err
	})
	if n == "" {
		n = "A empresa"
	}
	return n
}

func (s *Service) nomeDoUsuario(ctx context.Context, tenant, user uuid.UUID) string {
	var n string
	_ = s.db.TxRegistrando(ctxEmpresa(ctx, tenant), "telegram.nome_do_usuario", func(tx pgx.Tx) (err error) {
		n, _, err = db.NomeDe(ctx, tx, "users", user)
		return err
	})
	return n
}

// sair apaga os vínculos do chat neste bot e revoga o consentimento dos clientes.
func (s *Service) sair(ctx context.Context, o origem, token string, chat int64, tenant *uuid.UUID) {
	type apagado struct {
		tenant uuid.UUID
		tipo   string
		pessoa *uuid.UUID
	}
	var apagados []apagado
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT tenant_id, tipo, pessoa_id FROM app_telegram_sair($1, $2, $3)`, chat, o.bot, tenant)
		if err != nil {
			return err
		}
		apagados, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (apagado, error) {
			var a apagado
			return a, r.Scan(&a.tenant, &a.tipo, &a.pessoa)
		})
		return err
	})
	if err != nil {
		slog.ErrorContext(ctx, "telegram: falha ao desconectar o chat", "chat", mascarar(chat), "erro", Mascarar(err.Error()))
		return
	}
	if len(apagados) == 0 {
		s.dizer(ctx, token, chat, "Este Telegram não estava conectado ao Nitrous.", nil)
		return
	}
	cliente := false
	for _, a := range apagados {
		ectx := ctxEmpresa(ctx, a.tenant)
		if a.tipo == "cliente" {
			cliente = true
			if err := s.msg.ConsentimentoDoContato(ectx, mensageria.CanalTelegram, chatEmTexto(chat), mensageria.ConsentimentoRevogado, a.pessoa, "/sair no bot do Telegram"); err != nil {
				slog.ErrorContext(ctx, "telegram: não consegui registrar a revogação", "chat", mascarar(chat), "erro", err.Error())
			}
		}
		_ = s.db.TxRegistrando(ectx, "telegram.auditoria.desconectado", func(tx pgx.Tx) error {
			return audit.Log(ectx, tx, "telegram", uuid.Must(uuid.NewV7()), "desconectado", map[string]any{"tipo": a.tipo, "origem": "sair", "chat": mascarar(chat)})
		})
	}
	if cliente {
		s.dizer(ctx, token, chat, "Concluído: você não receberá mais avisos por este canal.", nil)
	} else {
		s.dizer(ctx, token, chat, "Telegram desconectado do Nitrous. Para voltar, gere um novo link em Minha conta.", nil)
	}
}

// mensagemDeErro devolve a frase do erro de negócio, sem detalhe técnico.
func mensagemDeErro(err error) string {
	if e, ok := apperr.As(err); ok {
		if e.Msg != "" {
			return pt.UmaLinha(e.Msg)
		}
	}
	return "Não foi possível concluir no momento. Tente novamente em instantes."
}
