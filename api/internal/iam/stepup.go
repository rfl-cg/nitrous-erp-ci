package iam

import (
	"bytes"
	"context"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/token"
)

// PERM-19 (permissoes-v2.md §14): desafios e provas da confirmação reforçada. A decisão de pedir (modo, configuração, tipo de principal)
// fica em platform/acesso/stepup.go; aqui moram o desafio vinculado à ação, a conferência do segundo fator e a prova de uso único.
// Reaproveita a confirmação de senha da troca de senha (confirmarSenhaAtual), o código do aplicativo (conferirCodigo, com recuperação) e
// o código enviado por WhatsApp/e-mail (conferirCodigoDaConta): os mesmos limitadores por pessoa de ConfirmarIdentidade.
const (
	// stepupDesafioTTL: quanto tempo a pessoa tem para provar. stepupProvaTTL: quanto a prova espera pela repetição da requisição.
	stepupDesafioTTL = 5 * time.Minute
	stepupProvaTTL   = 5 * time.Minute
	// stepupMaxTentativas: erros de código num mesmo desafio antes de ele morrer (a pessoa refaz a ação e ganha outro).
	stepupMaxTentativas = 5

	// PrefixoProva abre a prova opaca («nsp_…») que a tela devolve no cabeçalho X-Prova-Acesso.
	PrefixoProva = "nsp_"
)

// SegundaPessoa confere o código de gerente de OUTRA pessoa (vendas.Service.ConferirCodigoGerente). É o método «segunda_pessoa» para quem
// está na tela; o app liga na montagem. Sem ele o método não fica disponível.
type SegundaPessoa interface {
	ConferirCodigoGerente(ctx context.Context, codigo string) (string, error)
}

// ComSegundaPessoa liga o método «segunda_pessoa» da confirmação reforçada.
func (s *Service) ComSegundaPessoa(x SegundaPessoa) { s.segundaPessoa = x }

// ConfigConfirmacao lê as ações com confirmação ligada da empresa do principal do contexto (acesso.Confirmador).
func (s *Service) ConfigConfirmacao(ctx context.Context) (map[string]acesso.ConfigConfirmacao, error) {
	out := map[string]acesso.ConfigConfirmacao{}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT acao, metodo, janela_min FROM acoes_confirmacao`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var a string
			var c acesso.ConfigConfirmacao
			if err := rows.Scan(&a, &c.Metodo, &c.JanelaMin); err != nil {
				return err
			}
			out[a] = c
		}
		return rows.Err()
	})
	return out, err
}

// metodosDisponiveis são os métodos com que ESTA pessoa pode provar a ação configurada: o configurado e os mais fortes que ela tem
// (senha < código enviado < aplicativo). Sem segundo fator ligado, uma ação que pede código ou aplicativo não tem método: a tela manda a pessoa
// ligar a verificação em duas etapas (não há rebaixamento para a senha). «segunda_pessoa» só aceita o código de gerente de outra pessoa.
func (s *Service) metodosDisponiveis(ctx context.Context, tx pgx.Tx, uid uuid.UUID, configurado string) ([]string, error) {
	if configurado == acesso.MetodoSegundaPessoa {
		if s.segundaPessoa == nil {
			return nil, nil
		}
		return []string{acesso.MetodoSegundaPessoa}, nil
	}
	var app, enviado bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM usuario_2fa WHERE user_id = $1 AND ativada_em IS NOT NULL),
		EXISTS (SELECT 1 FROM usuario_celular WHERE user_id = $1 AND codigo_2fa_em IS NOT NULL)`, uid).Scan(&app, &enviado); err != nil {
		return nil, err
	}
	var out []string
	piso := acesso.Forca(configurado)
	for _, m := range []string{acesso.MetodoSenha, acesso.MetodoCodigo, acesso.MetodoApp} {
		if acesso.Forca(m) < piso {
			continue
		}
		if m == acesso.MetodoApp && !app || m == acesso.MetodoCodigo && !enviado {
			continue
		}
		out = append(out, m)
	}
	return out, nil
}

type desafioLinha struct {
	id             uuid.UUID
	usuario        uuid.UUID
	familia        uuid.UUID
	acao           string
	recurso        uuid.UUID
	args           []byte
	metodo         string
	provado, usado bool
	vivo           bool
	tentativas     int
}

const colunasDesafio = `id, usuario_id, familia_sessao, acao, COALESCE(recurso_id, '00000000-0000-0000-0000-000000000000'::uuid), args_hash, metodo,
	provado_em IS NOT NULL, usado_em IS NOT NULL, expira_em > now(), tentativas`

func lerDesafio(r pgx.Row) (desafioLinha, error) {
	var d desafioLinha
	err := r.Scan(&d.id, &d.usuario, &d.familia, &d.acao, &d.recurso, &d.args, &d.metodo, &d.provado, &d.usado, &d.vivo, &d.tentativas)
	return d, err
}

// ConferirConfirmacao implementa acesso.Confirmador: aceita a prova (e a consome, uma única vez) ou abre um desafio novo e devolve
// *acesso.ErroConfirmacao. A prova só vale para o mesmo usuário, a mesma sessão, a mesma ação, o mesmo alvo e os mesmos argumentos;
// qualquer diferença a queima e pede outra. Vencida ou já usada: pede outra.
func (s *Service) ConferirConfirmacao(ctx context.Context, e acesso.Exigencia) error {
	p := authctx.Atual(ctx)
	var pedir *acesso.ErroConfirmacao
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		pedir = nil
		motivo := ""
		if e.Prova != "" {
			d, err := lerDesafio(tx.QueryRow(ctx, `SELECT `+colunasDesafio+` FROM stepup_desafios WHERE prova_hash = $1 FOR UPDATE`, token.Hash(e.Prova)))
			switch {
			case err == pgx.ErrNoRows:
				motivo = "A confirmação não vale mais."
			case err != nil:
				return err
			case d.usado:
				motivo = "Esta confirmação já foi usada: confirme de novo."
			case !d.vivo || !d.provado:
				motivo = "A confirmação expirou: confirme de novo."
			default:
				casa := d.usuario == p.UserID && d.familia == p.FamiliaSessao && d.acao == string(e.Acao) && d.recurso == e.RecursoID && bytes.Equal(d.args, e.ArgsHash)
				// a prova apresentada fora do que foi confirmado é queimada: quem a roubou não tenta de novo com outro alvo
				if _, err := tx.Exec(ctx, `UPDATE stepup_desafios SET usado_em = now() WHERE id = $1`, d.id); err != nil {
					return err
				}
				if casa {
					return nil
				}
				motivo = "A confirmação não vale para esta ação: confirme de novo."
			}
		}
		if e.Config.JanelaMin > 0 {
			var dentro bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM stepup_desafios WHERE usuario_id = $1 AND familia_sessao = $2 AND acao = $3
				AND usado_em > now() - make_interval(mins => $4))`, p.UserID, p.FamiliaSessao, string(e.Acao), e.Config.JanelaMin).Scan(&dentro); err != nil {
				return err
			}
			if dentro {
				return nil
			}
		}
		metodos, err := s.metodosDisponiveis(ctx, tx, p.UserID, e.Config.Metodo)
		if err != nil {
			return err
		}
		if motivo == "" {
			motivo = "Esta ação pede a sua confirmação."
		}
		var id uuid.UUID
		// o mesmo pedido repetido reaproveita o desafio que ainda espera resposta (nada de encher a tabela)
		err = tx.QueryRow(ctx, `SELECT id FROM stepup_desafios WHERE usuario_id = $1 AND familia_sessao = $2 AND acao = $3
			AND recurso_id IS NOT DISTINCT FROM $4 AND args_hash IS NOT DISTINCT FROM $5 AND provado_em IS NULL AND expira_em > now() AND tentativas < $6
			ORDER BY criado_em DESC LIMIT 1`, p.UserID, p.FamiliaSessao, string(e.Acao), nuloSeVazio(e.RecursoID), e.ArgsHash, stepupMaxTentativas).Scan(&id)
		if err == pgx.ErrNoRows {
			id = uuid.Must(uuid.NewV7())
			if _, err = tx.Exec(ctx, `INSERT INTO stepup_desafios (id, usuario_id, familia_sessao, acao, recurso_id, args_hash, metodo, janela_min, expira_em)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, now() + make_interval(secs => $9))`,
				id, p.UserID, p.FamiliaSessao, string(e.Acao), nuloSeVazio(e.RecursoID), e.ArgsHash, e.Config.Metodo, e.Config.JanelaMin, stepupDesafioTTL.Seconds()); err != nil {
				return err
			}
			// limpeza oportunista dos vencidos de ontem (a tabela é de consulta rápida, não histórico: o histórico é o audit_log)
			if _, err = tx.Exec(ctx, `DELETE FROM stepup_desafios WHERE expira_em < now() - interval '1 day'`); err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
		pedir = &acesso.ErroConfirmacao{Desafio: id, Acao: e.Acao, Metodos: metodos, ValidadeS: int(stepupDesafioTTL.Seconds()), Msg: motivo}
		return nil
	})
	if err != nil {
		return err
	}
	if pedir != nil {
		return pedir
	}
	return nil
}

func nuloSeVazio(id uuid.UUID) *uuid.UUID {
	if id == uuid.Nil {
		return nil
	}
	return &id
}

// ConfirmarDesafioInput é o corpo de POST /auth/confirmar.
type ConfirmarDesafioInput struct {
	DesafioID uuid.UUID `json:"desafio_id" doc:"O desafio devolvido pelo 403 confirmacao-necessaria"`
	Metodo    string    `json:"metodo,omitempty" enum:"senha,codigo,app,segunda_pessoa" doc:"Como a pessoa prova; vazio = o primeiro método disponível"`
	Senha     string    `json:"senha,omitempty" maxLength:"256" doc:"A senha atual (método senha)"`
	Codigo    string    `json:"codigo,omitempty" maxLength:"64" doc:"O código do aplicativo, o enviado ou o código de gerente de outra pessoa"`
}

// ConfirmarDesafioOut é a prova que a tela repete no cabeçalho X-Prova-Acesso (uso único; vale poucos minutos).
type ConfirmarDesafioOut struct {
	Prova    string    `json:"prova" doc:"Valor opaco do cabeçalho X-Prova-Acesso"`
	ExpiraEm time.Time `json:"expira_em"`
}

// ConfirmarDesafio confere o segundo fator do desafio e entrega a prova. O erro de código errado conta no desafio (cinco e ele morre) além
// do bloqueio por pessoa que a verificação em duas etapas já tem.
func (s *Service) ConfirmarDesafio(ctx context.Context, in ConfirmarDesafioInput) (ConfirmarDesafioOut, error) {
	p, err := s.souUsuario(ctx)
	if err != nil {
		return ConfirmarDesafioOut{}, err
	}
	var d desafioLinha
	var metodos []string
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var e error
		if d, e = lerDesafio(tx.QueryRow(ctx, `SELECT `+colunasDesafio+` FROM stepup_desafios WHERE id = $1 AND usuario_id = $2 AND familia_sessao = $3`, in.DesafioID, p.UserID, p.FamiliaSessao)); e != nil {
			if e == pgx.ErrNoRows {
				return apperr.ConflictCode("desafio-expirado", "Esta confirmação expirou. Repita a ação para pedir outra.")
			}
			return e
		}
		if !d.vivo || d.provado || d.usado || d.tentativas >= stepupMaxTentativas {
			return apperr.ConflictCode("desafio-expirado", "Esta confirmação expirou. Repita a ação para pedir outra.")
		}
		metodos, e = s.metodosDisponiveis(ctx, tx, p.UserID, d.metodo)
		return e
	}); err != nil {
		return ConfirmarDesafioOut{}, err
	}
	metodo := in.Metodo
	if metodo == "" && len(metodos) > 0 {
		metodo = metodos[0]
	}
	if metodo == "" || !contem(metodos, metodo) {
		return ConfirmarDesafioOut{}, apperr.InvalidMsg("Este método de confirmação não está disponível para você. Ligue a verificação em duas etapas no menu da sua conta.")
	}
	if verr := s.provarMetodo(ctx, p, metodo, in); verr != nil {
		// a tentativa errada fica no desafio mesmo com o erro devolvido (transação própria); no quinto erro o desafio morre
		_ = s.db.Tx(ctx, func(tx pgx.Tx) error {
			_, e := tx.Exec(ctx, `UPDATE stepup_desafios SET tentativas = tentativas + 1,
				expira_em = CASE WHEN tentativas + 1 >= $2 THEN now() ELSE expira_em END WHERE id = $1`, d.id, stepupMaxTentativas)
			return e
		})
		return ConfirmarDesafioOut{}, verr
	}
	prova := PrefixoProva + token.URL(32)
	var expira time.Time
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		tag, e := tx.Exec(ctx, `UPDATE stepup_desafios SET provado_em = now(), prova_hash = $2, metodo = $3, expira_em = now() + make_interval(secs => $4)
			WHERE id = $1 AND provado_em IS NULL AND expira_em > now()`, d.id, token.Hash(prova), metodo, stepupProvaTTL.Seconds())
		if e != nil {
			return e
		}
		if tag.RowsAffected() != 1 {
			return apperr.ConflictCode("desafio-expirado", "Esta confirmação expirou. Repita a ação para pedir outra.")
		}
		if e := tx.QueryRow(ctx, `SELECT expira_em FROM stepup_desafios WHERE id = $1`, d.id).Scan(&expira); e != nil {
			return e
		}
		return audit.Log(ctx, tx, "stepup", d.id, "confirmada", map[string]any{"acao": d.acao, "metodo": metodo})
	})
	if err != nil {
		return ConfirmarDesafioOut{}, err
	}
	return ConfirmarDesafioOut{Prova: prova, ExpiraEm: expira}, nil
}

func contem(l []string, v string) bool {
	for _, x := range l {
		if x == v {
			return true
		}
	}
	return false
}

// provarMetodo confere o segundo fator escolhido, pelos mesmos caminhos (e limitadores) da reconfirmação de identidade.
func (s *Service) provarMetodo(ctx context.Context, p authctx.Principal, metodo string, in ConfirmarDesafioInput) error {
	switch metodo {
	case acesso.MetodoSenha:
		if in.Senha == "" {
			return apperr.Invalid(map[string]string{"senha": "Informe a sua senha."})
		}
		return s.confirmarSenhaAtual(ctx, p, in.Senha)
	case acesso.MetodoApp:
		if in.Codigo == "" {
			return apperr.Invalid(map[string]string{"codigo": "Informe o código da verificação em duas etapas."})
		}
		_, err := s.conferirCodigo(ctx, s.db.Tx, p.TenantID, p.UserID, in.Codigo, false)
		return err
	case acesso.MetodoCodigo:
		if in.Codigo == "" {
			return apperr.Invalid(map[string]string{"codigo": "Informe o código recebido."})
		}
		return s.conferirCodigoDaConta(ctx, p.TenantID, p.UserID, in.Codigo)
	case acesso.MetodoSegundaPessoa:
		if in.Codigo == "" {
			return apperr.Invalid(map[string]string{"codigo": "Peça o código de gerente a outra pessoa."})
		}
		_, err := s.segundaPessoa.ConferirCodigoGerente(ctx, in.Codigo)
		return err
	}
	return apperr.InvalidMsg("Método de confirmação desconhecido.")
}

// ---- Configuração da empresa (quem administra os grupos) ----

// AcaoPerigosaOut é uma ação do catálogo com o que a empresa configurou (Ligada=false: nada pedido, o padrão).
type AcaoPerigosaOut struct {
	Acao           string `json:"acao" doc:"Permissão do catálogo (ex.: fiscal.notas.cancelar)"`
	Nome           string `json:"nome"`
	Motivo         string `json:"motivo"`
	MetodoSugerido string `json:"metodo_sugerido" enum:"senha,codigo,app,segunda_pessoa"`
	Ligada         bool   `json:"ligada"`
	Metodo         string `json:"metodo,omitempty" enum:"senha,codigo,app,segunda_pessoa"`
	JanelaMin      int    `json:"janela_min"`
}

// AcoesPerigosasOut é o catálogo com a configuração e o modo em que o motor está (a confirmação só vale com o módulo em «ativo»).
type AcoesPerigosasOut struct {
	Acoes []AcaoPerigosaOut `json:"acoes"`
}

// AcaoPerigosaInput liga (ou, com Ligada=false, desliga) a confirmação de uma ação.
type AcaoPerigosaInput struct {
	Acao      string `json:"acao" maxLength:"120"`
	Ligada    bool   `json:"ligada"`
	Metodo    string `json:"metodo,omitempty" enum:"senha,codigo,app,segunda_pessoa"`
	JanelaMin int    `json:"janela_min,omitempty" minimum:"0" maximum:"60"`
}

// AcoesPerigosasInput é o corpo do PUT: as ações a configurar (as que não vêm ficam como estão).
type AcoesPerigosasInput struct {
	Acoes []AcaoPerigosaInput `json:"acoes" maxItems:"50"`
}

// ListarAcoesPerigosas devolve o catálogo sugerido com a configuração da empresa.
func (s *Service) ListarAcoesPerigosas(ctx context.Context) (AcoesPerigosasOut, error) {
	if err := perms.Require(ctx, "config.grupos"); err != nil {
		return AcoesPerigosasOut{}, err
	}
	cfg, err := s.ConfigConfirmacao(ctx)
	if err != nil {
		return AcoesPerigosasOut{}, err
	}
	return montarAcoesPerigosas(cfg), nil
}

func montarAcoesPerigosas(cfg map[string]acesso.ConfigConfirmacao) AcoesPerigosasOut {
	out := AcoesPerigosasOut{Acoes: []AcaoPerigosaOut{}}
	for _, a := range acesso.AcoesPerigosas() {
		x := AcaoPerigosaOut{Acao: string(a.Acao), Nome: a.Nome, Motivo: a.Motivo, MetodoSugerido: a.MetodoSugerido}
		if c, ok := cfg[string(a.Acao)]; ok {
			x.Ligada, x.Metodo, x.JanelaMin = true, c.Metodo, c.JanelaMin
		}
		out.Acoes = append(out.Acoes, x)
	}
	return out
}

// SalvarAcoesPerigosas liga ou desliga a confirmação das ações pedidas. Sobe a versão da política (gatilho) e grava no audit_log.
// Ligar uma ação NÃO a faz valer sozinha: ela só vale com o módulo em «ativo» (compat e sombra não mudam nada para ninguém).
func (s *Service) SalvarAcoesPerigosas(ctx context.Context, in AcoesPerigosasInput) (AcoesPerigosasOut, error) {
	if err := perms.Require(ctx, "config.grupos"); err != nil {
		return AcoesPerigosasOut{}, err
	}
	p := authctx.Atual(ctx)
	campos := map[string]string{}
	for i, a := range in.Acoes {
		if !acesso.AcaoPerigosaValida(a.Acao) {
			campos["acoes."+strconv.Itoa(i)+".acao"] = "Ação fora do catálogo de ações perigosas."
		} else if a.Ligada && !acesso.MetodoValido(a.Metodo) {
			campos["acoes."+strconv.Itoa(i)+".metodo"] = "Escolha como a pessoa confirma: senha, código, aplicativo ou segunda pessoa."
		}
	}
	if len(campos) > 0 {
		return AcoesPerigosasOut{}, apperr.Invalid(campos)
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		for _, a := range in.Acoes {
			if !a.Ligada {
				if _, err := tx.Exec(ctx, `DELETE FROM acoes_confirmacao WHERE acao = $1`, a.Acao); err != nil {
					return err
				}
				continue
			}
			if _, err := tx.Exec(ctx, `INSERT INTO acoes_confirmacao (acao, metodo, janela_min, atualizado_por) VALUES ($1, $2, $3, $4)
				ON CONFLICT (tenant_id, acao) DO UPDATE SET metodo = EXCLUDED.metodo, janela_min = EXCLUDED.janela_min, atualizado_em = now(), atualizado_por = EXCLUDED.atualizado_por`,
				a.Acao, a.Metodo, a.JanelaMin, p.UserID); err != nil {
				return err
			}
		}
		return audit.Log(ctx, tx, "acoes_confirmacao", p.TenantID, "salvas", map[string]any{"acoes": in.Acoes})
	})
	if err != nil {
		return AcoesPerigosasOut{}, err
	}
	return s.ListarAcoesPerigosas(ctx)
}
