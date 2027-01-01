package webhooks

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/notificacoes"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/eventos"
	"nitrous/api/internal/platform/jobs"
	"nitrous/api/internal/platform/mail"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/rede"
	psegredo "nitrous/api/internal/platform/segredo"
	"nitrous/api/internal/platform/texto"
)

// Cabeçalhos que o receptor lê. A assinatura é «t=<unix>,v1=<hex>»: HMAC-SHA256 do segredo sobre «t.corpo». Durante as 24 horas
// depois de girar o segredo, vão dois «v1» (o do novo e o do antigo); o receptor aceita se qualquer um confere.
const (
	CabecalhoAssinatura = "Nitrous-Signature"
	CabecalhoEventoID   = "Nitrous-Event-Id"
	CabecalhoEventoTipo = "Nitrous-Event-Type"
	CabecalhoTentativa  = "Nitrous-Delivery-Attempt"
	// Tolerancia é quanto o receptor deve aceitar de diferença entre «t» e o relógio dele (proteção contra reenvio de captura).
	Tolerancia = 5 * time.Minute
)

// Assinar devolve o valor do cabeçalho Nitrous-Signature para o corpo, com um «v1» por segredo.
func Assinar(t time.Time, corpo []byte, segredos ...string) string {
	ts := strconv.FormatInt(t.Unix(), 10)
	partes := []string{"t=" + ts}
	for _, s := range segredos {
		partes = append(partes, "v1="+assinaturaHex(ts, corpo, s))
	}
	return strings.Join(partes, ",")
}

// assinaturaHex é o valor de um «v1»: HMAC-SHA256 do segredo sobre «ts.corpo», em hexadecimal. Assinar e Conferir usam a mesma conta.
func assinaturaHex(ts string, corpo []byte, segredo string) string {
	return psegredo.HMACHex([]byte(segredo), []byte(ts+"."), corpo)
}

// Conferir é o que o receptor faz: valida a assinatura e a idade de «t». Está aqui para documentação e testes.
func Conferir(cabecalho string, corpo []byte, segredo string, agora time.Time) error {
	var ts int64
	var vs []string
	for _, p := range strings.Split(cabecalho, ",") {
		k, v, _ := strings.Cut(strings.TrimSpace(p), "=")
		switch k {
		case "t":
			ts, _ = strconv.ParseInt(v, 10, 64)
		case "v1":
			vs = append(vs, v)
		}
	}
	if ts == 0 || len(vs) == 0 {
		return errors.New("assinatura ausente ou malformada")
	}
	if d := agora.Sub(time.Unix(ts, 0)); d > Tolerancia || d < -Tolerancia {
		return errors.New("assinatura fora do prazo de 5 minutos")
	}
	hexEsperado := assinaturaHex(strconv.FormatInt(ts, 10), corpo, segredo)
	for _, v := range vs {
		if hmac.Equal([]byte(v), []byte(hexEsperado)) {
			return nil
		}
	}
	return errors.New("assinatura não confere")
}

// chavesDeCusto são os campos que nunca saem num webhook: custo, margem e lucro só aparecem a quem tem relatorios.custos.ver
// (S-08), e um webhook é um canal da empresa, sem essa distinção. Os eventos de hoje não levam custo na carga (só ids e valores
// de venda); este filtro garante que um campo de custo acrescentado depois também não vaze.
func chaveDeCusto(k string) bool {
	k = strings.ToLower(k)
	for _, p := range []string{"custo", "cost", "margem", "lucro"} {
		if strings.Contains(k, p) {
			return true
		}
	}
	return false
}

func semCusto(v any) any {
	switch x := v.(type) {
	case map[string]any:
		for k, f := range x {
			if chaveDeCusto(k) {
				delete(x, k)
			} else {
				x[k] = semCusto(f)
			}
		}
		return x
	case []any:
		for i, f := range x {
			x[i] = semCusto(f)
		}
		return x
	}
	return v
}

// corpoDoEvento é o envelope de docs/modulos/eventos-webhooks.md §3, sem os campos de custo.
func corpoDoEvento(e eventos.EventoSistema) ([]byte, error) {
	var carga any
	if len(e.Carga) > 0 {
		if err := json.Unmarshal(e.Carga, &carga); err != nil {
			carga = map[string]any{}
		}
	}
	e.Carga, _ = json.Marshal(semCusto(carga))
	return json.Marshal(e)
}

// ---------- o consumidor ----------

// Consumidor é o canal «webhooks» do despachante. Um evento pode ir a vários webhooks: cada um tem a própria entrega
// (webhook_entregas, única por evento e webhook), então reprocessar o evento não repete o envio a quem já recebeu.
type Consumidor struct{ s *Service }

func (s *Service) Consumidor() *Consumidor { return &Consumidor{s} }

func (*Consumidor) Nome() string { return Nome }

func principalSistema(tenant uuid.UUID) authctx.Principal {
	return authctx.Principal{TenantID: tenant, Nome: "Webhooks", Tipo: "sistema", Canal: "sistema"}
}

type alvo struct {
	corpo     []byte
	id        uuid.UUID
	nome      string
	url       string
	segredo   string
	anterior  string
	entrega   uuid.UUID
	tentativa int // tentativas já feitas desta entrega
}

type resultado struct {
	status   *int
	latencia int
	trecho   string
	erro     string
	ok       bool
}

func (c *Consumidor) Tratar(ctx context.Context, e eventos.EventoSistema) error {
	if interno(e.Tipo) {
		return nil
	}
	ctx = authctx.With(ctx, principalSistema(e.TenantID))
	corpo, err := corpoDoEvento(e)
	if err != nil {
		return nil // carga que não dá para montar: não adianta tentar de novo
	}
	alvos, err := c.s.alvosDoEvento(ctx, e, corpo)
	if err != nil {
		return err
	}
	if len(alvos) == 0 {
		return nil
	}
	res := make([]resultado, len(alvos))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 8)
	for i, a := range alvos {
		wg.Add(1)
		sem <- struct{}{}
		jobs.Go(ctx, "webhooks: envio", func() {
			defer wg.Done()
			defer func() { <-sem }()
			res[i] = c.s.enviar(ctx, a, e.ID.String(), e.Tipo, a.corpo, a.tentativa+1)
		})
	}
	wg.Wait()
	// Grava os resultados com prazo próprio, como o despachante: se o Limite do Tratar venceu durante os envios
	// (muitos destinos lentos), o ctx já está cancelado e a gravação falharia, repetindo envios que deram certo.
	gravar, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
	defer cancel()
	var falhas []string
	for i, a := range alvos {
		ultima := e.UltimaTentativa
		if err := c.s.registrar(gravar, a, e, res[i], ultima); err != nil {
			return err // não gravou o resultado: nova tentativa (o destino pode receber o evento de novo; ele deduplica pelo Event-Id)
		}
		if !res[i].ok {
			falhas = append(falhas, fmt.Sprintf("%s: %s", a.nome, res[i].erro))
		}
	}
	if len(falhas) > 0 {
		return errors.New(texto.LimitarBytes(strings.Join(falhas, "; "), 400))
	}
	return nil
}

// alvosDoEvento escolhe os webhooks que querem o evento e garante a linha de entrega de cada um (única por evento e webhook).
// Só volta quem ainda precisa de uma tentativa: quem já recebeu, desistiu ou foi cancelado fica de fora.
func (s *Service) alvosDoEvento(ctx context.Context, e eventos.EventoSistema, corpo []byte) ([]alvo, error) {
	var out []alvo
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		// Os destinatários se fixam na primeira distribuição: ao repetir ou reenviar um evento, um webhook cadastrado ou religado
		// depois não passa a receber o que é antigo.
		var distribuido bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM webhook_entregas WHERE evento_id = $1)`, e.ID).Scan(&distribuido); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT w.id, w.nome, w.url, w.segredo_cifrado, w.criado_por_id, CASE WHEN w.segredo_anterior_ate > now() THEN w.segredo_anterior_cifrado END
			FROM webhooks w
			WHERE w.ativo AND `+assinaSQL("$1", "$2", "$3::text")+`
			ORDER BY w.id`, e.Versao, e.LojaID, e.Tipo)
		if err != nil {
			return err
		}
		type linha struct {
			criador           *uuid.UUID
			id                uuid.UUID
			nome, url         string
			cifrado, anterior []byte
		}
		ls, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (linha, error) {
			var l linha
			return l, r.Scan(&l.id, &l.nome, &l.url, &l.cifrado, &l.criador, &l.anterior)
		})
		if err != nil {
			return err
		}
		var modos map[string]string
		if len(ls) > 0 {
			if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT modo FROM acesso_config),'{}')`).Scan(&modos); err != nil {
				return err
			}
		}
		for _, l := range ls {
			campos, err := camposCriador(ctx, tx, modos, l.criador)
			if err != nil {
				return err
			}
			chaves, err := eventos.ChavesDeCusto(ctx, tx, e)
			if err != nil {
				return err
			}
			payload, err := acesso.FiltrarJSON(campos, corpo, chaves...)
			if err != nil {
				return err
			}
			if acesso.CustoOcultoEm(campos) {
				payload = eventos.SemQuantiasNaCarga(e.Tipo, payload)
			}
			novo := uuid.Must(uuid.NewV7())
			// O corpo vai inteiro para o histórico (limitado), para o detalhe da entrega e para conferir o que foi enviado.
			if !distribuido {
				if _, err := tx.Exec(ctx, `INSERT INTO webhook_entregas (id, tenant_id, webhook_id, evento_id, evento_tipo, corpo)
					VALUES ($1, app_tenant(), $2, $3, $4, $5) ON CONFLICT DO NOTHING`, novo, l.id, e.ID, e.Tipo, texto.LimitarBytes(string(payload), maxCorpo)); err != nil {
					return err
				}
			}
			var a alvo
			a.corpo = payload
			var estado string
			if err := tx.QueryRow(ctx, `SELECT id, estado, tentativas FROM webhook_entregas WHERE webhook_id = $1 AND evento_id = $2
				FOR SHARE`, l.id, e.ID).Scan(&a.entrega, &estado, &a.tentativa); errors.Is(err, pgx.ErrNoRows) {
				continue
			} else if err != nil {
				return err
			}
			if estado != "pendente" {
				continue
			}
			ctxSeg := contextoSegredo(e.TenantID, l.id)
			seg, err := s.cofre.Decifrar(l.cifrado, ctxSeg)
			if err != nil {
				return fmt.Errorf("segredo do webhook %s: %w", l.nome, err)
			}
			a.id, a.nome, a.url, a.segredo = l.id, l.nome, l.url, string(seg)
			if len(l.anterior) > 0 {
				if ant, err := s.cofre.Decifrar(l.anterior, ctxSeg); err == nil {
					a.anterior = string(ant)
				}
			}
			out = append(out, a)
		}
		return nil
	})
	return out, err
}

// enviar faz a chamada HTTP. Nunca segue redirecionamento, confere o endereço a cada conexão (platform/rede) e lê no máximo
// 64 KB da resposta, guardando só o começo.
func (s *Service) enviar(ctx context.Context, a alvo, eventoID, tipo string, corpo []byte, tentativa int) resultado {
	_, _, cli, limite := s.modo()
	ctx, cancel := context.WithTimeout(ctx, limite)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.url, bytes.NewReader(corpo))
	if err != nil {
		return resultado{erro: "Endereço inválido."}
	}
	segredos := []string{a.segredo}
	if a.anterior != "" {
		segredos = append(segredos, a.anterior)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Nitrous-Webhooks/1")
	req.Header.Set(CabecalhoAssinatura, Assinar(s.Agora(), corpo, segredos...))
	req.Header.Set(CabecalhoEventoID, eventoID)
	req.Header.Set(CabecalhoEventoTipo, tipo)
	req.Header.Set(CabecalhoTentativa, strconv.Itoa(tentativa))
	inicio := time.Now()
	resp, err := cli.Do(req)
	lat := int(time.Since(inicio).Milliseconds())
	if err != nil {
		return resultado{latencia: lat, erro: textoDoErro(err, limite)}
	}
	defer resp.Body.Close()
	trecho, _ := rede.LerLimitado(resp.Body, tamTrecho, limiteResposta)
	st := resp.StatusCode
	r := resultado{status: &st, latencia: int(time.Since(inicio).Milliseconds()), trecho: limparTexto(trecho)}
	switch {
	case st >= 200 && st < 300:
		r.ok = true
	case st >= 300 && st < 400:
		r.erro = fmt.Sprintf("O destino respondeu com redirecionamento (HTTP %d); redirecionamentos não são seguidos. Use o endereço final.", st)
	default:
		r.erro = fmt.Sprintf("O destino respondeu HTTP %d.", st)
	}
	return r
}

// textoDoErro troca o erro da rede por um texto curto e sem detalhes internos.
func textoDoErro(err error, limite time.Duration) string {
	var ne net.Error
	switch {
	case errors.Is(err, rede.ErrDestinoInterno):
		return "Destino bloqueado: o endereço aponta para a rede interna."
	case errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &ne) && ne.Timeout()):
		return fmt.Sprintf("Sem resposta: tempo esgotado em %s.", limite.Round(time.Second))
	case ehErroDNS(err):
		return "Não foi possível encontrar o endereço (DNS)."
	case ehErroTLS(err):
		return "Falha no certificado TLS do destino."
	case errors.Is(err, context.Canceled):
		return "Envio interrompido."
	}
	return "Falha de conexão com o destino."
}

// ehErroDNS diz se o erro é de nome que não resolveu: o do nosso resolvedor (rede.ErrEnderecoNaoEncontrado) ou o da biblioteca.
func ehErroDNS(err error) bool {
	var dns *net.DNSError
	return errors.Is(err, rede.ErrEnderecoNaoEncontrado) || errors.As(err, &dns)
}

// ehErroTLS diz se o erro é de certificado ou de TLS, pelo tipo do erro (ROB-54): troca de frase na biblioteca não muda o aviso.
func ehErroTLS(err error) bool {
	var (
		desconhecida x509.UnknownAuthorityError
		hospedeiro   x509.HostnameError
		invalido     x509.CertificateInvalidError
		restricao    x509.ConstraintViolationError
		verificacao  *tls.CertificateVerificationError
		cabecalho    tls.RecordHeaderError
		alerta       tls.AlertError
	)
	switch {
	case errors.As(err, &desconhecida), errors.As(err, &hospedeiro), errors.As(err, &invalido), errors.As(err, &restricao),
		errors.As(err, &verificacao), errors.As(err, &cabecalho), errors.As(err, &alerta):
		return true
	}
	if _, recebido := rede.AlertaTLSRecebido(err); recebido {
		return true // o servidor mandou um alerta TLS («remote error: tls: bad certificate»); a detecção é a mesma dos bancos (ROB-55)
	}
	// Os demais erros de crypto/tls (versão do protocolo não aceita, mensagem de handshake inválida…) são `errors.New` sem tipo
	// exportado e todos começam por «tls:». Sem isto, eles que hoje dão «Falha no certificado TLS» passariam a «Falha de conexão».
	return strings.Contains(err.Error(), "tls:") //texto:ok erros internos de crypto/tls sem tipo exportado; não há outro modo de reconhecê-los
}

func limparTexto(s string) string {
	s = strings.ToValidUTF8(s, "")
	return strings.Map(func(r rune) rune {
		if r == 0 || (r < 0x20 && r != '\n' && r != '\t' && r != '\r') {
			return -1
		}
		return r
	}, s)
}

// registrar grava o resultado da tentativa e atualiza o webhook: sucesso zera a contagem de falhas; falha na última tentativa
// conta como entrega desistida e pode desligar o webhook. Devolve erro só se não conseguiu gravar.
func (s *Service) registrar(ctx context.Context, a alvo, e eventos.EventoSistema, r resultado, ultima bool) error {
	var desligou bool
	var nome string
	var falhas int
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		agora := s.Agora()
		// Trava o webhook antes da entrega (a mesma ordem de quem pausa, desliga e reenvia, sem impasse) e relê a situação: o
		// envio que estava no ar quando o webhook parou não volta a «pendente». A trava não dura a chamada HTTP, que já terminou.
		var ativo bool
		if err := tx.QueryRow(ctx, `SELECT ativo FROM webhooks WHERE id = $1 FOR NO KEY UPDATE`, a.id).Scan(&ativo); errors.Is(err, pgx.ErrNoRows) {
			return nil // excluído durante o envio: o histórico saiu junto
		} else if err != nil {
			return err
		}
		switch {
		case r.ok:
			if _, err := tx.Exec(ctx, `UPDATE webhook_entregas SET estado = 'entregue', tentativas = tentativas + 1, resposta_status = $2, latencia_ms = $3, resposta_trecho = $4,
				erro = NULL, proxima_em = NULL, ultima_tentativa_em = $5 WHERE id = $1`, a.entrega, r.status, r.latencia, r.trecho, agora); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, `UPDATE webhooks SET falhas_seguidas = 0, primeira_falha_em = NULL, ultimo_sucesso_em = $2, ultima_entrega_em = $2 WHERE id = $1`, a.id, agora)
			return err
		default:
			estado := "pendente"
			var proxima *time.Time
			switch {
			case !ativo:
				estado = "cancelada" // entra no «Reenviar canceladas», como as demais que esperavam
			case ultima:
				estado = "falhou"
			default:
				p := agora.Add(e.ProximaEspera)
				proxima = &p
			}
			if _, err := tx.Exec(ctx, `UPDATE webhook_entregas SET estado = $2, tentativas = tentativas + 1, resposta_status = $3, latencia_ms = $4, resposta_trecho = $5,
				erro = $6, proxima_em = $7, ultima_tentativa_em = $8 WHERE id = $1`, a.entrega, estado, r.status, r.latencia, r.trecho, r.erro, proxima, agora); err != nil {
				return err
			}
			var motivo string
			var primeira *time.Time
			add := 0
			if ultima {
				add = 1
			}
			if err := tx.QueryRow(ctx, `UPDATE webhooks SET falhas_seguidas = falhas_seguidas + $2, primeira_falha_em = coalesce(primeira_falha_em, $3), ultima_entrega_em = $3
				WHERE id = $1 RETURNING falhas_seguidas, primeira_falha_em, nome`, a.id, add, agora).Scan(&falhas, &primeira, &nome); err != nil {
				return err
			}
			switch {
			case !ativo:
			case falhas >= FalhasParaDesligar:
				motivo = fmt.Sprintf("%d entregas seguidas desistidas.", falhas)
			case primeira != nil && agora.Sub(*primeira) >= DiasSoFalha*24*time.Hour:
				motivo = texto.Plural(DiasSoFalha, "dia", "dias") + " só com falha, sem nenhuma entrega bem-sucedida."
			}
			if motivo == "" {
				return nil
			}
			desligou = true
			if r.erro != "" {
				motivo += " Último erro: " + r.erro // texto fixo do sistema (nunca leva o endereço nem o segredo)
			}
			if _, err := tx.Exec(ctx, `UPDATE webhooks SET ativo = false, desligado_auto_em = $2, desligado_motivo = $3, atualizado_em = greatest(clock_timestamp(), atualizado_em + interval '1 microsecond') WHERE id = $1`, a.id, agora, motivo); err != nil {
				return err
			}
			// A própria entrega que desligou já ficou "falhou" ou "pendente"; a pendente não será mais tentada e guarda o erro dela
			// (por isso é cancelada antes das demais).
			if _, err := tx.Exec(ctx, `UPDATE webhook_entregas SET estado = 'cancelada', proxima_em = NULL WHERE id = $1 AND estado = 'pendente'`, a.entrega); err != nil {
				return err
			}
			if err := cancelarPendentes(ctx, tx, a.id, "Webhook desativado após falhas."); err != nil {
				return err
			}
			return eventos.Publicar(ctx, tx, eventos.WebhookDesligado, a.id, map[string]any{"id": a.id, "nome": nome, "motivo": motivo, "falhas_seguidas": falhas})
		}
	})
	if err == nil && desligou {
		s.avisarDesligado(ctx, a)
	}
	return err
}

// avisarDesligado manda o e-mail ao administrador (quem tem a permissão do webhook). O sino, o push e o e-mail escolhido nas
// preferências saem do consumidor de notificações (evento webhook.desligado); quem pediu o e-mail «na hora» desse aviso e é
// alcançado por ele já o recebe por lá e fica de fora daqui. Falha no e-mail só vai para o log: o webhook já está desligado.
func (s *Service) avisarDesligado(ctx context.Context, a alvo) {
	if s.mail == nil || !s.mail.Ativo() {
		return
	}
	var motivo string
	var para []string
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT coalesce(desligado_motivo, '') FROM webhooks WHERE id = $1`, a.id).Scan(&motivo); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT DISTINCT u.email FROM users u JOIN grupos_acesso g ON g.id = u.grupo_id
			WHERE u.ativo AND ('*' = ANY(g.permissoes) OR $1 = ANY(g.permissoes))
			  AND NOT (u.email_confirmado AND u.email_pendente IS NULL AND EXISTS (SELECT 1 FROM notificacao_preferencias p
			      WHERE p.user_id = u.id AND p.aviso = $2 AND p.sino AND p.email = 'na_hora')
			    -- o motor só avisa quem alcança todas as lojas; os outros continuam neste e-mail
			    AND ('*' = ANY(g.permissoes) OR NOT EXISTS (SELECT 1 FROM lojas l
			      WHERE NOT EXISTS (SELECT 1 FROM user_lojas ul WHERE ul.user_id = u.id AND ul.loja_id = l.id))))
			ORDER BY u.email LIMIT 10`, permissao, notificacoes.WebhookDesligado)
		if err != nil {
			return err
		}
		para, err = pgx.CollectRows(rows, pgx.RowTo[string])
		return err
	})
	if err != nil {
		slog.WarnContext(ctx, "webhooks: aviso de desligamento", "webhook", a.id, "err", err)
		return
	}
	link := s.appURL + "/configuracoes/webhooks/" + a.id.String()
	for _, e := range para {
		msg := mail.Msg{Para: e, Assunto: "Webhook «" + a.nome + "» desativado após falhas",
			Corpo: fmt.Sprintf("O webhook «%s» foi desativado automaticamente.\n\nMotivo: %s\n\nO destino não respondeu com sucesso às últimas entregas. Corrija o receptor e reative o webhook em %s (lá também se reenviam as entregas canceladas; as que falharam, pelo histórico).\n", a.nome, motivo, link)}
		if err := s.mail.Enviar(ctx, msg); err != nil {
			slog.WarnContext(ctx, "webhooks: e-mail de desligamento", "webhook", a.id, "err", err)
		}
	}
}

// ---------- envio de teste ----------

// ResultadoTeste é o que o «Enviar teste» devolve na hora.
type ResultadoTeste struct {
	Entrega        Entrega `json:"entrega"`
	Entregue       bool    `json:"entregue"`
	RespostaStatus *int    `json:"resposta_status,omitempty"`
	LatenciaMs     int     `json:"latencia_ms"`
	Erro           string  `json:"erro,omitempty"`
}

// Testar envia agora um evento «webhook.teste» (que não passa pela base de eventos), com uma única tentativa, e guarda no
// histórico. Não conta para o desligamento automático. Limitado a 10 testes por webhook a cada 10 minutos.
func (s *Service) Testar(ctx context.Context, id uuid.UUID) (ResultadoTeste, error) {
	return s.testar(ctx, id, func(p authctx.Principal) eventos.EventoSistema {
		return eventos.EventoSistema{ID: uuid.Must(uuid.NewV7()), Tipo: "webhook.teste", Versao: 1, Agregado: "webhook", AgregadoID: id, Canal: "sistema",
			AtorTipo: p.Tipo, AtorNome: p.Nome, OcorridoEm: s.Agora(), Carga: json.RawMessage(`{"mensagem":"Teste de webhook do Nitrous ERP."}`)}
	})
}

// testar é o envio de teste de qualquer tipo: o «webhook.teste» da tela e o «enviar exemplo» da automação aberta (CON-06),
// que manda o exemplo do evento assinado. Mesmo caminho: assinatura, limite de testes e histórico (marcado como teste).
func (s *Service) testar(ctx context.Context, id uuid.UUID, evento func(authctx.Principal) eventos.EventoSistema) (ResultadoTeste, error) {
	p, err := perms.Principal(ctx)
	if err != nil {
		return ResultadoTeste{}, err
	}
	var a alvo
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := s.exigir(ctx, tx); err != nil {
			return err
		}
		var cif, ant []byte
		err := tx.QueryRow(ctx, `SELECT id, nome, url, segredo_cifrado, CASE WHEN segredo_anterior_ate > now() THEN segredo_anterior_cifrado END FROM webhooks WHERE id = $1`, id).
			Scan(&a.id, &a.nome, &a.url, &cif, &ant)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound("Webhook")
		}
		if err != nil {
			return err
		}
		seg, err := s.cofre.Decifrar(cif, contextoSegredo(p.TenantID, id))
		if err != nil {
			return apperr.Conflict("Não foi possível abrir o segredo deste webhook; gere um novo segredo.")
		}
		a.segredo = string(seg)
		if len(ant) > 0 {
			if v, err := s.cofre.Decifrar(ant, contextoSegredo(p.TenantID, id)); err == nil {
				a.anterior = string(v)
			}
		}
		return nil
	})
	if err != nil {
		return ResultadoTeste{}, err
	}
	if retry, ok := s.testes.Permitir(p.TenantID.String() + ":" + id.String()); !ok {
		return ResultadoTeste{}, apperr.TooManyRequests("Muitos testes em sequência; tente novamente em alguns minutos.", retry)
	}
	teste := evento(p)
	tipo := teste.Tipo
	corpo, _ := corpoDoEvento(teste)
	r := s.enviar(ctx, a, teste.ID.String(), tipo, corpo, 1)
	var out ResultadoTeste
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		estado := "falhou"
		if r.ok {
			estado = "entregue"
		}
		entregaID := uuid.Must(uuid.NewV7())
		if _, err := tx.Exec(ctx, `INSERT INTO webhook_entregas (id, tenant_id, webhook_id, evento_tipo, estado, tentativas, resposta_status, latencia_ms, resposta_trecho, erro, corpo, teste, ultima_tentativa_em)
			VALUES ($1, app_tenant(), $2, $9, $3, 1, $4, $5, $6, NULLIF($7, ''), $8, true, now())`, entregaID, id, estado, r.status, r.latencia, r.trecho, r.erro, string(corpo), tipo); err != nil {
			return err
		}
		// Os testes são só para ver se o destino responde: os de mais de 30 dias saem.
		if _, err := tx.Exec(ctx, `DELETE FROM webhook_entregas WHERE webhook_id = $1 AND teste AND criado_em < now() - interval '30 days'`, id); err != nil {
			return err
		}
		if err := lerEntrega(tx.QueryRow(ctx, `SELECT `+colunasEntrega+` FROM webhook_entregas d WHERE d.id = $1`, entregaID), s.maxTentativas(), &out.Entrega); err != nil {
			return err
		}
		return nil
	})
	out.Entregue, out.RespostaStatus, out.LatenciaMs, out.Erro = r.ok, r.status, r.latencia, r.erro
	return out, err
}

// Uma entrega reprocessada consulta novamente as restrições do criador.
// Sem criador ativo, omite todas as classes reguladas pela empresa.
func camposCriador(ctx context.Context, tx pgx.Tx, modos map[string]string, criador *uuid.UUID) (map[string]string, error) {
	fechado := map[string]string{}
	for _, c := range acesso.CatalogoClasses() {
		if acesso.ModoEm(modos, c.LigaEm) == acesso.ModoAtivo {
			fechado[c.Classe] = acesso.CampoOcultar
		}
	}
	if len(fechado) == 0 || criador == nil {
		return fechado, nil
	}
	var ativo bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM users WHERE id=$1 AND ativo)`, criador).Scan(&ativo); err != nil {
		return nil, err
	}
	if !ativo {
		return fechado, nil
	}
	regras, _, err := acesso.LerRegrasCampo(ctx, tx, authctx.Atual(ctx).TenantID, *criador, time.Now())
	if err != nil {
		return nil, err
	}
	campos := acesso.ResolverCampos(regras)
	for k := range campos {
		if fechado[k] == "" {
			delete(campos, k)
		}
	}
	return campos, nil
}
