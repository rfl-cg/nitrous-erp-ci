package emailconfig

// «Enviar e-mails por» (CON-09): a escolha entre o servidor do Nitrous, o SMTP próprio, o Gmail e o Outlook, e o envio pela conta
// conectada (mail.TransporteExterno). O conector OAuth e os remetentes ficam em integracoes/emailoauth; as rotas, em transporte_http.go.

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/integracoes"
	"nitrous/api/internal/integracoes/emailoauth"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/jobs"
	"nitrous/api/internal/platform/limite"
	"nitrous/api/internal/platform/mail"
	"nitrous/api/internal/platform/perms"
)

// Os valores de email_transporte.transporte além dos provedores (emailoauth.Gmail e emailoauth.Outlook).
const (
	transporteSistema = "sistema"
	transporteSMTP    = "smtp"

	janelaAviso = 6 * time.Hour
	intervaloOK = time.Minute
)

// Avisador grava um aviso no sino de quem administra as integrações (notificacoes.Service.AvisarEmpresa).
type Avisador func(ctx context.Context, titulo, texto, link string, chave uuid.UUID) error

// Transporte guarda a escolha de «Enviar e-mails por» e entrega o transporte do Gmail/Outlook ao roteador de e-mails.
type Transporte struct {
	db    *db.DB
	integ *integracoes.Service
	avisa Avisador
	agora func() time.Time

	// GmailURL e GraphURL só mudam fora de produção (servidor falso dos testes).
	GmailURL, GraphURL string

	testes *limite.Limitador
	wg     sync.WaitGroup
	mu     sync.Mutex
	ultOK  map[uuid.UUID]time.Time
}

func NewTransporte(d *db.DB, integ *integracoes.Service, avisa Avisador) *Transporte {
	return &Transporte{db: d, integ: integ, avisa: avisa, agora: time.Now, testes: limite.NovoLimitador(testesMax, testesJanela), ultOK: map[uuid.UUID]time.Time{}}
}

// Esperar aguarda o registro de saúde que roda em segundo plano (testes).
func (s *Transporte) Esperar() { s.wg.Wait() }

func eProvedorExterno(t string) bool { return t == emailoauth.Gmail || t == emailoauth.Outlook }

type escolha struct {
	transporte string
	conexao    *uuid.UUID
	nome       string
}

func (s *Transporte) ler(ctx context.Context, tx pgx.Tx) (escolha, bool, error) {
	var e escolha
	err := tx.QueryRow(ctx, `SELECT transporte, conexao_id, remetente_nome FROM email_transporte`).Scan(&e.transporte, &e.conexao, &e.nome)
	if errors.Is(err, pgx.ErrNoRows) {
		return e, false, nil
	}
	return e, err == nil, err
}

// Selecionado diz se a empresa da requisição escolheu o Gmail ou o Outlook. Sem sessão (fluxos sem empresa), não.
func (s *Transporte) Selecionado(ctx context.Context) (bool, error) {
	if _, ok := authctx.From(ctx); !ok {
		return false, nil
	}
	var sel bool
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		e, _, err := s.ler(ctx, tx)
		sel = eProvedorExterno(e.transporte)
		return err
	})
	return sel, err
}

// Sender entrega o envio pela conta conectada, com o token já renovado. Chame fora de transação (como Roteador.Para).
// Conta revogada, desconectada ou sem renovação: devolve um envio que FALHA com a explicação; nunca cai em outro servidor.
func (s *Transporte) Sender(ctx context.Context) (mail.Sender, error) {
	var e escolha
	if err := s.db.Tx(ctx, func(tx pgx.Tx) (err error) {
		if e, _, err = s.ler(ctx, tx); err != nil || e.conexao == nil {
			return err
		}
		id, err := conexaoEfetiva(ctx, tx, *e.conexao)
		e.conexao = &id
		return err
	}); err != nil {
		return nil, err
	}
	if !eProvedorExterno(e.transporte) || e.conexao == nil {
		return nil, errors.New("o envio pelo Gmail ou Outlook não está selecionado")
	}
	return s.enviadorDe(ctx, e.transporte, *e.conexao, e.nome)
}

// conexaoEfetiva é a conexão escolhida; se ela foi desconectada e a MESMA conta foi conectada de novo (a Central cria outra linha),
// a nova. Outra conta nunca entra sozinha no lugar da escolhida.
func conexaoEfetiva(ctx context.Context, tx pgx.Tx, escolhida uuid.UUID) (uuid.UUID, error) {
	var id uuid.UUID
	err := tx.QueryRow(ctx, `SELECT n.id FROM integracoes_conexoes c
		JOIN integracoes_conexoes n ON n.provedor = c.provedor AND n.ext_conta_id = c.ext_conta_id AND n.estado <> 'desconectada'
		WHERE c.id = $1 ORDER BY (n.id = c.id) DESC, n.created_at DESC, n.id DESC LIMIT 1`, escolhida).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return escolhida, nil
	}
	return id, err
}

func (s *Transporte) enviadorDe(ctx context.Context, provedor string, conexao uuid.UUID, nome string) (mail.Sender, error) {
	cred, err := s.integ.Token(ctx, conexao)
	if err != nil {
		var pe *emailoauth.ErroProvedor
		nomeP := emailoauth.NomeProvedor(provedor)
		switch {
		case errors.Is(err, integracoes.ErrReconectar):
			msg := "A conta do " + nomeP + " precisa ser conectada novamente na Central de integrações. Os e-mails não são enviados por outro servidor até então."
			if cred.Conexao.Estado == "desconectada" {
				msg = "A conta do " + nomeP + " foi desconectada, mas ainda é o servidor de e-mails escolhido. Conecte-a novamente ou escolha outro servidor em Configurações › E-mails."
			}
			pe = &emailoauth.ErroProvedor{Provedor: provedor, Reautorizar: true, Msg: msg}
		default:
			pe = &emailoauth.ErroProvedor{Provedor: provedor, Temporario: true, Msg: "Não foi possível renovar o acesso ao " + nomeP + " agora. Tente novamente em instantes."}
		}
		return quebrado{s: s, bk: ctx, conexao: conexao, err: pe}, nil
	}
	return &enviador{s: s, bk: ctx, conexao: conexao, provedor: provedor, nome: nome, base: s.base(provedor, cred, nome)}, nil
}

func (s *Transporte) base(provedor string, cred integracoes.CredConexao, nome string) mail.Sender {
	if provedor == emailoauth.Outlook {
		return emailoauth.EnvioGraph{Token: cred.Credenciais["access_token"], De: cred.Conexao.ExtContaID, Nome: nome, BaseURL: s.GraphURL}
	}
	return emailoauth.EnvioGmail{Token: cred.Credenciais["access_token"], De: cred.Conexao.ExtContaID, Nome: nome, BaseURL: s.GmailURL}
}

// quebrado é o envio de uma conta sem acesso: só registra a falha quando há de fato um e-mail para mandar (preparar o envio, que
// os jobs fazem a cada rodada, não enche a atividade da integração).
type quebrado struct {
	s       *Transporte
	bk      context.Context
	conexao uuid.UUID
	err     *emailoauth.ErroProvedor
}

func (q quebrado) Ativo() bool { return true }

func (q quebrado) Enviar(context.Context, mail.Msg) error {
	q.s.falhou(q.bk, q.conexao, q.err)
	return q.err
}

type enviador struct {
	s        *Transporte
	bk       context.Context
	conexao  uuid.UUID
	provedor string
	nome     string
	base     mail.Sender
}

func (e *enviador) Ativo() bool { return e.base.Ativo() }

func (e *enviador) Enviar(ctx context.Context, m mail.Msg) error {
	err := e.base.Enviar(ctx, m)
	var pe *emailoauth.ErroProvedor
	// 401: o acesso pode ter sido invalidado antes da hora. Renova uma vez e tenta de novo; só então a conta vira «reconectar».
	if errors.As(err, &pe) && pe.AcessoInvalidado() {
		switch cred, terr := e.s.integ.TokenRenovado(ctx, e.conexao); {
		case terr == nil:
			e.base = e.s.base(e.provedor, cred, e.nome)
			err = e.base.Enviar(ctx, m)
		case !errors.Is(terr, integracoes.ErrReconectar): // provedor ou rede fora na renovação: não é caso de reconectar
			err = &emailoauth.ErroProvedor{Provedor: e.provedor, Temporario: true, Msg: "Não foi possível renovar o acesso ao " + emailoauth.NomeProvedor(e.provedor) + " agora. Tente novamente em instantes."}
		}
	}
	if err == nil {
		e.s.deuCerto(e.bk, e.conexao)
		return nil
	}
	if errors.As(err, &pe) {
		e.s.falhou(e.bk, e.conexao, pe)
	}
	return err
}

// deuCerto marca a saúde da conexão (no máximo uma vez por minuto), em segundo plano: o envio não toca o banco.
func (s *Transporte) deuCerto(ctx context.Context, conexao uuid.UUID) {
	s.mu.Lock()
	if s.agora().Sub(s.ultOK[conexao]) < intervaloOK {
		s.mu.Unlock()
		return
	}
	s.ultOK[conexao] = s.agora()
	for id, quando := range s.ultOK { // conexões removidas ou paradas não ficam na memória
		if s.agora().Sub(quando) > time.Hour {
			delete(s.ultOK, id)
		}
	}
	s.mu.Unlock()
	bk := context.WithoutCancel(ctx)
	quando := s.agora() // o instante do envio, não o da gravação: as gravações em segundo plano chegam fora de ordem
	s.wg.Add(1)
	jobs.Go(bk, "email_transporte.saude", func() {
		defer s.wg.Done()
		s.integ.MarcarSyncEm(bk, conexao, quando)
	})
}

// falhou registra a falha na atividade da integração, põe a conexão «com erro» ou «reconectar» e avisa no sino (uma vez por
// causa a cada 6 horas). Em segundo plano, para nunca prender o envio nem a transação de quem enviou.
func (s *Transporte) falhou(ctx context.Context, conexao uuid.UUID, pe *emailoauth.ErroProvedor) {
	s.mu.Lock()
	delete(s.ultOK, conexao) // o próximo envio bom volta a marcar a conta como saudável
	s.mu.Unlock()
	bk := context.WithoutCancel(ctx)
	quando := s.agora() // idem: a falha atrasada não pode derrubar quem já voltou a enviar
	s.wg.Add(1)
	jobs.Go(bk, "email_transporte.falha", func() {
		defer s.wg.Done()
		id := conexao
		s.integ.RegistrarEvento(bk, &id, pe.Provedor, "envio", "falhou", pe.Msg, "")
		causa := ""
		switch {
		case pe.Reautorizar:
			causa = "reconectar"
			s.integ.MarcarErroEm(bk, conexao, "reconectar", pe.Msg, quando)
		case pe.Quota:
			causa = "limite"
			s.integ.MarcarErroEm(bk, conexao, "erro", pe.Msg, quando)
		}
		if causa == "" || s.avisa == nil {
			return
		}
		chave := uuid.NewSHA1(conexao, []byte(causa+"|"+s.agora().Truncate(janelaAviso).Format(time.RFC3339)))
		titulo := "Os e-mails não estão sendo enviados pelo " + emailoauth.NomeProvedor(pe.Provedor)
		_ = s.avisa(bk, titulo, pe.Msg, "/configuracoes/emails", chave)
	})
}

// ---- API ----

// ContaEmailConectada é o Gmail ou o Outlook de uma empresa, para a tela de «Enviar e-mails por».
type ContaEmailConectada struct {
	Provedor      string     `json:"provedor" enum:"gmail,outlook"`
	Disponivel    bool       `json:"disponivel" doc:"O aplicativo do Nitrous neste provedor está configurado no servidor (client id e secret)"`
	ConexaoID     *uuid.UUID `json:"conexao_id,omitempty"`
	Email         string     `json:"email" doc:"Conta conectada; é o remetente de todos os e-mails"`
	Estado        string     `json:"estado" enum:"nao_conectada,conectada,erro,reconectar"`
	Erro          string     `json:"erro,omitempty"`
	UltimoEnvioOK *time.Time `json:"ultimo_envio_ok_em,omitempty"`
}

type TransporteEmailEstado struct {
	Transporte    string                `json:"transporte" enum:"sistema,smtp,gmail,outlook" doc:"Meio de envio dos e-mails da empresa"`
	RemetenteNome string                `json:"remetente_nome" doc:"Nome ao lado do endereço, no Gmail e no Outlook"`
	TemSMTP       bool                  `json:"tem_smtp" doc:"Há um SMTP próprio configurado (em Servidor próprio)"`
	Contas        []ContaEmailConectada `json:"contas"`
}

type TransporteEmailIn struct {
	Transporte    string `json:"transporte" enum:"sistema,smtp,gmail,outlook"`
	RemetenteNome string `json:"remetente_nome,omitempty" maxLength:"120"`
}

type TesteTransporteEmailIn struct {
	Transporte string `json:"transporte" enum:"gmail,outlook"`
}

type TesteTransporteEmailOut struct {
	Enviado      bool   `json:"enviado"`
	Destinatario string `json:"destinatario" doc:"O e-mail do próprio usuário que pediu o teste"`
	Remetente    string `json:"remetente" doc:"A conta conectada, que enviou o teste"`
}

// conta é a conta do provedor para a tela: a escolhida em «Enviar e-mails por», se é deste provedor; senão, a primeira conectada.
func (s *Transporte) conta(ctx context.Context, tx pgx.Tx, provedor string) (ContaEmailConectada, error) {
	c := ContaEmailConectada{Provedor: provedor, Estado: "nao_conectada", Disponivel: s.integ.ConectorDe(provedor) != nil}
	var id uuid.UUID
	var ok *time.Time
	var escolhida uuid.UUID
	if e, achou, err := s.ler(ctx, tx); err != nil {
		return c, err
	} else if achou && e.transporte == provedor && e.conexao != nil {
		if escolhida, err = conexaoEfetiva(ctx, tx, *e.conexao); err != nil {
			return c, err
		}
	}
	err := tx.QueryRow(ctx, `SELECT id, ext_conta_id, estado, erro_msg, ultima_sync_em FROM integracoes_conexoes WHERE provedor = $1 AND estado <> 'desconectada'
		ORDER BY (id = $2) DESC, created_at, id LIMIT 1`, provedor, escolhida).Scan(&id, &c.Email, &c.Estado, &c.Erro, &ok)
	if err == nil && escolhida != uuid.Nil && id != escolhida && c.Estado == "conectada" {
		c.Estado, c.Erro = "erro", "A conta escolhida foi desconectada e os e-mails não estão sendo enviados. Salve para passar a enviar por esta conta."
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return c, nil
	}
	c.ConexaoID, c.UltimoEnvioOK = &id, ok
	return c, err
}

// Obter devolve a escolha atual e as contas conectadas. Exige config.email ou config.email.ver.
func (s *Transporte) Obter(ctx context.Context) (TransporteEmailEstado, error) {
	if err := perms.Require(ctx, permissao+"|"+permissao+".ver"); err != nil {
		return TransporteEmailEstado{}, err
	}
	out := TransporteEmailEstado{Transporte: transporteSistema, Contas: []ContaEmailConectada{}}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var ativoSMTP bool
		err := tx.QueryRow(ctx, `SELECT ativo FROM email_config`).Scan(&ativoSMTP)
		out.TemSMTP = err == nil
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if ativoSMTP {
			out.Transporte = transporteSMTP
		}
		if e, ok, err := s.ler(ctx, tx); err != nil {
			return err
		} else if ok {
			out.Transporte, out.RemetenteNome = e.transporte, e.nome
		}
		for _, p := range []string{emailoauth.Gmail, emailoauth.Outlook} {
			c, err := s.conta(ctx, tx, p)
			if err != nil {
				return err
			}
			out.Contas = append(out.Contas, c)
		}
		return nil
	})
	return out, err
}

// Selecionar escolhe por onde saem os e-mails da empresa. Gmail e Outlook exigem a conta conectada na Central.
func (s *Transporte) Selecionar(ctx context.Context, in TransporteEmailIn) (TransporteEmailEstado, error) {
	if err := perms.Require(ctx, permissao); err != nil {
		return TransporteEmailEstado{}, err
	}
	if err := perms.Require(ctx, integracoes.PermConfigurar); err != nil {
		return TransporteEmailEstado{}, err
	}
	p, err := perms.Principal(ctx)
	if err != nil {
		return TransporteEmailEstado{}, err
	}
	nome := strings.TrimSpace(in.RemetenteNome)
	if strings.ContainsAny(nome, "\r\n<>\"") {
		return TransporteEmailEstado{}, apperr.Invalid(map[string]string{"remetente_nome": "O nome do remetente tem caracteres inválidos."})
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		var conexao *uuid.UUID
		switch in.Transporte {
		case transporteSistema:
			if _, err := tx.Exec(ctx, `UPDATE email_config SET ativo = false, atualizado_por = $1, updated_at = now()`, p.AtorID()); err != nil {
				return err
			}
		case transporteSMTP:
			tag, err := tx.Exec(ctx, `UPDATE email_config SET ativo = true, atualizado_por = $1, updated_at = now()`, p.AtorID())
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return apperr.Conflict("Configure o servidor próprio (SMTP) antes de escolhê-lo.")
			}
		case emailoauth.Gmail, emailoauth.Outlook:
			c, err := s.conta(ctx, tx, in.Transporte)
			if err != nil {
				return err
			}
			if c.ConexaoID == nil {
				return apperr.Conflict("Conecte a conta do " + emailoauth.NomeProvedor(in.Transporte) + " na Central de integrações antes de escolhê-la.")
			}
			if c.Estado == "reconectar" {
				return apperr.Conflict("A conta do " + emailoauth.NomeProvedor(in.Transporte) + " precisa ser conectada novamente na Central de integrações.")
			}
			conexao = c.ConexaoID
			if _, err := tx.Exec(ctx, `UPDATE email_config SET ativo = false, atualizado_por = $1, updated_at = now()`, p.AtorID()); err != nil {
				return err
			}
		default:
			return apperr.Invalid(map[string]string{"transporte": "Escolha o servidor do sistema, o SMTP próprio, o Gmail ou o Outlook."})
		}
		if _, err := tx.Exec(ctx, `INSERT INTO email_transporte (tenant_id, transporte, conexao_id, remetente_nome, atualizado_por) VALUES (app_tenant(), $1, $2, $3, $4)
			ON CONFLICT (tenant_id) DO UPDATE SET transporte = EXCLUDED.transporte, conexao_id = EXCLUDED.conexao_id, remetente_nome = EXCLUDED.remetente_nome,
			  atualizado_por = EXCLUDED.atualizado_por, updated_at = now()`, in.Transporte, conexao, nome, p.AtorID()); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "email_transporte", p.TenantID, "escolher", map[string]any{"transporte": in.Transporte})
	})
	if err != nil {
		return TransporteEmailEstado{}, err
	}
	return s.Obter(ctx)
}

// Testar envia um e-mail de teste ao próprio usuário pela conta conectada (escolhida ou não), sem mudar a escolha.
func (s *Transporte) Testar(ctx context.Context, in TesteTransporteEmailIn) (TesteTransporteEmailOut, error) {
	if err := perms.Require(ctx, permissao); err != nil {
		return TesteTransporteEmailOut{}, err
	}
	p, err := perms.Principal(ctx)
	if err != nil {
		return TesteTransporteEmailOut{}, err
	}
	if !eProvedorExterno(in.Transporte) {
		return TesteTransporteEmailOut{}, apperr.Invalid(map[string]string{"transporte": "Escolha o Gmail ou o Outlook."})
	}
	quem := quemTesta(p)
	var para, empresa, nome string
	var conta ContaEmailConectada
	if err := s.db.Tx(ctx, func(tx pgx.Tx) (err error) {
		if para, empresa, err = destinatarioDoTeste(ctx, tx, quem); err != nil {
			return err
		}
		if conta, err = s.conta(ctx, tx, in.Transporte); err != nil {
			return err
		}
		if e, ok, err := s.ler(ctx, tx); err == nil && ok {
			nome = e.nome
		}
		return nil
	}); err != nil {
		return TesteTransporteEmailOut{}, err
	}
	if conta.ConexaoID == nil {
		return TesteTransporteEmailOut{}, apperr.Conflict("Conecte a conta do " + emailoauth.NomeProvedor(in.Transporte) + " na Central de integrações antes de testar.")
	}
	if espera, ok := s.testes.Permitir(p.TenantID.String() + ":" + quem.String()); !ok {
		return TesteTransporteEmailOut{}, apperr.TooManyRequests("Muitos testes de e-mail em sequência. Aguarde um pouco e tente novamente.", espera)
	}
	envio, _ := s.enviadorDe(ctx, in.Transporte, *conta.ConexaoID, nome)
	out := TesteTransporteEmailOut{Destinatario: para, Remetente: conta.Email}
	msg := mail.Msg{Para: para, Assunto: assuntoTeste, Corpo: "Este é um e-mail de teste enviado de " + empresa + " pelo " + emailoauth.NomeProvedor(in.Transporte) + ".\n\nSe você recebeu, o envio de e-mails está funcionando."}
	if err := envio.Enviar(ctx, msg); err != nil {
		return out, apperr.Conflict("O teste falhou: " + err.Error())
	}
	s.integ.RegistrarEvento(ctx, conta.ConexaoID, in.Transporte, "teste_envio", "ok", "E-mail de teste enviado", "")
	out.Enviado = true
	return out, nil
}
