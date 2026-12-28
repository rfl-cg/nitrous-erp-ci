package aprovacaomcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/aprovacao"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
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
	LiberarLimite bool   `json:"liberar_limite,omitempty" required:"false" doc:"Aprovar o pedido e, no mesmo clique, liberar o limite que impediu a execução (só no pedido «falhou» por limite)"`
	Codigo        string `json:"codigo,omitempty" required:"false" maxLength:"6" doc:"Código do aplicativo autenticador, quando a alçada pedir"`
}

// McpLiberacao diz, no pedido que parou num limite, se quem olha pode liberar e, se não, a quem pedir.
type McpLiberacao struct {
	PodeLiberar bool     `json:"pode_liberar" doc:"Quem está logado pode liberar o limite e executar"`
	PedirA      []string `json:"pedir_a" doc:"Quem pode liberar o limite e executar, quando quem está logado não pode"`
	Mudou       bool     `json:"mudou" doc:"O documento mudou depois da recusa: não é possível liberar, o agente precisa pedir novamente"`
	PedeCodigo  bool     `json:"pede_codigo" doc:"A liberação pede o código do aplicativo autenticador"`
	Total       string   `json:"total" doc:"Total do documento quando foi barrado; vazio quando ele ainda não existe"`
	Desconto    string   `json:"desconto" doc:"Desconto médio (%) do documento quando foi barrado"`
}

// limiteBarrado é o que se guarda do erro da execução (mcp_aprovacoes.limite_barrado).
type limiteBarrado struct {
	Gerente bool                  `json:"gerente,omitempty"` // o código de gerente libera
	Tipo    string                `json:"tipo,omitempty"`    // a alçada libera o documento já gravado
	Alvo    *uuid.UUID            `json:"alvo,omitempty"`
	Docs    []aprovacao.Documento `json:"docs,omitempty"` // como os documentos estavam: só eles se liberam
	// edicao-58: a recusa foi de uma alteração de documento lançado: o que se libera é a alteração guardada, não o documento de agora
	Alteracao bool `json:"alteracao,omitempty"`
	// e só aquela: outra tentada depois no mesmo documento não se libera por este pedido
	Proposta []byte `json:"proposta,omitempty"`
}

func lerLimite(b []byte) *limiteBarrado {
	var l limiteBarrado
	if len(b) == 0 || json.Unmarshal(b, &l) != nil || !l.Gerente && l.Alvo == nil {
		return nil
	}
	return &l
}

// acaoDaExecucao é a permissão que a ferramenta do pedido exige (catálogo da IA).
func acaoDaExecucao(ferramenta string) string {
	if a, ok := acesso.AcaoDaFerramenta(ferramenta); ok {
		return a
	}
	e, _ := acesso.EntradaDaIA(acesso.IATipoFerramenta, ferramenta)
	return e.Acao
}

// podeExecutar diz se a pessoa do contexto tem a permissão da ação que o pedido vai executar, na loja dele.
func podeExecutar(ctx context.Context, x McpPedido) bool {
	p := authctx.Atual(ctx)
	p.LojaID = x.LojaID
	return acesso.PodeAcao(authctx.With(ctx, p), acaoDaExecucao(x.Ferramenta))
}

// barradoDoErro devolve o que dá para liberar no erro da execução; nil quando o erro não é um limite que se libere.
func barradoDoErro(ctx context.Context, tx pgx.Tx, erro error, ferramenta string, args json.RawMessage) ([]byte, error) {
	var l limiteBarrado
	// o código de gerente só libera pela gravação da venda: fora dela (tirar o bloqueio do cadastro) e depois de tentativas demais,
	// o botão sempre falharia
	if e, ok := apperr.As(erro); ok && (e.Code == apperr.CodigoGerenteExigido || e.Code == apperr.CodigoAbaixoCusto) &&
		e.Kind != apperr.KindTooManyRequests && strings.HasPrefix(acaoDaExecucao(ferramenta), "vendas.") {
		l.Gerente = true
	}
	if e, ok := apperr.As(erro); ok {
		l.Alteracao = e.Code == aprovacao.CodigoNecessariaAlteracao
		l.Proposta = aprovacao.PropostaDoErro(erro)
	}
	if tipo, alvo, ok := aprovacao.DocumentoDoErro(erro); ok {
		// o documento criado pela própria execução que falhou não ficou: não há o que aprovar
		d, existe, err := aprovacao.Retratar(ctx, tx, tipo, alvo)
		if err != nil {
			return nil, err
		}
		if existe {
			l.Tipo, l.Alvo, l.Docs = string(tipo), &alvo, []aprovacao.Documento{d}
		}
	}
	if !l.Gerente && l.Alvo == nil {
		return nil, nil
	}
	if l.Gerente {
		var ref map[string]any
		if err := db.DecodificarJSON(args, &ref, "mcp_aprovacoes.argumentos"); err != nil {
			return nil, err
		}
		for _, chave := range []string{"id", "pedido_id", "orcamento_id"} {
			v, _ := ref[chave].(string)
			id, err := uuid.Parse(v)
			if err != nil || l.Alvo != nil && *l.Alvo == id {
				continue
			}
			d, existe, err := aprovacao.Retratar(ctx, tx, aprovacao.Venda, id)
			if err != nil {
				return nil, err
			}
			if existe {
				l.Docs = append(l.Docs, d)
			}
		}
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
	pedeCodigo  bool
	falta       string // o que falta a quem não pode
	docs        []aprovacao.Documento
	aprovacaoID *uuid.UUID         // a aprovação de alçada dada neste clique
	antes       aprovacao.Pendente // o pedido que já esperava decisão antes do clique
}

func (l liberacao) pode() bool { return l.gerente != uuid.Nil || l.alcada }

// comoLiberar confere o que a pessoa do contexto tem para executar o pedido e liberar o limite. Quem pediu não libera o próprio limite,
// mesmo que a empresa deixe quem conectou o agente aprovar o pedido dele.
func comoLiberar(ctx context.Context, tx pgx.Tx, l *limiteBarrado, x McpPedido) (liberacao, error) {
	out := liberacao{docs: l.Docs}
	p := authctx.Atual(ctx)
	eu := aprovacao.Dono(p)
	if x.solicitanteUsuario != nil && *x.solicitanteUsuario == eu {
		out.falta = "quem pediu não libera o próprio limite"
		return out, nil
	}
	if !podeExecutar(ctx, x) {
		out.falta = "você não tem a permissão de fazer esta ação"
		return out, nil
	}
	// acima do valor que pede o autenticador o código de gerente não vale: só a alçada, com o código de quem aprova
	exige := false
	for _, d := range l.Docs {
		if d.Tipo == aprovacao.Venda {
			e, err := aprovacao.PresencialExigeProva(ctx, tx, d.Alvo)
			if err != nil {
				return out, err
			}
			exige = exige || e
		}
	}
	if l.Gerente && !exige {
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
	out.pedeCodigo = out.alcada && exige
	if !out.alcada {
		out.falta = "falta a alçada de aprovar ou o código de gerente"
		if exige {
			out.falta = "este valor pede a alçada de aprovar, com o código do autenticador"
		}
	}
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
		como, err := comoLiberar(pctx, tx, l, x)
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
	if len(l.Docs) > 0 {
		out.Total, out.Desconto = l.Docs[0].Total, l.Docs[0].Desconto
	}
	if err := conferirDocumentos(ctx, tx, l.Docs); errors.Is(err, aprovacao.ErrDocumentoMudou) {
		out.Mudou = true
		return out, nil
	} else if err != nil {
		return nil, err
	}
	if perms.Has(ctx, PermAprovar) {
		como, err := comoLiberar(ctx, tx, l, x.McpPedido)
		if err != nil {
			return nil, err
		}
		if como.pode() {
			out.PodeLiberar, out.PedeCodigo = true, como.pedeCodigo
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

func conferirDocumentos(ctx context.Context, tx pgx.Tx, docs []aprovacao.Documento) error {
	for _, d := range docs {
		if err := d.Conferir(ctx, tx); err != nil {
			return err
		}
	}
	return nil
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
		return out, apperr.Conflict("A liberação do limite pela aprovação está desativada: um administrador pode ativá-la em Aprovações de agentes > Regras.")
	}
	l := lerLimite(x.limite)
	switch {
	case x.Estado != "falhou" || l == nil:
		return out, apperr.Conflict("Este pedido não está bloqueado por um limite que possa ser liberado.")
	case !x.ExpiraEm.After(time.Now()):
		return out, apperr.Conflict("Este pedido expirou: o agente precisa pedir novamente.")
	}
	var repetido bool
	if err := tx.QueryRow(ctx, sqlRepetido, x.ID).Scan(&repetido); err != nil {
		return out, err
	}
	if repetido {
		return out, apperr.Conflict("O agente já pediu novamente a mesma ação: decida o pedido mais novo.")
	}
	if err := conferirDocumentos(ctx, tx, l.Docs); err != nil {
		return out, err
	}
	out, err = comoLiberar(ctx, tx, l, x.McpPedido)
	if err != nil || out.pode() {
		return out, err
	}
	nomes, err := quemLibera(ctx, tx, l, x.McpPedido)
	if err != nil {
		return out, err
	}
	quem := "nenhuma pessoa da empresa pode fazer isso hoje; um administrador precisa conceder a quem aprova a permissão da ação e o código de gerente ou a alçada"
	if len(nomes) > 0 {
		quem = "solicite a liberação a " + strings.Join(nomes, ", ")
	}
	return out, apperr.Forbidden(fmt.Sprintf("Você não pode liberar este limite: %s. Para liberar e executar, %s.", out.falta, quem))
}

// liberarPelaAlcada pede e decide a aprovação do documento: em nome de quem pediu o agente, decidida por quem está logado, com as
// guardas da tela. Alçada que não pede aprovação (Conflict ao pedir) deixa a execução dizer o que falta. Recusada a decisão, o pedido
// que o clique abriu é cancelado.
func (s *Service) liberarPelaAlcada(ctx context.Context, x linha, lib liberacao, codigo string) (*uuid.UUID, aprovacao.Pendente, error) {
	var nada aprovacao.Pendente
	if s.Alcada == nil {
		return nil, nada, apperr.Conflict("A alçada não está disponível neste servidor.")
	}
	if lib.pedeCodigo && codigo == "" {
		return nil, nada, apperr.Forbidden("Confirme com o código do aplicativo autenticador.")
	}
	l := lerLimite(x.limite)
	p := authctx.Atual(ctx)
	p.LojaID = x.LojaID
	quemPediu := comBeneficiario(p, x.solicitanteUsuario)
	if x.solicitanteUsuario != nil {
		quemPediu.UserID, quemPediu.Nome = *x.solicitanteUsuario, x.EmNomeDe
	}
	var antes aprovacao.Pendente
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		antes, err = aprovacao.PendenteDe(ctx, tx, aprovacao.Tipo(l.Tipo), *l.Alvo)
		return err
	}); err != nil {
		return nil, antes, err
	}
	a, err := s.Alcada.NaHora(p).Solicitar(authctx.With(ctx, quemPediu), aprovacao.SolicitarAprovacaoInput{Tipo: l.Tipo, AlvoID: *l.Alvo, Alteracao: l.Alteracao, Proposta: l.Proposta,
		Motivo: fmt.Sprintf("Pedido #A-%d do agente: liberação do limite por %s", x.Numero, p.Nome)})
	if e, ok := apperr.As(err); ok && e.Kind == apperr.KindConflict && e.Code != aprovacao.CodigoPropostaMudou {
		return nil, antes, nil
	}
	if err != nil {
		return nil, antes, err
	}
	recusar := func(causa error) (*uuid.UUID, aprovacao.Pendente, error) {
		if a.ID != antes.ID {
			if err := s.Alcada.Desfazer(authctx.With(ctx, p), a.ID, "a liberação pelo pedido do agente foi recusada", antes); err != nil {
				return nil, antes, err
			}
		}
		return nil, antes, causa
	}
	// o documento pode ter mudado entre a conferência e o pedido: a decisão vale só para o que foi visto
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error { return conferirDocumentos(ctx, tx, lib.docs) }); err != nil {
		return recusar(err)
	}
	decidida, err := s.Alcada.DoClique().Aprovar(authctx.With(ctx, p), a.ID, aprovacao.DecisaoInput{Codigo: codigo})
	if err != nil {
		return recusar(err)
	}
	if decidida.Estado != "aprovada" {
		// voto registrado, falta outra pessoa: o pedido aberto pelo clique fica na fila e agora é anunciado (o que já existia já foi)
		if a.ID != antes.ID {
			if err := s.Alcada.Avisar(authctx.With(ctx, p), a.ID, decidida.Nivel == a.Nivel); err != nil {
				return nil, antes, err
			}
		}
		return nil, antes, apperr.Conflict("A sua aprovação ficou registrada, mas a alçada pede mais uma pessoa. O pedido do agente continua sem execução.")
	}
	return &decidida.ID, antes, nil
}
