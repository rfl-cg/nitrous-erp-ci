package fiscal

import (
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"nitrous/api/internal/platform/br"
)

// X-36: grupo YC (infNFe/gPgtoVinc) da NT 2026.006 v1.01, vinculação da transação de pagamento iniciada antes da nota (split payment).
// Fontes: NT 2026.006 v1.01 (Portal Nacional e SVRS), IT 2026.001 v1.01 (tabela de meios) e o XSD oficial do PL 010h (tipo TPgtoVinc).
// Em 2026 o grupo é opcional e preparatório: omitir não causa rejeição. YA (pag) e YB (infIntermed) continuam obrigatórios como sempre.

// MeiosVinculoPagamento é a tabela do IT 2026.001 v1.01 para o tpMeioPgto do YC05. Outro código dá a rejeição 1273. Os códigos 23 e 24
// ainda serão incluídos na tabela nacional (o IT os marca com asterisco). Cartão (03/04), dinheiro e «outros» não constam.
var MeiosVinculoPagamento = map[string]string{
	"15": "Boleto",
	"17": "Pix QRCode",
	"18": "TED",
	"20": "Pix chave ou QRCode estático",
	"23": "Pix automático",
	"24": "TEF / booktransfer",
}

// PagamentoVinculado é um gPgto: uma transação financeira iniciada antes da emissão, ainda que pendente de liquidação.
type PagamentoVinculado struct {
	NPag        int    // YC03: numerador único (1 a 990, o XSD impede zeros à esquerda)
	IDTransacao string // YC04: 2 a 35 caracteres, único no grupo
	Meio        string // YC05 tpMeioPgto
	CNPJReceb   string // YC06: CNPJ completo (14) de quem recebe do adquirente; pode diferir do emitente
	CNPJBasePSP string // YC07: base (8) do CNPJ da instituição financeira ou de pagamento do recebedor
}

var (
	cnpjCompletoYC = regexp.MustCompile(`^[A-Z0-9]{12}[0-9]{2}$`)
	cnpjBaseYC     = regexp.MustCompile(`^[A-Z0-9]{8}$`)
)

// ValidarVinculosPagamento devolve as divergências do grupo YC que a SEFAZ rejeitaria (o XSD cobre o resto). Lista vazia = pode seguir.
// Rejeição 1273 (YC05-10): meio fora da tabela. 1274 (YC06-10): CNPJ do recebedor inválido. 215 (YC03-10/YC04-20): nPag ou idTransacao
// duplicado. Grupo vazio é válido (nota sem vínculo).
func ValidarVinculosPagamento(vs []PagamentoVinculado) []string {
	var erros []string
	if len(vs) == 0 {
		return nil
	}
	if len(vs) > 99 {
		erros = append(erros, fmt.Sprintf("O vínculo de pagamento aceita no máximo 99 transações (tem %d).", len(vs)))
	}
	nPags, ids := map[int]bool{}, map[string]bool{}
	for i, v := range vs {
		p := fmt.Sprintf("Vínculo de pagamento %d", i+1)
		if v.NPag < 1 || v.NPag > 990 {
			erros = append(erros, p+": o número do pagamento (nPag) deve ficar entre 1 e 990.")
		} else if nPags[v.NPag] {
			erros = append(erros, fmt.Sprintf("%s: o nPag %d se repete (rejeição 215, YC03-10).", p, v.NPag))
		}
		nPags[v.NPag] = true
		if t := utf8.RuneCountInString(v.IDTransacao); t < 2 || t > 35 || v.IDTransacao != strings.TrimSpace(v.IDTransacao) || !soImprimiveis(v.IDTransacao) {
			erros = append(erros, p+": o identificador da transação (idTransacao) deve ter de 2 a 35 caracteres, sem espaços no início ou no fim.")
		} else if ids[v.IDTransacao] {
			erros = append(erros, fmt.Sprintf("%s: o idTransacao %q se repete (rejeição 215, YC04-20).", p, v.IDTransacao))
		}
		ids[v.IDTransacao] = true
		if _, ok := MeiosVinculoPagamento[v.Meio]; !ok {
			erros = append(erros, fmt.Sprintf("%s: meio de pagamento %q fora da tabela do IT 2026.001 (rejeição 1273, YC05-10). São válidos 15, 17, 18, 20, 23 e 24; cartão não é aceito no vínculo.", p, v.Meio))
		}
		if !cnpjCompletoYC.MatchString(v.CNPJReceb) || !br.ValidCNPJ(v.CNPJReceb) {
			erros = append(erros, p+": CNPJ do recebedor do pagamento inválido (rejeição 1274, YC06-10). Informe os 14 caracteres, com os dígitos verificadores.")
		}
		if !cnpjBaseYC.MatchString(v.CNPJBasePSP) {
			erros = append(erros, p+": a base do CNPJ da instituição de pagamento (CNPJBasePSP) tem 8 caracteres (YC07).")
		}
	}
	return erros
}

func soImprimiveis(s string) bool {
	for _, r := range s {
		if r < ' ' || r == 0x7f || (r > '~' && r < 0xa0) || r > 0xff {
			return false
		}
	}
	return true
}
