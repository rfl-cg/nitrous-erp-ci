package atendente

import (
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"nitrous/api/internal/assistente"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/texto"
)

// Formato das respostas no WhatsApp: texto simples, *negrito*, listas com «- », sem links que não sejam do app.

const tamanhoMensagem = 1500 // caracteres por mensagem enviada; resposta maior é dividida

var (
	reNegritoMD      = regexp.MustCompile(`\*\*([^*\n]+)\*\*`)
	reTitulo         = regexp.MustCompile(`(?m)^#{1,6}\s+`)
	reLinkMD         = regexp.MustCompile(`\[([^\]\n]*)\]\((https?://[^)\s]*)\)`)
	reURL            = regexp.MustCompile(`https?://[^\s<>()]+`)
	reLinhas         = regexp.MustCompile(`\n{3,}`)
	reNegritoSimples = regexp.MustCompile(`\*([^*\n]+)\*`)
)

// paraWhatsApp converte o texto do modelo: Markdown vira o formato do WhatsApp e só ficam links que comecem com urlApp (o endereço público
// do Nitrous). Um link de outro lugar pode vazar dados na URL (ou ser engano de quem escreveu um cadastro), então é cortado.
func paraWhatsApp(texto, urlApp string) string {
	t := strings.ReplaceAll(texto, "\r\n", "\n")
	t = reNegritoMD.ReplaceAllString(t, "*$1*")
	t = reTitulo.ReplaceAllString(t, "")
	t = reLinkMD.ReplaceAllStringFunc(t, func(m string) string {
		g := reLinkMD.FindStringSubmatch(m)
		if urlDoApp(g[2], urlApp) {
			return g[2]
		}
		return g[1]
	})
	t = reURL.ReplaceAllStringFunc(t, func(u string) string {
		if urlDoApp(u, urlApp) {
			return u
		}
		return ""
	})
	t = strings.TrimSpace(reLinhas.ReplaceAllString(t, "\n\n"))
	return t
}

func urlDoApp(u, urlApp string) bool {
	base := strings.TrimRight(urlApp, "/")
	return base != "" && (u == base || strings.HasPrefix(u, base+"/"))
}

// dividir parte a resposta em mensagens de até tamanhoMensagem caracteres, preferindo cortar em parágrafo, depois em linha, depois em espaço.
func dividir(texto string) []string {
	texto = strings.TrimSpace(texto)
	if texto == "" {
		return nil
	}
	var out []string
	for utf8.RuneCountInString(texto) > tamanhoMensagem {
		corte := cortePreferido(texto)
		out = append(out, strings.TrimSpace(texto[:corte]))
		texto = strings.TrimSpace(texto[corte:])
	}
	if texto != "" {
		out = append(out, texto)
	}
	return out
}

func cortePreferido(t string) int {
	// byte do limite de caracteres
	lim, n := 0, 0
	for i := range t {
		if n == tamanhoMensagem {
			lim = i
			break
		}
		n++
	}
	if lim == 0 {
		return len(t)
	}
	janela := t[:lim]
	for _, sep := range []string{"\n\n", "\n", " "} {
		if i := strings.LastIndex(janela, sep); i > lim/3 {
			return i
		}
	}
	return lim
}

// cartaoEmTexto resume um cartão de ação em texto de WhatsApp e diz como confirmar. indice > 0 numera (várias propostas ao mesmo tempo).
func cartaoEmTexto(a assistente.IAAcao, indice, total int) string {
	var b strings.Builder
	b.WriteString("*" + limpa(a.Cartao.Titulo) + "*")
	if total > 1 {
		b.WriteString(" (proposta " + strconv.Itoa(indice) + " de " + strconv.Itoa(total) + ")")
	}
	b.WriteString("\n")
	for _, l := range a.Cartao.Linhas {
		b.WriteString("- " + limpa(l.Rotulo) + ": " + limpa(l.Valor) + "\n")
	}
	for _, av := range a.Cartao.Avisos {
		b.WriteString("Atenção: " + limpa(av) + "\n")
	}
	if total > 1 {
		b.WriteString("Responda *SIM " + strconv.Itoa(indice) + "* para confirmar.")
	} else {
		b.WriteString("Responda *SIM* para confirmar ou *NÃO* para cancelar (vale por 10 minutos).")
	}
	return b.String()
}

// limpa tira quebras de linha e caracteres de controle e corta o tamanho: o texto de cadastro é DADO, não pode abrir linha nova de «comando».
// Até 200 runas de texto mais «…» (201 no total): Reticencias conta o «…» dentro do limite.
func limpa(s string) string { return texto.Reticencias(texto.UmaLinha(s), 201) }

// normaliza a resposta curta da pessoa para comparar: minúsculas, sem acento, sem pontuação nas pontas.
func normaliza(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = br.SemAcento(s)
	return strings.Trim(s, " .!,;:?\t\n")
}
