package iam

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/planos"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/limite"
	"nitrous/api/internal/platform/perms"
)

// EMP-02: grupo econômico. A mesma pessoa tem um usuário por empresa do grupo (o de origem, com e-mail e senha, e um usuário-membro
// técnico nas demais) e troca de empresa em um toque, sem novo login. As tabelas do grupo são da plataforma (migration 1050): só o
// nitrous_sys as toca (SysTx). Os dados de cada empresa seguem sob RLS, lidos sempre como nitrous_app dentro da empresa.
const (
	// emailMembroDominio é um domínio reservado (RFC 2606 «.invalid»): o e-mail técnico do membro nunca recebe mensagem.
	emailMembroDominio = "membro.nitrous.invalid"
	// senhaBloqueada não é um hash Argon2id: ConfereSenha devolve false para qualquer senha, então o membro nunca entra por senha.
	senhaBloqueada = "!"
	// maxEmpresasGrupo limita as empresas de um grupo (freio ao «criar outra empresa» por dentro).
	maxEmpresasGrupo = 10
	// MaxEmpresasGrupo é o teto para o teste conferir que o SQL (app_grupo_max_empresas, migration 1130) usa o mesmo número.
	MaxEmpresasGrupo     = maxEmpresasGrupo
	conviteGrupoValidade = 7 * 24 * time.Hour
	msgTetoGrupo         = "O grupo econômico já tem o máximo de empresas."
)

// conviteAceiteLimite limita as tentativas de aceitar convite por pessoa (10 a cada 15 minutos).
var conviteAceiteLimite = limite.NovoLimitador(10, 15*time.Minute)

// novoMembro faz o cadastro criar a empresa para quem já tem conta (veja cadastrar).
type novoMembro struct {
	email  string
	depois func(ctx context.Context, tx pgx.Tx, tenant, user, loja uuid.UUID) error
}

func emailMembro() string {
	return "membro-" + uuid.Must(uuid.NewV7()).String() + "@" + emailMembroDominio
}

func senhaDoCadastro(ctx context.Context, senha string, m *novoMembro) (string, error) {
	if m != nil {
		return senhaBloqueada, nil
	}
	return HashSenha(ctx, senha)
}

// emailFuncionario: o membro não leva o e-mail técnico para o cadastro de funcionários.
func emailFuncionario(email string, m *novoMembro) any {
	if m != nil {
		return nil
	}
	return strings.ToLower(email)
}

type EmpresaGrupo struct {
	TenantID uuid.UUID `json:"tenant_id"`
	Nome     string    `json:"nome"`
	Atual    bool      `json:"atual" doc:"É a empresa da sessão atual"`
}

type EmpresasGrupoOut struct {
	Empresas []EmpresaGrupo `json:"empresas"`
}

type TrocarEmpresaInput struct {
	TenantID uuid.UUID `json:"tenant_id" doc:"Empresa de destino (uma das de listar-empresas-do-grupo)"`
}

type CriarEmpresaGrupoInput struct {
	Empresa string `json:"empresa" minLength:"2" maxLength:"120" doc:"Nome da empresa nova"`
	Loja    string `json:"loja,omitempty" maxLength:"120" doc:"Nome da primeira loja (padrão: nome da empresa)"`
	CNPJ    string `json:"cnpj,omitempty"`
}

type ConviteGrupoInput struct {
	GrupoAcessoID uuid.UUID `json:"grupo_acesso_id" doc:"Grupo de acesso, DESTA empresa, que a pessoa convidada terá aqui"`
}

type ConviteGrupoOut struct {
	ID       uuid.UUID `json:"id"`
	Codigo   string    `json:"codigo" doc:"Mostrado uma única vez; entregue ao administrador da outra empresa"`
	ExpiraEm time.Time `json:"expira_em"`
}

type AceitarConviteGrupoInput struct {
	Codigo        string    `json:"codigo" minLength:"8" writeOnly:"true"`
	GrupoAcessoID uuid.UUID `json:"grupo_acesso_id" doc:"Grupo de acesso, DESTA empresa, que a pessoa que convidou terá aqui"`
}

type VinculoGrupo struct {
	ID         uuid.UUID  `json:"id"`
	Nome       string     `json:"nome"`
	Membro     bool       `json:"membro" doc:"Usuário técnico criado nesta empresa; a conta de origem (false) não se revoga aqui"`
	Ativo      bool       `json:"ativo"`
	RevogadoEm *time.Time `json:"revogado_em,omitempty" required:"false"`
}

type ConviteGrupoAberto struct {
	ID       uuid.UUID `json:"id"`
	ExpiraEm time.Time `json:"expira_em"`
}

type VisaoGrupo struct {
	Empresas []EmpresaGrupo       `json:"empresas" doc:"Empresas ativas da pessoa no grupo"`
	Vinculos []VinculoGrupo       `json:"vinculos" doc:"Quem do grupo tem acesso a ESTA empresa"`
	Convites []ConviteGrupoAberto `json:"convites" doc:"Convites desta empresa ainda abertos"`
}

func usuarioDaSessao(ctx context.Context) (authctx.Principal, error) {
	p, err := perms.Principal(ctx)
	if err != nil {
		return p, err
	}
	if p.Tipo != "usuario" || p.UserID == uuid.Nil || p.TenantID == uuid.Nil {
		return p, apperr.Forbidden("O grupo econômico só é acessível pela sessão de uma pessoa, não por chave de API.")
	}
	return p, nil
}

func (s *Service) empresasDoGrupo(ctx context.Context, q interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}, p authctx.Principal) ([]EmpresaGrupo, error) {
	rows, err := q.Query(ctx, `SELECT tenant_id, empresa FROM app_grupo_empresas($1)`, p.UserID)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (EmpresaGrupo, error) {
		var e EmpresaGrupo
		err := r.Scan(&e.TenantID, &e.Nome)
		e.Atual = e.TenantID == p.TenantID
		return e, err
	})
	if out == nil {
		out = []EmpresaGrupo{}
	}
	return out, err
}

// EmpresasDoGrupo lista as empresas ativas da pessoa no grupo (vazio quando ela não tem grupo).
func (s *Service) EmpresasDoGrupo(ctx context.Context) (EmpresasGrupoOut, error) {
	p, err := usuarioDaSessao(ctx)
	if err != nil {
		return EmpresasGrupoOut{}, err
	}
	var out []EmpresaGrupo
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		out, err = s.empresasDoGrupo(ctx, tx, p)
		return err
	})
	return EmpresasGrupoOut{Empresas: out}, err
}

// contarEmpresasGrupo alimenta o «quem sou eu»: nunca derruba a tela por falha de leitura.
func (s *Service) contarEmpresasGrupo(ctx context.Context, uid uuid.UUID) int {
	var n int
	if err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT count(*) FROM app_grupo_empresas($1)`, uid).Scan(&n)
	}); err != nil {
		slog.Warn("empresas do grupo", "err", err)
		return 0
	}
	return n
}

// TrocarEmpresa abre a sessão da mesma pessoa em outra empresa do grupo: exige sessão válida e vínculo ativo; a verificação em duas
// etapas da sessão atual conta (o destino que a exige só aceita quem a tem ligada na origem). Emite o par de tokens pelo mesmo
// emitirEntrada do login e revoga a família do refresh da origem (e marca a conta para o access token antigo cair na hora).
func (s *Service) TrocarEmpresa(ctx context.Context, destino uuid.UUID) (Tokens, error) {
	p, err := usuarioDaSessao(ctx)
	if err != nil {
		return Tokens{}, err
	}
	if p.FamiliaSessao == uuid.Nil || p.EmailNaoConfirmado {
		return Tokens{}, apperr.Forbidden("Troque de empresa a partir da sessão do navegador, depois de confirmar o e-mail.")
	}
	if destino == p.TenantID {
		return Tokens{}, apperr.Conflict("Você já está nesta empresa.")
	}
	var tk Tokens
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		var uidDestino uuid.UUID
		err := tx.QueryRow(ctx, `SELECT d.user_id FROM grupo_vinculos o JOIN grupo_vinculos d ON d.pessoa_id = o.pessoa_id
			WHERE o.user_id = $1 AND o.ativo AND d.empresa_id = $2 AND d.ativo`, p.UserID, destino).Scan(&uidDestino)
		if err != nil {
			return apperr.Forbidden("Você não tem acesso a esta empresa pelo grupo econômico.")
		}
		u, err := s.carregar(ctx, tx, "u.id = $1 FOR UPDATE OF u", uidDestino)
		if err != nil {
			return apperr.Forbidden("Você não tem acesso a esta empresa pelo grupo econômico.")
		}
		if err := s.checarAcesso(ctx, u); err != nil {
			return err
		}
		tipoDestino, _, err := s.verificacaoExigida(ctx, tx, u.id)
		if err != nil {
			return err
		}
		if tipoDestino == tipoDesafioConfigurar {
			// o 2FA é da pessoa: vale o da conta de origem (membro = false), não o do membro técnico da sessão atual
			uidOrigem := p.UserID
			if err := tx.QueryRow(ctx, `SELECT o.user_id FROM grupo_vinculos m JOIN grupo_vinculos o ON o.pessoa_id = m.pessoa_id AND NOT o.membro AND o.ativo
				WHERE m.user_id = $1`, p.UserID).Scan(&uidOrigem); err != nil && err != pgx.ErrNoRows {
				return err
			}
			tipoOrigem, _, err := s.verificacaoExigida(ctx, tx, uidOrigem)
			if err != nil {
				return err
			}
			if tipoOrigem != tipoDesafioCodigo {
				return apperr.Forbidden("O grupo de acesso desta empresa exige a verificação em duas etapas. Ligue-a na sua conta e tente de novo.")
			}
		}
		loja, err := s.lojaDaEntrada(ctx, tx, u.id, uuid.Nil)
		if err != nil {
			return err
		}
		// mesma ordem do logout: trava o usuário antes de revogar a família
		if _, err := tx.Exec(ctx, `SELECT 1 FROM users WHERE id = $1 FOR UPDATE`, p.UserID); err != nil {
			return err
		}
		if _, err := revogarFamilia(ctx, tx, p.FamiliaSessao); err != nil {
			return err
		}
		// o access token da origem (até 15 min) passa a conferir a família no Verify, agora revogada
		if _, err := tx.Exec(ctx, `UPDATE users SET email_troca_revogou_sessoes = true WHERE id = $1`, p.UserID); err != nil {
			return err
		}
		if tk, err = s.emitirEntrada(ctx, tx, u, loja); err != nil {
			return err
		}
		if err := audit.LogSys(ctx, tx, atorSessao(p.TenantID, p.UserID, p.LojaID, p.Nome), "sessao", p.UserID, "troca_empresa_saida"); err != nil {
			return err
		}
		return audit.LogSys(ctx, tx, atorSessao(u.tenantID, u.id, loja, u.nome), "sessao", u.id, "troca_empresa_entrada")
	})
	return tk, err
}

// garantirGrupo devolve o grupo e a pessoa de quem pede, criando os dois (com o vínculo de origem) na primeira vez.
func garantirGrupo(ctx context.Context, tx pgx.Tx, p authctx.Principal, nomeGrupo string) (grupo, pessoa uuid.UUID, err error) {
	ler := func() error {
		return tx.QueryRow(ctx, `SELECT grupo_id, pessoa_id FROM grupo_vinculos WHERE user_id = $1 AND ativo`, p.UserID).Scan(&grupo, &pessoa)
	}
	if err = ler(); err == nil {
		return grupo, pessoa, nil
	} else if err != pgx.ErrNoRows {
		return
	}
	// fora do grupo, ou com o vínculo revogado: um vínculo revogado não abre grupo novo
	var existe bool
	if err = tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM grupo_vinculos WHERE user_id = $1)`, p.UserID).Scan(&existe); err != nil {
		return
	}
	if existe {
		return uuid.Nil, uuid.Nil, apperr.Forbidden("O seu acesso ao grupo econômico foi revogado.")
	}
	grupo, pessoa = uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	if _, err = tx.Exec(ctx, `INSERT INTO grupos_economicos (id, nome) VALUES ($1, $2)`, grupo, "Grupo "+nomeGrupo); err != nil {
		return
	}
	if _, err = tx.Exec(ctx, `INSERT INTO grupo_vinculos (id, grupo_id, pessoa_id, empresa_id, user_id, nome, membro) VALUES ($1,$2,$3,$4,$5,$6,false)`,
		uuid.Must(uuid.NewV7()), grupo, pessoa, p.TenantID, p.UserID, p.Nome); err != nil {
		return
	}
	return grupo, pessoa, nil
}

func (s *Service) nomeDaEmpresa(ctx context.Context) (nome string, err error) {
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT nome FROM tenants WHERE id = app_tenant()`).Scan(&nome)
	})
	return
}

// CriarEmpresaNoGrupo cria outra empresa para o administrador, ligada ao grupo dele: reaproveita o cadastro de empresa (cadastrar),
// sem senha nova (a pessoa entra nela como membro, administradora, trocando de empresa).
func (s *Service) CriarEmpresaNoGrupo(ctx context.Context, in CriarEmpresaGrupoInput) (EmpresaGrupo, error) {
	p, err := usuarioDaSessao(ctx)
	if err != nil {
		return EmpresaGrupo{}, err
	}
	if err := perms.Require(ctx, "*"); err != nil {
		return EmpresaGrupo{}, apperr.Forbidden("Só o administrador da empresa cria outra empresa no grupo.")
	}
	atual, err := s.nomeDaEmpresa(ctx)
	if err != nil {
		return EmpresaGrupo{}, err
	}
	var grupo, pessoa uuid.UUID
	if err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		var err error
		if grupo, pessoa, err = garantirGrupo(ctx, tx, p, atual); err != nil {
			return err
		}
		return conferirTeto(ctx, tx, grupo, 1)
	}); err != nil {
		return EmpresaGrupo{}, err
	}
	// o teto e o vínculo entram na transação do cadastro (novoMembro.depois): perdeu a corrida, volta tudo e não sobra empresa nem usuário
	var tid uuid.UUID
	m := &novoMembro{email: emailMembro(), depois: func(ctx context.Context, tx pgx.Tx, t, u, loja uuid.UUID) error {
		tid = t
		if _, err := tx.Exec(ctx, `SELECT app_grupo_vincular_membro($1, $2, $3, $4)`, grupo, pessoa, u, p.Nome); err != nil {
			if db.Violou(err, db.PGTetoGrupo) {
				return apperr.Conflict(msgTetoGrupo)
			}
			return err
		}
		return audit.LogSys(ctx, tx, atorSessao(t, u, uuid.Nil, p.Nome), "grupo_economico", t, "empresa_criada_no_grupo")
	}}
	if _, err := s.cadastrar(ctx, CadastroInput{Empresa: in.Empresa, Loja: in.Loja, CNPJ: in.CNPJ, Nome: p.Nome}, m); err != nil {
		return EmpresaGrupo{}, err
	}
	// a empresa e o vínculo já estão gravados; o registro na empresa de origem não pode desfazê-los
	if err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		return audit.LogSys(ctx, tx, atorSessao(p.TenantID, p.UserID, p.LojaID, p.Nome), "grupo_economico", tid, "empresa_criada")
	}); err != nil {
		slog.Error("auditoria da empresa criada no grupo", "tenant", tid, "err", err)
	}
	return EmpresaGrupo{TenantID: tid, Nome: strings.TrimSpace(in.Empresa)}, nil
}

// conferirTeto trava a linha do grupo antes de contar: com a trava mantida até gravar o vínculo (mesma transação), duas criações ou
// aceites ao mesmo tempo se serializam e não passam do teto.
func conferirTeto(ctx context.Context, tx pgx.Tx, grupo uuid.UUID, novas int) error {
	if _, err := tx.Exec(ctx, `SELECT 1 FROM grupos_economicos WHERE id = $1 FOR UPDATE`, grupo); err != nil {
		return err
	}
	var n int
	if err := tx.QueryRow(ctx, `SELECT count(DISTINCT empresa_id) FROM grupo_vinculos WHERE grupo_id = $1 AND ativo`, grupo).Scan(&n); err != nil {
		return err
	}
	if n+novas > maxEmpresasGrupo {
		return apperr.Conflict(msgTetoGrupo)
	}
	return nil
}

// desativarUsuarioDe é a compensação de uma criação pela metade; roda dentro da empresa, como nitrous_app.
func (s *Service) desativarUsuarioDe(ctx context.Context, tenant, uid uuid.UUID) {
	err := s.db.AppTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT set_config('app.tenant_id', $1, true)`, tenant.String()); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE users SET ativo = false WHERE id = $1`, uid)
		return err
	})
	if err != nil {
		slog.Error("desativar membro órfão", "tenant", tenant, "err", err)
	}
}

// ConvidarParaGrupo gera o código que o administrador de OUTRA empresa aceita (um convite aberto por empresa: o novo cancela o anterior).
func (s *Service) ConvidarParaGrupo(ctx context.Context, in ConviteGrupoInput) (ConviteGrupoOut, error) {
	p, err := usuarioDaSessao(ctx)
	if err != nil {
		return ConviteGrupoOut{}, err
	}
	if err := perms.Require(ctx, "*"); err != nil {
		return ConviteGrupoOut{}, apperr.Forbidden("Só o administrador da empresa convida para o grupo.")
	}
	var nome string
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := grupoConcedivel(ctx, tx, in.GrupoAcessoID); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `SELECT nome FROM tenants WHERE id = app_tenant()`).Scan(&nome)
	}); err != nil {
		return ConviteGrupoOut{}, err
	}
	out := ConviteGrupoOut{ID: uuid.Must(uuid.NewV7()), Codigo: "ngc_" + randToken(24), ExpiraEm: s.Now().Add(conviteGrupoValidade)}
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		grupo, _, err := garantirGrupo(ctx, tx, p, nome)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE grupo_convites SET estado = 'cancelado' WHERE empresa_id = $1 AND estado = 'aberto'`, p.TenantID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO grupo_convites (id, grupo_id, empresa_id, user_id, nome, grupo_acesso_id, token_hash, expira_em) VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
			out.ID, grupo, p.TenantID, p.UserID, p.Nome, in.GrupoAcessoID, sha(out.Codigo), out.ExpiraEm); err != nil {
			return err
		}
		return audit.LogSys(ctx, tx, atorSessao(p.TenantID, p.UserID, p.LojaID, p.Nome), "grupo_economico", out.ID, "convite_criado")
	})
	return out, err
}

// membroNaEmpresa cria (ou reativa) o usuário-membro da pessoa na empresa em que a transação roda. existente != Nil é o membro de
// um vínculo revogado antes: volta com o grupo de acesso novo, sem criar outro usuário. O membro conta no limite de usuários do plano
// (EMP-04). ativou diz se esta chamada criou ou reativou o usuário: é o que a compensação desfaz se o vínculo não for gravado.
func membroNaEmpresa(ctx context.Context, tx pgx.Tx, existente uuid.UUID, nome string, grupoAcesso uuid.UUID) (uid uuid.UUID, ativou bool, err error) {
	var ok bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM grupos_acesso WHERE id = $1)`, grupoAcesso).Scan(&ok); err != nil || !ok {
		if err == nil {
			err = apperr.Invalid(map[string]string{"grupo_acesso_id": "Grupo de acesso inválido."})
		}
		return uuid.Nil, false, err
	}
	uid = existente
	var ativo bool
	if uid != uuid.Nil {
		if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT ativo FROM users WHERE id = $1), false)`, uid).Scan(&ativo); err != nil {
			return uuid.Nil, false, err
		}
	}
	if !ativo {
		if err := planos.ChecarLimite(ctx, tx, planos.Usuarios); err != nil {
			return uuid.Nil, false, err
		}
	}
	if uid == uuid.Nil {
		uid = uuid.Must(uuid.NewV7())
		if _, err := tx.Exec(ctx, `INSERT INTO users (id, tenant_id, email, senha_hash, nome, grupo_id, email_confirmado) VALUES ($1, app_tenant(), $2, $3, $4, $5, true)`,
			uid, emailMembro(), senhaBloqueada, nome, grupoAcesso); err != nil {
			return uuid.Nil, false, translateUnique(err)
		}
	} else if _, err := tx.Exec(ctx, `UPDATE users SET ativo = true, grupo_id = $2, nome = $3 WHERE id = $1`, uid, grupoAcesso, nome); err != nil {
		return uuid.Nil, false, err
	}
	// as lojas são as da empresa (permissões por empresa: nada herdado); o administrador ajusta em Usuários
	if _, err := tx.Exec(ctx, `INSERT INTO user_lojas (tenant_id, user_id, loja_id) SELECT app_tenant(), $1, id FROM lojas WHERE ativo ON CONFLICT DO NOTHING`, uid); err != nil {
		return uuid.Nil, false, err
	}
	return uid, !ativo, nil
}

const msgConviteInvalido = "Convite inválido, vencido ou já usado."

// AceitarConviteGrupo é o ato do administrador da empresa de destino: liga as duas empresas ao grupo e cria o membro de cada
// administrador na empresa do outro, com o grupo de acesso escolhido por quem recebe.
func (s *Service) AceitarConviteGrupo(ctx context.Context, in AceitarConviteGrupoInput) (EmpresaGrupo, error) {
	p, err := usuarioDaSessao(ctx)
	if err != nil {
		return EmpresaGrupo{}, err
	}
	if err := perms.Require(ctx, "*"); err != nil {
		return EmpresaGrupo{}, apperr.Forbidden("Só o administrador da empresa aceita um convite de grupo.")
	}
	// o código é segredo: cada tentativa gasta uma vaga por pessoa (o acerto devolve todas)
	if espera, ok := conviteAceiteLimite.Permitir(p.UserID.String()); !ok {
		return EmpresaGrupo{}, apperr.TooManyRequests("Muitas tentativas de aceitar convite. Aguarde alguns minutos e tente de novo.", espera)
	}
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error { return grupoConcedivel(ctx, tx, in.GrupoAcessoID) }); err != nil {
		return EmpresaGrupo{}, err
	}
	var (
		convite, grupo, tenantA, userA, grupoAcessoA, pessoaA, pessoaB uuid.UUID
		nomeA                                                          string
		membroAemB, membroBemA                                         uuid.UUID
		novaPessoaB, jaNoGrupo                                         bool
	)
	// 1) confere e reivindica o convite (uso único): dali em diante só este pedido o conclui
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		var expira time.Time
		if err := tx.QueryRow(ctx, `SELECT id, grupo_id, empresa_id, user_id, nome, grupo_acesso_id, expira_em FROM grupo_convites
			WHERE token_hash = $1 AND estado = 'aberto' FOR UPDATE`, sha(strings.TrimSpace(in.Codigo))).Scan(&convite, &grupo, &tenantA, &userA, &nomeA, &grupoAcessoA, &expira); err != nil || !expira.After(s.Now()) {
			return apperr.Invalid(map[string]string{"codigo": msgConviteInvalido})
		}
		if tenantA == p.TenantID {
			return apperr.Conflict("O convite é desta mesma empresa. Entre com o administrador da outra empresa para aceitar.")
		}
		var outros int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM grupo_vinculos WHERE empresa_id = $1 AND ativo AND grupo_id <> $2`, p.TenantID, grupo).Scan(&outros); err != nil {
			return err
		}
		if outros > 0 {
			return apperr.Conflict("Esta empresa já pertence a outro grupo econômico.")
		}
		if err := tx.QueryRow(ctx, `SELECT pessoa_id FROM grupo_vinculos WHERE user_id = $1`, userA).Scan(&pessoaA); err != nil {
			return apperr.Invalid(map[string]string{"codigo": msgConviteInvalido})
		}
		var grupoB uuid.UUID
		switch err := tx.QueryRow(ctx, `SELECT pessoa_id, grupo_id FROM grupo_vinculos WHERE user_id = $1 AND ativo`, p.UserID).Scan(&pessoaB, &grupoB); err {
		case nil:
			if grupoB != grupo {
				return apperr.Conflict("A sua conta já pertence a outro grupo econômico.")
			}
		case pgx.ErrNoRows:
			pessoaB, novaPessoaB = uuid.Must(uuid.NewV7()), true
		default:
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM grupo_vinculos WHERE grupo_id = $1 AND empresa_id = $2 AND ativo)`, grupo, p.TenantID).Scan(&jaNoGrupo); err != nil {
			return err
		}
		if !jaNoGrupo {
			if err := conferirTeto(ctx, tx, grupo, 1); err != nil {
				return err
			}
		}
		// vínculos que já existiram (revogados): o membro volta em vez de nascer outro
		for _, x := range []struct {
			pessoa, tenant uuid.UUID
			dest           *uuid.UUID
		}{{pessoaA, p.TenantID, &membroAemB}, {pessoaB, tenantA, &membroBemA}} {
			switch err := tx.QueryRow(ctx, `SELECT user_id FROM grupo_vinculos WHERE pessoa_id = $1 AND empresa_id = $2`, x.pessoa, x.tenant).Scan(x.dest); err {
			case nil, pgx.ErrNoRows:
			default:
				return err
			}
		}
		_, err := tx.Exec(ctx, `UPDATE grupo_convites SET estado = 'aceito', aceito_em = now(), aceito_empresa_id = $2 WHERE id = $1`, convite, p.TenantID)
		return err
	})
	if err != nil {
		return EmpresaGrupo{}, err
	}
	reabrir := func() {
		e := s.db.SysTx(ctx, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `UPDATE grupo_convites SET estado = 'aberto', aceito_em = NULL, aceito_empresa_id = NULL WHERE id = $1`, convite)
			return err
		})
		if e != nil {
			slog.Error("reabrir convite de grupo", "convite", convite, "err", e)
		}
	}
	var ativouAemB, ativouBemA bool
	// 2) o membro da pessoa que convidou nesta empresa, e o desta pessoa na empresa que convidou
	if err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		membroAemB, ativouAemB, err = membroNaEmpresa(ctx, tx, membroAemB, nomeA, in.GrupoAcessoID)
		return err
	}); err != nil {
		reabrir()
		return EmpresaGrupo{}, err
	}
	if err = s.db.AppTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT set_config('app.tenant_id', $1, true)`, tenantA.String()); err != nil {
			return err
		}
		var err error
		membroBemA, ativouBemA, err = membroNaEmpresa(ctx, tx, membroBemA, p.Nome, grupoAcessoA)
		return err
	}); err != nil {
		// o limite do plano da outra empresa estourou (ou o banco falhou): o membro já criado nesta não pode ficar sem vínculo
		if ativouAemB {
			s.desativarUsuarioDe(ctx, p.TenantID, membroAemB)
		}
		reabrir()
		if e, ok := apperr.As(err); ok && e.Code == "plano-limite" {
			return EmpresaGrupo{}, apperr.ConflictCode(e.Code, "Na empresa que convidou: "+e.Msg)
		}
		return EmpresaGrupo{}, err
	}
	// 3) os vínculos
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		if !jaNoGrupo {
			if err := conferirTeto(ctx, tx, grupo, 1); err != nil {
				return err
			}
		}
		if novaPessoaB {
			if _, err := tx.Exec(ctx, `INSERT INTO grupo_vinculos (id, grupo_id, pessoa_id, empresa_id, user_id, nome, membro) VALUES ($1,$2,$3,$4,$5,$6,false)`,
				uuid.Must(uuid.NewV7()), grupo, pessoaB, p.TenantID, p.UserID, p.Nome); err != nil {
				return err
			}
		}
		for _, v := range []struct {
			pessoa, tenant, user uuid.UUID
			nome                 string
		}{{pessoaA, p.TenantID, membroAemB, nomeA}, {pessoaB, tenantA, membroBemA, p.Nome}} {
			if _, err := tx.Exec(ctx, `INSERT INTO grupo_vinculos (id, grupo_id, pessoa_id, empresa_id, user_id, nome, membro) VALUES ($1,$2,$3,$4,$5,$6,true)
				ON CONFLICT (pessoa_id, empresa_id) DO UPDATE SET ativo = true, revogado_em = NULL, revogado_por = '', nome = EXCLUDED.nome`,
				uuid.Must(uuid.NewV7()), grupo, v.pessoa, v.tenant, v.user, v.nome); err != nil {
				return err
			}
		}
		if err := audit.LogSys(ctx, tx, atorSessao(p.TenantID, p.UserID, p.LojaID, p.Nome), "grupo_economico", convite, "convite_aceito"); err != nil {
			return err
		}
		return audit.LogSys(ctx, tx, atorSessao(tenantA, userA, uuid.Nil, nomeA), "grupo_economico", convite, "convite_aceito_pela_outra_empresa")
	})
	if err != nil {
		// o teto estourou numa corrida (ou o banco falhou): os membros recém-criados ficariam sem vínculo; desativa-os
		if ativouAemB {
			s.desativarUsuarioDe(ctx, p.TenantID, membroAemB)
		}
		if ativouBemA {
			s.desativarUsuarioDe(ctx, tenantA, membroBemA)
		}
		reabrir()
		return EmpresaGrupo{}, err
	}
	conviteAceiteLimite.Zerar(p.UserID.String())
	return EmpresaGrupo{TenantID: tenantA}, nil
}

// RevogarVinculoGrupo tira o acesso de um membro a ESTA empresa: o vínculo e o usuário-membro ficam inativos e as sessões dele caem.
// A conta de origem da pessoa (a que entra com e-mail e senha) não se revoga por aqui.
func (s *Service) RevogarVinculoGrupo(ctx context.Context, id uuid.UUID) error {
	p, err := usuarioDaSessao(ctx)
	if err != nil {
		return err
	}
	if err := perms.Require(ctx, "*"); err != nil {
		return apperr.Forbidden("Só o administrador da empresa revoga o acesso de um membro do grupo.")
	}
	var uid uuid.UUID
	var membro bool
	if err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT user_id, membro FROM grupo_vinculos WHERE id = $1 AND empresa_id = $2`, id, p.TenantID).Scan(&uid, &membro)
	}); err != nil {
		return apperr.NotFound("Vínculo")
	}
	if !membro {
		return apperr.Conflict("A conta de origem da pessoa não se revoga aqui: ela é um usuário desta empresa (use Usuários).")
	}
	if uid == p.UserID {
		return apperr.Conflict("Você não pode revogar o seu próprio acesso.")
	}
	// primeiro derruba o acesso na empresa (o que importa para a segurança), depois marca o vínculo
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE users SET ativo = false WHERE id = $1`, uid); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE refresh_tokens SET revoked_at = now() WHERE user_id = $1 AND (revoked_at IS NULL OR revoked_at > now())`, uid)
		return err
	}); err != nil {
		return err
	}
	return s.db.SysTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE grupo_vinculos SET ativo = false, revogado_em = now(), revogado_por = $2 WHERE id = $1`, id, p.Nome); err != nil {
			return err
		}
		return audit.LogSys(ctx, tx, atorSessao(p.TenantID, p.UserID, p.LojaID, p.Nome), "grupo_economico", id, "vinculo_revogado")
	})
}

// VisaoDoGrupo é a tela de gestão do administrador: as empresas da pessoa, quem tem acesso a esta empresa e os convites abertos.
func (s *Service) VisaoDoGrupo(ctx context.Context) (VisaoGrupo, error) {
	p, err := usuarioDaSessao(ctx)
	if err != nil {
		return VisaoGrupo{}, err
	}
	if err := perms.Require(ctx, "*"); err != nil {
		return VisaoGrupo{}, apperr.Forbidden("Só o administrador da empresa vê a gestão do grupo.")
	}
	v := VisaoGrupo{Vinculos: []VinculoGrupo{}, Convites: []ConviteGrupoAberto{}}
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		var err error
		if v.Empresas, err = s.empresasDoGrupo(ctx, tx, p); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT id, nome, membro, ativo, revogado_em FROM grupo_vinculos WHERE empresa_id = $1 ORDER BY created_at`, p.TenantID)
		if err != nil {
			return err
		}
		if v.Vinculos, err = pgx.CollectRows(rows, pgx.RowToStructByPos[VinculoGrupo]); err != nil {
			return err
		}
		rows, err = tx.Query(ctx, `SELECT id, expira_em FROM grupo_convites WHERE empresa_id = $1 AND estado = 'aberto' AND expira_em > now() ORDER BY created_at`, p.TenantID)
		if err != nil {
			return err
		}
		v.Convites, err = pgx.CollectRows(rows, pgx.RowToStructByPos[ConviteGrupoAberto])
		return err
	})
	return v, err
}

// RevogarMembrosDaPessoa derruba as sessões dos usuários-membros ligados à mesma pessoa de uid (conta de origem). Chame na mesma
// transação da troca de senha, da redefinição, da troca de e-mail e da desativação da conta de origem; para um usuário que não é
// origem de ninguém não faz nada.
func RevogarMembrosDaPessoa(ctx context.Context, tx pgx.Tx, uid uuid.UUID) error {
	_, err := tx.Exec(ctx, `SELECT app_grupo_revogar_membros($1)`, uid)
	return err
}
