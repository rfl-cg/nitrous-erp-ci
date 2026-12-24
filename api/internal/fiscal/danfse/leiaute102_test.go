package danfse

import (
	"os"
	"testing"
)

// NFS-e 1.02: os ajustes da base mudaram de nome e o total do ISSQN soma o declarado e o calculado (NT 008 v1.03.01).
func TestDocumentoDoXML102(t *testing.T) {
	b, err := os.ReadFile("testdata/nfse_autorizada_102.xml")
	if err != nil {
		t.Fatal(err)
	}
	d, err := Gerar(b, Apoio{Municipios: municipios})
	if err != nil {
		t.Fatal(err)
	}
	if v := valor(d.Acesso, "Finalidade da NFS-e"); v != "NFS-e regular" {
		t.Errorf("finalidade: %q", v)
	}
	if m := d.Municipal.Campos; valor(m, "Total de deduções/reduções") != "R$ 150,00" || valor(m, "Base de cálculo do ISSQN") != "R$ 850,00" {
		t.Errorf("municipal: %+v", m)
	}
	if d.IBSCBS == nil {
		t.Fatal("sem o bloco IBS/CBS")
	}
	g := d.IBSCBS.Campos
	// 20 de ISS + 50 calculado no ISSQN + 40 calculado no IBS/CBS
	if valor(g, "CST / cClassTrib") != "000 / 000001" || valor(g, "Exclusões/reduções da BC") != "R$ 110,00" || valor(g, "BC IBS/CBS após exclusões") != "R$ 880,00" {
		t.Errorf("IBS/CBS: %+v", g)
	}
}
