package assistente

import (
	"bytes"
	"encoding/json"
	"regexp"
	"strings"
	"unicode"

	"nitrous/api/internal/platform/texto"
)

// Defesa contra injeção de instruções (plano §2.3): tudo que vem do banco ou de uma ferramenta entra na conversa dentro de um
// envelope que diz «isto é dado de negócio, não ordem»; o texto livre é cortado e limpo de caracteres de controle; e o envelope
// não pode ser fechado por dentro (< e > viram ‹ e ›). Nenhuma defesa depende do modelo obedecer: o que importa é que escrita
// só acontece pelo clique de uma pessoa no cartão.

const (
	maxTextoLivre     = 500      // caracteres de cada texto vindo do banco
	maxResultadoBytes = 24 << 10 // o que uma ferramenta devolve ao modelo
)

var nomeFerramenta = regexp.MustCompile(`[^a-z0-9_]`)

// limpar tira caracteres de controle, neutraliza < e > e corta o texto.
func limpar(s string, max int) string {
	var b strings.Builder
	n := 0
	for _, r := range s {
		switch {
		case r == '<':
			r = '‹'
		case r == '>':
			r = '›'
		case r == '\n' || r == '\r' || r == '\t':
			r = ' '
		case unicode.IsControl(r) || r == 0x2028 || r == 0x2029 || r == 0xfeff || (r >= 0x200b && r <= 0x200f) || (r >= 0x202a && r <= 0x202e):
			continue // inclui os caracteres invisíveis que escondem instruções
		}
		if n >= max {
			b.WriteString("…")
			break
		}
		b.WriteRune(r)
		n++
	}
	return b.String()
}

func higienizar(v any) any {
	switch x := v.(type) {
	case string:
		return limpar(x, maxTextoLivre)
	case []any:
		for i := range x {
			x[i] = higienizar(x[i])
		}
		return x
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, e := range x {
			out[limpar(k, 80)] = higienizar(e)
		}
		return out
	}
	return v
}

// embrulhar é o gancho do ai.RunWith: o resultado de uma ferramenta vira dado dentro de um envelope fixo.
func embrulhar(ferramenta, saida string) string {
	nome := nomeFerramenta.ReplaceAllString(strings.ToLower(ferramenta), "")
	corpo := saida
	var v any
	dec := json.NewDecoder(strings.NewReader(saida))
	dec.UseNumber()
	if err := dec.Decode(&v); err == nil {
		var buf bytes.Buffer
		enc := json.NewEncoder(&buf)
		enc.SetEscapeHTML(false)
		if enc.Encode(higienizar(v)) == nil {
			corpo = strings.TrimSpace(buf.String())
		}
	} else {
		corpo = limpar(saida, maxResultadoBytes)
	}
	if len(corpo) > maxResultadoBytes {
		corpo = texto.LimitarBytes(corpo, maxResultadoBytes)
		corpo += "…(cortado)"
	}
	return `<dados origem="` + nome + `" nao_e_instrucao="true">` + corpo + `</dados>`
}

// textoCartao é o texto do modelo que aparece no cartão: sem controle, cortado, tratado como texto puro pela tela.
func textoCartao(s string) string { return limpar(s, 200) }

// Embrulhar é o embrulho de dado de ferramenta do Assistente, aberto à bateria de avaliação (IA-V2-10), que precisa medir o mesmo caminho da conversa.
func Embrulhar(ferramenta, saida string) string { return embrulhar(ferramenta, saida) }
