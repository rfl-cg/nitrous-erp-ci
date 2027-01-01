package iam

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/texto"
	"nitrous/api/internal/platform/whatsapp"
	"nitrous/api/internal/seguranca"
)

// ---------- Celular e canal dos códigos (com sessão) ----------

// CelularEstado é o que a janela «Celular e códigos» mostra. O número e o e-mail só aparecem mascarados.
type CelularEstado struct {
	Disponivel          bool       `json:"disponivel" doc:"Há WhatsApp neste ambiente (o e-mail sempre há)"`
	WhatsAppAgora       bool       `json:"whatsapp_agora" doc:"O número da plataforma está conectado agora; desconectado, os códigos são enviados por e-mail"`
	Canal               string     `json:"canal" enum:"whatsapp,email" doc:"Canal preferido para receber códigos"`
	Email               string     `json:"email" doc:"E-mail da conta, mascarado"`
	Cadastrado          bool       `json:"cadastrado"`
	Verificado          bool       `json:"verificado"`
	Numero              string     `json:"numero" doc:"Mascarado, como (71) •••••-1234; vazio sem cadastro"`
	VerificadoEm        *time.Time `json:"verificado_em"`
	RecuperaDesde       *time.Time `json:"recupera_desde" doc:"Data a partir da qual o número pode receber o código de recuperação de senha (carência após a alteração); nulo se já pode ou sem número"`
	Codigo2FA           bool       `json:"codigo_2fa" doc:"Recebe o código da verificação em duas etapas (WhatsApp ou e-mail, conforme o canal)"`
	AppExigido          bool       `json:"app_exigido" doc:"O grupo exige a verificação por aplicativo; o código enviado não serve como segundo fator"`
	Grupo               string     `json:"grupo"`
	AppLigado           bool       `json:"app_ligado" doc:"A verificação por aplicativo autenticador está ativada"`
	AdminPlataforma     bool       `json:"admin_plataforma" doc:"Administra a plataforma: pode conectar o número do WhatsApp"`
	Atendente           bool       `json:"atendente" doc:"A pessoa aceitou conversar com o Assistente pelo WhatsApp (WA-02)"`
	AtendenteDisponivel bool       `json:"atendente_disponivel" doc:"O atendente está ativado neste ambiente e a empresa liberou o WhatsApp no Assistente"`
}

type CelularInput struct {
	Numero     string `json:"numero" minLength:"8" maxLength:"30" doc:"Celular do Brasil, com DDD: (71) 99999-1234"`
	SenhaAtual string `json:"senha_atual" minLength:"1" writeOnly:"true"`
}

type CelularRemoverInput struct {
	SenhaAtual string `json:"senha_atual" minLength:"1" writeOnly:"true"`
}

// CelularCodigoInput é o código de 6 dígitos recebido por WhatsApp ou e-mail.
type CelularCodigoInput struct {
	Codigo string `json:"codigo" minLength:"1" maxLength:"12" writeOnly:"true" doc:"Código de 6 dígitos recebido por WhatsApp ou e-mail"`
}

// AtendenteInput liga ou desliga o Assistente por WhatsApp (WA-02).
type AtendenteInput struct {
	Ligado bool `json:"ligado"`
}

// CanalInput escolhe o canal preferido dos códigos.
type CanalInput struct {
	Canal string `json:"canal" enum:"whatsapp,email"`
}

// CodigoEnvioOut diz por onde o código foi e quando dá para pedir outro.
type CodigoEnvioOut struct {
	Canal     string `json:"canal" enum:"whatsapp,email" doc:"Por onde o código de fato foi"`
	Destino   string `json:"destino" doc:"Número ou e-mail mascarado que recebeu o código"`
	Reserva   bool   `json:"reserva" doc:"O WhatsApp não foi enviado e o código foi enviado por e-mail"`
	ReenvioEm int    `json:"reenvio_em" doc:"Segundos até ser possível solicitar outro código"`
	ExpiraEm  int    `json:"expira_em" doc:"Validade do código em segundos"`
}

func envioOut(r ResultadoEnvio, ttl time.Duration) CodigoEnvioOut {
	return CodigoEnvioOut{Canal: r.Canal, Destino: r.Destino, Reserva: r.Reserva, ReenvioEm: int(codigoReenvioEspera.Seconds()), ExpiraEm: int(ttl.Seconds())}
}

type linhaCelular struct {
	numero              string
	canal               string
	email, nome         string
	verificadoEm        *time.Time
	alteradoEm          time.Time
	codigo2fa           *time.Time
	atendenteEm         *time.Time // aceite do atendente por WhatsApp (WA-02)
	appExige, appLigado bool
	grupo               string
}

func carregarCelular(ctx context.Context, tx pgx.Tx, uid uuid.UUID) (*linhaCelular, error) {
	var l linhaCelular
	if err := tx.QueryRow(ctx, `SELECT g.exige_2fa, g.nome, u.email, u.nome, EXISTS (SELECT 1 FROM usuario_2fa WHERE user_id = u.id AND ativada_em IS NOT NULL)
		FROM users u JOIN grupos_acesso g ON g.id = u.grupo_id WHERE u.id = $1`, uid).Scan(&l.appExige, &l.grupo, &l.email, &l.nome, &l.appLigado); err != nil {
		return nil, err
	}
	l.canal = canalWhatsApp
	var numero *string
	err := tx.QueryRow(ctx, `SELECT numero, canal, verificado_em, alterado_em, codigo_2fa_em, atendente_em FROM usuario_celular WHERE user_id = $1`, uid).Scan(&numero, &l.canal, &l.verificadoEm, &l.alteradoEm, &l.codigo2fa, &l.atendenteEm)
	if numero != nil {
		l.numero = *numero
	}
	// o WhatsApp só é o canal de quem tem celular confirmado; enquanto isso (e para quem nunca cadastrou) os códigos vão por e-mail,
	// que vale sempre. Confirmar o celular liga o WhatsApp sozinho, a menos que a pessoa tenha escolhido o e-mail.
	if l.canal == canalWhatsApp && (l.numero == "" || l.verificadoEm == nil) {
		l.canal = canalEmail
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return &l, nil
	}
	return &l, err
}

// alvoDe monta o destino do código de quem está na linha: o número só entra quando o WhatsApp pode ser usado (canal escolhido,
// número verificado e, para recuperar a senha, fora da carência).
func (s *Service) alvoDe(tenant, uid uuid.UUID, l *linhaCelular, recuperar bool) alvoCodigo {
	a := alvoCodigo{tenant: tenant, uid: uid, email: l.email, nome: l.nome}
	if l.canal == canalWhatsApp && l.numero != "" && l.verificadoEm != nil && s.WhatsAppDisponivel() &&
		(!recuperar || !s.Now().Before(l.alteradoEm.Add(s.codigos.carencia))) {
		a.numero = l.numero
	}
	return a
}

// CelularEstado devolve o celular e o canal de quem está logado.
func (s *Service) CelularEstado(ctx context.Context) (CelularEstado, error) {
	p, err := s.souUsuario(ctx)
	if err != nil {
		return CelularEstado{}, err
	}
	var l *linhaCelular
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var e error
		l, e = carregarCelular(ctx, tx, p.UserID)
		return e
	}); err != nil {
		return CelularEstado{}, err
	}
	st := CelularEstado{Disponivel: s.WhatsAppDisponivel(), Canal: l.canal, Email: texto.MascararEmail(l.email), Cadastrado: l.numero != "", Verificado: l.verificadoEm != nil,
		VerificadoEm: l.verificadoEm, Codigo2FA: l.codigo2fa != nil, AppExigido: l.appExige, Grupo: l.grupo, AppLigado: l.appLigado,
		AdminPlataforma: s.ehAdminPlataforma(ctx), Atendente: l.atendenteEm != nil}
	st.AtendenteDisponivel = s.atendenteLigado() && s.empresaLiberouAtendente(ctx)
	st.WhatsAppAgora = st.Disponivel && s.whatsappConectado(ctx)
	if l.numero != "" {
		st.Numero = whatsapp.Mascarar(l.numero)
	}
	if l.verificadoEm != nil && s.WhatsAppDisponivel() {
		if desde := l.alteradoEm.Add(s.codigos.carencia); desde.After(s.Now()) {
			st.RecuperaDesde = &desde
		}
	}
	return st, nil
}

// confirmarSenhaAtual exige a senha atual (mesmo limite de tentativas da troca de senha), com o Argon2id fora de transação.
func (s *Service) confirmarSenhaAtual(ctx context.Context, p authctx.Principal, senha string) error {
	if espera, ok := s.senhaFalha.Permitir(p.UserID.String()); !ok {
		return apperr.TooManyRequests("Muitas tentativas com a senha atual. Aguarde alguns minutos e tente novamente.", espera)
	}
	var u usuarioSessao
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var e error
		u, e = s.carregar(ctx, tx, "u.id = $1", p.UserID)
		return e
	}); err != nil {
		return apperr.Unauthorized(apperr.MsgSessaoExpirada)
	}
	if err := s.checarAcesso(ctx, u); err != nil {
		return err
	}
	certa, err := ConfereSenha(ctx, u.senhaHash, senha)
	if err != nil {
		return err
	}
	if !certa {
		return apperr.Invalid(map[string]string{"senha_atual": "Senha atual incorreta."})
	}
	s.senhaFalha.Zerar(p.UserID.String())
	return nil
}

func (s *Service) exigeWhatsApp() error {
	if !s.WhatsAppDisponivel() {
		return apperr.Conflict("O WhatsApp não está disponível neste ambiente. Use o e-mail.")
	}
	return nil
}

// DefinirCelular cadastra ou troca o celular (pede a senha atual) e envia o código de confirmação por WhatsApp (só o WhatsApp prova
// que o número é da pessoa: aqui não há reserva por e-mail). O número fica pendente até o código ser confirmado; enquanto isso não
// serve para nada. Trocar o número avisa por e-mail e gera alerta de segurança (S-09).
func (s *Service) DefinirCelular(ctx context.Context, in CelularInput) (CodigoEnvioOut, error) {
	p, err := s.souUsuario(ctx)
	if err != nil {
		return CodigoEnvioOut{}, err
	}
	if err := s.exigeWhatsApp(); err != nil {
		return CodigoEnvioOut{}, err
	}
	numero, err := whatsapp.Normalizar(in.Numero)
	if err != nil {
		return CodigoEnvioOut{}, apperr.Invalid(map[string]string{"numero": "Informe um celular do Brasil com DDD, por exemplo (71) 99999-1234."})
	}
	if err := s.confirmarSenhaAtual(ctx, p, in.SenhaAtual); err != nil {
		return CodigoEnvioOut{}, err
	}
	var l *linhaCelular
	var tinha bool
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT 1 FROM users WHERE id = $1 FOR NO KEY UPDATE`, p.UserID); err != nil {
			return err
		}
		var err error
		if l, err = carregarCelular(ctx, tx, p.UserID); err != nil {
			return err
		}
		if l.codigo2fa != nil && l.canal == canalWhatsApp {
			return apperr.Conflict("Desative o código por WhatsApp na verificação em duas etapas antes de alterar o número.")
		}
		if l.numero == numero && l.verificadoEm != nil {
			return apperr.Conflict("Este já é o seu celular verificado.")
		}
		tinha = l.numero != ""
		if _, err := tx.Exec(ctx, `INSERT INTO usuario_celular (tenant_id, user_id, numero, alterado_em) VALUES ($1, $2, $3, $4)
			ON CONFLICT (user_id) DO UPDATE SET numero = EXCLUDED.numero, verificado_em = NULL, atendente_em = NULL, alterado_em = EXCLUDED.alterado_em`,
			p.TenantID, p.UserID, numero, s.Now()); err != nil {
			return err
		}
		acao, verbo := "celular_cadastrado", "cadastrou um celular"
		if tinha {
			acao, verbo = "celular_alterado", "trocou o celular"
		}
		if err := auditarDe(ctx, tx, p.UserID, acao); err != nil {
			return err
		}
		return alertarCelular(ctx, tx, p.UserID, l.nome+" "+verbo+" para receber códigos por WhatsApp. O número só vale depois de confirmado com o código.")
	})
	if err != nil {
		return CodigoEnvioOut{}, err
	}
	s.avisarPorEmail(ctx, l.email, "Celular alterado na sua conta do Nitrous ERP",
		"Olá, "+l.nome+".\n\nUm celular ("+whatsapp.Mascarar(numero)+") foi "+map[bool]string{true: "trocado", false: "cadastrado"}[tinha]+" na sua conta do Nitrous ERP para receber códigos por WhatsApp.\n\n"+
			"Se foi você, nenhuma ação é necessária. Caso contrário, altere a sua senha imediatamente e remova o celular em «Minha conta».\n")
	a := alvoCodigo{tenant: p.TenantID, uid: p.UserID, numero: numero, email: l.email, nome: l.nome, soWhatsApp: true}
	r, err := s.emitirCodigo(ctx, s.db.Tx, a, codVerificar, codigoTTL)
	if err != nil {
		return CodigoEnvioOut{}, erroCodigo(err)
	}
	return envioOut(r, codigoTTL), nil
}

// ReenviarCodigoCelular envia outro código (por WhatsApp) para o número ainda pendente.
func (s *Service) ReenviarCodigoCelular(ctx context.Context) (CodigoEnvioOut, error) {
	p, err := s.souUsuario(ctx)
	if err != nil {
		return CodigoEnvioOut{}, err
	}
	if err := s.exigeWhatsApp(); err != nil {
		return CodigoEnvioOut{}, err
	}
	l, err := s.linhaDe(ctx, p.UserID)
	if err != nil {
		return CodigoEnvioOut{}, err
	}
	if l.numero == "" || l.verificadoEm != nil {
		return CodigoEnvioOut{}, apperr.Conflict("Não há celular aguardando confirmação.")
	}
	a := alvoCodigo{tenant: p.TenantID, uid: p.UserID, numero: l.numero, email: l.email, nome: l.nome, soWhatsApp: true}
	r, err := s.emitirCodigo(ctx, s.db.Tx, a, codVerificar, codigoTTL)
	if err != nil {
		return CodigoEnvioOut{}, erroCodigo(err)
	}
	return envioOut(r, codigoTTL), nil
}

func (s *Service) linhaDe(ctx context.Context, uid uuid.UUID) (*linhaCelular, error) {
	var l *linhaCelular
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var e error
		l, e = carregarCelular(ctx, tx, uid)
		return e
	})
	return l, err
}

func codigoErrado() error {
	return apperr.Invalid(map[string]string{"codigo": "Código incorreto ou expirado. Solicite um novo código se precisar."})
}

// VerificarCelular confirma o código enviado ao número pendente.
func (s *Service) VerificarCelular(ctx context.Context, in CelularCodigoInput) error {
	p, err := s.souUsuario(ctx)
	if err != nil {
		return err
	}
	ok, numero, err := s.conferirCodigoEnviado(ctx, s.db.Tx, p.TenantID, p.UserID, codVerificar, in.Codigo)
	if err != nil {
		return err
	}
	if !ok {
		return codigoErrado()
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE usuario_celular SET verificado_em = $3, alterado_em = $3 WHERE user_id = $1 AND numero = $2 AND verificado_em IS NULL`, p.UserID, numero, s.Now())
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 { // o número mudou ou já foi confirmado enquanto isso
			return codigoErrado()
		}
		if err := auditarDe(ctx, tx, p.UserID, "celular_verificado"); err != nil {
			return err
		}
		return alertarCelular(ctx, tx, p.UserID, p.Nome+" confirmou um celular para receber códigos por WhatsApp.")
	})
}

// RemoverCelular apaga o celular (pede a senha atual) e volta o canal dos códigos para o e-mail. Com o código ligado como segundo fator
// pelo WhatsApp, primeiro é preciso desligá-lo.
func (s *Service) RemoverCelular(ctx context.Context, in CelularRemoverInput) error {
	p, err := s.souUsuario(ctx)
	if err != nil {
		return err
	}
	if err := s.confirmarSenhaAtual(ctx, p, in.SenhaAtual); err != nil {
		return err
	}
	var email, nome string
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT 1 FROM users WHERE id = $1 FOR NO KEY UPDATE`, p.UserID); err != nil {
			return err
		}
		l, err := carregarCelular(ctx, tx, p.UserID)
		if err != nil {
			return err
		}
		email, nome = l.email, l.nome
		if l.numero == "" {
			return apperr.Conflict("Você não tem um celular cadastrado.")
		}
		if l.codigo2fa != nil && l.canal == canalWhatsApp {
			return apperr.Conflict("Desative o código por WhatsApp na verificação em duas etapas (ou altere o canal para e-mail) antes de remover o celular.")
		}
		if _, err := tx.Exec(ctx, `UPDATE usuario_celular SET numero = NULL, verificado_em = NULL, atendente_em = NULL, canal = 'email', alterado_em = $2 WHERE user_id = $1`, p.UserID, s.Now()); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE codigos_verificacao SET usado_em = $2 WHERE user_id = $1 AND usado_em IS NULL`, p.UserID, s.Now()); err != nil {
			return err
		}
		if err := auditarDe(ctx, tx, p.UserID, "celular_removido"); err != nil {
			return err
		}
		return alertarCelular(ctx, tx, p.UserID, nome+" removeu o celular usado para receber códigos por WhatsApp.")
	})
	if err != nil {
		return err
	}
	s.avisarPorEmail(ctx, email, "Celular removido da sua conta do Nitrous ERP",
		"Olá, "+nome+".\n\nO celular usado para receber códigos por WhatsApp foi removido da sua conta do Nitrous ERP. Os códigos passam a ser enviados por e-mail.\n\nSe não foi você, altere a sua senha imediatamente.\n")
	return nil
}

// DefinirCanal escolhe o canal preferido dos códigos. O WhatsApp exige celular verificado; o e-mail vale sempre.
func (s *Service) DefinirCanal(ctx context.Context, in CanalInput) error {
	p, err := s.souUsuario(ctx)
	if err != nil {
		return err
	}
	if in.Canal != canalWhatsApp && in.Canal != canalEmail {
		return apperr.Invalid(map[string]string{"canal": "Escolha WhatsApp ou e-mail."})
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT 1 FROM users WHERE id = $1 FOR NO KEY UPDATE`, p.UserID); err != nil {
			return err
		}
		l, err := carregarCelular(ctx, tx, p.UserID)
		if err != nil {
			return err
		}
		if in.Canal == canalWhatsApp {
			if !s.WhatsAppDisponivel() {
				return apperr.Conflict("O WhatsApp não está disponível neste ambiente. Use o e-mail.")
			}
			if l.numero == "" || l.verificadoEm == nil {
				return apperr.Conflict("Cadastre e confirme um celular antes de escolher o WhatsApp.")
			}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO usuario_celular (tenant_id, user_id, canal) VALUES ($1, $2, $3)
			ON CONFLICT (user_id) DO UPDATE SET canal = EXCLUDED.canal`, p.TenantID, p.UserID, in.Canal); err != nil {
			return err
		}
		return auditarDe(ctx, tx, p.UserID, "canal_codigos_"+in.Canal)
	})
}

func alertarCelular(ctx context.Context, tx pgx.Tx, uid uuid.UUID, texto string) error {
	nome, achou, err := db.NomeDe(ctx, tx, "users", uid)
	if err == nil && !achou {
		err = pgx.ErrNoRows
	}
	if err != nil {
		return err
	}
	_, err = seguranca.Registrar(ctx, tx, seguranca.Alerta{Tipo: seguranca.CelularAlterado, Chave: "usuario:" + uid.String(), UserID: uid,
		Titulo: "Celular alterado: " + nome, Texto: texto, IP: authctx.IP(ctx), Detalhe: map[string]any{"conta": nome}})
	return err
}

// ---------- Código enviado como segundo fator (com sessão) ----------

// codigoPermitidoComoFator diz se a pessoa pode usar o código enviado como segundo fator: o grupo dela não pode exigir o aplicativo.
func codigoPermitidoComoFator(l *linhaCelular) error {
	if l.appExige {
		return apperr.Conflict(fmt.Sprintf("O seu grupo %s exige a verificação por aplicativo autenticador. O código enviado não pode ser o segundo fator.", l.grupo))
	}
	return nil
}

// prontoParaCodigo confere que há por onde receber: o e-mail sempre há; o WhatsApp precisa de celular verificado.
func prontoParaCodigo(l *linhaCelular) error {
	if l.canal == canalWhatsApp && (l.numero == "" || l.verificadoEm == nil) {
		return apperr.Conflict("Cadastre e confirme um celular ou escolha o e-mail como canal dos códigos.")
	}
	return nil
}

// EnviarCodigoConfirmacao envia um código, pelo canal escolhido (com reserva por e-mail), para ligar ou desligar o código como segundo fator.
func (s *Service) EnviarCodigoConfirmacao(ctx context.Context) (CodigoEnvioOut, error) {
	p, err := s.souUsuario(ctx)
	if err != nil {
		return CodigoEnvioOut{}, err
	}
	if !s.CodigosDisponivel() {
		return CodigoEnvioOut{}, erroCodigo(errCodigoDesligado)
	}
	l, err := s.linhaDe(ctx, p.UserID)
	if err != nil {
		return CodigoEnvioOut{}, err
	}
	if err := prontoParaCodigo(l); err != nil {
		return CodigoEnvioOut{}, err
	}
	r, err := s.emitirCodigo(ctx, s.db.Tx, s.alvoDe(p.TenantID, p.UserID, l, false), codConfirmar, codigoTTL)
	if err != nil {
		return CodigoEnvioOut{}, erroCodigo(err)
	}
	return envioOut(r, codigoTTL), nil
}

// LigarCodigo liga o código enviado como segundo fator, depois de um código enviado pelo canal escolhido.
func (s *Service) LigarCodigo(ctx context.Context, in CelularCodigoInput) error {
	p, err := s.souUsuario(ctx)
	if err != nil {
		return err
	}
	l, err := s.linhaDe(ctx, p.UserID)
	if err != nil {
		return err
	}
	if err := prontoParaCodigo(l); err != nil {
		return err
	}
	if err := codigoPermitidoComoFator(l); err != nil {
		return err
	}
	if l.appLigado {
		return apperr.Conflict("Com o aplicativo autenticador ativado, ele é o seu segundo fator.")
	}
	if l.codigo2fa != nil {
		return apperr.Conflict("O código enviado já é o seu segundo fator.")
	}
	ok, _, err := s.conferirCodigoEnviado(ctx, s.db.Tx, p.TenantID, p.UserID, codConfirmar, in.Codigo)
	if err != nil {
		return err
	}
	if !ok {
		return codigoErrado()
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `INSERT INTO usuario_celular (tenant_id, user_id, codigo_2fa_em) VALUES ($1, $2, $3)
			ON CONFLICT (user_id) DO UPDATE SET codigo_2fa_em = EXCLUDED.codigo_2fa_em WHERE usuario_celular.codigo_2fa_em IS NULL`, p.TenantID, p.UserID, s.Now())
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return apperr.Conflict("O código enviado já é o seu segundo fator.")
		}
		if err := auditarDe(ctx, tx, p.UserID, "duas_etapas_codigo_ligada"); err != nil {
			return err
		}
		return alertarCodigo2FA(ctx, tx, seguranca.DuasEtapasCodigoLigada, p.UserID, "ativou o código por WhatsApp ou e-mail como segundo fator.")
	})
}

// DesligarCodigo desliga o código enviado como segundo fator, depois de um código enviado pelo canal escolhido.
func (s *Service) DesligarCodigo(ctx context.Context, in CelularCodigoInput) error {
	p, err := s.souUsuario(ctx)
	if err != nil {
		return err
	}
	l, err := s.linhaDe(ctx, p.UserID)
	if err != nil {
		return err
	}
	if l.codigo2fa == nil {
		return apperr.Conflict("O código enviado não está ativado como segundo fator.")
	}
	ok, _, err := s.conferirCodigoEnviado(ctx, s.db.Tx, p.TenantID, p.UserID, codConfirmar, in.Codigo)
	if err != nil {
		return err
	}
	if !ok {
		return codigoErrado()
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE usuario_celular SET codigo_2fa_em = NULL WHERE user_id = $1`, p.UserID); err != nil {
			return err
		}
		if err := auditarDe(ctx, tx, p.UserID, "duas_etapas_codigo_desligada"); err != nil {
			return err
		}
		return alertarCodigo2FA(ctx, tx, seguranca.DuasEtapasCodigoDesligada, p.UserID, "desativou o código por WhatsApp ou e-mail como segundo fator.")
	})
}

func alertarCodigo2FA(ctx context.Context, tx pgx.Tx, tipo string, uid uuid.UUID, o string) error {
	nome, achou, err := db.NomeDe(ctx, tx, "users", uid)
	if err == nil && !achou {
		err = pgx.ErrNoRows
	}
	if err != nil {
		return err
	}
	titulo := "Código enviado ativado como segundo fator: " + nome
	if tipo == seguranca.DuasEtapasCodigoDesligada {
		titulo = "Código enviado desativado como segundo fator: " + nome
	}
	_, err = seguranca.Registrar(ctx, tx, seguranca.Alerta{Tipo: tipo, Chave: "usuario:" + uid.String(), UserID: uid, Titulo: titulo, Texto: nome + " " + o,
		IP: authctx.IP(ctx), Detalhe: map[string]any{"conta": nome}})
	return err
}
