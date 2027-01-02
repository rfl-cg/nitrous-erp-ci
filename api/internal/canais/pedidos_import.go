package canais

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/canais/conector"
	"nitrous/api/internal/consultas"
	"nitrous/api/internal/fiscal/notas"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/texto"
	"nitrous/api/internal/vendas"
)

// Importação de pedidos dos canais (CV-05, docs/modulos/canais-venda.md §3.7). O pedido do canal vira UM pedido de venda do Nitrous
// (origem «canal»), criado pelo mesmo service de Vendas (as automações da situação baixam o estoque e lançam o financeiro como em
// qualquer venda). A importação é idempotente por (conta, id externo): o pedido que o canal repete só atualiza o status. O que não dá
// para importar (item sem vínculo, cliente que não saiu, situação bloqueada) fica numa pendência visível, sem perder o pedido.

// Parceiros são os services de que a importação precisa; a CV-05 liga em app.go.
type Parceiros struct {
	Vendas    *vendas.Service
	Clientes  *cadastros.Service
	Notas     *notas.Service
	Consultas *consultas.Service // CEP: completa o bairro que o canal não manda
}

// ComPedidos liga a importação de pedidos (sem isso, o pedido do canal só aparece na atividade da conta).
func (s *Service) ComPedidos(p Parceiros) { s.parc = &p }

// Códigos de pendência de um pedido do canal.
const (
	PendSemItens       = "sem_itens"
	PendItemSemVinculo = "item_sem_vinculo"
	PendCliente        = "cliente"
	PendSituacao       = "situacao"
	PendEstoque        = "estoque"
	PendFinanceiro     = "financeiro"
	PendErro           = "erro"
	PendTotal          = "total" // o canal não deixou confirmar o valor líquido do pedido (conector.PedidoCanal.TotalIncerto)
)

// Status neutros do canal que o mapa conhece (o conector traduz os do canal para estes).
const (
	StatusPago        = "pago"
	StatusConfirmado  = "confirmado"
	StatusAguardando  = "aguardando_pagamento"
	StatusPagoParcial = "pago_parcial"
	StatusCancelado   = "cancelado"
	StatusInvalido    = "invalido"
)

// papelSituacao é o papel que a situação de venda cumpre para o canal. O papel sai dos marcadores estruturados da situação (lança estoque e
// financeiro, cancela), nunca do nome: renomear «Concretizada» não muda o que o canal faz (OE-22c).
type papelSituacao string

const (
	papelConcretizada papelSituacao = "concretizada" // lança estoque e financeiro, sem cancelar
	papelAberta       papelSituacao = "aberta"       // não lança nada (o pagamento ainda não saiu), sem cancelar
	papelCancelada    papelSituacao = "cancelada"    // marca «cancela» (OE-22b)
)

// condicao é o filtro SQL do papel sobre situacoes_pedido (sem parâmetros: só colunas estruturadas).
func (p papelSituacao) condicao() string {
	switch p {
	case papelConcretizada:
		return `NOT cancela AND lanca_estoque AND lanca_financeiro`
	case papelAberta:
		return `NOT cancela AND NOT lanca_estoque AND NOT lanca_financeiro`
	default:
		return `cancela`
	}
}

// situacaoDoPapel é a única regra que escolhe a situação de venda de um papel: a padrão (de fábrica) primeiro e, depois, a de menor ordem entre as que o cumprem.
func situacaoDoPapel(ctx context.Context, tx pgx.Tx, p papelSituacao) (uuid.UUID, string, error) {
	var id uuid.UUID
	var nome string
	err := tx.QueryRow(ctx, `SELECT id, nome FROM situacoes_pedido WHERE etapa = 'venda' AND `+p.condicao()+` ORDER BY padrao DESC, ordem, nome LIMIT 1`).Scan(&id, &nome)
	return id, nome, err
}

// padraoStatus é o papel de situação que cada status do canal usa quando a conta não mapeou outra. A concretizada lança estoque e
// financeiro; a aberta não lança nada; a cancelada estorna os dois.
var padraoStatus = map[string]papelSituacao{
	StatusPago: papelConcretizada, StatusConfirmado: papelAberta, StatusAguardando: papelAberta, StatusPagoParcial: papelAberta,
	StatusCancelado: papelCancelada, StatusInvalido: papelCancelada,
	// status de envio e devolução (chegam com a CV-10): o pedido continua concretizado
	"pronto_envio": papelConcretizada, "enviado": papelConcretizada, "entregue": papelConcretizada, "devolucao": papelConcretizada,
	// status próprios da Shopee (CV-07): o pedido continua concretizado enquanto o comprador pede o cancelamento ou a nota não saiu
	StatusEmCancelamento: papelConcretizada, StatusAguardandoNota: papelConcretizada,
}

// Status neutros que só a Shopee usa; a tela de configuração só os mostra nas contas dela.
const (
	StatusEmCancelamento = "em_cancelamento"
	StatusAguardandoNota = "aguardando_nota"
)

// statusDoCanal diz de que canais é cada status que não é comum a todos. O mapa de status da conta mostra os comuns e os do canal dela.
var statusDoCanal = map[string]string{StatusEmCancelamento: "shopee", StatusAguardandoNota: "shopee"}

func statusCancelado(st string) bool { return st == StatusCancelado || st == StatusInvalido }

// intermediadorOficial é o intermediador da NF-e de cada canal (NT 2020.006): o CNPJ é o da empresa do canal, e o identificador
// do vendedor no canal (idCadIntTran) é o id da conta dele. (confirmar com o contador: docs/modulos/canais-venda.md §11, item 4.)
var intermediadorOficial = map[string]struct{ Nome, CNPJ string }{
	"ml": {Nome: "Mercado Livre", CNPJ: "03007331000141"}, // MERCADO LIVRE.COM ATIVIDADES DE INTERNET LTDA.
	// Shopee Brasil (CV-07). O CNPJ vem de cadastros públicos do marketplace e precisa ser CONFERIDO com o contador antes de emitir
	// em produção (PENDENCIAS.md): a conta o troca em Fiscal > Impostos e certificado.
	"shopee": {Nome: "Shopee", CNPJ: "35635824000112"},
	// Magalu (CON-05): MAGAZINE LUIZA S/A, matriz. CNPJ de cadastro público; CONFERIR com o contador antes de emitir em produção
	// (PENDENCIAS.md). Se o Magalu usar outro CNPJ para o marketplace, a conta o troca em Fiscal > Impostos e certificado.
	"magalu": {Nome: "Magalu", CNPJ: "47960950000121"},
	// Amazon Brasil (CON-05b): AMAZON SERVICOS DE VAREJO DO BRASIL LTDA. CNPJ de cadastro público; CONFERIR com o contador antes de
	// emitir em produção (PENDENCIAS.md). Se a Amazon usar outro CNPJ para o marketplace, a conta o troca em Fiscal > Impostos e certificado.
	"amazon": {Nome: "Amazon", CNPJ: "15436940000103"},
}

// permsImportacao são as permissões de quem importa em nome da empresa: só o que o pedido, o cliente e a troca de situação pedem.
var permsImportacao = []string{"vendas.vendas.criar", "vendas.vendas.editar", "vendas.vendas.ver", "cadastros.clientes.criar", "cadastros.clientes.ver"}

// contextoImportacao é o principal do trabalhador na loja da conta (só alcança essa loja).
func contextoImportacao(ctx context.Context, tenant uuid.UUID, conta ContaRef) context.Context {
	// ALC-02: o pedido já foi pago no canal; a alçada de venda vale para vendedores, não para a importação
	ctx = vendas.SemAlcada(ctx)
	return authctx.With(ctx, authctx.Principal{TenantID: tenant, LojaID: conta.LojaID, Nome: "Canais de venda", Tipo: "sistema", Canal: "agendador", Perms: permsImportacao})
}

// receberPedido é o que jobSync e jobPedido chamam para cada pedido que o canal informa.
func (s *Service) receberPedido(ctx context.Context, tenant uuid.UUID, conta ContaRef, p conector.PedidoCanal) error {
	if err := s.db.Tx(sistema(ctx, tenant), func(tx pgx.Tx) error {
		if err := s.registrar(ctx, tx, conta.ID, "pedido", "info", "Pedido "+p.ExtID+" recebido do canal (status: "+p.Status+").", map[string]any{"pedido": p.ExtID, "status": p.Status}); err != nil {
			return err
		}
		if s.AoPedido != nil {
			return s.AoPedido(ctx, tx, conta, p)
		}
		return nil
	}); err != nil {
		return err
	}
	if s.parc == nil || s.parc.Vendas == nil {
		return nil
	}
	return s.importarPedido(ctx, tenant, conta, p)
}

type estadoPedido struct {
	ID          uuid.UUID
	PedidoID    *uuid.UUID
	Status      string
	PendCodigo  string
	CanceladoEm *time.Time
}

func (e estadoPedido) retentar() bool {
	return e.PedidoID != nil && (e.PendCodigo == PendEstoque || e.PendCodigo == PendSituacao)
}

// importarPedido faz o que for preciso para o pedido do canal ficar certo no Nitrous. Só devolve erro por falha de infraestrutura
// (banco, canal fora do ar, cota): o que é do pedido vira pendência e a importação segue.
func (s *Service) importarPedido(ctx context.Context, tenant uuid.UUID, conta ContaRef, p conector.PedidoCanal) error {
	sctx := sistema(ctx, tenant)
	var est estadoPedido
	var existe bool
	if err := s.db.Tx(sctx, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `SELECT id, pedido_id, status_canal, pendencia_codigo, cancelado_em FROM mkt_pedidos WHERE conta_id = $1 AND ext_pedido_id = $2`, conta.ID, p.ExtID).
			Scan(&est.ID, &est.PedidoID, &est.Status, &est.PendCodigo, &est.CanceladoEm)
		existe = err == nil
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return err
	}); err != nil {
		return err
	}
	switch {
	case existe && est.PedidoID != nil && est.Status == p.Status && !est.retentar():
		return nil // o canal repetiu o aviso: nada mudou
	case existe && est.PedidoID == nil && est.CanceladoEm != nil && statusCancelado(p.Status):
		return nil
	}
	idLinha, ok, err := s.reservarImportacao(sctx, conta, p)
	if err != nil || !ok {
		return err // ok falso: outro trabalhador está importando este pedido agora
	}
	feito := false
	defer func() {
		if !feito { // falha de infraestrutura: solta a reserva para a próxima tentativa
			_ = s.db.Tx(context.WithoutCancel(sctx), func(tx pgx.Tx) error {
				_, e := tx.Exec(ctx, `UPDATE mkt_pedidos SET importando_ate = NULL WHERE id = $1`, idLinha)
				return e
			})
		}
	}()
	ictx := contextoImportacao(ctx, tenant, conta)
	if existe && est.PedidoID != nil {
		err = s.atualizarPedidoDoCanal(ictx, tenant, conta, idLinha, *est.PedidoID, p)
	} else {
		err = s.criarPedidoDoCanal(ictx, tenant, conta, idLinha, p)
	}
	feito = err == nil
	return err
}

// reservarImportacao trava a linha do pedido do canal por 2 minutos: dois trabalhadores nunca criam o mesmo pedido de venda.
func (s *Service) reservarImportacao(ctx context.Context, conta ContaRef, p conector.PedidoCanal) (uuid.UUID, bool, error) {
	var id uuid.UUID
	ok := false
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `INSERT INTO mkt_pedidos (id, tenant_id, conta_id, ext_pedido_id, ext_pack_id, ext_envio_id, comprador_apelido, criado_canal_em, importando_ate)
			VALUES ($1, app_tenant(), $2, $3, $4, $5, $6, $7, now() + interval '2 minutes')
			ON CONFLICT (conta_id, ext_pedido_id) DO UPDATE SET importando_ate = EXCLUDED.importando_ate, ext_pack_id = EXCLUDED.ext_pack_id,
				ext_envio_id = CASE WHEN EXCLUDED.ext_envio_id <> '' THEN EXCLUDED.ext_envio_id ELSE mkt_pedidos.ext_envio_id END,
				comprador_apelido = CASE WHEN EXCLUDED.comprador_apelido <> '' THEN EXCLUDED.comprador_apelido ELSE mkt_pedidos.comprador_apelido END
			WHERE mkt_pedidos.importando_ate IS NULL OR mkt_pedidos.importando_ate < now()
			RETURNING id`, uuid.Must(uuid.NewV7()), conta.ID, p.ExtID, p.ExtPackID, p.ExtEnvioID, texto.Limitar(p.Comprador, 120), num.TempoOuNil(p.CriadoEm)).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		ok = err == nil
		return err
	})
	return id, ok, err
}

// ItemDoPedidoCanal é a linha do pedido do canal já ligada (ou não) a um produto do Nitrous. Também é o resumo que fica em mkt_pedidos.itens.
type ItemDoPedidoCanal struct {
	AnuncioExtID  string     `json:"anuncio"`
	VariacaoExtID string     `json:"variacao,omitempty"`
	SKU           string     `json:"sku,omitempty"`
	Titulo        string     `json:"titulo,omitempty"`
	Qtd           int        `json:"qtd"`
	Preco         string     `json:"preco" doc:"Preço unitário no canal"`
	ItemID        *uuid.UUID `json:"item_id,omitempty"`
	ItemNome      string     `json:"item_nome,omitempty"`
	// Só na leitura (não vai para mkt_pedidos.itens): a foto atual do produto e o total da linha.
	FotoID *uuid.UUID `json:"foto_id,omitempty" doc:"Foto principal do produto (GET /campo/foto/{id})"`
	Total  string     `json:"total,omitempty" doc:"Preço unitário vezes a quantidade"`
}

// ligarItens resolve cada linha pelo vínculo do anúncio (ou da variação, quando o pedido traz a variação).
func ligarItens(ctx context.Context, tx pgx.Tx, conta uuid.UUID, itens []conector.ItemPedido) ([]ItemDoPedidoCanal, error) {
	out := make([]ItemDoPedidoCanal, 0, len(itens))
	for _, i := range itens {
		x := ItemDoPedidoCanal{AnuncioExtID: i.AnuncioExtID, VariacaoExtID: i.VariacaoExtID, SKU: i.SKU, Titulo: texto.Limitar(i.Titulo, 200), Qtd: i.Qtd, Preco: i.Preco.StringFixed(2)}
		var item *uuid.UUID
		var nome *string
		err := tx.QueryRow(ctx, `SELECT CASE WHEN $3 <> '' THEN v.item_id ELSE a.item_id END, it.nome
			FROM mkt_anuncios a LEFT JOIN mkt_variacoes v ON v.anuncio_id = a.id AND v.ext_variacao_id = $3
			LEFT JOIN itens it ON it.id = CASE WHEN $3 <> '' THEN v.item_id ELSE a.item_id END
			WHERE a.conta_id = $1 AND a.ext_id = $2`, conta, i.AnuncioExtID, i.VariacaoExtID).Scan(&item, &nome)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return nil, err
		}
		x.ItemID = item
		if nome != nil {
			x.ItemNome = *nome
		}
		out = append(out, x)
	}
	return out, nil
}

func totaisDoPedido(p conector.PedidoCanal) (bruto, liquido decimal.Decimal) {
	for _, i := range p.Itens {
		bruto = bruto.Add(i.Preco.Mul(decimal.NewFromInt(int64(i.Qtd))))
	}
	bruto = bruto.Round(2)
	liquido = bruto.Add(p.Frete).Sub(p.Comissao).Sub(p.TarifaFixa).Sub(p.FreteVendedor)
	return bruto, liquido
}

// resultado é o que fica em mkt_pedidos no fim de cada tentativa.
type resultado struct {
	pedido   *uuid.UUID
	status   string
	pend     string
	codigo   string
	cancelou bool
}

func (s *Service) gravarResultado(ctx context.Context, tenant uuid.UUID, conta ContaRef, id uuid.UUID, p conector.PedidoCanal, itens []ItemDoPedidoCanal, r resultado) error {
	bruto, liquido := totaisDoPedido(p)
	raw, _ := json.Marshal(itens)
	pagamentos := p.PagamentoIDs
	if pagamentos == nil {
		pagamentos = []string{}
	}
	return s.db.Tx(sistema(ctx, tenant), func(tx pgx.Tx) error {
		// Tarifas que vieram do detalhe de pagamento do canal (tarifas_fonte = 'pagamento', CV-11) valem mais que as do pedido: não são trocadas.
		_, err := tx.Exec(ctx, `UPDATE mkt_pedidos SET pedido_id = coalesce($2, pedido_id), status_canal = $3, pendencia = $4, pendencia_codigo = $5, bruto = $6, frete_comprador = $7,
			comissao = CASE WHEN tarifas_fonte = 'pagamento' THEN comissao ELSE $8 END, tarifa_fixa = CASE WHEN tarifas_fonte = 'pagamento' THEN tarifa_fixa ELSE $9 END,
			frete_vendedor = CASE WHEN tarifas_fonte = 'pagamento' THEN frete_vendedor ELSE $10 END, liquido = $11, itens = $12,
			pagamento_ids = CASE WHEN cardinality($14::text[]) > 0 THEN $14::text[] ELSE pagamento_ids END,
			cancelado_em = CASE WHEN $13 THEN coalesce(cancelado_em, now()) ELSE cancelado_em END, importando_ate = NULL, atualizado_em = now(),
			-- a lista de pedidos de alguns canais (Shopify) não traz o comprador; o nome chega no detalhe do pedido
			comprador_apelido = CASE WHEN $15 <> '' THEN $15 ELSE comprador_apelido END WHERE id = $1`,
			id, r.pedido, r.status, texto.Limitar(r.pend, 500), r.codigo, bruto, p.Frete, p.Comissao, p.TarifaFixa, p.FreteVendedor, liquido, raw, r.cancelou, pagamentos,
			texto.Limitar(p.Comprador, 120))
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE mkt_pedidos SET liquido = bruto + frete_comprador - comissao - tarifa_fixa - frete_vendedor WHERE id = $1 AND tarifas_fonte = 'pagamento'`, id); err != nil {
			return err
		}
		return atualizarPrevisto(ctx, tx, id)
	})
}

func (s *Service) linha(ctx context.Context, tenant uuid.UUID, conta ContaRef, id uuid.UUID, nivel, msg string) {
	_ = s.db.Tx(sistema(ctx, tenant), func(tx pgx.Tx) error {
		return s.registrar(ctx, tx, conta.ID, "pedido_canal", nivel, msg, map[string]any{"pedido_canal": id.String()})
	})
}

// criarPedidoDoCanal cria o pedido de venda (ou deixa a pendência que explica por que não deu).
func (s *Service) criarPedidoDoCanal(ctx context.Context, tenant uuid.UUID, conta ContaRef, id uuid.UUID, p conector.PedidoCanal) error {
	var err error
	if !p.Detalhado {
		err = s.chamarCanal(ctx, tenant, conta, func(c context.Context, cn conector.Conector, cr conector.Credencial) error {
			var e error
			p, e = cn.ObterPedido(c, cr, p.ExtID)
			return e
		})
		if err != nil {
			return err
		}
	}
	sctx := sistema(ctx, tenant)
	var itens []ItemDoPedidoCanal
	var canalVenda *uuid.UUID
	if err := s.db.Tx(sctx, func(tx pgx.Tx) error {
		var e error
		if itens, e = ligarItens(ctx, tx, conta.ID, p.Itens); e != nil {
			return e
		}
		return tx.QueryRow(ctx, `SELECT canal_venda_id FROM mkt_contas WHERE id = $1`, conta.ID).Scan(&canalVenda)
	}); err != nil {
		return err
	}
	pendente := func(codigo, msg string) error {
		s.linha(sctx, tenant, conta, id, "aviso", "Pedido "+p.ExtID+" com pendência: "+msg)
		return s.gravarResultado(ctx, tenant, conta, id, p, itens, resultado{status: p.Status, pend: msg, codigo: codigo})
	}
	if statusCancelado(p.Status) { // nunca chegou a ser venda: só guarda o registro
		s.linha(sctx, tenant, conta, id, "info", "Pedido "+p.ExtID+" cancelado no canal antes de ser importado.")
		return s.gravarResultado(ctx, tenant, conta, id, p, itens, resultado{status: p.Status, cancelou: true})
	}
	if len(itens) == 0 {
		return pendente(PendSemItens, "O canal não informou os itens do pedido.")
	}
	if p.TotalIncerto != "" {
		return pendente(PendTotal, p.TotalIncerto)
	}
	var sem []string
	for _, i := range itens {
		if i.ItemID == nil {
			nome := i.AnuncioExtID
			if i.SKU != "" {
				nome += " (SKU " + i.SKU + ")"
			}
			sem = append(sem, nome)
		}
	}
	if len(sem) > 0 {
		return pendente(PendItemSemVinculo, "Item sem vínculo com um produto: "+strings.Join(sem, ", ")+". Vincule o anúncio ao produto em Anúncios e importe novamente.")
	}
	if err := s.garantirIntermediador(sctx, tenant, conta); err != nil {
		return err
	}
	s.completarBairro(ctx, &p.Cliente.Endereco)
	cliente, aviso, err := s.clienteDoPedido(ctx, tenant, conta, p)
	if err != nil {
		if errors.Is(err, errInfra) {
			return err
		}
		return pendente(PendCliente, "Não foi possível cadastrar o cliente: "+mensagemApp(err))
	}
	forma, err := s.formaDoCanal(sctx, tenant, conta)
	if err != nil {
		return err
	}
	sit, err := s.situacaoDoStatus(sctx, tenant, conta.ID, p.Status)
	if err != nil {
		return err
	}
	if sit == nil {
		return pendente(PendSituacao, "Nenhuma situação de venda corresponde ao status «"+p.Status+"» do canal. Ajuste o mapa de status nas configurações da conta.")
	}
	// recuperação: o pedido já foi criado numa tentativa que caiu antes de gravar o elo
	marca := marcaDoPedido(conta, p)
	var existente *uuid.UUID
	if err := s.db.Tx(sctx, func(tx pgx.Tx) error {
		var x uuid.UUID
		e := tx.QueryRow(ctx, `SELECT id FROM pedidos WHERE observacoes_internas = $1 AND canal_origem = 'canal' AND deleted_at IS NULL ORDER BY created_at LIMIT 1`, marca).Scan(&x)
		if e == nil {
			existente = &x
		}
		if errors.Is(e, pgx.ErrNoRows) {
			return nil
		}
		return e
	}); err != nil {
		return err
	}
	pedidoID, pend, codigo, err := s.venda(ctx, tenant, conta, canalVenda, cliente, forma, *sit, existente, marca, p, itens)
	if err != nil {
		return pendente(PendErro, "Não foi possível criar a venda: "+mensagemApp(err))
	}
	if pend == "" && aviso != "" {
		pend, codigo = aviso, PendCliente
	}
	if err := s.gravarResultado(ctx, tenant, conta, id, p, itens, resultado{pedido: &pedidoID, status: p.Status, pend: pend, codigo: codigo}); err != nil {
		return err
	}
	msg := "Pedido " + p.ExtID + " importado como venda."
	if pend != "" {
		msg += " Atenção: " + pend
	}
	s.linha(sctx, tenant, conta, id, "info", msg)
	s.completarTarifas(ctx, tenant, conta, id, p)
	if codigo != PendEstoque {
		s.emitirAutomatico(ctx, tenant, conta, id, pedidoID)
	}
	return nil
}

// marcaDoPedido identifica o pedido do canal nas observações internas da venda.
func marcaDoPedido(conta ContaRef, p conector.PedidoCanal) string {
	return fmt.Sprintf("Pedido %s do %s", p.ExtID, nomeDoCanal(conta.Canal))
}

// errInfra marca o erro de banco que não é do pedido (a importação devolve o erro e tenta de novo).
var errInfra = errors.New("infra")

func mensagemApp(err error) string {
	if e, ok := apperr.As(err); ok {
		if len(e.Fields) > 0 {
			return e.Error()
		}
		return e.Msg
	}
	return "falha inesperada: " + texto.Limitar(err.Error(), 160)
}

const nomeConsumidor = "Consumidor final"

// documentoParaCadastro decide o documento com que o comprador entra no cadastro: o CPF ou o CNPJ (numérico ou alfanumérico)
// válido, ou vazio com o aviso da pendência.
func documentoParaCadastro(informado string) (doc, aviso string) {
	doc = conector.DocumentoDoComprador(informado)
	switch {
	case doc == "":
		return "", "O comprador não informou CPF/CNPJ ao canal: a venda usa o cliente «" + nomeConsumidor + "» e a NF-e só é emitida após informar o documento."
	case br.ValidDoc(doc):
		return doc, ""
	}
	return "", "O documento do comprador informado pelo canal é inválido."
}

// clienteDoPedido acha o cliente pelo CPF/CNPJ do comprador ou cadastra um novo (só nome, documento, endereço de entrega e o
// contato que o canal liberou). Sem documento, usa o cliente «Consumidor final (canal)»: a venda existe, mas a NF-e precisa de
// documento (aviso na pendência). Cliente já cadastrado nunca é alterado pelo canal.
func (s *Service) clienteDoPedido(ctx context.Context, tenant uuid.UUID, conta ContaRef, p conector.PedidoCanal) (uuid.UUID, string, error) {
	doc, aviso := documentoParaCadastro(p.Cliente.Documento)
	var id uuid.UUID
	err := s.db.Tx(sistema(ctx, tenant), func(tx pgx.Tx) error {
		var e error
		if doc == "" {
			id, e = s.clienteConsumidor(ctx, tx, conta)
			return e
		}
		achou, ok, e := cadastros.PessoaPorChave(ctx, tx, cadastros.Cliente, doc, "")
		if e != nil {
			return e
		}
		if ok {
			id = achou
			return nil
		}
		nome := strings.TrimSpace(p.Cliente.Nome)
		if nome == "" {
			nome = strings.TrimSpace(p.Comprador)
		}
		if nome == "" {
			nome = nomeConsumidor
		}
		tipo := "PF"
		if len(doc) == 14 {
			tipo = "PJ"
		}
		nove := 9
		in := cadastros.PessoaInput{TipoPessoa: tipo, Nome: nome, Documento: doc, TipoContribuinte: &nove, Email: p.Cliente.Email, Celular: p.Cliente.Telefone,
			Observacoes: "Cadastrado pela importação de pedidos do " + nomeDoCanal(conta.Canal) + "."}
		if tipo == "PJ" {
			in.RazaoSocial = nome
		}
		if end := p.Cliente.Endereco; end.CEP != "" || end.Logradouro != "" {
			in.Enderecos = []cadastros.Endereco{{Principal: true, CEP: end.CEP, Logradouro: end.Logradouro, Numero: end.Numero, Complemento: end.Complemento, Bairro: end.Bairro, Cidade: end.Cidade, UF: end.UF}}
		}
		// tudo vem do canal (nome do comprador, telefone formatado, Compl, Andar, Endereco2…): corta no teto do cadastro em vez de
		// recusar o pedido (SEG-35, SEG-36)
		in = cadastros.AjustarPessoaExterna(in)
		r, e := s.parc.Clientes.UpsertTx(ctx, tx, cadastros.Cliente, in, nil)
		id = r.ID
		return e
	})
	if err != nil {
		if _, ok := apperr.As(err); ok {
			return uuid.Nil, "", err
		}
		return uuid.Nil, "", fmt.Errorf("%w: %w", errInfra, err)
	}
	return id, aviso, nil
}

// clienteConsumidor devolve (criando se faltar) o cliente que representa as vendas do canal sem documento.
func (s *Service) clienteConsumidor(ctx context.Context, tx pgx.Tx, conta ContaRef) (uuid.UUID, error) {
	nome := nomeConsumidor + " (" + nomeDoCanal(conta.Canal) + ")"
	if id, ok, err := cadastros.PessoaPorChave(ctx, tx, cadastros.Cliente, "", nome); err != nil || ok {
		return id, err
	}
	nove := 9
	r, err := s.parc.Clientes.UpsertTx(ctx, tx, cadastros.Cliente, cadastros.PessoaInput{TipoPessoa: "PF", Nome: nome, TipoContribuinte: &nove,
		Observacoes: "Vendas do " + nomeDoCanal(conta.Canal) + " em que o comprador não informou o documento."}, nil)
	return r.ID, err
}

// formaDoCanal devolve (criando se faltar) a forma de pagamento «Marketplace — <canal>»: o canal recebe do comprador e repassa depois.
func (s *Service) formaDoCanal(ctx context.Context, tenant uuid.UUID, conta ContaRef) (uuid.UUID, error) {
	var id uuid.UUID
	err := s.db.Tx(sistema(ctx, tenant), func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `INSERT INTO formas_pagamento (id, tenant_id, nome, tipo) VALUES ($1, app_tenant(), $2, 'outro')
			ON CONFLICT (tenant_id, nome) DO UPDATE SET nome = EXCLUDED.nome RETURNING id`, uuid.Must(uuid.NewV7()), "Marketplace — "+nomeDoCanal(conta.Canal)).Scan(&id)
	})
	return id, err
}

// situacaoDoStatus resolve a situação de venda do status do canal: o mapa da conta e, sem linha, o padrão pelo papel da situação.
func (s *Service) situacaoDoStatus(ctx context.Context, tenant, conta uuid.UUID, status string) (*uuid.UUID, error) {
	var id *uuid.UUID
	err := s.db.Tx(sistema(ctx, tenant), func(tx pgx.Tx) error {
		var x uuid.UUID
		e := tx.QueryRow(ctx, `SELECT m.situacao_id FROM mkt_status_mapa m JOIN situacoes_pedido s ON s.id = m.situacao_id AND s.etapa = 'venda' WHERE m.conta_id = $1 AND m.status_canal = $2`, conta, status).Scan(&x)
		if e == nil {
			id = &x
			return nil
		}
		if !errors.Is(e, pgx.ErrNoRows) {
			return e
		}
		papel, ok := padraoStatus[status]
		if !ok {
			return nil
		}
		x, _, e = situacaoDoPapel(ctx, tx, papel)
		if e == nil {
			id = &x
			return nil
		}
		if errors.Is(e, pgx.ErrNoRows) {
			return nil
		}
		return e
	})
	return id, err
}

// situacaoSemEstoque é a situação de venda que não lança estoque (a de papel «aberta» ou, sem ela, qualquer que não lance).
func (s *Service) situacaoSemEstoque(ctx context.Context, tenant uuid.UUID) (*uuid.UUID, error) {
	var id *uuid.UUID
	err := s.db.Tx(sistema(ctx, tenant), func(tx pgx.Tx) error {
		x, _, e := situacaoDoPapel(ctx, tx, papelAberta)
		if errors.Is(e, pgx.ErrNoRows) {
			e = tx.QueryRow(ctx, `SELECT id FROM situacoes_pedido WHERE etapa = 'venda' AND NOT cancela AND NOT lanca_estoque ORDER BY ordem LIMIT 1`).Scan(&x)
		}
		if e == nil {
			id = &x
		}
		if errors.Is(e, pgx.ErrNoRows) {
			return nil
		}
		return e
	})
	return id, err
}

// venda cria o pedido de venda (ou aproveita o que uma tentativa anterior criou) e devolve o id com a pendência, se houver. O
// estoque insuficiente não perde a venda: ela entra na situação «Em aberto» (sem lançar estoque) e a pendência avisa.
func (s *Service) venda(ctx context.Context, tenant uuid.UUID, conta ContaRef, canalVenda *uuid.UUID, cliente, forma, situacao uuid.UUID, existente *uuid.UUID, marca string, p conector.PedidoCanal, itens []ItemDoPedidoCanal) (uuid.UUID, string, string, error) {
	if existente != nil {
		return *existente, "", "", nil
	}
	data := br.DataEm(p.CriadoEm)
	if p.CriadoEm.IsZero() {
		data = br.Hoje()
	}
	bruto, _ := totaisDoPedido(p)
	total := bruto.Add(p.Frete).Round(2)
	in := vendas.PedidoInput{Tipo: "produto", ClienteID: &cliente, SituacaoID: &situacao, CanalID: canalVenda, Data: data, Frete: p.Frete.StringFixed(2),
		Condicao: "avista", ObservacoesInternas: marca, Parcelas: []vendas.ParcelaPedidoInput{{Vencimento: data, Valor: total.StringFixed(2), FormaID: &forma, Observacao: "Recebido pelo " + nomeDoCanal(conta.Canal) + " (repasse)"}}}
	if end := p.Cliente.Endereco; end.CEP != "" || end.Logradouro != "" {
		// o endereço vem do canal: corta no teto do cadastro em vez de recusar a venda (SEG-36)
		e := cadastros.AjustarEnderecoExterno(cadastros.Endereco{Logradouro: end.Logradouro, Numero: end.Numero, Complemento: end.Complemento, Bairro: end.Bairro, Cidade: end.Cidade})
		in.EnderecoEntrega = &vendas.EnderecoEntrega{CEP: end.CEP, Logradouro: e.Logradouro, Numero: e.Numero, Complemento: e.Complemento, Bairro: e.Bairro, Cidade: e.Cidade, UF: end.UF}
	}
	for _, i := range itens {
		in.Itens = append(in.Itens, vendas.PedidoItemInput{ItemID: *i.ItemID, Quantidade: fmt.Sprint(i.Qtd), ValorUnit: i.Preco})
	}
	pend, codigo := "", ""
	ctx = vendas.ComImportacaoExterna(ctx) // CAD-04: a venda já aconteceu no canal; o bloqueio do cliente só entra no histórico
	ped, err := s.parc.Vendas.Criar(ctx, vendas.Venda, in)
	if err != nil && strings.Contains(mensagemApp(err), "Estoque insuficiente") {
		aberta, e := s.situacaoSemEstoque(ctx, tenant)
		if e != nil || aberta == nil {
			return uuid.Nil, "", "", err
		}
		in.SituacaoID = aberta
		if ped, err = s.parc.Vendas.Criar(ctx, vendas.Venda, in); err == nil {
			pend, codigo = "Estoque insuficiente para baixar a venda: ela foi criada na situação sem baixa de estoque. Ajuste o saldo e altere a situação.", PendEstoque
		}
	}
	if err != nil {
		return uuid.Nil, "", "", err
	}
	if err := s.db.Tx(sistema(ctx, tenant), func(tx pgx.Tx) error {
		_, e := tx.Exec(ctx, `UPDATE pedidos SET canal_origem = 'canal' WHERE id = $1`, ped.ID)
		return e
	}); err != nil {
		return uuid.Nil, "", "", fmt.Errorf("%w: %w", errInfra, err)
	}
	return ped.ID, pend, codigo, nil
}

// atualizarPedidoDoCanal acompanha o status do canal: muda a situação da venda pelo mapa (o cancelamento estorna estoque e
// financeiro pelas regras de sempre) e tenta de novo a pendência de estoque ou de situação.
func (s *Service) atualizarPedidoDoCanal(ctx context.Context, tenant uuid.UUID, conta ContaRef, id, pedido uuid.UUID, p conector.PedidoCanal) error {
	sctx := sistema(ctx, tenant)
	var itens []ItemDoPedidoCanal
	if err := s.db.Tx(sctx, func(tx pgx.Tx) error {
		var raw []byte
		if e := tx.QueryRow(ctx, `SELECT itens FROM mkt_pedidos WHERE id = $1`, id).Scan(&raw); e != nil {
			return e
		}
		return json.Unmarshal(raw, &itens)
	}); err != nil {
		return err
	}
	sit, err := s.situacaoDoStatus(sctx, tenant, conta.ID, p.Status)
	if err != nil {
		return err
	}
	r := resultado{status: p.Status, cancelou: statusCancelado(p.Status), pedido: &pedido}
	if sit == nil {
		r.status, r.pend, r.codigo = "", "Nenhuma situação de venda corresponde ao status «"+p.Status+"» do canal. Ajuste o mapa de status nas configurações da conta.", PendSituacao
	} else if _, e := s.parc.Vendas.TrocarSituacao(ctx, vendas.Venda, pedido, *sit); e != nil {
		r.status, r.pend, r.codigo = "", "Não foi possível alterar a situação da venda para o status «"+p.Status+"» do canal: "+mensagemApp(e), PendSituacao
		if strings.Contains(mensagemApp(e), "Estoque insuficiente") {
			r.codigo = PendEstoque
		}
		r.cancelou = false
	}
	if r.pend == "" && r.cancelou {
		var nota *int64
		_ = s.db.Tx(sctx, func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, `SELECT n.numero FROM notas_fiscais n WHERE n.pedido_id = $1 AND n.status = 'autorizada' AND n.deleted_at IS NULL LIMIT 1`, pedido).Scan(&nota)
		})
		if nota != nil {
			r.pend, r.codigo = fmt.Sprintf("O pedido foi cancelado no canal, mas a NF-e nº %d já está autorizada: cancele a nota em Fiscal.", *nota), PendSituacao
		}
	}
	if r.status == "" { // não conseguiu: mantém o status antigo para tentar de novo na próxima consulta
		_ = s.db.Tx(sctx, func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, `SELECT status_canal FROM mkt_pedidos WHERE id = $1`, id).Scan(&r.status)
		})
	}
	if err := s.gravarResultado(ctx, tenant, conta, id, p, itens, r); err != nil {
		return err
	}
	msg := "Status do pedido " + p.ExtID + " no canal: " + p.Status + "."
	nivel := "info"
	if r.pend != "" {
		msg, nivel = msg+" "+r.pend, "aviso"
	}
	s.linha(sctx, tenant, conta, id, nivel, msg)
	s.completarTarifas(ctx, tenant, conta, id, p)
	if r.pend == "" && !r.cancelou {
		s.emitirAutomatico(ctx, tenant, conta, id, pedido)
	}
	return nil
}

// completarBairro preenche o bairro que o canal não mandou (a Shopify não tem o campo) pela consulta de CEP do cadastro: a NF-e exige o
// bairro do destinatário e o CEP o determina. Chame fora de transação (consulta externa). Sem CEP válido ou com a consulta fora do ar,
// o endereço segue como veio e a nota aponta o endereço incompleto, como antes.
func (s *Service) completarBairro(ctx context.Context, e *conector.EnderecoCanal) {
	if s.parc == nil || s.parc.Consultas == nil || strings.TrimSpace(e.Bairro) != "" || len(br.Digits(e.CEP)) != 8 {
		return
	}
	c, err := s.parc.Consultas.CEP(ctx, e.CEP)
	if err != nil {
		slog.WarnContext(ctx, "canais: bairro pelo CEP", "err", err)
		return
	}
	e.Bairro = strings.TrimSpace(c.Bairro)
}

// garantirIntermediador cria, na primeira necessidade, o intermediador da NF-e da conta (CNPJ oficial do canal e o id do vendedor
// no canal como idCadIntTran) e o liga à conta. Quem já ligou outro à mão (Fiscal ou configurações) não é alterado.
func (s *Service) garantirIntermediador(ctx context.Context, tenant uuid.UUID, conta ContaRef) error {
	oficial, ok := intermediadorOficial[conta.Canal]
	if !ok {
		return nil
	}
	return s.db.Tx(sistema(ctx, tenant), func(tx pgx.Tx) error {
		var ligado *uuid.UUID
		var ext, apelido string
		if err := tx.QueryRow(ctx, `SELECT intermediador_id, ext_conta_id, apelido FROM mkt_contas WHERE id = $1 FOR UPDATE`, conta.ID).Scan(&ligado, &ext, &apelido); err != nil {
			return err
		}
		if ligado != nil {
			return nil
		}
		nome := oficial.Nome
		var existe bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM fiscal_intermediadores WHERE nome = $1 AND NOT (cnpj = $2 AND id_cad_int_tran = $3))`, nome, oficial.CNPJ, ext).Scan(&existe); err != nil {
			return err
		}
		if existe {
			nome = oficial.Nome + " (conta " + ext + ")"
		}
		var id uuid.UUID
		if err := tx.QueryRow(ctx, `INSERT INTO fiscal_intermediadores (id, tenant_id, nome, cnpj, id_cad_int_tran, canal) VALUES ($1, app_tenant(), $2, $3, $4, $5)
			ON CONFLICT (tenant_id, cnpj, id_cad_int_tran) DO UPDATE SET canal = EXCLUDED.canal RETURNING id`, uuid.Must(uuid.NewV7()), nome, oficial.CNPJ, ext, conta.Canal).Scan(&id); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE mkt_contas SET intermediador_id = $2, updated_at = now() WHERE id = $1`, conta.ID, id)
		return err
	})
}
