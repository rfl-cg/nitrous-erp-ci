package vendas

import (
	"context"
	"fmt"
	"maps"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/estoque/movimento"
	"nitrous/api/internal/estoque/reserva"
	"nitrous/api/internal/itens"
	"nitrous/api/internal/notificacoes"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/anexo"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/busca"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
)

type FiltroPedidos struct {
	Q                    string `query:"q" doc:"Cliente, CPF/CNPJ ou número"`
	LojaID               string `query:"loja_id" doc:"Padrão: loja atual. «todas»: todas as lojas a que a pessoa tem acesso"`
	Numero               int64  `query:"numero" doc:"Código (número) do documento"`
	De                   string `query:"de" doc:"Data inicial (AAAA-MM-DD)"`
	Ate                  string `query:"ate" doc:"Data final (AAAA-MM-DD)"`
	EntregaDe            string `query:"entrega_de"`
	EntregaAte           string `query:"entrega_ate"`
	SituacaoID           string `query:"situacao_id"`
	ClienteID            string `query:"cliente_id"`
	VendedorID           string `query:"vendedor_id"`
	ValorDe              string `query:"valor_de" doc:"Apenas documentos com total a partir deste valor (R$)"`
	ValorAte             string `query:"valor_ate" doc:"Apenas documentos com total até este valor (R$)"`
	ItemID               string `query:"item_id" doc:"Documentos com este produto (ou variação dele) ou serviço"`
	CentroCustoID        string `query:"centro_custo_id"`
	CanalID              string `query:"canal_id"`
	Vencidos             bool   `query:"vencidos" doc:"Apenas orçamentos com a validade em data já vencida (OE-04)"`
	MotivoPerdaID        string `query:"motivo_perda_id" doc:"Apenas orçamentos com este motivo de perda (OE-04)"`
	Tipo                 string `query:"tipo" enum:"produto,servico," doc:"Venda de produtos ou de serviços"`
	TransportadoraID     string `query:"transportadora_id" doc:"Documentos transportados por esta transportadora"`
	AguardandoAssinatura bool   `query:"aguardando_assinatura" doc:"Apenas documentos cuja situação exige assinatura e que ainda não têm aceite (ASS-01)"`
	CampoExtra           string `query:"campo_extra" doc:"Id do campo extra para filtrar"`
	ValorExtra           string `query:"valor_extra" doc:"Valor do campo extra (contém)"`
	Colunas              string `query:"colunas" doc:"Colunas extras da lista, separadas por vírgula: nfe, pagamento, separacao, origem, itens, margem (apenas com relatorios.custos.ver), atividade. Apenas o solicitado é calculado"`
	Page                 int    `query:"page" default:"1" minimum:"1"`
	PerPage              int    `query:"per_page" minimum:"1" maximum:"500"`
}

// sqlAprovacaoDoCampo diz, do pedido «p» que veio do campo, o que houve com o último pedido de aprovação dele (o escalado não conta:
// quem vale é o que o substituiu): «pendente», «recusada», «vencida», «cancelada» ou nada. O encerrado só vale enquanto o pedido é o
// mesmo que foi avaliado; editado, aprovado depois ou já vendido, não marca. A data que ordena é a da decisão, a do vencimento ou a do
// pedido; o que ainda espera sem prazo é o mais novo.
const sqlAprovacaoDoCampo = `CASE WHEN p.numero_venda IS NULL AND EXISTS(SELECT FROM aprovacoes c WHERE c.tipo='venda' AND c.alvo_id=p.id AND c.offline_id IS NOT NULL) THEN
 (SELECT CASE WHEN a.estado='pendente' AND (a.expira_em IS NULL OR a.expira_em>now()) THEN 'pendente'
   WHEN NOT app_hash_confere(a.hash_alvo, a.tipo, a.alvo_id) THEN ''
   WHEN a.estado='rejeitada' THEN 'recusada'
   WHEN a.estado='cancelada' THEN 'cancelada'
   WHEN a.estado='expirada' OR a.estado IN ('pendente','aprovada') AND a.consumida_em IS NULL AND a.expira_em<=now() THEN 'vencida'
   ELSE '' END
  FROM aprovacoes a WHERE a.tipo='venda' AND a.alvo_id=p.id AND a.estado<>'escalada'
  ORDER BY coalesce(a.decidida_em, CASE WHEN a.estado IN ('pendente','expirada') THEN coalesce(a.expira_em, 'infinity') END, a.solicitada_em) DESC,
   a.estado='cancelada', a.solicitada_em DESC LIMIT 1) END`

type PedidoResumo struct {
	AguardandoAprovacao bool                 `json:"aguardando_aprovacao,omitempty" required:"false" doc:"Orçamento de campo com pedido de aprovação pendente"`
	AprovacaoEncerrada  string               `json:"aprovacao_encerrada,omitempty" required:"false" enum:"recusada,vencida,cancelada" doc:"Orçamento de campo cujo último pedido de aprovação, para o pedido como está, foi recusado, venceu ou foi cancelado"`
	AtualizadoEm        time.Time            `json:"atualizado_em"`
	ID                  uuid.UUID            `json:"id"`
	Etapa               string               `json:"etapa"`
	Tipo                string               `json:"tipo"`
	Numero              int64                `json:"numero" doc:"Número na etapa da lista"`
	NumeroOrcamento     *int64               `json:"numero_orcamento"`
	NumeroVenda         *int64               `json:"numero_venda"`
	ClienteID           *uuid.UUID           `json:"cliente_id"`
	ClienteNome         string               `json:"cliente_nome"`
	ClienteFantasia     string               `json:"cliente_fantasia"`
	Data                string               `json:"data"`
	PrazoEntrega        string               `json:"prazo_entrega"`
	Situacao            SituacaoPedidoResumo `json:"situacao"`
	Total               string               `json:"total"`
	LojaID              uuid.UUID            `json:"loja_id"`
	LojaNome            string               `json:"loja_nome"`
	VendedorNome        string               `json:"vendedor_nome"`
	Travado             bool                 `json:"travado"`
	ValidadeAte         string               `json:"validade_ate" doc:"Apenas orçamento: validade em data (OE-04)"`
	Vencido             bool                 `json:"vencido" doc:"Apenas orçamento: validade vencida (OE-04)"`
	MotivoPerda         string               `json:"motivo_perda" doc:"Apenas orçamento (OE-04)"`
	AssinaturaPendente  bool                 `json:"assinatura_pendente" doc:"A situação exige assinatura e o documento ainda não tem aceite (ASS-01)"`
	Importado           bool                 `json:"importado" doc:"V-02b: veio de planilha (histórico)"`

	// Colunas extras: só vêm preenchidas quando pedidas em `colunas`.
	Notas       []NotaListaPedido     `json:"notas,omitempty" required:"false" doc:"Colunas=nfe (apenas venda): NF-e e NFC-e do pedido"`
	Pagamento   *PagamentoListaPedido `json:"pagamento,omitempty" required:"false" doc:"Colunas=pagamento"`
	Entrega     *EntregaListaPedido   `json:"entrega,omitempty" required:"false" doc:"Colunas=separacao (apenas venda)"`
	CanalNome   string                `json:"canal_nome,omitempty" required:"false" doc:"Colunas=origem: canal de venda do pedido"`
	CanalOrigem string                `json:"canal_origem,omitempty" required:"false" doc:"Colunas=origem: normal ou canal (marketplace)"`
	ItensQtd    *int                  `json:"itens_qtd,omitempty" required:"false" doc:"Colunas=itens: linhas que entram no total (opcional não aceito não é incluído)"`
	MargemPct   string                `json:"margem_pct,omitempty" required:"false" doc:"Colunas=margem; apenas com relatorios.custos.ver" sensivel:"custo"`
	Atividade   *AtividadeListaPedido `json:"atividade,omitempty" required:"false" doc:"Colunas=atividade: último fato registrado"`
}

type ResumoSituacaoPedido struct {
	SituacaoID uuid.UUID `json:"situacao_id"`
	Nome       string    `json:"nome"`
	Cor        string    `json:"cor"`
	Quantidade int       `json:"quantidade"`
	Total      string    `json:"total"`
}

type PaginaPedidos struct {
	Items     []PedidoResumo         `json:"items"`
	Total     int                    `json:"total"`
	Soma      string                 `json:"soma" doc:"Soma dos valores filtrados"`
	Page      int                    `json:"page"`
	PerPage   int                    `json:"per_page"`
	UltimoEm  *time.Time             `json:"ultimo_em" doc:"Data do registro mais recente, sem o período"`
	Situacoes []ResumoSituacaoPedido `json:"situacoes" doc:"Quantidade e total por situação no período"`
}

func (s *Service) Listar(ctx context.Context, etapa string, fl FiltroPedidos) (PaginaPedidos, error) {
	if err := perms.Require(ctx, perm(etapa, "ver")); err != nil {
		return PaginaPedidos{}, err
	}
	jan := s.db.Janela(ctx, fl.Page, fl.PerPage, 500)
	page, per := jan.Page, jan.Per
	out := PaginaPedidos{Items: []PedidoResumo{}, Page: page, PerPage: per, Situacoes: []ResumoSituacaoPedido{}, Soma: "0.00"}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		lojas, filtrar, err := perms.FiltroLojas(ctx, tx, fl.LojaID) // «todas» continua presa às lojas da pessoa
		if err != nil {
			return err
		}
		sit, numCol, dataCol := "p.situacao_venda_id", "p.numero_venda", "p.data_venda"
		cs := db.NovasCondicoes("p.deleted_at IS NULL")
		condicaoDasLojas(cs, fl.LojaID, lojas, filtrar)
		if etapa == Orcamento {
			sit, numCol, dataCol = "p.situacao_orcamento_id", "p.numero_orcamento", "p.data_orcamento"
			cs.Raw("p.numero_orcamento IS NOT NULL")
		} else {
			cs.Raw(CondicaoEtapaVendaSQL)
		}
		situacaoFiltrada := false
		f := apperr.Fields{} // filtro ilegível é 422: nunca descartado (a lista voltaria inteira)
		if id, ok := db.IDFiltro(f, "situacao_id", fl.SituacaoID); ok {
			cs.Add(sit+" = ?", id)
			situacaoFiltrada = true
		}
		maps.Copy(f, CondicoesPedido(fl, cs.Add))
		// PERM-05: o escopo de registro da pessoa (só os meus, da equipe). Sem restrição configurada não acrescenta nada.
		pred, err := acesso.Escopo(ctx, tx, dominioDaEtapa(etapa), acesso.OpVer)
		if err != nil {
			return err
		}
		pred.Aplicar(cs, "p")
		if etapa == Orcamento {
			if fl.Vencidos {
				cs.Add("(p.validade_ate IS NOT NULL AND p.numero_venda IS NULL AND p.validade_ate < ?::date)", br.Hoje())
			}
			if id, ok := db.IDFiltro(f, "motivo_perda_id", fl.MotivoPerdaID); ok {
				cs.Add("p.motivo_perda_id = ?", id)
			}
		}
		if fl.AguardandoAssinatura {
			cs.Raw("(" + sqlAssinaturaPendente + ")")
		}
		if id, ok := db.IDFiltro(f, "item_id", fl.ItemID); ok {
			// D-09, plano D: resolva as variações uma vez para usar (tenant_id, item_id).
			cs.Add("EXISTS (SELECT 1 FROM pedido_itens x WHERE x.pedido_id = p.id AND x.item_id = ANY(ARRAY(SELECT i.id FROM itens i WHERE i.id = ? OR i.pai_id = ?)))", id)
		}
		if fl.Numero > 0 {
			cs.Add(numCol+" = ?", fl.Numero)
		}
		if fl.CampoExtra != "" && strings.TrimSpace(fl.ValorExtra) != "" {
			defs, err := cadastros.DefsExtras(ctx, tx, string(etapa))
			if err != nil {
				return err
			}
			cadastros.ContemExtra(cs, "p.campos_extras", fl.CampoExtra, defs[fl.CampoExtra], fl.ValorExtra)
		}
		termos := busca.Termos(fl.Q)
		fuzzy, err := busca.Sonda(ctx, tx, "pedidos", "busca", termos) // achou pouco: soma os parecidos (erro de digitação)
		if err != nil {
			return err
		}
		colBusca := "p.busca"
		if acesso.Restrito(ctx, acesso.ClassePessoal) { // PERM-17: p.busca leva o documento, e pedaços dele o revelariam
			cliente := busca.NomeNoSuporte(ctx, "concat_ws(' ', x.nome, x.razao_social)")
			colBusca, fuzzy = busca.SemAcento("(coalesce((SELECT "+cliente+" FROM pessoas x WHERE x.id = p.cliente_id), '') || ' ' || coalesce(p.numero_orcamento::text, '') || ' ' || coalesce(p.numero_venda::text, ''))"), false
		}
		if c, a := busca.Todas(colBusca, termos, fuzzy, false, cs.Args); c != "" {
			cs.Onde, cs.Args = append(cs.Onde, c), a
		}
		if fl.ValorDe != "" {
			cs.Add("p.total >= ?", num.Moeda(f, "valor_de", fl.ValorDe))
		}
		if fl.ValorAte != "" {
			cs.Add("p.total <= ?", num.Moeda(f, "valor_ate", fl.ValorAte))
		}
		if d := num.Data(f, "entrega_de", fl.EntregaDe, false); d != nil {
			cs.Add("p.prazo_entrega >= ?", *d)
		}
		if d := num.Data(f, "entrega_ate", fl.EntregaAte, false); d != nil {
			cs.Add("p.prazo_entrega <= ?", *d)
		}
		semPeriodo := strings.Join(cs.Onde, " AND ")
		nSem := len(cs.Args)
		if d := num.Data(f, "de", fl.De, false); d != nil {
			cs.Add(dataCol+" >= ?", *d)
		}
		if d := num.Data(f, "ate", fl.Ate, false); d != nil {
			cs.Add(dataCol+" <= ?", *d)
		}
		if err := f.Err(); err != nil {
			return err
		}
		from := ` FROM pedidos p JOIN lojas l ON l.id = p.loja_id JOIN situacoes_pedido s ON s.id = ` + sit + `
			LEFT JOIN pessoas c ON c.id = p.cliente_id LEFT JOIN funcionarios f ON f.id = p.vendedor_id`
		comPeriodo := strings.Join(cs.Onde, " AND ")
		// resumo por situação (inclusive as ocultas), antes de esconder as que não aparecem na listagem
		rows, err := tx.Query(ctx, `SELECT s.id, s.nome, s.cor, count(*)::int, coalesce(sum(p.total),0)`+from+` WHERE `+comPeriodo+` GROUP BY s.id, s.nome, s.cor, s.ordem ORDER BY s.ordem`, cs.Args...)
		if err != nil {
			return err
		}
		out.Situacoes, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (ResumoSituacaoPedido, error) {
			var x ResumoSituacaoPedido
			var t decimal.Decimal
			err := r.Scan(&x.SituacaoID, &x.Nome, &x.Cor, &x.Quantidade, &t)
			x.Total = num.S2(t)
			return x, err
		})
		if err != nil {
			return err
		}
		if !situacaoFiltrada {
			comPeriodo += " AND s.exibir_listagem"
			semPeriodo += " AND s.exibir_listagem"
		}
		var soma decimal.Decimal
		if err := tx.QueryRow(ctx, `SELECT count(*)::int, coalesce(sum(p.total),0)`+from+` WHERE `+comPeriodo, cs.Args...).Scan(&out.Total, &soma); err != nil {
			return err
		}
		out.Soma = num.S2(soma)
		if err := tx.QueryRow(ctx, `SELECT max(`+dataCol+`)::timestamptz`+from+` WHERE `+semPeriodo, cs.Args[:nSem]...).Scan(&out.UltimoEm); err != nil {
			return err
		}
		// na rodada tolerante, quem casa exato vem antes dos parecidos
		ordemExatos, argsSel := "", cs.Args
		if fuzzy {
			var c string
			c, argsSel = busca.Todas("p.busca", termos, false, false, append([]any(nil), cs.Args...))
			ordemExatos = "(CASE WHEN " + c + " THEN 0 ELSE 1 END), "
		}
		// x:ok sql: numCol/dataCol são dois literais por etapa; ordemExatos é CASE de busca.Todas; janela por inteiros
		rows, err = tx.Query(ctx, `SELECT p.id, p.etapa, p.tipo, coalesce(`+numCol+`,0), p.numero_orcamento, p.numero_venda, p.cliente_id, coalesce(c.razao_social, c.nome, ''), coalesce(c.nome,''),
				`+dataCol+`, p.prazo_entrega, s.id, s.nome, s.cor, s.permite_edicao, s.lanca_estoque, s.lanca_financeiro, s.exibir_link, s.sugere_venda_id, s.cancela,
				p.total, p.loja_id, l.nome, coalesce(f.nome,''), p.estoque_lancado, p.updated_at, `+sqlAssinaturaPendente+`, p.importado`+from+` WHERE `+comPeriodo+
			// o número se repete entre as lojas: o id fecha a ordem, senão as páginas e a exportação repetem um e perdem outro
			fmt.Sprintf(` ORDER BY %s%s DESC NULLS LAST, %s DESC, p.id DESC`, ordemExatos, dataCol, numCol)+jan.SQL(), argsSel...)
		if err != nil {
			return err
		}
		out.Items, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (PedidoResumo, error) {
			var x PedidoResumo
			var d, pr *time.Time
			var t decimal.Decimal
			var lancado bool
			err := r.Scan(&x.ID, &x.Etapa, &x.Tipo, &x.Numero, &x.NumeroOrcamento, &x.NumeroVenda, &x.ClienteID, &x.ClienteNome, &x.ClienteFantasia,
				&d, &pr, &x.Situacao.ID, &x.Situacao.Nome, &x.Situacao.Cor, &x.Situacao.PermiteEdicao, &x.Situacao.LancaEstoque, &x.Situacao.LancaFinanceiro,
				&x.Situacao.ExibirLink, &x.Situacao.SugereVendaID, &x.Situacao.Cancela, &t, &x.LojaID, &x.LojaNome, &x.VendedorNome, &lancado, &x.AtualizadoEm, &x.AssinaturaPendente, &x.Importado)
			x.Data, x.PrazoEntrega, x.Total = num.DStr(d), num.DStr(pr), num.S2(t)
			x.Travado = x.Etapa == Venda && travado(x.Situacao, lancado)
			return x, err
		})
		if err != nil {
			return err
		}
		if err := carregarColunas(ctx, tx, etapa, lerColunas(ctx, fl.Colunas), out.Items); err != nil {
			return err
		}
		if etapa != Orcamento || len(out.Items) == 0 {
			return nil
		}
		ids := make([]uuid.UUID, len(out.Items))
		for i, it := range out.Items {
			ids[i] = it.ID
		}
		// x:ok sql: sqlAprovacaoDoCampo é constante do pacote; ids e data em $n
		rows, err = tx.Query(ctx, `SELECT p.id, coalesce(p.validade_ate::text, ''), coalesce(m.nome, ''), (p.validade_ate IS NOT NULL AND p.numero_venda IS NULL AND p.validade_ate < $2::date),
 coalesce(`+sqlAprovacaoDoCampo+`, '')
			FROM pedidos p LEFT JOIN motivos_perda m ON m.id = p.motivo_perda_id WHERE p.id = ANY($1)`, ids, br.Hoje())
		if err != nil {
			return err
		}
		type extra struct {
			ate, motivo, aprovacao string
			vencido                bool
		}
		extras := map[uuid.UUID]extra{}
		for rows.Next() {
			var id uuid.UUID
			var e extra
			if err := rows.Scan(&id, &e.ate, &e.motivo, &e.vencido, &e.aprovacao); err != nil {
				rows.Close()
				return err
			}
			extras[id] = e
		}
		rows.Close()
		for i := range out.Items {
			e := extras[out.Items[i].ID]
			if e.aprovacao == "pendente" {
				out.Items[i].AguardandoAprovacao = true
			} else {
				out.Items[i].AprovacaoEncerrada = e.aprovacao
			}
			out.Items[i].ValidadeAte, out.Items[i].MotivoPerda, out.Items[i].Vencido = e.ate, e.motivo, e.vencido
		}
		return rows.Err()
	})
	return out, err
}

// condicaoDasLojas põe na consulta as lojas pedidas em `loja_id`, já conferidas por perms.FiltroLojas.
func condicaoDasLojas(cs *db.Condicoes, lojaID string, lojas []uuid.UUID, filtrar bool) {
	switch {
	case !filtrar: // «todas», sem restrição: a lista das lojas da empresa deixa o índice (tenant_id, loja_id, data) servir
		cs.Raw("p.loja_id = ANY(ARRAY(SELECT id FROM lojas))")
	case lojaID == "todas":
		cs.Add("p.loja_id = ANY(?)", lojas)
	default:
		cs.Add("p.loja_id = ?", lojas[0])
	}
}

// ---------- Histórico (eventos) ----------

func (s *Service) Eventos(ctx context.Context, etapa string, id uuid.UUID) ([]audit.Evento, error) {
	if err := perms.Require(ctx, perm(etapa, "ver")); err != nil {
		return nil, err
	}
	var out []audit.Evento
	err := s.db.Tx(ctx, func(tx pgx.Tx) (err error) {
		if err = exigirLojaDoPedido(ctx, tx, id); err != nil {
			return
		}
		out, err = audit.List(ctx, tx, "pedido", id)
		return
	})
	if out == nil {
		out = []audit.Evento{}
	}
	return out, err
}

// ---------- Anotações ----------

type AnotacaoPedido struct {
	ID       uuid.UUID   `json:"id"`
	Texto    string      `json:"texto"`
	Mencoes  []uuid.UUID `json:"mencoes"`
	AtorNome string      `json:"ator_nome"`
	CriadoEm time.Time   `json:"criado_em"`
}

type AnotacaoPedidoInput struct {
	Texto   string      `json:"texto" minLength:"1" maxLength:"4000"`
	Mencoes []uuid.UUID `json:"mencoes,omitempty" maxItems:"200" required:"false" doc:"Usuários mencionados com @"`
}

// exigirLojaDoPedido recusa o pedido de uma loja a que o usuário não tem acesso (pedido que não existe ou é de outra empresa dá 404: PEN01-F04).
func exigirLojaDoPedido(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
	var loja uuid.UUID
	var etapa string
	if err := tx.QueryRow(ctx, `SELECT loja_id, etapa FROM pedidos WHERE id = $1 AND deleted_at IS NULL`, id).Scan(&loja, &etapa); err != nil {
		if err == pgx.ErrNoRows {
			return apperr.NotFound("Pedido")
		}
		return err
	}
	if err := perms.RequireLoja(ctx, tx, loja); err != nil {
		return err
	}
	return acesso.ExigirRegistro(ctx, tx, dominioDaEtapa(etapa), acesso.OpVer, id, "Pedido") // PERM-05: fora do escopo da pessoa é 404
}

// dominioDaEtapa é o domínio de escopo de registro do pedido (a regra é a de acesso.DominioDaEtapa, partilhada com as menções).
func dominioDaEtapa(etapa string) acesso.Dominio { return acesso.DominioDaEtapa(etapa) }

func (s *Service) Anotacoes(ctx context.Context, etapa string, id uuid.UUID) ([]AnotacaoPedido, error) {
	if err := perms.Require(ctx, perm(etapa, "ver")); err != nil {
		return nil, err
	}
	var out []AnotacaoPedido
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := exigirLojaDoPedido(ctx, tx, id); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT id, texto, mencoes, coalesce(ator_nome,''), created_at FROM anotacoes WHERE entidade = 'pedido' AND entidade_id = $1 ORDER BY created_at`, id)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, pgx.RowToStructByPos[AnotacaoPedido])
		return err
	})
	if out == nil {
		out = []AnotacaoPedido{}
	}
	return out, err
}

func (s *Service) Anotar(ctx context.Context, etapa string, id uuid.UUID, in AnotacaoPedidoInput) (AnotacaoPedido, error) {
	if err := perms.Require(ctx, perm(etapa, "ver")); err != nil {
		return AnotacaoPedido{}, err
	}
	if f := (apperr.Fields{}); !texto.CabeLista(f, "mencoes", len(in.Mencoes), texto.MaxDestinatarios, "A lista de menções") {
		return AnotacaoPedido{}, f.Err()
	}
	p := authctx.Atual(ctx)
	a := AnotacaoPedido{ID: uuid.Must(uuid.NewV7()), Texto: strings.TrimSpace(in.Texto), Mencoes: in.Mencoes, AtorNome: p.Nome, CriadoEm: time.Now()}
	if a.Mencoes == nil {
		a.Mencoes = []uuid.UUID{}
	}
	if a.Texto == "" {
		return a, apperr.Invalid(map[string]string{"texto": "Informe o comentário."})
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) (err error) {
		defer func() {
			if err == nil {
				// ID próprio (aqui e nos envios e revisões): app_aprovacao_elegivel tira do aprovador quem tem linha no audit_log do
				// documento depois do pedido de aprovação, e comentar não pode tirar ninguém
				err = audit.Log(ctx, tx, "anotacao", a.ID, "criada", map[string]any{"entidade": "pedido", "entidade_id": id})
			}
		}()
		if _, err := obterPedido(ctx, tx, id, false); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO anotacoes (id, tenant_id, entidade, entidade_id, texto, mencoes, ator_id, ator_nome) VALUES ($1, app_tenant(), 'pedido', $2, $3, $4, $5, $6)`,
			a.ID, id, a.Texto, a.Mencoes, p.AtorID(), p.Nome)
		if err != nil {
			return err
		}
		return notificacoes.AvisarMencoesTx(ctx, tx, notificacoes.EntidadePedido, id, a.ID, a.Texto, a.Mencoes)
	})
	return a, err
}

// ---------- Item para a linha do pedido ----------

type PrecoTabelaVenda struct {
	TabelaID uuid.UUID `json:"tabela_id"`
	Nome     string    `json:"nome"`
	Padrao   bool      `json:"padrao"`
	Valor    string    `json:"valor"`
	DaLoja   bool      `json:"da_loja,omitempty" required:"false" doc:"Tabela própria da loja consultada (ausente nas demais)"`
}

type VariacaoOpcao struct {
	ItemID   uuid.UUID `json:"item_id"`
	Variacao string    `json:"variacao"`
	Codigo   string    `json:"codigo"`
	Estoque  string    `json:"estoque" doc:"Saldo na loja atual"`
}

type ItemParaVendaInfo struct {
	AvisoVenda      string             `json:"aviso_venda" doc:"OE-05: aviso do cadastro do item (a variação herda o do produto pai)"`
	ID              uuid.UUID          `json:"id"`
	Tipo            string             `json:"tipo"`
	Nome            string             `json:"nome"`
	Codigo          string             `json:"codigo"`
	Unidade         string             `json:"unidade"`
	PaiID           *uuid.UUID         `json:"pai_id"`
	FotoID          *uuid.UUID         `json:"foto_id,omitempty" doc:"Foto principal do produto (GET /campo/foto/{id})"`
	Variacao        string             `json:"variacao"`
	PossuiVariacoes bool               `json:"possui_variacoes" doc:"Se verdadeiro, escolha uma das variações"`
	Variacoes       []VariacaoOpcao    `json:"variacoes"`
	Composicao      bool               `json:"composicao" doc:"Kit: a venda baixa os componentes"`
	ControlaLote    bool               `json:"controla_lote" doc:"OE-26: o produto controla lote e validade (a linha pode escolher o lote)"`
	Custo           string             `json:"custo" sensivel:"custo"`
	Estoque         string             `json:"estoque" doc:"Saldo na loja atual"`
	Reservado       string             `json:"reservado,omitempty" required:"false" doc:"OE-32: reservado por orçamento aprovado e venda sem baixa. Só aparece quando alguma loja da empresa reserva estoque"`
	Disponivel      string             `json:"disponivel,omitempty" required:"false" doc:"OE-32: Disponível = saldo − reservado. Só aparece quando alguma loja da empresa reserva estoque"`
	Precos          []PrecoTabelaVenda `json:"precos"`
}

// ItemParaVenda traz o que a linha precisa: preços por tabela da loja, saldo e variações. `lojaIn` é a loja do documento
// (TROCA-LOJA-63: a da tela pode não ser a da sessão); uuid.Nil = a loja ativa.
func (s *Service) ItemParaVenda(ctx context.Context, id, lojaIn uuid.UUID) (ItemParaVendaInfo, error) {
	if err := perms.Require(ctx, "vendas.orcamentos.ver|vendas.vendas.ver"); err != nil {
		return ItemParaVendaInfo{}, err
	}
	var it ItemParaVendaInfo
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if lojaIn != uuid.Nil {
			f := apperr.Fields{}
			if err := db.ConferirIds(ctx, tx, f, "loja_id", db.Lojas, "A loja não existe.", lojaIn); err != nil {
				return err
			}
			if err := f.Err(); err != nil {
				return err
			}
		}
		loja, err := perms.LojaAlvo(ctx, tx, lojaIn)
		if err != nil {
			return err
		}
		var custo, estoque, reservado decimal.Decimal
		err = tx.QueryRow(ctx, `SELECT i.id, i.tipo, i.nome, i.codigo, coalesce(u.sigla,''), i.pai_id, coalesce(i.variacao,''), i.possui_variacoes, i.possui_composicao, i.controla_lote,
				`+movimento.CustoLojaSQL("$2")+`, `+movimento.SaldoLojaSQL("i.id", "$2")+`, `+reserva.SQLReservado("i.id", "$2::uuid")+`, `+anexo.FotoItem("i.id", "i.pai_id")+`
			FROM itens i LEFT JOIN unidades u ON u.id = coalesce(i.unidade_id, (SELECT x.unidade_id FROM itens x WHERE x.id = i.pai_id))
			WHERE i.id = $1 AND i.deleted_at IS NULL`, id, loja).
			Scan(&it.ID, &it.Tipo, &it.Nome, &it.Codigo, &it.Unidade, &it.PaiID, &it.Variacao, &it.PossuiVariacoes, &it.Composicao, &it.ControlaLote, &custo, &estoque, &reservado, &it.FotoID)
		if err == pgx.ErrNoRows {
			return apperr.NotFound("Item")
		}
		if err != nil {
			return err
		}
		it.Custo = dinheiro(custo)
		it.Estoque = num.TextoComCasas(estoque, 3)
		if comReserva, err := reserva.EmpresaReserva(ctx, tx); err != nil {
			return err
		} else if comReserva {
			it.Reservado, it.Disponivel = num.TextoComCasas(reservado, 3), num.TextoComCasas(estoque.Sub(reservado), 3)
		}
		if !podeVerCusto(ctx) { // OE-03: custo só para quem tem relatorios.custos.ver
			it.Custo = ""
		}
		if err := tx.QueryRow(ctx, `SELECT coalesce(nullif(i.aviso_venda, ''), pai.aviso_venda, '') FROM itens i LEFT JOIN itens pai ON pai.id = i.pai_id WHERE i.id = $1`, id).Scan(&it.AvisoVenda); err != nil {
			return err
		}
		pai := id
		if it.PaiID != nil {
			pai = *it.PaiID
		}
		vars, err := variacoesDosPais(ctx, tx, []uuid.UUID{pai}, loja)
		if err != nil {
			return err
		}
		it.Variacoes = vars[pai]
		precos, err := precosDosItens(ctx, tx, []uuid.UUID{id}, loja)
		it.Precos = precos[id]
		return err
	})
	if it.Variacoes == nil {
		it.Variacoes = []VariacaoOpcao{}
	}
	if it.Precos == nil {
		it.Precos = []PrecoTabelaVenda{}
	}
	return it, err
}

// variacoesDosPais traz as variações ativas de cada produto, com o saldo na loja (em lote, para o catálogo e para a linha do pedido).
func variacoesDosPais(ctx context.Context, tx pgx.Tx, pais []uuid.UUID, loja uuid.UUID) (map[uuid.UUID][]VariacaoOpcao, error) {
	rows, err := tx.Query(ctx, `SELECT v.pai_id, v.id, coalesce(v.variacao,''), v.codigo, coalesce((SELECT atual FROM item_lojas WHERE item_id = v.id AND loja_id = $2), 0)
		FROM itens v WHERE v.pai_id = ANY($1) AND v.deleted_at IS NULL AND v.ativo ORDER BY v.codigo`, pais, loja)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[uuid.UUID][]VariacaoOpcao{}
	for rows.Next() {
		var pai uuid.UUID
		var v VariacaoOpcao
		var estoque decimal.Decimal
		if err := rows.Scan(&pai, &v.ItemID, &v.Variacao, &v.Codigo, &estoque); err != nil {
			return nil, err
		}
		v.Estoque = num.TextoComCasas(estoque, 3)
		out[pai] = append(out[pai], v)
	}
	return out, rows.Err()
}

// precosDosItens traz, por item, o preço em cada tabela que a loja usa (ou em todas, se a tabela não tem loja marcada).
// Na loja com preço próprio, a tabela dela é a marcada como padrão quando o item tem preço nela; sem preço, ela mostra o da tabela
// padrão (itens.PrecoPadraoDaPropriaSQL) e a padrão continua marcada. A tela do pedido e o app de campo partem daqui.
func precosDosItens(ctx context.Context, tx pgx.Tx, ids []uuid.UUID, loja uuid.UUID) (map[uuid.UUID][]PrecoTabelaVenda, error) {
	propria, err := itens.TabelaPropriaTx(ctx, tx, loja)
	if err != nil {
		return nil, err
	}
	args := []any{ids, loja}
	padrao, valor, daLoja := "t.padrao", "coalesce(p.valor, i.valor_venda, 0)", "false"
	if propria != nil {
		args = append(args, *propria)
		padrao = "CASE WHEN EXISTS (SELECT 1 FROM item_precos pp WHERE pp.item_id = i.id AND pp.tabela_id = $3::uuid) THEN t.id = $3::uuid ELSE t.padrao END"
		valor = "coalesce(p.valor, " + itens.PrecoPadraoDaPropriaSQL("i.id", "t.id") + ", i.valor_venda, 0)"
		daLoja = "t.id = $3::uuid"
	}
	rows, err := tx.Query(ctx, `SELECT i.id, t.id, t.nome, `+padrao+` AS padrao, app_casas(`+valor+`,2)::text, `+daLoja+`
		FROM tabelas_preco t CROSS JOIN itens i LEFT JOIN item_precos p ON p.tabela_id = t.id AND p.item_id = i.id
		WHERE i.id = ANY($1) AND t.ativo AND `+tabelaNaLojaSQL("t", "$2")+`
		ORDER BY padrao DESC, t.nome`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[uuid.UUID][]PrecoTabelaVenda{}
	for rows.Next() {
		var item uuid.UUID
		var p PrecoTabelaVenda
		var v string
		if err := rows.Scan(&item, &p.TabelaID, &p.Nome, &p.Padrao, &v, &p.DaLoja); err != nil {
			return nil, err
		}
		d := num.DecOuZero(v)
		p.Valor = dinheiro(d)
		out[item] = append(out[item], p)
	}
	return out, rows.Err()
}

// sqlAssinaturaPendente: a situação exige assinatura (e não é de cancelamento) e o documento não tem nenhum aceite (estado «pendente» de assinaturaDoc).
// O estado «alterado» depende do hash do conteúdo e só aparece na ficha e no envio.
const sqlAssinaturaPendente = `s.assinatura AND NOT s.cancela AND p.convertido_em IS NULL AND NOT EXISTS (SELECT 1 FROM assinaturas ax WHERE ax.pedido_id = p.id)`

// CondicaoEtapaVendaSQL define a etapa que conta como venda nas listas e relatórios.
const CondicaoEtapaVendaSQL = "p.etapa = 'venda'"

// CondicaoVendaContaMetaSQL é a venda que conta nas metas, no ranking e na previsão do CRM: pedido não apagado, na etapa venda,
// com situação que lança financeiro. Exige os aliases p (pedidos) e s (situacoes_pedido, por p.situacao_venda_id).
const CondicaoVendaContaMetaSQL = "p.deleted_at IS NULL AND " + CondicaoEtapaVendaSQL + " AND s.lanca_financeiro"

// CondicaoDevolucaoConcluidaSQL é a devolução que abate a venda nas metas e na previsão (alias d = devolucoes).
const CondicaoDevolucaoConcluidaSQL = "d.situacao = 'concluida'"

// CondicoesPedido compartilha os filtros comuns entre a lista e os relatórios.
// Os nomes SQL são fixos; add recebe os valores para parametrizar.
// Devolve os campos de id ilegíveis; quem chama recusa o pedido (`.Err()`).
func CondicoesPedido(fl FiltroPedidos, add func(string, any)) apperr.Fields {
	f := db.AddIDs(add, db.ColID{Col: "p.cliente_id", ID: fl.ClienteID}, db.ColID{Col: "p.vendedor_id", ID: fl.VendedorID},
		db.ColID{Col: "p.centro_custo_id", ID: fl.CentroCustoID}, db.ColID{Col: "p.canal_id", ID: fl.CanalID}, db.ColID{Col: "p.transportadora_id", ID: fl.TransportadoraID}) // ordem fixa: o SQL não muda entre chamadas (ROB-78)
	if fl.Tipo != "" {
		add("p.tipo = ?", fl.Tipo)
	}
	return f
}
