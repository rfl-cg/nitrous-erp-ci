package mcpserver

import (
	"sort"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"
)

// MCP-34: o agente escolhe a ferramenta pelo texto da descrição. Este teste percorre todas as ferramentas (com todos os services
// opcionais presentes) e reprova descrição que (1) não termina em pontuação de fim de frase, (2) é curta demais para dizer o que
// devolve e o que exige, ou (3) começa por verbo no infinitivo (o padrão do projeto é a 3.ª pessoa: «Lista…», «Cria…»).
const descricaoMinima = 40

var verbosNoInfinitivo = []string{"Listar", "Consultar", "Criar", "Salvar", "Excluir", "Ver", "Obter", "Registrar", "Bloquear", "Liberar", "Contar", "Substituir", "Solicitar", "Ligar", "Refazer"}

// descricaoOk: ferramenta que continua fora da regra, com o motivo. Vazio hoje; entrada nova precisa justificar.
var descricaoOk = map[string]string{}

func TestDescricoesDasFerramentas(t *testing.T) {
	_, defs := Build(depsComTudo())
	var erros []string
	for _, d := range defs {
		nome, desc := d.Tool.Name, strings.TrimSpace(d.Tool.Description)
		if _, ok := descricaoOk[nome]; ok {
			continue
		}
		if desc == "" {
			erros = append(erros, nome+": sem descrição")
			continue
		}
		if !strings.HasSuffix(desc, ".") && !strings.HasSuffix(desc, ")") && !strings.HasSuffix(desc, "…") && !strings.HasSuffix(desc, "»") {
			erros = append(erros, nome+": não termina em ponto final")
		}
		if n := utf8.RuneCountInString(desc); n < descricaoMinima {
			erros = append(erros, nome+": descrição curta demais ("+strconv.Itoa(n)+" caracteres)")
		}
		primeira := strings.Fields(desc)[0]
		for _, v := range verbosNoInfinitivo {
			if primeira == v {
				erros = append(erros, nome+": começa no infinitivo ("+v+"); use a 3.ª pessoa")
			}
		}
	}
	sort.Strings(erros)
	for _, e := range erros {
		t.Error(e)
	}
	for nome := range descricaoOk {
		achou := false
		for _, d := range defs {
			achou = achou || d.Tool.Name == nome
		}
		if !achou {
			t.Errorf("descricaoOk tem %s, que não existe mais", nome)
		}
	}
}

// PERM-30 (§23.3): toda ferramenta que grava traz o texto sobre permissões, escopo e limites de quem conectou o agente.
func TestDescricoesDeEscritaTrazOTextoDoLimite(t *testing.T) {
	_, defs := Build(depsComTudo())
	for _, d := range defs {
		if d.ReadOnly {
			if strings.Contains(d.Tool.Description, textoDeEscrita) {
				t.Errorf("%s só lê e não leva o texto de escrita", d.Tool.Name)
			}
			continue
		}
		if !strings.HasSuffix(d.Tool.Description, textoDeEscrita) {
			t.Errorf("%s grava e não traz o texto de escrita", d.Tool.Name)
		}
	}
}
