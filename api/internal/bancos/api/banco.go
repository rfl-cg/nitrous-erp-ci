// Package api define a base das integrações bancárias por API (F-20): uma interface Banco que o Inter implementa primeiro
// e que o Itaú e o C6 vão implementar depois, sem mudar o resto do sistema. Aqui não há banco de dados nem regra de
// negócio do Financeiro: só o contrato e os clientes HTTP (mTLS, OAuth2, limites, sem redirecionamento).
package api

import (
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/br"
)

// Ambientes.
const (
	Sandbox  = "sandbox"
	Producao = "producao"
)

// Códigos de banco com integração por API.
const (
	BancoInter    = "077"
	BancoItau     = "341" // F-21
	BancoC6       = "336" // F-21
	BancoBB       = "001" // CON-02
	BancoSicoob   = "756" // CON-02b
	BancoBradesco = "237" // CON-02c
	BancoSicredi  = "748" // CON-02d
)

// Credenciais de uma conexão. Vivem só em memória: o service as decifra, usa e descarta; nada daqui entra em log nem em resposta.
type Credenciais struct {
	ClientID     string
	ClientSecret string
	CertPEM      []byte
	ChavePEM     []byte
	Ambiente     string
	// ContaCorrente vai no cabeçalho x-conta-corrente quando a integração enxerga mais de uma conta.
	ContaCorrente string
	// Escopos pedidos no token (vazio = todos os do banco).
	Cobranca, Pix, Extrato bool
	// Dados da conta e da carteira que alguns bancos exigem na emissão (Itaú: id do beneficiário = agência + conta + dígito, e a carteira).
	Agencia, Conta, Carteira string
	// Convênio de cobrança, variação da carteira e chave de aplicação do portal do desenvolvedor (Banco do Brasil: o convênio e a variação
	// identificam o beneficiário na emissão; a chave segue em toda chamada).
	Convenio, Variacao, AppKey string
}

// Opcoes ajustam o cliente (testes e ambientes de desenvolvimento; em produção valem os endereços do banco).
type Opcoes struct {
	BaseURL       string         // sobrescreve o endereço do ambiente
	PermitirLocal bool           // libera loopback (só fora da produção)
	ConfiarEm     *x509.CertPool // raiz do servidor de teste (nil = raízes do sistema)
	PixURL        string         // troca o servidor Pix dos bancos que têm um separado (Banco do Brasil; só fora da produção)
}

// Erros de domínio dos bancos.
var (
	ErrNaoAutorizado = errors.New("o banco recusou as credenciais (confira client_id, client_secret, certificado e escopos da integração)")
	ErrLimite        = errors.New("o banco pediu para tentar mais tarde (limite de chamadas)")
	ErrNaoEncontrado = errors.New("o banco não encontrou o registro")
	ErrIndisponivel  = errors.New("o banco está indisponível no momento")
)

// ErroBanco é uma recusa do banco com a mensagem dele (sem dados sensíveis).
type ErroBanco struct {
	Status   int
	Mensagem string
	Espera   time.Duration // Retry-After, quando veio
}

func (e *ErroBanco) Error() string {
	if e.Mensagem == "" {
		return fmt.Sprintf("o banco respondeu %d", e.Status)
	}
	return fmt.Sprintf("o banco respondeu %d: %s", e.Status, e.Mensagem)
}

func (e *ErroBanco) Is(alvo error) bool {
	switch alvo {
	case ErrNaoAutorizado:
		return e.Status == 401 || e.Status == 403
	case ErrLimite:
		return e.Status == 429
	case ErrNaoEncontrado:
		return e.Status == 404
	case ErrIndisponivel:
		return e.Status >= 500
	}
	return false
}

// Situações de uma cobrança, já traduzidas (independentes do banco).
const (
	CobEmitindo  = "emitindo"
	CobAReceber  = "a_receber"
	CobAtrasada  = "atrasada"
	CobRecebida  = "recebida"
	CobCancelada = "cancelada"
	CobExpirada  = "expirada"
	CobFalha     = "falha"
	CobProtesto  = "protesto"
	// CobMarcada: o próprio cliente marcou como recebida no banco (sem dinheiro identificado). Não baixa sozinha.
	CobMarcada = "marcada_recebida"
)

// Pagador de uma cobrança.
type Pagador struct {
	Nome, Documento                   string // documento só dígitos
	Endereco, Bairro, Cidade, UF, CEP string
}

// CobrancaPedido é a emissão de um boleto com Pix.
type CobrancaPedido struct {
	SeuNumero    string // referência nossa, única na empresa (sequência com zeros à esquerda, até 15 dígitos)
	Valor        decimal.Decimal
	Vencimento   time.Time
	DiasAgenda   int // dias que o título fica válido após o vencimento (padrão 30)
	Pagador      Pagador
	MultaPct     decimal.Decimal // % de multa após o vencimento
	MoraMensalPc decimal.Decimal // % de juros ao mês
	Mensagens    []string
	ChavePix     string    // chave Pix da conta (bancos em que o boleto com Pix a pede na emissão, como o Itaú)
	Emissao      time.Time // data de emissão (vazio = hoje, em Brasília)
}

// Cobranca é o retrato de uma cobrança no banco.
type Cobranca struct {
	Codigo            string // codigoSolicitacao
	SeuNumero         string
	Situacao          string // Cob*
	SituacaoBanco     string
	NossoNumero       string
	CodigoBarras      string
	LinhaDigitavel    string
	TxID              string
	PixCopiaECola     string
	ValorNominal      decimal.Decimal
	ValorRecebido     decimal.Decimal
	Vencimento        time.Time
	RecebidoEm        time.Time
	OrigemRecebimento string // BOLETO ou PIX
}

// PixPedido é uma cobrança Pix imediata (cob) com QR dinâmico.
type PixPedido struct {
	TxID        string // 26 a 35 caracteres [a-zA-Z0-9]
	Valor       decimal.Decimal
	Chave       string
	ExpiraSeg   int
	DevedorNome string
	DevedorDoc  string
	Solicitacao string
}

// Pix é o retrato de uma cobrança Pix.
type Pix struct {
	TxID       string
	Status     string // ativa, concluida, removida_pelo_usuario_recebedor, removida_pelo_psp
	CopiaECola string
	Valor      decimal.Decimal
	ValorPago  decimal.Decimal
	EndToEnd   string
	PagoEm     time.Time
	// Devolvido soma as devoluções do Pix (feitas ou em processamento): ValorPago é o bruto recebido.
	Devolvido decimal.Decimal
}

// Lancamento é uma linha do extrato. Valor positivo = crédito.
type Lancamento struct {
	ID        string
	Data      time.Time
	Valor     decimal.Decimal
	Tipo      string // PIX, BOLETO_COBRANCA, TED...
	Descricao string
	Documento string
}

// Extrato da conta num período.
type Extrato struct {
	Lancamentos []Lancamento
}

// Banco é o que o Nitrous precisa de um banco com API. O Inter é a primeira implementação.
type Banco interface {
	Codigo() string
	// Testar autentica (token) e confere o que o banco permite ver; não altera nada.
	Testar(ctx context.Context) error
	EmitirCobranca(ctx context.Context, p CobrancaPedido) (codigo string, err error)
	ConsultarCobranca(ctx context.Context, codigo string) (Cobranca, error)
	CancelarCobranca(ctx context.Context, codigo, motivo string) error
	PDFCobranca(ctx context.Context, codigo string) ([]byte, error)
	// BuscarCobranca procura no banco a cobrança emitida com o seuNumero (nossa referência), entre as datas de emissão. Serve para
	// descobrir se uma emissão sem resposta (queda de rede, tempo esgotado) chegou a ser registrada. Vazio = o banco não a conhece.
	BuscarCobranca(ctx context.Context, seuNumero string, de, ate time.Time) (codigo string, err error)
	CriarPix(ctx context.Context, p PixPedido) (Pix, error)
	ConsultarPix(ctx context.Context, txid string) (Pix, error)
	Extrato(ctx context.Context, de, ate time.Time) (Extrato, error)
	RegistrarWebhook(ctx context.Context, url, chavePix string) error
	ConsultarWebhook(ctx context.Context) (url string, err error)
}

// Info descreve um banco com integração por API: o que a tela e o service precisam saber sem abrir o cliente.
type Info struct {
	Codigo string
	Nome   string
	// SeuNumeroMax é o tamanho máximo da referência nossa que o banco aceita (o Nitrous gera 15 dígitos; o banco guarda os últimos N).
	SeuNumeroMax int
	// ExigeConta: o banco monta a cobrança com agência (cooperativa), conta e carteira (ou modalidade) da conexão (Itaú, Sicoob).
	ExigeConta bool
	// SemSegredo: o client_secret não é obrigatório (a identidade vem do certificado mTLS e do client_id).
	SemSegredo bool
	// GravaConvenio: a conexão guarda o campo «convênio» (e a variação) do banco: BB (convênio), Sicoob (número do cliente), Bradesco (CNPJ do
	// beneficiário) e Sicredi (código do beneficiário). O erro de validação aponta para o campo «convenio»; nos demais, para «carteira».
	GravaConvenio bool
	// ComVariacao: além do convênio, a conexão pede a variação da carteira e a chave de aplicação do desenvolvedor (Banco do Brasil).
	ComVariacao bool
	// CarteiraPadrao vale quando a conexão não informa a carteira (Sicoob: modalidade 1).
	CarteiraPadrao string
	// SoCobrancaInicial: Pix e extrato começam desligados na conexão nova (escopos próprios no portal ou sem Pix avulso).
	SoCobrancaInicial bool
	// Validar confere o que o banco exige da conexão (convênio, carteira, agência e conta). Nil: só os dados da conta (ValidarDaConta).
	Validar func(Credenciais) error
	// ValidarDaConta confere agência, conta e carteira (ou posto/modalidade) que o banco exige da conta bancária (só para ExigeConta).
	ValidarDaConta func(agencia, conta, carteira string) error
	// PDF: o banco devolve o boleto em PDF pela API.
	PDF bool
	// ExtratoPix: o «extrato» são os Pix recebidos (o banco não oferece o da conta por API).
	ExtratoPix bool
	// SemBusca: o banco não deixa procurar uma cobrança pela referência (seuNumero). Uma emissão sem resposta não pode ser conferida
	// sozinha: o Nitrous não a libera por tempo (poderia duplicar o boleto) e pede a conferência de uma pessoa.
	SemBusca bool
	// SemPix: o banco só oferece o boleto com Pix (o QR vem no título); Pix cobrança avulso e extrato por API ficam fora desta integração.
	SemPix bool
	// DesligadoPorPadrao: a conexão nasce inativa; a pessoa a liga depois de conferir o contrato de cobrança com o banco (Bradesco: a API
	// exige contrato e credenciais do portal que só o cliente tem). O banco simulado continua funcionando em desenvolvimento.
	DesligadoPorPadrao bool
	// SemCertificado: a API não usa mTLS; a conexão não pede certificado nem chave (Sicredi).
	SemCertificado bool
}

var infos = map[string]Info{}

// textoVencido diz se o texto de situação do banco fala de título vencido («Vencido», «vencida»). Procura «vencid», e não «venc»,
// porque «a vencer» (ainda no prazo) também contém «venc». Uma regra só para todos os bancos (regra 8).
func textoVencido(s string) bool { return strings.Contains(strings.ToLower(s), "vencid") }

// palavrasSemPagamento são as palavras inteiras que desmentem o «pago» do texto de situação: negação («não pago», «sem pagamento»,
// «nunca pago», «not paid», «unpaid») ou espera («pendente», «aguardando pagamento», «a pagar», «pending», «awaiting»). Só por palavra
// inteira: «unpaid» não é «paid», e «sem» não é «semana». Letras com ou sem acento («não»/«nao») entram as duas.
var palavrasSemPagamento = map[string]bool{
	"nao": true, "não": true, "sem": true, "nunca": true, "not": true, "unpaid": true,
	"pendente": true, "aguardando": true, "pagar": true, "pending": true, "awaiting": true, "impago": true,
}

// textoPago diz se o texto de situação do banco fala de título pago: traz um dos trechos de pagamento do banco (`radicais`, em minúsculas,
// procurados como `strings.Contains`, como cada mapa já fazia) e nenhuma palavra de `palavrasSemPagamento`. O trecho solto não basta
// («A pagar», «Aguardando pagamento», «Não pago», «UNPAID», «Não liquidado» têm «pag»/«paid»/«liquid», mas o título está em aberto). O
// «recebida» baixa a conta a receber (`pagamentoBoletoAPI`), então a dúvida cai em a receber, que a próxima consulta resolve. Uma regra só
// para todos os bancos (regra 8, ao lado de `textoVencido`); cada banco passa os trechos que já usava, para nenhum texto positivo de hoje
// mudar de destino (regra 11).
func textoPago(s string, radicais ...string) bool {
	s = br.SemAcento(strings.ToLower(s)) // «não» escrito com o til solto (NFD) também vira «nao», e não se parte em «na» e «o»
	falaDePagamento := false
	for _, r := range radicais {
		if strings.Contains(s, r) {
			falaDePagamento = true
			break
		}
	}
	if !falaDePagamento {
		return false
	}
	for _, p := range strings.FieldsFunc(s, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		if palavrasSemPagamento[p] {
			return false
		}
	}
	return true
}

// RegistrarInfo liga a descrição de um banco ao catálogo (cada implementação chama no init).
func RegistrarInfo(i Info) { infos[i.Codigo] = i }

// InfoDe devolve a descrição do banco.
func InfoDe(codigo string) (Info, bool) { i, ok := infos[codigo]; return i, ok }

// Codigos lista os bancos com integração por API, em ordem estável.
func Codigos() []string {
	out := make([]string, 0, len(fabricas))
	for c := range fabricas {
		out = append(out, c)
	}
	sort.Strings(out)
	return out
}

// SeuNumeroDoBanco corta a referência (seuNumero) ao tamanho que o banco guarda, mantendo os últimos caracteres (a sequência da empresa
// cresce à direita, então o final continua único).
func SeuNumeroDoBanco(codigo, seu string) string {
	if i, ok := infos[codigo]; ok && i.SeuNumeroMax > 0 && len(seu) > i.SeuNumeroMax {
		return seu[len(seu)-i.SeuNumeroMax:]
	}
	return seu
}

// Fabrica monta o cliente de um banco.
type Fabrica func(c Credenciais, o Opcoes) (Banco, error)

var fabricas = map[string]Fabrica{}

// Registrar liga um banco ao catálogo (cada implementação chama no init).
func Registrar(codigo string, f Fabrica) { fabricas[codigo] = f }

// Novo devolve o cliente do banco.
func Novo(codigo string, c Credenciais, o Opcoes) (Banco, error) {
	f := fabricas[codigo]
	if f == nil {
		return nil, fmt.Errorf("o banco %s ainda não tem integração por API", codigo)
	}
	return f(c, o)
}

// Suportado diz se o banco tem integração por API.
func Suportado(codigo string) bool { return fabricas[codigo] != nil }
