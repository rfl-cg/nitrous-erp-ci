package mensageria

import (
	"context"
	"log/slog"
	"net/http"
	"regexp"
	"unicode/utf8"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/token"
	"nitrous/api/internal/platform/whatsapp/graph"
	"nitrous/api/internal/platform/whatsapp/receptor"
)

// Webhook do WhatsApp OFICIAL (Meta). Rota PÚBLICA: quem chama é a Meta, sem sessão. A empresa dona do aviso é achada pelo phone_number_id
// do próprio aviso (a conexão dela na Central de integrações tem o mesmo id em ext_conta_id); a leitura entre empresas é a mínima
// (nitrous_sys lê só o id da empresa, migration 1750) e tudo o mais roda DENTRO da empresa, com RLS.
//
// Autenticidade: a Meta assina o corpo bruto com o segredo do aplicativo (X-Hub-Signature-256: sha256=<HMAC-SHA256>). O segredo é da
// empresa (cifrado na Central), então a assinatura só pode ser conferida depois de achar a empresa; aviso de número desconhecido é
// ignorado com 200 (nada a revelar) e assinatura inválida é 401, sem processar nada. A conferência é em tempo constante.
//
// Repetição: a assinatura não impede que um aviso verdadeiro seja reenviado (a própria Meta repete se não recebe 200), então a defesa é a
// idempotência: a mensagem do cliente casa pelo id (wamid) e entra uma vez só; o recibo só avança o estado (enviada → entregue → lida);
// aviso mais velho que 24 h não vira conversa nem reabre a janela.

// CaminhoWebhookOficial é a rota que a Meta chama; o endereço cadastrado lá leva «?pid=<phone_number_id>» (veja OficialInfo.WebhookURL).
const CaminhoWebhookOficial = "/publico/whatsapp/oficial"

const maxCorpoWebhookOficial = 1 << 20

var reDesafio = regexp.MustCompile(`^[A-Za-z0-9_.\-]{1,200}$`)

// empresaDoNumero acha a empresa dona do número (como nitrous_sys, só o id). ok=false: número de ninguém.
func (s *Service) empresaDoNumero(ctx context.Context, phoneNumberID string) (tenant uuid.UUID, ok bool, err error) {
	if phoneNumberID == "" || len(phoneNumberID) > 40 {
		return uuid.Nil, false, nil
	}
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		e := tx.QueryRow(ctx, `SELECT tenant_id FROM integracoes_conexoes WHERE provedor = $1 AND ext_conta_id = $2 AND estado <> 'desconectada'`, graph.Provedor, phoneNumberID).Scan(&tenant)
		if e == pgx.ErrNoRows {
			return nil
		}
		ok = e == nil
		return e
	})
	return tenant, ok, err
}

// VerificarWebhookOficial responde ao desafio da Meta (GET): devolve o hub.challenge só se o modo for subscribe e o verify token conferir
// com o da empresa dona do número. A comparação é em tempo constante e roda mesmo quando a empresa não existe.
func (s *Service) VerificarWebhookOficial(ctx context.Context, phoneNumberID, modo, verifyToken, desafio string) (string, bool) {
	if !s.oficialLigado() || modo != "subscribe" || !reDesafio.MatchString(desafio) {
		return "", false
	}
	esperado := ""
	if tenant, ok, err := s.empresaDoNumero(ctx, phoneNumberID); err == nil && ok {
		if cred, err := s.credenciaisCentral(s.contextoDe(ctx, tenant), phoneNumberID); err == nil {
			esperado = cred[credVerifyToken]
		}
	}
	if esperado == "" || verifyToken == "" || !token.Igual(verifyToken, esperado) {
		return "", false
	}
	return desafio, true
}

// MaxNumerosPorAviso é quantos phone_number_id diferentes um único POST pode trazer; os demais são ignorados.
const MaxNumerosPorAviso = 20

// ReceberOficial trata o corpo de um aviso da Meta (POST). assinatura é o cabeçalho X-Hub-Signature-256. Aviso de número desconhecido e
// aviso com assinatura que não confere têm a MESMA resposta (nada gravado, resposta de sucesso, só um aviso no log): a Meta não precisa
// de um erro para nada (ela só reenvia o que falhou do lado dela) e um 401 só para números cadastrados deixaria enumerar os números.
func (s *Service) ReceberOficial(ctx context.Context, corpo []byte, assinatura string) error {
	if !s.oficialLigado() {
		return apperr.NotFound("Webhook")
	}
	// Um aviso de verdade traz poucos números; o teto e o aviso único no log impedem que um corpo com milhares de números inventados vire
	// milhares de consultas e de linhas de log (cada número é uma consulta ao banco).
	vistos := map[string]bool{}
	recusados := 0
	defer func() {
		if recusados > 0 {
			slog.Warn("whatsapp oficial: aviso recusado", "numeros", recusados, "ip", receptor.IPDoLog(authctx.IP(ctx)))
		}
	}()
	for _, ev := range graph.LerEventos(corpo) {
		if !vistos[ev.PhoneNumberID] {
			if len(vistos) >= MaxNumerosPorAviso {
				continue
			}
			vistos[ev.PhoneNumberID] = true
		}
		tenant, ok, err := s.empresaDoNumero(ctx, ev.PhoneNumberID)
		if err != nil {
			return err // a Meta tenta de novo: não perdemos o aviso por uma falha nossa
		}
		if !ok {
			continue
		}
		ctxE := s.contextoDe(ctx, tenant)
		cred, err := s.credenciaisCentral(ctxE, ev.PhoneNumberID)
		if err != nil {
			recusados++
			continue // sem o segredo não há como provar quem chamou
		}
		if !graph.AssinaturaConfere(cred[credAppSecret], corpo, assinatura) {
			recusados++
			continue
		}
		s.processarOficial(ctxE, ev)
	}
	return nil
}

// processarOficial grava as mensagens e os recibos de UM número, já dentro da empresa. Canal desligado ou de outro provedor: ignora.
func (s *Service) processarOficial(ctx context.Context, ev graph.Evento) {
	var canalID uuid.UUID
	var ativo bool
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		c, err := canalDoTipo(ctx, tx, CanalWhatsApp)
		if c != nil {
			canalID, ativo = c.id, c.ativo && c.provedor == ProvedorMetaCloud
		}
		return err
	}); err != nil || !ativo {
		if err != nil {
			slog.Warn("whatsapp oficial: não li o canal", "err", Mascarar(err.Error()))
		}
		return
	}
	agora := s.agora()
	var msgs []recebida
	for _, m := range ev.Mensagens {
		t := m.Instante
		if t.IsZero() {
			t = agora
		} else if agora.Sub(t) > maxIdadeEntrada {
			continue // reenvio atrasado: não vira conversa nem reabre a janela de 24 h
		} else if t.After(agora) {
			t = agora
		}
		texto := m.Texto
		if utf8.RuneCountInString(texto) > maxTextoEntrada {
			texto = string([]rune(texto)[:maxTextoEntrada])
		}
		nome := m.Nome
		if utf8.RuneCountInString(nome) > 80 {
			nome = string([]rune(nome)[:80])
		}
		msgs = append(msgs, recebida{Contato: contatoBR(m.De), ID: m.ID, Nome: nome, Texto: texto, Tipo: m.Tipo, Instante: t})
	}
	var recibos []recibo
	for _, r := range ev.Recibos {
		if graph.CategoriaValida(r.Categoria) {
			s.gravarCategoria(ctx, r.ID, r.Categoria)
		}
		switch r.Situacao {
		case "delivered":
			recibos = append(recibos, recibo{r.ID, StatusEntregue})
		case "read":
			recibos = append(recibos, recibo{r.ID, StatusLida})
		case "failed":
			recibos = append(recibos, recibo{r.ID, StatusFalhou})
		}
	}
	s.tratarEntrada(ctx, canalID, msgs, recibos)
}

// gravarCategoria guarda a categoria de cobrança que a Meta informou no recibo (vale mais que a estimada no envio). Só mexe em mensagem do
// WhatsApp oficial (as que têm categoria) e nunca em outra empresa (RLS).
func (s *Service) gravarCategoria(ctx context.Context, idExterno, categoria string) {
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE msg_outbox SET categoria = $2, atualizado_em = now() WHERE id_externo = $1 AND categoria IS NOT NULL AND categoria <> $2`, idExterno, categoria)
		return err
	}); err != nil {
		slog.Warn("whatsapp oficial: não gravei a categoria", "err", Mascarar(err.Error()))
	}
}

type entradaVerificacao struct {
	Modo    string `query:"hub.mode"`
	Token   string `query:"hub.verify_token"`
	Desafio string `query:"hub.challenge"`
	PID     string `query:"pid" doc:"phone_number_id da conta (vai no endereço cadastrado na Meta)"`
}

type entradaAvisoOficial struct {
	Assinatura string `header:"X-Hub-Signature-256" doc:"sha256=<HMAC-SHA256 do corpo com o segredo do aplicativo>"`
	RawBody    []byte `contentType:"application/json"`
}

// RegisterWebhookOficial publica as duas rotas da Meta (GET: verificação do webhook; POST: avisos). Só quando o transporte está ligado.
func (s *Service) RegisterWebhookOficial(api huma.API) {
	tag := []string{"WhatsApp da plataforma"}
	huma.Register(api, huma.Operation{OperationID: "whatsapp-oficial-verificar", Method: http.MethodGet, Path: CaminhoWebhookOficial,
		Summary: "Verificar o webhook do WhatsApp oficial (Meta)", Tags: tag, Errors: []int{403},
		Description: "Só a Meta chama, ao cadastrar o webhook: devolve o hub.challenge quando o verify token confere com o da conexão da empresa (pid)."},
		func(ctx context.Context, in *entradaVerificacao) (*struct {
			ContentType string `header:"Content-Type"`
			Body        []byte
		}, error) {
			d, ok := s.VerificarWebhookOficial(ctx, in.PID, in.Modo, in.Token, in.Desafio)
			if !ok {
				return nil, huma.Error403Forbidden("Verificação recusada.")
			}
			return &struct {
				ContentType string `header:"Content-Type"`
				Body        []byte
			}{"text/plain; charset=utf-8", []byte(d)}, nil
		})
	huma.Register(api, huma.Operation{OperationID: "whatsapp-oficial-avisos", Method: http.MethodPost, Path: CaminhoWebhookOficial,
		Summary: "Receber mensagens e recibos do WhatsApp oficial (Meta)", Tags: tag, Errors: []int{401, 404, 413},
		Description:  "Só a Meta chama. O corpo vem assinado em X-Hub-Signature-256 (HMAC-SHA256 com o segredo do aplicativo da empresa); a empresa é achada pelo phone_number_id. Responde 200.",
		MaxBodyBytes: maxCorpoWebhookOficial, SkipValidateBody: true, DefaultStatus: http.StatusOK,
		RequestBody: &huma.RequestBody{Required: true, Content: map[string]*huma.MediaType{"application/json": {Schema: &huma.Schema{Type: "object"}}}}},
		func(ctx context.Context, in *entradaAvisoOficial) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.ReceberOficial(ctx, in.RawBody, in.Assinatura))
		})
}
