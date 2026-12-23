package aprovacaomcp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/aprovacao"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/perms"
)

// Q14: o pedido aprovado que parou num limite do vendedor é liberado e executado num clique por quem pode as duas coisas. Vale só
// quando o administrador liga (mcp_config.liberar_limite); desligado, nada muda. A liberação
// usa só o que a pessoa já tem: o código de gerente dela (o que o código libera) ou a alçada (com o máximo dela, os níveis e o código
// do autenticador de sempre). Quem pediu nunca libera o próprio limite.

// maxPedirA é quantos nomes a tela mostra a quem não pode liberar.
const maxPedirA = 10

// McpAprovarInput é o corpo opcional de «aprovar».
type McpAprovarInput struct {
	LiberarLimite bool   `json:"liberar_limite,omitempty" required:"false" doc:"Aprovar o pedido e, no mesmo clique, liberar o limite que barrou a execução (só no pedido «falhou» por limite)"`
	Codigo        string `json:"codigo,omitempty" required:"false" maxLength:"6" doc:"Código do aplicativo autenticador, quando a alçada pedir"`
}

// McpLiberacao diz, no pedido que parou num limite, se quem olha pode liberar e, se não, a quem pedir.
type McpLiberacao struct {
	PodeLiberar bool     `json:"pode_liberar" doc:"Quem está logado pode liberar o limite e executar"`
	PedirA      []string `json:"pedir_a" doc:"Quem pode liberar o limite e executar, quando quem está logado não pode"`
}

// limiteBarrado é o que se guarda do erro da execução (mcp_aprovacoes.limite_barrado).
type limiteBarrado struct {
	Gerente bool       `json:"gerente,omitempty"` // o código de gerente libera
	Tipo    string     `json:"tipo,omitempty"`    // a alçada libera o documento já gravado
	Alvo    *uuid.UUID `json:"alvo,omitempty"`
}

func lerLimite(b []byte) *limiteBarrado {
	var l limiteBarrado
	if len(b) == 0 || json.Unmarshal(b, &l) != nil || !l.Gerente && l.Alvo == nil {
		return nil
	}
	return &l
}

// barradoDoErro devolve o que dá para liberar no erro da execução; nil quando o erro não é um limite que se libere.
func barradoDoErro(ctx context.Context, tx pgx.Tx, erro error) ([]byte, error) {
	var l limiteBarrado
	if e, ok := apperr.As(erro); ok && (e.Code == apperr.CodigoGerenteExigido || e.Code == apperr.CodigoAbaixoCusto) {
		l.Gerente = true
	}
	if tipo, alvo, ok := aprovacao.DocumentoDoErro(erro); ok {
		// o documento criado pela própria execução que falhou não ficou: não há o que aprovar
		existe, err := aprovacao.ExisteDocumento(ctx, tx, tipo, alvo)
		if err != nil {
			return nil, err
		}
		if existe {
			l.Tipo, l.Alvo = string(tipo), &alvo
		}
	}
	if !l.Gerente && l.Alvo == nil {
		return nil, nil
	}
	return json.Marshal(l)
}

// gerenteDe devolve o funcionário ativo da pessoa que tem código de gerente.
func gerenteDe(ctx context.Context, tx pgx.Tx, usuario uuid.UUID) (id uuid.UUID, nome string, ok bool, err error) {
	err = tx.QueryRow(ctx, `SELECT id, nome FROM funcionarios WHERE user_id = $1 AND codigo_gerente_hash IS NOT NULL AND ativo AND deleted_at IS NULL ORDER BY nome, id LIMIT 1`, usuario).Scan(&id, &nome)
	if err == pgx.ErrNoRows {
		return id, "", false, nil
	}
	return id, nome, err == nil, err
}

// liberacao é como a pessoa logada libera o limite deste pedido.
type liberacao struct {
	gerente     uuid.UUID // funcionário cujo código libera; Nil = não é por código
	gerenteNome string
	alcada      bool
	aprovacaoID *uuid.UUID // a aprovação de alçada dada neste clique
}

func (l liberacao) pode() bool { return l.gerente != uuid.Nil || l.alcada }

// comoLiberar confere o que a pessoa do contexto tem para liberar o limite. Quem pediu não libera o próprio limite, mesmo que a
// empresa deixe quem conectou o agente aprovar o pedido dele.
func comoLiberar(ctx context.Context, tx pgx.Tx, l *limiteBarrado, solicitante *uuid.UUID) (liberacao, error) {
	var out liberacao
	p := authctx.Atual(ctx)
	eu := aprovacao.Dono(p)
	if solicitante != nil && *solicitante == eu {
		return out, nil
	}
	if l.Gerente {
		id, nome, ok, err := gerenteDe(ctx, tx, eu)
		if err != nil {
			return out, err
		}
		if ok {
			out.gerente, out.gerenteNome = id, nome
			return out, nil
		}
	}
	out.alcada = l.Alvo != nil && perms.Has(ctx, aprovacao.PermAprovar)
	return out, nil
}

// quemLibera são os nomes de quem pode aprovar o pedido e liberar o limite na loja dele.
func quemLibera(ctx context.Context, tx pgx.Tx, l *limiteBarrado, x McpPedido) ([]string, error) {
	eu := authctx.Atual(ctx)
	ids, err := acesso.CandidatosComPermissao(ctx, tx, eu.TenantID, PermAprovar)
	if err != nil {
		return nil, err
	}
	nomes := []string{}
	for _, u := range ids {
		if u == aprovacao.Dono(eu) {
			continue
		}
		p, ok, err := acesso.PrincipalDaPessoa(ctx, tx, eu.TenantID, u)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		pctx := authctx.With(ctx, p)
		if !perms.Has(pctx, PermAprovar) {
			continue
		}
		if err := perms.RequireLoja(pctx, tx, x.LojaID); err != nil {
			if _, semLoja := apperr.As(err); semLoja {
				continue
			}
			return nil, err
		}
		como, err := comoLiberar(pctx, tx, l, x.solicitanteUsuario)
		if err != nil {
			return nil, err
		}
		if como.pode() {
			if nomes = append(nomes, p.Nome); len(nomes) == maxPedirA {
				break
			}
		}
	}
	return nomes, nil
}

// liberacaoDe monta o campo «liberacao» do detalhe: só na pessoa, no pedido que parou num limite e ainda vale.
func (s *Service) liberacaoDe(ctx context.Context, tx pgx.Tx, x linha) (*McpLiberacao, error) {
	l := lerLimite(x.limite)
	if l == nil || x.Estado != "falhou" || authctx.Atual(ctx).Tipo != "usuario" || !veTodos(ctx) || !x.ExpiraEm.After(time.Now()) {
		return nil, nil
	}
	if c, err := s.carregarCfg(ctx, tx); err != nil || !c.liberarLimite {
		return nil, err
	}
	var repetido bool
	if err := tx.QueryRow(ctx, sqlRepetido, x.ID).Scan(&repetido); err != nil || repetido {
		return nil, err
	}
	out := &McpLiberacao{PedirA: []string{}}
	if perms.Has(ctx, PermAprovar) {
		como, err := comoLiberar(ctx, tx, l, x.solicitanteUsuario)
		if err != nil {
			return nil, err
		}
		if como.pode() {
			out.PodeLiberar = true
			return out, nil
		}
	}
	nomes, err := quemLibera(ctx, tx, l, x.McpPedido)
	if err != nil {
		return nil, err
	}
	out.PedirA = nomes
	return out, nil
}

// sqlRepetido: o agente já pediu de novo a mesma coisa; liberar o antigo executaria duas vezes.
const sqlRepetido = `SELECT EXISTS (SELECT 1 FROM mcp_aprovacoes a JOIN mcp_aprovacoes o ON o.hash_pedido = a.hash_pedido AND o.id <> a.id
	AND (o.solicitada_em > a.solicitada_em OR o.estado IN ('pendente', 'executando')) WHERE a.id = $1)`

// conferirLiberacao diz se o pedido pode ser liberado agora por quem está logado e como.
func (s *Service) conferirLiberacao(ctx context.Context, tx pgx.Tx, x linha) (liberacao, error) {
	var out liberacao
	c, err := s.carregarCfg(ctx, tx)
	if err != nil {
		return out, err
	}
	if !c.liberarLimite {
		return out, apperr.Conflict("A liberação do limite pela aprovação está desligada: um administrador liga em Aprovações de agentes > Regras.")
	}
	l := lerLimite(x.limite)
	switch {
	case x.Estado != "falhou" || l == nil:
		return out, apperr.Conflict("Este pedido não está parado num limite que se possa liberar.")
	case !x.ExpiraEm.After(time.Now()):
		return out, apperr.Conflict("Este pedido expirou: o agente precisa pedir de novo.")
	}
	var repetido bool
	if err := tx.QueryRow(ctx, sqlRepetido, x.ID).Scan(&repetido); err != nil {
		return out, err
	}
	if repetido {
		return out, apperr.Conflict("O agente já pediu de novo a mesma ação: decida o pedido mais novo.")
	}
	out, err = comoLiberar(ctx, tx, l, x.solicitanteUsuario)
	if err != nil || out.pode() {
		return out, err
	}
	nomes, err := quemLibera(ctx, tx, l, x.McpPedido)
	if err != nil {
		return out, err
	}
	falta := "falta a alçada de aprovar ou o código de gerente"
	if x.solicitanteUsuario != nil && *x.solicitanteUsuario == aprovacao.Dono(authctx.Atual(ctx)) {
		falta = "quem pediu não libera o próprio limite"
	}
	quem := "ninguém da empresa pode hoje; um administrador precisa dar o código de gerente ou a alçada a quem aprova"
	if len(nomes) > 0 {
		quem = "peça a " + strings.Join(nomes, ", ")
	}
	return out, apperr.Forbidden(fmt.Sprintf("Você não pode liberar este limite: %s. Para liberar e executar, %s.", falta, quem))
}

// liberarPelaAlcada pede e decide a aprovação do documento: em nome de quem pediu o agente, decidida por quem está logado, com as
// guardas da tela. Alçada que não pede aprovação (Conflict ao pedir) deixa a execução dizer o que falta.
func (s *Service) liberarPelaAlcada(ctx context.Context, x linha, codigo string) (*uuid.UUID, error) {
	if s.Alcada == nil {
		return nil, apperr.Conflict("A alçada não está disponível neste servidor.")
	}
	l := lerLimite(x.limite)
	p := authctx.Atual(ctx)
	p.LojaID = x.LojaID
	quemPediu := comBeneficiario(p, x.solicitanteUsuario)
	if x.solicitanteUsuario != nil {
		quemPediu.UserID, quemPediu.Nome = *x.solicitanteUsuario, x.EmNomeDe
	}
	a, err := s.Alcada.SemLinks().Solicitar(authctx.With(ctx, quemPediu), aprovacao.SolicitarAprovacaoInput{Tipo: l.Tipo, AlvoID: *l.Alvo,
		Motivo: fmt.Sprintf("Pedido #A-%d do agente: liberação do limite por %s", x.Numero, p.Nome)})
	if e, ok := apperr.As(err); ok && e.Kind == apperr.KindConflict {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	a, err = s.Alcada.Aprovar(authctx.With(ctx, p), a.ID, aprovacao.DecisaoInput{Codigo: codigo})
	if err != nil {
		return nil, err
	}
	if a.Estado != "aprovada" {
		return nil, apperr.Conflict("A sua aprovação ficou registrada, mas a alçada pede mais uma pessoa. O pedido do agente continua sem executar.")
	}
	return &a.ID, nil
}
