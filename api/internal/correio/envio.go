package correio

// Responder, escrever, agendar e cancelar (CD-35, 73B). O envio sai pelo SMTP da plataforma (relay da Brevo), do endereço escolhido
// na lista. A mensagem é gravada (com a auditoria) antes de sair; o id vem da tela, então repetir o pedido não envia duas vezes.
// Falha depois de a entrega começar fica como «envio incerto» e nunca é repetida sozinha.

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/plataforma"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/arquivo"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/mail"
	"nitrous/api/internal/platform/storage"
	"nitrous/api/internal/platform/texto"
)

// Estados de envio e motivos de não ter saído.
const (
	EnvioAgendada  = "agendada"
	EnvioEnviando  = "enviando"
	EnvioEnviada   = "enviada"
	EnvioIncerta   = "incerta"
	EnvioRecusada  = "recusada"
	EnvioCancelada = "cancelada"

	erroBloqueio   = "bloqueio_provedor"
	erroNaoEnviado = "nao_enviado"
	erroIncerto    = "incerto"
)

const (
	maxAnexosEnvio      = 10
	maxBytesAnexosEnvio = 4 << 20
	maxTextoEnvio       = 20000
	maxCopias           = 10
	maxAssuntoEnvio     = 200
	prazoEnvio          = time.Minute
)

type CorreioAnexoEntrada struct {
	Nome  string `json:"nome" minLength:"1" maxLength:"200"`
	Dados []byte `json:"dados" doc:"Conteúdo em base64"`
}

type CorreioEnvioComum struct {
	ID          uuid.UUID             `json:"id" doc:"Gerado pela tela: repetir o pedido com o mesmo id não envia novamente"`
	Para        string                `json:"para" minLength:"3" maxLength:"320"`
	Cc          []string              `json:"cc,omitempty" maxItems:"10" nullable:"false"`
	Texto       string                `json:"texto" minLength:"1" maxLength:"20000"`
	Anexos      []CorreioAnexoEntrada `json:"anexos,omitempty" maxItems:"10" nullable:"false" doc:"Até 4 MB no total"`
	AgendarPara *time.Time            `json:"agendar_para,omitempty"`
}

type CorreioNovaMensagem struct {
	CorreioEnvioComum
	De      string `json:"de" doc:"Parte local de um endereço ativo"`
	Assunto string `json:"assunto" minLength:"1" maxLength:"200"`
}

type CorreioResposta struct {
	CorreioEnvioComum
	MensagemID    uuid.UUID `json:"mensagem_id" doc:"A mensagem respondida (nunca «a conversa»)"`
	De            string    `json:"de,omitempty" doc:"Só em «Outros endereços»: parte local do endereço que responde"`
	CienteDoRisco bool      `json:"ciente_remetente_nao_confirmado,omitempty" doc:"Obrigatório quando o destinatário não é o remetente confirmado"`
}

type CorreioEnviado struct {
	ID         uuid.UUID `json:"id"`
	ConversaID uuid.UUID `json:"conversa_id"`
	Estado     string    `json:"estado" enum:"agendada,enviando,enviada,incerta,recusada,cancelada"`
	ErroEnvio  string    `json:"erro_envio" enum:",bloqueio_provedor,nao_enviado,incerto"`
}

// saida é a mensagem pronta para gravar.
type saida struct {
	id, conversa         uuid.UUID
	local, nomeEndereco  string
	para, assunto, texto string
	cc, referencias      []string
	inReplyTo            string
	anexos               []anexoLido
	agendada             *time.Time
	acao                 string
}

func (s *Service) exigirEnvio(ctx context.Context) error {
	if _, err := s.dono(ctx); err != nil {
		return err
	}
	if !s.EnvioLigado() {
		return apperr.Conflict("O envio de e-mail está desativado neste servidor.")
	}
	return nil
}

func endereco(f apperr.Fields, campo, v string) string {
	e, ok := texto.EnderecoEmail(v)
	if !ok || apperr.TemQuebra(v) || mail.Invalido(e) {
		f.Add(campo, "Informe um e-mail válido.")
	}
	return texto.NormalizarEmail(e)
}

// conferirComum valida o que a resposta e a mensagem nova têm em comum.
func (s *Service) conferirComum(f apperr.Fields, in *CorreioEnvioComum) saida {
	out := saida{id: in.ID, texto: strings.TrimSpace(semDirecao(in.Texto))}
	if in.ID == uuid.Nil {
		f.Add("id", "Identificador obrigatório.")
	}
	out.para = endereco(f, "para", in.Para)
	if len(in.Cc) > maxCopias {
		f.Add("cc", "No máximo 10 endereços em cópia.")
	}
	for _, c := range in.Cc {
		if c = strings.TrimSpace(c); c != "" {
			out.cc = append(out.cc, endereco(f, "cc", c))
		}
	}
	if n := utf8.RuneCountInString(out.texto); n < 1 || n > maxTextoEnvio {
		f.Add("texto", "Informe a mensagem, com até 20.000 caracteres.")
	}
	var total int
	if len(in.Anexos) > maxAnexosEnvio {
		f.Add("anexos", "No máximo 10 anexos.")
	}
	for _, a := range in.Anexos {
		total += len(a.Dados)
		nome := texto.NomeArquivo(strings.ToValidUTF8(a.Nome, "_"), "anexo", texto.NomeArquivoMax)
		out.anexos = append(out.anexos, anexoLido{nome: nome, tipo: arquivo.TipoDe(a.Dados, nome), aviso: arquivo.Aviso(nome, a.Dados), dados: a.Dados})
		if len(a.Dados) == 0 {
			f.Add("anexos", "Há um anexo vazio.")
		}
	}
	if total > maxBytesAnexosEnvio {
		f.Add("anexos", "Os anexos somam mais de 4 MB.")
	}
	if p := in.AgendarPara; p != nil {
		if !p.After(s.relogio().Add(time.Minute)) || p.After(s.relogio().AddDate(1, 0, 0)) {
			f.Add("agendar_para", "Informe um horário futuro, no máximo daqui a um ano.")
		}
		out.agendada = p
	}
	return out
}

// remetente é o endereço ativo da lista que envia.
func remetente(ctx context.Context, tx pgx.Tx, local string) (nome string, achou bool, err error) {
	achou, err = db.Opcional(tx.QueryRow(ctx, `SELECT nome FROM plataforma_correio_enderecos WHERE local = $1 AND ativo`, local), &nome)
	return nome, achou, err
}

// Escrever envia (ou agenda) uma mensagem nova.
func (s *Service) Escrever(ctx context.Context, in CorreioNovaMensagem) (CorreioEnviado, error) {
	if err := s.exigirEnvio(ctx); err != nil {
		return CorreioEnviado{}, err
	}
	f := apperr.Fields{}
	m := s.conferirComum(f, &in.CorreioEnvioComum)
	m.local, m.assunto, m.acao = in.De, texto.UmaLinha(semDirecao(in.Assunto)), "correio.enviar"
	if m.assunto == "" || utf8.RuneCountInString(m.assunto) > maxAssuntoEnvio || apperr.TemQuebra(in.Assunto) {
		f.Add("assunto", "Informe o assunto em uma linha, com até 200 caracteres.")
	}
	if err := f.Err(); err != nil {
		return CorreioEnviado{}, err
	}
	return s.registrarEEnviar(ctx, &m, func(ctx context.Context, tx pgx.Tx) error {
		nome, achou, err := remetente(ctx, tx, m.local)
		if err != nil || !achou {
			if err == nil {
				err = apperr.Invalid(apperr.Fields{"de": "Selecione um endereço ativo da empresa."})
			}
			return err
		}
		m.nomeEndereco, m.conversa = nome, uuid.Must(uuid.NewV7())
		_, err = tx.Exec(ctx, `INSERT INTO plataforma_correio_conversas (id, caixa, participante, assunto, assunto_base, estado, estado_em, ultima_mensagem_em, criado_em)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$7,$7)`, m.conversa, m.local, m.para, m.assunto, assuntoBase(m.assunto), Aberta, s.relogio())
		return err
	})
}

// Responder envia (ou agenda) a resposta a uma mensagem escolhida. O destinatário vem sempre no pedido; quando não é o remetente
// confirmado pelo DMARC (ou o nosso destinatário, numa mensagem nossa), exige a confirmação expressa do dono.
func (s *Service) Responder(ctx context.Context, conversa uuid.UUID, in CorreioResposta) (CorreioEnviado, error) {
	if err := s.exigirEnvio(ctx); err != nil {
		return CorreioEnviado{}, err
	}
	f := apperr.Fields{}
	m := s.conferirComum(f, &in.CorreioEnvioComum)
	m.conversa, m.acao = conversa, "correio.responder"
	if err := f.Err(); err != nil {
		return CorreioEnviado{}, err
	}
	return s.registrarEEnviar(ctx, &m, func(ctx context.Context, tx pgx.Tx) error {
		var caixa, sentido, de, para, dmarc, assunto, messageID string
		var referencias []string
		err := tx.QueryRow(ctx, `SELECT c.caixa, m.sentido, m.de, m.para, m.dmarc, m.assunto, m.message_id, m.referencias FROM plataforma_correio_mensagens m
			JOIN plataforma_correio_conversas c ON c.id = m.conversa_id WHERE m.id = $1 AND c.id = $2 FOR UPDATE OF c`, in.MensagemID, conversa).
			Scan(&caixa, &sentido, &de, &para, &dmarc, &assunto, &messageID, &referencias)
		if err != nil {
			return naoAchou(err, "Mensagem não encontrada.")
		}
		if sugerido := respostaPara(sentido, de, para, dmarc); m.para != texto.NormalizarEmail(sugerido) && !in.CienteDoRisco {
			return apperr.Invalid(apperr.Fields{"para": "Este destinatário não foi confirmado como remetente. Confira o endereço e marque a confirmação antes de enviar."})
		}
		// responde o endereço da caixa; em «Outros endereços», ou com ele desativado, o que a pessoa escolheu
		m.local = caixa
		nome, achou, err := remetente(ctx, tx, m.local)
		if err == nil && !achou {
			m.local = in.De
			nome, achou, err = remetente(ctx, tx, m.local)
		}
		if err != nil || !achou {
			if err == nil {
				err = apperr.Invalid(apperr.Fields{"de": "Selecione um endereço ativo da empresa."})
			}
			return err
		}
		m.nomeEndereco = nome
		m.assunto = texto.Limitar("Re: "+strings.TrimSpace(semPrefixos(assunto, "re", "res")), 998)
		// só identificadores no formato esperado vão para o cabeçalho (o «sha256:» das mensagens sem Message-ID não vai)
		for _, r := range append(referencias, messageID) {
			if mail.IDDeMensagemValido(r) {
				m.referencias = append(m.referencias, r)
			}
		}
		if len(m.referencias) > 20 {
			m.referencias = m.referencias[len(m.referencias)-20:]
		}
		if mail.IDDeMensagemValido(messageID) {
			m.inReplyTo = messageID
		}
		return nil
	})
}

func (s *Service) estadoDe(ctx context.Context, tx pgx.Tx, id uuid.UUID) (CorreioEnviado, bool, error) {
	out := CorreioEnviado{ID: id}
	achou, err := db.Opcional(tx.QueryRow(ctx, `SELECT conversa_id, estado_envio, erro_envio FROM plataforma_correio_mensagens WHERE id = $1 AND sentido = $2`, id, SentidoSaida),
		&out.ConversaID, &out.Estado, &out.ErroEnvio)
	return out, achou, err
}

// mesmoConteudo recusa repetir o identificador com outra mensagem: sem isso, a alteração feita depois de uma falha de rede sumiria
// e a tela diria «enviado».
func (s *Service) mesmoConteudo(ctx context.Context, tx pgx.Tx, m *saida) error {
	var de, para, cc, assunto, corpo, estado, nomes string
	var agendada *time.Time
	var bytesAnexos int64
	if err := tx.QueryRow(ctx, `SELECT de, para, cc, assunto, texto, estado_envio, agendada_para,
		coalesce((SELECT string_agg(nome, '/' ORDER BY id) FROM plataforma_correio_anexos WHERE mensagem_id = m.id), ''),
		coalesce((SELECT sum(tamanho) FROM plataforma_correio_anexos WHERE mensagem_id = m.id), 0)
		FROM plataforma_correio_mensagens m WHERE id = $1`, m.id).Scan(&de, &para, &cc, &assunto, &corpo, &estado, &agendada, &nomes, &bytesAnexos); err != nil {
		return err
	}
	var pedidos []string
	var total int64
	for _, a := range m.anexos {
		pedidos, total = append(pedidos, a.nome), total+int64(len(a.dados))
	}
	// depois que a rotina tira da fila, agendada_para passa a ser a hora da saída: só vale comparar enquanto espera
	outraHora := estado == EnvioAgendada && (m.agendada == nil || !m.agendada.Truncate(time.Microsecond).Equal(agendada.Truncate(time.Microsecond)))
	// numa resposta, o assunto e o remetente vêm da conversa; na mensagem nova, do pedido
	outraNova := m.assunto != "" && (assunto != m.assunto || de != m.local+"@"+s.cfg.Dominio)
	if para != m.para || cc != strings.Join(m.cc, ", ") || corpo != m.texto || nomes != strings.Join(pedidos, "/") || bytesAnexos != total || outraHora || outraNova {
		return apperr.Conflict("Este e-mail já foi registrado com o conteúdo anterior. Confira em «Enviados» antes de escrever um novo.")
	}
	return nil
}

// registrarEEnviar grava a mensagem e a auditoria numa transação (preparar confere e completa m dentro dela) e, se não for
// agendada, envia em seguida. O mesmo id devolve o que já existe, sem enviar de novo.
func (s *Service) registrarEEnviar(ctx context.Context, m *saida, preparar func(context.Context, pgx.Tx) error) (CorreioEnviado, error) {
	d, err := s.dono(ctx)
	if err != nil {
		return CorreioEnviado{}, err
	}
	var ja *CorreioEnviado
	var gravados []string
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('correio:envio:' || $1::text))`, m.id.String()); err != nil {
			return err
		}
		e, achou, err := s.estadoDe(ctx, tx, m.id)
		if err != nil {
			return err
		}
		if achou {
			ja = &e
			return s.mesmoConteudo(ctx, tx, m)
		}
		var bytesAnexos int64
		for _, a := range m.anexos {
			bytesAnexos += int64(len(a.dados))
		}
		usado, err := ocupacao(ctx, tx)
		if err != nil {
			return err
		}
		if bytesAnexos > 0 && usado+bytesAnexos > s.cfg.TetoBytes {
			return apperr.Conflict("O armazenamento do e-mail está cheio. Envie sem anexos ou exclua conversas antigas.")
		}
		if err := preparar(ctx, tx); err != nil {
			return err
		}
		agora := s.relogio()
		estado := EnvioEnviando
		if m.agendada != nil {
			estado, m.acao = EnvioAgendada, "correio.agendar"
		}
		refs := m.referencias
		if refs == nil {
			refs = []string{}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO plataforma_correio_mensagens (id, conversa_id, sentido, message_id, in_reply_to, referencias, de, de_nome, para, cc,
			assunto, texto, tamanho, estado_envio, agendada_para, recebida_em) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16)`,
			m.id, m.conversa, SentidoSaida, m.id.String()+"@"+s.cfg.Dominio, m.inReplyTo, refs, m.local+"@"+s.cfg.Dominio, "Nitrous "+m.nomeEndereco, m.para,
			strings.Join(m.cc, ", "), m.assunto, m.texto, int64(len(m.texto))+bytesAnexos, estado, m.agendada, agora); err != nil {
			return err
		}
		for _, a := range m.anexos {
			anexo := uuid.Must(uuid.NewV7())
			chave := "correio/" + m.id.String() + "/" + anexo.String()
			if err := s.st.Put(ctx, chave, a.dados); err != nil {
				return err
			}
			gravados = append(gravados, chave)
			if _, err := tx.Exec(ctx, `INSERT INTO plataforma_correio_anexos (id, mensagem_id, nome, tipo, aviso, tamanho, chave, criado_em) VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
				anexo, m.id, a.nome, a.tipo, a.aviso, len(a.dados), chave, agora); err != nil {
				return err
			}
		}
		// escrever ou responder reabre a conversa e a tira das não lidas
		if _, err := tx.Exec(ctx, `UPDATE plataforma_correio_conversas SET estado = $2, estado_em = $3, ultima_mensagem_em = $3 WHERE id = $1`, m.conversa, Aberta, agora); err != nil {
			return err
		}
		return s.console.AuditarTx(ctx, tx, d, plataforma.Acao{Nome: m.acao, AlvoTipo: "correio_conversa", AlvoNome: m.conversa.String(),
			Dados: map[string]any{"anexos": len(m.anexos), "copias": len(m.cc)}})
	})
	if err != nil {
		for _, c := range gravados {
			storage.Remover(context.WithoutCancel(ctx), s.st, c, "correio: desfazer envio")
		}
		return CorreioEnviado{}, err
	}
	if ja != nil {
		return *ja, nil
	}
	if m.agendada != nil {
		return CorreioEnviado{ID: m.id, ConversaID: m.conversa, Estado: EnvioAgendada}, nil
	}
	return s.entregar(ctx, m.id)
}

// entregar manda ao relay uma mensagem já gravada como «enviando» e grava o resultado. O pedido pode acabar antes: o envio continua.
func (s *Service) entregar(ctx context.Context, id uuid.UUID) (CorreioEnviado, error) {
	ctx, cancelar := context.WithTimeout(context.WithoutCancel(ctx), prazoEnvio)
	defer cancelar()
	out := CorreioEnviado{ID: id}
	msg := mail.Msg{MessageID: id.String() + "@" + s.cfg.Dominio}
	var nome, de, cc string
	var chaves []struct {
		Nome, Tipo, Chave string
	}
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT conversa_id, de_nome, de, para, cc, assunto, texto, in_reply_to, referencias FROM plataforma_correio_mensagens WHERE id = $1`, id).
			Scan(&out.ConversaID, &nome, &de, &msg.Para, &cc, &msg.Assunto, &msg.Corpo, &msg.InReplyTo, &msg.Referencias); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT nome, tipo, chave FROM plataforma_correio_anexos WHERE mensagem_id = $1 ORDER BY id`, id)
		if err != nil {
			return err
		}
		chaves, err = pgx.CollectRows(rows, pgx.RowToStructByPos[struct{ Nome, Tipo, Chave string }])
		return err
	})
	if err != nil {
		return out, err
	}
	msg.De = mail.Remetente(nome, de)
	msg.ReplyTo = de
	if cc != "" {
		msg.Cc = strings.Split(cc, ", ")
	}
	for _, c := range chaves {
		var dados []byte
		if dados, err = s.st.Get(ctx, c.Chave); err != nil {
			break
		}
		msg.Anexos = append(msg.Anexos, mail.Anexo{Nome: c.Nome, Tipo: c.Tipo, Dados: dados})
	}
	if err == nil {
		err = s.mail.Enviar(ctx, msg)
	}
	switch {
	case err == nil:
		out.Estado = EnvioEnviada
	case errors.Is(err, mail.ErrEnvioIncerto) || errors.Is(err, context.DeadlineExceeded):
		out.Estado, out.ErroEnvio = EnvioIncerta, erroIncerto
	case errors.Is(err, mail.ErrEnderecoSuprimido):
		out.Estado, out.ErroEnvio = EnvioRecusada, erroBloqueio
	default:
		out.Estado, out.ErroEnvio = EnvioRecusada, erroNaoEnviado
	}
	if err != nil {
		// sem o erro no registro: a frase do servidor SMTP pode trazer o endereço
		slog.WarnContext(ctx, "correio: envio não concluído", "resultado", out.Estado, "motivo", out.ErroEnvio)
	}
	gravar, cancelarGravar := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
	defer cancelarGravar()
	return out, s.db.SysTx(gravar, func(tx pgx.Tx) error {
		_, err := tx.Exec(gravar, `UPDATE plataforma_correio_mensagens SET estado_envio = $2, erro_envio = $3, enviada_em = CASE WHEN $2 = 'enviada' THEN $4::timestamptz END WHERE id = $1`,
			id, out.Estado, out.ErroEnvio, s.relogio())
		return err
	})
}

// CancelarAgendada desiste de um envio que ainda não saiu.
func (s *Service) CancelarAgendada(ctx context.Context, id uuid.UUID) error {
	return s.acaoDono(ctx, func(tx pgx.Tx) (plataforma.Acao, error) {
		var conversa uuid.UUID
		achou, err := db.Opcional(tx.QueryRow(ctx, `UPDATE plataforma_correio_mensagens SET estado_envio = $2 WHERE id = $1 AND estado_envio = $3 RETURNING conversa_id`,
			id, EnvioCancelada, EnvioAgendada), &conversa)
		if err == nil && !achou {
			err = apperr.Conflict("Este envio não está mais agendado.")
		}
		return acaoConversa("correio.cancelar_agendamento", conversa, ""), err
	})
}
