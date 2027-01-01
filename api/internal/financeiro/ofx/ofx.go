// Package ofx lê extratos bancários no formato OFX. Os bancos brasileiros costumam gerar o SGML antigo (1.x, sem
// fechar as tags de valor) e, muitas vezes, em Latin-1/Windows-1252; o XML (2.x) também é aceito. O pacote só
// interpreta o arquivo: não conhece banco de dados nem regras de conciliação.
package ofx

import (
	"bytes"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"html"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/texto"
)

const (
	// MaxBytes é o maior arquivo aceito (um extrato de ano inteiro cabe com folga).
	MaxBytes = 5 << 20
	// MaxLancamentos protege a tela de conferência de arquivos gigantes.
	MaxLancamentos = 20000
)

// Erro é uma falha de leitura com mensagem pronta para o usuário.
type Erro struct{ Msg string }

func (e *Erro) Error() string { return e.Msg }

func erro(f string, a ...any) error { return &Erro{Msg: fmt.Sprintf(f, a...)} }

// Transacao é uma linha do extrato. Valor positivo = crédito (entrou), negativo = débito (saiu).
type Transacao struct {
	Chave     string // identificador estável para não duplicar na reimportação (FITID, com sufixo se repetir)
	FITID     string
	Tipo      string // TRNTYPE (CREDIT, DEBIT, PIX…)
	Data      time.Time
	Valor     decimal.Decimal
	Descricao string
	Documento string // CHECKNUM ou REFNUM
}

// Extrato é o conteúdo lido de um arquivo.
type Extrato struct {
	Formato     string // "sgml" ou "xml"
	Moeda       string
	Banco       string // nome da instituição (ORG), quando existe
	BancoID     string // BANKID
	Agencia     string // BRANCHID
	ContaOFX    string // ACCTID
	Inicio      time.Time
	Fim         time.Time
	SaldoFinal  *decimal.Decimal
	SaldoData   *time.Time
	Transacoes  []Transacao
	Descartadas int // linhas com valor zero, que não movimentam a conta
}

var (
	reTag       = regexp.MustCompile(`<(/?)([A-Za-z][A-Za-z0-9._-]*)\s*>`)
	reHeaderKV  = regexp.MustCompile(`(?im)^\s*([A-Z]+)\s*:\s*([^\r\n<]*)`)
	reXMLDecl   = regexp.MustCompile(`(?is)<\?xml[^>]*encoding\s*=\s*["']([^"']+)["']`)
	reEspacos   = regexp.MustCompile(`\s+`)
	reCtrl      = regexp.MustCompile(`[\x00-\x08\x0b\x0c\x0e-\x1f]`)
	reOFXMarker = regexp.MustCompile(`(?i)<OFX[\s>]`)
)

// decodificar devolve o texto em UTF-8, olhando o cabeçalho (CHARSET/ENCODING) e, na dúvida, o próprio conteúdo.
func decodificar(b []byte) string {
	b = texto.SemBOMBytes(b)
	cab := b
	if len(cab) > 2048 {
		cab = cab[:2048]
	}
	declarado := ""
	if m := reXMLDecl.FindSubmatch(cab); m != nil {
		declarado = strings.ToLower(string(m[1]))
	}
	for _, m := range reHeaderKV.FindAllSubmatch(cab, -1) {
		k, v := strings.ToUpper(string(m[1])), strings.ToLower(strings.TrimSpace(string(m[2])))
		if (k == "CHARSET" || k == "ENCODING") && v != "" && v != "none" && v != "usascii" {
			declarado = v
		}
	}
	utf8ok := utf8.Valid(b)
	switch {
	case strings.Contains(declarado, "utf") && utf8ok:
		return string(b)
	case strings.Contains(declarado, "1252") || strings.Contains(declarado, "8859") || strings.Contains(declarado, "latin") || strings.Contains(declarado, "ansi"):
		return texto.DeLatin1(b, true)
	case utf8ok:
		return string(b)
	default:
		return texto.DeLatin1(b, true)
	}
}

type tok struct {
	nome  string
	fecha bool
	texto string // texto que vem depois da tag, até a próxima tag
}

func tokenizar(s string) []tok {
	idx := reTag.FindAllStringSubmatchIndex(s, -1)
	out := make([]tok, 0, len(idx))
	for i, m := range idx {
		fim := len(s)
		if i+1 < len(idx) {
			fim = idx[i+1][0]
		}
		out = append(out, tok{nome: strings.ToUpper(s[m[4]:m[5]]), fecha: m[3] > m[2], texto: strings.TrimSpace(s[m[1]:fim])})
	}
	return out
}

func limpar(s string) string {
	s = html.UnescapeString(s)
	s = reCtrl.ReplaceAllString(s, " ")
	return strings.TrimSpace(reEspacos.ReplaceAllString(s, " "))
}

// data lê AAAAMMDD[HHMMSS[.mmm]][fuso]; só o dia importa.
func data(s string) (time.Time, error) {
	s = strings.TrimSpace(s)
	if len(s) < 8 {
		return time.Time{}, erro("Data inválida no extrato: %q.", s)
	}
	t, err := time.Parse("20060102", s[:8])
	if err != nil {
		return time.Time{}, erro("Data inválida no extrato: %q.", s)
	}
	return t, nil
}

// valor aceita ponto ou vírgula como separador decimal e milhar com o outro.
func valor(s string) (decimal.Decimal, error) {
	s = strings.ReplaceAll(strings.TrimSpace(s), " ", "")
	if s == "" {
		return decimal.Zero, erro("Valor ausente em uma linha do extrato.")
	}
	// valor de extrato tem poucos dígitos; NewFromString é quadrático e um «999…9» de 5 MB levava mais de um minuto.
	if len(s) > 40 {
		return decimal.Zero, erro("Valor inválido no extrato: %q.", texto.Reticencias(s, 21)) // 20 runas e o «…»
	}
	d, ok := num.TextoMisto(s) // o último separador decide (DUP-248); o erro mostra o texto já normalizado, como antes
	if !ok {
		return decimal.Zero, erro("Valor inválido no extrato: %q.", num.NormalizarMisto(s))
	}
	return d, nil
}

// Parse lê o arquivo inteiro. Qualquer coisa que não seja um OFX bem formado vira *Erro com mensagem clara.
func Parse(raw []byte) (*Extrato, error) {
	if len(raw) == 0 {
		return nil, erro("O arquivo está vazio.")
	}
	if len(raw) > MaxBytes {
		return nil, erro("O arquivo excede %d MB. Gere o extrato de um período menor.", MaxBytes>>20)
	}
	if bytes.IndexByte(raw, 0) >= 0 && !bytes.Contains(raw[:min(len(raw), 4096)], []byte("<")) {
		return nil, erro("Este arquivo não parece ser um extrato OFX.")
	}
	s := decodificar(raw)
	if !reOFXMarker.MatchString(s) {
		return nil, erro("Este arquivo não parece ser um extrato OFX (não tem o bloco <OFX>). Baixe o extrato no formato OFX no internet banking.")
	}
	ex := &Extrato{Formato: "sgml", Moeda: "BRL"}
	if strings.HasPrefix(strings.TrimSpace(s), "<?xml") || strings.Contains(strings.ToLower(s[:min(len(s), 400)]), "<?xml") {
		ex.Formato = "xml"
	}

	var (
		cur        map[string]string
		pilha      []string
		contas     = map[string]bool{}
		statements int
		brutas     []map[string]string
	)
	dentro := func(n string) bool {
		for _, p := range pilha {
			if p == n {
				return true
			}
		}
		return false
	}
	for _, t := range tokenizar(s) {
		if t.fecha {
			if t.nome == "STMTTRN" && cur != nil {
				brutas = append(brutas, cur)
				cur = nil
			}
			for i := len(pilha) - 1; i >= 0; i-- { // fecha o agregado e o que ficou aberto dentro dele
				if pilha[i] == t.nome {
					pilha = pilha[:i]
					break
				}
			}
			continue
		}
		if t.texto == "" { // agregado
			if t.nome == "STMTTRN" {
				if cur != nil { // SGML mal fechado: a anterior termina aqui
					brutas = append(brutas, cur)
				}
				cur = map[string]string{}
			}
			if t.nome == "STMTRS" || t.nome == "CCSTMTRS" {
				statements++
			}
			pilha = append(pilha, t.nome)
			continue
		}
		v := limpar(t.texto)
		if cur != nil && dentro("STMTTRN") {
			cur[t.nome] = v
			continue
		}
		switch t.nome {
		case "CURDEF":
			ex.Moeda = strings.ToUpper(v)
		case "ORG":
			if dentro("FI") && ex.Banco == "" {
				ex.Banco = v
			}
		case "BANKID":
			ex.BancoID = v
		case "BRANCHID":
			ex.Agencia = v
		case "ACCTID":
			ex.ContaOFX = v
			contas[v] = true
		case "DTSTART":
			if d, err := data(v); err == nil {
				ex.Inicio = d
			}
		case "DTEND":
			if d, err := data(v); err == nil {
				ex.Fim = d
			}
		case "BALAMT":
			if dentro("LEDGERBAL") {
				if d, err := valor(v); err == nil {
					ex.SaldoFinal = &d
				}
			}
		case "DTASOF":
			if dentro("LEDGERBAL") {
				if d, err := data(v); err == nil {
					ex.SaldoData = &d
				}
			}
		case "SEVERITY":
			if strings.EqualFold(v, "ERROR") {
				return nil, erro("O banco marcou este arquivo com erro (SEVERITY=ERROR). Gere o extrato novamente.")
			}
		}
	}
	if cur != nil {
		brutas = append(brutas, cur)
	}
	if len(contas) > 1 || statements > 1 && len(contas) != 1 {
		return nil, erro("O arquivo contém mais de uma conta. Importe um arquivo por conta bancária.")
	}
	if ex.Moeda != "" && ex.Moeda != "BRL" {
		return nil, erro("O extrato está em %s. Apenas extratos em reais (BRL) são importados.", ex.Moeda)
	}
	if len(brutas) == 0 {
		return nil, erro("O arquivo não contém nenhuma movimentação.")
	}
	if len(brutas) > MaxLancamentos {
		return nil, erro("O arquivo tem mais de %d lançamentos. Gere o extrato de um período menor.", MaxLancamentos)
	}

	vistas := map[string]int{}
	for i, b := range brutas {
		dt := b["DTPOSTED"]
		if dt == "" {
			dt = b["DTUSER"]
		}
		d, err := data(dt)
		if err != nil {
			return nil, erro("Lançamento %d do extrato sem data válida.", i+1)
		}
		v, err := valor(b["TRNAMT"])
		if err != nil {
			return nil, erro("Lançamento %d: %s", i+1, err.(*Erro).Msg)
		}
		// arredonda ao centavo ANTES de descartar: «0,001» vira zero, não movimenta a conta e sai como as demais linhas de valor zero
		v = v.Round(2)
		if v.IsZero() {
			ex.Descartadas++
			continue
		}
		nome, memo := b["NAME"], b["MEMO"]
		desc := memo
		switch {
		case desc == "":
			desc = nome
		case nome != "" && !strings.EqualFold(nome, memo) && !strings.Contains(strings.ToLower(memo), strings.ToLower(nome)):
			desc = nome + " · " + memo
		}
		if len(desc) > 300 {
			desc = strings.TrimSpace(string([]rune(desc)[:300]))
		}
		doc := b["CHECKNUM"]
		if doc == "" {
			doc = b["REFNUM"]
		}
		tr := Transacao{FITID: b["FITID"], Tipo: strings.ToUpper(b["TRNTYPE"]), Data: d, Valor: v, Descricao: desc, Documento: doc}
		chave := tr.FITID
		if chave == "" {
			h := sha1.Sum([]byte(d.Format("20060102") + "|" + v.StringFixed(2) + "|" + desc + "|" + doc))
			chave = "h:" + hex.EncodeToString(h[:8])
		}
		if len(chave) > 100 {
			h := sha1.Sum([]byte(chave))
			chave = "h:" + hex.EncodeToString(h[:12])
		}
		vistas[chave]++
		if n := vistas[chave]; n > 1 { // FITID repetido no mesmo arquivo: a ordem de aparição desempata
			chave += fmt.Sprintf("#%d", n)
		}
		tr.Chave = chave
		ex.Transacoes = append(ex.Transacoes, tr)
	}
	if len(ex.Transacoes) == 0 {
		return nil, errors.New("O arquivo só tem lançamentos de valor zero.")
	}
	if ex.Inicio.IsZero() || ex.Fim.IsZero() {
		ex.Inicio, ex.Fim = ex.Transacoes[0].Data, ex.Transacoes[0].Data
		for _, t := range ex.Transacoes {
			if t.Data.Before(ex.Inicio) {
				ex.Inicio = t.Data
			}
			if t.Data.After(ex.Fim) {
				ex.Fim = t.Data
			}
		}
	}
	return ex, nil
}
