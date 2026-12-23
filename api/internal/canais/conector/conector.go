// Package conector define o contrato que todo canal de venda (Mercado Livre, Shopee, Magalu, Amazon…) implementa e os tipos
// neutros que atravessam essa fronteira. Só os pacotes de cada canal conhecem URLs, assinaturas e nomes de campo dele; o
// service dos canais (api/internal/canais) fala só com esta interface. docs/modulos/canais-venda.md §3.1.
//
// Regras de quem implementa:
//   - Toda chamada de rede passa por um cliente de NovoClienteHTTP (proteção contra SSRF, sem redirecionamento).
//   - Erros de rede e do canal voltam traduzidos para os erros deste pacote (ErrLimite, ErrAutenticacao, ErrRegra,
//     ErrIndisponivel, ErrNaoSuportado), com a mensagem em português que o vendedor entende. Nunca devolva o corpo bruto da
//     resposta nem qualquer token numa mensagem de erro.
//   - A suíte de contrato (pacote contrato) precisa passar para o conector entrar no sistema.
package conector

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sort"
	"sync"
	"time"

	"github.com/shopspring/decimal"
)

// Credencial são os tokens de uma conta. Nunca vai a log, JSON, mensagem de erro nem resposta: todos os formatos de texto
// devolvem só «[credencial]».
type Credencial struct {
	Acesso            string
	Renovacao         string
	ExpiraEm          time.Time
	RenovacaoExpiraEm time.Time // zero quando o canal não informa
	// ContaExtID é o id da conta do vendedor no canal (mkt_contas.ext_conta_id). O service o preenche ao abrir a credencial;
	// canais cujas chamadas dependem da loja (Shopee: shop_id entra na assinatura de cada chamada) leem daqui. Não é segredo.
	ContaExtID string
}

func (Credencial) String() string               { return "[credencial]" }
func (Credencial) GoString() string             { return "conector.Credencial{[credencial]}" }
func (Credencial) MarshalJSON() ([]byte, error) { return []byte(`"[credencial]"`), nil }
func (Credencial) MarshalText() ([]byte, error) { return []byte("[credencial]"), nil }
func (Credencial) LogValue() slog.Value         { return slog.StringValue("[credencial]") }

// Vencendo diz se o token de acesso vence dentro da margem (ou já venceu).
func (c Credencial) Vencendo(agora time.Time, margem time.Duration) bool {
	return !c.ExpiraEm.After(agora.Add(margem))
}

// ContaExterna identifica o vendedor no canal.
type ContaExterna struct {
	ID      string
	Apelido string
	Tipo    string // "PJ" ou "PF"; o módulo só aceita PJ na Fase 1
	Escopos []string
}

// Anuncio e Variacao são o que o canal informa de um anúncio. Quantidade e preço são os do canal.
type Anuncio struct {
	ExtID     string
	Titulo    string
	Permalink string
	SKU       string
	Marcador  string // marca do Nitrous gravada na criação (CV-08); vazia nos anúncios que não foram publicados por ele
	Estado    string // ativo, pausado, encerrado… (texto do canal, já em minúsculas)
	Preco     decimal.Decimal
	Qtd       int
	Variacoes []Variacao
}

type Variacao struct {
	ExtID string
	SKU   string
	Qtd   int
}

// Alvo aponta o que se atualiza: o anúncio e, se ele tem variações, a variação.
type Alvo struct {
	AnuncioExtID  string
	VariacaoExtID string
}

// PedidoCanal é o pedido como o canal o descreve. A lista de pedidos traz o resumo (Detalhado falso); ObterPedido traz também
// o comprador, o endereço de entrega e os valores de frete e tarifas (Detalhado verdadeiro). CV-05.
type PedidoCanal struct {
	ExtID      string
	ExtPackID  string
	ExtEnvioID string
	Status     string
	CriadoEm   time.Time
	Total      decimal.Decimal // total das mercadorias (sem o frete)
	Comprador  string          // apelido no canal; nunca o documento
	Itens      []ItemPedido

	Detalhado     bool
	Cliente       CompradorCanal
	Frete         decimal.Decimal // frete que o comprador pagou
	FreteVendedor decimal.Decimal // frete que o vendedor paga ao canal
	Comissao      decimal.Decimal // tarifa de venda do canal (guardada para a CV-11)
	TarifaFixa    decimal.Decimal // tarifa fixa por venda (CV-11)
	PagoEm        time.Time       // zero quando o canal não informa
	MotivoCancel  string
	// PagamentoIDs são os ids dos pagamentos do pedido no meio de pagamento (Mercado Livre: pagamento do Mercado Pago). O relatório de
	// liberações cita o pagamento; é por ele que o repasse acha o pedido (CV-11).
	PagamentoIDs []string
	// TotalIncerto, quando não vazio, diz por que o canal não deixou confirmar o valor líquido do pedido (desconto sem valor, soma dos
	// itens que não bate). O service não emite documento fiscal nem cria a venda com um total duvidoso: deixa a pendência «total».
	TotalIncerto string
}

// TarifasPedido são as tarifas reais de um pedido, como o detalhe de pagamento do canal as informa (CV-11). Valores positivos.
type TarifasPedido struct {
	Comissao      decimal.Decimal // comissão de venda
	TarifaFixa    decimal.Decimal // taxas de serviço e de transação
	FreteVendedor decimal.Decimal // frete que o vendedor arca
	Liquido       decimal.Decimal // o que o canal vai liberar (ou liberou) ao vendedor
	Liberado      bool            // o dinheiro já foi liberado
	LiberadoEm    time.Time       // zero quando não liberado
}

// ComTarifas é implementado pelo canal que informa as tarifas reais pelo detalhe de pagamento do pedido (Shopee). O Mercado Livre
// não implementa: as tarifas vêm no pedido e o repasse, do relatório de liberações do Mercado Pago importado na Conciliação.
type ComTarifas interface {
	ObterTarifas(ctx context.Context, c Credencial, pedidoExtID string) (TarifasPedido, error)
}

// CompradorCanal são os dados do comprador que o canal libera para emitir a nota. Guardamos só o necessário (LGPD): o documento
// e o endereço vão para o cadastro do cliente; o contato vem mascarado do canal e fica como veio.
type CompradorCanal struct {
	Nome      string
	Documento string // CPF ou CNPJ sem pontuação (ver DocumentoDoComprador); vazio quando o canal não informa
	Tipo      string // "PF" ou "PJ"; vazio quando não se sabe
	Email     string
	Telefone  string
	Endereco  EnderecoCanal
}

// EnderecoCanal é o endereço de entrega.
type EnderecoCanal struct {
	CEP, Logradouro, Numero, Complemento, Bairro, Cidade, UF string
}

type ItemPedido struct {
	AnuncioExtID  string
	VariacaoExtID string
	SKU           string
	Titulo        string
	Qtd           int
	Preco         decimal.Decimal
}

// Aviso é uma notificação do canal já reduzida ao essencial. O corpo do aviso nunca é confiado: o sistema busca o recurso
// no canal.
type Aviso struct {
	ExtContaID  string
	Topico      string // pedidos, anuncios, envios… (do canal)
	Recurso     string // id ou caminho do recurso que mudou
	ChaveDedupe string // vazio: o sistema calcula a partir do corpo
}

// Limite é a cota do aplicativo no canal (compartilhada por todas as empresas).
type Limite struct {
	Chamadas int
	Janela   time.Duration
}

// Pagina é uma página de resultados; Proximo vazio indica o fim.
type Pagina[T any] struct {
	Itens   []T
	Proximo string
}

// Recursos diz o que o canal faz; o service não chama o que o canal não declara.
type Recursos struct {
	Anuncios, Estoque, Preco, Pedidos, NFe bool
	// Publicar: o conector também implementa Publicador (CV-08).
	Publicar bool
	// TituloMax é o limite de caracteres do título do anúncio no canal (0 = sem limite conhecido).
	TituloMax int
	// TokenPermanente: o canal não expira nem renova o acesso (Nuvemshop): não há refresh token, Renovar sempre diz «reconecte» e o
	// retorno do OAuth é o cadastrado no painel do canal (a URL de autorização só leva o state).
	TokenPermanente bool
}

// Conector é o contrato do canal.
type Conector interface {
	Canal() string // "ml", "shopee"…
	Recursos() Recursos
	Limite() Limite

	// OAuth
	URLAutorizacao(state, retorno string) string
	TrocarCodigo(ctx context.Context, code, retorno string) (Credencial, ContaExterna, error)
	// Renovar usa o refresh token da credencial e devolve a nova (o canal gira o refresh token: o antigo morre).
	Renovar(ctx context.Context, c Credencial) (Credencial, error)

	// Anúncios
	ListarAnuncios(ctx context.Context, c Credencial, cursor string) (Pagina[Anuncio], error)
	ObterAnuncios(ctx context.Context, c Credencial, ids []string) ([]Anuncio, error)
	AtualizarEstoque(ctx context.Context, c Credencial, alvo Alvo, qtd int) error
	AtualizarPreco(ctx context.Context, c Credencial, alvo Alvo, preco decimal.Decimal) error

	// Pedidos
	ListarPedidos(ctx context.Context, c Credencial, desde time.Time, cursor string) (Pagina[PedidoCanal], error)
	ObterPedido(ctx context.Context, c Credencial, id string) (PedidoCanal, error)
	// EnviarNFe leva o XML autorizado ao canal. chave é a chave de acesso da nota.
	EnviarNFe(ctx context.Context, c Credencial, pedidoExtID, chave string, xml []byte) error

	// LerAviso confere o que o canal permite conferir (assinatura, formato) e devolve os avisos do corpo. Erro =
	// ErrAvisoInvalido: o receptor responde 401/400 e não grava nada.
	LerAviso(corpo []byte, cab http.Header) ([]Aviso, error)
}

// CabecalhoConsulta é o cabeçalho que o receptor de avisos põe na requisição, com a consulta bruta (a parte depois do «?») do endereço
// em que o aviso chegou. O receptor SOBRESCREVE o que o remetente mandar com esse nome, então o conector pode confiar nele. Serve ao
// canal cujos avisos não têm assinatura e cuja única prova de origem é uma chave que o Nitrous pôs na URL cadastrada (Tray).
const CabecalhoConsulta = "X-Nitrous-Consulta"

// RetornoComExtras é implementado pelo canal cujo retorno do OAuth traz mais que o «code» (Shopee: shop_id ou main_account_id).
// O service passa os parâmetros do retorno que o canal declarou em ParametrosRetorno; os demais são descartados.
type RetornoComExtras interface {
	ParametrosRetorno() []string
	TrocarCodigoComExtras(ctx context.Context, code, retorno string, extras map[string]string) (Credencial, ContaExterna, error)
}

// AutorizacaoComLoja é implementado pelo canal que precisa saber a loja do vendedor antes da autorização (Shopify: a página de
// autorização fica no endereço da própria loja, {loja}.myshopify.com). O service pede o endereço da loja na conexão, confere com
// NormalizarLoja, guarda no «state» cifrado e passa de volta ao retorno em extras["estado_extra"] (o canal confere que a loja que
// voltou é a que foi pedida).
type AutorizacaoComLoja interface {
	// NormalizarLoja valida e padroniza o endereço informado; o erro é uma mensagem em português para o vendedor.
	NormalizarLoja(dominio string) (string, error)
	URLAutorizacaoComLoja(state, retorno, loja string) string
}

// ---------- erros ----------

var (
	// ErrNaoSuportado: o canal não faz isso (Recursos).
	ErrNaoSuportado = errors.New("o canal não oferece este recurso")
	// ErrAvisoInvalido: assinatura ou formato do aviso não confere.
	ErrAvisoInvalido = errors.New("aviso inválido")
)

// ErrAutenticacao: o token foi recusado (revogado, expirado, refresh inválido). A conta passa a «reconectar».
type ErrAutenticacao struct{ Codigo, Msg string }

func (e *ErrAutenticacao) Error() string { return e.Msg }

// ErrLimite: cota esgotada (429). Esperar Espera e tentar de novo; o limitador global também recua.
type ErrLimite struct{ Espera time.Duration }

func (e *ErrLimite) Error() string {
	return fmt.Sprintf("limite de chamadas do canal atingido; nova tentativa em %s", e.Espera.Round(time.Second))
}

// ErrRegra: o canal recusou por regra de negócio (preço abaixo do mínimo, anúncio fechado). Repetir não resolve; Msg é o
// motivo em português para o vendedor.
type ErrRegra struct{ Codigo, Msg string }

func (e *ErrRegra) Error() string { return e.Msg }

// Regra diz se err (ou um erro que ele embrulha com %w) é um ErrRegra, e devolve-o. É o único jeito de ler esse erro: a
// asserção de tipo direta não enxerga o erro embrulhado (regra 8).
func Regra(err error) (*ErrRegra, bool) {
	var r *ErrRegra
	if errors.As(err, &r) {
		return r, true
	}
	return nil, false
}

// ErrIndisponivel: falha temporária (5xx, rede, tempo esgotado). Vale tentar de novo com espera.
type ErrIndisponivel struct{ Msg string }

func (e *ErrIndisponivel) Error() string { return e.Msg }

// ---------- registro ----------

// Registro guarda os conectores ligados, por canal.
type Registro struct {
	mu sync.RWMutex
	m  map[string]Conector
}

func NovoRegistro() *Registro { return &Registro{m: map[string]Conector{}} }

// Registrar liga (ou troca) o conector do canal.
func (r *Registro) Registrar(c Conector) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.m[c.Canal()] = c
}

func (r *Registro) Obter(canal string) (Conector, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	c, ok := r.m[canal]
	return c, ok
}

func (r *Registro) Canais() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]string, 0, len(r.m))
	for k := range r.m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
