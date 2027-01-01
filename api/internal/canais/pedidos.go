package canais

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/canais/conector"
	"nitrous/api/internal/fiscal/notas"
	"nitrous/api/internal/platform/anexo"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/busca"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/observ"
	"nitrous/api/internal/platform/ordem"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
)

// Pedidos dos canais: lista, detalhe com a linha do tempo, importação sob demanda, emissão da NF-e (em lote, pelo YT-07) e envio
// da nota ao canal, e a configuração do mapa de status e do fiscal por conta (CV-05).

const (
	PermPedidosVer     = "canais.pedidos.ver"
	PermPedidosFaturar = "canais.pedidos.faturar"

	JobNFe       = "nfe_canal"         // leva a NF-e autorizada ao canal
	JobPendentes = "pedidos_pendentes" // refaz a importação dos pedidos parados numa pendência

	prazoNFeAutoriz = 6 * time.Hour // depois disso o envio desiste de esperar a autorização (o vendedor repete em «Enviar ao canal»)
)

// PedidoDoCanal é o pedido do canal como a API o mostra. Não traz o documento do comprador.
type PedidoDoCanal struct {
	ID              uuid.UUID           `json:"id"`
	ContaID         uuid.UUID           `json:"conta_id"`
	Canal           string              `json:"canal"`
	ContaApelido    string              `json:"conta_apelido"`
	ExtPedidoID     string              `json:"ext_pedido_id" doc:"Número do pedido no canal"`
	ExtPackID       string              `json:"ext_pack_id,omitempty"`
	PedidoID        *uuid.UUID          `json:"pedido_id" doc:"Venda do Nitrous; vazio enquanto há pendência ou se o pedido foi cancelado antes de entrar"`
	NumeroVenda     *int64              `json:"numero_venda"`
	Situacao        string              `json:"situacao" doc:"Situação atual da venda"`
	ClienteNome     string              `json:"cliente_nome"`
	StatusCanal     string              `json:"status_canal"`
	Comprador       string              `json:"comprador" doc:"Apelido do comprador no canal"`
	CriadoNoCanalEm *time.Time          `json:"criado_no_canal_em"`
	Bruto           string              `json:"bruto" doc:"Total das mercadorias"`
	FreteComprador  string              `json:"frete_comprador"`
	Comissao        string              `json:"comissao" doc:"Tarifa de venda do canal (armazenada para os repasses)" sensivel:"comissao"`
	TarifaFixa      string              `json:"tarifa_fixa"`
	FreteVendedor   string              `json:"frete_vendedor"`
	Liquido         string              `json:"liquido" doc:"Mercadorias mais o frete cobrado, menos tarifas e frete do vendedor"`
	Pendencia       string              `json:"pendencia,omitempty" doc:"Pendências do pedido"`
	PendenciaCodigo string              `json:"pendencia_codigo,omitempty" enum:"sem_itens,item_sem_vinculo,cliente,situacao,estoque,financeiro,erro,total,"`
	CanceladoEm     *time.Time          `json:"cancelado_em"`
	NotaID          *uuid.UUID          `json:"nota_id"`
	NotaNumero      *int64              `json:"nota_numero"`
	NotaStatus      string              `json:"nota_status,omitempty"`
	NFe             string              `json:"nfe" enum:"sem_nota,em_andamento,autorizada,enviada,erro" doc:"Onde a NF-e do pedido está"`
	NFeEnviadaEm    *time.Time          `json:"nfe_enviada_em"`
	NFeErro         string              `json:"nfe_erro,omitempty"`
	Itens           []ItemDoPedidoCanal `json:"itens"`
	LinhaDoTempo    []EventoPedidoCanal `json:"linha_do_tempo,omitempty" doc:"Só no detalhe"`
	ImportadoEm     time.Time           `json:"importado_em"`
	AtualizadoEm    time.Time           `json:"atualizado_em"`
}

// EventoPedidoCanal é um passo da linha do tempo do pedido (importado, status mudou, NF-e emitida, enviada ao canal, falhou).
type EventoPedidoCanal struct {
	Em       time.Time `json:"em"`
	Nivel    string    `json:"nivel" enum:"info,aviso,erro"`
	Mensagem string    `json:"mensagem"`
}

type PaginaPedidoDoCanal struct {
	Items   []PedidoDoCanal `json:"items"`
	Total   int             `json:"total"`
	Page    int             `json:"page"`
	PerPage int             `json:"per_page"`
}

// FiltroPedidosCanal: filtro = pendentes | sem_nota | nota_autorizada | enviados | com_erro | cancelados.
type FiltroPedidosCanal struct {
	ContaID uuid.UUID
	Filtro  string
	Busca   string
	Ordem   string
	Page    int
	PerPage int
}

// pedidoCanalVisivel esconde a reserva de um pedido novo ainda sendo importado (reservarImportacao grava a linha antes dos itens,
// do status e dos valores): sem ele, listas, contagens e etiquetas mostram por uns segundos um pedido vazio. A reimportação de um
// pedido que já existe continua visível (tem status), e a reserva vencida (processo caiu no meio) volta a aparecer até ser refeita.
const pedidoCanalVisivel = "NOT (m.pedido_id IS NULL AND m.status_canal = '' AND m.importando_ate IS NOT NULL AND m.importando_ate > now())"

const selectPedidoCanal = `SELECT m.id, m.conta_id, c.canal, c.apelido, m.ext_pedido_id, m.ext_pack_id, m.pedido_id, p.numero_venda, coalesce(s.nome, ''), coalesce(cl.nome, ''),
	m.status_canal, m.comprador_apelido, m.criado_canal_em, m.bruto::text, m.frete_comprador::text, m.comissao::text, m.tarifa_fixa::text, m.frete_vendedor::text, m.liquido::text,
	m.pendencia, m.pendencia_codigo, m.cancelado_em, n.id, n.numero, coalesce(n.status, ''), m.nfe_enviada_em, m.nfe_erro, m.itens, m.importado_em, m.atualizado_em
	FROM mkt_pedidos m JOIN mkt_contas c ON c.id = m.conta_id
	LEFT JOIN pedidos p ON p.id = m.pedido_id LEFT JOIN situacoes_pedido s ON s.id = p.situacao_venda_id LEFT JOIN pessoas cl ON cl.id = p.cliente_id
	LEFT JOIN LATERAL (SELECT x.id, x.numero, x.status FROM notas_fiscais x WHERE x.pedido_id = m.pedido_id AND x.modelo = 55 AND x.deleted_at IS NULL AND x.status NOT IN ('cancelada')
		ORDER BY (x.status = 'autorizada') DESC, x.created_at DESC LIMIT 1) n ON true`

// errItensIlegiveis marca o erro de lerPedidoCanal em que só a coluna itens não se lê: o resto do pedido veio inteiro.
var errItensIlegiveis = errors.New("itens do pedido ilegíveis")

func lerPedidoCanal(r pgx.Row) (PedidoDoCanal, error) {
	var p PedidoDoCanal
	var itens []byte
	err := r.Scan(&p.ID, &p.ContaID, &p.Canal, &p.ContaApelido, &p.ExtPedidoID, &p.ExtPackID, &p.PedidoID, &p.NumeroVenda, &p.Situacao, &p.ClienteNome,
		&p.StatusCanal, &p.Comprador, &p.CriadoNoCanalEm, &p.Bruto, &p.FreteComprador, &p.Comissao, &p.TarifaFixa, &p.FreteVendedor, &p.Liquido,
		&p.Pendencia, &p.PendenciaCodigo, &p.CanceladoEm, &p.NotaID, &p.NotaNumero, &p.NotaStatus, &p.NFeEnviadaEm, &p.NFeErro, &itens, &p.ImportadoEm, &p.AtualizadoEm)
	if err != nil {
		return p, err
	}
	p.Itens = []ItemDoPedidoCanal{}
	// ROB-72: itens quebrados dão erro (o detalhe não abre «sem itens» e some o que o vendedor precisa separar e faturar). O pedido
	// volta completo, com Itens vazio, junto do erro errItensIlegiveis: a lista pula o erro (uma linha ruim não derruba a lista).
	var erroItens error
	if err := db.DecodificarJSON(itens, &p.Itens, "mkt_pedidos.itens"); err != nil {
		p.Itens = []ItemDoPedidoCanal{}
		erroItens = fmt.Errorf("pedido %s: %w: %w", p.ID, errItensIlegiveis, err)
	}
	switch {
	case p.NFeEnviadaEm != nil:
		p.NFe = "enviada"
	case p.NFeErro != "" || p.NotaStatus == "rejeitada" || p.NotaStatus == "denegada":
		p.NFe = "erro"
	case p.NotaStatus == "autorizada":
		p.NFe = "autorizada"
	case p.NotaID != nil:
		p.NFe = "em_andamento"
	default:
		p.NFe = "sem_nota"
	}
	return p, erroItens
}

var ordensPedidoCanal = map[string]string{
	"": "m.criado_canal_em DESC NULLS LAST, m.id", "criado": "m.criado_canal_em NULLS LAST, m.id", "-criado": "m.criado_canal_em DESC NULLS LAST, m.id",
	"valor": "m.bruto, m.id", "-valor": "m.bruto DESC, m.id",
}

// ListarPedidos devolve os pedidos importados das contas das lojas a que a pessoa tem acesso.
func (s *Service) ListarPedidos(ctx context.Context, f FiltroPedidosCanal) (PaginaPedidoDoCanal, error) {
	if err := perms.Require(ctx, PermPedidosVer); err != nil {
		return PaginaPedidoDoCanal{}, err
	}
	jan := db.NovaJanela(f.Page, f.PerPage, 25, 200)
	f.Page, f.PerPage = jan.Page, jan.Per
	ordem, ok := ordensPedidoCanal[f.Ordem]
	if !ok {
		return PaginaPedidoDoCanal{}, apperr.Invalid(map[string]string{"ordem": "Ordem inválida (criado, valor; com «-» na frente para decrescente)."})
	}
	out := PaginaPedidoDoCanal{Items: []PedidoDoCanal{}, Page: f.Page, PerPage: f.PerPage}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		lojas, restrito, err := perms.Restrito(ctx, tx)
		if err != nil {
			return err
		}
		c := db.NovasCondicoes("c.situacao <> 'desconectada'", pedidoCanalVisivel)
		if f.ContaID != uuid.Nil {
			c.Add("m.conta_id = ?", f.ContaID)
		}
		if err := c.Buscar(ctx, tx, "mkt_pedidos m", colunasPedidoCanal, f.Busca); err != nil {
			return err
		}
		switch f.Filtro {
		case "":
		case "pendentes":
			c.Raw("m.pendencia <> ''")
		case "sem_nota":
			c.Raw("m.pedido_id IS NOT NULL AND m.cancelado_em IS NULL AND n.id IS NULL")
		case "nota_autorizada":
			c.Raw("n.status = 'autorizada' AND m.nfe_enviada_em IS NULL")
		case "enviados":
			c.Raw("m.nfe_enviada_em IS NOT NULL")
		case "com_erro":
			c.Raw("(m.nfe_erro <> '' OR n.status IN ('rejeitada', 'denegada'))")
		case "cancelados":
			c.Raw("m.cancelado_em IS NOT NULL")
		default:
			return apperr.Invalid(map[string]string{"filtro": "Filtro inválido."})
		}
		if restrito {
			c.Add("c.loja_id = ANY(?)", lojas)
		}
		w := " WHERE " + strings.Join(c.Onde, " AND ")
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM mkt_pedidos m JOIN mkt_contas c ON c.id = m.conta_id
			LEFT JOIN LATERAL (SELECT x.id, x.status FROM notas_fiscais x WHERE x.pedido_id = m.pedido_id AND x.modelo = 55 AND x.deleted_at IS NULL AND x.status NOT IN ('cancelada')
				ORDER BY (x.status = 'autorizada') DESC, x.created_at DESC LIMIT 1) n ON true`+w, c.Args...).Scan(&out.Total); err != nil {
			return err
		}
		limite, argsJ := jan.SQLParam(c.Proximo())
		c.Args = append(c.Args, argsJ...)
		// x:ok sql: ordem vem de ordensPedidoCanal (mapa fechado, chave inválida é recusada antes); w de fragmentos com $n
		rows, err := tx.Query(ctx, selectPedidoCanal+w+fmt.Sprintf(` ORDER BY %s`, ordem)+limite, c.Args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			p, err := lerPedidoCanal(rows)
			if errors.Is(err, errItensIlegiveis) {
				observ.Falha(ctx, "canais.pedidos_itens", err) // ROB-72: o pedido fica na lista, sem itens; o detalhe dá o erro
				err = nil
			}
			if err != nil {
				return err
			}
			out.Items = append(out.Items, p)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		return completarItens(ctx, tx, out.Items...)
	})
	return out, err
}

// completarItens põe em cada linha o total (preço vezes quantidade) e a foto atual do produto, numa consulta só para todos os pedidos.
func completarItens(ctx context.Context, tx pgx.Tx, pedidos ...PedidoDoCanal) error {
	var linhas []*ItemDoPedidoCanal
	for _, p := range pedidos {
		for i := range p.Itens {
			x := &p.Itens[i]
			x.Total = num.DecOuZero(x.Preco).Mul(decimal.NewFromInt(int64(x.Qtd))).StringFixed(2)
			linhas = append(linhas, x)
		}
	}
	return anexo.PreencherFotos(ctx, tx, linhas, func(l **ItemDoPedidoCanal) (uuid.UUID, **uuid.UUID) {
		if (*l).ItemID == nil {
			return uuid.Nil, &(*l).FotoID
		}
		return *(*l).ItemID, &(*l).FotoID
	})
}

// ObterPedido devolve um pedido do canal com a linha do tempo (404 para o de outra empresa ou de loja sem acesso).
func (s *Service) ObterPedidoCanal(ctx context.Context, id uuid.UUID) (PedidoDoCanal, error) {
	if err := perms.Require(ctx, PermPedidosVer); err != nil {
		return PedidoDoCanal{}, err
	}
	var p PedidoDoCanal
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		if p, err = s.lerPedidoCompleto(ctx, tx, id); err != nil {
			return err
		}
		return completarItens(ctx, tx, p)
	})
	return p, err
}

func (s *Service) lerPedidoCompleto(ctx context.Context, tx pgx.Tx, id uuid.UUID) (PedidoDoCanal, error) {
	p, err := lerPedidoCanal(tx.QueryRow(ctx, selectPedidoCanal+` WHERE m.id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return p, apperr.NotFound("Pedido do canal")
	}
	if err != nil {
		return p, err
	}
	var loja uuid.UUID
	if err := tx.QueryRow(ctx, `SELECT loja_id FROM mkt_contas WHERE id = $1`, p.ContaID).Scan(&loja); err != nil {
		return p, err
	}
	if err := perms.RequireLoja(ctx, tx, loja); err != nil {
		return p, err
	}
	rows, err := tx.Query(ctx, `SELECT em, nivel, mensagem FROM mkt_log WHERE conta_id = $1 AND detalhe->>'pedido_canal' = $2 ORDER BY em, id LIMIT 200`, p.ContaID, p.ID.String())
	if err != nil {
		return p, err
	}
	defer rows.Close()
	p.LinhaDoTempo = []EventoPedidoCanal{}
	for rows.Next() {
		var e EventoPedidoCanal
		if err := rows.Scan(&e.Em, &e.Nivel, &e.Mensagem); err != nil {
			return p, err
		}
		p.LinhaDoTempo = append(p.LinhaDoTempo, e)
	}
	return p, rows.Err()
}

// ImportarPedidosAgora enfileira a importação dos pedidos da conta (a consulta de reserva e a nova tentativa das pendências). Com
// extPedidoID, busca só esse pedido no canal.
func (s *Service) ImportarPedidosAgora(ctx context.Context, contaID uuid.UUID, extPedidoID string) error {
	if err := perms.Require(ctx, PermSincronizar); err != nil {
		return err
	}
	extPedidoID = strings.TrimSpace(extPedidoID)
	if len(extPedidoID) > 100 {
		return apperr.Invalid(map[string]string{"ext_pedido_id": "Número de pedido inválido."})
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		_, situacao, err := s.confereConta(ctx, tx, contaID)
		if err != nil {
			return err
		}
		if err := erroDaConta(situacao, "importar pedidos"); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "canal_conta", contaID, "importacao_pedidos_pedida", nil); err != nil {
			return err
		}
		if extPedidoID != "" {
			return s.enfileirar(ctx, tx, contaID, JobPedido, extPedidoID, "pedido:"+extPedidoID, map[string]any{}, s.agora())
		}
		if err := s.enfileirar(ctx, tx, contaID, JobPendentes, "", "pendentes", map[string]any{}, s.agora()); err != nil {
			return err
		}
		return s.enfileirar(ctx, tx, contaID, JobSync, "", "sync", map[string]any{}, s.agora())
	})
}

// retentarPendencias refaz a importação dos pedidos parados (item sem vínculo que agora tem, estoque que voltou, situação que liberou):
// busca o pedido de novo no canal e passa pelo mesmo caminho da importação, que é idempotente.
func (s *Service) retentarPendencias(ctx context.Context, tenant uuid.UUID, conta ContaRef) (int, error) {
	var ids []string
	if err := s.db.Tx(sistema(ctx, tenant), func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT ext_pedido_id FROM mkt_pedidos WHERE conta_id = $1 AND pendencia <> '' AND cancelado_em IS NULL
			AND (pedido_id IS NULL OR pendencia_codigo IN ('estoque', 'situacao')) ORDER BY importado_em LIMIT 50`, conta.ID)
		if err != nil {
			return err
		}
		ids, err = pgx.CollectRows(rows, pgx.RowTo[string])
		return err
	}); err != nil {
		return 0, err
	}
	n := 0
	for _, ext := range ids {
		var ped conector.PedidoCanal
		err := s.chamarCanal(ctx, tenant, conta, func(c context.Context, cn conector.Conector, cr conector.Credencial) error {
			var e error
			ped, e = cn.ObterPedido(c, cr, ext)
			return e
		})
		if _, ok := conector.Regra(err); ok {
			continue // o pedido sumiu do canal: fica como está
		}
		if err != nil {
			return n, err
		}
		if err := s.importarPedido(ctx, tenant, conta, ped); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

// pedidosPendentesDoVinculo põe na fila a nova tentativa das pendências quando um anúncio ganha vínculo.
func (s *Service) pedidosPendentesDoVinculo(ctx context.Context, tx pgx.Tx, conta uuid.UUID) error {
	var ha bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM mkt_pedidos WHERE conta_id = $1 AND pendencia_codigo = 'item_sem_vinculo' AND pedido_id IS NULL)`, conta).Scan(&ha); err != nil || !ha {
		return err
	}
	return s.enfileirar(ctx, tx, conta, JobPendentes, "", "pendentes", map[string]any{}, s.agora())
}

// ---------- NF-e do pedido do canal ----------

// FaturarPedidosIn: ids são os dos pedidos do CANAL (mkt_pedidos), não os da venda.
type FaturarPedidosIn struct {
	PedidoIDs     []uuid.UUID `json:"pedido_ids" minItems:"1" maxItems:"200" doc:"Pedidos do canal (id de «listar pedidos dos canais»)"`
	EnviarAoCanal *bool       `json:"enviar_ao_canal,omitempty" required:"false" doc:"Padrão da conta (verdadeiro): depois de autorizada, a NF-e é enviada ao canal"`
}

type PuladoFaturar struct {
	PedidoID uuid.UUID `json:"pedido_id"`
	Motivo   string    `json:"motivo"`
}

type FaturarPedidosOut struct {
	LoteID   uuid.UUID       `json:"lote_id" doc:"Lote de notas (Fiscal › Notas em lote)"`
	Pedidos  int             `json:"pedidos" doc:"Pedidos que entraram no lote"`
	Pulados  []PuladoFaturar `json:"pulados"`
	Enviando int             `json:"enviando_ao_canal" doc:"Pedidos cuja nota autorizada será enviada ao canal"`
}

type pedidoParaNota struct {
	id, conta, pedido uuid.UUID
	loja              uuid.UUID
	canal             string
	enviar            bool
}

// FaturarPedidos emite a NF-e dos pedidos pelo lote de notas (YT-07: validação, natureza, numeração e SEFAZ são os da nota avulsa) e
// enfileira, para cada um, o envio da nota autorizada ao canal. Pedido sem venda, cancelado ou de outra loja entra em «pulados».
func (s *Service) FaturarPedidos(ctx context.Context, in FaturarPedidosIn) (FaturarPedidosOut, error) {
	if err := perms.Require(ctx, PermPedidosFaturar); err != nil {
		return FaturarPedidosOut{}, err
	}
	if s.parc == nil || s.parc.Notas == nil {
		return FaturarPedidosOut{}, apperr.Conflict("A emissão de notas não está ativada neste ambiente.")
	}
	ids := slices.Compact(slices.SortedFunc(slices.Values(in.PedidoIDs), func(a, b uuid.UUID) int { return strings.Compare(a.String(), b.String()) }))
	if len(ids) == 0 {
		return FaturarPedidosOut{}, apperr.Invalid(map[string]string{"pedido_ids": "Selecione ao menos um pedido."})
	}
	tenant := authctx.Atual(ctx).TenantID
	out := FaturarPedidosOut{Pulados: []PuladoFaturar{}}
	var alvos []pedidoParaNota
	var contas = map[uuid.UUID]ContaRef{}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		for _, id := range ids {
			var a pedidoParaNota
			var pedido *uuid.UUID
			var cancelado *time.Time
			var enviar bool
			err := tx.QueryRow(ctx, `SELECT m.id, m.conta_id, c.loja_id, c.canal, m.pedido_id, m.cancelado_em, coalesce(c.config->>'enviar_nfe_canal', 'true') <> 'false'
				FROM mkt_pedidos m JOIN mkt_contas c ON c.id = m.conta_id WHERE m.id = $1`, id).Scan(&a.id, &a.conta, &a.loja, &a.canal, &pedido, &cancelado, &enviar)
			if errors.Is(err, pgx.ErrNoRows) {
				return apperr.NotFound("Pedido do canal")
			}
			if err != nil {
				return err
			}
			if err := perms.RequireLoja(ctx, tx, a.loja); err != nil {
				return err
			}
			switch {
			case pedido == nil:
				out.Pulados = append(out.Pulados, PuladoFaturar{id, "O pedido ainda não foi convertido em venda (veja a pendência)."})
				continue
			case cancelado != nil:
				out.Pulados = append(out.Pulados, PuladoFaturar{id, "O pedido foi cancelado no canal."})
				continue
			}
			a.pedido, a.enviar = *pedido, enviar && s.canalRecebeNFe(a.canal)
			if in.EnviarAoCanal != nil {
				a.enviar = *in.EnviarAoCanal && s.canalRecebeNFe(a.canal)
			}
			contas[a.conta] = ContaRef{ID: a.conta, LojaID: a.loja, Canal: a.canal}
			alvos = append(alvos, a)
		}
		return nil
	})
	if err != nil {
		return out, err
	}
	if len(alvos) == 0 {
		return out, apperr.Invalid(map[string]string{"pedido_ids": "Nenhum dos pedidos pode gerar nota agora."})
	}
	// o lote confere estas permissões, mas o intermediador abaixo é gravado antes dele: quem não as tem não grava nada (SEG-53)
	if err := notas.ExigirPermissoesLote(ctx, true); err != nil {
		return out, err
	}
	for _, cid := range ordem.UUIDs(contas) { // ordem fixa: o erro é sempre o da menor conta (ROB-79)
		c := contas[cid]
		if err := s.garantirIntermediador(sistema(ctx, tenant), tenant, c); err != nil {
			return out, err
		}
	}
	vendas := make([]uuid.UUID, 0, len(alvos))
	for _, a := range alvos {
		vendas = append(vendas, a.pedido)
	}
	lote, err := s.parc.Notas.CriarLoteNotas(ctx, notas.LoteNotasInput{Modelo: notas.NFe, PedidoIDs: vendas})
	if err != nil {
		return out, err
	}
	out.LoteID, out.Pedidos = lote.ID, len(alvos)
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		for _, a := range alvos {
			if !a.enviar {
				continue
			}
			if err := s.enfileirarNFe(ctx, tx, a.conta, a.id); err != nil {
				return err
			}
			out.Enviando++
		}
		return audit.Log(ctx, tx, "canal_pedido", alvos[0].id, "faturar", map[string]any{"pedidos": len(alvos), "lote": lote.ID})
	})
	return out, err
}

// canalRecebeNFe diz se o canal aceita a NF-e pela API (a Nuvemshop, loja própria do vendedor, não aceita): sem isso a nota sai pelo
// lote de sempre e nada é enviado ao canal.
func (s *Service) canalRecebeNFe(canal string) bool {
	cn, ok := s.reg.Obter(canal)
	return !ok || cn.Recursos().NFe
}

func (s *Service) enfileirarNFe(ctx context.Context, tx pgx.Tx, conta, mkt uuid.UUID) error {
	var canal string
	if err := tx.QueryRow(ctx, `SELECT canal FROM mkt_contas WHERE id = $1`, conta).Scan(&canal); err != nil {
		return err
	}
	if !s.canalRecebeNFe(canal) {
		return nil
	}
	limite := s.agora().Add(prazoNFeAutoriz)
	return s.enfileirar(ctx, tx, conta, JobNFe, mkt.String(), "nfe:"+mkt.String(), map[string]any{"limite": limite.Format(time.RFC3339)}, s.agora())
}

// EnviarNotaAoCanal repete (ou pede pela primeira vez) o envio da NF-e autorizada ao canal: o botão «Tentar de novo» da linha do tempo.
func (s *Service) EnviarNotaAoCanal(ctx context.Context, id uuid.UUID) error {
	if err := perms.Require(ctx, PermPedidosFaturar); err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		var conta, loja uuid.UUID
		var enviada *time.Time
		var pedido *uuid.UUID
		err := tx.QueryRow(ctx, `SELECT m.conta_id, c.loja_id, m.nfe_enviada_em, m.pedido_id FROM mkt_pedidos m JOIN mkt_contas c ON c.id = m.conta_id WHERE m.id = $1`, id).Scan(&conta, &loja, &enviada, &pedido)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound("Pedido do canal")
		}
		if err != nil {
			return err
		}
		if err := perms.RequireLoja(ctx, tx, loja); err != nil {
			return err
		}
		if enviada != nil {
			return apperr.Conflict("A nota deste pedido já foi enviada ao canal.")
		}
		if pedido == nil {
			return apperr.Conflict("O pedido ainda não foi convertido em venda.")
		}
		var canal string
		if err := tx.QueryRow(ctx, `SELECT canal FROM mkt_contas WHERE id = $1`, conta).Scan(&canal); err != nil {
			return err
		}
		if !s.canalRecebeNFe(canal) {
			return apperr.Conflict("Este canal não recebe a nota fiscal pela API.")
		}
		if _, err := tx.Exec(ctx, `UPDATE mkt_pedidos SET nfe_erro = '', atualizado_em = now() WHERE id = $1`, id); err != nil {
			return err
		}
		if err := s.enfileirarNFe(ctx, tx, conta, id); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "canal_pedido", id, "envio_da_nota_pedido", nil)
	})
}

// jobNFe leva ao canal a NF-e autorizada do pedido. Se a nota ainda não saiu da SEFAZ, o job espera (volta para a fila sem gastar
// tentativa) até o prazo; nota rejeitada ou recusa do canal vira erro visível no pedido, com «Tentar de novo».
func (s *Service) jobNFe(ctx context.Context, tenant uuid.UUID, j job) error {
	mkt, err := uuid.Parse(j.Alvo)
	if err != nil {
		return &conector.ErrRegra{Codigo: "payload", Msg: "Tarefa de nota inválida."}
	}
	var p struct {
		Limite string `json:"limite"`
	}
	// ROB-72: payload quebrado falha o job com a causa (não roda «sem limite»).
	if err := db.DecodificarJSON(j.Payload, &p, "mkt_jobs.payload"); err != nil {
		return &conector.ErrRegra{Codigo: "payload", Msg: "Tarefa de nota inválida: o conteúdo gravado está ilegível."}
	}
	var ext, status, chave, xml string
	var notaID *uuid.UUID
	var enviada *time.Time
	var motivo string
	err = s.db.Tx(sistema(ctx, tenant), func(tx pgx.Tx) error {
		if e := tx.QueryRow(ctx, `SELECT ext_pedido_id, nfe_enviada_em FROM mkt_pedidos WHERE id = $1 AND conta_id = $2`, mkt, j.Conta.ID).Scan(&ext, &enviada); e != nil {
			return e
		}
		e := tx.QueryRow(ctx, `SELECT n.id, n.status, coalesce(n.chave, ''), coalesce(n.xml, ''), coalesce(n.motivo, '') FROM mkt_pedidos m JOIN notas_fiscais n ON n.pedido_id = m.pedido_id
			WHERE m.id = $1 AND n.modelo = 55 AND n.deleted_at IS NULL AND n.status NOT IN ('cancelada') ORDER BY (n.status = 'autorizada') DESC, n.created_at DESC LIMIT 1`, mkt).Scan(&notaID, &status, &chave, &xml, &motivo)
		if errors.Is(e, pgx.ErrNoRows) {
			return nil
		}
		return e
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil // o pedido saiu do sistema
	}
	if err != nil {
		return err
	}
	if enviada != nil {
		return nil
	}
	falha := func(msg string) error {
		_ = s.db.Tx(sistema(ctx, tenant), func(tx pgx.Tx) error {
			if _, e := tx.Exec(ctx, `UPDATE mkt_pedidos SET nfe_erro = $2, atualizado_em = now() WHERE id = $1`, mkt, texto.Limitar(msg, 500)); e != nil {
				return e
			}
			return s.registrar(ctx, tx, j.Conta.ID, "pedido_canal", "erro", "NF-e do pedido "+ext+" não foi enviada ao canal: "+msg, map[string]any{"pedido_canal": mkt.String()})
		})
		return &conector.ErrRegra{Codigo: "nfe", Msg: msg}
	}
	switch {
	case notaID == nil || status == "rascunho" || status == "processando" || status == "pendente":
		if t, e := time.Parse(time.RFC3339, p.Limite); e == nil && s.agora().After(t) {
			return falha("A NF-e não foi autorizada a tempo. Emita a nota e use «Enviar ao canal».")
		}
		return &conector.ErrLimite{Espera: s.cfg.EsperaNota} // ainda não saiu: espera sem gastar tentativa
	case status != "autorizada":
		msg := "A NF-e está " + status + " e não pode ser enviada ao canal."
		if motivo != "" {
			msg += " Motivo: " + motivo
		}
		return falha(msg)
	case xml == "" || chave == "":
		return falha("A NF-e autorizada não tem XML para enviar ao canal.")
	}
	err = s.chamarCanal(ctx, tenant, j.Conta, func(c context.Context, cn conector.Conector, cr conector.Credencial) error {
		return cn.EnviarNFe(c, cr, ext, chave, []byte(xml))
	})
	if regra, ok := conector.Regra(err); ok {
		return falha(regra.Msg)
	}
	if err != nil {
		return err
	}
	return s.db.Tx(sistema(ctx, tenant), func(tx pgx.Tx) error {
		if _, e := tx.Exec(ctx, `UPDATE mkt_pedidos SET nfe_enviada_em = now(), nota_id = $2, nfe_erro = '', atualizado_em = now() WHERE id = $1`, mkt, notaID); e != nil {
			return e
		}
		return s.registrar(ctx, tx, j.Conta.ID, "pedido_canal", "info", "NF-e do pedido "+ext+" enviada ao canal.", map[string]any{"pedido_canal": mkt.String(), "chave": chave})
	})
}

// emitirAutomatico: com a opção ligada na conta (padrão DESLIGADA, decisão do Rafael), a NF-e sai quando a venda é criada em
// situação que lança estoque (o pedido pago): usa o mesmo lote e o mesmo envio ao canal.
func (s *Service) emitirAutomatico(ctx context.Context, tenant uuid.UUID, conta ContaRef, mkt, pedido uuid.UUID) {
	if s.parc == nil || s.parc.Notas == nil {
		return
	}
	var auto, enviar, lanca bool
	if err := s.db.Tx(sistema(ctx, tenant), func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT coalesce(c.config->>'emissao_automatica', 'false') = 'true', coalesce(c.config->>'enviar_nfe_canal', 'true') <> 'false', coalesce(s.lanca_estoque, false)
			FROM mkt_contas c, pedidos p LEFT JOIN situacoes_pedido s ON s.id = p.situacao_venda_id WHERE c.id = $1 AND p.id = $2`, conta.ID, pedido).Scan(&auto, &enviar, &lanca)
	}); err != nil || !auto || !lanca {
		return
	}
	pctx := authctx.With(ctx, authctx.Principal{TenantID: tenant, LojaID: conta.LojaID, Nome: "Emissão automática (canais)", Tipo: "sistema", Canal: "agendador",
		Perms: []string{"fiscal.notas.criar", "fiscal.notas.emitir", "vendas.vendas.ver"}})
	if _, err := s.parc.Notas.CriarLoteNotas(pctx, notas.LoteNotasInput{Modelo: notas.NFe, PedidoIDs: []uuid.UUID{pedido}}); err != nil {
		_ = s.db.Tx(sistema(ctx, tenant), func(tx pgx.Tx) error {
			return s.registrar(ctx, tx, conta.ID, "pedido_canal", "erro", "A emissão automática da NF-e não foi iniciada: "+mensagemApp(err), map[string]any{"pedido_canal": mkt.String()})
		})
		return
	}
	if enviar {
		_ = s.db.Tx(sistema(ctx, tenant), func(tx pgx.Tx) error { return s.enfileirarNFe(ctx, tx, conta.ID, mkt) })
	}
}

// ---------- configuração: mapa de status e fiscal ----------

type StatusMapaCanal struct {
	StatusCanal  string     `json:"status_canal" minLength:"1" maxLength:"40" pattern:"^[a-z][a-z0-9_]*$" doc:"Status do canal (pago, aguardando_pagamento, cancelado…)"`
	SituacaoID   *uuid.UUID `json:"situacao_id" required:"false" doc:"Situação de venda; vazio usa o padrão do sistema para este status"`
	SituacaoNome string     `json:"situacao_nome" required:"false" readOnly:"true" doc:"Situação que vale hoje (a escolhida ou a padrão)"`
	PadraoNome   string     `json:"padrao_nome" required:"false" readOnly:"true"`
	UsaPadrao    bool       `json:"usa_padrao" required:"false" readOnly:"true"`
}

type FiscalPedidosCanal struct {
	InformarIntermediador bool       `json:"informar_intermediador" doc:"Preenche indIntermed e o intermediador do canal na NF-e (padrão: sim)"`
	IntermediadorID       *uuid.UUID `json:"intermediador_id" required:"false" doc:"Intermediador de Fiscal › Intermediadores; criado automaticamente na primeira importação"`
	IntermediadorNome     string     `json:"intermediador_nome" required:"false" readOnly:"true"`
	EmissaoAutomatica     bool       `json:"emissao_automatica" doc:"Emite a NF-e automaticamente quando a venda é concretizada. Padrão: desativada"`
	EnviarNFeAoCanal      bool       `json:"enviar_nfe_ao_canal" doc:"Depois de autorizada, envia a NF-e ao canal (padrão: sim)"`
}

type ConfigPedidosCanal struct {
	StatusMapa []StatusMapaCanal  `json:"status_mapa" maxItems:"200"`
	Fiscal     FiscalPedidosCanal `json:"fiscal"`
}

// ObterConfigPedidos devolve o mapa de status (uma linha por status conhecido, com a situação que vale) e as opções fiscais.
func (s *Service) ObterConfigPedidos(ctx context.Context, conta uuid.UUID) (ConfigPedidosCanal, error) {
	if err := perms.Require(ctx, PermVer); err != nil {
		return ConfigPedidosCanal{}, err
	}
	var out ConfigPedidosCanal
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if _, _, err := s.confereConta(ctx, tx, conta); err != nil {
			return err
		}
		var err error
		out, err = lerConfigPedidos(ctx, tx, conta)
		return err
	})
	return out, err
}

func lerConfigPedidos(ctx context.Context, tx pgx.Tx, conta uuid.UUID) (ConfigPedidosCanal, error) {
	out := ConfigPedidosCanal{StatusMapa: []StatusMapaCanal{}}
	var raw []byte
	var canalConta string
	if err := tx.QueryRow(ctx, `SELECT c.config, c.intermediador_id, coalesce(i.nome, ''), c.canal FROM mkt_contas c LEFT JOIN fiscal_intermediadores i ON i.id = c.intermediador_id WHERE c.id = $1`, conta).
		Scan(&raw, &out.Fiscal.IntermediadorID, &out.Fiscal.IntermediadorNome, &canalConta); err != nil {
		return out, err
	}
	var cfg struct {
		Informar *bool `json:"informar_intermediador"`
		Auto     *bool `json:"emissao_automatica"`
		Enviar   *bool `json:"enviar_nfe_canal"`
	}
	// ROB-72: configuração quebrada propaga o erro (a emissão automática e o envio da nota não voltam ao padrão sem aviso).
	if err := db.DecodificarJSON(raw, &cfg, "mkt_contas.config"); err != nil {
		return out, err
	}
	out.Fiscal.InformarIntermediador = cfg.Informar == nil || *cfg.Informar
	out.Fiscal.EmissaoAutomatica = cfg.Auto != nil && *cfg.Auto
	out.Fiscal.EnviarNFeAoCanal = cfg.Enviar == nil || *cfg.Enviar
	mapa := map[string]*uuid.UUID{}
	rows, err := tx.Query(ctx, `SELECT status_canal, situacao_id FROM mkt_status_mapa WHERE conta_id = $1`, conta)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var st string
		var id uuid.UUID
		if err := rows.Scan(&st, &id); err != nil {
			rows.Close()
			return out, err
		}
		mapa[st] = &id
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return out, err
	}
	nomes := map[uuid.UUID]string{}
	rows, err = tx.Query(ctx, `SELECT id, nome FROM situacoes_pedido WHERE etapa = 'venda'`)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var id uuid.UUID
		var nome string
		if err := rows.Scan(&id, &nome); err != nil {
			rows.Close()
			return out, err
		}
		nomes[id] = nome
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return out, err
	}
	chaves := []string{}
	for st := range padraoStatus {
		if dono, especifico := statusDoCanal[st]; especifico && dono != canalConta {
			continue
		}
		chaves = append(chaves, st)
	}
	for st := range mapa {
		if _, ok := padraoStatus[st]; !ok {
			chaves = append(chaves, st)
		}
	}
	slices.Sort(chaves)
	nomePapel := map[papelSituacao]string{}
	for _, st := range chaves {
		l := StatusMapaCanal{StatusCanal: st, SituacaoID: mapa[st], UsaPadrao: mapa[st] == nil}
		if mapa[st] != nil {
			l.SituacaoNome = nomes[*mapa[st]]
		}
		// o padrão mostra o nome real da situação que o papel escolhe hoje (renomeada ou não); vazio quando nenhuma cumpre o papel
		papel, comPadrao := padraoStatus[st]
		if !comPadrao {
			out.StatusMapa = append(out.StatusMapa, l)
			continue
		}
		if _, visto := nomePapel[papel]; !visto {
			_, n, e := situacaoDoPapel(ctx, tx, papel)
			if e != nil && !errors.Is(e, pgx.ErrNoRows) {
				return out, e
			}
			nomePapel[papel] = n
		}
		l.PadraoNome = nomePapel[papel]
		if mapa[st] == nil {
			l.SituacaoNome = l.PadraoNome
		}
		out.StatusMapa = append(out.StatusMapa, l)
	}
	return out, nil
}

// SalvarConfigPedidos grava o mapa de status (cada linha liga um status do canal a uma situação de venda; sem situação, volta ao
// padrão) e as opções fiscais. As chaves de preço e estoque da conta não mudam.
func (s *Service) SalvarConfigPedidos(ctx context.Context, conta uuid.UUID, in ConfigPedidosCanal) (ConfigPedidosCanal, error) {
	if err := perms.Require(ctx, PermConfigurar); err != nil {
		return ConfigPedidosCanal{}, err
	}
	f := apperr.Fields{}
	if !texto.CabeLista(f, "status_mapa", len(in.StatusMapa), texto.MaxLinhasFilho, "A lista de status") {
		return ConfigPedidosCanal{}, f.Err()
	}
	vistos := map[string]bool{}
	for i, l := range in.StatusMapa {
		st := strings.TrimSpace(l.StatusCanal)
		if st == "" || len(st) > 40 {
			f.Add(fmt.Sprintf("status_mapa.%d.status_canal", i), "Informe o status do canal.")
		}
		if vistos[st] {
			f.Add(fmt.Sprintf("status_mapa.%d.status_canal", i), "Status repetido.")
		}
		vistos[st] = true
	}
	if err := f.Err(); err != nil {
		return ConfigPedidosCanal{}, err
	}
	var out ConfigPedidosCanal
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		ref, _, err := s.confereConta(ctx, tx, conta)
		if err != nil {
			return err
		}
		for i, l := range in.StatusMapa {
			if l.SituacaoID == nil {
				continue
			}
			var ok bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM situacoes_pedido WHERE id = $1 AND etapa = 'venda')`, *l.SituacaoID).Scan(&ok); err != nil {
				return err
			}
			if !ok {
				return apperr.Invalid(map[string]string{fmt.Sprintf("status_mapa.%d.situacao_id", i): "Escolha uma situação de venda."})
			}
		}
		if in.Fiscal.IntermediadorID != nil {
			var ok bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM fiscal_intermediadores WHERE id = $1)`, *in.Fiscal.IntermediadorID).Scan(&ok); err != nil {
				return err
			}
			if !ok {
				return apperr.Invalid(map[string]string{"fiscal.intermediador_id": "Intermediador não encontrado."})
			}
		}
		if _, err := tx.Exec(ctx, `DELETE FROM mkt_status_mapa WHERE conta_id = $1`, ref.ID); err != nil {
			return err
		}
		for _, l := range in.StatusMapa {
			if l.SituacaoID == nil {
				continue
			}
			if _, err := tx.Exec(ctx, `INSERT INTO mkt_status_mapa (id, tenant_id, conta_id, status_canal, situacao_id) VALUES ($1, app_tenant(), $2, $3, $4)`,
				uuid.Must(uuid.NewV7()), ref.ID, strings.TrimSpace(l.StatusCanal), *l.SituacaoID); err != nil {
				return err
			}
		}
		novo := map[string]any{"informar_intermediador": in.Fiscal.InformarIntermediador, "emissao_automatica": in.Fiscal.EmissaoAutomatica, "enviar_nfe_canal": in.Fiscal.EnviarNFeAoCanal}
		if _, err := tx.Exec(ctx, `UPDATE mkt_contas SET config = config || $2::jsonb, intermediador_id = $3, updated_at = now() WHERE id = $1`, ref.ID, mustJSON(novo), in.Fiscal.IntermediadorID); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "canal_conta", ref.ID, "config_pedidos", map[string]any{"status_mapa": len(in.StatusMapa), "fiscal": novo}); err != nil {
			return err
		}
		out, err = lerConfigPedidos(ctx, tx, ref.ID)
		return err
	})
	return out, err
}

// colunasPedidoCanal é onde se procura um pedido do canal (lista de pedidos e repasses).
var colunasPedidoCanal = busca.Colunas{Texto: []string{"m.comprador_apelido"}, Codigo: []string{"m.ext_pedido_id", "m.ext_pack_id"}}
