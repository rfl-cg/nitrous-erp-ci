// Package pix gera o BR Code (QR estático do Pix) e valida chaves Pix. É o padrão EMV QRCPS do Banco Central
// ("Manual do BR Code" e "Manual de Padrões para Iniciação do Pix"), sem gateway nem consulta externa:
// o QR carrega a chave da própria empresa e, se houver, o valor; a confirmação do recebimento é manual.
package pix

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/texto"
)

const (
	TipoCPF       = "cpf"
	TipoCNPJ      = "cnpj"
	TipoEmail     = "email"
	TipoTelefone  = "telefone"
	TipoAleatoria = "aleatoria"

	gui = "br.gov.bcb.pix"

	// tamanhoMaxChave: nenhuma chave Pix passa de 77 caracteres (o e-mail); acima disso a entrada é recusada
	// antes de qualquer análise, para não gastar CPU e memória com texto gigante.
	tamanhoMaxChave = 100
)

var reEVP = regexp.MustCompile(`^[0-9a-fA-F]{8}-?[0-9a-fA-F]{4}-?[0-9a-fA-F]{4}-?[0-9a-fA-F]{4}-?[0-9a-fA-F]{12}$`)

// NormalizarChave confere a chave contra o tipo e a devolve no formato que o Banco Central espera dentro do
// BR Code: CPF e CNPJ só com dígitos; e-mail em minúsculas (até 77 caracteres); telefone como +55DDDNÚMERO;
// chave aleatória (EVP) em minúsculas, com hífens. O segundo retorno é falso quando a chave não vale para o tipo.
func NormalizarChave(tipo, chave string) (string, bool) {
	original := chave
	chave = strings.TrimSpace(chave)
	if chave == "" || len(chave) > tamanhoMaxChave {
		return "", false
	}
	switch tipo {
	case TipoCPF:
		d := br.Digits(chave)
		return d, br.ValidCPF(d)
	case TipoCNPJ:
		d := br.DocCNPJ(chave)
		return d, br.ValidCNPJ(original)
	case TipoEmail:
		if len(chave) > 77 || !texto.EmailValido(chave) {
			return "", false
		}
		return strings.ToLower(chave), true
	case TipoTelefone:
		d := br.Digits(chave)
		if (len(d) == 12 || len(d) == 13) && strings.HasPrefix(d, "55") {
			d = d[2:]
		}
		// DDD (11 a 99, sem zero à esquerda) + 8 ou 9 dígitos; o celular de 9 dígitos começa com 9
		if (len(d) != 10 && len(d) != 11) || d[0] == '0' || d[1] == '0' || (len(d) == 11 && d[2] != '9') {
			return "", false
		}
		return "+55" + d, true
	case TipoAleatoria:
		if !reEVP.MatchString(chave) {
			return "", false
		}
		h := strings.ToLower(strings.ReplaceAll(chave, "-", ""))
		return h[:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:], true
	}
	return "", false
}

// MascararChave esconde o miolo da chave para exibir em telas de quem não pode vê-la inteira.
func MascararChave(tipo, chave string) string {
	n := len(chave)
	if n == 0 {
		return ""
	}
	switch tipo {
	case TipoEmail:
		// a mesma máscara da auditoria (DUP-72); para chave aceita por NormalizarChave a saída é a de antes
		return texto.MascararEmailASCII(chave)
	case TipoAleatoria:
		return chave[:min(4, n)] + "…" + chave[max(n-4, 0):]
	case TipoCPF:
		if n == 11 {
			if m := br.MascararCPF(chave); m != "" {
				return m
			}
		}
	case TipoCNPJ:
		if n == 14 {
			return "**." + chave[2:5] + "." + chave[5:8] + "/****-**"
		}
	}
	if n <= 4 {
		return strings.Repeat("*", n)
	}
	return strings.Repeat("*", n-4) + chave[n-4:]
}

var asc = map[rune]string{
	'á': "a", 'à': "a", 'â': "a", 'ã': "a", 'ä': "a", 'é': "e", 'è': "e", 'ê': "e", 'ë': "e", 'í': "i", 'ì': "i", 'î': "i", 'ï': "i",
	'ó': "o", 'ò': "o", 'ô': "o", 'õ': "o", 'ö': "o", 'ú': "u", 'ù': "u", 'û': "u", 'ü': "u", 'ç': "c", 'ñ': "n",
}

// ASCII tira os acentos e deixa só caracteres ASCII imprimíveis (o BR Code não aceita o resto nos nomes).
func ASCII(s string) string {
	var b strings.Builder
	for _, r := range s {
		if a, ok := asc[unicode.ToLower(r)]; ok {
			if unicode.IsUpper(r) {
				a = strings.ToUpper(a)
			}
			b.WriteString(a)
			continue
		}
		if r >= 0x20 && r <= 0x7E {
			b.WriteRune(r)
		}
	}
	return texto.Espacos(b.String())
}

// Não usa texto.Limitar: corta por bytes (campo EMV, ASCII) e apara o espaço do corte.
// cortar limita s a n bytes (s é ASCII); n <= 0 devolve "".
func cortar(s string, n int) string {
	if n <= 0 {
		return ""
	}
	if len(s) > n {
		//texto:ok o campo EMV é ASCII por definição (ASCII antes do corte), então o corte por byte não parte runa
		s = strings.TrimSpace(s[:n])
	}
	return s
}

// TxID deixa só letras e dígitos (até 25), como pede o campo 62-05. Vazio vira "***" (sem identificador).
func TxID(s string) string {
	var b strings.Builder
	for _, r := range ASCII(s) {
		if r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "***"
	}
	return cortar(b.String(), 25)
}

// Cobranca são os dados de um BR Code estático.
type Cobranca struct {
	Chave     string          // já normalizada (NormalizarChave)
	Valor     decimal.Decimal // zero = o pagador digita o valor
	Nome      string          // nome do recebedor (até 25 caracteres, sem acento)
	Cidade    string          // cidade do recebedor (até 15 caracteres, sem acento)
	TxID      string          // identificador do pagamento (até 25 alfanuméricos); vazio = "***"
	Descricao string          // texto livre ao pagador (campo 26-02)
}

// campo monta um campo TLV: id (2) + tamanho (2, decimal) + valor.
func campo(id, v string) string { return fmt.Sprintf("%s%02d%s", id, len(v), v) }

// CRC16 é o CRC-16/CCITT-FALSE (polinômio 0x1021, valor inicial 0xFFFF) do campo 63 do BR Code.
func CRC16(s string) uint16 {
	crc := uint16(0xFFFF)
	for i := 0; i < len(s); i++ {
		crc ^= uint16(s[i]) << 8
		for j := 0; j < 8; j++ {
			if crc&0x8000 != 0 {
				crc = crc<<1 ^ 0x1021
			} else {
				crc <<= 1
			}
		}
	}
	return crc
}

// BRCode devolve o "Pix copia e cola" (o mesmo texto que vai dentro do QR Code).
func BRCode(c Cobranca) (string, error) {
	if c.Chave == "" {
		return "", fmt.Errorf("pix: chave vazia")
	}
	if len(c.Chave) > 77 {
		return "", fmt.Errorf("pix: chave grande demais")
	}
	if c.Valor.IsNegative() {
		return "", fmt.Errorf("pix: valor negativo")
	}
	nome, cidade := cortar(ASCII(c.Nome), 25), cortar(ASCII(c.Cidade), 15)
	if nome == "" || cidade == "" {
		return "", fmt.Errorf("pix: nome e cidade do recebedor são obrigatórios")
	}
	conta := campo("00", gui) + campo("01", c.Chave)
	// o campo 26 inteiro cabe em 99 caracteres: o texto livre usa o que sobrar (e some quando a chave ocupa tudo)
	if d := cortar(ASCII(c.Descricao), 99-len(conta)-4); d != "" {
		conta += campo("02", d)
	}
	var b strings.Builder
	b.WriteString(campo("00", "01"))
	b.WriteString(campo("26", conta))
	b.WriteString(campo("52", "0000"))
	b.WriteString(campo("53", "986"))
	if c.Valor.IsPositive() {
		v := c.Valor.StringFixed(2)
		if len(v) > 13 {
			return "", fmt.Errorf("pix: valor grande demais")
		}
		b.WriteString(campo("54", v))
	}
	b.WriteString(campo("58", "BR"))
	b.WriteString(campo("59", nome))
	b.WriteString(campo("60", cidade))
	b.WriteString(campo("62", campo("05", TxID(c.TxID))))
	b.WriteString("6304")
	return b.String() + strings.ToUpper(fmt.Sprintf("%04x", CRC16(b.String()))), nil
}

// Campos lê os campos do primeiro nível de um BR Code (id → valor) e confere o CRC.
func Campos(payload string) (map[string]string, error) {
	out := map[string]string{}
	for p := payload; p != ""; {
		if len(p) < 4 {
			return nil, fmt.Errorf("pix: campo truncado")
		}
		n, err := strconv.Atoi(p[2:4])
		// Atoi aceita sinal ("-1", "+9"): o tamanho tem de ser dois dígitos, senão o corte abaixo estoura.
		if err != nil || n < 0 || !br.DigitosExatos(p[2:4], 2) || len(p) < 4+n {
			return nil, fmt.Errorf("pix: tamanho inválido no campo %s", p[:2])
		}
		out[p[:2]] = p[4 : 4+n]
		p = p[4+n:]
	}
	crc, ok := out["63"]
	if !ok || len(crc) != 4 || !strings.HasSuffix(payload, "6304"+crc) {
		return nil, fmt.Errorf("pix: sem CRC no fim")
	}
	if esperado := fmt.Sprintf("%04X", CRC16(payload[:len(payload)-4])); !strings.EqualFold(crc, esperado) {
		return nil, fmt.Errorf("pix: CRC %s não confere (esperado %s)", crc, esperado)
	}
	return out, nil
}
