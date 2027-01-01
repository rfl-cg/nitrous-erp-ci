package conversa

import (
	"context"
	"encoding/json"
	"log/slog"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/agenda"
	"nitrous/api/internal/assistente"
	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/estoque"
	"nitrous/api/internal/financeiro"
	"nitrous/api/internal/itens"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/perms"
)

// CO-02: a Conversa nos outros módulos (compras, financeiro, estoque, agenda). O fluxo é sempre o mesmo:
//
//	frase → interpretador local (sem IA) → busca dos cadastros pelos services → PROPOSTA (ia_acoes, IA-01) → cartão →
//	confirmação de uma pessoa (toque ou «confirmo») → o service/MCP do módulo grava → passo com o jeito de desfazer (ia_passos).
//
// Nenhuma regra de negócio mora aqui: quem valida e grava é o mesmo service da tela (permissões, alçadas, fechamento, lojas).

// ComModulos liga a conversa aos módulos. Sem isto, só o pedido vivo (vendas) funciona.
func (s *Service) ComModulos(ia *assistente.Service, fin *financeiro.Service, est *estoque.Service, agd *agenda.Service) *Service {
	s.ia, s.fin, s.est, s.agd = ia, fin, est, agd
	return s
}

const janelaDesfazer = 2 * time.Hour

type mod struct {
	s     *Service
	pr    authctx.Principal
	r     *resultado
	agora time.Time
}

// tentarModulo recebe o comando antes do pedido vivo. Devolve ok=false quando a frase não é de um módulo (vale o CO-01).
func (s *Service) tentarModulo(ctx context.Context, pr authctx.Principal, in ComandoInput) (ComandoOutput, bool, error) {
	if s.ia == nil || s.fin == nil {
		return ComandoOutput{}, false, nil
	}
	pr.Canal = "ia"
	ctx = authctx.With(ctx, pr)
	m := &mod{s: s, pr: pr, r: &resultado{entendido: true}, agora: time.Now().In(br.Fuso)}
	var err error
	switch {
	case in.Toque != nil:
		t := *in.Toque
		switch t.Tipo {
		case "acao_confirmar", "acao_cancelar", "acao_desfazer":
			if t.AcaoID == nil {
				return ComandoOutput{}, true, apperr.Invalid(map[string]string{"acao_id": "Identificador da ação (acao_id) não informado."})
			}
			switch t.Tipo {
			case "acao_confirmar":
				err = m.confirmar(ctx, *t.AcaoID)
			case "acao_cancelar":
				err = m.cancelar(ctx, *t.AcaoID)
			default:
				err = m.desfazer(ctx, *t.AcaoID)
			}
		case "modulo_escolher":
			err = m.escolhido(ctx, t)
		default:
			return ComandoOutput{}, false, nil
		}
	default:
		texto := strings.TrimSpace(in.Texto)
		if texto == "" {
			return ComandoOutput{}, false, nil
		}
		if c := InterpretarModulo(texto, m.agora); c != nil {
			if c.Acao == "saldo" && pr.Can(permCriar) {
				return ComandoOutput{}, false, nil // quem vende já tem a consulta de estoque do CO-01
			}
			err = m.executar(ctx, c)
			break
		}
		ok := false
		ok, err = m.palavraGeral(ctx, texto)
		if err == nil && !ok {
			return ComandoOutput{}, false, nil
		}
	}
	if err != nil {
		return ComandoOutput{}, true, err
	}
	return s.saidaModulo(ctx, pr, m.r), true, nil
}

func (s *Service) saidaModulo(ctx context.Context, pr authctx.Principal, r *resultado) ComandoOutput {
	est := PedidoVivo{Estado: "nenhum", Itens: []CartaoLinha{}}
	if pr.Can(permCriar) {
		if e, err := s.Estado(ctx); err == nil {
			est = e.Pedido
		}
	}
	if r.cartoes == nil {
		r.cartoes = []Cartao{}
	}
	return ComandoOutput{Entendido: true, Mensagem: r.mensagem, Cartoes: r.cartoes, Pedido: est}
}

// ---------- palavras de controle: «confirmo», «cancela», «desfaz» ----------

var palavrasConfirmarDesfazer = conjunto("confirmo desfazer", "confirmo desfaz", "confirma desfazer", "pode desfazer", "sim desfaz", "sim desfazer", "confirmo desfazer sim")

var palavrasConfirmar = conjunto("confirmo", "confirma", "confirmar", "pode confirmar", "confirmo sim", "sim confirmo")

// «cancela o pedido» e «cancela tudo» são do pedido vivo (vendas); aqui só o cancelamento curto, que vale para a proposta do cartão.
var palavrasCancelarProposta = conjunto("cancela", "cancelar", "descarta", "descartar", "cancela isso", "cancela a proposta", "descarta a proposta", "cancela o cartao")

// palavraGeral trata «confirmo», «cancela» e «desfaz» quando o alvo mais recente é uma proposta ou um passo de módulo (e não o pedido vivo).
func (m *mod) palavraGeral(ctx context.Context, texto string) (bool, error) {
	n := normalizar(texto)
	a := Interpretar(texto, false).Acao
	switch {
	case a == AcaoConfirmar && palavrasConfirmar[n], a == AcaoCancelar && palavrasCancelarProposta[n]:
		id, quando, err := m.s.propostaPendente(ctx, m.pr)
		if err != nil || id == uuid.Nil {
			return false, err
		}
		if m.s.vivoReivindica(ctx, m.pr, quando, a) {
			return false, nil
		}
		if a == AcaoConfirmar {
			return true, m.confirmar(ctx, id)
		}
		return true, m.cancelar(ctx, id)
	case a == AcaoDesfazer, palavrasConfirmarDesfazer[n]:
		id, quando, err := m.s.ultimoPasso(ctx, m.pr)
		if err != nil || id == uuid.Nil {
			return false, err
		}
		if !palavrasConfirmarDesfazer[n] && m.s.vivoReivindica(ctx, m.pr, quando, a) {
			return false, nil
		}
		if palavrasConfirmarDesfazer[n] {
			return true, m.desfazer(ctx, id)
		}
		// «desfaz» escrito não desfaz sozinho: mostra o que seria desfeito e espera a confirmação (toque ou «confirmo desfazer»)
		var titulo string
		_ = m.s.db.Tx(ctx, func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, `SELECT titulo FROM ia_passos WHERE id = $1`, id).Scan(&titulo)
		})
		m.r.cartao(Cartao{Tipo: TipoSucesso, Titulo: "Desfazer este passo?", Texto: titulo, PassoID: id.String()})
		m.r.dizer("Vou desfazer: " + titulo + ". Toque em Desfazer ou diga «confirmo desfazer» para confirmar. Nada foi desfeito ainda.")
		return true, nil
	}
	return false, nil
}

// propostaPendente é a proposta mais recente desta pessoa criada pela conversa (as da conversa livre têm conversa_id).
func (s *Service) propostaPendente(ctx context.Context, pr authctx.Principal) (uuid.UUID, time.Time, error) {
	var id uuid.UUID
	var t time.Time
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		e := tx.QueryRow(ctx, `SELECT id, created_at FROM ia_acoes WHERE usuario_id = $1 AND conversa_id IS NULL AND estado = 'proposta' AND expira_em > now() ORDER BY created_at DESC LIMIT 1`, pr.UserID).Scan(&id, &t)
		if e == pgx.ErrNoRows { // sem linha não é erro (o Tx traduziria para «Registro não encontrado»)
			return nil
		}
		return e
	})
	return id, t, err
}

// propostaDe devolve a ferramenta e os argumentos de uma proposta desta pessoa (vazio se não achar).
func (s *Service) propostaDe(ctx context.Context, pr authctx.Principal, id uuid.UUID) (string, map[string]any) {
	var f string
	var raw []byte
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT ferramenta, argumentos FROM ia_acoes WHERE id = $1 AND usuario_id = $2`, id, pr.UserID).Scan(&f, &raw)
	})
	if err != nil {
		return "", nil
	}
	args := map[string]any{}
	_ = json.Unmarshal(raw, &args)
	return f, args
}

// baixasDe são os ids das baixas que o lançamento já tem (para achar a nova depois da confirmação).
func (s *Service) baixasDe(ctx context.Context, tipo, id string) map[string]bool {
	u, err := uuid.Parse(id)
	if err != nil {
		return nil
	}
	l, err := s.fin.Obter(ctx, tipo, u)
	if err != nil {
		return nil
	}
	out := map[string]bool{}
	for _, b := range l.Baixas {
		out[b.ID.String()] = true
	}
	return out
}

func (s *Service) ultimoPasso(ctx context.Context, pr authctx.Principal) (uuid.UUID, time.Time, error) {
	var id uuid.UUID
	var t time.Time
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		e := tx.QueryRow(ctx, `SELECT id, created_at FROM ia_passos WHERE usuario_id = $1 AND estado = 'ativo' AND created_at > now() - make_interval(secs => $2) ORDER BY created_at DESC LIMIT 1`, pr.UserID, janelaDesfazer.Seconds()).Scan(&id, &t)
		if e == pgx.ErrNoRows { // sem linha não é erro (o Tx traduziria para «Registro não encontrado»)
			return nil
		}
		return e
	})
	return id, t, err
}

// vivoReivindica diz se «confirmo», «cancela» ou «desfaz» é do pedido vivo (vendas): só quando ele tem o que essa palavra resolve e foi
// mexido depois do momento da proposta ou do passo de módulo. Comando que a conversa não entendeu não mexe no pedido (não conta).
func (s *Service) vivoReivindica(ctx context.Context, pr authctx.Principal, depoisDe time.Time, a Acao) bool {
	if !pr.Can(permCriar) {
		return false
	}
	var up time.Time
	var pilha int
	var temPedido bool
	var pend *string
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT updated_at, jsonb_array_length(pilha), (pedido_id IS NOT NULL OR cliente_id IS NOT NULL), pendente->>'tipo' FROM ia_pedidos_vivos
			WHERE usuario_id = $1 AND estado = 'aberto' ORDER BY updated_at DESC LIMIT 1`, pr.UserID).Scan(&up, &pilha, &temPedido, &pend)
	})
	if err != nil || !up.After(depoisDe) {
		return false
	}
	switch a {
	case AcaoConfirmar:
		return pend != nil && *pend == "confirmar"
	case AcaoCancelar:
		return temPedido
	case AcaoDesfazer:
		return pilha > 0
	}
	return false
}

// ---------- execução dos comandos ----------

func (m *mod) executar(ctx context.Context, c *CmdModulo) error {
	switch c.Acao {
	case "lancar":
		return m.lancarConta(ctx, c)
	case "baixar":
		return m.baixarConta(ctx, c)
	case "ajustar", "entrada", "saida":
		return m.ajustarEstoque(ctx, c)
	case "saldo":
		return m.saldo(ctx, c)
	case "transferir":
		return m.transferir(ctx, c)
	case "cotacao":
		return m.cotacao(ctx, c)
	case "pedido":
		return m.pedidoCompra(ctx, c)
	case "compromisso", "lembrete", "tarefa":
		return m.agendar(ctx, c)
	}
	m.r.entendido = false
	return nil
}

// propor registra a proposta pelo mesmo caminho do Assistente (IA-01) e mostra o cartão de confirmação. Nada é gravado no negócio.
func (m *mod) propor(ctx context.Context, ferramenta string, args map[string]any, extras ...string) error {
	a, err := m.s.ia.ProporLocal(ctx, ferramenta, args)
	if err != nil {
		if ap, ok := apperr.As(err); ok && ap.Kind != apperr.KindForbidden {
			m.r.dizer(ap.Msg)
			return nil
		}
		return err
	}
	m.r.cartao(cartaoDaAcao(a, extras))
	m.r.dizer("Confira o cartão e toque em Confirmar (ou diga «confirmo»). Nada foi gravado ainda.")
	return nil
}

func moduloDe(ferramenta string) string {
	switch ferramenta {
	case "criar_lancamento", "baixar_lancamento":
		return ModFinanceiro
	case "fazer_ajuste_estoque", "transferir_estoque":
		return ModEstoque
	case "lancar_compra", "criar_cotacao":
		return ModCompras
	case "criar_compromisso", "criar_lembrete", "criar_tarefa":
		return ModAgenda
	}
	return ""
}

func cartaoDaAcao(a assistente.IAAcao, extras []string) Cartao {
	ca := &CartaoAcao{ID: a.ID, Modulo: moduloDe(a.Ferramenta), Ferramenta: a.Ferramenta, Risco: a.Cartao.Risco, Estado: a.Estado, Linhas: []CartaoAcaoLinha{}, Avisos: append([]string{}, a.Cartao.Avisos...)}
	for _, l := range a.Cartao.Linhas {
		if strings.TrimSpace(l.Valor) != "" {
			ca.Linhas = append(ca.Linhas, CartaoAcaoLinha{Rotulo: l.Rotulo, Valor: valorLegivel(l.Caminho, l.Valor)})
		}
	}
	ca.Avisos = append(ca.Avisos, extras...)
	if ca.Modulo == "" {
		ca.Modulo = ModAgenda
	}
	return Cartao{Tipo: TipoAcao, Titulo: a.Cartao.Titulo, AcaoID: a.ID.String(), Acao: ca}
}

// ---------- confirmar, cancelar ----------

func (m *mod) confirmar(ctx context.Context, id uuid.UUID) error {
	ferr, args := m.s.propostaDe(ctx, m.pr, id)
	if ferr == "fazer_ajuste_estoque" {
		if l := strings.TrimPrefix(textoDe(args, "justificativa_pedido"), "loja:"); l != "" && l != textoDe(args, "justificativa_pedido") && l != m.pr.LojaID.String() {
			nome := "onde foi feita"
			_ = m.s.db.Tx(ctx, func(tx pgx.Tx) error { nome = nomeLoja(ctx, tx, l); return nil })
			m.r.dizer("Esta proposta foi feita na loja " + nome + ", e você está em outra. Troque para ela e confirme novamente; nada foi gravado.")
			return nil
		}
	}
	var antes map[string]bool
	if ferr == "baixar_lancamento" {
		antes = m.s.baixasDe(ctx, textoDe(args, "tipo"), textoDe(args, "id"))
	}
	cf, err := m.s.ia.Confirmar(ctx, id)
	if err != nil {
		ap, ok := apperr.As(err)
		if !ok || ap.Kind == apperr.KindForbidden || ap.Kind == apperr.KindNotFound {
			return err
		}
		m.r.dizer(ap.Msg)
		if cf.Acao.ID != uuid.Nil && cf.Acao.Estado == assistente.EstadoProposta {
			m.r.cartao(cartaoDaAcao(cf.Acao, nil)) // a regra recusou: a proposta continua, a pessoa corrige ou cancela
		}
		return nil
	}
	if cf.Mudou {
		m.r.dizer("Os dados foram alterados desde a exibição do cartão. Nada foi gravado: confira o cartão atualizado e confirme novamente.")
		m.r.cartao(cartaoDaAcao(cf.Acao, nil))
		return nil
	}
	texto, link := "Feito.", ""
	if cf.Acao.Resultado != nil {
		texto, link = cf.Acao.Resultado.Texto, cf.Acao.Resultado.Link
	}
	// a gravação já aconteceu: se o registro do passo falhar, mostra o sucesso sem «Desfazer» (e registra no log)
	passo, err := m.s.registrarPasso(ctx, m.pr, cf.Acao, antes)
	if err != nil {
		slog.ErrorContext(ctx, "conversa: ação confirmada sem passo para desfazer", "acao", cf.Acao.ID, "erro", err)
		passo = uuid.Nil
	}
	c := Cartao{Tipo: TipoSucesso, Titulo: cf.Acao.Cartao.Titulo, Texto: texto, Link: link}
	if passo != uuid.Nil {
		c.PassoID = passo.String()
		m.r.dizer("Ação concluída. Para reverter, toque em Desfazer (ou diga «desfaz»).")
	} else {
		m.r.dizer("Feito.")
	}
	m.r.cartao(c)
	return nil
}

func (m *mod) cancelar(ctx context.Context, id uuid.UUID) error {
	if _, err := m.s.ia.Cancelar(ctx, id); err != nil {
		if ap, ok := apperr.As(err); ok && ap.Kind == apperr.KindConflict {
			m.r.dizer(ap.Msg)
			return nil
		}
		return err
	}
	m.r.dizer("Proposta cancelada. Nada foi gravado.")
	return nil
}

// ---------- escolhas (chips) ----------

type dadosEscolha struct {
	Cmd   CmdModulo `json:"c"`
	Campo string    `json:"campo"`
}

type opc struct{ id, rotulo, detalhe string }

// escolha mostra os chips. O estado do comando vai dentro de cada chip: o servidor não guarda nada e confere o id escolhido de novo.
func (m *mod) escolha(c *CmdModulo, campo, pergunta string, ops []opc) {
	cp := *c
	cp.Fixos = map[string]string{}
	for k, v := range c.Fixos {
		cp.Fixos[k] = v
	}
	b, _ := json.Marshal(dadosEscolha{Cmd: cp, Campo: campo})
	cartao := Cartao{Tipo: TipoEscolha, Titulo: "Escolha", Texto: pergunta}
	for _, o := range ops {
		cartao.Opcoes = append(cartao.Opcoes, CartaoOpcao{ID: o.id, Rotulo: o.rotulo, Detalhe: o.detalhe, Dados: string(b)})
	}
	m.r.cartao(cartao)
	m.r.dizer(pergunta)
}

func (m *mod) escolhido(ctx context.Context, t Toque) error {
	var d dadosEscolha
	if err := json.Unmarshal([]byte(t.Dados), &d); err != nil || d.Campo == "" {
		return apperr.InvalidMsg("A escolha não é mais válida. Solicite novamente.")
	}
	if _, err := uuid.Parse(t.OpcaoID); err != nil {
		return apperr.Invalid(map[string]string{"opcao_id": "Id inválido."})
	}
	if d.Cmd.Fixos == nil {
		d.Cmd.Fixos = map[string]string{}
	}
	d.Cmd.Fixos[d.Campo] = t.OpcaoID
	return m.executar(ctx, &d.Cmd)
}

// ---------- busca de cadastros (pelos services; ids de toque são conferidos de novo no banco) ----------

type achado struct {
	id   uuid.UUID
	nome string
}

func (m *mod) pessoa(ctx context.Context, c *CmdModulo, papel cadastros.Papel, campo, termo string) (*achado, bool, error) {
	if id, ok := c.Fixos[campo]; ok {
		u, err := uuid.Parse(id)
		if err != nil {
			return nil, false, apperr.Invalid(map[string]string{campo: "Id inválido."})
		}
		nome, err := m.s.nomeCliente(ctx, u)
		if err != nil {
			if err == pgx.ErrNoRows {
				return nil, false, apperr.NotFound("Cadastro")
			}
			return nil, false, err
		}
		return &achado{u, nome}, true, nil
	}
	if strings.TrimSpace(termo) == "" {
		return nil, false, nil
	}
	escolhido, lista, err := m.s.acharPessoa(ctx, papel, termo)
	if err != nil {
		return nil, false, err
	}
	rot := map[cadastros.Papel]string{cadastros.Cliente: "cliente", cadastros.Fornecedor: "fornecedor"}[papel]
	switch {
	case len(lista) == 0:
		m.r.dizer("Nenhum " + rot + " encontrado com «" + termo + "».")
		return nil, false, nil
	case escolhido != nil:
		return &achado{escolhido.ID, escolhido.Nome}, true, nil
	}
	ops := make([]opc, len(lista))
	for i, p := range lista {
		ops[i] = opc{p.ID.String(), p.Nome, strings.TrimSpace(p.DocumentoFormatado + " " + p.Cidade)}
	}
	pergunta := "Há mais de um " + rot + " para «" + termo + "». Qual deles?"
	if len(lista) == 1 {
		pergunta = "Há um " + rot + " semelhante a «" + termo + "». É este?"
	}
	m.escolha(c, campo, pergunta, ops)
	return nil, false, nil
}

// acharPessoa procura o cadastro pelo nome (até 6 ativos). Um só resultado que tem as palavras digitadas, ou um nome idêntico, vem em
// `escolhido` (umCliente); os demais voltam só em `lista` (a pessoa escolhe). Lista vazia: nada achado. A Conversa e o «Anotar rápido» da Agenda usam esta busca.
func (s *Service) acharPessoa(ctx context.Context, papel cadastros.Papel, termo string) (*cadastros.PessoaResumo, []cadastros.PessoaResumo, error) {
	lista, _, err := s.cad.Listar(ctx, papel, cadastros.Filtro{Q: termo, Page: 1, PerPage: 6, Ativo: "true"})
	if err != nil {
		return nil, nil, err
	}
	return umCliente(lista, termo), lista, nil
}

func (m *mod) produto(ctx context.Context, c *CmdModulo, campo, termo string) (*itens.ItemResumo, bool, error) {
	loja := m.pr.LojaID.String()
	if id, ok := c.Fixos[campo]; ok {
		u, err := uuid.Parse(id)
		if err != nil {
			return nil, false, apperr.Invalid(map[string]string{campo: "Id inválido."})
		}
		lista, _, err := m.s.itens.Listar(ctx, itens.Produto, itens.Filtro{IDs: []uuid.UUID{u}, Page: 1, PerPage: 2, LojaID: loja})
		if err != nil {
			return nil, false, err
		}
		if len(lista) == 0 {
			return nil, false, apperr.NotFound("Produto")
		}
		return &lista[0], true, nil
	}
	if strings.TrimSpace(termo) == "" {
		return nil, false, nil
	}
	lista, _, err := m.s.itens.Listar(ctx, itens.Produto, itens.Filtro{Q: termo, Page: 1, PerPage: 6, Ativo: "true", LojaID: loja})
	if err != nil {
		return nil, false, err
	}
	switch {
	case len(lista) == 0:
		m.r.dizer("Nenhum produto encontrado com «" + termo + "». Diga o nome ou o código.")
		return nil, false, nil
	}
	if u := unico(lista, termo); u != nil {
		return u, true, nil
	}
	ops := make([]opc, len(lista))
	for i, it := range lista {
		ops[i] = opc{it.ID.String(), it.Nome, "saldo " + br.Quantidade(it.Estoque) + " " + it.UnidadeSigla + " · cód. " + it.Codigo}
	}
	pergunta := "Há mais de um produto para «" + termo + "». Qual deles?"
	if len(lista) == 1 {
		pergunta = "Há um produto semelhante a «" + termo + "». É este?"
	}
	m.escolha(c, campo, pergunta, ops)
	return nil, false, nil
}

type lojaAchada struct {
	id   uuid.UUID
	nome string
}

// loja acha uma loja da empresa a que a pessoa tem acesso, pelo nome (ou o id de um toque).
func (m *mod) loja(ctx context.Context, c *CmdModulo, campo, termo string) (*lojaAchada, bool, error) {
	var todas []lojaAchada
	err := m.s.db.Tx(ctx, func(tx pgx.Tx) error {
		ids, restrito, err := perms.Restrito(ctx, tx)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT id, nome FROM lojas WHERE ativo AND ($1::uuid[] IS NULL OR id = ANY($1)) ORDER BY nome`, lojasOuNil(ids, restrito))
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var l lojaAchada
			if err := rows.Scan(&l.id, &l.nome); err != nil {
				return err
			}
			todas = append(todas, l)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, false, err
	}
	if id, ok := c.Fixos[campo]; ok {
		for _, l := range todas {
			if l.id.String() == id {
				return &l, true, nil
			}
		}
		return nil, false, apperr.NotFound("Loja")
	}
	t := normaliza(termo)
	var cand []lojaAchada
	for _, l := range todas {
		nl := normaliza(l.nome)
		if nl == t {
			return &l, true, nil
		}
		if strings.Contains(nl, t) || strings.Contains(t, nl) {
			cand = append(cand, l)
		}
	}
	switch len(cand) {
	case 0:
		m.r.dizer("Nenhuma loja encontrada com o nome «" + termo + "» entre as suas lojas.")
		return nil, false, nil
	case 1:
		return &cand[0], true, nil
	}
	ops := make([]opc, len(cand))
	for i, l := range cand {
		ops[i] = opc{l.id.String(), l.nome, ""}
	}
	m.escolha(c, campo, "Há mais de uma loja para «"+termo+"». Qual delas?", ops)
	return nil, false, nil
}

// quantidadeNaUnidade confere que a quantidade falada vale na unidade do produto (a conversa só mexe na unidade base do estoque).
func (m *mod) quantidadeNaUnidade(c *CmdModulo, it *itens.ItemResumo) bool {
	if c.Unidade == "" || unidadesGenericas[c.Unidade] {
		return true
	}
	sigla := normaliza(it.UnidadeSigla)
	u := normaliza(c.Unidade)
	if u == sigla || strings.TrimSuffix(u, "s") == sigla || u == strings.TrimSuffix(sigla, "s") || strings.TrimSuffix(u, "es") == sigla {
		return true
	}
	m.r.dizer("«" + it.Nome + "» é contado em " + it.UnidadeSigla + ", não em " + c.Unidade + ". Diga a quantidade em " + it.UnidadeSigla + ".")
	return false
}

func qtdPositiva(s string) (decimal.Decimal, bool) {
	d, err := decimal.NewFromString(s)
	return d, err == nil && d.IsPositive()
}

var reDataISO = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
var reValorDec = regexp.MustCompile(`^\d+(\.\d+)?$`)

// valorLegivel mostra no cartão o que a pessoa lê (datas dd/mm/aaaa, dinheiro em R$, tipo por extenso); o argumento da ação não muda.
func valorLegivel(caminho, v string) string {
	campo := caminho
	if i := strings.LastIndex(caminho, "."); i >= 0 {
		campo = caminho[i+1:]
	}
	switch {
	case campo == "tipo":
		if r, ok := map[string]string{"entrada": "Entrada", "saida": "Saída", "pagar": "A pagar", "receber": "A receber"}[v]; ok {
			return r
		}
	case reDataISO.MatchString(v):
		return br.DataBR(v)
	case campo == "inicio" || campo == "fim" || campo == "quando" || campo == "prazo":
		if t, err := time.Parse(time.RFC3339, v); err == nil {
			return br.DataHoraBREm(t)
		}
	case (campo == "valor" || campo == "custo_unit" || campo == "preco") && reValorDec.MatchString(v):
		return brl(v)
	}
	return v
}
