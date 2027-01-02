package conversa

import "github.com/google/uuid"

// Catálogo FIXO de cartões (CO-01). O modelo nunca gera tela: o servidor monta o cartão a partir de dados lidos pelos services e o
// app desenha um componente fixo por tipo. Os cartões carregam só ids (que o servidor confere de novo quando voltam num toque) e
// textos já formatados.
const (
	TipoProdutos    = "produtos"    // grade de produtos (foto, preço, estoque) com «Adicionar»
	TipoEscolha     = "escolha"     // ambiguidade: chips para escolher entre opções
	TipoCarrinho    = "carrinho"    // linhas do pedido vivo, com remover
	TipoCliente     = "cliente"     // cliente, o que costuma levar e o saldo em aberto
	TipoCondicoes   = "condicoes"   // parcelas, desconto e o aviso de alçada
	TipoResumo      = "resumo"      // conferência antes do passo final
	TipoConfirmacao = "confirmacao" // «Gerar orçamento»: só vale com toque ou a palavra «confirmo»
	TipoSucesso     = "sucesso"     // orçamento gerado, com o link da tela do pedido
	TipoAcao        = "acao"        // confirmação genérica de uma escrita (ia_acoes): ponto de extensão dos outros módulos (CO-02)
)

type CartaoEmbalagem struct {
	ID    uuid.UUID `json:"id"`
	Sigla string    `json:"sigla"`
	Nome  string    `json:"nome"`
	Fator string    `json:"fator"`
	Preco string    `json:"preco"`
}

type CartaoProduto struct {
	ItemID     uuid.UUID         `json:"item_id"`
	Nome       string            `json:"nome"`
	Codigo     string            `json:"codigo"`
	Preco      string            `json:"preco" doc:"Preço de venda da tabela padrão (R$ 1.234,56)"`
	Estoque    string            `json:"estoque" doc:"Saldo na loja atual, com a unidade"`
	SemEstoque bool              `json:"sem_estoque"`
	FotoID     *uuid.UUID        `json:"foto_id"`
	Embalagens []CartaoEmbalagem `json:"embalagens"`
}

type CartaoOpcao struct {
	ID      string `json:"id" doc:"Id que volta no toque (produto, variação, cliente ou condição)"`
	Rotulo  string `json:"rotulo"`
	Detalhe string `json:"detalhe"`
	Dados   string `json:"dados,omitempty" required:"false" doc:"CO-02: estado do comando que esta escolha continua (o servidor confere tudo novamente ao receber o toque)"`
}

// CartaoAcaoLinha é uma linha do cartão de confirmação de uma ação dos outros módulos (rótulo e valor já formatados).
type CartaoAcaoLinha struct {
	Rotulo string `json:"rotulo"`
	Valor  string `json:"valor"`
}

// CartaoAcao é a proposta de uma escrita (CO-02): o app mostra as linhas e os botões Confirmar e Cancelar. Só o toque de uma pessoa (ou a
// palavra «confirmo» dita por ela) executa; o cartão nunca grava.
type CartaoAcao struct {
	ID         uuid.UUID         `json:"id" doc:"Proposta (ia_acoes) que o toque confirma ou cancela"`
	Modulo     string            `json:"modulo" enum:"financeiro,estoque,compras,agenda"`
	Ferramenta string            `json:"ferramenta"`
	Risco      string            `json:"risco" enum:"baixo,medio,alto"`
	Linhas     []CartaoAcaoLinha `json:"linhas"`
	Avisos     []string          `json:"avisos"`
	Estado     string            `json:"estado" enum:"proposta,expirada,cancelada,confirmada" doc:"Estado no momento em que o cartão foi montado"`
}
type CartaoLinha struct {
	Indice     int        `json:"indice" doc:"Posição da linha no pedido (0, 1, 2…)"`
	ItemID     uuid.UUID  `json:"item_id"`
	Nome       string     `json:"nome"`
	Quantidade string     `json:"quantidade"`
	Unidade    string     `json:"unidade"`
	ValorUnit  string     `json:"valor_unit"`
	Subtotal   string     `json:"subtotal"`
	FotoID     *uuid.UUID `json:"foto_id"`
}

type CartaoHabito struct {
	ItemID uuid.UUID `json:"item_id"`
	Nome   string    `json:"nome"`
	Vezes  int       `json:"vezes"`
}

type CartaoCliente struct {
	ID           uuid.UUID      `json:"id"`
	Nome         string         `json:"nome"`
	Documento    string         `json:"documento" sensivel:"pessoal"`
	Cidade       string         `json:"cidade"`
	CostumaLevar []CartaoHabito `json:"costuma_levar"`
	SaldoAberto  string         `json:"saldo_aberto" doc:"Soma em aberto das contas a receber (R$)" sensivel:"credito"`
	Devendo      bool           `json:"devendo" sensivel:"credito"`
	Limite       string         `json:"limite" doc:"Limite de crédito; vazio: sem limite" sensivel:"credito"`
	UltimoPedido string         `json:"ultimo_pedido" doc:"Ex.: venda 12, 03/11/2026, R$ 480,00"`
	disponivel   string         // só para a resposta em texto; vazio: sem limite ou sem acesso ao crédito
	comprometido string         // idem: vendas aprovadas ainda sem financeiro; vazio: nenhuma
	nasLojas     bool           // os valores contam só as lojas de quem pergunta
}

type CartaoParcela struct {
	Numero     int    `json:"numero"`
	Vencimento string `json:"vencimento"`
	Valor      string `json:"valor"`
}

type CartaoCondicoes struct {
	Atual              string          `json:"atual"`
	Parcelas           []CartaoParcela `json:"parcelas"`
	Desconto           string          `json:"desconto" doc:"Desconto do pedido, ex.: 10% (vazio: sem)"`
	AvisoAlcada        string          `json:"aviso_alcada" doc:"Desconto acima do limite do vendedor: pede o código de gerente (fluxo existente)"`
	PedirCodigoGerente bool            `json:"pedir_codigo_gerente"`
}

// Cartao é um cartão do catálogo; só os campos do seu tipo vêm preenchidos.
type Cartao struct {
	Tipo      string           `json:"tipo" enum:"produtos,escolha,carrinho,cliente,condicoes,resumo,confirmacao,sucesso,acao"`
	Titulo    string           `json:"titulo"`
	Texto     string           `json:"texto,omitempty" required:"false"`
	Aviso     string           `json:"aviso,omitempty" required:"false"`
	Produtos  []CartaoProduto  `json:"produtos,omitempty" required:"false"`
	Opcoes    []CartaoOpcao    `json:"opcoes,omitempty" required:"false"`
	Linhas    []CartaoLinha    `json:"linhas,omitempty" required:"false"`
	Cliente   *CartaoCliente   `json:"cliente,omitempty" required:"false"`
	Condicoes *CartaoCondicoes `json:"condicoes,omitempty" required:"false"`
	Total     string           `json:"total,omitempty" required:"false"`
	Link      string           `json:"link,omitempty" required:"false" doc:"Rota do app (a tela do pedido)"`
	AcaoID    string           `json:"acao_id,omitempty" required:"false" doc:"Tipo acao: a proposta de ia_acoes que o cartão confirma"`
	Acao      *CartaoAcao      `json:"acao,omitempty" required:"false" doc:"Tipo acao (CO-02): os dados da proposta de um módulo"`
	PassoID   string           `json:"passo_id,omitempty" required:"false" doc:"Tipo sucesso (CO-02): o passo que o botão «Desfazer» desfaz"`
}

// PedidoVivo é o estado do pedido que a conversa está montando (o mesmo registro que a tela de Orçamentos mostra).
type PedidoVivo struct {
	Aberto        bool          `json:"aberto"`
	Estado        string        `json:"estado" enum:"nenhum,aberto,concluido,cancelado"`
	PedidoID      *uuid.UUID    `json:"pedido_id"`
	Numero        *int64        `json:"numero"`
	ClienteID     *uuid.UUID    `json:"cliente_id"`
	ClienteNome   string        `json:"cliente_nome"`
	Condicao      string        `json:"condicao"`
	Itens         []CartaoLinha `json:"itens"`
	Total         string        `json:"total"`
	Desconto      string        `json:"desconto"`
	Link          string        `json:"link"`
	PodeDesfazer  bool          `json:"pode_desfazer"`
	PodeConfirmar bool          `json:"pode_confirmar" doc:"Há item e cliente: é possível gerar o orçamento"`
	TemEscolha    bool          `json:"tem_escolha" doc:"Há uma escolha aguardando (chips)"`
}

type Toque struct {
	Tipo        string     `json:"tipo" enum:"adicionar,escolher,cliente,condicao,remover,desfazer,confirmar,cancelar,quantidade,acao_confirmar,acao_cancelar,acao_desfazer,modulo_escolher" doc:"confirmar é o toque em «Gerar orçamento»: só vale depois do resumo. acao_* e modulo_escolher são dos outros módulos (CO-02)"`
	ItemID      *uuid.UUID `json:"item_id,omitempty" required:"false"`
	EmbalagemID *uuid.UUID `json:"embalagem_id,omitempty" required:"false"`
	ClienteID   *uuid.UUID `json:"cliente_id,omitempty" required:"false"`
	CondicaoID  *uuid.UUID `json:"condicao_id,omitempty" required:"false"`
	OpcaoID     string     `json:"opcao_id,omitempty" required:"false" maxLength:"60"`
	Linha       *int       `json:"linha,omitempty" required:"false" minimum:"0" maximum:"999"`
	Quantidade  string     `json:"quantidade,omitempty" required:"false" maxLength:"20"`
	AcaoID      *uuid.UUID `json:"acao_id,omitempty" required:"false" doc:"CO-02: a proposta (acao_confirmar, acao_cancelar) ou o passo (acao_desfazer)"`
	Dados       string     `json:"dados,omitempty" required:"false" maxLength:"3000" doc:"CO-02 (modulo_escolher): o estado devolvido pelo cartão de escolha"`
}

type ComandoInput struct {
	Texto         string `json:"texto,omitempty" required:"false" maxLength:"500" doc:"O que a pessoa disse ou digitou"`
	Toque         *Toque `json:"toque,omitempty" required:"false" doc:"Toque num cartão (ids que o servidor confere novamente)"`
	UsarIA        bool   `json:"usar_ia,omitempty" required:"false" doc:"Quando o interpretador local não entende, permite pedir à IA que traduza a frase em comandos (conta no teto diário)"`
	CodigoGerente string `json:"codigo_gerente,omitempty" required:"false" writeOnly:"true" maxLength:"40" doc:"Código de gerente para um desconto acima da alçada (vale só neste comando)"`
}

type ComandoOutput struct {
	Entendido bool       `json:"entendido" doc:"Falso: nem o interpretador local nem a IA (se pedida) entenderam; o app pode seguir para a conversa livre"`
	UsouIA    bool       `json:"usou_ia"`
	Mensagem  string     `json:"mensagem"`
	Cartoes   []Cartao   `json:"cartoes"`
	Pedido    PedidoVivo `json:"pedido"`
}
