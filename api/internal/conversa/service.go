package conversa

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/agenda"
	"nitrous/api/internal/ai"
	"nitrous/api/internal/assistente"
	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/condicoes"
	"nitrous/api/internal/estoque"
	"nitrous/api/internal/financeiro"
	"nitrous/api/internal/iagasto"
	"nitrous/api/internal/itens"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/edicao"
	"nitrous/api/internal/platform/limite"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/vendas"
)

type lockRef struct {
	sync.Mutex
	n int
}

type Service struct {
	db     *db.DB
	vendas *vendas.Service
	itens  *itens.Service
	cad    *cadastros.Service
	cond   *condicoes.Service
	reg    *ai.Registry
	ledger *iagasto.Ledger
	stt    Transcritor
	ia     *assistente.Service // CO-02
	fin    *financeiro.Service
	est    *estoque.Service
	agd    *agenda.Service

	leitor        LeitorLinhas      // CRM-G07: leitura de foto e PDF por IA (nil = desligada)
	limiteLeitura *limite.Limitador // CRM-G07: leituras de pedido por minuto e por pessoa
	// ClienteDoArquivo diz de qual cliente é o arquivo de uma mensagem da caixa de conversas (L6); nil = sem caixa de conversas.
	ClienteDoArquivo func(ctx context.Context, conversa, mensagem uuid.UUID) (*uuid.UUID, error)

	mu    sync.Mutex
	locks map[uuid.UUID]*lockRef
}

func New(d *db.DB, v *vendas.Service, it *itens.Service, cad *cadastros.Service, cond *condicoes.Service, reg *ai.Registry, ledger *iagasto.Ledger, stt Transcritor) *Service {
	l := limite.NovoLimitador(10, time.Minute) // 10 leituras por minuto por pessoa
	l.Teto = 10_000
	return &Service{db: d, vendas: v, itens: it, cad: cad, cond: cond, reg: reg, ledger: ledger, stt: stt, limiteLeitura: l, locks: map[uuid.UUID]*lockRef{}}
}

const permCriar = "vendas.orcamentos.criar"

// ---------- formatação ----------

// brl escreve «R$ 1.234,56».
func brl(s string) string { return br.ReaisSinalAntes(num.DecOuZero(s)) }

func normaliza(s string) string { return normalizar(s) }

// ---------- entrada ----------

func (s *Service) principal(ctx context.Context) (authctx.Principal, error) {
	pr, ok := authctx.From(ctx)
	if !ok || pr.Tipo != "usuario" || pr.UserID == uuid.Nil {
		return pr, apperr.Forbidden("A conversa que opera o ERP é só para pessoas logadas, não para chave de API.")
	}
	return pr, nil
}

// Estado devolve o pedido vivo aberto da pessoa (ou «nenhum»).
func (s *Service) Estado(ctx context.Context) (EstadoConversa, error) {
	if err := perms.Require(ctx, permCriar); err != nil {
		return EstadoConversa{}, err
	}
	pr, err := s.principal(ctx)
	if err != nil {
		return EstadoConversa{}, err
	}
	out := EstadoConversa{TranscricaoServidor: s.stt != nil}
	v, err := s.carregar(ctx, pr, false)
	if err != nil {
		return out, err
	}
	if v == nil {
		out.Pedido = PedidoVivo{Estado: "nenhum", Itens: []CartaoLinha{}}
		return out, nil
	}
	defer s.travar(v.ID)()
	out.Pedido, _, err = s.montarEstado(ctx, v)
	return out, err
}

type EstadoConversa struct {
	Pedido              PedidoVivo `json:"pedido"`
	TranscricaoServidor bool       `json:"transcricao_servidor" doc:"O servidor transcreve áudio (POST /ia/transcrever) para aparelhos sem reconhecimento de voz"`
}

// Executar roda um comando (frase ou toque). O interpretador local resolve o que puder, sem IA e sem custo; a IA só entra com usar_ia
// e só traduz a frase em comandos da mesma lista (nunca confirma nem cancela).
func (s *Service) Executar(ctx context.Context, in ComandoInput) (ComandoOutput, error) {
	// CO-02: comandos dos outros módulos (compras, financeiro, estoque, agenda) e os toques dos cartões deles. Só pessoas logadas.
	if pr, err := s.principal(ctx); err == nil {
		if out, ok, err := s.tentarModulo(ctx, pr, in); ok || err != nil {
			return out, err
		}
	}
	if err := perms.Require(ctx, permCriar); err != nil {
		return ComandoOutput{}, err
	}
	pr, err := s.principal(ctx)
	if err != nil {
		return ComandoOutput{}, err
	}
	pr.Canal = "ia"
	ctx = authctx.With(ctx, pr)
	v, err := s.carregar(ctx, pr, true)
	if err != nil {
		return ComandoOutput{}, err
	}
	defer s.travar(v.ID)()
	// outra requisição pode ter alterado o estado entre carregar e travar
	if v2, err := s.carregar(ctx, pr, true); err == nil && v2 != nil {
		v = v2
	}

	r := &resultado{}
	e := &execucao{s: s, v: v, r: r, codigo: strings.TrimSpace(in.CodigoGerente)}
	var cmds []Comando
	texto := strings.TrimSpace(in.Texto)
	switch {
	case in.Toque != nil:
		c, err := e.deToque(ctx, *in.Toque)
		if err != nil {
			return ComandoOutput{}, err
		}
		cmds = []Comando{c.cmd}
		e.toque = c
	default:
		if texto == "" {
			return ComandoOutput{}, apperr.InvalidMsg("Diga ou digite o que fazer.")
		}
		c := Interpretar(texto, v.Pendente != nil && v.Pendente.Tipo != "confirmar")
		if c.Acao == AcaoNada {
			if !in.UsarIA {
				return s.fechar(ctx, v, r, false, "", e)
			}
			cs, msg, err := s.traduzirComIA(ctx, texto)
			if err != nil {
				return ComandoOutput{}, err
			}
			r.usouIA, e.viaIA = true, true
			if len(cs) == 0 {
				r.entendido = false
				r.mensagem = msg
				return s.fechar(ctx, v, r, true, "", e)
			}
			cmds = cs
		} else {
			cmds = []Comando{c}
		}
	}
	e.in = in
	for i := 0; i < len(cmds); i++ {
		if err := e.rodar(ctx, cmds[i]); err != nil {
			if err == errTentarIA { // o termo não existe no catálogo: a IA tenta traduzir a frase inteira, uma vez
				cs, _, err2 := s.traduzirComIA(ctx, texto)
				e.viaIA, r.usouIA = true, true
				if err2 != nil && i == 0 { // nada foi feito ainda: o erro (teto, IA desligada) vale como está
					return ComandoOutput{}, err2
				}
				if err2 != nil {
					// o que já foi gravado fica; a pessoa recebe o resultado parcial e o motivo, não um erro que esconde o que mudou
					if a, ok := apperr.As(err2); ok {
						r.dizer(a.Msg)
					} else {
						r.dizer("A IA não respondeu agora. Os passos anteriores foram feitos.")
					}
					break
				}
				if len(cs) == 0 {
					r.dizer("Produto não encontrado. Diga outro nome ou o código.")
				}
				cmds = append(cmds[:i+1], cs...)
				continue
			}
			if a, ok := apperr.As(err); ok && r.mensagem != "" && a.Kind != apperr.KindForbidden {
				r.mensagem += " " + a.Msg
				break
			}
			return ComandoOutput{}, err
		}
	}
	r.entendido = true
	return s.fechar(ctx, v, r, r.usouIA, "", e)
}

// resultado junta o que os comandos de uma mesma mensagem produziram.
type resultado struct {
	entendido bool
	usouIA    bool
	mensagem  string
	cartoes   []Cartao
}

func (r *resultado) dizer(m string) {
	if r.mensagem != "" {
		r.mensagem += " "
	}
	r.mensagem += m
}

// cartao junta um cartão; o do carrinho (e o resumo) sempre ficam só na última versão.
func (r *resultado) cartao(c Cartao) {
	if c.Tipo == TipoCarrinho || c.Tipo == TipoResumo || c.Tipo == TipoConfirmacao || c.Tipo == TipoCondicoes {
		out := r.cartoes[:0]
		for _, x := range r.cartoes {
			if x.Tipo != c.Tipo {
				out = append(out, x)
			}
		}
		r.cartoes = out
	}
	r.cartoes = append(r.cartoes, c)
}

func (s *Service) fechar(ctx context.Context, v *vivo, r *resultado, usouIA bool, _ string, e *execucao) (ComandoOutput, error) {
	// frase que não foi entendida não muda o pedido: não mexe no updated_at (o «confirmo» e o «desfaz» dos outros módulos dependem dele)
	if r.entendido {
		if err := s.salvar(ctx, v); err != nil {
			return ComandoOutput{}, err
		}
	}
	est, _, err := s.montarEstado(ctx, v)
	if err != nil {
		return ComandoOutput{}, err
	}
	if r.cartoes == nil {
		r.cartoes = []Cartao{}
	}
	if !r.entendido && r.mensagem == "" {
		r.mensagem = "Não foi possível entender. Experimente «duas caixas de parafuso»,  «cliente Maria», «à vista» ou «tira o último»."
	}
	return ComandoOutput{Entendido: r.entendido, UsouIA: usouIA, Mensagem: r.mensagem, Cartoes: r.cartoes, Pedido: est}, nil
}

// ---------- estado do pedido ----------

func (s *Service) obterPedido(ctx context.Context, v *vivo) (*vendas.Pedido, error) {
	if v.PedidoID == nil {
		return nil, nil
	}
	p, err := s.vendas.Obter(ctx, vendas.Orcamento, *v.PedidoID)
	if err != nil {
		if a, ok := apperr.As(err); ok && a.Kind == apperr.KindNotFound { // apagado pela tela de Orçamentos
			v.PedidoID = nil
			v.Pilha = nil
			return nil, nil
		}
		return nil, err
	}
	// o cliente é o do orçamento: ele pode ter sido trocado na tela, e a cópia do pedido vivo não pode devolvê-lo ao anterior
	v.ClienteID = p.ClienteID
	return &p, nil
}

func (s *Service) montarEstado(ctx context.Context, v *vivo) (PedidoVivo, *vendas.Pedido, error) {
	out := PedidoVivo{Aberto: v.Estado == "aberto", Estado: v.Estado, Itens: []CartaoLinha{}, PodeDesfazer: len(v.Pilha) > 0}
	p, err := s.obterPedido(ctx, v)
	if err != nil {
		return out, nil, err
	}
	out.PodeDesfazer = len(v.Pilha) > 0
	out.ClienteID = v.ClienteID
	out.TemEscolha = v.Pendente != nil && v.Pendente.Tipo != "confirmar"
	if v.ClienteID != nil {
		out.ClienteNome, _ = s.nomeCliente(ctx, *v.ClienteID)
	}
	if v.CondicaoID != nil {
		if c, err := s.cond.Obter(ctx, *v.CondicaoID); err == nil {
			out.Condicao = c.Nome
		}
	} else if p != nil && p.Condicao == "avista" {
		out.Condicao = "À vista"
	}
	if p == nil {
		out.Total = "—"
		out.Itens = s.linhasSoltas(ctx, v.Soltos)
		return out, nil, nil
	}
	id := p.ID
	out.PedidoID = &id
	out.Numero = p.NumeroOrcamento
	out.Itens = s.linhas(ctx, *p)
	out.Total = brl(p.Total)
	if num.DecOuZero(p.Desconto).IsPositive() {
		out.Desconto = br.Quantidade(p.Desconto)
		if p.DescontoTipo == "percentual" {
			out.Desconto += "%"
		} else {
			out.Desconto = brl(p.Desconto)
		}
	}
	out.Link = "/orcamentos/" + p.ID.String()
	out.PodeConfirmar = len(p.Itens) > 0 && v.ClienteID != nil && v.Estado == "aberto"
	return out, p, nil
}

func (s *Service) nomeCliente(ctx context.Context, id uuid.UUID) (string, error) {
	var nome string
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		n, achou, err := db.NomeDeComExcluidos(ctx, tx, "pessoas", id)
		if err == nil && !achou {
			err = pgx.ErrNoRows
		}
		nome = n
		return err
	})
	return nome, err
}

func (s *Service) linhas(ctx context.Context, p vendas.Pedido) []CartaoLinha {
	ids := make([]uuid.UUID, 0, len(p.Itens))
	for _, it := range p.Itens {
		ids = append(ids, it.ItemID)
		if it.PaiID != nil {
			ids = append(ids, *it.PaiID)
		}
	}
	fotos := s.fotos(ctx, ids)
	out := make([]CartaoLinha, 0, len(p.Itens))
	for i, it := range p.Itens {
		l := CartaoLinha{Indice: i, ItemID: it.ItemID, Nome: it.Nome, Unidade: it.Unidade, Quantidade: br.Quantidade(it.Quantidade), ValorUnit: brl(it.ValorUnit), Subtotal: brl(it.Subtotal)}
		if it.Variacao != "" {
			l.Nome += " · " + it.Variacao
		}
		if it.EmCaixa() {
			l.Quantidade, l.Unidade, l.ValorUnit = br.Quantidade(it.EmbalagemQuantidade), it.EmbalagemSigla, brl(it.EmbalagemValor)
		}
		if f, ok := fotos[it.ItemID]; ok {
			l.FotoID = &f
		} else if it.PaiID != nil {
			if f, ok := fotos[*it.PaiID]; ok {
				l.FotoID = &f
			}
		}
		out = append(out, l)
	}
	return out
}

// linhasSoltas mostra os itens anotados antes do cliente (ainda não há orçamento, então sem preço).
func (s *Service) linhasSoltas(ctx context.Context, soltos []vendas.PedidoItemInput) []CartaoLinha {
	out := []CartaoLinha{}
	if len(soltos) == 0 {
		return out
	}
	ids := make([]uuid.UUID, 0, len(soltos))
	for _, it := range soltos {
		ids = append(ids, it.ItemID)
	}
	nomes := map[uuid.UUID]string{}
	_ = s.db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT i.id, i.nome || coalesce(' · ' || nullif(i.variacao, ''), '') FROM itens i WHERE i.id = ANY($1)`, ids)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id uuid.UUID
			var n string
			if err := rows.Scan(&id, &n); err != nil {
				return err
			}
			nomes[id] = n
		}
		return rows.Err()
	})
	fotos := s.fotos(ctx, ids)
	embs := s.embalagensDe(ctx, ids)
	for i, it := range soltos {
		l := CartaoLinha{Indice: i, ItemID: it.ItemID, Nome: nomes[it.ItemID], Quantidade: br.Quantidade(it.Quantidade), ValorUnit: "—", Subtotal: "—"}
		if f, ok := fotos[it.ItemID]; ok {
			l.FotoID = &f
		}
		if it.EmbalagemID != nil {
			for _, e := range embs[it.ItemID] {
				if e.ID == *it.EmbalagemID {
					l.Unidade = e.Sigla
				}
			}
		}
		out = append(out, l)
	}
	return out
}

func (s *Service) fotos(ctx context.Context, ids []uuid.UUID) map[uuid.UUID]uuid.UUID {
	out := map[uuid.UUID]uuid.UUID{}
	if len(ids) == 0 {
		return out
	}
	_ = s.db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT DISTINCT ON (entidade_id) entidade_id, id FROM anexos WHERE entidade IN ('produto:foto', 'servico:foto') AND entidade_id = ANY($1) ORDER BY entidade_id, ordem, created_at`, ids)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var item, foto uuid.UUID
			if err := rows.Scan(&item, &foto); err != nil {
				return err
			}
			out[item] = foto
		}
		return rows.Err()
	})
	return out
}

// ---------- gravação pelo service de vendas ----------

// aplicar altera o pedido vivo: lê o pedido de verdade, deixa o comando mudar a entrada e grava por Criar ou Atualizar (as mesmas regras:
// tabela de preço, desconto e alçada, loja, permissões). Guarda o retrato anterior para «desfazer». Sem itens, o pedido não existe:
// o cliente e a condição ficam só no estado da conversa.
func (s *Service) aplicar(ctx context.Context, v *vivo, codigo string, mut func(in *vendas.PedidoInput) error) (*vendas.Pedido, error) {
	atual, err := s.obterPedido(ctx, v)
	if err != nil {
		return nil, err
	}
	if atual != nil && atual.Travado {
		return nil, apperr.Conflict("Este orçamento está em «" + atual.Situacao.Nome + "», que não permite alterar os itens. Altere a situação na tela de Orçamentos.")
	}
	retrato := s.retrato(v, atual)
	in := s.entradaDe(v, atual)
	in.CodigoGerente = codigo
	if err := mut(&in); err != nil {
		return nil, err
	}
	v.ClienteID, v.CondicaoID = in.ClienteID, in.CondicaoPagamentoID
	var out vendas.Pedido
	switch {
	case atual == nil && (len(in.Itens) == 0 || in.ClienteID == nil):
		// sem item ou sem cliente o orçamento ainda não nasce: os itens ficam anotados na conversa
		if len(v.Soltos) > 0 || len(in.Itens) > 0 {
			v.Pilha = append(v.Pilha, retrato)
		}
		v.Soltos = in.Itens
		return nil, nil
	case len(in.Itens) == 0:
		if err := s.vendas.ExcluirNaVersao(ctx, vendas.Orcamento, atual.ID, atual.AtualizadoEm); err != nil {
			return nil, err
		}
		v.PedidoID = nil
		v.Pilha = append(v.Pilha, retrato)
		return nil, nil
	case atual == nil:
		out, err = s.vendas.Criar(ctx, vendas.Orcamento, in)
	default:
		// com a versão lida: se o orçamento mudou na tela entre a leitura e aqui, nada é gravado por cima (conferido com a linha travada)
		out, err = s.vendas.Atualizar(ctx, vendas.Orcamento, atual.ID, vendas.PedidoEdicao{PedidoInput: in, Precondicao: edicao.Precondicao{Versao: &atual.AtualizadoEm}})
	}
	if err != nil {
		return nil, err
	}
	id := out.ID
	v.PedidoID = &id
	v.Soltos = nil
	retrato.Depois = &out.AtualizadoEm
	v.Pilha = append(v.Pilha, retrato)
	return &out, nil
}

func (s *Service) entradaDe(v *vivo, p *vendas.Pedido) vendas.PedidoInput {
	if p == nil {
		in := vendas.PedidoInput{Data: br.Hoje(), ClienteID: v.ClienteID, CondicaoPagamentoID: v.CondicaoID, Condicao: "avista", Itens: append([]vendas.PedidoItemInput(nil), v.Soltos...)}
		if v.CondicaoID != nil {
			in.Condicao = "parcelado"
		}
		return in
	}
	in := vendas.InputDe(*p)
	in.Data = p.DataOrcamento
	sit := p.Situacao.ID
	in.SituacaoID = &sit
	in.CondicaoPagamentoID = p.CondicaoPagamentoID
	in.Parcelas = nil // regeradas pelas regras de vendas com o total novo
	if p.Condicao == "parcelado" && p.CondicaoPagamentoID == nil {
		in.Condicao = "avista"
	}
	return in
}

func (s *Service) retrato(v *vivo, p *vendas.Pedido) snap {
	sn := snap{ExistiaPedido: p != nil, ClienteID: v.ClienteID, CondicaoID: v.CondicaoID, Condicao: "avista", Itens: append([]vendas.PedidoItemInput(nil), v.Soltos...)}
	if p != nil {
		sn.Antes = &p.AtualizadoEm
		in := s.entradaDe(v, p)
		sn.Itens, sn.Condicao, sn.Desconto, sn.DescontoTipo = in.Itens, in.Condicao, in.Desconto, in.DescontoTipo
		sn.ClienteID, sn.CondicaoID = in.ClienteID, in.CondicaoPagamentoID
	}
	return sn
}

// desfazer volta ao retrato anterior (pelo mesmo service). O primeiro item desfeito apaga o rascunho que a conversa criou. Só volta sobre
// o que o próprio Assistente gravou: se o orçamento mudou fora (na tela, pelo link do cliente), recusa em vez de apagar a mudança.
func (s *Service) desfazer(ctx context.Context, v *vivo) (string, error) {
	tinha := v.PedidoID != nil
	atual, err := s.obterPedido(ctx, v)
	if err != nil {
		return "", err
	}
	if tinha && atual == nil { // apagado na tela: obterPedido já soltou o vínculo e a pilha
		v.Pendente = nil
		return "O orçamento foi excluído fora do Assistente, portanto não há o que desfazer.", nil
	}
	if len(v.Pilha) == 0 {
		return "", apperr.Conflict("Não há nada para desfazer.")
	}
	sn := v.Pilha[len(v.Pilha)-1]
	if atual != nil && atual.Travado {
		return "", apperr.Conflict("Este orçamento está em «" + atual.Situacao.Nome + "», que não permite alterar os itens. Altere a situação na tela de Orçamentos.")
	}
	if atual != nil && (sn.Depois == nil || !sn.Depois.Equal(atual.AtualizadoEm)) {
		return "", apperr.Conflict("Não é possível desfazer: o orçamento pode ter sido alterado fora do Assistente depois deste passo, e desfazer excluiria essa alteração. Ajuste pela tela de Orçamentos ou continue nesta conversa.")
	}
	var depois *time.Time
	switch {
	case !sn.ExistiaPedido:
		if atual != nil {
			if err := s.vendas.ExcluirNaVersao(ctx, vendas.Orcamento, atual.ID, atual.AtualizadoEm); err != nil {
				return "", err
			}
		}
		v.PedidoID = nil
		v.Soltos = sn.Itens
	case atual == nil:
		in := vendas.PedidoInput{Data: br.Hoje(), Itens: sn.Itens, ClienteID: sn.ClienteID, CondicaoPagamentoID: sn.CondicaoID, Condicao: sn.Condicao, Desconto: sn.Desconto, DescontoTipo: sn.DescontoTipo}
		in.ManterCaixas() // o retrato volta nas caixas em que estava (fator-61b)
		out, err := s.vendas.Criar(ctx, vendas.Orcamento, in)
		if err != nil {
			return "", err
		}
		id := out.ID
		v.PedidoID, depois = &id, &out.AtualizadoEm
	default:
		in := s.entradaDe(v, atual)
		in.Itens, in.ClienteID, in.CondicaoPagamentoID, in.Condicao, in.Desconto, in.DescontoTipo = sn.Itens, sn.ClienteID, sn.CondicaoID, sn.Condicao, sn.Desconto, sn.DescontoTipo
		in.ManterCaixas()
		out, err := s.vendas.Atualizar(ctx, vendas.Orcamento, atual.ID, vendas.PedidoEdicao{PedidoInput: in, Precondicao: edicao.Precondicao{Versao: &atual.AtualizadoEm}})
		if err != nil {
			return "", err
		}
		depois = &out.AtualizadoEm
	}
	v.ClienteID, v.CondicaoID = sn.ClienteID, sn.CondicaoID
	v.Pilha = v.Pilha[:len(v.Pilha)-1]
	// o passo anterior passa a valer sobre a versão de agora só se nada mudou fora entre ele e o que foi desfeito
	if n := len(v.Pilha); n > 0 && mesmaVersao(v.Pilha[n-1].Depois, sn.Antes) {
		v.Pilha[n-1].Depois = depois
	}
	v.Pendente = nil
	return "Ação desfeita.", nil
}

func mesmaVersao(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return a.Equal(*b)
}

// ---------- confirmação final ----------

func (s *Service) concluir(ctx context.Context, v *vivo, p vendas.Pedido) error {
	pr := authctx.Atual(ctx)
	v.Estado = "concluido"
	v.Pendente = nil
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		return audit.Log(ctx, tx, "ia", pr.UserID, "pedido_vivo_confirmado", map[string]any{"pedido_id": p.ID, "numero": p.NumeroOrcamento, "total": p.Total, "itens": len(p.Itens)})
	})
}
