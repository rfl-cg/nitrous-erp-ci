// Package aprovacao é a alçada de compra, de pagamento e de venda (OE-19, ALC-02): a empresa (ou uma loja) define um valor (na venda, também um desconto médio), e a partir
// dele a compra só lança estoque/financeiro, e a conta a pagar só é baixada, depois que quem tem a permissão alcada.aprovar
// aprova. Quem pede não aprova o próprio pedido, e só uma pessoa logada decide (chave de API e MCP pedem e leem, nunca decidem),
// o mesmo desenho da exceção ao fechamento de período (OE-01, perms.RequireHumano).
// Sem regra, ou com a regra desligada, nada muda: o padrão é o comportamento de antes.
// A aprovação vale para o valor que o aprovador viu: se o documento passar dele, é preciso pedir de novo.
package aprovacao

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/acesso/consumo"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/edicao"
	"nitrous/api/internal/platform/eventos"
	"nitrous/api/internal/platform/mail"
	"nitrous/api/internal/platform/mensageria"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
)

const (
	PermConfig    = "config.alcada"
	PermVer       = "alcada.ver"
	PermSolicitar = "alcada.solicitar"
	PermAprovar   = "alcada.aprovar"

	// CodigoNecessaria é o código do erro 409 que o lançamento recebe quando falta a aprovação.
	CodigoNecessaria = "aprovacao_necessaria"
)

type Tipo string

const (
	Compra     Tipo = "compra"
	Pagamento  Tipo = "pagamento"
	Exportacao Tipo = "exportacao" // PERM-18: o alvo é o conteúdo de uma exportação (hash), pedido pela própria exportação, nunca por Solicitar
	Venda      Tipo = "venda"      // ALC-02: o alvo é o pedido (orçamento que vira venda, ou a venda que passa a lançar estoque/financeiro)
)

func (t Tipo) valido() bool { return t == Compra || t == Pagamento || t == Venda }

func (t Tipo) rotulo() string {
	switch t {
	case Compra:
		return "A compra"
	case Venda:
		return "A venda"
	}
	return "O pagamento"
}

// DescontoMedioVenda lê o desconto médio (%) do pedido. É preenchida pelo pacote vendas (que já calcula esse número para o
// desconto máximo do funcionário), para a alçada não duplicar a conta nem importar vendas (que importa a alçada).
var DescontoMedioVenda func(ctx context.Context, tx pgx.Tx, pedido uuid.UUID) (decimal.Decimal, error)

func descontoDaVenda(ctx context.Context, tx pgx.Tx, pedido uuid.UUID) (decimal.Decimal, error) {
	if DescontoMedioVenda == nil {
		return decimal.Zero, nil
	}
	return DescontoMedioVenda(ctx, tx, pedido)
}

// ExcedeLimiteVenda diz se o pedido passa de um limite de valor da pessoa que só a aprovação libera (PERM-09). Preenchida pelo pacote
// vendas, como DescontoMedioVenda: com ela o vendedor pode pedir a aprovação mesmo sem régua de alçada estourada.
var ExcedeLimiteVenda func(ctx context.Context, tx pgx.Tx, pedido uuid.UUID) (bool, error)

func excedeLimite(ctx context.Context, tx pgx.Tx, tipo Tipo, alvoID uuid.UUID, pessoa uuid.UUID) (bool, error) {
	if tipo != Venda || ExcedeLimiteVenda == nil {
		return false, nil
	}
	p := authctx.Atual(ctx)
	if pessoa != uuid.Nil && pessoa != p.Beneficiado() {
		p.Tipo, p.UserID, p.LojasDe, p.Beneficiario = "usuario", pessoa, uuid.Nil, uuid.Nil
		ctx = authctx.With(ctx, p)
	}
	return ExcedeLimiteVenda(ctx, tx, alvoID)
}

// CobrirLimite diz se há aprovação do pedido que libera o que passa dos limites da pessoa (PERM-09): para o total e o desconto de agora, e
// sem o pedido ter mudado desde o pedido da aprovação (quem aprova viu o documento). Só a anonimização do cliente conta como não mudar:
// ela guarda em versao_preservada a versão que deixou (PreservarNaAnonimizacao). Se a alçada de venda também pede aprovação, é ela que
// a consome; senão ela é consumida aqui.
func CobrirLimite(ctx context.Context, tx pgx.Tx, loja, pedido uuid.UUID, total, descontoPct decimal.Decimal) (bool, error) {
	var id uuid.UUID
	err := tx.QueryRow(ctx, `SELECT a.id FROM aprovacoes a JOIN pedidos p ON p.id = a.alvo_id WHERE a.tipo = 'venda' AND a.alvo_id = $1 AND a.estado = 'aprovada'
		AND `+sqlVale("a.")+` AND a.consumida_em IS NULL AND a.valor >= $2::numeric AND a.desconto >= $3::numeric AND (p.updated_at <= a.solicitada_em OR p.updated_at = a.versao_preservada) ORDER BY a.valor LIMIT 1 FOR UPDATE OF a`,
		pedido, total.String(), descontoPct.String()).Scan(&id)
	if err == pgx.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	r, ok, err := regraLer(ctx, tx, Venda, loja)
	if err != nil {
		return false, err
	}
	if !ok || !r.estoura(total, descontoPct) {
		_, err = tx.Exec(ctx, `UPDATE aprovacoes SET consumida_em = now(),estado=CASE WHEN fluxo IS NULL THEN estado ELSE 'consumida' END WHERE id = $1`, id)
	}
	return true, err
}

// ---------- Regra no fluxo (chamada pelos services de compras e financeiro) ----------

// regra são as réguas da alçada de uma loja: o valor (nulo = sem régua) e, só na venda, o desconto médio em %.
type regra struct {
	Limite   *decimal.Decimal
	Desconto *decimal.Decimal
}

// chavesAlcada são as chaves de limite (catálogo do acesso, PERM-08) em que a alçada de cada tipo é espelhada: o valor e, na venda, o
// desconto médio.
var chavesAlcada = map[Tipo]struct{ valor, desconto string }{
	Compra:    {valor: acesso.LimiteAlcadaCompra},
	Pagamento: {valor: acesso.LimiteAlcadaPagamento},
	Venda:     {valor: acesso.LimiteAlcadaVenda, desconto: acesso.LimiteAlcadaDesconto},
}

// regraLer devolve a regra que vale para a loja: a da loja, se houver, vale mais que a da empresa. Desligada = sem regra.
// Em compat (o padrão de toda empresa) vale só a tabela alcada_regras. Nos módulos em modo «ativo» vale o limite resolvido pela hierarquia
// de limites (empresa, loja, grupos e pessoa, com os tetos), que na migração nasce igual (a regra espelhada); em «sombra» só se compara.
func regraLer(ctx context.Context, tx pgx.Tx, tipo Tipo, loja uuid.UUID) (regra, bool, error) {
	return regraLerPara(ctx, tx, tipo, loja, uuid.Nil)
}

// regraLerPara é a regraLer para a pessoa que pede (a tela de situação, vista por outra pessoa, mostra a régua de quem pediu): nos módulos em
// «sombra» e «ativo» o limite é o dela; vazio = quem está logado.
func regraLerPara(ctx context.Context, tx pgx.Tx, tipo Tipo, loja, usuario uuid.UUID) (regra, bool, error) {
	r, ok, err := regraLegada(ctx, tx, tipo, loja)
	if err != nil {
		return regra{}, false, err
	}
	p := authctx.Atual(ctx)
	if usuario != uuid.Nil && usuario != p.Beneficiado() {
		p.Tipo, p.UserID, p.LojasDe, p.Beneficiario = "usuario", usuario, uuid.Nil, uuid.Nil
	}
	ch, tem := chavesAlcada[tipo]
	if !tem || len(p.AcessoModos) == 0 || acesso.ModoDoLimite(p.AcessoModos, ch.valor) == acesso.ModoCompat && (ch.desconto == "" || acesso.ModoDoLimite(p.AcessoModos, ch.desconto) == acesso.ModoCompat) {
		return r, ok, nil // compat: só a tabela de hoje, sem ler os limites novos
	}
	pega := func(chave string, atual *decimal.Decimal) (*decimal.Decimal, error) {
		ef, err := acesso.LimiteEmVigor(ctx, tx, p, loja, chave, acesso.LimiteLegado(chave, atual, nil), time.Now())
		return ef.Livre, err
	}
	var novo regra
	regraLigada := ok // a de hoje: em sombra ela segue valendo, mesmo sem nenhuma régua preenchida
	if !ok {
		r = regra{}
	}
	if novo.Limite, err = pega(ch.valor, r.Limite); err != nil {
		return regra{}, false, err
	}
	if ch.desconto != "" {
		if novo.Desconto, err = pega(ch.desconto, r.Desconto); err != nil {
			return regra{}, false, err
		}
	}
	ativa := acesso.ModoDoLimite(p.AcessoModos, ch.valor) == acesso.ModoAtivo || ch.desconto != "" && acesso.ModoDoLimite(p.AcessoModos, ch.desconto) == acesso.ModoAtivo
	if !ativa { // só sombra: vale a regra de hoje, inclusive o «ligada» dela (as duas réguas vazias também contam como regra)
		return novo, regraLigada, nil
	}
	return novo, novo.Limite != nil || novo.Desconto != nil, nil
}

// regraLegada lê a regra da tabela alcada_regras (a de hoje).
func regraLegada(ctx context.Context, tx pgx.Tx, tipo Tipo, loja uuid.UUID) (regra, bool, error) {
	rows, err := tx.Query(ctx, `SELECT loja_id, limite, limite_desconto, ativo FROM alcada_regras WHERE tipo = $1 AND (loja_id IS NULL OR loja_id = $2)`, string(tipo), loja)
	if err != nil {
		return regra{}, false, err
	}
	type reg struct {
		loja *uuid.UUID
		regra
		ativo bool
	}
	regs, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (reg, error) {
		var x reg
		return x, r.Scan(&x.loja, &x.Limite, &x.Desconto, &x.ativo)
	})
	if err != nil {
		return regra{}, false, err
	}
	var escolhida *reg
	for i := range regs {
		if regs[i].loja != nil || escolhida == nil {
			escolhida = &regs[i]
		}
	}
	if escolhida == nil || !escolhida.ativo {
		return regra{}, false, nil
	}
	return escolhida.regra, true, nil
}

// regraDe devolve o limite em valor da regra (compra e pagamento sempre têm; a venda pode ter só o desconto: aí não há valor).
func regraDe(ctx context.Context, tx pgx.Tx, tipo Tipo, loja uuid.UUID) (limite decimal.Decimal, ok bool, err error) {
	r, ok, err := regraLer(ctx, tx, tipo, loja)
	if err != nil || !ok || r.Limite == nil {
		return decimal.Zero, false, err
	}
	return *r.Limite, true, nil
}

// estoura diz se o valor ou o desconto médio chegam a uma das réguas (a partir do limite, inclusive).
func (r regra) estoura(valor, descontoPct decimal.Decimal) bool {
	return r.Limite != nil && !valor.LessThan(*r.Limite) || r.Desconto != nil && !descontoPct.LessThan(*r.Desconto)
}

// Consulta descreve o que o lançamento ou a baixa quer fazer, para a alçada decidir.
type Consulta struct {
	Tipo   Tipo
	Loja   uuid.UUID
	AlvoID uuid.UUID
	// Valor é o que sai (ou o total da compra): a aprovação precisa cobrir pelo menos isso.
	Valor decimal.Decimal
	// Base é o valor comparado ao limite, quando maior que Valor: o total do documento ou do parcelamento, para que dividir
	// em parcelas ou em baixas parciais não escape da alçada. Vazio = Valor.
	Base decimal.Decimal
	// Consome gasta a aprovação ao usá-la: ela vale para uma execução (o lançamento da compra, a baixa que quita).
	Consome bool
	// Desconto é o desconto médio (%) da venda: a aprovação só cobre se o aprovado for pelo menos este (ALC-02). Zero nos demais tipos.
	Desconto decimal.Decimal
	// CompraOrigem, na baixa automática de uma compra, aceita a aprovação da própria compra (aprovada e gasta nesta mesma
	// transação, no lançamento) como cobertura do pagamento que a forma "confirma sempre" faz no ato.
	CompraOrigem *uuid.UUID
}

func (c Consulta) base() decimal.Decimal {
	if c.Base.GreaterThan(c.Valor) {
		return c.Base
	}
	return c.Valor
}

// usarAprovacao confere se há aprovação do documento para o valor e, sendo Consome, gasta (uma execução por aprovação).
func usarAprovacao(ctx context.Context, tx pgx.Tx, c Consulta) (bool, error) {
	var id uuid.UUID
	err := tx.QueryRow(ctx, `SELECT id FROM aprovacoes WHERE tipo = $1 AND alvo_id = $2 AND estado = 'aprovada' AND `+sqlVale("")+` AND consumida_em IS NULL AND valor >= $3::numeric AND desconto >= $4::numeric
		ORDER BY valor LIMIT 1 FOR UPDATE`, string(c.Tipo), c.AlvoID, c.Valor.String(), c.Desconto.String()).Scan(&id)
	if err == pgx.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if c.Consome {
		_, err = tx.Exec(ctx, `UPDATE aprovacoes SET consumida_em = now(), estado=CASE WHEN fluxo IS NULL THEN estado ELSE 'consumida' END WHERE id = $1`, id)
	}
	return true, err
}

// erroDoDocumento leva o documento cuja aprovação falta, para quem precisa apontar o pedido de aprovação aberto (PERM-30b).
type erroDoDocumento struct {
	error
	tipos []Tipo
	alvo  uuid.UUID
}

func (e erroDoDocumento) Unwrap() error { return e.error }

// ComDocumento anota no erro de limite ou de alçada o documento que espera aprovação. Sem erro, sem nada.
func ComDocumento(err error, alvo uuid.UUID, tipos ...Tipo) error {
	if err == nil {
		return nil
	}
	return erroDoDocumento{err, tipos, alvo}
}

// PendenteDoErro devolve o pedido de aprovação aberto (pendente) do documento anotado no erro, se houver.
func PendenteDoErro(ctx context.Context, tx pgx.Tx, erro error) (*uuid.UUID, error) {
	var e erroDoDocumento
	if !errors.As(erro, &e) {
		return nil, nil
	}
	tipos := make([]string, len(e.tipos))
	for i, t := range e.tipos {
		tipos[i] = string(t)
	}
	var id uuid.UUID
	err := tx.QueryRow(ctx, `SELECT id FROM aprovacoes WHERE alvo_id = $1 AND tipo = ANY($2) AND estado = 'pendente' ORDER BY solicitada_em DESC LIMIT 1`, e.alvo, tipos).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &id, nil
}

// ExigirVenda é o Exigir da alçada de venda (ALC-02): o total do pedido ou o desconto médio chegam a uma das réguas da loja e
// não há aprovação do pedido para esse total e esse desconto, a venda não é concretizada (409, aprovacao_necessaria).
// Consome a aprovação; usada diz que uma aprovação foi gasta agora (a venda foi liberada por alçada).
func ExigirVenda(ctx context.Context, tx pgx.Tx, loja, pedido uuid.UUID, total, descontoPct decimal.Decimal) (usada bool, err error) {
	r, ok, err := regraLer(ctx, tx, Venda, loja)
	if err != nil || !ok || !r.estoura(total, descontoPct) {
		return false, err
	}
	if usada, err := usarAprovacao(ctx, tx, Consulta{Tipo: Venda, AlvoID: pedido, Valor: total, Desconto: descontoPct, Consome: true}); err != nil || usada {
		return usada, err
	}
	msg, err := Mudou(ctx, tx, pedido, Venda)
	if err != nil {
		return false, err
	}
	if msg != "" {
		msg += ": " + salveSemConcretizar
	} else {
		msg = fmt.Sprintf("A venda é de %s com desconto médio de %s%%, acima da alçada de venda (%s): solicite a aprovação de quem tem permissão antes de concretizar.",
			br.Reais(total), num.S2(descontoPct), r.texto())
	}
	return false, ComDocumento(apperr.ConflictCode(CodigoNecessaria, msg), pedido, Venda)
}

// texto descreve as réguas para as mensagens.
func (r regra) texto() string {
	var p []string
	if r.Limite != nil {
		p = append(p, br.Reais(*r.Limite))
	}
	if r.Desconto != nil {
		p = append(p, "desconto médio de "+num.S2(*r.Desconto)+"%")
	}
	return strings.Join(p, " ou ")
}

// Exigir recusa (409, código aprovacao_necessaria) o lançamento ou a baixa quando o valor chega ao limite da alçada e
// não há aprovação do documento para esse valor. Roda na transação da operação: recusar desfaz tudo, e a aprovação
// só é gasta (Consome) se a operação inteira for adiante.
func Exigir(ctx context.Context, tx pgx.Tx, c Consulta) error {
	limite, ok, err := regraDe(ctx, tx, c.Tipo, c.Loja)
	if err != nil || !ok || c.base().LessThan(limite) {
		return err
	}
	if usada, err := usarAprovacao(ctx, tx, c); err != nil || usada {
		return err
	}
	if c.CompraOrigem != nil {
		// Baixa automática de uma compra: o lançamento acabou de nascer, então não há aprovação de pagamento dele. Vale a aprovação
		// da própria compra (gasta agora no lançamento ou já gasta no lançamento anterior da mesma compra, como ao editar vencimentos
		// de uma compra já lançada) ou a de pagamento pedida para a compra, desde que cubra o total do parcelamento.
		var coberta bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM aprovacoes WHERE alvo_id = $1 AND tipo IN ('compra', 'pagamento') AND valor >= $2::numeric
			AND (NOT $3 OR consumida_em IS NULL OR consumida_em = now())
			AND (fluxo IS NULL AND estado = 'aprovada' AND (`+sqlVale("")+` OR `+sqlMesmoJaLancado("")+`)
			OR estado IN ('aprovada','consumida') AND expira_em > now() AND (app_hash_confere(hash_alvo,tipo,alvo_id) OR `+sqlMesmoJaLancado("")+`)))`,
			*c.CompraOrigem, c.base().String(), conteudoNovo(ctx)).Scan(&coberta); err != nil {
			return err
		}
		if coberta {
			if c.Consome {
				_, err = tx.Exec(ctx, `UPDATE aprovacoes SET consumida_em = now(), estado=CASE WHEN fluxo IS NULL THEN estado ELSE 'consumida' END WHERE tipo = 'pagamento' AND alvo_id = $1 AND estado = 'aprovada' AND `+sqlVale("")+` AND consumida_em IS NULL AND valor >= $2::numeric`,
					*c.CompraOrigem, c.base().String())
			}
			return err
		}
		msg, err := mudou(ctx, tx, *c.CompraOrigem, true, Compra, Pagamento)
		if err != nil {
			return err
		}
		if msg != "" {
			msg += ": " + voltarEmAberto
		} else {
			msg = fmt.Sprintf("O pagamento automático desta compra é de %s, acima da alçada de pagamento de %s. Solicite a aprovação do pagamento da compra (tipo pagamento) antes de lançar, ou salve a compra numa situação em aberto, solicite a aprovação e baixe a conta manualmente.",
				br.Reais(c.base()), br.Reais(limite))
		}
		return ComDocumento(apperr.ConflictCode(CodigoNecessaria, msg), *c.CompraOrigem, Compra, Pagamento)
	}
	msg := fmt.Sprintf("%s é de %s, acima da alçada de %s: solicite a aprovação de quem tem permissão antes de continuar.", c.Tipo.rotulo(), br.Reais(c.base()), br.Reais(limite))
	if c.Tipo == Pagamento {
		msg = fmt.Sprintf("O pagamento é de %s (o limite vale pelo total da conta ou do parcelamento: %s), acima da alçada de %s: solicite a aprovação de quem tem permissão antes de baixar.",
			br.Reais(c.Valor), br.Reais(c.base()), br.Reais(limite))
	}
	if m, err := Mudou(ctx, tx, c.AlvoID, c.Tipo); err != nil {
		return err
	} else if m != "" {
		saida := pedirDeNovo
		if c.Tipo == Compra && c.Consome { // o lançamento; receber e enviar ao fornecedor não regravam a compra
			saida = salveSemLancar
		}
		msg = m + ": " + saida
	}
	return ComDocumento(apperr.ConflictCode(CodigoNecessaria, msg), c.AlvoID, c.Tipo)
}

// dono é a pessoa por trás do principal: quem está logado, o criador da chave de API ou o usuário do OAuth. É ela que vale
// para "quem pede não aprova": pedir por MCP ou chave de API e aprovar na tela, com o mesmo usuário, é aprovar o próprio pedido.
func dono(p authctx.Principal) uuid.UUID {
	if p.Beneficiario != uuid.Nil { // re-execução do MCP (PERM-30): o pedido de limite abre em nome de quem pediu, não do aprovador
		return p.Beneficiario
	}
	if p.LojasDe != uuid.Nil {
		return p.LojasDe
	}
	return p.UserID
}

// Dono é a pessoa por trás do principal (veja dono): o aprovador do MCP (P-01b) usa a mesma regra de «quem pede».
func Dono(p authctx.Principal) uuid.UUID { return dono(p) }

// ---------- Service ----------

type Service struct {
	db      *db.DB
	Prova   func(context.Context, string) error
	Simular Simulador   // só a pilha de teste
	Mail    mail.Sender // entrega real dos links, por e-mail, só com acesso_config.aprovacao_links ligado
	AppURL  string
	Push    func(context.Context, uuid.UUID, string) bool
	// Mensagens é o canal de WhatsApp da empresa (links pelo canal «whatsapp»); nil = vão por e-mail.
	Mensagens *mensageria.Service
	entregas  *[]func()
	autor     *authctx.Principal // pedido decidido na mesma hora: sem link nem anúncio, trilha de quem clicou
	doClique  bool               // Q14: a aprovação nasce valendo poucos minutos
	envios    *sync.WaitGroup    // links saindo em segundo plano: o desligamento espera
	// loteAbaixo é o valor por item quando a decisão vem do lote (Q11): o pedido é conferido de novo, travado.
	loteAbaixo *decimal.Decimal
}

func NewService(d *db.DB) *Service { return &Service{db: d, envios: &sync.WaitGroup{}} }

type AlcadaRegra struct {
	ID             uuid.UUID    `json:"id"`
	Tipo           string       `json:"tipo" enum:"compra,pagamento,venda"`
	LojaID         *uuid.UUID   `json:"loja_id" doc:"Vazio: a empresa toda; a regra da loja prevalece sobre a da empresa"`
	LojaNome       string       `json:"loja_nome"`
	Limite         string       `json:"limite" doc:"A partir deste valor (inclusive) é preciso aprovação. Vazio na venda que só tem a régua de desconto"`
	LimiteDesconto string       `json:"limite_desconto" doc:"Só venda: a partir deste desconto médio, em %, é preciso aprovação. Vazio: sem régua de desconto"`
	Ativo          bool         `json:"ativo"`
	Fluxo          *FluxoConfig `json:"fluxo" doc:"Níveis, prazos e escalada das aprovações novas. Vazio: o comportamento de hoje"`
	PorNome        string       `json:"por_nome"`
	AtualizadoEm   time.Time    `json:"atualizado_em"`
}

type AlcadaRegraInput struct {
	edicao.Precondicao
	Tipo           string       `json:"tipo" enum:"compra,pagamento,venda"`
	LojaID         *uuid.UUID   `json:"loja_id,omitempty" required:"false" doc:"Vazio: a empresa toda"`
	Limite         string       `json:"limite,omitempty" required:"false" doc:"Valor em reais, maior que zero. Na venda pode ficar vazio se houver limite_desconto"`
	LimiteDesconto string       `json:"limite_desconto,omitempty" required:"false" doc:"Só venda: desconto médio em % (maior que zero, até 100) a partir do qual a venda pede aprovação"`
	Ativo          bool         `json:"ativo"`
	Fluxo          *FluxoConfig `json:"fluxo,omitempty" required:"false" doc:"Níveis, prazos e escalada das aprovações novas; vazio: como hoje. Vale só com o módulo em modo ativo"`
}

type Aprovacao struct {
	Nivel         int        `json:"nivel" doc:"Nível em que o pedido está (1 quando não há níveis)"`
	NiveisTotal   int        `json:"niveis_total" doc:"Quantos níveis o fluxo tem"`
	Necessarios   int        `json:"necessarios" doc:"Aprovações que o nível atual exige, de pessoas diferentes (N de M)"`
	Votos         int        `json:"votos" doc:"Aprovações já dadas no nível atual"`
	ExpiraEm      *time.Time `json:"expira_em"`
	v2            bool
	ID            uuid.UUID  `json:"id"`
	Tipo          string     `json:"tipo" enum:"compra,pagamento,venda,exportacao"`
	AlvoID        uuid.UUID  `json:"alvo_id" doc:"Id da compra, da conta a pagar ou do pedido (venda)"`
	AlvoNumero    *int64     `json:"alvo_numero"`
	AlvoDescricao string     `json:"alvo_descricao"`
	LojaID        uuid.UUID  `json:"loja_id"`
	LojaNome      string     `json:"loja_nome"`
	Valor         string     `json:"valor"`
	ValorOculto   bool       `json:"valor_oculto,omitempty" required:"false" doc:"O valor existe, mas o custo está oculto para quem consulta"`
	Estado        string     `json:"estado" enum:"pendente,aprovada,rejeitada,cancelada,consumida,invalidada,expirada,escalada"`
	MotivoPedido  string     `json:"motivo_pedido"`
	SolicitanteID *uuid.UUID `json:"solicitante_id" doc:"Quem pediu: o usuário, ou a chave de API, que fez o pedido"`
	Solicitante   string     `json:"solicitante"`
	SolicitadaEm  time.Time  `json:"solicitada_em"`
	Decisor       string     `json:"decisor"`
	DecisaoMotivo string     `json:"decisao_motivo"`
	DecididaEm    *time.Time `json:"decidida_em"`
	ConsumidaEm   *time.Time `json:"consumida_em" doc:"Quando a aprovação foi usada (a compra lançada ou a conta quitada): depois disso é preciso solicitar outra"`
	PodeDecidir   bool       `json:"pode_decidir" doc:"Pendente e o usuário atual pode aprovar ou rejeitar (não é quem pediu)"`
	Rota          string     `json:"rota" doc:"Caminho da tela do documento, dentro do app (onde se decide)"`
	AcimaDoMaximo bool       `json:"acima_do_maximo" doc:"Pendente, mas o documento excede o valor máximo que o usuário atual pode aprovar"`
	EmLote        bool       `json:"em_lote,omitempty" required:"false" doc:"Só na lista: pode entrar na aprovação em lote (valor por item abaixo do definido pela empresa)"`
	Teto          string     `json:"teto,omitempty" required:"false" doc:"Teto acumulado que aprovar este pedido libera (pagamentos no dia ou compras no mês); vazio: nenhum"`
	TetoResumo    string     `json:"teto_resumo,omitempty" required:"false" doc:"Pedido de teto pendente: o que a pessoa já usou no período, o limite livre, o máximo, o total com este documento e até quando a aprovação vale"`

	Mudancas *AprovacaoMudancas `json:"mudancas,omitempty" required:"false" doc:"Só no pedido de alteração: o que muda no documento. Os valores de compra não vêm para quem não vê custo"`

	tetoChave string
	usuarioID *uuid.UUID // a pessoa por trás de quem pediu (dono); é com ela que "quem pede não aprova" compara
	deCompra  bool       // custo-58: o alvo é uma compra, e o valor é o total dela
}

type AprovacaoPagina struct {
	Items   []Aprovacao `json:"items"`
	Total   int         `json:"total"`
	Page    int         `json:"page"`
	PerPage int         `json:"per_page"`
}

type AprovacaoSituacao struct {
	Exigida        bool       `json:"exigida" doc:"A alçada está ativada para este documento e o valor chega ao limite"`
	Limite         string     `json:"limite"`
	Valor          string     `json:"valor"`
	ValorOculto    bool       `json:"valor_oculto,omitempty" required:"false" doc:"O valor existe, mas o custo está oculto para quem consulta"`
	LimiteDesconto string     `json:"limite_desconto" doc:"Só venda: a régua de desconto médio (%), vazio se não houver"`
	Desconto       string     `json:"desconto" doc:"Só venda: o desconto médio atual do pedido (%)"`
	Liberada       bool       `json:"liberada" doc:"Há aprovação para este valor: pode lançar ou baixar"`
	Aprovacao      *Aprovacao `json:"aprovacao" doc:"A mais recente do documento"`
	Teto           string     `json:"teto,omitempty" required:"false" doc:"Teto acumulado que o documento excederia e exige aprovação (pagamentos no dia ou compras no mês); vazio: nenhum"`
	TetoDe         string     `json:"teto_de,omitempty" required:"false" doc:"Titular do teto quando não é o usuário que consulta: «do comprador» ou «de quem pediu»"`
	TetoNegado     string     `json:"teto_negado,omitempty" required:"false" doc:"O documento excede o máximo do teto, que nenhuma aprovação libera: a mensagem diz o que fazer"`
	Mudou          string     `json:"mudou,omitempty" required:"false" doc:"O documento mudou depois da aprovação, que por isso não é mais válida: o que mudou e o que fazer"`
	Alteracao      string     `json:"alteracao,omitempty" required:"false" doc:"A aprovação mais recente é de uma alteração ainda não salva (pendente ou aprovada): o que ela muda. Aprovada, basta salvar a mesma alteração"`
}

type AprovacaoFiltro struct {
	Estado  string `query:"estado" enum:"pendente,aprovada,rejeitada,cancelada,consumida,invalidada,expirada,escalada," doc:"Vazio: todas"`
	Tipo    string `query:"tipo" enum:"compra,pagamento,venda,exportacao,"`
	AlvoID  string `query:"alvo_id" format:"uuid" doc:"Aprovações de uma compra ou conta a pagar"`
	Decido  bool   `query:"decido" doc:"Apenas as pendentes que o usuário atual pode aprovar ou rejeitar; total é a quantidade delas"`
	Page    int    `query:"page" default:"1" minimum:"1"`
	PerPage int    `query:"per_page" default:"25" minimum:"1" maximum:"200"`
}

type SolicitarAprovacaoInput struct {
	Tipo   string    `json:"tipo" enum:"compra,pagamento,venda"`
	AlvoID uuid.UUID `json:"alvo_id" doc:"Id da compra ou da conta a pagar"`
	Motivo string    `json:"motivo,omitempty" required:"false" maxLength:"300" doc:"Por que a compra ou o pagamento é necessário"`
	Valor  string    `json:"valor,omitempty" required:"false" doc:"Só pagamento: o desembolso previsto, com juros, multa e tarifa, quando excede o total da conta. Vazio: o total da conta"`
	// Alteracao pede a aprovação da edição que acabou de ser recusada (documento já lançado que muda de fornecedor, cliente ou itens).
	Alteracao bool `json:"alteracao,omitempty" required:"false" doc:"Aprovar a alteração que acabou de ser recusada numa compra lançada ou venda concretizada (código aprovacao_necessaria_alteracao); depois de aprovada, salve a mesma alteração. Sem alteração recusada que ainda valha, o pedido é recusado: faça a alteração novamente"`
	// Proposta, quando vem, exige que a alteração guardada seja exatamente esta (o clique que libera o pedido de um agente).
	Proposta []byte `json:"-"`
}

type DecisaoInput struct {
	Codigo string `json:"codigo,omitempty" required:"false" maxLength:"6"`
	Motivo string `json:"motivo,omitempty" required:"false" maxLength:"300" doc:"Obrigatório ao rejeitar"`
}

func (s *Service) Regras(ctx context.Context) ([]AlcadaRegra, error) {
	// alcada.ver (a leitura que o escopo mcp:read leva, MCP-38) já vê os pedidos e a situação de cada um: ver o limite não dá mais poder.
	if err := perms.Require(ctx, PermConfig+"|"+PermAprovar+"|"+PermVer); err != nil {
		return nil, err
	}
	out := []AlcadaRegra{}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		lojas, restrito, err := perms.Restrito(ctx, tx)
		if err != nil {
			return err
		}
		// quem só alcança algumas lojas vê a regra da empresa (vale para a loja dele) e as regras das lojas dele
		rows, err := tx.Query(ctx, `SELECT r.id, r.tipo, r.loja_id, coalesce(l.nome, ''), coalesce(r.limite::text, ''), coalesce(r.limite_desconto::text, ''), r.ativo, r.por_nome, r.atualizado_em, r.fluxo
			FROM alcada_regras r LEFT JOIN lojas l ON l.id = r.loja_id WHERE (NOT $1 OR r.loja_id IS NULL OR r.loja_id = ANY($2)) ORDER BY r.tipo, (r.loja_id IS NOT NULL), l.nome`, restrito, lojas)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (AlcadaRegra, error) {
			var x AlcadaRegra
			var fl []byte
			err := r.Scan(&x.ID, &x.Tipo, &x.LojaID, &x.LojaNome, &x.Limite, &x.LimiteDesconto, &x.Ativo, &x.PorNome, &x.AtualizadoEm, &fl)
			x.Fluxo = lerFluxo(fl)
			return x, err
		})
		return err
	})
	return out, err
}

// DefinirRegra cria ou atualiza a regra do tipo na empresa (ou na loja). Só uma pessoa logada altera a alçada.
func (s *Service) DefinirRegra(ctx context.Context, in AlcadaRegraInput) ([]AlcadaRegra, error) {
	if err := perms.RequireHumano(ctx, PermConfig, "Somente um usuário conectado pode alterar a alçada."); err != nil {
		return nil, err
	}
	tipo := Tipo(in.Tipo)
	f := apperr.Fields{}
	if !tipo.valido() {
		f.Add("tipo", "Escolha compra, pagamento ou venda.")
	}
	limite := num.Moeda(f, "limite", in.Limite)
	desconto := num.Dec(f, "limite_desconto", in.LimiteDesconto)
	if desconto.Exponent() < -2 {
		f.Add("limite_desconto", "Informe o desconto com no máximo 2 casas decimais.")
	}
	switch {
	case tipo == Venda && !limite.IsPositive() && !desconto.IsPositive():
		f.Add("limite", "Informe o valor ou o desconto médio a partir do qual a venda pede aprovação.")
	case tipo != Venda && !limite.IsPositive(), limite.IsNegative(): // o segundo só chega aqui na venda com desconto
		f.Add("limite", num.MsgValorPositivo)
	}
	if tipo != Venda && !desconto.IsZero() {
		f.Add("limite_desconto", "A régua de desconto vale só para a venda.")
	} else if desconto.IsNegative() || desconto.GreaterThan(decimal.NewFromInt(100)) {
		f.Add("limite_desconto", "Informe um desconto médio entre 0 e 100%.")
	}
	if err := f.Err(); err != nil {
		return nil, err
	}
	var limiteDB, descontoDB *decimal.Decimal // régua zerada = sem régua (nulo no banco)
	if limite.IsPositive() {
		limiteDB = &limite
	}
	if desconto.IsPositive() {
		descontoDB = &desconto
	}
	p := authctx.Atual(ctx)
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := exigirAlcance(ctx, tx, in.LojaID); err != nil {
			return err
		}
		if in.LojaID != nil {
			var ok bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM lojas WHERE id = $1)`, *in.LojaID).Scan(&ok); err != nil {
				return err
			}
			if !ok {
				return apperr.Invalid(map[string]string{"loja_id": "Loja não encontrada."})
			}
		}
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('alcada_regras'), hashtext(app_tenant()::text))`); err != nil {
			return err
		}
		fluxo, errF := validarFluxo(ctx, tx, in.Fluxo)
		if errF != nil {
			return errF
		}
		var versao time.Time
		var id uuid.UUID
		var antes *string
		var a string
		err := tx.QueryRow(ctx, `SELECT id, coalesce(limite::text, ''), atualizado_em FROM alcada_regras WHERE tipo = $1 AND coalesce(loja_id, '00000000-0000-0000-0000-000000000000'::uuid) = coalesce($2::uuid, '00000000-0000-0000-0000-000000000000'::uuid) FOR UPDATE`,
			in.Tipo, in.LojaID).Scan(&id, &a, &versao)
		if err != nil && err != pgx.ErrNoRows {
			return err
		}
		if err := edicao.Conferir(in.Versao, versao); err != nil {
			return err
		}
		switch {
		case err == nil:
			antes = &a
			_, err = tx.Exec(ctx, `UPDATE alcada_regras SET limite = $2, limite_desconto = $6, ativo = $3, por_id = $4, por_nome = $5, atualizado_em = greatest(clock_timestamp(), atualizado_em + interval '1 microsecond'), fluxo = $7::jsonb WHERE id = $1`,
				id, limiteDB, in.Ativo, num.UUIDOuNil(p.AtorID()), p.Nome, descontoDB, fluxo)
		case err == pgx.ErrNoRows:
			id = uuid.Must(uuid.NewV7())
			_, err = tx.Exec(ctx, `INSERT INTO alcada_regras (id, tenant_id, tipo, loja_id, limite, ativo, por_id, por_nome, limite_desconto, fluxo) VALUES ($1, app_tenant(), $2, $3, $4, $5, $6, $7, $8, $9::jsonb)`,
				id, in.Tipo, in.LojaID, limiteDB, in.Ativo, num.UUIDOuNil(p.AtorID()), p.Nome, descontoDB, fluxo)
		}
		if err != nil {
			return err
		}
		return audit.Log(ctx, tx, "alcada", id, "regra_definida", map[string]any{"tipo": in.Tipo, "loja_id": in.LojaID, "limite": map[string]any{"de": antes, "para": num.S2(limite)}, "limite_desconto": num.S2(desconto), "ativo": in.Ativo, "fluxo": in.Fluxo})
	})
	if err != nil {
		return nil, err
	}
	return s.Regras(ctx)
}

func (s *Service) RemoverRegra(ctx context.Context, id uuid.UUID) error {
	if err := perms.RequireHumano(ctx, PermConfig, "Somente um usuário conectado pode alterar a alçada."); err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('alcada_regras'), hashtext(app_tenant()::text))`); err != nil {
			return err
		}
		var tipo string
		var loja *uuid.UUID
		err := tx.QueryRow(ctx, `SELECT tipo, loja_id FROM alcada_regras WHERE id = $1 FOR UPDATE`, id).Scan(&tipo, &loja)
		if err == pgx.ErrNoRows {
			return apperr.NotFound("Regra")
		}
		if err != nil {
			return err
		}
		if err := exigirAlcance(ctx, tx, loja); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM alcada_regras WHERE id = $1`, id); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "alcada", id, "regra_removida", map[string]string{"tipo": tipo})
	})
}

// exigirAlcance: a regra de uma loja só muda quem alcança essa loja; a da empresa toda, só quem alcança todas as lojas
// (ela vale também para as lojas que o usuário não vê).
func exigirAlcance(ctx context.Context, tx pgx.Tx, loja *uuid.UUID) error {
	if loja != nil {
		return perms.RequireLoja(ctx, tx, *loja)
	}
	if _, restrito, err := perms.Restrito(ctx, tx); err != nil {
		return err
	} else if restrito {
		return apperr.Forbidden("A regra da empresa toda só muda quem tem acesso a todas as lojas.")
	}
	return nil
}

// alvo é o documento sujeito à alçada, lido direto da tabela (o service não conhece os pacotes de compras e financeiro).
type alvo struct {
	loja      uuid.UUID
	lojaNome  string
	numero    *int64
	descricao string
	valor     decimal.Decimal
	desconto  decimal.Decimal // só venda: o desconto médio do pedido, em %
	base      decimal.Decimal // o que se compara ao limite: o total do parcelamento (pagamento) ou o próprio valor
}

func carregarAlvo(ctx context.Context, tx pgx.Tx, tipo Tipo, id uuid.UUID) (alvo, error) {
	var a alvo
	var err error
	switch tipo {
	case Venda:
		// o alvo é o pedido (orçamento prestes a virar venda, ou a venda que passa a lançar); só pedido vivo e da empresa
		err = tx.QueryRow(ctx, `SELECT p.loja_id, l.nome, coalesce(p.numero_venda, p.numero_orcamento), coalesce(c.nome, ''), p.total
			FROM pedidos p JOIN lojas l ON l.id = p.loja_id LEFT JOIN pessoas c ON c.id = p.cliente_id
			WHERE p.id = $1 AND p.deleted_at IS NULL`, id).Scan(&a.loja, &a.lojaNome, &a.numero, &a.descricao, &a.valor)
		a.base = a.valor
		if err == nil {
			a.desconto, err = descontoDaVenda(ctx, tx, id)
		}
	case Compra:
		err = tx.QueryRow(ctx, `SELECT c.loja_id, l.nome, c.numero, coalesce(p.nome, ''), c.total
			FROM compras c JOIN lojas l ON l.id = c.loja_id LEFT JOIN pessoas p ON p.id = c.fornecedor_id
			WHERE c.id = $1 AND c.deleted_at IS NULL`, id).Scan(&a.loja, &a.lojaNome, &a.numero, &a.descricao, &a.valor)
		a.base = a.valor
	default:
		// as parcelas do mesmo parcelamento contam pelo total do grupo: dividir uma conta não escapa da alçada
		err = tx.QueryRow(ctx, `SELECT x.loja_id, l.nome, x.numero, x.descricao, x.valor + x.juros - x.desconto,
				coalesce((SELECT sum(g.valor + g.juros - g.desconto) FROM lancamentos g WHERE g.grupo_id = x.grupo_id AND g.tipo = 'pagar' AND g.deleted_at IS NULL AND g.cancelado_em IS NULL), x.valor + x.juros - x.desconto)
			FROM lancamentos x JOIN lojas l ON l.id = x.loja_id WHERE x.id = $1 AND x.tipo = 'pagar' AND x.deleted_at IS NULL AND x.cancelado_em IS NULL`, id).Scan(&a.loja, &a.lojaNome, &a.numero, &a.descricao, &a.valor, &a.base)
	}
	if err == pgx.ErrNoRows && tipo == Pagamento {
		// pagamento pedido para uma compra (OE-19): vale para a baixa automática dos lançamentos que o lançamento da compra cria
		err = tx.QueryRow(ctx, `SELECT c.loja_id, l.nome, c.numero, coalesce(p.nome, ''), c.total
			FROM compras c JOIN lojas l ON l.id = c.loja_id LEFT JOIN pessoas p ON p.id = c.fornecedor_id
			WHERE c.id = $1 AND c.deleted_at IS NULL`, id).Scan(&a.loja, &a.lojaNome, &a.numero, &a.descricao, &a.valor)
		a.base = a.valor
	}
	if err == pgx.ErrNoRows && tipo == Pagamento {
		// OE-29b: devolução de adiantamento ao cliente (dinheiro que sai da empresa): o alvo é o crédito do cliente
		err = tx.QueryRow(ctx, `SELECT c.loja_id, l.nome, 'Devolução de adiantamento a ' || coalesce(p.razao_social, p.nome, ''), c.valor
			FROM creditos_cliente c JOIN lojas l ON l.id = c.loja_id JOIN pessoas p ON p.id = c.cliente_id
			WHERE c.id = $1 AND c.cancelado_em IS NULL`, id).Scan(&a.loja, &a.lojaNome, &a.descricao, &a.valor)
		a.base = a.valor
	}
	if err == pgx.ErrNoRows {
		switch tipo {
		case Compra:
			return a, apperr.NotFound("Compra")
		case Venda:
			return a, apperr.NotFound("Venda")
		}
		return a, apperr.NotFound("Conta a pagar")
	}
	if err != nil {
		return a, err
	}
	return a, perms.RequireLoja(ctx, tx, a.loja)
}

func permDoPedido(t Tipo) string {
	switch t {
	case Compra:
		return "estoque.compras.editar|estoque.compras.criar"
	case Venda:
		return "vendas.vendas.editar|vendas.vendas.criar|vendas.orcamentos.editar"
	case Exportacao:
		return PermSolicitar // quem exporta pede pela própria exportação; a permissão do módulo já foi conferida lá
	}
	return "financeiro.baixar|estoque.compras.editar|estoque.compras.criar" // as de compra: o pagamento automático de uma compra
}

const selectAprovacao = `SELECT a.id, a.tipo, a.alvo_id, a.alvo_numero, a.alvo_descricao, a.loja_id, l.nome, a.valor::text, a.estado, coalesce(a.motivo_pedido, ''),
		a.solicitante_id, a.solicitante_nome, a.solicitada_em, coalesce(a.decisor_nome, ''), coalesce(a.decisao_motivo, ''), a.decidida_em, a.consumida_em, a.solicitante_usuario_id,a.nivel,a.expira_em,a.fluxo IS NOT NULL,
		coalesce(jsonb_array_length(a.fluxo->'niveis'),1),greatest(coalesce((a.fluxo->'niveis'->(a.nivel-1)->>'necessarios')::int,1),1),
		(SELECT count(*)::int FROM aprovacao_votos v WHERE v.aprovacao_id=a.id AND v.nivel=a.nivel AND v.aprovado),
		app_aprovacao_rota(a.tipo,a.alvo_id), coalesce(a.teto_chave, ''), a.mudancas,
		EXISTS(SELECT 1 FROM compras c WHERE c.id = a.alvo_id)
	FROM aprovacoes a JOIN lojas l ON l.id = a.loja_id`

func lerAprovacao(ctx context.Context) func(pgx.CollectableRow) (Aprovacao, error) {
	p := authctx.Atual(ctx)
	pode := podeVotar(ctx)
	return func(r pgx.CollectableRow) (Aprovacao, error) {
		var a Aprovacao
		err := r.Scan(&a.ID, &a.Tipo, &a.AlvoID, &a.AlvoNumero, &a.AlvoDescricao, &a.LojaID, &a.LojaNome, &a.Valor, &a.Estado, &a.MotivoPedido,
			&a.SolicitanteID, &a.Solicitante, &a.SolicitadaEm, &a.Decisor, &a.DecisaoMotivo, &a.DecididaEm, &a.ConsumidaEm, &a.usuarioID, &a.Nivel, &a.ExpiraEm, &a.v2, &a.NiveisTotal, &a.Necessarios, &a.Votos, &a.Rota, &a.tetoChave, &a.Mudancas, &a.deCompra)
		a.Teto = consumo.NomeDoTeto(a.tetoChave)
		a.PodeDecidir = pode && a.Estado == "pendente" && !a.pedidoPor(dono(p))
		return a, err
	}
}

// pedidoPor: a pessoa pediu por qualquer canal (tela, chave de API, MCP).
func (a Aprovacao) pedidoPor(pessoa uuid.UUID) bool {
	return a.usuarioID != nil && *a.usuarioID == pessoa
}

func obter(ctx context.Context, tx pgx.Tx, id uuid.UUID, trava bool) (Aprovacao, error) {
	q := selectAprovacao + ` WHERE a.id = $1`
	if trava {
		if _, err := tx.Exec(ctx, `SELECT 1 FROM aprovacoes WHERE id = $1 FOR UPDATE`, id); err != nil {
			return Aprovacao{}, err
		}
	}
	rows, err := tx.Query(ctx, q, id)
	if err != nil {
		return Aprovacao{}, err
	}
	a, err := pgx.CollectExactlyOneRow(rows, lerAprovacao(ctx))
	if err == pgx.ErrNoRows {
		return a, apperr.NotFound("Pedido de aprovação")
	}
	if err != nil {
		return a, err
	}
	um := []Aprovacao{a}
	err = resumirTeto(ctx, tx, um)
	return um[0], err
}

func (s *Service) Listar(ctx context.Context, f AprovacaoFiltro) (res AprovacaoPagina, _ error) {
	defer func() {
		for i := range res.Items {
			esconderValor(ctx, &res.Items[i])
		}
	}()
	if err := perms.Require(ctx, PermVer+"|"+PermAprovar+"|"+PermSolicitar); err != nil {
		return AprovacaoPagina{}, err
	}
	jan := db.NovaJanela(f.Page, f.PerPage, 25, 200)
	f.Page, f.PerPage = jan.Page, jan.Per
	out := AprovacaoPagina{Items: []Aprovacao{}, Page: f.Page, PerPage: f.PerPage}
	p := authctx.Atual(ctx)
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		// só leitura: os prazos são aplicados pela rotina (Iniciar) e, na hora de decidir ou consumir, de forma preguiçosa
		c := db.NovasCondicoes("true")
		if f.Estado != "" {
			c.Add("a.estado = ?", f.Estado)
		}
		if f.Tipo != "" {
			c.Add("a.tipo = ?", f.Tipo)
		}
		campos := apperr.Fields{} // id ilegível é 422: sem isto a resposta traria os pedidos de qualquer alvo
		if id, ok := db.IDFiltro(campos, "alvo_id", f.AlvoID); ok {
			c.Add("a.alvo_id = ?", id)
		}
		if err := campos.Err(); err != nil {
			return err
		}
		// quem não é aprovador (nem vê tudo) enxerga só os pedidos que fez
		if !perms.Has(ctx, PermAprovar) && !perms.Has(ctx, PermVer) {
			c.Add("a.solicitante_usuario_id = ?", dono(p))
		}
		lojas, restrito, err := perms.Restrito(ctx, tx)
		if err != nil {
			return err
		}
		if restrito {
			c.Add("a.loja_id = ANY(?)", lojas)
		}
		if f.Decido {
			c.Raw("a.estado = 'pendente'")
		}
		cond := strings.Join(c.Onde, " AND ")
		if f.Decido {
			return decididasPorMim(ctx, tx, cond, c.Args, jan, &out)
		}
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM aprovacoes a WHERE `+cond, c.Args...).Scan(&out.Total); err != nil {
			return err
		}
		limite, argsJ := jan.SQLParam(c.Proximo())
		c.Args = append(c.Args, argsJ...)
		rows, err := tx.Query(ctx, selectAprovacao+` WHERE `+cond+` ORDER BY (a.estado = 'pendente') DESC, a.solicitada_em DESC`+limite, c.Args...)
		if err != nil {
			return err
		}
		out.Items, err = pgx.CollectRows(rows, lerAprovacao(ctx))
		if err != nil {
			return err
		}
		if err := marcarPodeDecidir(ctx, tx, out.Items); err != nil {
			return err
		}
		if err := resumirTeto(ctx, tx, out.Items); err != nil {
			return err
		}
		return marcarEmLote(ctx, tx, out.Items)
	})
	return out, err
}

// podeVotar é a condição de entrada para decidir: pessoa (não chave) com «alcada.aprovar». O resto é conferido por pedido.
func podeVotar(ctx context.Context) bool {
	return perms.Has(ctx, PermAprovar) && authctx.Atual(ctx).Tipo == "usuario"
}

// decididasPorMim é a lista com `decido`: quem pode decidir depende de nível, teto e votos (marcarPodeDecidir), que não cabem no
// WHERE; lê todas as pendentes, deixa as que a pessoa decide e só então pagina, para o total não depender da página.
func decididasPorMim(ctx context.Context, tx pgx.Tx, cond string, args []any, jan db.Janela, out *AprovacaoPagina) error {
	if !podeVotar(ctx) {
		return nil
	}
	// x:ok sql: cond vem de db.Condicoes; valores em $n
	rows, err := tx.Query(ctx, selectAprovacao+` WHERE `+cond+` ORDER BY a.solicitada_em DESC`, args...)
	if err != nil {
		return err
	}
	todas, err := pgx.CollectRows(rows, lerAprovacao(ctx))
	if err != nil {
		return err
	}
	if err := marcarPodeDecidir(ctx, tx, todas); err != nil {
		return err
	}
	todas = slices.DeleteFunc(todas, func(a Aprovacao) bool { return !a.PodeDecidir })
	out.Total = len(todas)
	de := min((jan.Page-1)*jan.Per, len(todas)) //janela:ok fatia em memória: quem pode decidir não cabe no WHERE
	out.Items = append(out.Items, todas[de:min(de+jan.Per, len(todas))]...)
	if err := resumirTeto(ctx, tx, out.Items); err != nil {
		return err
	}
	return marcarEmLote(ctx, tx, out.Items)
}

// guardarResumoDoTeto apaga o resumo do teto (o consumo e os limites de uma pessoa) para quem não decide, não pediu e não é o dono do
// teto. Chame depois de marcarPodeDecidir.
func guardarResumoDoTeto(ctx context.Context, tx pgx.Tx, a *Aprovacao) error {
	p := authctx.Atual(ctx)
	if a.TetoResumo == "" || a.PodeDecidir || a.pedidoPor(dono(p)) {
		return nil
	}
	var seu bool
	if err := tx.QueryRow(ctx, `SELECT coalesce(beneficiario_id = $2, false) FROM aprovacoes WHERE id = $1`, a.ID, p.Beneficiado()).Scan(&seu); err != nil {
		return err
	}
	if !seu {
		a.TetoResumo = ""
	}
	return nil
}

// marcarPodeDecidir aplica às aprovações v2 a mesma conferência do voto (app_aprovacao_elegivel): nível, substituto, equipe, limite do
// nível e quem já votou. Um pedido vencido que a rotina ainda não fechou também não aceita decisão.
func marcarPodeDecidir(ctx context.Context, tx pgx.Tx, itens []Aprovacao) error {
	p := authctx.Atual(ctx)
	agora := time.Now()
	m := &maximos{}
	for i := range itens {
		a := &itens[i]
		if a.PodeDecidir && Tipo(a.Tipo) != Exportacao {
			max, err := m.doAprovador(ctx, tx, a.ID, a.LojaID, Tipo(a.Tipo))
			if err != nil {
				return err
			}
			if max != nil {
				total, err := valorDoDocumento(ctx, tx, Tipo(a.Tipo), a.AlvoID, num.DecOuZero(a.Valor))
				if err != nil {
					return err
				}
				a.AcimaDoMaximo = total.GreaterThan(*max)
				a.PodeDecidir = !a.AcimaDoMaximo
			}
		}
		if !a.PodeDecidir || !a.v2 {
			continue
		}
		if a.ExpiraEm != nil && !a.ExpiraEm.After(agora) {
			a.PodeDecidir = false
			continue
		}
		if err := tx.QueryRow(ctx, `SELECT app_aprovacao_elegivel($1,$2)`, a.ID, p.UserID).Scan(&a.PodeDecidir); err != nil {
			return err
		}
	}
	return nil
}

// Situacao diz se a alçada vale para o documento (pelo valor e pela regra da loja dele) e como está a aprovação.
func (s *Service) Situacao(ctx context.Context, tipo Tipo, alvoID uuid.UUID) (res AprovacaoSituacao, _ error) {
	var deCompra bool
	defer func() {
		if deCompra && acesso.CustoOculto(ctx) {
			res.Valor, res.ValorOculto = "", true
			res.TetoNegado, res.Mudou = acesso.TextoSemQuantias(res.TetoNegado), acesso.TextoSemQuantias(res.Mudou)
		}
		if res.Aprovacao != nil {
			esconderValor(ctx, res.Aprovacao)
		}
	}()
	if err := perms.Require(ctx, PermVer+"|"+PermAprovar+"|"+PermSolicitar); err != nil {
		return AprovacaoSituacao{}, err
	}
	if !tipo.valido() {
		return AprovacaoSituacao{}, apperr.Invalid(map[string]string{"tipo": "Escolha compra, pagamento ou venda."})
	}
	out := AprovacaoSituacao{Valor: "0.00"}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		a, err := carregarAlvo(ctx, tx, tipo, alvoID)
		if err != nil {
			return err
		}
		out.Valor = num.S2(a.valor)
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM compras WHERE id = $1)`, alvoID).Scan(&deCompra); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, selectAprovacao+` WHERE a.tipo = $1 AND a.alvo_id = $2 ORDER BY a.solicitada_em DESC LIMIT 1`, string(tipo), alvoID)
		if err != nil {
			return err
		}
		ult, err := pgx.CollectRows(rows, lerAprovacao(ctx))
		if err != nil {
			return err
		}
		if err = marcarPodeDecidir(ctx, tx, ult); err != nil {
			return err
		}
		if err = resumirTeto(ctx, tx, ult); err != nil {
			return err
		}
		// PERM-28b: guarda quando quem pode decidir abriu o pedido (só a primeira vez), para medir o tempo até a decisão
		if len(ult) > 0 && ult[0].PodeDecidir && acesso.PessoaNaTela(ctx) { // o agente e o assistente só leem
			if _, err = tx.Exec(ctx, `INSERT INTO aprovacao_aberturas(aprovacao_id,usuario_id) VALUES($1,$2) ON CONFLICT DO NOTHING`, ult[0].ID, authctx.Atual(ctx).UserID); err != nil {
				return err
			}
		}
		// a régua é a de quem pediu a aprovação (em sombra e ativo o limite é por pessoa); sem pedido, a de quem olha
		quem := uuid.Nil
		if len(ult) > 0 {
			if err = guardarResumoDoTeto(ctx, tx, &ult[0]); err != nil {
				return err
			}
			out.Aprovacao = &ult[0]
			if ult[0].usuarioID != nil {
				quem = *ult[0].usuarioID
			}
		}
		r, ok, err := regraLerPara(ctx, tx, tipo, a.loja, quem)
		if err != nil {
			return err
		}
		if ok {
			if r.Limite != nil {
				out.Limite = num.S2(*r.Limite)
			}
			if r.Desconto != nil {
				out.LimiteDesconto = num.S2(*r.Desconto)
			}
			out.Exigida = r.estoura(a.base, a.desconto)
		}
		if !out.Exigida {
			if out.Exigida, err = excedeLimite(ctx, tx, tipo, alvoID, quem); err != nil {
				return err
			}
		}
		if tipo == Venda {
			out.Desconto = num.S2(a.desconto)
		}
		// o teto é o de quem olha; sem teto dele, o de quem pediu (o aprovador vê o documento com o pedido de outra pessoa). Quem
		// decidiu o pedido não o gasta: para essa pessoa vale o que a decisão liberou a quem pediu
		de := authctx.Atual(ctx).Beneficiado()
		if len(ult) > 0 && quem != uuid.Nil {
			decidiu, err := decidiuPedido(ctx, tx, ult[0].ID, de)
			if err != nil {
				return err
			}
			if decidiu {
				de = quem
			}
		}
		teto, err := tetoDoPedido(ctx, tx, tipo, a.loja, alvoID, de, decimal.Zero)
		if err != nil {
			return err
		}
		if teto.chave == "" && quem != uuid.Nil && quem != de {
			de = quem
			if teto, err = tetoDoPedido(ctx, tx, tipo, a.loja, alvoID, de, decimal.Zero); err != nil {
				return err
			}
			if teto.negado != "" { // o máximo de quem pediu não fecha a tela de quem olha
				teto = tetoPedido{}
			}
		}
		comum := func() error {
			return tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM aprovacoes WHERE tipo = $1 AND alvo_id = $2 AND estado = 'aprovada' AND `+sqlVale("")+` AND consumida_em IS NULL AND valor >= $3::numeric AND desconto >= $4::numeric)`,
				string(tipo), alvoID, a.valor.String(), a.desconto.String()).Scan(&out.Liberada)
		}
		// edicao-58: pedido (ou aprovação) de uma alteração ainda não salva, enquanto o documento é o de antes dela
		if len(ult) > 0 && (ult[0].Estado == "pendente" || ult[0].Estado == "aprovada") {
			err := tx.QueryRow(ctx, `SELECT alvo_descricao FROM aprovacoes WHERE id = $1 AND hash_base IS NOT NULL AND consumida_em IS NULL AND app_hash_confere(hash_base, tipo, alvo_id)`,
				ult[0].ID).Scan(&out.Alteracao)
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
		}
		// a aprovação que o conteúdo novo derrubou: dizer o que mudou
		porQue := func() error {
			if !out.Exigida || out.Liberada || out.Alteracao != "" {
				return nil
			}
			if out.Mudou, err = Mudou(ctx, tx, alvoID, tipo); out.Mudou != "" {
				out.Mudou += ": " + pedirDeNovo
			}
			return err
		}
		if teto.chave == "" {
			if err = comum(); err != nil {
				return err
			}
			return porQue()
		}
		// só uma aprovação pedida para o teto o libera
		out.Exigida, out.Teto, out.TetoNegado = true, consumo.NomeDoTeto(teto.chave), teto.negado
		if teto.dono != authctx.Atual(ctx).Beneficiado() {
			out.TetoDe = "de quem pediu"
			if teto.comprador != nil && teto.dono == *teto.comprador {
				out.TetoDe = "do comprador"
			}
		}
		if teto.negado != "" {
			return nil
		}
		if out.Liberada, err = aprovadoParaTeto(ctx, tx, tipo, alvoID, teto.chave, a.valor, de); err != nil {
			return err
		}
		if !out.Liberada && teto.dono != de { // o teto é só do comprador: a aprovação comum basta para quem lança no próprio nome
			if err = comum(); err != nil {
				return err
			}
		}
		return porQue()
	})
	return out, err
}

// Solicitar abre o pedido de aprovação do documento, com o valor dele agora. Já havendo um pendente para o mesmo valor,
// devolve esse; se o valor mudou, o pendente antigo é cancelado e abre-se outro. Chave de API e MCP podem pedir.
func (s *Service) Solicitar(ctx context.Context, in SolicitarAprovacaoInput) (res Aprovacao, falha error) {
	defer func() {
		esconderValor(ctx, &res)
		if Tipo(in.Tipo) != Venda { // compra e pagamento de compra citam o total
			falha = acesso.SemQuantias(ctx, falha)
		}
	}()
	tipo := Tipo(in.Tipo)
	if !tipo.valido() {
		return Aprovacao{}, apperr.Invalid(map[string]string{"tipo": "Escolha compra, pagamento ou venda."})
	}
	if err := perms.Require(ctx, PermSolicitar+"|"+permDoPedido(tipo)); err != nil {
		return Aprovacao{}, err
	}
	var out Aprovacao
	err := s.txComLinks(ctx, func(s *Service, tx pgx.Tx) error {
		return s.solicitarTx(ctx, tx, in, nil, &out)
	})
	return out, err
}

// SolicitarCampo usa a mesma transação do orçamento. A ausência de excesso é normal na sincronização.
func (s *Service) SolicitarCampo(ctx context.Context, tx pgx.Tx, pedido, offline uuid.UUID) (bool, error) {
	if err := perms.Require(ctx, "vendas.orcamentos.criar"); err != nil {
		return false, err
	}
	var a Aprovacao
	err := s.solicitarTx(ctx, tx, SolicitarAprovacaoInput{Tipo: string(Venda), AlvoID: pedido, Motivo: "Pedido sincronizado pelo vendedor em campo"}, &offline, &a)
	return a.ID != uuid.Nil, err
}

func (s *Service) solicitarTx(ctx context.Context, tx pgx.Tx, in SolicitarAprovacaoInput, offline *uuid.UUID, out *Aprovacao) error {
	tipo := Tipo(in.Tipo)
	p := authctx.Atual(ctx)
	if in.Alteracao {
		if feito, err := s.pedirAlteracao(ctx, tx, in, out); err != nil || feito {
			return err
		}
	}
	a, err := carregarAlvo(ctx, tx, tipo, in.AlvoID)
	if err != nil {
		return err
	}
	if in.Alteracao { // sem alteração que ainda valha, um pedido do documento de agora não deixaria salvar a mudança
		return apperr.Conflict("Não há alteração aguardando aprovação: passaram 72 horas da recusa ou o documento mudou. Feche, abra a edição, faça a alteração, salve e solicite novamente.")
	}
	r, ok, err := regraLer(ctx, tx, tipo, a.loja)
	if err != nil {
		return err
	}
	if in.Tipo == string(Pagamento) && strings.TrimSpace(in.Valor) != "" {
		f := apperr.Fields{}
		if v := num.Moeda(f, "valor", in.Valor); f.Err() == nil && v.GreaterThan(a.valor) {
			a.valor = v
		}
	}
	passa, err := excedeLimite(ctx, tx, tipo, in.AlvoID, uuid.Nil)
	if err != nil {
		return err
	}
	desembolso := decimal.Zero // só o pagamento aceita um valor acima do documento (juros, multa, tarifa)
	if tipo == Pagamento && strings.TrimSpace(in.Valor) != "" {
		desembolso = a.valor
	}
	teto, err := tetoDoPedido(ctx, tx, tipo, a.loja, in.AlvoID, p.Beneficiado(), desembolso)
	if err != nil {
		return err
	}
	if teto.negado != "" { // acima do máximo nada libera: diz isso em vez de abrir um pedido que não serviria
		if offline != nil {
			return nil
		}
		return apperr.Conflict(teto.negado)
	}
	if !passa && teto.chave == "" && (!ok || !(r.estoura(a.base, a.desconto) || r.estoura(a.valor, a.desconto))) {
		if offline != nil {
			return nil
		}
		return apperr.Conflict(tipo.rotulo() + " não precisa de aprovação: a alçada está desativada ou o valor está abaixo dela.")
	}
	if err := s.atualizar(ctx, tx, &in.AlvoID, nil); err != nil {
		return err
	}
	// PERM-09: a aprovação de um limite vale para o pedido como estava: a que é anterior à última mudança dele não conta mais
	var desde *time.Time
	if passa {
		if err := tx.QueryRow(ctx, `SELECT updated_at FROM pedidos WHERE id = $1`, in.AlvoID).Scan(&desde); err != nil {
			return err
		}
	}
	var aprovada bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM aprovacoes WHERE tipo = $1 AND alvo_id = $2 AND estado = 'aprovada' AND `+sqlVale("")+` AND consumida_em IS NULL AND valor >= $3::numeric AND desconto >= $4::numeric
				AND ($5::timestamptz IS NULL OR solicitada_em >= $5 OR versao_preservada = $5))`, in.Tipo, in.AlvoID, a.valor.String(), a.desconto.String(), desde).Scan(&aprovada); err != nil {
		return err
	}
	if teto.chave != "" { // a aprovação de alçada comum não libera o teto
		if aprovada, err = aprovadoParaTeto(ctx, tx, tipo, in.AlvoID, teto.chave, a.valor, p.Beneficiado()); err != nil {
			return err
		}
	}
	if aprovada {
		if tipo == Pagamento {
			return apperr.Conflict("O pagamento já está aprovado para este valor. Se a baixa tem juros, multa ou tarifa que o fazem passar dele, informe o valor do desembolso para pedir novamente.")
		}
		return apperr.Conflict(tipo.rotulo() + " já está aprovada para este valor.")
	}
	var pend uuid.UUID
	var pendValor, pendDesconto decimal.Decimal
	var pendAntiga, pendAlteracao bool
	periodoTeto := ""
	if teto.chave != "" {
		periodoTeto, _ = consumo.PeriodoAtual(teto.chave)
	}
	// o pendente que não libera o teto de agora (outro dia, outro mês ou nenhum) dá lugar a um novo
	err = tx.QueryRow(ctx, `SELECT id, valor, desconto, coalesce(solicitada_em < $3::timestamptz AND versao_preservada IS DISTINCT FROM $3::timestamptz, false)
			OR $4 <> '' AND (teto_chave IS DISTINCT FROM $4 OR teto_periodo IS DISTINCT FROM nullif($5, '')::date), hash_base IS NOT NULL
		FROM aprovacoes WHERE tipo = $1 AND alvo_id = $2 AND estado = 'pendente' FOR UPDATE`,
		in.Tipo, in.AlvoID, desde, teto.chave, periodoTeto).Scan(&pend, &pendValor, &pendDesconto, &pendAntiga, &pendAlteracao)
	switch {
	case err == nil && !pendAntiga && !pendAlteracao && pendValor.Equal(a.valor) && !pendDesconto.LessThan(a.desconto):
		if teto.chave != "" {
			if outro, err := pendenteDeOutro(ctx, tx, pend, dono(p)); err != nil {
				return err
			} else if outro != "" {
				return apperr.Conflict("Já há um pedido de aprovação deste pagamento feito por " + outro + ", que libera só para essa pessoa. Aguarde a decisão ou solicite que ela faça a baixa.")
			}
		}
		um := make([]Aprovacao, 1)
		if um[0], err = obter(ctx, tx, pend, false); err != nil {
			return err
		}
		if err = marcarPodeDecidir(ctx, tx, um); err != nil {
			return err
		}
		*out = um[0]
		return guardarResumoDoTeto(ctx, tx, out)
	case err == nil:
		if _, err := tx.Exec(ctx, `UPDATE aprovacoes SET estado = 'cancelada', decidida_em = now() WHERE id = $1`, pend); err != nil {
			return err
		}
		motivo := "o valor ou o desconto mudou"
		if pendAlteracao {
			motivo = "pedido do documento como está"
		}
		if err := audit.Log(ctx, tx, "aprovacao", pend, "cancelada", map[string]string{"motivo": motivo}); err != nil {
			return err
		}
	case err != pgx.ErrNoRows:
		return err
	}
	return s.abrirPedido(ctx, tx, tipo, in.AlvoID, a, in.Motivo, offline, nil, teto, out)
}

// abrirPedido grava o pedido pendente. «alt» é a alteração ainda não salva (edicao-58): o pedido fica preso ao documento como ficaria,
// e não ao de agora.
func (s *Service) abrirPedido(ctx context.Context, tx pgx.Tx, tipo Tipo, alvoID uuid.UUID, a alvo, motivo string, offline *uuid.UUID, alt *proposta, teto tetoPedido, out *Aprovacao) error {
	p := authctx.Atual(ctx)
	id := uuid.Must(uuid.NewV7())
	if _, err := tx.Exec(ctx, `INSERT INTO aprovacoes (id, tenant_id, loja_id, tipo, alvo_id, alvo_numero, alvo_descricao, valor, motivo_pedido, solicitante_id, solicitante_nome, solicitante_usuario_id, desconto,offline_id)
			VALUES ($1, app_tenant(), $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12,$13)`,
		id, a.loja, string(tipo), alvoID, a.numero, a.descricao, a.valor, texto.Nulo(strings.TrimSpace(motivo)), num.UUIDOuNil(p.AtorID()), p.Nome, num.UUIDOuNil(dono(p)), a.desconto, offline); err != nil {
		return err
	}
	// a impressão do documento vale em qualquer modo: é o que o pedido libera
	var err error
	if alt == nil {
		_, err = tx.Exec(ctx, `UPDATE aprovacoes SET hash_alvo = app_hash_documento(tipo, alvo_id), partes = app_partes_documento(tipo, alvo_id), pessoa_id = app_pessoa_documento(tipo, alvo_id) WHERE id = $1`, id)
	} else {
		_, err = tx.Exec(ctx, `UPDATE aprovacoes SET hash_alvo = $2, partes = $3, hash_base = $4, mudancas = $5, pessoa_id = $6, pessoa_antes_id = $7 WHERE id = $1`, id, alt.hash, alt.partes, alt.base, alt.mudancas, alt.pessoa, alt.pessoaAntes)
	}
	if err != nil {
		return err
	}
	if err = iniciar(ctx, tx, id, tipo); err != nil {
		return err
	}
	if teto.chave != "" {
		if err = marcarTeto(ctx, tx, id, teto); err != nil {
			return err
		}
	}
	if *out, err = obter(ctx, tx, id, false); err != nil {
		return err
	}
	return s.registrar(ctx, tx, *out, eventos.AprovacaoSolicitada, "solicitada", map[string]any{"motivo": strings.TrimSpace(motivo)})
}

// Aprovar libera o documento para o valor do pedido.
func (s *Service) Aprovar(ctx context.Context, id uuid.UUID, in DecisaoInput) (Aprovacao, error) {
	return s.decidir(ctx, id, strings.TrimSpace(in.Motivo), true, in.Codigo, nil)
}

// Rejeitar nega o pedido; o motivo é obrigatório.
func (s *Service) Rejeitar(ctx context.Context, id uuid.UUID, in DecisaoInput) (Aprovacao, error) {
	return s.decidir(ctx, id, strings.TrimSpace(in.Motivo), false, in.Codigo, nil)
}

func (s *Service) decidir(ctx context.Context, id uuid.UUID, motivo string, aprova bool, codigo string, link func(pgx.Tx) error) (res Aprovacao, falha error) {
	var deCompra bool
	defer func() {
		esconderValor(ctx, &res)
		if deCompra {
			falha = acesso.SemQuantias(ctx, falha)
		}
	}()
	if err := perms.RequireHumano(ctx, PermAprovar, "Somente um usuário conectado pode aprovar ou rejeitar. Chave de API e MCP não decidem."); err != nil {
		return Aprovacao{}, err
	}
	if !aprova && motivo == "" {
		return Aprovacao{}, apperr.Invalid(map[string]string{"motivo": "Informe o motivo da rejeição."})
	}
	p := authctx.Atual(ctx)
	var out Aprovacao
	var conflito error
	err := s.txComLinks(ctx, func(s *Service, tx pgx.Tx) error {
		a, err := obter(ctx, tx, id, true)
		if err != nil {
			return err
		}
		deCompra = a.deCompra
		if err := perms.RequireLoja(ctx, tx, a.LojaID); err != nil {
			return err
		}
		if a.Estado != "pendente" {
			return apperr.Conflict("Este pedido já foi decidido ou cancelado.")
		}
		if a.pedidoPor(dono(p)) {
			return apperr.Forbidden("Quem pediu a aprovação não pode aprová-la nem rejeitá-la: solicite a decisão a outra pessoa com a permissão.")
		}
		if s.loteAbaixo != nil {
			motivo, err := foraDoLote(ctx, tx, a, *s.loteAbaixo)
			if err != nil {
				return err
			}
			if motivo != "" {
				return apperr.Conflict(motivo)
			}
		}
		if err := conferirMaximo(ctx, tx, a.ID, a.AlvoID, a.LojaID, Tipo(a.Tipo), num.DecOuZero(a.Valor)); err != nil {
			return err
		}
		canal := "app"
		// o pedido cujo documento mudou (ou venceu) não é decidido, em qualquer modo: a aprovação não serviria
		if err = s.atualizar(ctx, tx, nil, &id); err != nil {
			return err
		}
		if a, err = obter(ctx, tx, id, false); err != nil {
			return err
		}
		if a.Estado != "pendente" {
			conflito = apperr.Conflict("O pedido mudou ou venceu: quem pediu precisa solicitar a aprovação novamente.")
			return nil
		}
		if a.v2 {
			if link != nil {
				if !Ativa(ctx, Tipo(a.Tipo)) {
					return apperr.NotFound("Link de aprovação")
				}
				canal = "link"
				if err = link(tx); err != nil {
					return err
				}
			}
			completo, ultimo, err := s.votar(ctx, tx, a, aprova, codigo, canal)
			if err != nil {
				return err
			}
			if aprova && !completo {
				// N de M: falta gente neste nível; o pedido segue pendente e o voto fica registrado
				if out, err = obter(ctx, tx, id, false); err != nil {
					return err
				}
				return s.registrar(ctx, tx, out, eventos.AprovacaoSolicitada, "voto_registrado", nil)
			}
			if aprova && !ultimo {
				if _, err = tx.Exec(ctx, `UPDATE aprovacoes SET nivel=nivel+1 WHERE id=$1`, id); err != nil {
					return err
				}
				out, err = obter(ctx, tx, id, false)
				if err != nil {
					return err
				}
				return s.registrar(ctx, tx, out, eventos.AprovacaoSolicitada, "nivel_aprovado", nil)
			}
		} else if link != nil {
			return apperr.Forbidden("Link indisponível.")
		}
		novo, tipoEv, acao := "rejeitada", eventos.AprovacaoRejeitada, "rejeitada"
		if aprova {
			novo, tipoEv, acao = "aprovada", eventos.AprovacaoAprovada, "aprovada"
		}
		if _, err := tx.Exec(ctx, `UPDATE aprovacoes SET estado = $2, decisor_id = $3, decisor_nome = $4, decisao_motivo = $5, decidida_em = now(),canal_decisao=$6,expira_em=CASE WHEN fluxo IS NOT NULL AND $2='aprovada' THEN now()+make_interval(mins=>coalesce((fluxo->>'validade_min')::int,1440)) END WHERE id = $1`,
			id, novo, num.UUIDOuNil(p.AtorID()), p.Nome, texto.Nulo(motivo), canal); err != nil {
			return err
		}
		// a aprovação de um teto vence no fim do dia ou do mês, mesmo que a validade da alçada seja maior
		if _, err := tx.Exec(ctx, `UPDATE aprovacoes SET expira_em = teto_fim WHERE id = $1 AND expira_em > teto_fim`, id); err != nil {
			return err
		}
		if s.doClique && aprova {
			if _, err := tx.Exec(ctx, `UPDATE aprovacoes SET fluxo = coalesce(fluxo, '{}'::jsonb), hash_alvo = coalesce(hash_alvo, app_hash_documento(tipo, alvo_id)),
				expira_em = now() + make_interval(mins => $2) WHERE id = $1`, id, validadeDoClique); err != nil {
				return err
			}
		}
		if out, err = obter(ctx, tx, id, false); err != nil {
			return err
		}
		return s.registrar(ctx, tx, out, tipoEv, acao, map[string]any{"motivo": motivo})
	})
	if err == nil && conflito != nil {
		return out, conflito
	}
	if err == nil && out.DecididaEm != nil {
		MedirDecisao(out.Tipo, out.Estado, p.Canal, out.DecididaEm.Sub(out.SolicitadaEm))
	}
	return out, err
}

// registrar grava a auditoria do pedido e do documento (aba Eventos) e publica o evento (W-01) na mesma transação.
func (s *Service) registrar(ctx context.Context, tx pgx.Tx, a Aprovacao, tipoEv, acao string, extra map[string]any) error {
	if tipoEv == eventos.AprovacaoSolicitada && (acao == "solicitada" || acao == "nivel_aprovado" || acao == "escalada") {
		if err := s.prepararLinks(ctx, tx, a); err != nil {
			return err
		}
	}
	dados := map[string]any{"tipo": a.Tipo, "alvo_id": a.AlvoID, "alvo_numero": a.AlvoNumero, "valor": a.Valor, "loja_id": a.LojaID}
	if a.Teto != "" {
		dados["teto"] = a.Teto
	}
	for k, v := range extra {
		dados[k] = v
	}
	// o pedido criado para ser decidido na mesma hora (Q14): a trilha é de quem clicou e ninguém é avisado de um pendente
	naHora := s.autor != nil && tipoEv == eventos.AprovacaoSolicitada
	if naHora {
		ctx = authctx.With(ctx, *s.autor)
	}
	if err := audit.Log(ctx, tx, "aprovacao", a.ID, acao, dados); err != nil {
		return err
	}
	entidadeAlvo := "compra"
	if a.Tipo == "exportacao" {
		entidadeAlvo = "exportacao"
	}
	switch Tipo(a.Tipo) {
	case Pagamento:
		entidadeAlvo = "lancamento"
	case Venda:
		entidadeAlvo = "pedido"
	}
	if err := audit.Log(ctx, tx, entidadeAlvo, a.AlvoID, "aprovacao_"+acao, map[string]any{"aprovacao_id": a.ID, "valor": a.Valor, "motivo": extra["motivo"]}); err != nil {
		return err
	}
	if naHora || tipoEv == eventos.AprovacaoSolicitada && (acao == "voto_registrado" || acao == "nivel_aprovado") {
		return nil // o pedido já foi anunciado: voto parcial e troca de nível não repetem «solicitada» para webhooks e avisos
	}
	return anunciar(ctx, tx, a, tipoEv, extra["motivo"])
}

// anunciar publica o evento do pedido (W-01) na mesma transação.
func anunciar(ctx context.Context, tx pgx.Tx, a Aprovacao, tipoEv string, motivo any) error {
	loja := a.LojaID
	return eventos.PublicarNaLoja(ctx, tx, tipoEv, a.ID, &loja, map[string]any{"id": a.ID, "tipo": a.Tipo, "alvo_id": a.AlvoID, "alvo_numero": a.AlvoNumero,
		"loja_id": a.LojaID, "valor": a.Valor, "solicitante": a.Solicitante, "decisor": a.Decisor, "motivo": motivo})
}
