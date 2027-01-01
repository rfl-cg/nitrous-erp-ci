package texto

import (
	"strings"
	"unicode"
)

// NomeArquivo limpa o nome de um arquivo enviado antes de ele ir para o banco, para o Content-Disposition ou para o e-mail
// (DUP-128): fica só o último trecho depois de «/» ou «\» (o navegador do Windows manda o caminho inteiro, e filepath.Base no
// Linux não separa a barra invertida), saem os caracteres de controle (inclui \x00, \r e \n) e os espaços das pontas, e o
// tamanho é medido em runas (sem partir UTF-8). Sobrando vazio, «.» ou «..», volta padrao. maxRunas <= 0 não limita.
//
// Barras no fim do nome são ignoradas, como em filepath.Base: «pasta/a.pdf/» vira «a.pdf». Nome que cabe e não tem barra nem
// controle volta igual (só sem os espaços das pontas).
func NomeArquivo(nome, padrao string, maxRunas int) string {
	nome = strings.Map(func(r rune) rune {
		// os controles de direção (U+202E e afins) fariam o nome parecer outro na tela
		if unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) {
			return -1
		}
		return r
	}, nome)
	nome = strings.TrimRight(strings.TrimSpace(nome), `/\`)
	if i := strings.LastIndexAny(nome, `/\`); i >= 0 {
		nome = nome[i+1:]
	}
	nome = strings.TrimSpace(nome)
	if nome == "" || nome == "." || nome == ".." {
		return padrao
	}
	if maxRunas > 0 {
		nome = Limitar(nome, maxRunas)
	}
	return nome
}

// NomeArquivoPadrao é o nome gravado quando o arquivo enviado chega sem nome; NomeArquivoMax, o tamanho máximo em runas
// (DUP-135: antes repetidos em 8 pontos, com nomes diferentes para o mesmo valor).
const (
	NomeArquivoPadrao = "arquivo"
	NomeArquivoMax    = 120
)

// NomeEnviado é NomeArquivo com NomeArquivoPadrao e NomeArquivoMax: o nome gravado de um arquivo enviado comum.
func NomeEnviado(nome string) string {
	return NomeArquivo(nome, NomeArquivoPadrao, NomeArquivoMax)
}
