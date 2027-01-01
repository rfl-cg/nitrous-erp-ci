package canais

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/canais/conector"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/busca"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
)

// CV-09: mensagens pós-venda. A conversa é o pacote do canal (um carrinho, com um ou mais pedidos). O aviso traz o id de UMA
// mensagem; o job busca o pacote inteiro e grava o que falta (idempotente por conta e id externo).

// ConversaCanal é uma conversa pós-venda da lista.
type ConversaCanal struct {
	ContaID        uuid.UUID  `json:"conta_id"`
	Canal          string     `json:"canal"`
	ContaApelido   string     `json:"conta_apelido"`
	ExtPackID      string     `json:"ext_pack_id" doc:"Pacote (carrinho) no canal"`
	Comprador      string     `json:"comprador"`
	UltimaTexto    string     `json:"ultima_texto"`
	UltimaEm       time.Time  `json:"ultima_em"`
	UltimoSentido  string     `json:"ultimo_sentido" enum:"recebida,enviada"`
	NaoLidas       int        `json:"nao_lidas" doc:"Mensagens do comprador ainda não lidas"`
	Total          int        `json:"total"`
	PedidoCanalID  *uuid.UUID `json:"pedido_canal_id" doc:"Pedido do canal já importado (abre em Pedidos dos canais)"`
	ExtPedidoID    string     `json:"ext_pedido_id,omitempty"`
	PedidoID       *uuid.UUID `json:"pedido_id" doc:"Venda do Nitrous vinculada ao pedido"`
	NumeroVenda    *int64     `json:"numero_venda"`
	MaxMensagem    int        `json:"max_mensagem" doc:"Máximo de caracteres que o canal aceita numa mensagem"`
	AvisoMensagens string     `json:"aviso_mensagens,omitempty" doc:"Regra do canal sobre mensagens pós-venda, para mostrar ao vendedor"`
}

type MensagemCanal struct {
	ID      uuid.UUID `json:"id"`
	ExtID   string    `json:"ext_id"`
	Sentido string    `json:"sentido" enum:"recebida,enviada"`
	Texto   string    `json:"texto"`
	Em      time.Time `json:"em"`
	Lida    bool      `json:"lida"`
}

// ConversaDetalhe é a conversa com as mensagens, da mais antiga para a mais nova.
type ConversaDetalhe struct {
	ConversaCanal
	Mensagens []MensagemCanal `json:"mensagens"`
}

type PaginaConversaCanal struct {
	Items   []ConversaCanal `json:"items"`
	Total   int             `json:"total"`
	Page    int             `json:"page"`
	PerPage int             `json:"per_page"`
}

type FiltroConversas struct {
	ContaID uuid.UUID
	Filtro  string // "", "aguardando" (a última é do comprador), "nao_lidas", "respondidas"
	Busca   string
	Page    int
	PerPage int
}

// pedidoDoPacote liga o pacote ao pedido do canal: o pacote tem o id dele, ou, sem pacote, é o próprio id do pedido.
const pedidoDoPacote = `LEFT JOIN LATERAL (SELECT p.id, p.ext_pedido_id, p.pedido_id, p.comprador_apelido FROM mkt_pedidos p
	WHERE p.conta_id = u.conta_id AND (p.ext_pack_id = u.ext_pack_id OR (p.ext_pack_id = '' AND p.ext_pedido_id = u.ext_pack_id)) ORDER BY p.criado_canal_em LIMIT 1) po ON true
	LEFT JOIN pedidos v ON v.id = po.pedido_id`

const selectConversa = `WITH u AS (
		SELECT DISTINCT ON (m.conta_id, m.ext_pack_id) m.conta_id, m.ext_pack_id, m.texto, m.em, m.sentido, m.comprador_ext_id, m.comprador
		FROM mkt_mensagens m JOIN mkt_contas c ON c.id = m.conta_id WHERE %s
		ORDER BY m.conta_id, m.ext_pack_id, m.em DESC, m.id
	), n AS (
		SELECT m.conta_id, m.ext_pack_id, count(*) AS total, count(*) FILTER (WHERE m.sentido = 'recebida' AND m.lida_em IS NULL) AS nao_lidas
		FROM mkt_mensagens m JOIN u ON u.conta_id = m.conta_id AND u.ext_pack_id = m.ext_pack_id GROUP BY m.conta_id, m.ext_pack_id
	)
	SELECT u.conta_id, c.canal, c.apelido, u.ext_pack_id, u.comprador_ext_id, u.comprador, COALESCE(po.comprador_apelido, ''), u.texto, u.em, u.sentido, n.nao_lidas, n.total,
		po.id, COALESCE(po.ext_pedido_id, ''), po.pedido_id, v.numero_venda
	FROM u JOIN n ON n.conta_id = u.conta_id AND n.ext_pack_id = u.ext_pack_id JOIN mkt_contas c ON c.id = u.conta_id %s`

func (s *Service) lerConversa(r linhaPergunta) (ConversaCanal, string, error) {
	var x ConversaCanal
	var compradorID, apelidoMsg, apelidoPedido string
	if err := r.Scan(&x.ContaID, &x.Canal, &x.ContaApelido, &x.ExtPackID, &compradorID, &apelidoMsg, &apelidoPedido, &x.UltimaTexto, &x.UltimaEm, &x.UltimoSentido, &x.NaoLidas, &x.Total,
		&x.PedidoCanalID, &x.ExtPedidoID, &x.PedidoID, &x.NumeroVenda); err != nil {
		return x, "", err
	}
	x.Comprador = nomeComprador(texto.Primeiro(apelidoPedido, apelidoMsg), compradorID)
	if cn, ok := s.reg.Obter(x.Canal); ok {
		if pc, ok := cn.(conector.ConectorPerguntas); ok {
			rg := pc.Regras()
			x.MaxMensagem, x.AvisoMensagens = rg.MaxMensagem, rg.MensagemNota
		}
	}
	return x, compradorID, nil
}

// ListarConversas: as conversas pós-venda, a mais recente primeiro.
func (s *Service) ListarConversas(ctx context.Context, f FiltroConversas) (PaginaConversaCanal, error) {
	if err := perms.Require(ctx, PermPerguntasVer); err != nil {
		return PaginaConversaCanal{}, err
	}
	jan := db.NovaJanela(f.Page, f.PerPage, 25, 200)
	f.Page, f.PerPage = jan.Page, jan.Per
	out := PaginaConversaCanal{Items: []ConversaCanal{}, Page: f.Page, PerPage: f.PerPage}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		lojas, restrito, err := perms.Restrito(ctx, tx)
		if err != nil {
			return err
		}
		c := db.NovasCondicoes("c.situacao <> 'desconectada'")
		if f.ContaID != uuid.Nil {
			c.Add("m.conta_id = ?", f.ContaID)
		}
		if restrito {
			c.Add("c.loja_id = ANY(?)", lojas)
		}
		if err := c.Buscar(ctx, tx, "mkt_mensagens m", busca.Colunas{Texto: []string{"m.texto", "m.comprador"}, Exato: []string{"m.ext_pack_id"}}, f.Busca); err != nil {
			return err
		}
		var depois string
		switch f.Filtro {
		case "":
		case "aguardando":
			depois = " WHERE u.sentido = 'recebida'"
		case "nao_lidas":
			depois = " WHERE n.nao_lidas > 0"
		case "respondidas":
			depois = " WHERE u.sentido = 'enviada'"
		default:
			return apperr.Invalid(map[string]string{"filtro": "Filtro inválido (aguardando, nao_lidas ou respondidas)."})
		}
		base := fmt.Sprintf(selectConversa, strings.Join(c.Onde, " AND "), pedidoDoPacote) + depois
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM (`+base+`) t`, c.Args...).Scan(&out.Total); err != nil {
			return err
		}
		limite, argsJ := jan.SQLParam(c.Proximo())
		c.Args = append(c.Args, argsJ...)
		rows, err := tx.Query(ctx, base+` ORDER BY u.em DESC, u.ext_pack_id`+limite, c.Args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			x, _, err := s.lerConversa(rows)
			if err != nil {
				return err
			}
			out.Items = append(out.Items, x)
		}
		return rows.Err()
	})
	return out, err
}

// ObterConversa devolve a conversa de um pacote com todas as mensagens.
func (s *Service) ObterConversa(ctx context.Context, conta uuid.UUID, pack string) (ConversaDetalhe, error) {
	if err := perms.Require(ctx, PermPerguntasVer); err != nil {
		return ConversaDetalhe{}, err
	}
	var d ConversaDetalhe
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		d, _, err = s.conversaPorPacote(ctx, tx, conta, pack)
		return err
	})
	return d, err
}

func (s *Service) conversaPorPacote(ctx context.Context, tx pgx.Tx, conta uuid.UUID, pack string) (ConversaDetalhe, string, error) {
	var d ConversaDetalhe
	var lojaID uuid.UUID
	if err := tx.QueryRow(ctx, `SELECT loja_id FROM mkt_contas WHERE id = $1 AND situacao <> 'desconectada'`, conta).Scan(&lojaID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return d, "", apperr.NotFound("Conversa")
		}
		return d, "", err
	}
	if err := perms.RequireLoja(ctx, tx, lojaID); err != nil {
		return d, "", apperr.NotFound("Conversa")
	}
	filtro := "m.conta_id = $1 AND m.ext_pack_id = $2"
	// x:ok sql: filtro é literal fixo na função e pedidoDoPacote é constante; conta e pack em $1/$2
	x, comprador, err := s.lerConversa(tx.QueryRow(ctx, fmt.Sprintf(selectConversa, filtro, pedidoDoPacote), conta, pack))
	if errors.Is(err, pgx.ErrNoRows) {
		return d, "", apperr.NotFound("Conversa")
	}
	if err != nil {
		return d, "", err
	}
	d.ConversaCanal, d.Mensagens = x, []MensagemCanal{}
	rows, err := tx.Query(ctx, `SELECT id, ext_id, sentido, texto, em, (sentido = 'enviada' OR lida_em IS NOT NULL) FROM mkt_mensagens WHERE conta_id = $1 AND ext_pack_id = $2 ORDER BY em, id`, conta, pack)
	if err != nil {
		return d, "", err
	}
	defer rows.Close()
	for rows.Next() {
		var m MensagemCanal
		if err := rows.Scan(&m.ID, &m.ExtID, &m.Sentido, &m.Texto, &m.Em, &m.Lida); err != nil {
			return d, "", err
		}
		d.Mensagens = append(d.Mensagens, m)
	}
	return d, comprador, rows.Err()
}

// MarcarConversaLida marca como lidas as mensagens do comprador do pacote (quem abriu a conversa as viu).
func (s *Service) MarcarConversaLida(ctx context.Context, conta uuid.UUID, pack string) error {
	if err := perms.Require(ctx, PermPerguntasVer); err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		if _, _, err := s.conversaPorPacote(ctx, tx, conta, pack); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE mkt_mensagens SET lida_em = now() WHERE conta_id = $1 AND ext_pack_id = $2 AND sentido = 'recebida' AND lida_em IS NULL`, conta, pack)
		return err
	})
}

// EnviarMensagem manda uma mensagem pós-venda ao comprador do pacote; depois busca a conversa no canal para guardar a mensagem com o
// id que o canal deu (assim ela não duplica quando o aviso dela chegar).
func (s *Service) EnviarMensagem(ctx context.Context, conta uuid.UUID, pack, texto string) (ConversaDetalhe, error) {
	if err := perms.Require(ctx, PermPerguntasResponder); err != nil {
		return ConversaDetalhe{}, err
	}
	p := authctx.Atual(ctx)
	var ref ContaRef
	var comprador string
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var situacao string
		err := tx.QueryRow(ctx, `SELECT id, loja_id, canal, situacao FROM mkt_contas WHERE id = $1`, conta).Scan(&ref.ID, &ref.LojaID, &ref.Canal, &situacao)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound("Conversa")
		}
		if err != nil {
			return err
		}
		if err := perms.RequireLoja(ctx, tx, ref.LojaID); err != nil {
			return apperr.NotFound("Conversa")
		}
		if err := erroDaConta(situacao, "enviar mensagens"); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT comprador_ext_id FROM mkt_mensagens WHERE conta_id = $1 AND ext_pack_id = $2 AND sentido = 'recebida' AND comprador_ext_id <> '' ORDER BY em DESC LIMIT 1`, conta, pack).Scan(&comprador); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return apperr.Conflict("Só é possível responder a uma conversa iniciada pelo comprador.")
			}
			return err
		}
		pc, err := s.conectorPerguntas(ref.Canal)
		if err != nil {
			return err
		}
		rg := pc.Regras()
		texto, err = validarTexto("texto", texto, rg.MaxMensagem, rg.SemContatos)
		if err != nil {
			return err
		}
		// Segura o pacote até gravar a mensagem enviada: dois envios iguais ao mesmo tempo viram um só, e há um teto de envios.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1::text || $2::text))`, conta.String(), pack); err != nil {
			return err
		}
		var repetida bool
		var recentes int
		if err := tx.QueryRow(ctx, `SELECT COALESCE(bool_or(texto = $3 AND em > now() - interval '30 seconds'), false), count(*) FILTER (WHERE em > now() - interval '10 minutes')
			FROM mkt_mensagens WHERE conta_id = $1 AND ext_pack_id = $2 AND sentido = 'enviada'`, conta, pack, texto).Scan(&repetida, &recentes); err != nil {
			return err
		}
		if repetida {
			return apperr.Conflict("Esta mensagem acabou de ser enviada. Aguarde um instante antes de repeti-la.")
		}
		if recentes >= maxEnviosPorPacote {
			return apperr.Conflict("Muitas mensagens enviadas a este comprador em pouco tempo. Aguarde alguns minutos.")
		}
		return s.enviarEGravar(ctx, p, ref, pack, comprador, texto)
	})
	if err != nil {
		return ConversaDetalhe{}, err
	}
	// a mensagem já foi ao comprador: registra à parte, sem o texto, e a falha do registro não vira falha de envio
	cctx := context.WithoutCancel(ctx)
	_ = s.db.TxRegistrando(cctx, "canais: registrar mensagem enviada", func(tx pgx.Tx) error {
		dados := map[string]any{"conta": conta}
		// de qual pedido é a conversa (o id do ERP, não o do canal nem o texto)
		var pedido uuid.UUID
		if err := tx.QueryRow(cctx, `SELECT id FROM mkt_pedidos WHERE conta_id = $1 AND (ext_pack_id = $2 OR ext_pedido_id = $2) ORDER BY id LIMIT 1`, conta, pack).Scan(&pedido); err == nil {
			dados["pedido_canal_id"] = pedido
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		return audit.Log(cctx, tx, "mkt_mensagem", uuid.Must(uuid.NewV7()), "enviada", dados)
	})
	return s.conversaDoPacote(cctx, conta, pack)
}

const maxEnviosPorPacote = 10

func (s *Service) enviarEGravar(ctx context.Context, p authctx.Principal, ref ContaRef, pack, comprador, texto string) error {
	if err := s.chamarCanal(ctx, p.TenantID, ref, func(c context.Context, cn conector.Conector, cr conector.Credencial) error {
		return cn.(conector.ConectorPerguntas).EnviarMensagem(c, cr, pack, comprador, texto)
	}); err != nil {
		return erroDoCanalPergunta(err)
	}
	cctx := context.WithoutCancel(ctx)
	var msgs []conector.Mensagem
	errBusca := s.chamarCanal(cctx, p.TenantID, ref, func(c context.Context, cn conector.Conector, cr conector.Credencial) error {
		var err error
		msgs, err = cn.(conector.ConectorPerguntas).ObterMensagens(c, cr, pack)
		return err
	})
	if errBusca == nil {
		if err := s.gravarMensagens(cctx, p.TenantID, ref, pack, msgs, p.UserID); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) conversaDoPacote(cctx context.Context, conta uuid.UUID, pack string) (ConversaDetalhe, error) {
	var d ConversaDetalhe
	err := s.db.Tx(cctx, func(tx pgx.Tx) error {
		var err error
		d, _, err = s.conversaPorPacote(cctx, tx, conta, pack)
		return err
	})
	return d, err
}

// jobMensagem busca a conversa da mensagem avisada e grava o que falta.
func (s *Service) jobMensagem(ctx context.Context, tenant uuid.UUID, j job) error {
	var pack string
	var msgs []conector.Mensagem
	err := s.chamarCanal(ctx, tenant, j.Conta, func(c context.Context, cn conector.Conector, cr conector.Credencial) error {
		pc, ok := cn.(conector.ConectorPerguntas)
		if !ok {
			return &conector.ErrRegra{Codigo: "nao_suportado", Msg: "O canal não oferece mensagens pós-venda."}
		}
		var err error
		pack, msgs, err = pc.MensagensDoAviso(c, cr, j.Alvo)
		return err
	})
	if err != nil {
		return err
	}
	return s.gravarMensagens(ctx, tenant, j.Conta, pack, msgs, uuid.Nil)
}

// gravarMensagens guarda as mensagens do pacote que ainda não estão aqui (conta + id externo). As enviadas nascem lidas; a que o
// vendedor mandou pelo Nitrous leva o nome dele.
func (s *Service) gravarMensagens(ctx context.Context, tenant uuid.UUID, conta ContaRef, pack string, msgs []conector.Mensagem, quem uuid.UUID) error {
	if pack == "" || len(msgs) == 0 {
		return nil
	}
	return s.db.Tx(sistema(ctx, tenant), func(tx pgx.Tx) error {
		for i, m := range msgs {
			if m.ExtID == "" {
				continue
			}
			if m.Em.IsZero() {
				m.Em = s.agora()
			}
			var por *uuid.UUID
			// a última mensagem enviada de quem acaba de mandar é a dele (o canal não diz quem digitou)
			if quem != uuid.Nil && m.Sentido == conector.MensagemEnviada && i == lastEnviada(msgs) {
				por = &quem
			}
			if _, err := tx.Exec(ctx, `INSERT INTO mkt_mensagens (id, tenant_id, conta_id, ext_id, ext_pack_id, comprador_ext_id, comprador, sentido, texto, em, lida_em, enviada_por)
				VALUES ($1, app_tenant(), $2, $3, $4, $5, $6, $7::text, $8, $9::timestamptz, CASE WHEN $7::text = 'enviada' THEN $9::timestamptz END, $10) ON CONFLICT (conta_id, ext_id) DO NOTHING`,
				uuid.Must(uuid.NewV7()), conta.ID, m.ExtID, pack, m.CompradorExtID, m.Comprador, m.Sentido, texto.Limitar(m.Texto, 4000), m.Em, por); err != nil {
				return err
			}
		}
		return nil
	})
}

func lastEnviada(msgs []conector.Mensagem) int {
	ult := -1
	for i, m := range msgs {
		if m.Sentido == conector.MensagemEnviada && (ult < 0 || !m.Em.Before(msgs[ult].Em)) {
			ult = i
		}
	}
	return ult
}
