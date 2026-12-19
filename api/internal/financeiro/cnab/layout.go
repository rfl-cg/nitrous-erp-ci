package cnab

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/texto"
)

type Movimento string

const (
	Entrada  Movimento = "entrada"  // registrar o boleto no banco
	Baixa    Movimento = "baixa"    // pedido de baixa (cancelamento)
	Protesto Movimento = "protesto" // instrução de protesto
)

type Pagador struct {
	Nome, Documento, Endereco, Bairro, CEP, Cidade, UF string
}

// Nosso é o "nosso número" de um boleto: Arquivo é o que vai no arquivo de remessa, Impresso é o que sai
// impresso no boleto (com carteira e dígito, conforme o banco).
type Nosso struct {
	Sequencial int64
	Arquivo    string
	Impresso   string
	DV         string
}

// Cedente reúne os dados de quem emite o boleto (a loja) e da conta no banco.
type Cedente struct {
	Nome, Documento                    string // razão social e CNPJ/CPF
	Agencia, AgenciaDV, Conta, ContaDV string
	Convenio, Carteira, Variacao       string
}

// Escopo identifica a numeração do banco: o nosso número só precisa ser único dentro dele. A chave é a de cada banco,
// sem zeros à esquerda: no BB, no Santander, na Caixa e no Banrisul o nosso número nasce do convênio (código do
// beneficiário), que vale para qualquer conta e carteira dele; no Sicoob e no Sicredi, da cooperativa e do código do
// beneficiário; no Bradesco, no Itaú e no Nordeste, da agência, da conta e da carteira.
func (c Cedente) Escopo(banco string) string {
	switch banco {
	case "001", "033", "104", "041":
		return banco + "/" + chaveZeros(c.Convenio)
	case "756", "748":
		return banco + "/" + chaveZeros(c.Agencia) + "/" + chaveZeros(c.Convenio)
	}
	return strings.Join([]string{banco, chaveZeros(c.Agencia), chaveZeros(c.Conta), chaveZeros(c.Carteira)}, "/")
}

type Titulo struct {
	Nosso               Nosso
	SeuNumero           string
	Vencimento, Emissao time.Time
	Valor               decimal.Decimal
	Especie             string // DM, DS, NP ou RC
	Aceite              bool
	MoraPct, MultaPct   decimal.Decimal // juros de mora ao mês e multa por atraso, em %
	Instrucao1          string
	Instrucao2          string
	DiasProtesto        int
	Pagador             Pagador
	Movimento           Movimento
}

type Remessa struct {
	Cedente
	Numero  int // sequencial do arquivo (NSA), por convênio
	Geracao time.Time
	Titulos []Titulo
}

type Ocorrencia string

const (
	OcConfirmada Ocorrencia = "confirmada" // entrada confirmada: o banco registrou o boleto
	OcRejeitada  Ocorrencia = "rejeitada"
	OcLiquidada  Ocorrencia = "liquidada" // pago
	OcBaixada    Ocorrencia = "baixada"
	OcProtestada Ocorrencia = "protestada"
	OcOutra      Ocorrencia = "outra" // sem efeito no ERP
)

// RegistroRetorno é uma ocorrência do arquivo de retorno.
type RegistroRetorno struct {
	Linha          int
	NossoNumero    string
	SeuNumero      string
	Codigo         string
	Tipo           Ocorrencia
	Descricao      string
	Motivo         string
	DataOcorrencia time.Time
	DataCredito    time.Time
	Vencimento     time.Time
	ValorTitulo    decimal.Decimal
	ValorPago      decimal.Decimal
	Juros          decimal.Decimal // juros, multa e encargos
	Desconto       decimal.Decimal
	Abatimento     decimal.Decimal
	Tarifa         decimal.Decimal
}

type Retorno struct {
	Banco     string
	Formato   string
	Numero    int
	Data      time.Time
	Empresa   string
	Registros []RegistroRetorno
	// Conta de cobrança como veio no header. Identifica diz quais campos o layout traz ("agencia", "conta",
	// "convenio"): só esses são conferidos com a configuração.
	Agencia, Conta, Convenio string
	// ConvenioAlt é a outra leitura possível do campo do convênio quando o banco o grava com tamanhos diferentes
	// (Caixa: código de 6 ou de 7 dígitos no mesmo campo).
	ConvenioAlt string
	Identifica  []string
}

// LiquidacaoParcial diz se a ocorrência é um pagamento parcial em que o banco mantém o título registrado pelo
// restante (Itaú 07, cobrança inteligente B2B): o boleto continua em aberto e o próximo pagamento ainda chega.
func LiquidacaoParcial(banco, codigo string) bool {
	return banco == "341" && codigo == "07"
}

// ConferirCedente recusa o retorno de outra conta de cobrança: a agência, a conta e o convênio que o header traz
// precisam ser os da configuração (sem zeros à esquerda). Sem isso, um retorno da conta A importado na forma da
// conta B casaria o nosso número com o boleto errado.
func ConferirCedente(r Retorno, c Cedente) error {
	if len(r.Identifica) == 0 {
		return fmt.Errorf("o layout não identifica a conta do arquivo")
	}
	nomes := map[string]string{"agencia": "agência", "conta": "conta", "convenio": "convênio"}
	doArquivo := map[string]string{"agencia": r.Agencia, "conta": r.Conta, "convenio": r.Convenio}
	daConfig := map[string]string{"agencia": c.Agencia, "conta": c.Conta, "convenio": c.Convenio}
	var arq, cfg []string
	diferente := false
	for _, campo := range r.Identifica {
		a, b := chaveZeros(doArquivo[campo]), chaveZeros(daConfig[campo])
		if campo == "convenio" && r.ConvenioAlt != "" && chaveZeros(r.ConvenioAlt) == b {
			a = b
		}
		if a != b || br.Digits(doArquivo[campo]) == "" {
			diferente = true
		}
		arq = append(arq, nomes[campo]+" "+strings.TrimSpace(doArquivo[campo]))
		cfg = append(cfg, nomes[campo]+" "+strings.TrimSpace(daConfig[campo]))
	}
	if diferente {
		return fmt.Errorf("o arquivo é de outra conta de cobrança (%s), e a forma de pagamento está configurada para %s", strings.Join(arq, ", "), strings.Join(cfg, ", "))
	}
	return nil
}

// Layout é um banco em um formato de arquivo (CNAB 240 ou 400). O nosso número e o campo livre do código de
// barras dependem só do banco, mas ficam aqui para quem emite o boleto falar com um objeto só.
type Layout interface {
	Banco() Banco
	Formato() string
	// ValidarCedente devolve as mensagens por campo (vazio = configuração completa).
	ValidarCedente(c Cedente) map[string]string
	NossoNumero(c Cedente, seq int64) (Nosso, error)
	// CampoLivre são os 25 dígitos do código de barras que cada banco define do seu jeito.
	CampoLivre(c Cedente, n Nosso) (string, error)
	// ChaveNosso normaliza um nosso número (do boleto ou do retorno) para comparação.
	ChaveNosso(s string) string
	GerarRemessa(r Remessa) ([]byte, error)
	LerRetorno(b []byte) (Retorno, error)
	// NomeArquivo é o nome sugerido para o arquivo de remessa.
	NomeArquivo(r Remessa) string
}

// Banco descreve uma instituição do catálogo.
type Banco struct {
	Codigo     string
	DV         string // dígito do código do banco, como impresso no boleto (001-9)
	Nome       string
	Formatos   []string // layouts implementados
	Homologado bool     // conferido com arquivo real aceito pelo banco
	Observacao string
}

// Catalogo é a lista dos bancos da referência. Os sem layout aparecem como pendentes (hoje só o HSBC); nenhum banco
// está homologado ainda: isso só acontece com um arquivo de remessa aceito pelo banco e um retorno real.
func Catalogo() []Banco {
	nota := "Layout conforme a especificação do banco, ainda sem homologação com arquivo real: confira a primeira remessa no internet banking antes de usar em produção."
	notaProtesto := " Confira também, nessa primeira remessa, se o banco aceitou o protesto e a multa dos boletos."
	return []Banco{
		{Codigo: "001", DV: "9", Nome: "Banco do Brasil", Formatos: []string{"cnab240"}, Observacao: nota + " Convênio de 7 dígitos."},
		{Codigo: "237", DV: "2", Nome: "Bradesco", Formatos: []string{"cnab400"}, Observacao: nota + notaProtesto},
		{Codigo: "341", DV: "7", Nome: "Itaú", Formatos: []string{"cnab400"}, Observacao: nota + notaProtesto},
		{Codigo: "033", DV: "7", Nome: "Santander", Formatos: []string{"cnab240"}, Observacao: nota + " Convênio = código do beneficiário (7 dígitos); carteira 101 (cobrança simples com registro) ou 201 (penhor)." + notaProtesto},
		{Codigo: "104", DV: "0", Nome: "Caixa Econômica Federal", Formatos: []string{"cnab240"}, Observacao: nota + " SIGCB: convênio = código do beneficiário (6 ou 7 dígitos); carteira RG (cobrança registrada)." + notaProtesto},
		{Codigo: "756", DV: "0", Nome: "Sicoob", Formatos: []string{"cnab240"}, Observacao: nota + " Agência = cooperativa (4 dígitos); convênio = código do cliente (até 7 dígitos); carteira 1 (simples com registro)." + notaProtesto},
		{Codigo: "748", DV: "X", Nome: "Sicredi", Formatos: []string{"cnab240", "cnab400"}, Observacao: nota + " Convênio = código do beneficiário (5 dígitos); variação = posto (2 dígitos); carteira 1 (simples com registro)." + notaProtesto},
		{Codigo: "041", DV: "8", Nome: "Banrisul", Formatos: []string{"cnab400"}, Observacao: nota + " Convênio = código do beneficiário (13 dígitos); carteira de 1 caractere (as carteiras R, S e X, de Office Banking, não são atendidas)." + notaProtesto},
		{Codigo: "004", DV: "3", Nome: "Banco do Nordeste", Formatos: []string{"cnab400"}, Observacao: nota + " Carteira 21 (cobrança simples com registro); o convênio não é usado." + notaProtesto},
		{Codigo: "399", DV: "9", Nome: "HSBC", Observacao: "Layout ainda não implementado (o HSBC Brasil foi incorporado pelo Bradesco)."},
	}
}

// bancoDe devolve a ficha do banco no catálogo.
func bancoDe(codigo string) Banco {
	for _, b := range Catalogo() {
		if b.Codigo == codigo {
			return b
		}
	}
	return Banco{}
}

var layouts = map[string]Layout{}

func registrar(l Layout) { layouts[l.Banco().Codigo+"/"+l.Formato()] = l }

func init() {
	registrar(bb240{})
	registrar(bradesco400{})
	registrar(itau400{})
	registrar(santander240{})
	registrar(caixa240{})
	registrar(sicoob240{})
	registrar(sicredi240{})
	registrar(sicredi400{})
	registrar(banrisul400{})
	registrar(bnb400{})
}

// Obter devolve o layout de um banco e formato, ou erro quando ainda não existe.
func Obter(banco, formato string) (Layout, error) {
	if l, ok := layouts[banco+"/"+formato]; ok {
		return l, nil
	}
	for _, b := range Catalogo() {
		if b.Codigo == banco {
			return nil, fmt.Errorf("o banco %s ainda não tem layout %s no Nitrous", b.Nome, strings.ToUpper(strings.Replace(formato, "cnab", "CNAB ", 1)))
		}
	}
	return nil, fmt.Errorf("banco %q fora da lista de bancos compatíveis", banco)
}

// Formatos devolve os layouts disponíveis para um banco, em ordem.
func Formatos(banco string) []string {
	var fs []string
	for k := range layouts {
		if strings.HasPrefix(k, banco+"/") {
			fs = append(fs, strings.TrimPrefix(k, banco+"/"))
		}
	}
	sort.Strings(fs)
	return fs
}

// Boleto é o que se imprime: nosso número, código de barras e linha digitável.
type Boleto struct {
	Nosso          Nosso
	CampoLivre     string
	CodigoBarras   string
	LinhaDigitavel string
}

// Emitir calcula os números de um boleto com o sequencial já reservado.
func Emitir(l Layout, c Cedente, seq int64, venc time.Time, valor decimal.Decimal) (Boleto, error) {
	nosso, err := l.NossoNumero(c, seq)
	if err != nil {
		return Boleto{}, err
	}
	livre, err := l.CampoLivre(c, nosso)
	if err != nil {
		return Boleto{}, err
	}
	barras, err := CodigoBarras(l.Banco().Codigo, venc, valor, livre)
	if err != nil {
		return Boleto{}, err
	}
	linha, err := LinhaDigitavel(barras)
	if err != nil {
		return Boleto{}, err
	}
	return Boleto{Nosso: nosso, CampoLivre: livre, CodigoBarras: barras, LinhaDigitavel: linha}, nil
}

// chaveZeros tira tudo que não é algarismo e os zeros à esquerda: "00012" e "12" são o mesmo nosso número.
func chaveZeros(s string) string {
	d := strings.TrimLeft(br.Digits(s), "0")
	if d == "" {
		return "0"
	}
	return d
}

func tipoInscricao(doc string) string {
	switch len(br.Digits(doc)) {
	case 11:
		return "1"
	case 14:
		return "2"
	}
	return "0"
}

// moraPorDia é o valor de juros de mora de um dia: percentual ao mês dividido por 30.
func moraPorDia(valor, pctMes decimal.Decimal) decimal.Decimal {
	return valor.Mul(pctMes).Div(decimal.NewFromInt(3000)).Round(2)
}

func exigeDigitos(m map[string]string, campo, nome, v string, min, max int) {
	d := br.Digits(v)
	if v == "" || d != strings.TrimSpace(v) {
		m[campo] = "Informe " + nome + " só com números."
		return
	}
	if len(d) < min || len(d) > max {
		if min == max {
			m[campo] = fmt.Sprintf("%s precisa ter %d dígitos.", texto.Capitalizar(nome), max)
		} else {
			m[campo] = fmt.Sprintf("%s precisa ter de %d a %d dígitos.", texto.Capitalizar(nome), min, max)
		}
	}
}
