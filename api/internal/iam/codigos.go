package iam

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/limite"
	"nitrous/api/internal/platform/mail"
	"nitrous/api/internal/platform/segredo"
	"nitrous/api/internal/platform/texto"
	"nitrous/api/internal/platform/token"
	"nitrous/api/internal/platform/whatsapp"
)

// Códigos por WhatsApp (Evolution API própria) ou por e-mail: celular verificado, recuperação de senha por código e segundo fator
// opcional (o aplicativo autenticador continua o método recomendado). Este arquivo é o núcleo: canal, códigos, limites.
// As regras de cada fluxo ficam em celular.go (conta), codigos_recuperacao.go (esqueci a senha) e codigos_entrada.go (login).
//
// Canal: cada pessoa escolhe o canal preferido (WhatsApp ou e-mail). O e-mail vale sempre. O WhatsApp só é usado quando a pessoa
// escolheu esse canal, tem celular verificado, o provedor está ligado e o número da plataforma está conectado; em qualquer falha
// (desconectado, recusa, teto de envios, tempo esgotado) o mesmo código segue por e-mail na hora, e a resposta diz por onde foi.
// A única exceção é confirmar o próprio número («verificar»): só o WhatsApp prova que o número é da pessoa.
//
// Segurança, em resumo:
//   - código de 6 dígitos sorteado com `token.Codigo` (crypto/rand, sem viés); no banco só o HMAC-SHA256 (com o segredo da API) amarrado ao id do código,
//     à pessoa e à finalidade; vale 10 minutos (5 na entrada), no máximo 5 tentativas, e pedir outro invalida o anterior;
//   - reenvio só depois de 60 s; 5 códigos por destino por hora; tetos de WhatsApp de 24 h por empresa e para a plataforma
//     (guarda do número, que o WhatsApp pode banir por volume); por IP e por e-mail em memória;
//   - as rotas sem sessão respondem igual exista a conta, o número ou não, e nunca mostram o destino antes de a senha estar certa;
//   - trocar o número exige a senha atual, avisa por e-mail e pelo S-09, e o número novo só vale para recuperar a senha depois da
//     carência (24 h por padrão): quem troca o chip ou rouba uma sessão não vira o dono da conta no mesmo instante.
const (
	codigoTTL           = 10 * time.Minute
	codigoTTLEntrada    = 5 * time.Minute
	codigoMaxTentativas = 5
	codigoReenvioEspera = 60 * time.Second
	codigoMaxPorDestino = 5 // por hora
	codigoMaxPorIP      = 20
	codigoMaxEsqueci    = 3 // pedidos de código por e-mail por hora
	codigoMaxRedefinir  = 10
	codigoJanelaIP      = time.Hour

	codVerificar = "verificar"
	codRecuperar = "recuperar"
	codEntrada   = "entrada"
	codConfirmar = "confirmar"

	canalWhatsApp = "whatsapp"
	canalEmail    = "email"
)

// MensagemEsqueciCodigo é a resposta do pedido de código, igual com ou sem conta, com ou sem celular verificado.
const MensagemEsqueciCodigo = "Se o e-mail estiver cadastrado, enviamos um código por WhatsApp ou por e-mail. Ele vale por 10 minutos."

var (
	errCodigoEspera    = errors.New("codigos: aguarde para pedir outro código")
	errCodigoLimite    = errors.New("codigos: limite de envios atingido")
	errCodigoFalha     = errors.New("codigos: não foi possível enviar")
	errCodigoDesligado = errors.New("codigos: desligado")
)

type codigosEstado struct {
	prov           whatsapp.Provedor // nil = sem WhatsApp neste ambiente (só e-mail)
	limEmpresa     int
	limGlobal      int
	carencia       time.Duration
	ip             *limite.Limitador
	esqueciEmail   *limite.Limitador
	redefinirEmail *limite.Limitador

	mu         sync.Mutex
	conectado  bool      // último estado lido do número da plataforma
	conferidoE time.Time // quando
}

// ConfigurarCodigos liga o envio de códigos. prov nulo deixa só o e-mail (as telas escondem o WhatsApp). limEmpresa e limGlobal são os
// tetos de WhatsApp em 24 h por empresa e para a plataforma (<= 0 usa 50 e 500); carencia é o tempo, depois de confirmar um número,
// até ele valer para recuperar a senha (negativo vira zero). limIP, opcional, troca o teto de pedidos por IP e por hora nas rotas
// sem sessão (padrão 20).
func (s *Service) ConfigurarCodigos(prov whatsapp.Provedor, limEmpresa, limGlobal int, carencia time.Duration, limIP ...int) {
	if limEmpresa <= 0 {
		limEmpresa = 50
	}
	if limGlobal <= 0 {
		limGlobal = 500
	}
	maxIP := codigoMaxPorIP
	if len(limIP) > 0 && limIP[0] > 0 {
		maxIP = limIP[0]
	}
	e := &codigosEstado{prov: prov, limEmpresa: limEmpresa, limGlobal: limGlobal, carencia: max(carencia, 0),
		ip: limite.NovoLimitador(maxIP, codigoJanelaIP), esqueciEmail: limite.NovoLimitador(codigoMaxEsqueci, time.Hour),
		redefinirEmail: limite.NovoLimitador(codigoMaxRedefinir, 15*time.Minute)}
	e.ip.Teto, e.esqueciEmail.Teto, e.redefinirEmail.Teto = 50000, 50000, 50000
	s.codigos = e
}

// CodigosDisponivel diz se os códigos estão ligados (sempre por e-mail; por WhatsApp também, quando há provedor).
func (s *Service) CodigosDisponivel() bool { return s.codigos != nil }

// WhatsAppDisponivel diz se há provedor de WhatsApp neste ambiente (não diz se o número está conectado agora).
func (s *Service) WhatsAppDisponivel() bool { return s.codigos != nil && s.codigos.prov != nil }

// whatsappConectado lê (com cache de 20 s) se o número da plataforma está conectado. Erro de consulta vale desconectado.
func (s *Service) whatsappConectado(ctx context.Context) bool {
	e := s.codigos
	if e == nil || e.prov == nil {
		return false
	}
	e.mu.Lock()
	if time.Since(e.conferidoE) < 20*time.Second {
		c := e.conectado
		e.mu.Unlock()
		return c
	}
	e.mu.Unlock()
	cx, cancela := context.WithTimeout(ctx, 8*time.Second)
	defer cancela()
	st, err := e.prov.Estado(cx)
	if err != nil {
		slog.WarnContext(ctx, "whatsapp: não foi possível ler o estado da conexão", "err", err)
	}
	e.mu.Lock()
	e.conectado, e.conferidoE = err == nil && st.Conectado, time.Now()
	c := e.conectado
	e.mu.Unlock()
	return c
}

// esquecerEstadoWhatsApp força a próxima conferência a consultar o provedor (depois de conectar, desconectar ou falhar).
func (s *Service) esquecerEstadoWhatsApp() {
	if e := s.codigos; e != nil {
		e.mu.Lock()
		e.conferidoE = time.Time{}
		e.mu.Unlock()
	}
}

func hashCodigoCom(chave []byte, id, uid uuid.UUID, finalidade, codigo string) string {
	return segredo.HMACHex(chave, []byte(id.String()+"|"+uid.String()+"|"+finalidade+"|"+codigo))
}

func (s *Service) hashCodigo(id, uid uuid.UUID, finalidade, codigo string) string {
	return hashCodigoCom(s.assin.codigos.Chave(), id, uid, finalidade, codigo)
}

// codigoConfere compara o hash guardado com o do código digitado; na janela aceita também o hash feito com a chave antiga.
func (s *Service) codigoConfere(hash string, id, uid uuid.UUID, finalidade, codigo string) bool {
	return s.assin.codigos.Confere(func(k []byte) []byte { return []byte(hashCodigoCom(k, id, uid, finalidade, codigo)) }, []byte(hash))
}

func hashNumeroCom(chave []byte, destino string) string {
	return segredo.HMACHex(chave, []byte("num|"+destino))
}

// hashNumero é o HMAC do destino (número ou e-mail): conta envios por destino sem guardar o destino na tabela de envios.
func (s *Service) hashNumero(destino string) string {
	return hashNumeroCom(s.assin.codigos.Chave(), destino)
}

// hashesNumero é o hashNumero e, na janela, o da chave antiga: o teto por destino segue contando os envios de antes da SEG-18.
func (s *Service) hashesNumero(destino string) []string {
	hs := []string{s.hashNumero(destino)}
	if ant := s.assin.codigos.Antiga(); ant != nil {
		hs = append(hs, hashNumeroCom(ant, destino))
	}
	return hs
}

func soSeisDigitos(c string) (string, bool) {
	c = strings.NewReplacer(" ", "", "-", "").Replace(c)
	return c, br.DigitosExatos(c, 6)
}

// alvoCodigo é a pessoa e os destinos possíveis do código. Numero vazio = sem WhatsApp para este envio (o código vai por e-mail).
type alvoCodigo struct {
	tenant, uid uuid.UUID
	numero      string // E.164 que pode receber por WhatsApp agora (canal escolhido, verificado e fora da carência)
	email, nome string
	soWhatsApp  bool // confirmar o número: sem reserva por e-mail
}

// ResultadoEnvio diz por onde o código foi, para a tela contar à pessoa.
type ResultadoEnvio struct {
	Canal   string // canalWhatsApp ou canalEmail (o que de fato enviou)
	Destino string // mascarado
	Reserva bool   // o WhatsApp era o canal escolhido, mas não saiu: foi por e-mail
	Reenvio time.Time
}

// emitirCodigo grava um código novo (invalidando o anterior da mesma finalidade) e o envia pelo canal do alvo, com o e-mail de reserva.
// Confere, nesta ordem: espera entre reenvios, teto por destino e, para o WhatsApp, teto por empresa e da plataforma (estourado,
// o código segue por e-mail). Erros: errCodigoEspera, errCodigoLimite, errCodigoFalha, errCodigoDesligado ou de banco. O destino e o
// código nunca vão para o log.
func (s *Service) emitirCodigo(ctx context.Context, run rodar, a alvoCodigo, finalidade string, ttl time.Duration) (ResultadoEnvio, error) {
	e := s.codigos
	if e == nil {
		return ResultadoEnvio{}, errCodigoDesligado
	}
	querWhats := a.numero != "" && e.prov != nil
	if a.soWhatsApp && !querWhats {
		return ResultadoEnvio{}, errCodigoDesligado
	}
	if querWhats && !s.whatsappConectado(ctx) {
		if a.soWhatsApp {
			return ResultadoEnvio{}, errCodigoFalha
		}
		querWhats = false
	}
	if !querWhats && !s.emailAtivo() {
		return ResultadoEnvio{}, errCodigoDesligado
	}
	agora := s.Now()
	reserva := a.numero != "" && !querWhats
	canal, destino := canalEmail, a.email
	if querWhats {
		canal, destino = canalWhatsApp, a.numero
	}
	nh := s.hashNumero(destino)
	nhs := s.hashesNumero(destino)
	var global, porDestino int
	if err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		// o teto por destino conta entre empresas: o mesmo celular não pode ser bombardeado por contas diferentes
		return tx.QueryRow(ctx, `SELECT (count(*) FILTER (WHERE canal = 'whatsapp'))::int, (count(*) FILTER (WHERE numero_hash = ANY($2) AND criado_em > $3))::int
			FROM codigos_envios WHERE criado_em > $1`,
			agora.Add(-24*time.Hour), nhs, agora.Add(-time.Hour)).Scan(&global, &porDestino)
	}); err != nil {
		return ResultadoEnvio{}, err
	}
	if porDestino >= codigoMaxPorDestino {
		return ResultadoEnvio{}, errCodigoLimite
	}
	paraEmail := func() { // o WhatsApp estourou um teto: o código segue por e-mail
		querWhats, reserva, canal = false, true, canalEmail
		nh = s.hashNumero(a.email)
	}
	if querWhats && global >= e.limGlobal {
		slog.WarnContext(ctx, "whatsapp: teto diário da plataforma atingido; os códigos seguem por e-mail", "teto", e.limGlobal)
		if a.soWhatsApp {
			return ResultadoEnvio{}, errCodigoLimite
		}
		paraEmail()
	}
	codigo := token.Codigo(6, "0123456789")
	id, envio := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	err := run(ctx, func(tx pgx.Tx) error {
		// serializa os pedidos da mesma pessoa: a espera e os tetos valem mesmo com dois pedidos juntos
		if _, err := tx.Exec(ctx, `SELECT 1 FROM users WHERE id = $1 AND tenant_id = $2 FOR NO KEY UPDATE`, a.uid, a.tenant); err != nil {
			return err
		}
		var ultimo *time.Time
		if err := tx.QueryRow(ctx, `SELECT max(criado_em) FROM codigos_verificacao WHERE user_id = $1 AND finalidade = $2`, a.uid, finalidade).Scan(&ultimo); err != nil {
			return err
		}
		if ultimo != nil && agora.Sub(*ultimo) < codigoReenvioEspera {
			return errCodigoEspera
		}
		if querWhats {
			var porEmpresa int
			if err := tx.QueryRow(ctx, `SELECT count(*)::int FROM codigos_envios WHERE tenant_id = $1 AND canal = 'whatsapp' AND criado_em > $2`, a.tenant, agora.Add(-24*time.Hour)).Scan(&porEmpresa); err != nil {
				return err
			}
			if porEmpresa >= e.limEmpresa {
				if a.soWhatsApp {
					return errCodigoLimite
				}
				paraEmail()
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE codigos_verificacao SET usado_em = $3 WHERE user_id = $1 AND finalidade = $2 AND usado_em IS NULL`, a.uid, finalidade, agora); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM codigos_verificacao WHERE user_id = $1 AND criado_em < $2`, a.uid, agora.AddDate(0, 0, -7)); err != nil {
			return err
		}
		var numero *string
		if a.numero != "" {
			numero = &a.numero
		}
		if _, err := tx.Exec(ctx, `INSERT INTO codigos_verificacao (id, tenant_id, user_id, finalidade, numero, canal, hash, expira_em, criado_em) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
			id, a.tenant, a.uid, finalidade, numero, canal, s.hashCodigo(id, a.uid, finalidade, codigo), agora.Add(ttl), agora); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO codigos_envios (id, tenant_id, user_id, finalidade, numero_hash, canal, provedor, criado_em) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
			envio, a.tenant, a.uid, finalidade, nh, canal, s.provedorDoCanal(canal), agora)
		return err
	})
	if err != nil {
		return ResultadoEnvio{}, err
	}
	marcar := func(envioID uuid.UUID, status string, invalidaCodigo bool) {
		c := context.WithoutCancel(ctx)
		if err := run(c, func(tx pgx.Tx) error {
			if _, err := tx.Exec(c, `UPDATE codigos_envios SET status = $2 WHERE id = $1 AND tenant_id = $3`, envioID, status, a.tenant); err != nil {
				return err
			}
			if invalidaCodigo { // o código que ninguém recebeu não fica valendo
				_, err := tx.Exec(c, `UPDATE codigos_verificacao SET usado_em = $2 WHERE id = $1 AND tenant_id = $3`, id, agora, a.tenant)
				return err
			}
			return nil
		}); err != nil {
			slog.ErrorContext(ctx, "codigos: não foi possível registrar o resultado do envio", "err", err)
		}
	}
	// o provedor fica fora da transação: rede lenta não segura conexão do pool
	if canal == canalWhatsApp {
		env, cancela := context.WithTimeout(ctx, 20*time.Second)
		_, errEnvio := e.prov.Enviar(env, whatsapp.Mensagem{Para: a.numero, Texto: textoWhatsApp(codigo, ttl), Referencia: "nitrous-" + finalidade})
		cancela()
		if errEnvio == nil {
			marcar(envio, "enviado", false)
			return ResultadoEnvio{Canal: canalWhatsApp, Destino: whatsapp.Mascarar(a.numero), Reenvio: agora.Add(codigoReenvioEspera)}, nil
		}
		slog.ErrorContext(ctx, "whatsapp: falha ao enviar", "provedor", e.prov.Nome(), "err", errEnvio)
		s.esquecerEstadoWhatsApp()
		if a.soWhatsApp || !s.emailAtivo() {
			marcar(envio, "falhou", true)
			return ResultadoEnvio{}, errCodigoFalha
		}
		marcar(envio, "falhou", false)
		// reserva: o mesmo código segue por e-mail
		reserva, canal = true, canalEmail
		envio = uuid.Must(uuid.NewV7())
		if err := run(ctx, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `UPDATE codigos_verificacao SET canal = 'email' WHERE id = $1 AND tenant_id = $2`, id, a.tenant); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, `INSERT INTO codigos_envios (id, tenant_id, user_id, finalidade, numero_hash, canal, provedor, criado_em) VALUES ($1, $2, $3, $4, $5, 'email', 'email', $6)`,
				envio, a.tenant, a.uid, finalidade, s.hashNumero(a.email), agora)
			return err
		}); err != nil {
			return ResultadoEnvio{}, err
		}
	}
	if err := s.enviarCodigoPorEmail(ctx, a, codigo, finalidade, ttl); err != nil {
		slog.ErrorContext(ctx, "codigos: falha ao enviar por e-mail", "err", err)
		marcar(envio, "falhou", true)
		return ResultadoEnvio{}, errCodigoFalha
	}
	marcar(envio, "enviado", false)
	return ResultadoEnvio{Canal: canalEmail, Destino: texto.MascararEmail(a.email), Reserva: reserva, Reenvio: agora.Add(codigoReenvioEspera)}, nil
}

func (s *Service) provedorDoCanal(canal string) string {
	if canal == canalWhatsApp && s.codigos != nil && s.codigos.prov != nil {
		return s.codigos.prov.Nome()
	}
	return "email"
}

func (s *Service) emailAtivo() bool {
	rec := s.senhaEsqueci
	return rec != nil && rec.mail != nil && rec.mail.Ativo()
}

func textoWhatsApp(codigo string, ttl time.Duration) string {
	return fmt.Sprintf("Nitrous ERP: seu código é *%s*. Vale por %d min. Não compartilhe com ninguém.", codigo, int(ttl.Minutes()))
}

var assuntosCodigo = map[string]string{
	codVerificar: "Código para confirmar o seu celular",
	codRecuperar: "Código para redefinir a sua senha",
	codEntrada:   "Seu código de entrada no Nitrous ERP",
	codConfirmar: "Seu código de confirmação do Nitrous ERP",
}

func (s *Service) enviarCodigoPorEmail(ctx context.Context, a alvoCodigo, codigo, finalidade string, ttl time.Duration) error {
	env, cancela := context.WithTimeout(ctx, 20*time.Second)
	defer cancela()
	corpo := fmt.Sprintf("Olá, %s.\n\nSeu código é %s.\nEle vale por %d minutos. Não compartilhe com ninguém: nossa equipe nunca pede este código.\n\n"+
		"Se você não solicitou, ignore esta mensagem e, em caso de suspeita, altere a sua senha.\n", a.nome, codigo, int(ttl.Minutes()))
	return s.senhaEsqueci.mail.Enviar(env, mail.Msg{Para: a.email, Assunto: assuntosCodigo[finalidade], Corpo: corpo})
}

// conferirCodigo confere o código mais recente ainda válido da pessoa para a finalidade e, estando certo, o gasta (uma vez só).
// Código errado conta uma tentativa; na quinta o código deixa de valer. Devolve o número para o qual o código foi enviado.
func (s *Service) conferirCodigoEnviado(ctx context.Context, run rodar, tenant, uid uuid.UUID, finalidade, codigo string) (ok bool, numero string, err error) {
	var num *string
	limpo, bom := soSeisDigitos(codigo)
	agora := s.Now()
	err = run(ctx, func(tx pgx.Tx) error {
		var id uuid.UUID
		var hash string
		var tent int
		e := tx.QueryRow(ctx, `SELECT id, hash, numero, tentativas FROM codigos_verificacao
			WHERE user_id = $1 AND tenant_id = $2 AND finalidade = $3 AND usado_em IS NULL AND expira_em > $4 AND tentativas < $5
			ORDER BY criado_em DESC LIMIT 1 FOR UPDATE`, uid, tenant, finalidade, agora, codigoMaxTentativas).Scan(&id, &hash, &num, &tent)
		if errors.Is(e, pgx.ErrNoRows) {
			return nil
		}
		if e != nil {
			return e
		}
		if bom && s.codigoConfere(hash, id, uid, finalidade, limpo) {
			if _, e := tx.Exec(ctx, `UPDATE codigos_verificacao SET usado_em = $2 WHERE id = $1`, id, agora); e != nil {
				return e
			}
			ok = true
			if num != nil {
				numero = *num
			}
			return nil
		}
		_, e = tx.Exec(ctx, `UPDATE codigos_verificacao SET tentativas = tentativas + 1 WHERE id = $1`, id)
		return e
	})
	if !ok {
		numero = ""
	}
	return ok, numero, err
}

// erroCodigo traduz os erros internos do envio para o que a pessoa vê (nas rotas com sessão ou com o desafio da senha).
func erroCodigo(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, errCodigoEspera):
		return apperr.TooManyRequests("Aguarde um minuto para pedir outro código.", codigoReenvioEspera)
	case errors.Is(err, errCodigoLimite):
		return apperr.TooManyRequests("O limite de WhatsApp foi atingido. Tente novamente mais tarde ou use outro método.", time.Hour)
	case errors.Is(err, errCodigoFalha):
		return apperr.Conflict("Não foi possível enviar o WhatsApp agora. Tente novamente em instantes ou use outro método.")
	case errors.Is(err, errCodigoDesligado):
		return apperr.Conflict("O envio de WhatsApp não está disponível neste ambiente.")
	}
	return err
}

func (s *Service) limitarIPCodigos(ctx context.Context) error {
	ip := authctx.IP(ctx)
	if ip == "" || s.codigos == nil {
		return nil
	}
	if espera, ok := s.codigos.ip.Permitir(ip); !ok {
		return apperr.TooManyRequests("Muitos pedidos de código por WhatsApp desta rede. Aguarde um pouco e tente novamente.", espera)
	}
	return nil
}

// avisarPorEmail manda um aviso de segurança ao e-mail da conta (pelo servidor da plataforma). Falha só vai para o log.
func (s *Service) avisarPorEmail(ctx context.Context, para, assunto, corpo string) {
	rec := s.senhaEsqueci
	if rec == nil || rec.mail == nil || !rec.mail.Ativo() || para == "" {
		return
	}
	if err := rec.mail.Enviar(ctx, mail.Msg{Para: para, Assunto: assunto, Corpo: corpo}); err != nil && !errors.Is(err, mail.ErrEnderecoSuprimido) {
		slog.ErrorContext(ctx, "whatsapp: falha ao avisar por e-mail", "err", err)
	}
}
