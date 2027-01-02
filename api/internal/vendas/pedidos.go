package vendas

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sort"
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
	"nitrous/api/internal/financeiro"
	"nitrous/api/internal/flex"
	"nitrous/api/internal/itens"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/acesso/consumo"
	"nitrous/api/internal/platform/anexo"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/edicao"
	"nitrous/api/internal/platform/endereco"
	"nitrous/api/internal/platform/idempotencia"
	"nitrous/api/internal/platform/linkpublico"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/ordem"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/situacoes"
	"nitrous/api/internal/platform/texto"
)

// ---------- Tipos ----------

type PedidoItemInput struct {
	ItemID       uuid.UUID          `json:"item_id" doc:"Produto (ou a variação escolhida) ou serviço"`
	Detalhes     string             `json:"detalhes,omitempty" required:"false" maxLength:"500" jsonschema:"detalhe ou variação da linha, texto livre (até 500 caracteres)"`
	Quantidade   string             `json:"quantidade" jsonschema:"quantidade vendida, texto decimal (vírgula também é aceita; até 4 casas)"`
	TabelaID     *uuid.UUID         `json:"tabela_id,omitempty" required:"false" doc:"Valor de venda (tabela de preço) usado na linha. Vazio: tabela padrão"`
	ValorUnit    string             `json:"valor_unit,omitempty" required:"false" doc:"Vazio: preço do item na tabela"`
	Desconto     string             `json:"desconto,omitempty" required:"false" jsonschema:"desconto da linha, texto decimal; em reais ou em %, conforme desconto_tipo (vírgula também é aceita; no máximo 2 casas)"`
	DescontoTipo string             `json:"desconto_tipo,omitempty" required:"false" enum:"valor,percentual," jsonschema:"Unidade do desconto. Valores: valor (reais), percentual (%); vazio: valor"`
	EmbalagemID  *uuid.UUID         `json:"embalagem_id,omitempty" required:"false" doc:"OE-10: embalagem do produto em que a linha é vendida (caixa, fardo). Com ela, quantidade e valor_unit são da embalagem (2 fardos a R$ 20,50) e o estoque baixa quantidade × fator, na unidade base. Sem preço digitado vale o preço da embalagem, ou o da unidade × fator"`
	PrecoOrigem  string             `json:"preco_origem,omitempty" required:"false" doc:"OE-24: «manual» marca o preço como definido pelo usuário: as regras de preço nunca o recalculam (nem ao mudar a quantidade, o cliente ou a tabela). Outro texto é ignorado: a origem é calculada pelo servidor"`
	Lotes        []LoteEscolhaInput `json:"lotes,omitempty" maxItems:"200" required:"false" doc:"OE-26: lotes escolhidos para a linha (produto que controla lote); a soma é a quantidade. Vazio: o sistema escolhe pelo FEFO ou FIFO do produto"`
	Opcional     bool               `json:"opcional,omitempty" required:"false" doc:"ORC-03: linha opcional do orçamento. É exibida ao cliente, mas só é incluída no total quando ele a aceita no link público (ou quando opcional_aceito é true). Aplica-se apenas a orçamento"`
	// OpcionalAceito é a escolha do cliente na linha opcional; vazio (ou falso) = a linha ainda fica fora do total.
	OpcionalAceito *bool `json:"opcional_aceito,omitempty" required:"false" doc:"ORC-03: a linha opcional foi aceita (incluída no total). O cliente marca no link público; aqui o vendedor registra o aceite acordado fora do link"`

	Fator string `json:"fator,omitempty" required:"false" doc:"Unidades base por embalagem com que a linha foi montada, apenas em linha de embalagem. Vazio: a linha que continua na mesma embalagem num orçamento ou venda já salvos mantém o fator dela (mesmo que o cadastro tenha mudado) e a nova linha usa o fator atual. Se informado, é aceito o de uma linha salva da mesma embalagem ou o atual; outro é recusado. Para selecionar a embalagem novamente, informe o atual. Sem embalagem_id, mantém a linha cuja embalagem foi removida do cadastro" jsonschema:"unidades por embalagem da linha; vazio mantém o gravado na linha que continua na mesma embalagem (linha nova: o atual); para usar o fator atual do cadastro, informe o fator atual"`
}

// LoteEscolhaInput é um lote escolhido para a linha de uma venda (OE-26).
type LoteEscolhaInput struct {
	LoteID     uuid.UUID `json:"lote_id" doc:"Lote do produto (GET /lotes-estoque/sugestao)"`
	Quantidade string    `json:"quantidade" jsonschema:"quantidade tirada deste lote, texto decimal (vírgula também é aceita; até 4 casas)"`
}

// LoteEscolhido é um lote da linha de uma venda: o escolhido ou, na venda que já baixou, o que a baixa usou (OE-26).
type LoteEscolhido struct {
	LoteID     uuid.UUID `json:"lote_id"`
	Codigo     string    `json:"codigo"`
	Validade   string    `json:"validade"`
	Quantidade string    `json:"quantidade"`
	Escolhido  bool      `json:"escolhido" doc:"Verdadeiro quando foi escolhido na linha; falso quando é o que a baixa automática usou"`
}

type ParcelaPedidoInput struct {
	Vencimento string     `json:"vencimento" doc:"AAAA-MM-DD"`
	Valor      string     `json:"valor" jsonschema:"valor da parcela em reais, texto decimal, ex.: 150.00 (vírgula também é aceita; no máximo 2 casas)"`
	FormaID    *uuid.UUID `json:"forma_id,omitempty" required:"false" jsonschema:"id (uuid) da forma de pagamento da parcela (vazio: a do pedido)"`
	Observacao string     `json:"observacao,omitempty" required:"false" maxLength:"200" jsonschema:"observação da parcela (até 200 caracteres)"`
	ValeCodigo string     `json:"vale_codigo,omitempty" required:"false" maxLength:"30" doc:"Código do vale-compra, quando a forma de pagamento é a modalidade Vale-compra (a venda gasta o saldo do vale)"`
	// Plano de contas da conta a receber desta parcela.
	PlanoContaID *uuid.UUID `json:"plano_conta_id,omitempty" required:"false" doc:"Conta do plano (último nível, de recebimento) em que a parcela é lançada no financeiro. Vazio: «Vendas de produtos»" jsonschema:"id (uuid) da conta do plano (de recebimento, último nível) em que esta parcela é lançada no financeiro; vazio: Vendas de produtos"`
	DescontoPct  string     `json:"desconto_pct,omitempty" required:"false" doc:"OE-11: desconto por antecipação desta parcela, em % (vem da condição de pagamento; a baixa do recebimento sugere o desconto). Informado junto com desconto_ate"`
	DescontoAte  string     `json:"desconto_ate,omitempty" required:"false" doc:"OE-11: último dia para pagar a parcela com desconto (AAAA-MM-DD, até o vencimento)"`
}

type EnderecoEntrega struct {
	CEP         string `json:"cep,omitempty" required:"false" jsonschema:"CEP, só números ou com hífen" sensivel:"contato"`
	Logradouro  string `json:"logradouro,omitempty" required:"false" maxLength:"120" jsonschema:"rua, avenida ou similar" sensivel:"contato"`
	Numero      string `json:"numero,omitempty" required:"false" maxLength:"20" jsonschema:"número do endereço" sensivel:"contato"`
	Complemento string `json:"complemento,omitempty" required:"false" maxLength:"60" jsonschema:"complemento (sala, bloco, apto)" sensivel:"contato"`
	Bairro      string `json:"bairro,omitempty" required:"false" maxLength:"120" jsonschema:"bairro"`
	Cidade      string `json:"cidade,omitempty" required:"false" maxLength:"120" jsonschema:"nome da cidade"`
	UF          string `json:"uf,omitempty" required:"false" jsonschema:"sigla do estado (2 letras), ex.: SP"`
}

type PedidoEdicao struct {
	PedidoInput
	edicao.Precondicao
}

type PedidoInput struct {
	OfflineID           *uuid.UUID           `json:"offline_id,omitempty" required:"false" doc:"Identificador do rascunho sincronizado pelo vendedor em campo. Repetir o mesmo identificador não cria outro pedido: volta o que já existe"`
	OfflineConteudo     string               `json:"offline_conteudo,omitempty" required:"false" maxLength:"200000" doc:"Campos editáveis pelo vendedor no rascunho, conforme descritos pelo aparelho; o sistema armazena apenas o resumo, para identificar se um novo envio do mesmo offline_id é idêntico"`
	CampanhaROIID       *string              `json:"campanha_roi_id,omitempty" doc:"Campanha escolhida no pedido. Omitido mantém o vínculo na edição; vazio remove."`
	RecalcularPrecos    bool                 `json:"recalcular_precos,omitempty" required:"false" doc:"OE-24: na edição, recalcula o preço de todas as linhas pelas regras da tabela (vigência, quantidade mínima), mesmo com valor_unit preenchido. Sem isto, a edição nunca altera o preço do que já estava salvo" jsonschema:"OE-24: na edição, recalcula o preço de todas as linhas pelas regras da tabela (vigência, quantidade mínima), mesmo com valor_unit preenchido. Sem isto, a edição nunca altera o preço do que já estava salvo"`
	Numero              *int64               `json:"numero,omitempty" required:"false" doc:"Vazio: próximo número da loja"`
	Tipo                string               `json:"tipo,omitempty" required:"false" enum:"produto,servico," doc:"Venda de produtos (padrão) ou de serviços: altera a ordem das seções e a lista" jsonschema:"Valores: produto (padrão) ou servico. Altera a ordem das seções e a lista"`
	ClienteID           *uuid.UUID           `json:"cliente_id,omitempty" required:"false" jsonschema:"id (uuid) do cliente"`
	VendedorID          *uuid.UUID           `json:"vendedor_id,omitempty" required:"false" doc:"Funcionário. Vazio: sem vendedor"`
	SituacaoID          *uuid.UUID           `json:"situacao_id,omitempty" required:"false" doc:"Situação da etapa atual. Vazio: padrão (no novo) ou mantém (na edição)"`
	CanalID             *uuid.UUID           `json:"canal_id,omitempty" required:"false" doc:"Vazio: canal padrão"`
	CentroCustoID       *uuid.UUID           `json:"centro_custo_id,omitempty" required:"false" jsonschema:"id (uuid) do centro de custo; vazio: nenhum"`
	Data                string               `json:"data" doc:"Data do orçamento ou da venda (AAAA-MM-DD)"`
	Validade            string               `json:"validade,omitempty" required:"false" maxLength:"60" doc:"Apenas orçamento. Ex.: 10 dias"`
	ValidadeAte         *string              `json:"validade_ate,omitempty" required:"false" doc:"Apenas orçamento: validade em data (AAAA-MM-DD). Omitido na edição mantém a atual; vazio remove. Omitido ou vazio no orçamento novo = a data do orçamento mais os dias padrão da configuração, se houver"`
	PrazoEntrega        string               `json:"prazo_entrega,omitempty" required:"false" doc:"AAAA-MM-DD"`
	AosCuidados         string               `json:"aos_cuidados,omitempty" required:"false" maxLength:"120" jsonschema:"aos cuidados do destinatário, opcional"`
	Introducao          string               `json:"introducao,omitempty" required:"false" maxLength:"4000" doc:"Apenas orçamento: abre a proposta"`
	TransportadoraID    *uuid.UUID           `json:"transportadora_id,omitempty" required:"false" jsonschema:"id (uuid) da transportadora; vazio: sem transportadora"`
	Frete               string               `json:"frete,omitempty" required:"false" jsonschema:"frete cobrado, em reais, texto decimal, ex.: 12.50 (vírgula também é aceita; no máximo 2 casas). Repassado, fora da receita"`
	EnderecoEntrega     *EnderecoEntrega     `json:"endereco_entrega,omitempty" required:"false" jsonschema:"endereço de entrega, em texto"`
	EntregaNaNFe        bool                 `json:"entrega_na_nfe,omitempty" required:"false" doc:"X-39b: informar o endereço de entrega como local de entrega da NF-e gerada desta venda (grupo entrega; documento e IE do cliente). Padrão: não. Exige endereço de entrega completo (CEP, logradouro, número, bairro, cidade, UF); aplica-se apenas à NF-e, nunca à NFC-e" jsonschema:"X-39b: informar o endereço de entrega como local de entrega da NF-e gerada desta venda (grupo entrega, com o documento e a IE do cliente). Padrão: não. Exige endereço de entrega completo (CEP, logradouro, número, bairro, cidade, UF)"`
	Desconto            string               `json:"desconto,omitempty" required:"false" jsonschema:"desconto em reais ou percentual, conforme desconto_tipo, ex.: 10 (vírgula também é aceita; no máximo 2 casas)"`
	DescontoTipo        string               `json:"desconto_tipo,omitempty" required:"false" enum:"valor,percentual," jsonschema:"valor (em reais, padrão) ou percentual"`
	ExibirTotal         *bool                `json:"exibir_total,omitempty" required:"false" doc:"Exibir valor total na impressão (padrão: sim)"`
	Itens               []PedidoItemInput    `json:"itens" minItems:"1" maxItems:"1000" jsonschema:"itens do documento: produto ou serviço, com quantidade e valor"`
	Condicao            string               `json:"condicao,omitempty" required:"false" enum:"sem,avista,parcelado," doc:"sem = não gerar condições de pagamento" jsonschema:"Valores: sem (não gera condições de pagamento), avista ou parcelado"`
	CondicaoPagamentoID *uuid.UUID           `json:"condicao_pagamento_id,omitempty" required:"false" doc:"OE-11: condição de pagamento cadastrada (30/60/90, entrada + parcelas…). Sem parcelas informadas, o sistema gera as parcelas pela condição, com o total e a data do documento (os centavos restantes são somados à última). Com parcelas informadas, elas são usadas como informadas. Vazio: sem condição, com parcelas iguais" jsonschema:"condição de pagamento cadastrada (30/60/90, entrada + parcelas…). Sem parcelas informadas, o sistema gera as parcelas pela condição, com o total e a data do documento (o resto de centavos vai"`
	Parcelas            []ParcelaPedidoInput `json:"parcelas,omitempty" maxItems:"120" required:"false" doc:"Vazio no à vista = uma parcela no dia"`
	Observacoes         string               `json:"observacoes,omitempty" required:"false" maxLength:"4000" doc:"Exibido na impressão"`
	ObservacoesInternas string               `json:"observacoes_internas,omitempty" required:"false" maxLength:"4000" jsonschema:"observações internas, não saem na impressão"`
	CamposExtras        map[string]any       `json:"campos_extras,omitempty" required:"false" jsonschema:"campos extras do documento (chave e valor)" doc:"Campos extras (id do campo → valor). Em campo numérico, número JSON vale o que é; texto é lido em pt-BR: «1.000» é mil e «1,5» um e meio"`
	CodigoGerente       string               `json:"codigo_gerente,omitempty" required:"false" writeOnly:"true" doc:"Autoriza desconto acima do limite do vendedor"`
	CupomCodigo         *string              `json:"cupom_codigo,omitempty" required:"false" maxLength:"30" doc:"OE-22: cupom de desconto. Na edição, omitir mantém o cupom do pedido; texto vazio remove o cupom. A promoção vigente e o cupom são calculados pelo servidor e rateados nas linhas (campos desconto_promocao e desconto_cupom); clientes que não conhecem estes campos continuam funcionando" jsonschema:"OE-22: cupom de desconto. Na edição, omitir mantém o cupom do pedido; texto vazio remove o cupom. A promoção vigente e o cupom são calculados pelo servidor e rateados nas linhas (campos desconto_promocao e desconto_cupom); clientes que não conhecem estes campos continuam funcionando"`
	versao              *time.Time
	semRegras           bool           // REG-01: cópia de pedido já válido (duplicar, agrupar) não reavalia as regras do vendedor
	Confirmado          time.Time      `json:"-"` // VU-30: quando o vendedor confirmou no app de campo (cabeçalho X-Confirmado-Em); só serve para achar a visita
	conteudo            string         // campo-54: o resumo do que chegou com o offline_id (conteudoDoEnvio), para gravar no pedido
	extrasDaOrigem      map[string]any // cópia de outro pedido: os campos extras que ele já tinha gravados (não se releem)
	parcelasDaOrigem    bool           // cópia: as parcelas vêm do original e se ajustam ao total da cópia
	caixas              []PedidoItem   // fator-61b: linhas de outro documento (ou de uma revisão) cuja caixa gravada também vale
	precoDeHoje         map[int]bool   // fator-61b: linhas que a cópia precificou de novo (a caixa mudou): as regras do vendedor valem para elas
	doVendedor          bool           // CEL-05: conferência do app de campo (o envio dele se reconhece pelo offline_id)
	soTotal             bool           // CEL-05: conferência da venda do app de campo, feita antes das parcelas; nada é gravado
	importado           bool           // V-02b: só o importador de planilha liga (importar.go); o documento é histórico e não lança estoque nem financeiro
}

type SituacaoPedidoResumo struct {
	ID              uuid.UUID  `json:"id"`
	Nome            string     `json:"nome"`
	Cor             string     `json:"cor"`
	PermiteEdicao   bool       `json:"permite_edicao"`
	LancaEstoque    bool       `json:"lanca_estoque"`
	LancaFinanceiro bool       `json:"lanca_financeiro"`
	ExibirLink      bool       `json:"exibir_link"`
	SugereVendaID   *uuid.UUID `json:"sugere_venda_id"`
	Cancela         bool       `json:"cancela" doc:"Marca explícita: entrar nesta situação cancela a venda (devolve estoque, cupom e reserva)"`
}

// situacaoCancela diz se a situação cancela a venda. É a única fonte da regra: nenhuma comparação por nome («Cancelada»).
func situacaoCancela(s interface{ marcaCancela() bool }) bool { return s.marcaCancela() }

// cupomEsgotado diz se o erro de itens.ConsumirCupom é o de cupom sem usos (pelo código da regra, não pela frase: ROB-54).
func cupomEsgotado(err error) bool {
	e, ok := apperr.As(err)
	return ok && e.Code == apperr.CodigoCupomEsgotado
}

func (s SituacaoPedidoResumo) marcaCancela() bool { return s.Cancela }
func (s SituacaoPedido) marcaCancela() bool       { return s.Cancela }

type PedidoItem struct {
	estoqueBaixado   []mov
	lotesEscolhidos  []movimento.LoteQtd // OE-26: o que o usuário escolheu na linha
	ItemID           uuid.UUID           `json:"item_id"`
	PaiID            *uuid.UUID          `json:"pai_id" doc:"Produto pai, quando a linha é uma variação"`
	FotoID           *uuid.UUID          `json:"foto_id,omitempty" doc:"Foto principal do produto (GET /campo/foto/{id})"`
	Variacao         string              `json:"variacao"`
	Tipo             string              `json:"tipo" enum:"produto,servico"`
	Codigo           string              `json:"codigo"`
	Nome             string              `json:"nome"`
	NCM              string              `json:"ncm"`
	Detalhes         string              `json:"detalhes"`
	Quantidade       string              `json:"quantidade"`
	Unidade          string              `json:"unidade"`
	TabelaID         *uuid.UUID          `json:"tabela_id"`
	TabelaNome       string              `json:"tabela_nome"`
	ValorUnit        string              `json:"valor_unit"`
	PrecoOrigem      string              `json:"preco_origem" doc:"OE-24: origem do preço (ex.: «Tabela Atacado · a partir de 12 un»); vazio: preço digitado ou da tabela, sem regra"`
	Desconto         string              `json:"desconto"`
	DescontoTipo     string              `json:"desconto_tipo"`
	PromocaoID       *uuid.UUID          `json:"promocao_id" doc:"OE-22: promoção que deu o desconto promocional da linha (a promoção pode ter sido excluída depois)"`
	PromocaoOrigem   string              `json:"promocao_origem" doc:"OE-22: texto da promoção aplicada (ex.: «Promoção Semana do Arroz · 20%»); vazio: sem promoção"`
	DescontoPromocao string              `json:"desconto_promocao" doc:"OE-22: desconto promocional da linha em R$, separado do desconto manual (já está no subtotal)"`
	DescontoCupom    string              `json:"desconto_cupom" doc:"OE-22: parte do cupom rateada nesta linha em R$ (já está no subtotal)"`
	Subtotal         string              `json:"subtotal" doc:"Valor × quantidade − desconto manual − desconto promocional − cupom"`
	CustoUnit        string              `json:"custo_unit" doc:"Vazio para quem não tem relatorios.custos.ver" sensivel:"custo"`
	CustoTotal       string              `json:"custo_total" sensivel:"custo"`
	Lucro            string              `json:"lucro" sensivel:"custo"`
	MargemPct        string              `json:"margem_pct" sensivel:"custo"`
	AbaixoCusto      bool                `json:"abaixo_custo" doc:"Valor recebido abaixo do custo (apenas com relatorios.custos.ver)"`
	ControlaLote     bool                `json:"controla_lote" doc:"OE-26: o produto controla lote e validade"`
	Lotes            []LoteEscolhido     `json:"lotes" doc:"OE-26: lotes da linha (escolhidos, ou os que a baixa usou)"`
	Opcional         bool                `json:"opcional" doc:"ORC-03: linha opcional do orçamento (incluída no total apenas quando aceita)"`
	OpcionalAceito   *bool               `json:"opcional_aceito" doc:"ORC-03: escolha do cliente na linha opcional; vazio: ainda não escolheu (fora do total)"`
	GarantiaAte      string              `json:"garantia_ate" doc:"GAR-01: fim da garantia (AAAA-MM-DD), salvo na venda com o prazo do dia da compra; vazio: sem garantia"`
	garantiaAte      *time.Time
	// OE-10: a linha foi digitada numa embalagem. `quantidade` e `valor_unit` seguem na unidade base (o que o estoque, a nota e as
	// devoluções usam); estes campos guardam o que foi digitado.
	EmbalagemID         *uuid.UUID `json:"embalagem_id" doc:"OE-10: embalagem em que a linha foi digitada; vazio: unidade base"`
	EmbalagemSigla      string     `json:"embalagem_sigla"`
	EmbalagemFator      string     `json:"embalagem_fator" doc:"Unidades base por embalagem (vazio quando a linha não é de embalagem)"`
	EmbalagemQuantidade string     `json:"embalagem_quantidade" doc:"Quantidade digitada, em embalagens"`
	EmbalagemValor      string     `json:"embalagem_valor" doc:"Valor digitado de cada embalagem"`
}

type ParcelaPedido struct {
	Numero      int        `json:"numero"`
	Vencimento  string     `json:"vencimento"`
	Valor       string     `json:"valor"`
	FormaID     *uuid.UUID `json:"forma_id"`
	FormaNome   string     `json:"forma_nome"`
	Observacao  string     `json:"observacao"`
	ValeCodigo  string     `json:"vale_codigo" doc:"Vale-compra usado nesta parcela"`
	DescontoPct *string    `json:"desconto_pct,omitempty" doc:"OE-11: desconto por antecipação desta parcela, em %"`
	DescontoAte *string    `json:"desconto_ate,omitempty" doc:"OE-11: último dia para pagar com desconto"`
	// Vazios quando a parcela usa o plano padrão (e na impressão e no link do cliente).
	PlanoContaID   *uuid.UUID `json:"plano_conta_id,omitempty" doc:"Conta do plano desta parcela; vazio: «Vendas de produtos»"`
	PlanoContaNome string     `json:"plano_conta_nome,omitempty" doc:"Código e nome da conta do plano desta parcela"`
}

type Pedido struct {
	CampanhaROIID       *uuid.UUID            `json:"campanha_roi_id,omitempty"`
	CampanhaROINome     string                `json:"campanha_roi_nome,omitempty"`
	EntregaNaNFe        bool                  `json:"entrega_na_nfe" doc:"X-39b: a NF-e gerada desta venda leva o endereço de entrega como local de entrega (grupo entrega, com o documento e a IE do cliente)"`
	ID                  uuid.UUID             `json:"id"`
	Etapa               string                `json:"etapa" enum:"orcamento,venda"`
	Tipo                string                `json:"tipo" enum:"produto,servico"`
	NumeroOrcamento     *int64                `json:"numero_orcamento"`
	NumeroVenda         *int64                `json:"numero_venda"`
	LojaID              uuid.UUID             `json:"loja_id"`
	LojaNome            string                `json:"loja_nome"`
	Situacao            SituacaoPedidoResumo  `json:"situacao" doc:"Situação da etapa atual"`
	SituacaoOrcamento   *SituacaoPedidoResumo `json:"situacao_orcamento"`
	SituacaoVenda       *SituacaoPedidoResumo `json:"situacao_venda"`
	ClienteID           *uuid.UUID            `json:"cliente_id"`
	ClienteNome         string                `json:"cliente_nome"`
	ClienteFantasia     string                `json:"cliente_fantasia"`
	ClienteDocumento    string                `json:"cliente_documento" sensivel:"pessoal"`
	ClienteEmail        string                `json:"cliente_email" sensivel:"contato"`
	ClienteTelefone     string                `json:"cliente_telefone" sensivel:"contato"`
	VendedorID          *uuid.UUID            `json:"vendedor_id"`
	VendedorNome        string                `json:"vendedor_nome"`
	CanalID             *uuid.UUID            `json:"canal_id"`
	CanalNome           string                `json:"canal_nome"`
	CentroCustoID       *uuid.UUID            `json:"centro_custo_id"`
	CentroCustoNome     string                `json:"centro_custo_nome"`
	DataOrcamento       string                `json:"data_orcamento"`
	DataVenda           string                `json:"data_venda"`
	Validade            string                `json:"validade"`
	ValidadeAte         string                `json:"validade_ate" doc:"Validade em data (OE-04); vazio: sem data"`
	VenceEmDias         *int                  `json:"vence_em_dias" doc:"Dias até a validade do orçamento (negativo = vencido); nulo sem data ou após a conversão em venda"`
	Vencido             bool                  `json:"vencido" doc:"Orçamento com a validade em data já vencida. A situação não é alterada automaticamente"`
	MotivoPerdaID       *uuid.UUID            `json:"motivo_perda_id"`
	MotivoPerda         string                `json:"motivo_perda"`
	Liberacoes          []PedidoLiberacao     `json:"liberacoes" doc:"GER-01: responsável pela liberação (gerente que autorizou desconto, regra do vendedor ou alçada neste pedido); apenas liberações novas"`
	AvisosCadastro      []AvisoCadastro       `json:"avisos_cadastro" doc:"OE-05: avisos de venda do cliente e dos produtos deste documento (apenas informativos)"`
	AvisoDuplicado      string                `json:"aviso_duplicado,omitempty" required:"false" doc:"Apenas na resposta de um salvamento: já existe um rascunho do mesmo cliente com os mesmos produtos"`
	PrazoEntrega        string                `json:"prazo_entrega"`
	AosCuidados         string                `json:"aos_cuidados"`
	Introducao          string                `json:"introducao"`
	TransportadoraID    *uuid.UUID            `json:"transportadora_id"`
	TransportadoraNome  string                `json:"transportadora_nome"`
	Frete               string                `json:"frete"`
	EnderecoEntrega     *EnderecoEntrega      `json:"endereco_entrega"`
	Desconto            string                `json:"desconto"`
	DescontoTipo        string                `json:"desconto_tipo"`
	DescontoValor       string                `json:"desconto_valor"`
	CupomID             *uuid.UUID            `json:"cupom_id" doc:"OE-22: cupom usado no pedido"`
	CupomCodigo         string                `json:"cupom_codigo"`
	DescontoPromocoes   string                `json:"desconto_promocoes" doc:"OE-22: soma do desconto promocional das linhas (já está nos totais)"`
	DescontoCupom       string                `json:"desconto_cupom" doc:"OE-22: soma do cupom rateado nas linhas (já está nos totais)"`
	PromoVersao         int                   `json:"promo_versao" doc:"OE-22: versão do cálculo de promoções usada ao salvar (0 = pedido anterior às promoções, nunca recalculado automaticamente)"`
	TotalProdutos       string                `json:"total_produtos"`
	TotalServicos       string                `json:"total_servicos"`
	Total               string                `json:"total"`
	CustoTotal          string                `json:"custo_total" doc:"Vazio para quem não tem relatorios.custos.ver" sensivel:"custo"`
	CustoVisivel        bool                  `json:"custo_visivel" doc:"Falso: o usuário não vê custo, lucro e margem (relatorios.custos.ver)"`
	Lucro               string                `json:"lucro" doc:"Valor recebido (depois dos descontos, sem frete) menos o custo. Apenas com relatorios.custos.ver" sensivel:"custo"`
	MargemPct           string                `json:"margem_pct" doc:"Lucro ÷ valor recebido, em %. Apenas com relatorios.custos.ver" sensivel:"custo"`
	ItensSemCusto       int                   `json:"itens_sem_custo" doc:"Linhas sem custo cadastrado: não entram no lucro e na margem"`
	Flex                *flex.FlexEfeito      `json:"flex,omitempty" required:"false" doc:"Apenas na resposta de um salvamento com o saldo flex ativado: o que este pedido gera e consome do saldo do vendedor"`
	AvisoAbaixoCusto    string                `json:"aviso_abaixo_custo,omitempty" required:"false" doc:"Apenas na resposta de um salvamento: linhas vendidas abaixo do custo (a regra da empresa é só avisar)"`
	AvisoAprovacao      string                `json:"aviso_aprovacao,omitempty" required:"false" doc:"PERM-09, apenas na resposta do salvamento de orçamento: o que excede os limites do usuário e exigirá aprovação para ser convertido em venda"`
	AvisoPromocao       string                `json:"aviso_promocao,omitempty" required:"false" doc:"OE-22, apenas na resposta de um salvamento: as parcelas enviadas somavam o total sem a promoção e foram ajustadas ao desconto promocional"`
	ExibirTotal         bool                  `json:"exibir_total"`
	Condicao            string                `json:"condicao" enum:"sem,avista,parcelado"`
	Itens               []PedidoItem          `json:"itens"`
	CondicaoPagamentoID *uuid.UUID            `json:"condicao_pagamento_id" doc:"OE-11: condição de pagamento que gerou as parcelas (vazio: nenhuma)"`
	Parcelas            []ParcelaPedido       `json:"parcelas"`
	Observacoes         string                `json:"observacoes"`
	ObservacoesInternas string                `json:"observacoes_internas"`
	CamposExtras        map[string]any        `json:"campos_extras"`
	Token               string                `json:"token"`
	linkLinha           *uuid.UUID            // linha de links_publicos com o token cifrado (LINK-01)
	linkCifrado         []byte
	Link                string        `json:"link" doc:"Link da proposta (orçamento) ou de cobrança (venda)"`
	AvisoReserva        string        `json:"aviso_reserva,omitempty" required:"false" doc:"OE-32: apenas na resposta de um salvamento: produtos reservados além do estoque (a reserva nunca bloqueia)"`
	AvisoFiscal         string        `json:"aviso_fiscal,omitempty" required:"false" doc:"Apenas na resposta de uma ação: o que a automação de nota fiscal da situação não pôde fazer (a venda foi mantida)"`
	EstoqueLancado      bool          `json:"estoque_lancado"`
	AvisoPrecoHoje      string        `json:"aviso_preco_hoje,omitempty" required:"false" doc:"Apenas na resposta de «Gerar cópia»: linhas que usam o preço atual porque o fator da caixa foi alterado no cadastro"`
	AvisoLimite         string        `json:"aviso_limite" doc:"Venda que lançou no financeiro e passou do limite de crédito de um cliente que pode exceder"`
	Travado             bool          `json:"travado" doc:"Itens, transporte, total e pagamento não podem ser alterados nesta situação"`
	CopiaDe             *uuid.UUID    `json:"copia_de"`
	ConvertidoEm        *time.Time    `json:"convertido_em"`
	ComissaoPct         string        `json:"comissao_pct" doc:"Comissão do vendedor (cadastro do funcionário)" sensivel:"comissao"`
	ComissaoValor       string        `json:"comissao_valor" sensivel:"comissao"`
	Assinatura          AssinaturaDoc `json:"assinatura" doc:"Aceite eletrônico do cliente no link (etapa atual)"`
	Importado           bool          `json:"importado" doc:"V-02b: veio de planilha. É histórico: nenhuma situação lança estoque nem financeiro nele"`
	CriadoPor           string        `json:"criado_por"`
	CriadoEm            time.Time     `json:"criado_em"`
	AtualizadoEm        time.Time     `json:"atualizado_em"`
	CamposOcultos       []string      `json:"campos_ocultos,omitempty" required:"false" doc:"PERM-17: classes de campo que não vieram para você"`
	CamposRevelaveis    []string      `json:"campos_revelaveis,omitempty" required:"false" doc:"PERM-17: classes que vieram mascaradas e podem ser mostradas em POST /acesso/revelar"`
}

// numero da etapa atual
// fechado recusa mexer numa venda de período fechado (OE-01). Só vale para a etapa de venda; orçamento não é contábil.
func fechado(ctx context.Context, tx pgx.Tx, p Pedido) error {
	if p.Etapa != Venda {
		return nil
	}
	return fechamento.ConferirDia(ctx, tx, fechamento.Vendas, p.DataVenda)
}

func (p Pedido) Numero() int64 {
	if p.Etapa == Venda && p.NumeroVenda != nil {
		return *p.NumeroVenda
	}
	if p.NumeroOrcamento != nil {
		return *p.NumeroOrcamento
	}
	return 0
}

// situacaoEfetiva é a situação como o documento a vive: o importado (V-02b) é histórico, então nenhuma situação lança estoque ou financeiro nele.
func situacaoEfetiva(s SituacaoPedidoResumo, importado bool) SituacaoPedidoResumo {
	if importado {
		s.LancaEstoque, s.LancaFinanceiro = false, false
	}
	return s
}

// travado: situação que lança estoque/financeiro ou que não permite edição deixa os itens fixos.
func travado(s SituacaoPedidoResumo, estoqueLancado bool) bool {
	return !s.PermiteEdicao || s.LancaEstoque || s.LancaFinanceiro || estoqueLancado
}

// ---------- Leitura ----------

const pedidoCols = `p.id, p.etapa, p.tipo, p.numero_orcamento, p.numero_venda, p.loja_id, l.nome,
	so.id, so.nome, so.cor, so.permite_edicao, so.lanca_estoque, so.lanca_financeiro, so.exibir_link, so.sugere_venda_id, so.cancela,
	sv.id, sv.nome, sv.cor, sv.permite_edicao, sv.lanca_estoque, sv.lanca_financeiro, sv.exibir_link, sv.sugere_venda_id, sv.cancela,
	p.cliente_id, coalesce(c.razao_social, c.nome, ''), coalesce(c.nome, ''), coalesce(c.documento,''), coalesce(c.email,''), coalesce(c.telefone,''),
	p.vendedor_id, coalesce(f.nome,''), p.canal_id, coalesce(cv.nome,''), p.centro_custo_id, coalesce(cc.nome,''),
	p.data_orcamento, p.data_venda, p.validade, p.prazo_entrega, p.aos_cuidados, p.introducao,
	p.transportadora_id, coalesce(t.nome,''), p.frete, p.endereco_entrega, p.desconto, p.desconto_tipo, p.total_produtos, p.total_servicos, p.total,
	p.exibir_total, p.condicao, p.observacoes, p.observacoes_internas, p.campos_extras, app_token_claro(p.token), p.estoque_lancado, p.copia_de, p.convertido_em,
	coalesce(f.comissao_pct, 0),
	coalesce((SELECT u.nome FROM users u WHERE u.id = p.created_by), ''), p.created_at, p.updated_at, p.campanha_roi_id, coalesce(cr.nome,''), p.entrega_na_nfe, p.importado`

const pedidoFrom = ` FROM pedidos p JOIN lojas l ON l.id = p.loja_id
	LEFT JOIN situacoes_pedido so ON so.id = p.situacao_orcamento_id
	LEFT JOIN situacoes_pedido sv ON sv.id = p.situacao_venda_id
	LEFT JOIN pessoas c ON c.id = p.cliente_id
	LEFT JOIN funcionarios f ON f.id = p.vendedor_id
	LEFT JOIN canais_venda cv ON cv.id = p.canal_id
	LEFT JOIN centros_custo cc ON cc.id = p.centro_custo_id
	LEFT JOIN pessoas t ON t.id = p.transportadora_id
 LEFT JOIN roi_campanhas cr ON cr.id=p.campanha_roi_id`

type sitScan struct {
	id                             *uuid.UUID
	nome, cor                      *string
	edita, est, fin, link, cancela *bool
	sugere                         *uuid.UUID
}

func (x sitScan) resumo() *SituacaoPedidoResumo {
	if x.id == nil {
		return nil
	}
	return &SituacaoPedidoResumo{ID: *x.id, Nome: *x.nome, Cor: *x.cor, PermiteEdicao: *x.edita, LancaEstoque: *x.est, LancaFinanceiro: *x.fin, ExibirLink: *x.link, SugereVendaID: x.sugere, Cancela: *x.cancela}
}

// definirValores preenche os totais do documento como ele os expõe (a leitura em lote das comissões usa o mesmo).
func (p *Pedido) definirValores(frete, desconto, tp, ts, total decimal.Decimal) {
	p.Frete, p.TotalProdutos, p.TotalServicos, p.Total = num.S2(frete), num.S2(tp), num.S2(ts), num.S2(total)
	p.Desconto = desconto.String()
	if p.DescontoTipo == "percentual" {
		p.DescontoValor = num.S2(tp.Add(ts).Mul(desconto).Div(decimal.NewFromInt(100)).Round(2))
	} else {
		p.DescontoValor = num.S2(desconto)
	}
}

// lerLinkDoPedido traz o link público do documento. LINK-01: o token cifrado; o cancelado não tem linha e o vencido não aparece
// (a tela não mostra endereço que não abre).
func lerLinkDoPedido(ctx context.Context, tx pgx.Tx, p *Pedido) error {
	var linkLinha uuid.UUID
	var linkCifrado []byte
	var linkVivo bool
	switch err := tx.QueryRow(ctx, `SELECT l.id, l.token_cifrado, coalesce(app_link_vence(l) > now(), true) FROM links_publicos l
		WHERE l.pedido_id = $1 AND l.revogado_em IS NULL`, p.ID).Scan(&linkLinha, &linkCifrado, &linkVivo); {
	case errors.Is(err, pgx.ErrNoRows):
	case err != nil:
		return err
	case !linkVivo:
		p.Token = ""
	case p.Token == "":
		p.linkLinha, p.linkCifrado = &linkLinha, linkCifrado
	}
	return nil
}

// reporLink devolve o link à resposta de uma criação. O token não vai para a resposta guardada, então a saída o lê do registro do
// link; a resposta guardada antes disto ainda o traz e segue como está até vencer.
func (s *Service) reporLink(ctx context.Context, p *Pedido) {
	// a primeira resposta ainda traz o link cifrado que a gravação leu; só a repetida, que o perdeu, consulta de novo
	if p.Token == "" && p.linkCifrado == nil {
		if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
			err := tx.QueryRow(ctx, `SELECT app_token_claro(token) FROM pedidos WHERE id = $1 AND deleted_at IS NULL`, p.ID).Scan(&p.Token)
			if err != nil {
				return err
			}
			return lerLinkDoPedido(ctx, tx, p)
		}); err != nil {
			slog.WarnContext(ctx, "não foi possível ler o link do documento salvo", "pedido", p.ID, "erro", err)
		}
	}
	s.preencherLink(ctx, p)
}

func obterPedido(ctx context.Context, tx pgx.Tx, id uuid.UUID, lock bool) (Pedido, error) {
	var p Pedido
	var so, sv sitScan
	var dOrc, dVen, prazo *time.Time
	var validade, aos, intro, obs, obsInt *string
	var frete, desconto, tp, ts, total, comissao decimal.Decimal
	var end, extras []byte
	q := `SELECT ` + pedidoCols + pedidoFrom + ` WHERE p.id = $1 AND p.deleted_at IS NULL`
	if lock {
		q += ` FOR UPDATE OF p`
	}
	err := tx.QueryRow(ctx, q, id).Scan(&p.ID, &p.Etapa, &p.Tipo, &p.NumeroOrcamento, &p.NumeroVenda, &p.LojaID, &p.LojaNome,
		&so.id, &so.nome, &so.cor, &so.edita, &so.est, &so.fin, &so.link, &so.sugere, &so.cancela,
		&sv.id, &sv.nome, &sv.cor, &sv.edita, &sv.est, &sv.fin, &sv.link, &sv.sugere, &sv.cancela,
		&p.ClienteID, &p.ClienteNome, &p.ClienteFantasia, &p.ClienteDocumento, &p.ClienteEmail, &p.ClienteTelefone,
		&p.VendedorID, &p.VendedorNome, &p.CanalID, &p.CanalNome, &p.CentroCustoID, &p.CentroCustoNome,
		&dOrc, &dVen, &validade, &prazo, &aos, &intro,
		&p.TransportadoraID, &p.TransportadoraNome, &frete, &end, &desconto, &p.DescontoTipo, &tp, &ts, &total,
		&p.ExibirTotal, &p.Condicao, &obs, &obsInt, &extras, &p.Token, &p.EstoqueLancado, &p.CopiaDe, &p.ConvertidoEm,
		&comissao,
		&p.CriadoPor, &p.CriadoEm, &p.AtualizadoEm, &p.CampanhaROIID, &p.CampanhaROINome, &p.EntregaNaNFe, &p.Importado)
	if err == pgx.ErrNoRows {
		return p, apperr.NotFound("Documento")
	}
	if err != nil {
		return p, err
	}
	if err := lerLinkDoPedido(ctx, tx, &p); err != nil {
		return p, err
	}
	if err := perms.RequireLoja(ctx, tx, p.LojaID); err != nil {
		return p, err
	}
	// PERM-05: o registro fora do escopo da pessoa não existe para ela (404); mexer (travar para escrita) usa o escopo de «editar».
	op := acesso.OpVer
	if lock {
		op = acesso.OpEditar
	}
	if err := acesso.ExigirRegistro(ctx, tx, dominioDaEtapa(p.Etapa), op, p.ID, "Documento"); err != nil {
		return p, err
	}
	p.SituacaoOrcamento, p.SituacaoVenda = so.resumo(), sv.resumo()
	if err := validadeDoPedido(ctx, tx, &p); err != nil {
		return p, err
	}
	if err := avisosDoPedido(ctx, tx, &p); err != nil {
		return p, err
	}
	if p.Etapa == Venda && p.SituacaoVenda != nil {
		p.Situacao = *p.SituacaoVenda
	} else if p.SituacaoOrcamento != nil {
		p.Situacao = *p.SituacaoOrcamento
	}
	p.DataOrcamento, p.DataVenda, p.PrazoEntrega = num.DStr(dOrc), num.DStr(dVen), num.DStr(prazo)
	p.Validade, p.AosCuidados, p.Introducao, p.Observacoes, p.ObservacoesInternas = num.Str(validade), num.Str(aos), num.Str(intro), num.Str(obs), num.Str(obsInt)
	p.definirValores(frete, desconto, tp, ts, total)
	if len(end) > 0 && string(end) != "null" {
		var e EnderecoEntrega
		if err := db.DecodificarJSON(end, &e, "pedidos.endereco_entrega"); err != nil {
			slog.WarnContext(ctx, "endereço de entrega ilegível; o pedido abre sem endereço", "pedido", p.ID, "err", err)
		} else {
			p.EnderecoEntrega = &e
		}
	}
	p.CamposExtras = map[string]any{}
	db.DecodificarJSONOuVazio(ctx, extras, &p.CamposExtras, "pedidos.campos_extras")
	if p.CamposExtras == nil {
		p.CamposExtras = map[string]any{}
	}
	p.Travado = p.Etapa == Venda && travado(situacaoEfetiva(p.Situacao, p.Importado), p.EstoqueLancado)
	p.ComissaoPct = comissao.String()
	p.ComissaoValor = num.S2(total.Mul(comissao).Div(decimal.NewFromInt(100)).Round(2))
	rows, err := tx.Query(ctx, `SELECT x.item_id, i.pai_id, coalesce(i.variacao,''), x.tipo, i.codigo, i.nome, coalesce(i.ncm,''), coalesce(x.detalhes,''), x.quantidade, x.unidade,
			x.tabela_id, coalesce(tp.nome,''), x.valor_unit, coalesce(x.preco_origem,''), x.desconto, x.desconto_tipo, x.subtotal, x.promocao_id, coalesce(x.promocao_origem,''), x.desconto_promocao, x.desconto_cupom, x.custo_unit, x.estoque_baixado, x.lotes, i.controla_lote,
			x.embalagem_id, coalesce(x.embalagem_sigla, ''), x.embalagem_fator, x.embalagem_qtd, x.embalagem_valor, x.opcional, x.opcional_aceito, x.garantia_ate, `+anexo.FotoItem("i.id", "i.pai_id")+`
		FROM pedido_itens x JOIN itens i ON i.id = x.item_id LEFT JOIN tabelas_preco tp ON tp.id = x.tabela_id
		WHERE x.pedido_id = $1 ORDER BY x.ordem`, id)
	if err != nil {
		return p, err
	}
	custo, totPromo, totCupom := decimal.Zero, decimal.Zero, decimal.Zero
	p.Itens, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (PedidoItem, error) {
		var it PedidoItem
		var q, v, d, st, cu, dpromo, dcupom decimal.Decimal
		var baixa, lotes []byte
		var eFator, eQtd, eValor *decimal.Decimal
		err := r.Scan(&it.ItemID, &it.PaiID, &it.Variacao, &it.Tipo, &it.Codigo, &it.Nome, &it.NCM, &it.Detalhes, &q, &it.Unidade,
			&it.TabelaID, &it.TabelaNome, &v, &it.PrecoOrigem, &d, &it.DescontoTipo, &st, &it.PromocaoID, &it.PromocaoOrigem, &dpromo, &dcupom, &cu, &baixa, &lotes, &it.ControlaLote,
			&it.EmbalagemID, &it.EmbalagemSigla, &eFator, &eQtd, &eValor, &it.Opcional, &it.OpcionalAceito, &it.garantiaAte, &it.FotoID)
		it.GarantiaAte = num.DStr(it.garantiaAte)
		if eFator != nil && eQtd != nil && eValor != nil {
			it.EmbalagemFator, it.EmbalagemQuantidade, it.EmbalagemValor = eFator.String(), eQtd.String(), dinheiro(*eValor)
		}
		if err == nil && baixa != nil {
			err = json.Unmarshal(baixa, &it.estoqueBaixado)
		}
		if err == nil && lotes != nil {
			err = json.Unmarshal(lotes, &it.lotesEscolhidos)
		}
		it.Lotes = []LoteEscolhido{}
		it.Quantidade, it.ValorUnit, it.Desconto, it.Subtotal = q.String(), dinheiro(v), d.String(), num.S2(st)
		it.DescontoPromocao, it.DescontoCupom = num.S2(dpromo), num.S2(dcupom)
		totPromo, totCupom = totPromo.Add(dpromo), totCupom.Add(dcupom)
		it.CustoUnit, it.CustoTotal = dinheiro(cu), num.S2(q.Mul(cu))
		if it.contaNoTotal() {
			custo = custo.Add(q.Mul(cu))
		}
		return it, err
	})
	if err != nil {
		return p, err
	}
	p.CustoTotal = num.S2(custo)
	p.DescontoPromocoes, p.DescontoCupom = num.S2(totPromo), num.S2(totCupom)
	if err := tx.QueryRow(ctx, `SELECT p.cupom_id, coalesce(c.codigo,''), p.promo_versao FROM pedidos p LEFT JOIN cupons c ON c.id = p.cupom_id WHERE p.id = $1`, id).Scan(&p.CupomID, &p.CupomCodigo, &p.PromoVersao); err != nil {
		return p, err
	}
	if err := preencherLotes(ctx, tx, &p); err != nil {
		return p, err
	}
	rows, err = tx.Query(ctx, `SELECT x.numero, x.vencimento, x.valor, x.forma_id, coalesce(f.nome,''), coalesce(x.observacao,''), coalesce(v.codigo,''), x.desconto_pct, x.desconto_ate,
			x.plano_conta_id, coalesce(pl.codigo || ' - ' || pl.nome, '')
		FROM pedido_parcelas x LEFT JOIN formas_pagamento f ON f.id = x.forma_id LEFT JOIN vales_compra v ON v.id = x.vale_id LEFT JOIN plano_contas pl ON pl.id = x.plano_conta_id
		WHERE x.pedido_id = $1 ORDER BY x.numero`, id)
	if err != nil {
		return p, err
	}
	p.Parcelas, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (ParcelaPedido, error) {
		var pc ParcelaPedido
		var v time.Time
		var val decimal.Decimal
		var dp *decimal.Decimal
		var da *time.Time
		err := r.Scan(&pc.Numero, &v, &val, &pc.FormaID, &pc.FormaNome, &pc.Observacao, &pc.ValeCodigo, &dp, &da, &pc.PlanoContaID, &pc.PlanoContaNome)
		pc.Vencimento, pc.Valor = v.Format("2006-01-02"), num.S2(val)
		if dp != nil && da != nil {
			s1, s2 := num.S2(*dp), da.Format(time.DateOnly)
			pc.DescontoPct, pc.DescontoAte = &s1, &s2
		}
		return pc, err
	})
	if err != nil {
		return p, err
	}
	if err := tx.QueryRow(ctx, `SELECT condicao_pagamento_id FROM pedidos WHERE id = $1`, id).Scan(&p.CondicaoPagamentoID); err != nil {
		return p, err
	}
	if p.Liberacoes, err = carregarLiberacoes(ctx, tx, id); err != nil {
		return p, err
	}
	p.Assinatura, err = assinaturaDoc(ctx, tx, alvoAssinatura{p.ID, p.Etapa, p.Situacao.ID}, hashPedido(p))
	if p.ConvertidoEm != nil {
		p.Assinatura.PodeAssinar = false
	}
	return p, err
}

// dinheiro: 2 casas, ou mais quando o valor tem centavos fracionados.
func dinheiro(d decimal.Decimal) string {
	if d.Equal(d.Round(2)) {
		return d.StringFixed(2)
	}
	return d.String()
}

// enderecoDoNovoCliente trata o endereço de entrega de um pedido novo, ou de um que trocou de cliente, quando a pessoa não vê o contato
// (PERM-17): a tela devolve o do cadastro (ou do cliente anterior) mascarado ou vazio. Sem nada digitado, vale o principal do novo cliente; o que foi digitado fica. Devolve o que o
// Preservar deve tomar como gravado.
func (s *Service) enderecoDoNovoCliente(ctx context.Context, in *PedidoInput) (*EnderecoEntrega, error) {
	e := in.EnderecoEntrega
	if _, restrito := authctx.Atual(ctx).Campos[acesso.ClasseContato]; !restrito || e == nil {
		return nil, nil
	}
	digitado := false
	for _, v := range []*string{&e.CEP, &e.Logradouro, &e.Numero, &e.Complemento} {
		if acesso.Mascarado(*v) {
			*v = ""
		} else if *v != "" {
			digitado = true
		}
	}
	if digitado {
		return nil, nil
	}
	var novo *EnderecoEntrega
	if in.ClienteID != nil {
		err := s.db.Tx(ctx, func(tx pgx.Tx) error {
			n, achou, err := endereco.Principal(ctx, tx, *in.ClienteID)
			if err != nil || !achou {
				return err
			}
			novo = &EnderecoEntrega{
				CEP: n.CEP, Logradouro: n.Logradouro, Numero: n.Numero, Complemento: n.Complemento,
				Bairro: n.Bairro, Cidade: n.Cidade, UF: n.UF,
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	if novo == nil {
		in.EnderecoEntrega = nil
		return nil, nil
	}
	copia := *novo
	in.EnderecoEntrega = &copia
	return novo, nil
}

func (s *Service) Obter(ctx context.Context, etapa string, id uuid.UUID) (Pedido, error) {
	if err := perms.Require(ctx, perm(etapa, "ver")); err != nil {
		return Pedido{}, err
	}
	var p Pedido
	err := s.db.Tx(ctx, func(tx pgx.Tx) (err error) { p, err = obterPedido(ctx, tx, id, false); return })
	if err != nil {
		return p, err
	}
	// a lista de orçamentos mostra também os que viraram venda; a de vendas, só vendas
	if etapa == Venda && p.Etapa != Venda || etapa == Orcamento && p.NumeroOrcamento == nil {
		return Pedido{}, apperr.NotFound(texto.Capitalizar(nomeEtapa(etapa)))
	}
	s.preencherLink(ctx, &p)
	paraSaida(ctx, &p)
	return p, nil
}

// ---------- Gravação ----------

// parc é uma parcela já validada, pronta para gravar.
type parc struct {
	venc  time.Time
	valor decimal.Decimal
	forma *uuid.UUID
	obs   string

	descPct decimal.Decimal // OE-11: desconto por antecipação (zero = não tem)
	descAte time.Time
	plano   *uuid.UUID // conta do plano da conta a receber; nil = a padrão

	valeCodigo string     // vale-compra informado (forma da modalidade vale)
	valeCampo  string     // campo do formulário, para a mensagem de erro
	vale       *uuid.UUID // preenchido por resolverVales
}

type linha struct {
	itemID           uuid.UUID
	tipo, detalhes   string
	unidade          string
	tabela           *uuid.UUID
	origem           string          // OE-24: de onde veio o preço
	cheio            decimal.Decimal // quantidade × valor (na embalagem, o digitado), antes dos descontos
	descPromo        decimal.Decimal // OE-22: desconto promocional
	descCupom        decimal.Decimal // OE-22: parte do cupom
	promoID          *uuid.UUID
	promoOrigem      string
	qtd, valor, desc decimal.Decimal
	descTipo         string
	descValor, sub   decimal.Decimal
	custo            decimal.Decimal
	composicao       bool
	lotes            []movimento.LoteQtd
	emb              *itens.EmbalagemLinha // OE-10
	embQtd, embValor decimal.Decimal
	garantiaMeses    int             // GAR-01: prazo do item hoje (0 = sem garantia)
	mudouPreco       bool            // REG-01: o valor digitado difere do preço de lista (tabela ou embalagem)
	lista            decimal.Decimal // PERM-09: preço unitário da tabela (ou da regra de preço), para os limites
	opcional         bool            // ORC-03
	aceito           *bool           // ORC-03: escolha do cliente na linha opcional
}

// contaNoTotal: a linha fechada sempre conta; a opcional só depois de aceita (ORC-03).
func (l linha) contaNoTotal() bool { return !l.opcional || (l.aceito != nil && *l.aceito) }

// contaNoTotal: o mesmo critério da linha, para o que já está gravado.
func (it PedidoItem) contaNoTotal() bool {
	return !it.Opcional || (it.OpcionalAceito != nil && *it.OpcionalAceito)
}

type infoItem struct {
	tipo, unidade, nome string
	custo, preco        decimal.Decimal
	composicao          bool
	ativo               bool
	garantiaMeses       int
}

// OE-21: o custo é o vigente na loja que vende (o da própria loja ou, sem ele, o do cadastro).
func carregarItens(ctx context.Context, tx pgx.Tx, loja uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]infoItem, error) {
	rows, err := tx.Query(ctx, `SELECT i.id, i.tipo, i.nome, coalesce(u.sigla,''), `+movimento.CustoLojaSQL("$2")+`, coalesce(i.valor_venda, 0), i.possui_composicao, i.ativo,
			coalesce(i.garantia_meses, (SELECT x.garantia_meses FROM itens x WHERE x.id = i.pai_id), 0)
		FROM itens i LEFT JOIN unidades u ON u.id = coalesce(i.unidade_id, (SELECT x.unidade_id FROM itens x WHERE x.id = i.pai_id)) WHERE i.id = ANY($1)`, ids, loja)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[uuid.UUID]infoItem{}
	for rows.Next() {
		var id uuid.UUID
		var it infoItem
		if err := rows.Scan(&id, &it.tipo, &it.nome, &it.unidade, &it.custo, &it.preco, &it.composicao, &it.ativo, &it.garantiaMeses); err != nil {
			return nil, err
		}
		out[id] = it
	}
	return out, rows.Err()
}

func (s *Service) Criar(ctx context.Context, etapa string, in PedidoInput) (Pedido, error) {
	return s.salvar(ctx, etapa, uuid.Nil, in)
}

func (s *Service) Atualizar(ctx context.Context, etapa string, id uuid.UUID, campos PedidoEdicao) (Pedido, error) {
	in := campos.PedidoInput
	in.versao = campos.Versao
	return s.salvar(ctx, etapa, id, in)
}

func (s *Service) salvar(ctx context.Context, etapa string, id uuid.UUID, in PedidoInput) (Pedido, error) {
	acao := "criar"
	if id != uuid.Nil {
		acao = "editar"
	}
	if err := perms.Require(ctx, perm(etapa, acao)); err != nil {
		return Pedido{}, err
	}
	// PERM-17: o que a pessoa não vê (endereço de entrega) não se apaga nem vira máscara ao salvar
	if len(authctx.Atual(ctx).Campos) > 0 {
		var atual any
		if id != uuid.Nil {
			p, err := s.Obter(ctx, etapa, id)
			if err != nil {
				return Pedido{}, err
			}
			// cliente trocado: o endereço de entrega do anterior não se mantém
			if p.EnderecoEntrega != nil && clienteMudou(&p, in.ClienteID) {
				if p.EnderecoEntrega, err = s.enderecoDoNovoCliente(ctx, &in); err != nil {
					return Pedido{}, err
				}
			}
			atual = p
		} else if _, err := s.enderecoDoNovoCliente(ctx, &in); err != nil {
			// pedido novo: a tela preencheu o endereço mascarado (ou vazio) do cadastro; o servidor usa o gravado no cliente
			return Pedido{}, err
		}
		if err := acesso.Preservar(ctx, &in, atual); err != nil {
			return Pedido{}, err
		}
	}
	// o endereço de entrega digitado (ou vindo do canal, já cortado por quem importa) cabe no teto do cadastro (SEG-36); o de um
	// documento travado vem gravado e não passa por aqui
	if e := in.EnderecoEntrega; e != nil {
		f := apperr.Fields{}
		texto.CabeEndereco(f, "endereco_entrega.", e.Logradouro, e.Numero, e.Complemento, e.Bairro, e.Cidade)
		if err := f.Err(); err != nil {
			return Pedido{}, err
		}
	}
	// SEG-37: as listas de entrada cabem no teto antes de qualquer laço (a tag maxItems vale na API; aqui, no MCP e na importação)
	{
		f := apperr.Fields{}
		ok := texto.CabeLista(f, "parcelas", len(in.Parcelas), texto.MaxParcelas, "A lista de parcelas")
		for i, it := range in.Itens {
			ok = texto.CabeLista(f, fmt.Sprintf("itens[%d].lotes", i), len(it.Lotes), texto.MaxLinhasFilho, "A lista de lotes") && ok
		}
		if !ok {
			return Pedido{}, f.Err()
		}
	}
	// campo-54: antes de o service mexer em `in`
	if id == uuid.Nil && idDoRascunho(in.OfflineID) != nil {
		in.conteudo = conteudoDoEnvio(in)
	}
	in.CodigoGerente = codigoEfetivo(ctx, in.CodigoGerente)
	ctx, err := s.autorizacaoGerente(ctx, in.CodigoGerente)
	if err != nil {
		return Pedido{}, err
	}
	var avisar *uuid.UUID
	var fluxo *aprovacao.Service
	var entregar func()
	if in.OfflineID != nil && id == uuid.Nil && etapa == Orcamento && aprovacao.Ativa(ctx, aprovacao.Venda) {
		if *in.OfflineID == uuid.Nil || !idempotencia.MesmaChave(ctx, in.OfflineID.String()) {
			return Pedido{}, apperr.InvalidMsg("Use o identificador do rascunho como chave de idempotência.")
		}
		fluxo, entregar = s.Aprovacoes.ComEntregas()
	}
	// PERM-16b: o pedido que o app de campo entrega (identificado pelo rascunho) já reserva o crédito pelo que passa do limite
	if in.OfflineID != nil && id == uuid.Nil && etapa == Orcamento && idempotencia.MesmaChave(ctx, in.OfflineID.String()) {
		ctx = context.WithValue(ctx, chegadaDoCampo{}, true)
	}
	out, repetida, err := idempotencia.Criar(ctx, s.db, func(tx pgx.Tx) (Pedido, error) {
		if id == uuid.Nil {
			if ja, igual, err := pedidoDoRascunho(ctx, tx, in.OfflineID, in.conteudo); err != nil || ja != nil {
				if err != nil {
					return Pedido{}, err
				}
				// outro conteúdo (app antigo, que não pergunta antes): devolver o primeiro pedido pareceria que o novo subiu
				if !igual {
					doc := fmt.Sprintf("no orçamento nº %d", num.Val(ja.NumeroOrcamento))
					if ja.NumeroOrcamento == nil {
						doc = fmt.Sprintf("na venda nº %d", num.Val(ja.NumeroVenda))
					}
					return Pedido{}, rascunhoRecusado(fmt.Sprintf("Este rascunho já foi convertido %s. As alterações posteriores não foram salvas: confira no sistema.", doc))
				}
				ja.Token, ja.Link = "", ""
				return *ja, nil // sem novas automações nem avisos: o pedido já existia
			}
		}
		pedido, situacao, err := s.gravar(ctx, tx, etapa, id, in, nil)
		if err == nil && id == uuid.Nil {
			err = MarcarVisitaComPedido(ctx, tx, &pedido.ID, nil) // VU-30
		}
		if err == nil && fluxo != nil {
			var aberta bool
			aberta, err = fluxo.SolicitarCampo(ctx, tx, pedido.ID, *in.OfflineID)
			if aberta {
				pedido.AvisoAprovacao = "Aguardando aprovação"
			}
		}
		avisar = situacao
		// a resposta guardada para repetição não leva o link público (LINK-01): `reporLink` o põe na saída
		pedido.Token, pedido.Link = "", ""
		return pedido, err
	})
	if err != nil {
		return out, aprovacao.GuardarAlteracao(ctx, s.db, err)
	}
	s.reporLink(ctx, &out)
	// A resposta guardada para repetição vem sem máscara: oculta custo, lucro e margem
	// conforme quem chama, tanto na criação quanto na repetição.
	paraSaida(ctx, &out)
	if repetida {
		return out, nil
	}
	if entregar != nil {
		entregar()
	}
	if avisar != nil && !semEnvios(ctx) {
		s.avisarSituacao(ctx, out.ID, *avisar)
		s.automacaoNotaServico(ctx, out.ID, *avisar)
		aviso := s.notaDaSituacao(ctx, out.ID, *avisar)
		// A resposta idempotente já foi confirmada, antes das automações.
		if !idempotencia.ComIdempotencia(ctx) {
			out.AvisoFiscal = aviso
		}
	}
	return out, nil
}

// gravar valida, grava e lança o estoque conforme a situação. copiaDe marca a origem de uma cópia.
// Devolve a situação nova quando ela mudou e manda enviar mensagem (o envio sai depois do commit).
func (s *Service) gravar(ctx context.Context, tx pgx.Tx, etapa string, id uuid.UUID, in PedidoInput, copiaDe *uuid.UUID) (Pedido, *uuid.UUID, error) {
	if err := etapaValida(etapa); err != nil {
		return Pedido{}, nil, err
	}
	loja := authctx.Atual(ctx).LojaID
	var antes *Pedido
	var concretizadaAntes *aprovacao.Conteudo
	if id != uuid.Nil {
		a, err := obterPedido(ctx, tx, id, true)
		if err != nil {
			return Pedido{}, nil, err
		}
		if err := aprovacao.ConferirRetrato(ctx, tx, id); err != nil { // Q14
			return Pedido{}, nil, err
		}
		if a.Etapa != etapa {
			if a.Etapa == Venda {
				return Pedido{}, nil, apperr.Conflict(fmt.Sprintf("Este orçamento já foi convertido na venda nº %d. Edite a venda.", *a.NumeroVenda))
			}
			return Pedido{}, nil, apperr.NotFound("Venda")
		}
		if err := edicao.Conferir(in.versao, a.AtualizadoEm); err != nil {
			return Pedido{}, nil, err
		}
		if !a.Situacao.PermiteEdicao {
			return Pedido{}, nil, apperr.Conflict(fmt.Sprintf("Este documento está na situação %s, que não permite edição. Altere a situação antes.", a.Situacao.Nome))
		}
		if etapa == Venda {
			if err := conferirEdicaoFinanceiraDevolvida(ctx, tx, a, in); err != nil {
				return Pedido{}, nil, err
			}
		}
		if err := fechado(ctx, tx, a); err != nil {
			return Pedido{}, nil, err
		}
		antes, loja = &a, a.LojaID
		// edicao-58: a venda já concretizada que mudar de cliente ou itens pede aprovação de novo
		if etapa == Venda && (a.Situacao.LancaEstoque || a.Situacao.LancaFinanceiro) {
			var err error
			if concretizadaAntes, err = aprovacao.LerConteudo(ctx, tx, aprovacao.Venda, id); err != nil {
				return Pedido{}, nil, err
			}
		}
		if a.Travado {
			// Itens, transporte, total e pagamento ficam como estão (como na referência).
			in = travarCampos(in, a)
		}
	}
	importado := in.importado || (antes != nil && antes.Importado)
	f := apperr.Fields{}
	ctx, exige := comExigencia(ctx) // ROB-64: o código da regra que pede o código de gerente vai no erro 422
	if in.Tipo == "" {
		in.Tipo = "produto"
		if antes != nil {
			in.Tipo = antes.Tipo
		}
	}
	var campanhaROI *uuid.UUID
	if antes != nil {
		campanhaROI = antes.CampanhaROIID
	}
	if in.CampanhaROIID != nil {
		switch {
		case *in.CampanhaROIID == "":
			campanhaROI = nil
		default:
			campanha, err := uuid.Parse(*in.CampanhaROIID)
			if err != nil {
				f.Add("campanha_roi_id", "Escolha uma campanha válida.")
			} else if campanhaROI == nil || *campanhaROI != campanha {
				if err := confere(ctx, tx, f, "campanha_roi_id", "campanhas_roi", campanha); err != nil {
					return Pedido{}, nil, err
				}
				campanhaROI = &campanha
			}
		}
	}
	dataDoc := num.Data(f, "data", in.Data, true)
	var validadeAte *time.Time
	if etapa == Orcamento {
		cfgV, err := lerConfig(ctx, tx)
		if err != nil {
			return Pedido{}, nil, err
		}
		validadeAte = resolverValidade(f, in, antes, dataDoc, cfgV.ValidadeDias)
	}
	if etapa == Venda && !importado && dataDoc != nil && (antes == nil || antes.DataVenda != in.Data) {
		if err := fechamento.Conferir(ctx, tx, fechamento.Vendas, *dataDoc); err != nil {
			return Pedido{}, nil, err
		}
	}
	prazo := num.Data(f, "prazo_entrega", in.PrazoEntrega, false)
	frete := num.Dec(f, "frete", in.Frete)
	desconto := num.Dec(f, "desconto", in.Desconto)
	if in.DescontoTipo == "" {
		in.DescontoTipo = "valor"
	}
	if in.Condicao == "" {
		in.Condicao = "avista"
	}
	if frete.IsNegative() || desconto.IsNegative() {
		f.Add("desconto", "Valores não podem ser negativos.")
	}
	if in.DescontoTipo == "percentual" && desconto.GreaterThan(decimal.NewFromInt(100)) {
		f.Add("desconto", "O desconto não pode passar de 100%.")
	}
	if in.ClienteID == nil {
		f.Add("cliente_id", "Escolha o cliente.")
	} else if err := confere(ctx, tx, f, "cliente_id", "clientes", *in.ClienteID); err != nil {
		return Pedido{}, nil, err
	}
	for _, x := range []struct {
		campo, tipo string
		id          *uuid.UUID
	}{{"vendedor_id", "funcionarios", in.VendedorID}, {"transportadora_id", "transportadoras", in.TransportadoraID},
		{"centro_custo_id", "centros_custo", in.CentroCustoID}, {"canal_id", "canais", in.CanalID}} { // ordem fixa: o erro do banco é sempre o do primeiro que falhar (ROB-78)
		if x.id != nil {
			if err := confere(ctx, tx, f, x.campo, x.tipo, *x.id); err != nil {
				return Pedido{}, nil, err
			}
		}
	}
	if in.CanalID == nil {
		var c uuid.UUID
		if err := tx.QueryRow(ctx, `SELECT id FROM canais_venda ORDER BY padrao DESC, nome LIMIT 1`).Scan(&c); err == nil {
			in.CanalID = &c
		}
	}
	// situação da etapa
	var situacaoID uuid.UUID
	switch {
	case in.SituacaoID != nil:
		situacaoID = *in.SituacaoID
		var ok bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM situacoes_pedido WHERE id = $1 AND etapa = $2)`, situacaoID, etapa).Scan(&ok); err != nil {
			return Pedido{}, nil, err
		}
		if !ok {
			f.Add("situacao_id", "Escolha uma situação de "+nomeEtapa(etapa)+".")
		}
	case antes != nil:
		situacaoID = antes.Situacao.ID
	default:
		sid, err := situacaoPadrao(ctx, tx, etapa)
		if err != nil {
			return Pedido{}, nil, err
		}
		situacaoID = sid
	}
	if antes != nil && situacaoID != antes.Situacao.ID {
		if err := situacoes.ChecarBloqueio(ctx, tx, situacoes.Pedido, antes.Situacao.ID, "alterar a situação de documentos"); err != nil {
			return Pedido{}, nil, err
		}
	}
	temRegras, err := itens.TemRegrasPreco(ctx, tx)
	if err != nil {
		return Pedido{}, nil, err
	}
	rg := regrasDoPedido{cliente: in.ClienteID, data: dataRegras(dataDoc), recalcular: in.RecalcularPrecos && antes != nil, temRegras: temRegras, antes: antesItens(antes), caixas: slices.Concat(antesItens(antes), in.caixas)}
	if antes != nil {
		rg.clienteAntes = antes.ClienteID
	}
	if !in.semRegras { // duplicar e agrupar copiam o que já era válido
		if err := conferirTabelasDaLoja(ctx, tx, f, loja, in.Itens, rg.caixas); err != nil {
			return Pedido{}, nil, err
		}
	}
	linhas, tot, err := calcularLinhas(ctx, tx, loja, f, in.Itens, func(id uuid.UUID) bool { return antes != nil && temItem(*antes, id) }, &rg)
	if err != nil {
		return Pedido{}, nil, err
	}
	// OE-22: promoção vigente e cupom (depois do preço da tabela), rateados nas linhas
	promo, err := aplicarPromocoes(ctx, tx, f, loja, dataRegras(dataDoc), in, antes, linhas, &tot, in.RecalcularPrecos && antes != nil)
	if err != nil {
		return Pedido{}, nil, err
	}
	if etapa == Venda { // ORC-03: só o orçamento tem opcional pendente; na venda a linha opcional já é a aceita
		for i, l := range linhas {
			if l.opcional && !l.contaNoTotal() {
				f.Add(fmt.Sprintf("itens.%d.opcional", i), "A venda não tem item opcional pendente: aceite ou remova a linha.")
			}
		}
	}
	totProd, totServ, bruto, descLinhas := tot.produtos, tot.servicos, tot.bruto, tot.descontos
	cem := decimal.NewFromInt(100)
	descValor, total := totalDoDocumento(totProd, totServ, desconto, in.DescontoTipo, frete)
	if total.IsNegative() {
		f.Add("desconto", "O desconto é maior que o total.")
	}
	var avisoPromo string
	if in.parcelasDaOrigem {
		ratearNoTotal(in.Parcelas, total)
	}
	if ajustarParcelasDeClienteAntigo(in.Parcelas, total, promo.desc) {
		avisoPromo = "Parcelas ajustadas ao desconto promocional."
	}
	// limite de desconto do vendedor (pede o código de gerente) e saldo flex (CRM-G11): com saldo, o desconto além do teto não pede o código
	var flexo *flexPlano
	// PERM-16b: o crédito pré-autorizado cobre o que passa do limite de desconto (nil = desligado ou sem crédito)
	var cred *sessaoCredito
	abrir := func(flexCobre, cresceu bool) (err error) {
		cred, err = abrirCredito(ctx, tx, pedidoCredito{id: id, loja: loja, cliente: in.ClienteID, bruto: bruto, desc: descLinhas.Add(descValor),
			doc: docDasLinhas(ctx, linhas, descValor, total), flexCobre: flexCobre, antes: antes, cresceu: cresceu})
		return err
	}
	if !bruto.IsPositive() && !importado && antes != nil { // sem itens: o que estava reservado volta
		if err := abrir(false, false); err != nil {
			return Pedido{}, nil, err
		}
	}
	if bruto.IsPositive() && !importado {
		pct := descLinhas.Add(descValor).Div(bruto).Mul(cem).Round(2)
		pctAntes := decimal.Zero
		if antes != nil {
			pctAntes = descontoPct(*antes)
		}
		if flexo, err = planejarFlex(ctx, tx, etapa, situacaoID, antes, in, linhas, &rg, loja, total.Sub(frete), bruto, descLinhas.Add(descValor), descValor); err != nil {
			return Pedido{}, nil, err
		}
		cresceu := pct.GreaterThan(pctAntes) || flexo.crescimento()
		if err := abrir(flexo.cobre(), cresceu); err != nil {
			return Pedido{}, nil, err
		}
		if cresceu && !flexo.cobre() && !cred.liberaDescontoDoPedido(strings.TrimSpace(in.CodigoGerente)) {
			if err := conferirDesconto(ctx, tx, f, pct, in.CodigoGerente, flexo.complemento()+cred.complemento(), loja); err != nil {
				return Pedido{}, nil, err
			}
		}
		if flexo.exigeCodigo() { // H3: outra pessoa, de qualquer limite, não gasta o saldo do dono nem usa o teto dele
			switch {
			case strings.TrimSpace(in.CodigoGerente) == "":
				f.Add("desconto", "O desconto excede o teto do autor do orçamento. "+pecaGerente(ctx)+flexo.complemento())
			case !codigoGerenteValido(ctx, in.CodigoGerente):
				f.Add("codigo_gerente", "Código de gerente inválido.")
			}
		}
	}
	cfg, err := lerConfig(ctx, tx)
	if err != nil {
		return Pedido{}, nil, err
	}
	// venda abaixo do custo (OE-03): desligada por padrão; avisa ou bloqueia conforme a empresa escolheu
	var avisoCusto string
	if !importado && (cfg.AbaixoCusto == "avisar" || cfg.AbaixoCusto == "bloquear") {
		if abaixo := linhasAbaixoCusto(linhas, descValor, antes); len(abaixo) > 0 {
			ids := make([]uuid.UUID, len(abaixo))
			for k, i := range abaixo {
				ids[k] = in.Itens[i].ItemID
			}
			nomesPorID, err := carregarItens(ctx, tx, loja, ids)
			if err != nil {
				return Pedido{}, nil, err
			}
			nomes := make([]string, len(abaixo))
			for k, i := range abaixo {
				nomes[k] = nomesPorID[in.Itens[i].ItemID].nome
			}
			switch {
			case cfg.AbaixoCusto == "avisar" || etapa != Venda:
				avisoCusto = avisoAbaixoCusto(ctx, nomes)
			case authctx.Atual(ctx).Can(permAbaixoCusto):
				avisoCusto = avisoAbaixoCusto(ctx, nomes)
			case strings.TrimSpace(in.CodigoGerente) != "":
				if !codigoGerenteValido(ctx, in.CodigoGerente) {
					f.Add("codigo_gerente", "Código de gerente inválido.")
					anotarExigencia(ctx, apperr.CodigoGerenteExigido)
				} else {
					registrarLiberacao(ctx, LibAbaixoCusto, nomes...)
					avisoCusto = avisoAbaixoCusto(ctx, nomes)
				}
			default:
				for _, i := range abaixo {
					f.Add(fmt.Sprintf("itens.%d.valor_unit", i), textoAbaixoCusto(ctx)+". "+pecaGerente(ctx))
				}
				anotarExigencia(ctx, apperr.CodigoAbaixoCusto)
			}
		}
	}
	// pagamento
	var parcelas []parc
	enviouParcelas := len(in.Parcelas) > 0
	formas := []uuid.UUID{}
	if in.Condicao == "sem" { // OE-11: sem pagamento não guarda condição (um id qualquer ia ao banco e voltava 500 pela FK)
		in.CondicaoPagamentoID = nil
	}
	if in.CondicaoPagamentoID != nil { // OE-11
		if len(in.Parcelas) == 0 && dataDoc != nil {
			gs, err := condicoes.GerarDe(ctx, tx, f, "condicao_pagamento_id", *in.CondicaoPagamentoID, loja, total, *dataDoc)
			if err != nil {
				return Pedido{}, nil, err
			}
			for _, g := range gs {
				pi := ParcelaPedidoInput{Vencimento: g.Vencimento.Format(time.DateOnly), Valor: num.S2(g.Valor)}
				if g.DescontoPct.IsPositive() {
					pi.DescontoPct, pi.DescontoAte = num.S2(g.DescontoPct), g.DescontoAte.Format(time.DateOnly)
				}
				in.Parcelas = append(in.Parcelas, pi)
			}
			in.Condicao = "avista"
			if len(gs) > 1 {
				in.Condicao = "parcelado"
			}
		} else if antes == nil || antes.CondicaoPagamentoID == nil || *antes.CondicaoPagamentoID != *in.CondicaoPagamentoID {
			if err := condicoes.Existe(ctx, tx, f, "condicao_pagamento_id", *in.CondicaoPagamentoID); err != nil {
				return Pedido{}, nil, err
			}
		}
	}
	switch in.Condicao {
	case "sem":
		if etapa == Venda && !importado && !cfg.VenderSemPagamento && !in.soTotal {
			f.Add("condicao", "Informe o pagamento: a venda sem condição de pagamento está desativada nas configurações.")
		}
	case "avista":
		if len(in.Parcelas) > 1 {
			f.Add("parcelas", "À vista permite apenas uma parcela.")
		}
		if len(in.Parcelas) == 0 && dataDoc != nil {
			parcelas = []parc{{venc: *dataDoc, valor: total}}
		}
	case "parcelado":
		if len(in.Parcelas) < 2 {
			f.Add("parcelas", "No parcelado, informe pelo menos 2 parcelas.")
		}
	}
	if in.Condicao != "sem" {
		soma := decimal.Zero
		for i, p := range in.Parcelas {
			v := num.Data(f, fmt.Sprintf("parcelas.%d.vencimento", i), p.Vencimento, true)
			val := num.Moeda(f, fmt.Sprintf("parcelas.%d.valor", i), p.Valor)
			if !val.IsPositive() && total.IsPositive() {
				f.Add(fmt.Sprintf("parcelas.%d.valor", i), "Informe o valor da parcela.")
			}
			if p.FormaID != nil {
				formas = append(formas, *p.FormaID)
			}
			if v != nil {
				dp, da := num.DescontoAntecipacao(f, fmt.Sprintf("parcelas.%d", i), p.DescontoPct, p.DescontoAte, *v)
				parcelas = append(parcelas, parc{venc: *v, valor: val, forma: p.FormaID, obs: strings.TrimSpace(p.Observacao),
					valeCodigo: p.ValeCodigo, valeCampo: fmt.Sprintf("parcelas.%d.vale_codigo", i), descPct: dp, descAte: da, plano: p.PlanoContaID})
			}
			soma = soma.Add(val)
			// a conta que a venda já tinha pode ficar, mesmo inativada depois
			if p.PlanoContaID != nil && !(antes != nil && slices.ContainsFunc(antes.Parcelas, func(a ParcelaPedido) bool { return num.IgualPtr(a.PlanoContaID, p.PlanoContaID) })) {
				if err := financeiro.ConferirPlanoDaOrigem(ctx, tx, f, fmt.Sprintf("parcelas.%d.plano_conta_id", i), financeiro.Receber, *p.PlanoContaID); err != nil {
					return Pedido{}, nil, err
				}
			}
		}
		if len(in.Parcelas) > 0 && !soma.Equal(total) {
			f.Add("parcelas", fmt.Sprintf("A soma das parcelas (%s) é diferente do total (%s).", br.Reais(soma), br.Reais(total)))
		}
		if err := confere(ctx, tx, f, "parcelas", "formas", formas...); err != nil {
			return Pedido{}, nil, err
		}
		if ehDoVendedor(in) && dataDoc != nil {
			if err := conferirPrazoDoVendedor(ctx, tx, f, *dataDoc, parcelas); err != nil {
				return Pedido{}, nil, err
			}
		}
	}
	// REG-01: regras de venda do funcionário (pedido mínimo, preço travado, parcelas, formas e tabelas); o código de gerente libera
	if err := ConferirRegrasVendedor(ctx, tx, f, pedidoParaRegras{in: in, linhas: linhas, parcelas: parcelas, total: total, antes: antes, enviouParcelas: enviouParcelas}); err != nil {
		return Pedido{}, nil, err
	}
	if !foraDosLimites(ctx, importado) {
		ctx, err = acesso.ComLimitesVenda(ctx, tx, loja, chavesDoPedido)
		if err != nil {
			return Pedido{}, nil, err
		}
	}
	// PERM-09: limites de valor da pessoa (o que a configuração nova, em «ativo», acrescenta); no orçamento só avisa
	avisoAprovacao, err := conferirLimitesDoPedido(ctx, tx, f, limitesDoSalvar{etapa: etapa, loja: loja, codigo: in.CodigoGerente, antes: antes, importado: importado,
		linhas: linhas, parcelas: parcelas, data: dataDoc, total: total, descontoGeral: descValor, credito: cred})
	if err != nil {
		return Pedido{}, nil, err
	}
	sit, err := obterSituacao(ctx, tx, situacaoID)
	if err != nil {
		return Pedido{}, nil, err
	}
	if antes != nil && etapa == Venda {
		if err := janelaVenda(ctx, tx, *antes, situacaoCancela(sit)); err != nil {
			return Pedido{}, nil, err
		}
	}
	if importado {
		sit.LancaEstoque, sit.LancaFinanceiro = false, false // histórico: a situação só rotula
	}
	cobrarVales := etapa == Venda && (sit.LancaEstoque || sit.LancaFinanceiro)
	if err := resolverVales(ctx, tx, f, etapa, in.ClienteID, parcelas, id, cobrarVales); err != nil {
		return Pedido{}, nil, err
	}
	extras := in.CamposExtras
	if extras == nil {
		extras = map[string]any{}
	}
	gravados := in.extrasDaOrigem
	if antes != nil {
		gravados = antes.CamposExtras
	}
	if err := cadastros.ValidarExtras(ctx, tx, etapa, extras, gravados, f); err != nil {
		return Pedido{}, nil, err
	}
	if err := exige.erro(f); err != nil {
		return Pedido{}, nil, err
	}

	if err := conferirClienteVenda(ctx, tx, loja, etapa == Venda && clienteMudou(antes, in.ClienteID), in.ClienteID, in.CodigoGerente); err != nil { // CAD-04
		return Pedido{}, nil, err
	}
	// número da etapa
	var numero int64
	if antes != nil && (in.Numero == nil || *in.Numero == antes.Numero()) {
		numero = antes.Numero()
	} else if numero, err = numeroPara(ctx, tx, etapa, loja, id, in.Numero); err != nil {
		return Pedido{}, nil, err
	}
	var busca string
	if err := cadastros.RecusarMesclado(ctx, tx, "cliente_id", in.ClienteID); err != nil {
		return Pedido{}, nil, err
	}
	if err := cadastros.RecusarMesclado(ctx, tx, "transportadora_id", in.TransportadoraID); err != nil {
		return Pedido{}, nil, err
	}
	if in.ClienteID != nil {
		var nome, fantasia, doc string
		if err := tx.QueryRow(ctx, `SELECT coalesce(razao_social, nome), nome, coalesce(documento,'') FROM pessoas WHERE id = $1`, *in.ClienteID).Scan(&nome, &fantasia, &doc); err != nil {
			return Pedido{}, nil, err
		}
		busca = cadastros.BuscaPessoa(nome, fantasia, doc)
	}
	var endJSON []byte
	if in.EnderecoEntrega != nil {
		endJSON, _ = json.Marshal(in.EnderecoEntrega)
	}
	rawExtras, _ := json.Marshal(extras)
	exibir := in.ExibirTotal == nil || *in.ExibirTotal
	novo := antes == nil
	if novo {
		id = uuid.Must(uuid.NewV7())
		col, sitCol, dataCol := colNumero(etapa), "situacao_"+etapa+"_id", "data_"+etapa
		// x:ok sql: colunas derivadas de etapa, que gravar valida com etapaValida (só orcamento ou venda) antes
		if _, err := tx.Exec(ctx, fmt.Sprintf(`INSERT INTO pedidos (id, tenant_id, loja_id, etapa, %s, %s, %s, token, copia_de, created_by, importado, offline_id, offline_conteudo, confirmado_em)
			VALUES ($1, app_tenant(), $2, $3, $4, $5, $6, NULL, $7, $8, $9, $10, $11, $12)`, col, sitCol, dataCol),
			id, loja, etapa, numero, situacaoID, *dataDoc, copiaDe, authctx.Atual(ctx).AtorID(), in.importado, idDoRascunho(in.OfflineID), num.Nz(in.conteudo), confirmadoEm(in)); err != nil {
			return Pedido{}, nil, err
		}
		if _, err := s.links.Gerar(ctx, tx, linkpublico.Pedido, id); err != nil {
			return Pedido{}, nil, err
		}
	}
	// x:ok sql: colunas derivadas de etapa, que gravar valida com etapaValida (só orcamento ou venda) antes
	if _, err := tx.Exec(ctx, fmt.Sprintf(`UPDATE pedidos SET %s = $2, situacao_%s_id = $3, data_%s = $4, tipo = $5, cliente_id = $6, vendedor_id = $7, canal_id = $8,
			centro_custo_id = $9, validade = $10, prazo_entrega = $11, aos_cuidados = $12, introducao = $13, transportadora_id = $14, frete = $15,
			endereco_entrega = $16, desconto = $17, desconto_tipo = $18, total_produtos = $19, total_servicos = $20, total = $21, exibir_total = $22,
			condicao = $23, observacoes = $24, observacoes_internas = $25, campos_extras = $26, entrega_na_nfe = $28, busca = $27 || ' ' || coalesce(numero_orcamento::text,'') || ' ' || coalesce(numero_venda::text,''),
			updated_at = now() WHERE id = $1`, colNumero(etapa), etapa, etapa),
		id, numero, situacaoID, *dataDoc, in.Tipo, in.ClienteID, in.VendedorID, in.CanalID, in.CentroCustoID, num.Nz(in.Validade), prazo,
		num.Nz(in.AosCuidados), num.Nz(in.Introducao), in.TransportadoraID, frete, endJSON, desconto, in.DescontoTipo, totProd, totServ, total, exibir,
		in.Condicao, num.Nz(in.Observacoes), num.Nz(in.ObservacoesInternas), rawExtras, br.Normalize(busca), in.EntregaNaNFe); err != nil {
		return Pedido{}, nil, db.ConflitoEmCampo(err, "numero", "Este número já está em uso nesta loja.")
	}
	if _, err := tx.Exec(ctx, `UPDATE pedidos SET condicao_pagamento_id = $2, campanha_roi_id = $3 WHERE id = $1`, id, in.CondicaoPagamentoID, campanhaROI); err != nil {
		return Pedido{}, nil, err
	}
	if err := gravarPromocoes(ctx, tx, id, etapa, promo); err != nil {
		return Pedido{}, nil, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM pedido_itens WHERE pedido_id = $1`, id); err != nil {
		return Pedido{}, nil, err
	}
	usadas := map[int]bool{} // linhas antigas já casadas com uma nova (garantia)
	for i, l := range linhas {
		// A linha travada ou igual à anterior mantém o que baixou; as outras baixam pelo cadastro atual.
		var baixa []byte
		if antes != nil && i < len(antes.Itens) && (antes.Travado || mesmaLinha(antes.Itens[i], l)) {
			baixa = baixaJSON(antes.Itens[i].estoqueBaixado)
		}
		var garantia *time.Time
		if etapa == Venda && dataDoc != nil {
			if j := linhaIgual(antes, in.Data, l, usadas); j >= 0 {
				usadas[j] = true
				garantia = antes.Itens[j].garantiaAte // a mesma linha, na mesma data, guarda o que já tinha (até o «nada» das vendas antigas)
			} else {
				garantia = garantiaDaLinha(*dataDoc, l.garantiaMeses)
			}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO pedido_itens (tenant_id, pedido_id, ordem, item_id, tipo, detalhes, quantidade, unidade, tabela_id, valor_unit, desconto, desconto_tipo, subtotal, custo_unit, estoque_baixado, lotes,
				embalagem_id, embalagem_sigla, embalagem_fator, embalagem_qtd, embalagem_valor, preco_origem, promocao_id, promocao_origem, desconto_promocao, desconto_cupom, opcional, opcional_aceito, garantia_ate, preco_ref)
			VALUES (app_tenant(), $1, $2, $3, $4, $5, $6::numeric, $7, $8, $9::numeric, $10::numeric, $11, $12::numeric, $13::numeric, $14, $15, $16, $17, $18::numeric, $19::numeric, $20::numeric, $21, $22, $23, $24::numeric, $25::numeric, $26, $27, $28, $29::numeric)`,
			id, i+1, l.itemID, l.tipo, num.Nz(l.detalhes), l.qtd.String(), l.unidade, l.tabela, l.valor.String(), l.desc.String(), l.descTipo, l.sub.String(), l.custo.String(), baixa, lotesJSON(l.lotes),
			embalagemCol(l, func(e *itens.EmbalagemLinha) any {
				if e.ID == uuid.Nil { // a embalagem saiu do cadastro (fator-61b)
					return nil
				}
				return e.ID
			}), embalagemCol(l, func(e *itens.EmbalagemLinha) any { return e.Sigla }),
			embalagemCol(l, func(e *itens.EmbalagemLinha) any { return e.Fator.String() }), embalagemCol(l, func(*itens.EmbalagemLinha) any { return l.embQtd.String() }),
			embalagemCol(l, func(*itens.EmbalagemLinha) any { return l.embValor.String() }), num.Nz(l.origem),
			l.promoID, num.Nz(l.promoOrigem), l.descPromo.String(), l.descCupom.String(), l.opcional, aceitoOuNulo(l), garantia, flexo.ref(i)); err != nil {
			return Pedido{}, nil, err
		}
	}
	if _, err := tx.Exec(ctx, `DELETE FROM pedido_parcelas WHERE pedido_id = $1`, id); err != nil {
		return Pedido{}, nil, err
	}
	for i, pc := range parcelas {
		var dp *decimal.Decimal
		var da *time.Time
		if pc.descPct.IsPositive() && !pc.descAte.IsZero() {
			dp, da = &pc.descPct, &pc.descAte
		}
		if _, err := tx.Exec(ctx, `INSERT INTO pedido_parcelas (tenant_id, pedido_id, numero, vencimento, valor, forma_id, observacao, vale_id, desconto_pct, desconto_ate, plano_conta_id) VALUES (app_tenant(), $1, $2, $3, $4::numeric, $5, $6, $7, $8, $9, $10)`,
			id, i+1, pc.venc, pc.valor.Round(2).String(), pc.forma, num.Nz(pc.obs), pc.vale, dp, da, pc.plano); err != nil {
			return Pedido{}, nil, err
		}
	}
	if err := flexo.aplicar(ctx, tx, id, etapa, numero); err != nil {
		return Pedido{}, nil, err
	}
	if etapa == Venda {
		var usos map[uuid.UUID]decimal.Decimal
		if cobrarVales {
			usos = usosDeVales(parcelas)
		}
		if err := aplicarVales(ctx, tx, id, numero, usos); err != nil {
			return Pedido{}, nil, err
		}
	}
	if etapa == Venda {
		tinha := antes != nil && antes.EstoqueLancado
		var antigos []mov
		if tinha {
			if antigos, err = movsLancados(ctx, tx, estoqueVenda, id, loja); err != nil {
				return Pedido{}, nil, err
			}
		}
		var porLinha [][]mov
		if sit.LancaEstoque {
			atual, err := obterPedido(ctx, tx, id, false)
			if err != nil {
				return Pedido{}, nil, err
			}
			if porLinha, err = baixaDeItens(ctx, tx, loja, atual.Itens); err != nil {
				return Pedido{}, nil, err
			}
		}
		cli := busca
		if err := lancarEstoque(ctx, tx, id, loja, numero, cli, tinha, antigos, sit.LancaEstoque, juntar(porLinha), cfg.VenderSemEstoque); err != nil {
			return Pedido{}, nil, err
		}
		if err := gravarBaixa(ctx, tx, id, porLinha); err != nil {
			return Pedido{}, nil, err
		}
	}
	if etapa == Orcamento {
		if _, err := tx.Exec(ctx, `UPDATE pedidos SET validade_ate = $2 WHERE id = $1`, id, validadeAte); err != nil {
			return Pedido{}, nil, err
		}
	}

	if err := gravarLiberacoes(ctx, tx, id); err != nil { // GER-01: quem liberou
		return Pedido{}, nil, err
	}
	out, err := obterPedido(ctx, tx, id, false)
	if err != nil {
		return Pedido{}, nil, err
	}
	out.Flex = flexo.efeito()
	out.AvisoAbaixoCusto, out.AvisoPromocao, out.AvisoAprovacao = avisoCusto, avisoPromo, avisoAprovacao
	if etapa == Venda {
		if err := alcadaVenda(ctx, tx, out, antes, concretizadaAntes); err != nil { // ALC-02
			return Pedido{}, nil, err
		}
	}
	if out.AvisoDuplicado, err = avisoDuplicado(ctx, tx, out); err != nil {
		return Pedido{}, nil, err
	}
	if out.AvisoReserva, err = reservarPedido(ctx, tx, out, "gravacao"); err != nil { // OE-32
		return Pedido{}, nil, err
	}

	if cred != nil && antes != nil && situacaoCancela(antes.Situacao) && !situacaoCancela(out.Situacao) {
		cred.reabrindo = true // PERM-16b: voltar de um cancelamento toma o crédito de novo
	}
	if etapa == Venda {
		if err := sincronizarConsumo(ctx, tx, out, false, cred); err != nil {
			return Pedido{}, nil, err
		}
	}
	// PERM-16b: cancelada não reserva, mas passa por fechar para guardar o titular e o que foi liberado (a reativação cobra o resto)
	if antes != nil && situacaoCancela(out.Situacao) {
		if err := consumo.DevolverCredito(ctx, tx, out.ID); err != nil {
			return Pedido{}, nil, err
		}
	}
	if cred != nil {
		if err := cred.fechar(ctx, tx, out); err != nil {
			return Pedido{}, nil, err
		}
	}
	if etapa == Venda {
		var anteriores []ParcelaPedido
		if antes != nil {
			anteriores = antes.Parcelas
		}
		if out.AvisoLimite, err = sincronizarFinanceiro(ctx, tx, out, out.Situacao.LancaFinanceiro && !importado, anteriores...); err != nil {
			return Pedido{}, nil, err
		}
	}
	var avisar *uuid.UUID
	if !importado && (antes == nil || antes.Situacao.ID != out.Situacao.ID) { // histórico não manda mensagem nem nota
		avisar = &out.Situacao.ID
	}
	if novo {
		det := map[string]any{"numero": numero, "cliente": out.ClienteNome, "total": out.Total, "situacao": out.Situacao.Nome, "etapa": etapa}
		if copiaDe != nil {
			det["copia_de"] = copiaDe.String()
		}
		return out, avisar, audit.Log(ctx, tx, "pedido", id, "criado", det)
	}
	det := map[string]any{"total": map[string]string{"de": antes.Total, "para": out.Total}}
	if antes.Situacao.ID != out.Situacao.ID {
		det["situacao"] = map[string]string{"de": antes.Situacao.Nome, "para": out.Situacao.Nome}
	}
	return out, avisar, audit.Log(ctx, tx, "pedido", id, "atualizado", det)
}

func temItem(p Pedido, id uuid.UUID) bool {
	for _, it := range p.Itens {
		if it.ItemID == id {
			return true
		}
	}
	return false
}

// itemInputDe refaz o input de uma linha já gravada. Linha digitada numa embalagem (OE-10) volta como foi digitada (embalagem,
// quantidade e valor da embalagem): refazer a partir da quantidade base e do valor unitário arredondado em 4 casas derrubaria
// o total em centavos (100 cx × 12 a R$ 20,50 = R$ 2.050,00 viraria R$ 2.049,96) e apagaria as colunas da embalagem.
func itemInputDe(it PedidoItem) PedidoItemInput {
	in := PedidoItemInput{ItemID: it.ItemID, Detalhes: it.Detalhes, Quantidade: it.Quantidade, TabelaID: it.TabelaID, ValorUnit: it.ValorUnit, Desconto: it.Desconto, DescontoTipo: it.DescontoTipo, PrecoOrigem: preservaManual(it.PrecoOrigem), Opcional: it.Opcional, OpcionalAceito: it.OpcionalAceito}
	if it.EmCaixa() && it.EmbalagemQuantidade != "" && it.EmbalagemValor != "" {
		// sem id: a embalagem saiu do cadastro e a linha segue na caixa gravada
		in.EmbalagemID, in.Fator, in.Quantidade, in.ValorUnit = it.EmbalagemID, it.EmbalagemFator, it.EmbalagemQuantidade, it.EmbalagemValor
	}
	return in
}

// travarCampos mantém itens, transporte, total e pagamento do documento travado.
func travarCampos(in PedidoInput, a Pedido) PedidoInput {
	in.Itens = make([]PedidoItemInput, len(a.Itens))
	for i, it := range a.Itens {
		in.Itens[i] = itemInputDe(it)
		in.Itens[i].Lotes = lotesInput(it.lotesEscolhidos)
	}
	in.TransportadoraID, in.Frete, in.EnderecoEntrega, in.EntregaNaNFe = a.TransportadoraID, a.Frete, a.EnderecoEntrega, a.EntregaNaNFe
	in.Desconto, in.DescontoTipo, in.Condicao, in.CondicaoPagamentoID = a.Desconto, a.DescontoTipo, a.Condicao, a.CondicaoPagamentoID
	in.Parcelas = make([]ParcelaPedidoInput, len(a.Parcelas))
	for i, p := range a.Parcelas {
		in.Parcelas[i] = parcelaInputDe(p)
	}
	in.Tipo = a.Tipo
	return in
}

// parcelaInputDe devolve a parcela gravada como entrada, com o desconto por antecipação (OE-11).
func parcelaInputDe(p ParcelaPedido) ParcelaPedidoInput {
	in := ParcelaPedidoInput{Vencimento: p.Vencimento, Valor: p.Valor, FormaID: p.FormaID, Observacao: p.Observacao, ValeCodigo: p.ValeCodigo, PlanoContaID: p.PlanoContaID}
	if p.DescontoPct != nil && p.DescontoAte != nil {
		in.DescontoPct, in.DescontoAte = *p.DescontoPct, *p.DescontoAte
	}
	return in
}

// descontoValores é o bruto e o desconto total (linhas e geral) de um pedido gravado. A linha opcional não aceita fica de fora, como no
// total e na impressão digital da alçada.
func descontoValores(p Pedido) (bruto, desc decimal.Decimal) {
	for _, it := range p.Itens {
		if !it.contaNoTotal() {
			continue
		}
		q := num.DecOuZero(it.Quantidade)
		v := num.DecOuZero(it.ValorUnit)
		st := num.DecOuZero(it.Subtotal)
		bruto = bruto.Add(q.Mul(v))
		desc = desc.Add(q.Mul(v).Sub(st))
	}
	dv := num.DecOuZero(p.DescontoValor)
	return bruto, desc.Add(dv)
}

func descontoPct(p Pedido) decimal.Decimal {
	bruto, desc := descontoValores(p)
	if !bruto.IsPositive() {
		return decimal.Zero
	}
	return desc.Div(bruto).Mul(decimal.NewFromInt(100)).Round(2)
}

// descontoEmVigor é o limite de desconto no pedido que vale agora para quem está gravando: em compat, a coluna de hoje.
func descontoEmVigor(ctx context.Context, tx pgx.Tx, loja uuid.UUID) (acesso.LimiteEfetivo, error) {
	var max *decimal.Decimal
	// lê só desconto_max_pct do funcionário do usuário (não o id): por isso não usa db.FuncionarioDoUsuario
	_, err := db.Opcional(tx.QueryRow(ctx, `SELECT desconto_max_pct FROM funcionarios WHERE user_id = $1 AND deleted_at IS NULL`, authctx.Atual(ctx).Beneficiado()), &max)
	if err != nil {
		return acesso.LimiteEfetivo{}, err
	}
	return acesso.LimiteEmVigor(ctx, tx, authctx.Atual(ctx), loja, acesso.LimiteDescontoPedido, acesso.LimiteLegado(acesso.LimiteDescontoPedido, max, nil), time.Now())
}

// conferirDesconto aplica o "desconto máximo" do funcionário logado; acima dele, só com código de gerente.
// O código já foi conferido (e o Argon2id já rodou) antes da transação, em Service.autorizacaoGerente.
// Em compat vale só a coluna de hoje (funcionarios.desconto_max_pct). Nos módulos em modo «ativo» vale o limite resolvido pela hierarquia
// (PERM-08: empresa, loja, grupos e pessoa, com os tetos): acima do livre pede o código de gerente, e acima do teto não há código que valha.
func conferirDesconto(ctx context.Context, tx pgx.Tx, f apperr.Fields, pct decimal.Decimal, codigo, complemento string, loja uuid.UUID) error {
	dono := authctx.Atual(ctx).Beneficiado() // a chave de API vale o desconto máximo de quem a criou (SEG-20)
	if dono == uuid.Nil || !pct.IsPositive() {
		return nil
	}
	ef, err := descontoEmVigor(ctx, tx, loja)
	if err != nil {
		return err
	}
	switch ef.Classificar(pct) {
	case acesso.FaixaLivre:
		return nil
	case acesso.FaixaNegado:
		f.Add("desconto", fmt.Sprintf("Desconto de %s%% acima do máximo permitido para você (%s%%): o código de gerente não autoriza este valor.", pct.StringFixed(2), ef.Teto.StringFixed(2))+complemento)
		return nil
	}
	if strings.TrimSpace(codigo) != "" {
		if !codigoGerenteValido(ctx, codigo) {
			f.Add("codigo_gerente", "Código de gerente inválido.")
			anotarExigencia(ctx, apperr.CodigoGerenteExigido)
		} else {
			registrarLiberacao(ctx, LibDesconto, pct.StringFixed(2)+"%")
		}
		return nil
	}
	f.Add("desconto", fmt.Sprintf("Desconto de %s%% acima do seu limite (%s%%). %s", pct.StringFixed(2), ef.Livre.StringFixed(2), pecaGerente(ctx))+complemento)
	anotarExigencia(ctx, apperr.CodigoGerenteExigido)
	return nil
}

// ---------- Estoque ----------
//
// A baixa de venda segue duas regras:
//   - o estorno devolve o que os movimentos de estoque registram (movsLancados), nunca o cadastro atual: a
//     composição do kit e o "Movimenta estoque?" podem ter mudado depois;
//   - a venda guarda em pedido_itens.estoque_baixado o que cada linha baixou. A linha que não mudou mantém essa
//     baixa e a devolução parcial devolve dela, na proporção da quantidade.

type mov struct {
	ItemID uuid.UUID           `json:"item_id"`
	Qtd    decimal.Decimal     `json:"quantidade"`
	Custo  decimal.Decimal     `json:"custo"`
	Lotes  []movimento.LoteQtd `json:"lotes,omitempty"` // OE-26: lotes que o usuário escolheu para a linha
}

// mesmoSaldo diz se a lista a e a lista b somam a mesma quantidade em cada chave (sem depender da ordem, da repetição nem da
// escala dos decimais). É a conta única de mesmaBaixa (chave = item) e de mesmosLotes (chave = lote).
func mesmoSaldo[T any, K comparable](a, b []T, chave func(T) K, qtd func(T) decimal.Decimal) bool {
	soma := map[K]decimal.Decimal{}
	for _, x := range a {
		soma[chave(x)] = soma[chave(x)].Add(qtd(x))
	}
	for _, x := range b {
		soma[chave(x)] = soma[chave(x)].Sub(qtd(x))
	}
	for _, q := range soma {
		if !q.IsZero() {
			return false
		}
	}
	return true
}

// mesmaBaixa compara o saldo por item, sem depender da ordem das linhas nem do custo.
func mesmaBaixa(a, b []mov) bool {
	return mesmoSaldo(a, b, func(m mov) uuid.UUID { return m.ItemID }, func(m mov) decimal.Decimal { return m.Qtd })
}

// movsLinhas: o que a venda baixa. Serviços não têm estoque; kit baixa os componentes.
func movsLinhas(ctx context.Context, tx pgx.Tx, loja uuid.UUID, ls []linha) ([]mov, error) {
	out := []mov{}
	for _, l := range ls {
		if l.tipo != "produto" {
			continue
		}
		var proprio bool
		if l.composicao {
			if err := tx.QueryRow(ctx, `SELECT estoque_proprio_kit FROM itens WHERE id=$1`, l.itemID).Scan(&proprio); err != nil {
				return nil, err
			}
		}
		if !l.composicao || proprio {
			out = append(out, mov{ItemID: l.itemID, Qtd: l.qtd, Custo: l.custo, Lotes: l.lotes})
			continue
		}
		rows, err := tx.Query(ctx, `SELECT c.componente_id, c.quantidade, `+movimento.CustoLojaSQL("$2")+` FROM item_componentes c JOIN itens i ON i.id = c.componente_id WHERE c.item_id = $1 ORDER BY i.nome`, l.itemID, loja)
		if err != nil {
			return nil, err
		}
		comps, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (mov, error) {
			var m mov
			err := r.Scan(&m.ItemID, &m.Qtd, &m.Custo)
			m.Qtd = m.Qtd.Mul(l.qtd)
			return m, err
		})
		if err != nil {
			return nil, err
		}
		out = append(out, comps...)
	}
	return out, nil
}

// soMovimenta tira os itens marcados "Movimenta estoque? Não": o que sobra é o que de fato sai do estoque.
func soMovimenta(ctx context.Context, tx pgx.Tx, ms []mov) ([]mov, error) {
	out := []mov{}
	for _, m := range ms {
		var movimenta bool
		if err := tx.QueryRow(ctx, `SELECT movimenta_estoque FROM itens WHERE id = $1`, m.ItemID).Scan(&movimenta); err != nil {
			return nil, err
		}
		if movimenta {
			out = append(out, m)
		}
	}
	return out, nil
}

// baixaDeItens: o que cada linha baixa do estoque. A linha com baixa gravada usa essa baixa; as outras, o cadastro atual.
func baixaDeItens(ctx context.Context, tx pgx.Tx, loja uuid.UUID, itens []PedidoItem) ([][]mov, error) {
	out := make([][]mov, len(itens))
	for i, it := range itens {
		if it.estoqueBaixado != nil {
			out[i] = comLotes(it.estoqueBaixado, it)
			continue
		}
		q := num.DecOuZero(it.Quantidade)
		c := num.DecOuZero(it.CustoUnit)
		var comp bool
		if it.Tipo == "produto" {
			if err := tx.QueryRow(ctx, `SELECT possui_composicao FROM itens WHERE id = $1`, it.ItemID).Scan(&comp); err != nil {
				return nil, err
			}
		}
		ms, err := movsLinhas(ctx, tx, loja, []linha{{itemID: it.ItemID, tipo: it.Tipo, qtd: q, custo: c, composicao: comp}})
		if err != nil {
			return nil, err
		}
		if out[i], err = soMovimenta(ctx, tx, ms); err != nil {
			return nil, err
		}
		out[i] = comLotes(out[i], it)
	}
	return out, nil
}

// comLotes põe os lotes escolhidos na linha que baixa o próprio produto (kit baixa os componentes, que não têm escolha).
func comLotes(ms []mov, it PedidoItem) []mov {
	if len(it.lotesEscolhidos) == 0 || len(ms) != 1 || ms[0].ItemID != it.ItemID {
		return ms
	}
	out := []mov{ms[0]}
	out[0].Lotes = it.lotesEscolhidos
	return out
}

func juntar(porLinha [][]mov) []mov {
	out := []mov{}
	for _, ms := range porLinha {
		out = append(out, ms...)
	}
	return out
}

// movsLancados lê a baixa ainda não estornada do documento, preservando item, quantidade e custo registrados.
// O chamador mantém o documento bloqueado durante a leitura e o relançamento.
func movsLancados(ctx context.Context, tx pgx.Tx, o origemEstoque, id, loja uuid.UUID) ([]mov, error) {
	rows, err := tx.Query(ctx, `SELECT item_id,
		sum(CASE WHEN origem = $3 THEN quantidade ELSE -quantidade END) AS quantidade,
		custo_unit FROM estoque_movimentos
		WHERE origem_id = $1 AND loja_id = $2 AND origem IN ($3, $4)
		GROUP BY item_id, custo_unit
		HAVING sum(CASE WHEN origem = $3 THEN quantidade ELSE -quantidade END) > 0
		ORDER BY item_id, custo_unit`, id, loja, o.origem, o.estorno)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (mov, error) {
		var m mov
		err := r.Scan(&m.ItemID, &m.Qtd, &m.Custo)
		return m, err
	})
}

// mesmaLinha: a linha regravada é o mesmo item na mesma quantidade.
func mesmaLinha(it PedidoItem, l linha) bool {
	q := num.DecOuZero(it.Quantidade)
	return it.ItemID == l.itemID && it.Tipo == l.tipo && q.Equal(l.qtd) && mesmosLotes(it.lotesEscolhidos, l.lotes)
}

// mesmosLotes compara a escolha de lotes de duas linhas, sem depender da ordem.
func mesmosLotes(a, b []movimento.LoteQtd) bool {
	return mesmoSaldo(a, b, func(l movimento.LoteQtd) uuid.UUID { return l.LoteID }, func(l movimento.LoteQtd) decimal.Decimal { return l.Qtd })
}

func lotesJSON(ls []movimento.LoteQtd) []byte {
	if len(ls) == 0 {
		return nil
	}
	raw, _ := json.Marshal(ls)
	return raw
}

// baixaJSON: o valor de pedido_itens.estoque_baixado. NULL = a linha não baixou; [] = baixou nada (serviço, item sem estoque).
func baixaJSON(ms []mov) []byte {
	if ms == nil {
		return nil
	}
	raw, _ := json.Marshal(ms)
	return raw
}

// gravarBaixa guarda o que cada linha da venda baixou; porLinha nil limpa (a venda não baixa mais).
func gravarBaixa(ctx context.Context, tx pgx.Tx, pedidoID uuid.UUID, porLinha [][]mov) error {
	if porLinha == nil {
		_, err := tx.Exec(ctx, `UPDATE pedido_itens SET estoque_baixado = NULL WHERE pedido_id = $1`, pedidoID)
		return err
	}
	for i, ms := range porLinha {
		if ms == nil {
			ms = []mov{}
		}
		if _, err := tx.Exec(ctx, `UPDATE pedido_itens SET estoque_baixado = $3 WHERE pedido_id = $1 AND ordem = $2`, pedidoID, i+1, baixaJSON(ms)); err != nil {
			return err
		}
	}
	return nil
}

// baixaDaVenda: o que cada linha de uma venda lançada baixou, para a devolução. Uma venda anterior ao histórico por linha
// só passa se o cadastro atual bate com os movimentos lançados; nesse caso o histórico é gravado.
func baixaDaVenda(ctx context.Context, tx pgx.Tx, p Pedido) ([][]mov, error) {
	porLinha, err := baixaDeItens(ctx, tx, p.LojaID, p.Itens)
	if err != nil {
		return nil, err
	}
	completo := true
	for _, it := range p.Itens {
		completo = completo && it.estoqueBaixado != nil
	}
	if completo {
		return porLinha, nil
	}
	lancados, err := movsLancados(ctx, tx, estoqueVenda, p.ID, p.LojaID)
	if err != nil {
		return nil, err
	}
	if !mesmaBaixa(lancados, juntar(porLinha)) {
		return nil, apperr.Conflict("Esta venda é anterior ao histórico da baixa por linha e a composição dos itens mudou desde então. Confira e ajuste o estoque manualmente.")
	}
	return porLinha, gravarBaixa(ctx, tx, p.ID, porLinha)
}

// origemEstoque diz como um documento aparece no estoque: origem do movimento, do estorno, os textos e a tabela que guarda estoque_lancado.
type origemEstoque struct{ origem, estorno, texto, textoEstorno, tabela string }

var (
	estoqueVenda = origemEstoque{"venda", "estorno_venda", "Venda nº %d", "Estorno da venda nº %d", "pedidos"}
)

// lancarEstoque estorna o que a venda tinha baixado e baixa de novo só quando algo mudou.
func lancarEstoque(ctx context.Context, tx pgx.Tx, pedidoID, loja uuid.UUID, numero int64, cliente string, tinha bool, antigos []mov, deve bool, novos []mov, negativo bool) error {
	return lancarEstoqueDe(ctx, tx, estoqueVenda, pedidoID, loja, numero, cliente, tinha, antigos, deve, novos, negativo)
}

// lancarEstoqueDe: antigos vêm de movsLancados (movimentos reais); novos, do que o documento baixa agora.
func lancarEstoqueDe(ctx context.Context, tx pgx.Tx, o origemEstoque, pedidoID, loja uuid.UUID, numero int64, cliente string, tinha bool, antigos []mov, deve bool, novos []mov, negativo bool) error {
	if tinha && deve && mesmaBaixa(antigos, novos) {
		mudou, err := lotesMudaram(ctx, tx, pedidoID, loja, novos)
		if err != nil {
			return err
		}
		if !mudou {
			return nil
		}
	}
	if !tinha && !deve {
		return nil
	}
	// OE-32: os saldos são travados todos juntos e em ordem de produto, a mesma de reserva.Definir, e a baixa segue essa ordem: baixa e
	// reserva simultâneas do mesmo conjunto de produtos nunca se esperam em círculo
	antigos, novos = ordenarMovs(antigos), ordenarMovs(novos)
	ids := make([]uuid.UUID, 0, len(antigos)+len(novos))
	for _, m := range antigos {
		ids = append(ids, m.ItemID)
	}
	for _, m := range novos {
		ids = append(ids, m.ItemID)
	}
	if err := movimento.TravarSaldos(ctx, tx, loja, ids); err != nil {
		return err
	}
	var dia *time.Time
	if err := tx.QueryRow(ctx, `SELECT coalesce(data_venda, data_orcamento) FROM `+o.tabela+` WHERE id = $1`, pedidoID).Scan(&dia); err != nil && err != pgx.ErrNoRows {
		return err
	}
	if dia != nil {
		if err := fechamento.Conferir(ctx, tx, fechamento.Estoque, *dia); err != nil {
			return err
		}
	}
	if tinha {
		if err := semDevolucao(ctx, tx, pedidoID, numero); err != nil {
			return err
		}
		for _, m := range antigos {
			// Estorna movimentos reais, mesmo que o item tenha deixado de movimentar estoque.
			if _, err := movimento.Aplicar(ctx, tx, movimento.Mov{LojaID: loja, ItemID: m.ItemID, Tipo: movimento.Entrada, Qtd: m.Qtd, Custo: m.Custo,
				Origem: o.estorno, OrigemID: &pedidoID, Numero: numero, Entidade: cliente, Desc: fmt.Sprintf(o.textoEstorno, numero),
				PermiteNegativo: true, DocID: &pedidoID, DeDoc: true}); err != nil { // OE-26: volta aos lotes de onde saiu
				return err
			}
		}
	}
	if deve {
		for _, m := range novos {
			if _, err := movimento.Aplicar(ctx, tx, movimento.Mov{LojaID: loja, ItemID: m.ItemID, Tipo: movimento.Saida, Qtd: m.Qtd, Custo: m.Custo,
				Origem: o.origem, OrigemID: &pedidoID, Numero: numero, Entidade: cliente, Desc: fmt.Sprintf(o.texto, numero),
				SoSeMovimenta: true, PermiteNegativo: negativo, Lotes: m.Lotes, BloqueiaVencido: true}); err != nil {
				return err
			}
		}
	}
	_, err := tx.Exec(ctx, `UPDATE `+o.tabela+` SET estoque_lancado = $2 WHERE id = $1`, pedidoID, deve)
	return err
}

// ordenarMovs ordena por produto (estável: a ordem das linhas do mesmo produto não muda), numa cópia.
func ordenarMovs(ms []mov) []mov {
	out := slices.Clone(ms)
	slices.SortStableFunc(out, func(a, b mov) int { return strings.Compare(a.ItemID.String(), b.ItemID.String()) })
	return out
}

// lotesMudaram diz se a venda que já baixou tem agora uma escolha de lotes diferente da que a baixa usou (aí a baixa é refeita).
func lotesMudaram(ctx context.Context, tx pgx.Tx, pedidoID, loja uuid.UUID, novos []mov) (bool, error) {
	porItem := map[uuid.UUID][]movimento.LoteQtd{}
	for _, m := range novos {
		porItem[m.ItemID] = append(porItem[m.ItemID], m.Lotes...)
	}
	for _, item := range ordem.UUIDs(porItem) { // ordem fixa: o erro é sempre o do menor item (ROB-80)
		escolhidos := porItem[item]
		if len(escolhidos) == 0 {
			continue
		}
		atuais, err := movimento.LotesLiquidos(ctx, tx, pedidoID, item, loja, nil, movimento.Saida)
		if err != nil {
			return false, err
		}
		if !mesmosLotes(atuais, escolhidos) {
			return true, nil
		}
	}
	return false, nil
}

// preencherLotes põe, em cada linha de produto que controla lote, os lotes escolhidos ou, na venda que já baixou, os que a baixa usou
// (a baixa é por produto: só aparece quando o produto está numa linha só).
func preencherLotes(ctx context.Context, tx pgx.Tx, p *Pedido) error {
	ids := []uuid.UUID{}
	for _, it := range p.Itens {
		for _, l := range it.lotesEscolhidos {
			ids = append(ids, l.LoteID)
		}
	}
	vezes := map[uuid.UUID]int{}
	for _, it := range p.Itens {
		if it.ControlaLote {
			vezes[it.ItemID]++
		}
	}
	derivados := map[uuid.UUID][]movimento.LoteQtd{}
	if p.EstoqueLancado {
		for _, item := range ordem.UUIDs(vezes) { // ordem fixa: o erro é sempre o do menor item e os lotes entram sempre na mesma ordem (ROB-80)
			if vezes[item] != 1 {
				continue
			}
			ls, err := movimento.LotesLiquidos(ctx, tx, p.ID, item, p.LojaID, nil, movimento.Saida)
			if err != nil {
				return err
			}
			derivados[item] = ls
			for _, l := range ls {
				ids = append(ids, l.LoteID)
			}
		}
	}
	if len(ids) == 0 {
		return nil
	}
	info := map[uuid.UUID]dadosLote{}
	rows, err := tx.Query(ctx, `SELECT id, codigo, validade FROM item_lotes WHERE id = ANY($1)`, ids)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id uuid.UUID
		var cod string
		var val *time.Time
		if err := rows.Scan(&id, &cod, &val); err != nil {
			rows.Close()
			return err
		}
		d := dadosLote{codigo: cod}
		if val != nil {
			d.validade = val.Format("2006-01-02")
		}
		info[id] = d
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for i := range p.Itens {
		it := &p.Itens[i]
		origem, escolhido := it.lotesEscolhidos, true
		if len(origem) == 0 && it.ControlaLote {
			origem, escolhido = derivados[it.ItemID], false
		}
		if !escolhido { // a baixa guarda a ordem de saída da devolução; aqui o que vence primeiro vem primeiro
			sort.SliceStable(origem, func(a, b int) bool {
				va, vb := info[origem[a].LoteID].validade, info[origem[b].LoteID].validade
				if va == "" || vb == "" {
					return va != "" && vb == ""
				}
				return va < vb
			})
		}
		it.Lotes = append(it.Lotes, lotesLidos(origem, info, escolhido)...)
	}
	return nil
}

// dadosLote é o que a resposta mostra do cadastro de um lote.
type dadosLote struct{ codigo, validade string }

// lotesLidos monta os lotes de uma linha na resposta. O pedido gravado antes do ROB-129 pode ter o mesmo lote repetido na linha,
// então a junção vale também na leitura: sem ela o modal de lotes da web fica só com a última quantidade.
func lotesLidos(origem []movimento.LoteQtd, info map[uuid.UUID]dadosLote, escolhido bool) []LoteEscolhido {
	out := []LoteEscolhido{}
	for _, l := range movimento.JuntarLotes(origem) {
		out = append(out, LoteEscolhido{LoteID: l.LoteID, Codigo: info[l.LoteID].codigo, Validade: info[l.LoteID].validade, Quantidade: l.Qtd.String(), Escolhido: escolhido})
	}
	return out
}

func (s *Service) relancar(ctx context.Context, tx pgx.Tx, p Pedido, deve bool) error {
	if !p.EstoqueLancado && !deve {
		return nil
	}
	var antigos []mov
	var porLinha [][]mov
	var err error
	if p.EstoqueLancado {
		if antigos, err = movsLancados(ctx, tx, estoqueVenda, p.ID, p.LojaID); err != nil {
			return err
		}
	}
	if deve {
		if porLinha, err = baixaDeItens(ctx, tx, p.LojaID, p.Itens); err != nil {
			return err
		}
	}
	cfg, err := lerConfig(ctx, tx)
	if err != nil {
		return err
	}
	cli := strings.TrimSpace(p.ClienteFantasia)
	if cli == "" {
		cli = p.ClienteNome
	}
	var numero int64
	if p.NumeroVenda != nil {
		numero = *p.NumeroVenda
	}
	if err := lancarEstoque(ctx, tx, p.ID, p.LojaID, numero, cli, p.EstoqueLancado, antigos, deve, juntar(porLinha), cfg.VenderSemEstoque); err != nil {
		return err
	}
	return gravarBaixa(ctx, tx, p.ID, porLinha)
}

// ---------- Situação, gerar venda, cópia, exclusão, agrupar ----------

// TrocarSituacao muda só a situação da etapa (vale até para documento travado), respeitando os grupos bloqueados.
func (s *Service) TrocarSituacao(ctx context.Context, etapa string, id, situacaoID uuid.UUID) (Pedido, error) {
	return s.TrocarSituacaoComCodigo(ctx, etapa, id, situacaoID, "", nil)
}

// TrocarSituacaoComCodigo é o TrocarSituacao com o código de gerente que libera, só desta troca, a venda que estoura o limite de crédito (OE-06).
func (s *Service) TrocarSituacaoComCodigo(ctx context.Context, etapa string, id, situacaoID uuid.UUID, codigoGerente string, versao *time.Time) (Pedido, error) {
	if err := perms.Require(ctx, perm(etapa, "editar")); err != nil {
		return Pedido{}, err
	}
	return s.trocarSituacao(ctx, etapa, id, situacaoID, codigoGerente, versao, nil)
}

// TrocarSituacaoDaEntrega é a troca de situação da venda feita pela entrega (LX-07): as mesmas regras, automações e avisos de
// TrocarSituacao, mas SEM conferir `vendas.vendas.editar`; o chamador (a entrega) já conferiu a permissão de entregas.
// Trocar para a situação em que a venda já está não faz nada (as automações não rodam duas vezes).
//
// `esperada` é a situação em que a venda estava quando a entrega decidiu mexer: se mudou desde então (o escritório cancelou, devolveu ou
// escolheu outra), nada muda e volta `ErrSituacaoDiferente`. A conferência é feita com o pedido travado, junto da troca.
func (s *Service) TrocarSituacaoDaEntrega(ctx context.Context, id, situacaoID uuid.UUID, esperada *uuid.UUID) (Pedido, error) {
	return s.trocarSituacao(ctx, Venda, id, situacaoID, "", nil, esperada)
}

// ErrSituacaoDiferente: a venda já não está na situação que o chamador esperava.
var ErrSituacaoDiferente = errors.New("a situação da venda mudou")

func (s *Service) trocarSituacao(ctx context.Context, etapa string, id, situacaoID uuid.UUID, codigoGerente string, versao *time.Time, esperada *uuid.UUID) (Pedido, error) {
	if err := etapaValida(etapa); err != nil { // etapa vira parte do nome da coluna (situacao_<etapa>_id): só orcamento ou venda chega ao SQL
		return Pedido{}, err
	}
	codigoGerente = codigoEfetivo(ctx, codigoGerente)
	ctx, err := s.autorizacaoGerente(ctx, codigoGerente)
	if err != nil {
		return Pedido{}, err
	}
	var out Pedido
	mudou := false
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		p, err := obterPedido(ctx, tx, id, true)
		if err != nil {
			return err
		}
		if err := aprovacao.ConferirRetrato(ctx, tx, id); err != nil { // Q14
			return err
		}
		if etapa == Venda && p.Etapa != Venda {
			return apperr.NotFound("Venda")
		}
		if etapa == Orcamento && p.Etapa != Orcamento {
			return apperr.Conflict(fmt.Sprintf("Este orçamento já foi convertido na venda nº %d; a situação do orçamento é mantida.", *p.NumeroVenda))
		}
		if err := edicao.Conferir(versao, p.AtualizadoEm); err != nil {
			return err
		}
		if esperada != nil && p.Situacao.ID != *esperada && p.Situacao.ID != situacaoID {
			return ErrSituacaoDiferente
		}
		if p.Situacao.ID == situacaoID {
			out = p
			return nil
		}
		if err := fechado(ctx, tx, p); err != nil {
			return err
		}
		if err := situacoes.ChecarBloqueio(ctx, tx, situacoes.Pedido, p.Situacao.ID, "alterar a situação de documentos"); err != nil {
			return err
		}
		nova, err := obterSituacao(ctx, tx, situacaoID)
		if err != nil || nova.Etapa != etapa {
			return apperr.Invalid(map[string]string{"situacao_id": "Escolha uma situação de " + nomeEtapa(etapa) + "."})
		}
		if etapa == Venda {
			if err := janelaVenda(ctx, tx, p, situacaoCancela(nova)); err != nil {
				return err
			}
		}
		if p.Importado {
			nova.LancaEstoque, nova.LancaFinanceiro = false, false
		}
		if etapa == Venda && nova.LancaEstoque && !p.EstoqueLancado && p.Condicao == "sem" {
			cfg, err := lerConfig(ctx, tx)
			if err != nil {
				return err
			}
			if !cfg.VenderSemPagamento {
				return apperr.Conflict("Informe o pagamento antes de concretizar a venda.")
			}
		}
		// x:ok sql: etapa conferida por etapaValida no início de trocarSituacao (só orcamento ou venda)
		if _, err := tx.Exec(ctx, fmt.Sprintf(`UPDATE pedidos SET situacao_%s_id = $2, updated_at = now() WHERE id = $1`, etapa), id, situacaoID); err != nil {
			return err
		}
		if etapa == Venda {
			// Mantém as parcelas no cancelamento para permitir reativar a mesma venda.
			// Débito, estorno, situação e estoque participam da mesma transação.
			var usos map[uuid.UUID]decimal.Decimal
			if nova.LancaEstoque || nova.LancaFinanceiro {
				usos = map[uuid.UUID]decimal.Decimal{}
				rows, err := tx.Query(ctx, `SELECT vale_id, sum(valor) FROM pedido_parcelas WHERE pedido_id = $1 AND vale_id IS NOT NULL GROUP BY vale_id`, id)
				if err != nil {
					return err
				}
				for rows.Next() {
					var vale uuid.UUID
					var valor decimal.Decimal
					if err := rows.Scan(&vale, &valor); err != nil {
						rows.Close()
						return err
					}
					usos[vale] = valor
				}
				rows.Close()
				if err := rows.Err(); err != nil {
					return err
				}
			}
			if err := aplicarVales(ctx, tx, id, p.Numero(), usos); err != nil {
				return err
			}
			// OE-22: venda cancelada devolve o uso do cupom; reativar a venda gasta de novo (e recusa se o cupom esgotou nesse tempo).
			// OE-22b: «cancelada» é a marca explícita da situação (situacoes_pedido.cancela), não o nome nem a heurística de flags.
			if p.CupomID != nil {
				if situacaoCancela(nova) {
					err = itens.LiberarCupons(ctx, tx, id)
				} else {
					dc := num.DecOuZero(p.DescontoCupom)
					err = itens.ConsumirCupom(ctx, tx, *p.CupomID, id, dc)
					if cupomEsgotado(err) {
						return apperr.InvalidMsg("O cupom " + p.CupomCodigo + " atingiu o limite de usos desde que esta venda foi cancelada. Remova o cupom da venda ou escolha outra situação.")
					}
				}
				if err != nil {
					return err
				}
			}
			if err := s.relancar(ctx, tx, p, nova.LancaEstoque); err != nil {
				return err
			}
		}
		if out, err = obterPedido(ctx, tx, id, false); err != nil {
			return err
		}
		if out.AvisoReserva, err = reservarPedido(ctx, tx, out, "situacao"); err != nil { // OE-32
			return err
		}
		antiga, errAntiga := obterSituacao(ctx, tx, p.Situacao.ID)
		mudouCancelamento := errAntiga == nil && situacaoCancela(antiga) != situacaoCancela(nova)
		if etapa == Venda {
			if err := alcadaVenda(ctx, tx, out, &p, nil); err != nil { // ALC-02
				return err
			}
		}
		var cred *sessaoCredito // PERM-16b: cancelar devolve o crédito pré-autorizado; reativar toma de novo
		if mudouCancelamento && situacaoCancela(nova) {
			if err := consumo.DevolverCredito(ctx, tx, id); err != nil {
				return err
			}
		} else if mudouCancelamento {
			if cred, err = creditoDaReabertura(ctx, tx, out); err != nil {
				return err
			}
		}
		if etapa == Venda {
			if err := sincronizarConsumo(ctx, tx, out, false, cred); err != nil {
				return err
			}
			if out.AvisoLimite, err = sincronizarFinanceiro(ctx, tx, out, nova.LancaFinanceiro); err != nil {
				return err
			}
			// CRM-G11: cancelar a venda tira a verba e o crédito do vendedor; voltar a faturar devolve
			if mudouCancelamento {
				if err := flexSincronizarVenda(ctx, tx, out, nova, false, ""); err != nil {
					return err
				}
			}
		}
		if cred != nil {
			if err := cred.fechar(ctx, tx, out); err != nil {
				return err
			}
		}
		mudou = true
		return audit.Log(ctx, tx, "pedido", id, "situacao_alterada", map[string]any{"de": p.Situacao.Nome, "para": nova.Nome, "etapa": etapa, "cancelada": etapa == Venda && situacaoCancela(nova)})
	})
	if err != nil {
		return out, err
	}
	s.preencherLink(ctx, &out)
	paraSaida(ctx, &out)
	if mudou && !out.Importado { // histórico não manda mensagem nem emite nota
		s.avisarSituacao(ctx, id, situacaoID)
		s.automacaoNotaServico(ctx, id, situacaoID)
	}
	if mudou && !out.Importado {
		out.AvisoFiscal = s.notaDaSituacao(ctx, id, situacaoID)
	}
	return out, nil
}

// GerarVenda converte o orçamento na venda: o MESMO documento ganha o número de venda.
// Situação: a informada, a sugerida pela situação do orçamento ou a padrão de vendas.
func (s *Service) GerarVenda(ctx context.Context, id uuid.UUID, situacaoID *uuid.UUID) (Pedido, error) {
	return s.GerarVendaComCodigo(ctx, id, situacaoID, "")
}

// GerarVendaComCodigo é o GerarVenda com o código de gerente que libera a venda abaixo do custo (OE-03), quando a empresa bloqueia.
func (s *Service) GerarVendaComCodigo(ctx context.Context, id uuid.UUID, situacaoID *uuid.UUID, codigoGerente string) (Pedido, error) {
	if err := perms.Require(ctx, "vendas.vendas.criar"); err != nil {
		return Pedido{}, err
	}
	codigoGerente = codigoEfetivo(ctx, codigoGerente)
	ctx, err := s.autorizacaoGerente(ctx, codigoGerente)
	if err != nil {
		return Pedido{}, err
	}
	var out Pedido
	var sit uuid.UUID
	var avisoCusto string
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		p, err := obterPedido(ctx, tx, id, true)
		if err != nil {
			return err
		}
		if err := aprovacao.ConferirRetrato(ctx, tx, id); err != nil { // Q14
			return err
		}
		if p.Etapa == Venda {
			out = p // já é venda: abre a existente (não duplica)
			return nil
		}
		switch {
		case situacaoID != nil:
			sit = *situacaoID
		case p.Situacao.SugereVendaID != nil:
			sit = *p.Situacao.SugereVendaID
		default:
			if sit, err = situacaoPadrao(ctx, tx, Venda); err != nil {
				return err
			}
		}
		nova, err := obterSituacao(ctx, tx, sit)
		if err != nil || nova.Etapa != Venda {
			return apperr.Invalid(map[string]string{"situacao_id": "Escolha uma situação de venda."})
		}
		if p.Importado {
			nova.LancaEstoque, nova.LancaFinanceiro = false, false
		}
		cfg, err := lerConfig(ctx, tx)
		if err != nil {
			return err
		}
		if p.Condicao == "sem" && !cfg.VenderSemPagamento && !p.Importado {
			return apperr.Conflict("Defina o pagamento do orçamento antes de gerar a venda.")
		}
		// venda abaixo do custo (OE-03): virar venda é o momento em que o bloqueio vale para o orçamento
		if cfg.AbaixoCusto == "avisar" || cfg.AbaixoCusto == "bloquear" {
			copia := p
			preencherMargem(&copia)
			var nomes []string
			for _, it := range copia.Itens {
				if it.AbaixoCusto {
					nomes = append(nomes, it.Nome)
				}
			}
			if len(nomes) > 0 {
				switch {
				case cfg.AbaixoCusto == "avisar" || authctx.Atual(ctx).Can(permAbaixoCusto):
					avisoCusto = avisoAbaixoCusto(ctx, nomes)
				case strings.TrimSpace(codigoGerente) != "":
					if !codigoGerenteValido(ctx, codigoGerente) {
						return apperr.InvalidCode(apperr.CodigoGerenteExigido, map[string]string{"codigo_gerente": "Código de gerente inválido."})
					}
					registrarLiberacao(ctx, LibAbaixoCusto, nomes...)
					avisoCusto = avisoAbaixoCusto(ctx, nomes)
				default:
					return apperr.InvalidCode(apperr.CodigoAbaixoCusto, map[string]string{"codigo_gerente": textoAbaixoCusto(ctx) + " (" + strings.Join(nomes, ", ") + "). " + pecaGerente(ctx)})
				}
			}
		}
		if !foraDosLimites(ctx, p.Importado) {
			ctx, err = acesso.ComLimitesVenda(ctx, tx, p.LojaID, chavesDoPedido)
			if err != nil {
				return err
			}
		}
		if err := conferirClienteVenda(ctx, tx, p.LojaID, true, p.ClienteID, codigoGerente); err != nil { // CAD-04
			return err
		}
		if err := conferirLimitesDaConversao(ctx, tx, p, codigoGerente, situacaoCancela(nova)); err != nil { // PERM-09: recheca ao virar venda
			return err
		}
		if err := fechamento.ConferirDia(ctx, tx, fechamento.Vendas, br.Hoje()); err != nil {
			return err
		}
		numero, err := numeroPara(ctx, tx, Venda, p.LojaID, p.ID, nil)
		if err != nil {
			return err
		}
		// o orçamento vai para a situação que "gera venda", se ainda não estiver nela
		sitOrc := p.Situacao.ID
		if p.Situacao.SugereVendaID == nil {
			var x uuid.UUID
			if err := tx.QueryRow(ctx, `SELECT id FROM situacoes_pedido WHERE etapa = 'orcamento' AND sugere_venda_id IS NOT NULL ORDER BY ordem LIMIT 1`).Scan(&x); err == nil {
				sitOrc = x
			}
		}
		obs := p.Observacoes
		if obs == "" && cfg.TextoObsVenda != "" {
			obs = cfg.TextoObsVenda
		}
		orcamento := p // estado anterior (etapa orçamento), para a alçada de venda; p é relido depois da conversão
		if err := descartarOpcionais(ctx, tx, p); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE pedidos SET etapa = 'venda', numero_venda = $2, situacao_venda_id = $3, situacao_orcamento_id = $4, data_venda = current_date,
				convertido_em = now(), observacoes = $5, busca = busca || ' ' || $6, updated_at = now() WHERE id = $1`, id, numero, sit, sitOrc, num.Nz(obs), fmt.Sprint(numero)); err != nil {
			return err
		}
		if situacaoCancela(nova) { // PERM-16b: virar venda já cancelada não segura crédito
			if err := consumo.DevolverCredito(ctx, tx, id); err != nil {
				return err
			}
		}
		if err := gravarGarantiasDaVenda(ctx, tx, id); err != nil {
			return err
		}
		if p, err = obterPedido(ctx, tx, id, false); err != nil {
			return err
		}
		if p.CupomID != nil { // OE-22: virar venda é quando o cupom gasta o uso
			dc := num.DecOuZero(p.DescontoCupom)
			if err := itens.ConsumirCupom(ctx, tx, *p.CupomID, id, dc); err != nil {
				return err
			}
		}
		if err := s.relancar(ctx, tx, p, nova.LancaEstoque); err != nil {
			return err
		}
		if err := gravarLiberacoes(ctx, tx, id); err != nil { // GER-01: quem liberou
			return err
		}
		if out, err = obterPedido(ctx, tx, id, false); err != nil {
			return err
		}
		if err := flexSincronizarVenda(ctx, tx, out, nova, true, codigoGerente); err != nil {
			return err
		}
		out.AvisoAbaixoCusto = avisoCusto
		if err := alcadaVenda(ctx, tx, out, &orcamento, nil); err != nil { // ALC-02: orçamento virando venda
			return err
		}
		if out.AvisoReserva, err = reservarPedido(ctx, tx, out, "venda_gerada"); err != nil { // OE-32
			return err
		}
		if out.AvisoLimite, err = sincronizarFinanceiro(ctx, tx, out, nova.LancaFinanceiro); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "pedido", id, "venda_gerada", map[string]any{"numero_venda": numero, "situacao": nova.Nome})
	})
	if err != nil {
		return out, err
	}
	s.preencherLink(ctx, &out)
	paraSaida(ctx, &out)
	if sit != uuid.Nil && !out.Importado {
		s.avisarSituacao(ctx, id, sit)
		s.automacaoNotaServico(ctx, id, sit)
	}
	if sit != uuid.Nil && !out.Importado {
		out.AvisoFiscal = s.notaDaSituacao(ctx, id, sit)
	}
	return out, nil
}

// Copiar cria um documento novo da mesma etapa, com os mesmos dados (data de hoje, situação padrão) e as parcelas do original
// com os vencimentos recontados (gravarCopia).
func (s *Service) Copiar(ctx context.Context, etapa string, id uuid.UUID) (Pedido, error) {
	if err := perms.Require(ctx, perm(etapa, "criar")); err != nil {
		return Pedido{}, err
	}
	var out Pedido
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		p, err := obterPedido(ctx, tx, id, false)
		if err != nil {
			return err
		}
		if etapa == Venda {
			if err := recusarCopiaDeBloqueado(ctx, tx, p.ClienteID); err != nil { // CAD-04
				return err
			}
		}
		in := inputDe(p)
		in.Data, in.SituacaoID, in.Numero = br.Hoje(), nil, nil
		in.Condicao, in.Parcelas = p.Condicao, nil
		if p.Condicao == "parcelado" {
			in.Condicao = "avista"
		}
		in.semRegras, in.extrasDaOrigem = true, p.CamposExtras
		semCaixaGravada(in.Itens, p.Itens)
		var aviso string
		if in.precoDeHoje, aviso, err = caixaTrocadaNaCopia(ctx, tx, in.Itens, p.Itens); err != nil {
			return err
		}
		out, err = s.gravarCopia(ctx, tx, etapa, p, in)
		out.AvisoPrecoHoje = aviso
		return err
	})
	s.preencherLink(ctx, &out)
	paraSaida(ctx, &out)
	return out, err
}

func inputDe(p Pedido) PedidoInput {
	in := PedidoInput{Tipo: p.Tipo, ClienteID: p.ClienteID, VendedorID: p.VendedorID, CanalID: p.CanalID, CentroCustoID: p.CentroCustoID,
		Validade: p.Validade, PrazoEntrega: p.PrazoEntrega, AosCuidados: p.AosCuidados, Introducao: p.Introducao, TransportadoraID: p.TransportadoraID,
		Frete: p.Frete, EnderecoEntrega: p.EnderecoEntrega, EntregaNaNFe: p.EntregaNaNFe, Desconto: p.Desconto, DescontoTipo: p.DescontoTipo, ExibirTotal: &p.ExibirTotal,
		Condicao: p.Condicao, Observacoes: p.Observacoes, ObservacoesInternas: p.ObservacoesInternas, CamposExtras: p.CamposExtras}
	for _, it := range p.Itens {
		in.Itens = append(in.Itens, itemInputDe(it))
	}
	for _, pc := range p.Parcelas {
		in.Parcelas = append(in.Parcelas, ParcelaPedidoInput{Vencimento: pc.Vencimento, Valor: pc.Valor, FormaID: pc.FormaID, Observacao: pc.Observacao, PlanoContaID: pc.PlanoContaID})
	}
	return in
}

// Excluir: na lista de vendas, uma venda que veio de orçamento VOLTA a ser só o orçamento
// (o estoque é estornado); sem orçamento, o documento é excluído. Na lista de orçamentos,
// o que já virou venda não pode ser excluído.
func (s *Service) Excluir(ctx context.Context, etapa string, ids []uuid.UUID) (int, error) {
	return s.excluir(ctx, etapa, ids, nil)
}

// ExcluirNaVersao apaga um documento só se ele ainda está na versão lida (conferida com a linha travada): o que mudou fora não é apagado.
func (s *Service) ExcluirNaVersao(ctx context.Context, etapa string, id uuid.UUID, versao time.Time) error {
	_, err := s.excluir(ctx, etapa, []uuid.UUID{id}, &versao)
	return err
}

func (s *Service) excluir(ctx context.Context, etapa string, ids []uuid.UUID, versao *time.Time) (int, error) {
	if err := perms.Require(ctx, perm(etapa, "excluir")); err != nil {
		return 0, err
	}
	n := 0
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		// CRM-G11: as travas de saldo dos vendedores entram em ordem, antes do laço (duas exclusões em lote não se prendem)
		if err := flex.TravarDosPedidos(ctx, tx, ids); err != nil {
			return err
		}
		for _, id := range ids {
			p, err := obterPedido(ctx, tx, id, true)
			if err != nil {
				return err
			}
			if err := edicao.Conferir(versao, p.AtualizadoEm); err != nil {
				return err
			}
			if etapa == Orcamento && p.Etapa == Venda {
				return apperr.Conflict(fmt.Sprintf("O orçamento nº %d foi convertido na venda nº %d. Exclua a venda antes.", *p.NumeroOrcamento, *p.NumeroVenda))
			}
			if etapa == Venda && p.Etapa != Venda {
				return apperr.NotFound("Venda")
			}
			if !p.Situacao.PermiteEdicao {
				return apperr.Conflict(fmt.Sprintf("O documento nº %d está em %s, que não permite edição.", p.Numero(), p.Situacao.Nome))
			}
			if err := situacoes.ChecarBloqueio(ctx, tx, situacoes.Pedido, p.Situacao.ID, "alterar a situação de documentos"); err != nil {
				return err
			}
			if err := fechado(ctx, tx, p); err != nil {
				return err
			}
			if etapa == Venda {
				if err := s.relancar(ctx, tx, p, false); err != nil {
					return err
				}
				if err := janelaVenda(ctx, tx, p, true); err != nil {
					return err
				}
				if err := sincronizarConsumo(ctx, tx, p, true, nil); err != nil {
					return err
				}
				if _, err := sincronizarFinanceiro(ctx, tx, p, false); err != nil {
					return err
				}
				if err := liberarVales(ctx, tx, p); err != nil {
					return err
				}
			}
			if err := itens.LiberarCupons(ctx, tx, id); err != nil { // OE-22: o uso do cupom volta
				return err
			}
			if err := flexAoExcluir(ctx, tx, p, etapa == Venda && p.NumeroOrcamento != nil); err != nil {
				return err
			}
			if etapa == Venda && p.NumeroOrcamento != nil {
				if _, err := tx.Exec(ctx, `UPDATE pedidos SET etapa = 'orcamento', numero_venda = NULL, situacao_venda_id = NULL, data_venda = NULL,
					convertido_em = NULL, estoque_lancado = false, updated_at = now() WHERE id = $1`, id); err != nil {
					return err
				}
				if _, err := tx.Exec(ctx, `UPDATE pedido_itens SET garantia_ate = NULL WHERE pedido_id = $1`, id); err != nil {
					return err
				}
				if err := audit.Log(ctx, tx, "pedido", id, "venda_excluida", map[string]any{"numero_venda": *p.NumeroVenda, "volta_orcamento": *p.NumeroOrcamento}); err != nil {
					return err
				}
				if _, err := reservarPorID(ctx, tx, id, "venda_excluida"); err != nil { // OE-32: volta a ser orçamento
					return err
				}
			} else {
				if _, err := tx.Exec(ctx, `UPDATE pedidos SET deleted_at = now() WHERE id = $1`, id); err != nil {
					return err
				}
				if err := consumo.DevolverCredito(ctx, tx, id); err != nil { // PERM-16b
					return err
				}
				if err := liberarReserva(ctx, tx, p, "excluido"); err != nil { // OE-32
					return err
				}
				if err := audit.Log(ctx, tx, "pedido", id, "excluido", map[string]any{"numero": p.Numero(), "etapa": p.Etapa}); err != nil {
					return err
				}
			}
			n++
		}
		return nil
	})
	return n, err
}

// Agrupar junta documentos do mesmo cliente num novo (soma os itens); os originais são excluídos.
func (s *Service) Agrupar(ctx context.Context, etapa string, ids []uuid.UUID) (Pedido, error) {
	ids, err := podeAgrupar(ctx, etapa, ids)
	if err != nil {
		return Pedido{}, err
	}
	var out Pedido
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		docs, err := documentosParaAgrupar(ctx, tx, etapa, ids)
		if err != nil {
			return err
		}
		base := docs[0]
		in := inputDe(base)
		in.Itens = nil
		nums := []string{}
		for _, p := range docs {
			for _, it := range p.Itens {
				in.Itens = append(in.Itens, itemInputDe(it))
			}
			in.caixas = append(in.caixas, p.Itens...) // fator-61b: cada linha segue na caixa do documento de origem
			nums = append(nums, fmt.Sprint(p.Numero()))
		}
		in.Data, in.SituacaoID, in.Numero, in.Parcelas, in.Desconto, in.Frete = br.Hoje(), &base.Situacao.ID, nil, nil, "", ""
		if in.Condicao == "parcelado" {
			in.Condicao = "avista"
		}
		if in.ObservacoesInternas != "" {
			in.ObservacoesInternas += "\n"
		}
		in.ObservacoesInternas += "Agrupado de: nº " + strings.Join(nums, ", ")
		if _, err := s.excluirSemPerm(ctx, tx, etapa, ids); err != nil {
			return err
		}
		in.semRegras, in.extrasDaOrigem = true, base.CamposExtras
		out, _, err = s.gravar(ctx, tx, etapa, uuid.Nil, in, nil)
		return err
	})
	s.preencherLink(ctx, &out)
	paraSaida(ctx, &out)
	return out, err
}

// podeAgrupar confere a permissão e devolve os ids sem repetição: um id repetido não pode entrar duas vezes (os itens dobrariam),
// fica a primeira aparição.
func podeAgrupar(ctx context.Context, etapa string, ids []uuid.UUID) ([]uuid.UUID, error) {
	if err := perms.Require(ctx, perm(etapa, "criar")); err != nil {
		return nil, err
	}
	if err := perms.Require(ctx, perm(etapa, "excluir")); err != nil {
		return nil, err
	}
	ids = num.Unicos(ids)
	if len(ids) < 2 {
		return nil, apperr.InvalidMsg("Selecione pelo menos dois documentos para agrupar.")
	}
	return ids, nil
}

// documentosParaAgrupar lê (travando) os documentos, na ordem dos ids, e recusa o que não se agrupa: o que não é da empresa ou não
// existe, de outra etapa, travado ou em situação sem edição, e de clientes diferentes.
func documentosParaAgrupar(ctx context.Context, tx pgx.Tx, etapa string, ids []uuid.UUID) ([]Pedido, error) {
	docs := make([]Pedido, 0, len(ids))
	for _, id := range ids {
		p, err := obterPedido(ctx, tx, id, true)
		if err != nil {
			return nil, err
		}
		if p.Etapa != etapa {
			return nil, apperr.Conflict(fmt.Sprintf("O documento nº %d não é %s.", p.Numero(), nomeEtapa(etapa)))
		}
		if len(docs) > 0 && p.LojaID != docs[0].LojaID {
			return nil, apperr.Conflict(fmt.Sprintf("Documentos de lojas diferentes não podem ser agrupados: o nº %d é da loja %s e o nº %d é da loja %s.", docs[0].Numero(), docs[0].LojaNome, p.Numero(), p.LojaNome))
		}
		if p.Travado || !p.Situacao.PermiteEdicao {
			return nil, apperr.Conflict(fmt.Sprintf("O documento nº %d está em %s e não pode ser agrupado.", p.Numero(), p.Situacao.Nome))
		}
		if len(docs) > 0 {
			if base := docs[0]; p.ClienteID == nil || base.ClienteID == nil || *p.ClienteID != *base.ClienteID {
				return nil, apperr.Conflict("É possível agrupar apenas documentos do mesmo cliente.")
			}
		}
		docs = append(docs, p)
	}
	// TROCA-LOJA-63: o documento agrupado nasce na loja atual; o de outra loja sairia da loja dele
	if len(docs) > 0 && docs[0].LojaID != authctx.Atual(ctx).LojaID {
		return nil, apperr.Conflict(fmt.Sprintf("O documento nº %d é da loja %s. O agrupamento é feito com essa loja selecionada.", docs[0].Numero(), docs[0].LojaNome))
	}
	return docs, nil
}

// ConferirAgrupar responde, sem gravar, o que o Agrupar recusaria: permissão, documentos, etapa, situação, cliente e período
// fechado. O MCP confere com ela antes de abrir o pedido de aprovação do agente (MCP-71).
func (s *Service) ConferirAgrupar(ctx context.Context, etapa string, ids []uuid.UUID) error {
	ids, err := podeAgrupar(ctx, etapa, ids)
	if err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		docs, err := documentosParaAgrupar(ctx, tx, etapa, ids)
		if err != nil {
			return err
		}
		for _, p := range docs {
			if err := fechado(ctx, tx, p); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Service) excluirSemPerm(ctx context.Context, tx pgx.Tx, etapa string, ids []uuid.UUID) (int, error) {
	if err := flex.TravarDosPedidos(ctx, tx, ids); err != nil {
		return 0, err
	}
	for _, id := range ids {
		p, err := obterPedido(ctx, tx, id, true)
		if err != nil {
			return 0, err
		}
		if err := fechado(ctx, tx, p); err != nil {
			return 0, err
		}
		if etapa == Venda {
			if err := s.relancar(ctx, tx, p, false); err != nil {
				return 0, err
			}
			if err := sincronizarConsumo(ctx, tx, p, true, nil); err != nil {
				return 0, err
			}
			if _, err := sincronizarFinanceiro(ctx, tx, p, false); err != nil {
				return 0, err
			}
			if err := liberarVales(ctx, tx, p); err != nil {
				return 0, err
			}
		}
		if err := itens.LiberarCupons(ctx, tx, id); err != nil {
			return 0, err
		}
		if err := flexAoExcluir(ctx, tx, p, false); err != nil {
			return 0, err
		}
		if _, err := tx.Exec(ctx, `UPDATE pedidos SET deleted_at = now() WHERE id = $1`, id); err != nil {
			return 0, err
		}
		if err := consumo.DevolverCredito(ctx, tx, id); err != nil { // PERM-16b
			return 0, err
		}
		if err := liberarReserva(ctx, tx, p, "agrupado"); err != nil { // OE-32
			return 0, err
		}
		if err := audit.Log(ctx, tx, "pedido", id, "agrupado", map[string]any{"numero": p.Numero()}); err != nil {
			return 0, err
		}
	}
	return len(ids), nil
}

func lotesInput(ls []movimento.LoteQtd) []LoteEscolhaInput {
	var out []LoteEscolhaInput
	for _, l := range ls {
		out = append(out, LoteEscolhaInput{LoteID: l.LoteID, Quantidade: l.Qtd.String()})
	}
	return out
}

// embalagemCol dá o valor de uma coluna de embalagem da linha, ou nulo quando a linha é da unidade base.
func embalagemCol(l linha, f func(*itens.EmbalagemLinha) any) any {
	if l.emb == nil {
		return nil
	}
	return f(l.emb)
}

// InputDe e ItemInputDe devolvem a entrada que regravaria o documento como está (a Conversa que opera o ERP, CO-01, altera o pedido
// vivo trocando só o que o comando mudou; a gravação passa pelas mesmas regras de Criar e Atualizar).
func InputDe(p Pedido) PedidoInput              { return inputDe(p) }
func ItemInputDe(it PedidoItem) PedidoItemInput { return itemInputDe(it) }

// dataRegras é o dia (AAAA-MM-DD) em que as regras de preço valem: a data do documento; sem ela, hoje em Brasília.
func dataRegras(d *time.Time) string {
	if d == nil {
		return ""
	}
	return d.Format(time.DateOnly)
}

// preservaManual: ao copiar linhas de um pedido (duplicar, gerar venda), só a marca «manual» segue; o texto de origem é refeito.
func preservaManual(o string) string {
	if o == origemManual {
		return o
	}
	return ""
}
