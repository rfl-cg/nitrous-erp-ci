package correio

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/texto"
	"nitrous/api/internal/platform/token"
)

// Resultados de uma entrega. Os três são aceites: a cópia no Gmail já saiu, e nada volta ao remetente.
const (
	Guardada  = "guardada"
	Repetida  = "repetida"
	Bloqueada = "bloqueada"
)

// Entrega é o que o Worker manda: o envelope e o conteúdo bruto ou, quando a mensagem é grande demais, o resumo dela em JSON.
type Entrega struct {
	Para, De string // envelope (RCPT TO e MAIL FROM)
	Resumo   bool
	Corpo    []byte
}

// maxIndexado é o teto em BYTES do que entra num índice (uma entrada de índice cabe cerca de 2700 bytes, e os limites das colunas
// são em caracteres).
const maxIndexado = 500

// idCurto troca um identificador grande demais pelo resumo dele: a junção continua funcionando.
func idCurto(id string) string {
	if len(id) > maxIndexado {
		return "sha256:" + token.HashHexDe([]byte(id))
	}
	return id
}

// impressao é o que identifica uma mensagem sem Message-ID: os cabeçalhos do autor e o corpo, sem os de trajeto, que mudam a
// cada tentativa de entrega.
func impressao(bruto []byte) []byte {
	bloco, _ := blocoDeCabecalhos(bruto)
	var out []byte
	vale := false
	for _, l := range bytes.Split(bloco, []byte("\n")) {
		if len(l) == 0 || (l[0] != ' ' && l[0] != '\t') {
			nome, _, _ := bytes.Cut(l, []byte(":"))
			switch strings.ToLower(string(nome)) {
			case "from", "to", "cc", "subject", "date", "content-type":
				vale = true
			default:
				vale = false
			}
		}
		if vale {
			out = append(append(out, bytes.TrimRight(l, "\r")...), '\n')
		}
	}
	return append(out, bruto[len(bloco):]...)
}

type resumoJSON struct {
	De         string `json:"de"` // cabeçalho From
	Assunto    string `json:"assunto"`
	MessageID  string `json:"message_id"`
	InReplyTo  string `json:"in_reply_to"`
	References string `json:"references"`
	Tamanho    int64  `json:"tamanho"`
}

// trava serializa a recepção e a retenção: junta a conversa, confere o repetido e o teto sem corrida, mesmo com réplicas.
const trava = `SELECT pg_advisory_xact_lock(hashtext('correio:entrada'))`

func enderecoEnvelope(v string) string {
	v = strings.Trim(strings.TrimSpace(v), "<>")
	return texto.LimitarBytes(texto.NormalizarEmail(texto.UmaLinha(semDirecao(strings.ToValidUTF8(v, "")))), maxIndexado) // os dois entram na chave única
}

func doResumo(corpo []byte) (lida, int64, error) {
	var r resumoJSON
	if err := json.Unmarshal(corpo, &r); err != nil {
		return lida{}, 0, apperr.InvalidMsg("Corpo JSON inválido.")
	}
	l := lida{leitura: LeituraGrandeDemais, assunto: texto.Limitar(cabecalhoLimpo(r.Assunto), 998),
		messageID: idDe(r.MessageID), inReplyTo: idDe(r.InReplyTo), referencias: idsDe(r.References)}
	if de, nome := enderecos(r.De); len(de) > 0 {
		l.de, l.deNome = de[0], nome
	}
	return l, max(r.Tamanho, 0), nil
}

// assuntoBase é o assunto sem os prefixos de resposta e encaminhamento, para juntar a conversa.
func assuntoBase(a string) string {
	return texto.LimitarBytes(semPrefixos(strings.ToLower(strings.TrimSpace(a)), "re", "res", "fw", "fwd", "enc"), maxIndexado)
}

// semPrefixos tira do começo os «Re:», «Enc:» e afins pedidos, mantendo o resto como foi escrito.
func semPrefixos(a string, prefixos ...string) string {
	for {
		p, resto, ok := strings.Cut(a, ":")
		if !ok || !slices.Contains(prefixos, strings.ToLower(strings.TrimSpace(p))) {
			return a
		}
		a = strings.TrimSpace(resto)
	}
}

// Receber guarda uma entrega. A repetição (mesmo Message-ID, remetente e destinatário) não cria nada.
func (s *Service) Receber(ctx context.Context, e Entrega) (CorreioRecebido, error) {
	para, de := enderecoEnvelope(e.Para), enderecoEnvelope(e.De)
	if para == "" {
		return CorreioRecebido{}, apperr.InvalidMsg("Informe o destinatário.")
	}
	var l lida
	tamanho := int64(len(e.Corpo))
	if e.Resumo {
		var err error
		if l, tamanho, err = doResumo(e.Corpo); err != nil {
			return CorreioRecebido{}, err
		}
	} else {
		l = ler(e.Corpo)
	}
	if l.de == "" {
		l.de = de
	}
	if l.messageID == "" { // sem Message-ID, o mesmo conteúdo reenviado vale uma vez só
		conteudo := e.Corpo
		if !e.Resumo {
			conteudo = impressao(e.Corpo)
		}
		l.messageID = "sha256:" + token.HashHexDe(conteudo)
	}
	r := CorreioRecebido{Resultado: Guardada}
	var gravados []string
	id := uuid.Must(uuid.NewV7())
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, trava); err != nil {
			return err
		}
		var leitura string
		existe, err := db.Opcional(tx.QueryRow(ctx, `SELECT leitura FROM plataforma_correio_mensagens WHERE message_id = $1 AND envelope_para = $2 AND envelope_de = $3`,
			l.messageID, para, de), &leitura)
		if err != nil {
			return err
		}
		if existe {
			r.Resultado, r.ConteudoGuardado = Repetida, temConteudo(leitura)
			return nil
		}
		bloqueado, err := s.bloqueado(ctx, tx, de, l.de)
		if err != nil || bloqueado {
			r.Resultado = Bloqueada
			return err
		}
		if err := s.gravar(ctx, tx, id, para, de, tamanho, e, &l, &gravados); err != nil {
			return err
		}
		r.ConteudoGuardado = temConteudo(l.leitura)
		return nil
	})
	if err != nil {
		// a transação desfez: o arquivo não tem dono. Sem o cancelamento do pedido, que pode ter sido a própria causa.
		s.RemoverArquivos(context.WithoutCancel(ctx), gravados)
		return CorreioRecebido{}, err
	}
	// só números e o resultado: endereços, assunto e corpo nunca vão ao registro
	slog.InfoContext(ctx, "correio: mensagem recebida", "oque", r.Resultado, "bytes", tamanho)
	if r.Resultado == Guardada && l.leitura == LeituraSemEspaco {
		slog.WarnContext(ctx, "correio: armazenamento cheio, só os cabeçalhos foram guardados", "teto", s.cfg.TetoBytes)
	}
	return r, nil
}

// temConteudo diz se a mensagem em si ficou guardada (e não só os cabeçalhos ou o resumo).
func temConteudo(leitura string) bool {
	return leitura != LeituraGrandeDemais && leitura != LeituraSemEspaco
}

// bloqueado confere o remetente do envelope e o do cabeçalho contra a lista (endereço ou «@domínio») e conta a recusa.
func (s *Service) bloqueado(ctx context.Context, tx pgx.Tx, remetentes ...string) (bool, error) {
	var chaves []string
	for _, r := range remetentes {
		if i := strings.LastIndexByte(r, '@'); i >= 0 {
			chaves = append(chaves, r, r[i:])
		}
	}
	if len(chaves) == 0 {
		return false, nil
	}
	t, err := tx.Exec(ctx, `UPDATE plataforma_correio_bloqueios SET recusadas = recusadas + 1, ultima_recusa_em = $2 WHERE remetente = ANY($1)`, chaves, s.relogio())
	return err == nil && t.RowsAffected() > 0, err
}

// caixaDe é a parte local do destinatário, quando é um endereço ativo do nosso domínio (o «+algo» não conta); senão «outros».
func (s *Service) caixaDe(ctx context.Context, tx pgx.Tx, para string) (string, error) {
	local, dominio, _ := strings.Cut(para, "@")
	local, _, _ = strings.Cut(local, "+")
	if !strings.EqualFold(dominio, s.cfg.Dominio) {
		return CaixaOutros, nil
	}
	achou, err := db.Opcional(tx.QueryRow(ctx, `SELECT local FROM plataforma_correio_enderecos WHERE local = $1 AND ativo`, local), &local)
	if err != nil || !achou {
		return CaixaOutros, err
	}
	return local, nil
}

// conversaDe acha a conversa da mensagem (pelas referências; senão, mesmo participante, caixa e assunto em 30 dias) ou cria uma.
// Mensagem nova reabre a conversa como não lida.
func (s *Service) conversaDe(ctx context.Context, tx pgx.Tx, caixa string, l *lida, agora time.Time) (uuid.UUID, error) {
	var id uuid.UUID
	refs := append([]string{}, l.referencias...)
	if l.inReplyTo != "" {
		refs = append(refs, l.inReplyTo)
	}
	base := assuntoBase(l.assunto)
	achou, err := db.Opcional(tx.QueryRow(ctx, `SELECT c.id FROM plataforma_correio_mensagens m JOIN plataforma_correio_conversas c ON c.id = m.conversa_id
		WHERE m.message_id = ANY($1) AND c.caixa = $2 ORDER BY m.recebida_em DESC LIMIT 1`, refs, caixa), &id)
	if err == nil && !achou {
		achou, err = db.Opcional(tx.QueryRow(ctx, `SELECT id FROM plataforma_correio_conversas WHERE caixa = $1 AND participante = $2 AND assunto_base = $3
			AND ultima_mensagem_em >= $4 ORDER BY ultima_mensagem_em DESC LIMIT 1`, caixa, l.de, base, agora.AddDate(0, 0, -30)), &id)
	}
	if err != nil {
		return id, err
	}
	if achou {
		_, err = tx.Exec(ctx, `UPDATE plataforma_correio_conversas SET estado = $2, estado_em = $3, ultima_mensagem_em = $3,
			participante_nome = CASE WHEN participante = $4 AND $5 <> '' THEN $5 ELSE participante_nome END WHERE id = $1`, id, Nova, agora, l.de, l.deNome)
		return id, err
	}
	id = uuid.Must(uuid.NewV7())
	_, err = tx.Exec(ctx, `INSERT INTO plataforma_correio_conversas (id, caixa, participante, participante_nome, assunto, assunto_base, estado, estado_em, ultima_mensagem_em, criado_em)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$8,$8)`, id, caixa, l.de, l.deNome, l.assunto, base, Nova, agora)
	return id, err
}

// gravar cria a conversa (ou acha), os arquivos e as linhas da mensagem, dentro da transação de Receber.
func (s *Service) gravar(ctx context.Context, tx pgx.Tx, id uuid.UUID, para, de string, tamanho int64, e Entrega, l *lida, gravados *[]string) error {
	agora := s.relogio()
	caixa, err := s.caixaDe(ctx, tx, para)
	if err != nil {
		return err
	}
	var brutoBytes int64
	if !e.Resumo {
		brutoBytes = int64(len(e.Corpo))
		precisa := brutoBytes + int64(len(l.texto))
		for _, a := range l.anexos {
			precisa += int64(len(a.dados))
		}
		usado, err := ocupacao(ctx, tx)
		if err != nil {
			return err
		}
		if usado+precisa > s.cfg.TetoBytes {
			l.leitura, l.texto, l.anexos, brutoBytes = LeituraSemEspaco, "", nil, 0
		}
	}
	conversa, err := s.conversaDe(ctx, tx, caixa, l, agora)
	if err != nil {
		return err
	}
	guardar := func(chave string, dados []byte) error {
		if err := s.st.Put(ctx, chave, dados); err != nil {
			return err
		}
		*gravados = append(*gravados, chave)
		return nil
	}
	var chaveBruto *string
	if brutoBytes > 0 {
		c := "correio/" + id.String() + "/bruto"
		if err := guardar(c, e.Corpo); err != nil {
			return err
		}
		chaveBruto = &c
	}
	refs := l.referencias
	if refs == nil {
		refs = []string{}
	}
	if _, err := tx.Exec(ctx, `INSERT INTO plataforma_correio_mensagens (id, conversa_id, sentido, message_id, envelope_para, envelope_de, in_reply_to, referencias,
		de, de_nome, para, cc, reply_to, assunto, texto, leitura, dmarc, spf, dkim, tamanho, chave_bruto, bruto_bytes, recebida_em)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23)`,
		id, conversa, SentidoEntrada, l.messageID, para, de, l.inReplyTo, refs, l.de, l.deNome, l.para, l.cc, l.replyTo, l.assunto, l.texto, l.leitura,
		l.dmarc, l.spf, l.dkim, tamanho, chaveBruto, brutoBytes, agora); err != nil {
		return err
	}
	for _, a := range l.anexos {
		anexo := uuid.Must(uuid.NewV7())
		chave := "correio/" + id.String() + "/" + anexo.String()
		if err := guardar(chave, a.dados); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO plataforma_correio_anexos (id, mensagem_id, nome, tipo, aviso, tamanho, chave, criado_em) VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
			anexo, id, a.nome, a.tipo, a.aviso, len(a.dados), chave, agora); err != nil {
			return err
		}
	}
	return nil
}
