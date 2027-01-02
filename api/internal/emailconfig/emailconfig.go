// Package emailconfig guarda o servidor de e-mail (SMTP) próprio de cada empresa (CF-08).
//
// A senha é cifrada no cofre e nunca sai daqui: nem a API, nem o MCP, nem o log a devolvem. Sem configuração (ou com
// o modo "sistema"), os e-mails da empresa saem pelo servidor da plataforma. Os e-mails de segurança (esqueci a senha,
// convites) não passam por este pacote: saem sempre pela plataforma.
package emailconfig

import (
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/edicao"
	"nitrous/api/internal/platform/limite"
	"nitrous/api/internal/platform/mail"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/segredo"
	"nitrous/api/internal/platform/texto"
)

const (
	permissao = "config.email"

	ModoSistema = "sistema"
	ModoProprio = "proprio"

	testesMax     = 5
	testesJanela  = 10 * time.Minute
	tamanhoSenha  = 512
	tamanhoCampo  = 255
	tamanhoNome   = 120
	assuntoTeste  = "Teste de e-mail do Nitrous ERP"
	contextoSegre = "email_config:"
)

type Service struct {
	db       *db.DB
	cofre    *segredo.Cofre
	producao bool
	testes   *limite.Limitador

	// Timeout e Raizes existem para os testes (servidor falso lento, certificado próprio).
	Timeout time.Duration
	Raizes  *x509.CertPool
}

func NewService(d *db.DB, cofre *segredo.Cofre, producao bool) *Service {
	return &Service{db: d, cofre: cofre, producao: producao, testes: limite.NovoLimitador(testesMax, testesJanela)}
}

// ConfigEmailEmpresa é o que a API mostra. Não tem campo de senha: só se ela existe.
type ConfigEmailEmpresa struct {
	AtualizadoEm   time.Time `json:"atualizado_em"`
	Modo           string    `json:"modo" enum:"sistema,proprio" doc:"sistema = servidor da plataforma (padrão); proprio = SMTP da empresa"`
	Host           string    `json:"host"`
	Porta          int       `json:"porta"`
	Seguranca      string    `json:"seguranca" enum:"tls,starttls,nenhuma" doc:"tls (porta 465), starttls (587) ou nenhuma (só fora de produção)"`
	Usuario        string    `json:"usuario"`
	TemSenha       bool      `json:"tem_senha" doc:"A senha nunca é devolvida; apenas informa se há uma armazenada"`
	RemetenteEmail string    `json:"remetente_email"`
	RemetenteNome  string    `json:"remetente_nome"`
}

// ConfigEmailInput é o que se grava e também o que o teste usa. Senha vazia mantém a guardada.
type ConfigEmailInput struct {
	edicao.Precondicao
	Modo           string `json:"modo" enum:"sistema,proprio"`
	Host           string `json:"host,omitempty" maxLength:"255"`
	Porta          int    `json:"porta,omitempty" minimum:"0" maximum:"65535"`
	Seguranca      string `json:"seguranca,omitempty" enum:"tls,starttls,nenhuma,"`
	Usuario        string `json:"usuario,omitempty" maxLength:"255"`
	Senha          string `json:"senha,omitempty" maxLength:"512" doc:"Vazio mantém a senha armazenada"`
	RemetenteEmail string `json:"remetente_email,omitempty" maxLength:"255"`
	RemetenteNome  string `json:"remetente_nome,omitempty" maxLength:"120"`
}

type ResultadoTesteEmail struct {
	Enviado      bool   `json:"enviado"`
	Destinatario string `json:"destinatario" doc:"O e-mail do próprio usuário que pediu o teste"`
}

type linha struct {
	ativo                                 bool
	host, seg, usuario, remEmail, remNome string
	porta                                 int
	cifrada                               []byte
}

func ler(ctx context.Context, tx pgx.Tx) (*linha, error) {
	var l linha
	err := tx.QueryRow(ctx, `SELECT ativo, host, porta, seguranca, usuario, senha_cifrada, remetente_email, remetente_nome FROM email_config`).
		Scan(&l.ativo, &l.host, &l.porta, &l.seg, &l.usuario, &l.cifrada, &l.remEmail, &l.remNome)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &l, err
}

// reaproveita diz se a senha guardada pode ser usada com o que veio no formulário. Só vale para o mesmo servidor, porta e
// usuário: trocar o destino sem digitar a senha de novo mandaria a senha guardada para um servidor que ela nunca foi dada.
func (l *linha) reaproveita(in ConfigEmailInput) bool {
	return l != nil && len(l.cifrada) > 0 && in.Usuario != "" &&
		strings.EqualFold(strings.TrimSpace(in.Host), l.host) && in.Porta == l.porta && strings.TrimSpace(in.Usuario) == l.usuario
}

func (l *linha) paraSaida() ConfigEmailEmpresa {
	if l == nil {
		return ConfigEmailEmpresa{Modo: ModoSistema, Porta: 587, Seguranca: mail.SegSTARTTLS}
	}
	modo := ModoSistema
	if l.ativo {
		modo = ModoProprio
	}
	return ConfigEmailEmpresa{Modo: modo, Host: l.host, Porta: l.porta, Seguranca: l.seg, Usuario: l.usuario, TemSenha: len(l.cifrada) > 0,
		RemetenteEmail: l.remEmail, RemetenteNome: l.remNome}
}

// Obter devolve a configuração da empresa, sem a senha. Quem só tem config.email.ver (escopo de leitura do MCP, MCP-31) também lê.
func (s *Service) Obter(ctx context.Context) (ConfigEmailEmpresa, error) {
	if err := perms.Require(ctx, permissao+"|"+permissao+".ver"); err != nil {
		return ConfigEmailEmpresa{}, err
	}
	var out ConfigEmailEmpresa
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var versao time.Time
		if err := edicao.Email.Ler(ctx, tx, &versao); err != nil {
			return err
		}
		l, err := ler(ctx, tx)
		out = l.paraSaida()
		out.AtualizadoEm = versao
		return err
	})
	return out, err
}

// validar confere o formulário do modo "proprio" e devolve os campos já limpos.
func (s *Service) validar(ctx context.Context, in ConfigEmailInput) (ConfigEmailInput, error) {
	return s.validarCom(ctx, in, nil)
}

// validarCom faz primeiro as conferências sem rede (formulário e porta) e, só depois, chama antesDaRede (se houver)
// e consulta o DNS. O teste usa o gancho para cobrar o limite de tentativas só de quem chega à rede.
func (s *Service) validarCom(ctx context.Context, in ConfigEmailInput, antesDaRede func() error) (ConfigEmailInput, error) {
	in.Host = strings.ToLower(strings.TrimSpace(in.Host))
	in.Usuario = strings.TrimSpace(in.Usuario)
	in.RemetenteEmail = strings.TrimSpace(in.RemetenteEmail)
	in.RemetenteNome = strings.TrimSpace(in.RemetenteNome)
	f := apperr.Fields{}
	if in.Host == "" {
		f.Add("host", "Informe o servidor SMTP.")
	}
	if in.Porta == 0 {
		f.Add("porta", "Informe a porta.")
	}
	if in.Seguranca == "" {
		f.Add("seguranca", "Escolha a segurança da conexão.")
	}
	if !texto.EmailValido(in.RemetenteEmail) {
		f.Add("remetente_email", "Informe um e-mail de remetente válido.")
	}
	if apperr.TemControle(in.RemetenteNome) || len(in.RemetenteNome) > tamanhoNome {
		f.Add("remetente_nome", "O nome do remetente tem caracteres inválidos ou é longo demais.")
	}
	if apperr.TemQuebra(in.Usuario) || apperr.TemQuebra(in.Senha) {
		f.Add("usuario", "Usuário e senha não aceitam quebras de linha.")
	}
	if len(f) > 0 {
		return in, f.Err()
	}
	c := s.config(in)
	if err := c.ValidarPorta(); err != nil {
		f.Add("porta", texto.Capitalizar(err.Error())+".")
		return in, f.Err()
	}
	if antesDaRede != nil {
		if err := antesDaRede(); err != nil {
			return in, err
		}
	}
	if err := c.Resolver(ctx); err != nil {
		f.Add("host", texto.Capitalizar(err.Error())+".")
		return in, f.Err()
	}
	return in, nil
}

func (s *Service) config(in ConfigEmailInput) mail.Config {
	return mail.Config{Host: in.Host, Porta: in.Porta, Seguranca: in.Seguranca, Usuario: in.Usuario, Senha: in.Senha,
		De: in.RemetenteEmail, Nome: in.RemetenteNome, Timeout: s.Timeout, Producao: s.producao, Raizes: s.Raizes}
}

func (s *Service) cifrar(tenant uuid.UUID, senha string) ([]byte, error) {
	if s.cofre == nil {
		return nil, apperr.Conflict("A chave de criptografia do servidor não está configurada; não é possível armazenar a senha com segurança.")
	}
	return s.cofre.Cifrar([]byte(senha), contextoSegre+tenant.String())
}

// Salvar grava a configuração. No modo "sistema" só desliga o servidor próprio (os dados ficam guardados).
func (s *Service) Salvar(ctx context.Context, in ConfigEmailInput) (ConfigEmailEmpresa, error) {
	if err := perms.Require(ctx, permissao); err != nil {
		return ConfigEmailEmpresa{}, err
	}
	p, err := perms.Principal(ctx)
	if err != nil {
		return ConfigEmailEmpresa{}, err
	}
	var out ConfigEmailEmpresa
	switch in.Modo {
	case ModoSistema:
		err = s.db.Tx(ctx, func(tx pgx.Tx) error {
			if err := edicao.Email.Conferir(ctx, tx, in.Versao); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE email_config SET ativo = false, atualizado_por = $1, updated_at = now()`, p.AtorID()); err != nil {
				return err
			}
			if err := escolherTransporte(ctx, tx, transporteSistema); err != nil {
				return err
			}
			if err := audit.Log(ctx, tx, "email_config", p.TenantID, "desligar", map[string]any{"modo": ModoSistema}); err != nil {
				return err
			}
			l, err := ler(ctx, tx)
			out = l.paraSaida()
			if err != nil {
				return err
			}
			return edicao.Email.Avancar(ctx, tx, &out.AtualizadoEm)
		})
		return out, err
	case ModoProprio:
	default:
		return out, apperr.Invalid(map[string]string{"modo": "Escolha o servidor do sistema ou o servidor próprio."})
	}
	in, err = s.validar(ctx, in)
	if err != nil {
		return out, err
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := edicao.Email.Conferir(ctx, tx, in.Versao); err != nil {
			return err
		}
		atual, err := ler(ctx, tx)
		if err != nil {
			return err
		}
		cifrada := []byte(nil)
		switch {
		case in.Usuario == "":
			// sem autenticação: não guarda senha nenhuma
		case in.Senha != "":
			if cifrada, err = s.cifrar(p.TenantID, in.Senha); err != nil {
				return err
			}
		case atual.reaproveita(in):
			cifrada = atual.cifrada
		default:
			return apperr.Invalid(map[string]string{"senha": "Informe a senha do usuário."})
		}
		if _, err := tx.Exec(ctx, `INSERT INTO email_config (tenant_id, ativo, host, porta, seguranca, usuario, senha_cifrada, remetente_email, remetente_nome, atualizado_por)
			VALUES (app_tenant(), true, $1, $2, $3, $4, $5, $6, $7, $8)
			ON CONFLICT (tenant_id) DO UPDATE SET ativo = true, host = EXCLUDED.host, porta = EXCLUDED.porta, seguranca = EXCLUDED.seguranca,
			  usuario = EXCLUDED.usuario, senha_cifrada = EXCLUDED.senha_cifrada, remetente_email = EXCLUDED.remetente_email,
			  remetente_nome = EXCLUDED.remetente_nome, atualizado_por = EXCLUDED.atualizado_por, updated_at = now()`,
			in.Host, in.Porta, in.Seguranca, in.Usuario, cifrada, in.RemetenteEmail, in.RemetenteNome, p.AtorID()); err != nil {
			return err
		}
		if err := escolherTransporte(ctx, tx, transporteSMTP); err != nil {
			return err
		}
		// a auditoria guarda o que mudou, nunca a senha
		if err := audit.Log(ctx, tx, "email_config", p.TenantID, "salvar", map[string]any{"modo": ModoProprio, "host": in.Host, "porta": in.Porta,
			"seguranca": in.Seguranca, "usuario": in.Usuario, "senha_alterada": in.Senha != "", "remetente_email": in.RemetenteEmail}); err != nil {
			return err
		}
		l, err := ler(ctx, tx)
		out = l.paraSaida()
		if err != nil {
			return err
		}
		return edicao.Email.Avancar(ctx, tx, &out.AtualizadoEm)
	})
	return out, err
}

// escolherTransporte registra a escolha de «Enviar e-mails por» (CON-09). Salvar o SMTP ou voltar ao servidor do sistema desfaz uma
// escolha anterior do Gmail ou do Outlook: a escolha é uma só.
func escolherTransporte(ctx context.Context, tx pgx.Tx, transporte string) error {
	_, err := tx.Exec(ctx, `INSERT INTO email_transporte (tenant_id, transporte) VALUES (app_tenant(), $1)
		ON CONFLICT (tenant_id) DO UPDATE SET transporte = EXCLUDED.transporte, conexao_id = NULL, updated_at = now()`, transporte)
	return err
}

// Resolver diz por onde os e-mails da empresa da requisição saem: o servidor próprio ligado, ou nil (plataforma).
// Sem sessão (fluxos sem empresa) devolve nil. Erro ao abrir a senha NÃO vira "plataforma": o envio falha.
func (s *Service) Resolver(ctx context.Context) (*mail.Config, error) {
	p, ok := authctx.From(ctx)
	if !ok {
		return nil, nil
	}
	var l *linha
	if err := s.db.Tx(ctx, func(tx pgx.Tx) (err error) { l, err = ler(ctx, tx); return }); err != nil {
		return nil, err
	}
	if l == nil || !l.ativo {
		return nil, nil
	}
	c := s.config(ConfigEmailInput{Host: l.host, Porta: l.porta, Seguranca: l.seg, Usuario: l.usuario, RemetenteEmail: l.remEmail, RemetenteNome: l.remNome})
	if len(l.cifrada) > 0 {
		if s.cofre == nil {
			return nil, fmt.Errorf("%w: %w", mail.ErrConfigIlegivel, segredo.ErrNaoConfigurado)
		}
		b, err := s.cofre.Decifrar(l.cifrada, contextoSegre+p.TenantID.String())
		if err != nil {
			return nil, fmt.Errorf("%w: %w", mail.ErrConfigIlegivel, err) // ROB-67: problema da configuração guardada, não do banco
		}
		c.Senha = string(b)
	}
	return &c, nil
}

// Testar envia um e-mail ao próprio usuário que pediu, usando os dados do formulário (senha vazia = a guardada),
// sem gravar nada. No modo "sistema" testa o servidor da plataforma.
func (s *Service) Testar(ctx context.Context, in ConfigEmailInput, plataforma mail.Sender) (ResultadoTesteEmail, error) {
	if err := perms.Require(ctx, permissao); err != nil {
		return ResultadoTesteEmail{}, err
	}
	p, err := perms.Principal(ctx)
	if err != nil {
		return ResultadoTesteEmail{}, err
	}
	quem := quemTesta(p)
	var para, empresa string
	var atual *linha
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		if para, empresa, err = destinatarioDoTeste(ctx, tx, quem); err != nil {
			return err
		}
		atual, err = ler(ctx, tx)
		return err
	})
	if err != nil {
		return ResultadoTesteEmail{}, err
	}
	// o limite é por usuário e vem ANTES de qualquer consulta de DNS ou conexão, mas depois das conferências sem rede:
	// um erro de formulário não gasta tentativa (contador em memória: zera ao reiniciar)
	limite := func() error {
		if espera, ok := s.testes.Permitir(p.TenantID.String() + ":" + quem.String()); !ok {
			return apperr.TooManyRequests("Muitos testes de e-mail em sequência. Aguarde alguns instantes e tente novamente.", espera)
		}
		return nil
	}
	msg := mail.Msg{Para: para, Assunto: assuntoTeste, Corpo: "Este é um e-mail de teste enviado de " + empresa + ".\n\nSe você recebeu, o envio de e-mails está funcionando."}
	out := ResultadoTesteEmail{Destinatario: para}
	if in.Modo == ModoSistema {
		if err := limite(); err != nil {
			return out, err
		}
		if plataforma == nil || !plataforma.Ativo() {
			return out, apperr.Conflict("O servidor de e-mail do sistema não está configurado neste ambiente.")
		}
		if err := plataforma.Enviar(ctx, msg); err != nil {
			return out, apperr.Conflict("Não foi possível enviar pelo servidor do sistema.")
		}
		out.Enviado = true
		s.registrarTeste(ctx, p.TenantID, ModoSistema)
		return out, nil
	}
	if in.Senha == "" && atual.reaproveita(in) {
		if s.cofre == nil {
			return out, apperr.Conflict("A chave de criptografia do servidor não está configurada.")
		}
		b, err := s.cofre.Decifrar(atual.cifrada, contextoSegre+p.TenantID.String())
		if err != nil {
			return out, apperr.Conflict("Não foi possível ler a senha armazenada; informe a senha novamente.")
		}
		in.Senha = string(b)
	}
	if in.Usuario != "" && in.Senha == "" {
		return out, apperr.Invalid(map[string]string{"senha": "Informe a senha do usuário."})
	}
	in, err = s.validarCom(ctx, in, limite)
	if err != nil {
		return out, err
	}
	if err := mail.EnviarPelaConfig(ctx, s.config(in), msg); err != nil {
		return out, apperr.Conflict("O teste falhou: " + texto.Capitalizar(err.Error()) + ".")
	}
	out.Enviado = true
	s.registrarTeste(ctx, p.TenantID, ModoProprio)
	return out, nil
}

// registrarTeste deixa no histórico o e-mail de teste que saiu, sem o endereço nem o servidor. À parte: a falha do registro não
// transforma um envio feito em erro.
func (s *Service) registrarTeste(ctx context.Context, empresa uuid.UUID, modo string) {
	_ = s.db.TxRegistrando(ctx, "configuração de e-mail: registrar teste", func(tx pgx.Tx) error {
		return audit.Log(ctx, tx, "email_config", empresa, "testado", map[string]any{"modo": modo})
	})
}

// quemTesta é a pessoa que recebe o e-mail de teste: o usuário logado ou, numa chave de API, quem a criou.
func quemTesta(p authctx.Principal) uuid.UUID {
	if p.UserID != uuid.Nil {
		return p.UserID
	}
	return p.LojasDe
}

// destinatarioDoTeste lê o e-mail de quem pede o teste e o nome da empresa (o teste do SMTP e o do Gmail/Outlook).
func destinatarioDoTeste(ctx context.Context, tx pgx.Tx, quem uuid.UUID) (para, empresa string, err error) {
	if tx.QueryRow(ctx, `SELECT u.email, t.nome FROM users u JOIN tenants t ON t.id = u.tenant_id WHERE u.id = $1`, quem).Scan(&para, &empresa) != nil {
		return "", "", apperr.Conflict("E-mail do usuário não encontrado para o envio do teste.")
	}
	return para, empresa, nil
}
