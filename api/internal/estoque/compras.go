package estoque

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/aprovacao"
	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/condicoes"
	"nitrous/api/internal/estoque/movimento"
	"nitrous/api/internal/fechamento"
	"nitrous/api/internal/fiscal/sefaz"
	"nitrous/api/internal/itens"
	"nitrous/api/internal/numeracao"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/anexo"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/busca"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/edicao"
	"nitrous/api/internal/platform/idempotencia"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/situacoes"
	"nitrous/api/internal/platform/texto"
)

// ---------- Compras (produtos e serviços) ----------

type CompraItemInput struct {
	LinhaID  *uuid.UUID `json:"linha_id,omitempty" required:"false" doc:"FATOR-61C: identificador da linha, como veio na leitura da compra. Com ele, cada linha mantém o próprio custo e fator, ainda que outra passe a ter o mesmo produto e a mesma quantidade. Sem ele (linha nova ou integração antiga), vale o casamento por item da NF-e, lote e quantidade" jsonschema:"linha_id lido em ver compra, para a linha que continua; vazio em linha nova"`
	NItemXML *int       `json:"n_item_xml,omitempty" required:"false" minimum:"1" maximum:"990" jsonschema:"número do item na NF-e (nItem), de 1 a 990, quando a linha vem de um XML"`
	// YT-01: item da NF-e ignorado (uso e consumo). A linha é um serviço («Uso e consumo»): vale no total e nas parcelas, não entra no estoque.
	UsoConsumo bool `json:"uso_consumo,omitempty" required:"false" doc:"YT-01: linha de um item da NF-e marcado como uso e consumo (só financeiro, sem estoque nem produto novo). Exige um serviço; o nome original vai em detalhes"`

	// CT-10: bem do ativo imobilizado. Como o uso e consumo, a linha é o serviço genérico («Ativo imobilizado»): sem estoque.
	AtivoImobilizado bool `json:"ativo_imobilizado,omitempty" required:"false" doc:"CT-10: linha de bem do ativo imobilizado (só financeiro, sem estoque; a EFD não toma crédito direto de ICMS nem de PIS/Cofins). Exige o serviço «Ativo imobilizado»; o nome do bem vai em detalhes. Não pode ser combinado com uso_consumo"`

	ItemID      uuid.UUID  `json:"item_id" jsonschema:"id (uuid) do produto comprado"`
	Detalhes    string     `json:"detalhes,omitempty" required:"false" maxLength:"500" jsonschema:"detalhe ou variação da linha, texto livre (até 500 caracteres)"`
	Quantidade  string     `json:"quantidade" jsonschema:"quantidade comprada, texto decimal (vírgula também é aceita; até 4 casas)"`
	CustoUnit   string     `json:"custo_unit" doc:"Valor de custo unitário" sensivel:"custo"`
	Desconto    string     `json:"desconto,omitempty" required:"false" doc:"Desconto da linha em R$" sensivel:"custo"`
	EmbalagemID *uuid.UUID `json:"embalagem_id,omitempty" required:"false" doc:"OE-10: embalagem do produto em que a quantidade e o custo estão (caixa, fardo): o estoque recebe quantidade × fator da embalagem, ao custo unitário já dividido pelo fator. Vale mais que em_embalagem"`
	EmEmbalagem bool       `json:"em_embalagem,omitempty" required:"false" doc:"Quantidade e custo estão na unidade de compra (caixa): o estoque recebe quantidade × fator do produto, ao custo unitário já dividido pelo fator"`
	Fator       string     `json:"fator,omitempty" required:"false" doc:"Fator com que a linha foi montada, só com embalagem_id ou em_embalagem. Vazio: a linha que continua na mesma embalagem numa compra já gravada mantém o fator dela (mesmo que o cadastro tenha sido alterado) e a linha nova usa o atual. Informado, vale o de uma linha gravada da mesma embalagem ou o atual; outro é recusado. Para escolher a embalagem novamente, informe o atual" jsonschema:"unidades por embalagem da linha; vazio mantém o gravado na linha que continua na mesma embalagem (linha nova: o atual); para usar o atual do cadastro, informe o atual"`
	// OE-26: só para produto que controla lote; obrigatórios quando a situação da compra dá a entrada no estoque
	Lote       string `json:"lote,omitempty" required:"false" maxLength:"40" doc:"Código do lote recebido nesta linha"`
	Validade   string `json:"validade,omitempty" required:"false" doc:"Validade do lote, AAAA-MM-DD"`
	Fabricacao string `json:"fabricacao,omitempty" required:"false" doc:"Fabricação do lote, AAAA-MM-DD"`
}

type ParcelaInput struct {
	Vencimento  string `json:"vencimento" doc:"AAAA-MM-DD"`
	Valor       string `json:"valor" jsonschema:"valor da parcela em reais, texto decimal, ex.: 150.00 (vírgula também é aceita; no máximo 2 casas)" sensivel:"custo"`
	Forma       string `json:"forma,omitempty" required:"false" enum:"boleto,pix,transferencia,dinheiro,cartao,cheque,outra," jsonschema:"Forma de pagamento da parcela. Valores: boleto, pix, transferencia, dinheiro, cartao, cheque, outra; vazio: sem forma"`
	DescontoPct string `json:"desconto_pct,omitempty" required:"false" doc:"OE-11: desconto por antecipação desta parcela, em % (vem da condição de pagamento; a baixa do pagamento sugere o desconto). Informado junto com desconto_ate"`
	DescontoAte string `json:"desconto_ate,omitempty" required:"false" doc:"OE-11: último dia para pagar a parcela com desconto (AAAA-MM-DD, até o vencimento)"`
}

type CompraInput struct {
	edicao.Precondicao
	Numero              *int64            `json:"numero,omitempty" required:"false" doc:"Vazio: próximo número da loja"`
	ConfirmarEmEspera   bool              `json:"confirmar_fornecedor_em_espera,omitempty" required:"false" doc:"COM-02: confirma comprar de fornecedor em espera (sem isto a compra é recusada com o aviso). Fornecedor bloqueado é sempre recusado" jsonschema:"COM-02: confirma comprar de fornecedor em espera (sem isto a compra é recusada com o aviso). Fornecedor bloqueado é sempre recusado"`
	FornecedorID        uuid.UUID         `json:"fornecedor_id" jsonschema:"id (uuid) do fornecedor (cadastro de pessoas)"`
	DataEmissao         string            `json:"data_emissao" doc:"AAAA-MM-DD"`
	SituacaoID          *uuid.UUID        `json:"situacao_id,omitempty" required:"false" doc:"Vazio: situação padrão"`
	NFeNumero           string            `json:"nfe_numero,omitempty" required:"false" maxLength:"20" jsonschema:"número da NF-e de entrada"`
	NFeChave            string            `json:"nfe_chave,omitempty" required:"false" maxLength:"44" jsonschema:"chave de acesso da NF-e de entrada, 44 caracteres"`
	CentroCustoID       *uuid.UUID        `json:"centro_custo_id,omitempty" required:"false" jsonschema:"id (uuid) do centro de custo da compra (vazio: nenhum)"`
	TransportadoraID    *uuid.UUID        `json:"transportadora_id,omitempty" required:"false" jsonschema:"id (uuid) da transportadora do frete (vazio: nenhuma)"`
	Frete               string            `json:"frete,omitempty" required:"false" jsonschema:"frete em reais, texto decimal, ex.: 12.50 (vírgula também é aceita; no máximo 2 casas)" sensivel:"custo"`
	FreteSoma           *bool             `json:"frete_soma,omitempty" required:"false" doc:"Somar o frete ao total (padrão: sim)"`
	Impostos            string            `json:"impostos,omitempty" required:"false" jsonschema:"impostos da compra em reais, texto decimal, ex.: 0.00 (vírgula também é aceita; no máximo 2 casas)" sensivel:"custo"`
	ImpostosSoma        bool              `json:"impostos_soma,omitempty" required:"false" jsonschema:"true soma os impostos ao total da compra"`
	Desconto            string            `json:"desconto,omitempty" required:"false" jsonschema:"desconto da compra, texto decimal; em reais ou em %, conforme desconto_tipo (vírgula também é aceita; no máximo 2 casas)" sensivel:"custo"`
	DescontoTipo        string            `json:"desconto_tipo,omitempty" required:"false" enum:"valor,percentual," jsonschema:"Unidade do desconto. Valores: valor (reais), percentual (%); vazio: valor"`
	Itens               []CompraItemInput `json:"itens" minItems:"1" maxItems:"1000" jsonschema:"linhas da compra (de 1 a 1000)"`
	FormaPagamento      string            `json:"forma_pagamento,omitempty" required:"false" enum:"avista,parcelado," jsonschema:"Valores: avista, parcelado; vazio: avista"`
	Parcelas            []ParcelaInput    `json:"parcelas,omitempty" maxItems:"120" required:"false" doc:"Vazio no à vista = uma parcela no dia da emissão. Com condicao_pagamento_id e sem parcelas, o sistema gera as parcelas pela condição"`
	CondicaoPagamentoID *uuid.UUID        `json:"condicao_pagamento_id,omitempty" required:"false" doc:"OE-11: condição de pagamento cadastrada (30/60/90, entrada + parcelas…). Sem parcelas informadas, gera as parcelas pela condição, com o total e a data de emissão (a diferença de centavos é lançada na última). Com parcelas informadas, elas valem como vierem. Vazio: sem condição, como sempre"`
	Observacoes         string            `json:"observacoes,omitempty" required:"false" maxLength:"4000" doc:"Impressa na compra"`
	ObservacoesInternas string            `json:"observacoes_internas,omitempty" required:"false" maxLength:"4000" jsonschema:"observações internas, que não saem impressas (até 4000 caracteres)"`
	CamposExtras        map[string]any    `json:"campos_extras,omitempty" required:"false" jsonschema:"valores dos campos extras configurados para compras, por nome do campo" doc:"Campos extras (id do campo → valor). Em campo numérico, número JSON vale o que é; texto é lido em pt-BR: «1.000» é mil e «1,5» um e meio"`
	CotacaoID           *uuid.UUID        `json:"cotacao_id,omitempty" required:"false" jsonschema:"id (uuid) da cotação de origem, quando a compra nasce de uma cotação"`
	CodigoGerente       string            `json:"codigo_gerente,omitempty" required:"false" writeOnly:"true" doc:"PERM-12: libera o que excede o seu teto mensal de compras ou, na compra paga no ato, do teto de pagamentos do dia (módulo de permissões ativo)"`

	ComprovanteXML string `json:"comprovante_xml,omitempty" doc:"Resultado autenticado devolvido pela leitura do XML"`

	PedidoOrigemID *uuid.UUID `json:"pedido_origem_id,omitempty" required:"false" doc:"COM-03: pedido de compra a que esta compra (vinda de um XML) foi conferida; o servidor regrava a conferência a partir do XML autenticado. Válido apenas na criação"`

	parcelasDaNota bool // custo-58: os valores das parcelas vieram do XML, não da pessoa
}

type CompraItem struct {
	LinhaID    uuid.UUID `json:"linha_id" doc:"FATOR-61C: identificador da linha. Devolva-o ao salvar a compra: a linha mantém o próprio custo e fator"`
	NItemXML   *int      `json:"n_item_xml,omitempty"`
	UsoConsumo bool      `json:"uso_consumo" doc:"YT-01: item da NF-e ignorado como uso e consumo (só financeiro, sem estoque)"`
	// só vem quando marcada: a compra sem a marca responde como antes
	AtivoImobilizado bool `json:"ativo_imobilizado,omitempty" required:"false" doc:"CT-10: linha de bem do ativo imobilizado (só financeiro, sem estoque)"`

	medioAplicado  bool       // interno (OE-02): a entrada desta linha atualizou o custo médio
	ItemID         uuid.UUID  `json:"item_id"`
	Tipo           string     `json:"tipo" enum:"produto,servico"`
	Codigo         string     `json:"codigo"`
	Nome           string     `json:"nome"`
	Detalhes       string     `json:"detalhes"`
	Quantidade     string     `json:"quantidade"`
	Unidade        string     `json:"unidade"`
	CustoUnit      string     `json:"custo_unit" sensivel:"custo"`
	Desconto       string     `json:"desconto" sensivel:"custo"`
	Subtotal       string     `json:"subtotal" sensivel:"custo"`
	Rateio         string     `json:"rateio" doc:"Parte do frete e dos impostos do cabeçalho rateada a esta linha (OE-02); 0,00 quando o rateio está desativado" sensivel:"custo"`
	Fator          string     `json:"fator" doc:"Unidades de estoque por unidade comprada (1 = a compra foi na unidade de estoque)"`
	Recebida       string     `json:"recebida" doc:"Quantidade já recebida, na unidade da compra (OE-13): a quantidade total quando a situação registrou a entrada de uma só vez; apenas o recebido nos demais casos. Serviço: 0"`
	Pendente       string     `json:"pendente" doc:"Quantidade pendente de recebimento (quantidade menos recebida); 0 em serviço"`
	ControlaLote   bool       `json:"controla_lote" doc:"OE-26: o produto controla lote e validade"`
	Lote           string     `json:"lote" doc:"OE-26: lote recebido nesta linha"`
	LoteValidade   string     `json:"lote_validade"`
	LoteFabricacao string     `json:"lote_fabricacao"`
	EmbalagemID    *uuid.UUID `json:"embalagem_id" doc:"OE-10: embalagem em que a linha foi digitada; vazio: unidade base (ou a embalagem do cadastro, quando o fator é maior que 1)"`
	EmbalagemSigla string     `json:"embalagem_sigla"`
	FotoID         *uuid.UUID `json:"foto_id,omitempty" doc:"Foto principal do produto (GET /campo/foto/{id})"`
}

type Parcela struct {
	Numero      int     `json:"numero"`
	Vencimento  string  `json:"vencimento"`
	Valor       string  `json:"valor" sensivel:"custo"`
	Forma       string  `json:"forma"`
	DescontoPct *string `json:"desconto_pct,omitempty" doc:"OE-11: desconto por antecipação desta parcela, em %"`
	DescontoAte *string `json:"desconto_ate,omitempty" doc:"OE-11: último dia para pagar com desconto"`
}

type SituacaoResumo struct {
	ID            uuid.UUID `json:"id"`
	Nome          string    `json:"nome"`
	Cor           string    `json:"cor"`
	Lancamento    string    `json:"lancamento"`
	PermiteEdicao bool      `json:"permite_edicao"`
}

type Compra struct {
	ID                  uuid.UUID          `json:"id"`
	Tipo                string             `json:"tipo" enum:"produto,servico"`
	Numero              int64              `json:"numero"`
	LojaID              uuid.UUID          `json:"loja_id"`
	LojaNome            string             `json:"loja_nome"`
	FornecedorID        uuid.UUID          `json:"fornecedor_id"`
	FornecedorNome      string             `json:"fornecedor_nome"`
	FornecedorFantasia  string             `json:"fornecedor_fantasia"`
	DataEmissao         string             `json:"data_emissao"`
	Situacao            SituacaoResumo     `json:"situacao"`
	NFeNumero           string             `json:"nfe_numero"`
	NFeChave            string             `json:"nfe_chave"`
	CentroCustoID       *uuid.UUID         `json:"centro_custo_id"`
	CentroCustoNome     string             `json:"centro_custo_nome"`
	TransportadoraID    *uuid.UUID         `json:"transportadora_id"`
	TransportadoraNome  string             `json:"transportadora_nome"`
	Frete               string             `json:"frete" sensivel:"custo"`
	FreteSoma           bool               `json:"frete_soma"`
	Impostos            string             `json:"impostos" sensivel:"custo"`
	ImpostosSoma        bool               `json:"impostos_soma"`
	Desconto            string             `json:"desconto" sensivel:"custo"`
	DescontoTipo        string             `json:"desconto_tipo"`
	TotalItens          string             `json:"total_itens" sensivel:"custo"`
	Total               string             `json:"total" sensivel:"custo"`
	FormaPagamento      string             `json:"forma_pagamento"`
	CondicaoPagamentoID *uuid.UUID         `json:"condicao_pagamento_id" doc:"OE-11: condição de pagamento que gerou as parcelas (vazio: nenhuma)"`
	Parcelas            []Parcela          `json:"parcelas"`
	Itens               []CompraItem       `json:"itens"`
	Observacoes         string             `json:"observacoes"`
	ObservacoesInternas string             `json:"observacoes_internas"`
	CamposExtras        map[string]any     `json:"campos_extras"`
	CotacaoID           *uuid.UUID         `json:"cotacao_id"`
	EstoqueLancado      bool               `json:"estoque_lancado"`
	TemDevolucao        bool               `json:"tem_devolucao" doc:"A compra já teve itens devolvidos ao fornecedor (OE-20): não pode mais ser editada nem excluída"`
	QuantidadesOcultas  bool               `json:"quantidades_ocultas" doc:"YT-10: loja com conferência cega e compra aguardando mercadoria: quantidade, recebida, pendente, custo, desconto, subtotal e rateio das linhas, mais frete, impostos, desconto, totais e valor das parcelas, vêm vazios, exceto para quem tem estoque.auxiliares.editar (gerência)"`
	AntecipacaoParcial  *AntecipacaoCompra `json:"antecipacao_parcial,omitempty" required:"false" doc:"X-58: ICMS de antecipação parcial devido por esta compra (loja na Bahia, fornecedor de outro estado, mercadoria para revenda)"`
	TemRecebimento      bool               `json:"tem_recebimento" doc:"A compra tem recebimento parcial ativo (OE-13): não pode ser editada nem excluída até estornar os recebimentos"`
	Recebimento         string             `json:"recebimento" enum:"nao_se_aplica,pendente,em_parte,recebida" doc:"Situação do recebimento (OE-13): pendente (nada recebido), em_parte, recebida (integral) ou nao_se_aplica (serviço)"`
	CriadoEm            time.Time          `json:"criado_em"`
	AtualizadoEm        time.Time          `json:"atualizado_em"`
	CamposOcultos       []string           `json:"campos_ocultos,omitempty" required:"false" doc:"PERM-17: classes de campo que não vieram para você"`

	VerificacaoXML *sefaz.VerificacaoXML `json:"verificacao_xml,omitempty" doc:"Resultado da verificação da assinatura do XML recebido"`

	PedidoOrigemID     *uuid.UUID       `json:"pedido_origem_id,omitempty" required:"false" doc:"COM-03: pedido de compra a que a nota foi conferida na importação do XML"`
	PedidoOrigemNumero *int64           `json:"pedido_origem_numero,omitempty" required:"false"`
	Conferencia        *ConferenciaNota `json:"conferencia,omitempty" required:"false" doc:"COM-03: conferência em três vias registrada na importação do XML (divergências são só registro)"`
}

type CompraResumo struct {
	ID                 uuid.UUID      `json:"id"`
	Tipo               string         `json:"tipo"`
	Numero             int64          `json:"numero"`
	FornecedorID       uuid.UUID      `json:"fornecedor_id"`
	FornecedorNome     string         `json:"fornecedor_nome"`
	FornecedorFantasia string         `json:"fornecedor_fantasia"`
	DataEmissao        string         `json:"data_emissao"`
	Situacao           SituacaoResumo `json:"situacao"`
	Total              string         `json:"total" sensivel:"custo"`
	NFeNumero          string         `json:"nfe_numero"`
	LojaNome           string         `json:"loja_nome"`
	CriadoEm           time.Time      `json:"criado_em"`
	PrevistaEm         string         `json:"prevista_em" doc:"COM-04: previsão de entrega; vazio quando não há"`
	ConfirmadoEm       string         `json:"confirmado_em" doc:"COM-04: dia em que o fornecedor confirmou a data; vazio quando não confirmou"`
	Atrasada           bool           `json:"atrasada" doc:"COM-04: previsão vencida e mercadoria pendente de recebimento"`
	DiasAtraso         int            `json:"dias_atraso"`
	ValoresOcultos     bool           `json:"valores_ocultos" doc:"YT-10: loja com conferência cega e compra aguardando mercadoria: o total vem vazio, exceto para quem tem estoque.auxiliares.editar"`
}

type FiltroCompras struct {
	Periodo
	Q                string `query:"q" doc:"Fornecedor, número ou NF-e"`
	LojaID           string `query:"loja_id" doc:"Padrão: loja atual"`
	FornecedorID     string `query:"fornecedor_id"`
	TransportadoraID string `query:"transportadora_id" doc:"Compras que esta transportadora transporta"`
	SituacaoID       string `query:"situacao_id"`
	ItemID           string `query:"item_id" doc:"Compras que têm este produto ou serviço"`
	NFe              string `query:"nfe"`
	CentroCustoID    string `query:"centro_custo_id"`
	Atrasadas        bool   `query:"atrasadas" doc:"COM-04: só as compras com previsão de entrega vencida e mercadoria pendente de recebimento"`
	Page             int    `query:"page" default:"1" minimum:"1"`
	PerPage          int    `query:"per_page" minimum:"1" maximum:"500"`
}

type linhaCompra struct {
	itemID           uuid.UUID
	tipo, detalhes   string
	qtd, custo, desc decimal.Decimal
	subtotal         decimal.Decimal
	unidade          string
	rateio, fator    decimal.Decimal
	lote             *movimento.NovoLote
	embalagemID      *uuid.UUID // OE-10
	embalagemSigla   string
	usoConsumo       bool // YT-01
	ativoImobilizado bool // CT-10
}

// movCompra é o que a compra lança no estoque (só produtos).
type movCompra struct {
	itemID     uuid.UUID
	qtd, custo decimal.Decimal
	medio      bool // a entrada atualizou o custo médio (só o estorno dessas entradas o desfaz)
	lote       *movimento.NovoLote
}

func movsIguais(a, b []movCompra) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].itemID != b[i].itemID || !a[i].qtd.Equal(b[i].qtd) || !a[i].custo.Equal(b[i].custo) || !mesmoLote(a[i].lote, b[i].lote) {
			return false
		}
	}
	return true
}

func mesmoLote(a, b *movimento.NovoLote) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Codigo == b.Codigo && dstr(a.Validade) == dstr(b.Validade) && dstr(a.Fabricacao) == dstr(b.Fabricacao)
}

func (s *Service) CriarCompra(ctx context.Context, tipo string, in CompraInput) (Compra, error) {
	return s.salvarCompra(ctx, tipo, uuid.Nil, in)
}

func (s *Service) AtualizarCompra(ctx context.Context, tipo string, id uuid.UUID, in CompraInput) (Compra, error) {
	return s.salvarCompra(ctx, tipo, id, in)
}

func (s *Service) salvarCompra(ctx context.Context, tipo string, id uuid.UUID, in CompraInput) (_ Compra, falha error) {
	defer func() { falha = acesso.SemQuantias(ctx, falha) }()
	acao := "estoque.compras.criar"
	if id != uuid.Nil {
		acao = "estoque.compras.editar"
	}
	if err := perms.Require(ctx, acao); err != nil {
		return Compra{}, err
	}
	if f := (apperr.Fields{}); !texto.CabeLista(f, "parcelas", len(in.Parcelas), texto.MaxParcelas, "A lista de parcelas") {
		return Compra{}, f.Err()
	}
	ctx, err := s.comGerente(ctx, in.CodigoGerente)
	if err != nil {
		return Compra{}, err
	}
	if id == uuid.Nil && acesso.CustoOculto(ctx) && vemDaNota(in) {
		if in, err = s.completarDaNota(ctx, in); err != nil {
			return Compra{}, err
		}
	}
	out, _, err := idempotencia.Criar(ctx, s.db, func(tx pgx.Tx) (Compra, error) {
		return s.gravarCompra(ctx, tx, tipo, id, in)
	})
	return out, aprovacao.GuardarAlteracao(ctx, s.db, err)
}

var errTrocaDeEmbalagem = apperr.InvalidMsg("Para alterar a embalagem de uma linha, solicite a quem tem acesso ao custo.")

// preservarCustoCompra mantém o custo unitário de quem não o vê (PERM-17). As linhas da entrada não têm id: casam pelo produto e pela
// embalagem e, antes disso, pelo item da NF-e, pelo lote e pela quantidade. Se sobram candidatos com custos diferentes (duas linhas do
// mesmo produto e uma foi tirada, por exemplo), a gravação é recusada: adivinhar daria a uma linha o custo da outra. Linha nova fica
// como veio (em branco, leva o custo do cadastro); trocar a embalagem de uma linha gravada é recusado, porque o custo dela se perderia.
func preservarCustoCompra(ctx context.Context, in *CompraInput, gravada Compra) error {
	if !acesso.CustoOculto(ctx) {
		return nil
	}
	in.Itens = slices.Clone(in.Itens)
	par, _, err := casarLinhasCompra(in.Itens, gravada.Itens, false, nil)
	if err != nil {
		return err
	}
	usadas := map[int]bool{}
	for _, j := range par {
		usadas[j] = true
	}
	for i, j := range par {
		if j < 0 {
			for k, g := range gravada.Itens {
				if !usadas[k] && g.ItemID == in.Itens[i].ItemID && strings.TrimSpace(in.Itens[i].CustoUnit) == "" {
					return errTrocaDeEmbalagem
				}
			}
			continue
		}
		// na embalagem do cadastro (sem id) o custo gravado é o da caixa ou o da unidade: trocar de uma para a outra o devolveria
		// à linha errada, multiplicando ou dividindo o total pelo fator
		if g := gravada.Itens[j]; g.EmbalagemID == nil && num.DecOuZero(g.Fator).GreaterThan(decimal.NewFromInt(1)) != in.Itens[i].EmEmbalagem {
			return errTrocaDeEmbalagem
		}
		// escolher de novo a embalagem com o fator de hoje muda o custo por unidade: também é troca
		if it := in.Itens[i]; it.Fator != "" && emEmbalagem(it) && !num.TextoOuZero(it.Fator).Equal(num.DecOuZero(gravada.Itens[j].Fator)) {
			return errTrocaDeEmbalagem
		}
		if err := acesso.Preservar(ctx, &in.Itens[i], gravada.Itens[j]); err != nil {
			return err
		}
	}
	return nil
}

// casarLinhasCompra diz qual linha gravada é cada linha da entrada (-1 = linha nova). porFator: o que se procura é o fator de cada
// linha, não o custo, e a linha da caixa do cadastro (sem id) só casa com outra da caixa; fora marca as gravadas que as linhas com
// «fator» já reivindicaram (linhasDoFator).
func casarLinhasCompra(in []CompraItemInput, gravada []CompraItem, porFator bool, fora []bool) ([]int, []bool, error) {
	produto := func(id uuid.UUID, emb *uuid.UUID, caixa bool) string {
		if porFator {
			return chaveDaCaixa(id, emb, caixa)
		}
		if emb != nil {
			return id.String() + "/" + emb.String()
		}
		return id.String()
	}
	// o que não se adivinha entre candidatas diferentes
	valor, ambiguo := func(g CompraItem) string { return g.CustoUnit }, "Há linhas do mesmo produto com custos diferentes e não é possível identificar cada uma. "+
		"Solicite a quem tem acesso ao custo para fazer esta alteração."
	if porFator {
		valor, ambiguo = func(g CompraItem) string { return g.Fator + "|" + g.Unidade }, itens.MsgCaixaAmbigua
	}
	qtd := func(v string) string {
		if d, ok := num.Texto(v); ok {
			return d.String()
		}
		return v
	}
	nitem := func(n *int) string {
		if n == nil {
			return ""
		}
		return strconv.Itoa(*n)
	}
	// quem não vê o custo e informa o fator casa primeiro com a gravada do mesmo fator: o custo de uma caixa não vai para a outra
	doFator := func(l CompraItemInput, resto string) string {
		if f, ok := num.Texto(l.Fator); ok && !porFator && emEmbalagem(l) {
			return "f" + f.String() + "|" + resto
		}
		return ""
	}
	gravadaNoFator := func(g CompraItem, resto string) string { return "f" + num.DecOuZero(g.Fator).String() + "|" + resto }
	qtdECusto := func(quantidade, custo string) string {
		if !porFator {
			return ""
		}
		return qtd(quantidade) + "|" + qtd(custo)
	}
	// do mais preciso ao mais geral; chave vazia = a linha não entra na passada
	passadas := []struct {
		entrada func(CompraItemInput) string
		salva   func(CompraItem) string
	}{
		{func(l CompraItemInput) string { return idDaLinha(l) }, func(g CompraItem) string { return g.LinhaID.String() }},
		{func(l CompraItemInput) string { return nitem(l.NItemXML) }, func(l CompraItem) string { return nitem(l.NItemXML) }},
		{func(l CompraItemInput) string {
			if l.Lote == "" {
				return ""
			}
			return l.Lote + "|" + qtd(l.Quantidade)
		}, func(l CompraItem) string {
			if l.Lote == "" {
				return ""
			}
			return l.Lote + "|" + qtd(l.Quantidade)
		}},
		{func(l CompraItemInput) string { return l.Lote }, func(l CompraItem) string { return l.Lote }},
		{func(l CompraItemInput) string { return doFator(l, qtd(l.Quantidade)) }, func(l CompraItem) string { return gravadaNoFator(l, qtd(l.Quantidade)) }},
		{func(l CompraItemInput) string { return doFator(l, "*") }, func(l CompraItem) string { return gravadaNoFator(l, "*") }},
		// porFator: quantidade e custo iguais ainda é certeza; daqui para baixo é palpite
		{func(l CompraItemInput) string { return qtdECusto(l.Quantidade, l.CustoUnit) }, func(l CompraItem) string { return qtdECusto(l.Quantidade, l.CustoUnit) }},
		{func(l CompraItemInput) string { return qtd(l.Quantidade) }, func(l CompraItem) string { return qtd(l.Quantidade) }},
		{func(CompraItemInput) string { return "*" }, func(CompraItem) string { return "*" }},
	}
	entrada, salva := make([][]string, len(passadas)), make([][]string, len(passadas))
	for p, passada := range passadas {
		entrada[p], salva[p] = make([]string, len(in)), make([]string, len(gravada))
		for i, l := range in {
			if porFator && l.Fator != "" {
				continue // quem informa o fator não disputa: a gravada dele sai da reivindicação
			}
			if k := passada.entrada(l); k != "" {
				entrada[p][i] = produto(l.ItemID, l.EmbalagemID, l.EmEmbalagem) + "|" + k
			}
		}
		for j, g := range gravada {
			if k := passada.salva(g); k != "" && !(fora != nil && fora[j]) {
				salva[p][j] = produto(g.ItemID, g.EmbalagemID, daCaixa(g)) + "|" + k
			}
		}
	}
	valores := make([]string, len(gravada))
	for j, g := range gravada {
		valores[j] = valor(g)
	}
	firmes := len(entrada)
	if porFator {
		firmes -= 2
	} else {
		// antes de casar por quantidade: a linha que não saiu do lugar é ela mesma, ainda que outra passe a ter a mesma quantidade
		grupos, quantas := make([]string, len(in)), make([]string, len(in))
		for i, l := range in {
			fator := "1"
			if emEmbalagem(l) {
				f, ok := num.Texto(l.Fator)
				if !ok {
					continue // sem o fator, a posição não diz em que caixa a linha está
				}
				fator = f.String()
			}
			grupos[i], quantas[i] = produto(l.ItemID, l.EmbalagemID, false)+"|f"+fator, qtd(l.Quantidade)
		}
		gravadosG, gravadasQ := make([]string, len(gravada)), make([]string, len(gravada))
		for j, g := range gravada {
			gravadosG[j], gravadasQ[j] = produto(g.ItemID, g.EmbalagemID, false)+"|f"+num.DecOuZero(g.Fator).String(), qtd(g.Quantidade)
		}
		// depois do identificador da linha, do item da nota e do lote (as quatro primeiras)
		lugar := noLugar(gravadosG, gravadasQ)
		// apagar uma linha e acrescentar outra no fim sobe as de baixo: a posição não vale quando uma gravada mais abaixo, igual em
		// produto, fator e quantidade mas de custo diferente, saiu do lugar (pode ser ela que subiu)
		for i := range lugar {
			for j := i + 1; j < len(gravada); j++ {
				igual := gravadosG[j] == gravadosG[i] && gravadasQ[j] == gravadasQ[i] && gravada[j].CustoUnit != gravada[i].CustoUnit
				if igual && !(j < len(in) && grupos[j] == gravadosG[j] && quantas[j] == gravadasQ[j]) {
					lugar[i] = ""
				}
			}
		}
		entrada, salva = slices.Insert(entrada, 4, noLugar(grupos, quantas)), slices.Insert(salva, 4, lugar)
		firmes++
	}
	par, palpite, ok := itens.CasarLinhas(entrada, salva, valores, firmes)
	if !ok {
		return nil, nil, apperr.InvalidMsg(ambiguo)
	}
	return par, palpite, nil
}

// noLugar é a chave da linha que continua na mesma posição, com o mesmo produto, fator e quantidade. A contagem de linhas daquele
// produto e fator entra na chave: se entrou ou saiu alguma, a posição não diz nada.
func noLugar(grupos, quantidades []string) []string {
	quantas := map[string]int{}
	for _, g := range grupos {
		quantas[g]++
	}
	out := make([]string, len(grupos))
	for i, g := range grupos {
		if g != "" {
			out[i] = fmt.Sprintf("%d|%d|%s|%s", i, quantas[g], g, quantidades[i])
		}
	}
	return out
}

// daCaixa: linha gravada na caixa do cadastro (ou numa embalagem depois excluída), sem id de embalagem.
func daCaixa(g CompraItem) bool {
	return g.EmbalagemID == nil && num.DecOuZero(g.Fator).GreaterThan(decimal.NewFromInt(1))
}

// idDaLinha é o linha_id informado, em texto (vazio: linha nova ou quem não o envia).
func idDaLinha(it CompraItemInput) string {
	if it.LinhaID == nil {
		return ""
	}
	return it.LinhaID.String()
}

func emEmbalagem(it CompraItemInput) bool { return it.EmbalagemID != nil || it.EmEmbalagem }

// chaveDaCaixa agrupa as linhas pelo que diz o fator: o produto e a embalagem, ou a caixa do cadastro (sem id).
func chaveDaCaixa(id uuid.UUID, emb *uuid.UUID, caixa bool) string {
	if emb != nil {
		return id.String() + "/" + emb.String()
	}
	if caixa {
		return id.String() + "/caixa"
	}
	return id.String()
}

// linhasDoFator (fator-61): a linha em embalagem de uma compra já gravada fica com o fator com que foi salva, mesmo que o cadastro
// tenha mudado. Devolve, para cada linha da entrada, a gravada de onde vem o fator (nil = o de hoje).
func linhasDoFator(in []CompraItemInput, gravada []CompraItem) ([]*CompraItem, []bool, error) {
	out, incertas := make([]*CompraItem, len(in)), make([]bool, len(in))
	// as linhas que informam o fator: cada uma fica com uma gravada diferente da mesma embalagem e fator
	informada := [][]string{make([]string, len(in)), make([]string, len(in)), make([]string, len(in)), make([]string, len(in))}
	noFator := [][]string{make([]string, len(gravada)), make([]string, len(gravada)), make([]string, len(gravada)), make([]string, len(gravada))}
	qtd := func(v string) string {
		if d, ok := num.Texto(v); ok {
			return d.String()
		}
		return v
	}
	falta := false
	for i, it := range in {
		if !emEmbalagem(it) {
			continue
		}
		f, ok := num.Texto(it.Fator)
		if !ok {
			falta = falta || it.Fator == ""
			continue
		}
		k := chaveDaCaixa(it.ItemID, it.EmbalagemID, true) + "|" + f.String()
		if id := idDaLinha(it); id != "" {
			informada[0][i] = k + "|" + id
		}
		informada[1][i], informada[2][i], informada[3][i] = k+"|"+qtd(it.Quantidade)+"|"+qtd(it.CustoUnit), k+"|"+qtd(it.Quantidade), k
	}
	for j, g := range gravada {
		if g.EmbalagemID == nil && !daCaixa(g) {
			continue
		}
		k := chaveDaCaixa(g.ItemID, g.EmbalagemID, true) + "|" + num.DecOuZero(g.Fator).String()
		noFator[0][j] = k + "|" + g.LinhaID.String()
		noFator[1][j], noFator[2][j], noFator[3][j] = k+"|"+qtd(g.Quantidade)+"|"+qtd(g.CustoUnit), k+"|"+qtd(g.Quantidade), k
	}
	pares, usada := itens.Reivindicar(informada, noFator)
	for i, j := range pares {
		if j >= 0 {
			out[i] = &gravada[j]
		}
	}
	if !falta {
		return out, incertas, nil
	}
	par, palpite, err := casarLinhasCompra(in, gravada, true, usada)
	if err != nil {
		return nil, nil, err
	}
	for i, it := range in {
		if emEmbalagem(it) && it.Fator == "" && par[i] >= 0 {
			out[i], incertas[i] = &gravada[par[i]], palpite[i]
		}
	}
	return out, incertas, nil
}

// gravarCompra valida, grava e lança o estoque conforme a situação. Usada também pela cotação ("Gerar compra").
func (s *Service) gravarCompra(ctx context.Context, tx pgx.Tx, tipo string, id uuid.UUID, in CompraInput) (Compra, error) {
	loja := authctx.Atual(ctx).LojaID
	var antes *Compra
	if id != uuid.Nil {
		a, err := obterCompra(ctx, tx, id, true)
		if err != nil {
			return Compra{}, err
		}
		if err := aprovacao.ConferirRetrato(ctx, tx, id); err != nil { // Q14
			return Compra{}, err
		}
		if err := acesso.ExigirRegistro(ctx, tx, acesso.DomCompras, acesso.OpEditar, id, ""); err != nil {
			return Compra{}, err
		}
		// YT-10: a leitura esconde quantidades e valores desta compra; gravar às cegas apagaria o que não se vê
		if oculta, err := compraCegaOculta(ctx, tx, a); err != nil {
			return Compra{}, err
		} else if oculta {
			return Compra{}, apperr.InvalidMsg("Esta compra está em conferência cega e ainda aguarda mercadoria: só a gerência pode editá-la.")
		}
		if acesso.CustoOculto(ctx) {
			if err := recusarDescarte(in, a); err != nil {
				return Compra{}, err
			}
		}
		if err := preservarCustoCompra(ctx, &in, a); err != nil {
			return Compra{}, err
		}
		if acesso.CustoOculto(ctx) {
			manterCabecalho(&in, a)
		}
		if a.Tipo != tipo {
			return Compra{}, apperr.NotFound("Compra")
		}
		if err := edicao.Conferir(in.Versao, a.AtualizadoEm); err != nil {
			return Compra{}, err
		}
		if !a.Situacao.PermiteEdicao {
			return Compra{}, apperr.Conflict(fmt.Sprintf("A compra está na situação %s, que não permite edição. Altere a situação antes.", a.Situacao.Nome))
		}
		if err := semDevolucaoCompra(ctx, tx, a.ID, a.Numero, "editar"); err != nil {
			return Compra{}, err
		}
		if err := semRecebimentoCompra(a, "editar"); err != nil {
			return Compra{}, err
		}
		if err := fechamento.ConferirDia(ctx, tx, fechamento.Compras, a.DataEmissao); err != nil {
			return Compra{}, err
		}
		antes, loja = &a, a.LojaID
	}
	// edicao-58: a compra já lançada que mudar de fornecedor ou itens pede aprovação de novo
	var lancadaAntes *aprovacao.Conteudo
	if antes != nil && (antes.EstoqueLancado || lancaFinanceiro(antes.Situacao.Lancamento)) {
		var err error
		if lancadaAntes, err = aprovacao.LerConteudo(ctx, tx, aprovacao.Compra, id); err != nil {
			return Compra{}, err
		}
	}
	f := apperr.Fields{}
	emissao := data(f, "data_emissao", in.DataEmissao, true)
	if emissao != nil && (antes == nil || antes.DataEmissao != in.DataEmissao) {
		if err := fechamento.Conferir(ctx, tx, fechamento.Compras, *emissao); err != nil {
			return Compra{}, err
		}
	}
	frete := dec(f, "frete", in.Frete)
	impostos := dec(f, "impostos", in.Impostos)
	desconto := dec(f, "desconto", in.Desconto)
	if in.DescontoTipo == "" {
		in.DescontoTipo = "valor"
	}
	if in.FormaPagamento == "" {
		in.FormaPagamento = "avista"
	}
	freteSoma := in.FreteSoma == nil || *in.FreteSoma
	if frete.IsNegative() || impostos.IsNegative() || desconto.IsNegative() {
		f.Add("desconto", "Valores não podem ser negativos.")
	}
	if in.DescontoTipo == "percentual" && desconto.GreaterThan(decimal.NewFromInt(100)) {
		f.Add("desconto", "O desconto não pode passar de 100%.")
	}
	if err := confere(ctx, tx, f, "fornecedor_id", "fornecedores", in.FornecedorID); err != nil {
		return Compra{}, err
	}
	if f["fornecedor_id"] == "" {
		nomeForn, achou, err := db.NomeDeComExcluidos(ctx, tx, "pessoas", in.FornecedorID)
		if err == nil && !achou {
			err = pgx.ErrNoRows
		}
		if err != nil {
			return Compra{}, err
		}
		// COM-02: bloqueado recusa sempre; em espera pede a confirmação em compra nova ou troca de fornecedor.
		// Editar compra já gravada sem trocar o fornecedor dispensa a confirmação (o aviso já foi dado quando ela nasceu).
		mesmoForn := antes != nil && antes.FornecedorID == in.FornecedorID
		if err := cadastros.ConferirCompra(ctx, tx, "fornecedor_id", in.FornecedorID, nomeForn, in.ConfirmarEmEspera || mesmoForn); err != nil {
			return Compra{}, err
		}
	}
	if in.TransportadoraID != nil {
		if err := confere(ctx, tx, f, "transportadora_id", "transportadoras", *in.TransportadoraID); err != nil {
			return Compra{}, err
		}
	}
	if in.CentroCustoID != nil {
		if err := confere(ctx, tx, f, "centro_custo_id", "centros_custo", *in.CentroCustoID); err != nil {
			return Compra{}, err
		}
	}
	var situacaoID uuid.UUID
	if in.SituacaoID != nil {
		situacaoID = *in.SituacaoID
		if err := confere(ctx, tx, f, "situacao_id", "situacoes", situacaoID); err != nil {
			return Compra{}, err
		}
	} else if err := tx.QueryRow(ctx, `SELECT id FROM situacoes_compra ORDER BY padrao DESC, ordem LIMIT 1`).Scan(&situacaoID); err != nil {
		return Compra{}, apperr.InvalidMsg("Cadastre uma situação de compra antes.")
	}
	ids := make([]uuid.UUID, 0, len(in.Itens))
	for _, it := range in.Itens {
		ids = append(ids, it.ItemID)
	}
	if err := confere(ctx, tx, f, "itens", "itens", ids...); err != nil {
		return Compra{}, err
	}
	if err := f.Err(); err != nil {
		return Compra{}, err
	}
	info, err := carregarItens(ctx, tx, ids)
	if err != nil {
		return Compra{}, err
	}
	precisao, err := num.LerPrecisao(ctx, tx)
	if err != nil {
		return Compra{}, err
	}
	linhas := make([]linhaCompra, len(in.Itens))
	totalItens := decimal.Zero
	lotesInfo, err := movimento.InfoLotes(ctx, tx, ids...)
	if err != nil {
		return Compra{}, err
	}
	var lancamentoSit string
	if err := tx.QueryRow(ctx, `SELECT lancamento FROM situacoes_compra WHERE id = $1`, situacaoID).Scan(&lancamentoSit); err != nil {
		return Compra{}, err
	}
	var cadastro map[uuid.UUID]decimal.Decimal // custo-58: só para linha em branco de quem não vê o custo
	if acesso.CustoOculto(ctx) {
		if cadastro, err = custosDoCadastro(ctx, tx, ids); err != nil {
			return Compra{}, err
		}
	}
	gravadas, incertas := make([]*CompraItem, len(in.Itens)), make([]bool, len(in.Itens))
	if antes != nil {
		if gravadas, incertas, err = linhasDoFator(in.Itens, antes.Itens); err != nil {
			return Compra{}, err
		}
	}
	for i, it := range in.Itens {
		campo := fmt.Sprintf("itens.%d.", i)
		l := linhaCompra{itemID: it.ItemID, tipo: info[it.ItemID].tipo, detalhes: strings.TrimSpace(it.Detalhes), unidade: info[it.ItemID].unidade,
			qtd: precisao.QuantidadePositiva(f, campo+"quantidade", it.Quantidade), custo: precisao.Unitario(f, campo+"custo_unit", it.CustoUnit), desc: dec(f, campo+"desconto", it.Desconto)}
		if l.custo.IsNegative() || l.desc.IsNegative() {
			f.Add(campo+"custo_unit", "Valores não podem ser negativos.")
		}
		l.fator = decimal.NewFromInt(1)
		// a embalagem escolhida: o fator e a unidade são os da linha gravada; sem ela, os de hoje
		daEmbalagem := func(campoEmb string) {
			if g := gravadas[i]; g != nil {
				if incertas[i] && !num.DecOuZero(g.Fator).Equal(l.fator) {
					f.Add(campo+"fator", itens.MsgCaixaAmbigua)
				}
				l.fator, l.unidade, l.embalagemSigla = num.DecOuZero(g.Fator), g.Unidade, g.EmbalagemSigla
			} else if it.Fator != "" && !num.TextoOuZero(it.Fator).Equal(l.fator) {
				f.Add(campo+campoEmb, "O fator desta embalagem foi alterado no cadastro. Escolha a unidade da linha novamente.")
			}
			num.QuantidadeBase(f, campo+"quantidade", l.qtd, l.fator, num.CasasQuantidadeArmazenada) // ROB-125: só confere; o estoque recebe o produto exato
		}
		if it.EmbalagemID != nil && l.tipo == "produto" {
			e, msg, err := itens.EmbalagemDaLinha(ctx, tx, it.ItemID, *it.EmbalagemID, "compra")
			if err != nil {
				return Compra{}, err
			}
			if msg != "" {
				f.Add(campo+"embalagem_id", msg)
			} else {
				l.fator, l.embalagemID, l.embalagemSigla, l.unidade = e.Fator, &e.ID, e.Sigla, e.Sigla
				daEmbalagem("embalagem_id")
			}
		} else if it.EmEmbalagem && l.tipo == "produto" {
			if gravadas[i] == nil && !info[it.ItemID].fator.GreaterThan(decimal.NewFromInt(1)) {
				f.Add(campo+"em_embalagem", "Este produto não tem fator de compra maior que 1 no cadastro.")
			} else {
				l.fator = info[it.ItemID].fator
				daEmbalagem("em_embalagem")
			}
		} else if l.tipo == "produto" && it.Fator != "" && !num.TextoOuZero(it.Fator).Equal(l.fator) {
			f.Add(campo+"fator", "O fator só vale em linha de embalagem: informe embalagem_id ou em_embalagem.")
		}
		// o serviço genérico da linha é a marca (CT-10): escolhido à mão na tela, na API ou no MCP, vale como os botões da NF-e
		if l.tipo == "servico" {
			l.usoConsumo = info[it.ItemID].codigo == itens.CodigoUsoConsumo
			l.ativoImobilizado = info[it.ItemID].codigo == itens.CodigoAtivoImobilizado
		}
		switch {
		case it.UsoConsumo && it.AtivoImobilizado:
			f.Add(campo+"ativo_imobilizado", "A linha é de uso e consumo ou do ativo imobilizado, não os dois.")
		case it.UsoConsumo && !l.usoConsumo:
			f.Add(campo+"uso_consumo", "Item de uso e consumo deve ser o serviço «Uso e consumo» (sem estoque).")
		case it.AtivoImobilizado && !l.ativoImobilizado:
			f.Add(campo+"ativo_imobilizado", "Item do ativo imobilizado deve ser o serviço «Ativo imobilizado» (sem estoque).")
		}
		if l.tipo == "produto" {
			// OE-26: o lote é obrigatório quando a situação dá a entrada no estoque; antes disso, vale o que foi digitado
			l.lote = loteInformado(f, campo, lotesInfo[it.ItemID], lancaEstoque(lancamentoSit), it.Lote, it.Validade, it.Fabricacao)
		}
		if cadastro != nil && strings.TrimSpace(it.CustoUnit) == "" {
			// CT-10: o serviço genérico não tem custo no cadastro; sem o XML que o complete, a linha entraria valendo zero
			if l.usoConsumo || l.ativoImobilizado {
				return Compra{}, apperr.InvalidMsg("O seu acesso não permite ver o custo, e a linha de uso e consumo ou do ativo imobilizado ficaria sem valor. Solicite a quem tem acesso ao custo para fazer esta alteração.")
			}
			l.custo = cadastro[it.ItemID].Mul(l.fator).Round(num.Casas(precisao.Valores, 4))
		}
		l.subtotal = l.qtd.Mul(l.custo).Sub(l.desc).Round(2)
		if l.subtotal.IsNegative() {
			f.Add(campo+"desconto", "O desconto é maior que o valor da linha.")
		}
		totalItens = totalItens.Add(l.subtotal)
		linhas[i] = l
	}
	descValor := desconto
	if in.DescontoTipo == "percentual" {
		descValor = totalItens.Mul(desconto).Div(decimal.NewFromInt(100)).Round(2)
	}
	total := totalItens.Sub(descValor)
	if freteSoma {
		total = total.Add(frete)
	}
	if in.ImpostosSoma {
		total = total.Add(impostos)
	}
	total = total.Round(2)
	if total.IsNegative() {
		f.Add("desconto", "O desconto é maior que o total da compra.")
	}
	ratear := func(ls []linhaCompra) error {
		return ratearDespesas(ctx, tx, ls, info, frete, freteSoma, impostos, in.ImpostosSoma, in.NFeChave != "")
	}
	if err := ratear(linhas); err != nil {
		return Compra{}, err
	}
	if antes != nil && mesmosValores(*antes, linhas, frete, freteSoma, impostos, in.ImpostosSoma, in.NFeChave != "") {
		if err := manterRateioSemMarcas(*antes, linhas, ratear); err != nil {
			return Compra{}, err
		}
	}
	// parcelas
	type parc struct {
		venc    time.Time
		valor   decimal.Decimal
		forma   string
		descPct decimal.Decimal // OE-11: desconto por antecipação (zero = não tem)
		descAte time.Time
	}
	var parcelas []parc
	if acesso.CustoOculto(ctx) {
		// sem valores e com condição que ainda não gerou as parcelas (compra nova ou condição trocada): o servidor gera do total
		condicaoNova := in.CondicaoPagamentoID != nil && (antes == nil && !in.parcelasDaNota ||
			antes != nil && (antes.CondicaoPagamentoID == nil || *antes.CondicaoPagamentoID != *in.CondicaoPagamentoID))
		if condicaoNova && !slices.ContainsFunc(in.Parcelas, func(p ParcelaInput) bool { return strings.TrimSpace(p.Valor) != "" }) {
			in.Parcelas = nil
		}
		repartirParcelas(&in, antes, total)
	}
	if in.CondicaoPagamentoID != nil { // OE-11
		if len(in.Parcelas) == 0 && emissao != nil {
			gs, err := condicoes.GerarDe(ctx, tx, f, "condicao_pagamento_id", *in.CondicaoPagamentoID, loja, total, *emissao)
			if err != nil {
				return Compra{}, err
			}
			for _, g := range gs {
				pi := ParcelaInput{Vencimento: g.Vencimento.Format(time.DateOnly), Valor: s2(g.Valor)}
				if g.DescontoPct.IsPositive() {
					pi.DescontoPct, pi.DescontoAte = s2(g.DescontoPct), g.DescontoAte.Format(time.DateOnly)
				}
				in.Parcelas = append(in.Parcelas, pi)
			}
			in.FormaPagamento = "avista"
			if len(gs) > 1 {
				in.FormaPagamento = "parcelado"
			}
		} else if antes == nil || antes.CondicaoPagamentoID == nil || *antes.CondicaoPagamentoID != *in.CondicaoPagamentoID {
			if err := condicoes.Existe(ctx, tx, f, "condicao_pagamento_id", *in.CondicaoPagamentoID); err != nil {
				return Compra{}, err
			}
		}
	}
	if len(in.Parcelas) == 0 && in.FormaPagamento == "avista" && emissao != nil {
		parcelas = []parc{{venc: *emissao, valor: total, forma: "boleto"}}
	}
	if in.FormaPagamento == "parcelado" && len(in.Parcelas) < 2 {
		f.Add("parcelas", "No parcelado, informe pelo menos 2 parcelas.")
	}
	soma := decimal.Zero
	for i, p := range in.Parcelas {
		v := data(f, fmt.Sprintf("parcelas.%d.vencimento", i), p.Vencimento, true)
		val := num.Moeda(f, fmt.Sprintf("parcelas.%d.valor", i), p.Valor)
		forma := p.Forma
		if forma == "" {
			forma = "boleto"
		}
		if v != nil {
			dp, da := num.DescontoAntecipacao(f, fmt.Sprintf("parcelas.%d", i), p.DescontoPct, p.DescontoAte, *v)
			parcelas = append(parcelas, parc{venc: *v, valor: val, forma: forma, descPct: dp, descAte: da})
		}
		soma = soma.Add(val)
	}
	if len(in.Parcelas) > 0 && !soma.Equal(total) {
		f.Add("parcelas", somaDiferente(ctx, soma, total))
	}
	extras := in.CamposExtras
	if extras == nil {
		extras = map[string]any{}
	}
	gravados, err := cadastros.ExtrasGravados(ctx, tx, `SELECT campos_extras FROM compras WHERE id = $1`, id)
	if err != nil {
		return Compra{}, err
	}
	if err := cadastros.ValidarExtras(ctx, tx, "compra", extras, gravados, f); err != nil {
		return Compra{}, err
	}
	if err := f.Err(); err != nil {
		return Compra{}, err
	}

	// número
	var numero int64
	switch {
	case antes != nil && (in.Numero == nil || *in.Numero == antes.Numero):
		numero = antes.Numero
	case in.Numero != nil && *in.Numero > 0:
		if numero, err = numeracao.ReservarManual(ctx, tx, numeracao.Compra, loja, *in.Numero, id); err != nil {
			return Compra{}, err
		}
	default:
		if numero, err = proximoNumero(ctx, tx, "compra", loja); err != nil {
			return Compra{}, err
		}
	}
	if err := cadastros.RecusarMesclado(ctx, tx, "fornecedor_id", &in.FornecedorID); err != nil {
		return Compra{}, err
	}
	var fornNome, fornFantasia, fornDocumento string
	if err := tx.QueryRow(ctx, `SELECT coalesce(razao_social, nome), nome, coalesce(documento, '') FROM pessoas WHERE id = $1`, in.FornecedorID).Scan(&fornNome, &fornFantasia, &fornDocumento); err != nil {
		return Compra{}, err
	}
	busca := br.Normalize(fmt.Sprintf("%d %s %s %s", numero, fornNome, fornFantasia, in.NFeNumero))
	rawExtras, _ := json.Marshal(extras)
	p := authctx.Atual(ctx)
	var verificacao *sefaz.VerificacaoXML
	var xmlOrigem string
	mesmaOrigem := antes != nil && antes.NFeChave == br.Doc(in.NFeChave) && antes.FornecedorID == in.FornecedorID
	if tipo == "produto" && br.Doc(in.NFeChave) != "" {
		verificacao, xmlOrigem = s.abrirComprovanteXML(in.ComprovanteXML, contextoComprovanteXML(p.TenantID, loja, in.NFeChave, fornDocumento))
	}
	if verificacao == nil && mesmaOrigem {
		verificacao = antes.VerificacaoXML
	}
	if antes == nil {
		id = uuid.Must(uuid.NewV7())
		// criada ao aprovar o pedido de um agente: o comprador, para o teto do mês no recebimento, é quem pediu
		var comprador *uuid.UUID
		if p.Beneficiario != uuid.Nil && p.Beneficiario != p.UserID {
			comprador = &p.Beneficiario
		}
		if _, err := tx.Exec(ctx, `INSERT INTO compras (id, tenant_id, loja_id, tipo, numero, fornecedor_id, data_emissao, situacao_id, created_by, comprador_id)
			VALUES ($1, app_tenant(), $2, $3, $4, $5, $6, $7, $8, $9)`, id, loja, tipo, numero, in.FornecedorID, *emissao, situacaoID, p.AtorID(), comprador); err != nil {
			return Compra{}, err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE compras SET numero=$2, fornecedor_id=$3, data_emissao=$4, situacao_id=$5, nfe_numero=$6, nfe_chave=$7, centro_custo_id=$8,
			transportadora_id=$9, frete=$10, frete_soma=$11, impostos=$12, impostos_soma=$13, desconto=$14, desconto_tipo=$15, total_itens=$16, total=$17,
			forma_pagamento=$18, observacoes=$19, observacoes_internas=$20, campos_extras=$21, cotacao_id=coalesce($22, cotacao_id), busca=$23, verificacao_xml=$24, xml_nfe_origem=CASE WHEN $25 <> '' THEN $25 WHEN $26 THEN xml_nfe_origem ELSE NULL END, updated_at=now()
		WHERE id=$1`, id, numero, in.FornecedorID, *emissao, situacaoID, num.Nz(in.NFeNumero), num.Nz(br.Doc(in.NFeChave)), in.CentroCustoID, in.TransportadoraID,
		frete, freteSoma, impostos, in.ImpostosSoma, desconto, in.DescontoTipo, totalItens, total, in.FormaPagamento, num.Nz(in.Observacoes), num.Nz(in.ObservacoesInternas),
		rawExtras, in.CotacaoID, busca, verificacao, xmlOrigem, mesmaOrigem); err != nil {
		return Compra{}, err
	}
	if antes == nil && in.PedidoOrigemID != nil {
		if err := s.registrarConferencia(ctx, tx, id, *in.PedidoOrigemID, xmlOrigem); err != nil {
			return Compra{}, err
		}
	}
	// OE-04: o recriar das linhas não pode perder a marca de que a entrada atualizou o custo médio, senão um estorno
	// posterior (lancarEstoque sai cedo quando nada mudou) não devolveria o custo.
	medio := map[uuid.UUID]bool{}
	if antes != nil && antes.EstoqueLancado {
		for _, it := range antes.Itens {
			if it.medioAplicado {
				medio[it.ItemID] = true
			}
		}
	}
	if _, err := tx.Exec(ctx, `DELETE FROM compra_itens WHERE compra_id = $1`, id); err != nil {
		return Compra{}, err
	}
	// FATOR-61C: a linha que veio com o linha_id de uma gravada continua com ele; cada identidade vale para uma linha só
	livres := map[uuid.UUID]bool{}
	if antes != nil {
		for _, g := range antes.Itens {
			livres[g.LinhaID] = true
		}
	}
	novos := []movCompra{}
	linhasXML := map[int]linhaCompra{}
	for i, l := range linhas {
		var lote *string
		var loteVal, loteFab *time.Time
		if l.lote != nil {
			lote, loteVal, loteFab = &l.lote.Codigo, l.lote.Validade, l.lote.Fabricacao
		}
		var nItemXML *int
		if (xmlOrigem != "" || mesmaOrigem) && i < len(in.Itens) {
			nItemXML = in.Itens[i].NItemXML
			if nItemXML != nil {
				if anterior, ok := linhasXML[*nItemXML]; ok &&
					(anterior.itemID != l.itemID || !anterior.fator.Equal(l.fator) || anterior.unidade != l.unidade) {
					return Compra{}, apperr.InvalidMsg("Ao dividir um item da NF-e em lotes, use o mesmo produto e a mesma unidade.")
				}
				linhasXML[*nItemXML] = l
			}
		}
		linhaID := uuid.Must(uuid.NewV7())
		if i < len(in.Itens) && in.Itens[i].LinhaID != nil && livres[*in.Itens[i].LinhaID] {
			linhaID = *in.Itens[i].LinhaID
			delete(livres, linhaID)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO compra_itens (tenant_id, compra_id, ordem, item_id, tipo, detalhes, quantidade, unidade, custo_unit, desconto, subtotal, rateio, fator, custo_medio_aplicado, lote, lote_validade, lote_fabricacao, embalagem_id, embalagem_sigla, n_item_xml, uso_consumo, ativo_imobilizado, linha_id)
			VALUES (app_tenant(), $1, $2, $3, $4, $5, $6::numeric, $7, $8::numeric, $9::numeric, $10::numeric, $11::numeric, $12::numeric, $13, $14, $15, $16, $17, $18, $19, $20, $21, $22)`,
			id, i+1, l.itemID, l.tipo, num.Nz(l.detalhes), l.qtd.String(), l.unidade, l.custo.String(), l.desc.String(), l.subtotal.String(), l.rateio.String(), l.fator.String(), medio[l.itemID] && l.tipo == "produto",
			lote, loteVal, loteFab, l.embalagemID, num.Nz(l.embalagemSigla), nItemXML, l.usoConsumo, l.ativoImobilizado, linhaID); err != nil {
			return Compra{}, err
		}
		if l.tipo == "produto" {
			m := entradaDe(l.qtd, l.subtotal, l.rateio, l.fator, l.itemID)
			m.lote = l.lote
			novos = append(novos, m)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO item_fornecedores (tenant_id, item_id, fornecedor_id) VALUES (app_tenant(), $1, $2) ON CONFLICT DO NOTHING`, l.itemID, in.FornecedorID); err != nil {
			return Compra{}, err
		}
		// base do preço: custo unitário da linha antes de desconto de linha, frete e rateio, dividido pelo fator da embalagem (o preço de
		// tabela do fornecedor por unidade de estoque; não é o custo final que entra no estoque)
		// FOR-01: a compra por XML de NF-e atualiza o preço do fornecedor (por unidade de estoque) e guarda o histórico
		if xmlOrigem != "" && l.tipo == "produto" && l.fator.IsPositive() {
			if err := itens.RegistrarPrecoFornecedor(ctx, tx, l.itemID, in.FornecedorID, l.custo.Div(l.fator), itens.OrigemPrecoXML); err != nil {
				return Compra{}, err
			}
		}
	}
	if _, err := tx.Exec(ctx, `DELETE FROM compra_parcelas WHERE compra_id = $1`, id); err != nil {
		return Compra{}, err
	}
	if _, err := tx.Exec(ctx, `UPDATE compras SET condicao_pagamento_id = $2 WHERE id = $1`, id, in.CondicaoPagamentoID); err != nil {
		return Compra{}, err
	}
	for i, pc := range parcelas {
		var dp *decimal.Decimal
		var da *time.Time
		if pc.descPct.IsPositive() && !pc.descAte.IsZero() {
			dp, da = &pc.descPct, &pc.descAte
		}
		if _, err := tx.Exec(ctx, `INSERT INTO compra_parcelas (tenant_id, compra_id, numero, vencimento, valor, forma, desconto_pct, desconto_ate) VALUES (app_tenant(), $1, $2, $3, $4::numeric, $5, $6, $7)`,
			id, i+1, pc.venc, pc.valor.Round(2).String(), pc.forma, dp, da); err != nil {
			return Compra{}, err
		}
	}
	var lancamento string
	if err := tx.QueryRow(ctx, `SELECT lancamento FROM situacoes_compra WHERE id = $1`, situacaoID).Scan(&lancamento); err != nil {
		return Compra{}, err
	}
	// tetos-57: com a compra já regravada, a liberação de teto só vale para o conteúdo que vai ficar
	ctx, err = aprovacao.ComTeto(ctx, tx, id)
	if err != nil {
		return Compra{}, err
	}
	if err := alcadaCompra(ctx, tx, id, loja, total, lancaEstoque(lancamento), lancaFinanceiro(lancamento), antes, lancadaAntes); err != nil {
		return Compra{}, err
	}
	if trocou, err := lancadaAntes.Trocou(ctx, tx, aprovacao.Compra, id); err != nil {
		return Compra{}, err
	} else if trocou {
		ctx = aprovacao.ComConteudoNovo(ctx)
	}
	var antigos []movCompra
	if antes != nil && antes.EstoqueLancado {
		antigos = movsDe(*antes)
	}
	if err := s.lancarEstoque(ctx, tx, id, loja, numero, fornFantasia, antes != nil && antes.EstoqueLancado, antigos, lancaEstoque(lancamento), novos); err != nil {
		return Compra{}, err
	}
	out, err := obterCompra(ctx, tx, id, false)
	if err != nil {
		return Compra{}, err
	}
	if err := acertarTetoCompra(ctx, tx, id, loja, uuid.Nil, antes, &out); err != nil {
		return Compra{}, aprovacao.FaltaNoTeto(err, id, aprovacao.Compra, saidaAoSalvar(antes, valorNoTeto(antes).IsPositive()))
	}
	if err := sincronizarFinanceiro(ctx, tx, out, lancaFinanceiro(lancamento)); err != nil {
		err = aprovacao.RecusarAlteracao(ctx, tx, err, aprovacao.Pagamento, id, lancadaAntes)
		return Compra{}, aprovacao.FaltaNoTeto(err, id, aprovacao.Pagamento, saidaAoSalvar(antes, antes != nil && lancaFinanceiro(antes.Situacao.Lancamento)))
	}
	if err := sincronizarAntecipacao(ctx, tx, out, lancaFinanceiro(lancamento)); err != nil {
		return Compra{}, err
	}
	if out.AntecipacaoParcial, err = antecipacaoDaCompra(ctx, tx, out); err != nil {
		return Compra{}, err
	}
	if antes == nil {
		return out, audit.Log(ctx, tx, "compra", id, "criado", map[string]any{"numero": numero, "fornecedor": fornNome, "total": out.Total, "situacao": out.Situacao.Nome})
	}
	return out, audit.Log(ctx, tx, "compra", id, "atualizado", map[string]any{"total": map[string]string{"de": antes.Total, "para": out.Total},
		"situacao": map[string]string{"de": antes.Situacao.Nome, "para": out.Situacao.Nome}})
}

func movsDe(c Compra) []movCompra { return movsCompra(c, false) }

// movsEntrados é o que a compra lançada pôs no estoque: o pedido e, se chegou mais pelos recebimentos (sobra do REC-02), também
// a sobra, ao mesmo custo unitário (REC-03). É o que o estorno de tudo tem de tirar.
func movsEntrados(c Compra) []movCompra { return movsCompra(c, true) }

func movsCompra(c Compra, comSobra bool) []movCompra {
	out := []movCompra{}
	for _, it := range c.Itens {
		if it.Tipo != "produto" {
			continue
		}
		q, sub, rat, fator, rec := it.Numeros()
		if q.IsPositive() {
			m := entradaDe(q, sub, rat, fator, it.ItemID)
			if comSobra && rec.GreaterThan(q) {
				m.qtd = rec.Mul(fator) // mesma conversão de unidade (fator, sempre > 0 pelo CHECK do banco) e mesmo custo unitário
			}
			m.medio = it.medioAplicado
			if it.Lote != "" {
				m.lote = &movimento.NovoLote{Codigo: it.Lote}
				m.lote.Validade, m.lote.Fabricacao = num.DataOuNil(it.LoteValidade), num.DataOuNil(it.LoteFabricacao)
			}
			out = append(out, m)
		}
	}
	return out
}

// antigosDaTroca: ao sair de uma situação que lança estoque, o estorno tira tudo o que entrou, com a sobra recebida antes (REC-03);
// fora disso, o lançado é o pedido.
func antigosDaTroca(c Compra, movs []movCompra, deve bool) []movCompra {
	if c.EstoqueLancado && !deve && c.TemRecebimento {
		return movsEntrados(c)
	}
	return movs
}

// lancarEstoque estorna o que a compra tinha lançado e lança de novo só quando algo mudou.
func (s *Service) lancarEstoque(ctx context.Context, tx pgx.Tx, compraID, loja uuid.UUID, numero int64, fornecedor string, tinha bool, antigos []movCompra, deve bool, novos []movCompra) error {
	if tinha && deve && movsIguais(antigos, novos) {
		return nil
	}
	if !tinha && !deve {
		return nil
	}
	var emissao *time.Time
	if err := tx.QueryRow(ctx, `SELECT data_emissao FROM compras WHERE id = $1`, compraID).Scan(&emissao); err != nil && err != pgx.ErrNoRows {
		return err
	}
	if emissao != nil {
		if err := fechamento.Conferir(ctx, tx, fechamento.Estoque, *emissao); err != nil {
			return err
		}
	}
	cfg, err := lerConfig(ctx, tx)
	if err != nil {
		return err
	}
	if tinha {
		for _, m := range antigos {
			if _, err := movimento.Aplicar(ctx, tx, movimento.Mov{LojaID: loja, ItemID: m.itemID, Tipo: movimento.Saida, Qtd: m.qtd, Custo: m.custo,
				Origem: "estorno_compra", OrigemID: &compraID, Numero: numero, Entidade: fornecedor, Desc: fmt.Sprintf("Estorno da compra nº %d", numero),
				SoSeMovimenta: true, PermiteNegativo: true, DeDoc: true, LoteNegativoTemp: true}); err != nil {
				return err
			}
			if err := reverterCustoMedio(ctx, tx, loja, m, movimento.Mudanca{Origem: movimento.CustoEstornoCompra, OrigemID: &compraID, Numero: numero, Desc: fmt.Sprintf("Estorno da compra nº %d", numero)}); err != nil {
				return err
			}
		}
	}
	if deve {
		for _, m := range novos {
			saldo, err := movimento.Aplicar(ctx, tx, movimento.Mov{LojaID: loja, ItemID: m.itemID, Tipo: movimento.Entrada, Qtd: m.qtd, Custo: m.custo,
				Origem: "compra", OrigemID: &compraID, Numero: numero, Entidade: fornecedor, Desc: fmt.Sprintf("Compra nº %d", numero), SoSeMovimenta: true,
				Lote: m.lote, ExigeLote: true})
			if err != nil {
				return err
			}
			if err := atualizarCusto(ctx, tx, cfg.CustoCompra, loja, m, saldo, movimento.Mudanca{OrigemID: &compraID, Numero: numero, Desc: fmt.Sprintf("Compra nº %d", numero)}); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE compra_itens SET custo_medio_aplicado = $3 WHERE compra_id = $1 AND item_id = $2`, compraID, m.itemID, cfg.CustoCompra == "medio"); err != nil {
				return err
			}
		}
	}
	if _, err = tx.Exec(ctx, `UPDATE compras SET estoque_lancado = $2 WHERE id = $1`, compraID, deve); err != nil {
		return err
	}
	return movimento.ConferirLotes(ctx, tx) // o estorno pode passar por zero no lote; no fim ele não fica negativo
}

// alcadaCompra aplica a alçada (OE-19) quando a compra passa a lançar estoque ou financeiro, ou quando já lançava e o total subiu ou
// mudaram o fornecedor ou os itens (edicao-58; conteudo é o de antes da gravação, nulo se o conteúdo não muda): acima do limite da loja,
// só com a compra aprovada. Sem regra ligada nada muda.
func alcadaCompra(ctx context.Context, tx pgx.Tx, id, loja uuid.UUID, total decimal.Decimal, lancaEst, lancaFin bool, antes *Compra, conteudo *aprovacao.Conteudo) error {
	if !lancaEst && !lancaFin {
		return nil
	}
	if antes != nil {
		antesTotal, _ := decimal.NewFromString(antes.Total)
		trocou, err := conteudo.Trocou(ctx, tx, aprovacao.Compra, id)
		if err != nil {
			return err
		}
		if (!lancaEst || antes.EstoqueLancado) && (!lancaFin || lancaFinanceiro(antes.Situacao.Lancamento)) && !total.GreaterThan(antesTotal) && !trocou {
			return nil
		}
	}
	err := aprovacao.Exigir(ctx, tx, aprovacao.Consulta{Tipo: aprovacao.Compra, Loja: loja, AlvoID: id, Valor: total, Consome: true})
	var ae *apperr.Error
	if antes == nil && errors.As(err, &ae) && ae.Code == aprovacao.CodigoNecessaria {
		ae.Msg += " Não é possível solicitar a aprovação antes de criar a compra nesta situação: salve a compra em aberto (situação que não lança), solicite a aprovação e depois altere a situação."
	}
	return aprovacao.RecusarAlteracao(ctx, tx, err, aprovacao.Compra, id, conteudo)
}

// atualizarCusto aplica a regra "Valor de custo nas compras".
// O custo da empresa (itens) segue como era; o da loja (OE-21) segue a mesma regra, sobre o saldo da própria loja.
func atualizarCusto(ctx context.Context, tx pgx.Tx, regra string, loja uuid.UUID, m movCompra, saldoLoja decimal.Decimal, mud movimento.Mudanca) error {
	if err := movimento.CompraNaLoja(ctx, tx, regra, loja, m.itemID, m.qtd, m.custo, mud); err != nil {
		return err
	}
	switch regra {
	case "ultimo":
		_, err := tx.Exec(ctx, `UPDATE itens SET custo = $2::numeric, despesas_acessorias = 0, outras_despesas = 0, updated_at = now() WHERE id = $1`, m.itemID, m.custo.String())
		return err
	case "medio":
		var total, custoAtual decimal.Decimal
		if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT sum(atual) FROM item_lojas WHERE item_id = $1), 0),
			(SELECT coalesce(custo_medio, custo + despesas_acessorias + outras_despesas) FROM itens WHERE id = $1)`, m.itemID).Scan(&total, &custoAtual); err != nil {
			return err
		}
		antes := total.Sub(m.qtd)
		medio := m.custo
		if antes.IsPositive() {
			medio = antes.Mul(custoAtual).Add(m.qtd.Mul(m.custo)).Div(total).Round(4)
		}
		_, err := tx.Exec(ctx, `UPDATE itens SET custo_medio = $2::numeric, custo = $2::numeric, despesas_acessorias = 0, outras_despesas = 0, updated_at = now() WHERE id = $1`, m.itemID, medio.String())
		return err
	}
	return nil
}

// reverterCustoMedio desfaz, no estorno de uma compra, o efeito dela no custo médio (OE-02): tira do custo médio atual a
// parte desta entrada, já com a saída do estorno aplicada. Só vale para entradas que atualizaram o custo médio (custo_medio_aplicado); sem saldo restante o custo fica como está.
func reverterCustoMedio(ctx context.Context, tx pgx.Tx, loja uuid.UUID, m movCompra, mud movimento.Mudanca) error {
	if !m.medio { // a entrada não mexeu no custo médio (outra regra, ou compra anterior a esta tarefa): nada a desfazer
		return nil
	}
	if err := movimento.ReverterCompraNaLoja(ctx, tx, loja, m.itemID, m.qtd, m.custo, mud); err != nil {
		return err
	}
	var total, custoAtual decimal.Decimal
	if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT sum(atual) FROM item_lojas WHERE item_id = $1), 0),
		(SELECT coalesce(custo_medio, custo + despesas_acessorias + outras_despesas) FROM itens WHERE id = $1)`, m.itemID).Scan(&total, &custoAtual); err != nil {
		return err
	}
	if !total.IsPositive() {
		return nil
	}
	antes := total.Add(m.qtd).Mul(custoAtual).Sub(m.qtd.Mul(m.custo)).Div(total).Round(4)
	if antes.IsNegative() {
		return nil
	}
	_, err := tx.Exec(ctx, `UPDATE itens SET custo_medio = $2::numeric, custo = $2::numeric, despesas_acessorias = 0, outras_despesas = 0, updated_at = now() WHERE id = $1`, m.itemID, antes.String())
	return err
}

// tocarCompra avança a versão quando uma ação altera os dados da ficha por uma tabela filha.
func tocarCompra(ctx context.Context, tx pgx.Tx, id uuid.UUID) (time.Time, error) {
	var versao time.Time
	err := tx.QueryRow(ctx, `UPDATE compras SET updated_at = now() WHERE id = $1 RETURNING updated_at`, id).Scan(&versao)
	return versao, err
}

// TrocarSituacao muda só a situação (vale mesmo para compra travada), respeitando os grupos bloqueados. codigoGerente libera o que
// passa dos tetos acumulados (PERM-12).
func (s *Service) TrocarSituacao(ctx context.Context, id, situacaoID uuid.UUID, versao *time.Time, codigoGerente string) (_ Compra, falha error) {
	defer func() { falha = acesso.SemQuantias(ctx, falha) }()
	if err := perms.Require(ctx, "estoque.compras.editar"); err != nil {
		return Compra{}, err
	}
	ctx, err := s.comGerente(ctx, codigoGerente)
	if err != nil {
		return Compra{}, err
	}
	var out Compra
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		c, err := obterCompra(ctx, tx, id, true)
		if err != nil {
			return err
		}
		if err := aprovacao.ConferirRetrato(ctx, tx, id); err != nil { // Q14
			return err
		}
		if err := acesso.ExigirRegistro(ctx, tx, acesso.DomCompras, acesso.OpEditar, id, ""); err != nil {
			return err
		}
		if err := edicao.Conferir(versao, c.AtualizadoEm); err != nil {
			return err
		}
		if c.Situacao.ID == situacaoID {
			out = c
			return nil
		}
		if err := fechamento.ConferirDia(ctx, tx, fechamento.Compras, c.DataEmissao); err != nil {
			return err
		}
		if err := situacoes.ChecarBloqueio(ctx, tx, situacoes.Compra, c.Situacao.ID, "alterar a situação de compras"); err != nil {
			return err
		}
		nova, err := obterSituacao(ctx, tx, situacaoID)
		if err != nil {
			return apperr.Invalid(map[string]string{"situacao_id": "Situação não encontrada."})
		}
		// COM-02: lançar estoque ou financeiro de compra de fornecedor bloqueado é recusado
		if (lancaEstoque(nova.Lancamento) && !lancaEstoque(c.Situacao.Lancamento)) || (lancaFinanceiro(nova.Lancamento) && !lancaFinanceiro(c.Situacao.Lancamento)) {
			if sc, err := cadastros.SituacaoCompra(ctx, tx, c.FornecedorID); err != nil {
				return err
			} else if sc.Situacao == cadastros.CompraBloqueado {
				return cadastros.ConferirCompra(ctx, tx, "situacao_id", c.FornecedorID, c.FornecedorFantasia, true)
			}
		}
		// com devolução ao fornecedor, só vale trocar entre situações que lançam o mesmo (nada é estornado nem refeito)
		if lancaEstoque(c.Situacao.Lancamento) != lancaEstoque(nova.Lancamento) || lancaFinanceiro(c.Situacao.Lancamento) != lancaFinanceiro(nova.Lancamento) {
			if err := semDevolucaoCompra(ctx, tx, c.ID, c.Numero, "alterar para uma situação que lança ou estorna o estoque ou o financeiro (confirme o financeiro da compra antes de receber ou devolver)"); err != nil {
				return err
			}
		}
		// OE-13: recebimentos parciais já deram entrada no estoque; a situação não pode lançar de novo o que já chegou
		jaRecebido := c.TemRecebimento && !c.EstoqueLancado && lancaEstoque(nova.Lancamento)
		if jaRecebido && c.Recebimento != "recebida" {
			return apperr.Conflict(fmt.Sprintf("A compra nº %d tem recebimento parcial e ainda faltam itens: receba o restante, ou estorne os recebimentos, antes de alterar para %s (que dá entrada no estoque).", c.Numero, nova.Nome))
		}
		// cancelar (situação fora da lista) com mercadoria já recebida em partes deixaria o estoque no lugar sem compra visível: estorne antes
		if c.TemRecebimento && !c.EstoqueLancado && !nova.ExibirListagem {
			return apperr.Conflict(fmt.Sprintf("A compra nº %d tem recebimento de mercadoria: estorne os recebimentos antes de alterar para %s (a mercadoria recebida permaneceria no estoque).", c.Numero, nova.Nome))
		}
		if _, err := tx.Exec(ctx, `UPDATE compras SET situacao_id = $2, updated_at = now() WHERE id = $1`, id, situacaoID); err != nil {
			return err
		}
		total, _ := decimal.NewFromString(c.Total)
		ctx, err := aprovacao.ComTeto(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := alcadaCompra(ctx, tx, id, c.LojaID, total, lancaEstoque(nova.Lancamento), lancaFinanceiro(nova.Lancamento), &c, nil); err != nil {
			return err
		}
		movs := movsDe(c)
		if jaRecebido {
			// tudo já chegou pelos recebimentos: a situação só passa a valer, sem novo movimento (um estorno posterior desfaz tudo)
			if err := marcarEstoqueLancadoPorRecebimentos(ctx, tx, id); err != nil {
				return err
			}
		} else if err := s.lancarEstoque(ctx, tx, id, c.LojaID, c.Numero, c.FornecedorFantasia, c.EstoqueLancado, antigosDaTroca(c, movs, lancaEstoque(nova.Lancamento)), lancaEstoque(nova.Lancamento), movs); err != nil {
			return err
		} else if c.EstoqueLancado && !lancaEstoque(nova.Lancamento) && c.TemRecebimento {
			if err := desfazerRecebimentos(ctx, tx, id); err != nil { // o estorno de tudo levou os recebimentos junto
				return err
			}
		}
		if out, err = obterCompra(ctx, tx, id, false); err != nil {
			return err
		}
		if err := acertarTetoCompra(ctx, tx, id, c.LojaID, uuid.Nil, &c, &out); err != nil {
			return aprovacao.FaltaNoTeto(err, id, aprovacao.Compra, "")
		}
		if err := sincronizarFinanceiro(ctx, tx, out, lancaFinanceiro(nova.Lancamento)); err != nil {
			return aprovacao.FaltaNoTeto(err, id, aprovacao.Pagamento, "")
		}
		if err := sincronizarAntecipacao(ctx, tx, out, lancaFinanceiro(nova.Lancamento)); err != nil {
			return err
		}
		if out.AntecipacaoParcial, err = antecipacaoDaCompra(ctx, tx, out); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "compra", id, "situacao_alterada", map[string]string{"de": c.Situacao.Nome, "para": nova.Nome})
	})
	return out, err
}

// travaDaSituacao é a trava da situação da compra para quem mexe no estoque e no financeiro dela sem trocar a situação (devolver ao
// fornecedor, receber e estornar recebimento): grupo bloqueado na situação não age, e situação sem edição também não.
func travaDaSituacao(ctx context.Context, tx pgx.Tx, c Compra, acao string) error {
	if err := situacoes.ChecarBloqueio(ctx, tx, situacoes.Compra, c.Situacao.ID, "alterar a situação de compras"); err != nil {
		return err
	}
	if !c.Situacao.PermiteEdicao {
		return apperr.Conflict(fmt.Sprintf("A compra nº %d está em %s, que não permite edição: não é possível %s.", c.Numero, c.Situacao.Nome, acao))
	}
	return nil
}

func (s *Service) ExcluirCompras(ctx context.Context, ids []uuid.UUID, conferir ...edicao.Conferencia) (_ int, falha error) {
	defer func() { falha = acesso.SemQuantias(ctx, falha) }()
	if err := perms.Require(ctx, "estoque.compras.excluir"); err != nil {
		return 0, err
	}
	n := 0
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		for _, id := range ids {
			c, err := obterCompra(ctx, tx, id, true)
			if err != nil {
				return err
			}
			if err := acesso.ExigirRegistro(ctx, tx, acesso.DomCompras, acesso.OpExcluir, id, ""); err != nil {
				return err
			}
			if !c.Situacao.PermiteEdicao {
				return apperr.Conflict(fmt.Sprintf("A compra nº %d está em %s, que não permite edição.", c.Numero, c.Situacao.Nome))
			}
			if err := situacoes.ChecarBloqueio(ctx, tx, situacoes.Compra, c.Situacao.ID, "alterar a situação de compras"); err != nil {
				return err
			}
			if err := semDevolucaoCompra(ctx, tx, c.ID, c.Numero, "excluir"); err != nil {
				return err
			}
			if err := semRecebimentoCompra(c, "excluir"); err != nil {
				return err
			}
			if err := fechamento.ConferirDia(ctx, tx, fechamento.Compras, c.DataEmissao); err != nil {
				return err
			}
			if err := edicao.ConferirTudo(ctx, tx, conferir); err != nil {
				return err
			}
			if err := s.lancarEstoque(ctx, tx, id, c.LojaID, c.Numero, c.FornecedorFantasia, c.EstoqueLancado, movsDe(c), false, nil); err != nil {
				return err
			}
			if err := sincronizarFinanceiro(ctx, tx, c, false); err != nil {
				return err
			}
			if err := sincronizarAntecipacao(ctx, tx, c, false); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE compras SET deleted_at = now() WHERE id = $1`, id); err != nil {
				return err
			}
			if err := acertarTetoCompra(ctx, tx, id, c.LojaID, uuid.Nil, &c, nil); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE cotacao_fornecedores SET compra_id = NULL WHERE compra_id = $1`, id); err != nil {
				return err
			}
			if err := audit.Log(ctx, tx, "compra", id, "excluido", map[string]any{"numero": c.Numero}); err != nil {
				return err
			}
			n++
		}
		return nil
	})
	return n, err
}

const compraFrom = ` FROM compras c JOIN lojas l ON l.id = c.loja_id JOIN pessoas p ON p.id = c.fornecedor_id JOIN situacoes_compra s ON s.id = c.situacao_id`

func obterCompra(ctx context.Context, tx pgx.Tx, id uuid.UUID, lock bool) (Compra, error) {
	return lerCompra(ctx, tx, id, lock, true)
}

// lerCompra lê a compra com itens e parcelas. escopo=false pula a conferência de loja do usuário: só o link público do pedido (COM-01),
// onde quem lê é o fornecedor e o token já identifica o envio, usa assim, e nunca devolve a compra inteira.
func lerCompra(ctx context.Context, tx pgx.Tx, id uuid.UUID, lock, escopo bool) (Compra, error) {
	var c Compra
	var frete, impostos, desconto, totalItens, total decimal.Decimal
	var emissao time.Time
	var nfe, chave, obs, obsInt *string
	var extras []byte
	if lock {
		// Trava a compra antes de ler as junções, inclusive quando a edição anterior trocou a situação.
		if _, err := tx.Exec(ctx, `SELECT 1 FROM compras WHERE id = $1 AND deleted_at IS NULL FOR UPDATE`, id); err != nil {
			return c, err
		}
	}
	q := `SELECT c.id, c.tipo, c.numero, c.loja_id, l.nome, c.fornecedor_id, coalesce(p.razao_social, p.nome), p.nome, c.data_emissao,
			s.id, s.nome, s.cor, s.lancamento, s.permite_edicao, c.nfe_numero, c.nfe_chave, c.centro_custo_id, coalesce(cc.nome,''),
			c.transportadora_id, coalesce(t.nome,''), c.frete, c.frete_soma, c.impostos, c.impostos_soma, c.desconto, c.desconto_tipo, c.total_itens, c.total,
			c.forma_pagamento, c.observacoes, c.observacoes_internas, c.campos_extras, c.cotacao_id, c.estoque_lancado, c.created_at, c.updated_at, c.verificacao_xml` +
		compraFrom + ` LEFT JOIN centros_custo cc ON cc.id = c.centro_custo_id LEFT JOIN pessoas t ON t.id = c.transportadora_id
		WHERE c.id = $1 AND c.deleted_at IS NULL`
	err := tx.QueryRow(ctx, q, id).Scan(&c.ID, &c.Tipo, &c.Numero, &c.LojaID, &c.LojaNome, &c.FornecedorID, &c.FornecedorNome, &c.FornecedorFantasia, &emissao,
		&c.Situacao.ID, &c.Situacao.Nome, &c.Situacao.Cor, &c.Situacao.Lancamento, &c.Situacao.PermiteEdicao, &nfe, &chave, &c.CentroCustoID, &c.CentroCustoNome,
		&c.TransportadoraID, &c.TransportadoraNome, &frete, &c.FreteSoma, &impostos, &c.ImpostosSoma, &desconto, &c.DescontoTipo, &totalItens, &total,
		&c.FormaPagamento, &obs, &obsInt, &extras, &c.CotacaoID, &c.EstoqueLancado, &c.CriadoEm, &c.AtualizadoEm, &c.VerificacaoXML)
	if err == pgx.ErrNoRows {
		return c, apperr.NotFound("Compra")
	}
	if err != nil {
		return c, err
	}
	if escopo {
		if err := perms.RequireLoja(ctx, tx, c.LojaID); err != nil {
			return c, err
		}
		// PERM-06: a compra de outra pessoa (escopo «proprio» ou «equipe» ligado pela empresa) não é encontrada. Hoje é coletiva.
		if err := acesso.ExigirRegistro(ctx, tx, acesso.DomCompras, acesso.OpVer, c.ID, ""); err != nil {
			return c, err
		}
	}
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM devolucoes_compra WHERE compra_id = $1)`, id).Scan(&c.TemDevolucao); err != nil {
		return c, err
	}
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM compra_recebimentos WHERE compra_id = $1 AND estornado_em IS NULL)`, id).Scan(&c.TemRecebimento); err != nil {
		return c, err
	}
	var rawConf []byte
	if err := tx.QueryRow(ctx, `SELECT c.pedido_origem_id, o.numero, c.conferencia FROM compras c LEFT JOIN compras o ON o.id = c.pedido_origem_id WHERE c.id = $1`, id).Scan(&c.PedidoOrigemID, &c.PedidoOrigemNumero, &rawConf); err != nil {
		return c, err
	}
	if len(rawConf) > 0 {
		var cf ConferenciaNota
		if json.Unmarshal(rawConf, &cf) == nil {
			c.Conferencia = &cf
		}
	}
	c.DataEmissao = emissao.Format("2006-01-02")
	c.Frete, c.Impostos, c.TotalItens, c.Total = s2(frete), s2(impostos), s2(totalItens), s2(total)
	c.Desconto = desconto.String()
	for dst, src := range map[*string]*string{&c.NFeNumero: nfe, &c.NFeChave: chave, &c.Observacoes: obs, &c.ObservacoesInternas: obsInt} {
		if src != nil {
			*dst = *src
		}
	}
	c.CamposExtras = map[string]any{}
	db.DecodificarJSONOuVazio(ctx, extras, &c.CamposExtras, "compras.campos_extras")
	if c.CamposExtras == nil {
		c.CamposExtras = map[string]any{}
	}
	rows, err := tx.Query(ctx, `SELECT x.item_id, x.tipo, i.codigo, i.nome, coalesce(x.detalhes,''), x.quantidade, x.unidade, x.custo_unit, x.desconto, x.subtotal, x.rateio, x.fator, x.custo_medio_aplicado, x.qtd_recebida,
			i.controla_lote, coalesce(x.lote, ''), x.lote_validade, x.lote_fabricacao, x.embalagem_id, coalesce(x.embalagem_sigla, ''), x.n_item_xml, x.uso_consumo, x.ativo_imobilizado, x.linha_id, `+anexo.FotoItem("i.id", "i.pai_id")+`
		FROM compra_itens x JOIN itens i ON i.id = x.item_id WHERE x.compra_id = $1 ORDER BY x.ordem`, id)
	if err != nil {
		return c, err
	}
	c.Itens, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (CompraItem, error) {
		var it CompraItem
		var q, cu, d, st, rat, fator, rec decimal.Decimal
		var lval, lfab *time.Time
		err := r.Scan(&it.ItemID, &it.Tipo, &it.Codigo, &it.Nome, &it.Detalhes, &q, &it.Unidade, &cu, &d, &st, &rat, &fator, &it.medioAplicado, &rec,
			&it.ControlaLote, &it.Lote, &lval, &lfab, &it.EmbalagemID, &it.EmbalagemSigla, &it.NItemXML, &it.UsoConsumo, &it.AtivoImobilizado, &it.LinhaID, &it.FotoID)
		it.LoteValidade, it.LoteFabricacao = dstr(lval), dstr(lfab)
		it.Quantidade, it.CustoUnit, it.Desconto, it.Subtotal = q.String(), cu.StringFixed(2), s2(d), s2(st)
		it.Rateio, it.Fator = s2(rat), fator.String()
		it.Recebida, it.Pendente = "0", "0"
		if it.Tipo == "produto" {
			if c.EstoqueLancado { // a situação deu a entrada de tudo de uma vez; a sobra recebida antes (REC-02) continua lida (REC-03)
				rec = decimal.Max(rec, q)
			}
			it.Recebida, it.Pendente = rec.String(), decimal.Max(q.Sub(rec), decimal.Zero).String() // REC-02: a sobra recebida não deixa pendente negativo
		}
		if !cu.Equal(cu.Round(2)) {
			it.CustoUnit = cu.String()
		}
		return it, err
	})
	if err != nil {
		return c, err
	}
	rows, err = tx.Query(ctx, `SELECT numero, vencimento, valor, forma, desconto_pct, desconto_ate FROM compra_parcelas WHERE compra_id = $1 ORDER BY numero`, id)
	if err != nil {
		return c, err
	}
	c.Parcelas, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (Parcela, error) {
		var p Parcela
		var v time.Time
		var val decimal.Decimal
		var dp *decimal.Decimal
		var da *time.Time
		err := r.Scan(&p.Numero, &v, &val, &p.Forma, &dp, &da)
		p.Vencimento, p.Valor = v.Format("2006-01-02"), s2(val)
		if dp != nil && da != nil {
			s1, s3 := s2(*dp), da.Format("2006-01-02")
			p.DescontoPct, p.DescontoAte = &s1, &s3
		}
		return p, err
	})
	if err == nil {
		err = tx.QueryRow(ctx, `SELECT condicao_pagamento_id FROM compras WHERE id = $1`, id).Scan(&c.CondicaoPagamentoID)
	}
	c.Recebimento = estadoRecebimento(c.Itens)
	if err == nil {
		c.AntecipacaoParcial, err = antecipacaoDaCompra(ctx, tx, c)
	}
	return c, err
}

// estadoRecebimento resume a chegada da mercadoria pelas linhas de produto: nada chegou, chegou em parte ou chegou tudo.
func estadoRecebimento(itens []CompraItem) string {
	produtos, completos, algum := 0, 0, false
	for _, it := range itens {
		if it.Tipo != "produto" {
			continue
		}
		produtos++
		q, _, _, _, r := it.Numeros()
		if r.IsPositive() {
			algum = true
		}
		if r.GreaterThanOrEqual(q) {
			completos++
		}
	}
	switch {
	case produtos == 0:
		return "nao_se_aplica"
	case completos == produtos:
		return "recebida"
	case algum:
		return "em_parte"
	}
	return "pendente"
}

func (s *Service) ObterCompra(ctx context.Context, tipo string, id uuid.UUID) (Compra, error) {
	if err := perms.Require(ctx, "estoque.compras.ver"); err != nil {
		return Compra{}, err
	}
	var c Compra
	err := s.db.Tx(ctx, func(tx pgx.Tx) (err error) {
		if c, err = obterCompra(ctx, tx, id, false); err != nil {
			return err
		}
		return ocultarQuantidadesSeCega(ctx, tx, &c)
	})
	if err == nil && tipo != "" && c.Tipo != tipo {
		return Compra{}, apperr.NotFound("Compra")
	}
	return c, err
}

func (s *Service) ListarCompras(ctx context.Context, tipo string, fl FiltroCompras) (Pagina[CompraResumo], error) {
	if err := perms.Require(ctx, "estoque.compras.ver"); err != nil {
		return Pagina[CompraResumo]{}, err
	}
	page, perPage := s.paginar(ctx, fl.Page, fl.PerPage)
	out := Pagina[CompraResumo]{Items: []CompraResumo{}, Page: page, PerPage: perPage}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		loja, err := lojaDe(ctx, tx, fl.LojaID)
		if err != nil {
			return err
		}
		cs := db.NovasCondicoes("c.deleted_at IS NULL", "c.loja_id = $1", "c.tipo = $2").ComArgs(loja, tipo)
		f := apperr.Fields{} // filtro ilegível é 422: nunca descartado (a lista voltaria inteira)
		if id, ok := db.IDFiltro(f, "situacao_id", fl.SituacaoID); ok {
			cs.Add("c.situacao_id = ?", id)
		} else {
			cs.Raw("s.exibir_listagem")
		}
		if id, ok := db.IDFiltro(f, "fornecedor_id", fl.FornecedorID); ok {
			cs.Add("c.fornecedor_id = ?", id)
		}
		maps.Copy(f, cs.AddIDs(db.ColID{Col: "c.transportadora_id", ID: fl.TransportadoraID}))
		if id, ok := db.IDFiltro(f, "item_id", fl.ItemID); ok {
			cs.Add("EXISTS (SELECT 1 FROM compra_itens x WHERE x.compra_id = c.id AND x.item_id = ?)", id)
		}
		if id, ok := db.IDFiltro(f, "centro_custo_id", fl.CentroCustoID); ok {
			cs.Add("c.centro_custo_id = ?", id)
		}
		if err := f.Err(); err != nil {
			return err
		}
		if n := strings.TrimSpace(fl.NFe); n != "" {
			cs.Add("c.nfe_numero = ?", n)
		}
		if fl.Atrasadas {
			cs.Raw(compraAtrasadaSQL)
		}
		pred, err := acesso.Escopo(ctx, tx, acesso.DomCompras, acesso.OpVer)
		if err != nil {
			return err
		}
		pred.Aplicar(cs, "c")
		termos := busca.Termos(fl.Q)
		fuzzy, err := busca.Sonda(ctx, tx, "compras", "busca", termos) // achou pouco: soma os parecidos (erro de digitação)
		if err != nil {
			return err
		}
		if c, a := busca.Todas("c.busca", termos, fuzzy, false, cs.Args); c != "" {
			cs.Onde, cs.Args = append(cs.Onde, c), a
		}
		semPeriodo := " WHERE " + strings.Join(cs.Onde, " AND ")
		nSem := len(cs.Args)
		de, ate, err := fl.limites()
		if err != nil {
			return err
		}
		if de != nil {
			cs.Add("c.data_emissao >= ?", *de)
		}
		if ate != nil {
			cs.Add("c.data_emissao < ?", *ate)
		}
		w := " WHERE " + strings.Join(cs.Onde, " AND ")
		if err := tx.QueryRow(ctx, `SELECT count(*)`+compraFrom+w, cs.Args...).Scan(&out.Total); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT max(c.data_emissao)::timestamptz`+compraFrom+semPeriodo, cs.Args[:nSem]...).Scan(&out.UltimoEm); err != nil {
			return err
		}
		cega := false // YT-10
		if !perms.Has(ctx, permGerenciaCega) {
			cfg, err := lerConfig(ctx, tx)
			if err != nil {
				return err
			}
			cega = cfg.cegaNaLoja(loja)
		}
		ordemExatos, argsSel := "", cs.Args
		if fuzzy {
			var c string
			c, argsSel = busca.Todas("c.busca", termos, false, false, append([]any(nil), cs.Args...))
			ordemExatos = "(CASE WHEN " + c + " THEN 0 ELSE 1 END), "
		}
		// x:ok sql: ordemExatos é CASE montado por busca.Todas (termos em $n); janela por inteiros
		rows, err := tx.Query(ctx, `SELECT c.id, c.tipo, c.numero, c.fornecedor_id, coalesce(p.razao_social, p.nome), p.nome, c.data_emissao,
				s.id, s.nome, s.cor, s.lancamento, s.permite_edicao, c.total, coalesce(c.nfe_numero,''), l.nome, c.created_at,
				(c.tipo = 'produto' AND NOT c.estoque_lancado AND EXISTS (SELECT 1 FROM compra_itens x WHERE x.compra_id = c.id AND x.tipo = 'produto' AND x.quantidade > x.qtd_recebida)),
				app_compra_com_saldo(c.id), (SELECT prevista_em FROM compra_acompanhamento a WHERE a.compra_id = c.id), (SELECT confirmado_em FROM compra_acompanhamento a WHERE a.compra_id = c.id)`+compraFrom+w+
			fmt.Sprintf(` ORDER BY %sc.data_emissao DESC, c.numero DESC`, ordemExatos)+db.Janela{Page: page, Per: perPage}.SQL(), argsSel...)
		if err != nil {
			return err
		}
		out.Items, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (CompraResumo, error) {
			var c CompraResumo
			var d time.Time
			var total decimal.Decimal
			var aguarda bool
			var prevista, confirmado *time.Time
			var comSaldo bool
			err := r.Scan(&c.ID, &c.Tipo, &c.Numero, &c.FornecedorID, &c.FornecedorNome, &c.FornecedorFantasia, &d,
				&c.Situacao.ID, &c.Situacao.Nome, &c.Situacao.Cor, &c.Situacao.Lancamento, &c.Situacao.PermiteEdicao, &total, &c.NFeNumero, &c.LojaNome, &c.CriadoEm, &aguarda, &comSaldo, &prevista, &confirmado)
			c.DataEmissao, c.Total = d.Format("2006-01-02"), s2(total)
			c.PrevistaEm, c.ConfirmadoEm = dstr(prevista), dstr(confirmado)
			if c.PrevistaEm != "" && comSaldo { // a mesma conta do filtro, da Agenda e do sino
				c.DiasAtraso = diasAtraso(c.PrevistaEm, br.Hoje())
				c.Atrasada = c.DiasAtraso > 0
			}
			if cega && aguarda {
				c.Total, c.ValoresOcultos = "", true
			}
			return c, err
		})
		return err
	})
	return out, err
}

func (s *Service) EventosCompra(ctx context.Context, id uuid.UUID) ([]audit.Evento, error) {
	if err := perms.Require(ctx, "estoque.compras.ver"); err != nil {
		return nil, err
	}
	var out []audit.Evento
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := db.ExigirExiste(ctx, tx, "compras", id, "Compra"); err != nil {
			return err
		}
		// a trilha da compra segue o escopo da própria compra: loja sem acesso e registro de outra pessoa (PERM-06) não aparecem
		var loja uuid.UUID
		if err := tx.QueryRow(ctx, `SELECT loja_id FROM compras WHERE id = $1`, id).Scan(&loja); err != nil {
			return err
		}
		if err := perms.RequireLoja(ctx, tx, loja); err != nil {
			return err
		}
		if err := acesso.ExigirRegistro(ctx, tx, acesso.DomCompras, acesso.OpVer, id, ""); err != nil {
			return err
		}
		var err error
		out, err = audit.List(ctx, tx, "compra", id)
		if acesso.CustoOculto(ctx) { // custo-58: o total e a devolução ficam gravados na trilha
			out = audit.SemCampos(out, []string{"total", "valor", "abatido", "a_receber"})
		}
		return err
	})
	if out == nil {
		out = []audit.Evento{}
	}
	return out, err
}

// entradaDe é o que a linha lança no estoque: a quantidade em unidades de estoque (quantidade × fator da embalagem) ao custo
// de cada uma, já com o rateio de frete e impostos (OE-02). Sem rateio e com fator 1, é o subtotal ÷ quantidade de sempre.
func entradaDe(qtd, subtotal, rateio, fator decimal.Decimal, itemID uuid.UUID) movCompra {
	if !fator.IsPositive() {
		fator = decimal.NewFromInt(1)
	}
	q := qtd.Mul(fator)
	if !q.IsPositive() {
		// quantidade zero ou negativa: sem custo por unidade (dividir por zero entra em pânico no decimal)
		return movCompra{itemID: itemID, qtd: q, custo: decimal.Zero}
	}
	return movCompra{itemID: itemID, qtd: q, custo: subtotal.Add(rateio).Div(q).Round(4)}
}

// ratearDespesas reparte o frete e os impostos do cabeçalho que somam ao total da compra entre as linhas de produto e as
// marcadas como uso e consumo ou ativo imobilizado (OE-02; CT-10: o frete do bem não vai para o custo da mercadoria), por valor
// ou por peso, conforme a configuração compra_ratear (padrão: não rateia). Cada parte é arredondada em centavos e a diferença de
// arredondamento vai para a última dessas linhas, então a soma é exata. O serviço comum fica de fora. A linha marcada não tem peso:
// por peso, ela fica com a parte dela por valor e os produtos repartem o resto pelo peso.
// daNota: a compra veio de uma NF-e; o que a importação do XML já somou ao custo de cada item (xml_frete, xml_impostos)
// não é rateado de novo.
func ratearDespesas(ctx context.Context, tx pgx.Tx, linhas []linhaCompra, info map[uuid.UUID]infoItem, frete decimal.Decimal, freteSoma bool, impostos decimal.Decimal, impostosSoma, daNota bool) error {
	cfg, err := lerConfig(ctx, tx)
	if err != nil {
		return err
	}
	if cfg.CompraRatear != "valor" && cfg.CompraRatear != "peso" {
		return nil
	}
	base := decimal.Zero
	if freteSoma && !(daNota && cfg.XMLFrete) {
		base = base.Add(frete)
	}
	if impostosSoma && !(daNota && cfg.XMLImpostos) {
		base = base.Add(impostos)
	}
	if !base.IsPositive() {
		return nil
	}
	var idx []int
	for i, l := range linhas {
		if (l.tipo == "produto" || l.usoConsumo || l.ativoImobilizado) && l.qtd.IsPositive() {
			idx = append(idx, i)
		}
	}
	if len(idx) == 0 {
		return nil
	}
	var produtos []int
	porPeso := cfg.CompraRatear == "peso"
	for _, i := range idx {
		if linhas[i].tipo != "produto" {
			continue
		}
		produtos = append(produtos, i)
		if !info[linhas[i].itemID].peso.IsPositive() {
			porPeso = false // um produto sem peso no cadastro: cai para o valor
		}
	}
	repartir(linhas, idx, base, func(l linhaCompra) decimal.Decimal { return l.subtotal })
	if !porPeso || len(produtos) == 0 {
		return nil
	}
	// por peso: a linha marcada não tem peso e fica com a parte dela por valor; os produtos repartem o que sobrou pelo peso
	dosProdutos := decimal.Zero
	for _, i := range produtos {
		dosProdutos = dosProdutos.Add(linhas[i].rateio)
	}
	repartir(linhas, produtos, dosProdutos, func(l linhaCompra) decimal.Decimal { return l.qtd.Mul(l.fator).Mul(info[l.itemID].peso) })
	return nil
}

// repartir divide a base entre as linhas de idx na proporção de medida (tudo zero: pela quantidade). Cada parte é arredondada em
// centavos para baixo e a diferença vai para a última, então a soma é exata.
func repartir(linhas []linhaCompra, idx []int, base decimal.Decimal, medida func(linhaCompra) decimal.Decimal) {
	pesos := make([]decimal.Decimal, len(idx))
	total := decimal.Zero
	for k, i := range idx {
		pesos[k] = medida(linhas[i])
		total = total.Add(pesos[k])
	}
	if !total.IsPositive() { // tudo de graça: reparte pela quantidade
		total = decimal.Zero
		for k, i := range idx {
			pesos[k] = linhas[i].qtd.Mul(linhas[i].fator)
			total = total.Add(pesos[k])
		}
	}
	resto := base
	for k, i := range idx {
		parte := base.Mul(pesos[k]).Div(total).Truncate(2)
		if k == len(idx)-1 {
			parte = resto
		}
		linhas[i].rateio = parte
		resto = resto.Sub(parte)
	}
}

// mesmosValores diz se a alteração não mexe em nada do que decide o rateio: os itens, quantidades, custos, descontos e fatores das
// linhas, o frete, os impostos, se eles somam ao total e se a compra veio de NF-e.
func mesmosValores(antes Compra, linhas []linhaCompra, frete decimal.Decimal, freteSoma bool, impostos decimal.Decimal, impostosSoma, daNota bool) bool {
	igual := func(gravado string, d decimal.Decimal) bool {
		g, ok := num.Texto(gravado)
		return ok && g.Equal(d)
	}
	if len(antes.Itens) != len(linhas) || !igual(antes.Frete, frete) || !igual(antes.Impostos, impostos) ||
		antes.FreteSoma != freteSoma || antes.ImpostosSoma != impostosSoma || (antes.NFeChave != "") != daNota {
		return false
	}
	for i, g := range antes.Itens {
		l := linhas[i]
		if g.ItemID != l.itemID || !igual(g.Quantidade, l.qtd) || !igual(g.CustoUnit, l.custo) || !igual(g.Desconto, l.desc) || !igual(g.Fator, l.fator) {
			return false
		}
	}
	return true
}

// manterRateioSemMarcas (CT-10): a compra gravada quando a linha de uso e consumo não levava frete guarda o rateio dela. Se o gravado é
// o que a conta sem as marcas ainda dá (nada mudou, nem o critério da empresa), salvar de novo não muda o custo nem refaz o estoque.
// Sem linha marcada as duas contas são a mesma e nada muda.
func manterRateioSemMarcas(antes Compra, linhas []linhaCompra, ratear func([]linhaCompra) error) error {
	if !slices.ContainsFunc(linhas, func(l linhaCompra) bool { return l.usoConsumo || l.ativoImobilizado }) {
		return nil
	}
	semMarcas := slices.Clone(linhas)
	for i := range semMarcas {
		semMarcas[i].usoConsumo, semMarcas[i].ativoImobilizado, semMarcas[i].rateio = false, false, decimal.Zero
	}
	if err := ratear(semMarcas); err != nil {
		return err
	}
	for i, g := range antes.Itens {
		if s2(semMarcas[i].rateio) != g.Rateio {
			return nil
		}
	}
	for i := range linhas {
		linhas[i].rateio = semMarcas[i].rateio
	}
	return nil
}

// ocultarQuantidadesSeCega (YT-10): em loja com conferência cega, a compra que ainda espera mercadoria não mostra as quantidades a quem
// recebe. Quem tem estoque.auxiliares.editar (gerência, a mesma permissão que liga a opção) continua vendo tudo. Só a leitura pública
// esconde: o recebimento e a edição usam obterCompra direto.
func ocultarQuantidadesSeCega(ctx context.Context, tx pgx.Tx, c *Compra) error {
	oculta, err := compraCegaOculta(ctx, tx, *c)
	if err != nil || !oculta {
		return err
	}
	c.QuantidadesOcultas = true
	for i := range c.Itens {
		if c.Itens[i].Tipo != "produto" {
			continue
		}
		c.Itens[i].Quantidade, c.Itens[i].Recebida, c.Itens[i].Pendente, c.Itens[i].Subtotal, c.Itens[i].Rateio = "", "", "", "", ""
		c.Itens[i].CustoUnit, c.Itens[i].Desconto = "", ""
	}
	// valores que revelam o total (e, com o custo, a quantidade)
	c.Frete, c.Impostos, c.Desconto, c.TotalItens, c.Total = "", "", "", "", ""
	c.AntecipacaoParcial = nil // a base revela o total
	for i := range c.Parcelas {
		c.Parcelas[i].Valor, c.Parcelas[i].DescontoPct, c.Parcelas[i].DescontoAte = "", nil, nil
	}
	return nil
}

// Numeros lê os valores persistidos do item. O fator padrão depende da operação.
func (it CompraItem) Numeros() (quantidade, subtotal, rateio, fator, recebida decimal.Decimal) {
	return num.DecEstritoOuZero(it.Quantidade), num.DecEstritoOuZero(it.Subtotal), num.DecEstritoOuZero(it.Rateio), num.DecEstritoOuZero(it.Fator), num.DecEstritoOuZero(it.Recebida)
}

// ValorCompra é o total que a compra proposta lança (itens menos o desconto da linha, mais frete e impostos que somam, menos o desconto da
// compra), calculado pelo servidor a partir dos argumentos da proposta, para o perfil de IA conferir o teto de proposta. Não grava nada.
func ValorCompra(ctx context.Context, tx pgx.Tx, raw json.RawMessage) (decimal.Decimal, error) {
	var env struct {
		Compra CompraInput `json:"compra"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		return decimal.Zero, apperr.InvalidMsg("Compra inválida.")
	}
	in, f := env.Compra, apperr.Fields{}
	bruto := decimal.Zero
	var cadastro map[uuid.UUID]decimal.Decimal // custo-58: linha em branco de quem não vê o custo vale o custo do cadastro
	if acesso.CustoOculto(ctx) {
		ids := make([]uuid.UUID, len(in.Itens))
		for i, it := range in.Itens {
			ids[i] = it.ItemID
		}
		var err error
		if cadastro, err = custosDoCadastro(ctx, tx, ids); err != nil {
			return decimal.Zero, err
		}
	}
	for _, it := range in.Itens {
		custo := num.Dec(f, "itens", it.CustoUnit)
		if strings.TrimSpace(it.CustoUnit) == "" {
			custo = cadastro[it.ItemID] // sem a restrição o mapa é nulo: zero, como sempre
		}
		linha := num.Dec(f, "itens", it.Quantidade).Abs().Mul(custo.Abs()).Sub(num.Dec(f, "itens", it.Desconto).Abs())
		bruto = bruto.Add(linha)
	}
	total := bruto
	if in.FreteSoma == nil || *in.FreteSoma {
		total = total.Add(num.Dec(f, "frete", in.Frete).Abs())
	}
	if in.ImpostosSoma {
		total = total.Add(num.Dec(f, "impostos", in.Impostos).Abs())
	}
	desc := num.Dec(f, "desconto", in.Desconto).Abs()
	if in.DescontoTipo == "percentual" {
		desc = bruto.Mul(desc).Div(decimal.NewFromInt(100))
	}
	if err := f.Err(); err != nil {
		return decimal.Zero, err
	}
	return decimal.Max(total.Sub(desc), decimal.Zero), nil
}
