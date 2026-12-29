package mercadopago

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/planilha"
)

// Relatório de liberações («Released money», /v1/account/release_report): o extrato do que o Mercado Pago liberou na conta,
// com a venda de origem (SOURCE_ID, EXTERNAL_REFERENCE). Entra na conciliação como extrato de banco (repasses do Mercado Livre
// e dos links de pagamento). Os caminhos são os da página oficial; o formato das datas, dos números e os valores de RECORD_TYPE
// são o que mais precisa de conferência com uma conta real (confirmar).

// ColunasRelatorio são as colunas pedidas na configuração (nomes em inglês: não dependemos da tradução do cabeçalho).
var ColunasRelatorio = []string{"DATE", "SOURCE_ID", "EXTERNAL_REFERENCE", "RECORD_TYPE", "DESCRIPTION", "NET_CREDIT_AMOUNT", "NET_DEBIT_AMOUNT", "GROSS_AMOUNT", "MP_FEE_AMOUNT", "PAYMENT_METHOD"}

// ArquivoRelatorio é um relatório já gerado no Mercado Pago.
type ArquivoRelatorio struct {
	Nome   string
	Inicio time.Time
	Fim    time.Time
}

// LinhaRelatorio é uma liberação (ou saque, reembolso, taxa…) do relatório.
type LinhaRelatorio struct {
	Data       time.Time
	OrigemID   string
	Referencia string
	Tipo       string
	Descricao  string
	Liquido    decimal.Decimal // crédito líquido menos débito líquido: com sinal
	Bruto      decimal.Decimal
	Taxa       decimal.Decimal
	Metodo     string
	Chave      string // estável por linha (o arquivo pode ser gerado de novo com a mesma linha)
}

func (c *Conector) garantirConfigRelatorio(ctx context.Context, token string) error {
	err := c.chamar(ctx, token, http.MethodGet, "/v1/account/release_report/config", nil, nil, nil)
	var e *ErroAPI
	if err == nil {
		return nil
	}
	if !errors.As(err, &e) || !e.NaoEncontrado() {
		return err
	}
	cfg := map[string]any{"file_name_prefix": "nitrous-liberacoes", "columns": colunasJSON(), "display_timezone": "GMT-03", "separator": ";", "report_translation": "en"}
	return c.chamar(ctx, token, http.MethodPost, "/v1/account/release_report/config", nil, cfg, nil)
}

func colunasJSON() []map[string]string {
	out := make([]map[string]string, 0, len(ColunasRelatorio))
	for _, n := range ColunasRelatorio {
		out = append(out, map[string]string{"key": n})
	}
	return out
}

// GerarRelatorio pede o relatório do período (assíncrono: o arquivo aparece na lista depois).
func (c *Conector) GerarRelatorio(ctx context.Context, token string, de, ate time.Time) error {
	if err := c.garantirConfigRelatorio(ctx, token); err != nil {
		return err
	}
	corpo := map[string]string{"begin_date": de.UTC().Format("2006-01-02T15:04:05Z"), "end_date": ate.UTC().Format("2006-01-02T15:04:05Z")}
	return c.chamar(ctx, token, http.MethodPost, "/v1/account/release_report", nil, corpo, nil)
}

// ListarRelatorios devolve os relatórios gerados (os mais recentes primeiro, como o Mercado Pago os lista).
func (c *Conector) ListarRelatorios(ctx context.Context, token string) ([]ArquivoRelatorio, error) {
	var r []struct {
		Nome   string `json:"file_name"`
		Inicio string `json:"begin_date"`
		Fim    string `json:"end_date"`
	}
	if err := c.chamar(ctx, token, http.MethodGet, "/v1/account/release_report/list", nil, nil, &r); err != nil {
		return nil, err
	}
	out := make([]ArquivoRelatorio, 0, len(r))
	for _, x := range r {
		if x.Nome == "" {
			continue
		}
		a := ArquivoRelatorio{Nome: x.Nome}
		a.Inicio, _ = time.Parse(time.RFC3339, x.Inicio)
		a.Fim, _ = time.Parse(time.RFC3339, x.Fim)
		out = append(out, a)
	}
	return out, nil
}

// BaixarRelatorio devolve o CSV do relatório.
func (c *Conector) BaixarRelatorio(ctx context.Context, token, nome string) ([]byte, error) {
	if nome == "" || strings.ContainsAny(nome, "/\\?#%") || strings.Contains(nome, "..") {
		return nil, errors.New("nome de relatório inválido")
	}
	return c.bruto(ctx, token, http.MethodGet, "/v1/account/release_report/"+url.PathEscape(nome), nil, nil)
}

// tiposSaldo são as linhas de saldo (não são movimento): ficam de fora do extrato.
var tiposSaldo = map[string]bool{"initial_available_balance": true, "total": true, "total_available_balance": true, "final_available_balance": true}

// LerRelatorio interpreta o CSV (separador «;» ou «,», cabeçalho em inglês). Linhas sem valor líquido e de saldo são descartadas.
func LerRelatorio(b []byte) ([]LinhaRelatorio, error) {
	regs, err := planilha.LerCSV(b, planilha.OpcoesCSV{}) // sem tetos, como sempre foi (o relatório vem da API do Mercado Pago)
	if err != nil {
		return nil, errors.New("relatório do Mercado Pago ilegível")
	}
	if len(regs) == 0 {
		return nil, nil
	}
	col := map[string]int{}
	for i, h := range regs[0] {
		col[strings.ToUpper(strings.TrimSpace(h))] = i
	}
	for _, obrig := range []string{"DATE", "SOURCE_ID"} {
		if _, ok := col[obrig]; !ok {
			return nil, errors.New("o relatório do Mercado Pago não tem a coluna " + obrig)
		}
	}
	get := func(reg []string, nome string) string {
		if i, ok := col[nome]; ok && i < len(reg) {
			return strings.TrimSpace(reg[i])
		}
		return ""
	}
	var out []LinhaRelatorio
	vistos := map[string]int{}
	for _, reg := range regs[1:] {
		tipo := strings.ToLower(get(reg, "RECORD_TYPE"))
		if tiposSaldo[tipo] {
			continue
		}
		cred, deb := dec(get(reg, "NET_CREDIT_AMOUNT")), dec(get(reg, "NET_DEBIT_AMOUNT"))
		liquido := cred.Sub(deb)
		if liquido.IsZero() {
			continue
		}
		data, ok := lerData(get(reg, "DATE"))
		if !ok {
			continue
		}
		l := LinhaRelatorio{Data: data, OrigemID: get(reg, "SOURCE_ID"), Referencia: get(reg, "EXTERNAL_REFERENCE"), Tipo: tipo, Descricao: get(reg, "DESCRIPTION"),
			Liquido: liquido, Bruto: dec(get(reg, "GROSS_AMOUNT")), Taxa: dec(get(reg, "MP_FEE_AMOUNT")), Metodo: get(reg, "PAYMENT_METHOD")}
		chave := "mp:" + l.OrigemID + ":" + tipo + ":" + data.Format("20060102") + ":" + liquido.StringFixed(2)
		if vistos[chave]++; vistos[chave] > 1 {
			chave += "~" + string(rune('a'+vistos[chave]-2))
		}
		l.Chave = chave
		out = append(out, l)
	}
	return out, nil
}

// dec lê o valor do relatório do Mercado Pago, que traz «1.234,56» (pt) e «1234.56» (en) na mesma coluna: num.TextoMisto decide
// pelo último separador (num.DecOuZero trata «1.234,56» como lixo, zero). Vazio ou lixo = zero.
func dec(s string) decimal.Decimal {
	d, _ := num.TextoMisto(s)
	return d
}

func lerData(s string) (time.Time, bool) {
	for _, f := range []string{time.RFC3339, "2006-01-02T15:04:05.000Z07:00", "2006-01-02T15:04:05", "2006-01-02 15:04:05", "2006-01-02", "02/01/2006"} {
		if t, err := time.Parse(f, s); err == nil {
			return br.DiaCivil(t), true
		}
	}
	return time.Time{}, false
}
