// Package pdfkittest dá aos testes dos PDFs montados com platform/pdfkit o hash que serve de «dourado»: o fpdf grava a hora do
// relógio em /ModDate quando ninguém a fixa, então o hash tira só esse campo (o /CreationDate cada PDF já fixa por conta própria).
package pdfkittest

import (
	"regexp"

	"nitrous/api/internal/platform/token"
)

var modDate = regexp.MustCompile(`/ModDate \(D:\d{14}\)`)

// Hash é o sha256 em hexadecimal dos bytes do PDF sem a data de modificação. O restante tem de ficar idêntico byte a byte.
func Hash(pdf []byte) string {
	return token.HashHexDe(modDate.ReplaceAll(pdf, []byte("/ModDate (D:00000000000000)")))
}
