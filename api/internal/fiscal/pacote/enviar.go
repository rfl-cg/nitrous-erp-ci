package pacote

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/eventos"
	pmail "nitrous/api/internal/platform/mail"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/rede"
	"nitrous/api/internal/platform/segredo"
	"nitrous/api/internal/platform/texto"
)

// emailDisponivel diz se há por onde enviar e-mail para a empresa da sessão: o servidor próprio dela (CF-08) ou o da plataforma.
func (s *Service) emailDisponivel(ctx context.Context) bool { return pmail.AtivoPara(ctx, s.mail) }

// assinar gera o token do link de download: empresa, pacote e validade, com HMAC. O token só vale junto com o pacote ter link ativo.
func (s *Service) assinar(tenant, id uuid.UUID, exp time.Time, versao int) string {
	payload := fmt.Sprintf("%s.%s.%d.%d", tenant, id, exp.Unix(), versao)
	return base64.RawURLEncoding.EncodeToString([]byte(payload)) + "." + s.mac(payload)
}

func macCom(chave []byte, payload string) string {
	return segredo.HMACHex(chave, []byte(payload))
}

func (s *Service) mac(payload string) string { return macCom(s.assin.Chave(), payload) }

// macConfere compara a assinatura do link com a do payload (na janela, também com a chave antiga: o link já enviado ao contador).
func (s *Service) macConfere(payload, assinatura string) bool {
	return s.assin.Confere(func(k []byte) []byte { return []byte(macCom(k, payload)) }, []byte(assinatura))
}

func (s *Service) conferirToken(token string) (tenant, id uuid.UUID, versao int, err error) {
	invalido := apperr.NotFound("Pacote")
	b64, assinatura, ok := strings.Cut(strings.TrimSpace(token), ".")
	if !ok {
		return uuid.Nil, uuid.Nil, 0, invalido
	}
	raw, e := base64.RawURLEncoding.DecodeString(b64)
	if e != nil || !s.macConfere(string(raw), assinatura) {
		return uuid.Nil, uuid.Nil, 0, invalido
	}
	partes := strings.Split(string(raw), ".")
	if len(partes) != 4 {
		return uuid.Nil, uuid.Nil, 0, invalido
	}
	var exp int64
	if tenant, e = uuid.Parse(partes[0]); e != nil {
		return uuid.Nil, uuid.Nil, 0, invalido
	}
	if id, e = uuid.Parse(partes[1]); e != nil {
		return uuid.Nil, uuid.Nil, 0, invalido
	}
	if _, e = fmt.Sscan(partes[2], &exp); e != nil || s.agora().Unix() > exp {
		return uuid.Nil, uuid.Nil, 0, invalido
	}
	if _, e = fmt.Sscan(partes[3], &versao); e != nil {
		return uuid.Nil, uuid.Nil, 0, invalido
	}
	return tenant, id, versao, nil
}

// BaixarPorLink serve o ZIP do link que vai no e-mail dos pacotes grandes. Vale 30 dias, e só o link mais recente de cada pacote:
// cada reenvio gera um link novo (versão) e revoga os anteriores. Cada download fica no registro de auditoria e no log.
func (s *Service) BaixarPorLink(ctx context.Context, token string) (ArquivoPacoteFiscal, error) {
	tenant, id, versao, err := s.conferirToken(token)
	if err != nil {
		return ArquivoPacoteFiscal{}, err
	}
	ctx = authctx.With(ctx, authctx.Principal{TenantID: tenant, Nome: "Contador (link)", Tipo: "cliente", Canal: "link"})
	var nome, chave string
	var bytes int64
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		var expira *time.Time
		var atual int
		err := tx.QueryRow(ctx, `SELECT nome_arquivo, arquivo, bytes, link_expira, link_versao FROM pacotes_contador WHERE id = $1 AND status = 'pronto'`, id).Scan(&nome, &chave, &bytes, &expira, &atual)
		if err != nil || chave == "" || expira == nil || s.agora().After(*expira) || atual != versao {
			return apperr.NotFound("Pacote")
		}
		return audit.Log(ctx, tx, "pacote_contador", id, "baixado_por_link", map[string]any{"ip": authctx.IP(ctx)})
	})
	if err != nil {
		slog.Warn("pacote do contador: link recusado", "pacote", id, "ip", authctx.IP(ctx))
		return ArquivoPacoteFiscal{}, err
	}
	r, err := s.abrir(ctx, chave)
	if err != nil {
		return ArquivoPacoteFiscal{}, apperr.NotFound("Pacote")
	}
	slog.Info("pacote do contador: download pelo link", "pacote", id, "ip", authctx.IP(ctx))
	return ArquivoPacoteFiscal{Nome: nome, Corpo: r, Tamanho: bytes}, nil
}

// EntradaEnvio é o pedido de envio (ou de reenvio) de um pacote pronto.
type EntradaEnvio struct {
	Para      string `json:"para" maxLength:"254" doc:"E-mail do contador"`
	CopiaPara string `json:"copia_para,omitempty" required:"false" maxLength:"254" doc:"Cópia para quem pediu"`
}

// Enviar manda por e-mail um pacote que já está pronto.
func (s *Service) Enviar(ctx context.Context, id uuid.UUID, in EntradaEnvio) (Pacote, error) {
	if err := perms.Require(ctx, Permissao); err != nil {
		return Pacote{}, err
	}
	para := strings.TrimSpace(in.Para)
	if !texto.EmailValido(para) {
		return Pacote{}, apperr.Invalid(map[string]string{"para": msgEmail})
	}
	copia := strings.TrimSpace(in.CopiaPara)
	if copia != "" {
		if !texto.EmailValido(copia) {
			return Pacote{}, apperr.Invalid(map[string]string{"copia_para": msgEmail})
		}
	}
	if !s.emailDisponivel(ctx) {
		return Pacote{}, apperr.InvalidMsg(msgSemEmail)
	}
	if err := s.enviar(ctx, id, para, copia); err != nil {
		var ae *apperr.Error
		if errors.As(err, &ae) {
			return Pacote{}, err
		}
		return Pacote{}, apperr.InvalidMsg("O e-mail não foi enviado: " + limitar(err.Error(), 200) + ".")
	}
	return s.Obter(ctx, id)
}

// Reenviar manda de novo, ao mesmo e-mail, um pacote que falhou ou que o contador não recebeu.
func (s *Service) Reenviar(ctx context.Context, id uuid.UUID) (Pacote, error) {
	p, err := s.Obter(ctx, id)
	if err != nil {
		return Pacote{}, err
	}
	if p.EmailPara == "" {
		return Pacote{}, apperr.Conflict("Este pacote não tem e-mail de destino. Use «Enviar por e-mail».")
	}
	return s.Enviar(ctx, id, EntradaEnvio{Para: p.EmailPara})
}

// enviar monta e manda a mensagem, e registra o resultado no histórico. Devolve o erro do envio; o pacote já fica marcado.
func (s *Service) enviar(ctx context.Context, id uuid.UUID, para, copia string) error {
	var (
		mes                   time.Time
		nome, chave, empresa  string
		bytes                 int64
		qtdXML, qtdEv         int
		status, como, lojasTx string
		nomes                 map[uuid.UUID]string
		lojaIDs               []uuid.UUID
		todas                 bool
		versao                int // versão atual do link; o reenvio grande usa a seguinte
	)
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		c := db.NovasCondicoes().ComArgs(id)
		filtro, err := acesso(ctx, tx, c)
		if err != nil {
			return err
		}
		err = tx.QueryRow(ctx, `SELECT mes, nome_arquivo, arquivo, bytes, qtd_xml, qtd_eventos, status, como, lojas, todas_lojas, link_versao, (SELECT nome FROM tenants WHERE id = app_tenant())
			FROM pacotes_contador WHERE id = $1`+filtro, c.Args...).Scan(&mes, &nome, &chave, &bytes, &qtdXML, &qtdEv, &status, &como, &lojaIDs, &todas, &versao, &empresa)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound("Pacote")
		}
		if err != nil {
			return err
		}
		nomes, err = nomesDasLojas(ctx, tx)
		return err
	})
	if err != nil {
		return err
	}
	if status != StatusPronto {
		return apperr.Conflict("O pacote ainda não está pronto.")
	}
	if chave == "" {
		return apperr.Conflict("O arquivo deste pacote não está mais guardado. Gere o pacote de novo.")
	}
	mes = br.InicioMesEm(mes, brt)
	switch {
	case todas:
		lojasTx = "de todas as lojas"
	case len(lojaIDs) == 1:
		lojasTx = "da loja " + nomes[lojaIDs[0]]
	default:
		lojasTx = fmt.Sprintf("de %d lojas", len(lojaIDs))
	}

	envio, err := pmail.Preparar(ctx, s.mail)
	var falha error
	var expira *time.Time
	var versaoLink int // versão do link que o e-mail levou; só vale (e só revoga os anteriores) se o envio deu certo
	switch {
	case err != nil:
		falha = err
	case envio == nil || !envio.Ativo():
		falha = errors.New("o envio de e-mails não está configurado")
	default:
		falha = s.mandar(ctx, envio, id, para, copia, mes, empresa, nome, chave, lojasTx, bytes, qtdXML, qtdEv, &expira, &versaoLink)
	}

	st, msg := "enviado", ""
	if falha != nil {
		st, msg = "falhou", limitar(falha.Error(), 300)
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE pacotes_contador SET email_para = $2, envio_status = $3, envio_erro = $4, enviado_em = CASE WHEN $3 = 'enviado' THEN now() ELSE enviado_em END,
				como = CASE WHEN como = 'automatico' THEN como ELSE 'email' END, link_expira = coalesce($5, link_expira), link_versao = CASE WHEN $5::timestamptz IS NULL THEN link_versao ELSE greatest(link_versao, $6) END, updated_at = now() WHERE id = $1`, id, para, st, msg, expira, versaoLink); err != nil {
			return err
		}
		if st == "enviado" && como != ComoAutomatico {
			// O e-mail do contador fica guardado para os próximos envios.
			if _, err := tx.Exec(ctx, `INSERT INTO pacote_contador_config (tenant_id, email) VALUES (app_tenant(), $1) ON CONFLICT (tenant_id) DO UPDATE SET email = EXCLUDED.email WHERE pacote_contador_config.email = ''`, para); err != nil {
				return err
			}
		}
		return audit.Log(ctx, tx, "pacote_contador", id, "enviado_por_email", map[string]any{"para": para, "status": st})
	})
	if err != nil {
		return err
	}
	if falha != nil {
		s.avisar(ctx, id, eventos.PacoteContadorFalhou, mesPorExtenso(mes)+" · e-mail", "O pacote ficou pronto, mas o e-mail não foi enviado: "+msg)
		return falha
	}
	return nil
}

// mandar monta a mensagem (anexo ou link) e envia ao contador e, se pedido, a cópia.
func (s *Service) mandar(ctx context.Context, envio pmail.Sender, id uuid.UUID, para, copia string, mes time.Time, empresa, nome, chave, lojasTx string, bytes int64, qtdXML, qtdEv int, expira **time.Time, versaoLink *int) error {
	assunto := fmt.Sprintf("Pacote do contador · %s · %s", nomeMes(mes), empresa)
	corpo := fmt.Sprintf("Olá,\n\nSegue o pacote com os XML das notas fiscais de %s %s, de %s.\n\n• %d XML de notas e %d XML de eventos (cancelamentos, cartas de correção e inutilizações)\n• Resumo do mês, quando incluído, em PDF e CSV (dentro do ZIP)\n\n",
		nomeMes(mes), lojasTx, empresa, qtdXML, qtdEv)
	msg := pmail.Msg{Para: para, Assunto: assunto}
	envioOK := false
	if bytes <= LimiteAnexo {
		r, err := s.abrir(ctx, chave)
		if err != nil {
			return errors.New("o arquivo do pacote não está mais guardado")
		}
		dados, err := rede.LerCorpo(r, LimiteAnexo)
		r.Close()
		if errors.Is(err, rede.ErrCorpoGrande) {
			// O registro dizia que cabia, mas o arquivo guardado cresceu (trocado no armazenamento ou tamanho gravado errado).
			return fmt.Errorf("o arquivo ZIP guardado passou de %.0f MB e não cabe no anexo; gere o pacote de novo para enviar por link", float64(LimiteAnexo)/(1<<20))
		}
		if err != nil {
			return err
		}
		msg.Corpo = corpo + "O arquivo ZIP segue em anexo (" + nome + ")."
		msg.Anexos = []pmail.Anexo{{Nome: nome, Tipo: "application/zip", Dados: dados}}
	} else {
		validade := s.agora().Add(ValidadeLink)
		// Cada tentativa reserva uma versão só dela (atômico no banco): dois reenvios ao mesmo tempo nunca emitem o mesmo link.
		var reservada int
		err := s.db.Tx(ctx, func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, `UPDATE pacotes_contador SET link_versao_reservada = link_versao_reservada + 1 WHERE id = $1 RETURNING link_versao_reservada`, id).Scan(&reservada)
		})
		if err != nil {
			return err
		}
		link := fmt.Sprintf("%s/v1/publico/pacote-contador/%s", s.publicURL, s.assinar(authctx.Atual(ctx).TenantID, id, validade, reservada))
		msg.Corpo = fmt.Sprintf("%sO arquivo tem %.1f MB e é grande demais para seguir em anexo. Baixe pelo link, que vale até %s:\n%s", corpo, float64(bytes)/(1<<20), br.DataBREm(validade), link)
		defer func() {
			if envioOK {
				*expira, *versaoLink = &validade, reservada
			}
		}()
	}
	if err := envio.Enviar(ctx, msg); err != nil {
		return err
	}
	envioOK = true
	if copia != "" && !strings.EqualFold(copia, para) {
		c := msg
		c.Para, c.Assunto = copia, "Cópia: "+assunto
		_ = envio.Enviar(ctx, c) // a cópia é cortesia: o envio ao contador é o que conta
	}
	return nil
}
