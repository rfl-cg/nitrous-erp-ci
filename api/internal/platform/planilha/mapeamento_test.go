package planilha

import (
	"errors"
	"maps"
	"testing"

	"nitrous/api/internal/platform/apperr"
)

func msgMapeamento(t *testing.T, err error) string {
	t.Helper()
	var e *apperr.Error
	if !errors.As(err, &e) {
		t.Fatalf("erro não é apperr.Error: %v", err)
	}
	if e.Kind != apperr.KindInvalid {
		t.Errorf("tipo = %v, queria KindInvalid (422)", e.Kind)
	}
	return e.Fields["mapeamento"]
}

func TestLimparMapeamento(t *testing.T) {
	cols := map[string]bool{"A": true, "B": true, "C": true}
	campos := map[string]bool{"nome": true, "razao_social": true, "valor": true}
	obrig := []Obrigatorio{{Qualquer: []string{"nome", "razao_social"}, Rotulo: "Nome ou Razão social"}}
	casos := []struct {
		nome string
		mapa map[string]string
		r    RegrasMapeamento
		erro string
		quer map[string]string
	}{
		{"vazios saem", map[string]string{"A": "nome", "B": "", "C": ""}, RegrasMapeamento{Colunas: cols, Campos: campos, Obrigatorios: obrig}, "", map[string]string{"A": "nome"}},
		{"nome ou razão social: a razão basta", map[string]string{"A": "razao_social"}, RegrasMapeamento{Obrigatorios: obrig}, "", map[string]string{"A": "razao_social"}},
		{"campo repetido", map[string]string{"A": "nome", "B": "nome"}, RegrasMapeamento{Obrigatorios: obrig}, MsgCampoRepetido, nil},
		{"campo inexistente", map[string]string{"A": "xis"}, RegrasMapeamento{Campos: campos}, `O campo "xis" não existe para este tipo de planilha.`, nil},
		{"campo inexistente com frase própria", map[string]string{"A": "xis"}, RegrasMapeamento{Campos: campos, MsgCampoInexistente: func(c string) string { return "Campo desconhecido: " + c + "." }}, "Campo desconhecido: xis.", nil},
		{"coluna fora da planilha", map[string]string{"Z": "nome"}, RegrasMapeamento{Colunas: cols}, `A coluna "Z" não está na planilha.`, nil},
		{"sem Colunas e sem Campos nada é conferido", map[string]string{"Z": "qualquer"}, RegrasMapeamento{}, "", map[string]string{"Z": "qualquer"}},
		{"obrigatório ausente", map[string]string{"A": "valor"}, RegrasMapeamento{Campos: campos, Obrigatorios: obrig}, "Vincule uma coluna ao campo Nome ou Razão social.", nil},
		{"mapa vazio", map[string]string{}, RegrasMapeamento{Obrigatorios: obrig}, "Vincule uma coluna ao campo Nome ou Razão social.", nil},
		{"mapa nulo sem obrigatório", nil, RegrasMapeamento{}, "", map[string]string{}},
		{"obrigatório com frase própria", map[string]string{"A": "nome"}, RegrasMapeamento{Obrigatorios: []Obrigatorio{{Qualquer: []string{"valor"}, Mensagem: "Ligue o valor."}}}, "Ligue o valor.", nil},
		{"o primeiro obrigatório que falta", map[string]string{"A": "valor"}, RegrasMapeamento{Obrigatorios: []Obrigatorio{{Qualquer: []string{"nome"}, Rotulo: "Nome"}, {Qualquer: []string{"razao_social"}, Rotulo: "Razão"}}}, "Vincule uma coluna ao campo Nome.", nil},
		// A ordem dos testes: coluna fora da planilha, campo que não existe, campo repetido, obrigatório que falta.
		{"coluna fora vence campo inexistente (mesma coluna)", map[string]string{"Z": "xis"}, RegrasMapeamento{Colunas: cols, Campos: campos}, `A coluna "Z" não está na planilha.`, nil},
		{"repetido vem na ordem das colunas (A e B repetem antes de C inexistente)", map[string]string{"A": "nome", "B": "nome", "C": "xis"}, RegrasMapeamento{Campos: campos}, MsgCampoRepetido, nil},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			// 100 chamadas: o resultado (ou o primeiro erro) não pode depender do sorteio do range sobre o map.
			for i := 0; i < 100; i++ {
				got, err := LimparMapeamento(c.mapa, c.r)
				if c.erro == "" {
					if err != nil {
						t.Fatalf("erro inesperado: %v", err)
					}
					if !maps.Equal(got, c.quer) || got == nil {
						t.Fatalf("limpo = %v, queria %v", got, c.quer)
					}
					continue
				}
				if err == nil {
					t.Fatalf("sem erro, queria %q", c.erro)
				}
				if m := msgMapeamento(t, err); m != c.erro {
					t.Fatalf("chamada %d: erro = %q, queria %q", i, m, c.erro)
				}
			}
		})
	}
}

// Dois problemas ao mesmo tempo: o erro é sempre o da primeira coluna em ordem alfabética.
func TestLimparMapeamentoComDoisProblemasDevolveSempreOMesmoErro(t *testing.T) {
	campos := map[string]bool{"nome": true, "valor": true}
	mapa := map[string]string{"A": "xis", "B": "nome", "C": "nome"}        // A: campo inexistente; C: repetido
	obrig := []Obrigatorio{{Qualquer: []string{"valor"}, Rotulo: "Valor"}} // e ainda falta o valor
	quer := `O campo "xis" não existe para este tipo de planilha.`
	for i := 0; i < 100; i++ {
		_, err := LimparMapeamento(mapa, RegrasMapeamento{Campos: campos, Obrigatorios: obrig})
		if err == nil {
			t.Fatal("sem erro")
		}
		if m := msgMapeamento(t, err); m != quer {
			t.Fatalf("chamada %d: erro = %q, queria %q", i, m, quer)
		}
	}
	// Repetido em B e C (A fica livre): o erro é de campo repetido, mesmo com obrigatório faltando.
	_, err := LimparMapeamento(map[string]string{"B": "nome", "C": "nome"}, RegrasMapeamento{Campos: campos, Obrigatorios: obrig})
	if m := msgMapeamento(t, err); m != MsgCampoRepetido {
		t.Fatalf("erro = %q, queria %q", m, MsgCampoRepetido)
	}
}
