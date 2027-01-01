package canais

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/canais/conector"
	"nitrous/api/internal/platform/anexo"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/busca"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/eventos"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
)

// CV-09: perguntas dos compradores (pré-venda). Os avisos do canal viram jobs que buscam a pergunta e a gravam (idempotente por conta e
// id externo); a consulta de reserva (jobSync) pega a que o aviso perdeu. O vendedor responde pelo Nitrous (tela, API ou MCP, o mesmo
// método), e a resposta é publicada no anúncio. Mensagens pós-venda: mensagens.go.

const (
	PermPerguntasVer       = "canais.perguntas.ver"
	PermPerguntasResponder = "canais.perguntas.responder"

	JobPergunta = "pergunta" // busca de novo uma pergunta que o canal avisou
	JobMensagem = "mensagem" // busca de novo a conversa de uma mensagem pós-venda que o canal avisou

	// metaRespostaHoras é a meta do Nitrous para responder (o canal mede a reputação pelo tempo de resposta): o prazo mostrado na caixa.
	metaRespostaHoras = 24
	// bloqueioEnvio impede dois envios simultâneos da mesma resposta (clique duplo, tela e MCP ao mesmo tempo).
	bloqueioEnvio = 60 * time.Second
)

// PerguntaCanal é a pergunta como a API a mostra. Não traz o documento nem o contato do comprador (o canal não os dá).
type PerguntaCanal struct {
	ID              uuid.UUID  `json:"id"`
	ContaID         uuid.UUID  `json:"conta_id"`
	Canal           string     `json:"canal"`
	ContaApelido    string     `json:"conta_apelido"`
	ExtID           string     `json:"ext_id" doc:"Código da pergunta no canal"`
	ExtAnuncioID    string     `json:"ext_anuncio_id" doc:"Código do anúncio no canal"`
	AnuncioID       *uuid.UUID `json:"anuncio_id" doc:"Anúncio no espelho do Nitrous; vazio enquanto ele não foi importado"`
	AnuncioTitulo   string     `json:"anuncio_titulo"`
	AnuncioLink     string     `json:"anuncio_link" doc:"Endereço do anúncio no canal; vazio quando ainda não se conhece"`
	Comprador       string     `json:"comprador"`
	Texto           string     `json:"texto"`
	Estado          string     `json:"estado" enum:"sem_resposta,respondida,encerrada"`
	Resposta        string     `json:"resposta,omitempty"`
	RespondidaEm    *time.Time `json:"respondida_em"`
	RespondidaPor   string     `json:"respondida_por,omitempty" doc:"Nome de quem respondeu pelo Nitrous; vazio quando foi respondida no canal"`
	CriadaNoCanalEm time.Time  `json:"criada_no_canal_em"`
	PrazoResposta   *time.Time `json:"prazo_resposta" doc:"Meta de resposta do Nitrous (24 h); vazio depois de respondida"`
	MaxResposta     int        `json:"max_resposta" doc:"Máximo de caracteres que o canal aceita na resposta"`
	FotoID          *uuid.UUID `json:"foto_id,omitempty" required:"false" doc:"Foto do produto vinculado ao anúncio"`
}

type PaginaPerguntaCanal struct {
	Items   []PerguntaCanal `json:"items"`
	Total   int             `json:"total"`
	Page    int             `json:"page"`
	PerPage int             `json:"per_page"`
}

type FiltroPerguntas struct {
	ContaID      uuid.UUID
	AnuncioID    uuid.UUID
	ExtAnuncioID string
	Estado       string
	Busca        string
	Ordem        string
	Page         int
	PerPage      int
}

// ResumoPerguntas alimenta o selo da aba e o aviso de prazo.
type ResumoPerguntas struct {
	SemResposta     int        `json:"sem_resposta" doc:"Perguntas aguardando resposta"`
	Atrasadas       int        `json:"atrasadas" doc:"Perguntas sem resposta além da meta de 24 h"`
	ProximoPrazo    *time.Time `json:"proximo_prazo" doc:"Prazo da pergunta sem resposta mais antiga"`
	MensagensNovas  int        `json:"mensagens_novas" doc:"Mensagens pós-venda do comprador ainda não lidas"`
	ConversasAberta int        `json:"conversas_aguardando" doc:"Conversas pós-venda cuja última mensagem é do comprador"`
}

// a foto é a do produto ligado ao anúncio (a do pai, para a variação sem foto própria)
var fotoDaPergunta = anexo.FotoItem("a.item_id", "(SELECT y.pai_id FROM itens y WHERE y.id = a.item_id)")

var selectPergunta = `SELECT q.id, q.conta_id, c.canal, c.apelido, q.ext_id, q.ext_anuncio_id, a.id, COALESCE(a.titulo, ''), COALESCE(a.permalink, ''),
	q.comprador_ext_id, q.comprador, q.texto, q.estado, q.resposta, q.respondida_em, COALESCE(u.nome, ''), q.criada_canal_em, q.prazo_resposta,
	` + fotoDaPergunta + `
	FROM mkt_perguntas q JOIN mkt_contas c ON c.id = q.conta_id
	LEFT JOIN mkt_anuncios a ON a.conta_id = q.conta_id AND a.ext_id = q.ext_anuncio_id
	LEFT JOIN users u ON u.id = q.respondida_por`

type linhaPergunta interface{ Scan(dest ...any) error }

func (s *Service) lerPergunta(r linhaPergunta) (PerguntaCanal, error) {
	var q PerguntaCanal
	var compradorID string
	if err := r.Scan(&q.ID, &q.ContaID, &q.Canal, &q.ContaApelido, &q.ExtID, &q.ExtAnuncioID, &q.AnuncioID, &q.AnuncioTitulo, &q.AnuncioLink,
		&compradorID, &q.Comprador, &q.Texto, &q.Estado, &q.Resposta, &q.RespondidaEm, &q.RespondidaPor, &q.CriadaNoCanalEm, &q.PrazoResposta, &q.FotoID); err != nil {
		return q, err
	}
	q.Comprador = nomeComprador(q.Comprador, compradorID)
	if q.AnuncioTitulo == "" {
		q.AnuncioTitulo = "Anúncio " + q.ExtAnuncioID
	}
	if cn, ok := s.reg.Obter(q.Canal); ok {
		if pc, ok := cn.(conector.ConectorPerguntas); ok {
			q.MaxResposta = pc.Regras().MaxResposta
		}
	}
	return q, nil
}

// nomeComprador: o apelido, ou «Comprador 1234» (os 4 últimos dígitos do id) quando o canal não dá o apelido.
func nomeComprador(apelido, extID string) string {
	if a := strings.TrimSpace(apelido); a != "" {
		return a
	}
	if extID == "" {
		return "Comprador"
	}
	r := []rune(extID)
	if len(r) > 4 {
		r = r[len(r)-4:]
	}
	return "Comprador " + string(r)
}

// ---------- validação do texto (regras do canal) ----------

var (
	reURL   = regexp.MustCompile(`(?i)(https?://|www\.|\b[a-z0-9-]{2,}\.(com|net|org|br|io|app|link|ly)(/|\s|$|[,;:!?).]))`)
	reEmail = regexp.MustCompile(`[\w.+-]+@[\w-]+\.[\w.-]+`)
	reRede  = regexp.MustCompile(`(?i)\b(whats(app)?|zap(zap)?|telegram|insta(gram)?|facebook)\b`)
)

// ContatoNoTexto diz o que no texto parece contato (telefone, e-mail, site ou convite para outra conversa). Os canais proíbem: o
// Mercado Livre apaga ou bloqueia a resposta. Vazio quando o texto está limpo.
func ContatoNoTexto(texto string) string {
	switch {
	case reEmail.MatchString(texto):
		return "e-mail"
	case reURL.MatchString(texto):
		return "endereço de site"
	case br.TelefoneIsolado.MatchString(texto):
		return "telefone"
	case reRede.MatchString(texto):
		return "convite para outro aplicativo de conversa"
	}
	return ""
}

// validarTexto confere tamanho e contato conforme as regras do canal; devolve o texto limpo de espaços nas pontas.
func validarTexto(campo, texto string, max int, semContatos bool) (string, error) {
	texto = strings.TrimSpace(strings.ReplaceAll(texto, "\r\n", "\n"))
	if texto == "" {
		return "", apperr.Invalid(map[string]string{campo: "Informe o texto."})
	}
	if n := utf8.RuneCountInString(texto); max > 0 && n > max {
		return "", apperr.Invalid(map[string]string{campo: fmt.Sprintf("O canal aceita até %d caracteres; o texto tem %d.", max, n)})
	}
	if semContatos {
		if c := ContatoNoTexto(texto); c != "" {
			return "", apperr.Invalid(map[string]string{campo: "O canal não permite " + c + " no texto. Remova-o e envie novamente."})
		}
	}
	return texto, nil
}

// erroDoCanalPergunta traduz o erro de uma chamada ao canal, feita na hora a pedido do vendedor, para o erro que ele entende.
func erroDoCanalPergunta(err error) error {
	regra, ehRegra := conector.Regra(err)
	var lim *conector.ErrLimite
	var aut *conector.ErrAutenticacao
	var ind *conector.ErrIndisponivel
	switch {
	case err == nil:
		return nil
	case ehRegra:
		return apperr.InvalidMsg(regra.Msg)
	case errors.As(err, &lim):
		return apperr.TooManyRequests("O canal limitou o número de chamadas. Tente novamente em instantes.", lim.Espera)
	case errors.As(err, &aut), errors.Is(err, errContaIndisponivel):
		return apperr.Conflict("A conta do canal precisa ser reconectada. Vá em Vendas online › Canais conectados e reconecte.")
	case errors.As(err, &ind):
		return apperr.Conflict(ind.Msg + " Tente novamente em instantes.")
	}
	return err
}

// ---------- leitura ----------

// ListarPerguntas: a fila de perguntas. Sem estado, as sem resposta vêm primeiro (a mais antiga no topo: é a mais urgente).
func (s *Service) ListarPerguntas(ctx context.Context, f FiltroPerguntas) (PaginaPerguntaCanal, error) {
	if err := perms.Require(ctx, PermPerguntasVer); err != nil {
		return PaginaPerguntaCanal{}, err
	}
	jan := db.NovaJanela(f.Page, f.PerPage, 25, 200)
	f.Page, f.PerPage = jan.Page, jan.Per
	switch f.Estado {
	case "", conector.PerguntaSemResposta, conector.PerguntaRespondida, conector.PerguntaEncerrada:
	default:
		return PaginaPerguntaCanal{}, apperr.Invalid(map[string]string{"estado": "Estado inválido (sem_resposta, respondida ou encerrada)."})
	}
	var ordem string
	switch f.Ordem {
	case "antigas":
		ordem = "q.criada_canal_em ASC, q.id"
	case "recentes":
		ordem = "q.criada_canal_em DESC, q.id"
	case "":
		switch f.Estado {
		case conector.PerguntaSemResposta:
			ordem = "q.criada_canal_em ASC, q.id" // a mais antiga é a mais urgente
		case "":
			ordem = "(q.estado = 'sem_resposta') DESC, CASE WHEN q.estado = 'sem_resposta' THEN q.criada_canal_em END ASC, q.criada_canal_em DESC, q.id"
		default:
			ordem = "COALESCE(q.respondida_em, q.criada_canal_em) DESC, q.id"
		}
	default:
		return PaginaPerguntaCanal{}, apperr.Invalid(map[string]string{"ordem": "Ordem inválida (antigas ou recentes)."})
	}
	out := PaginaPerguntaCanal{Items: []PerguntaCanal{}, Page: f.Page, PerPage: f.PerPage}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		lojas, restrito, err := perms.Restrito(ctx, tx)
		if err != nil {
			return err
		}
		c := db.NovasCondicoes("c.situacao <> 'desconectada'")
		if f.ContaID != uuid.Nil {
			c.Add("q.conta_id = ?", f.ContaID)
		}
		if f.AnuncioID != uuid.Nil {
			c.Add("a.id = ?", f.AnuncioID)
		}
		if f.ExtAnuncioID != "" {
			c.Add("q.ext_anuncio_id = ?", f.ExtAnuncioID)
		}
		if f.Estado != "" {
			c.Add("q.estado = ?", f.Estado)
		}
		if err := c.Buscar(ctx, tx, "mkt_perguntas q LEFT JOIN mkt_anuncios a ON a.conta_id = q.conta_id AND a.ext_id = q.ext_anuncio_id", busca.Colunas{
			Texto: []string{"q.texto", "q.resposta", "q.comprador", "a.titulo"}, Codigo: []string{"q.ext_anuncio_id"}, Exato: []string{"q.ext_id"}}, f.Busca); err != nil {
			return err
		}
		if restrito {
			c.Add("c.loja_id = ANY(?)", lojas)
		}
		w := " WHERE " + strings.Join(c.Onde, " AND ")
		from := ` FROM mkt_perguntas q JOIN mkt_contas c ON c.id = q.conta_id LEFT JOIN mkt_anuncios a ON a.conta_id = q.conta_id AND a.ext_id = q.ext_anuncio_id`
		if err := tx.QueryRow(ctx, `SELECT count(*)`+from+w, c.Args...).Scan(&out.Total); err != nil {
			return err
		}
		limite, argsJ := jan.SQLParam(c.Proximo())
		c.Args = append(c.Args, argsJ...)
		// x:ok sql: ordem escolhida por switch entre constantes; w de fragmentos com $n
		rows, err := tx.Query(ctx, selectPergunta+w+fmt.Sprintf(` ORDER BY %s`, ordem)+limite, c.Args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			q, err := s.lerPergunta(rows)
			if err != nil {
				return err
			}
			out.Items = append(out.Items, q)
		}
		return rows.Err()
	})
	return out, err
}

// ObterPergunta devolve uma pergunta (404 para a de outra empresa ou de loja sem acesso).
func (s *Service) ObterPergunta(ctx context.Context, id uuid.UUID) (PerguntaCanal, error) {
	if err := perms.Require(ctx, PermPerguntasVer); err != nil {
		return PerguntaCanal{}, err
	}
	var q PerguntaCanal
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		q, err = s.perguntaPorID(ctx, tx, id)
		return err
	})
	return q, err
}

func (s *Service) perguntaPorID(ctx context.Context, tx pgx.Tx, id uuid.UUID) (PerguntaCanal, error) {
	var lojaID uuid.UUID
	q, err := s.lerPergunta(tx.QueryRow(ctx, selectPergunta+` WHERE q.id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return q, apperr.NotFound("Pergunta")
	}
	if err != nil {
		return q, err
	}
	if err := tx.QueryRow(ctx, `SELECT loja_id FROM mkt_contas WHERE id = $1`, q.ContaID).Scan(&lojaID); err != nil {
		return q, err
	}
	if err := perms.RequireLoja(ctx, tx, lojaID); err != nil {
		return q, apperr.NotFound("Pergunta")
	}
	return q, nil
}

// ResumoDePerguntas conta o que espera resposta, para o selo da aba e o painel.
func (s *Service) ResumoDePerguntas(ctx context.Context) (ResumoPerguntas, error) {
	if err := perms.Require(ctx, PermPerguntasVer); err != nil {
		return ResumoPerguntas{}, err
	}
	var r ResumoPerguntas
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		lojas, restrito, err := perms.Restrito(ctx, tx)
		if err != nil {
			return err
		}
		var lojasArg any
		if restrito {
			lojasArg = lojas
		}
		if err := tx.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE q.prazo_resposta < now()), min(q.prazo_resposta)
			FROM mkt_perguntas q JOIN mkt_contas c ON c.id = q.conta_id
			WHERE q.estado = 'sem_resposta' AND c.situacao <> 'desconectada' AND ($1::uuid[] IS NULL OR c.loja_id = ANY($1))`, lojasArg).Scan(&r.SemResposta, &r.Atrasadas, &r.ProximoPrazo); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `SELECT count(*) FILTER (WHERE m.sentido = 'recebida' AND m.lida_em IS NULL),
				count(DISTINCT (m.conta_id, m.ext_pack_id)) FILTER (WHERE m.sentido = 'recebida' AND m.lida_em IS NULL)
			FROM mkt_mensagens m JOIN mkt_contas c ON c.id = m.conta_id
			WHERE c.situacao <> 'desconectada' AND ($1::uuid[] IS NULL OR c.loja_id = ANY($1))`, lojasArg).Scan(&r.MensagensNovas, &r.ConversasAberta)
	})
	return r, err
}

// ---------- responder ----------

// recusaDeResponder é a ordem das recusas de ResponderPergunta: já respondida, encerrada pelo canal, conta que não deixa agir
// (erroDaConta) e resposta já em envio. A ordem é a que o usuário vê quando mais de uma vale ao mesmo tempo.
func recusaDeResponder(estado, situacao string, respondendoAte *time.Time, agora time.Time) error {
	switch estado {
	case conector.PerguntaRespondida:
		return apperr.Conflict("Esta pergunta já foi respondida.")
	case conector.PerguntaEncerrada:
		return apperr.Conflict("O canal encerrou esta pergunta; não é mais possível responder.")
	}
	if err := erroDaConta(situacao, "responder"); err != nil {
		return err
	}
	if respondendoAte != nil && respondendoAte.After(agora) {
		return apperr.Conflict("Já há uma resposta sendo enviada a esta pergunta. Aguarde um instante.")
	}
	return nil
}

// ResponderPergunta publica a resposta no anúncio, em nome do vendedor. O mesmo método serve a tela, a API e o MCP. Confere o tamanho
// e o contato (regras do canal) antes de chamar; trava a pergunta contra envio duplo enquanto o canal responde.
func (s *Service) ResponderPergunta(ctx context.Context, id uuid.UUID, texto string) (PerguntaCanal, error) {
	if err := perms.Require(ctx, PermPerguntasResponder); err != nil {
		return PerguntaCanal{}, err
	}
	p := authctx.Atual(ctx)
	var conta ContaRef
	var extID string
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var situacao, estado string
		var ate *time.Time
		var agora time.Time
		err := tx.QueryRow(ctx, `SELECT q.ext_id, q.estado, q.respondendo_ate, now(), c.id, c.loja_id, c.canal, c.situacao
			FROM mkt_perguntas q JOIN mkt_contas c ON c.id = q.conta_id WHERE q.id = $1 FOR UPDATE OF q`, id).
			Scan(&extID, &estado, &ate, &agora, &conta.ID, &conta.LojaID, &conta.Canal, &situacao)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound("Pergunta")
		}
		if err != nil {
			return err
		}
		if err := perms.RequireLoja(ctx, tx, conta.LojaID); err != nil {
			return apperr.NotFound("Pergunta")
		}
		if err := recusaDeResponder(estado, situacao, ate, agora); err != nil {
			return err
		}
		pc, err := s.conectorPerguntas(conta.Canal)
		if err != nil {
			return err
		}
		rg := pc.Regras()
		if texto, err = validarTexto("texto", texto, rg.MaxResposta, rg.SemContatos); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE mkt_perguntas SET respondendo_ate = now() + $2::interval WHERE id = $1`, id, fmt.Sprintf("%d seconds", int(bloqueioEnvio.Seconds())))
		return err
	})
	if err != nil {
		return PerguntaCanal{}, err
	}
	soltar := func(c context.Context) {
		_ = s.db.Tx(sistema(c, p.TenantID), func(tx pgx.Tx) error {
			_, e := tx.Exec(c, `UPDATE mkt_perguntas SET respondendo_ate = NULL WHERE id = $1`, id)
			return e
		})
	}
	errCanal := s.chamarCanal(ctx, p.TenantID, conta, func(c context.Context, cn conector.Conector, cr conector.Credencial) error {
		return cn.(conector.ConectorPerguntas).ResponderPergunta(c, cr, extID, texto)
	})
	if errCanal != nil {
		soltar(context.WithoutCancel(ctx))
		return PerguntaCanal{}, erroDoCanalPergunta(errCanal)
	}
	var q PerguntaCanal
	cctx := context.WithoutCancel(ctx) // o canal já publicou a resposta: gravar não pode depender de a requisição continuar aberta
	err = s.db.Tx(cctx, func(tx pgx.Tx) error {
		var por *uuid.UUID
		if p.UserID != uuid.Nil {
			por = &p.UserID
		}
		if _, err := tx.Exec(cctx, `UPDATE mkt_perguntas SET estado = 'respondida', resposta = $2, respondida_em = now(), respondida_por = $3, respondendo_ate = NULL, prazo_resposta = NULL, atualizada_em = now() WHERE id = $1`, id, texto, por); err != nil {
			return err
		}
		var err error
		q, err = s.perguntaPorID(cctx, tx, id)
		return err
	})
	if err == nil {
		// à parte: o canal já publicou a resposta. O texto dela não entra no registro.
		_ = s.db.TxRegistrando(cctx, "canais: registrar resposta à pergunta", func(tx pgx.Tx) error {
			return audit.Log(cctx, tx, "canal_pergunta", id, "respondida", map[string]any{"conta": conta.ID})
		})
	}
	return q, err
}

func (s *Service) conectorPerguntas(canal string) (conector.ConectorPerguntas, error) {
	cn, ok := s.reg.Obter(canal)
	if !ok {
		return nil, apperr.Conflict("O canal não está disponível no Nitrous.")
	}
	pc, ok := cn.(conector.ConectorPerguntas)
	if !ok {
		return nil, apperr.Conflict("Este canal ainda não tem perguntas e mensagens no Nitrous.")
	}
	return pc, nil
}

// ---------- importação (avisos e consulta de reserva) ----------

// jobPergunta busca a pergunta avisada e a grava.
func (s *Service) jobPergunta(ctx context.Context, tenant uuid.UUID, j job) error {
	var p conector.Pergunta
	err := s.chamarCanal(ctx, tenant, j.Conta, func(c context.Context, cn conector.Conector, cr conector.Credencial) error {
		pc, ok := cn.(conector.ConectorPerguntas)
		if !ok {
			return &conector.ErrRegra{Codigo: "nao_suportado", Msg: "O canal não oferece perguntas."}
		}
		var err error
		p, err = pc.ObterPergunta(c, cr, j.Alvo)
		return err
	})
	if err != nil {
		return err
	}
	return s.gravarPergunta(ctx, tenant, j.Conta, p)
}

// gravarPergunta é idempotente (conta + id externo). O que o vendedor já respondeu pelo Nitrous não volta a «sem resposta». Só a
// pergunta NOVA e ainda sem resposta gera o evento do sino (a repetição do aviso não avisa duas vezes).
func (s *Service) gravarPergunta(ctx context.Context, tenant uuid.UUID, conta ContaRef, p conector.Pergunta) error {
	if p.ExtID == "" {
		return nil
	}
	if p.Estado == "" {
		p.Estado = conector.PerguntaSemResposta
	}
	if p.CriadaEm.IsZero() {
		p.CriadaEm = s.agora()
	}
	var prazo *time.Time
	if p.Estado == conector.PerguntaSemResposta {
		t := p.CriadaEm.Add(metaRespostaHoras * time.Hour)
		prazo = &t
	}
	var respondidaEm *time.Time
	if !p.RespondidaEm.IsZero() {
		t := p.RespondidaEm
		respondidaEm = &t
	}
	return s.db.Tx(sistema(ctx, tenant), func(tx pgx.Tx) error {
		id := uuid.Must(uuid.NewV7())
		var nova bool
		if err := tx.QueryRow(ctx, `INSERT INTO mkt_perguntas (id, tenant_id, conta_id, ext_id, ext_anuncio_id, comprador_ext_id, comprador, texto, estado, resposta, respondida_em, criada_canal_em, prazo_resposta)
			VALUES ($1, app_tenant(), $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
			ON CONFLICT (conta_id, ext_id) DO UPDATE SET
				estado = CASE WHEN mkt_perguntas.estado = 'respondida' THEN 'respondida' ELSE EXCLUDED.estado END,
				resposta = CASE WHEN EXCLUDED.resposta <> '' THEN EXCLUDED.resposta ELSE mkt_perguntas.resposta END,
				respondida_em = COALESCE(mkt_perguntas.respondida_em, EXCLUDED.respondida_em),
				prazo_resposta = CASE WHEN mkt_perguntas.estado = 'respondida' OR EXCLUDED.estado <> 'sem_resposta' THEN NULL ELSE mkt_perguntas.prazo_resposta END,
				comprador = CASE WHEN EXCLUDED.comprador <> '' THEN EXCLUDED.comprador ELSE mkt_perguntas.comprador END,
				atualizada_em = now()
			RETURNING id, (xmax = 0)`,
			id, conta.ID, p.ExtID, p.AnuncioExtID, p.CompradorExtID, p.Comprador, texto.Limitar(p.Texto, 4000), p.Estado, texto.Limitar(p.Resposta, 4000), respondidaEm, p.CriadaEm, prazo).Scan(&id, &nova); err != nil {
			return err
		}
		if !nova {
			return nil
		}
		var titulo string
		if p.AnuncioExtID != "" {
			err := tx.QueryRow(ctx, `SELECT titulo FROM mkt_anuncios WHERE conta_id = $1 AND ext_id = $2`, conta.ID, p.AnuncioExtID).Scan(&titulo)
			switch {
			case err == nil:
			case errors.Is(err, pgx.ErrNoRows):
				// o anúncio ainda não está no espelho: busca, para a caixa mostrar o título e o endereço
				if err := s.enfileirar(ctx, tx, conta.ID, JobAnuncio, p.AnuncioExtID, "anuncio:"+p.AnuncioExtID, map[string]any{}, s.agora()); err != nil {
					return err
				}
			default:
				return err
			}
		}
		if p.Estado != conector.PerguntaSemResposta {
			return nil
		}
		loja := conta.LojaID
		return eventos.PublicarNaLoja(sistema(ctx, tenant), tx, eventos.CanalPerguntaNova, id, &loja, map[string]any{
			"id": id, "conta_id": conta.ID, "canal": conta.Canal, "loja_id": loja, "anuncio": titulo, "texto": texto.Limitar(p.Texto, 300),
		})
	})
}

// sincronizarPerguntas é a parte da consulta de reserva que cobre o aviso perdido: importa as perguntas sem resposta do canal e
// refaz as que o Nitrous ainda tem como abertas e o canal já não lista (respondidas direto no canal, encerradas).
func (s *Service) sincronizarPerguntas(ctx context.Context, tenant uuid.UUID, conta ContaRef) error {
	cn, ok := s.reg.Obter(conta.Canal)
	if !ok {
		return nil
	}
	if _, ok := cn.(conector.ConectorPerguntas); !ok {
		return nil
	}
	vistas := map[string]bool{}
	cursor, completo := "", false
	for pag := 0; pag < paginasPorSync; pag++ {
		var pagina conector.Pagina[conector.Pergunta]
		err := s.chamarCanal(ctx, tenant, conta, func(c context.Context, cn conector.Conector, cr conector.Credencial) error {
			var err error
			pagina, err = cn.(conector.ConectorPerguntas).ListarPerguntasSemResposta(c, cr, cursor)
			return err
		})
		if err != nil {
			return err
		}
		for _, p := range pagina.Itens {
			vistas[p.ExtID] = true
			if err := s.gravarPergunta(ctx, tenant, conta, p); err != nil {
				return err
			}
		}
		if pagina.Proximo == "" {
			completo = true
			break
		}
		cursor = pagina.Proximo
	}
	if !completo {
		return nil
	}
	var abertas []string
	if err := s.db.Tx(sistema(ctx, tenant), func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT ext_id FROM mkt_perguntas WHERE conta_id = $1 AND estado = 'sem_resposta' AND respondendo_ate IS NULL ORDER BY criada_canal_em LIMIT 100`, conta.ID)
		if err != nil {
			return err
		}
		abertas, err = pgx.CollectRows(rows, pgx.RowTo[string])
		return err
	}); err != nil {
		return err
	}
	refeitas := 0
	for _, ext := range abertas {
		if vistas[ext] || refeitas >= 20 {
			continue
		}
		refeitas++
		var p conector.Pergunta
		if err := s.chamarCanal(ctx, tenant, conta, func(c context.Context, cn conector.Conector, cr conector.Credencial) error {
			var err error
			p, err = cn.(conector.ConectorPerguntas).ObterPergunta(c, cr, ext)
			return err
		}); err != nil {
			if _, ok := conector.Regra(err); ok { // sumiu no canal: fecha a nossa
				p = conector.Pergunta{ExtID: ext, Estado: conector.PerguntaEncerrada}
			} else {
				return err
			}
		}
		if err := s.gravarPergunta(ctx, tenant, conta, p); err != nil {
			return err
		}
	}
	return nil
}
