package modelosemail

import (
	"context"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/arqtest"
)

var (
	financeiro = Repo{Permitidos: []string{"boleto", "link_pagamento", "pix"}}
	estoque    = Repo{Permitidos: []string{"cotacao", "compra"}, Decrescente: true}
)

// Salvar recusa o nome de outro módulo antes de tocar no banco (a transação nula nunca é usada).
func TestSalvarRecusaNomeForaDoModulo(t *testing.T) {
	casos := []struct {
		nome   string
		repo   Repo
		modelo string
		msg    string
	}{
		{"estoque grava boleto", estoque, "boleto", "Use cotacao ou compra."},
		{"estoque grava pix", estoque, "pix", "Use cotacao ou compra."},
		{"estoque grava nome livre", estoque, "qualquer", "Use cotacao ou compra."},
		{"estoque grava vazio", estoque, "", "Use cotacao ou compra."},
		{"financeiro grava cotacao", financeiro, "cotacao", "Use boleto, link_pagamento ou pix."},
		{"financeiro grava nome livre", financeiro, "Boleto", "Use boleto, link_pagamento ou pix."},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			_, err := c.repo.Salvar(context.Background(), nil, c.modelo, nil, "a", "b")
			e, ok := apperr.As(err)
			if !ok || e.Kind != apperr.KindInvalid || e.Fields["modelo"] != c.msg {
				t.Fatalf("esperava 422 com %q, veio %v", c.msg, err)
			}
		})
	}
}

func TestConferirAceitaOsNomesDoModulo(t *testing.T) {
	for _, n := range []string{"boleto", "link_pagamento", "pix"} {
		if err := financeiro.Conferir(n); err != nil {
			t.Errorf("financeiro recusou %s: %v", n, err)
		}
	}
	for _, n := range []string{"cotacao", "compra"} {
		if err := estoque.Conferir(n); err != nil {
			t.Errorf("estoque recusou %s: %v", n, err)
		}
	}
	if !strings.Contains(ouLista([]string{"a"}), "a") || ouLista(nil) != "" {
		t.Error("ouLista com 0 ou 1 nome")
	}
}

var sqlAvulso = regexp.MustCompile(`(?i)\b(FROM|INTO|UPDATE|JOIN)\s+(public\.)?"?modelos_email\b`)

// sqlsAvulsos devolve um achado por arquivo, fora deste pacote, que escreve SQL sobre modelos_email à mão.
func sqlsAvulsos(fontes []arqtest.Fonte) []string {
	var achados []string
	for _, f := range fontes {
		if strings.HasPrefix(f.Rel, "platform/modelosemail/") || !sqlAvulso.Match(f.Texto) {
			continue
		}
		achados = append(achados, f.Rel+": SQL sobre modelos_email à mão; use platform/modelosemail (DUP-156)")
	}
	return achados
}

// TestNenhumSQLAvulsoEmModelosEmail (DUP-156): listar, salvar e ler os modelos de e-mail é deste pacote; quem lê ou grava a tabela
// por conta própria também perde a conferência do nome do modelo. Exceções: testes e migrations (não são varridas aqui).
func TestNenhumSQLAvulsoEmModelosEmail(t *testing.T) {
	fontes := arqtest.Fontes(t, filepath.Join("..", ".."), arqtest.Opcoes{SemParse: true})
	if len(fontes) < 100 {
		t.Fatalf("esperava centenas de arquivos em internal/, achei %d (caminho errado?)", len(fontes))
	}
	for _, a := range sqlsAvulsos(fontes) {
		t.Error(a)
	}
}

// Casos plantados: o SQL à mão reprova em qualquer módulo; o do próprio pacote é liberado; outra tabela não conta.
func TestGuardaSQLModelosEmailAcheiaOsPlantados(t *testing.T) {
	const ins = "package x\n\nconst q = `INSERT INTO modelos_email (id) VALUES ($1)`\n"
	const sel = "package x\n\nconst q = `SELECT assunto FROM public.modelos_email WHERE modelo = 'pix'`\n"
	fontes := []arqtest.Fonte{
		arqtest.Plantada(t, "estoque/avulso.go", ins),
		arqtest.Plantada(t, "financeiro/avulso.go", sel),
		arqtest.Plantada(t, "platform/modelosemail/modelosemail.go", ins),
		arqtest.Plantada(t, "x/outro.go", "package x\n\nconst q = `SELECT 1 FROM modelos_email_historico`\nconst r = `SELECT 1 FROM notificacoes`\n"),
	}
	achados := sqlsAvulsos(fontes)
	if len(achados) != 2 || !strings.HasPrefix(achados[0], "estoque/avulso.go:") || !strings.HasPrefix(achados[1], "financeiro/avulso.go:") {
		t.Fatalf("esperava só os dois avulsos, veio %v", achados)
	}
}
