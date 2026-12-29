package adquirentes

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/texto"
)

// Ferramentas comuns dos adaptadores (extraídas da Stone no CON-01b para a Cielo e as próximas não copiarem).

// ComCodigo é opcional: o nome que a adquirente dá ao código do estabelecimento (StoneCode, EC…), para as mensagens da tela.
type ComCodigo interface {
	RotuloCodigo() string
}

// RotuloCodigo devolve o nome do código do estabelecimento da adquirente («código do estabelecimento» quando ela não diz).
func RotuloCodigo(id string) string {
	if a, ok := Obter(id); ok {
		if c, ok := a.(ComCodigo); ok {
			return c.RotuloCodigo()
		}
	}
	return "código do estabelecimento"
}

// Indice junta os registros da mesma venda lidos no mesmo arquivo (captura, parcelas, liquidação, eventos) pela Chave, mantendo a
// ordem da primeira aparição.
type Indice struct {
	idx   map[string]int
	Itens []Transacao
}

// NovoIndice cria um Indice vazio.
func NovoIndice() *Indice { return &Indice{idx: map[string]int{}} }

// Juntar acrescenta a transação (ou funde com a que já tem a mesma Chave). Chave vazia é ignorada.
func (x *Indice) Juntar(t Transacao) {
	if t.Chave == "" {
		return
	}
	i, ok := x.idx[t.Chave]
	if !ok {
		x.idx[t.Chave] = len(x.Itens)
		x.Itens = append(x.Itens, t)
		return
	}
	x.Itens[i] = Fundir(x.Itens[i], t)
}

// Fundir junta dois registros da mesma venda dentro do mesmo arquivo: a captura fica com os dados da venda, a liquidação traz a data
// real, a taxa e a antecipação da parcela.
func Fundir(a, b Transacao) Transacao {
	if b.Capturada && !a.Capturada {
		a, b = b, a // a fica com o registro de captura
	}
	if a.RefExterna == "" {
		a.RefExterna = b.RefExterna
	}
	if a.Metodo == "" {
		a.Metodo = b.Metodo
	}
	if a.Bandeira == "" {
		a.Bandeira = b.Bandeira
	}
	for _, pb := range b.Parcelas {
		achou := false
		for i, pa := range a.Parcelas {
			if pa.Numero != pb.Numero {
				continue
			}
			achou = true
			if !pb.PagoEm.IsZero() {
				pb.Previsao = pa.Previsao
				a.Parcelas[i] = pb
			}
		}
		if !achou {
			a.Parcelas = append(a.Parcelas, pb)
		}
	}
	a.Eventos = append(a.Eventos, b.Eventos...)
	return a
}

// Leitura de arquivos de posição fixa (Cielo, Rede…). INI e FIM são as posições do manual (base 1, inclusivas).

// Campo devolve as posições ini..fim da linha, sem espaços nas pontas; linha curta devolve o que houver.
func Campo(l string, ini, fim int) string {
	if ini < 1 || ini > len(l) {
		return ""
	}
	if fim > len(l) {
		fim = len(l)
	}
	if fim < ini {
		return ""
	}
	return strings.TrimSpace(l[ini-1 : fim])
}

// Dividir separa as linhas (CRLF ou LF), sem as vazias e sem a marca BOM.
func Dividir(s string) []string {
	var out []string
	for _, l := range strings.Split(s, "\n") {
		l = strings.TrimRight(l, "\r")
		l = texto.SemBOM(l)
		if strings.TrimSpace(l) != "" {
			out = append(out, l)
		}
	}
	return out
}

// Inteiro lê só dígitos; vazio, qualquer outro caractere ou mais de 18 dígitos (não cabe em int64) vale zero.
func Inteiro(s string) int {
	if len(s) > 18 {
		return 0
	}
	n := 0
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0
		}
		n = n*10 + int(c-'0')
	}
	return n
}

// DataAMD lê AAAAMMDD; DataDMA lê DDMMAAAA. Vazio, inválido ou ano antes de 2000 («01011001» = «ainda não enviado») = zero.
func DataAMD(s string) time.Time { return dataFmt("20060102", s) }

// DataDMA lê DDMMAAAA (ver DataAMD).
func DataDMA(s string) time.Time { return dataFmt("02012006", s) }

func dataFmt(layout, s string) time.Time {
	t, err := time.ParseInLocation(layout, s, br.Local())
	if err != nil || t.Year() < 2000 {
		return time.Time{}
	}
	return t
}

// DataHora junta a data DDMMAAAA com a hora HHMMSS (hora de Brasília); sem hora válida, meia-noite.
func DataHora(dma, hms string) time.Time {
	d := DataDMA(dma)
	if d.IsZero() || len(hms) != 6 {
		return d
	}
	if t, err := time.ParseInLocation("02012006150405", dma+hms, br.Local()); err == nil {
		return t
	}
	return d
}

// ParaLatin1 devolve o texto com um byte por caractere: os manuais contam posições em bytes (ISO-8859-1), e um arquivo regravado em
// UTF-8 deslocaria tudo depois de um acento. A conversão é texto.Latin1 (DUP-110: o que não existe no Latin-1 perde o acento ou vira «?»); aqui fica só o que é próprio da
// adquirentes: UTF-8 inválido passa sem mudar (texto trocaria cada byte solto por «?»). ASCII já sai igual pela conversão.
func ParaLatin1(s string) string {
	if !utf8.ValidString(s) {
		return s
	}
	return string(texto.Latin1(s))
}

// Leitor acumula o primeiro erro de leitura de um arquivo de posição fixa (campo numérico ou data inválidos): o arquivo inteiro é
// recusado, em vez de gravar zero. Os valores são dígitos com duas casas implícitas, sem sinal (Rede e Getnet). Extraído da Rede no
// CON-01e para a Getnet não copiar.
type Leitor struct{ Err error }

func (r *Leitor) falha(reg, nome string) {
	if r.Err == nil {
		r.Err = fmt.Errorf("registro %s com %s inválido: o arquivo foi alterado ou não é da versão que o Nitrous lê", reg, nome)
	}
}

// Valor lê dígitos com duas casas implícitas; vazio vale zero.
func (r *Leitor) Valor(reg, nome, s string) decimal.Decimal {
	if s == "" {
		return decimal.Zero
	}
	if !br.SoDigitos(s) { // o vazio já saiu acima
		r.falha(reg, nome)
		return decimal.Zero
	}
	v, err := decimal.NewFromString(s)
	if err != nil {
		r.falha(reg, nome)
		return decimal.Zero
	}
	return v.Shift(-2)
}

// dataNaoEnviada é o «ainda não enviado» do manual da Cielo; DataDMA o lê como zero e o Leitor o aceita como «sem data» (ROB-117).
const dataNaoEnviada = "01011001"

// Data lê DDMMAAAA; vazio, só zeros e «01011001» («sem data», como em DataDMA) valem zero. Qualquer outra data que DataDMA não
// leia (30/02, mês 13, ano antes de 2000, letras) recusa o arquivo.
func (r *Leitor) Data(reg, nome, s string) time.Time {
	if br.SoZeros(s) || s == dataNaoEnviada {
		return time.Time{}
	}
	t := DataDMA(s)
	if t.IsZero() {
		r.falha(reg, nome)
	}
	return t
}

// V e D leem direto das posições da linha. Posições impossíveis (fim < ini) são erro de layout: Campo devolveria vazio, que o
// Leitor leria como «sem valor»; aqui o arquivo é recusado em vez de gravar zero (ROB-120).
func (r *Leitor) V(l, reg, nome string, ini, fim int) decimal.Decimal {
	if fim < ini {
		r.falha(reg, nome)
		return decimal.Zero
	}
	return r.Valor(reg, nome, Campo(l, ini, fim))
}

// D lê a data das posições ini..fim da linha.
func (r *Leitor) D(l, reg, nome string, ini, fim int) time.Time {
	if fim < ini {
		r.falha(reg, nome)
		return time.Time{}
	}
	return r.Data(reg, nome, Campo(l, ini, fim))
}

// SemZeros tira os zeros à esquerda («000012345» e «12345» são o mesmo código); só zeros ou vazio dá vazio.
func SemZeros(s string) string { return strings.TrimLeft(strings.TrimSpace(s), "0") }

// Ultimos4 guarda só o fim do cartão (o arquivo pode trazer o número inteiro): quatro dígitos ou nada.
func Ultimos4(s string) string {
	s = strings.TrimSpace(s)
	if len(s) < 4 {
		return ""
	}
	f := s[len(s)-4:]
	if !br.SoDigitos(f) { // f tem sempre 4 bytes
		return ""
	}
	return f
}

// OrdenarLiquidacoes deixa a saída determinística (o mapa não tem ordem).
func OrdenarLiquidacoes(ls []Liquidacao) {
	sort.Slice(ls, func(i, j int) bool {
		if ls[i].Grupo != ls[j].Grupo {
			return ls[i].Grupo < ls[j].Grupo
		}
		return ls[i].Numero < ls[j].Numero
	})
}

// JuntarLiquidacao guarda uma liquidação por «grupo|número» (antes juntarLiquidacao em getnet e rede, idênticas, DUP-251). O mesmo RV
// repetido no arquivo só passa se a data e o pagamento forem os mesmos; senão o arquivo é recusado. nome é a adquirente na mensagem.
func JuntarLiquidacao(m map[string]Liquidacao, lq Liquidacao, nome string) error {
	k := fmt.Sprintf("%s|%d", lq.Grupo, lq.Numero)
	if antes, ok := m[k]; ok {
		if !antes.Data.Equal(lq.Data) || antes.PagamentoChave != lq.PagamentoChave {
			return errors.New("o extrato da " + nome + " traz a mesma parcela de um RV paga duas vezes com datas diferentes")
		}
		return nil
	}
	m[k] = lq
	return nil
}
