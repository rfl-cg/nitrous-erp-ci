package iam

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/acesso/casar"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/seguranca"
)

// PERM-25 · delegação temporária (permissoes-v2.md §18). Só vale na empresa com acesso_config.modo {"delegacao":"ativo"}; fora disso a
// consulta de sessão não lê nada e a API recusa criar. Vale só para a sessão de tela e de API do próprio delegado (usuário logado): chave de API
// e OAuth/MCP nunca herdam delegação (o agente não decide por ninguém, §12.7 item 6).

const moduloDelegacao = "delegacao"

// naoDelegaveis (§18 item 5): quem administra grupos e acessos, as chaves de API e a emergência nunca passam adiante. Uma ação que cobre
// alguma delas (como «*» ou «config.*») também não pode ser delegada: a lista precisa nomear o que passa.
var naoDelegaveis = []string{"config.grupos", "config.chaves_api", "config.acesso", "config.emergencia"}

func tocaNaoDelegavel(acao string) bool {
	for _, n := range naoDelegaveis {
		if casar.Concessao(acao, n) || strings.HasPrefix(acao, n+".") {
			return true
		}
	}
	return false
}

// DelegacaoAcessoIn é o pedido de nova delegação.
type DelegacaoAcessoIn struct {
	DeUsuarioID   *uuid.UUID        `json:"de_usuario_id,omitempty" required:"false" doc:"Delegante. Vazio: o próprio usuário. Outro usuário exige config.grupos"`
	ParaUsuarioID uuid.UUID         `json:"para_usuario_id" doc:"Quem recebe"`
	Acoes         []string          `json:"acoes" minItems:"1" maxItems:"50" doc:"Ações delegadas (aceita curinga «vendas.*»), todas dentro do que o delegante tem"`
	Motivo        string            `json:"motivo" minLength:"3" maxLength:"300"`
	Inicio        *time.Time        `json:"inicio,omitempty" required:"false" doc:"Padrão: agora"`
	Fim           time.Time         `json:"fim" doc:"No máximo 30 dias depois do início"`
	Limites       map[string]string `json:"limites,omitempty" required:"false" doc:"Limites próprios desta delegação (chave do catálogo de limites → valor), nunca mais folgados que os do delegante"`
}

// DelegacaoAcesso é uma delegação.
type DelegacaoAcesso struct {
	ID          uuid.UUID         `json:"id"`
	DeID        uuid.UUID         `json:"de_usuario_id"`
	DeNome      string            `json:"de_nome"`
	ParaID      uuid.UUID         `json:"para_usuario_id"`
	ParaNome    string            `json:"para_nome"`
	Acoes       []string          `json:"acoes"`
	Motivo      string            `json:"motivo"`
	Inicio      time.Time         `json:"inicio"`
	Fim         time.Time         `json:"fim"`
	Estado      string            `json:"estado" enum:"agendada,vigente,encerrada,revogada"`
	CriadaEm    time.Time         `json:"criada_em"`
	RevogadaEm  *time.Time        `json:"revogada_em,omitempty" required:"false"`
	CriadaPorID uuid.UUID         `json:"criada_por"`
	Limites     map[string]string `json:"limites" doc:"Limites próprios da delegação; vazio: os do delegante"`
}

// DelegacaoFaixa é o que a tela mostra de uma delegação em vigor: «você está atendendo também pela carteira de João até 15/01».
type DelegacaoFaixa struct {
	ID     uuid.UUID `json:"id"`
	DeNome string    `json:"de_nome"`
	Fim    time.Time `json:"fim"`
}

func (s *Service) delegacaoLigada(ctx context.Context) error {
	if acesso.ModoEm(authctx.Atual(ctx).AcessoModos, moduloDelegacao) != acesso.ModoAtivo {
		return apperr.Conflict("A delegação de acesso não está ativada nesta empresa.")
	}
	return nil
}

func (s *Service) souPessoa(ctx context.Context) (authctx.Principal, error) {
	p, ok := authctx.From(ctx)
	if !ok {
		return p, apperr.Unauthorized(acesso.MsgSemLogin)
	}
	if p.Tipo != "usuario" || p.UserID == uuid.Nil {
		return p, apperr.Forbidden("Somente um usuário conectado pode delegar acesso: chaves de API e agentes não delegam.")
	}
	return p, nil
}

// autoridadeDe devolve o que a pessoa tem agora por conta própria (grupo, camadas e ajustes; nunca o que recebeu por delegação) e as
// negações. ok=false quando a pessoa não existe mais ou foi desativada: a delegação dela morre.
func (s *Service) autoridadeDe(ctx context.Context, q consultador, uid uuid.UUID) (perms, nega []string, ok bool, err error) {
	u, e := s.carregar(ctx, q, "u.id = $1", uid)
	if errors.Is(e, pgx.ErrNoRows) {
		return nil, nil, false, nil
	}
	if e != nil {
		return nil, nil, false, e
	}
	if !u.ativo {
		return nil, nil, false, nil
	}
	if u.acessoModos != nil {
		proj, e := acesso.ProjecaoDaPessoa(ctx, q, u.tenantID, u.id, u.politicaVersao, u.acessoVersao, u.acessoModos, u.perms, s.Now())
		if e != nil {
			return nil, nil, false, e
		}
		return proj.Perms, proj.Nega, true, nil
	}
	return u.perms, nil, true, nil
}

// moduloAtivo diz se o módulo da ação delegada está em «ativo» na empresa (PERM-25, §18 item 2): só assim o escopo e os limites do delegante valem
// sobre a ação. Em compatível ou sombra a regra de hoje depende das permissões de quem executa, e a delegação daria mais do que o delegante tem.
func moduloAtivo(modos map[string]string, acao string) bool {
	return acesso.ModoEm(modos, acesso.ModuloDe(acesso.Acao(acao))) == acesso.ModoAtivo
}

// lojasContidas diz se todas as lojas ativas de quem recebe são também do delegante (a delegação não leva o delegante a uma loja que ele não tem).
func lojasContidas(ctx context.Context, q consultador, para, de uuid.UUID) (bool, error) {
	var ok bool
	err := q.QueryRow(ctx, `SELECT NOT EXISTS (SELECT 1 FROM user_lojas ul JOIN lojas l ON l.id = ul.loja_id WHERE ul.user_id = $1 AND l.ativo
		AND NOT EXISTS (SELECT 1 FROM user_lojas d WHERE d.user_id = $2 AND d.loja_id = ul.loja_id))`, para, de).Scan(&ok)
	return ok, err
}

func cobreAcao(perms, nega []string, acao string) bool {
	if !slices.ContainsFunc(perms, func(g string) bool { return casar.Concessao(g, acao) }) {
		return false
	}
	// quem concede um curinga concede tudo o que ele cobre: as negações do delegante também valem para a delegação
	return !slices.ContainsFunc(nega, func(k string) bool { return casar.Concessao(acao, k) })
}

// herdarImpressao anota, para cada «.ver» recebido, se este delegante imprime o recurso («.imprimir» não é concessão: PERM-18b).
func herdarImpressao(impressao map[string]bool, vale, negaDe []string) {
	for _, m := range acesso.Catalogo() {
		for _, a := range m.Acoes {
			chave := string(a.Chave)
			recurso, ok := strings.CutSuffix(chave, ".imprimir")
			if !ok || !slices.ContainsFunc(vale, func(g string) bool { return casar.Concessao(g, recurso+".ver") }) {
				continue
			}
			impressao[chave] = impressao[chave] || !slices.Contains(negaDe, chave)
		}
	}
}

// comDelegacoes (P7) acrescenta à sessão o que a pessoa recebeu por delegação vigente, reavaliando a autoridade do delegante a cada
// requisição: o delegante que perdeu a permissão (ou foi desativado) tira a ação do delegado na hora; delegação recebida não se delega
// (a autoridade do delegante é só a própria). Só empresa com o módulo ativo paga a consulta.
func (s *Service) comDelegacoes(ctx context.Context, q consultador, u *usuarioSessao) error {
	if acesso.ModoEm(u.acessoModos, moduloDelegacao) != acesso.ModoAtivo {
		return nil
	}
	var raw []byte
	if err := q.QueryRow(ctx, `SELECT coalesce(jsonb_agg(jsonb_build_object('id', id, 'de', de_usuario_id, 'nome', de_nome, 'acoes', acoes, 'fim', fim, 'limites', limites)), '[]'::jsonb)
		FROM app_delegacoes_vigentes($1, $2)`, u.id, s.Now()).Scan(&raw); err != nil {
		return err
	}
	var linhas []struct {
		ID      uuid.UUID         `json:"id"`
		De      uuid.UUID         `json:"de"`
		Nome    string            `json:"nome"`
		Acoes   []string          `json:"acoes"`
		Fim     time.Time         `json:"fim"`
		Limites map[string]string `json:"limites"`
	}
	if err := json.Unmarshal(raw, &linhas); err != nil || len(linhas) == 0 {
		return err
	}
	type autor struct {
		perms, nega []string
		ok          bool
	}
	porDe := map[uuid.UUID]autor{}
	d := &authctx.Delegacao{Proprias: u.perms}
	var novas []string
	impressao := map[string]bool{} // «.imprimir» das ações recebidas: true = algum delegante pode imprimir
	for _, l := range linhas {
		a, visto := porDe[l.De]
		if !visto {
			p, n, ok, err := s.autoridadeDe(ctx, q, l.De)
			if err != nil {
				return err
			}
			a = autor{p, n, ok}
			porDe[l.De] = a
		}
		if !a.ok {
			continue
		}
		if dentro, err := lojasContidas(ctx, q, u.id, l.De); err != nil {
			return err
		} else if !dentro {
			continue // o delegado passou a ter loja que o delegante não tem: a delegação não vale
		}
		var vale []string
		for _, ac := range l.Acoes {
			if !tocaNaoDelegavel(ac) && moduloAtivo(u.acessoModos, ac) && cobreAcao(a.perms, a.nega, ac) {
				vale = append(vale, ac)
			}
		}
		if len(vale) == 0 {
			continue
		}
		d.Vigentes = append(d.Vigentes, authctx.DelegacaoVigente{ID: l.ID, DeID: l.De, DeNome: l.Nome, Fim: l.Fim, Acoes: vale, PermsDe: a.perms, Limites: l.Limites})
		novas = append(novas, vale...)
		herdarImpressao(impressao, vale, a.nega)
	}
	if len(d.Vigentes) == 0 {
		return nil
	}
	// PERM-25: ler por delegação não dá mais que o delegante. Quem já lê por conta própria segue a própria regra.
	var herdadas []string
	for chave, pode := range impressao {
		if !pode && !cobreAcao(u.perms, u.permsNega, strings.TrimSuffix(chave, ".imprimir")+".ver") {
			herdadas = append(herdadas, chave)
		}
	}
	if len(herdadas) > 0 {
		u.permsNega = authctx.Negacoes(u.permsNega, herdadas...)
	}
	u.perms = append(slices.Clone(u.perms), novas...)
	u.delegacao = d
	return nil
}

func estadoDelegacao(agora, inicio, fim time.Time, revogada *time.Time) string {
	switch {
	case revogada != nil:
		return "revogada"
	case !agora.Before(fim):
		return "encerrada"
	case agora.Before(inicio):
		return "agendada"
	}
	return "vigente"
}

const colunasDelegacao = `d.id, d.de_usuario_id, ud.nome, d.para_usuario_id, up.nome, d.acoes, d.motivo, d.inicio, d.fim, d.criada_em, d.revogada_em, d.criada_por, d.limites`
const origemDelegacao = ` FROM delegacoes d JOIN users ud ON ud.id = d.de_usuario_id JOIN users up ON up.id = d.para_usuario_id`

func lerDelegacao(row pgx.Row, agora time.Time) (DelegacaoAcesso, error) {
	var d DelegacaoAcesso
	err := row.Scan(&d.ID, &d.DeID, &d.DeNome, &d.ParaID, &d.ParaNome, &d.Acoes, &d.Motivo, &d.Inicio, &d.Fim, &d.CriadaEm, &d.RevogadaEm, &d.CriadaPorID, &d.Limites)
	d.Estado = estadoDelegacao(agora, d.Inicio, d.Fim, d.RevogadaEm)
	return d, err
}

// CriarDelegacao cria a delegação. Quem cria: o próprio delegante (para o que tem) ou quem administra grupos (config.grupos).
func (s *Service) CriarDelegacao(ctx context.Context, in DelegacaoAcessoIn) (DelegacaoAcesso, error) {
	p, err := s.souPessoa(ctx)
	if err != nil {
		return DelegacaoAcesso{}, err
	}
	if err := s.delegacaoLigada(ctx); err != nil {
		return DelegacaoAcesso{}, err
	}
	de := p.UserID
	if in.DeUsuarioID != nil && *in.DeUsuarioID != p.UserID {
		if err := acesso.ExigirQualquer(ctx, "config.grupos"); err != nil {
			return DelegacaoAcesso{}, err
		}
		de = *in.DeUsuarioID
	}
	agora := s.Now()
	inicio := agora
	if in.Inicio != nil {
		inicio = *in.Inicio
	}
	campos := apperr.Fields{}
	if inicio.Before(agora.Add(-5 * time.Minute)) {
		campos["inicio"] = "O início não pode estar no passado."
	}
	if !in.Fim.After(inicio) {
		campos["fim"] = "O fim precisa ser depois do início."
	} else if in.Fim.Sub(inicio) > 30*24*time.Hour {
		campos["fim"] = "A delegação pode durar no máximo 30 dias; para continuar, crie outra."
	}
	if de == in.ParaUsuarioID {
		campos["para_usuario_id"] = "Escolha outra pessoa."
	} else if in.ParaUsuarioID == p.UserID {
		// quem administra pode delegar em nome de outra pessoa, mas não para si mesmo: seria herdar tudo o que ela tem
		campos["para_usuario_id"] = "Você não pode delegar a si mesmo o acesso de outra pessoa."
	}
	motivo := strings.TrimSpace(in.Motivo)
	if len([]rune(motivo)) < 3 {
		campos["motivo"] = "Informe o motivo."
	}
	acoes := make([]string, 0, len(in.Acoes))
	for _, a := range in.Acoes {
		a = strings.TrimSpace(a)
		switch {
		case a == "" || len(a) > 100 || strings.ContainsAny(a, " ,;|"):
			campos["acoes"] = "Ação inválida."
		case tocaNaoDelegavel(a):
			campos["acoes"] = "Administração de grupos e acessos, chaves de API e emergência não podem ser delegadas: " + a
		case !slices.Contains(acoes, a):
			acoes = append(acoes, a)
		}
	}
	if len(acoes) == 0 && campos["acoes"] == "" {
		campos["acoes"] = "Escolha ao menos uma ação."
	}
	if len(campos) > 0 {
		return DelegacaoAcesso{}, apperr.Invalid(campos)
	}
	var out DelegacaoAcesso
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := db.ConferirIds(ctx, tx, apperr.Fields{}, "para_usuario_id", db.Usuarios, db.MsgRegistroInexistente, in.ParaUsuarioID); err != nil {
			return err
		}
		if err := db.ConferirIds(ctx, tx, apperr.Fields{}, "de_usuario_id", db.Usuarios, db.MsgRegistroInexistente, de); err != nil {
			return err
		}
		perms, nega, ok, err := s.autoridadeDe(ctx, tx, de)
		if err != nil {
			return err
		}
		if !ok {
			return apperr.Invalid(map[string]string{"de_usuario_id": "Essa pessoa não está ativa."})
		}
		for _, a := range acoes {
			if !cobreAcao(perms, nega, a) {
				return apperr.Invalid(map[string]string{"acoes": "O delegante não possui a permissão a delegar: " + a})
			}
			if !moduloAtivo(authctx.Atual(ctx).AcessoModos, a) {
				return apperr.Invalid(map[string]string{"acoes": "A empresa não ativou o novo controle de acesso no módulo desta ação; sem ele a delegação concederia mais do que o delegante possui: " + a})
			}
		}
		if dentro, err := lojasContidas(ctx, tx, in.ParaUsuarioID, de); err != nil {
			return err
		} else if !dentro {
			return apperr.Invalid(map[string]string{"para_usuario_id": "Quem recebe atende lojas às quais o delegante não tem acesso; a delegação é válida apenas para quem atende somente lojas do delegante."})
		}
		limites, err := s.limitesDaDelegacao(ctx, tx, de, acoes, in.Limites)
		if err != nil {
			return err
		}
		id := uuid.Must(uuid.NewV7())
		if _, err := tx.Exec(ctx, `INSERT INTO delegacoes(id, tenant_id, de_usuario_id, para_usuario_id, acoes, motivo, inicio, fim, criada_por, limites) VALUES ($1, app_tenant(), $2, $3, $4, $5, $6, $7, $8, $9)`,
			id, de, in.ParaUsuarioID, acoes, motivo, inicio, in.Fim, p.UserID, limites); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "delegacao", id, "delegacao_criada", map[string]any{"de": de, "para": in.ParaUsuarioID, "acoes": acoes, "inicio": inicio, "fim": in.Fim, "limites": limites}); err != nil {
			return err
		}
		if _, err := seguranca.Registrar(ctx, tx, seguranca.Alerta{Tipo: seguranca.DelegacaoCriada, Chave: "delegacao:" + id.String() + ":criada", UserID: in.ParaUsuarioID,
			Titulo: "Delegação de acesso criada", Texto: "De " + s.nomeDe(ctx, tx, de) + " para " + s.nomeDe(ctx, tx, in.ParaUsuarioID) + ", até " + in.Fim.In(s.loc).Format("02/01 15:04") + ". Motivo: " + motivo,
			Tambem: []uuid.UUID{de, in.ParaUsuarioID}}); err != nil {
			return err
		}
		out, err = lerDelegacao(tx.QueryRow(ctx, `SELECT `+colunasDelegacao+origemDelegacao+` WHERE d.id = $1`, id), agora)
		return err
	})
	return out, err
}

func (s *Service) nomeDe(ctx context.Context, tx pgx.Tx, id uuid.UUID) string {
	n, _, _ := db.NomeDe(ctx, tx, "users", id)
	return n
}

// ListarDelegacoes devolve as da própria pessoa (as que deu e as que recebeu); com todas, as da empresa (config.grupos).
func (s *Service) ListarDelegacoes(ctx context.Context, todas bool) ([]DelegacaoAcesso, error) {
	p, err := s.souPessoa(ctx)
	if err != nil {
		return nil, err
	}
	if todas {
		if err := acesso.ExigirQualquer(ctx, "config.grupos"); err != nil {
			return nil, err
		}
	}
	agora := s.Now()
	out := []DelegacaoAcesso{}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		sql := `SELECT ` + colunasDelegacao + origemDelegacao + ` WHERE (d.de_usuario_id = $1 OR d.para_usuario_id = $1 OR $2) ORDER BY d.fim DESC, d.id LIMIT 200`
		rows, err := tx.Query(ctx, sql, p.UserID, todas)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (DelegacaoAcesso, error) { return lerDelegacao(r, agora) })
		return err
	})
	return out, err
}

// RevogarDelegacao encerra a delegação na hora: o delegante, quem a criou ou quem administra grupos.
func (s *Service) RevogarDelegacao(ctx context.Context, id uuid.UUID) error {
	p, err := s.souPessoa(ctx)
	if err != nil {
		return err
	}
	admin := acesso.Pode(ctx, acaoAdministrarGrupo)
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		var de, para, por uuid.UUID
		err := tx.QueryRow(ctx, `SELECT de_usuario_id, para_usuario_id, criada_por FROM delegacoes WHERE id = $1 AND revogada_em IS NULL AND fim > now() FOR UPDATE`, id).Scan(&de, &para, &por)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound("Delegação")
		}
		if err != nil {
			return err
		}
		if !admin && p.UserID != de && p.UserID != por {
			return apperr.SemPermissao()
		}
		if _, err := tx.Exec(ctx, `UPDATE delegacoes SET revogada_em = now(), revogada_por = $2 WHERE id = $1`, id, p.UserID); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "delegacao", id, "delegacao_revogada", map[string]any{"de": de, "para": para}); err != nil {
			return err
		}
		_, err = seguranca.Registrar(ctx, tx, seguranca.Alerta{Tipo: seguranca.DelegacaoRevogada, Chave: "delegacao:" + id.String() + ":revogada", UserID: para,
			Titulo: "Delegação de acesso revogada", Texto: "A delegação de " + s.nomeDe(ctx, tx, de) + " para " + s.nomeDe(ctx, tx, para) + " foi encerrada por " + p.Nome + ".",
			Tambem: []uuid.UUID{de, para}})
		return err
	})
}

// FaixasDelegacao são as delegações em vigor da própria sessão, para a faixa da tela.
func faixasDelegacao(p authctx.Principal) []DelegacaoFaixa {
	if p.Delegacao == nil {
		return nil
	}
	out := make([]DelegacaoFaixa, 0, len(p.Delegacao.Vigentes))
	for _, v := range p.Delegacao.Vigentes {
		out = append(out, DelegacaoFaixa{ID: v.ID, DeNome: v.DeNome, Fim: v.Fim})
	}
	return out
}

// PessoaDelegacao é quem pode receber uma delegação (as pessoas ativas da empresa).
type PessoaDelegacao struct {
	ID   uuid.UUID `json:"id"`
	Nome string    `json:"nome" maxLength:"150"`
}

// PessoasParaDelegar lista as pessoas ativas da empresa, menos a própria, para escolher quem recebe.
func (s *Service) PessoasParaDelegar(ctx context.Context) ([]PessoaDelegacao, error) {
	p, err := s.souPessoa(ctx)
	if err != nil {
		return nil, err
	}
	out := []PessoaDelegacao{}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id, nome FROM users WHERE ativo AND id <> $1 ORDER BY lower(nome) LIMIT 500`, p.UserID)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, pgx.RowToStructByPos[PessoaDelegacao])
		return err
	})
	return out, err
}
