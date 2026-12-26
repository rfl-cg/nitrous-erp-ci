// Package texto reúne os helpers de texto repetidos pelo código: limitar tamanho e mascarar e-mail.
package texto

import (
	"bytes"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Capitalizar põe a primeira letra em maiúscula, por runa: «érro» vira «Érro». Corta pelo primeiro caractere inteiro,
// nunca pelo primeiro byte (que deixava o acento quebrado). ASCII sai igual ao corte por byte de antes.
func Capitalizar(s string) string {
	if s == "" {
		return s
	}
	r, n := utf8.DecodeRuneInString(s)
	return string(unicode.ToUpper(r)) + s[n:]
}

// InicialMinuscula é o contrário de Capitalizar: põe a primeira letra em minúscula, por runa («Érro» vira «érro»).
// Só a primeira runa muda; ASCII sai igual ao corte por byte que o «Quem agendou: …» usava.
func InicialMinuscula(s string) string {
	if s == "" {
		return s
	}
	r, n := utf8.DecodeRuneInString(s)
	return string(unicode.ToLower(r)) + s[n:]
}

// Limitar corta s nos primeiros n caracteres (runas), sem reticências e sem aparar espaços. Como LimitarBytes, limpa antes
// de contar: cada trecho de bytes inválidos e cada NUL viram «�» (uma runa), porque o texto de parceiro que passa por aqui
// vai para o Postgres, que recusa os dois (ROB-38). Texto UTF-8 válido sem NUL sai como antes. n <= 0 devolve "".
func Limitar(s string, n int) string {
	if n <= 0 {
		return ""
	}
	if len(s) <= n { // cada byte dá no máximo uma runa, e limpar não aumenta a contagem: cabe inteiro
		return limpar(s)
	}
	// n+1 runas ocupam no máximo 4(n+1) bytes; com uma janela limpa de pelo menos 4n+1 bytes, as n primeiras runas estão
	// certas (só o último elemento pode ter ficado cortado) e há uma runa a mais para saber que precisa cortar.
	// Se a conta estourar (texto com mais de MaxInt/4 bytes), limparInicio cai em limpar(s), que é exato.
	s = limparInicio(s, utf8.UTFMax*n+1)
	k := 0
	for i := range s {
		if k == n {
			return s[:i]
		}
		k++
	}
	return s
}

// LimitarBytes devolve s como UTF-8 válido com até n bytes: serve a limites em bytes (colunas, corpos); para limite em
// caracteres use Limitar. Cada trecho de bytes inválidos (Latin-1 de parceiro, corpo cru) vira «�» (strings.ToValidUTF8),
// inclusive em texto que já cabe, porque o Postgres recusa UTF-8 inválido. Cada byte NUL (\x00, válido em UTF-8) também vira
// «�»: o Postgres recusa NUL em text (ROB-37). Ao cortar, recua no máximo 3 bytes até o início
// de uma runa, para não deixar uma letra pela metade; o «�» conta 3 bytes como qualquer runa. Texto UTF-8 válido sem NUL sai
// como antes (ROB-36). n <= 0 devolve "".
func LimitarBytes(s string, n int) string {
	if n <= 0 {
		return ""
	}
	s = limparInicio(s, n+utf8.UTFMax)
	if len(s) <= n {
		return s
	}
	// s já é válido: o início da runa que contém o byte n está no máximo 3 bytes antes (runa tem até 4 bytes, utf8.UTFMax),
	// então o laço dá no máximo 3 voltas e o corte nunca apaga mais que uma runa.
	i := n
	for i > 0 && !utf8.RuneStart(s[i]) {
		i--
	}
	return s[:i]
}

// limparInicio devolve limpar(s) inteiro ou, se ele passar de m bytes, um começo dele com pelo menos m
// bytes, limpando só o começo de s em vez do corpo todo (um corpo de 10 KB cortado em 300 não é copiado inteiro). Serve a
// LimitarBytes e a Limitar.
// limpar(s[:q]) dá o mesmo texto que limpar(s), menos o último elemento, que pode virar «�» (3 bytes) por ter ficado cortado
// em q; NUL vira «�» byte a byte. Com m >= n+4, os n+1 primeiros bytes que LimitarBytes olha estão certos. Se os bytes inválidos encolherem o
// começo (um trecho inválido longo vira um «�» só), dobra a janela.
func limparInicio(s string, m int) string {
	for q := m; q > 0 && q < len(s); q *= 2 { // q > 0: n perto de math.MaxInt não estoura a janela
		if c := limpar(s[:q]); len(c) >= m {
			return c
		}
	}
	return limpar(s)
}

// limpar troca os bytes inválidos e os NUL por «\uFFFD» (3 bytes): o que o Postgres aceita em text e cabe em runa válida.
// NUL é trocado depois de ToValidUTF8 porque ele separa trechos inválidos (dois «\uFFFD» continuam dois, como antes do ROB-37).
func limpar(s string) string {
	return strings.ReplaceAll(strings.ToValidUTF8(s, "\uFFFD"), "\x00", "\uFFFD")
}

// MascararEmail mostra só a primeira letra e o domínio: «r•••@exemplo.com». Sem «@» (ou sem nada antes dele)
// devolve «••••». É a máscara das telas.
func MascararEmail(e string) string { return mascarar(e, "•••", "••••") }

// MascararEmailASCII é a máscara da auditoria e dos registros: «a***@dominio»; sem «@» devolve «***».
func MascararEmailASCII(e string) string { return mascarar(e, "***", "***") }

func mascarar(e, marca, invalido string) string {
	i := strings.LastIndex(e, "@")
	if i < 1 {
		return invalido
	}
	// a 1.ª runa inteira, não o 1.º byte: «é» ao meio daria UTF-8 inválido (ROB-31). ASCII sai igual.
	_, n := utf8.DecodeRuneInString(e)
	return e[:n] + marca + e[i:]
}

// Primeiro devolve o primeiro valor que não é vazio depois de aparar os espaços (já aparado), ou "" se todos forem vazios.
func Primeiro(valores ...string) string {
	for _, v := range valores {
		if v = strings.TrimSpace(v); v != "" {
			return v
		}
	}
	return ""
}

// PrimeiroSemAparar devolve o primeiro valor diferente de "", exatamente como veio (sem aparar). Existe para os pontos que
// sempre leram assim (XML de entrada, importação de NFS-e); onde espaço não importa, use Primeiro.
func PrimeiroSemAparar(valores ...string) string {
	for _, v := range valores {
		if v != "" {
			return v
		}
	}
	return ""
}

// Reticencias corta s em n caracteres (runas) com «…» no último lugar: o resultado tem no máximo n runas. Texto que cabe
// volta igual. Com n < 4 devolve s sem cortar (não sobra espaço útil para o texto).
func Reticencias(s string, n int) string {
	r := []rune(s)
	if len(r) <= n || n < 4 {
		return s
	}
	return string(r[:n-1]) + "…"
}

// Final mostra só as últimas n runas de um identificador (contrato, CNPJ), com «…» na frente: «…5678». Serve para rótulos
// que distinguem conexões sem expor o número inteiro. Texto com até n runas volta como está (o final já seria ele todo).
func Final(s string, n int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= n {
		return string(r)
	}
	return "…" + string(r[len(r)-n:])
}

// LimitarAparando tira os espaços das pontas e depois corta como Limitar. É o corte dos campos de remessa bancária.
func LimitarAparando(s string, n int) string { return Limitar(strings.TrimSpace(s), n) }

var reTag = regexp.MustCompile(`\[([^\[\]]+)\]`)

// PreencherTags troca as tags «[chave]» de t pelos valores de vars numa passada só: o que veio dentro de um
// valor (um cliente chamado «[entregador]») nunca é expandido, e o resultado não depende da ordem do map.
// Procura a chave exata e, se não houver, a mesma chave com a 1.ª letra minúscula («[Cliente]» usa «cliente»).
// Tag desconhecida fica como está.
func PreencherTags(t string, vars map[string]string) string {
	return reTag.ReplaceAllStringFunc(t, func(tag string) string {
		k := tag[1 : len(tag)-1]
		if v, ok := vars[k]; ok {
			return v
		}
		if v, ok := vars[InicialMinuscula(k)]; ok {
			return v
		}
		return tag
	})
}

// BOM é a marca de ordem de bytes do UTF-8. O Excel só abre o CSV com os acentos certos se ela vier na frente, e arquivos
// de bancos, adquirentes e prefeituras chegam com ela. É o único lugar do código com o literal (guarda em platform/texto (arquitetura_bom_test.go)).
const BOM = "\xEF\xBB\xBF"

// SemBOM tira o BOM do começo de s, se houver.
func SemBOM(s string) string { return strings.TrimPrefix(s, BOM) }

// SemBOMBytes tira o BOM do começo de b, se houver, sem copiar.
func SemBOMBytes(b []byte) []byte { return bytes.TrimPrefix(b, []byte(BOM)) }

// ListaOu junta as opções como «a, b ou c» (usado nas mensagens que listam os valores aceitos).
func ListaOu(opcoes ...string) string {
	switch len(opcoes) {
	case 0:
		return ""
	case 1:
		return opcoes[0]
	}
	return strings.Join(opcoes[:len(opcoes)-1], ", ") + " ou " + opcoes[len(opcoes)-1]
}

// Plural escreve a quantidade com a palavra certa: «1 nota», «3 notas»; zero vai no plural («0 notas»).
func Plural(n int, um, varios string) string {
	return strconv.Itoa(n) + " " + Forma(n, um, varios)
}

// Forma devolve só a palavra que concorda com a quantidade, sem o número, para o verbo ou o particípio que fica longe dele:
// «precisa» com 1, «precisam» com os demais (zero inclusive). É a regra do Plural.
func Forma(n int, um, varios string) string {
	if n == 1 {
		return um
	}
	return varios
}
