package tags

import "testing"

func TestMotorColunas(t *testing.T) {
	semCor := Motor{}
	comCor := Motor{ComCor: true}
	casos := []struct {
		nome  string
		motor Motor
		alias string
		quer  string
	}{
		{"sem alias, sem cor", semCor, "", "id,nome,''"},
		{"com alias, sem cor", semCor, "e", "e.id,e.nome,''"},
		{"sem alias, com cor", comCor, "", "id,nome,coalesce(cor,'')"},
		{"com alias, com cor", comCor, "e", "e.id,e.nome,coalesce(e.cor,'')"},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			if got := c.motor.colunas(c.alias); got != c.quer {
				t.Errorf("colunas(%q) = %q, quer %q", c.alias, got, c.quer)
			}
		})
	}
	// Os motores reais seguem a mesma regra.
	if got := Cliente.colunas(""); got != "id,nome,''" {
		t.Errorf("Cliente.colunas = %q", got)
	}
	if got := Item.colunas("t"); got != "t.id,t.nome,coalesce(t.cor,'')" {
		t.Errorf("Item.colunas = %q", got)
	}
}

func TestMotorExiste(t *testing.T) {
	casos := []struct {
		nome     string
		motor    Motor
		col, par string
		quer     string
	}{
		{"cliente com $4", Cliente, "c.id", "$4",
			"EXISTS(SELECT 1 FROM cliente_etiqueta_vinculos ev WHERE ev.cliente_id=c.id AND ev.etiqueta_id=$4)"},
		{"item com $4::uuid", Item, "p.id", "$4::uuid",
			"EXISTS(SELECT 1 FROM item_tag_vinculos ev WHERE ev.item_id=p.id AND ev.etiqueta_id=$4::uuid)"},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			if got := c.motor.Existe(c.col, c.par); got != c.quer {
				t.Errorf("Existe = %q, quer %q", got, c.quer)
			}
		})
	}
}
