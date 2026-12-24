package notas

import (
	"crypto/sha256"
	"fmt"
	"regexp"
	"strings"
	"testing"

	"nitrous/api/internal/platform/pdfkit/pdfkittest"
)

// Sonda da revisão: resume o DANFE sem garantia, para comparar com a base. Não vai ao produto.
func TestRevisao57bBytes(t *testing.T) {
	datas := regexp.MustCompile(`/(CreationDate|ModDate) \(D:\d+\)`)
	soma := func(d Danfe) (string, string, []string, int) {
		b, err := renderizarDanfePDF(d)
		if err != nil {
			t.Fatal(err)
		}
		pg, err := pdfkittest.Paginas(b)
		if err != nil {
			t.Fatal(err)
		}
		todo := strings.Join(pg, "\x00")
		return fmt.Sprintf("%x", sha256.Sum256([]byte(todo)))[:16], fmt.Sprintf("%x", sha256.Sum256(datas.ReplaceAll(b, nil)))[:16],
			regexp.MustCompile(`Folha \d+/(\d+|\{nb\})`).FindAllString(todo, -1), len(b)
	}
	for _, modelo := range []string{"a4", "nfce"} {
		for itens := 1; itens <= 60; itens++ {
			d := exemploDanfePDF()
			if modelo == "nfce" {
				d.Modelo = NFCe
			}
			d.Itens = nil
			for i := range itens {
				d.Itens = append(d.Itens, DanfeItem{Ordem: i + 1, Codigo: fmt.Sprintf("PRD-%03d", i), Descricao: "Teclado"})
			}
			p1, f1, folhas, n := soma(d)
			p2, f2, _, _ := soma(d)
			fmt.Printf("SONDA %s %02d paginas=%s arquivo=%s estavel=%v/%v tam=%d %v\n", modelo, itens, p1, f1, p1 == p2, f1 == f2, n, folhas)
		}
	}
}
