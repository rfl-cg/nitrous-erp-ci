package plataforma

// CD-17: «entrar como suporte». O dono abre, pelo console, a conta de uma empresa só para consulta, com motivo, por 30 minutos.
// A sessão é própria (token opaco «nsup_», sem renovação), guardada em plataforma_suporte_sessoes e conferida a cada requisição:
// acaba sozinha, no botão «Sair», quando o dono sai do console, quando a empresa é suspensa ou desliga a permissão, ou quando o
// recurso é desligado. A regra do que ela pode chamar fica em httpapi.SuportePermite (nega por padrão).

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/jobs"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/token"
)

const (
	// RecursoSuporte é a chave do recurso (CD-16) que liga o acesso de suporte na plataforma. Sem ela, nada muda.
	RecursoSuporte = "acesso-suporte"
	// PrefixoSuporte distingue o token do acesso de suporte.
	PrefixoSuporte = "nsup_"
	// TipoSuporte é o Principal.Tipo do acesso de suporte: não é «usuario», então tudo o que exige uma pessoa logada o recusa.
	TipoSuporte = "suporte"
	// DuracaoSuporte é o prazo máximo, sem renovação.
	DuracaoSuporte = 30 * time.Minute
	validadeCodigo = 2 * time.Minute
)

// camposDoSuporte são as classes sensíveis (PERM-17) que o suporte recebe mascaradas ou ocultas.
var camposDoSuporte = map[string]string{
	acesso.ClassePessoal:     acesso.CampoMascarar,
	acesso.ClasseContato:     acesso.CampoMascarar,
	acesso.ClasseBancario:    acesso.CampoMascarar,
	acesso.ClasseCredito:     acesso.CampoOcultar,
	acesso.ClasseFuncionario: acesso.CampoOcultar,
	acesso.ClasseCusto:       acesso.CampoOcultar,
	acesso.ClasseComissao:    acesso.CampoOcultar,
}

type EntrarSuporteEntrada struct {
	Motivo string `json:"motivo" minLength:"10" maxLength:"300"`
}

type SuporteAberto struct {
	URL      string    `json:"url" doc:"Endereço do ERP com o código de uso único (vale 2 minutos)"`
	ExpiraEm time.Time `json:"expira_em"`
}

type AcessoSuporte struct {
	ID          uuid.UUID  `json:"id"`
	Quem        string     `json:"quem"`
	Motivo      string     `json:"motivo"`
	CriadoEm    time.Time  `json:"criado_em"`
	ExpiraEm    time.Time  `json:"expira_em"`
	EncerradoEm *time.Time `json:"encerrado_em,omitempty" required:"false"`
	Consultas   int64      `json:"consultas"`
}

type SuporteDaEmpresa struct {
	Ligado    bool            `json:"ligado" doc:"O recurso «acesso-suporte» está ativado para esta empresa"`
	Permitido bool            `json:"permitido" doc:"A empresa permite o acesso de suporte"`
	Situacao  string          `json:"situacao"`
	Acessos   []AcessoSuporte `json:"acessos"`
}

func recursoSuporteLigado(ctx context.Context, tx pgx.Tx, empresa uuid.UUID) (bool, error) {
	var ligado bool
	err := tx.QueryRow(ctx, `SELECT coalesce(bool_or(estado = 'todas' OR (estado = 'algumas' AND $2 = ANY (empresas))), false)
		FROM plataforma_recursos WHERE chave = $1`, RecursoSuporte, empresa).Scan(&ligado)
	return ligado, err
}

// condicoesDaEmpresa lê o recurso, a permissão da empresa e a situação dela.
func condicoesDaEmpresa(ctx context.Context, tx pgx.Tx, empresa uuid.UUID) (ligado, permitido bool, nome, situacao string, err error) {
	err = tx.QueryRow(ctx, `SELECT nome, situacao FROM app_console_tenants() WHERE id = $1`, empresa).Scan(&nome, &situacao)
	if errors.Is(err, pgx.ErrNoRows) {
		err = apperr.NotFound("Empresa")
	}
	if err != nil {
		return
	}
	if ligado, err = recursoSuporteLigado(ctx, tx, empresa); err != nil {
		return
	}
	err = tx.QueryRow(ctx, `SELECT app_console_suporte_permitido($1)`, empresa).Scan(&permitido)
	return
}

func empresaFechada(situacao string) bool { return situacao == "suspensa" || situacao == "cancelada" }

// SuporteEmpresa é o que o console mostra na ficha da empresa.
func (s *Service) SuporteEmpresa(ctx context.Context, empresa uuid.UUID) (SuporteDaEmpresa, error) {
	if _, err := s.Dono(ctx); err != nil {
		return SuporteDaEmpresa{}, err
	}
	out := SuporteDaEmpresa{Acessos: []AcessoSuporte{}}
	if err := s.EncerrarSuporteVencido(ctx); err != nil {
		return out, err
	}
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		var err error
		if out.Ligado, out.Permitido, _, out.Situacao, err = condicoesDaEmpresa(ctx, tx, empresa); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT s.id, s.ator_nome, s.motivo, s.criada_em, s.expira_em, s.encerrada_em,
			(SELECT count(*) FROM plataforma_suporte_leituras l WHERE l.sessao_id = s.id)
			FROM plataforma_suporte_sessoes s WHERE s.empresa_id = $1 ORDER BY s.criada_em DESC LIMIT 5`, empresa)
		if err != nil {
			return err
		}
		out.Acessos, err = lerAcessos(rows)
		return err
	})
	return out, err
}

func lerAcessos(rows pgx.Rows) ([]AcessoSuporte, error) {
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (AcessoSuporte, error) {
		var a AcessoSuporte
		err := r.Scan(&a.ID, &a.Quem, &a.Motivo, &a.CriadoEm, &a.ExpiraEm, &a.EncerradoEm, &a.Consultas)
		return a, err
	})
	if out == nil {
		out = []AcessoSuporte{}
	}
	return out, err
}

// sessaoSuporte é a linha de plataforma_suporte_sessoes.
type sessaoSuporte struct {
	id, empresa, ator, familia, usuario, loja uuid.UUID
	email, nome, ip                           string
	expira                                    time.Time
	encerrada                                 *time.Time
}

const colunasSuporte = `id, empresa_id, ator_id, familia_id, usuario_id, loja_id, ator_email, ator_nome, expira_em, encerrada_em, ip`

func lerSessaoSuporte(r pgx.Row) (sessaoSuporte, error) {
	var x sessaoSuporte
	err := r.Scan(&x.id, &x.empresa, &x.ator, &x.familia, &x.usuario, &x.loja, &x.email, &x.nome, &x.expira, &x.encerrada, &x.ip)
	return x, err
}

// EntrarComoSuporte cria o acesso e devolve o endereço do ERP com o código de uso único. A entrada e o motivo ficam na auditoria do
// console e na da própria empresa. Um acesso anterior do mesmo dono termina aqui.
func (s *Service) EntrarComoSuporte(ctx context.Context, empresa uuid.UUID, in EntrarSuporteEntrada) (SuporteAberto, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return SuporteAberto{}, err
	}
	if in.Motivo, err = motivoObrigatorio(in.Motivo); err != nil {
		return SuporteAberto{}, err
	}
	agora := s.Now()
	expira := agora.Add(DuracaoSuporte)
	if d.Expira.Before(expira) {
		expira = d.Expira
	}
	codigo := token.URL(32)
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		ligado, permitido, nome, situacao, err := condicoesDaEmpresa(ctx, tx, empresa)
		if err != nil {
			return err
		}
		switch {
		case !ligado:
			return apperr.Conflict("O acesso de suporte está desativado. Ative o recurso «" + RecursoSuporte + "» em Recursos.")
		case empresaFechada(situacao):
			return apperr.Conflict("A empresa está suspensa ou cancelada: não é possível abrir a conta dela.")
		case !permitido:
			return apperr.Conflict("A empresa não permite o acesso de suporte. Solicite a ativação em Configurações > Gerais.")
		}
		var usuario, loja uuid.UUID
		err = tx.QueryRow(ctx, `SELECT u.id, l.id FROM users u
			JOIN grupos_acesso g ON g.id = u.grupo_id
			JOIN user_lojas ul ON ul.user_id = u.id
			JOIN lojas l ON l.id = ul.loja_id
			WHERE u.tenant_id = $1 AND u.ativo AND l.ativo AND '*' = ANY (g.permissoes)
			ORDER BY u.created_at, u.id, l.id LIMIT 1`, empresa).Scan(&usuario, &loja)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.Conflict("A empresa não tem administrador ativo com uma loja ativa.")
		}
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `UPDATE plataforma_suporte_sessoes SET encerrada_em = $2, encerrada_por = 'novo acesso', token_hash = NULL, codigo_hash = NULL
			WHERE ator_id = $1 AND encerrada_em IS NULL AND expira_em > $2 RETURNING `+colunasSuporte, d.UserID, agora)
		if err != nil {
			return err
		}
		antigas, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (sessaoSuporte, error) { return lerSessaoSuporte(r) })
		if err != nil {
			return err
		}
		for _, a := range antigas {
			if err := s.auditarFimTx(ctx, tx, a, "novo acesso"); err != nil {
				return err
			}
		}
		x := sessaoSuporte{id: uuid.Must(uuid.NewV7()), empresa: empresa, ator: d.UserID, usuario: usuario, loja: loja, email: d.Email, nome: d.Nome, expira: expira}
		if _, err := tx.Exec(ctx, `INSERT INTO plataforma_suporte_sessoes (id, empresa_id, ator_id, ator_email, ator_nome, familia_id, usuario_id, loja_id, motivo,
			codigo_hash, codigo_ate, criada_em, expira_em, ip, navegador) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15)`,
			x.id, empresa, d.UserID, d.Email, d.Nome, d.Familia, usuario, loja, in.Motivo, token.HashHex(codigo), agora.Add(validadeCodigo), agora, expira,
			authctx.IP(ctx), authctx.UserAgent(ctx)); err != nil {
			return err
		}
		if err := s.auditarTx(ctx, tx, d, Acao{Nome: "empresa.suporte_abrir", AlvoTipo: "empresa", EmpresaID: empresa, AlvoNome: nome, Motivo: in.Motivo,
			Dados: map[string]any{"ate": expira}}); err != nil {
			return err
		}
		return audit.LogSysDados(ctx, tx, atorNaEmpresa(x), "suporte", x.id, "entrou", map[string]any{"motivo": in.Motivo, "ate": expira})
	})
	if err != nil {
		return SuporteAberto{}, err
	}
	return SuporteAberto{URL: strings.TrimRight(s.appURL, "/") + "/suporte-entrar#codigo=" + codigo, ExpiraEm: expira}, nil
}

// atorNaEmpresa é quem a auditoria da empresa mostra: o suporte, nunca o administrador cujo ponto de vista a sessão usa.
func atorNaEmpresa(x sessaoSuporte) authctx.Principal {
	return authctx.Principal{TenantID: x.empresa, Tipo: TipoSuporte, UserID: x.ator, LojaID: x.loja, Nome: nomeDoSuporte(x.nome)}
}

func nomeDoSuporte(nome string) string { return "Suporte Nitrous (" + nome + ")" }

// auditarFimTx registra a saída nas duas auditorias.
func (s *Service) auditarFimTx(ctx context.Context, tx pgx.Tx, x sessaoSuporte, por string) error {
	var nome string
	if err := tx.QueryRow(ctx, `SELECT nome FROM app_console_tenants() WHERE id = $1`, x.empresa).Scan(&nome); err != nil {
		return err
	}
	if err := s.auditarTx(ctx, tx, Dono{UserID: x.ator, Email: x.email}, Acao{Nome: "empresa.suporte_sair", AlvoTipo: "empresa", EmpresaID: x.empresa, AlvoNome: nome,
		Dados: map[string]any{"por": por}}); err != nil {
		return err
	}
	em := s.Now()
	if x.encerrada != nil {
		em = *x.encerrada
	}
	return audit.LogSysDados(ctx, tx, atorNaEmpresa(x), "suporte", x.id, "saiu", map[string]any{"por": por, "em": em})
}

// IniciarSuporte registra o fim dos acessos vencidos mesmo que ninguém peça mais nada com eles.
func (s *Service) IniciarSuporte(ctx context.Context) <-chan struct{} {
	return jobs.Periodica(ctx, jobs.Rotina{Rotulo: "console: fim dos acessos de suporte", AtrasoInicial: time.Minute, Intervalo: time.Minute}, s.EncerrarSuporteVencido)
}

// EncerrarSuporteVencido é uma rodada: encerra, com a hora do vencimento, o que passou do prazo. O histórico também chama antes de ler.
func (s *Service) EncerrarSuporteVencido(ctx context.Context) error {
	livre := authctx.With(ctx, authctx.Principal{})
	return s.db.SysTx(livre, func(tx pgx.Tx) error {
		rows, err := tx.Query(livre, `SELECT id FROM plataforma_suporte_sessoes WHERE encerrada_em IS NULL AND expira_em <= $1 ORDER BY expira_em LIMIT 200`, s.Now())
		if err != nil {
			return err
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
		if err != nil {
			return err
		}
		for _, id := range ids {
			if err := s.encerrarSuporte(livre, tx, id, "prazo"); err != nil {
				return err
			}
		}
		return nil
	})
}

// encerrarSuporte termina a sessão uma vez só (quem chega depois não repete a auditoria).
func (s *Service) encerrarSuporte(ctx context.Context, tx pgx.Tx, id uuid.UUID, por string) error {
	x, err := lerSessaoSuporte(tx.QueryRow(ctx, `UPDATE plataforma_suporte_sessoes SET encerrada_em = LEAST($2, expira_em), encerrada_por = $3, token_hash = NULL, codigo_hash = NULL
		WHERE id = $1 AND encerrada_em IS NULL RETURNING `+colunasSuporte, id, s.Now(), por))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return s.auditarFimTx(ctx, tx, x, por)
}

// motivoDoFim diz por que a sessão não vale mais; vazio = vale.
func (s *Service) motivoDoFim(ctx context.Context, tx pgx.Tx, x sessaoSuporte) (string, error) {
	agora := s.Now()
	if !agora.Before(x.expira) {
		return "prazo", nil
	}
	ligado, permitido, _, situacao, err := condicoesDaEmpresa(ctx, tx, x.empresa)
	if err != nil {
		return "", err
	}
	switch {
	case !ligado:
		return "recurso desativado", nil
	case !permitido:
		return "a empresa desativou a permissão", nil
	case empresaFechada(situacao):
		return "empresa suspensa", nil
	}
	var dono, viva, adm bool
	var email string
	err = tx.QueryRow(ctx, `SELECT u.email, u.ativo AND EXISTS (SELECT 1 FROM usuario_2fa t WHERE t.user_id = u.id AND t.ativada_em IS NOT NULL),
		EXISTS (SELECT 1 FROM refresh_tokens r WHERE r.user_id = u.id AND r.family_id = $2 AND r.expires_at > $3
			AND (r.revoked_at IS NULL OR r.revoked_at > statement_timestamp())),
		EXISTS (SELECT 1 FROM users a WHERE a.id = $4 AND a.tenant_id = $5 AND a.ativo)
		FROM users u WHERE u.id = $1`, x.ator, x.familia, agora, x.usuario, x.empresa).Scan(&email, &dono, &viva, &adm)
	if errors.Is(err, pgx.ErrNoRows) {
		return "conta do dono", nil
	}
	if err != nil {
		return "", err
	}
	switch {
	case !dono || !s.ehDono(email):
		return "conta do dono", nil
	case !viva:
		return "saída do console", nil
	case !adm:
		return "administrador desativado", nil
	}
	return "", nil
}

func suporteInvalido() error {
	return apperr.UnauthorizedCode(apperr.CodigoSessaoLegitima, apperr.MsgSessaoExpirada)
}

type SuporteEntrou struct {
	AccessToken string    `json:"access_token"`
	ExpiraEm    time.Time `json:"expira_em"`
	// a aba conta o prazo a partir disto: relógio errado no aparelho não encerra nem prolonga o acesso
	ValeSegundos int `json:"vale_segundos"`
}

// TrocarCodigo troca o código de uso único pelo token da sessão (público: o código é o segredo).
func (s *Service) TrocarCodigo(ctx context.Context, codigo string) (SuporteEntrou, error) {
	tk := PrefixoSuporte + token.URL(32)
	var out SuporteEntrou
	vale := false
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		x, err := lerSessaoSuporte(tx.QueryRow(ctx, `UPDATE plataforma_suporte_sessoes SET codigo_hash = NULL, token_hash = $2
			WHERE codigo_hash = $1 AND codigo_ate > $3 AND encerrada_em IS NULL RETURNING `+colunasSuporte, token.HashHex(codigo), token.HashHex(tk), s.Now()))
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		fim, err := s.motivoDoFim(ctx, tx, x)
		if err != nil {
			return err
		}
		// o link só vale de onde o dono o pediu: quem o copiar para outro lugar não entra (o código já foi gasto acima)
		if fim == "" && x.ip != authctx.IP(ctx) {
			fim = "link aberto de outro endereço"
		}
		if fim != "" {
			return s.encerrarSuporte(ctx, tx, x.id, fim)
		}
		vale, out = true, SuporteEntrou{AccessToken: tk, ExpiraEm: x.expira, ValeSegundos: int(x.expira.Sub(s.Now()).Seconds())}
		return nil
	})
	if err != nil {
		return SuporteEntrou{}, err
	}
	if !vale {
		return SuporteEntrou{}, apperr.NotFound("Acesso de suporte")
	}
	return out, nil
}

// VerificarSuporte autentica um token de suporte. É um Verifier do httpapi.
func (s *Service) VerificarSuporte(ctx context.Context, tk string) (authctx.Principal, error) {
	var x sessaoSuporte
	achou := false
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		var err error
		x, err = lerSessaoSuporte(tx.QueryRow(ctx, `SELECT `+colunasSuporte+` FROM plataforma_suporte_sessoes WHERE token_hash = $1`, token.HashHex(tk)))
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		fim, err := s.motivoDoFim(ctx, tx, x)
		if err != nil {
			return err
		}
		if fim != "" {
			return s.encerrarSuporte(ctx, tx, x.id, fim)
		}
		achou = x.encerrada == nil && x.ip == authctx.IP(ctx) // o token também só vale de onde o link foi pedido
		return nil
	})
	if err != nil {
		return authctx.Principal{}, err
	}
	if !achou {
		return authctx.Principal{}, suporteInvalido()
	}
	sessao := x.id
	p := authctx.Principal{Tipo: TipoSuporte, TenantID: x.empresa, UserID: x.usuario, LojasDe: x.usuario, LojaID: x.loja, TodasLojas: true,
		Nome: nomeDoSuporte(x.nome), Perms: []string{"*"}, Campos: camposDoSuporte,
		Suporte: &authctx.SessaoSuporte{ID: x.id, Ator: x.ator, Ate: x.expira, Registrar: func(ctx context.Context, operacao, caminho string) error {
			return s.registrarLeitura(ctx, sessao, operacao, caminho)
		}}}
	return acesso.Anexar(p), nil
}

func (s *Service) registrarLeitura(ctx context.Context, sessao uuid.UUID, operacao, caminho string) error {
	// ctx é o da requisição ainda sem principal: a gravação do registro não é a transação só de leitura do suporte
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO plataforma_suporte_leituras (id, sessao_id, lida_em, operacao, caminho) VALUES ($1,$2,$3,$4,$5)`,
			uuid.Must(uuid.NewV7()), sessao, s.Now(), operacao, caminho)
		return err
	})
	if err != nil {
		slog.ErrorContext(ctx, "console: registro da consulta do suporte", "err", err)
	}
	return err
}

// SairDoSuporte é o botão «Sair» da faixa.
func (s *Service) SairDoSuporte(ctx context.Context) error {
	p := authctx.Atual(ctx)
	if p.Suporte == nil {
		return naoEncontrado()
	}
	id := p.Suporte.ID
	// sem o principal de suporte no contexto: encerrar é a única gravação dele, feita pelo caminho da plataforma
	livre := authctx.With(ctx, authctx.Principal{})
	return s.db.SysTx(livre, func(tx pgx.Tx) error { return s.encerrarSuporte(livre, tx, id, "botão Sair") })
}

// ---------- O lado da empresa ----------

type ConfigSuporte struct {
	Disponivel bool            `json:"disponivel" doc:"O Nitrous oferece o acesso de suporte a esta empresa"`
	Permitido  bool            `json:"permitido"`
	Acessos    []AcessoSuporte `json:"acessos"`
}

type ConfigSuporteEntrada struct {
	Permitido bool `json:"permitido"`
}

func (s *Service) ConfigSuporte(ctx context.Context) (ConfigSuporte, error) {
	if err := perms.Require(ctx, "config.empresa"); err != nil {
		return ConfigSuporte{}, err
	}
	out := ConfigSuporte{Acessos: []AcessoSuporte{}}
	p := authctx.Atual(ctx)
	if p.Suporte == nil { // o próprio suporte só lê
		if err := s.EncerrarSuporteVencido(ctx); err != nil {
			return out, err
		}
	}
	if err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		var err error
		out.Disponivel, err = recursoSuporteLigado(ctx, tx, p.TenantID)
		return err
	}); err != nil {
		return ConfigSuporte{}, err
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `SELECT suporte_permitido FROM tenant_config WHERE tenant_id = app_tenant()`).Scan(&out.Permitido)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT id, quem, motivo, criada_em, expira_em, encerrada_em, consultas FROM app_suporte_acessos()`)
		if err != nil {
			return err
		}
		out.Acessos, err = lerAcessos(rows)
		return err
	})
	return out, err
}

// SalvarConfigSuporte liga ou desliga a permissão. Só uma pessoa da empresa (nunca chave de API nem o próprio suporte).
func (s *Service) SalvarConfigSuporte(ctx context.Context, in ConfigSuporteEntrada) (ConfigSuporte, error) {
	if err := perms.Require(ctx, "config.empresa"); err != nil {
		return ConfigSuporte{}, err
	}
	p := authctx.Atual(ctx)
	if p.Tipo != "usuario" {
		return ConfigSuporte{}, apperr.Forbidden("Somente um usuário da empresa pode alterar o acesso de suporte.")
	}
	antes, err := s.ConfigSuporte(ctx)
	if err != nil {
		return ConfigSuporte{}, err
	}
	if in.Permitido && !antes.Disponivel {
		return ConfigSuporte{}, apperr.Conflict("O acesso de suporte não está disponível para esta empresa.")
	}
	if antes.Permitido != in.Permitido {
		if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `INSERT INTO tenant_config (tenant_id, suporte_permitido) VALUES (app_tenant(), $1)
				ON CONFLICT (tenant_id) DO UPDATE SET suporte_permitido = EXCLUDED.suporte_permitido`, in.Permitido); err != nil {
				return err
			}
			acao := "bloqueado"
			if in.Permitido {
				acao = "permitido"
			}
			return audit.Log(ctx, tx, "suporte", p.TenantID, acao, nil)
		}); err != nil {
			return ConfigSuporte{}, err
		}
	}
	return s.ConfigSuporte(ctx)
}

// TemPrefixoSuporte diz se o bearer é de um acesso de suporte.
func TemPrefixoSuporte(tk string) bool { return strings.HasPrefix(tk, PrefixoSuporte) }

// SuporteRecusado é a resposta do que não aceita acesso de suporte (o MCP inteiro).
func SuporteRecusado() error {
	return apperr.ForbiddenCode(httpapi.CodigoSuporte, "O acesso de suporte não usa o MCP.")
}
