package segredo

import (
	"crypto/hmac"
	"crypto/sha256"
	"testing"
)

func macDe(texto string) func([]byte) []byte {
	return func(k []byte) []byte {
		m := hmac.New(sha256.New, k)
		m.Write([]byte(texto))
		return m.Sum(nil)
	}
}

func TestAssinadorSeg18(t *testing.T) {
	mestre := []byte("segredo-mestre-de-teste-com-32-caracteres")
	antiga := append([]byte("prefixo:"), mestre...)
	a := NovoAssinador(mestre, "nitrous-a", antiga)
	b := NovoAssinador(mestre, "nitrous-b", antiga)

	novo := macDe("texto")(a.Chave())
	velho := macDe("texto")(antiga)
	if !a.Confere(macDe("texto"), novo) {
		t.Fatal("a assinatura da subchave deveria valer")
	}
	if !a.Confere(macDe("texto"), velho) {
		t.Fatal("na janela, a assinatura da chave antiga deveria valer")
	}
	if a.Confere(macDe("outro"), novo) || a.Confere(macDe("texto"), nil) {
		t.Fatal("texto diferente ou assinatura vazia não pode valer")
	}
	if b.Confere(macDe("texto"), novo) {
		t.Fatal("assinatura da finalidade A não pode valer na finalidade B")
	}
	a.AceitarLegado(false)
	if a.Confere(macDe("texto"), velho) {
		t.Fatal("fora da janela, a chave antiga não vale")
	}
	if !a.Confere(macDe("texto"), novo) || a.Antiga() != nil {
		t.Fatal("fora da janela, a subchave segue valendo e a antiga some")
	}
	if !a.ConfereSempreLegado(macDe("texto"), velho) || a.ConfereSempreLegado(macDe("texto"), []byte("x")) {
		t.Fatal("ConfereSempreLegado aceita a chave antiga mesmo fora da janela, e só ela")
	}
	sem := NovoAssinador(mestre, "nitrous-a", nil)
	if sem.Confere(macDe("texto"), velho) {
		t.Fatal("sem chave antiga, nada de legado")
	}
}
